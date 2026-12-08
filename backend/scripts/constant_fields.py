#!/usr/bin/env python3
"""找出「在整批语料里只有一个取值」的字段。

## 为什么需要它

一条判据的前提是「这个字段会变」——如果某个字段在 75 份报告里永远是同一个值，
那么围绕它写的任何判据都**不可能命中**，而台账上它会显示「已修·有守卫」。

这与 BL9/BL11 的死代码是同一类问题，只是原因不同：
- 死代码：字段压根没被采集；
- 常量字段：字段采到了，但永远是同一个值（采集写死、或本机环境唯一）。

## 怎么读结果

`distinct=1` 不一定是缺陷。可能是：
1. 这个字段确实由硬件/系统唯一决定（例如 Android 大版本在一批机器上都一样）；
2. 采集器把它写死了（例如把屏幕内边距永远读成 0）——**这是要查的**；
3. 样本太少（5 份、两台机）。

所以脚本只负责**列出来**，判断留给人。它会额外标出「值为 0/空/未知」的那一类，
那些最可能是采集缺陷。
"""
import json
import sys
from collections import defaultdict
from pathlib import Path

SNAPSHOT = Path(__file__).resolve().parents[1] / "var" / "report-bodies.json"
SUSPICIOUS = {"0", "0.0", "", "unknown", "none", "无", "null", "否"}


def main() -> int:
    if not SNAPSHOT.exists():
        print(f"找不到快照 {SNAPSHOT}（先跑一次导出）", file=sys.stderr)
        return 1
    payload = json.loads(SNAPSHOT.read_text(encoding="utf-8"))

    values = defaultdict(set)
    present = defaultdict(int)
    for item in payload:
        for parameter in item.get("body", {}).get("parameters", []):
            key = f'{parameter.get("group")}.{parameter.get("key")}'
            value = parameter.get("value")
            present[key] += 1
            if value is not None:
                values[key].add(str(value).strip())

    total = len(payload)
    constant, suspicious = [], []
    for key, seen in values.items():
        if present[key] < 2:
            continue  # 只有一两份报告带它，说明不了「常量」
        if len(seen) != 1:
            continue
        only = next(iter(seen))
        constant.append((key, only, present[key]))
        if only in SUSPICIOUS or only.replace("0", "").strip(" .") == "":
            suspicious.append((key, only, present[key]))

    constant.sort()
    print(f"语料 {total} 份；带值的字段 {len(values)} 个；只有一个取值的 {len(constant)} 个")
    print()
    print("=== 最可疑：唯一取值是 0 / 空 / 未知 ===")
    for key, only, n in suspicious:
        print(f"  {key:<38} = {only!r:<12} 出现在 {n} 份")
    if not suspicious:
        print("  （没有）")
    print()
    print("=== 其余常量字段（前 40 个）===")
    rest = [row for row in constant if row not in suspicious]
    for key, only, n in rest[:40]:
        print(f"  {key:<38} = {only:<28} 出现在 {n} 份")
    if len(rest) > 40:
        print(f"  …… 另有 {len(rest) - 40} 个")
    print()
    print("提示：常量 ≠ 缺陷。硬件唯一决定的字段本来就该恒定；")
    print("      但「永远是 0」的那一类更可能是采集写死（例如内边距永远读成 0），值得单独查。")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())