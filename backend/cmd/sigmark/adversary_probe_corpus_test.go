package main

// 75 份归档语料上的探针入口扫描：三个入口不许对同一份报告说两种话。
//
// ## 为什么必须用真实语料
//
// 单元测试喂的是手写 fixture，它证明「判据在设计的输入上对不对」，不证明「真实语料上
// 会不会把被降级的读数印成沉默」。H10 与 H11 都是后一种：硬件事实一个字没变，
// 只是声明名写法不同、或只多带了一条内核身份证据，结论就翻了。
// 这类漂移只能拿语料扫出来——与 rom_review_corpus_test.go、score_corpus_replay_test.go
// 用同一份快照是同一个理由。
//
// ## 四条全语料不变量（不依赖任何具体报告 id）
//
//  1. 被内核投影降级的字段，绝不出现在 blindspot 的 silent 里（那是假沉默）；
//  2. 这些字段的试算**确实**不会有任何反应——这才是把「沉默」改说成「被丢弃」的依据；
//  3. counterfactual 对它们不许说「这条字段没有判据在用它」，且必须点名被丢弃的键；
//  4. 三条内核通道不许把「被投影降级」印成「没读到」，核集通道的说明里不许留空白的声明。
//
// 语料是真实客户数据，不进仓库：没有快照时跳过。
//
//	# 断言（CI 默认就是这条路径，快照在就查）
//	go test ./cmd/sigmark -run TestProbeCorpusProjection -v

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

type probeCorpusReport struct {
	ID     string
	Report Report
}

func probeCorpusReports(t *testing.T) []probeCorpusReport {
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
	out := make([]probeCorpusReport, len(rows))
	for i, row := range rows {
		var doc Report
		if err := json.Unmarshal(row.Body, &doc); err != nil {
			t.Fatalf("%s: 解析报告：%v", row.ID, err)
		}
		out[i] = probeCorpusReport{ID: row.ID, Report: doc}
	}
	return out
}

// kernelProbeKeys 是被内核投影牵连的那几个键（与 kernelProvenanceDependents 同源）。
// 这里只用它做断言，不拿它当事实来源——事实来源是 projectedDowngrades 的实际输出。
var kernelProbeKeys = []string{
	"cpu.cpuInfo", "cpu.cpuParts", "cpu.cpuCapacity", "memory.kernelMemTotal", "memory.cmaTotal",
}

func TestProbeCorpusProjection(t *testing.T) {
	reports := probeCorpusReports(t)
	if len(reports) == 0 {
		t.Skip("没有 backend/var/report-bodies.json 快照，跳过真实语料这一条")
	}

	projectedReports := 0
	shrinkReports := 0    // silent 列表会变短的报告数
	shrinkRows := 0       // 一共挪走了几行
	cfReports := 0        // counterfactual 说明会变准的报告数
	surviveReports := 0   // 内核通道说明会变准的报告数
	coreSetConflict := 0  // 核集通道判冲突的报告数
	blankDeclaration := 0 // 说明里声明被擦成空白的报告数
	reasons := 0          // 降级理由总数（应等于降级键数）

	ids := make([]string, 0, len(reports))
	for i := range reports {
		ids = append(ids, reports[i].ID)
	}
	sort.Strings(ids)

	for i := range reports {
		doc := reports[i].Report
		downgrades := projectedDowngrades(doc.Parameters)
		if len(downgrades) > 0 {
			projectedReports++
		}

		// ---- 不变量 1/2：silent 与 downgraded 不能同时装着同一个键 ----
		scan := blindspotScanOf(doc)
		silent := map[string]bool{}
		for _, row := range scan.Silent {
			silent[row.Key] = true
		}
		inDowngraded := map[string]bool{}
		for _, row := range scan.Downgraded {
			inDowngraded[row.Key] = true
			reasons++
			if !strings.Contains(row.Reason, "内核伪文件 /") {
				t.Errorf("%s: %s 的降级理由没有点名伪文件：%q", reports[i].ID, row.Key, row.Reason)
			}
		}
		for key := range downgrades {
			if silent[key] {
				t.Errorf("%s: %s 的值在判定前就被丢弃，却被列进了 silent——「被降级」与「没人用」是两句话",
					reports[i].ID, key)
			}
			if !inDowngraded[key] {
				t.Errorf("%s: %s 被降级却没有进 downgraded 栏（读者看不到这一行去了哪）",
					reports[i].ID, key)
			}
		}
		// 语料里出现的降级键必须都在已知集合内：新出现一个键意味着依赖表变了，
		// 而三个入口的口径要跟着同一张表走。
		known := map[string]bool{}
		for _, key := range kernelProbeKeys {
			known[key] = true
		}
		for key := range downgrades {
			if !known[key] {
				t.Errorf("%s: 出现了没登记的内核依赖键 %s——kernelProvenanceDependents 变了，请一起核对",
					reports[i].ID, key)
			}
		}

		// ---- 不变量 2 的实证：这些键的试算不会有任何反应 ----
		rowShrink := 0
		for _, key := range kernelProbeKeys {
			if _, ok := downgrades[key]; !ok {
				continue
			}
			value, ok := availableParameter(doc.Parameters, key)
			if !ok {
				continue
			}
			trial, ok := blindspotTrialValue(key, value)
			if !ok {
				continue
			}
			result := counterfactualOf(doc, []counterfactualOverride{{Key: key, Value: trial}})
			if blindspotDetected(result) {
				t.Errorf("%s: %s 的试算被判定发现了（这是好事），它就不该被归为降级：%q → %q",
					reports[i].ID, key, value, trial)
				continue
			}
			if !blindspotDetected(result) {
				// 这一行在旧口径里必然落了进 silent（试算没反应 = 沉默），
				// 所以它既是「假沉默」的现场，也是这次要挪走的那一行。
				rowShrink++
			}
			// ---- 不变量 3：counterfactual 说明不许把它归因为「没有判据」 ----
			if strings.Contains(result.Note, "或两侧都判不出来") {
				t.Errorf("%s: counterfactual 对 %s 说「没有判据在用它」：%q", reports[i].ID, key, result.Note)
			}
			if len(result.Downgraded) != 1 || result.Downgraded[0] != key {
				t.Errorf("%s: counterfactual 的 downgraded = %v，想要 [%s]", reports[i].ID, result.Downgraded, key)
			}
		}
		if rowShrink > 0 {
			shrinkReports++
			shrinkRows += rowShrink
		}
		if len(downgrades) > 0 {
			cfReports++
		}

		// ---- 不变量 4：survivability 的三条内核通道 ----
		report := surviveOf(doc.Parameters, doc.Model)
		changed := false
		blank := false
		for _, channel := range report.Channels {
			// 三条 foreign 支（核集 / CmaTotal / GPU）在「声明未登记」时曾经都照着解析结果
			// 拼句子，而那一支的 declaredID 恒为空，于是印成「…，声明  不是它」：
			// 红方最省事的伪装（写一个表外名字）在报告上变成空白。这条是 H10 的展示面残留，
			// 三个支必须一起修——只修一支就是「同类错误只修了一个实例」。
			if strings.Contains(channel.Detail, "声明  不是它") {
				blank = true
				t.Errorf("%s: %s 的说明里声明被擦成了空白（旧形状「声明  不是它」）：%q",
					reports[i].ID, channel.Key, channel.Detail)
			}
			key := ""
			switch channel.Key {
			case "hardware.coreSet":
				key = "cpu.cpuParts"
			case "hardware.cpuCapacity":
				key = "cpu.cpuCapacity"
			case "hardware.cmaTotal":
				key = "memory.cmaTotal"
			}
			if key == "" {
				continue
			}
			if _, ok := downgrades[key]; ok {
				if channel.State != surviveUnread {
					t.Errorf("%s: %s 来自被投影的内核，状态却是 %s", reports[i].ID, channel.Key, channel.State)
				}
				if strings.Contains(channel.Detail, "没读到") {
					t.Errorf("%s: %s 把「被投影降级」说成了「没读到」：%q",
						reports[i].ID, channel.Key, channel.Detail)
				}
				changed = true
			}
			if channel.Key == "hardware.coreSet" && channel.State == surviveConflict {
				coreSetConflict++
			}
		}
		if changed {
			surviveReports++
		}
		if blank {
			blankDeclaration++
		}
	}

	// 降级理由数必须等于「被降级的键」总数：一行一格，不许多也不许少。
	wantReasons := 0
	for i := range reports {
		wantReasons += len(projectedDowngrades(reports[i].Report.Parameters))
	}
	if reasons != wantReasons {
		t.Errorf("降级理由 %d 条，被降级的键 %d 个：两处口径漂了", reasons, wantReasons)
	}

	t.Logf("=== %d 份语料 ===", len(reports))
	t.Logf("内核被投影的报告：%d 份（占 %.0f%%）", projectedReports, 100*float64(projectedReports)/float64(len(reports)))
	t.Logf("blindspot 的 silent 会变短：%d 份报告，共挪走 %d 行（假沉默 → downgraded）", shrinkReports, shrinkRows)
	t.Logf("counterfactual 的说明会变准：%d 份（不再说「没有判据在用它」）", cfReports)
	t.Logf("survivability 的内核通道说明会变准：%d 份（「没读到」→「被投影降级」）", surviveReports)
	t.Logf("核集通道判 conflict 的报告：%d 份；其中说明里声明被擦成空白的：%d 份", coreSetConflict, blankDeclaration)
	t.Logf("降级理由合计：%d 条", reasons)
}
