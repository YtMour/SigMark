package main

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

// 反事实探针（counterfactual）：改一个字段，判定会怎样？
//
// ## 为什么这是新东西
//
// 现有所有界面回答的都是「这台机现在被判成什么」。没人能回答**「如果只改这一处，会不会被抓」**——
// 而那正是红队要问的（哪条判据最贵），也是蓝队要问的（这条判据到底管不管用）。
//
// 做法很小：把 overrides 应用到报告参数上，跑**同一个** scoreReportDocument，
// 再把两份判定的扣分码与缺口做差。不落库、不缓存、不新增判定逻辑——
// 它只是把已有的判定函数当成纯函数再调一次。
//
// ## 三条纪律
//
// 1. **只读**：不动 reports、不动 report_truth、不写任何表。它是「如果」，不是「事实」。
// 2. **不改判定链**：两侧都走 scoreReportDocument，任何一侧换算法，diff 立刻失效。
// 3. **说清哪些 overrides 没生效**：字段在报告里不存在时，探针必须报告「忽略」，
//    否则读者会以为「改了没反应 = 这条判据不管这个字段」，而真相是那个字段压根没采到。

const (
	counterfactualMaxOverrides = 32
	counterfactualMaxValueLen  = 200
)

type counterfactualOverride struct {
	Key   string `json:"key"`   // group.key，例如 system.device
	Value string `json:"value"` // 新值；空串表示「改成读不到」
}

type counterfactualRequest struct {
	Overrides []counterfactualOverride `json:"overrides"`
}

// counterfactualResult 是两侧判定的差。字段刻意扁平：这是给人和脚本看的，不是给存储用的。
type counterfactualResult struct {
	Schema       string   `json:"schema"`
	ReportID     string   `json:"reportId"`
	BaseValue    *int     `json:"baseValue"`
	BaseBand     string   `json:"baseBand"`
	TrialValue   *int     `json:"trialValue"`
	TrialBand    string   `json:"trialBand"`
	ValueDelta   int      `json:"valueDelta"`
	BandChanged  bool     `json:"bandChanged"`
	AddedCodes   []string `json:"addedCodes"`
	RemovedCodes []string `json:"removedCodes"`
	AddedGaps    []string `json:"addedGaps"`
	RemovedGaps  []string `json:"removedGaps"`
	Applied      []string `json:"applied"`
	Ignored      []string `json:"ignored"`
	// Downgraded 是 Applied 里「改进去的值根本没进判定」的那些键：它们的内核来源
	// 被投影了，打分入口在读到值之前就把整行降级成未读。它必须与 Applied 分开列，
	// 因为这两种「没反应」指向完全相反的修法（见 projectedDowngrades 的注释）。
	Downgraded []string `json:"downgraded"`
	Note       string   `json:"note"`
	// downgradeWhy 存每个被丢弃的键的具体原因（哪个伪文件、哪种 basis），只用于 Note 的
	// 措辞，不进 JSON：键已经给了，说明里再存一份就是同一件事两处口径。
	downgradeWhy map[string]string `json:"-"`
}

// applyCounterfactualOverrides 返回改过的报告与「生效 / 忽略」两份清单。
//
// 纯函数：不碰数据库，单测直接钉。忽略的判据是「报告里没有这一行」——
// 不凭空加一行，因为凭空加行会让「字段集更旧」变成「我们试过」。
func applyCounterfactualOverrides(doc Report, overrides []counterfactualOverride) (Report, []string, []string) {
	out := doc
	out.Parameters = make([]Parameter, len(doc.Parameters))
	copy(out.Parameters, doc.Parameters)
	applied, ignored := []string{}, []string{}
	for _, override := range overrides {
		hit := false
		for i := range out.Parameters {
			key := out.Parameters[i].Group + "." + out.Parameters[i].Key
			if key != override.Key {
				continue
			}
			hit = true
			value := override.Value
			out.Parameters[i].Value = &value
			// 改了值就要改状态：写一个空串当「读到了空值」会让下游当成 AVAILABLE，
			// 而真实的「读不到」是 UNAVAILABLE。这一行决定了探针结论是不是假的。
			if strings.TrimSpace(value) == "" {
				out.Parameters[i].Status = "UNAVAILABLE"
			} else {
				out.Parameters[i].Status = "AVAILABLE"
			}
			break
		}
		if hit {
			applied = append(applied, override.Key)
		} else {
			ignored = append(ignored, override.Key)
		}
	}
	sort.Strings(applied)
	sort.Strings(ignored)
	return out, applied, ignored
}

// gapSignatures 把缺口折成「原因:键1,键2」，便于做集合差。
func gapSignatures(score deviceScore) []string {
	out := make([]string, 0, len(score.Undetermined))
	for _, gap := range score.Undetermined {
		keys := append([]string(nil), gap.Keys...)
		sort.Strings(keys)
		out = append(out, gap.Reason+":"+strings.Join(keys, ","))
	}
	sort.Strings(out)
	return out
}

// projectedDowngrades 回答「这份报告里哪些字段的值在读之前就被丢掉了」，键 → 一句原因。
//
// ## 为什么必须有这一层
//
// counterfactual 与 blindspot 问的都是「改这一处会被抓吗」，而这个问题有一个隐含前提：
// 改进去的值真的进了判定。被内核投影降级的行不满足这个前提——打分入口在读到它之前就把
// 整行改成了未读（suppressProjectedKernelChannels），于是任何试算都不可能被发现。
// 少这一层，两个入口会对同一件事说出最误导的那句话：「这条字段没有判据在用它」。
// 真相是判据在用它、只是拿不到可信的值。两者指向相反的修法：一个是去补一条判据，
// 一个是去查内核为什么把答案换掉了。H11 在 rom-review 上是这个形状，这里是它的其余脸。
//
// ## 键集合取自事实，不取自推断
//
// 键来自 suppressProjectedKernelChannels 的实际输出（逐行比状态），而不是把
// kernelProvenanceDependents 再抄一遍：抄一遍就多一处会漂的口径，而这里漂了的后果是
// 「说出一个其实没被降级的字段」——那比不说更糟。原因文字仍由探针给出，因为只有它知道
// 是哪个文件、哪种 basis 对不上。
func projectedDowngrades(parameters []Parameter) map[string]string {
	suppressed, _ := suppressProjectedKernelChannels(parameters)
	if len(suppressed) != len(parameters) {
		return map[string]string{} // 不该发生：宁可少说一句，也不猜一个键出来。
	}
	reasons := map[string]string{}
	for _, probe := range kernelProvenanceOf(parameters).projected() {
		for _, key := range probe.dependents() {
			reasons[key] = "内核伪文件 " + probe.Path + " 的文件身份与它声称的不一致（" + probe.Basis() +
				"），读数按投影降级"
		}
	}
	out := map[string]string{}
	for i := range parameters {
		if parameters[i].Status == suppressed[i].Status {
			continue
		}
		key := parameters[i].Group + "." + parameters[i].Key
		reason := reasons[key]
		if reason == "" {
			reason = "这次采集里它的来源被判为投影，内容没有进判定"
		}
		out[key] = reason
	}
	return out
}

// counterfactualOverridesNotJudged 把 applied 里那些「值被判定丢弃」的键挑出来（保持有序）。
func counterfactualOverridesNotJudged(applied []string, downgrades map[string]string) []string {
	out := []string{}
	for _, key := range applied {
		if _, ok := downgrades[key]; ok {
			out = append(out, key)
		}
	}
	return out
}

func counterfactualOf(doc Report, overrides []counterfactualOverride) counterfactualResult {
	trial, applied, ignored := applyCounterfactualOverrides(doc, overrides)
	base := scoreReportDocument(doc)
	next := scoreReportDocument(trial)
	// 试算之前就要知道「哪些键的值根本进不了判定」：判据没动不是因为没判据，
	// 而是因为这条读数在判定入口被丢弃了。
	downgrades := projectedDowngrades(doc.Parameters)

	result := counterfactualResult{
		Schema:    "sigmark-counterfactual/1",
		ReportID:  doc.RequestID,
		BaseValue: base.Value, BaseBand: base.Band,
		TrialValue: next.Value, TrialBand: next.Band,
		AddedCodes: []string{}, RemovedCodes: []string{},
		AddedGaps: []string{}, RemovedGaps: []string{},
		Applied: applied, Ignored: ignored,
		Downgraded:   counterfactualOverridesNotJudged(applied, downgrades),
		downgradeWhy: downgrades,
	}
	if base.Value != nil && next.Value != nil {
		result.ValueDelta = *next.Value - *base.Value
	}
	result.BandChanged = base.Band != next.Band

	baseCodes := deductionCodeSet(base)
	trialCodes := deductionCodeSet(next)
	for code := range trialCodes {
		if !baseCodes[code] {
			result.AddedCodes = append(result.AddedCodes, code)
		}
	}
	for code := range baseCodes {
		if !trialCodes[code] {
			result.RemovedCodes = append(result.RemovedCodes, code)
		}
	}
	sort.Strings(result.AddedCodes)
	sort.Strings(result.RemovedCodes)

	baseGaps := gapSignatures(base)
	trialGaps := gapSignatures(next)
	baseSet, trialSet := map[string]bool{}, map[string]bool{}
	for _, gap := range baseGaps {
		baseSet[gap] = true
	}
	for _, gap := range trialGaps {
		trialSet[gap] = true
	}
	for _, gap := range trialGaps {
		if !baseSet[gap] {
			result.AddedGaps = append(result.AddedGaps, gap)
		}
	}
	for _, gap := range baseGaps {
		if !trialSet[gap] {
			result.RemovedGaps = append(result.RemovedGaps, gap)
		}
	}
	result.Note = counterfactualNote(result)
	return result
}

func deductionCodeSet(score deviceScore) map[string]bool {
	out := map[string]bool{}
	for _, axis := range score.Axes {
		for _, deduction := range axis.Deductions {
			if deduction.Code != "" {
				out[deduction.Code] = true
			}
		}
	}
	return out
}

// counterfactualNote 把「这份结果能说明什么」写进响应，而不是留给读者猜。
//
// 它必须分开三种「没反应」，因为三种的修法完全不同：
//
//	① 字段不存在  → Applied 为空：字段集更旧，什么都没试；
//	② 没有判据    → 两侧都没动，扣分与缺口都没变；
//	③ 值被丢弃    → 判据在用这个字段，但它的内核来源被投影了，值没进判定。
//
// ③ 以前与 ② 共用一句话，于是 counterfactual 会对一份被投影的报告说「这条字段没有判据
// 在用它」——而它其实是全场唯一在喊「内核被换掉了」的那份报告。
//
// ## 顺序：被丢弃的先说（H16）
//
// 这句话在面板上是第一段被读到的文本，读者通常在第一个句号处就形成了结论。所以只要
// applied ∩ downgraded 非空，被丢弃这件事就必须排在**最前**：先说哪几行的值没进判定、
// 为什么没进，再说同一批里没被丢弃的改动把判定变成了什么。
// 「没有判据在用它」这半句只在交集为空时出现——只要有一行的值被丢弃，没反应就可能正是
// 它造成的，此时说「没有判据」就是把因果说反。
func counterfactualNote(result counterfactualResult) string {
	if len(result.Applied) == 0 {
		return "这些字段在这份报告里都不存在（可能是字段集更旧）：什么都没改，两侧判定必然相同。"
	}
	if len(result.Downgraded) == 0 {
		return counterfactualChangeNote(result)
	}
	note := counterfactualDowngradeNote(result)
	// 全部生效的行都被丢弃：后面没有任何「真实变化」可说，也不许补一句「没有判据在用它」。
	if len(result.Downgraded) >= len(result.Applied) {
		return note
	}
	return note + "另外，" + counterfactualResidualChangeNote(result)
}

// counterfactualChangeNote 只说「扣分与缺口怎么变」这一半。
//
// 它只在**没有任何行被丢弃**时使用：那句「这条字段没有判据在用它」是一句结论，
// 一批里只要有一行的值没进判定，就没有资格下这个结论（见 counterfactualNote 的顺序一节）。
func counterfactualChangeNote(result counterfactualResult) string {
	// 两侧同时出现是常态，而不是例外：改一个字段往往撤掉一条扣分、又触发另一条。
	// 实测（报告 e5f42e59 把 device 改成正确代号 ovaltine）：撤掉 MODEL_CODENAME_CONFLICT，
	// 却新增 IDENTITY_APP_UID 与 OVERLAY_CODENAME_MISMATCH —— 伪装在 propertyDevice 与
	// overlay 路径上是自洽的，所以只改一处反而露得更多。只报一侧会把这个结论说反。
	added, removed := len(result.AddedCodes), len(result.RemovedCodes)
	switch {
	case added > 0 && removed > 0:
		return "改这一处会同时撤掉 " + strconv.Itoa(removed) + " 条扣分、新增 " + strconv.Itoa(added) +
			" 条：字段之间是互相牵制的，单点改动往往换来另一处露馅。"
	case result.BandChanged && added > 0:
		return "改这一处就跨档了，而且是往上跑：这条字段是这台机被判重的直接原因。"
	case result.BandChanged:
		return "改这一处就跨档了：这条判据对这台机是决定性的。"
	case added > 0:
		return "改这一处会新增扣分，但不跨档——它是「加分项」，不是决定项。"
	case removed > 0:
		return "改这一处会撤掉已有扣分：说明现有结论依赖这个字段，单独看它不足以支撑指控。"
	default:
		return "改这一处不影响任何扣分与缺口。两种可能，读法不同：① 没有判据在用它——补一条判据才有用；" +
			"② 两侧都给不出结论——值读到了，判据没判出东西，先补证据再补判据。" +
			"分清的办法看同屏的 downgraded：那里点名的行是第三种（值被丢弃），这一句只覆盖剩下的行。"
	}
}

// counterfactualResidualChangeNote 说「没被丢弃的那几处改动把判定变成了什么」。
//
// 它不能复用 counterfactualChangeNote：那几句的主语是「这一处」，而它紧跟在点名某几行之后，
// 读者会把变化安到刚刚被丢弃的行上——那只是换了个方向把因果说反。
//
// 最后那一支尤其不能沿用它的话：「什么都没变」在这一批里不是「没有判据在用」的证据，
// 因为没反应可能正是被丢弃的那几行造成的。所以只陈述差集为空，不归因。
func counterfactualResidualChangeNote(result counterfactualResult) string {
	added, removed := len(result.AddedCodes), len(result.RemovedCodes)
	switch {
	case added > 0 && removed > 0:
		return "没被丢弃的那几处改动同时撤掉了 " + strconv.Itoa(removed) + " 条扣分、新增了 " +
			strconv.Itoa(added) + " 条：字段之间是互相牵制的，单点改动往往换来另一处露馅。"
	case result.BandChanged && added > 0:
		return "没被丢弃的那几处改动把结论往上带跨了一档：这台机被判重的直接原因在它们里面。"
	case result.BandChanged:
		return "没被丢弃的那几处改动让结论跨了档：那条判据对这台机是决定性的。"
	case added > 0:
		return "没被丢弃的那几处改动新增了扣分，但没有跨档——它们是「加分项」，不是决定项。"
	case removed > 0:
		return "没被丢弃的那几处改动撤掉了已有扣分：说明现有结论依赖它们，单独看不足以支撑指控。"
	default:
		return "没被丢弃的那几处改动没有改变扣分与缺口——但它们是不是被判据用着，这次试算答不了。"
	}
}

// counterfactualDowngradeNote 说清「值被判定丢弃」这一半：点名哪几行、为什么丢。
//
// 这里刻意不出现「没有判据在用它」这半句，连否定式引用也不留：守卫是按子串钉的
// （TestCounterfactualAllDiscardedNeverSaysNoCriterion），留着「这不等于「没有判据在用它」」，
// 下一个人删掉否定词就会悄悄变回原话，而测试照样绿。
func counterfactualDowngradeNote(result counterfactualResult) string {
	why := ""
	for _, key := range result.Downgraded {
		if text, ok := result.downgradeWhy[key]; ok && text != "" {
			why = text
			break
		}
	}
	if why == "" {
		why = "这次采集里它的来源被判为投影，内容没有进判定"
	}
	return strings.Join(result.Downgraded, "、") + " 的值在判定之前就被丢弃了：" + why +
		"，内容没有进任何判据。所以改它当然不会有反应——但这不等于说判据没在用它：" +
		"判据一直在用，只是拿不到可信的值；要查的是那条内核通道为什么被换掉了。"
}

// counterfactualHandler 只读探针。挂在管理组：它读全库报告，不是公开面。
func (s server) counterfactualHandler(w http.ResponseWriter, r *http.Request) {
	reportID := strings.TrimSpace(r.PathValue("id"))
	if !uuidShaped(reportID) {
		fail(w, 400, "invalid_report_id")
		return
	}
	var body counterfactualRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&body); err != nil {
		fail(w, 400, "invalid_counterfactual_request")
		return
	}
	if len(body.Overrides) == 0 || len(body.Overrides) > counterfactualMaxOverrides {
		fail(w, 400, "invalid_override_count")
		return
	}
	for _, override := range body.Overrides {
		key := strings.TrimSpace(override.Key)
		if !strings.Contains(key, ".") || len(key) > 96 {
			fail(w, 400, "invalid_override_key")
			return
		}
		if len([]rune(override.Value)) > counterfactualMaxValueLen {
			fail(w, 400, "override_value_too_long")
			return
		}
	}
	if s.db == nil {
		fail(w, 503, "storage_unavailable")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	var doc Report
	if err := s.db.QueryRow(ctx,
		`select body from reports where id = $1 and trashed_at is null`, reportID).Scan(&doc); err != nil {
		log.Printf("counterfactual: report %s not readable: %v", reportID, err)
		fail(w, 404, "report_not_found")
		return
	}
	result := counterfactualOf(doc, body.Overrides)
	result.ReportID = reportID
	send(w, 200, result)
}

// counterfactualRankHandler 与 counterfactualHandler 同一份判定，只是把「试一个」换成「全试一遍」。
// 挂在管理组：它读全库报告，不是公开面。
func (s server) counterfactualRankHandler(w http.ResponseWriter, r *http.Request) {
	s.withCounterfactualDoc(w, r, func(doc Report, reportID string) any {
		rank := counterfactualRankOf(doc)
		rank.ReportID = reportID
		return rank
	})
}

// blindspotHandler 反向使用同一套探针：对已知诚实的报告，找出「改了也不报警」的字段。
func (s server) blindspotHandler(w http.ResponseWriter, r *http.Request) {
	s.withCounterfactualDoc(w, r, func(doc Report, reportID string) any {
		scan := blindspotScanOf(doc)
		scan.ReportID = reportID
		return scan
	})
}

// withCounterfactualDoc 是三个探针端点共用的取数与错误处理。
//
// 抽出来的理由：三段 handler 里唯一会分叉的是「拿 doc 做什么」，
// 取数、ID 校验、404、503 这些一旦各写一遍，就会有一份漏掉 uuidShaped 或漏掉 trashed_at。
func (s server) withCounterfactualDoc(w http.ResponseWriter, r *http.Request, build func(Report, string) any) {
	reportID := strings.TrimSpace(r.PathValue("id"))
	if !uuidShaped(reportID) {
		fail(w, 400, "invalid_report_id")
		return
	}
	if s.db == nil {
		fail(w, 503, "storage_unavailable")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()

	var doc Report
	if err := s.db.QueryRow(ctx,
		`select body from reports where id = $1 and trashed_at is null`, reportID).Scan(&doc); err != nil {
		log.Printf("counterfactual: report %s not readable: %v", reportID, err)
		fail(w, 404, "report_not_found")
		return
	}
	send(w, 200, build(doc, reportID))
}
