package main

import (
	"context"
	"log"
	"net/http"
	"sort"
	"strconv"
	"time"
)

// 盲测集准确率：把「判得对不对」从形容词变成一个带分母的数字。
//
// ## 为什么需要它
//
// 在此之前，SigMark 能说的只有「同一份输入，判定是稳定的」，说不了「判定是对的」。
// 诚实基准（baseline_accuracy.go）补上了误报的分母，这个文件补上**混淆矩阵**：
// 已知是伪装的有没有抓到、已知是诚实的有没有冤枉。
//
// ## 一条纪律：判定链不许读这张表
//
// 真值存在 `report_truth`，判定路径只读 `reports`，两边没有 join。
// 读了真值等于用答案改答案，而且**表面上更准**——这比明显报错危险得多。
// `TestJudgmentPathNeverReadsGroundTruth` 扫源码把这条钉死（它同时看
// baseline_devices 与 report_truth 两个标识）。
//
// ## 三种「没结论」不许并进任何一格
//
//   - band 为空或 "?"：判定链没出结论（字段集太旧、通道全缺口）
//   - 标注了但报告被删/不存在：数据没了
//
// 把它们算进「抓到」会让准确率虚高，算进「漏掉」会让它虚低。两者都是撒谎，
// 所以单独计 `undecided`，并且**不进入 accuracy 的分母**。

// reportTruth 是一份报告的已知真值。
type reportTruth struct {
	ReportID    string `json:"reportId"`
	GroundTruth string `json:"groundTruth"`
	Note        string `json:"note"`
	LabelledAt  string `json:"labelledAt"`
}

// truthVerdict 是这份报告在**当前代码**下的判定结果（实时算，不落库）。
type truthVerdict struct {
	ReportID string
	Band     string
	Value    *int
	// Codes 是这份报告命中的**扣分原因码**（去重、已排序）。
	//
	// 2026-12-08：为了让「某一条判据冤枉了几台诚实机器」可数。只给总分与 band 的混淆矩阵
	// 回答不了这个问题——一台诚实机器掉到 B，是这条判据造成的还是别的，看不出来。
	Codes []string
}

// confusionCell 是混淆矩阵的一格，附带样本明细——只给数字的矩阵没法复核。
type confusionCell struct {
	N     int      `json:"n"`
	Items []string `json:"items"`
}

// accuracyReport 是端点的返回体。
//
// Accuracy 用 *float64：n=0 时它必须是 null，不能是 0。
// 0 会被读成「准确率零」，而事实是「没测」。
type accuracyReport struct {
	Schema    string `json:"schema"`
	N         int    `json:"n"`
	Disguised struct {
		Caught confusionCell `json:"caught"`
		Missed confusionCell `json:"missed"`
	} `json:"disguised"`
	Honest struct {
		Passed     confusionCell `json:"passed"`
		FalseAlarm confusionCell `json:"falseAlarm"`
	} `json:"honest"`
	Undecided int      `json:"undecided"`
	Accuracy  *float64 `json:"accuracy"`
	// Coverage 是标注覆盖率。样本少的时候，byCode 与矩阵都只说明「已知的那几份」，
	// 不说明整体准确率——这个数字就是为了让人一眼看出「分母够不够」。
	Coverage accuracyCoverageBlock `json:"coverage"`
	// ByCode 是「每一条扣分判据」的误报/命中计数，按误报数降序。
	//
	// 它回答矩阵回答不了的问题：一条判据扣了 10 分，究竟是抓到了伪装，还是冤枉了诚实机器。
	// 没有这张表，我们就永远不知道自己错杀了几台——只能等用户投诉。
	ByCode []codeTally `json:"byCode"`
	Note   string      `json:"note"`
}

// codeTally 是一条扣分判据的真值对照。
type codeTally struct {
	Code string `json:"code"`
	// Caught：已知伪装、且这条命中。
	Caught int `json:"caught"`
	// FalseAlarm：已知诚实、却仍被这条扣分。**这几个 ID 要人工复核**。
	FalseAlarm int `json:"falseAlarm"`
	// FalseAlarmItems 只列诚实那几份——伪装那份不需要复核。
	FalseAlarmItems []string `json:"falseAlarmItems"`
}

// truthIsDisguisedBand 回答「这个 band 算不算认定可疑」。
//
// C 与 D 都算：C 是「有明确扣分但未到决定性」，对一份**已知伪装**的样本，
// 把它算成漏掉是错的——它已经被标记出来了。
func truthIsDisguisedBand(band string) bool {
	return band == "C" || band == "D"
}

// truthIsDecidedBand 回答「这个 band 是不是一个结论」。
func truthIsDecidedBand(band string) bool {
	return band == "A" || band == "B" || band == "C" || band == "D"
}

// accuracyOf 计算混淆矩阵。
//
// 纯函数：输入标签与判定，输出矩阵与说明。不碰数据库，所以单测能直接钉住形状。
func accuracyOf(truths []reportTruth, verdicts map[string]truthVerdict) accuracyReport {
	report := accuracyReport{Schema: "sigmark-accuracy/1", N: len(truths)}
	for _, truth := range truths {
		verdict, ok := verdicts[truth.ReportID]
		// 报告不存在或判定没出结论：单独计，不进任何一格。
		if !ok || !truthIsDecidedBand(verdict.Band) {
			report.Undecided++
			continue
		}
		disguisedBand := truthIsDisguisedBand(verdict.Band)
		// 逐条判据的账：不管这份被判成哪一档，只要某条判据命中就记一笔。
		tallyByCode(&report, truth, verdict)
		switch truth.GroundTruth {
		case "disguised":
			if disguisedBand {
				report.Disguised.Caught.N++
				report.Disguised.Caught.Items = append(report.Disguised.Caught.Items, truth.ReportID)
			} else {
				report.Disguised.Missed.N++
				report.Disguised.Missed.Items = append(report.Disguised.Missed.Items, truth.ReportID)
			}
		case "honest":
			if disguisedBand {
				report.Honest.FalseAlarm.N++
				report.Honest.FalseAlarm.Items = append(report.Honest.FalseAlarm.Items, truth.ReportID)
			} else {
				report.Honest.Passed.N++
				report.Honest.Passed.Items = append(report.Honest.Passed.Items, truth.ReportID)
			}
		default:
			// CHECK 约束挡住了别的值；走到这里说明有人改了表结构而没改代码。
			report.Undecided++
		}
	}
	sort.Strings(report.Disguised.Caught.Items)
	sort.Strings(report.Disguised.Missed.Items)
	sort.Strings(report.Honest.Passed.Items)
	sort.Strings(report.Honest.FalseAlarm.Items)
	for i := range report.ByCode {
		sort.Strings(report.ByCode[i].FalseAlarmItems)
	}
	// 误报多的排前面：运维先看最该复核的那条。
	sort.SliceStable(report.ByCode, func(i, j int) bool {
		if report.ByCode[i].FalseAlarm != report.ByCode[j].FalseAlarm {
			return report.ByCode[i].FalseAlarm > report.ByCode[j].FalseAlarm
		}
		return report.ByCode[i].Code < report.ByCode[j].Code
	})

	decided := report.Disguised.Caught.N + report.Disguised.Missed.N +
		report.Honest.Passed.N + report.Honest.FalseAlarm.N
	if decided > 0 {
		correct := report.Disguised.Caught.N + report.Honest.Passed.N
		value := float64(correct) / float64(decided)
		report.Accuracy = &value
	}
	report.Note = accuracyNote(report, decided)
	return report
}

// accuracyNote 把「这个数字能说明什么」写进响应，而不是留给读者猜。
//
// 三档，因为结论强度完全不同。措辞刻意避开「准确率 92%」这种没有 n 的说法。
func accuracyNote(report accuracyReport, decided int) string {
	if report.N == 0 {
		return "还没有任何带真值标注的报告。准确率无法计算——这不是「零准确率」，是「没测」。"
	}
	if decided == 0 {
		return "已标注 " + strconv.Itoa(report.N) + " 份，但都没有产生结论（字段集太旧或通道全缺口），" +
			"所以准确率算不出来。"
	}
	base := "已标注 " + strconv.Itoa(report.N) + " 份，其中有结论 " + strconv.Itoa(decided) + " 份"
	if report.Undecided > 0 {
		base += "，另有 " + strconv.Itoa(report.Undecided) + " 份没有结论（不计入分母）"
	}
	if decided < 10 {
		return base + "。样本少于 10 份，这个比例只能说明流程跑通，不是准确率估计。"
	}
	return base + "。这是**已标注样本内**的比例，不是总体准确率：样本是挑出来的，不是随机抽的。"
}

// loadReportTruth 读真值表。
func (s server) loadReportTruth(ctx context.Context) ([]reportTruth, error) {
	rows, err := s.db.Query(ctx, `
		select report_id::text, ground_truth, note,
		       to_char(labelled_at at time zone 'utc', 'YYYY-MM-DD"T"HH24:MI:SS"Z"')
		from report_truth
		order by labelled_at, report_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]reportTruth, 0, 16)
	for rows.Next() {
		var truth reportTruth
		if err := rows.Scan(&truth.ReportID, &truth.GroundTruth, &truth.Note, &truth.LabelledAt); err != nil {
			return nil, err
		}
		out = append(out, truth)
	}
	return out, rows.Err()
}

// loadTruthVerdicts 给每一份被标注的报告实时算一次判定。
//
// 与 baseline 那条路径同样的坑：判定不落库，必须读 body 再过
// buildDeviceScoreForFieldSet。直接 `select score_band` 会查到一列不存在的字段。
func (s server) loadTruthVerdicts(ctx context.Context, reportIDs []string) (map[string]truthVerdict, error) {
	out := map[string]truthVerdict{}
	if len(reportIDs) == 0 {
		return out, nil
	}
	rows, err := s.db.Query(ctx, `
		select id::text, body from reports
		where id = any($1::uuid[]) and trashed_at is null`, reportIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var reportID string
		var doc Report
		if err := rows.Scan(&reportID, &doc); err != nil {
			return nil, err
		}
		score := scoreReportDocument(doc)
		out[reportID] = truthVerdict{ReportID: reportID, Band: score.Band, Value: score.Value,
			Codes: deductionCodesOf(score)}
	}
	return out, rows.Err()
}

// accuracyHandler 只读。真值的写入走单独的录入路径（目前是 SQL）。
func (s server) accuracyHandler(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	truths, err := s.loadReportTruth(ctx)
	if err != nil {
		log.Printf("report truth query failed: %v", err)
		fail(w, 503, "storage_unavailable")
		return
	}
	ids := make([]string, 0, len(truths))
	for _, truth := range truths {
		ids = append(ids, truth.ReportID)
	}
	verdicts, err := s.loadTruthVerdicts(ctx, ids)
	if err != nil {
		log.Printf("truth verdict query failed: %v", err)
		fail(w, 503, "storage_unavailable")
		return
	}
	active := 0
	activeErr := s.db.QueryRow(ctx, `select count(*) from reports where trashed_at is null`).Scan(&active)
	if activeErr != nil {
		log.Printf("active report count failed: %v", activeErr)
	}
	// 读失败时 active 必须以 null 发出，note 改口说「读取失败」。
	// 旧写法把这一句吞了，于是「库里没有活跃报告」——一句我们并不知道的话——被印在了
	// 准确率的旁边，而它恰好会让读者以为标注工作没必要做。
	send(w, 200, accuracyWithCoverage(truths, verdicts, active, activeErr))
}

// accuracyWithCoverage 组装完整响应：混淆矩阵 + 覆盖率。
//
// 抽出来只为让「活跃计数读失败」这条路径走完整个组装（包括 accuracy 本身为 null 的那一格），
// 而不是只测一个孤立的 accuracyCoverageOf。
func accuracyWithCoverage(truths []reportTruth, verdicts map[string]truthVerdict, active int, activeErr error) accuracyReport {
	report := accuracyOf(truths, verdicts)
	// 覆盖率由这里补：accuracyOf 是纯函数，不该碰数据库。
	// 没有这个数字，读者看到 accuracy=1.0 会以为「全对」，
	// 而真相可能是「77 份报告里只标了 2 份」。分母必须摆在数字旁边。
	report.Coverage = accuracyCoverageOf(len(truths), active, activeErr)
	return report
}

// deductionCodesOf 收集一份判定命中的扣分原因码（去重排序）。
//
// 只收 Deductions：上限（cap）不是扣分，不进这本账——它另有专门的统计。
func deductionCodesOf(score deviceScore) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(score.Axes))
	for _, axis := range score.Axes {
		for _, deduction := range axis.Deductions {
			if deduction.Code == "" || seen[deduction.Code] {
				continue
			}
			seen[deduction.Code] = true
			out = append(out, deduction.Code)
		}
	}
	sort.Strings(out)
	return out
}

// tallyByCode 按原因码汇总「抓到 / 误报」。纯函数，单测直接钉。
func tallyByCode(report *accuracyReport, truth reportTruth, verdict truthVerdict) {
	if len(verdict.Codes) == 0 {
		return
	}
	index := map[string]int{}
	for i, tally := range report.ByCode {
		index[tally.Code] = i
	}
	for _, code := range verdict.Codes {
		i, ok := index[code]
		if !ok {
			report.ByCode = append(report.ByCode, codeTally{Code: code})
			i = len(report.ByCode) - 1
			index[code] = i
		}
		switch truth.GroundTruth {
		case "honest":
			report.ByCode[i].FalseAlarm++
			report.ByCode[i].FalseAlarmItems = append(report.ByCode[i].FalseAlarmItems, truth.ReportID)
		case "disguised":
			report.ByCode[i].Caught++
		}
	}
}

// accuracyCoverageBlock 是标注覆盖率的对外形状。
//
// Active 用 *int 的理由与 accuracyReport.Accuracy 用 *float64 完全一样：
// **读失败时它必须是 null，不能是 0**。0 会被读成「库里没有活跃报告」，
// 而真相可能是「这次没查到」——前者是「标注工作没必要做」，后者是「先修库」。
type accuracyCoverageBlock struct {
	Labelled int `json:"labelled"`
	// Active 是库里活跃报告数（覆盖率的分母）。读失败时为 nil → JSON null。
	Active *int `json:"active"`
	// Note 是「这个覆盖率够不够下结论」的人话，不留给读者自己判断。
	Note string `json:"note"`
}

// accuracyCoverageOf 是 accuracyCoverage 的可失败版本。
//
// 旧写法把计数错误吞成 active=0，然后 note 说「库里没有活跃报告，先采集再谈标注」——
// 那是一句我们并不知道的话，而且它恰好会让读者以为标注工作不必做
// （分母是 0，准确率无从谈起）。现在读失败走单独一条：active=null + 明说「未知」。
func accuracyCoverageOf(labelled, active int, activeErr error) accuracyCoverageBlock {
	if activeErr != nil {
		return accuracyCoverageBlock{
			Labelled: labelled,
			// Active 留 nil：分母未知。0 会被读成「一份报告都没有」。
			Note: "活跃报告数读取失败：覆盖率的分母是**未知**（active=null），不是 0；" +
				"别把它读成「库里没有报告」，也别据此判断标注工作没必要做。",
		}
	}
	return accuracyCoverage(labelled, active)
}

// accuracyCoverage 把「标了几份 / 一共几份」翻译成一句人话。
//
// 阈值 20 来自对外口径：少于 20 份标注时，任何准确率数字都只是「已知那几份」的表现，
// 不是整体表现。这条不比读者自己猜更宽松，也不更严格。
func accuracyCoverage(labelled, active int) accuracyCoverageBlock {
	value := active
	out := accuracyCoverageBlock{Labelled: labelled, Active: &value}
	switch {
	case active == 0:
		out.Note = "库里没有活跃报告，先采集再谈标注。"
	case labelled == 0:
		out.Note = "一份都没标：下面的矩阵与逐条表都是空的，不是「零误报」。"
	case labelled < 20:
		out.Note = "标注样本少于 20 份：这些数字只说明已知的那几份，不能当整体准确率对外报。"
	default:
		out.Note = "标注样本已达 20 份以上；仍要按机型/SoC 分层看，跨品牌结论需要多台设备。"
	}
	return out
}
