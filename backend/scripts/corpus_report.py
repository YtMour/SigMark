#!/usr/bin/env python3
"""L3 语料报告：把服务端全部报告过一遍判定链，按通道拆成语料表。

ROADMAP L3 的验收是「每条通道各 ≥30 份独立真机样本；误报率可量化」。误报率的前提
是先有语料：每份报告一行，列是五个证据通道的命中态 + 三轴分 + 档位 + cap。这张表
也是「阈值改动有数据依据」的查询面——改阈值之前先在这张表上看分布。

用法：
    python corpus_report.py --server http://host:port --token <ADMIN_TOKEN> \
        [--out output/corpus.csv] [--limit 1000]

通道到列的映射（与判定链的标签/扣分码对齐，不另造一套名字）：
    decl      声明一致性     labels identity_conflict / hardware_declaration_conflict
    vbuild    虚拟构建       label virtual_build_markers + cap STRUCTURAL/DECISIVE_VIRTUAL_BUILD
    selinux   SELinux 政策   label selinux_permissive
    attestation 认证链/ROM   label rom_verification（hit 与 insufficient 分开记：读不到不是没命中）
    behavior  行为风险轴     轴分（无扣分 = 100 满）
真机/非真机的区分靠 model+brand 列人工认，脚本不猜。
"""
import argparse
import csv
import json
import sys
import urllib.error
import urllib.request

LABELS = [
    "identity_conflict", "hardware_declaration_conflict",
    "virtual_build_markers", "selinux_permissive", "rom_verification",
]


def get(url: str, token: str, retries: int = 6):
    import time
    for attempt in range(retries):
        req = urllib.request.Request(url, headers={"Authorization": "Bearer " + token})
        try:
            with urllib.request.urlopen(req, timeout=30) as resp:
                return json.loads(resp.read().decode("utf-8"))
        except urllib.error.HTTPError as exc:
            # 27 份报告连打 device-profile 撞了一次 429：语料工具是长跑，退避比崩掉好
            if exc.code == 429 and attempt < retries - 1:
                time.sleep(2 + attempt * 3)
                continue
            raise
    raise RuntimeError("unreachable")


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--server", required=True)
    ap.add_argument("--token", required=True)
    ap.add_argument("--out", default="output/corpus.csv")
    ap.add_argument("--limit", type=int, default=1000)
    args = ap.parse_args()

    reports = []
    offset = 0
    while len(reports) < args.limit:
        page = get(f"{args.server}/api/admin/reports?limit=200&offset={offset}", args.token)
        items = page.get("items") or []
        reports.extend(items)
        if not page.get("nextCursor") or not items:
            break
        offset = int(page["nextCursor"])
    print(f"reports: {len(reports)}")
    rows = []
    for item in reports:
        rid = item.get("id") or item.get("reportId")
        if not rid:
            continue
        body = item.get("report") or {}
        try:
            profile = get(f"{args.server}/api/admin/reports/{rid}/device-profile", args.token)
        except Exception as exc:  # 语料表里留一行坏行，比整表崩掉好
            print(f"  profile failed {rid}: {exc}", file=sys.stderr)
            rows.append({"reportId": rid, "error": str(exc)[:120]})
            continue
        score = profile.get("score") or {}
        labels = {l.get("code"): l.get("state") for l in (profile.get("labels") or [])}
        axes = {}
        for axis in (score.get("axes") or []):
            axes[axis.get("code") or axis.get("name")] = axis.get("value")
        caps = [c.get("code") for c in (score.get("caps") or [])]
        rows.append({
            "reportId": rid,
            "model": body.get("model"),
            "brand": body.get("brand"),
            "capturedAt": body.get("capturedAtEpochMs"),
            "fieldSet": body.get("fieldSetVersion"),
            "band": score.get("band"),
            "value": score.get("value"),
            "coverage": score.get("coverage"),
            "caps": "|".join(c for c in caps if c),
            "identity_conflict": labels.get("identity_conflict"),
            "hardware_declaration_conflict": labels.get("hardware_declaration_conflict"),
            "virtual_build_markers": labels.get("virtual_build_markers"),
            "selinux_permissive": labels.get("selinux_permissive"),
            "rom_verification": labels.get("rom_verification"),
            "axis_decl": axes.get("decl"),
            "axis_behavior": axes.get("behavior"),
            "axis_authenticity": axes.get("authenticity"),
        })

    cols = list(rows[0].keys()) if rows else ["reportId"]
    for row in rows:
        for key in row:
            if key not in cols:
                cols.append(key)
    with open(args.out, "w", newline="", encoding="utf-8") as fh:
        writer = csv.DictWriter(fh, fieldnames=cols)
        writer.writeheader()
        writer.writerows(rows)
    print(f"written {args.out} ({len(rows)} rows)")

    # 汇总：通道命中分布 + 档位分布 + 设备分布。误报率的可量化面就在这一段。
    from collections import Counter
    ok = [r for r in rows if "error" not in r]
    for label in LABELS:
        hits = Counter(r.get(label) for r in ok)
        print(f"label {label}: " + ", ".join(f"{k}={v}" for k, v in sorted(hits.items(), key=lambda kv: str(kv[0]))))
    bands = Counter(r.get("band") for r in ok)
    print("bands: " + ", ".join(f"{k}={v}" for k, v in sorted(bands.items(), key=lambda kv: str(kv[0]))))
    devices = Counter((r.get("brand"), r.get("model")) for r in ok)
    print("devices: " + ", ".join(f"{b}/{m}={c}" for (b, m), c in devices.most_common()))
    return 0


if __name__ == "__main__":
    sys.exit(main())