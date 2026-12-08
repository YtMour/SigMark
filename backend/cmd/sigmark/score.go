package main

import (
	"math"
	"sort"
	"strings"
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
