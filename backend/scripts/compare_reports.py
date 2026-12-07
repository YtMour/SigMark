#!/usr/bin/env python3
"""逐字段对比两份报告：把「诚实设备 vs 伪装设备」的差异变成一条可重复的命令。

## 为什么需要它

2026-12-07 用手工比对挖出三条对诚实设备的误报（P1/P2/P3，见 docs/DEFECT-LEDGER.md）。
手工比对的问题是：每次都要重新写一遍查询、重新判断「哪条差异是噪音、哪条是线索」，
而且结论只存在于当次对话里，别人复核不了。

这个脚本把那次比对固定下来。它**不做判定**，只把差异按可疑程度分档摆出来，
由人（或另一个智能体）判断。分档依据写在每档的注释里。

## 三档差异，按「值得查」排序

1. **状态倒挂（诚实读不到 / 伪装读得到）** —— 最可疑。
   一台没改过的机器读不到、一台改过的读得到，只有三种解释：
   (a) 那条通道在诚实设备上本来就不可用（通道设计问题）；
   (b) 伪装把某个本该被拒的读打开了（真实信号）；
   (c) 两台设备的 Android 版本/分区布局本来就不同（噪音）。
   **分不清是哪一种时不要下结论**——这正是它列在最前面的理由。

2. **反向倒挂（诚实读得到 / 伪装读不到）** —— 次可疑。
   通常是伪装在藏东西，但也可能是那台机器的分区差异。

3. **同状态、值不同** —— 需要结合字段语义看。
   大量差异是正常的（时间戳、序列号、剩余电量），所以这一档只列**数量**，
   加 `--values` 才逐条打印。

## 明确不做的事

- 不判断哪台「是对的」。脚本不知道谁是诚实设备，那是调用方声明的。
- 不把差异折成分数。差异是事实，结论留给判定链和读报告的人。

用法：
    cd backend
    python -B scripts/compare_reports.py <报告ID-A> <报告ID-B>
    python -B scripts/compare_reports.py --values <ID-A> <ID-B>   # 连值差异也列出来
    python -B scripts/compare_reports.py --json  <ID-A> <ID-B>    # 机器可读

退出码：0 = 跑完了（不管有没有差异）；2 = 参数或取数失败。
"""

from __future__ import annotations

import argparse
import json
import os
import sys
import urllib.error
import urllib.request
from typing import Any

HERE = os.path.dirname(os.path.abspath(__file__))


def load_env() -> dict[str, str]:
    """读 backend/.env。与其它脚本一致：不引入 dotenv 依赖。"""
    env: dict[str, str] = {}
    path = os.path.join(os.path.dirname(HERE), ".env")
    if not os.path.exists(path):
        return env
    with open(path, encoding="utf-8") as handle:
        for line in handle:
            line = line.strip()
            if not line or line.startswith("#") or "=" not in line:
                continue
            key, value = line.split("=", 1)
            env[key.strip()] = value.strip()
    return env


def api_base(env: dict[str, str]) -> str:
    base = os.environ.get("SIGMARK_BASE") or env.get("SIGMARK_BASE") or ""
    if base:
        return base.rstrip("/")
    bind = env.get("LAN_BIND") or "127.0.0.1"
    port = env.get("LAN_PORT") or "48272"
    return "http://%s:%s" % (bind, port)


def fetch(url: str, token: str) -> Any:
    request = urllib.request.Request(url, headers={"Authorization": "Bearer " + token})
    with urllib.request.urlopen(request, timeout=30) as response:
        return json.loads(response.read().decode("utf-8"))


def index_parameters(report: dict[str, Any]) -> dict[str, dict[str, Any]]:
    """把 parameters 折成 `group.key` → 行。group 和 key 缺一不可。"""
    out: dict[str, dict[str, Any]] = {}
    for row in report.get("parameters") or []:
        group = (row.get("group") or "").strip()
        key = (row.get("key") or "").strip()
        if not group or not key:
            continue
        out[group + "." + key] = row
    return out


def summarize(report: dict[str, Any], report_id: str, fields: dict[str, dict[str, Any]]) -> dict[str, Any]:
    """折出对比用的身份摘要。

    ## 两个 id 必须分开写，否则读的人会以为是同一个

    `id` 是服务端主键（URL 里用的那个）；`requestId` 是**客户端生成**的提交编号。
    两者不同，而排查时按哪个都能查到东西，混着显示会让人对不上号。

    ## `device` 不在详情接口的顶层

    `/api/admin/reports/{id}` 的 `report` 里有 `model` 但**没有** `device` ——
    设备代号在 `parameters` 的 `system.device` 行里。
    第一版直接读 `report["device"]`，于是代号永远是空字符串。
    """
    device_row = fields.get("system.device") or {}
    return {
        "id": report_id,
        "requestId": report.get("requestId") or "",
        "model": report.get("model") or "",
        "device": (device_row.get("value") or "").strip(),
        "fieldSet": report.get("fieldSetVersion"),
        "appVersion": report.get("appVersion") or "",
        "challengeBinding": report.get("challengeBinding") or "",
        "capturedAt": report.get("capturedAtEpochMs"),
    }


def is_unreadable(status: str) -> bool:
    """「没读到」的三种状态。它们的共同点是：这条通道没有给出值。"""
    return status in ("RESTRICTED", "UNAVAILABLE", "ERROR")


def compare(a: dict[str, dict[str, Any]], b: dict[str, dict[str, Any]]) -> dict[str, Any]:
    only_a = sorted(set(a) - set(b))
    only_b = sorted(set(b) - set(a))
    inverted: list[dict[str, Any]] = []
    reverse: list[dict[str, Any]] = []
    value_diff: list[dict[str, Any]] = []

    for name in sorted(set(a) & set(b)):
        row_a, row_b = a[name], b[name]
        status_a = (row_a.get("status") or "").strip()
        status_b = (row_b.get("status") or "").strip()
        if status_a == status_b:
            value_a, value_b = row_a.get("value"), row_b.get("value")
            if value_a != value_b:
                value_diff.append({"field": name, "status": status_a,
                                   "valueA": value_a, "valueB": value_b})
            continue
        entry = {
            "field": name,
            "statusA": status_a, "reasonA": row_a.get("reason"),
            "statusB": status_b, "reasonB": row_b.get("reason"),
            "valueB": row_b.get("value"),
        }
        if is_unreadable(status_a) and not is_unreadable(status_b):
            inverted.append(entry)
        elif not is_unreadable(status_a) and is_unreadable(status_b):
            reverse.append(entry)
        else:
            # 两边都不可读但状态不同（RESTRICTED vs UNAVAILABLE 等）：
            # 归进「反向」不合适，单独按值差异处理没有意义，所以只计入统计。
            entry["note"] = "两边都没读到，只是原因不同"
            value_diff.append(entry)

    return {
        "onlyA": only_a,
        "onlyB": only_b,
        "inverted": inverted,
        "reverse": reverse,
        "valueDiff": value_diff,
    }


def judgement(profile: dict[str, Any]) -> dict[str, Any]:
    score = profile.get("score") or {}
    deductions = []
    for axis in score.get("axes") or []:
        for item in axis.get("deductions") or []:
            deductions.append({
                "code": item.get("code"),
                "points": item.get("points"),
                "keys": item.get("keys") or [],
            })
    return {
        "band": score.get("band"),
        "value": score.get("value"),
        "caps": [cap.get("code") for cap in (score.get("caps") or [])],
        "deductions": deductions,
        "undetermined": [
            {"axis": gap.get("axis"), "reason": gap.get("reason")}
            for gap in (score.get("undetermined") or [])
        ],
    }


def print_side(title: str, summary: dict[str, Any], verdict: dict[str, Any]) -> None:
    print("=== %s ===" % title)
    print("  报告 id   %s" % summary["id"])
    print("  提交编号  %s" % summary["requestId"])
    print("  机型/代号 %s / %s" % (summary["model"], summary["device"]))
    print("  字段集    %s   App %s   挑战绑定 %s"
          % (summary["fieldSet"], summary["appVersion"], summary["challengeBinding"] or "（无）"))
    print("  判定      band %s / value %s   压档 %s"
          % (verdict["band"], verdict["value"], verdict["caps"] or "无"))
    if verdict["deductions"]:
        for item in verdict["deductions"]:
            print("    扣分 %-32s -%s  %s"
                  % (item["code"], item["points"], ",".join(item["keys"])))
    else:
        print("    扣分 （无）")
    if verdict["undetermined"]:
        for gap in verdict["undetermined"]:
            print("    缺口 %s → %s" % (gap["axis"], gap["reason"]))
    print()


def main() -> int:
    parser = argparse.ArgumentParser(description="逐字段对比两份报告")
    parser.add_argument("id_a", help="报告 A 的 id（UUID）")
    parser.add_argument("id_b", help="报告 B 的 id（UUID）")
    parser.add_argument("--label-a", default="A", help="报告 A 的标签，默认 A")
    parser.add_argument("--label-b", default="B", help="报告 B 的标签，默认 B")
    parser.add_argument("--values", action="store_true", help="逐条打印值差异（可能很长）")
    parser.add_argument("--json", action="store_true", help="输出 JSON，供其它程序消费")
    args = parser.parse_args()

    env = load_env()
    token = os.environ.get("ADMIN_TOKEN") or env.get("ADMIN_TOKEN") or ""
    if not token:
        print("缺少 ADMIN_TOKEN（backend/.env 或环境变量）", file=sys.stderr)
        return 2
    base = api_base(env)

    try:
        report_a = fetch("%s/api/admin/reports/%s" % (base, args.id_a), token)["report"]
        report_b = fetch("%s/api/admin/reports/%s" % (base, args.id_b), token)["report"]
        profile_a = fetch("%s/api/admin/reports/%s/device-profile" % (base, args.id_a), token)
        profile_b = fetch("%s/api/admin/reports/%s/device-profile" % (base, args.id_b), token)
    except urllib.error.HTTPError as error:
        print("取数失败：HTTP %s %s" % (error.code, error.reason), file=sys.stderr)
        return 2
    except Exception as error:  # noqa: BLE001 - 这里只要一条可读的错误
        print("取数失败：%s" % error, file=sys.stderr)
        return 2

    fields_a = index_parameters(report_a)
    fields_b = index_parameters(report_b)
    diff = compare(fields_a, fields_b)
    verdict_a = judgement(profile_a)
    verdict_b = judgement(profile_b)

    if args.json:
        print(json.dumps({
            "a": {"summary": summarize(report_a, args.id_a, fields_a), "verdict": verdict_a},
            "b": {"summary": summarize(report_b, args.id_b, fields_b), "verdict": verdict_b},
            "diff": diff,
        }, ensure_ascii=False, indent=2))
        return 0

    print_side("%s（%s）" % (args.label_a, args.id_a[:8]), summarize(report_a, args.id_a, fields_a), verdict_a)
    print_side("%s（%s）" % (args.label_b, args.id_b[:8]), summarize(report_b, args.id_b, fields_b), verdict_b)

    print("=== 字段总数 ===")
    print("  %s %d 项 / %s %d 项 / 交集 %d 项"
          % (args.label_a, len(fields_a), args.label_b, len(fields_b),
             len(set(fields_a) & set(fields_b))))
    if diff["onlyA"]:
        print("  仅 %s 有：%s" % (args.label_a, ", ".join(diff["onlyA"])))
    if diff["onlyB"]:
        print("  仅 %s 有：%s" % (args.label_b, ", ".join(diff["onlyB"])))
    print()

    print("=== 第 1 档：状态倒挂（%s 没读到、%s 读到了）—— 最值得查 ===" % (args.label_a, args.label_b))
    if not diff["inverted"]:
        print("  无。")
    for entry in diff["inverted"]:
        print("  %-44s %s(%s) → %s"
              % (entry["field"], entry["statusA"], entry["reasonA"] or "-", entry["statusB"]))
        if entry["valueB"] not in (None, ""):
            print("       %s 的值：%s" % (args.label_b, str(entry["valueB"])[:110]))
    print("  提示：分不清「通道在诚实设备上本来就不可用」与「伪装打开了不该打开的读」时，")
    print("        去真机用 run-as 复核那条通道，不要只看这份差异下结论。")
    print()

    print("=== 第 2 档：反向倒挂（%s 读到了、%s 没读到）===" % (args.label_a, args.label_b))
    if not diff["reverse"]:
        print("  无。")
    for entry in diff["reverse"]:
        print("  %-44s %s → %s(%s)"
              % (entry["field"], entry["statusA"], entry["statusB"], entry["reasonB"] or "-"))
    print()

    print("=== 第 3 档：同状态、值不同 ===")
    print("  共 %d 项。时间戳、序列号、电量这类差异是正常的，不要当线索。" % len(diff["valueDiff"]))
    if args.values:
        for entry in diff["valueDiff"]:
            print("  %-44s %s  %s  →  %s"
                  % (entry["field"], entry.get("status", entry.get("statusA", "")),
                     str(entry.get("valueA"))[:52], str(entry.get("valueB"))[:52]))
    else:
        print("  加 --values 逐条打印。")
    print()

    print("=== 判定差异 ===")
    codes_a = {item["code"] for item in verdict_a["deductions"]}
    codes_b = {item["code"] for item in verdict_b["deductions"]}
    if verdict_a["band"] == verdict_b["band"]:
        print("  band 相同：%s" % verdict_a["band"])
    else:
        print("  band 不同：%s → %s" % (verdict_a["band"], verdict_b["band"]))
    only_a_codes = sorted(codes_a - codes_b)
    only_b_codes = sorted(codes_b - codes_a)
    if only_a_codes:
        print("  只在 %s 出现的扣分：%s" % (args.label_a, ", ".join(only_a_codes)))
    if only_b_codes:
        print("  只在 %s 出现的扣分：%s" % (args.label_b, ", ".join(only_b_codes)))
    if not only_a_codes and not only_b_codes:
        print("  两边的扣分代码完全相同。")
    return 0


if __name__ == "__main__":
    sys.exit(main())
