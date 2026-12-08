#!/usr/bin/env python3
"""变异测试：证明「守卫本身不是空转的」。

## 为什么要这个脚本

仓库纪律是「每条判据都要有能失败的守卫」。但守卫可能空转，而且肉眼审不出来：

  - 测试调了函数，却没断言关键输出（只看 nil / 不看 Reason）；
  - 断言写得太松（只要非空就算过）；
  - 判据里真正的那个比较被改坏了，测试照样绿——说明它压根没覆盖到那一行。

办法只有一个：**把判据改坏，看测试会不会红**。改坏了还绿，那条守卫就是空转的。
空转比「没有守卫」更糟：台账上写着「已修·有守卫」，实际一次都不会拦。

## 做法（每个变异独立、串行、必须恢复）

    1. 读入原文件全文（内存备份，同时记 sha256）
    2. 施加单点变异：要求 find 在文件里**恰好出现一次**，否则拒绝执行（防止改错地方）
    3. `go build ./...`——变异后必须仍能编译。编译不过的变异**不算抓住**，记为「无效变异」
    4. `go test ./cmd/sigmark -run <相关测试> -count=1`（-count=1 关掉结果缓存，否则会读到旧绿）
    5. 记录：红了哪些测试；一个都没红 → 该判据的守卫空转
    6. 恢复原文件（finally 保证），校验 sha256 与原文一致，再跑一遍同一批测试确认回到绿

## 退出码

    0  全部变异都被测试抓住（守卫是活的）
    1  存在空转变异（或无效变异）—— 输出里逐条列出是哪条、为什么漏
    2  脚本自身失败：恢复失败 / 前置基线不绿 / 环境缺失。**这不是判据的结论**，
       出现 2 时不要读成「全红」，要先修环境。

## 用法

    cd backend
    python -B scripts/mutation_check.py            # 真跑
    python -B scripts/mutation_check.py --dry-run  # 只打印计划，不碰任何文件
    python -B scripts/mutation_check.py --only wifi_band
    python -B scripts/mutation_check.py --keep-going=false   # 第一条空转就停
"""

from __future__ import annotations

import argparse
import hashlib
import os
import subprocess
import sys
from dataclasses import dataclass, field

HERE = os.path.dirname(os.path.abspath(__file__))
BACKEND = os.path.dirname(HERE)
PACKAGE = "./cmd/sigmark"


# ---------------------------------------------------------------------------
# 变异清单
#
# 每条 = 一个「把判据改坏」的单点改动 + 一批「本该因此变红」的测试。
# find 必须能在目标文件里**唯一**命中；replace 必须是精确可逆的原文片段之一。
# ---------------------------------------------------------------------------
@dataclass
class Mutation:
    key: str
    file: str          # 相对 backend 的路径
    why: str           # 改坏了什么（人话）
    find: str          # 原文片段（必须唯一）
    replace: str       # 变异后片段
    tests: list[str]   # 认为会被影响的测试（go test -run 正则里逐个精确匹配）
    expect: str        # 预期：哪些测试该红

    def run_regex(self) -> str:
        return "^(" + "|".join(self.tests) + ")$"


MUTATIONS: list[Mutation] = [
    Mutation(
        key="abi_consistency",
        file="cmd/sigmark/abi_consistency.go",
        why="判据②（arch 位数 vs abi64 位数）的集合比较里，把 arm64-v8a 从「64 位 ABI」名单里删掉——"
            "现在只有 x86_64 配 32 位 arch 才算矛盾，arm64-v8a 配 armv7l 不再出声。",
        find='containsAny(abi64, "arm64-v8a", "x86_64")',
        replace='containsAny(abi64, "x86_64")',
        tests=[
            "TestAbiConsistencyFlags32BitArchWith64BitAbi",
            "TestAbiConsistencyFlagsAbi64OutsideAbis",
            "TestAbiConsistencySilentOnRealValues",
            "TestThirtyTwoBitDetectionExcludesX8664",
        ],
        expect="TestAbiConsistencyFlags32BitArchWith64BitAbi 必须红（它就是这个分支的守卫）",
    ),
    Mutation(
        key="wifi_band",
        file="cmd/sigmark/wifi_band.go",
        why="2.4 GHz 频段上限从 2495 改成 2000——区间被砍窄，真实信道 2437 / 2462 MHz 掉到区间外，"
            "于是「真实值必须沉默」这条反向守卫应该立刻红。",
        find="case mhz >= 2401 && mhz <= 2495:",
        replace="case mhz >= 2401 && mhz <= 2000:",
        tests=[
            "TestWifiBandFlagsOutOfBandFrequency",
            "TestWifiBandSilentOnRealValues",
            "TestWifiBandAcceptsSixGhz",
            "TestWifiBandMismatchBranchStaysRemoved",
        ],
        expect="TestWifiBandSilentOnRealValues 必须红（2437/2462 MHz 会被判越界）",
    ),
    Mutation(
        key="display_geometry",
        file="cmd/sigmark/display_geometry.go",
        why="容差 25% 改成 1%——真机本来就有 2%~6% 的正常偏差（密度桶 ≠ 物理 dpi），"
            "收紧后诚实样本会被误报。这一条**预期就是相关测试变红**：它检验的是"
            "「反向守卫钉住了容差量级」，不是检验「判据敏感」。",
        find="const displayGeometryTolerance = 0.25",
        replace="const displayGeometryTolerance = 0.01",
        tests=[
            "TestDisplayGeometryFlagsRewrittenDensity",
            "TestDisplayGeometrySilentOnRealCombinations",
            "TestDisplayGeometrySilentWhenAnyPartMissing",
        ],
        expect="TestDisplayGeometrySilentOnRealCombinations 必须红（诚实样本被 1% 容差误伤）",
    ),
    Mutation(
        key="sensor_count",
        file="cmd/sigmark/sensor_count.go",
        why="子集判断 `fifo <= total` 改成 `fifo < total`——相等场景（fifoCount == count，"
            "所有传感器都支持 FIFO，真机合法）被当成矛盾。",
        find="if fifo <= total {",
        replace="if fifo < total {",
        tests=[
            "TestSensorFifoCountFlagsImpossibleTotal",
            "TestSensorFifoCountSilentOnRealValues",
            "TestSensorFifoCountSilentWhenPartMissing",
        ],
        expect="TestSensorFifoCountSilentOnRealValues 必须红（35/35 相等场景被误报）",
    ),
]


# ---------------------------------------------------------------------------
# 小工具
# ---------------------------------------------------------------------------
def sha(text: str) -> str:
    return hashlib.sha256(text.encode("utf-8")).hexdigest()


def read_text(path: str) -> str:
    # newline="" 保留原始换行，避免 CRLF 被悄悄改成 LF（那本身也是一次未经授权的改动）
    with open(path, "r", encoding="utf-8", newline="") as handle:
        return handle.read()


def write_text(path: str, text: str) -> None:
    with open(path, "w", encoding="utf-8", newline="") as handle:
        handle.write(text)


def run(cmd: list[str], cwd: str, timeout: int = 600) -> tuple[int, str]:
    completed = subprocess.run(
        cmd, cwd=cwd, capture_output=True, text=True,
        encoding="utf-8", errors="replace", timeout=timeout,
    )
    return completed.returncode, (completed.stdout or "") + (completed.stderr or "")


def unified(before: str, after: str, name: str, context: int = 3) -> str:
    """打印前后差异（几行上下文）。自己拼，不引第三方依赖。"""
    old = before.splitlines(keepends=True)
    new = after.splitlines(keepends=True)
    pieces = []
    # difflib 只在标准库，用它是安全的
    import difflib

    for line in difflib.unified_diff(old, new, fromfile=f"a/{name}", tofile=f"b/{name}", n=context):
        pieces.append(line if line.endswith("\n") else line + "\n")
    return "".join(pieces)


def failing_tests(output: str) -> list[str]:
    """从 go test 输出里抠出失败的测试名（含子测试）。"""
    names: list[str] = []
    for raw in output.splitlines():
        line = raw.strip()
        marker = "--- FAIL: "
        if marker not in line:
            continue
        name = line.split(marker, 1)[1].strip().split(" ")[0]
        if name and name not in names:
            names.append(name)
    return names


def build_failed(output: str) -> bool:
    lowered = output.lower()
    return "[build failed]" in lowered or "build failed" in lowered or "cannot compile" in lowered


# ---------------------------------------------------------------------------
# 单个变异的执行
# ---------------------------------------------------------------------------
@dataclass
class Result:
    key: str
    caught: bool
    red: list[str] = field(default_factory=list)
    invalid: str = ""       # 非空 = 变异无效（编译不过等），不算抓住
    note: str = ""


def apply_mutation(mut: Mutation, dry_run: bool) -> Result | None:
    path = os.path.join(BACKEND, mut.file)
    if not os.path.isfile(path):
        print(f"  [错误] 目标文件不存在：{path}")
        return Result(key=mut.key, caught=False, invalid="文件不存在")

    original = read_text(path)
    original_sha = sha(original)
    hits = original.count(mut.find)
    print(f"  文件：{mut.file}")
    print(f"  改动：{summarize(mut.find)}  →  {summarize(mut.replace)}")
    print(f"  该片段在文件中出现 {hits} 次")
    if hits != 1:
        # 不允许「大概改一处」：命中次数不是 1 就无法保证可逆
        print(f"  [拒绝] 片段命中次数 {hits} != 1，变异不可逆，跳过（记为无效变异）")
        return Result(key=mut.key, caught=False, invalid=f"find 命中 {hits} 次，不是唯一")

    mutated = original.replace(mut.find, mut.replace, 1)
    diff = unified(original, mutated, mut.file)
    if dry_run:
        print("  --- 计划 diff（--dry-run 不落盘）---")
        for line in diff.rstrip("\n").splitlines():
            print("  " + line)
        return None

    try:
        write_text(path, mutated)
        # 3) 必须仍能编译：编译不过的变异证明不了任何东西
        code, output = run(["go", "build", "./..."], BACKEND)
        if code != 0:
            print("  [无效变异] 变异后编译失败——这不算「被抓住」")
            for line in tail(output, 12):
                print("    " + line)
            return Result(key=mut.key, caught=False, invalid="变异后 go build 失败")

        # 4) 跑相关测试
        code, output = run(
            ["go", "test", PACKAGE, "-run", mut.run_regex(), "-count=1"], BACKEND
        )
        red = failing_tests(output)
        if code == 0:
            print("  [空转] 测试仍然全绿 —— 这条判据没有守卫")
            return Result(key=mut.key, caught=False, note="变异后测试全绿")

        if build_failed(output) or not red:
            print("  [无效变异] 测试二进制编译失败 / 未能解析出失败测试名")
            for line in tail(output, 12):
                print("    " + line)
            return Result(
                key=mut.key, caught=False,
                invalid="测试构建失败" if build_failed(output) else "未解析到失败测试名",
            )

        print(f"  [抓住] {len(red)} 个测试变红：")
        for name in red:
            print(f"    - {name}")
        return Result(key=mut.key, caught=True, red=red)
    finally:
        # 5/6) 无论走到哪一步都必须恢复，并核验字节级一致
        write_text(path, original)
        restored = read_text(path)
        if sha(restored) != original_sha:
            # 恢复失败是脚本事故，不是判据结论
            raise SystemExit(
                f"[致命] {mut.file} 恢复失败：sha256 与备份不一致，请立即 git checkout 该文件"
            )


def summarize(fragment: str) -> str:
    text = fragment.strip()
    return text if len(text) <= 72 else text[:69] + "..."


def tail(text: str, count: int) -> list[str]:
    lines = [line for line in text.strip().splitlines() if line.strip()]
    return lines[-count:]


# ---------------------------------------------------------------------------
# 主流程
# ---------------------------------------------------------------------------
def main() -> int:
    parser = argparse.ArgumentParser(
        description="变异测试：改坏判据，验证测试会红（空转守卫检测）"
    )
    parser.add_argument("--dry-run", action="store_true", help="只打印计划，不修改任何文件")
    parser.add_argument("--only", default="", help="只跑某一条（按 key 或文件名词匹配）")
    parser.add_argument(
        "--keep-going", default="true", choices=["true", "false"],
        help="true=四条都跑完再下结论（默认）；false=遇到第一条空转就停",
    )
    args = parser.parse_args()

    selected = MUTATIONS
    if args.only:
        needle = args.only.lower()
        selected = [m for m in MUTATIONS if needle in m.key or needle in m.file.lower()]
        if not selected:
            print(f"[错误] --only {args.only!r} 没有匹配到任何变异")
            return 2

    print("=" * 78)
    print("SigMark 变异测试：改坏判据 → 看测试会不会红")
    print(f"  后端目录 : {BACKEND}")
    print(f"  测试包   : {PACKAGE}")
    print(f"  变异数量 : {len(selected)}")
    if args.dry_run:
        print("  模式     : --dry-run（只打印计划，不碰任何文件）")
    print("=" * 78)

    if not args.dry_run:
        if not os.path.isfile(os.path.join(BACKEND, "go.mod")):
            print("[错误] backend/go.mod 不存在，脚本位置不对")
            return 2
        # 前置基线：原样状态下这批测试必须是绿的，否则「变红」没有意义
        print("\n[0/3] 前置基线：原样跑一遍全部相关测试")
        baseline_regex = "^(" + "|".join(
            name for m in selected for name in m.tests
        ) + ")$"
        code, output = run(["go", "test", PACKAGE, "-run", baseline_regex, "-count=1"], BACKEND)
        if code != 0:
            print("  基线不是绿的——先把现有测试修绿，否则无法判定变异是否被抓住")
            for line in tail(output, 20):
                print("    " + line)
            return 2
        print("  基线绿 ✓")

    results: list[Result] = []
    for index, mut in enumerate(selected, start=1):
        print()
        print("-" * 78)
        print(f"[{index}/{len(selected)}] 变异 {mut.key}")
        print(f"  为什么这算「改坏」：{mut.why}")
        print(f"  预期             ：{mut.expect}")
        print(f"  会被跑的测试     ：{', '.join(mut.tests)}")
        outcome = apply_mutation(mut, args.dry_run)
        if outcome is None:  # dry-run
            continue

        if not args.dry_run:
            # 6) 恢复后必须回到绿，否则前面的「红」可能是环境污染
            code, output = run(
                ["go", "test", PACKAGE, "-run", mut.run_regex(), "-count=1"], BACKEND
            )
            if code != 0:
                print("  [致命] 恢复原文件后测试仍然红——环境已被污染，停止")
                for line in tail(output, 12):
                    print("    " + line)
                return 2
            print("  恢复后重跑：绿 ✓（文件和测试都回到原状）")

        results.append(outcome)
        if not outcome.caught and args.keep_going == "false":
            print("  遇到空转变异，按 --keep-going=false 停止")
            break

    if args.dry_run:
        print()
        print("=" * 78)
        print("dry-run 结束：未修改任何文件，退出码 0")
        return 0

    # ---- 结论 ----
    caught = [r for r in results if r.caught]
    unguarded = [r for r in results if not r.caught and not r.invalid]
    invalid = [r for r in results if r.invalid]

    print()
    print("=" * 78)
    print("结论")
    print("=" * 78)
    print(f"  被抓住（守卫是活的）：{len(caught)}/{len(results)}")
    for r in caught:
        print(f"    ✓ {r.key:<18} 红了 {len(r.red)} 个：{', '.join(r.red)}")
    if unguarded:
        print()
        print(f"  【空转】{len(unguarded)} 条：这些判据被改坏后没有任何测试变红")
        for r in unguarded:
            print(f"    ✗ {r.key:<18} {r.note}")
    if invalid:
        print()
        print(f"  【无效变异】{len(invalid)} 条：证明不了任何事，需要先修变异本身")
        for r in invalid:
            print(f"    ? {r.key:<18} {r.invalid}")

    if unguarded or invalid:
        print()
        print("退出码 1：存在空转/无效变异")
        return 1
    print()
    print(f"退出码 0：这 {len(results)} 条判据的守卫都不空转")
    return 0


if __name__ == "__main__":
    sys.exit(main())
