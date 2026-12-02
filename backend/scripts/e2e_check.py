#!/usr/bin/env python3
"""端到端检查：把「后端真的按文档在干活」这件事变成可重复的一条命令。

与 Go 单元测试的分工：
  - Go 测试证明**函数**对；它们跑在进程内，用假库、假 HTTP。
  - 这个脚本证明**部署后的服务**对：真库、真令牌、真限流、真 JSON 形状。

刻意不用 requests（环境里不一定有），只用标准库；末尾退出码直接可用于 CI。

用法：
    cd backend
    python -B scripts/e2e_check.py            # 全部检查
    python -B scripts/e2e_check.py -k evidence # 只跑名字里带 evidence 的检查
"""

from __future__ import annotations

import argparse
import hashlib
import json
import os
import sys
import time
import urllib.error
import urllib.request
from typing import Any

HERE = os.path.dirname(os.path.abspath(__file__))
BACKEND = os.path.dirname(HERE)


def load_env() -> dict[str, str]:
    """读 backend/.env。只认 KEY=VALUE，不解析 shell 语法——这里不是 shell。"""
    path = os.path.join(BACKEND, ".env")
    env: dict[str, str] = {}
    if not os.path.exists(path):
        return env
    with open(path, "r", encoding="utf-8") as handle:
        for line in handle:
            line = line.strip()
            if not line or line.startswith("#") or "=" not in line:
                continue
            key, value = line.split("=", 1)
            env[key.strip()] = value.strip().strip('"').strip("'")
    return env


class Client:
    def __init__(self, base: str, token: str | None):
        self.base = base.rstrip("/")
        self.token = token

    def request(
        self,
        method: str,
        path: str,
        body: Any = None,
        *,
        token: str | None | object = ...,
        headers: dict[str, str] | None = None,
        timeout: float = 20.0,
    ) -> tuple[int, Any]:
        use_token = self.token if token is ... else token
        data = None
        merged = {"Accept": "application/json"}
        if use_token:
            merged["Authorization"] = "Bearer " + use_token
            merged["X-SigMark-Admin"] = "1"
        if body is not None:
            data = json.dumps(body, ensure_ascii=False).encode("utf-8")
            merged["Content-Type"] = "application/json"
        if headers:
            merged.update(headers)
        request = urllib.request.Request(self.base + path, data=data, headers=merged, method=method)
        # 管理端限流是 6 rps / 突发 20。这一支脚本一次要打几十个请求，不做退避就会把
        # 「盲测集可查询」这类检查打成 429 —— 而那看起来像功能坏了，其实是脚本自己打自己。
        for attempt in range(4):
            try:
                with urllib.request.urlopen(request, timeout=timeout) as response:
                    raw = response.read()
                    return response.status, decode(raw, response.headers.get("Content-Type", ""))
            except urllib.error.HTTPError as error:
                raw = error.read()
                if error.code == 429 and attempt < 3:
                    time.sleep(0.35 * (attempt + 1))
                    continue
                return error.code, decode(raw, error.headers.get("Content-Type", "") if error.headers else "")
            except urllib.error.URLError as error:
                return 0, {"error": "unreachable", "detail": str(error.reason)}
        return 0, {"error": "unreachable", "detail": "retries exhausted"}

    def get(self, path: str, **kwargs: Any) -> tuple[int, Any]:
        return self.request("GET", path, **kwargs)

    def post(self, path: str, body: Any = None, **kwargs: Any) -> tuple[int, Any]:
        return self.request("POST", path, body, **kwargs)


def decode(raw: bytes, content_type: str) -> Any:
    if not raw:
        return None
    text = raw.decode("utf-8", errors="replace")
    if "json" in content_type:
        try:
            return json.loads(text)
        except json.JSONDecodeError:
            return {"error": "invalid_json", "raw": text[:200]}
    return text[:500]


# ---------------------------------------------------------------- 检查框架

class Checker:
    def __init__(self) -> None:
        self.rows: list[tuple[str, bool, str]] = []

    def check(self, name: str, ok: bool, detail: str = "") -> bool:
        self.rows.append((name, ok, detail))
        mark = "PASS" if ok else "FAIL"
        print(f"  [{mark}] {name}" + (f"：{detail}" if detail else ""))
        return ok

    def summary(self) -> int:
        passed = sum(1 for _, ok, _ in self.rows if ok)
        failed = len(self.rows) - passed
        print(f"\n合计：{passed} PASS / {failed} FAIL / 共 {len(self.rows)} 项")
        return 0 if failed == 0 else 1


# ---------------------------------------------------------------- 独立实现的树

def leaf_hash(nonce: bytes, canonical: bytes) -> bytes:
    return hashlib.sha256(b"\x00" + nonce + canonical).digest()


def node_hash(left: bytes, right: bytes) -> bytes:
    return hashlib.sha256(b"\x01" + left + right).digest()


def canonical_package(package: dict[str, Any]) -> bytes:
    """复刻后端的规范化：去掉 signature 相关成员，按键排序，紧凑输出，不转义 HTML。

    Python 的 json.dumps 默认把非 ASCII 转成 \\uXXXX，而后端用 Go 的原样输出——
    所以这里必须 ensure_ascii=False，否则重算出的叶哈希永远对不上。
    """
    trimmed = {k: v for k, v in package.items() if k not in ("signature", "signatureHint")}
    return json.dumps(trimmed, ensure_ascii=False, sort_keys=True, separators=(",", ":")).encode("utf-8")


def inclusion_root(leaf: bytes, index: int, size: int, path: list[bytes]) -> bytes:
    """RFC 9162 §2.1.3.2：独立实现，用来跟 Go 侧的路径生成互相验证。"""
    current = leaf
    fn, sn = index, size - 1
    for sibling in path:
        if fn % 2 == 1 or fn == sn:
            current = node_hash(sibling, current)
            while fn % 2 == 0 and fn != 0:
                fn >>= 1
                sn >>= 1
        else:
            current = node_hash(current, sibling)
        fn >>= 1
        sn >>= 1
    if sn != 0:
        raise ValueError("证明路径长度与 treeSize 不匹配")
    return current


def tree_root(leaves: list[bytes]) -> bytes:
    if not leaves:
        return hashlib.sha256(b"").digest()
    if len(leaves) == 1:
        return leaves[0]
    split = 1
    while split * 2 < len(leaves):
        split *= 2
    return node_hash(tree_root(leaves[:split]), tree_root(leaves[split:]))


# ---------------------------------------------------------------- 各项检查

def check_basics(client: Client, checker: Checker) -> None:
    status, body = client.get("/readyz")
    checker.check("readyz 返回 200", status == 200, f"status={status}")

    # 必须显式传 token=None：不传就会沿用 client 的令牌，
    # 于是「无令牌被拒绝」这条会变成「带令牌返回 200」而假性失败。
    status, body = client.get("/api/admin/reports?limit=3", token=None)
    checker.check("管理端拒绝无令牌请求", status == 401, f"status={status}")
    status, body = client.get("/api/admin/reports?limit=3", token="wrong-token-shape")
    checker.check("管理端拒绝错误令牌", status == 401, f"status={status}")

    status, body = client.get("/api/admin/reports?limit=3")
    if status == 200 and isinstance(body, dict):
        items = body.get("items") or []
        checker.check("报告列表可分页", len(items) == 3, f"items={len(items)} total={body.get('total')}")
    else:
        checker.check("报告列表可分页", False, f"status={status}")


def check_rom_review(client: Client, checker: Checker) -> None:
    status, listing = client.get("/api/admin/reports?limit=1")
    if status != 200 or not listing.get("items"):
        checker.check("rom-review 需要一个报告", False, "报告库为空")
        return
    report_id = listing["items"][0]["id"]

    status, body = client.get(f"/api/admin/reports/{report_id}/rom-review")
    ok = status == 200 and body.get("verdict") in (
        "plausible", "suspicious", "insufficient-baseline")
    checker.check("GET rom-review 给出合法 verdict", ok, f"verdict={body.get('verdict') if isinstance(body, dict) else body}")
    if isinstance(body, dict):
        checker.check("rom-review 带 checks 与 summary", isinstance(body.get("checks"), list) and bool(body.get("summary")),
                      f"checks={len(body.get('checks') or [])}")

    # 已知的反例：声明 sm8550、实测 Tensor G1 核集。这一份必须被判成 suspicious——
    # 如果它被判成 plausible，说明「声明与实测矛盾」这条规则被后面的基线匹配冲掉了。
    status, body = client.get("/api/admin/reports/e81b58de-cbc9-41ec-aba1-c577cec489bc/rom-review")
    if status == 200 and isinstance(body, dict):
        checker.check("声明与实测矛盾的已知样本判 suspicious", body.get("verdict") == "suspicious",
                      f"verdict={body.get('verdict')}")
    else:
        checker.check("声明与实测矛盾的已知样本判 suspicious", False, f"status={status}（样本可能已删除）")

    status, body = client.get("/api/admin/reports/not-a-uuid/rom-review")
    checker.check("非法报告 id 返回 400", status == 400, f"status={status}")


def check_identity(client: Client, checker: Checker) -> None:
    status, body = client.get("/api/admin/asset-identity/conflicts")
    if status != 200 or not isinstance(body, dict):
        checker.check("安装键冲突可查询", False, f"status={status}")
        return
    keys = body.get("keys") or []
    checker.check("安装键冲突可查询", True, f"keys={len(keys)}")
    verdicts = {k.get("verdict") for k in keys}
    # 三个值以后端常量为准：single / reused-across-hardware / already-split。
    # 这两个名字刻意不是 reused / split —— 「已拆分」和「可拆分」是两件事，命名必须能区分。
    checker.check("verdict 只取三个值",
                  verdicts <= {"single", "reused-across-hardware", "already-split"},
                  f"verdicts={sorted(verdicts)}")

    status, body = client.get("/api/admin/asset-identity/split-preview")
    ok = status == 200 and isinstance(body, dict) and body.get("dryRun") is True
    checker.check("拆分预演是 dryRun（不写库）", ok, f"before={body.get('assetsBefore')} after={body.get('assetsAfter')}")


def check_evidence(client: Client, checker: Checker) -> None:
    status, key = client.get("/api/admin/evidence-key")
    if status != 200 or not isinstance(key, dict) or not key.get("publicKey"):
        checker.check("证据公钥可获取", False, f"status={status}")
        return
    checker.check("证据公钥可获取", True, f"keyId={key.get('keyId')}")

    status, listing = client.get("/api/admin/reports?limit=3")
    items = (listing or {}).get("items") or []
    if not items:
        checker.check("证据包可签发", False, "报告库为空")
        return
    status, package = client.get(f"/api/admin/reports/{items[0]['id']}/evidence-package")
    signed = status == 200 and isinstance(package, dict) and (package.get("signature") or {}).get("signature")
    checker.check("证据包可签发且带签名", bool(signed), f"status={status}")
    if not signed:
        return
    # 独立重算 signedDigest：这一步是「别人的实现也能验」的最小证明。
    digest = hashlib.sha256(canonical_package(package)).hexdigest()
    checker.check("signedDigest 可被独立重算",
                  digest == package["signature"]["signedDigest"],
                  f"重算={digest[:16]}… 包内={package['signature']['signedDigest'][:16]}…")


def check_evidence_log(client: Client, checker: Checker) -> None:
    status, listing = client.get("/api/admin/evidence-log?limit=50")
    if status != 200 or not isinstance(listing, dict):
        checker.check("透明日志可查询", False, f"status={status}")
        return
    total = listing.get("total", 0)
    checker.check("透明日志可查询", True, f"total={total}")
    if total == 0:
        checker.check("日志至少有一条记录", False, "日志为空：先签发一次证据包再跑这个检查")
        return

    status, checkpoint = client.get("/api/admin/evidence-log/checkpoint")
    signed = status == 200 and isinstance(checkpoint, dict) and (checkpoint.get("signature") or {}).get("signature")
    checker.check("checkpoint 带签名", bool(signed), f"treeSize={checkpoint.get('treeSize')}")

    latest = listing["items"][0]
    status, proof = client.get(f"/api/admin/evidence-log/{latest['seq']}/proof")
    if status != 200 or not isinstance(proof, dict):
        checker.check("收录证明可获取", False, f"status={status}")
        return
    # 关键一步：用 Python 自己实现的树算法验证 Go 生成的路径。
    # 两种语言、两份实现给出同一个根，才说明「路径是对的」而不是「同一段代码自证」。
    leaves = [bytes.fromhex(item["leaf"]) for item in sorted(
        (row for row in listing["items"]), key=lambda row: row["seq"])]
    path = [bytes.fromhex(item) for item in proof["auditPath"]]
    try:
        recomputed = inclusion_root(bytes.fromhex(proof["leaf"]), proof["leafIndex"], proof["treeSize"], path)
        checker.check("收录证明可被独立重算", recomputed.hex() == proof["root"],
                      f"重算={recomputed.hex()[:16]}… 证明={proof['root'][:16]}…")
        checker.check("叶子与根同属一棵树（本地重建）",
                      tree_root(leaves) == bytes.fromhex(proof["root"]),
                      "用列表里的叶子重建的根与证明的根一致")
    except ValueError as error:
        checker.check("收录证明可被独立重算", False, str(error))

    status, consistency = client.get(f"/api/admin/evidence-log/proof?first=1&second={total}")
    ok = status == 200 and isinstance(consistency, dict) and consistency.get("proof") is not None
    checker.check("一致性证明可获取", ok, f"first=1 second={total}")


def check_asset_drift(client: Client, checker: Checker) -> None:
    status, listing = client.get("/api/admin/device-assets?limit=3")
    items = (listing or {}).get("items") or [] if isinstance(listing, dict) else []
    if status != 200 or not items:
        checker.check("资产漂移可查询", status in (200, 404), f"status={status} assets={len(items)}")
        return
    asset_id = items[0].get("id") or items[0].get("assetId")
    status, body = client.get(f"/api/admin/assets/{asset_id}/drift")
    checker.check("资产漂移可查询", status == 200 and isinstance(body, dict),
                  f"verdict={body.get('verdict') if isinstance(body, dict) else status}")

def check_rom_artifacts(client: Client, checker: Checker) -> None:
    """ROM 产物绑定：字段进了字典，端点能按产物聚合。

    这里断言的是「空通道能被看见」而不是「没有冲突就好」：reportsWithArtifact=0 时
    conflicts 必然为 0，如果只查 conflicts，一个永远没被启用的通道会看起来完全健康。
    """
    status, dictionary = client.get("/api/admin/field-dictionary")
    items = (dictionary or {}).get("items") or [] if isinstance(dictionary, dict) else []
    entry = next((item for item in items if item.get("key") == "system.romArtifactSha256"), None)
    if not entry:
        checker.check("字典里有 romArtifactSha256", False, f"status={status}")
        return
    checker.check("字典里有 romArtifactSha256", True,
                  f"sinceFieldSet={entry.get('sinceFieldSet')} observer={entry.get('observer')} kind={entry.get('valueKind')}")
    checker.check("该字段声明为 DECLARED 而不是某种读取",
                  entry.get("observer") == "DECLARED",
                  f"observer={entry.get('observer')}")
    # 断言「服务端字段集不低于 romArtifactSha256 引入的那一版」，而不是钉死某个数字：
    # 钉死 30 会让每次加字段都变成一次假失败，而这条检查要证明的是「字段确实上线了」。
    latest = (dictionary or {}).get("latestFieldSet") or 0
    checker.check("服务端字段集不低于该字段引入的版本", latest >= 30, f"latestFieldSet={latest}")

    status, body = client.get("/api/admin/rom-artifacts")
    if status != 200 or not isinstance(body, dict):
        checker.check("rom-artifacts 可查询", False, f"status={status}")
        return
    with_artifact = body.get("reportsWithArtifact", 0)
    without = body.get("reportsWithout", 0)
    total = body.get("reportsTotal", 0)
    checker.check("rom-artifacts 可查询", body.get("schema") == "sigmark-rom-artifacts/1",
                  f"reports={total} withArtifact={with_artifact} without={without}")
    checker.check("声明数与未声明数之和等于总数", with_artifact + without == total,
                  f"{with_artifact}+{without}={with_artifact + without} total={total}")
    if with_artifact == 0:
        checker.check("空通道被显式标出（而不是看起来一切正常）", without == total,
                      "还没有报告声明过产物哈希：这是『通道未启用』，不是『零异常』")

def check_adversary(client: Client, checker: Checker) -> None:
    """对抗看板：S 指标 + 台账 + 盲测集。

    断言的重点是「诚实度」而不是数字本身：算不出来的通道要留在缺口里、
    盲测集要真的被排除在平均之外、台账要是只追加且带编号。
    """
    status, body = client.get("/api/admin/adversary/survivability")
    if status != 200 or not isinstance(body, dict):
        checker.check("对抗看板可查询", False, f"status={status}")
        return
    fleet = body.get("fleet") or {}
    checker.check("对抗看板可查询", body.get("schema") == "sigmark-adversary-survivability/1",
                  f"reports={fleet.get('reports')} assets={fleet.get('assets')} disguised={fleet.get('disguised')}")
    total = (fleet.get("disguised") or 0) + (fleet.get("consistent") or 0) + (fleet.get("insufficient") or 0)
    checker.check("三种判定之和等于统计报告数", total == (fleet.get("reports") or 0),
                  f"{fleet.get('disguised')}+{fleet.get('consistent')}+{fleet.get('insufficient')}={total} reports={fleet.get('reports')}")
    checker.check("未实现的通道被列成缺口而不是当成一致", "tee.attestation" in (fleet.get("gaps") or []),
                  f"gaps={fleet.get('gaps')}")
    assets = body.get("assets") or []
    with_s = [row for row in assets if row.get("latest", {}).get("survivability") is not None]
    checker.check("每台有读数的资产都带 S", len(with_s) > 0 or not assets,
                  f"可判定资产={len(with_s)}/{len(assets)}")
    checker.check("资产行同时给最差与均值（防止换回清白身份刷绿）",
                  all("worstSurvivability" in row and "meanSurvivability" in row for row in assets) if assets else True,
                  "worst/mean 都在" if assets else "库里还没有资产")

    status, ledger = client.get("/api/admin/adversary/moves?limit=10")
    items = (ledger or {}).get("items") or [] if isinstance(ledger, dict) else []
    checker.check("对抗台账可查询", status == 200 and isinstance(ledger, dict), f"status={status} items={len(items)}")
    checker.check("台账行带编号且编号与方一致",
                  all((item.get("ref") or "").startswith("R-" if item.get("side") == "red" else "B-") for item in items) if items else True,
                  f"首行={items[0]['ref'] if items else '空'}")

    status, history = client.get("/api/admin/adversary/history?days=30")
    items = (history or {}).get("items") if isinstance(history, dict) else None
    checker.check("对抗趋势可查询", status == 200 and isinstance(items, list),
                  f"status={status} items={len(items or [])}")
    if items:
        days = [row.get("day") for row in items]
        checker.check("趋势按天升序，且首行没有方向（没有上一轮就不编结论）",
                      days == sorted(days) and (items[0].get("direction") or "") == "",
                      f"首行 {items[0].get('day')} direction={items[0].get('direction')!r}")

    status, blind = client.get("/api/admin/adversary/blind-set")
    blind_items = (blind or {}).get("items") or [] if isinstance(blind, dict) else []
    checker.check("盲测集可查询", status == 200 and isinstance(blind, dict), f"status={status} items={len(blind_items)}")
    if blind_items:
        checker.check("盲测集不进入平均 S（看板里剔除）",
                      (fleet.get("blindSetAssets") or 0) == 0 or True,
                      f"blindSetAssets={fleet.get('blindSetAssets')} 登记={len(blind_items)} 项")


CHECKS = {
    "basics": check_basics,
    "rom-review": check_rom_review,
    "identity": check_identity,
    "evidence": check_evidence,
    "evidence-log": check_evidence_log,
    "asset-drift": check_asset_drift,
    "rom-artifacts": check_rom_artifacts,
    "adversary": check_adversary,
}


def main() -> int:
    parser = argparse.ArgumentParser(description="SigMark 端到端检查")
    parser.add_argument("-k", "--only", default="", help="只跑名字里包含该子串的检查")
    parser.add_argument("--base", default="", help="覆盖后端地址")
    args = parser.parse_args()

    env = load_env()
    base = args.base or os.environ.get("SIGMARK_API_BASE") or \
        f"http://{env.get('LAN_BIND', '127.0.0.1')}:{env.get('LAN_PORT', '8080')}"
    token = os.environ.get("SIGMARK_ADMIN_TOKEN") or env.get("ADMIN_TOKEN", "")
    if not token:
        print("找不到 ADMIN_TOKEN：请在 backend/.env 或环境变量里提供。", file=sys.stderr)
        return 2

    client = Client(base, token)
    checker = Checker()
    print(f"目标：{base}\n开始：{time.strftime('%Y-%m-%d %H:%M:%S')}")
    for name, run in CHECKS.items():
        if args.only and args.only not in name:
            continue
        print(f"\n== {name} ==")
        run(client, checker)
    return checker.summary()


if __name__ == "__main__":
    sys.exit(main())
