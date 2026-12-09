#!/usr/bin/env python3
"""找出「上帝模块」：单文件承载了过多职责。

## 为什么需要它

前面刚拆过 `score.go`（3667 → 754 行）和 `MainActivity.kt`（847 → 126 行）。
拆分不是洁癖：**大文件的最大风险不是难读，是「插错位置」**——本批 26 条判据里，
有人六次把新判据插进别人的 `if` 分支内部，全部发生在那两个超大文件里。

## 怎么判定「上帝模块」

只看行数会误伤（数据表文件天然长）。这里看四件事，任何一项超标都值得看一眼：

| 指标 | 阈值 | 为什么是这个阈值 |
| --- | --- | --- |
| 行数 | 800 | 一次 code review 能看完的上限；超过就要靠跳转 |
| 最长函数 | 120 | 单屏之外就得靠滚；本仓库的 `buildDeviceScoreGated` 曾经 229 行 |
| 函数个数 | 40 | 一个文件里 40 个函数，职责必然混杂 |
| 顶层类型+常量块 | 30 | 类型/常量堆在一个文件里，等于隐式全局命名空间 |

## 怎么读结果

`分数` 是四项超标程度的加权和。**分数高不等于必须马上拆**——例如生成的数据表文件
行数长但函数少，属于「数据文件」；而 `main.go` 行数不一定最长，但它是路由表，
改一处要看全表。输出里会标出「形态」，便于判断。
"""
import re
import sys
from pathlib import Path

ROOTS = [
    ("Go 后端", "backend/cmd/sigmark", "*.go", True),
    ("Android", "app/src/main/java", "*.kt", False),
    ("Web", "backend/web/src", "*.ts*", False),
]

LINE_LIMIT = 800
FUNC_LIMIT = 120
FUNC_COUNT_LIMIT = 40
DECL_LIMIT = 30


def scan_go(path: Path):
    text = path.read_text(encoding="utf-8", errors="replace")
    lines = text.split("\n")
    starts = [i for i, line in enumerate(lines) if re.match(r"^func\s", line)]
    funcs = len(starts)
    longest, longest_name, longest_index = 0, "", -1
    for idx, start in enumerate(starts):
        end = starts[idx + 1] if idx + 1 < len(starts) else len(lines)
        size = end - start
        if size > longest:
            longest = size
            longest_name = lines[start].strip()[:60]
            longest_index = idx
    decls = len([l for l in lines if re.match(r"^(type|const|var)\b", l)])
    # 最长函数里有几行是「字面量条目」（`Code:` 一类）。用来区分
    # 「一个函数塞满判据逻辑」与「一个函数就是一张登记表」——
    # 后者是数据，拆开只会把同一张表摊散，而顺序往往就是语义。
    literal_rows = 0
    if longest_index >= 0:
        span_start = starts[longest_index]
        span_end = starts[longest_index + 1] if longest_index + 1 < len(starts) else len(lines)
        literal_rows = sum(1 for l in lines[span_start:span_end] if re.match(r"^\s*Code:\s", l))
    return len(lines), funcs, longest, longest_name, decls, literal_rows


def scan_other(path: Path):
    text = path.read_text(encoding="utf-8", errors="replace")
    lines = text.split("\n")
    starts = [i for i, line in enumerate(lines)
              if re.match(r"^(export\s+)?(fun|function|class|const|interface|type)\s", line)]
    funcs = len(starts)
    longest, longest_name = 0, ""
    for idx, start in enumerate(starts):
        end = starts[idx + 1] if idx + 1 < len(starts) else len(lines)
        size = end - start
        if size > longest:
            longest = size
            longest_name = lines[start].strip()[:60]
    decls = len([l for l in lines if re.match(r"^(export\s+)?(type|interface|enum)\b", l)])
    return len(lines), funcs, longest, longest_name, decls, 0

def shape_of(lines, funcs, longest, decls, literal_rows=0):
    # 只有**同时又长又简单**才算数据型：行数超一半阈值、或声明块超阈值，
    # 且函数少、无长函数。否则一个 60 行 2 函数的小文件也会被误判成「数据」，
    # 把真正的超标量掩盖掉（第一次跑出 178 个"数据型"就是这么来的）。
    if literal_rows >= 8:
        # 单函数但内容是字面量登记表（≥8 条 Code 条目）：数据，不拆。
        return "数据/配置型（长但简单）"
    if funcs <= 6 and longest < FUNC_LIMIT and (lines > LINE_LIMIT // 2 or decls > DECL_LIMIT):
        return "数据/配置型（长但简单）"
    if longest >= 200:
        return "巨型函数型（一个函数吃掉全文）"
    if funcs >= FUNC_COUNT_LIMIT:
        return "职责混杂型（函数太多）"
    return "均衡"


def main() -> int:
    root = Path(__file__).resolve().parents[2]
    rows = []
    data_rows = []
    for label, relative, pattern, is_go in ROOTS:
        base = root / relative
        if not base.exists():
            continue
        for path in base.rglob(pattern):
            if path.name.endswith(("_test.go", ".test.ts", ".test.tsx", ".d.ts")):
                continue
            try:
                numbers = scan_go(path) if is_go else scan_other(path)
            except OSError:
                continue
            lines, funcs, longest, longest_name, decls, literal_rows = numbers
            shape = shape_of(lines, funcs, longest, decls, literal_rows)
            # 数据型不参与打分（2026-12-09 加）。
            #
            # 为什么：上一轮我人工否掉了 declaration_registry_batch4.go（272 行字面量）与
            # score_reasons.go（41 个常量块）——它们是**数据**，拆开只会把同一张表摊成几个文件，
            # 而「顺序即可观察语义」的核对反而更难。人工每次否一遍等于每轮都要重新判断，
            # 所以把这条判定写进脚本：函数少、无长函数、声明多 → 判数据型，单独列出、不计分。
            if shape.startswith("数据/配置型"):
                data_rows.append({
                    "group": label,
                    "file": str(path.relative_to(root)).replace("\\", "/"),
                    "lines": lines, "funcs": funcs, "longest": longest,
                    "longest_name": longest_name, "decls": decls,
                    "score": 0.0, "shape": shape,
                })
                continue
            score = 0
            if lines > LINE_LIMIT:
                score += (lines - LINE_LIMIT) / 100
            if longest > FUNC_LIMIT:
                score += (longest - FUNC_LIMIT) / 20
            if funcs > FUNC_COUNT_LIMIT:
                score += (funcs - FUNC_COUNT_LIMIT) / 5
            if decls > DECL_LIMIT:
                score += (decls - DECL_LIMIT) / 5
            if score <= 0:
                continue
            rows.append({
                "group": label,
                "file": str(path.relative_to(root)).replace("\\", "/"),
                "lines": lines, "funcs": funcs, "longest": longest,
                "longest_name": longest_name, "decls": decls,
                "score": round(score, 1),
                "shape": shape_of(lines, funcs, longest, decls),
            })

    rows.sort(key=lambda r: r["score"], reverse=True)
    print(f"阈值：行数 > {LINE_LIMIT} / 最长函数 > {FUNC_LIMIT} 行 / 函数数 > {FUNC_COUNT_LIMIT} / 声明块 > {DECL_LIMIT}")
    print(f"超标文件：{len(rows)} 个（另有 {len(data_rows)} 个数据型文件，按设计不参与打分）")
    print(f"{'分数':>5}  {'行数':>5} {'函数':>4} {'最长':>4} {'声明':>4}  形态 / 文件")
    print("-" * 100)
    for row in rows:
        print(f"{row['score']:>5}  {row['lines']:>5} {row['funcs']:>4} {row['longest']:>4} {row['decls']:>4}"
              f"  {row['shape']} / {row['file']}")
        if row["longest"] >= FUNC_LIMIT:
            print(f"{'':>22}最长函数：{row['longest_name']}")
    print()
    print("提示：分数高不等于必须马上拆。先看形态——")
    print("      数据/配置型长文件不用动；巨型函数型与职责混杂型才是维护风险。")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
def decls_hint(lines):
    """粗略数一下顶层声明块，供 shape_of 判断「长且简单」。"""
    return sum(1 for line in lines if line.startswith(("type ", "const ", "var ")))
