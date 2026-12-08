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
    3. 打印 unified diff（改之前就先让人看清改什么）
    4. `go build ./...`——变异后必须仍能编译。编译不过的变异**不算抓住**，记为「无效变异」
    5. `go test ./cmd/sigmark -run <相关测试> -count=1`（-count=1 关掉结果缓存，否则会读到旧绿）
    6. 记录：红了哪些测试；一个都没红 → 该判据的守卫空转
    7. 恢复原文件（finally 保证），校验 sha256 与原文一致，再跑一遍同一批测试确认回到绿

## 三条自检（脚本自己的守卫）

  - **唯一命中**：`find` 必须在目标文件里恰好出现一次，否则拒绝执行（不然「改一处」不可逆）。
  - **`-count=1`**：每一轮 go test 都显式禁用结果缓存。缓存命中会让上一轮的绿冒充这一轮的绿。
  - **恢复 sha256**：恢复后必须与变异前的字节完全一致，不一致立刻 SystemExit（脚本事故）。
  - **等价变异**：`equivalent=True` 的变异**只改文本、不改行为**，它必须被判成「空转」。
    如果它被报成「抓住」，说明脚本把「测试本来就会红」或「环境本来就不干净」算成了
    自己的功劳——这条自检专门防这种假阳性。
  - **外部改动保护**：恢复前先确认盘上还是「我写进去的那一版」。本仓库多人/多 agent 共用
    同一个工作目录，若同期有人改了同一个文件，直接写回备份会覆盖对方的工作——那时脚本
    停下来报冲突，而不是硬恢复。

## 退出码

    0  全部变异都被测试抓住（守卫是活的），且等价变异被正确判成空转
    1  存在空转（非等价变异的空转）/ 无效变异 / 等价变异被误判成抓住
    2  脚本自身失败：恢复失败 / 前置基线不绿 / 环境缺失。**这不是判据的结论**，
       出现 2 时不要读成「全红」，要先修环境。

## 用法

    cd backend
    python -B scripts/mutation_check.py                 # 真跑全部目标
    python -B scripts/mutation_check.py --list-targets  # 只列出目标表，不碰任何文件
    python -B scripts/mutation_check.py --dry-run       # 只打印计划 + diff，不碰任何文件
    python -B scripts/mutation_check.py --only wifi_band
    python -B scripts/mutation_check.py --only axis_    # 前缀/子串匹配多条
    python -B scripts/mutation_check.py --only <key> --full-suite
                                                 # 跑整个包的套件：给「空转」下铁结论
                                                 # （只挑几条跑，只能证明「挑的这几条没抓到」）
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
# equivalent=True 的那条是**等价变异**（改文本不改行为），它必须判成空转。
# ---------------------------------------------------------------------------
@dataclass
class Mutation:
    key: str
    file: str          # 相对 backend 的路径
    why: str           # 改坏了什么（人话）
    find: str          # 原文片段（必须唯一）
    replace: str       # 变异后片段
    tests: list[str]   # 认为会被影响的测试（go test -run 正则里逐个精确匹配）
    expect: str        # 预期：哪个测试该红（必须点名，不许写「随便一条」）
    equivalent: bool = False  # True = 等价变异，预期结果就是「不红」

    def run_regex(self) -> str:
        return "^(" + "|".join(self.tests) + ")$"


MUTATIONS: list[Mutation] = [
    # ---------------- 身份 / 代号自洽 ----------------
    Mutation(
        key="identity_coverage",
        file="cmd/sigmark/identity_coverage.go",
        why="覆盖缺口名单里把 system.buildId 删掉——「这台机没交构建号」与「构建号与基线一致」"
            "在报告上又变回一模一样。这正是这条判据当初存在的唯一理由。",
        find='\t"system.buildId",\n',
        replace="",
        tests=[
            "TestIdentityCoverageGapNamesUnreadableFields",
            "TestIdentityCoverageGapSilentWhenEverythingReadable",
        ],
        expect="TestIdentityCoverageGapNamesUnreadableFields 必须红（它断言 buildId 会被点名）",
    ),
    Mutation(
        key="buildid_codename_token",
        file="cmd/sigmark/buildid_codename.go",
        why="词边界从 `beforeOK && afterOK` 放宽成 `||`——`raven` 会命中 `ravenna`，"
            "判据开始按子串报矛盾，误报率立刻失控。",
        find="beforeOK && afterOK",
        replace="beforeOK || afterOK",
        tests=[
            "TestCodenameTokenMatchingIsWordBounded",
            "TestBuildIdCodenameConflictSilentForCodenameFreeBuildIds",
        ],
        expect="TestCodenameTokenMatchingIsWordBounded 必须红（raven 命中 ravenna）",
    ),
    Mutation(
        key="board_product_codename",
        file="cmd/sigmark/board_product_codename.go",
        why="把「product 是另一台**已登记**机型的代号」这个门去掉（`foreign != \"\"` → `true`）——"
            "未登记的 product 名（`lineage_dipper`）也会被判成矛盾，正是文件注释里拒绝的那档噪音。",
        find='if foreign := registeredModelOfCodename(product); foreign != "" {',
        replace="if foreign := registeredModelOfCodename(product); true {",
        tests=[
            "TestProductCodenameConflictSilentForUnregisteredNames",
            "TestProductCodenameConflictFiresOnRegisteredForeignCodename",
        ],
        expect="TestProductCodenameConflictSilentForUnregisteredNames 必须红",
    ),
    Mutation(
        key="hardware_codename",
        file="cmd/sigmark/hardware_codename.go",
        why="判据读错字段：`cpu.hardware` 换成 `system.board`——矛盾永远读不到对照物，"
            "这条判据整体变成一句空话。",
        find='hardware := read("cpu.hardware")',
        replace='hardware := read("system.board")',
        tests=[
            "TestHardwareCodenameConflictFiresOnRegisteredForeignCodename",
            "TestHardwareCodenameConflictReachesTheScoreDocument",
            "TestHardwareCodenameConflictSilentForPlatformNames",
        ],
        expect="TestHardwareCodenameConflictFiresOnRegisteredForeignCodename 必须红",
    ),

    # ---------------- 屏幕 / 窗口几何 ----------------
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
        key="window_bounds",
        file="cmd/sigmark/window_bounds.go",
        why="面积容差 5% 收回 2%——这正好是文件注释里写的「第一版」错值：导航栏那 60px "
            "（+2.6%）会被判成缺陷。",
        find="if windowArea <= displayArea*1.05 {",
        replace="if windowArea <= displayArea*1.02 {",
        tests=[
            "TestWindowFitsDisplaySilentOnRealValues",
            "TestWindowLargerThanDisplayFiresOnOverflow",
        ],
        expect="TestWindowFitsDisplaySilentOnRealValues 必须红（1080×2400 窗口配 1080×2340 屏幕）",
    ),
    Mutation(
        key="runtime_heap_limit",
        file="cmd/sigmark/runtime_consistency.go",
        why="堆上限的 1 MiB 余量改成 -1（`limit+1` → `limit-1`）——allocated == max 的诚实"
            "边界被算成「分配量超上限」。",
        find="if allocated <= limit+1 {",
        replace="if allocated <= limit-1 {",
        tests=[
            "TestHeapLimitSilentOnRealValues",
            "TestHeapLimitFlagsAllocationAboveCap",
            "TestHeapFreeIsNotCheckedAgainstMax",
        ],
        expect="TestHeapLimitSilentOnRealValues 必须红（256.0 == 256.0 被判矛盾）",
    ),
    Mutation(
        key="runtime_refresh_mode",
        file="cmd/sigmark/runtime_consistency.go",
        why="刷新率「在模式列表里」的判定方向反转：`diff<0.5 && diff>-0.5` 改成"
            "`diff>0.5 || diff<-0.5`——命中时就返回沉默，等于判据整条反了。",
        find="if diff := refresh - rate; diff < 0.5 && diff > -0.5 {",
        replace="if diff := refresh - rate; diff > 0.5 || diff < -0.5 {",
        tests=[
            "TestRefreshModeFlagsRateOutsideModes",
            "TestRefreshModeSilentOnRealValues",
        ],
        expect="TestRefreshModeFlagsRateOutsideModes 必须红（120Hz 不在 60/90 里却沉默了）",
    ),

    # ---------------- 无线 / ABI / 编解码器 ----------------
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
        key="codec_vendor",
        file="cmd/sigmark/codec_vendor.go",
        why="`codecVendorOf` 的厂商名单里删掉 exynos——三星形状伪装（hardware=qcom 配 "
            "c2.exynos）从此认不出「明确是别家」，整条判据只剩 qti/mtk 两个分支。",
        find='case "qti", "exynos", "mtk":',
        replace='case "qti", "mtk":',
        tests=[
            "TestCodecVendorFlagsMismatch",
            "TestCodecVendorSilentOnRealValues",
            "TestCodecVendorPassesUnknownComponents",
        ],
        expect="TestCodecVendorFlagsMismatch 必须红（qcom 配 c2.exynos 不再出声）",
    ),
    Mutation(
        key="codec_family_asset",
        file="cmd/sigmark/codec_family_asset.go",
        why="「两种以上明确族才算冲突」的阈值从 2 改到 3——同一资产下 qti + exynos 并存"
            "（那正是 2026-12-08 实测到的形状）不再判冲突。",
        find="case explicit >= 2:",
        replace="case explicit >= 3:",
        tests=[
            "TestCodecFamilyConflictAcrossReports",
            "TestCodecFamilySingleFamilyIsNotAConflict",
            "TestCodecFamilyUnknownDoesNotCount",
        ],
        expect="TestCodecFamilyConflictAcrossReports 必须红（两个明确族被判成不冲突）",
    ),

    # ---------------- 传感器 / SELinux / 核数 / 启动 ----------------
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
    Mutation(
        key="selinux_domain",
        file="cmd/sigmark/selinux_domain.go",
        why="只放行 `untrusted_app` 字面量、把后缀白名单改成谁也匹配不上的 `untrusted_app_v`——"
            "Android 按 targetSdk 加后缀，于是每一台真实设备都会报「特权上下文」。"
            "（保留 HasPrefix 调用是刻意的：这个文件只用到 strings.HasPrefix 这一处，"
            "整段删掉会让 `strings` 变成未使用导入、变异编译不过，那就证明不了任何事。）",
        find='if domain == "untrusted_app" || strings.HasPrefix(domain, "untrusted_app_") {',
        replace='if domain == "untrusted_app" || strings.HasPrefix(domain, "untrusted_app_v") {',
        tests=[
            "TestSelinuxDomainSilentOnUntrustedAppVariants",
            "TestSelinuxDomainFlagsPrivilegedContexts",
        ],
        expect="TestSelinuxDomainSilentOnUntrustedAppVariants 必须红（untrusted_app_32 被误报）",
    ),
    Mutation(
        key="cpu_core_count",
        file="cmd/sigmark/cpu_core_count.go",
        why="`cores <= configured` 改成 `cores < configured`——8/8、9/9 这种「全部核可用」的"
            "真实组合被当成矛盾。",
        find="if cores <= configured {",
        replace="if cores < configured {",
        tests=[
            "TestCoresSilentOnRealValues",
            "TestCoresCannotExceedConfigured",
            "TestCoresSilentWhenMissing",
        ],
        expect="TestCoresSilentOnRealValues 必须红（8/8 与 9/9 被误报）",
    ),
    Mutation(
        key="boot_state_vocabulary",
        file="cmd/sigmark/boot_state.go",
        why="词表判断取反（`!known` → `known`）——认识的取值被报成「不认识」，"
            "不认识的取值反而沉默。词表这条通道彻底反了。",
        find="if _, _, known := propertyBootVocabulary(state); !known {",
        replace="if _, _, known := propertyBootVocabulary(state); known {",
        tests=[
            "TestBootStateFlagsUnknownValues",
            "TestBootStateSilentOnRealAndPlausibleValues",
        ],
        expect="TestBootStateFlagsUnknownValues 必须红（purple 不再报缺口）",
    ),
    Mutation(
        key="boot_state_verity",
        file="cmd/sigmark/boot_state.go",
        why="`green ⇒ enforcing` 那条判据的触发条件换成 orange——green + logging 真机不会出现"
            "的组合从此沉默。",
        find='if state != "green" {',
        replace='if state != "orange" {',
        tests=[
            "TestBootStateFlagsVerifiedWithoutEnforcingVerity",
            "TestBootStateSilentOnRealAndPlausibleValues",
        ],
        expect="TestBootStateFlagsVerifiedWithoutEnforcingVerity 必须红（green+logging 沉默）",
    ),

    # ---------------- 报告来源 / 位宽 / GLES / 显示 ----------------
    Mutation(
        key="app_provenance_package",
        file="cmd/sigmark/app_provenance.go",
        why="包名判断反转（`pkg != sigmarkPackageName` → `==`）——我们自己的包名被报成"
            "外来包，别人的 pkg 反而放行。",
        find='if pkg := identityComparableForm(parameterValue(parameters, "app.package")); pkg != "" && pkg != sigmarkPackageName {',
        replace='if pkg := identityComparableForm(parameterValue(parameters, "app.package")); pkg != "" && pkg == sigmarkPackageName {',
        tests=[
            "TestProvenanceFlagsForeignPackage",
            "TestProvenanceSilentOnKnownBuilds",
        ],
        expect="TestProvenanceFlagsForeignPackage 必须红（com.evil.collector 不再报缺口）",
    ),
    Mutation(
        key="app_provenance_signer",
        file="cmd/sigmark/app_provenance.go",
        why="已知签名表判断取反（`known` → `!known`）——debug keystore 那份诚实报告"
            "被报成「签名未知」。",
        find="if _, known := knownSignerSha256[cert]; known {",
        replace="if _, known := knownSignerSha256[cert]; !known {",
        tests=[
            "TestProvenanceFlagsUnknownSigner",
            "TestProvenanceSilentOnKnownBuilds",
        ],
        expect="TestProvenanceFlagsUnknownSigner 必须红（未知签名不再报缺口）",
    ),
    Mutation(
        key="process_bitness",
        file="cmd/sigmark/process_bitness.go",
        why="64 位 arch 名单里删掉 aarch64——库里 5/5 的真实值就是 `64 / aarch64 / arm64-v8a`，"
            "判据从此对每一台真实设备报「64 位进程跑 32 位架构」。",
        find='case "aarch64", "arm64", "armv8", "x86_64", "amd64":',
        replace='case "arm64", "armv8", "x86_64", "amd64":',
        tests=[
            "TestBitnessSilentOnRealAndPlausibleValues",
            "TestBitnessFlags32BitArchWith64BitProcess",
            "TestBitnessFlagsMissingSixtyFourBitAbi",
        ],
        expect="TestBitnessSilentOnRealAndPlausibleValues 必须红（aarch64 不再算 64 位）",
    ),
    Mutation(
        key="gles_version",
        file="cmd/sigmark/gles_version.go",
        why="「只在探测通过时比」这个前提被改成只认 `n/a`——探测失败（fail）留下的残值"
            "被拿去比，得出「版本不符」的假结论。",
        find='if identityComparableForm(parameterValue(parameters, "runtime.glesProbeResult")) != "pass" {',
        replace='if identityComparableForm(parameterValue(parameters, "runtime.glesProbeResult")) == "n/a" {',
        tests=[
            "TestGlesVersionSilentOnRealAndPlausibleValues",
            "TestGlesVersionFlagsDeclaredVsActual",
        ],
        expect="TestGlesVersionSilentOnRealAndPlausibleValues 必须红（probeResult=fail 那档被误报）",
    ),
    Mutation(
        key="display_default_resolution",
        file="cmd/sigmark/display_default.go",
        why="旋转豁免被删（`rotated := false`）——同一块屏横竖互换被判成分辨率不符，"
            "折叠机/横屏采集全部中招。",
        find="rotated := width == defaultHeight && height == defaultWidth",
        replace="rotated := false",
        tests=[
            "TestDisplayDefaultResolutionSilent",
            "TestDisplayDefaultResolutionFlagsMismatch",
        ],
        expect="TestDisplayDefaultResolutionSilent 必须红（1080×2400 对 2400×1080 被误报）",
    ),
    Mutation(
        key="display_default_refresh",
        file="cmd/sigmark/display_default.go",
        why="刷新率容差 0.5 Hz 收紧到 0.05 Hz——60.0 与 59.94 这类标称差被算成不符。",
        find="if diff := declared - actual; diff < 0.5 && diff > -0.5 {",
        replace="if diff := declared - actual; diff < 0.05 && diff > -0.05 {",
        tests=[
            "TestDefaultDisplayRefreshSilent",
            "TestDefaultDisplayRefreshFlagsMismatch",
        ],
        expect="TestDefaultDisplayRefreshSilent 必须红（60.0 vs 59.94 被误报）",
    ),
    Mutation(
        key="android_release",
        file="cmd/sigmark/android_release.go",
        why="标准映射表里 API 13 的 API 级别写成 34——`13` 与 `34` 从此被认成一对，"
            "而 `13/33`（真实配对）被判成矛盾。",
        find='case "13":\n\t\treturn 33, true',
        replace='case "13":\n\t\treturn 34, true',
        tests=[
            "TestReleaseApiSilentOnCorrectAndUnknownPairs",
            "TestReleaseApiFlagsMismatch",
        ],
        expect="TestReleaseApiSilentOnCorrectAndUnknownPairs 必须红（13/33 这对真实值被误报）",
    ),
    Mutation(
        key="graphics_stack",
        file="cmd/sigmark/graphics_stack.go",
        why="`vendor=Qualcomm ⇒ renderer 含 adreno` 的判定改成恒真——把 GPU 字符串改成另一家"
            "（Mali-G78 配 Qualcomm）这种最省事的伪装从此抓不到。",
        find='return strings.Contains(renderer, "adreno")',
        replace="return true",
        tests=[
            "TestGraphicsStackFlagsVendorRendererMismatch",
            "TestGraphicsStackSilentOnRealCombinations",
            "TestGraphicsStackPassesUnknownVendors",
        ],
        expect="TestGraphicsStackFlagsVendorRendererMismatch 必须红（Qualcomm + Mali 沉默了）",
    ),

    # ---------------- 行为轴（axis_behavior.go） ----------------
    Mutation(
        key="axis_behavior_firmware_denied_points",
        file="cmd/sigmark/axis_behavior.go",
        why="「被拒绝读取」的定价从 10 改到 35（与确认虚拟机同价）——MDM/加固 ROM 会被"
            "当成已定罪的模拟器。这条变异检验的是账本表与「拒绝≠定罪」的守卫。",
        find="const firmwareReadDeniedPoints = 10",
        replace="const firmwareReadDeniedPoints = 35",
        tests=[
            "TestFirmwareReadDeniedOnEitherChannelLeavesATrace",
            "TestScoreDeductionTableMatchesTheDocumentedContract",
        ],
        expect="TestFirmwareReadDeniedOnEitherChannelLeavesATrace 必须红（拒绝被定价成 35）",
    ),
    Mutation(
        key="axis_behavior_firmware_virtual_points",
        file="cmd/sigmark/axis_behavior.go",
        why="确认虚拟机的固件通道定价从 35 压到 10——「DMI 表/虚拟驱动」这条最强证据"
            "掉到与「拒绝读取」同价，「拒绝」与「确认」在账本上再也分不开。",
        find="const firmwareVirtualPoints = 35",
        replace="const firmwareVirtualPoints = 10",
        tests=[
            "TestFirmwareReadDeniedOnEitherChannelLeavesATrace",
            "TestDmiIdentityAloneIsDecisive",
        ],
        expect="TestFirmwareReadDeniedOnEitherChannelLeavesATrace 必须红（拒绝价 == 确认价）",
    ),
    Mutation(
        key="axis_behavior_structural_points",
        file="cmd/sigmark/axis_behavior.go",
        why="结构型虚拟证据（cpuInfo 自相矛盾 / boardPlatform 是通用名）的定价从 35 压到 5——"
            "同一条事实的三条通道里，只有这一条的价格被改掉。",
        find="const structuralVirtualPoints = 35",
        replace="const structuralVirtualPoints = 5",
        tests=[
            "TestScoreDecisiveKeepsItsValueWhenTheDeclarationAxisIsBlind",
            "TestScoreDecisiveValueIsRecomputableFromThePrintedAxes",
            "TestQemuBootFlagYieldsToOneCauseOneDeduction",
            "TestErasingEveryChannelLiftsTheBandAndDropsTheCap",
            "TestScoreDeductionTableMatchesTheDocumentedContract",
        ],
        expect="TestScoreDecisiveKeepsItsValueWhenTheDeclarationAxisIsBlind 必须红"
               "（LDPlayer 锚点的发布值被钉在 71 = 行为轴 100−35 折算出来的数；把 35 改成 5，71 就没了）",
    ),
    Mutation(
        key="axis_behavior_qemu_flag_value",
        file="cmd/sigmark/axis_behavior.go",
        why="bootloader 自报 QEMU 的取值从 \"1\" 改成 \"true\"——AOSP 写的就是 \"1\"，"
            "这条通道从此永不命中。",
        find='if strings.TrimSpace(*p.Value) != "1" {',
        replace='if strings.TrimSpace(*p.Value) != "true" {',
        tests=[
            "TestQemuBootFlagAloneIsDecisive",
            "TestQemuBootFlagZeroIsAClaimOfCleanlinessAndSilent",
            "TestQemuBootFlagConvictsWhenTheOlderChannelsAreScrubbed",
        ],
        expect="TestQemuBootFlagAloneIsDecisive 必须红（bootQemu=1 不再扣分）",
    ),
    Mutation(
        key="axis_behavior_qemu_gap_zero",
        file="cmd/sigmark/axis_behavior.go",
        why="「bootQemu=0」那一档的原因码分支改名（`case \"0\"` → `case \"0x0\"`）——"
            "「照实说了 0」被降级成「取值不认识」，两种完全不同的现场被压成一个名字。",
        find='case "0":',
        replace='case "0x0":',
        tests=[
            "TestScoreZeroBootFlagIsNamedNotPriced",
            "TestScoreUnrecognisedBootFlagIsNamed",
            "TestScoreQemuOneStaysPricedNotGapped",
        ],
        expect="TestScoreZeroBootFlagIsNamedNotPriced 必须红（0 被报成 UNRECOGNISED_BOOT_FLAG）",
    ),

    # ---------------- 声明轴（axis_declaration.go） ----------------
    Mutation(
        key="axis_declaration_timeline_tolerance",
        file="cmd/sigmark/axis_declaration.go",
        why="补丁日期窗口从 90 天收回 1 天——正好是文件注释里记录的「第一版」错值：原版 "
            "Pixel 6 的正常 21 天节奏会被判成时间线矛盾。",
        find="const declarationTimelineTolerance = 90 * 24 * time.Hour",
        replace="const declarationTimelineTolerance = 24 * time.Hour",
        tests=[
            "TestScoreDeclarationTimelineWindow",
            "TestScoreDeclarationTimelinePatchAfterBuildIsAPaidFinding",
            "TestScoreDeclarationTimelineComparesInUTC",
        ],
        expect="TestScoreDeclarationTimelineWindow 必须红（+21 天与 +90 天两档诚实样本被误报）",
    ),
    Mutation(
        key="axis_declaration_freq_unavailable",
        file="cmd/sigmark/axis_declaration.go",
        why="频率表「问了没读到」那条分支改名（`case \"UNAVAILABLE\"` → 不存在的状态）——"
            "UNAVAILABLE 掉进 default 被当成「这一行根本不在档」，缺口消失，报告上像没这条通道。",
        find='case "UNAVAILABLE":',
        replace='case "UNAVAILABLE_OFF":',
        tests=[
            "TestScoreFreqTableIsSilentOnlyWhenTheRowWasNeverCollected",
            "TestScoreFreqTableRestrictedIsAGap",
        ],
        expect="TestScoreFreqTableIsSilentOnlyWhenTheRowWasNeverCollected 必须红（缺口消失）",
    ),
    Mutation(
        key="axis_declaration_attestation_direction",
        file="cmd/sigmark/axis_declaration.go",
        why="认证冲突的第一个 case 反转（`claimsLocked && certifiedOpen` → 再与 `certifiedLocked` 求与，"
            "这个与项永远为假）——「属性说已验证、证书说未验证」这个最重要的一对从此沉默。",
        find="case claimsLocked && certifiedOpen:",
        replace="case claimsLocked && certifiedOpen && certifiedLocked:",
        tests=[
            "TestAttestationConflictChargesAGreenClaimAgainstAnUnverifiedCertificate",
            "TestAttestationConflictIsSilentWhenTheTwoSidesAgree",
            "TestAttestationConflictChargesAnOpenClaimAgainstAVerifiedCertificate",
        ],
        expect="TestAttestationConflictChargesAGreenClaimAgainstAnUnverifiedCertificate 必须红",
    ),

    # ---------------- 使用轴（axis_usage.go） ----------------
    Mutation(
        key="axis_usage_boot_ceiling",
        file="cmd/sigmark/axis_usage.go",
        why="「开机次数很少」的上限从 2 收到 1——bootCount=2 的诚实重置机与 "
            "LDPlayer 实测样本（bootCount 2）全部掉出 U1/U2。",
        find="const usageFreshBootCeiling = 2",
        replace="const usageFreshBootCeiling = 1",
        tests=[
            "TestScoreUsageFreshBootOnAgedRom",
            "TestScoreUsageAgedRomIsRelativeToCapture",
        ],
        expect="TestScoreUsageFreshBootOnAgedRom 必须红（bootCount=2 不再触发）",
    ),
    Mutation(
        key="axis_usage_aged_years",
        file="cmd/sigmark/axis_usage.go",
        why="「老 ROM」窗口从 3 年拉到 30 年——cutoff 退到 1996 年，任何真实分区日期都不再算老，"
            "U1 彻底静默。",
        find="const usageAgedRomYears = 3",
        replace="const usageAgedRomYears = 30",
        tests=[
            "TestScoreUsageAgedRomIsRelativeToCapture",
            "TestScoreUsageFreshBootOnAgedRom",
        ],
        expect="TestScoreUsageAgedRomIsRelativeToCapture 必须红（2021 分区 + 2024 采样不再算老）",
    ),

    # ---------------- 脚本自检：等价变异 ----------------
    Mutation(
        key="equivalent_selfcheck",
        file="cmd/sigmark/axis_behavior.go",
        why="**等价变异（自检用）**：给常量加一行注释，改动了文本但行为完全不变。"
            "它必须被判成「空转」——如果它被报成「抓住」，说明脚本把别的东西当成了自己的功劳。",
        find="const qemuBootFlagPoints = 35",
        replace="const qemuBootFlagPoints = 35 // mutation_check：等价变异，只改文本不改行为",
        tests=[
            "TestQemuBootFlagAloneIsDecisive",
            "TestQemuBootFlagZeroIsAClaimOfCleanlinessAndSilent",
        ],
        expect="**一条都不许红**：等价变异必须被正确判成「空转」，不能冒充「抓住」",
        equivalent=True,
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


def run(cmd: list[str], cwd: str, timeout: int = 900) -> tuple[int, str]:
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
    note: str = ""          # 空转时的说明
    equivalent: bool = False


def test_cmd(mut: Mutation, full_suite: bool) -> list[str]:
    """变异后要跑的那条 go test 命令。

    full_suite=True 时跑**整个包**（不 -run 过滤）。它专门用来给「空转」下铁结论：
    只挑几条测试跑，只能证明「挑的这几条没抓到」；跑全套才能说「这个包没有任何守卫抓到它」。
    """
    base = ["go", "test", PACKAGE, "-count=1"]
    if full_suite:
        return base
    return ["go", "test", PACKAGE, "-run", mut.run_regex(), "-count=1"]


def apply_mutation(mut: Mutation, dry_run: bool, full_suite: bool = False) -> Result | None:
    path = os.path.join(BACKEND, mut.file)
    if not os.path.isfile(path):
        print(f"  [错误] 目标文件不存在：{path}")
        return Result(key=mut.key, caught=False, invalid="文件不存在", equivalent=mut.equivalent)

    original = read_text(path)
    original_sha = sha(original)
    hits = original.count(mut.find)
    print(f"  文件：{mut.file}")
    print(f"  改动：{summarize(mut.find)}  →  {summarize(mut.replace)}")
    print(f"  该片段在文件中出现 {hits} 次")
    if hits != 1:
        # 不允许「大概改一处」：命中次数不是 1 就无法保证可逆
        print(f"  [拒绝] 片段命中次数 {hits} != 1，变异不可逆，跳过（记为无效变异）")
        return Result(key=mut.key, caught=False, invalid=f"find 命中 {hits} 次，不是唯一",
                      equivalent=mut.equivalent)

    mutated = original.replace(mut.find, mut.replace, 1)
    # 3) 落盘之前就把 diff 打出来：让读者先看清「改的是什么」再看到结果
    diff = unified(original, mutated, mut.file)
    print("  --- diff（改之前先给你看）---")
    for line in diff.rstrip("\n").splitlines():
        print("  " + line)
    if dry_run:
        print("  （--dry-run：不落盘）")
        return None

    try:
        write_text(path, mutated)
        # 4) 必须仍能编译：编译不过的变异证明不了任何东西
        code, output = run(["go", "build", "./..."], BACKEND)
        if code != 0:
            print("  [无效变异] 变异后编译失败——这不算「被抓住」")
            for line in tail(output, 12):
                print("    " + line)
            return Result(key=mut.key, caught=False, invalid="变异后 go build 失败",
                          equivalent=mut.equivalent)

        # 5) 跑相关测试（或全套）；-count=1 关掉结果缓存
        code, output = run(test_cmd(mut, full_suite), BACKEND)
        red = failing_tests(output)
        if code == 0:
            scope = "整个包的测试套件" if full_suite else "挑出来的这批测试"
            print(f"  [空转] {scope}仍然全绿 —— 这条判据没有守卫（或这次改的是等价变异）")
            return Result(key=mut.key, caught=False,
                          note=f"变异后{scope}全绿", equivalent=mut.equivalent)

        if build_failed(output) or not red:
            print("  [无效变异] 测试二进制编译失败 / 未能解析出失败测试名")
            for line in tail(output, 12):
                print("    " + line)
            return Result(
                key=mut.key, caught=False,
                invalid="测试构建失败" if build_failed(output) else "未解析到失败测试名",
                equivalent=mut.equivalent,
            )

        print(f"  [变红] {len(red)} 个测试红了：")
        for name in red:
            print(f"    - {name}")
        return Result(key=mut.key, caught=True, red=red, equivalent=mut.equivalent)
    finally:
        # 7) 无论走到哪一步都必须恢复，并核验字节级一致
        #
        # 先确认「盘上还是我写进去的那一版」。这个仓库是多人/多 agent 共用同一个工作目录的，
        # 如果在我跑测试的这十几秒里有别人改了同一个文件，直接写回我的备份会**覆盖对方的改动**。
        # 那种情况下宁可不恢复（对方的那一版才是最新意图），停下来报冲突。
        current = read_text(path)
        if current != mutated:
            raise SystemExit(
                f"[致命] {mut.file} 在我施加变异期间被外部改动（内容既不是原文也不是我的变异版）。"
                f"为避免覆盖别人的工作，本脚本**停止且不写回**。请人工确认该文件后再重跑。"
            )
        write_text(path, original)
        restored = read_text(path)
        if sha(restored) != original_sha:
            # 恢复失败是脚本事故，不是判据结论
            raise SystemExit(
                f"[致命] {mut.file} 恢复失败：sha256 与备份不一致，请立即找回该文件"
            )


def summarize(fragment: str) -> str:
    if fragment == "":
        return "（删除）"
    text = fragment.replace("\n", "\\n").replace("\t", "\\t").strip()
    return text if len(text) <= 72 else text[:69] + "..."


def tail(text: str, count: int) -> list[str]:
    lines = [line for line in text.strip().splitlines() if line.strip()]
    return lines[-count:]


# ---------------------------------------------------------------------------
# 主流程
# ---------------------------------------------------------------------------
def print_targets(selected: list[Mutation]) -> None:
    print("=" * 100)
    print(f"可变异目标表（{len(selected)} 条）")
    print("=" * 100)
    print(f"{'key':<38} {'file':<40} 预期测试")
    print("-" * 100)
    for mut in selected:
        print(f"{mut.key:<38} {mut.file:<40} {short_expect(mut.expect)}")
        if mut.equivalent:
            print("    （等价变异：预期结果 = 空转，用来验脚本不会把「没红」报成「抓住」）")


def short_expect(expect: str) -> str:
    for token in expect.replace("**", " ").split():
        if token.startswith("Test"):
            return token.rstrip("，,、）)")
    return expect[:60]


def main() -> int:
    parser = argparse.ArgumentParser(
        description="变异测试：改坏判据，验证测试会红（空转守卫检测）"
    )
    parser.add_argument("--dry-run", action="store_true", help="只打印计划与 diff，不修改任何文件")
    parser.add_argument("--only", default="", help="只跑匹配的变异（按 key 或文件名词子串）")
    parser.add_argument("--list-targets", action="store_true", help="只列出可变异目标表")
    parser.add_argument(
        "--keep-going", default="true", choices=["true", "false"],
        help="true=全部跑完再下结论（默认）；false=遇到第一条真正的空转就停",
    )
    parser.add_argument(
        "--full-suite", action="store_true",
        help="变异后跑整个包的测试套件（不给「空转」留「只是没挑对测试」的余地）",
    )
    args = parser.parse_args()

    selected = MUTATIONS
    if args.only:
        needle = args.only.lower()
        selected = [m for m in MUTATIONS if needle in m.key or needle in m.file.lower()]
        if not selected:
            print(f"[错误] --only {args.only!r} 没有匹配到任何变异")
            return 2

    if args.list_targets:
        print_targets(selected)
        return 0

    print("=" * 78)
    print("SigMark 变异测试：改坏判据 → 看测试会不会红")
    print(f"  后端目录 : {BACKEND}")
    print(f"  测试包   : {PACKAGE}")
    print(f"  变异数量 : {len(selected)}（其中等价变异 "
          f"{sum(1 for m in selected if m.equivalent)} 条，用于自检）")
    if args.dry_run:
        print("  模式     : --dry-run（只打印计划与 diff，不碰任何文件）")
    print("=" * 78)

    if not args.dry_run:
        if not os.path.isfile(os.path.join(BACKEND, "go.mod")):
            print("[错误] backend/go.mod 不存在，脚本位置不对")
            return 2
        # 前置基线：原样状态下这批测试必须是绿的，否则「变红」没有意义
        print("\n[0/4] 前置基线：原样跑一遍全部相关测试（-count=1，禁用缓存）")
        if args.full_suite:
            code, output = run(["go", "test", PACKAGE, "-count=1"], BACKEND)
        else:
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
        print(f"[{index}/{len(selected)}] 变异 {mut.key}"
              + ("（等价变异自检）" if mut.equivalent else ""))
        print(f"  为什么这算「改坏」：{mut.why}")
        print(f"  预期             ：{mut.expect}")
        print(f"  会被跑的测试     ："
              + ("整个包的测试套件（--full-suite）" if args.full_suite
                 else ', '.join(mut.tests)))
        outcome = apply_mutation(mut, args.dry_run, args.full_suite)
        if outcome is None:  # dry-run
            continue

        if not args.dry_run:
            # 恢复后必须回到绿，否则前面的「红」可能是环境污染
            code, output = run(test_cmd(mut, args.full_suite), BACKEND)
            if code != 0:
                print("  [致命] 恢复原文件后测试仍然红——环境已被污染，停止")
                for line in tail(output, 12):
                    print("    " + line)
                return 2
            print("  恢复后重跑：绿 ✓（文件 sha256 与测试都回到原状）")

        results.append(outcome)
        # keep-going=false 只对「真正的空转」生效：等价变异空转是预期内的
        if not outcome.caught and not outcome.equivalent and args.keep_going == "false":
            print("  遇到空转变异，按 --keep-going=false 停止")
            break

    if args.dry_run:
        print()
        print("=" * 78)
        print("dry-run 结束：未修改任何文件，退出码 0")
        return 0

    # ---- 结论 ----
    caught = [r for r in results if r.caught and not r.equivalent]
    idled = [r for r in results if not r.caught and not r.invalid and not r.equivalent]
    equiv_ok = [r for r in results if r.equivalent and not r.caught and not r.invalid]
    equiv_bad = [r for r in results if r.equivalent and (r.caught or r.invalid)]
    invalid = [r for r in results if r.invalid]

    print()
    print("=" * 100)
    print("结果表")
    print("=" * 100)
    header = f"{'判据 / 变异':<40} {'预期测试':<52} {'实际':<8}"
    print(header)
    print("-" * 100)
    by_key = {m.key: m for m in selected}
    for r in results:
        mut = by_key.get(r.key)
        expect = short_expect(mut.expect) if mut else "?"
        if r.invalid:
            verdict = "无效"
        elif r.equivalent:
            verdict = "空转(预期)" if not r.caught else "误判抓住"
        else:
            verdict = "抓住" if r.caught else "空转"
        print(f"{r.key:<40} {expect:<52} {verdict:<8}")
        if r.red:
            print(f"    变红：{', '.join(r.red)}")
        if r.invalid:
            print(f"    无效原因：{r.invalid}")

    print()
    print("=" * 78)
    print("结论")
    print("=" * 78)
    print(f"  抓住（守卫是活的）        ：{len(caught)}")
    print(f"  空转（改坏了没测试变红）  ：{len(idled)}")
    print(f"  等价变异自检              ：{len(equiv_ok)} 条判成空转 ✓"
          + (f"，{len(equiv_bad)} 条被误判 ✗" if equiv_bad else ""))
    print(f"  无效变异                  ：{len(invalid)}")
    print()
    print(f"  守卫自检：find 唯一命中 ✓ | -count=1 禁用缓存 ✓ | 恢复后 sha256 一致 ✓ | "
          f"外部改动保护 ✓")
    if idled:
        print()
        print("  【空转】这些判据被改坏后没有任何测试变红——这就是要报告的真问题：")
        for r in idled:
            mut = by_key[r.key]
            print(f"    ✗ {r.key}")
            print(f"       预期本应红：{mut.expect}")
            print(f"       实际        ：{r.note}")
    if equiv_bad:
        print()
        print("  【脚本自检失败】等价变异被判成了「抓住」/「无效」——不是判据的问题，是脚本的问题：")
        for r in equiv_bad:
            print(f"    ! {r.key}: {r.invalid or '测试红了：' + ', '.join(r.red)}")
    if invalid:
        print()
        print("  【无效变异】证明不了任何事，需要先修变异本身：")
        for r in invalid:
            print(f"    ? {r.key:<38} {r.invalid}")

    if idled or invalid or equiv_bad:
        print()
        print("退出码 1：存在空转 / 无效变异 / 等价变异被误判")
        return 1
    print()
    print(f"退出码 0：这 {len(caught)} 条判据的守卫都不空转，等价变异也判对了")
    return 0


if __name__ == "__main__":
    sys.exit(main())
