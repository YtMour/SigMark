package main

// rom-review 的比对与定权。
//
// 这个文件回答两件事，也只有这两件：
//
//  1. 这份报告在比对清单上「是什么值」（reviewFactsOf）——它是比对的输入，
//     所以和比对放一起：清单换了，这里读的字段就跟着换，两处不许各自维护一份；
//  2. 这些值「怎么比、强弱怎么定」（reviewChannelCheck 及其分派、weighReviewVerdict）。
//
// ## 为什么判据要单独成函数
//
// 这里的三个顺序是不变量，任何一种挪动都会把伪装洗成正常：
//
//	① 声明矛盾（登记表里声明的芯片长不出这个值）
//	② 命中别机真值（这个值恰好是另一台机器的固件常量）
//	③ 与基线不同（强度完全取决于基线段）
//
// 它们拆之前埋在 buildROMReview 的四层 switch 里，读代码的人只能靠缩进判断谁先谁后。
// 现在每个判据一个函数、函数名即判据，顺序写在 reviewChannelCheck 的注释与代码行里。

import (
	"fmt"
	"sort"
	"strings"
)

// reviewFacts 是一份报告在比对里用得到的一切。
type reviewFacts struct {
	ReportID     string
	AssetID      string
	Model        string
	FieldSet     int
	CapturedAt   int64
	DeclaredSoc  string
	CoreSet      string
	Fingerprint  string
	Band         string
	Value        *int
	FieldCount   int
	Available    int
	Authenticity scoreAuthenticity
	Values       map[string]*string // 只放比对清单里的通道
}

func reviewFactsOf(report Report) reviewFacts {
	labels := profileSignals(report.Parameters)
	score := buildDeviceScoreForFieldSet(report.Parameters, labels, report.CapturedAt, report.FieldSetVersion)
	facts := reviewFacts{
		Model:        strings.TrimSpace(report.Model),
		FieldSet:     report.FieldSetVersion,
		CapturedAt:   report.CapturedAt,
		DeclaredSoc:  driftDeclaredSoc(report.Parameters),
		Band:         score.Band,
		Value:        score.Value,
		FieldCount:   len(report.Parameters),
		Authenticity: score.Authenticity,
		Values:       make(map[string]*string, len(romReviewChannels)),
	}
	parts := romParamValue(report.Parameters, "cpu.cpuParts")
	facts.CoreSet = strings.Join(sortedDriftTokens(parts), " · ")
	facts.Fingerprint = driftFingerprint(parts)
	for _, channel := range romReviewChannels {
		if value, ok := availableParameter(report.Parameters, channel.Key); ok {
			trimmed := truncateRunes(value, 160)
			facts.Values[channel.Key] = &trimmed
			facts.Available++
		} else {
			facts.Values[channel.Key] = nil
		}
	}
	return facts
}

// truncateRunes 按符文截断：按字节切会让中文变成半个字，而报告里到处是中文值。
func truncateRunes(value string, max int) string {
	runes := []rune(value)
	if len(runes) <= max {
		return value
	}
	return string(runes[:max]) + "…（已截断）"
}

// clampBaseline 按 segment 过滤出与目标属于同一类机器的基线。
//
// 三段，优先级固定：same-model（同机型最严格）→ same-soc（同 SoC）→ whole-library。
// auto 的选择必须写进输出的 baseline.segment：读者要知道「这个结论站在哪批对照上」，
// 否则一串真实值看起来像适用于所有机型。
func clampBaseline(target reviewFacts, library []reviewFacts, requested string) (string, []reviewFacts) {
	filter := func(keep func(reviewFacts) bool) []reviewFacts {
		out := make([]reviewFacts, 0, len(library))
		for _, row := range library {
			if keep(row) {
				out = append(out, row)
			}
		}
		return out
	}
	sameSoc := filter(func(row reviewFacts) bool {
		return target.DeclaredSoc != "" && strings.EqualFold(row.DeclaredSoc, target.DeclaredSoc)
	})
	sameModel := filter(func(row reviewFacts) bool {
		return target.Model != "" && strings.EqualFold(row.Model, target.Model)
	})
	switch requested {
	case "soc":
		return "same-soc", sameSoc
	case "model":
		return "same-model", sameModel
	case "all":
		return "whole-library", library
	}
	switch {
	case len(sameModel) >= 2:
		return "same-model", sameModel
	case len(sameSoc) >= 2:
		return "same-soc", sameSoc
	case len(sameModel) == 1:
		return "same-model", sameModel
	case len(sameSoc) == 1:
		return "same-soc", sameSoc
	default:
		return "whole-library", library
	}
}

func valueCounts(rows []reviewFacts, key string) []reviewValue {
	counts := make(map[string]int, 4)
	for _, row := range rows {
		if value, ok := row.Values[key]; ok && value != nil && strings.TrimSpace(*value) != "" {
			counts[*value]++
		}
	}
	out := make([]reviewValue, 0, len(counts))
	for value, count := range counts {
		out = append(out, reviewValue{Value: value, Reports: count})
	}
	// 出现次数多的排前面；同分按值排序，保证输出稳定（智能体会逐行比对两次结果）。
	sort.Slice(out, func(i, j int) bool {
		if out[i].Reports != out[j].Reports {
			return out[i].Reports > out[j].Reports
		}
		return out[i].Value < out[j].Value
	})
	const maxValues = 4
	if len(out) > maxValues {
		out = out[:maxValues]
	}
	return out
}

// reviewChannelCheck 判一条通道。
//
// 返回三件：这条 check；它是否计入 high（verdict 的唯一依据）；它是否属于
// 「ROM 本来就会改的通道且确实变了」。
//
// 三档输入按「有多确定」排序，顺序不能换：
//
//	目标没这条 → 无法比对（对模拟器通道来说这就是正常形状）
//	基线没这条 → 无法比对（但模拟器痕迹例外，见 reviewCheckWithoutBaseline）
//	两边都有   → 按 ①→②→③ 的判据强弱比
func reviewChannelCheck(channel reviewChannel, target reviewFacts, baseline, library []reviewFacts, segment string) (reviewCheck, bool, bool) {
	targetValue := target.Values[channel.Key]
	check := reviewCheck{
		Channel:  channel.Key,
		Kind:     channel.Kind,
		Target:   targetValue,
		Baseline: valueCounts(baseline, channel.Key),
		Why:      channel.Why,
	}
	switch {
	case targetValue == nil:
		check.Status = reviewTargetSilent
		check.Severity = reviewSeverityInfo
		if channel.Kind == reviewKindEmulator {
			// 「没有这一条」正是真机的正常形状，不能报成缺口。
			check.Advice = "这份报告没有这条通道：对模拟器痕迹来说这正是正常形状（真机通常没有这一条）。"
		} else {
			check.Advice = "目标报告里没有这条通道（字段集更旧或读取被拒），这一维无法比对。"
		}
		return check, false, false
	case len(check.Baseline) == 0:
		return reviewCheckWithoutBaseline(check, channel, targetValue)
	default:
		return reviewCheckAgainstBaseline(check, channel, target, library, segment, targetValue)
	}
}

// reviewCheckWithoutBaseline 处理「目标有值、基线里没有任何真机提供这条通道」。
//
// 通常只能记「无法比对」。但模拟器痕迹例外：真机本来就没有这一条，所以基线永远为空——
// 空基线不能把「有 qemu 痕迹」洗成「基线没数据」。这是把「缺数据」和「出现危险值」
// 混为一谈的典型陷阱，也是这个分支唯一允许出 high 的地方。
func reviewCheckWithoutBaseline(check reviewCheck, channel reviewChannel, targetValue *string) (reviewCheck, bool, bool) {
	if channel.Kind == reviewKindEmulator && emulatorSignalPresent(targetValue) {
		check.Status = reviewDiffers
		check.Severity = reviewSeverityHigh
		check.Advice = "出现了模拟器/虚拟化痕迹：这份报告的硬件结论不能当真机结论使用。"
		return check, true, false
	}
	check.Status = reviewBaselineSilent
	check.Severity = reviewSeverityInfo
	check.Advice = "基线里没有任何真机提供这条通道，所以「与真机一致」在这里没有依据。"
	return check, false, false
}

// reviewCheckAgainstBaseline 是 ①→②→③ 三步判据本身。
//
// ① 必须排在「与基线一致」之前。线上真实反例：一份报告声明 sm8550，实测核集却是
// Tensor G1 的 0xd05+0xd0b+0xd44——这个值在基线里**确实存在**（属于 gs101 真机），
// 所以先比基线就会得出「与真机一致」，把矛盾洗掉。
// 「与某台真机一致」从来不等于「与你声明的机器一致」。
func reviewCheckAgainstBaseline(check reviewCheck, channel reviewChannel, target reviewFacts, library []reviewFacts, segment string, targetValue *string) (reviewCheck, bool, bool) {
	// ① 登记表里声明的芯片长不出这个值：自证矛盾，与基线无关。
	if channel.Kind == reviewKindConstant {
		if fits, known := declaredHardwareFits(target, channel.Key, *targetValue); known && !fits {
			check.Status = reviewContradictsDeclared
			check.Severity = reviewSeverityHigh
			check.Advice = fmt.Sprintf(
				"登记表里 %s 的硬件长不出这个值（%s）：声明的芯片与实测硬件讲不通。这一条不依赖基线，先按它排查。",
				orDash(target.DeclaredSoc), *targetValue)
			return check, true, false
		}
	}
	if baselineHoldsValue(check.Baseline, *targetValue) {
		check.Status = reviewSame
		check.Severity = reviewSeverityInfo
		return check, false, false
	}
	check.Status = reviewDiffers
	switch channel.Kind {
	case reviewKindConstant:
		return reviewConstantDiffers(check, target, library, segment, targetValue)
	case reviewKindEmulator:
		if emulatorSignalPresent(targetValue) {
			check.Severity = reviewSeverityHigh
			check.Advice = "出现了模拟器/虚拟化痕迹：这份报告的硬件结论不能当真机结论使用。"
			return check, true, false
		}
		check.Severity = reviewSeverityLow
		return check, false, false
	default:
		check.Severity = reviewSeverityLow
		return check, false, true
	}
}

// baselineHoldsValue 答「基线里有没有人报过这个值」。
func baselineHoldsValue(baseline []reviewValue, value string) bool {
	for _, candidate := range baseline {
		if candidate.Value == value {
			return true
		}
	}
	return false
}

// reviewConstantDiffers 判「硬件常量与基线不同」的强度。两档，顺序同样不能换：
// 先看它是不是别机的真值（②），再看它是不是只是「库里没这台机器」（③）。
func reviewConstantDiffers(check reviewCheck, target reviewFacts, library []reviewFacts, segment string, targetValue *string) (reviewCheck, bool, bool) {
	// ② 命中「别机的真值」。伪装最典型的形状：值从另一台机器搬来。
	if owner, ok := matchesOtherHardware(target, library, check.Channel, *targetValue); ok {
		check.Status = reviewOtherDevice
		check.Severity = reviewSeverityHigh
		check.Advice = fmt.Sprintf(
			"这个值与真机 %s 完全一致，却与本次声明的机型/SoC 不一致：说明它是从另一台机器搬来的固件常量。", owner)
		return check, true, false
	}
	// ③ 最后才是「与基线不同」。它的强度完全取决于基线段：全库对照里没有同 SoC/同机型
	// 的真机时，「对不上」只说明库里没有这台机器，不说明这台机器有问题。
	// 把它报成 high 会让接口在新型号上全红，而全红等于没有信号。
	if segment == "whole-library" {
		check.Severity = reviewSeverityInfo
		check.Advice = "基线里没有同 SoC 或同机型的真机，这条差异无法归因：可能只是这个型号还没进库。补采同型真机后再判。"
		return check, false, false
	}
	check.Severity = reviewSeverityHigh
	check.Advice = "同一台设备刷 ROM 不该改变这条通道；它变了，要么内核被改、要么这不是同一台设备。"
	return check, true, false
}

// matchesOtherHardware 检查目标值是否「恰好是别的机型真实值」。
//
// 这是伪装最典型的形状：声明一台机器，填的是另一台机器的固件常量（线上真实案例：
// 声明 sm8550，容量与 CMA 全是 gs101 的值）。它比「与基线不同」更强——
// 不同可能只是这个机型还没登记，命中别人的值则说明这个值从别处搬来。
//
// 但必须先过一道闸：**共用 ARM core part 不是证据**。0x802/0x803 是 A75/A55 的 part id，
// 一堆芯片都用它们；sdm845 与 sdm710 的实测核集完全相同，这是正常的硬件重叠。
// 所以只有当目标自己声明的芯片「长不出这个值」时，才允许说它是抄来的。
// 这条闸是上一版 core-families 假警报的教训，不能再犯第二次。
func matchesOtherHardware(target reviewFacts, whole []reviewFacts, key, value string) (string, bool) {
	if fitsDeclaredHardware(target, key, value) {
		return "", false
	}
	for _, row := range whole {
		candidate, ok := row.Values[key]
		if !ok || candidate == nil || *candidate != value {
			continue
		}
		sameSoc := target.DeclaredSoc != "" && strings.EqualFold(row.DeclaredSoc, target.DeclaredSoc)
		sameModel := target.Model != "" && strings.EqualFold(row.Model, target.Model)
		if sameSoc || sameModel {
			continue
		}
		label := strings.TrimSpace(row.Model)
		if row.DeclaredSoc != "" {
			label = strings.TrimSpace(label + " / " + row.DeclaredSoc)
		}
		if label == "" {
			label = "另一台真机"
		}
		return label, true
	}
	return "", false
}

// declaredHardwareFits 回答「目标声明的芯片本身能不能产出这个值」，并区分
// 「登记表说不能」与「登记表里没有这颗芯片 / 没有这项资料」。
//
// 这个区分是整个接口可信度的地基：
//   - known=false 时绝不能指认矛盾。未登记不是证据——上次 core-families 的假警报
//     就是把「没登记」当成了「讲不通」。
//   - known=true 且 fits=false 时，才允许说「声明的芯片长不出这个值」。这条判据只依赖
//     仓库里的 SoC 登记表，不依赖基线里有没有同型真机，所以新机型也能立刻判。
func declaredHardwareFits(target reviewFacts, key, value string) (fits, known bool) {
	if target.DeclaredSoc == "" {
		return false, false
	}
	// 与判定链共用同一套解析（直名 + socAliases 别名），否则这里会与
	// 「声明的芯片是什么」给出第二个答案。
	id := strings.ToLower(strings.TrimSpace(target.DeclaredSoc))
	profile, ok := socProfiles[id]
	if !ok {
		aliased, aliasedOK := socAliases[id]
		if !aliasedOK {
			return false, false
		}
		profile, ok = socProfiles[aliased]
		if !ok {
			return false, false
		}
	}
	switch key {
	case "cpu.cpuParts":
		parts := driftCoreTokens(value)
		if len(profile.cores) == 0 || len(parts) == 0 {
			return false, false
		}
		for part := range parts {
			if !profile.cores[part] {
				return false, true
			}
		}
		return true, true
	case "runtime.glesRenderer":
		if len(profile.gpus) == 0 {
			return false, false
		}
		lowered := strings.ToLower(value)
		for _, gpu := range profile.gpus {
			if gpu != "" && strings.Contains(lowered, strings.ToLower(gpu)) {
				return true, true
			}
		}
		return false, true
	case "cpu.cpuCapacity":
		if strings.TrimSpace(profile.capacities) == "" {
			return false, false
		}
		return strings.TrimSpace(profile.capacities) == strings.TrimSpace(value), true
	case "memory.cmaTotal":
		if profile.cmaMiB <= 0 {
			return false, false
		}
		return strings.TrimSpace(value) == fmt.Sprintf("%d MiB", profile.cmaMiB), true
	}
	return false, false
}

// fitsDeclaredHardware 是 declaredHardwareFits 的「能挡掉告警吗」版本。
func fitsDeclaredHardware(target reviewFacts, key, value string) bool {
	fits, known := declaredHardwareFits(target, key, value)
	return known && fits
}

func emulatorSignalPresent(value *string) bool {
	if value == nil {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(*value)) {
	case "", "0", "false", "no", "none", "[]", "null":
		return false
	}
	return true
}

// weighReviewVerdict 是第 3 段：把逐通道结果定成一句结论。
//
// 三条判据的优先级就是「结论的优先级」，不能换序：
//
//  1. 只要有 high 通道 → suspicious。high 只由 reviewChannelCheck 的强判据产生
//     （自证矛盾 / 命中别机 / 常量变了 / 模拟器痕迹），所以「high 非空」等价于
//     「至少有一条 ROM 不该改变的事实对不上」；
//  2. 没有 high 但基线不足 2 份 → insufficient-baseline。没数据不许读成没问题；
//  3. 其余 → plausible，且必须点名「变了的是哪些 ROM 通道」，否则读者分不清
//     「真的没变」与「变了但属于 ROM 会改的范围」。
func weighReviewVerdict(high, changedROM []string, baselineReports int, segment string, authenticity scoreAuthenticity) (string, string) {
	var verdict, text string
	switch {
	case len(high) > 0:
		verdict = reviewVerdictSuspicious
		text = fmt.Sprintf(
			"有 %d 条「ROM 不该改变」的通道与真机基线对不上：%s。这些是硬件事实，刷 ROM 改不掉；先确认是不是同一台设备，再确认内核有没有被改。",
			len(high), strings.Join(high, "、"))
	case baselineReports < 2:
		verdict = reviewVerdictInsufficient
		text = fmt.Sprintf(
			"真机基线只有 %d 份（段=%s），不足以支撑「与真机一致」的结论。补采同 SoC 或同机型的真机报告，或用 baseline=all 拿到方向性对照。",
			baselineReports, segment)
	default:
		verdict = reviewVerdictPlausible
		text = fmt.Sprintf(
			"ROM 不该改变的通道（核集/算力/CMA/GPU）与 %d 份真机基线一致；发生变化的是 %s，都属于刷 ROM 会改的通道。所以这份报告在「这台机器是什么」这一维上说得通。",
			baselineReports, joinOr(changedROM, "无通道"))
	}
	return verdict, text + authenticityTail(authenticity)
}

func authenticityTail(authenticity scoreAuthenticity) string {
	switch authenticity.State {
	case "contradictory":
		return " 但 authenticity 轴是 contradictory：同一份报告内部就有声明与实测对不上的地方，先看 checks 里 matches-another-hardware 的那几条。"
	case "unknown":
		return " 注意 authenticity 轴是 unknown（部分判据缺数据），所以「没有矛盾」在这里只代表没检出来。"
	default:
		return ""
	}
}
