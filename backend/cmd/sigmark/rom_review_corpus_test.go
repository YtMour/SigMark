package main

// 75 份归档语料上的 rom-review 扫描。
//
// ## 为什么要有这一条
//
// rom-review 单元测试喂的是手写 fixture，它证明「判据在设计的输入上对不对」，
// 不证明「真实语料上会不会把一份可疑报告说成 plausible」。H10 与 H11 都是后一种：
// 硬件事实没变，只改了声明名、或只多带了一条内核身份证据，结论就从 suspicious 掉回
// plausible。这类漂移只能拿语料扫出来——和 score_corpus_replay_test.go 用 61 份语料
// 钉判定链是同一个理由。
//
// ## 两条全语料不变量（不依赖任何具体报告 id）
//
//  1. 打分入口给了决定性压档（score.Caps 非空）的报告，rom-review 不可能判成
//     plausible：两处结论对同一份报告说相反的话，读者只能信错一边。压档是打分入口
//     已经付出代价的正向识别，rom-review 没有资格把它洗白。
//  2. 内核伪文件被投影（environment.kernelProvenance 有探针 fd/stat 对不上）的报告，
//     依赖它的三条通道（cpu.cpuParts / cpu.cpuCapacity / memory.cmaTotal）必须从
//     facts 里消失，且 kernelProvenance 通道自己必须是 high。
//
// 语料是真实客户数据，不进仓库（与 61 份 replay 同一约定）：没有快照时跳过。
//
//	# 断言（CI 默认就是这条路径，快照在就查）
//	go test ./cmd/sigmark -run TestReviewCorpusSweep -v
//
//	# A/B 对照：把每份报告的 verdict 落成 JSON，改动前后各跑一次逐字节 diff
//	SIGMARK_REVIEW_SWEEP_OUT=backend/var/review-sweep.json go test ./cmd/sigmark -run TestReviewCorpusSweep -v

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// reviewSweepEntry 是一份报告在这次扫描里留下的判定痕迹。刻意不含 GeneratedAt ——
// A/B 对照要逐字节可比，时间戳会让两次运行永远不同。
type reviewSweepEntry struct {
	Verdict     string            `json:"verdict"`
	VerdictText string            `json:"verdictText"`
	Segment     string            `json:"segment"`
	Reports     int               `json:"baselineReports"`
	Caps        []string          `json:"caps"`
	High        []string          `json:"high"`
	Statuses    map[string]string `json:"statuses"`
}

type reviewSweepReport struct {
	ID     string
	Report Report
}

// reviewSweepReports 读语料快照。返回 nil 表示没有快照（调用方跳过）。
func reviewSweepReports(t *testing.T) []reviewSweepReport {
	t.Helper()
	path := filepath.Join("..", "..", "var", "report-bodies.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		t.Fatalf("读语料快照 %s：%v", path, err)
	}
	var rows []replayRow
	if err := json.Unmarshal(raw, &rows); err != nil {
		t.Fatalf("解析语料快照：%v", err)
	}
	out := make([]reviewSweepReport, len(rows))
	for i, row := range rows {
		var doc Report
		if err := json.Unmarshal(row.Body, &doc); err != nil {
			t.Fatalf("%s: 解析报告：%v", row.ID, err)
		}
		out[i] = reviewSweepReport{ID: row.ID, Report: doc}
	}
	return out
}

// literalChannelStatuses 取下这几条通道在 review 里的状态，作为 A/B 对照的证据。
// environment.kernelProvenance 在修复前根本不在清单里，状态取不到就是 ""——
// 那正是修复要消灭的形状，所以它也必须进 dump。
var literalChannelStatuses = []string{
	"cpu.cpuParts",
	"cpu.cpuCapacity",
	"memory.cmaTotal",
	"runtime.glesRenderer",
	"environment.kernelProvenance",
}

// sweepROMReviewVerdicts 对语料里每份报告跑一次 rom-review：目标 = 这一份，
// 基线 = 其余全部。纯离线、同一输入必然同结果。
func sweepROMReviewVerdicts(t *testing.T, reports []reviewSweepReport) map[string]reviewSweepEntry {
	t.Helper()
	facts := make([]reviewFacts, len(reports))
	for i := range reports {
		facts[i] = reviewFactsOf(reports[i].Report)
		facts[i].ReportID = reports[i].ID
	}
	out := make(map[string]reviewSweepEntry, len(reports))
	for i := range reports {
		library := make([]reviewFacts, 0, len(facts)-1)
		for j := range facts {
			if j != i {
				library = append(library, facts[j])
			}
		}
		review := buildROMReview(facts[i], library, "auto")
		score := scoreReportDocument(reports[i].Report)
		statuses := make(map[string]string, len(literalChannelStatuses))
		for _, key := range literalChannelStatuses {
			if check, ok := checkByChannel(review, key); ok {
				statuses[key] = check.Status
			}
		}
		high := make([]string, 0, 4)
		for _, check := range review.Checks {
			if check.Severity == reviewSeverityHigh {
				high = append(high, check.Channel)
			}
		}
		out[reports[i].ID] = reviewSweepEntry{
			Verdict:     review.Verdict,
			VerdictText: review.VerdictText,
			Segment:     review.Baseline.Segment,
			Reports:     review.Baseline.Reports,
			Caps:        capCodes(score),
			High:        high,
			Statuses:    statuses,
		}
	}
	return out
}

func TestReviewCorpusSweep(t *testing.T) {
	reports := reviewSweepReports(t)
	if len(reports) == 0 {
		t.Skip("没有 backend/var/report-bodies.json 快照，跳过真实语料这一条")
	}
	entries := sweepROMReviewVerdicts(t, reports)

	ids := make([]string, 0, len(entries))
	for id := range entries {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	verdictCounts := map[string]int{}
	t.Logf("=== %d 份报告 rom-review 扫描 ===", len(ids))
	for _, id := range ids {
		entry := entries[id]
		verdictCounts[entry.Verdict]++
		t.Logf("%-38s verdict=%-20s segment=%-12s reports=%2d caps=%-28s high=%s",
			id, entry.Verdict, entry.Segment, entry.Reports,
			strings.Join(entry.Caps, ","), strings.Join(entry.High, ","))
	}
	t.Logf("=== verdict 分布：%v ===", verdictCounts)

	// ---- 不变量 1：决定性压档存在时，rom-review 不得说 plausible，且要点名压档 ----
	for _, id := range ids {
		entry := entries[id]
		if len(entry.Caps) == 0 {
			continue
		}
		if entry.Verdict == reviewVerdictPlausible {
			t.Errorf("%s: 打分入口压了档 %v，rom-review 却说 plausible——同一份报告两个结论，读者只能信错一边",
				id, entry.Caps)
		}
		if entry.Verdict != reviewVerdictSuspicious {
			t.Errorf("%s: 有决定性压档 %v 却没有判 suspicious（verdict=%s）",
				id, entry.Caps, entry.Verdict)
		}
		for _, code := range entry.Caps {
			if !strings.Contains(entry.VerdictText, code) {
				t.Errorf("%s: verdictText 没有点名压档 %s：%s", id, code, entry.VerdictText)
			}
		}
	}

	// ---- 不变量 2：被投影的报告，依赖通道必须消失，身份通道必须自己开口 ----
	for i := range reports {
		projected := kernelProvenanceOf(reports[i].Report.Parameters).projected()
		if len(projected) == 0 {
			continue
		}
		facts := reviewFactsOf(reports[i].Report)
		facts.ReportID = reports[i].ID
		for _, key := range []string{"cpu.cpuParts", "cpu.cpuCapacity", "memory.cmaTotal"} {
			if value := facts.Values[key]; value != nil {
				t.Errorf("%s: %s 来自被投影的内核，仍然进了 facts（%q）——rom-review 会拿它去比基线",
					facts.ReportID, key, *value)
			}
		}
		entry := entries[facts.ReportID]
		if got := entry.Statuses["environment.kernelProvenance"]; got != reviewKernelProjected {
			t.Errorf("%s: 内核探针 %s 对不上，environment.kernelProvenance 的状态 = %q，应为 %q",
				facts.ReportID, projected[0].Path, got, reviewKernelProjected)
		}
	}

	if path := strings.TrimSpace(os.Getenv("SIGMARK_REVIEW_SWEEP_OUT")); path != "" {
		encoded, err := json.MarshalIndent(entries, "", " ")
		if err != nil {
			t.Fatalf("编码：%v", err)
		}
		if err := os.WriteFile(path, encoded, 0o644); err != nil {
			t.Fatalf("写输出：%v", err)
		}
		t.Logf("sweep dump -> %s", path)
	}
}

// 这条断言钉住 H10 在语料里的原始形状，并解释为什么它必须判 suspicious：
// 声明名不在登记表里，但实测画像与 gs101 完全一致。
func TestReviewCorpusDisguisedDeclarationIsSuspicious(t *testing.T) {
	reports := reviewSweepReports(t)
	if len(reports) == 0 {
		t.Skip("没有 backend/var/report-bodies.json 快照，跳过真实语料这一条")
	}
	entries := sweepROMReviewVerdicts(t, reports)
	for id, entry := range entries {
		if entry.Statuses["cpu.cpuParts"] != reviewOtherDevice {
			continue
		}
		if entry.Verdict != reviewVerdictSuspicious {
			t.Errorf("%s: cpu.cpuParts 命中了另一颗已登记芯片，结论却是 %s", id, entry.Verdict)
		}
	}
}
