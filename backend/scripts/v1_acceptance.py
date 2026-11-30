#!/usr/bin/env python3
"""SigMark v1 验收（只读）。

给产品负责人用一条命令看清 docs/DEVICE-LIBRARY.md §九 的七条验收过了几条。

用法：
  python -B backend/scripts/v1_acceptance.py --probe    # 只打印每个接口的真实顶层键
  python -B backend/scripts/v1_acceptance.py            # 逐条检查并出表格
  python -B backend/scripts/v1_acceptance.py --json     # 同上，机器可读
  python -B backend/scripts/v1_acceptance.py --rebuild  # 先 POST 重算簇（唯一写操作）

读 backend/.env 的 LAN_BIND / LAN_PORT / ADMIN_TOKEN。每个请求都带
Authorization: Bearer <ADMIN_TOKEN> 与 X-SigMark-Admin: 1；遇到 429 从 0.25s 起退避，
最多重试 5 次（服务端限速 6 rps burst 20）。

退出码：
  0 = 没有任何一条 FAIL（PASS / N/A / PENDING 都算 0）
  1 = 至少一条 FAIL
  2 = 脚本跑不起来（地址不对、连不上、缺 ADMIN_TOKEN），这时不判任何一条

不写库：除 --rebuild 那一次 POST 外全部是 GET；本地只读 SHA256SUMS 做归档校验。
"""

import argparse
import hashlib
import json
import sys
import time
import unicodedata
import urllib.error
import urllib.parse
import urllib.request
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]          # D:\SigMark
ENV_FILE = ROOT / "backend" / ".env"
SCORE_VERSION = "sigmark-score/10"                  # 当前规则版本（authenticity 轴上线后升 /10）
SCORE_UNDECIDED_FIELD_SET_TOO_OLD = "field_set_too_old"
MIN_FIELD_SET_FOR_VERDICT = 24                      # 闸门：fs<24 不出 A/B
GAP_CHANNELS = {                                    # 通道 -> 唯一合法的 reason
    "model_repeat": "single_capture",
    "capacity_unreadable": "kernel_or_rom",
    "soc_cross_model": "needs_hardware",
}
SAMPLE_CAP = 60                                     # device-profile 抽样上限（全库 50 份，够覆盖）

PASS, FAIL, NA, PENDING = "PASS", "FAIL", "N/A", "PENDING"


class Bail(Exception):
    """脚本自身跑不起来（不是某条验收失败）。"""


# ---------------------------------------------------------------- 基础设施

def load_env(path):
    """读 .env 的 KEY=VALUE；不覆盖进程环境变量，不做变量展开。"""
    out = {}
    if not path.is_file():
        return out
    for raw in path.read_text(encoding="utf-8", errors="replace").splitlines():
        line = raw.strip()
        if not line or line.startswith("#") or "=" not in line:
            continue
        key, value = line.split("=", 1)
        value = value.strip()
        if len(value) >= 2 and value[0] == value[-1] and value[0] in "'\"":
            value = value[1:-1]
        out[key.strip()] = value
    return out


def _decode(raw):
    text = raw.decode("utf-8", errors="replace")
    try:
        return json.loads(text)
    except ValueError:
        return {"_raw": text.strip()[:400]}


def _retry_after(err):
    value = err.headers.get("Retry-After") if err.headers else None
    if not value:
        return None
    try:
        return max(0.0, float(value))
    except ValueError:
        return None


class Api:
    """带鉴权与 429 退避的只读客户端。"""

    MIN_GAP = 0.22        # 服务端 6 rps，客户端压到 ~4.5 rps，留余量
    MAX_RETRY = 5
    BACKOFF_START = 0.25

    def __init__(self, base, token, timeout=20.0):
        self.base = base.rstrip("/")
        self.token = token
        self.timeout = timeout
        self.requests = 0
        self.retries = 0
        self._last = 0.0

    def _headers(self):
        return {
            "Authorization": "Bearer " + self.token,
            "X-SigMark-Admin": "1",
            "Accept": "application/json",
        }

    def _pace(self):
        wait = self.MIN_GAP - (time.monotonic() - self._last)
        if wait > 0:
            time.sleep(wait)
        self._last = time.monotonic()

    def call(self, method, path, body=None):
        data = None
        if body is not None:
            data = json.dumps(body).encode("utf-8")
        attempt = 0
        while True:
            self._pace()
            request = urllib.request.Request(self.base + path, data=data, method=method, headers=self._headers())
            if data is not None:
                request.add_header("Content-Type", "application/json")
            try:
                with urllib.request.urlopen(request, timeout=self.timeout) as response:
                    self.requests += 1
                    return response.status, _decode(response.read())
            except urllib.error.HTTPError as err:
                self.requests += 1
                code = err.code
                payload = _decode(err.read())
                if code == 429 and attempt < self.MAX_RETRY:
                    delay = _retry_after(err)
                    if delay is None:
                        delay = self.BACKOFF_START * (2 ** attempt)
                    self.retries += 1
                    time.sleep(delay)
                    attempt += 1
                    continue
                return code, payload
            except urllib.error.URLError as err:
                reason = str(err.reason).rstrip("。. ")
                raise Bail(
                    "连不上 %s（%s）；检查 backend/.env 的 LAN_BIND/LAN_PORT，或用 --base 指向正在运行的服务"
                    % (self.base, reason)
                )
            except TimeoutError:
                raise Bail("请求 %s 超时（%.0f 秒）。服务可能在重启，或地址指向了不响应的主机。" % (path, self.timeout))
            except OSError as err:
                raise Bail("请求 %s 失败：%s" % (path, err))

    def get(self, path):
        return self.call("GET", path)

    def post(self, path, body):
        return self.call("POST", path, body)


def _width(text):
    return sum(2 if unicodedata.east_asian_width(ch) in "WF" else 1 for ch in text)


def _pad(text, width):
    return text + " " * max(0, width - _width(text))


def render_table(rows):
    id_width = max([_width("项")] + [_width(str(row["id"])) for row in rows])
    state_width = max([_width("状态")] + [_width(row["state"]) for row in rows])
    lines = ["%s  %s  证据" % (_pad("项", id_width), _pad("状态", state_width))]
    lines.append("%s  %s  %s" % ("-" * id_width, "-" * state_width, "-" * 40))
    for row in rows:
        lines.append("%s  %s  %s" % (_pad(str(row["id"]), id_width), _pad(row["state"], state_width), row["evidence"]))
    return "\n".join(lines)


# ---------------------------------------------------------------- 取数

def fetch_reports(api, limit=200, max_pages=8):
    """按游标翻完整个活跃库。"""
    items, active, total, cursor = [], None, None, ""
    for _ in range(max_pages):
        path = "/api/admin/reports?limit=%d" % limit
        if cursor:
            path += "&before=" + urllib.parse.quote(cursor)
        code, body = api.get(path)
        if code != 200:
            raise Bail("GET %s 返回 %s：%s（令牌可能不对，或服务不认可 X-SigMark-Admin）"
                       % (path, code, json.dumps(body, ensure_ascii=False)[:200]))
        page = body.get("items") or []
        items.extend(page)
        active = body.get("active", active)
        total = body.get("total", total)
        cursor = body.get("nextCursor") or ""
        if not cursor or not page:
            break
    return items, active, total


def field_set_of(item):
    report = item.get("report") or {}
    value = report.get("fieldSetVersion")
    return value if isinstance(value, int) else None


def pick_sample(items, sample):
    if sample <= 0 or sample >= len(items):
        return list(items)
    step = max(1, len(items) // sample)
    return items[::step][:sample]


# ---------------------------------------------------------------- 七条检查

def check_1_cluster_membership(api, items, active):
    """每份报告能回答三件事：asset、声称是谁、实际簇。"""
    code, body = api.get("/api/admin/device-clusters")
    if code != 200:
        return FAIL, "GET /api/admin/device-clusters 返回 %s：%s" % (
            code, json.dumps(body, ensure_ascii=False)[:160]), []
    clusters = body.get("clusters")
    if not isinstance(clusters, list) or not clusters:
        return FAIL, "簇接口 200 但 clusters 不是非空列表（顶层键 %s）" % "、".join(body.keys()), []

    mismatched = []
    counted = 0
    for cluster in clusters:
        parts = [cluster.get("real") or 0, cluster.get("forge") or 0, cluster.get("unknown") or 0]
        counted += sum(parts)
        if cluster.get("reports") is not None and cluster.get("reports") != sum(parts):
            mismatched.append("%s（reports=%s ≠ %s）" % (cluster.get("clusterKey"), cluster.get("reports"), sum(parts)))

    missing_asset = [item for item in items if not (item.get("report") or {}).get("assetId")]
    missing_claim = []
    for item in items:
        report = item.get("report") or {}
        if not (report.get("model") or report.get("brand")):
            missing_claim.append(item.get("id"))

    ok = not mismatched and not missing_asset and not missing_claim and counted == active == len(items)
    evidence = (
        "%d 个簇；簇内 real+forge+unknown 合计 %d = 活跃报告 %d；"
        "%d/%d 份有 assetId 与声明机型（brand/model）；"
        "判据用「计数等价」——簇接口不返回 report_id，逐条 report→cluster 映射取不到"
        % (len(clusters), counted, active, len(items) - len(missing_asset), active)
    )
    if mismatched:
        evidence += "；%d 个簇自相矛盾：%s" % (len(mismatched), "、".join(mismatched[:3]))
    if missing_asset:
        evidence += "；%d 份没有 assetId" % len(missing_asset)
    if missing_claim:
        evidence += "；%d 份读不到声明机型" % len(missing_claim)
    # 簇表是派生数据，新报告入库后到重算之间必然「少算一份」。这不是归属错误，
    # 但读者只会看到计数对不上，所以必须点明原因和修法，而不是让人以为设备没归属。
    stale = body.get("staleReports") or 0
    if stale:
        evidence += "；**簇表陈旧**：%d 份报告在上次重算之后入库（跑一次 `--rebuild` 即可归零）" % stale
    return (PASS if ok else FAIL), evidence, clusters


def check_2_score_recomputable(api, items, active, sample):
    """分数版本与可判定性：不得出现「不可复算」之外的异常。"""
    picks = pick_sample(items, sample)
    if not picks:
        return FAIL, "活跃库 0 份报告，无法抽样", {}
    bad_version, bad_undecided, bad_value = [], [], []
    bands, scenarios = {}, {}
    for item in picks:
        rid = item.get("id")
        code, body = api.get("/api/admin/reports/%s/device-profile" % rid)
        if code != 200:
            return FAIL, "GET device-profile（%s）返回 %s：%s" % (
                rid, code, json.dumps(body, ensure_ascii=False)[:160]), {}
        score = body.get("score") or {}
        version = score.get("version")
        band = score.get("band")
        value = score.get("value")
        reasons = score.get("undecidedReasons") or []
        bands[band if band else "(空)"] = bands.get(band if band else "(空)", 0) + 1
        if version != SCORE_VERSION:
            bad_version.append("%s=%s" % (rid[:8], version))
        if band == "?":
            scenarios["undecided"] = scenarios.get("undecided", 0) + 1
            if not reasons and value in (None, ""):
                bad_undecided.append("%s(无 value 也无原因)" % rid[:8])
        elif value not in (None, "") and not band:
            bad_value.append(rid[:8])

    def dist(mapping):
        return " / ".join("%s×%d" % (key, mapping[key]) for key in sorted(mapping))

    ok = not bad_version and not bad_undecided and not bad_value
    evidence = (
        "抽样 %d/%d 份 device-profile：score.version 全为 %s；band 分布 %s；"
        "band='?' 的 %d 份都带原因或数值；无「有 value 无 band」"
        % (len(picks), active, SCORE_VERSION, dist(bands) or "无", scenarios.get("undecided", 0))
    )
    if bad_version:
        evidence += "；%d 份版本不是 %s：%s" % (len(bad_version), SCORE_VERSION, "、".join(bad_version[:3]))
    if bad_undecided:
        evidence += "；%d 份 band='?' 且既无数值也无原因：%s" % (len(bad_undecided), "、".join(bad_undecided[:3]))
    if bad_value:
        evidence += "；%d 份有数值却没有 band：%s" % (len(bad_value), "、".join(bad_value[:3]))
    return (PASS if ok else FAIL), evidence, {"bands": bands}


def check_3_field_set_gate(api, items, active):
    """fs<24 必须表现为「insufficient + 原因」，不出现 A/B。"""
    old = [item for item in items if field_set_of(item) is not None and field_set_of(item) < MIN_FIELD_SET_FOR_VERDICT]
    distribution = {}
    for item in items:
        key = field_set_of(item)
        key = "未知" if key is None else "fs%d" % key
        distribution[key] = distribution.get(key, 0) + 1
    dist_text = " / ".join("%s×%d" % (key, distribution[key]) for key in sorted(distribution))
    if not old:
        return NA, ("活跃库 %d 份里没有 fs<%d 的报告（字段集分布 %s），"
                    "本项无检查对象，标 N/A 而不是 PASS" % (active, MIN_FIELD_SET_FOR_VERDICT, dist_text))
    bad = []
    for item in old:
        rid = item.get("id")
        code, body = api.get("/api/admin/reports/%s/device-profile" % rid)
        if code != 200:
            return FAIL, "GET device-profile（%s）返回 %s" % (rid, code)
        score = body.get("score") or {}
        band = score.get("band")
        reasons = score.get("undecidedReasons") or []
        if band != "?":
            bad.append("%s(fs=%s band=%s)" % (rid[:8], field_set_of(item), band))
        elif SCORE_UNDECIDED_FIELD_SET_TOO_OLD not in reasons:
            bad.append("%s(缺原因码 %s)" % (rid[:8], SCORE_UNDECIDED_FIELD_SET_TOO_OLD))
    if bad:
        return FAIL, "%d 份 fs<%d 报告没有表现为 insufficient：%s" % (
            len(bad), MIN_FIELD_SET_FOR_VERDICT, "、".join(bad[:5]))
    return PASS, "%d 份 fs<%d 报告全部 band='?' 且原因含 %s（字段集分布 %s）" % (
        len(old), MIN_FIELD_SET_FOR_VERDICT, SCORE_UNDECIDED_FIELD_SET_TOO_OLD, dist_text)


def _first_list(body):
    for key in ("items", "expectations", "models", "data", "list"):
        value = body.get(key) if isinstance(body, dict) else None
        if isinstance(value, list):
            return key, value
    return None, None


def check_4_reference_fingerprints(api):
    """按机型查参考指纹：每一条都必须 origin=real。"""
    code, body = api.get("/api/admin/model-expectations")
    if code in (404, 501):
        return PENDING, ("GET /api/admin/model-expectations 返回 %d，接口未上线；"
                         "参考指纹的来源过滤无从检查，按约定标 PENDING（不判 FAIL）" % code)
    if code != 200:
        return FAIL, "GET /api/admin/model-expectations 返回 %s：%s" % (
            code, json.dumps(body, ensure_ascii=False)[:160])
    key, rows = _first_list(body)
    if rows is None:
        keys = "、".join(body.keys()) if isinstance(body, dict) else type(body).__name__
        return FAIL, "接口 200 但响应里没有列表可查（顶层键 %s）" % keys
    if not rows:
        return NA, "接口 200 但 %s 为空：0 条参考指纹，无可检对象" % key
    bad = [row for row in rows if str(row.get("origin")) != "real"]
    if bad:
        sample = "、".join("%s=%s" % (row.get("model") or row.get("modelKey") or "?", row.get("origin")) for row in bad[:3])
        return FAIL, "%d/%d 条 origin≠real：%s" % (len(bad), len(rows), sample)
    return PASS, "%s 共 %d 条，全部 origin=real" % (key, len(rows))


def check_5_gap_queue(clusters):
    """缺口队列：未关闭行必须是三通道之一且 reason 合法，关闭行不得出现。"""
    gaps, closed_rows, bad = [], [], []
    for cluster in clusters:
        for gap in cluster.get("gaps") or []:
            gaps.append((cluster.get("clusterKey"), gap))
            if gap.get("closedAt"):
                closed_rows.append(cluster.get("clusterKey"))
            channel, reason = gap.get("channel"), gap.get("reason")
            if channel not in GAP_CHANNELS:
                bad.append("%s:未知通道 %s" % (cluster.get("clusterKey"), channel))
            elif reason != GAP_CHANNELS[channel]:
                bad.append("%s:%s 的 reason=%s" % (cluster.get("clusterKey"), channel, reason))
    counts = {}
    for _, gap in gaps:
        counts[gap.get("channel")] = counts.get(gap.get("channel"), 0) + 1
    dist = " / ".join("%s×%d" % (key, counts[key]) for key in sorted(counts)) or "无"
    evidence = (
        "%d 条未关闭缺口（%s），全部落在三通道内且 reason 与通道匹配；"
        "接口只返回 closed_at IS NULL 的行（响应里没有 closedAt 字段），关闭行不在未关闭列表里"
        % (len(gaps), dist)
    )
    if closed_rows:
        evidence += "；%d 条带 closedAt 的行出现在未关闭列表" % len(closed_rows)
    if bad:
        evidence += "；%d 条不合法：%s" % (len(bad), "、".join(bad[:3]))
    return (PASS if not bad and not closed_rows else FAIL), evidence


def check_6_paging(api):
    """30/50/100 可翻页且位置自洽；201/0 必须 400 invalid_limit。"""
    problems, good = [], []
    for limit in (30, 50, 100):
        code, body = api.get("/api/admin/reports?limit=%d" % limit)
        if code != 200:
            problems.append("limit=%d 返回 %d" % (limit, code))
            continue
        size = body.get("pageSize")
        start, end = body.get("rangeStart"), body.get("rangeEnd")
        total, rows = body.get("total"), len(body.get("items") or [])
        if size != limit:
            problems.append("limit=%d 的 pageSize=%s" % (limit, size))
            continue
        if not isinstance(start, int) or not isinstance(end, int) or not isinstance(total, int):
            problems.append("limit=%d 缺 rangeStart/rangeEnd/total" % limit)
            continue
        if rows == 0:
            problems.append("limit=%d 返回空页" % limit)
            continue
        if start != 1 or end != rows or end - start + 1 != rows or end > total or rows != min(limit, total):
            problems.append("limit=%d 位置不自洽（第 %d–%d 行 / 共 %d，实际 %d 行）" % (limit, start, end, total, rows))
            continue
        good.append("limit=%d → 第 %d–%d / 共 %d" % (limit, start, end, total))
    for limit in (201, 0):
        code, body = api.get("/api/admin/reports?limit=%d" % limit)
        error = body.get("error") if isinstance(body, dict) else None
        if code != 400 or error != "invalid_limit":
            problems.append("limit=%d 期望 400 invalid_limit，实际 %d %s" % (limit, code, error or ""))
        else:
            good.append("limit=%d → 400 invalid_limit" % limit)
    evidence = "；".join(good) if good else "无可用的分页响应"
    if problems:
        evidence += "；问题：%s" % "；".join(problems)
    return (PASS if not problems else FAIL), evidence


def sha256_file(path):
    digest = hashlib.sha256()
    with path.open("rb") as handle:
        for chunk in iter(lambda: handle.read(1 << 20), b""):
            digest.update(chunk)
    return digest.hexdigest()


def find_snapshot():
    """找归档快照的 SHA256SUMS（只读）。文档写 output/corpus-archive-*，线上实际在 backend/var/archive/。"""
    roots = [ROOT / "backend" / "var" / "archive", ROOT / "backend" / "var", ROOT / "output"]
    found = []
    for root in roots:
        if not root.is_dir():
            continue
        for pattern in ("SHA256SUMS", "*/SHA256SUMS", "*/*/SHA256SUMS"):
            found.extend(path for path in root.glob(pattern) if path.is_file())
    unique = {}
    for path in found:
        unique[path.resolve()] = path
    if not unique:
        return None
    return max(unique.values(), key=lambda path: path.stat().st_mtime)


def verify_snapshot():
    """校验 SHA256SUMS 里每一个文件的哈希。返回 (清单路径, 问题列表, 已校验文件数)。"""
    manifest = find_snapshot()
    if manifest is None:
        return None, ["未找到 SHA256SUMS（已查 backend/var/archive 与 output）"], 0
    base = manifest.parent.resolve()
    problems, checked = [], 0
    for line in manifest.read_text(encoding="utf-8", errors="replace").splitlines():
        line = line.strip()
        if not line or line.startswith("#"):
            continue
        parts = line.split(None, 1)
        if len(parts) != 2:
            continue
        want, name = parts[0].lower(), parts[1].strip().lstrip("*").strip()
        target = (base / name).resolve()
        if base not in target.parents and target != base:
            problems.append("%s（路径越界）" % name)
            continue
        if not target.is_file():
            problems.append("%s（清单里有、磁盘上没有）" % name)
            continue
        checked += 1
        if sha256_file(target) != want:
            problems.append("%s（sha256 不符）" % name)
    return manifest, problems, checked


def check_7_archive_and_ledger(api, active):
    """归档快照 + 修改台账：被删的报告要能在 report_mutations 查到。"""
    code, body = api.get("/api/admin/report-mutations?limit=50")
    if code == 503:
        return FAIL, "GET /api/admin/report-mutations 返回 503：%s（账本表缺失）" % (
            (body or {}).get("error") if isinstance(body, dict) else body), {}
    if code != 200:
        return FAIL, "GET /api/admin/report-mutations 返回 %s：%s" % (
            code, json.dumps(body, ensure_ascii=False)[:160]), {}
    ledger = body.get("items") or []

    rcode, ready = api.get("/readyz")
    if rcode != 200:
        return FAIL, "GET /readyz 返回 %s" % rcode, {}
    archive = ready.get("archive") or {}
    if not archive:
        return FAIL, "/readyz 没有 archive 块，读不到 active/trashed 计数", {}

    ledger_ids = set()
    for row in ledger:
        for rid in row.get("ids") or []:
            ledger_ids.add(rid)
    extra = {"ledgerRows": len(ledger), "ledgerReportIds": len(ledger_ids)}

    manifest, problems, checked = verify_snapshot()
    if not ledger:
        return PENDING, ("archive active=%s / trashed=%s；report_mutations 台账 0 条，"
                         "批次 C 的数据处置还没执行，标 PENDING（不判 FAIL）"
                         % (archive.get("active"), archive.get("trashed"))), extra

    actions = {}
    for row in ledger:
        actions[row.get("action")] = actions.get(row.get("action"), 0) + 1
    ledger_text = " / ".join("%s×%d" % (key, actions[key]) for key in sorted(actions))
    evidence = (
        "archive active=%s / trashed=%s / total=%s（state=%s）；report_mutations %d 条（%s）"
        % (archive.get("active"), archive.get("trashed"), archive.get("total"),
           archive.get("state"), len(ledger), ledger_text)
    )
    if manifest is None:
        evidence += "；%s" % problems[0]
        return FAIL, evidence, extra
    extra["snapshot"] = str(manifest.parent)
    evidence += "；快照 %s 的 SHA256SUMS 校验 %d 个文件" % (manifest.parent.name, checked)
    if problems:
        evidence += "，%d 个不合格：%s" % (len(problems), "、".join(problems[:3]))
        return FAIL, evidence, extra
    evidence += "全部通过"
    return PASS, evidence, extra


# ---------------------------------------------------------------- v1.5 四条

def _not_yet(endpoint):
    """接口没上线时的统一说法。PENDING 不是 PASS：它表示「这一条今天证不了」。"""
    return PENDING, "GET %s 返回 404，接口未上线（部署后本项会自动转 PASS 或 FAIL）" % endpoint


def check_8_report_compare(api, items):
    """两份报告的逐通道 diff：必须先说「能不能比」，再说「差在哪」。"""
    endpoint = "/api/admin/reports/{id}/compare"
    # 优先找同一资产的两次采集（这才是「ROM 改动效果」的合法比较对象）。
    by_asset = {}
    for item in items:
        asset = (item.get("report") or {}).get("assetId")
        if asset:
            by_asset.setdefault(asset, []).append(item["id"])
    pair = next((ids[:2] for ids in by_asset.values() if len(ids) >= 2), None)
    hint = ""
    if pair is None:
        if len(items) < 2:
            return NA, "活跃报告不足 2 份，没有可比对象"
        pair = [items[0]["id"], items[1]["id"]]
        hint = "（同一资产不足两份，退化为跨资产对比——这一项正好用来验证「不可比要说出来」）"

    code, body = api.get("/api/admin/reports/%s/compare?with=%s" % (pair[0], pair[1]))
    if code == 404 and isinstance(body, dict) and body.get("error") in (None, "not_found"):
        return _not_yet(endpoint)
    if code != 200:
        return FAIL, "compare 返回 %s：%s%s" % (code, json.dumps(body, ensure_ascii=False)[:140], hint)

    missing = [key for key in ("comparable", "comparabilityNotes", "channelDiff", "totals", "verdict") if key not in body]
    if missing:
        return FAIL, "响应缺少字段：%s（顶层键 %s）%s" % ("、".join(missing), "、".join(body.keys()), hint)

    totals = body.get("totals") or {}
    same_asset = (body.get("assetIds") or {}).get("same")
    text = ("comparable=%s；totals same=%s changed=%s onlyA=%s onlyB=%s statusChanged=%s；"
            "verdict=%s" % (body.get("comparable"), totals.get("same"), totals.get("changed"),
                            totals.get("onlyA"), totals.get("onlyB"), totals.get("statusChanged"),
                            (body.get("verdict") or "")[:60]))
    # 不可比却没说原因，就是把「两台设备不同」伪装成「我的改动有/没效果」。
    if body.get("comparable") is False and not (body.get("comparabilityNotes") or []):
        return FAIL, "comparable=false 但 comparabilityNotes 为空：不可比必须给出原因" + hint
    return PASS, text + hint


def check_9_authenticity(api, items, sample):
    """真伪轴：每份抽样报告都要有 authenticity，且 contradictory 必须给出具体冲突对。"""
    # 必须走 pick_sample：--sample 的默认值表示「按上限抽样」，不是「取前 0 份」。
    # 直接 items[:sample] 会得到空列表，然后「全部都缺」这个结论会被脚本自己造出来。
    tail = pick_sample(items, sample)
    if not tail:
        return NA, "没有可抽样的报告"
    states = {}
    missing = 0
    bad = []
    for item in tail:
        code, body = api.get("/api/admin/reports/%s/device-profile" % item["id"])
        if code != 200:
            bad.append("%s → %s" % (item["id"][:8], code))
            continue
        authenticity = ((body.get("score") or {}).get("authenticity") or {})
        state = authenticity.get("state")
        if not state:
            missing += 1
            continue
        states[state] = states.get(state, 0) + 1
        if state == "contradictory":
            conflicts = [pair for pair in (authenticity.get("evidence") or [])
                         if (pair or {}).get("state") == "conflict"]
            if not conflicts:
                bad.append("%s 判 contradictory 却没有 conflict 证据" % item["id"][:8])
        if state not in ("consistent", "contradictory", "unknown"):
            bad.append("%s 的 state=%r 不在枚举内" % (item["id"][:8], state))
    if bad:
        return FAIL, "；".join(bad[:3])
    if missing == len(tail):
        return _not_yet("device-profile.score.authenticity")
    if missing:
        return FAIL, "%d/%d 份缺 authenticity（其余分布 %s）" % (missing, len(tail), states)
    return PASS, "抽样 %d 份都有 authenticity；分布 %s" % (
        len(tail), " / ".join("%s×%d" % (key, states[key]) for key in sorted(states)))


def check_10_evidence_signature(api, items):
    """签名：公钥可发布 + 证据包带签名 + 未配置密钥时明说。"""
    code, key_body = api.get("/api/admin/evidence-key")
    if code == 404:
        return _not_yet("/api/admin/evidence-key")
    if code != 200:
        return FAIL, "evidence-key 返回 %s：%s" % (code, json.dumps(key_body, ensure_ascii=False)[:140])
    public_key = key_body.get("publicKey")
    if not public_key:
        return FAIL, "evidence-key 200 但没有 publicKey（顶层键 %s）" % "、".join(key_body.keys())

    code, body = api.get("/api/admin/reports/%s/evidence-package" % items[0]["id"])
    if code != 200:
        return FAIL, "evidence-package 返回 %s" % code
    signature = body.get("signature")
    if not signature:
        # 未配置密钥是配置状态，不是证据问题；但必须说清「这份包证明不了来源」。
        if body.get("signatureHint"):
            return PENDING, "公钥已发布，但服务端未配置签名密钥：%s" % str(body["signatureHint"])[:80]
        return FAIL, "证据包既无 signature 也无 signatureHint：读者无法判断来源是否可信"
    for field in ("algorithm", "keyId", "signedDigest", "signature", "canonicalization"):
        if not signature.get(field):
            return FAIL, "signature 缺字段 %s（现有 %s）" % (field, "、".join(signature.keys()))
    if signature["algorithm"].lower() != "ed25519":
        return FAIL, "algorithm=%r，与契约（Ed25519）不符" % signature["algorithm"]
    return PASS, "公钥已发布（keyId=%s）；证据包已签名（signedDigest=%s…）" % (
        signature.get("keyId"), str(signature.get("signedDigest"))[:16])


def check_11_channel_coverage(api):
    """通道覆盖矩阵：blocked 与 unarchived 必须分开，且要点出「被阻断但参与判定」。"""
    code, body = api.get("/api/admin/field-coverage")
    if code == 404:
        return _not_yet("/api/admin/field-coverage")
    if code != 200:
        return FAIL, "field-coverage 返回 %s：%s" % (code, json.dumps(body, ensure_ascii=False)[:140])
    groups = body.get("groups") or []
    if not groups:
        return FAIL, "groups 为空（sampled=%s）" % json.dumps(body.get("sampled"), ensure_ascii=False)
    allowed = {"healthy", "degraded", "blocked", "unarchived"}
    bad = []
    total = 0
    blocked = 0
    unarchived = 0
    for group in groups:
        for key in group.get("keys") or []:
            total += 1
            verdict = key.get("verdict")
            if verdict not in allowed:
                bad.append("%s 的 verdict=%r" % (key.get("key"), verdict))
            if verdict == "blocked":
                blocked += 1
            if verdict == "unarchived":
                unarchived += 1
    if bad:
        return FAIL, "；".join(bad[:3])
    exposed = body.get("blockedButScored") or []
    return PASS, "%d 条通道 / %d 组；blocked=%d、unarchived=%d（两者必须分开）；被阻断但参与判定=%d 条" % (
        total, len(groups), blocked, unarchived, len(exposed))


def check_12_asset_drift(api):
    """资产漂移：同一份资产内「核集变了」与「只是说法在变」必须是两个不同的结论。"""
    code, body = api.get("/api/admin/device-assets?limit=30")
    if code == 404:
        return _not_yet("/api/admin/device-assets")
    if code != 200:
        return FAIL, "device-assets 返回 %s" % code
    items = body.get("items") or []
    if not items:
        return FAIL, "库里没有资产，无法检验漂移结论"
    allowed = {"stable", "changed", "soc-conflict", "single", "unknown"}
    seen = {}
    worst = []
    for asset in items:
        asset_id = asset.get("id")
        code, drift = api.get("/api/admin/assets/%s/drift" % asset_id)
        if code == 404:
            return _not_yet("/api/admin/assets/{id}/drift")
        if code != 200:
            return FAIL, "drift(%s) 返回 %s：%s" % (
                asset_id[:8], code, json.dumps(drift, ensure_ascii=False)[:120])
        verdict = drift.get("verdict")
        if verdict not in allowed:
            return FAIL, "drift(%s) verdict=%r" % (asset_id[:8], verdict)
        seen[verdict] = seen.get(verdict, 0) + 1
        # changed 与 soc-conflict 都必须是「有据可依」的：前者要给出迁移，
        # 后者要给出两个以上不同的声明。空口结论比没有结论更糟。
        if verdict == "changed" and not (drift.get("transitions") or []):
            worst.append("%s 说 changed 却没有一次迁移" % asset_id[:8])
        if verdict == "soc-conflict" and len(drift.get("declaredSocs") or []) < 2:
            worst.append("%s 说 soc-conflict 却只有一个声明" % asset_id[:8])
        if verdict == "soc-conflict" and (drift.get("transitions") or []):
            worst.append("%s 说 soc-conflict 却同时报了核集迁移（两件事不能混）" % asset_id[:8])
        for capture in drift.get("captures") or []:
            if not capture.get("reportId"):
                worst.append("%s 的采集缺 reportId" % asset_id[:8])
    if worst:
        return FAIL, "；".join(worst[:3])
    parts = ["%s=%d" % (key, seen[key]) for key in sorted(seen)]
    return PASS, "%d 份资产：%s（changed 必须有迁移、soc-conflict 必须有 ≥2 个声明且无核集迁移）" % (
        len(items), "、".join(parts))


def check_13_core_families(api):
    """核集家族：跨资产核集重叠不许被当成造假，「共用 ARM part」必须能自我说明。"""
    code, body = api.get("/api/admin/core-families")
    if code == 404:
        return _not_yet("/api/admin/core-families")
    if code != 200:
        return FAIL, "core-families 返回 %s：%s" % (code, json.dumps(body, ensure_ascii=False)[:120])
    families = body.get("families") or []
    allowed = {"consistent", "shared-fleet", "shared-cores", "soc-drift", "spoof-campaign"}
    counts = {}
    bad = []
    for family in families:
        verdict = family.get("verdict")
        counts[verdict] = counts.get(verdict, 0) + 1
        if verdict not in allowed:
            bad.append("verdict=%r" % verdict)
            continue
        foreign = family.get("foreignSocs") or []
        # 告警档必须给出「为什么讲不通」：没有 foreign 声明的 campaign 是空口定罪。
        if verdict == "spoof-campaign" and not foreign:
            bad.append("%s 说 spoof-campaign 却没有讲不通的声明" % family.get("fingerprint"))
        if verdict in ("spoof-campaign", "soc-drift") and not family.get("verdictText"):
            bad.append("%s 缺结论文字" % family.get("fingerprint"))
        # 反过来：讲得通的共用核集不许被标成告警档。
        if verdict in ("shared-cores", "shared-fleet") and foreign:
            bad.append("%s 标成正常却带着讲不通的声明：%s" % (family.get("fingerprint"), foreign))
        for asset in family.get("assets") or []:
            if not asset.get("assetId"):
                bad.append("%s 的资产缺 id" % family.get("fingerprint"))
    if bad:
        return FAIL, "；".join(bad[:3])
    if not families:
        return FAIL, "家族为空（sampled=%s）" % body.get("sampledReports")
    parts = ["%s=%d" % (key, counts[key]) for key in sorted(counts)]
    return PASS, "%d 个核集家族（抽样 %s 份报告）：%s（告警档必须有讲不通的声明，正常档不许带）" % (
        len(families), body.get("sampledReports"), "、".join(parts))


def check_14_rom_review(api):
    """ROM 复核接口：自证矛盾必须被抓到，真机不许被误报。"""
    code, listing = api.get("/api/admin/reports?limit=6")
    if code != 200:
        return FAIL, "报告列表返回 %s" % code
    items = listing.get("items") or []
    if not items:
        return FAIL, "报告列表为空，无法抽样复核"
    allowed = {"plausible", "suspicious", "insufficient-baseline"}
    statuses = {"same-as-baseline", "differs-from-baseline", "contradicts-declared-hardware",
                "matches-another-hardware", "target-silent", "baseline-silent"}
    kinds = {"machine-constant", "rom-changeable", "emulator-signal"}
    bad = []
    seen_verdicts = {}
    checked = 0
    for item in items:
        rid = item.get("id")
        code, review = api.get("/api/admin/reports/%s/rom-review" % rid)
        if code == 404:
            return _not_yet("/api/admin/reports/{id}/rom-review")
        if code != 200:
            bad.append("%s 返回 %s" % (rid[:8], code))
            continue
        checked += 1
        verdict = review.get("verdict")
        seen_verdicts[verdict] = seen_verdicts.get(verdict, 0) + 1
        if verdict not in allowed:
            bad.append("%s verdict=%r" % (rid[:8], verdict))
        if not review.get("verdictText"):
            bad.append("%s 缺 verdictText" % rid[:8])
        if not review.get("summary") or verdict not in review.get("summary", ""):
            bad.append("%s 的 summary 与 verdict 不一致" % rid[:8])
        checks = review.get("checks") or []
        if not checks:
            bad.append("%s 没有任何通道对比" % rid[:8])
        high = []
        for check in checks:
            if check.get("status") not in statuses:
                bad.append("%s 状态 %r" % (rid[:8], check.get("status")))
            if check.get("kind") not in kinds:
                bad.append("%s 类别 %r" % (rid[:8], check.get("kind")))
            if check.get("severity") == "high":
                high.append(check["channel"])
                # 高危必须给出可复核的依据，不能只是一句「不一致」。
                if not check.get("advice"):
                    bad.append("%s 的 %s 报高危却没给依据" % (rid[:8], check.get("channel")))
        # 自证矛盾必须进高危：登记表说长不出的值，不能因为「与某台真机一致」被洗白。
        for check in checks:
            if check.get("status") == "contradicts-declared-hardware":
                if check.get("severity") != "high":
                    bad.append("%s 的自证矛盾 %s 没进高危" % (rid[:8], check.get("channel")))
                if verdict != "suspicious":
                    bad.append("%s 有自证矛盾却判 %s" % (rid[:8], verdict))
        if high and verdict != "suspicious":
            bad.append("%s 有高危通道却判 %s" % (rid[:8], verdict))
        if verdict == "suspicious" and not high:
            bad.append("%s 判 suspicious 却没有任何高危通道" % rid[:8])
    if bad:
        return FAIL, "；".join(bad[:3])
    parts = ["%s=%d" % (key, seen_verdicts[key]) for key in sorted(seen_verdicts)]
    return PASS, "抽样 %d 份报告：%s（自证矛盾必须进高危且判 suspicious；summary 必须与 verdict 一致）" % (
        checked, "、".join(parts))


# ---------------------------------------------------------------- probe

def _keys(obj):
    if isinstance(obj, dict):
        return "、".join(obj.keys())
    return "<%s>" % type(obj).__name__


def run_probe(api):
    lines = []

    def emit(text=""):
        lines.append(text)
        print(text)

    emit("探测目标 %s（全部 GET，不写库）" % api.base)
    first_id = None
    for path in ("/readyz",
                 "/api/admin/reports?limit=1",
                 "/api/admin/device-clusters",
                 "/api/admin/report-mutations?limit=1",
                 "/api/admin/model-expectations"):
        code, body = api.get(path)
        emit("")
        emit("GET %s -> %s" % (path, code))
        if not isinstance(body, dict):
            emit("  响应：%s" % (body,))
            continue
        if "_raw" in body:
            emit("  非 JSON 响应：%s" % body["_raw"][:120])
            continue
        emit("  顶层键：%s" % _keys(body))
        if "error" in body:
            emit("  error=%s（接口未上线或参数不合法）" % body.get("error"))
        for key in ("archive", "score"):
            if isinstance(body.get(key), dict):
                emit("  %s 键：%s" % (key, _keys(body[key])))
        items = body.get("items")
        if isinstance(items, list) and items and isinstance(items[0], dict):
            emit("  items[0] 键：%s" % _keys(items[0]))
            report = items[0].get("report")
            if isinstance(report, dict):
                emit("  items[0].report 键：%s" % _keys(report))
            if path.startswith("/api/admin/reports?"):
                first_id = items[0].get("id")
        clusters = body.get("clusters")
        if isinstance(clusters, list) and clusters and isinstance(clusters[0], dict):
            emit("  clusters[0] 键：%s" % _keys(clusters[0]))
            gaps = clusters[0].get("gaps")
            if isinstance(gaps, list) and gaps and isinstance(gaps[0], dict):
                emit("  clusters[0].gaps[0] 键：%s" % _keys(gaps[0]))
            exp = clusters[0].get("expectations")
            if isinstance(exp, list) and exp and isinstance(exp[0], dict):
                emit("  clusters[0].expectations[0] 键：%s" % _keys(exp[0]))

    if first_id:
        path = "/api/admin/reports/%s/device-profile" % first_id
        code, body = api.get(path)
        emit("")
        emit("GET /api/admin/reports/{id}/device-profile -> %s（id=%s）" % (code, first_id))
        if isinstance(body, dict):
            emit("  顶层键：%s" % _keys(body))
            score = body.get("score")
            if isinstance(score, dict):
                emit("  score 键：%s" % _keys(score))
                emit("  score.version=%r band=%r value=%r undecidedReasons=%r"
                     % (score.get("version"), score.get("band"), score.get("value"), score.get("undecidedReasons")))
    return lines


# ---------------------------------------------------------------- 主流程

def run(args):
    env = load_env(ENV_FILE)
    token = (args.token or env.get("ADMIN_TOKEN") or "").strip()
    if not token:
        raise Bail("没有 ADMIN_TOKEN：backend/.env 里没写，也没传 --token。")
    base = args.base or "http://%s:%s" % (env.get("LAN_BIND") or "127.0.0.1", env.get("LAN_PORT") or "8080")
    api = Api(base, token, timeout=args.timeout)

    # 先握手：地址写错在这里快速失败，不进任何一条判据。
    code, ready = api.get("/readyz")
    if code != 200:
        raise Bail("/readyz 返回 %s：%s。服务没起来、不是这个端口，或工具有问题。"
                   % (code, json.dumps(ready, ensure_ascii=False)[:200]))
    if args.probe:
        run_probe(api)
        return 0

    if args.rebuild:
        api.timeout = 180.0
        code, body = api.post("/api/admin/device-clusters/rebuild", {})
        if code != 200:
            raise Bail("POST /api/admin/device-clusters/rebuild 返回 %s：%s"
                       % (code, json.dumps(body, ensure_ascii=False)[:200]))
        print("已重算硬件簇：%s" % json.dumps(body, ensure_ascii=False, sort_keys=True))
        print("")

    items, active, total = fetch_reports(api)
    if active is None:
        active = total if total is not None else len(items)

    rows = []
    state, evidence, clusters = check_1_cluster_membership(api, items, active)
    rows.append({"id": 1, "title": "归属/声明/硬件簇三问", "state": state, "evidence": evidence})

    state, evidence, _ = check_2_score_recomputable(api, items, active, args.sample)
    rows.append({"id": 2, "title": "分数可复算", "state": state, "evidence": evidence})

    state, evidence = check_3_field_set_gate(api, items, active)
    rows.append({"id": 3, "title": "fs<24 → insufficient", "state": state, "evidence": evidence})

    if not clusters:
        # 第 1 条拿不到簇时这里补一次；拿到了就不再请求第二次。
        code, body = api.get("/api/admin/device-clusters")
        clusters = (body.get("clusters") or []) if code == 200 else []

    state, evidence = check_4_reference_fingerprints(api)
    rows.append({"id": 4, "title": "参考指纹全是 origin=real", "state": state, "evidence": evidence})

    state, evidence = check_5_gap_queue(clusters)
    rows.append({"id": 5, "title": "缺口队列三通道无人工补齐", "state": state, "evidence": evidence})

    state, evidence = check_6_paging(api)
    rows.append({"id": 6, "title": "30/50/100 翻页与计数", "state": state, "evidence": evidence})

    state, evidence, ledger_facts = check_7_archive_and_ledger(api, active)
    rows.append({"id": 7, "title": "归档 sha256 与删除台账", "state": state, "evidence": evidence})

    # v1.5 四条 + v2.0 切片：接口未上线时是 PENDING 而不是 PASS——「今天证不了」和「今天过了」必须分开。
    state, evidence = check_8_report_compare(api, items)
    rows.append({"id": 8, "title": "报告对比（可比性先说清）", "state": state, "evidence": evidence})

    state, evidence = check_9_authenticity(api, items, args.sample)
    rows.append({"id": 9, "title": "真伪轴 authenticity", "state": state, "evidence": evidence})

    state, evidence = check_10_evidence_signature(api, items)
    rows.append({"id": 10, "title": "证据包签名与公钥", "state": state, "evidence": evidence})

    state, evidence = check_11_channel_coverage(api)
    rows.append({"id": 11, "title": "通道覆盖矩阵", "state": state, "evidence": evidence})

    # 第 12/13 条（v2.0 第一项的切片）：同资产内的硬件漂移、跨资产的核集家族。
    state, evidence = check_12_asset_drift(api)
    rows.append({"id": 12, "title": "资产漂移（核集 vs 说法）", "state": state, "evidence": evidence})

    state, evidence = check_13_core_families(api)
    rows.append({"id": 13, "title": "核集家族（跨资产）", "state": state, "evidence": evidence})

    # 第 14 条（v2.0 配套）：给智能体读的 ROM 复核接口。
    state, evidence = check_14_rom_review(api)
    rows.append({"id": 14, "title": "ROM 复核接口（智能体）", "state": state, "evidence": evidence})

    notes = []
    notes.append("第 1 条用的是「计数等价」判据：GET /api/admin/device-clusters 不返回 report_id，"
                 "逐条 report→cluster 映射在只读接口上取不到，所以用「簇的 real+forge+unknown 之和 == 活跃报告数」代替。")
    if ledger_facts.get("ledgerRows"):
        notes.append("第 7 条的追加观察：%d 行台账只涉及 %d 个 report id，当前 trashed=%s。"
                     "脚本按约定只判「台账非空 + 快照 sha256 通过」，没有拿 §七 点名的 7 份 id 去逐一对账——"
                     "那些 id 不出现在任何接口响应里。"
                     % (ledger_facts["ledgerRows"], ledger_facts["ledgerReportIds"],
                        (ready.get("archive") or {}).get("trashed")))

    counts = {PASS: 0, FAIL: 0, NA: 0, PENDING: 0}
    for row in rows:
        counts[row["state"]] += 1
    # v1（1–7）、v1.5（8–11）、v2.0 切片（12+）分开报：
    # 合并成一个数字会让「新功能还没上线」看起来像「v1 退步了」。
    def _tally(low, high):
        local = {PASS: 0, FAIL: 0, NA: 0, PENDING: 0}
        for row in rows:
            if low <= row["id"] <= high:
                local[row["state"]] += 1
        return local

    tally_v1 = _tally(1, 7)
    tally_v15 = _tally(8, 11)
    tally_v2 = _tally(12, 999)
    line_v1 = "v1: %d PASS / %d FAIL / %d N/A / %d PENDING" % (
        tally_v1[PASS], tally_v1[FAIL], tally_v1[NA], tally_v1[PENDING])
    line_v15 = "v1.5: %d PASS / %d FAIL / %d N/A / %d PENDING" % (
        tally_v15[PASS], tally_v15[FAIL], tally_v15[NA], tally_v15[PENDING])
    line_v2 = "v2.0 切片: %d PASS / %d FAIL" % (tally_v2[PASS], tally_v2[FAIL])
    summary = line_v1 + "；" + line_v15 + "；" + line_v2
    exit_code = 1 if counts[FAIL] else 0

    if args.json:
        payload = {
            "base": api.base,
            "readyz": ready,
            "reports": {"active": active, "total": total, "listed": len(items)},
            "items": rows,
            "notes": notes,
            "summary": {
                "pass": counts[PASS], "fail": counts[FAIL],
                "na": counts[NA], "pending": counts[PENDING],
                "line": summary, "exitCode": exit_code,
            },
            "http": {"requests": api.requests, "retries429": api.retries},
            "generatedAt": time.strftime("%Y-%m-%dT%H:%M:%S%z"),
        }
        print(json.dumps(payload, ensure_ascii=False, indent=2))
        return exit_code

    print("SigMark v1 验收 · %s · 令牌来自 %s" % (api.base, "backend/.env:ADMIN_TOKEN"))
    print("活跃报告 %d 份 / total %d · 字段集 %s · 规则 %s"
          % (active, total if total is not None else active,
             ready.get("fieldSet"), ready.get("profileVersion")))
    print("")
    print(render_table(rows))
    print("")
    for note in notes:
        print("备注：%s" % note)
    if notes:
        print("")
    print("实际 GET/POST %d 次，429 退避重试 %d 次。" % (api.requests, api.retries))
    print(summary)
    return exit_code


def main(argv=None):
    try:
        sys.stdout.reconfigure(encoding="utf-8")
    except Exception:
        pass
    parser = argparse.ArgumentParser(
        description="SigMark v1 验收（只读）：逐条输出 PASS/FAIL/N/A/PENDING。",
        formatter_class=argparse.RawDescriptionHelpFormatter,
        epilog="退出码 0 = 无 FAIL；1 = 至少一条 FAIL；2 = 脚本跑不起来（连不上/缺配置）。",
    )
    parser.add_argument("--base", help="服务地址，默认 http://<LAN_BIND>:<LAN_PORT>")
    parser.add_argument("--token", help="ADMIN_TOKEN，默认取 backend/.env")
    parser.add_argument("--json", action="store_true", help="输出机器可读 JSON")
    parser.add_argument("--probe", action="store_true", help="只打印各接口的真实顶层键")
    parser.add_argument("--rebuild", action="store_true", help="先 POST 重算硬件簇（唯一写操作）")
    parser.add_argument("--sample", type=int, default=0,
                        help="device-profile 抽样份数，默认 0 = 全部（上限 %d）" % SAMPLE_CAP)
    parser.add_argument("--timeout", type=float, default=20.0, help="单请求超时秒数，默认 20")
    args = parser.parse_args(argv)
    if args.sample < 0:
        parser.error("--sample 不能是负数")
    if args.sample > SAMPLE_CAP:
        args.sample = SAMPLE_CAP
    try:
        return run(args)
    except Bail as err:
        print("验收脚本没能开始：%s" % err, file=sys.stderr)
        return 2
    except KeyboardInterrupt:
        print("已中断（未写任何数据）。", file=sys.stderr)
        return 2


if __name__ == "__main__":
    sys.exit(main())
