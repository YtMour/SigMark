// 声明轴的两条「要么扣分、要么缺口」判据：构建时间线、SoC 频率表。
//
// ## 为什么这两条自成一份文件
//
// 它们与三条标签出口的差别不在行数，而在**返回形状**：出口是一整套状态机（可能同时产出
// 扣分、上限、缺口，还参与覆盖率分母），这两条永远只产出一侧——有结论就扣分、说不清就
// 报缺口，绝不同时。把两种形状留在同一个函数里，读者每读一处 `if deduction, gap := ...`
// 都要重新确认「这条到底允许两个都报吗」。
//
// 这也正是 declaration_registry.go 里「DECLARATION_TIMELINE / SOC_FREQ_TABLE 是二选一」
// 那条注脚所说的语义：注册表只负责按顺序调用，二选一的性质由这两条自己保证，
// 所以它们的定义紧挨在一起，方便对照着看。
package main

import (
	"fmt"
	"strings"
	"time"
)

// declarationTimelinePoints is the smallest weight this ledger can express, and that is
// the whole argument for it.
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
//
// 2026-12-09 拆成四段：取行 / 判可用 / 折成日期 / 定原因码。原来这四件事挤在同一个函数里，
// 而它们的失败语义各不相同（「不在档」沉默、「读不懂」报缺口、「答了没答上」按秩择优），
// 挤在一起时最容易被误读成「一个 if 链」。现在每个「为什么这么判」单独贴着自己那一段。
func declarationTimeline(parameters []Parameter) (*scoreDeduction, *scoreUndetermined) {
	rows := timelineArchivedRows(parameters)
	buildRow, buildOK, buildAbsent := timelineUsableRow(rows, "system.buildTime")
	patchRow, patchOK, patchAbsent := timelineUsableRow(rows, "system.patch")
	if buildAbsent && patchAbsent {
		// Neither row exists: there is no timeline to check, and inventing a gap would claim
		// we tried. A real capture always carries both (Build.TIME and
		// Build.VERSION.SECURITY_PATCH are ordinary API reads).
		return nil, nil
	}
	gaps := []string{}
	failed := []profileEvidence{}
	sawUnparsable := false

	var buildDay time.Time
	if buildOK {
		parsed, ok := timelineBuildDay(buildRow)
		buildDay, buildOK = parsed, ok
		// 「值读到了但解析失败」与「值读不到」是两种失败：前者在 wire 上是 AVAILABLE，
		// 所以它必须单独记一笔，否则会在定原因码时被别的行的缺席盖掉。
		sawUnparsable = sawUnparsable || !ok
	}
	if !buildOK {
		gaps = append(gaps, buildRow.Key)
		failed = append(failed, buildRow)
	}

	var patchDay time.Time
	if patchOK {
		parsed, ok := timelinePatchDay(patchRow)
		patchDay, patchOK = parsed, ok
		sawUnparsable = sawUnparsable || !ok
	}
	if !patchOK {
		gaps = append(gaps, patchRow.Key)
		failed = append(failed, patchRow)
	}

	if !buildOK || !patchOK {
		return nil, &scoreUndetermined{Axis: axisDeclaration, Keys: gaps,
			Reason: timelineGapReason(failed, sawUnparsable)}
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

// timelineArchivedRows 把这条判据要的两行挑出来，只留键、状态、原因与（可读时的）值。
//
// 为什么单独一步：下面所有判断都建立在「行存在与否」和「行状态」之上，而它们唯一的来源
// 是这段筛选。把它留在主函数里，主函数就要先读 12 行筛选逻辑才能开始判断。
func timelineArchivedRows(parameters []Parameter) map[string]profileEvidence {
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
	return rows
}

// timelineUsableRow 回答三个不同的问题：行在不在档、值能不能拿来比、以及行本身长什么样。
//
// 三个返回值而不是一个枚举，是因为调用方要用到全部三种信息：不在档时主函数直接沉默，
// 不可用时行本身还要进 failed 列表去定原因码。
func timelineUsableRow(rows map[string]profileEvidence, key string) (profileEvidence, bool, bool) {
	row, exists := rows[key]
	if !exists {
		// Absent and unreadable are different facts and must not be conflated.
		//
		// Absent means the capture never carried the row at all — the ordinary case for a
		// report from a field set that predates it, and for a synthetic fixture. Calling
		// that "a gap" would put two keys into every such document and make the rule look
		// like it had looked and failed, when it never had anything to look at. When
		// *both* rows are absent the check is simply not applicable and stays silent.
		return profileEvidence{Key: key, Status: "NOT_ARCHIVED"}, false, true
	}
	if row.Status != "AVAILABLE" || row.Value == "" || strings.EqualFold(row.Value, "unknown") {
		return row, false, false
	}
	return row, true, false
}

// timelineBuildDay 把 buildTime 折成 UTC 的「那一天」。
//
// RFC3339 carries its own offset; `.UTC()` is what makes the comparison independent of the
// server's local zone. Dropping the offset and reading the wall-clock date would shift the
// build day for any ROM built near midnight.
func timelineBuildDay(row profileEvidence) (time.Time, bool) {
	parsed, err := time.Parse(time.RFC3339, row.Value)
	if err != nil {
		return time.Time{}, false
	}
	year, month, day := parsed.UTC().Date()
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC), true
}

// timelinePatchDay 只接受 `2006-01-02`：补丁级别本来就是一个日期，不是时刻。
func timelinePatchDay(row profileEvidence) (time.Time, bool) {
	parsed, err := time.Parse("2006-01-02", row.Value)
	if err != nil {
		return time.Time{}, false
	}
	return parsed.UTC(), true
}

// timelineGapReason 把「哪几行没答上来」压成一个原因码。
//
// Precedence is resolved once, over the rows that actually failed: a refusal outranks an
// uninterpretable value, which outranks an absent one. Ranking while walking the rows would
// let whichever failure happened to be visited last win, and an unparsable row carries status
// AVAILABLE on the wire, so it would rank below everything and be overwritten by a sibling's
// mere absence. 所以「按秩择优」与「读不懂优先于缺席」必须分成两步，写在一处。
func timelineGapReason(failed []profileEvidence, sawUnparsable bool) string {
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
	return reason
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
	status, value := socFreqRow(parameters)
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
	socID, _, known := declaredSoc(parameterValues(parameters))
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
	// R2：这一条与 FOREIGN_PROFILE 可能是**同一个**事实的两种读法（实测画像指向哪颗芯片，
	// 内核频率表指向哪颗芯片）。同一颗时那条 30 分已经把它算过，这里不再收 12 分。
	//
	// 为什么在这里重算一遍硬件标签：注册表 `Run` 只把 Parameters 交给判据（signature 见
	// declarationProbe），拿不到 args.Hardware。生产路径上两者来自同一份报告、同一套
	// 解析（suppressProjectedKernelChannels 幂等），所以重算结果与标签一致；不一致只可能
	// 出现在「标签不是由这份参数算出来的」测试里，那种输入本来就不代表一份报告。
	if merged, _ := declarationFreqAbsorbed(parameters, hardwareFactsLabel(signalFieldsOf(parameters).row)); merged != "" {
		return nil, nil
	}
	return &scoreDeduction{
		Code: "SOC_FREQ_TABLE_MISMATCH", Label: "soc_freq_table",
		Axis: axisDeclaration, Points: socFreqMismatchPoints,
		Keys:   []string{"cpu.cpufreqTable", "cpu.cpuParts"},
		Detail: detail + "；需人工确认是否为厂商改配的频率表",
	}, nil
}

// socFreqRow 挑出这条判据要读的那一行：状态与（可读时的）值。
//
// 与 declarationFreqTable 分开，是因为 declarationFreqAbsorbed 也要读同一行，而它必须
// 在**完全相同的取行规则**下判断「这条阶梯到底是不是同一颗芯片」——两处各抄一遍取行
// 逻辑，等于给「同一个问题」留两个实现。
//
// 同一份报告出现两行 `cpu.cpufreqTable` 只可能来自合成 fixture，这里保持原来的后行覆盖。
func socFreqRow(parameters []Parameter) (status, value string) {
	for _, p := range parameters {
		if p.Group+"."+p.Key != "cpu.cpufreqTable" {
			continue
		}
		status = p.Status
		value = ""
		if p.Status == "AVAILABLE" && p.Value != nil {
			value = strings.TrimSpace(*p.Value)
		}
	}
	return status, value
}

// parameterValues 是「读一个字段，只取 AVAILABLE 的值，否则空串」的视角。
//
// 与 hardware_facts.go 的 hardwareFactsReader 是同一条纪律（拒绝过的行不许当值用），
// 只是这里要按 key 直接读参数表，而不是走证据表。
func parameterValues(parameters []Parameter) func(string) string {
	return func(key string) string {
		for _, p := range parameters {
			if p.Group+"."+p.Key == key && p.Status == "AVAILABLE" && p.Value != nil {
				return *p.Value
			}
		}
		return ""
	}
}

// declarationFreqAbsorbed 回答「这条频率表矛盾是不是 FOREIGN_PROFILE 那一条的同一根因」，
// 并在是的时候交出要并进 30 分的句子与键。
//
// ## 三个条件缺一不可
//
//  1. 阶梯这一行 AVAILABLE 且**产出了矛盾判定**（不是缺口、不是一致）；
//  2. `socFreqLadderOwner` 能说出这条阶梯属于谁——"" 是「没有意见」，**不是**「同一颗」；
//  3. FOREIGN_PROFILE 恰好指认了一颗芯片，且就是第 2 步那颗。
//
// ## 为什么第 3 条要「恰好一颗」
//
// 两条 foreign 通道指向两颗不同的芯片时，这个标签本身就不止一个事实；把它与阶梯比成
// 「同一颗」等于替报告挑一颗，而挑错的方向是把一条独立的谎言藏起来。
//
// ## 为什么 owner 是第三颗芯片时两条都留
//
// 那是两个不同的谎言：实测画像说「我是 gs101」，内核阶梯说「我是 sdm845」，声明的又是
// 第三颗。把它们合成一条，报告里就只剩一个数字，读者再也看不出这里有两处矛盾。
func declarationFreqAbsorbed(parameters []Parameter, hardware profileLabel) (detail string, keys []string) {
	status, value := socFreqRow(parameters)
	if status != "AVAILABLE" || value == "" {
		return "", nil
	}
	socID, _, known := declaredSoc(parameterValues(parameters))
	if !known {
		// 与 declarationFreqTable 同一条短路：声明认不出时这条判据根本不产出矛盾，
		// 也就没有任何东西可以被「并进」30 分。
		return "", nil
	}
	compared, agree, comparisonDetail := socFreqComparison(socID, value)
	if !compared || agree {
		return "", nil
	}
	owner := socFreqLadderOwner(value)
	if owner == "" {
		return "", nil
	}
	chip := foreignProfileChip(hardware)
	if chip == "" || chip != owner {
		return "", nil
	}
	return comparisonDetail + "；内核频率表（cpu.cpufreqTable）指向的是同一颗芯片，" +
			"同一个根因只计一次",
		[]string{"cpu.cpufreqTable", "cpu.cpuParts"}
}
