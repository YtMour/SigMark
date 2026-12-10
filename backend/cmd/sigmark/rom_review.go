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
//
// ## 为什么拆成三个文件
//
// 拆之前这里是九百多行、26 个函数，最长函数 buildROMReview 156 行：把「取哪批基线」
// 「逐通道怎么比」「强弱怎么定」「结论文本怎么写」四件事塞在一个 switch 套 switch 里。
// 那种结构真正的代价不是行数，而是**判据顺序**（声明矛盾 → 正面定名 → 基线一致 →
// 命中别机 → 与基线不同）被埋在四层嵌套深处，谁都能顺手调换，而调换就等于放过伪装。按阶段拆开后，每一段的
// 判据顺序单独可读、单独可审：
//
//   · rom_review.go          —— 契约（schema / 通道清单 / JSON 形状）+ 组装（四段骨架）
//   · rom_review_matching.go —— 事实提取 + 逐通道比对 + 定权（含 verdict 文本与判据）
//   · rom_review_http.go     —— HTTP 处理器 + 数据访问 + 派生文本（nextSteps / caveats / summary）
//
// 拆分只搬位置，不搬语义：比对顺序、severity 取值、每一条 advice 的字面值都逐字保留。
// 证明用的不是「读起来一样」，而是拆分前后同一份行为快照 dump 逐字节相等。

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

const romReviewSchema = "rom-review/1"

const (
	reviewKindConstant = "machine-constant"
	reviewKindROM      = "rom-changeable"
	reviewKindEmulator = "emulator-signal"
	// reviewKindKernel 是「这条读数是不是内核给的」这一维：它既不是设备常量，
	// 也不是 ROM 会改的东西——它比的是文件身份，与 SoC 画像无关。
	reviewKindKernel = "kernel-evidence"
)

const (
	reviewSame                = "same-as-baseline"
	reviewDiffers             = "differs-from-baseline"
	reviewOtherDevice         = "matches-another-hardware"
	reviewContradictsDeclared = "contradicts-declared-hardware"
	reviewTargetSilent        = "target-silent"
	reviewBaselineSilent      = "baseline-silent"
	// reviewKernelProjected：内核伪文件的身份与它声称的不一致。它既不「相同」也不
	// 「不同」——它回答的是另一件事：这些值根本不是内核给的。与打分链的 basis 名
	// kernel_projection 同名，是刻意的：两处说的是同一个事实。
	reviewKernelProjected = "kernel-projection"
	// reviewUnparseable：带了这一项但读不懂。它不是「没带」（target-silent），
	// 也不是「通过」——沉默在这里只能是缺口。
	reviewUnparseable = "unparseable"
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

// reviewChannel 是比对清单的一行：键、类别（ROM 能不能改）、以及「为什么它重要」。
//
// 单独起名而不是用匿名结构体：比对一行要作为参数传给 reviewChannelCheck，
// 若签名里重抄一遍字段列表，将来改清单就会有第二处要同步，而漏掉的那一处不会报错。
type reviewChannel struct {
	Key  string
	Kind string
	Why  string
}

// romReviewChannels 是比对清单，顺序即输出顺序，方便智能体按固定位置读。
var romReviewChannels = []reviewChannel{
	{"cpu.cpuParts", reviewKindConstant,
		"CPU part 集合是 SoC 的事实。同一台设备刷 ROM 不该变；变了先确认是不是同一台机器。"},
	{"cpu.cpuCapacity", reviewKindConstant,
		"每簇算力是调度固件/内核的产物，同机型真机之间一致，跨机型几乎必然不同。"},
	{"memory.cmaTotal", reviewKindConstant,
		"开机时内核预留的连续内存池，随 SoC 布局固定。改它意味着改了启动参数。"},
	{"runtime.glesRenderer", reviewKindConstant,
		"GPU 族由 SoC 决定，是「声明的芯片」与「实测硬件」之间最省事的一对证据。"},
	{"environment.kernelProvenance", reviewKindKernel,
		"内核伪文件（/proc/cpuinfo、cpu_capacity、/proc/meminfo）的文件身份：内容可以被投影，文件是谁编不了。对不上就说明这些读数不是内核给的。"},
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

// 资产上下文的三种读取结果。**必须是三态，不能靠字段缺省。**
//
// 漂移（drift）与上一版（previousSubmission）都是「另一张表里的东西」：读失败时旧代码
// 只是不写字段，而那些字段是 omitempty —— 于是 wire 上「没有漂移」与「没读到」逐字节相同。
// 这两件事对读者的指令相反：前者是结论（这台机器一直一致），后者是「不知道」。
//
// 第三态 absent 也要单列：「这份报告没关联资产」是一个**事实**（本来就没有可看的时间线），
// 与「有关联但读失败」不同，也不该长得像它。
const (
	reviewContextReported    = "reported"    // 读到了：driftVerdict / previousSubmission 是真实结论
	reviewContextAbsent      = "absent"      // 本来就没有（未关联资产 / 该资产没有更早的提交）
	reviewContextUnavailable = "unavailable" // 读了但失败：这一项**未知**
)

// 两句「未知」必须写进 caveats（响应里最容易被读的那一段），
// 而不是只写一行日志——2026-12 的错误吞噬审计已经吃过一次「注释写着必须写进响应」的亏。
const (
	reviewDriftUnavailableCaveat = "资产漂移这次没能读到：这台机器「历次采集说法是否一致」的答案是**未知**，不是「一致」。修好库连接后重跑本接口再看这一项。"
	reviewPrevUnavailableCaveat  = "上一版比对这次没能读到：「这一版改了什么」是**未知**，不是「没有上一版」。别把它读成「没改」。"
)

type romReviewSignals struct {
	DriftVerdict string   `json:"driftVerdict,omitempty"`
	DriftText    string   `json:"driftText,omitempty"`
	DeclaredSocs []string `json:"declaredSocs,omitempty"`
	// DriftStatus 是上面三个字段的**读取状态**（reported / absent / unavailable）。
	// 不带 omitempty：这个字段必须恒在，否则「读失败」又会退化成缺字段。
	DriftStatus string `json:"driftStatus"`
	// DriftUnavailable 是 DriftStatus=="unavailable" 的布尔写法，供只做真值判断的调用方使用。
	// 它不是第二个事实来源：两者由 reviewDriftSignal 一处推导，测试钉住它们永远一致。
	DriftUnavailable bool `json:"driftUnavailable"`
	// DriftNote 在不可用时给出那句话，让只读 driftText/driftNote 的界面也看得见「未知」。
	DriftNote string `json:"driftNote,omitempty"`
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
	// PreviousStatus：reported（有上一版）/ absent（真的没有）/ unavailable（读失败）。
	// 与 Signals.DriftStatus 同一个理由：previousSubmission 带 omitempty，
	// 没有它时「没有上一版」与「没读到」在 wire 上完全一样。
	PreviousStatus      string           `json:"previousStatus"`
	PreviousUnavailable bool             `json:"previousUnavailable"`
	Signals             romReviewSignals `json:"signals"`
	NextSteps           []string         `json:"nextSteps"`
	Caveats             []string         `json:"caveats"`
	Summary             string           `json:"summary"`
}

// buildROMReview 是纯函数：给定目标与真机基线库，产出可被智能体直接引用的结论。
//
// 四段，顺序固定，每段各自成一个函数（拆之前是一个 156 行的 switch 套 switch）：
//
//  1. collectReviewCandidates —— 收集候选：决定「跟谁比」，段名进输出；
//  2. compareReviewChannels  —— 逐项比对：一条通道一条 reviewCheck，顺序即输出顺序；
//  3. weighReviewVerdict     —— 定权：把 high 汇总成 verdict，判据强弱只在这里定义；
//  4. 组装 —— nextSteps / caveats / summary 是 verdict 与 checks 的**派生**文本。
//
// 第 4 段必须放在最后：文本里点名的高危通道就是 checks 里 severity=high 的那批，
// 一次计算、两处引用。顺序反过来的后果很具体——summary 若在 checks 建好之前生成，
// 它只能引用旧的 verdict 或空的高危清单，于是「结论说可疑、摘要说无高危通道」
// 这种自相矛盾会稳定复现（rom_review_test.go 的 TestReviewSummaryMatchesVerdict
// 就是把这个不变量钉住的）。
func buildROMReview(target reviewFacts, library []reviewFacts, requested string) romReview {
	segment, baseline, baselineBlock := collectReviewCandidates(target, library, requested)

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
		Baseline: baselineBlock,
	}
	// 资产上下文（漂移 / 上一版）只能由调用方补：这里不碰库。
	// 默认值是**不会撒谎**的那一侧：有资产可看时先写「未知」，由读完库的调用方改成真实结论；
	// 没有资产时写 absent——那是事实（这份报告本来就没有时间线），不是「未知」。
	out.Signals.DriftStatus = reviewContextAbsent
	out.PreviousStatus = reviewContextAbsent
	if target.AssetID != "" {
		out.Signals.DriftStatus = reviewContextUnavailable
		out.Signals.DriftUnavailable = true
		out.PreviousStatus = reviewContextUnavailable
		out.PreviousUnavailable = true
	}
	checks, high, changedROM := compareReviewChannels(target, baseline, library, segment)
	out.Checks = checks
	out.Verdict, out.VerdictText = weighReviewVerdict(high, changedROM, len(baseline), segment, target.Authenticity, target.Caps)
	out.NextSteps = reviewNextSteps(out)
	out.Caveats = reviewCaveats(len(baseline), target)
	out.Summary = reviewSummary(out)
	return out
}

// collectReviewCandidates 是第 1 段：决定「跟谁比」，并把这段决定写进输出。
//
// 段名、份数、机型清单、说明四件必须同一次算出来。分成两处算的后果是「段是 same-model、
// 说明却按全库写」——读者拿到的两句事实互相打脸，而任何一句单看都像真的。
func collectReviewCandidates(target reviewFacts, library []reviewFacts, requested string) (string, []reviewFacts, romReviewBaseline) {
	segment, baseline := clampBaseline(target, library, requested)
	block := romReviewBaseline{
		Segment: segment,
		Reports: len(baseline),
		Models:  baselineModels(baseline),
		Note:    baselineNote(segment, len(baseline), len(library)),
	}
	return segment, baseline, block
}

// compareReviewChannels 是第 2 段：逐通道比对。
//
// 两个累加器随比对一起长出来，而不是事后再扫一遍 checks 收集：
//
//	· high —— verdict 的唯一依据，只由 reviewChannelCheck 的强判据追加；
//	· changedROM —— 用来在「正常」结论里点名「变了的是哪些 ROM 通道」。
//
// 事后扫 checks 收集 high 看起来等价，但那要复制一份「什么算 high」的判断，
// 于是就有两套判据可以各自漂移。
func compareReviewChannels(target reviewFacts, baseline, library []reviewFacts, segment string) ([]reviewCheck, []string, []string) {
	checks := make([]reviewCheck, 0, len(romReviewChannels))
	high := make([]string, 0, 4)
	changedROM := make([]string, 0, 4)
	for _, channel := range romReviewChannels {
		check, isHigh, isROMChange := reviewChannelCheck(channel, target, baseline, library, segment)
		checks = append(checks, check)
		if isHigh {
			high = append(high, channel.Key)
		}
		if isROMChange {
			changedROM = append(changedROM, channel.Key)
		}
	}
	return checks, high, changedROM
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
	} else if review.PreviousStatus == reviewContextUnavailable {
		// 「没读到」不能翻译成「没有上一版」：后者会让人以为改动效果无从归因，
		// 前者只是这一次查询失败——重跑本接口就有了。
		steps = append(steps, "上一版比对这次读失败：「这一版改了什么」现在**未知**。先修库连接重跑，别按「没有上一版」处理。")
	} else {
		steps = append(steps, "这份没有 previousSubmission（该资产的第一份，或本次是未入库提交）：改动效果要改前/改后各一份才能归因。")
	}
	steps = append(steps, "覆盖面的问题（某条通道采不到要紧吗）去看 GET /api/admin/field-coverage 的 blockedButScored。")
	return steps
}

func reviewCaveats(reports int, target reviewFacts) []string {
	caveats := []string{
		"基线只含 origin=real 的报告：伪装（forge）与未归簇（unknown）样本被排除，所以这里答的是「像不像真机」，不是「是不是真机」。",
		"通道清单只覆盖判定链真正读的与 ROM 最常动的十几条，不是全字段比对；除内核身份串外，单值超过 160 字会被截断并标注。",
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
	} else if review.PreviousStatus == reviewContextUnavailable {
		// summary 是会被复制进复核记录的那段文字。读失败时它必须先改口，
		// 否则「与上一版相比」这一行的**缺席**会被读成「没有改动」。
		b.WriteString("与上一版相比：这次没能读到（**未知**，不是「没改」）\n")
	}
	return b.String()
}

// reviewContextCaveats 把「这几段这次没读到」写成必须被读到的句子。
//
// 只对 unavailable 出声：absent 是一个事实（本来就没有），reported 是正常路径，
// 两者都不该往 caveats 里塞一句话稀释真正的警告。
func reviewContextCaveats(review romReview) []string {
	out := make([]string, 0, 2)
	if review.Signals.DriftStatus == reviewContextUnavailable {
		out = append(out, reviewDriftUnavailableCaveat)
	}
	if review.PreviousStatus == reviewContextUnavailable {
		out = append(out, reviewPrevUnavailableCaveat)
	}
	return out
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
