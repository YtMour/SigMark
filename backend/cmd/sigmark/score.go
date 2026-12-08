package main

import (
	"encoding/base64"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Device security score, rule version sigmark-score/1.
//
// This file is a projection, not a second verdict engine. Every number below is
// derived from a profileLabel that profileSignals() already produced (plus the two
// usage fields, which no label covers yet); nothing re-reads a raw parameter to
// re-decide whether a device is modified. That keeps one source of truth: if
// hardware_facts.go changes its mind, the score follows automatically.
//
// The nine rules (R1..R9) are implemented one by one and each has its own test in
// score_test.go.
//
// Version history — the rule is "a change that moves a device's band bumps this".
//
//	/1  initial projection: three axes, R1..R11, decisive caps.
//	/2  U2 lands: `system.initialSdk` now participates in FRESH_BOOT_ON_AGED_ROM, and the
//	    usage axis becomes decidable on an aged *device* even when its *image* is current.
//	    This is a genuine verdict change, not a shape change: a device with bootCount ≤ 2,
//	    an unreadable partition date and a 2017-era SDK moves from `?`/not-decidable to a
//	    real deduction. Bumping the version is what tells a stale frontend to stop
//	    colouring with older thresholds (see web/src/score-view.ts scoreVersion).
//	/3  one-sided identity becomes evidence: an `identity_conflict` label is now `hit` when
//	    both sides of a pair were read successfully and only one produced a value, where
//	    before that pair was skipped and the label fell to `insufficient`. Verdict change,
//	    not a shape change: measured on a clean baseline, a confirmed 90/D disguise used to
//	    wash back to 100/A by blanking one property, and now stays 90/D. Bumped together with
//	    profileVersion (/8 → /9) because the label's state mapping is what moved.
//	/4  structural virtual evidence: VIRTUAL_BUILD_MARKERS asks whether cpu.hardware /
//	    system.product / system.device look like an emulator, and those three strings are
//	    chosen by the device under examination — so an emulator that ships plausible values
//	    answers "no" and the 35-point decisive rule never fires. Measured on LDPlayer 9:
//	    qcom / RMX5010 / unicorn, band `?`. Two channels that are not name matches now run
//	    alongside it: cpu.cpuInfo naming a desktop part (a /proc read the emulator passes
//	    through from its host) and system.boardPlatform being a generic build string rather
//	    than a SoC codename (a build artifact). Same 35 points, same decisive cap, and
//	    mutually exclusive with the marker rule so one cause is never charged twice.
//	    Verdict change, not a shape change: the same archived report moves `?` → D.
//	    profileVersion stays /9 — the label layer did not move, the score layer reads the
//	    new evidence straight from parameters.
//	/5  two fixes found by replaying the LDPlayer 9 capture that /4 was built for:
//	    (a) a decisive hit no longer withholds `value`. The declaration-blind withhold (R10)
//	    fired on that report — declaration coverage 0.33, no deduction — and dropped the
//	    number even though `band` was already D and overall coverage was 0.73. R10 exists to
//	    stop an unlooked-at 40%-weight axis from publishing a comfortable A; once a decisive
//	    cap has fixed the band at D there is no comfort left to protect, and the number is
//	    the only remaining sort key (§13 F5 says exactly that). So the withhold now applies
//	    only when nothing else has decided the band.
//	    (b) FRESH_BOOT_ON_AGED_ROM is no longer charged on a device already identified as
//	    virtual. LDPlayer reports initialSdk 28 against an android-14 image and bootCount 2,
//	    so U2 priced it 12 points — but "the image's first_api_level disagrees with the
//	    system image" is what an emulator *is*, not a disguise. The same fact is already
//	    charged 35 points decisively on the behaviour axis, and one cause must not be
//	    charged twice. The suppression is one-way: on real hardware the rule is untouched.
//	    Both are verdict changes for archived emulator reports (the LDPlayer capture moves
//	    from `value: null` to 71, and its usage axis from 88 to 100), so the version moves.
//	/6  three new judgement rules, each of which can move a report across the A/B boundary on
//	    its own. R11 says any deduction costs the top band, so the published delta is small while
//	    the band delta is not — which is exactly the shape that needs a version bump rather than a
//	    client constant left alone.
//	    (a) DECLARATION_TIMELINE_INVERSION (5, declaration axis): `system.patch` newer than
//	    `system.buildTime` is a date that cannot be true — a ROM cannot ship a fix that did not
//	    exist when it was compiled. Measured on the MI 8 anchor: 100/A becomes 98/B. Five axis
//	    points are two published points, so the number barely moves and the band still drops.
//	    (b) FIRMWARE_READ_DENIED (10, behavior axis): the DMI table and the module listing were
//	    refused. Before this, "the device would not say" priced at zero, which told an attacker
//	    that refusing the read is free. It is not: a refusal is the absence of an answer, and the
//	    absence is now worth ten points.
//	    (c) SOC_FREQ_TABLE_MISMATCH (12, declaration axis): the kernel's own OPP ladder disagrees
//	    with the declared SoC. `scaling_available_frequencies` comes from the device tree at boot
//	    and setprop cannot reach it, so it is an independent witness against ro.board.platform.
//	    All three change band placement for new reports, so the version moves.
//
// /7 — evidenceTier stops trusting a string and starts reading a verdict.
//
//	Until now `evidenceTier` was decided by looking for a phrase in the device's own summary:
//	if the summary said the root was a Google hardware root, the tier said ATTESTED. That is
//	the device vouching for itself, and it was the one place in the whole projection where a
//	self-description was promoted to evidence. It now goes through attestationEvidence() and
//	tierForState(): ATTESTED comes only from VERIFIED, and VERIFIED requires a chain that the
//	server actually verified, that roots in Google hardware, and that answered a challenge.
//
//	Two consequences worth stating in the version note, because both are visible:
//	(a) every report captured so far drops to SELF_REPORTED, because the client archives a
//	    sentence and never the chain bytes. The tier did not get worse; the old ATTESTED was
//	    never earned. Reports now carry evidenceTierNote and attestationState saying so.
//	(b) ATTESTATION_CONFLICT (15, declaration axis) prices the case where the boot state the
//	    device reports contradicts the boot state the attestation record implies. On an
//	    emulator the contradiction is already priced as VIRTUAL_BUILD_MARKERS, so the rule
//	    stays silent there (one cause, one deduction).
//
//	The band arithmetic is untouched, so old and new reports stay comparable; what changed is
//	which tier they can claim. That still counts as a verdict change, which is why the version
//	moved rather than staying at /6.
//
// /8 — one new decisive cap, inside the branch that already collected 30 points.
//
//	DECISIVE_PROFILE_UNMATCHED: the declared SoC is registered, and at least one *identity*
//	channel (cpu_core_set from MIDR registers, gpu_family from the GLES renderer) says the
//	measured hardware belongs to no registered profile at all. The design doc is
//	docs/score/conflict-decisive-design.md, and the reason it is a version bump rather than a
//	weight tweak is the documented ladder: a Pixel 6 disguised as a Samsung scored 74/D while
//	keeping its real cpuCapacity/cmaTotal, and 80/B after editing those two values to numbers
//	nobody owns. The disguise did not improve — the verdict got lighter, because the only
//	decisive rule required *positive* identification.
//
//	R2 still holds: the cap lives in the `else if`, so a report whose basis also carries a
//	foreign_profile match keeps its single DECISIVE_FOREIGN_PROFILE cap. The three emulator
//	and two handset golden files are byte-identical under this rule; the corpus replay moves
//	exactly two reports (32632a5c, 77ac0fc8 — both RMX5010 spoofers carried by gpu_family).
//
//	/9 — 字段集闸门。判定链现在要读 `fieldSetVersion`，并能对旧字段集**拒绝出结论**
//	（`field_set_too_old`）或**拒绝判环境轴**（`field_set_no_environment`）。这不是阈值微调：
//	同一份参数，字段集 20 和 29 现在可能得到不同的 band。JSON 形状还多了一个
//	`undecidedReasons`（空则整个键不出现）。版本号必须跟着走，否则存档里一条
//	`sigmark-score/8` 会指向两种不同的判定语义。
//
//	升版本的实际代价很小，这也是它必须升的原因：当前线上 50 份报告的 band 与 value
//	**一个都没动**（fieldSet 25×7 / 28×2 / 29×41，fs≥26 的 43 份 JSON 逐字节相同，
//	fs=25 的 7 份只多了原因码）。也就是说 /9 不是靠改判换来的，它是把「什么时候不出结论」
//	写进了契约——而这正是最容易在半年后没人说得清的那类变化。
//	/10 — 真伪轴（authenticity）落地：判定链现在多读一遍参数，产出与 band 无关的第二根轴。
//
//	这一版**没有**改任何权重、任何阈值、任何决定性清单，五份 golden 的 band 与 value 逐字节
//	未动（D/52、D/75、D/80、A/100、D/82）。版本号仍然必须升，因为「判定链读的东西变了」：
//	同一份报告以前只输出「有多可疑」，现在同时输出「声明与实测是否互相矛盾」，而这两句
//	话是同一个接口的同一条响应里的两个结论。留在 /9 会让存档里那份 /9 文档指向两种语义——
//	一种有 authenticity 块，一种没有——这正是版本号存在的理由，与 /9 把「什么时候不出结论」
//	写进契约是同一种变化。
//
//	轴本身在 authenticity.go，附加在 deviceScore 上：它不是第四条加权轴，不参与 value 的
//	加权平均，也不参与 band 的判定。理由写在那份文件的头部注释里，一句话是：把「矛盾」
//	折进分数会让「分数低」和「真伪不明」分不开，而前者要怀疑设备、后者要补采集或补登记表。
//	前端只做展示（score-view.ts 的 authenticity 视图），未给分/染色逻辑完全不读它。
const scoreVersion = "sigmark-score/10"

const (
	axisDeclaration = "declaration"
	axisBehavior    = "behavior"
	axisUsage       = "usage"
)

const (
	bandA       = "A"
	bandB       = "B"
	bandC       = "C"
	bandD       = "D"
	bandUnknown = "?"
)

var scoreBandLabels = map[string]string{
	bandA:       "一致",
	bandB:       "有疑点",
	bandC:       "可疑",
	bandD:       "高度可疑",
	bandUnknown: "未知",
}

// R9: value only orders reports, band is the conclusion. The lower bound of each
// band is inclusive and the list is ordered from best to worst.
var scoreBandThresholds = []struct {
	Band string
	Min  int
}{
	{bandA, 85},
	{bandB, 70},
	{bandC, 50},
	{bandD, 0},
}

// Axis weights are a wire contract: the frontend renders them as-is. This table is
// the single source of truth for the three axis codes, labels and weights.
var scoreAxisOrder = []struct {
	Code   string
	Label  string
	Weight int
}{
	{axisDeclaration, "声明一致性", 40},
	{axisBehavior, "行为风险", 35},
	{axisUsage, "使用真实性", 25},
}

// newScoreAxis builds an axis from the wire table so a weight can never drift
// between the declaration and the scoring code.
func newScoreAxis(code string) scoreAxis {
	for _, spec := range scoreAxisOrder {
		if spec.Code == code {
			return scoreAxis{Code: spec.Code, Label: spec.Label, Weight: spec.Weight,
				Deductions: []scoreDeduction{}}
		}
	}
	return scoreAxis{Code: code, Deductions: []scoreDeduction{}}
}

// Axis-internal weight tables. A label may appear in exactly one table; the
// virtual_build_markers exception is handled explicitly in declarationAxis().
// behaviorScoreTable is the priced part of the behavior axis: six labels, each with a
// nominal point value on the axis's own 0–100 scale.
//
// Two of the ten profile labels are deliberately NOT here — see
// behaviorDisplayOnlyLabels. They stay in the profile (the console shows them) but they
// are not priced and they do not enter this axis's coverage denominator, because a
// coverage number that counts channels nobody scores is measuring the wrong thing.
var behaviorScoreTable = []struct {
	Label    string
	Code     string
	Points   int
	Decisive bool
	Detail   string
}{
	{"hook_injection", "HOOK_INJECTION", 25, false, "hook 或非原生挂载痕迹不是 none"},
	{"debugger_attached", "DEBUGGER_ATTACHED", 20, false, "调试器已连接（直连标志或 TracerPid）"},
	{"selinux_permissive", "SELINUX_PERMISSIVE", 15, false, "SELinux 处于宽容模式"},
	{"root_manager_visible", "ROOT_MANAGER_VISIBLE", 12, false, "可见 root 管理器包"},
	{"multi_open", "MULTI_OPEN", 8, false, "运行在分身／工作资料中"},
	{"virtual_build_markers", "VIRTUAL_BUILD_MARKERS", 35, true, "构建标记指向模拟器或虚拟设备"},
}

// structuralVirtualPoints prices a *self-contradiction*, not a name match.
//
// It exists because VIRTUAL_BUILD_MARKERS is answered by the device itself: it reads
// cpu.hardware / system.product / system.device, three strings an emulator chooses. LDPlayer
// 9 reports qcom / RMX5010 / unicorn and the 35-point decisive rule never fires — measured,
// report ce1bdc7f-f128-4e8b-a225-bbeb2bee7c35, verdict `?`.
//
// The channels behind this constant are different in kind: cpu.cpuInfo is a /proc read the
// emulator passes through from its host, and system.boardPlatform asks whether the platform
// string is a plausible SoC codename at all. Only the first is expensive to fake.
//
// CORRECTION, measured on LDPlayer 9 over adb: system.boardPlatform is read from the
// property ro.board.platform, so it costs one `setprop` — the same price as the three keys
// the blocklist already reads. An earlier version of this comment called it a build
// artifact and implied both channels had to be rewritten by different mechanisms. That was
// wrong. What actually holds is:
//
//	channel 1 (cpuInfo):        /proc/cpuinfo, -r--r--r--, shell writes are denied
//	channel 2 (boardPlatform):  ro.board.platform, one setprop clears it
//
// So the rule's real strength is one hard channel plus one soft one, not two hard ones. Set
// ro.board.platform to a real codename and channel 2 goes blind; the 35 points then rest
// entirely on channel 1. TestRedteamFakingPlatformAloneIsCheap and
// TestRedteamCpuInfoSurvivesPlatformRewrite pin that boundary.
//
// Same 35 points and decisive as the blocklist rule, and the two are mutually exclusive in
// scoring: see structuralVirtualDeduction, which stays silent when the marker rule already
// hit, so one device is never charged twice for one cause (R2).
const structuralVirtualPoints = 35

// qemuBootFlagPoints prices the third virtualisation channel: system.bootQemu == "1".
//
// Same 35 as the other two because it is the same fact observed a third way, and the three
// are mutually exclusive in scoring (see qemuBootFlagDeduction and structuralVirtualDeduction).
// Charging 35 per channel would let one emulator collect 105 points for one cause.
//
// It is the weakest of the three, not the strongest, despite coming from the bootloader:
// a property can be deleted, and a deleted property is indistinguishable from one that was
// never set. So it can only add evidence — its absence proves nothing.
const qemuBootFlagPoints = 35

// firmwareVirtualPoints prices the two channels that are not properties: DMI presence and
// loaded virtio drivers. Same 35 as the rest because it is the same fact again, and all
// five channels are mutually exclusive in scoring (see firmwareVirtualDeductions).
const firmwareVirtualPoints = 35

// behaviorDisplayOnlyLabels are the profile labels this axis reports but does not price.
// Naming them is the whole point: an omission that is written down can be reviewed, and
// TestScoreBehaviorAccountsForEveryLabel fails if a new label is added to the profile and
// silently dropped here — which is exactly what happened to these two.
//
// Why not price them:
//   - software_drm: a Widevine L3 tier is a playback capability, not a disguise signal.
//     The clean MI 8 anchor reports L3; pricing it would turn a stock device into a
//     "有疑点" one, i.e. a false positive on the negative control.
//   - rom_verification: verity off / debuggable is a real state, but on its own it says
//     the bootloader is unlocked, which is a normal choice rather than evidence of a
//     misdescribed device. Worth showing, not worth a band.
//
// The cost of this choice is documented in docs/SECURITY-SCORE.md §2.3 and §5.2: the
// behavior axis has six priced labels, not eight, and its coverage is 6-based.
var behaviorDisplayOnlyLabels = []string{"rom_verification", "software_drm"}

const (
	declarationHardwarePoints = 30
	declarationIdentityPoints = 25
	// declarationIdentitySkuPoints prices the SKU-only identity branch. It is smaller
	// than the app-uid branch on purpose: a SKU split is documented real behaviour on
	// some devices, so it is a finding worth recording but not proof of a disguise.
	declarationIdentitySkuPoints = 15
	declarationOverlayPoints     = 15
	usageFreshBootPoints         = 12
)

// usageAgedRomYears is the "old ROM" window from the rule text: a partition built at
// least three years before the report was captured, on a device that has booted at most
// twice, is a contradiction. It is a window rather than a fixed year on purpose — a
// hardcoded 2021 silently stops firing as time passes and starts firing on devices that
// were merely sampled early.
const usageAgedRomYears = 3

// usageAgedRomFallbackYear is used only when the report carries no usable capture time.
// It matches the original fixture set so archived reports keep their historical verdicts
// instead of silently flipping when the window became relative.
const usageAgedRomFallbackYear = 2021

const usageFreshBootCeiling = 2

// usageSdkYears maps the API level a device *shipped* with to the year that API level
// was current. This is U2's whole input, and it is a table rather than `2017 + (sdk-26)`
// on purpose: the arithmetic form drifts one year off around every release cadence change
// and silently mislabels a whole generation.
//
// Why this signal is worth having at all, given U1 already reads partition dates:
// `partitionBuildDates` describes the *image*, and an attacker who flashes a current ROM
// makes it current. `initialSdk` describes the *device generation*: it reports the API level
// the hardware shipped with, so a 2017 phone running a 2024 image still reports sdk 27.
// U1 is spoofed by flashing; U2 requires additionally changing a property.
//
// Do not overstate this. An earlier version of this comment claimed U2 "is not spoofable
// without lying about the hardware itself, which the declaration axis already prices". That
// was wrong on both counts, and a red-team review caught it: `initialSdk` is read from
// `ro.product.first_api_level` (SecurityObservations.kt), which `resetprop` rewrites as
// easily as any other property, and `hardwareKeys` in hardware_facts.go does not include it,
// so the declaration axis never cross-checks it. U2 raises the cost of a disguise by one
// step; it does not make the disguise impossible, and nothing else in the pipeline would
// notice a lie here.
//
// The years are the calendar year each API level was released as stable. Only levels this
// field set can actually observe are listed; an unlisted level means "unknown generation",
// which is deliberately not the same as "new".
var usageSdkYears = map[int]int{
	26: 2017, 27: 2017, 28: 2018, 29: 2019, 30: 2020,
	31: 2021, 32: 2021, 33: 2022, 34: 2023, 35: 2024,
}

// usageSdkYear resolves an `system.initialSdk` reading to a release year.
func usageSdkYear(raw string) (int, bool) {
	sdk, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil {
		return 0, false
	}
	year, ok := usageSdkYears[sdk]
	return year, ok
}

// R8: below this overall coverage no number is published.
const scoreCoverageFloor = 0.5

// 字段集闸门（设计依据：docs/DEVICE-LIBRARY.md §三「判定语义」）。
//
// 判定链过去只读参数，不问「这些参数是哪个字段集采的」，于是老报告也能拿到一个数值
// 分数。但分数一出现在界面上就会被当结论用，而字段集决定的是「这份报告里有没有这条
// 通道」，不是「这条通道读到了什么」——和「读失败」完全是两件事。
//
// 两个门槛的来历：
//
//	minFieldSetForVerdict = 24
//	  字段集 24 才带上 cpu.cpuCapacity 与 memory.cmaTotal（protocol.go 的
//	  versionedParameters：since=24）。这两条是内核在启动时写下的算力权重与预留连续
//	  内存池，进程侧 hook（Build/getprop/sysconf）改不动，也是
//	  DECISIVE_PROFILE_UNMATCHED 唯一能落在「实测 ≠ 声明」上的依据。24 之前的报告
//	  缺这条通道，给出的数值分数会被读成「这台机器的结论」，而它其实只是「声明面
//	  自洽」或「声明面读不到」。所以这里不出结论：band 置 ?，原因码
//	  field_set_too_old。
//
//	minFieldSetForEnvironment = 26
//	  system.bootQemu 自字段集 26 起才归档（since=26），它是「环境是不是虚拟化」
//	  最便宜的那条独立通道。字段集 24/25 的报告没有它，环境维度就无法判定，所以
//	  环境证据一律记 unknown（原因码 field_set_no_environment）。数值分数照给：
//	  缺环境通道影响的是「这台机器是不是虚拟环境」，不影响已经读到的声明轴与行为轴
//	  那几条事实，而把整份报告打成 ? 会让一台可判的设备看起来和纪录空白一样。
//
// 覆盖率下限不在这里重定：沿用上面的 scoreCoverageFloor（唯一一处定义，R8/R7/R10
// 和 coverageLabel 都读它）。docs/ROADMAP.md 里写的 0.30 与代码里的 0.5 不一致，
// 本轮按「不改既有行为」处理，只复用这一个常量，不写第二套判定。
const (
	// 字段集 24 之前的报告缺决定 actor 的硬件身份通道，不能出结论。
	minFieldSetForVerdict = 24
	// 字段集 26 之前的报告没有 system.bootQemu，环境维度无法判定。
	minFieldSetForEnvironment = 26
)

// 可判定性原因码（deviceScore.UndecidedReasons）。这五个码是「为什么这份报告没有
// 结论」的完整枚举，每一个都对应判定链上一处真实的闸门，不是文案分类：
//
//	field_set_too_old               —— 结论闸门（字段集 < 24）。修法只有一个：换新
//	                                   字段集重采，补不了别的。
//	field_set_no_environment        —— 环境闸门（字段集 < 26）。数值分照给，只有环境
//	                                   维度记 unknown。
//	coverage_below_floor            —— R8，总体覆盖低于 scoreCoverageFloor。
//	weights_all_zero                —— 三条轴没有任何一条进入加权平均，没有可平均的东西。
//	declaration_blind_and_undecisive —— R10，声明轴读到的通道数低于下限、零扣分，且
//	                                   没有决定性项兜底。
//
// 为什么要拆成码而不是一句「数据不足」：前两个是**我们没看**（字段集里没有这条
// 通道），后三个是**读了但不够**。两种情况的修法完全不同——前者要重采，后者要么
// 补采集面要么补判据——混成一句，运维就会去重采一台采集完全正常的设备。
const (
	// 字段集 <24：缺决定 actor 的硬件身份通道。
	scoreUndecidedFieldSetTooOld = "field_set_too_old"
	// 字段集 <26：没有环境通道，环境维度未判。
	scoreUndecidedFieldSetNoEnvironment = "field_set_no_environment"
	// R8：总体覆盖低于下限。
	scoreUndecidedCoverageBelowFloor = "coverage_below_floor"
	// 没有一条轴进入加权平均（weight=0）。
	scoreUndecidedWeightsAllZero = "weights_all_zero"
	// R10：声明轴盲且没有决定性项兜底。
	scoreUndecidedDeclarationBlind = "declaration_blind_and_undecisive"
)

// scoreGate 是一份报告能支撑到哪一步的边界，由它声明的字段集版本决定。
//
// enabled=false（零值）表示调用方没有给出字段集：既有单测与 cluster 的簇划分走的是
// 「只读参数、不看采集口径」的旧路径，闸门在那里必须是 no-op，否则一次内部调用就会
// 悄悄改判。真实报告的字段集永远 >= 0，所以「不知道」和「字段集 0」（schemaVersion<4
// 的远古报告）必须能区分——这就是 fieldSet = -1 的用处：-1 是「未提供」，0 是
// 「采集时还没有字段集这个概念」，后者比任何一份 fs=29 的报告都老，必须被闸门拦住。
type scoreGate struct {
	fieldSet int
	enabled  bool
}

// gateForFieldSet 把报告的字段集版本翻成一个闸门。负值 = 调用方没有字段集。
func gateForFieldSet(fieldSet int) scoreGate {
	if fieldSet < 0 {
		return scoreGate{}
	}
	return scoreGate{fieldSet: fieldSet, enabled: true}
}

// verdictWithheld：字段集太老，这份报告连「一致 / 高度可疑」都不该说。
func (g scoreGate) verdictWithheld() bool {
	return g.enabled && g.fieldSet < minFieldSetForVerdict
}

// environmentUnknown：环境通道在这份字段集里根本不存在，只能记 unknown。
//
// 结论闸门已经触发时它返回 false：一个更老的闸门已经解释了全部，再叠一条
// field_set_no_environment 会让读者以为这是两个独立缺口，而修法只有一条。
func (g scoreGate) environmentUnknown() bool {
	return g.enabled && g.fieldSet < minFieldSetForEnvironment && !g.verdictWithheld()
}

// environmentGateKeys 只点出**在这个字段集里真的不存在**的通道。
//
// 曾经这里是无条件的 `overlayEvidence + bootQemu`。问题在于 overlayEvidence 自字段集 25
// 起就有：一份 fs=25 的报告会同时收到两条互相矛盾的缺口——
//   - 声明轴：「overlay 证据只有一条可读路径」（这条通道真的读了，只是没法比对）；
//   - 行为轴：「环境通道不存在：environment.overlayEvidence」（其实存在）。
//
// 读者看到同一字段两句话，只能怀疑其中一条在撒谎。闸门的职责是点出**缺席**的通道，
// 不是复述一组写死的名字。bootQemu 自 26 起才有，所以 fs=24 时两个都缺席、fs=25 时只剩它。
func environmentGateKeys(gate scoreGate) []string {
	keys := []string{}
	if gate.fieldSet < 25 {
		keys = append(keys, "environment.overlayEvidence")
	}
	return append(keys, "system.bootQemu")
}

// scoreGateOf 取轴函数收到的可选闸门。轴函数用可变参数，是因为它们既被报告入口
// （带着字段集）调用，也被只测一条轴的单元测试调用（没有字段集）；后者要测的是这条
// 轴本身，不是闸门。
func scoreGateOf(gates []scoreGate) scoreGate {
	if len(gates) == 0 {
		return scoreGate{}
	}
	return gates[0]
}

type scoreDeduction struct {
	Code   string   `json:"code"`
	Label  string   `json:"label"`
	Axis   string   `json:"axis"`
	Points int      `json:"points"`
	Keys   []string `json:"keys"`
	Detail string   `json:"detail"`
}

type scoreAxis struct {
	Code   string `json:"code"`
	Label  string `json:"label"`
	Weight int    `json:"weight"`
	// Score is a pointer because an unscored report must emit JSON null here, never
	// a comfortable 100. Coverage stays a plain number: how much was readable is
	// orthogonal to whether a score is published.
	Score      *int             `json:"score"`
	Coverage   float64          `json:"coverage"`
	Deductions []scoreDeduction `json:"deductions"`
	// computed is the axis arithmetic before the publication gate. It never reaches
	// the wire; it exists so a test can check the math of an axis that a thin report
	// did not publish.
	computed int
}

type scoreCap struct {
	Code   string `json:"code"`
	Band   string `json:"band"`
	Reason string `json:"reason"`
}

type scoreUndetermined struct {
	Axis   string   `json:"axis"`
	Keys   []string `json:"keys"`
	Reason string   `json:"reason"`
}

type deviceScore struct {
	Version       string  `json:"version"`
	Value         *int    `json:"value"`
	Band          string  `json:"band"`
	BandLabel     string  `json:"bandLabel"`
	Coverage      float64 `json:"coverage"`
	CoverageLabel string  `json:"coverageLabel"`
	Decisive      bool    `json:"decisive"`
	// EvidenceTier answers a different question from Band: not "how suspicious is this
	// device" but "how much of this verdict rests on evidence the device could not author".
	// Borrowed from Play Integrity's verdict tiering (BASIC / DEVICE / STRONG), which returns
	// what was *proven* rather than a pass/fail.
	//
	// It is deliberately NOT a deduction, NOT a multiplier, and NOT part of the band
	// computation. Changing it must never move Value or Band — a test pins that.
	EvidenceTier      string `json:"evidenceTier"`
	EvidenceTierLabel string `json:"evidenceTierLabel"`
	// EvidenceTierNote explains the tier in one sentence: what was submitted, what was
	// verified, and what was therefore not. A tier without its reason is the thing this
	// field was added to stop — "ATTESTED" used to be awardable on the device's own
	// sentence, and a reader had no way to tell.
	EvidenceTierNote string `json:"evidenceTierNote,omitempty"`
	// AttestationState is one of the AttestationState* constants and answers the question
	// the tier alone cannot: was anything submitted, did it verify, and is it bound to
	// this capture. It is reported even when the tier is SELF_REPORTED, because "the
	// device claimed a Google root and sent nothing to check" is a different situation
	// from "the device never claimed one".
	AttestationState string `json:"attestationState,omitempty"`
	// Authenticity 是真伪轴：与 band 并列的第二根轴，回答「它说的和它做的是不是同一件事」。
	//
	// 它是**附加结论**，不是第四条加权轴：不参与 value 的加权平均，不参与 band 的判定，
	// 也不进入决定性清单。理由见 authenticity.go 头部——「矛盾」是可疑（要查设备），
	// 「不明」是采集/登记不足（要补数据），把两者折进同一个数字就再也分不开。
	// 因此改动这里的任何判据都必须让 TestAuthenticityLeavesBandAndValueAlone 保持绿。
	//
	// 没有 omitempty：一条连参数都没有的报告也必须给出 unknown，而不是整块消失——
	// 「没有这一块」留给真正没有这个字段的旧版后端，前端要能区分两者。
	Authenticity scoreAuthenticity   `json:"authenticity"`
	Axes         []scoreAxis         `json:"axes"`
	Caps         []scoreCap          `json:"caps"`
	Undetermined []scoreUndetermined `json:"undetermined"`
	// UndecidedReasons 回答「为什么这份报告没有结论」，是原因码而不是文案：
	// field_set_too_old / field_set_no_environment / coverage_below_floor /
	// weights_all_zero / declaration_blind_and_undecisive。
	//
	// 它和 Undetermined 回答的是两个问题：Undetermined 说「哪条通道没读到」，这里说
	// 「是哪一道闸门让结论缺席」。过去这两件事在界面上都塌成一个 `?`，读者分不清
	// 「我们没读到」和「我们没看」——前者要补采集，后者说明这份报告的字段集里压根
	// 没有那条通道。空则整个字段省略：没有闸门触发时，线上的 JSON 一个字节都不变
	// （黄金文件因此也逐字不变）。
	UndecidedReasons []string `json:"undecidedReasons,omitempty"`
}

// Evidence tier values. Ordered from weakest to strongest.
const (
	// TierSelfReported: every conclusion rests on values the device itself reports
	// (properties, Build.*, /proc reads). An attacker who controls the ROM controls all of it.
	TierSelfReported = "SELF_REPORTED"
	// TierPartiallyAttested: at least one conclusion rests on a channel that is expensive
	// to author, but the chain was not verified end-to-end.
	TierPartiallyAttested = "PARTIALLY_ATTESTED"
	// TierAttested: a chain was submitted, its signatures verified under the Google
	// hardware root, and it was bound to this capture. Only then can we say a claim came
	// from outside the device's own property store.
	TierAttested = "ATTESTED"
)

// Attestation evidence states. These are the three cases the tier must never collapse:
// "nothing was submitted", "something was submitted and did not verify", and "it verified
// but is not bound to this capture". A single boolean cannot express them, and an earlier
// version of this file used one — a substring match on a Chinese sentence the App wrote,
// which meant the ATTESTED tier was awarded on the device's own say-so.
const (
	// AttestationStateAbsent: the capture never carried attestation material. This is the
	// state of every report filed before the chain was transported, and of any device whose
	// Key Attestation probe failed outright.
	AttestationStateAbsent = "NOT_SUBMITTED"
	// AttestationStateRejected: material was submitted and the verifier refused it. This
	// is a positive finding about the evidence, not an absence of evidence.
	AttestationStateRejected = "REJECTED"
	// AttestationStateUnbound: the chain verified, but the challenge did not match, so the
	// statement cannot be tied to this capture. A replayed chain from another device looks
	// exactly like this.
	AttestationStateUnbound = "UNBOUND"
	// AttestationStateVerified: verified against the Google hardware root AND bound to
	// this capture. The only state that supports ATTESTED.
	AttestationStateVerified = "VERIFIED"
)

// AttestationEvidence is what the tier decision rests on, kept structured so the report
// can show *why* a device did or did not reach ATTESTED. It is filled by
// attestationEvidence below and consumed by evidenceTier.
type AttestationEvidence struct {
	// State is one of the AttestationState* constants.
	State string
	// Claimed is the root the device's own summary named, for comparison against what
	// the verifier found. It is recorded, never trusted.
	Claimed string
	// RootKind is the verifier's answer, or "" when nothing was verified.
	RootKind string
	// Reason is the verifier's failure reason, or "" when it did not fail.
	Reason string
	// ChallengeChecked reports whether a challenge was compared at all. It is separate
	// from State because "verified with no challenge check" is a weaker result than
	// "verified and bound", and a reader must be able to tell them apart.
	ChallengeChecked bool
	// SecurityLevel and VerifiedBootState are the verified certificate's own statements,
	// empty when nothing was verified.
	SecurityLevel     string
	VerifiedBootState string
	// ClaimedBootState is the boot state the device's own summary reported, parsed from the
	// keyProtection text ("verifiedBootState=Unverified"). It is device-authored, so it is
	// not evidence of anything — but it was read out of a TEE-signed certificate on the
	// device, which makes it an independent witness from ro.boot.verifiedbootstate even
	// though neither side is verified here.
	//
	// It exists because the conflict rule would otherwise be unreachable: VerifiedBootState
	// is only populated once a chain has been verified, and no capture carries a chain yet.
	// A rule that cannot fire is indistinguishable from a rule that never ran, so the
	// comparison uses this weaker-but-live value and labels which one it used.
	ClaimedBootState string
	// Detail is a human-readable sentence for the report.
	Detail string
}

// attestationChainParameter is the wire key that carries the certificate chain, when a
// capture includes one. It is deliberately NOT in the protocol allowlist yet: the App does
// not transport the chain, so a report cannot carry this field today, and adding it to the
// allowlist without the client half would reject every report that omitted it or accept a
// field nothing fills.
//
// Reading it anyway is what makes the wiring real rather than decorative: the moment a
// future field set adds this key (client + allowlist + registry together), the tier starts
// using verified evidence with no change here. Until then every capture resolves to
// AttestationStateAbsent, which is the truth, and the report says so out loud.
const attestationChainParameter = "environment.attestationChain"

// attestationChallengeParameter 与链成对。字段集 31 起进白名单；在此之前
// ExpectedChallenge 恒为 nil，任何采集最多只能到 Unbound。
const attestationChallengeParameter = "environment.attestationChallenge"

func evidenceTierLabel(tier string) string {
	switch tier {
	case TierAttested:
		return "含已验签的硬件证据"
	case TierPartiallyAttested:
		return "含认证材料，但未验签"
	default:
		return "仅设备自述"
	}
}

// attestationEvidence extracts the attestation material from a capture and decides which
// of the four AttestationState* cases applies.
//
// ## Why this replaced a substring match
//
// The previous implementation read environment.keyProtection's detail text and returned
// ATTESTED when it contained "信任根=Google 硬件认证根". That sentence is written by the App,
// on the device, from a string comparison of the certificate's issuer name against the text
// "Key Attestation CA". So the tier asserted "hardware-signed evidence" on the strength of
// the device's own claim — exactly the property an attestation chain exists to escape. Any
// ROM that emitted that sentence reached ATTESTED with no chain at all.
//
// ## What it does now
//
//  1. If the capture carries chain bytes (attestationChainParameter), the chain is run
//     through VerifyAttestationChain. Trusted + Google hardware root + challenge match is
//     the only path to AttestationStateVerified. A failure is AttestationStateRejected with
//     the verifier's reason preserved; a chain that verifies but is not bound to this
//     capture is AttestationStateUnbound.
//  2. If the capture carries no chain, the state is AttestationStateAbsent — regardless of
//     how confident the device's own summary sounds. The summary is still parsed, into
//     AttestationEvidence.Claimed, because "the device claimed a Google root and submitted
//     nothing" is a useful thing for a reviewer to see. It just cannot buy a tier.
//
// The three states are distinct on the wire because the tier decision must be able to say
// "we could not look" (absent), "we looked and it is wrong" (rejected) and "it is right but
// belongs to another capture" (unbound) — the collapse of those three into one boolean is
// the defect this whole change is about.
func attestationEvidence(parameters []Parameter) AttestationEvidence {
	var chain, challenge string
	var summary string
	var haveChain, haveChallenge bool
	// A refusal is sticky. A capture that carries a RESTRICTED row and an AVAILABLE row for the
	// same key must not be read generously — the refusal is the one fact that must never be
	// dropped, which is the same rule parameterStatus follows elsewhere in this file. Without
	// this flag, a later AVAILABLE row would silently overwrite the denial.
	var refused bool
	for _, p := range parameters {
		switch {
		case p.Group+"."+p.Key == attestationChainParameter:
			if p.Status != "AVAILABLE" {
				refused = true
				continue
			}
			if p.Value != nil {
				chain, haveChain = *p.Value, true
			}
		case p.Group+"."+p.Key == attestationChallengeParameter:
			// 挑战值只做「记录」，真正的消费校验在 submit 里做（那里有 db 与 ctx）。
			// 这里保留读取，是因为离线校验（evidence-verify / romcheck）没有 db，
			// 仍然需要把挑战值带进验签，只是无法判断它是否服务端下发。
			if p.Status != "AVAILABLE" {
				refused = true
				continue
			}
			if p.Value != nil {
				challenge, haveChallenge = *p.Value, true
			}
		case p.Key == "keyProtection":
			if p.Value != nil {
				summary = *p.Value
			}
			if p.Note != "" {
				summary += "\x00" + p.Note
			}
		}
	}
	if refused {
		haveChain = false
	}

	evidence := AttestationEvidence{State: AttestationStateAbsent}
	// The claim is recorded even when no chain is submitted: it is what the device said,
	// and comparing it to a verified result is the point of ATTESTATION_CONFLICT below.
	switch {
	case strings.Contains(summary, "信任根=Google 硬件认证根"):
		evidence.Claimed = AttestationRootGoogleHardware
	case strings.Contains(summary, "信任根=软件认证根"):
		evidence.Claimed = "SOFTWARE"
	case strings.Contains(summary, "信任根=非 Google 根"):
		evidence.Claimed = "OEM"
	}
	// The boot state the device read out of its own certificate. Recorded the same way:
	// useful for the conflict cross-check, never counted as verified.
	evidence.ClaimedBootState = summaryBootState(summary)

	// 线上格式是 base64 的单行字符串（字段值不能含换行），而验证器要的是 DER 字节。
	// 解码失败时**不要**退回原文去验：那会把一段乱码当成"链"喂进解析器，
	// 得到一个 PARSE_FAILED，看起来像"链是假的"。宁可显式说"这段值不是链"。
	var chainBytes []byte
	if haveChain {
		decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(chain))
		if err != nil {
			evidence.State = AttestationStateRejected
			evidence.Reason = AttestationReasonParseFailed
			evidence.Detail = "attestationChain 不是合法 base64，无法当作证书链验签。"
			return evidence
		}
		chainBytes = decoded
	}

	if !haveChain || !AttestationChainSubmitted(chainBytes) {
		// No material to verify. Say so plainly rather than inferring a tier from a
		// sentence the device authored.
		evidence.Detail = "本次采集没有提交可用于验签的证书链，认证结论只能算设备自述。"
		if evidence.Claimed == AttestationRootGoogleHardware {
			evidence.Detail = "本次采集没有提交可用于验签的证书链，" +
				"但设备自述信任根为 Google 硬件认证根——这一句是设备自己写的，未经验签，不能作为证据。"
		}
		return evidence
	}

	// 字段集 31 起，挑战值随链一起传输。有挑战值才可能到 Verified：
	// 只验签名只能证明「这条链是真的」，不能证明「它是这次采集的」。
	var expectedChallenge []byte
	if haveChallenge {
		decoded, err := base64.StdEncoding.DecodeString(challenge)
		if err != nil {
			// 挑战值解不开时不要猜：显式记为未绑定，而不是当作没有挑战值放行。
			evidence.State = AttestationStateUnbound
			evidence.Reason = AttestationReasonParseFailed
			evidence.Detail = "挑战值不是合法 base64，无法确认这条链属于本次采集。"
			return evidence
		}
		expectedChallenge = decoded
	}
	result := VerifyAttestationChain(chainBytes, AttestationOptions{
		ExpectedChallenge: expectedChallenge,
	})
	evidence.RootKind = result.RootKind
	evidence.Reason = result.Reason
	evidence.ChallengeChecked = result.ChallengeChecked
	evidence.SecurityLevel = result.SecurityLevel
	evidence.VerifiedBootState = result.VerifiedBootState

	if !result.Trusted {
		evidence.State = AttestationStateRejected
		evidence.Detail = "提交了认证证书链，但验签失败（" + result.Reason + "，失败阶段 " +
			result.FailedAt + "）。这是对证据本身的否定，不是「没读到」。"
		return evidence
	}
	if result.RootKind != AttestationRootGoogleHardware {
		evidence.State = AttestationStateRejected
		evidence.Detail = "证书链自洽，但信任根不是 Google 硬件认证根（" + result.RootKind +
			"），无法据此认定硬件签名证据。"
		return evidence
	}
	if !result.ChallengeChecked {
		// Verified, but nothing ties the statement to this capture. A chain copied from
		// another device would pass every signature check above.
		evidence.State = AttestationStateUnbound
		evidence.Detail = "证书链验签通过，但本次采集没有挑战值可比对，" +
			"无法确认这份声明属于本次采集（可能是从别的设备抄来的）。"
		return evidence
	}
	evidence.State = AttestationStateVerified
	evidence.Detail = "证书链验签通过并绑定本次采集，信任根为 Google 硬件认证根。"
	return evidence
}

// evidenceTier derives the evidence tier from what the capture actually contains, and
// returns the structured evidence alongside it so the report can explain the decision.
//
// Design constraints, each learned the hard way:
//
//  1. Missing evidence must NOT read as weak evidence *and* must NOT read as strong.
//     A capture with no attestation material at all is SELF_REPORTED, never ATTESTED.
//  2. Only a chain that verified under the Google hardware root AND is bound to this
//     capture reaches ATTESTED. Everything else is capped below it, and the cap is
//     visible: the state and reason travel with the tier.
//  3. This never changes Value or Band. It is a separate axis of meaning: Band says
//     "how suspicious", tier says "how much of this rests on something the device could
//     not author".
//
// The previous version of this function returned ATTESTED on a substring match against a
// sentence the App wrote. That is gone; see attestationEvidence for what replaced it and why
// a substring is not evidence.
func evidenceTier(parameters []Parameter) (string, string) {
	tier := tierForState(attestationEvidence(parameters).State)
	return tier, evidenceTierLabel(tier)
}

// tierForState is the whole mapping from what was proven to what the report may claim, in
// one place so that a test can assert it without going through a fixture.
//
// It is a separate function from evidenceTier because the two questions are separate: which
// state applies is a fact about the evidence, and what tier that state supports is a policy
// decision. Keeping the policy in one four-line switch means the only way to make ATTESTED
// reachable from a new state is to edit that switch, which is a visible change.
func tierForState(state string) string {
	switch state {
	case AttestationStateVerified:
		return TierAttested
	case AttestationStateRejected, AttestationStateUnbound:
		// The device supplied attestation material and it did not establish what it
		// claimed. That is still more than a setprop author produces — a malformed or
		// foreign-rooted chain is not cheap to make — but it is explicitly NOT verified,
		// and the label says so rather than leaving a bare tier to be misread.
		return TierPartiallyAttested
	default:
		// Absent. The device may well have claimed a Google hardware root in its summary;
		// without a chain to check, that claim is self-report and is priced as such.
		return TierSelfReported
	}
}

// orderScoreAxes makes each axis's deduction ledger deterministic and readable:
// heaviest first (so the biggest reason is the first thing read), then by code so equal
// weights never depend on map order. Deductions are never truncated — a ledger that
// silently drops entries is worse than a long one, because the reader cannot tell it
// happened.
func orderScoreAxes(axes []scoreAxis) {
	for i := range axes {
		sort.SliceStable(axes[i].Deductions, func(a, b int) bool {
			left, right := axes[i].Deductions[a], axes[i].Deductions[b]
			if left.Points != right.Points {
				return left.Points > right.Points
			}
			return left.Code < right.Code
		})
	}
}

// orderScoreUndetermined groups the gaps by axis, then by reason, then by key, so the
// same report always lists the same gaps in the same order. Keys are also sorted and
// de-duplicated inside each gap: a key that two channels failed to read is one gap.
func orderScoreUndetermined(gaps []scoreUndetermined) {
	axisRank := map[string]int{axisDeclaration: 0, axisBehavior: 1, axisUsage: 2}
	for i := range gaps {
		sort.Strings(gaps[i].Keys)
		gaps[i].Keys = dedupeStrings(gaps[i].Keys)
	}
	sort.SliceStable(gaps, func(a, b int) bool {
		left, right := gaps[a], gaps[b]
		if axisRank[left.Axis] != axisRank[right.Axis] {
			return axisRank[left.Axis] < axisRank[right.Axis]
		}
		if left.Reason != right.Reason {
			return left.Reason < right.Reason
		}
		return strings.Join(left.Keys, ",") < strings.Join(right.Keys, ",")
	})
}

func dedupeStrings(values []string) []string {
	if len(values) < 2 {
		return values
	}
	out := values[:1]
	for _, value := range values[1:] {
		if value != out[len(out)-1] {
			out = append(out, value)
		}
	}
	return out
}

// buildDeviceScore projects the already-computed labels plus the usage fields into
// the three axes. parameters are only read for system.bootCount /
// system.partitionBuildDates / system.initialSdk; every other number comes from
// labels.
//
// 这个入口不带字段集，因此闸门不生效（scoreGate 零值）。报告入口用
// buildDeviceScoreForFieldSet：一份报告是哪个字段集采的，是判定的一部分，不能靠
// 调用方记得传——所以生产路径只该走那一个入口。
func buildDeviceScore(parameters []Parameter, labels []profileLabel, capturedAt int64) deviceScore {
	return buildDeviceScoreGated(parameters, labels, capturedAt, scoreGate{})
}

// scoreReportDocument 是「一份归档报告 → 判定」的唯一入口。
//
// 2026-12-08 守卫审计发现的形状：device-profile / accuracy / baseline / 快照四个地方各自
// 手写同一行 `buildDeviceScoreForFieldSet(doc.Parameters, profileSignals(...), doc.CapturedAt,
// doc.FieldSetVersion)`，而快照测试的「同口径」断言又把这行**抄了第三遍**——于是它证明的是
// 「同一行代码跑两次结果相同」，不是「两个入口同口径」。改成共用这个函数后，任何一处想换
// 口径都必须改这里，四个入口一起动，漂移无处可藏。
func scoreReportDocument(doc Report) deviceScore {
	return scoreReportDocumentWithLabels(doc, profileSignals(doc.Parameters))
}

// scoreReportDocumentWithLabels 是同一个入口，但接受调用方已经算好的标签。
//
// device-profile 需要把 labels 一起输出，所以它不能在这里重算一遍（那会让
// 「输出的标签」与「算分用的标签」变成两次独立计算）。它走这个变体：
// 一份 doc + 一份标签 = 一份判定。四个入口全部经过上面那个函数，漂移无处可藏。
func scoreReportDocumentWithLabels(doc Report, labels []profileLabel) deviceScore {
	return buildDeviceScoreForFieldSet(doc.Parameters, labels, doc.CapturedAt, doc.FieldSetVersion)
}

// buildDeviceScoreForFieldSet 是报告入口：把报告的 fieldSetVersion 交给闸门。
// fieldSetVersion 传报告里的原值（schemaVersion<4 的远古报告是 0，会被闸门拦住）；
// 传 -1 表示「调用方没有字段集」，等同于 buildDeviceScore。
func buildDeviceScoreForFieldSet(parameters []Parameter, labels []profileLabel, capturedAt int64, fieldSetVersion int) deviceScore {
	return buildDeviceScoreGated(parameters, labels, capturedAt, gateForFieldSet(fieldSetVersion))
}

func buildDeviceScoreGated(parameters []Parameter, labels []profileLabel, capturedAt int64, gate scoreGate) deviceScore {
	// 内核通道的文件身份先过一遍：被投影的读数降级成未读，绝不参与「一致」。
	// 与 profileSignals 里那一处是同一次扣除的两个落点——那边管证据表（硬件轴、真伪轴读它），
	// 这里管各轴自己直接读参数的部分。两处都调，顺序无关，因为函数是幂等的。
	parameters, _ = suppressProjectedKernelChannels(parameters)
	out := deviceScore{
		Version:      scoreVersion,
		Axes:         []scoreAxis{},
		Caps:         []scoreCap{},
		Undetermined: []scoreUndetermined{},
	}
	declaration, declarationCaps, declarationUndetermined := declarationAxis(labels, parameters, gate)
	behavior, behaviorCaps, behaviorUndetermined := behaviorAxis(labels, parameters, gate)
	usage, usageUndetermined := usageAxis(parameters, capturedAt, virtualEvidenceConfirmed(labels, parameters, gate))
	out.Axes = []scoreAxis{declaration, behavior, usage}
	out.Caps = append(append(out.Caps, declarationCaps...), behaviorCaps...)
	out.Undetermined = append(append(out.Undetermined, declarationUndetermined...), behaviorUndetermined...)
	out.Undetermined = append(out.Undetermined, usageUndetermined...)
	out.Decisive = len(out.Caps) > 0
	// One extraction, two consumers: the tier, the note and the conflict rule all read the
	// same evidence, so the report cannot say "verified" in one place and "nothing was
	// submitted" in another.
	attestation := attestationEvidence(parameters)
	out.EvidenceTier, out.EvidenceTierLabel = evidenceTier(parameters)
	out.EvidenceTierNote = attestation.Detail
	out.AttestationState = attestation.State
	// 真伪轴与证据层级并列、也与 band 并列：同一份参数的第二遍阅读，只产出结论，不产出分数。
	// 它在这里（而不是在 R8/R10 的早退分支之后）计算，因为那些分支会直接 return：
	// 一份被闸门拦下、没有结论的报告，仍然应该能说清「这里没有矛盾，只是没证据」。
	out.Authenticity = authenticityAxis(parameters, gate)
	// Order is part of the contract, not cosmetics: two captures of the same device must
	// produce byte-identical documents, otherwise a golden diff cannot tell "the device
	// changed" from "the map iteration order changed".
	orderScoreAxes(out.Axes)
	orderScoreUndetermined(out.Undetermined)
	// Caps keep the order they were produced in — the decisive reasons read as a
	// sequence — but are sorted by code so two captures of the same device cannot
	// differ only because a map was walked differently.
	sort.SliceStable(out.Caps, func(a, b int) bool { return out.Caps[a].Code < out.Caps[b].Code })

	// R7: only axes with enough coverage enter the weighted average, so an axis that
	// was barely read cannot water down a real finding with its unearned 100. The one
	// exception is an axis that carries a deduction: a recorded inconsistency is a
	// fact no matter how few sibling channels answered, and dropping it because its
	// coverage is thin would hide exactly the kind of finding this axis exists to
	// price. Coverage itself stays weighted over all three axes because it answers
	// "how much of the picture is decidable".
	weighted, weights := 0.0, 0.0
	coverageSum, coverageWeights := 0.0, 0.0
	for _, axis := range out.Axes {
		coverageSum += float64(axis.Weight) * axis.Coverage
		coverageWeights += float64(axis.Weight)
		if axis.Score == nil {
			continue
		}
		if axis.Coverage >= scoreCoverageFloor || len(axis.Deductions) > 0 {
			weighted += float64(axis.Weight) * float64(*axis.Score)
			weights += float64(axis.Weight)
		}
	}
	out.Coverage = roundScore(divide(coverageSum, coverageWeights))

	// R8: too little evidence means no number at all, never a comfortable 100. The
	// axes drop their scores too, so no surface can render a number that was never
	// published; their coverage stays visible, because that is *why* there is no
	// number.
	// R10: an axis that read nothing *and* found nothing is a blind spot, not a clean one.
	// Averaging the other axes over it publishes a number that was never actually earned.
	//
	// This began as a declaration-only rule (the 40%-weight axis that answers "does this
	// device tell the truth about itself"), but the same asymmetry was exploitable on every
	// axis: R7 drops an axis whose coverage is below the floor, which renormalises the
	// weights onto the axes that *did* answer — so deleting evidence made the number go up.
	// A red-team test showed the exact shape on a real MI 8: keeping the usage inputs scored
	// 97/B, deleting them scored 100/A. Same device, same day, three points better for
	// hiding the evidence. Extending the rule to all three axes closes that direction.
	//
	// "Blind" means read nothing *and found nothing*: an axis that recorded a deduction is
	// not blind, it is thin, and R7 already keeps its finding in play.
	axisBlind := ""
	for _, axis := range out.Axes {
		if axis.Coverage < scoreCoverageFloor && len(axis.Deductions) == 0 {
			axisBlind = axis.Code
			break
		}
	}
	// Two strengths of R10, because the two cases lose different things.
	//
	// A blind *declaration* axis withholds the number. It is the axis that answers "does this
	// device tell the truth about itself", it carries 40% of the weight, and averaging the
	// other two clean axes over it is how an unlooked-at picture turns into "100 / A".
	//
	// A blind behaviour or usage axis only forbids the top band (below) and keeps the number,
	// because withholding there would hide a genuine finding: a device with hook injection and
	// a debugger attached is a D, and turning that into "?" because the usage axis was thin
	// would lose the one thing the report did see.
	//
	// The declaration withhold is itself conditional on nothing else having decided the band,
	// and that limit is the fix for a real capture rather than a refinement. Its whole
	// justification is "do not publish a *comfortable* result for a picture nobody looked at";
	// once a decisive cap has pinned the band at D there is no comfort left to protect.
	// Measured on LDPlayer 9: the declaration axis read 1 of 3 units and found nothing, overall
	// coverage was 0.73, a decisive virtual-build cap had already fixed the band at D — and the
	// document still came out `band=D, value=null`, so the one thing a reviewer asks next ("how
	// much was actually deducted?") was missing, and two D-grade reports could not be ordered
	// against each other. §13 F5 rules the other way for exactly this case: a decisive hit
	// keeps its value as a sort key, because the band already carries the conclusion.
	//
	// R8 (coverage below the floor) and the weights==0 guard still withhold unconditionally:
	// there the absence of a number is the finding, not a formatting choice.
	declarationBlind := false
	for _, axis := range out.Axes {
		if axis.Code == axisDeclaration && axis.Coverage < scoreCoverageFloor && len(axis.Deductions) == 0 {
			declarationBlind = true
		}
	}
	// 可判定性原因码在**同一个判定点**产出：每一个码都用下面这个分支真正用的条件，
	// 所以「界面说没有结论」和「后端说为什么没有结论」不可能互相矛盾。顺序固定为常量
	// 表的顺序（字段集 → 覆盖 → 权重 → 声明盲），两份同样的报告一定给出同样的序列，
	// 前端不需要自己排序。
	undecided := []string{}
	if gate.verdictWithheld() {
		undecided = append(undecided, scoreUndecidedFieldSetTooOld)
	}
	if gate.environmentUnknown() {
		undecided = append(undecided, scoreUndecidedFieldSetNoEnvironment)
	}
	if out.Coverage < scoreCoverageFloor {
		undecided = append(undecided, scoreUndecidedCoverageBelowFloor)
	}
	if weights == 0 {
		undecided = append(undecided, scoreUndecidedWeightsAllZero)
	}
	if declarationBlind && !out.Decisive {
		undecided = append(undecided, scoreUndecidedDeclarationBlind)
	}

	// 结论闸门排在最前面：字段集 < 24 的报告缺决定 actor 的硬件身份通道。它压过下面
	// 每一条规则，也压过 R5——R5 的前提是「band 已经是结论，只差一个排序用的数字」，
	// 而这里连「这份报告有没有那条能下结论的通道」都不确定，cap 只是证据，不是结论。
	// 决定了的前提下（fs>=24）R5 照旧：一条决定性命中不需要覆盖率也能成立。
	if gate.verdictWithheld() {
		out.Band = bandUnknown
		out.BandLabel = scoreBandLabels[bandUnknown]
		out.CoverageLabel = scoreCoverageLabel(out.Coverage)
		for i := range out.Axes {
			out.Axes[i].Score = nil
		}
		out.UndecidedReasons = undecided
		return out
	}
	if out.Coverage < scoreCoverageFloor || weights == 0 || (declarationBlind && !out.Decisive) {
		out.Band = bandUnknown
		out.BandLabel = scoreBandLabels[bandUnknown]
		out.CoverageLabel = scoreCoverageLabel(out.Coverage)
		for i := range out.Axes {
			out.Axes[i].Score = nil
		}
		// R5 applies here too. A decisive hit is proof that does not need coverage to
		// be true: a build that names itself an emulator is an emulator whether or not
		// the declaration axis was readable. Withholding the number is correct, but the
		// band is not a number — it is the conclusion, and the conclusion is D. Leaving
		// it as "?" published a document that said decisive=true, caps=[...], band="?"
		// at the same time, and the console rendered "已直接压到 D" next to
		// "数据不足，未给分".
		if out.Decisive {
			out.Band = bandD
			out.BandLabel = scoreBandLabels[bandD]
		}
		out.UndecidedReasons = undecided
		return out
	}
	// 出版分数时只可能剩环境闸门这一条（其它三个条件都在上面那个分支里返回了）。
	out.UndecidedReasons = undecided
	value := int(math.Round(divide(weighted, weights)))
	out.Value = &value
	out.Band = scoreBandOf(value)
	out.BandLabel = scoreBandLabels[out.Band]
	out.CoverageLabel = scoreCoverageLabel(out.Coverage)

	// R7 leaves a thin axis out of the weighted average, so it must leave its *score* out of
	// the document too. Publishing `declaration: 100, coverage: 0.33` next to a value that
	// was computed without it makes the document un-recomputable: on the android-34 AVD the
	// three printed axis scores give (40×100 + 35×65 + 25×100)/100 = 87.75, while the
	// published value is 80, and a reviewer has no way to tell which number is wrong. Null
	// here means the same thing it means under R8 — "this number is not part of the value" —
	// so the rule a reader applies is uniform: sum the axes that have a score, weighted,
	// divided by their weights.
	for i := range out.Axes {
		if out.Axes[i].Coverage < scoreCoverageFloor && len(out.Axes[i].Deductions) == 0 {
			out.Axes[i].Score = nil
		}
	}

	// R11: "一致" is a statement that nothing disagreed. A report that carries any
	// deduction, however small, has something that disagreed, so it cannot wear that
	// word no matter how high the weighted number came out. The band drops to B and
	// the number stays untouched, because the number is a sort key and the band is
	// the conclusion.
	if out.Band == bandA {
		for _, axis := range out.Axes {
			if len(axis.Deductions) > 0 {
				out.Band = bandB
				out.BandLabel = scoreBandLabels[bandB]
				break
			}
		}
	}

	// R10 (extended): a blind axis — read nothing, found nothing — forbids "一致". R7 already
	// keeps such an axis out of the average, which renormalises the remaining weights upward;
	// on its own that let an attacker *gain* by deleting evidence (a real MI 8 scored 97/B
	// with the usage inputs present and 100/A with them removed). Forbidding only the top
	// band is the narrow fix: the number still publishes, so a genuine D caused by a
	// readable axis is not hidden behind "?", but "nothing disagreed" can never be claimed
	// about a picture that was partly never looked at.
	if out.Band == bandA && axisBlind != "" {
		out.Band = bandB
		out.BandLabel = scoreBandLabels[bandB]
	}

	// R5: a decisive hit caps the band at D. It is not averaged away and it is not
	// diluted by the other axes; the number stays as a sort key only.
	if out.Decisive {
		out.Band = bandD
		out.BandLabel = scoreBandLabels[bandD]
	}
	return out
}

func divide(value, weight float64) float64 {
	if weight == 0 {
		return 0
	}
	return value / weight
}

func roundScore(value float64) float64 {
	return math.Round(value*100) / 100
}

func scoreBandOf(value int) string {
	for _, threshold := range scoreBandThresholds {
		if value >= threshold.Min {
			return threshold.Band
		}
	}
	return bandD
}

func scoreCoverageLabel(coverage float64) string {
	switch {
	case coverage >= 0.9:
		return "充分可判"
	case coverage >= 0.6:
		return "部分可判"
	case coverage >= scoreCoverageFloor:
		return "勉强可判"
	default:
		return "证据不足"
	}
}

func scoreLabelByCode(labels []profileLabel, code string) (profileLabel, bool) {
	for _, label := range labels {
		if label.Code == code {
			return label, true
		}
	}
	return profileLabel{Code: code, State: "insufficient"}, false
}

// R1: a deduction may only cite rows that were actually archived. Available rows
// are preferred; a label with no readable row still cites its real keys so the
// reviewer can open the report and see why nothing was measurable.
func scoreAvailableKeys(label profileLabel) []string {
	keys := []string{}
	for _, row := range label.Evidence {
		if row.Status == "AVAILABLE" && strings.TrimSpace(row.Value) != "" &&
			!strings.EqualFold(strings.TrimSpace(row.Value), "unknown") {
			keys = append(keys, row.Key)
		}
	}
	if len(keys) == 0 {
		for _, row := range label.Evidence {
			keys = append(keys, row.Key)
		}
	}
	return keys
}

func scoreEvidenceSummary(label profileLabel, keys []string) string {
	wanted := map[string]bool{}
	for _, key := range keys {
		wanted[key] = true
	}
	parts := []string{}
	for _, row := range label.Evidence {
		if !wanted[row.Key] || row.Status != "AVAILABLE" || row.Value == "" {
			continue
		}
		parts = append(parts, row.Key+"="+summarizeEvidenceValue(row.Key, row.Value))
	}
	return strings.Join(parts, "；")
}

// evidenceValueCap 是扣分明细里单个值的最大长度（按 rune 计）。
//
// 为什么必须截断：扣分明细会被前端渲染、被导出成证据包、被智能体整段读。
// 一条 5 KB 的证书链、一条 270 字符的内核身份串原样塞进去，结果是
// 「明细里全是一段十六进制」而真正的结论被淹掉。明细的作用是指出**是哪条通道**，
// 不是复述那条通道的全部内容。
const evidenceValueCap = 96

// summarizeEvidenceValue 把一条证据值压成一句「看得出是什么、看得出不一样」的短语。
//
// 二进制/结构化字段各有一套压法，因为它们要表达的东西不同：
//   - 证书链：只报 base64 长度。内容无法在明细里读，长度足以区分不同采集。
//   - 内核身份：报第一组探针的路径与判定所需的关键数（dev/ino/size/blocks），
//     而不是五个探针拼起来的整串。
//   - 策略指纹：报 files/bytes 与命中最多的两个 token，那是结论的依据。
//   - 其余：按 evidenceValueCap 截断。
func summarizeEvidenceValue(key, value string) string {
	switch key {
	case "environment.attestationChain":
		return "<" + strconv.Itoa(len(value)) + " 字符的证书链>"
	case "environment.kernelProvenance":
		// 只报第一组：明细要说的是「哪个文件不对」，不是「五个都不对」。
		first := value
		if index := strings.IndexByte(value, ';'); index >= 0 {
			first = value[:index]
		}
		return truncateRunes(first, evidenceValueCap)
	case "environment.selinuxVendorEvidence":
		// 只报「读了什么、命中了什么」，不报那一长串零。
		//
		// 原样截断的版本里，96 个字符刚好装下 files/bytes 和前几个词，
		// 阅读时看到的是 `tensor=0;qti=0;adreno=0;msm=0;kalama=0;mtk=…`——
		// 全是没有命中的词，而结论恰恰是「命中的那些」。摘要要按结论排，不按词表排。
		reading := parseSelinuxVendor(value)
		if !reading.Parsed {
			return "<策略指纹解析失败>"
		}
		parts := []string{"files=" + strconv.Itoa(reading.Files), "bytes=" + strconv.Itoa(reading.Bytes)}
		hit := 0
		for _, token := range selinuxVendorTokens {
			if reading.Counts[token] > 0 {
				parts = append(parts, token+"="+strconv.Itoa(reading.Counts[token]))
				hit++
			}
		}
		if hit == 0 {
			parts = append(parts, "无厂商词命中")
		}
		return truncateRunes(strings.Join(parts, " "), evidenceValueCap)
	}
	if len(value) > evidenceValueCap {
		return truncateRunes(value, evidenceValueCap) + "…"
	}
	return value
}

// R4: every row that could not answer becomes a named gap on the axis, carrying the
// archived status as the reason so the client can distinguish "not collected" from
// "collected but rejected".
// scoreUnreadableKeys returns only the evidence rows that could not be read. Unlike
// scoreUndeterminedFor it never falls back to the readable keys, so it can be used on a
// label that already fired: a hit still has gaps worth naming, and §5.1 requires them.
func scoreUnreadableKeys(label profileLabel) ([]string, string) {
	keys := []string{}
	reason := ""
	for _, row := range label.Evidence {
		if row.Status == "AVAILABLE" && strings.TrimSpace(row.Value) != "" &&
			!strings.EqualFold(strings.TrimSpace(row.Value), "unknown") {
			continue
		}
		keys = append(keys, row.Key)
		reason = scoreReasonRank(row.Status, reason)
	}
	if reason == "" && len(keys) > 0 {
		reason = "UNAVAILABLE"
	}
	return keys, reason
}

func scoreUndeterminedFor(axis string, label profileLabel) scoreUndetermined {
	gap := scoreUndetermined{Axis: axis, Keys: []string{}}
	reason := ""
	for _, row := range label.Evidence {
		if row.Status == "AVAILABLE" && strings.TrimSpace(row.Value) != "" &&
			!strings.EqualFold(strings.TrimSpace(row.Value), "unknown") {
			continue
		}
		gap.Keys = append(gap.Keys, row.Key)
		reason = scoreReasonRank(row.Status, reason)
	}
	if len(gap.Keys) == 0 {
		gap.Keys = scoreAvailableKeys(label)
	}
	if reason == "" {
		reason = "UNAVAILABLE"
	}
	gap.Reason = reason
	return gap
}

// scoreReasonProfileUnset is the fifth undetermined reason (§13 F12). The other four are
// field states (UNAVAILABLE / RESTRICTED / ERROR / NOT_ARCHIVED) and answer "why could the
// app not read it". This one answers a different question: the app read it fine, and *we*
// never wrote down what it should have been. Collapsing the two would tell an operator to
// go re-sample a device when the actual fix is to fill in the registry.
//
// The frontend enumerates this code explicitly (§8.4); a value outside the known set falls
// through to showing the raw code, which is the safe direction.
const scoreReasonProfileUnset = "PROFILE_UNSET"

// scoreReasonModelCodenameMismatch 是「型号与代号对不上」的缺口原因码。
//
// 它只报缺口、不扣分：判它需要一张 `型号 → 代号` 表，而那张表覆盖不全（手抄或公开数据），
// 用不全的表扣分就是「单厂商证据」那个毛病。判据是单向的——表里没这个型号就一个字都不说，
// 表里有且实测代号不在允许集合里才出声。见 model_codenames.go 的长注释。
const scoreReasonModelCodenameMismatch = "MODEL_CODENAME_MISMATCH"

// scoreCodeModelCodenameConflict：型号与代号各自都在登记表里，却属于不同的型号。
// 2026-12-08：这条从「只报缺口」升成「矛盾扣分」——因为它不依赖表覆盖够全：
// 两侧都是我们认识的事实，凑在一份报告里只能说明其中一个是改的。
const scoreCodeModelCodenameConflict = "MODEL_CODENAME_CONFLICT"

// scoreCodeBuildIdCodenameConflict：构建号里带着别的已登记代号。
// 10 分、不压档：与型号↔代号同档——它证明「有一处声明是改的」，不指认整台机器是假的。
const scoreCodeBuildIdCodenameConflict = "BUILD_ID_CODENAME_CONFLICT"
const scoreBuildIdCodenameConflictPoints = 10

// scoreCodeBoardProductCodenameConflict：板级与产品级都写着另一台已登记机型的代号。
// 10 分、不压档：它是「整机抄了另一台的身份」的硬证据，但不指认虚拟化。
const scoreCodeBoardProductCodenameConflict = "BOARD_PRODUCT_CODENAME_CONFLICT"
const scoreBoardProductCodenamePoints = 10

// scoreCodeHardwareCodenameConflict：cpu.hardware 写着另一台已登记机型的代号。
// 10 分、不压档；平台名（qcom/mtk/exynos）不在登记集合里，因此不会误报。
const scoreCodeHardwareCodenameConflict = "HARDWARE_CODENAME_CONFLICT"
const scoreHardwareCodenamePoints = 10

// scoreReasonDisplayGeometryInconsistent：分辨率 / 密度 / 物理尺寸三者算不到一起。
// 纯几何关系，不依赖登记表；容差 25%，只记缺口不扣分（真机的密度桶与物理 dpi 本来就不等）。
const scoreReasonDisplayGeometryInconsistent = "DISPLAY_GEOMETRY_INCONSISTENT"

// scoreReasonGraphicsStackInconsistent：图形栈自己前后不一致（vendor 与 renderer 不是一家，
// 或探测结果 pass 但读数其实是垃圾）。只记缺口：vendor↔renderer 的对应不是硬规则。
const scoreReasonGraphicsStackInconsistent = "GRAPHICS_STACK_INCONSISTENT"

// scoreReasonHeapLimitInconsistent：heapAllocated > heapMax（真机不可能）。
// scoreReasonRefreshNotInModes：当前刷新率不在可用模式列表里。
// 两条都是「同一份报告内部的算术」，不需要基线；都只记缺口。
const scoreReasonHeapLimitInconsistent = "HEAP_LIMIT_INCONSISTENT"

// scoreReasonWindowLargerThanDisplay：窗口比屏幕还大（纯几何包含关系，真机不可能）。
// 窗口与屏幕相等或更小则沉默——60px 的差异在真机上是导航栏算进窗口高度，不是缺陷。
const scoreReasonWindowLargerThanDisplay = "WINDOW_LARGER_THAN_DISPLAY"

// scoreReasonWifiFrequencyOutOfBand：Wi-Fi 频率不在任何合法频段（2.4/5/6 GHz）。
// 频段是标准规定的，不是厂商自由发挥，所以这两条不依赖机型表；都只记缺口。
const scoreReasonWifiFrequencyOutOfBand = "WIFI_FREQUENCY_OUT_OF_BAND"

// scoreReasonAbiInconsistent：ABI 列表与 arch 互相对不上（abi64 不在 abis 里，或 64 位 ABI 配 32 位 arch）。
// ABI 名是 Android NDK 的标准枚举，不是厂商自由发挥，所以这条不依赖机型表；只记缺口。
const scoreReasonAbiInconsistent = "ABI_INCONSISTENT"

// scoreReasonSensorFifoCountExceedsTotal：支持 FIFO 的传感器数超过传感器总数（子集关系被违反）。
// 改写 sensors.count 伪造机型档次是最省事的手法之一，而 fifoCount 往往不跟着改。只记缺口。
const scoreReasonSensorFifoCountExceedsTotal = "SENSOR_FIFO_COUNT_EXCEEDS_TOTAL"

// scoreReasonPrivilegedSelinuxDomain：采集器的 SELinux 域不是普通应用域。
// 说明这份报告不是由普通应用上下文读出来的——其中读数不能当「App 可获得的值」。只记缺口。
const scoreReasonPrivilegedSelinuxDomain = "PRIVILEGED_SELINUX_DOMAIN"

// scoreReasonCoreCountMismatch：cpu.cpuParts 的核数之和与 cpu.cores 不符，
// 或 coresConfigured 大于 cores（已配置核数不可能超过总数）。只记缺口。
const scoreReasonCoreCountMismatch = "CPU_CORE_COUNT_MISMATCH"

// scoreReasonBootStateUnknown：verifiedBoot 的取值不在已知词表里。
// scoreReasonVerityNotEnforcingWhileVerified：verifiedBoot=green 但 dm-verity 没在强制执行。
// 两条都只记缺口：它们证明启动状态自相矛盾或不认识，不证明设备是假的。
const scoreReasonBootStateUnknown = "BOOT_STATE_UNKNOWN"

// scoreReasonForeignPackage：报告的包名不是我们的采集器。
// scoreReasonUnknownSigner：报告的签名不在已知签名表里（改包/重签名的典型形状）。
// 两条都只记缺口：它们证明「这份报告不是官方 APK 产生的」，不证明设备是假的。
const scoreReasonForeignPackage = "FOREIGN_PACKAGE"

// scoreReasonBitnessMismatch：64 位进程却报 32 位 arch，或 abi64 里没有 64 位 ABI。
// 只判 64 位方向：32 位进程跑在 64 位内核上是正常的。只记缺口。
const scoreReasonBitnessMismatch = "PROCESS_BITNESS_MISMATCH"

// scoreReasonGlesVersionMismatch：系统声明的 GLES 版本与驱动实测的版本不一样。
// 只在探测通过时比；只记缺口（厂商声明保守/驱动高一级是可能的）。
const scoreReasonGlesVersionMismatch = "GLES_VERSION_MISMATCH"

// scoreReasonDisplayResolutionMismatch：DisplayMetrics 的宽高与 visibleDisplays 里
// 「默认显示」那一项不一致——同一块屏的两次读数对不上。只记缺口。
const scoreReasonDisplayResolutionMismatch = "DISPLAY_RESOLUTION_MISMATCH"

// scoreReasonDisplayRefreshMismatch：display.refresh 与 visibleDisplays 里默认项的刷新率不一致。
// 改刷新率（90→120）能让机器看起来更新，而当前模式不会跟着改。只记缺口。
const scoreReasonDisplayRefreshMismatch = "DISPLAY_REFRESH_MISMATCH"

// scoreReasonReleaseApiMismatch：Android 版本名与 API 级别不成对（标准映射表里对不上）。
// 表外的版本名一律沉默（认不出就不判）；只记缺口。
const scoreReasonReleaseApiMismatch = "RELEASE_API_MISMATCH"

const scoreReasonUnknownSigner = "UNKNOWN_SIGNER"

const scoreReasonVerityNotEnforcingWhileVerified = "VERITY_NOT_ENFORCING_WHILE_VERIFIED"

// scoreReasonCodecVendorMismatch：编解码器厂商前缀与 cpu.hardware 的厂商关键字不一致。
// 只认 qcom/exynos/mtk 三个明确关键字，认不出的 hardware 一律沉默；只记缺口。
const scoreReasonCodecVendorMismatch = "CODEC_VENDOR_MISMATCH"

const scoreReasonRefreshNotInModes = "REFRESH_NOT_IN_MODES"

// scoreReasonBoardProductCodenameMismatch：板级/产品级代号与设备代号不同族。
// 只记缺口：板级命名与设备名不相等在真机上是真实存在的，不能当罪名。
const scoreReasonBoardProductCodenameMismatch = "BOARD_PRODUCT_CODENAME_MISMATCH"

// 10 分、不压档：与 overlay 路径冲突同档。它证明「有一处声明是改的」，
// 但不指认整台机器是假的（那要决定性上限，见 R11 的取舍）。
const scoreModelCodenameConflictPoints = 10

// scoreReasonImplausibleRam 回答「这个内存数值不可能是它声称的那个量」。
//
// 与 UNPARSEABLE_RAM 分开：那个是「按它声明的单位读不出数」，这个读得出、只是不合理
// （0.10 GiB 的 RAM）。两者的修法不同——补解析器 vs 查采集端单位。
// 语料里还没有这个形状，但它是「四份内存读数一起被改成 0.1」那条进路的唯一出口。
const scoreReasonImplausibleRam = "IMPLAUSIBLE_RAM_VALUE"

// scoreReasonUnparseableValue 是字段无关的「值读不懂」。
//
// 与 UNPARSEABLE_RAM 分开的理由是**文案指路**：UNPARSEABLE_RAM 说「读到内存值」，
// 而这条出口也覆盖 cpu.cpuCapacity / memory.cmaTotal / glesRenderer 之类的垃圾值。
// 把非内存字段报成「内存解析不了」，会让运维去查一个根本不存在的那条解析器。
const scoreReasonUnparseableValue = "UNPARSEABLE_VALUE"

// scoreReasonAttestationUnsubmitted is documented but deliberately NOT emitted as a gap
// reason, because undetermined[].reason is pinned to a closed set: the four field states plus
// PROFILE_UNSET and SOC_FREQ_UNCOMPARABLE, each with a hand-written sentence in the frontend's
// reasonLabels table. Introducing a seventh code means the operator sees a raw identifier
// instead of a sentence, and a test in score_test.go asserts the four-state invariant.
//
// So the absence of attestation material is reported with NOT_ARCHIVED, which is literally
// true — the certificate chain is not in this report, because no wire field carries it — and
// the nuance that the four-state word cannot express travels in two dedicated fields instead:
// attestationState (NOT_SUBMITTED vs REJECTED vs UNBOUND vs VERIFIED) and evidenceTierNote
// (one sentence naming what was and was not checked). That split is deliberate: the gap list
// says *that* a dimension was not covered, the two fields say *which* dimension and why.
const scoreReasonAttestationUnsubmitted = scoreReasonNotArchived

// scoreReasonNotArchived is the field state for "this report does not contain the field".
const scoreReasonNotArchived = "NOT_ARCHIVED"

// scoreReasonUnparseable names a row that answered in a unit the parser does not recognise.
//
// It is a bookkeeping gap, not a field state: the device answered, and *we* could not read the
// answer. The four field states would all misreport it — UNAVAILABLE and RESTRICTED say the
// capture failed, NOT_ARCHIVED says the field is not in this report, ERROR says collection
// threw. None of those is true. The precedent is UNPARSEABLE_PARTITION_DATES in the usage axis,
// and the rule is the same one this whole batch of patches is about: "unreadable" must never
// render as "clean".
//
// Why it is a separate code rather than reusing PROFILE_UNSET: that one tells an operator to go
// fill in `socProfiles`, which is a fix on our side. This one says the archived value is not in
// the documented format, which is a fix on the client's side — or evidence that the client was
// not the one that wrote the report. Sending someone to edit the registry when the report has
// been doctored would waste the one lead worth following.
//
// The frontend's reasonLabels table does not know this code yet (adding it means editing
// backend/web, which this batch does not touch); an unknown reason falls through to showing the
// raw identifier, which score-view.ts documents as the safe direction.
const scoreReasonUnparseable = "UNPARSEABLE_RAM"

// basisKeys returns the evidence rows named by a basis prefix, in evidence order so the
// output is deterministic.
func basisKeys(label profileLabel, prefix string) []string {
	named := map[string]bool{}
	for _, basis := range label.Basis {
		if key, ok := strings.CutPrefix(basis, prefix); ok {
			named[key] = true
		}
	}
	keys := []string{}
	for _, row := range label.Evidence {
		if named[row.Key] {
			keys = append(keys, row.Key)
		}
	}
	return keys
}

// profileUnsetKeys returns the evidence rows whose channel the registry left unset, in
// evidence order so the output is deterministic.
//
// It delegates to basisKeys rather than keeping a second copy of the walk: the two questions
// ("registry has no expectation" and "device answered unreadably") differ only in their
// prefix, and two hand-maintained copies of an evidence-order walk drift the moment one of
// them gains a tie-break rule the other does not have.
func profileUnsetKeys(label profileLabel) []string {
	return basisKeys(label, "profile_unset:")
}

// scoreReasonBelowAttributionFloor：读了策略文件、命中了可指认的厂商词，但次数不到
// 指控下限（5 次）。
//
// ## 为什么必须单列一个原因码
//
// 这种情况现在是**完全沉默**的：它既不是冲突（不进矛盾清单），也不是 UNAVAILABLE
// （证据行状态是 AVAILABLE，scoreUndeterminedFor 不会把它列进缺口），
// 更不是 profile_unset（登记表有值）。结果是「我们读了、也看见了词、但不敢下结论」
// 这件事在报告上一个字都没有。
//
// 那正是仓库反复在修的形状：**沉默被读成干净**。以前是「读不到被算成没问题」，
// 这次是「读到但不敢判被算成没问题」。
//
// 前端 undecidedReasonLabels / reasonLabels 必须同步加两条，否则操作员看到的是原始码。
const scoreReasonBelowAttributionFloor = "BELOW_ATTRIBUTION_FLOOR"

// scoreReasonAmbiguousPolicyTokens：命中的全是 mali / tensor 这类不可归族的词。
//
// 与上一条分开，因为修法相反：上一条补采或复核阈值有用；
// 这一条再采一万次也还是同一个答案——那些词本身就不属于任何一家。
const scoreReasonAmbiguousPolicyTokens = "AMBIGUOUS_POLICY_TOKENS"

// scoreReasonSocUnregistered：声明的 SoC 在登记表里**没有条目**。
//
// 与 PROFILE_UNSET 严格分开：那个是「条目在、某个期望值留空」，这个是「条目根本不存在」。
// 两者的修法不同（新增一条 vs 补一个字段），合成一句会让人改错地方。
const scoreReasonSocUnregistered = "SOC_UNREGISTERED"

// scoreReasonUnclassifiedBasis：Basis 里出现了判据不认识的名字。
//
// ## 为什么它必须是一条缺口，而不是被当成冲突或被丢掉
//
// 通道冲突那一档的判定依据（Basis）用白名单取「真分歧」：只有明确列出的名字才算矛盾。
// 默认值是**不指控** —— 这是对的，因为反向（默认指控）会因为一个拼错的字符串
// 把诚实设备判成自相矛盾，这个仓库为此踩过四次。
//
// 但「默认不指控」有一个代价：漏登记一个真冲突的名字，后果是**漏判**。
// 而漏判正是「沉默被读成干净」—— 另一个已经踩过多次的坑。
//
// 两条路都走不通，所以走第三条：**不指控，但报出来**。
// 这条缺口不扣分（它是我们自己的登记问题，不是设备的错），只让那个名字现形。
const scoreReasonUnclassifiedBasis = "UNCLASSIFIED_BASIS"

// scoreReasonProbeFailed：字段带了，但**一个探针都没拿到**。
//
// 与 UNPARSEABLE_* 严格分开，因为修法相反：
//   - probe_failed：客户端读文件失败（权限、路径、ROM 删了文件）。**重采可能有用。**
//   - unparseable：字段串形状不合法（客户端拼串代码错了）。**重采一定没用**，
//     它会原样再错一次。
//
// 以前两者共用一个 unparseable: 前缀，运维看到同一个词、做同一件事，
// 而其中一半情况下那件事是白做的。
const scoreReasonProbeFailed = "PROBE_FAILED"

// policyUndecidedGaps 把「读了但没能下结论」的几种状态变成缺口。
//
// 不合并成一条：四者的建议动作不同（补采 / 换判据 / 补登记表），合并会让人去做无用功。
//
// ## 为什么必须有一条 unregistered 的缺口
//
// 声明 SoC 没有登记时，`hardwareFactsLabel` 会把每一条实测通道都记成
// `unregistered_soc:<字段名>` 并塞进 unset。以前这条 unset 既不进矛盾清单
// （正确）也不进缺口清单（**错误**），于是「这颗 SoC 我们根本没有参照值」
// 这件事在报告上一个字都没有——一份没有任何缺口的报告，读者只会得出
// 「都查过了、没问题」。
//
// 这与 PROFILE_UNSET 不是同一件事，修法也不同：
//   - unregistered：`socProfiles` 里**没有这颗 SoC 的条目**，要新增一条；
//   - profile_unset：条目**在**，但其中某个期望值留空（例如 sdm845 的 capacities），
//     要往已有条目里补字段。
//
// 把两者合成一句「该补登记表」会让人去改错的地方。
func policyUndecidedGaps(axis string, label profileLabel) []scoreUndetermined {
	out := []scoreUndetermined{}
	if keys := basisKeys(label, "unregistered_soc:"); len(keys) > 0 {
		out = append(out, scoreUndetermined{Axis: axis, Keys: keys,
			Reason: scoreReasonSocUnregistered})
	}
	if keys := basisKeys(label, "below_attribution_floor:"); len(keys) > 0 {
		out = append(out, scoreUndetermined{Axis: axis, Keys: keys,
			Reason: scoreReasonBelowAttributionFloor})
	}
	if keys := basisKeys(label, "ambiguous_tokens:"); len(keys) > 0 {
		out = append(out, scoreUndetermined{Axis: axis, Keys: keys,
			Reason: scoreReasonAmbiguousPolicyTokens})
	}
	if keys := basisKeys(label, "probe_failed:"); len(keys) > 0 {
		out = append(out, scoreUndetermined{Axis: axis, Keys: keys,
			Reason: scoreReasonProbeFailed})
	}
	return out
}

// scoreReasonRank keeps the most specific status when a label has several gaps:
// a rejected read explains more than a field the client never sent.
//
// ## 为什么 AVAILABLE 必须在这里被当成「没有原因」
//
// 缺口的原因是**为什么没读到**，而 AVAILABLE 的意思正好相反：读到了。
// 但它在两种情况下会混进来：
//
//   - 证据行的 Status 是 AVAILABLE，Value 却是空串或 "unknown"
//     （`scoreUndeterminedFor` / `scoreUnreadableKeys` 的跳过条件只放过「有值」的行，
//     所以这种行会进入缺口，然后带着 AVAILABLE 参与排队）；
//   - rank 表里没有 AVAILABLE，查出来是 0，与 rank[""] 相等，
//     而判据是 `rank[status] >= rank[current]`，于是 AVAILABLE 覆盖了空串。
//
// 结果是缺口里出现 `reason: "AVAILABLE"` —— 一个既不是四态、也不是任何记账码的词。
// 前端 reasonLabels 没有它，操作员看到的是原始英文，而且语义正好相反
// （「缺口的原因是：读到了」）。
//
// 所以这里把 AVAILABLE 归一成空，让调用方的 `reason == ""` 兜底把 UNAVAILABLE 填上。
// 归一放在**这一个函数**里，而不是在三个调用方各补一句：那三处都已经有
// `if reason == ""` 的兜底，缺的只是「AVAILABLE 不算原因」这一个前提。
func scoreReasonRank(status, current string) string {
	if status == "AVAILABLE" {
		status = ""
	}
	rank := map[string]int{"": 0, "NOT_ARCHIVED": 1, "ERROR": 2, "UNAVAILABLE": 3, "RESTRICTED": 4}
	if rank[status] >= rank[current] {
		return status
	}
	return current
}

// R6: the deduction total of one axis is capped at that axis's weight, so an axis
// can lose at most its own share and never goes negative.
func finalizeScoreAxis(axis *scoreAxis, decided, total int) {
	sum := 0
	for _, deduction := range axis.Deductions {
		sum += deduction.Points
	}
	// R6: a deduction's points are on a 0–100 scale *inside* the axis, and the axis
	// weight is only the axis's share of the cross-axis average. The two are different
	// units and must not be converted into each other:
	//
	//   - Normalising by weight ("share of budget survived") makes one hook hit on the
	//     35-weight behaviour axis cost 25/35 = 71% of the axis, i.e. an axis score of 29.
	//     A single finding would then outweigh nine clean channels, which is not what a
	//     25-point nominal value means.
	//   - Capping the sum at the weight instead makes the worst declaration axis 60 and
	//     the worst possible device total 66, so D is reachable only through a decisive
	//     cap and "everything disagrees" can never get there on its own.
	//
	// Clamping the sum at 100 gives both properties: the axis spans the full 0–100 range,
	// and the nominal points keep the meaning they were chosen with.
	applied := sum
	if applied > 100 {
		applied = 100
	}
	score := 100 - applied
	if score < 0 {
		score = 0
	}
	if score > 100 {
		score = 100
	}
	axis.computed = score
	axis.Score = &score
	if total > 0 {
		axis.Coverage = roundScore(float64(decided) / float64(total))
	}
	if axis.Deductions == nil {
		axis.Deductions = []scoreDeduction{}
	}
}

// conflictBasisOf 从硬件的判定依据里取出**真正的分歧**，用于 30 分的通道冲突。
//
// ## 为什么从「排除法」改成「白名单」
//
// 以前是排除法：除了 overlay_codename 和几个「未判定」前缀，其余一切都算矛盾。
// 那个方向的默认值是**指控**。每加一种「我们没测出来」的理由，就得同步加一条排除，
// 漏一次就多一条无声的指控 —— 这个仓库已经踩过四次（unregistered_soc、unparseable、
// profile_unset、below_attribution_floor）。
//
// 现在反过来：默认值是**不指控**。只有明确列在这里的名字才算分歧。
//
// ## 但「默认不指控」也有它自己的坑
//
// 漏登记一个**真冲突**的名字，后果是漏判 —— 那又是「沉默被读成干净」。
// 所以这个函数不只返回冲突，还返回**它不认识的名字**，由调用方记成缺口。
// 于是未登记的名字既不会被算成指控，也不会消失。
//
// 两条方向都用同一句话兜住：**沉默可以，无声不行。**
func conflictBasisOf(basis []string) (conflicts, unclassified []string) {
	// 精确名字：这些 basis 本身就表示「两条独立通道给了不同的值」。
	exact := map[string]bool{
		"ram_dispersion":             true, // 内存口径之间对不上
		"cpu_core_set":               true, // 实测核集与声明 SoC 不符
		"gpu_family":                 true, // 实测 GPU 族与声明 SoC 不符
		"cpu_capacity_mismatch":      true, // 算力权重与登记值不符
		"cma_total_mismatch":         true, // 预留连续内存与登记值不符
		"kernel_projection":          true, // 内核伪文件身份不符
		"file_identity_inconsistent": true, // 文件长度与实际读出不符
	}
	// 前缀：后面跟的是**字段名**，不是通道名（见 hardware_facts.go 里的映射表）。
	//
	// 这两个前缀不能只判「非空就算」：那样 `foreign_profile:any_garbage` 也会被
	// 当成真冲突，等于把「拼错一个字段名」变成一条指控。所以后面那段必须是
	// **真实存在的字段名**——但也不能白名单化（那会变成第二份字段清单，
	// 新增字段时又得同步改两处，正是这个仓库反复踩的坑）。
	//
	// 折中：只要求它「看起来像字段名」且非空。真正的字段存在性由
	// basisKeys / 证据行自己去核（找不到行时缺口自然不产生）。
	prefixes := []string{
		"foreign_profile:", // 撞上另一颗已登记 SoC
		"foreign_policy:",  // 策略指纹命中别的厂商家族
	}
	conflicts, unclassified = []string{}, []string{}
	for _, b := range basis {
		if exact[b] {
			conflicts = append(conflicts, b)
			continue
		}
		matched := false
		for _, prefix := range prefixes {
			if strings.HasPrefix(b, prefix) && looksLikeFieldName(strings.TrimPrefix(b, prefix)) {
				matched = true
				break
			}
		}
		if matched {
			conflicts = append(conflicts, b)
			continue
		}
		// overlay_codename 单独按 15 分计价，不进这一档；它也不是「不认识」。
		if b == "overlay_codename" {
			continue
		}
		// 「未判定」的五类：它们不该被指控，也不需要「不认识」这条告警。
		if isUndecidedBasis(b) {
			continue
		}
		// 剩下的只有一种解释：有人往 Basis 里写了一个新名字，而这里没同步。
		unclassified = append(unclassified, b)
	}
	return conflicts, unclassified
}

// looksLikeFieldName 回答「这段字符串看起来是不是一个字段名」。
//
// 字段名在本仓库的形态是 `group.key`，**两段都可能是驼峰**
// （`cpu.cpuParts`、`memory.cmaTotal`、`runtime.glesRenderer`），
// 所以大小写都要放行。`foreign_policy:` 后面跟的是家族名（`samsung`）。
//
//	foreign_profile:cpu.cpuParts  → 通过
//	foreign_policy:samsung        → 通过
//	foreign_policy:               → 空，拒绝
//	foreign_policy:Some Garbage   → 含空格，拒绝
//	foreign_profile:随便写的       → 非 ASCII，拒绝
//
// 这不是「字段是否存在」的校验（那需要另一份清单），只是挡住明显的垃圾。
// 存在性由证据行自己核：找不到行时，缺口自然不产生。
func looksLikeFieldName(cell string) bool {
	if cell == "" || len(cell) > 96 {
		return false
	}
	for _, r := range cell {
		switch {
		case r >= 'a' && r <= 'z':
		case r >= 'A' && r <= 'Z':
		case r >= '0' && r <= '9':
		case r == '.' || r == '_' || r == '-':
		default:
			return false
		}
	}
	return true
}

// isUndecidedBasis 回答「这条 basis 表示的是『没测出来』而不是『有分歧』」。
//
// 集中成一张表：新增一种未判定理由时往这里加一行。
// 漏了的表现是它出现在 unclassified 里 —— 那是**噪音**（一条本不该有的告警），
// 而不是指控。这个方向的失败比排除法那一侧轻得多，这是有意选的。
func isUndecidedBasis(basis string) bool {
	for _, prefix := range undecidedBasisPrefixes() {
		if strings.HasPrefix(basis, prefix) {
			return true
		}
	}
	return false
}

// undecidedBasisPrefixes 是「没有构成判定」的 basis 前缀全集。
//
// 测试也读这张表，所以它必须是函数而不是字面量：`TestEveryBasisStringIsClassified`
// 用它检查「每个前缀都真有代码产生」。
func undecidedBasisPrefixes() []string {
	return []string{
		unparseableBasisPrefix,
		implausibleValuePrefix,
		"unregistered_soc:",
		"profile_unset:",
		"below_attribution_floor:",
		"ambiguous_tokens:",
		"probe_failed:",
	}
}

// identityMismatchKeys names the conflict channels that identify *a chip*, not a value.
//
// The 30-point HARDWARE_CHANNEL_CONFLICT branch collects every non-overlay channel into one
// deduction, and one `if` used to decide whether the whole branch was decisive. That is why
// it could not be decisive at all: `ram_dispersion` shares the branch, and `ram_dispersion`
// fires on honest handsets — three RAM readings are never equal (`kernelMemTotal` is always
// below `totalRam`), and score_redteam_clean_test.go:18 pins an honest Pixel 6 at 88/B on a
// 38% dispersion. Giving the branch a cap would have convicted that fixture first.
//
// The fix is not to promote the branch but to read *which channel spoke*. These two are
// identity-level, because the reading does not come from the declaration:
//
//   - cpu_core_set: MIDR parts come from the kernel's registers. setprop cannot reach them,
//     so "the measured cores belong to no part of the declared SoC" is not a disagreement
//     about a value, it is a different chip.
//   - gpu_family: the GLES renderer string is what the driver reports, and a disguise that
//     rewrites Build.* / SystemProperties does not touch it.
//
// Deliberately NOT in this set, both for measured reasons:
//
//   - ram_dispersion: as above, honest devices trip it.
//   - overlay_codename: two properties, the pair a disguise layer rewrites first, and already
//     priced separately at 15. `conflictBasisOf` removes it before this function sees it.
//   - cma_total_mismatch: `cma=` lives in the machine's dtsi and kernel command line, not in
//     the SoC's shared dtsi, and hardware_facts.go says so where it leaves sdm845 unset. A
//     vendor OTA that changes the reservation would convict an honest fleet.
//   - cpu_capacity_mismatch: the design argued it in (capacity-dmips-mhz is written in the
//     SoC dtsi, so it should be OEM-stable) but that argument rests on documentation, not on
//     measurement — we have no second OEM handset on the same SoC. It stays out until that
//     sample exists. The falsifiable test: if two OEM machines on one SoC ever report
//     different cpuCapacity, this exclusion is the only thing that was already correct.
//
// Excluding it costs nothing on the corpus as measured: the two reports this cap newly
// convicts (32632a5c, 77ac0fc8) are both carried by gpu_family, and the documented "edit the
// profile to a value nobody owns" attack is carried by cpu_core_set.
func identityMismatchKeys(basis []string) []string {
	identity := map[string]bool{"cpu_core_set": true, "gpu_family": true}
	keys := []string{}
	for _, b := range basis {
		// Exact equality, never a prefix: `unregistered_soc:cpu_core_set` means the SoC was
		// never in the registry, so no comparison happened and there is nothing to convict.
		if identity[b] {
			keys = append(keys, b)
		}
	}
	return keys
}

// foreignProfileAttribution reports whether the hardware conflict was decided by the
// foreign-profile branch, and which measured channels carried it. It reads the basis the
// hardware verdict published instead of re-deriving it: re-asking hardwareFactsLabel
// with a restricted evidence view was a second implementation of the same question, and
// it would silently misattribute the moment hardware_facts.go learned a new rule that a
// single measured channel can decide.
func foreignProfileAttribution(label profileLabel) (bool, []string) {
	const prefix = "foreign_profile:"
	keys := []string{}
	for _, basis := range label.Basis {
		if !strings.HasPrefix(basis, prefix) {
			continue
		}
		if channel := strings.TrimPrefix(basis, prefix); channel != "" {
			keys = append(keys, channel)
		}
	}
	if len(keys) == 0 {
		return false, nil
	}
	return true, keys
}

// overlayCodenameState projects the overlay channel out of the hardware label's own
// evidence rows. It is a plain string comparison of two archived declarations, not a
// hardware inference, and it answers a different question than the conflict label:
// "was the codename rewritten for this app?" rather than "does the SoC add up?".
func overlayCodenameState(label profileLabel) (state string, keys []string, detail string, reason string) {
	rows := map[string]profileEvidence{}
	for _, row := range label.Evidence {
		rows[row.Key] = row
	}
	device, overlay := rows["system.device"], rows["environment.overlayDeviceCodename"]
	readable := func(row profileEvidence) bool {
		return row.Status == "AVAILABLE" && usableIdentity(row.Value) != ""
	}
	if !readable(device) || !readable(overlay) {
		// Name the side that could not answer, not the side that did.
		for _, row := range []profileEvidence{device, overlay} {
			if readable(row) {
				continue
			}
			keys = append(keys, row.Key)
			reason = scoreReasonRank(row.Status, reason)
		}
		if len(keys) == 0 {
			keys = []string{"system.device", "environment.overlayDeviceCodename"}
		}
		if reason == "" {
			reason = "UNAVAILABLE"
		}
		return "insufficient", keys, "", reason
	}
	if identityComparableForm(strings.TrimSpace(device.Value)) != identityComparableForm(strings.TrimSpace(overlay.Value)) {
		return "hit", []string{"system.device", "environment.overlayDeviceCodename"},
			fmt.Sprintf("system.device=%s 与 environment.overlayDeviceCodename=%s 不一致", device.Value, overlay.Value), ""
	}
	return "not_observed", nil, "", ""
}

// declarationAxis prices what the device *says* about itself. It takes the raw parameters as
// well as the labels because the timeline cross-check (buildTime vs patch) reads two archived
// rows directly: neither is a profile label, and inventing a label for them would put a
// twelfth name in the ledger that no document lists.
//
// gates 是可选闸门（见 scoreGateOf）：只测一条轴的单元测试不传，闸门保持 no-op。
func declarationAxis(labels []profileLabel, parameters []Parameter, gates ...scoreGate) (scoreAxis, []scoreCap, []scoreUndetermined) {
	gate := scoreGateOf(gates)
	axis := newScoreAxis(axisDeclaration)
	caps := []scoreCap{}
	undetermined := []scoreUndetermined{}
	decided, total := 0, 0

	// hardware_declaration_conflict: 30 points; decisive only on the foreign-profile
	// branch. The branch comes from the basis the hardware verdict published, so this
	// layer never re-derives a hardware judgement of its own.
	//
	// The overlay codename is one of the hardware label's own channels, but it is priced
	// separately below at 15 points because it answers a different question (was the
	// codename rewritten for this app?) than "does the SoC add up?". So it is removed
	// from the 30-point side here: a label that fired *only* on the codename must not
	// collect 30 + 15 for one disagreement over two identical keys. That is the same root
	// cause counted twice, which R2 forbids.
	hardware, _ := scoreLabelByCode(labels, "hardware_declaration_conflict")
	total++
	switch hardware.State {
	case "hit":
		decided++
		conflictBasis, unclassifiedBasis := conflictBasisOf(hardware.Basis)
		// 「有人往 Basis 里写了一个这里不认识的名字」——这不是分歧，也不是干净，
		// 而是**判据自己的漏洞**。单列一条缺口，让它现形。
		//
		// 为什么必须有这一步：白名单的默认值是「不指控」，所以漏登记一个真冲突的
		// 后果是漏判。而漏判正是「沉默被读成干净」。这条缺口把那个沉默打破。
		//
		// 为什么不直接当冲突处理：那会退回排除法，也就是「默认指控」——
		// 一个拼错的字符串就能把一台诚实设备判成自相矛盾。
		// 两条路都走不通，所以走第三条：不指控，但报出来。
		if len(unclassifiedBasis) > 0 {
			// Keys 的约定是**字段名**（`cpu.cpuParts` 这种带 group 前缀的键），
			// 前端把它原样渲染成 <code>，运维据此去查那条通道。
			//
			// 未归类的名字是 basis 名（`mystery_channel`），不是字段名。
			// 直接塞进去会让面板把 `mystery_channel` 显示成一个字段，
			// 而库里没有这个字段——查不到，还以为自己看错了。
			//
			// 所以加 `basis:` 前缀，明确「这不是字段，是一个判定依据的名字」。
			prefixed := make([]string, 0, len(unclassifiedBasis))
			for _, name := range unclassifiedBasis {
				prefixed = append(prefixed, "basis:"+name)
			}
			undetermined = append(undetermined, scoreUndetermined{Axis: axis.Code,
				Keys: prefixed, Reason: scoreReasonUnclassifiedBasis})
		}
		if foreign, keys := foreignProfileAttribution(hardware); foreign {
			detail := "实测 " + scoreEvidenceSummary(hardware, keys) + " 与另一颗已登记 SoC 的画像值一致"
			axis.Deductions = append(axis.Deductions, scoreDeduction{Code: "FOREIGN_PROFILE",
				Label: hardware.Code, Axis: axis.Code, Points: declarationHardwarePoints, Keys: keys, Detail: detail})
			caps = append(caps, scoreCap{Code: "DECISIVE_FOREIGN_PROFILE", Band: bandD, Reason: detail})
		} else if len(conflictBasis) > 0 {
			keys := scoreAvailableKeys(hardware)
			detail := "多条独立通道互相矛盾（" + strings.Join(conflictBasis, "、") + "）：" +
				scoreEvidenceSummary(hardware, keys)
			axis.Deductions = append(axis.Deductions, scoreDeduction{Code: "HARDWARE_CHANNEL_CONFLICT",
				Label: hardware.Code, Axis: axis.Code, Points: declarationHardwarePoints, Keys: keys, Detail: detail})
			// Decisive only when an identity-level channel is among them (see
			// identityMismatchKeys). This must stay inside the `else if`: a device whose
			// basis carries BOTH a foreign-profile match and an identity conflict — the
			// honest Pixel 6 fixture is exactly that — would otherwise collect two caps for
			// one fact, violating R2 and breaking the golden file.
			//
			// Measured 2026-11-27: without this line a device could edit cpuCapacity and
			// cmaTotal to values no registry entry owns, and the same hardware that scored
			// 74/D as an honest disguise scored 80/B as an unidentifiable one. The disguise
			// was not better, the verdict was lighter.
			// 内核通道被投影：这不是「值不一致」，是「内核没回答，回答的是别的东西」。
			// 它比普通的通道冲突更硬，所以单独给一个决定性上限；而且它与身份通道
			// 同时命中时只出一条上限——同一台机器只该有一个压档理由。
			//
			// 为什么压到 D：普通冲突的两种解释是「设备不对」或「厂商口径不同」，
			// 后者是可接受的误差；而文件身份对不上只有一种解释——采集时有人换了内核的答案。
			if kernelProjectionIn(conflictBasis) {
				caps = append(caps, scoreCap{Code: "DECISIVE_KERNEL_PROJECTION", Band: bandD,
					Reason: "采集时内核伪文件的身份与它声称的不一致，读数不是内核给出的：" +
						scoreEvidenceSummary(hardware, keys)})
			} else if fileIdentityIn(conflictBasis) {
				// 文件长度与 stat 描述的对象不符：读到的不是这个路径该有的内容。
				//
				// 为什么能压档：普通冲突的两种解释是「设备不对」或「厂商口径不同」；
				// 而「stat 说 12975 字节、实际读出 12927」只有一种解释——
				// 有人在读取路径上换掉了内容，而且没改元数据。
				caps = append(caps, scoreCap{Code: "DECISIVE_FILE_IDENTITY", Band: bandD,
					Reason: "文件长度与实际读出字节数不符，读到的不是该路径描述的对象：" +
						scoreEvidenceSummary(hardware, keys)})
			} else if foreign, policy := foreignPolicyIn(conflictBasis); foreign {
				// SELinux 策略里的厂商指纹命中了**别的**家族。
				//
				// 为什么这条能压到 D 而普通的通道冲突不能：普通冲突的两种解释是
				// 「设备不对」或「厂商口径不同」；而策略文件里的类型名是编译进
				// vendor 分区的产物，改了 init 就起不来。也就是说这条证据的
				// 失败方向只有一种——镜像本身来自另一个厂商。
				caps = append(caps, scoreCap{Code: "DECISIVE_FOREIGN_POLICY", Band: bandD,
					Reason: "SELinux 策略里的厂商指纹命中 " + policy + "，与声明的 SoC 家族不符：" +
						scoreEvidenceSummary(hardware, keys)})
			} else if identity := identityMismatchKeys(conflictBasis); len(identity) > 0 {
				caps = append(caps, scoreCap{Code: "DECISIVE_PROFILE_UNMATCHED", Band: bandD,
					Reason: "声明 SoC 已登记，但实测身份通道指向任何已登记画像之外（" +
						strings.Join(identity, "、") + "）：" + scoreEvidenceSummary(hardware, keys)})
			}
		}
		// Only the overlay channel fired: the 15-point overlay deduction below is the
		// whole price of it, and no 30-point hardware deduction is added on top.
		// Either way, name the channels that stayed unreadable (§5.1).
		if gaps, reason := scoreUnreadableKeys(hardware); len(gaps) > 0 {
			undetermined = append(undetermined, scoreUndetermined{Axis: axis.Code,
				Keys: gaps, Reason: reason})
		}
	case "not_observed":
		decided++
		// 「这一标签没有冲突」不等于「每条通道都比过」。某条通道读不到、另一条通道给了确认时，
		// 聚合状态就是 not_observed，而缺口的出口原来只在 hit 分支——于是「GPU 族从没比过」
		// 在报告里一个字都没有。实测：5 份 glesRenderer、6 份 cpuCapacity 正是这个形状
		// （2026-12-08 审计）。这里补上同一个出口，原因码用现成的字段四态，不动分数。
		if gaps, reason := scoreUnreadableKeys(hardware); len(gaps) > 0 {
			undetermined = append(undetermined, scoreUndetermined{Axis: axis.Code,
				Keys: gaps, Reason: reason})
		}
	default:
		undetermined = append(undetermined, scoreUndeterminedFor(axis.Code, hardware))
	}
	// PROFILE_UNSET is published regardless of the label's aggregate state, and that is
	// deliberate. The state answers "is there a conflict?" — one confirming channel is
	// enough to answer it. This gap answers a different question: "was every registered
	// channel actually checked?" A device can be not_observed on the strength of
	// ram_dispersion alone while its capacity channel was never compared to anything,
	// and hiding that behind the aggregate state is how a reader concludes a channel was
	// verified when it was merely never evaluated.
	//
	// It is not folded into the state machine because doing so would make an unset
	// expectation look like an unanswered capture, which would drop coverage on devices
	// whose capture is perfectly fine — `sdm845` has no capacities by design.
	if keys := profileUnsetKeys(hardware); len(keys) > 0 {
		undetermined = append(undetermined, scoreUndetermined{Axis: axis.Code,
			Keys: keys, Reason: scoreReasonProfileUnset})
	}
	// Symmetric with the block above and for the same reason: the aggregate state answers
	// "is there a conflict?", this answers "was the memory channel actually comparable?".
	// A device can be not_observed on the strength of ram_dispersion or cpu_core_set while
	// every memory reading was unreadable, and hiding that behind the aggregate state is how
	// a reader concludes a channel was checked when it was merely never evaluated.
	//
	// This gap is the only visible trace of the defect it fixes. Measured 2026-11-27 on
	// c2bee523: rewriting all four memory values to `not-a-size` left value 97, band B, the
	// declaration axis at 100 and coverage at 1.00 — identical to the untouched report, gap
	// list included. So there is no "coverage will drop" fallback to lean on here; if this
	// emission is removed the defect returns in full, and
	// TestUnparseableRamIsInvisibleWithoutTheGap asserts exactly that.
	// 「读了策略但没能指认」的两种状态：单列原因码，否则它们一个字都不出现在报告里。
	undetermined = append(undetermined, policyUndecidedGaps(axis.Code, hardware)...)
	if keys := basisKeys(hardware, unparseableBasisPrefix); len(keys) > 0 {
		// 按字段分流：UNPARSEABLE_RAM 的文案是「读到内存值，但按它声明的单位读不出数」。
		// 但这条出口覆盖的不只是内存——cpu.cpuCapacity / memory.cmaTotal / glesRenderer 的
		// 垃圾值也走这里。把它们一起报成 UNPARSEABLE_RAM，会让运维去查解析器里根本不存在的那条。
		// 2026-12-08 审计（原因码错名）。
		memKeys, otherKeys := []string{}, []string{}
		for _, key := range keys {
			if strings.HasPrefix(key, "memory.") {
				memKeys = append(memKeys, key)
				continue
			}
			otherKeys = append(otherKeys, key)
		}
		if len(memKeys) > 0 {
			undetermined = append(undetermined, scoreUndetermined{Axis: axis.Code,
				Keys: memKeys, Reason: scoreReasonUnparseable})
		}
		if len(otherKeys) > 0 {
			undetermined = append(undetermined, scoreUndetermined{Axis: axis.Code,
				Keys: otherKeys, Reason: scoreReasonUnparseableValue})
		}
	}

	// 单位读懂了、数值却不可能是它声称的那个量（例如 memory.totalRam = 0.10 GiB）。
	// 它与 unparseable 分开：修法不同——那个要补解析器，这个要查采集端的单位。
	if keys := basisKeys(hardware, implausibleValuePrefix); len(keys) > 0 {
		undetermined = append(undetermined, scoreUndetermined{Axis: axis.Code,
			Keys: keys, Reason: scoreReasonImplausibleRam})
	}

	// identity_conflict: two branches with very different weight. A model/device
	// disagreement means the app's own view of the hardware contradicts the boot
	// hardware — that is decisive. A SKU-only disagreement is a real finding but a
	// legitimately explainable one: on the Pixel 6 the shell and the app uid report
	// different SKUs by design, so treating it as decisive would flag an honest device.
	// The branch is decided by which pair actually disagreed, not by the label alone.
	identity, _ := scoreLabelByCode(labels, "identity_conflict")
	total++
	switch identity.State {
	case "hit":
		decided++
		keys, detail := identityConflictEvidence(identity)
		// A one-sided identity pair is a different finding than a disagreeing one, and it
		// must carry its own explanation: `identityConflictEvidence` walks the pairs by
		// value, and a blank side never matches, so it would return an empty detail here.
		if asymmetry := identityAsymmetryDetail(identity); asymmetry != "" {
			detail = asymmetry
			if keys == nil {
				keys = []string{"identity_asymmetry"}
			}
		}
		points, code := declarationIdentityPoints, "IDENTITY_APP_UID"
		decisive := true
		if skuOnlyIdentityConflict(identity) {
			points, code, decisive = declarationIdentitySkuPoints, "IDENTITY_SKU", false
		}
		axis.Deductions = append(axis.Deductions, scoreDeduction{Code: code,
			Label: identity.Code, Axis: axis.Code, Points: points, Keys: keys, Detail: detail})
		if gaps, reason := scoreUnreadableKeys(identity); len(gaps) > 0 {
			undetermined = append(undetermined, scoreUndetermined{Axis: axis.Code,
				Keys: gaps, Reason: reason})
		}
		if decisive {
			caps = append(caps, scoreCap{Code: "DECISIVE_IDENTITY_APP_UID", Band: bandD, Reason: detail})
		}
	case "not_observed":
		decided++
	default:
		undetermined = append(undetermined, scoreUndeterminedFor(axis.Code, identity))
	}

	// overlay_codename: 15 points, projected from the hardware label's evidence rows.
	//
	// The deduction's Label is hardware_declaration_conflict, not "overlay_codename": an
	// overlay codename mismatch is one channel of that label (§13 F2), and the contract
	// says a channel does not become a label. Emitting "overlay_codename" here invented a
	// twelfth label name that no profile emits and no document lists — the ledger then
	// showed a label the reader could not look up anywhere else.
	overlayState, overlayKeys, overlayDetail, overlayReason := overlayCodenameState(hardware)
	// 同一条计量单位的第二条通道：镜像内部的路径互相矛盾（overlayPathConflictIn）。
	//
	// 它刻意**不开第四个单元**：分母是「这台机器上能问几个问题」，不是「我们有几个检测
	// 手段」。分母从 3 变 4 会让一台三个问题都回答了的设备覆盖率掉到 0.75，契约
	// （TestScoreDeclarationAxisHasExactlyThreeUnits）与所有历史报告的覆盖率都会跟着动，
	// 而这第二条通道回答的仍然是同一个问题——「镜像里的 overlay 证据自洽吗」。
	overlayReading := overlayEvidenceReadingOf(parameters)
	pathConflict := overlayReading.Conflict
	total++
	switch overlayState {
	case "hit":
		decided++
		axis.Deductions = append(axis.Deductions, scoreDeduction{Code: "OVERLAY_CODENAME_MISMATCH",
			Label: hardware.Code, Axis: axis.Code, Points: declarationOverlayPoints,
			Keys: overlayKeys, Detail: overlayDetail})
	case "not_observed":
		decided++
	default:
		// 代号对读不到，但路径冲突是一条**正断言**：采集端已经把两条可读路径比过了。
		// 有结论就不该再报「这一格没判」——同一件事既扣了分又算作未定，读者只会得出
		// 「扣分是猜的」。不可比的那一侧改写进扣分明细，免得读者以为代号对也核过。
		if pathConflict.Hit {
			decided++
		} else {
			undetermined = append(undetermined, scoreUndetermined{Axis: axis.Code, Keys: overlayKeys, Reason: overlayReason})
		}
	}
	if pathConflict.Hit {
		detail := pathConflict.Detail
		if overlayState == "insufficient" {
			detail += "（" + strings.Join(overlayKeys, "、") + " 不可比，本条只依据镜像内路径）"
		}
		axis.Deductions = append(axis.Deductions, scoreDeduction{Code: "OVERLAY_PATH_CONFLICT",
			Label: overlayLabelName, Axis: axis.Code, Points: overlayPathConflictPoints,
			Keys: pathConflict.Keys, Detail: detail})
	}
	// 「没核成」的三种形状各说一句：只有一条可读路径、行本身没读到、证据串被截断。
	// 不扣分——它们的意义是让沉默现形，而不是给设备加罪。2026-12-08 普查：77 份活跃报告里
	// 18 份只有一条可读路径、12 份该行 UNAVAILABLE，此前账本一个字都没说。
	if gap := overlayReading.gap(); gap != nil {
		undetermined = append(undetermined, *gap)
	}
	// 型号 ↔ 代号：只报缺口、不扣分。判它要一张覆盖不全的表，所以判据是单向的
	// （表里没这个型号就一个字都不说）。见 model_codenames.go。
	if gap := modelCodenameMismatch(parameters); gap != nil {
		undetermined = append(undetermined, *gap)
	}
	// 身份与构建类字段的覆盖缺口（2026-12-08 盲区扫描的产出）：
	// buildId / brand / type / board / product / cpu.hardware 读不到时，
	// rom-review 与配置一致码都无法比对，而报告上一个字都没有。只记缺口、不扣分。
	if gap := identityCoverageGap(parameters, undetermined); gap != nil {
		undetermined = append(undetermined, *gap)
	}
	// 同一个读数，两档口径：表里认不出代号 → 缺口（0 分）；代号是另一台已登记型号的 → 扣 10 分。
	if deduction := modelCodenameConflict(parameters); deduction != nil {
		axis.Deductions = append(axis.Deductions, *deduction)
	}

	// 构建号里带着别的已登记代号：不需要基线，靠的是构建号自身与声明代号的自洽。
	if deduction := buildIdCodenameConflict(parameters); deduction != nil {
		axis.Deductions = append(axis.Deductions, *deduction)
	}
	// virtual_build_markers belongs to the behavior axis and is deducted there, so the
	// 产品级代号与设备代号：只有「product 是另一台已登记机型的代号」才扣分。
	// 不比 board —— 多数 OEM 的 ro.board.platform 写的是 SoC 名（MI 8 是 sdm845），
	// 拿它跟代号比同族，等于给每台非 Pixel 机器加一条噪音（第一版就这么错了）。
	if deduction := boardProductCodenameConflict(parameters); deduction != nil {
		axis.Deductions = append(axis.Deductions, *deduction)
	}
	// declaration axis never touches it (R2: one root cause, one hit). The frontend
	// cpu.hardware：只认「另一台已登记机型的代号」，平台名一律沉默。
	if deduction := hardwareCodenameConflict(parameters); deduction != nil {
		axis.Deductions = append(axis.Deductions, *deduction)
	}
	// pins undetermined[].reason to the four field states, so this is deliberately not
	// 屏幕几何：分辨率 ÷ 密度 与声明的对角线尺寸必须算得过来（容差 25%）。
	// 改 densityDpi 是最省事的「换一台机器」手法，而分辨率与尺寸不会跟着变。
	if gap := displayGeometryFinding(parameters); gap != nil {
		undetermined = append(undetermined, *gap)
	}
	// emitted as a fifth reason code: the reader can already see the marker in the
	// 图形栈自洽：vendor 与 renderer 必须指向同一家（认不出的厂商一律放过）。
	if gap := graphicsStackFinding(parameters); gap != nil {
		undetermined = append(undetermined, *gap)
	}
	// behavior ledger, and inventing a status would corrupt the reason enum.
	// 堆上限与刷新率：同一份报告内部的算术，真机不可能违反。
	if gap := heapLimitFinding(parameters); gap != nil {
		undetermined = append(undetermined, *gap)
	}
	if gap := refreshModeFinding(parameters); gap != nil {
		undetermined = append(undetermined, *gap)
	}

	// 窗口不可能比屏幕大（允许 2% 余量）。
	if gap := windowFitsDisplayFinding(parameters); gap != nil {
		undetermined = append(undetermined, *gap)
	}
	// Wi-Fi 频率必须落在合法频段里，且与声明的频段一致。
	if gap := wifiBandFinding(parameters); gap != nil {
		undetermined = append(undetermined, *gap)
	}
	// CPU ABI：abi64 必须是 abis 的子集，且与 arch 位数一致。
	if gap := abiConsistencyFinding(parameters); gap != nil {
		undetermined = append(undetermined, *gap)
	}
	// timeline: is the declared security patch newer than the declared build?
	// 编解码器厂商前缀必须与 SoC 厂商一致（只认明确关键字）。
	if gap := codecVendorFinding(parameters); gap != nil {
		undetermined = append(undetermined, *gap)
	}
	// 传感器：FIFO 数不可能超过总数（子集关系）。
	if gap := sensorFifoCountFinding(parameters); gap != nil {
		undetermined = append(undetermined, *gap)
	}
	// 注册表驱动的判据：每条判据一个声明式条目，axis 只负责遍历。
	// 新增判据往 declarationProbes() 里加一条即可，不存在「插进别人 if 分支」这种错法
	// ——本批为此踩过六次，而结构守卫只能事后抓，注册表是事前根除。
	if probeDeductions, probeGaps := runDeclarationProbes(declarationArgs{
		Parameters: parameters, Hardware: hardware, Labels: labels, Gate: gate,
		Undetermined: undetermined,
	}); len(probeDeductions) > 0 || len(probeGaps) > 0 {
		axis.Deductions = append(axis.Deductions, probeDeductions...)
		undetermined = append(undetermined, probeGaps...)
	}
	if gap := coresConfiguredFinding(parameters); gap != nil {
		undetermined = append(undetermined, *gap)
	}
	// 启动状态：取值必须在词表里；green 必须配 enforcing。
	if gap := bootStateFinding(parameters); gap != nil {
		undetermined = append(undetermined, *gap)
	}
	// 报告来源：包名与签名都必须是我们发布过的那个 App。
	if gap := appProvenanceFinding(parameters); gap != nil {
		undetermined = append(undetermined, *gap)
	}
	// 进程位宽：64 位进程必须跑在 64 位能力上（只判这个方向）。
	if gap := processBitnessFinding(parameters); gap != nil {
		undetermined = append(undetermined, *gap)
	}
	// 同一个事实的两次读数：系统声明 vs 驱动实测的 GLES 版本。
	if gap := glesVersionFinding(parameters); gap != nil {
		undetermined = append(undetermined, *gap)
	}
	// 同一块屏的两次读数：DisplayMetrics vs visibleDisplays 的默认项。
	if gap := displayDefaultResolutionFinding(parameters); gap != nil {
		undetermined = append(undetermined, *gap)
	}
	// 同一块屏的刷新率也要对得上。
	if gap := defaultDisplayRefreshFinding(parameters); gap != nil {
		undetermined = append(undetermined, *gap)
	}
	// Android 版本名与 API 级别必须成对（标准映射）。
	if gap := releaseApiFinding(parameters); gap != nil {
		undetermined = append(undetermined, *gap)
	}
	if deduction, gap := declarationTimeline(parameters); deduction != nil {
		axis.Deductions = append(axis.Deductions, *deduction)
	} else if gap != nil {
		undetermined = append(undetermined, *gap)
	}

	// freq table: does the kernel's own OPP ladder agree with the declared SoC?
	if deduction, gap := declarationFreqTable(parameters); deduction != nil {
		axis.Deductions = append(axis.Deductions, *deduction)
	} else if gap != nil {
		undetermined = append(undetermined, *gap)
	}

	// attestation: does the self-reported boot chain agree with the one the attestation
	// material records? Independent of the tier decision — a device can be unverified and
	// consistent, or (in principle) verified and contradictory — so this reads the evidence
	// struct rather than the tier.
	evidence := attestationEvidence(parameters)
	// R2: a machine already convicted of being virtual is not charged again for contradicting
	// itself about its boot chain — see the guard's argument in attestationConflict.
	if deduction := attestationConflict(parameters, evidence, virtualEvidenceConfirmed(labels, parameters, gate)); deduction != nil {
		axis.Deductions = append(axis.Deductions, *deduction)
	} else if gap := attestationGap(parameters, evidence); gap != nil {
		// 没扣分不等于「核过了」：认证材料有值、而 environment.verifiedBoot 这一侧读不到时，
		// 旧实现一声不响（attestationConflict 直接 return nil，注释还写着「由轴自己的覆盖率
		// 记账」——可 verifiedBoot 不在任何 label 的 Evidence 里，根本没有谁替它记账）。
		// 2026-12-08 审计发现的 B 类：不扣分，只进缺口。
		undetermined = append(undetermined, *gap)
	}
	// The attestation gap is recorded whenever nothing was submitted for verification, and it is
	// keyed on the field the report would carry once the client transports it — that is
	// environment.attestationChain, not environment.keyProtection.
	//
	// Measured 2026-11-27, report c2bee523: the gap read
	//   declaration: environment.keyProtection → NOT_ARCHIVED
	// while the same document carried
	//   [AVAILABLE] environment.keyProtection = TEE
	// A gap that names a row the report actually archived, and calls it not-archived, contradicts
	// the evidence in its own response. An operator reading it would go looking for a collection
	// bug that does not exist, while the real hole — no chain bytes were ever sent — stayed
	// unnamed. The key below is the one the client would fill; until it does, NOT_ARCHIVED is
	// literally true of it.
	//
	// The gap still exists for the reason it was added: a tier of SELF_REPORTED must not look
	// like a quiet, unremarkable result. "We never had anything to verify" is a gap in the
	// judgement, and this package's convention is that gaps are listed.
	//
	// REJECTED and UNBOUND are deliberately NOT gaps: something *was* checked and it failed,
	// which is a finding, not a hole. Those travel on the tier note and the conflict
	// deduction if the two statements disagree.
	if evidence.State == AttestationStateAbsent {
		undetermined = append(undetermined, scoreUndetermined{
			Axis:   axis.Code,
			Keys:   []string{attestationChainParameter},
			Reason: scoreReasonAttestationUnsubmitted,
		})
	}

	finalizeScoreAxis(&axis, decided, total)
	return axis, caps, undetermined
}

// declarationTimelinePoints is the smallest weight this ledger can express, and that is the
// whole argument for it.
//
// The finding is a date that cannot be true: `system.patch` (Build.VERSION.SECURITY_PATCH)
// names a security patch *later* than the build that carries it. A ROM cannot ship a fix
// that did not exist when it was compiled. Measured on three machines (2026-11-26):
//
//	MI 8, factory build      buildTime 2021-10-28  patch 2020-12-01  → patch 11 months earlier, clean
//	LDPlayer 9               buildTime 2026-06-15  patch 2024-02-05  → patch 16 months earlier, clean
//	Samsung-shaped disguise  buildTime 2024-08-13  patch 2026-07-05  → patch 23 months *later*, contradiction
//
// Why not decisive, and why not 30 points. One device out of three is not calibration, and
// there is an innocent mechanism that produces the same shape: a vendor can push a
// patch-level OTA without rebuilding `ro.build.date`, in which case the running system
// legitimately reports a patch newer than the recorded build time. That is a real
// (if sloppy) release process, not an attack, so this must never cap a band. Five points
// keeps it visible in the ledger and in the ordering without letting a bookkeeping quirk
// decide a device's grade on its own.
//
// Five axis points is 2 published points, not 5. Deduction points are on a 0–100 scale inside
// their axis, and the total is the weight-averaged combination of the three axes
// (declaration 40 / behavior 35 / usage 25), so this costs 5 × 40/100 = 2 of the total. Ten
// would cost 4. Two points is deliberately small: the finding is a strong signal but the
// innocent explanation is real, and a number that moves four points on a suspicion invites
// people to tune it away instead of investigating it.
//
// What five points *does* do, and it is worth being explicit: R11 forbids band A as soon as
// any axis carries a deduction, so a hit costs the A band regardless of the point value. The
// weight therefore tunes the number, not the gate. That is the intended behaviour here — a
// contradictory date pair means "nothing disagreed" cannot honestly be claimed — but it means
// "low weight" must not be read as "low consequence".
const declarationTimelinePoints = 5

// declarationTimelineTolerance 是「补丁日期晚于构建日期」的合理窗口。
//
// ## 为什么从 1 天改成 90 天（2026-12-07）
//
// 旧值是一天，理由写在下面的旧注释里：时区折算可能让同一天差成两天。
// 那理由本身成立，但它假设「晚于构建日期就是不可能的」——**这个假设是错的**。
//
// 原版 Pixel 6（oriole，AP2A.240905.003.F1，真 Google 签名、rationale 未改）实测：
//
//	ro.build.date.utc                    = 2024-08-15（编译时间）
//	ro.build.version.security_patch      = 2024-09-05（补丁级别）
//	ro.build.id                          = AP2A.240905.003.F1  ← ID 里的 240905 就是 09-05
//
// 也就是：**build id 取的是它发布的补丁级别，ro.build.date 取的是编译时间。**
// 原厂机在这两者之间差 21 天是正常的，而且 id 与补丁日期是互相印证的。
// 一天容差把每一台原厂 Pixel 都判成「时间线矛盾」——扣 5 分、直接踢出 A 档。
// 诚实基准第一次跑就把它抓出来了（见 docs/DEFECT-LEDGER.md）。
//
// ## 为什么是 90 天，以及这个数的证据强度
//
// 只有**一台**原厂样本（21 天），外加一份伪装样本（buildTime 2024-08-13 / patch 2026-07-05，
// 晚 23 个月）。所以：
//
//   - 90 天必须**明显大于**已知的最大合法值（21 天），留出厂商延迟发布的余量；
//   - 90 天必须**明显小于**已知的伪装值（约 700 天），否则真信号被放过。
//
// **这是 n=1 校准，不是统计。** 再拿到 2–3 台不同厂商的原厂样本后必须重看这个数；
// 在那之前它只保证「不误报已知的那一台」，不保证「覆盖所有厂商的正常发布节奏」。
// 这条限制写在这里而不是只写在文档里，因为它下一次被改动的理由就在这里。
const declarationTimelineTolerance = 90 * 24 * time.Hour

// declarationTimeline compares system.buildTime with system.patch.
//
// It returns a deduction when the patch date is more than `declarationTimelineTolerance` after the
// build date, or a gap when either row is present but could not answer. It never does both: a
// contradiction is a finding, and the unreadable rows that accompany it are already named by the
// hardware/identity/overlay channels above.
//
// The window used to be one day, on the reasoning that reducing an instant to a calendar date can
// land one day either side of a patch date for a build finished near midnight UTC. **That reasoning
// was still true and the threshold was still wrong** — see declarationTimelineTolerance for the
// stock Pixel 6 measurement that moved it to 90 days: `ro.build.id` carries the *patch* level while
// `ro.build.date` carries the *compile* time, so a three-week gap is the normal Google release
// cadence, not a contradiction.
func declarationTimeline(parameters []Parameter) (*scoreDeduction, *scoreUndetermined) {
	rows := map[string]profileEvidence{}
	for _, parameter := range parameters {
		key := parameter.Group + "." + parameter.Key
		if key != "system.buildTime" && key != "system.patch" {
			continue
		}
		row := profileEvidence{Key: key, Status: parameter.Status, Reason: parameter.Reason}
		if parameter.Status == "AVAILABLE" && parameter.Value != nil {
			row.Value = strings.TrimSpace(*parameter.Value)
		}
		rows[key] = row
	}
	usable := func(key string) (profileEvidence, bool, bool) {
		row, ok := rows[key]
		if !ok {
			// Absent and unreadable are different facts and must not be conflated.
			//
			// Absent means the capture never carried the row at all — the ordinary case for a
			// report from a field set that predates it, and for a synthetic fixture. Calling
			// that "a gap" would put two keys into every such document and make the rule look
			// like it had looked and failed, when it never had anything to look at. When
			// *both* rows are absent the check is simply not applicable and stays silent.
			return profileEvidence{Key: key, Status: "NOT_ARCHIVED"}, false, true
		}
		if row.Status != "AVAILABLE" || row.Value == "" ||
			strings.EqualFold(row.Value, "unknown") {
			return row, false, false
		}
		return row, true, false
	}

	buildRow, buildOK, buildAbsent := usable("system.buildTime")
	patchRow, patchOK, patchAbsent := usable("system.patch")
	if buildAbsent && patchAbsent {
		// Neither row exists: there is no timeline to check, and inventing a gap would claim
		// we tried. A real capture always carries both (Build.TIME and
		// Build.VERSION.SECURITY_PATCH are ordinary API reads).
		return nil, nil
	}
	gaps := []string{}
	// The two failure kinds are collected separately and ranked once at the end, because
	// their precedence is not the wire-status order: an unparsable row is AVAILABLE on the
	// wire, and scoreReasonRank would rank that below everything and let it be overwritten.
	// A refusal to answer outranks a value we could not interpret, which in turn outranks
	// "nothing was there".
	sawUnparsable := false
	failed := []profileEvidence{}
	unreadable := func(row profileEvidence) {
		gaps = append(gaps, row.Key)
		failed = append(failed, row)
	}
	unparsable := func() { sawUnparsable = true }

	var buildDay time.Time
	if buildOK {
		// RFC3339 carries its own offset; `.UTC()` is what makes the comparison independent
		// of the server's local zone. Dropping the offset and reading the wall-clock date
		// would shift the build day for any ROM built near midnight.
		parsed, err := time.Parse(time.RFC3339, buildRow.Value)
		if err != nil {
			buildOK = false
			unparsable()
		} else {
			year, month, day := parsed.UTC().Date()
			buildDay = time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
		}
	}
	if !buildOK {
		unreadable(buildRow)
	}

	var patchDay time.Time
	if patchOK {
		parsed, err := time.Parse("2006-01-02", patchRow.Value)
		if err != nil {
			patchOK = false
			unparsable()
		} else {
			patchDay = parsed.UTC()
		}
	}
	if !patchOK {
		unreadable(patchRow)
	}

	if !buildOK || !patchOK {
		// Precedence is resolved once, over the rows that actually failed: a refusal outranks
		// an uninterpretable value, which outranks an absent one. Ranking while walking the
		// rows would let whichever failure happened to be visited last win, and an unparsable
		// row carries status AVAILABLE on the wire, so it would rank below everything and be
		// overwritten by a sibling's mere absence.
		reason := ""
		for _, row := range failed {
			reason = scoreReasonRank(row.Status, reason)
		}
		if sawUnparsable && reason != "RESTRICTED" {
			reason = "UNPARSEABLE_TIMELINE"
		}
		if reason == "" || reason == "AVAILABLE" {
			reason = "UNAVAILABLE"
		}
		return nil, &scoreUndetermined{Axis: axisDeclaration, Keys: gaps, Reason: reason}
	}
	if patchDay.Sub(buildDay) <= declarationTimelineTolerance {
		return nil, nil
	}
	days := int(patchDay.Sub(buildDay).Hours() / 24)
	return &scoreDeduction{
		Code: "DECLARATION_TIMELINE_INVERSION", Label: "declaration_timeline",
		Axis: axisDeclaration, Points: declarationTimelinePoints,
		Keys: []string{"system.buildTime", "system.patch"},
		Detail: fmt.Sprintf("安全补丁日期晚于构建日期：system.patch=%s 比 system.buildTime=%s 晚 %d 天，"+
			"超出 %d 天的合理窗口；需人工确认是否厂商只推补丁而未重建构建时间",
			patchRow.Value, buildRow.Value, days, int(declarationTimelineTolerance.Hours()/24)),
	}, nil
}

// socFreqMismatchPoints prices a disagreement between the declared SoC and the kernel's own
// OPP ladder.
//
// Why it is worth more than the 10 charged for a denied firmware read: that one is the
// *absence* of an answer, and this is a positive contradiction between two independent
// kernel-level facts. Why it is worth less than the 15 charged for an overlay codename
// mismatch: that one is a direct disagreement about the same question (what device is this?),
// while this compares a declaration against a table that a vendor kernel may legitimately
// re-rate — undervolted and thermally-capped OPP tables exist, and a cluster can be fused down
// in production without the SoC changing.
//
// Why not decisive, beyond the generic "auxiliary evidence" instruction: the registry in
// socFreqTables holds two SoCs out of the six in socProfiles, both measured by hand once. A
// decisive cap resting on a two-entry hand-measured table would be a confident verdict built
// on a very thin floor. Twelve points keeps it in the ordering and out of the band gate.
const socFreqMismatchPoints = 12

// socFreqUncomparable is the reason attached when the ladder was readable but the registry
// had nothing to hold it against. It is deliberately its own code rather than one of the four
// field states: the row was AVAILABLE, and saying otherwise would misreport what happened.
const socFreqUncomparable = "SOC_FREQ_UNCOMPARABLE"

// declarationFreqTable checks the one SoC fingerprint a property-level disguise cannot reach.
//
// `cpu.cpufreqTable` is the kernel's OPP ladder, written from the device tree at boot and
// world-readable on every shipping handset. `ro.board.platform` is a string a setprop can
// rewrite in one line; the ladder is not, so the two are independent witnesses to the same
// question and disagreement between them is worth reporting.
//
// The three-state discipline matches declarationTimeline, and for the same reason: a report
// from a field set that predates the row never asked the question, so it must stay silent.
//
//   - absent / UNAVAILABLE: silence. Nothing was asked.
//   - RESTRICTED: a gap. The device was asked and refused, which is never a clean result.
//   - AVAILABLE and comparable: a verdict — deduction on disagreement, silence on agreement.
//   - AVAILABLE and not comparable: a gap, because an AVAILABLE input that produced no verdict
//     must be visible somewhere. This is the case the "AVAILABLE goes into basis or
//     undetermined" rule is actually about, and it is the case a handset with an unregistered
//     SoC lands in.
func declarationFreqTable(parameters []Parameter) (*scoreDeduction, *scoreUndetermined) {
	status, value := "", ""
	for _, p := range parameters {
		if p.Group+"."+p.Key != "cpu.cpufreqTable" {
			continue
		}
		status = p.Status
		if p.Status == "AVAILABLE" && p.Value != nil {
			value = strings.TrimSpace(*p.Value)
		}
	}
	switch status {
	case "RESTRICTED":
		return nil, &scoreUndetermined{Axis: axisDeclaration,
			Keys: []string{"cpu.cpufreqTable"}, Reason: "RESTRICTED"}
	case "AVAILABLE":
		// fall through to the comparison
	case "ERROR":
		return nil, &scoreUndetermined{Axis: axisDeclaration,
			Keys: []string{"cpu.cpufreqTable"}, Reason: "ERROR"}
	case "UNAVAILABLE":
		// 问了、没读到。与「这一行根本不存在」（字段集更旧）是两件事：
		// 前者必须说出来，后者一个字都不说——同一条纪律在 RESTRICTED 上早就遵守了
		// （上面那条分支），在 UNAVAILABLE 上却漏了，于是语料里 17 份报告本通道问了没答，
		// 报告上却像「没这条通道」。2026-12-08 审计发现的 B 类形状。
		return nil, &scoreUndetermined{Axis: axisDeclaration,
			Keys: []string{"cpu.cpufreqTable"}, Reason: "UNAVAILABLE"}
	default:
		// "" (absent)：这一行根本不在档，说明字段集比这条通道更旧。不发缺口。
		return nil, nil
	}

	// The declared SoC comes from the same resolver the hardware label uses, so this layer
	// never forms a second opinion about which chip the report claims.
	read := func(key string) string {
		for _, p := range parameters {
			if p.Group+"."+p.Key == key && p.Status == "AVAILABLE" && p.Value != nil {
				return *p.Value
			}
		}
		return ""
	}
	socID, _, known := declaredSoc(read)
	if !known {
		// No declaration, or a chip the registry has never heard of. Either way there is
		// nothing to hold the ladder against, and that is worth saying out loud: an operator
		// reading "no finding" here would otherwise assume the ladder was checked.
		return nil, &scoreUndetermined{Axis: axisDeclaration,
			Keys: []string{"cpu.cpufreqTable"}, Reason: socFreqUncomparable}
	}
	compared, agree, detail := socFreqComparison(socID, value)
	if !compared {
		return nil, &scoreUndetermined{Axis: axisDeclaration,
			Keys: []string{"cpu.cpufreqTable"}, Reason: socFreqUncomparable}
	}
	if agree {
		return nil, nil
	}
	return &scoreDeduction{
		Code: "SOC_FREQ_TABLE_MISMATCH", Label: "soc_freq_table",
		Axis: axisDeclaration, Points: socFreqMismatchPoints,
		Keys:   []string{"cpu.cpufreqTable", "cpu.cpuParts"},
		Detail: detail + "；需人工确认是否为厂商改配的频率表",
	}, nil
}

// identityConflictEvidence names the exact pair that disagreed. The comparison only
// uses the same declaration helpers the label used (usableIdentity,
// identityComparableForm, applicableIdentityPairs); it never inspects hardware.
// skuOnlyIdentityConflict reports whether the only identity pair that disagreed is the
// SKU pair. `identityConflictEvidence` walks appIdentityPairs in order, so a conflict
// that never touched system.model / system.device is SKU-only.
func skuOnlyIdentityConflict(label profileLabel) bool {
	rows := map[string]profileEvidence{}
	for _, row := range label.Evidence {
		rows[row.Key] = row
	}
	read := func(key string) string {
		if row, ok := rows[key]; ok && row.Status == "AVAILABLE" {
			return row.Value
		}
		return ""
	}
	sawConflict := false
	for _, pair := range applicableIdentityPairs(read) {
		left, right := usableIdentity(read(pair[0])), usableIdentity(read(pair[1]))
		if left == "" || right == "" {
			continue
		}
		if identityComparableForm(left) == identityComparableForm(right) {
			continue
		}
		sawConflict = true
		if pair[0] != "system.sku" {
			return false
		}
	}
	return sawConflict
}

// identityAsymmetryDetail returns the explanation of a one-sided identity pair, or "" when
// the label carries no such finding. `identityConflictEvidence` cannot report this case: it
// compares two usable values, and an asymmetry has only one.
//
// The wording matters. It must not say "tampered" — the score cannot know that. It must say
// what was observed: both sides of the same declaration were read successfully, and only one
// of them produced a value. A reader can then decide whether that is a ROM quirk or a deleted
// property.
func identityAsymmetryDetail(label profileLabel) string {
	for _, row := range label.Evidence {
		if row.Key == "identity_asymmetry" {
			return row.Value
		}
	}
	return ""
}

func identityConflictEvidence(label profileLabel) ([]string, string) {
	rows := map[string]profileEvidence{}
	for _, row := range label.Evidence {
		rows[row.Key] = row
	}
	read := func(key string) string {
		if row, ok := rows[key]; ok && row.Status == "AVAILABLE" {
			return row.Value
		}
		return ""
	}
	keys := []string{}
	details := []string{}
	for _, pair := range applicableIdentityPairs(read) {
		left, right := usableIdentity(read(pair[0])), usableIdentity(read(pair[1]))
		if left == "" || right == "" {
			continue
		}
		if identityComparableForm(left) != identityComparableForm(right) {
			keys = append(keys, pair[0], pair[1])
			details = append(details, fmt.Sprintf("%s=%s 与 %s=%s", pair[0], left, pair[1], right))
		}
	}
	if len(keys) == 0 {
		keys = scoreAvailableKeys(label)
	}
	detail := strings.Join(details, "；")
	if detail == "" {
		detail = "app 侧声明与属性读数不一致"
	}
	return keys, detail
}

// behaviorAxis prices what the device *does*: the ten profile labels the behaviour table
// owns, plus the three virtualization channels that read raw parameters (structural,
// qemu boot flag, firmware). gates 是可选闸门（见 scoreGateOf）。
func behaviorAxis(labels []profileLabel, parameters []Parameter, gates ...scoreGate) (scoreAxis, []scoreCap, []scoreUndetermined) {
	gate := scoreGateOf(gates)
	axis := newScoreAxis(axisBehavior)
	caps := []scoreCap{}
	undetermined := []scoreUndetermined{}
	decided, total := 0, 0
	markerHit := false
	for _, rule := range behaviorScoreTable {
		label, _ := scoreLabelByCode(labels, rule.Label)
		total++
		switch label.State {
		case "hit":
			decided++
			keys := scoreAvailableKeys(label)
			detail := rule.Detail + "：" + scoreEvidenceSummary(label, keys)
			axis.Deductions = append(axis.Deductions, scoreDeduction{Code: rule.Code, Label: rule.Label,
				Axis: axis.Code, Points: rule.Points, Keys: keys, Detail: detail})
			// §5.1: a hit still has to name the rows it could not read. Otherwise the
			// administrator sees "hook detected" and never learns that the mount-hint row
			// was RESTRICTED, which is the difference between one channel and two.
			if gaps, reason := scoreUnreadableKeys(label); len(gaps) > 0 {
				undetermined = append(undetermined, scoreUndetermined{Axis: axis.Code,
					Keys: gaps, Reason: reason})
			}
			if rule.Decisive {
				caps = append(caps, scoreCap{Code: "DECISIVE_VIRTUAL_BUILD", Band: bandD, Reason: detail})
				markerHit = true
			}
		case "not_observed":
			decided++
		default:
			undetermined = append(undetermined, scoreUndeterminedFor(axis.Code, label))
		}
	}
	// One cause, one deduction: the structural channel only speaks when the blocklist
	// stayed silent. It adds itself after the table so the deduction order stays stable.
	//
	// It must still be *finalized*, which is why the axis is finalized after this point
	// rather than before it: appending a 35-point deduction to an axis whose score was
	// already computed printed a document that contradicted itself — deductions summing to
	// 50 next to an axis score of 85 (= 100 − 15), and a weighted total that could not be
	// recomputed from either. Measured on LDPlayer 9, where the structural channel is the
	// one that fires: the axis claimed 85 while its own ledger said 50.
	if deduction, ok := structuralVirtualDeduction(parameters, markerHit); ok {
		axis.Deductions = append(axis.Deductions, deduction)
		caps = append(caps, scoreCap{Code: "DECISIVE_VIRTUAL_BUILD", Band: bandD, Reason: deduction.Detail})
		markerHit = true // one cause, one deduction: the qemu flag must not charge again.
	}
	// The QEMU boot flag is the third channel, and the last one to speak. It is the
	// device's own bootloader telling the kernel it is under QEMU, which is why it is
	// priced at the same 35 as the other two: it is the same fact, observed differently.
	//
	// It only speaks when neither of the other two did (R2), so a device that reports all
	// three does not collect 105 points for one cause.
	//
	// 环境闸门：字段集 <26 的报告里 system.bootQemu 这条通道根本不存在（since=26）。
	// 「不存在」不能被读成「读到了干净的 0」——真机和缺字段的老报告在文档上会变得
	// 一模一样，而这恰恰是这一整轮要消灭的那类误读。所以这里不判它：既不扣分，也不
	// 让它的缺席冒充阴性，改由下面的环境缺口把它记成 unknown。
	if !gate.environmentUnknown() {
		if deduction, ok := qemuBootFlagDeduction(parameters, markerHit); ok {
			axis.Deductions = append(axis.Deductions, deduction)
			caps = append(caps, scoreCap{Code: "DECISIVE_VIRTUAL_BUILD", Band: bandD, Reason: deduction.Detail})
			markerHit = true
		}
	}
	// The firmware and driver channels are stronger than any property, because they are not
	// properties: DMI is a table the kernel registers or does not, and /sys/module is the set
	// of drivers the running kernel actually loaded. setprop and resetprop cannot touch
	// either one. They are still priced the same 35 and still yield to the channels above
	// (R2), so a device that trips several of them is charged once.
	for _, deduction := range firmwareVirtualDeductions(parameters, markerHit) {
		axis.Deductions = append(axis.Deductions, deduction)
		caps = append(caps, scoreCap{Code: "DECISIVE_VIRTUAL_BUILD", Band: bandD, Reason: deduction.Detail})
		markerHit = true
	}
	// A refusal to answer is not a conviction, so it is appended after every decisive channel
	// has had its chance (R2) and it never adds a cap. It is the last thing the axis says
	// because it is the weakest thing the axis can say: something was asked and not answered.
	axis.Deductions = append(axis.Deductions, firmwareReadDeniedDeductions(parameters, markerHit)...)
	// The refusal channels are named, not priced. A RESTRICTED cpuInfo is not evidence of
	// anything except that the question went unanswered, and pricing it would mean charging
	// a device for its own lockdown — the same reason FIRMWARE_READ_DENIED sits at 10 and
	// never carries a cap. Before this line the two structural keys were invisible to the
	// ledger: the channel said nothing and the axis printed the same document it prints for
	// a handset that was read and agreed.
	undetermined = append(undetermined, structuralChannelGaps(parameters)...)
	// 环境闸门：字段集 24/25 的报告没有 environment.overlayEvidence（since=25）与
	// system.bootQemu（since=26）——这两条就是这份报告里「环境维度」的全部通道。
	// 一条都不存在时，环境既不能判成虚拟，也不能判成干净，只能记成 unknown 并说明
	// 原因是字段集，不是权限，也不是设备拒绝回答（那是 RESTRICTED 的语义）。
	// 记成一条缺口而不是两条：修法是同一个（换字段集重采），拆成两条会让运维以为
	// 有两处独立问题要处理。
	if gate.environmentUnknown() {
		undetermined = append(undetermined, scoreUndetermined{Axis: axisBehavior,
			Keys:   environmentGateKeys(gate),
			Reason: scoreUndecidedFieldSetNoEnvironment})
	} else {
		undetermined = append(undetermined, qemuBootFlagGaps(parameters)...)
	}
	// environment.capBnd is deliberately NOT priced here. It is collected, projected and
	// archived, and the archived value is always 0000000000000000 for this process — measured
	// on a Pixel 6 and on LDPlayer 14, and true of every app-uid process on both (only init,
	// zygote and system daemons hold 0x1ffffffffff). An app process is forked by zygote with
	// its bounding set cleared, so a threshold over this field can only ever return "normal":
	// a rule that cannot fire is indistinguishable from a rule that never ran, which is the
	// same failure this repository keeps paying for. See field_dictionary.go for what the
	// field is for now — a recorded fact, not a judgement.
	finalizeScoreAxis(&axis, decided, total)
	return axis, caps, undetermined
}

// virtualEvidenceConfirmed reports whether this capture has already been identified as a
// virtual device, by either of the two channels the behaviour axis prices.
//
// It exists so the usage axis can ask "is this machine already known to be an emulator?"
// without re-deriving the verdict: the marker label is read from the labels that were
// already computed, and the structural channel from the same two parameters the deduction
// reads. No third opinion is formed here.
//
// gates 是可选闸门（见 scoreGateOf）。环境闸门触发时这里也必须跳过 qemu 通道：一条
// 「本轮不判」的通道若还能改变使用轴的 U2 抑制，它就是被一个别的轴的规则偷偷用了，
// 而「不判」这两个字在报告上就成了一句空话。
func virtualEvidenceConfirmed(labels []profileLabel, parameters []Parameter, gates ...scoreGate) bool {
	gate := scoreGateOf(gates)
	if marker, ok := scoreLabelByCode(labels, "virtual_build_markers"); ok && marker.State == "hit" {
		return true
	}
	if len(structuralVirtualEvidence(structuralVirtualRead(parameters))) > 0 {
		return true
	}
	// The boot flag is the third channel, and it must count here too. If it only priced
	// the behaviour axis but did not confirm virtualisation, a device whose sole evidence
	// is ro.boot.qemu=1 would be charged 35 points and then *also* charged 12 for a fresh
	// boot on an aged image — the same cause billed twice, which is what R2 forbids.
	if !gate.environmentUnknown() {
		if _, ok := qemuBootFlagDeduction(parameters, false); ok {
			return true
		}
	}
	// And the firmware channels, for the same reason: a device convicted by its DMI table
	// must not also be charged for a fresh boot on an aged image.
	if len(firmwareVirtualDeductions(parameters, false)) > 0 {
		return true
	}
	return false
}

// structuralVirtualRead collects the two structural channel readings from the archive.
// Shared by the deduction and by the usage-axis suppression so both ask the same question
// from the same evidence; a second reader would be a second definition.
func structuralVirtualRead(parameters []Parameter) map[string]string {
	values := make(map[string]string, 2)
	for _, key := range []string{"cpu.cpuInfo", "system.boardPlatform"} {
		for _, p := range parameters {
			if p.Group+"."+p.Key != key || p.Status != "AVAILABLE" || p.Value == nil {
				continue
			}
			values[key] = *p.Value
			break
		}
	}
	return values
}

// structuralVirtualDeduction is the escape hatch for an emulator that defeats the blocklist.
//
// It is silent when the marker rule already hit: one cause, one deduction (R2). It is also
// silent when neither structural channel has anything to say, which is the normal case for
// a real handset and must stay that way — a channel that reports "unrecognised" as evidence
// would fire on every ARM part we have not seen yet.
func structuralVirtualDeduction(parameters []Parameter, markerHit bool) (scoreDeduction, bool) {
	if markerHit {
		return scoreDeduction{}, false
	}
	values := structuralVirtualRead(parameters)
	keys := make([]string, 0, 2)
	for _, key := range []string{"cpu.cpuInfo", "system.boardPlatform"} {
		if strings.TrimSpace(values[key]) != "" {
			keys = append(keys, key)
		}
	}
	basis := structuralVirtualEvidence(values)
	if len(basis) == 0 {
		return scoreDeduction{}, false
	}
	// The detail names the measurement, not a verdict. "This is an emulator" is a
	// conclusion; "cpuInfo reports a desktop part while the device declares a handset" is
	// what was observed, and the reader can disagree with it.
	detail := "设备自相矛盾：" + strings.Join(basis, "、")
	if cpuInfoContradictsHandset(values["cpu.cpuInfo"]) {
		detail += "（cpu.cpuInfo=" + strings.TrimSpace(values["cpu.cpuInfo"]) + "）"
	}
	if boardPlatformIsGeneric(values["system.boardPlatform"]) {
		detail += "（system.boardPlatform=" + strings.TrimSpace(values["system.boardPlatform"]) + "）"
	}
	return scoreDeduction{
		Code:   "STRUCTURAL_VIRTUAL_EVIDENCE",
		Label:  "structural_virtual_evidence",
		Axis:   axisBehavior,
		Points: structuralVirtualPoints,
		Keys:   keys,
		Detail: detail,
	}, true
}

// structuralChannelGaps names the two structural channels that could not be read.
//
// structuralVirtualRead walks `parameters` directly and skips every row that is not
// AVAILABLE, which means a RESTRICTED or UNAVAILABLE cpuInfo left no trace anywhere: the
// channel silently said nothing, and the axis reported exactly what it reports on a handset
// that was read and agreed. R4 already requires the opposite for the table labels — every
// row that could not answer becomes a named gap — and these two keys are the only ones the
// behaviour axis reads without going through a label.
//
// Measured 2026-11-27 across 61 archived reports: cpu.cpuInfo is AVAILABLE in 60 and
// UNAVAILABLE in 1; system.boardPlatform is AVAILABLE in 58 and absent in 3. On a handset
// both are ordinary readable sources, so "could not read" is itself the signal worth naming.
//
// A key the report never carried is deliberately NOT named: that is "this capture predates
// the field", not "we asked and were refused". Same line hardware_facts.go draws for
// `unregistered_soc`, and the reason `parameterStatus` returns "" for an absent row.
func structuralChannelGaps(parameters []Parameter) []scoreUndetermined {
	gaps := []scoreUndetermined{}
	for _, key := range []string{"cpu.cpuInfo", "system.boardPlatform"} {
		switch status := parameterStatus(parameters, key); status {
		case "RESTRICTED", "UNAVAILABLE":
			gaps = append(gaps, scoreUndetermined{Axis: axisBehavior,
				Keys: []string{key}, Reason: status})
		}
	}
	return gaps
}

// scoreReasonBootFlagZero names a boot flag that exists and denies QEMU.
//
// It is a gap rather than a pass. ro.boot.qemu is absent on every handset in the library —
// all 14 real-device reports read UNAVAILABLE — and every capture that carries a value at
// all came from an emulator session (15 × "1", 6 × "0", measured 2026-11-27). A property
// that is present is already a deviation from the handset shape, so "0" is recorded rather
// than filed as a clean read. It is not priced because the emulator sessions that carry it
// are already convicted by other channels; all this needs to do is leave a trace.
const scoreReasonBootFlagZero = "QEMU_FLAG_ZERO"

// scoreReasonUnrecognisedBootFlag names a boot flag whose spelling the rule does not know.
// AOSP writes "1"; anything else is a captured fact nobody can interpret, and an
// unrecognised spelling must never look like a clean read.
const scoreReasonUnrecognisedBootFlag = "UNRECOGNISED_BOOT_FLAG"

// qemuBootFlagGaps records a boot flag the deduction could not act on.
//
// The deduction above prices exactly one spelling, "1". Every other value falls through
// silently, and "silent" is the same output an honest handset produces. This function is
// the trace for the other two shapes, and it is a gap in both cases on purpose: an
// unrecognised spelling is not evidence of QEMU, it is evidence that this channel was not
// comparable — the same distinction UNPARSEABLE_PARTITION_DATES draws in the usage axis.
//
// Note that the shipped collector cannot produce the "unrecognised" state:
// DeviceCollectors.kt whitelists ro.boot.qemu against `[01]` and coerces anything else to a
// null reading, which surfaces as UNAVAILABLE. So a gap here means the report did not come
// from the shipped APK, and the server must make that judgement itself rather than trust the
// client's filter. UNAVAILABLE stays silent because it is indistinguishable from a handset
// that never had the property, and 14 of 14 real reports read exactly that.
func qemuBootFlagGaps(parameters []Parameter) []scoreUndetermined {
	for _, p := range parameters {
		if p.Group+"."+p.Key != "system.bootQemu" || p.Status != "AVAILABLE" || p.Value == nil {
			continue
		}
		switch strings.TrimSpace(*p.Value) {
		case "1":
			return nil // priced by qemuBootFlagDeduction above
		case "0":
			return []scoreUndetermined{{Axis: axisBehavior,
				Keys: []string{"system.bootQemu"}, Reason: scoreReasonBootFlagZero}}
		default:
			return []scoreUndetermined{{Axis: axisBehavior,
				Keys: []string{"system.bootQemu"}, Reason: scoreReasonUnrecognisedBootFlag}}
		}
	}
	return nil
}

// qemuBootFlagDeduction prices system.bootQemu == "1".
//
// This is the device's own bootloader telling the kernel it is running under QEMU. It is
// the same fact as the other two channels, so it is worth the same 35 points, and it stays
// silent when either of them already spoke (R2, one cause one deduction). A device that
// reports all three must not collect 105 points for one cause.
//
// It is deliberately the *last* channel to speak, because it is the easiest to silence:
// ro.boot.qemu is a property, and `resetprop` can delete it. But deletion is
// indistinguishable from never having been set — a real handset and an emulator that wiped
// the flag both read UNAVAILABLE. That asymmetry is why this channel can only add
// evidence, never vouch for cleanliness: a missing flag is not a clean bill of health.
//
// The detail names the measurement rather than the verdict, so a reader can disagree.
func qemuBootFlagDeduction(parameters []Parameter, alreadyPriced bool) (scoreDeduction, bool) {
	if alreadyPriced {
		return scoreDeduction{}, false
	}
	for _, p := range parameters {
		if p.Group+"."+p.Key != "system.bootQemu" || p.Status != "AVAILABLE" || p.Value == nil {
			continue
		}
		if strings.TrimSpace(*p.Value) != "1" {
			// "0" is a real answer and means the bootloader did not claim QEMU. Anything
			// else is a value we do not recognise, and an unrecognised value is not
			// evidence — a channel that fires on surprises would fire on every new format.
			return scoreDeduction{}, false
		}
		return scoreDeduction{
			Code:   "QEMU_BOOT_FLAG",
			Label:  "qemu_boot_flag",
			Axis:   axisBehavior,
			Points: qemuBootFlagPoints,
			Keys:   []string{"system.bootQemu"},
			Detail: "bootloader 自报 QEMU 启动（system.bootQemu=1）",
		}, true
	}
	return scoreDeduction{}, false
}

// firmwareVirtualDeductions prices the two channels that are not properties at all.
//
// A property can be rewritten or deleted with setprop/resetprop. A DMI table cannot: the
// kernel either registers the DMI class or it does not, and on every ARM handset it does
// not. The loaded module list cannot be edited either without unloading a driver. So these
// two are the strongest evidence we have — stronger than ro.boot.qemu, which is just a
// string somebody could delete.
//
// They still yield to the channels above (R2, one cause one deduction), and they yield to
// each other: a device reporting both a DMI table and virtio drivers is one emulator, not
// two findings. Only the first is charged, so the ledger stays one-cause-one-line.
//
// "none" is a real answer and must stay silent: every ARM handset reports dmiIdentity=none
// and virtualModules=none, and a channel that fired on those would convict every phone in
// the fleet. A RESTRICTED reading is a gap, never a clean result — which is why the readers
// return null rather than "none" when the directory listing is denied.
func firmwareVirtualDeductions(parameters []Parameter, alreadyPriced bool) []scoreDeduction {
	if alreadyPriced {
		return nil
	}
	deductions := make([]scoreDeduction, 0, 2)
	for _, channel := range []struct {
		key, code, label, detail string
		hits                     func(string) bool
	}{
		{
			key: "system.dmiIdentity", code: "DMI_FIRMWARE_TABLE", label: "dmi_firmware_table",
			detail: "固件暴露 DMI 标识（ARM 手机不注册 DMI 类）",
			hits:   dmiIdentityIsGuest,
		},
		{
			key: "system.virtualModules", code: "VIRTIO_DRIVER_LOADED", label: "virtio_driver_loaded",
			detail: "内核加载了虚拟化驱动模块",
			hits:   virtualModulesAreLoaded,
		},
	} {
		value, ok := availableParameter(parameters, channel.key)
		if !ok || !channel.hits(value) {
			continue
		}
		deductions = append(deductions, scoreDeduction{
			Code:   channel.code,
			Label:  channel.label,
			Axis:   axisBehavior,
			Points: firmwareVirtualPoints,
			Keys:   []string{channel.key},
			Detail: channel.detail + "（" + channel.key + "=" + value + "）",
		})
		// One cause, one deduction: stop after the first channel that fires.
		break
	}
	return deductions
}

// firmwareReadDeniedPoints prices a *refusal to answer* on the two firmware channels.
//
// Why it exists at all. A denial used to be free. `availableParameter` returns false for a
// RESTRICTED row, so `firmwareVirtualDeductions` skipped it and the ledger showed nothing —
// which told an attacker that closing the door is cheaper than answering. Measured in the
// erasure experiment (本地专题文档 erasure-experiment.md（不进版本库） §4.3): `chmod 000 /sys/module` on
// LDPlayer 9 produced RESTRICTED and the verdict did not move.
//
// Why 10 and not 35, and why not decisive. These two reads are *supposed* to succeed on an
// honest handset — `/sys/module` is `-r-xr-xr-x` on every real device, and `/sys/class/dmi`
// is absent (ENOENT) rather than denied — so a denial is anomalous. But "anomalous" is not
// "convicted": a hardened custom ROM, an enterprise MDM profile, or a vendor SELinux policy
// can deny a plain app the same listing without the device being virtual at all. Charging the
// full 35 would turn a locked-down fleet phone into a confirmed emulator. Ten points is under
// a third of the real proof, so the ledger ranks it as a suspicion, and it is never decisive.
//
// Ten and not eight or twelve: eight and ten are indistinguishable in effect, while ten reads
// as a deliberate fraction of the 35 rather than a tuned constant; twelve is what
// FRESH_BOOT_ON_AGED_ROM already costs, and that is a *measured* fact, whereas this is the
// absence of a measurement — pricing an absence like a measurement would flatten the
// difference the whole score is built on.
//
// What ten points still does: R11 forbids band A as soon as any axis carries a deduction, so
// on an MDM phone this costs the top band. That is a real false-positive cost and it is
// deliberate — "nothing disagreed" cannot be claimed about a device that refused to be read —
// but it is the reason the points stay small: the band is already the whole consequence.
const firmwareReadDeniedPoints = 10

// firmwareReadDeniedDeductions is the third state of the firmware channels, and it is
// deliberately a *separate* function from firmwareVirtualDeductions rather than a third branch
// inside it. Two reasons, both mechanical:
//
//   - The caller attaches DECISIVE_VIRTUAL_BUILD to everything firmwareVirtualDeductions
//     returns. A 10-point non-decisive trace returned from the same slice would inherit a
//     decisive cap, which is exactly what this rule must never have.
//   - `virtualEvidenceConfirmed` asks firmwareVirtualDeductions "is this machine known to be
//     virtual?". A denial answers "we could not look", which is the opposite question. If it
//     shared the slice, a locked-down handset would suppress its own
//     FRESH_BOOT_ON_AGED_ROM deduction — one wrong answer silently fixing another.
//
// `alreadyPriced` carries R2: when a genuine channel has already convicted this device, the
// denial is the same machine refusing the same read, not a second finding.
func firmwareReadDeniedDeductions(parameters []Parameter, alreadyPriced bool) []scoreDeduction {
	if alreadyPriced {
		return nil
	}
	for _, channel := range []struct {
		key, code, label, detail string
	}{
		{
			key: "system.dmiIdentity", code: "FIRMWARE_READ_DENIED", label: "firmware_read_denied",
			detail: "固件通道被拒绝读取（真机 /sys/class/dmi 不存在，返回 ENOENT 而非 EACCES）",
		},
		// `system.virtualModules` 曾经也在这张表里，2026-12-07 **删除**，理由是一次实测：
		//
		// 原版 Pixel 6（oriole，AP2A.240905.003.F1，真 Google 签名）上：
		//   ls -ldZ /sys/module → drwxr-xr-x root root u:object_r:sysfs:s0   （DAC 人人可读）
		//   adb shell run-as com.sigmark.app ls /sys/module → Permission denied（SELinux 拒绝）
		//
		// 也就是说旧注释那句「真机 /sys/module 为 -r-xr-x，普通 App 可列」是**错的**：
		// Android 14 原厂系统上 untrusted_app 就列不了。于是 RESTRICTED 在诚实设备上
		// 必然出现，这条扣分对诚实设备是**-10 分的误报**——诚实基准第一次跑就抓到了它。
		//
		// 一条在诚实设备上必然失败、在伪装设备上未必通过的通道，不携带任何信息。
		// 保留它只会让每台原厂机掉一档。区分「DAC 拒绝」与「SELinux 拒绝」需要 statMode
		// 那条路（HAS_READ 但无列目录权），那是另一个通道的事，不该混在这里。
	} {
		if parameterStatus(parameters, channel.key) != "RESTRICTED" {
			continue
		}
		return []scoreDeduction{{
			Code:   channel.code,
			Label:  channel.label,
			Axis:   axisBehavior,
			Points: firmwareReadDeniedPoints,
			Keys:   []string{channel.key},
			Detail: channel.detail + "：" + channel.key + "=RESTRICTED",
		}}
	}
	return nil
}

// attestationConflictPoints prices a disagreement between two independently produced
// statements about the same fact: what the device's boot chain claims, and what the
// attestation material says about it.
//
// Why fifteen, and not the thirty charged for a hardware-profile conflict: this is one
// property pair, not a whole profile moving. Why not fewer: unlike DECLARATION_TIMELINE at
// five, the two witnesses here are supposed to be *independent* — ro.boot.flash.locked is a
// property a root can rewrite, while the attestation rootOfTrust comes out of a
// TEE-signed certificate. Disagreement between them means one side was edited, and which
// side is not something this rule has to know.
//
// Not decisive, and the reason is the same one that keeps FIRMWARE_READ_DENIED and
// FRESH_BOOT_ON_AGED_ROM non-decisive: an unlocked bootloader is not a fake device. A user
// who unlocks their own phone and flashes a custom ROM produces exactly this pair, and the
// band already carries the consequence (R11), so a D-grade verdict would be a claim the
// evidence does not support.
const attestationConflictPoints = 15

// attestationConflict compares the device's self-reported boot state against the boot state
// recorded in the attestation material, and reports a disagreement.
//
// ## Which pair, and why this pair
//
// `environment.verifiedBoot` is derived from ro.boot.verifiedbootstate — a property, so it is
// exactly what an attestation chain exists to distrust. The attestation material's
// verifiedBootState comes from the KeyDescription's rootOfTrust, signed by the TEE. Comparing
// them is the one cross-check available without transporting the chain: a property edit that
// turns an orange bootloader green is invisible to the property pair (verifiedBoot/flashLock
// are both writable) but shows up here.
//
// The comparison is deliberately *one-directional*. `Verified` on the certificate side
// against `green` on the property side is agreement and is silent. `Unverified`/`SelfSigned`/
// `Failed` on the certificate side against a property claiming `green` is the conflict worth
// reporting. The reverse — a locked property with an Unverified certificate — is also a
// conflict, because a locked bootloader cannot produce an unverified attestation. What this
// rule never does is treat agreement as proof that the certificate was authentic: this is a
// consistency check over two self-authored strings, and the tier is what says whether
// anything was actually verified.
//
// ## R2
//
// It does not overlap with any existing code. Nothing else in this package reads
// environment.verifiedBoot or the attestation boot state — verified by grep across score.go,
// virtual_evidence.go, hardware_facts.go and identity_consistency.go before this was written —
// so there is no second code that could charge the same root cause. It is also deliberately
// NOT folded into the tier logic: the tier answers "was this verified", this answers "do two
// statements agree", and a device can legitimately be both unverified and consistent.
//
// The three-state discipline matches declarationTimeline and declarationFreqTable:
//
//   - certificate boot state absent or not parsed: silence. Nothing to compare.
//   - property absent: silence. Nothing to compare against.
//   - both present and disagreeing: a deduction.
//
// `alreadyPriced` carries R2, and it is the same guard firmwareReadDeniedDeductions uses: when
// the machine has already been convicted of being virtual, its boot-state disagreement is a
// symptom of that same cause rather than an independent lie. An emulator that reports green
// while its software-rooted certificate says Unverified is contradicting itself *because* it is
// an emulator; charging both VIRTUAL_BUILD_MARKERS (35, behavior, decisive) and this would price
// one root cause twice, which R2 forbids. There is no information lost: a decisive cap has
// already taken the device to band D.
func attestationConflict(parameters []Parameter, evidence AttestationEvidence, alreadyPriced bool) *scoreDeduction {
	if alreadyPriced {
		return nil
	}
	certified := evidence.VerifiedBootState
	source := "认证材料记录"
	if certified == "" {
		// Nothing was verified. Fall back to the boot state the device's own probe read out
		// of its certificate, and say so in the detail: that value is device-authored, so
		// the deduction it produces is a self-contradiction finding, not a proof of
		// tampering. Without this fallback the rule could never fire, because no capture
		// transports a chain — and a rule that cannot fire is the defect this task exists
		// to remove.
		certified = evidence.ClaimedBootState
		source = "设备自述的认证记录"
	}
	if certified == "" {
		return nil
	}
	claimed := ""
	for _, p := range parameters {
		if p.Group+"."+p.Key != "environment.verifiedBoot" {
			continue
		}
		if p.Status != "AVAILABLE" || p.Value == nil {
			// Asked and refused is a gap, not a conflict, and it is reported by the
			// axis's own coverage accounting. Refusing to answer is not lying.
			return nil
		}
		claimed = strings.ToLower(strings.TrimSpace(*p.Value))
	}
	if claimed == "" {
		return nil
	}

	// green/orange/yellow are the ro.boot.verifiedbootstate vocabulary; the certificate side
	// uses Verified/SelfSigned/Unverified/Failed.
	claimsLocked, claimsOpen, _ := propertyBootVocabulary(claimed)

	certifiedLocked, certifiedOpen, certificateKnown := certificateBootVocabulary(certified)
	_ = certificateKnown

	switch {
	case claimsLocked && certifiedOpen:
		return &scoreDeduction{
			Code: "ATTESTATION_CONFLICT", Label: "attestation_conflict",
			Axis: axisDeclaration, Points: attestationConflictPoints,
			Keys: []string{"environment.verifiedBoot", "environment.keyProtection"},
			Detail: "设备自述 verifiedBoot=" + claimed + "（声称启动链已验证），但" + source +
				"的 verifiedBootState=" + certified +
				"，两者矛盾：属性可以改写，认证记录不会跟着改",
		}
	case claimsOpen && certifiedLocked:
		return &scoreDeduction{
			Code: "ATTESTATION_CONFLICT", Label: "attestation_conflict",
			Axis: axisDeclaration, Points: attestationConflictPoints,
			Keys: []string{"environment.verifiedBoot", "environment.keyProtection"},
			Detail: "设备自述 verifiedBoot=" + claimed + "（声称启动链未验证），但" + source +
				"的 verifiedBootState=" + certified +
				"，两者矛盾：锁定的启动链不可能产生未验证的认证记录",
		}
	}
	return nil
}

// summaryBootState pulls the boot state out of the device's own keyProtection summary.
//
// The App writes "verifiedBootState=Verified；" (SecurityObservations.probeKey), with the
// vocabulary parsed out of the certificate's rootOfTrust: Verified / SelfSigned / Unverified /
// Failed. Anything that is not one of those four is treated as unknown and returned empty —
// a summary that says "未解出" means the probe could not parse the field, and guessing at a
// boot state from a partial sentence is how a rule starts reporting things nobody measured.
func summaryBootState(summary string) string {
	const marker = "verifiedBootState="
	at := strings.Index(summary, marker)
	if at < 0 {
		return ""
	}
	rest := summary[at+len(marker):]
	// The App terminates each field with a full-width semicolon.
	if end := strings.IndexAny(rest, "；;\x00 "); end >= 0 {
		rest = rest[:end]
	}
	switch rest {
	case "Verified", "SelfSigned", "Unverified", "Failed":
		return rest
	}
	return ""
}

// parameterStatus returns the archived status of one key, or "" when the row is absent.
//
// Absent and UNAVAILABLE are both silent here and are treated as the same thing: a report from
// a field set that predates these two rows never asked the question, so it has nothing to
// answer for. Only RESTRICTED — the device was asked and refused — is a finding.
//
// A denial anywhere wins over any other row for the same key. A real capture carries exactly
// one row per key, so this only matters for fixtures that describe a key twice; when they do,
// the honest reading is the refusal, because that is the one fact that must never be dropped.
func parameterStatus(parameters []Parameter, key string) string {
	status := ""
	for _, p := range parameters {
		if p.Group+"."+p.Key != key {
			continue
		}
		if p.Status == "RESTRICTED" {
			return "RESTRICTED"
		}
		if status == "" {
			status = p.Status
		}
	}
	return status
}

// dmiIdentityIsGuest reports whether the DMI table looks like a virtual machine's.
// "none" means the kernel registered no DMI class, which is what every ARM handset does,
// so it is not evidence. Any non-empty value other than "none" is a table that exists —
// and no ARM phone has one, so the mere presence is the finding.
func dmiIdentityIsGuest(value string) bool {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" || strings.EqualFold(trimmed, "none") {
		return false
	}
	// A partial read (some node denied) still proves the class exists.
	return true
}

// virtualModulesAreLoaded reports whether the loaded module list names a virtualisation
// driver. "none" means the listing succeeded and found nothing, which is a handset.
func virtualModulesAreLoaded(value string) bool {
	trimmed := strings.TrimSpace(value)
	return trimmed != "" && !strings.EqualFold(trimmed, "none")
}

// availableParameter returns the value of one key when the archive recorded it as
// AVAILABLE. A RESTRICTED or UNAVAILABLE row is a gap, and a gap is never evidence.
func availableParameter(parameters []Parameter, key string) (string, bool) {
	for _, p := range parameters {
		if p.Group+"."+p.Key != key || p.Status != "AVAILABLE" || p.Value == nil {
			continue
		}
		return strings.TrimSpace(*p.Value), true
	}
	return "", false
}

var partitionYearPattern = regexp.MustCompile(`([0-9]{4})-[0-9]{2}-[0-9]{2}`)

// oldestPartitionYear reads the earliest build date in system.partitionBuildDates.
// The oldest partition is the honest answer to "how old is this ROM".
func oldestPartitionYear(value string) (int, bool) {
	oldest := 0
	for _, match := range partitionYearPattern.FindAllStringSubmatch(value, -1) {
		year, err := strconv.Atoi(match[1])
		if err != nil {
			continue
		}
		if oldest == 0 || year < oldest {
			oldest = year
		}
	}
	return oldest, oldest > 0
}

// usageAxis v1 scores only what the current field set already archives: boot count
// against partition build dates and the shipping SDK level. It deliberately adds no
// collection.
//
// virtualized suppresses FRESH_BOOT_ON_AGED_ROM and nothing else. The rule asks whether a
// device with almost no cold boots is claiming a generation older than itself, and on an
// emulator that shape is guaranteed rather than suspicious: an AVD carries
// ro.product.first_api_level from the system image it was built from, so an android-14
// image on an "SDK 28" device is the normal, documented layout — and a freshly created
// instance starts at bootCount 1–2. Measured on LDPlayer 9: initialSdk 28 against an
// android-14 image, bootCount 2, so U2 charged 12 points for being an emulator.
//
// That is the same fact the behaviour axis already charges 35 points for, decisively. One
// cause, one deduction (R2) is the rule this file applies everywhere else, and an emulator
// is not made more suspicious by also looking like a fresh install — it *is* one.
//
// The suppression is deliberately one-way: it is gated on virtual evidence having been
// confirmed by an independent channel, so a real 2017 phone reset once still gets its 12
// points and no attacker can reach the suppression by claiming to be an emulator (claiming
// it costs 35 decisive points and a D).
func usageAxis(parameters []Parameter, capturedAt int64, virtualized bool) (scoreAxis, []scoreUndetermined) {
	axis := newScoreAxis(axisUsage)
	undetermined := []scoreUndetermined{}
	rows := map[string]profileEvidence{}
	for _, parameter := range parameters {
		row := profileEvidence{Key: parameter.Group + "." + parameter.Key, Status: parameter.Status,
			Reason: parameter.Reason, Errno: parameter.Errno}
		if parameter.Status == "AVAILABLE" && parameter.Value != nil {
			row.Value = strings.TrimSpace(*parameter.Value)
		}
		rows[row.Key] = row
	}
	readable := func(key string) (profileEvidence, bool) {
		row, ok := rows[key]
		if !ok {
			return profileEvidence{Key: key, Status: "NOT_ARCHIVED"}, false
		}
		if row.Status != "AVAILABLE" || row.Value == "" || strings.EqualFold(row.Value, "unknown") {
			return row, false
		}
		return row, true
	}

	// Coverage is the decidable rate of the axis's *derived* label, not of its raw
	// fields. The label is FRESH_BOOT_ON_AGED_ROM, and it is decidable only when a boot
	// count AND at least one generation signal are usable — a boot count alone answers
	// nothing, so counting it as half the axis handed an unearned 100 to the weighted
	// average. Reading one of two fields is 0.5, which is exactly R7's floor, so the
	// half-read axis used to pass the gate and lift a C to a B.
	//
	// The "generation signal" is now satisfied by *either* an aged partition date (U1) or
	// an old shipping SDK (U2). That is a widening of the decidable set, not a widening of
	// the deduction: a device with a current image but a 2017 SDK is now decidable and
	// clean, where before it was undecidable. Undecidable and clean must not be confused,
	// and this is the direction that makes fewer devices fall out of the total.
	decided, total := 0, 1
	bootRow, bootOK := readable("system.bootCount")
	if !bootOK {
		undetermined = append(undetermined, scoreUndetermined{Axis: axis.Code,
			Keys: []string{bootRow.Key}, Reason: scoreReasonOr(bootRow.Status, "UNAVAILABLE")})
	}
	dateRow, dateOK := readable("system.partitionBuildDates")
	sdkRow, sdkOK := readable("system.initialSdk")
	sdkYear, sdkYearOK := 0, false
	if sdkOK {
		sdkYear, sdkYearOK = usageSdkYear(sdkRow.Value)
	}
	// Every signal that was readable but unusable gets named. A readable-but-unmapped SDK
	// is its own gap: treating it as "not present" would hide the fact that we looked and
	// could not interpret what we saw.
	dateYear, dateYearOK := 0, false
	if dateOK {
		dateYear, dateYearOK = oldestPartitionYear(dateRow.Value)
		if !dateYearOK {
			undetermined = append(undetermined, scoreUndetermined{Axis: axis.Code,
				Keys: []string{dateRow.Key}, Reason: "UNPARSEABLE_PARTITION_DATES"})
		}
	} else {
		undetermined = append(undetermined, scoreUndetermined{Axis: axis.Code,
			Keys: []string{dateRow.Key}, Reason: scoreReasonOr(dateRow.Status, "UNAVAILABLE")})
	}
	if !sdkOK {
		undetermined = append(undetermined, scoreUndetermined{Axis: axis.Code,
			Keys: []string{sdkRow.Key}, Reason: scoreReasonOr(sdkRow.Status, "UNAVAILABLE")})
	} else if !sdkYearOK {
		undetermined = append(undetermined, scoreUndetermined{Axis: axis.Code,
			Keys: []string{sdkRow.Key}, Reason: "UNMAPPED_SDK_LEVEL"})
	}

	// U1 and U2 are independent *checks*, not alternatives. An earlier version chained them
	// with `else if`, which silently disabled U2 whenever the partition dates were readable
	// — i.e. exactly on the devices U2 exists for. The image date says nothing about the
	// device's generation, so one being present must never suppress the other.
	if bootOK && (dateYearOK || sdkYearOK) {
		decided = 1
		bootCount, err := strconv.Atoi(bootRow.Value)
		cutoff := usageAgedRomCutoff(capturedAt)
		// A virtualized capture keeps its coverage (the signal was readable and did answer)
		// but is not priced: see the function comment. `decided` is deliberately left at 1,
		// because "we could tell" and "we charged for it" are different statements and only
		// the second one is being suppressed.
		if err == nil && bootCount <= usageFreshBootCeiling && !virtualized {
			agedImage := dateYearOK && dateYear <= cutoff
			agedDevice := sdkYearOK && sdkYear <= cutoff
			switch {
			case agedImage:
				// U1: the image itself is old. Preferred explanation when both fire, because
				// a partition date is direct evidence rather than a release-year inference.
				keys := []string{"system.bootCount", "system.partitionBuildDates"}
				if sdkOK {
					keys = append(keys, sdkRow.Key)
				}
				axis.Deductions = append(axis.Deductions, scoreDeduction{
					Code: "FRESH_BOOT_ON_AGED_ROM", Label: "fresh_boot_on_aged_rom",
					Axis: axis.Code, Points: usageFreshBootPoints, Keys: keys,
					Detail: fmt.Sprintf("分区最早建于 %d 年，距采样已满 %d 年，开机次数只有 %d 次",
						dateYear, usageAgedRomYears, bootCount)})
			case agedDevice:
				// U2: the *device* is old while the image is current or unknown. This is the
				// shape a ROM-flashing attacker produces, and the one U1 cannot see.
				axis.Deductions = append(axis.Deductions, scoreDeduction{
					Code: "FRESH_BOOT_ON_AGED_ROM", Label: "fresh_boot_on_aged_rom",
					Axis: axis.Code, Points: usageFreshBootPoints,
					Keys: []string{"system.bootCount", sdkRow.Key},
					Detail: fmt.Sprintf("出厂 SDK %s 对应 %d 年，距采样已满 %d 年，开机次数只有 %d 次",
						sdkRow.Value, sdkYear, usageAgedRomYears, bootCount)})
			}
		}
	}
	finalizeScoreAxis(&axis, decided, total)
	return axis, undetermined
}

// usageAgedRomCutoff turns the "three years before capture" window into the oldest
// partition year that still counts as aged. A report with no usable capture time falls
// back to the original fixed boundary, so archived fixtures keep their verdicts instead
// of flipping the moment the window became relative.
func usageAgedRomCutoff(capturedAt int64) int {
	if capturedAt <= 0 {
		return usageAgedRomFallbackYear
	}
	return time.UnixMilli(capturedAt).UTC().Year() - usageAgedRomYears
}

func scoreReasonOr(status, fallback string) string {
	if status == "" {
		return fallback
	}
	return status
}

// attestationGap 回答「认证通道这次到底核过没有」。
//
// 只在**认证材料侧有值、而属性侧（environment.verifiedBoot）读不到**时出声：
// 那是「一条证据在那儿，另一条没读到」，读者必须知道它没比成。
//
// 两种情况仍然保持沉默，因为它们是诚实的：
//   - 没有任何认证材料（绝大多数报告没带链）：这条通道压根没得比，
//     层级字段（evidenceTier=SELF_REPORTED）已经说清，再报一条缺口只是噪音；
//   - 两侧都有值：那由 attestationConflict 负责，比得上就扣分、比不上的情形它也自己覆盖。
func attestationGap(parameters []Parameter, evidence AttestationEvidence) *scoreUndetermined {
	// (c) 双方都有值、但证书那侧的取值落在词表之外：`attestationConflict` 认不出它，
	// 于是两个 case 都不命中、返回 nil —— 报告上既无扣分也无缺口，读者只能认为「比过了」。
	// 认不出的取值不是「一致」，得说出来。词表用 certificateBootVocabulary（唯一一份定义）。
	if _, _, known := certificateBootVocabulary(evidence.VerifiedBootState); evidence.VerifiedBootState != "" && !known {
		return &scoreUndetermined{Axis: axisDeclaration,
			Keys:   []string{"environment.keyProtection"},
			Reason: scoreReasonUnparseableValue}
	}
	if evidence.VerifiedBootState == "" && evidence.ClaimedBootState == "" {
		return nil
	}
	keys := []string{"environment.verifiedBoot"}
	for _, p := range parameters {
		if p.Group+"."+p.Key != "environment.verifiedBoot" {
			continue
		}
		if p.Status == "AVAILABLE" && p.Value != nil && strings.TrimSpace(*p.Value) != "" {
			return nil
		}
		reason := p.Status
		if reason == "" || reason == scoreReasonNotArchived {
			reason = scoreReasonNotArchived
		}
		return &scoreUndetermined{Axis: axisDeclaration, Keys: keys, Reason: reason}
	}
	// 行根本不在档：认证材料有值却没有对照物——同样是「没比成」，写清是哪一侧缺席。
	return &scoreUndetermined{Axis: axisDeclaration, Keys: keys, Reason: scoreReasonNotArchived}
}

// propertyBootVocabulary / certificateBootVocabulary 是两个词表的**唯一一份**定义。
//
// 2026-12-08 抽出来的理由：attestationConflict 里原本是四行内联字面量比较，而
// attestationGap 需要回答「证书那侧的取值认不认识」。若在缺口那边再抄一份词表，
// 就是第二份实现——本仓库 J 类缺陷的典型进路。现在两边共用同一份。
//
// 词表不同源：属性侧是 ro.boot.verifiedbootstate 的 green/orange/yellow/red；
// 证书侧是 Verified/Unverified/SelfSigned/Failed 的多种拼写。两套不能混用。
func propertyBootVocabulary(state string) (locked, open, known bool) {
	switch strings.ToLower(strings.TrimSpace(state)) {
	case "green":
		return true, false, true
	case "orange", "yellow":
		return false, true, true
	case "red":
		// red = 验证失败。既不是「已锁」也不是「未锁」，但它是**认识**的取值，
		// 所以 known=true、locked/open 都为 false，交给上层决定怎么用。
		return false, false, true
	}
	return false, false, false
}

func certificateBootVocabulary(state string) (locked, open, known bool) {
	switch strings.ToLower(strings.TrimSpace(state)) {
	case "verified":
		return true, false, true
	case "unverified", "self_signed", "selfsigned", "failed":
		return false, true, true
	}
	return false, false, false
}
