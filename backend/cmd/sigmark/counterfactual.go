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
	Note         string   `json:"note"`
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

func counterfactualOf(doc Report, overrides []counterfactualOverride) counterfactualResult {
	trial, applied, ignored := applyCounterfactualOverrides(doc, overrides)
	base := scoreReportDocument(doc)
	next := scoreReportDocument(trial)

	result := counterfactualResult{
		Schema:    "sigmark-counterfactual/1",
		ReportID:  doc.RequestID,
		BaseValue: base.Value, BaseBand: base.Band,
		TrialValue: next.Value, TrialBand: next.Band,
		AddedCodes: []string{}, RemovedCodes: []string{},
		AddedGaps: []string{}, RemovedGaps: []string{},
		Applied: applied, Ignored: ignored,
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
func counterfactualNote(result counterfactualResult) string {
	if len(result.Applied) == 0 {
		return "这些字段在这份报告里都不存在（可能是字段集更旧）：什么都没改，两侧判定必然相同。"
	}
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
		return "改这一处不影响任何扣分与缺口：这条字段没有判据在用它，或两侧都判不出来。"
	}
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
