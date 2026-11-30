package main

// ROM 复核接口（rom-review）：给**智能体**读的比对结果，不是给眼睛看的页面。
//
// 背景：自定义 ROM 团队每改一版都要看报告，但不可能每次都开网页做视觉判断。需要的是
// 一条命令拿到结构化差异，让智能体直接回答两个问题：
//   「这次改动是我想要的吗」「这台机器还是那台机器吗」。
//
// 三条设计原则，都是为了机器读得准而不是页面好看：
//
//  1. 结论先行、证据在后。verdict + verdictText 可被直接引用；checks 是它据以复核的
//     原始对比。两者不许互相矛盾。
//  2. 通道按「ROM 能不能改」分类，因为这是 ROM 团队唯一在意的问题：
//     · machine-constant（核集 / 算力 / CMA / GPU）：同一台设备刷 ROM 不该变。
//       变了只有三种解释：内核被改、不是同一台设备、值被伪造。
//     · rom-changeable（buildId / release / patch / selinux / overlay / verifiedBoot）：
//       本来就该变，它们变了不构成任何结论。
//     · emulator-signal（bootQemu / virtualModules）：出现即模拟器或注入。
//     把三类混成「变了 12 个通道」，对 ROM 团队没有指导意义。
//  3. 带上「上一版」。ROM 是迭代的：同一份资产上之前那份提交，是「我这次改了什么」最直接
//     的对照；库内真机对照回答的是「这台机器像不像真的」。两个问题都答。
//
// 边界（写进 caveats，不藏在文档里）：真机基线只取 origin='real'；基线不足 2 份时只给
// insufficient-baseline，不猜。通道清单只覆盖判定链真正读的 + ROM 最常动的，不是全字段大扫。

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
)

const romReviewSchema = "rom-review/1"

// romReviewMaxBody 是 POST 的请求体上限。字段集 29 的报告约 60–120 KB，
// 512 KB 留足余量，同时挡住误传的 APK 或镜像。
const romReviewMaxBody = 512 << 10

const (
	reviewKindConstant = "machine-constant"
	reviewKindROM      = "rom-changeable"
	reviewKindEmulator = "emulator-signal"
)

const (
	reviewSame                = "same-as-baseline"
	reviewDiffers             = "differs-from-baseline"
	reviewOtherDevice         = "matches-another-hardware"
	reviewContradictsDeclared = "contradicts-declared-hardware"
	reviewTargetSilent        = "target-silent"
	reviewBaselineSilent      = "baseline-silent"
)

const (
	reviewVerdictPlausible    = "plausible"
	reviewVerdictSuspicious   = "suspicious"
	reviewVerdictInsufficient = "insufficient-baseline"
)

const (
	reviewSeverityHigh = "high"
	reviewSeverityLow  = "low"
	reviewSeverityInfo = "info"
)

// romReviewChannels 是比对清单，顺序即输出顺序，方便智能体按固定位置读。
var romReviewChannels = []struct{ Key, Kind, Why string }{
	{"cpu.cpuParts", reviewKindConstant,
		"CPU part 集合是 SoC 的事实。同一台设备刷 ROM 不该变；变了先确认是不是同一台机器。"},
	{"cpu.cpuCapacity", reviewKindConstant,
		"每簇算力是调度固件/内核的产物，同机型真机之间一致，跨机型几乎必然不同。"},
	{"memory.cmaTotal", reviewKindConstant,
		"开机时内核预留的连续内存池，随 SoC 布局固定。改它意味着改了启动参数。"},
	{"runtime.glesRenderer", reviewKindConstant,
		"GPU 族由 SoC 决定，是「声明的芯片」与「实测硬件」之间最省事的一对证据。"},
	{"system.buildId", reviewKindROM,
		"构建号本来就该随 ROM 变——它变不是问题，与声明的机型对不上才是。"},
	{"system.release", reviewKindROM, "Android 版本号，ROM 升级的正常产物。"},
	{"system.patch", reviewKindROM, "安全补丁级别，ROM 的正常产物。"},
	{"system.selinux", reviewKindROM,
		"权限模式。permissive 不直接等于造假，但它会改变哪些通道能读到——读不到时看覆盖矩阵。"},
	{"system.selinuxPolicy", reviewKindROM, "SELinux 策略版本，随 ROM 变。"},
	{"environment.overlayDeviceCodename", reviewKindROM,
		"改机/伪装工具常改的通道。字段集更旧时不适用，会报 target-silent。"},
	{"environment.verifiedBoot", reviewKindROM, "验证启动状态，解锁 bootloader 后必然变化。"},
	{"system.bootQemu", reviewKindEmulator,
		"出现 qemu 痕迹即模拟器。真机上它应该是「没有这一条」，不是空值。"},
	{"system.virtualModules", reviewKindEmulator,
		"出现虚拟化模块痕迹，说明运行在容器/虚拟机或被注入。"},
}

type reviewValue struct {
	Value   string `json:"value"`
	Reports int    `json:"reports"`
}

type reviewCheck struct {
	Channel  string        `json:"channel"`
	Kind     string        `json:"kind"`
	Target   *string       `json:"target"`
	Baseline []reviewValue `json:"baseline"`
	Status   string        `json:"status"`
	Severity string        `json:"severity"`
	Why      string        `json:"why,omitempty"`
	Advice   string        `json:"advice,omitempty"`
}

type romReviewTarget struct {
	Source       string            `json:"source"`
	ReportID     string            `json:"reportId,omitempty"`
	AssetID      string            `json:"assetId,omitempty"`
	Model        string            `json:"model"`
	FieldSet     int               `json:"fieldSet"`
	CapturedAt   int64             `json:"capturedAtEpochMs,omitempty"`
	CapturedText string            `json:"capturedAt,omitempty"`
	DeclaredSoc  string            `json:"declaredSoc,omitempty"`
	CoreSet      string            `json:"coreSet,omitempty"`
	Band         string            `json:"band"`
	Value        *int              `json:"value"`
	FieldCount   int               `json:"fieldCount"`
	Available    int               `json:"availableCount"`
	Authenticity scoreAuthenticity `json:"authenticity"`
}

type romReviewBaseline struct {
	Segment string   `json:"segment"`
	Reports int      `json:"reports"`
	Models  []string `json:"models"`
	Note    string   `json:"note"`
}

type romReviewChange struct {
	Channel string `json:"channel"`
	From    string `json:"from"`
	To      string `json:"to"`
}

type romReviewPrevious struct {
	ReportID     string            `json:"reportId"`
	CapturedAt   string            `json:"capturedAt"`
	Changed      []romReviewChange `json:"changed"`
	SameCount    int               `json:"sameCount"`
	OnlyPrevious []string          `json:"onlyPrevious"`
	OnlyTarget   []string          `json:"onlyTarget"`
	Note         string            `json:"note"`
}

type romReviewSignals struct {
	DriftVerdict string   `json:"driftVerdict,omitempty"`
	DriftText    string   `json:"driftText,omitempty"`
	DeclaredSocs []string `json:"declaredSocs,omitempty"`
}

type romReview struct {
	Schema      string             `json:"schema"`
	GeneratedAt string             `json:"generatedAt"`
	Target      romReviewTarget    `json:"target"`
	Verdict     string             `json:"verdict"`
	VerdictText string             `json:"verdictText"`
	Baseline    romReviewBaseline  `json:"baseline"`
	Checks      []reviewCheck      `json:"checks"`
	Previous    *romReviewPrevious `json:"previousSubmission,omitempty"`
	Signals     romReviewSignals   `json:"signals"`
	NextSteps   []string           `json:"nextSteps"`
	Caveats     []string           `json:"caveats"`
	Summary     string             `json:"summary"`
}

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

func ptrText(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

// ---------------------------------------------------------------------------
// 比对
// ---------------------------------------------------------------------------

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

// buildROMReview 是纯函数：给定目标与真机基线库，产出可被智能体直接引用的结论。
func buildROMReview(target reviewFacts, library []reviewFacts, requested string) romReview {
	segment, baseline := clampBaseline(target, library, requested)

	out := romReview{
		Schema:      romReviewSchema,
		GeneratedAt: time.Now().UTC().Format(time.RFC3339),
		Target: romReviewTarget{
			Model: target.Model, FieldSet: target.FieldSet, CapturedAt: target.CapturedAt,
			CapturedText: romCapturedAt(target.CapturedAt), DeclaredSoc: target.DeclaredSoc,
			CoreSet: target.CoreSet, Band: target.Band, Value: target.Value,
			FieldCount: target.FieldCount, Available: target.Available,
			Authenticity: target.Authenticity,
		},
		Baseline: romReviewBaseline{
			Segment: segment, Reports: len(baseline),
			Models: baselineModels(baseline),
			Note:   baselineNote(segment, len(baseline), len(library)),
		},
		Checks:    make([]reviewCheck, 0, len(romReviewChannels)),
		NextSteps: make([]string, 0, 5),
		Caveats:   make([]string, 0, 4),
	}

	high := make([]string, 0, 4)
	changedROM := make([]string, 0, 4)
	for _, channel := range romReviewChannels {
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
		case len(check.Baseline) == 0:
			// 基线里没有这条通道，通常只能记「无法比对」。但模拟器痕迹例外：
			// 真机本来就没有这一条，所以基线永远为空——空基线不能把「有 qemu 痕迹」洗成
			// 「基线没数据」。这是把「缺数据」和「出现危险值」混为一谈的典型陷阱。
			if channel.Kind == reviewKindEmulator && emulatorSignalPresent(targetValue) {
				check.Status = reviewDiffers
				check.Severity = reviewSeverityHigh
				check.Advice = "出现了模拟器/虚拟化痕迹：这份报告的硬件结论不能当真机结论使用。"
				high = append(high, channel.Key)
				break
			}
			check.Status = reviewBaselineSilent
			check.Severity = reviewSeverityInfo
			check.Advice = "基线里没有任何真机提供这条通道，所以「与真机一致」在这里没有依据。"
		default:
			// 判据顺序是有讲究的，从强到弱：
			//   ① 登记表里声明的芯片长不出这个值 —— 自证矛盾，与基线无关；
			//   ② 这个值恰好是别机的真值 —— 从另一台机器搬来；
			//   ③ 与基线不同 —— 强度取决于基线段。
			//
			// ① 必须排在「与基线一致」之前。线上真实反例：一份报告声明 sm8550，
			// 实测核集却是 Tensor G1 的 0xd05+0xd0b+0xd44——这个值在基线里**确实存在**
			// （属于 gs101 真机），所以先比基线就会得出「与真机一致」，把矛盾洗掉。
			// 「与某台真机一致」从来不等于「与你声明的机器一致」。
			if channel.Kind == reviewKindConstant {
				if fits, known := declaredHardwareFits(target, channel.Key, *targetValue); known && !fits {
					check.Status = reviewContradictsDeclared
					check.Severity = reviewSeverityHigh
					check.Advice = fmt.Sprintf(
						"登记表里 %s 的硬件长不出这个值（%s）：声明的芯片与实测硬件讲不通。这一条不依赖基线，先按它排查。",
						orDash(target.DeclaredSoc), *targetValue)
					high = append(high, channel.Key)
					out.Checks = append(out.Checks, check)
					continue
				}
			}
			same := false
			for _, value := range check.Baseline {
				if value.Value == *targetValue {
					same = true
					break
				}
			}
			if same {
				check.Status = reviewSame
				check.Severity = reviewSeverityInfo
				break
			}
			check.Status = reviewDiffers
			switch channel.Kind {
			case reviewKindConstant:
				// ② 命中「别机的真值」。伪装最典型的形状：值从另一台机器搬来。
				if owner, ok := matchesOtherHardware(target, library, channel.Key, *targetValue); ok {
					check.Status = reviewOtherDevice
					check.Severity = reviewSeverityHigh
					check.Advice = fmt.Sprintf(
						"这个值与真机 %s 完全一致，却与本次声明的机型/SoC 不一致：说明它是从另一台机器搬来的固件常量。", owner)
					high = append(high, channel.Key)
					break
				}
				// 最后才是「与基线不同」。它的强度完全取决于基线段：全库对照里没有同 SoC/同机型
				// 的真机时，「对不上」只说明库里没有这台机器，不说明这台机器有问题。
				// 把它报成 high 会让接口在新型号上全红，而全红等于没有信号。
				if segment == "whole-library" {
					check.Severity = reviewSeverityInfo
					check.Advice = "基线里没有同 SoC 或同机型的真机，这条差异无法归因：可能只是这个型号还没进库。补采同型真机后再判。"
					break
				}
				check.Severity = reviewSeverityHigh
				check.Advice = "同一台设备刷 ROM 不该改变这条通道；它变了，要么内核被改、要么这不是同一台设备。"
				high = append(high, channel.Key)
			case reviewKindEmulator:
				if emulatorSignalPresent(targetValue) {
					check.Severity = reviewSeverityHigh
					check.Advice = "出现了模拟器/虚拟化痕迹：这份报告的硬件结论不能当真机结论使用。"
					high = append(high, channel.Key)
				} else {
					check.Severity = reviewSeverityLow
				}
			default:
				check.Severity = reviewSeverityLow
				changedROM = append(changedROM, channel.Key)
			}
		}
		out.Checks = append(out.Checks, check)
	}

	switch {
	case len(high) > 0:
		out.Verdict = reviewVerdictSuspicious
		out.VerdictText = fmt.Sprintf(
			"有 %d 条「ROM 不该改变」的通道与真机基线对不上：%s。这些是硬件事实，刷 ROM 改不掉；先确认是不是同一台设备，再确认内核有没有被改。",
			len(high), strings.Join(high, "、"))
	case len(baseline) < 2:
		out.Verdict = reviewVerdictInsufficient
		out.VerdictText = fmt.Sprintf(
			"真机基线只有 %d 份（段=%s），不足以支撑「与真机一致」的结论。补采同 SoC 或同机型的真机报告，或用 baseline=all 拿到方向性对照。",
			len(baseline), segment)
	default:
		out.Verdict = reviewVerdictPlausible
		out.VerdictText = fmt.Sprintf(
			"ROM 不该改变的通道（核集/算力/CMA/GPU）与 %d 份真机基线一致；发生变化的是 %s，都属于刷 ROM 会改的通道。所以这份报告在「这台机器是什么」这一维上说得通。",
			len(baseline), joinOr(changedROM, "无通道"))
	}
	out.VerdictText += authenticityTail(target.Authenticity)

	out.NextSteps = reviewNextSteps(out)
	out.Caveats = reviewCaveats(len(baseline), target)
	out.Summary = reviewSummary(out)
	return out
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

func baselineModels(rows []reviewFacts) []string {
	seen := make(map[string]bool, len(rows))
	out := make([]string, 0, len(rows))
	for _, row := range rows {
		label := strings.TrimSpace(row.Model)
		if label == "" {
			label = "未记机型"
		}
		if seen[label] {
			continue
		}
		seen[label] = true
		out = append(out, label)
	}
	sort.Strings(out)
	const maxModels = 6
	if len(out) > maxModels {
		out = append(out[:maxModels], "…")
	}
	return out
}

func baselineNote(segment string, reports, librarySize int) string {
	base := fmt.Sprintf("段=%s：对照 %d 份真机（全库真机 %d 份，只取 origin=real；伪装与未归簇样本不进基线）。", segment, reports, librarySize)
	switch segment {
	case "same-soc":
		return base + " 同 SoC 真机是「硬件相同」最贴近的对照，但它们可能来自不同机型，所以算力/CMA 未必一致。"
	case "same-model":
		return base + " 同机型真机是最严格的对照：同型号的固件常量本应一致，任何差异都值得看。"
	default:
		return base + " 全库对照只能说明「这个值在真机群里出现过」，不能说明它属于这台机器。"
	}
}

func joinOr(items []string, fallback string) string {
	if len(items) == 0 {
		return fallback
	}
	return strings.Join(items, "、")
}

func reviewNextSteps(review romReview) []string {
	steps := make([]string, 0, 5)
	steps = append(steps, "先读 verdict 与 verdictText；若为 suspicious，逐条看 checks 里 severity=high 的通道。")
	for _, check := range review.Checks {
		if check.Status == reviewOtherDevice {
			steps = append(steps, fmt.Sprintf(
				"%s 命中了别的机型真机值：确认这份报告的采集机器是不是声明的那台（这是伪装最典型的形状）。", check.Channel))
			break
		}
	}
	if review.Baseline.Reports < 2 {
		steps = append(steps, "基线不足：补采同 SoC 真机，或用 baseline=all 再问一次（但结论仍要按 segment 理解）。")
	}
	if review.Previous != nil {
		steps = append(steps, "对照 previousSubmission：确认这一版改动命中了你打算改的通道，而不是顺手改了别的。")
	} else {
		steps = append(steps, "这份没有 previousSubmission（该资产的第一份，或本次是未入库提交）：改动效果要改前/改后各一份才能归因。")
	}
	steps = append(steps, "覆盖面的问题（某条通道采不到要紧吗）去看 GET /api/admin/field-coverage 的 blockedButScored。")
	return steps
}

func reviewCaveats(reports int, target reviewFacts) []string {
	caveats := []string{
		"基线只含 origin=real 的报告：伪装（forge）与未归簇（unknown）样本被排除，所以这里答的是「像不像真机」，不是「是不是真机」。",
		"通道清单只覆盖判定链真正读的与 ROM 最常动的十几条，不是全字段比对；单值超过 160 字会被截断并标注。",
	}
	if reports < 2 {
		caveats = append(caveats, "基线少于 2 份：任何「一致/不一致」都不足以下结论，只能当线索。")
	}
	if target.FieldSet > 0 && target.FieldSet < latestFieldSet {
		caveats = append(caveats,
			fmt.Sprintf("目标字段集 %d 低于最新 %d：缺少的通道会显示 target-silent，那是版本差异不是异常。", target.FieldSet, latestFieldSet))
	}
	caveats = append(caveats,
		"分数（band/value）不落库、按当前版本重算；跨版本比较用 GET /api/admin/reports/{id}/compare 的 comparability 说明。")
	return caveats
}

func reviewSummary(review romReview) string {
	var b strings.Builder
	fmt.Fprintf(&b, "结论：%s（%s）\n", review.Verdict, review.VerdictText)
	fmt.Fprintf(&b, "目标：%s 字段集 %d，声明 %s，实测核集 %s，%s / %s\n",
		orDash(review.Target.Model), review.Target.FieldSet, orDash(review.Target.DeclaredSoc),
		orDash(review.Target.CoreSet), orDash(review.Target.Band), scoreText(review.Target.Value))
	fmt.Fprintf(&b, "基线：%s，%d 份真机\n", review.Baseline.Segment, review.Baseline.Reports)
	high := make([]string, 0, 4)
	for _, check := range review.Checks {
		if check.Severity == reviewSeverityHigh {
			high = append(high, check.Channel)
		}
	}
	if len(high) > 0 {
		fmt.Fprintf(&b, "高危通道：%s\n", strings.Join(high, "、"))
	} else {
		b.WriteString("高危通道：无\n")
	}
	if review.Previous != nil {
		fmt.Fprintf(&b, "与上一版相比：改了 %d 个通道（%s），相同 %d 个\n",
			len(review.Previous.Changed), joinOr(changeChannels(review.Previous.Changed), "无"), review.Previous.SameCount)
	}
	return b.String()
}

func changeChannels(changes []romReviewChange) []string {
	out := make([]string, 0, len(changes))
	for _, change := range changes {
		out = append(out, change.Channel)
	}
	return out
}

func orDash(value string) string {
	if strings.TrimSpace(value) == "" {
		return "—"
	}
	return value
}

func scoreText(value *int) string {
	if value == nil {
		return "—"
	}
	return fmt.Sprintf("%d", *value)
}

// ---------------------------------------------------------------------------
// 数据访问
// ---------------------------------------------------------------------------

// reviewDB 让处理器与测试跑同一段查询。
type reviewDB interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}

// reviewLibrarySQL 取真机基线。字段提取交给 Go：与判定链共用同一个提取器，
// 避免 SQL 里长出第二套读法。
const reviewLibrarySQL = `SELECT r.id, coalesce(r.asset_id::text,''), r.received_at, r.body
    FROM reports r
    JOIN device_cluster_reports cr ON cr.report_id = r.id AND cr.origin = 'real'
   WHERE r.trashed_at IS NULL
   ORDER BY r.received_at DESC
   LIMIT 400`

func loadReviewLibrary(ctx context.Context, db reviewDB) ([]reviewFacts, error) {
	rows, err := db.Query(ctx, reviewLibrarySQL)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]reviewFacts, 0, 32)
	seen := make(map[string]bool, 32)
	for rows.Next() {
		var id, assetID string
		var receivedAt time.Time
		var body Report
		if err := rows.Scan(&id, &assetID, &receivedAt, &body); err != nil {
			return nil, err
		}
		// 一份报告可能同时落在多个簇里（同一块主板、不同画像），按 id 去重：
		// 重复计数会让「3 份真机都这么说」变成「5 份」，权重被悄悄放大。
		if seen[id] {
			continue
		}
		seen[id] = true
		facts := reviewFactsOf(body)
		facts.ReportID, facts.AssetID = id, assetID
		out = append(out, facts)
	}
	return out, rows.Err()
}

// previousSubmission 找同一资产上更早的一份报告，用于「这一版改了什么」。
// 优先取采集时间早于目标的最近一份；没有更早的就退回时间最新的另一份。
func previousSubmission(ctx context.Context, db reviewDB, assetID, reportID string, capturedAt int64) (*reviewFacts, error) {
	if assetID == "" {
		return nil, nil
	}
	var id string
	var body Report
	err := db.QueryRow(ctx,
		`SELECT id, body FROM reports
		  WHERE asset_id=$1::uuid AND id<>$2::uuid AND trashed_at IS NULL
		  ORDER BY (coalesce((body->>'capturedAtEpochMs')::bigint,0) < $3) DESC,
		           coalesce((body->>'capturedAtEpochMs')::bigint,0) DESC
		  LIMIT 1`, assetID, reportID, capturedAt).Scan(&id, &body)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	facts := reviewFactsOf(body)
	facts.ReportID, facts.AssetID = id, assetID
	return &facts, nil
}

// reviewPreviousOf 把两份报告的比对清单变成「改了什么」。
func reviewPreviousOf(previous reviewFacts, target reviewFacts) *romReviewPrevious {
	out := &romReviewPrevious{
		ReportID:   previous.ReportID,
		CapturedAt: romCapturedAt(previous.CapturedAt),
		Changed:    make([]romReviewChange, 0, 4),
		Note:       "同一份资产上更早的一份提交。它答「这一版改了什么」，不答「这台机器诚不诚实」——后者看 baseline 部分。",
	}
	for _, channel := range romReviewChannels {
		from := ptrText(previous.Values[channel.Key])
		to := ptrText(target.Values[channel.Key])
		switch {
		case from == "" && to == "":
			continue
		case from == "":
			out.OnlyTarget = append(out.OnlyTarget, channel.Key)
		case to == "":
			out.OnlyPrevious = append(out.OnlyPrevious, channel.Key)
		case from == to:
			out.SameCount++
		default:
			out.Changed = append(out.Changed, romReviewChange{Channel: channel.Key, From: from, To: to})
		}
	}
	return out
}

// ---------------------------------------------------------------------------
// 处理器
// ---------------------------------------------------------------------------

// reportROMReview 是 GET /api/admin/reports/{id}/rom-review?baseline=auto|soc|model|all
func (s server) reportROMReview(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if !requestPattern.MatchString(id) {
		fail(w, 400, "invalid_report_id")
		return
	}
	requested, ok := reviewBaselineSegment(r.URL.Query().Get("baseline"))
	if !ok {
		fail(w, 400, "invalid_baseline")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	var assetID *string
	var body Report
	err := s.db.QueryRow(ctx, `SELECT asset_id::text, body FROM reports WHERE id=$1 AND trashed_at IS NULL`, id).
		Scan(&assetID, &body)
	if errors.Is(err, pgx.ErrNoRows) {
		fail(w, 404, "report_not_found")
		return
	}
	if err != nil {
		fail(w, 503, "storage_unavailable")
		return
	}
	library, err := loadReviewLibrary(ctx, s.db)
	if err != nil {
		fail(w, 503, "storage_unavailable")
		return
	}
	target := reviewFactsOf(body)
	target.ReportID = id
	if assetID != nil {
		target.AssetID = *assetID
	}
	review := buildROMReview(target, library, requested)
	review.Target.Source = "library"
	review.Target.ReportID = id
	review.Target.AssetID = target.AssetID

	// 资产上下文与漂移接口保持同一份话：同一个问题不该有两个答案。
	if target.AssetID != "" {
		if drift, driftErr := loadAssetDrift(ctx, s.db, target.AssetID); driftErr == nil {
			review.Signals.DriftVerdict = drift.Verdict
			review.Signals.DriftText = drift.VerdictText
			review.Signals.DeclaredSocs = drift.DeclaredSocs
		}
		if previous, prevErr := previousSubmission(ctx, s.db, target.AssetID, id, target.CapturedAt); prevErr == nil && previous != nil {
			review.Previous = reviewPreviousOf(*previous, target)
		}
	}
	review.NextSteps = reviewNextSteps(review)
	review.Summary = reviewSummary(review)
	send(w, 200, review)
}

// postROMReview 是 POST /api/admin/rom-review?baseline=...
//
// 支持「还没入库的提交」直接比对：ROM 团队拿到报告文件就能问，不必先上传。
// 请求体既可以是裸报告 JSON，也可以是 {"report": {...}}（与 romcheck 输入一致）。
func (s server) postROMReview(w http.ResponseWriter, r *http.Request) {
	requested, ok := reviewBaselineSegment(r.URL.Query().Get("baseline"))
	if !ok {
		fail(w, 400, "invalid_baseline")
		return
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, romReviewMaxBody))
	if err != nil {
		fail(w, 413, "body_too_large")
		return
	}
	report, shape, err := decodeROMCheckInput(raw)
	if err != nil || len(report.Parameters) == 0 {
		fail(w, 400, "invalid_report")
		return
	}
	if strings.TrimSpace(report.Model) == "" {
		if value, ok := availableParameter(report.Parameters, "system.model"); ok {
			report.Model = strings.TrimSpace(value)
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	library, err := loadReviewLibrary(ctx, s.db)
	if err != nil {
		fail(w, 503, "storage_unavailable")
		return
	}
	target := reviewFactsOf(report)
	review := buildROMReview(target, library, requested)
	review.Target.Source = "posted"
	review.Caveats = append(review.Caveats,
		"这份报告是本次请求提交的（未入库），所以没有 previousSubmission、也没有资产时间线；要看迭代差异请先入库再按报告 id 复核。")
	review.NextSteps = reviewNextSteps(review)
	review.Summary = reviewSummary(review)
	send(w, 200, map[string]any{
		"schema":     romReviewSchema,
		"inputShape": shape,
		"review":     review,
	})
}

func reviewBaselineSegment(raw string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "auto":
		return "auto", true
	case "soc":
		return "soc", true
	case "model":
		return "model", true
	case "all":
		return "all", true
	default:
		return "", false
	}
}
