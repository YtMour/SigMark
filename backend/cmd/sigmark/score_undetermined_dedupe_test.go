package main

// 缺口列表的**跨通道去重**（H4）。
//
// ## 缺陷形状
//
// `environment.overlayDeviceCodename` 的 UNAVAILABLE 缺口有两个出口：overlay 出口
// （axis_declaration_outlets.go 的 declarationOverlayOutlet）与硬件标签的
// unreadableChannelGaps(hardware)。当硬件标签里唯一读不到的就是这个键时，两条出口发出的
// 缺口在 axis / reason / keys 上**完全相同**——同一份报告里同一件事写两遍。
// 75 份归档语料里 6 份是这个形状，其中 865f1255 那份还是 100/A 的干净机：
// 最需要被信任的那份报告，账本上却有两行一模一样的东西。
//
// score.go 里的注释早就说清了应有的语义——「a key that two channels failed to read is
// one gap」——但那条语义只作用在**单条缺口的 Keys 内部**（同一个键被两条通道各写一次
// 会合并），跨缺口的那一层没人做。
//
// ## 这些测试在防什么
//
//  1. 重复必须消失（否则读者分不清「两个问题」与「面板不可靠」）；
//  2. **不同 reason 不许合并**（UNAVAILABLE 是没人回答，RESTRICTED 是被拒绝，两件事）；
//  3. **键集不同不许合并**（多键缺口回答的范围比单键缺口大）；
//  4. 归档语料上：去重后总数只可能变少，且差异**只有**重复缺口消失。

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// undeterminedBeforeDedupe 跑出「去重前」的缺口列表：与生产同一条组装路径，只差最后一步。
//
// 为什么要复刻而不是读生产结果：生产结果**已经**去重过了，从它出发证明不了
// 「去重把重复的那条拿掉了」——那会是循环论证。所以这里只跑前两个阶段
// （跑轴 + 定序），把去重本身留给被测代码。
func undeterminedBeforeDedupe(parameters []Parameter, labels []profileLabel, capturedAt int64, gate scoreGate) []scoreUndetermined {
	parameters, _ = suppressProjectedKernelChannels(parameters)
	out := deviceScore{
		Version:      scoreVersion,
		Axes:         []scoreAxis{},
		Caps:         []scoreCap{},
		Undetermined: []scoreUndetermined{},
	}
	scoreAssembleAxes(&out, parameters, labels, capturedAt, gate)
	orderScoreUndetermined(out.Undetermined)
	return out.Undetermined
}

// orderedGapSignatures 把缺口折成可比较的字符串（与 replayVerdict.Gaps 同一口径）。
//
// 与 counterfactual.go 里的 gapSignatures(deviceScore) 是两件事：那条给的是**排序后**的
// 集合（做集合差用），这条保留原顺序并把 axis 也带进签名——去重测试要比的是
// 「顺序不变、轴不变」，排序会把这些信息抹掉。
func orderedGapSignatures(gaps []scoreUndetermined) []string {
	out := make([]string, 0, len(gaps))
	for _, gap := range gaps {
		out = append(out, gap.Axis+":"+gap.Reason+":"+strings.Join(gap.Keys, ","))
	}
	return out
}

// TestScoreUndeterminedMergesTheSameGapFromTwoChannels 是这条缺陷的现场：
// 同一份报告的两条通道各自报了一次 `environment.overlayDeviceCodename` 的 UNAVAILABLE。
//
// 输入用 Pixel 6 锚点，并把这个 overlay 代号通道置为读不到——与归档语料里那份 100/A 的
// 干净机同一个机制：overlay 出口说「这一格没判」，硬件标签的 unreadableChannelGaps 说
// 「这条通道没读到」，两句话在 axis / reason / keys 上一模一样。断言分三半：
//
//   - 去重前**确实**是两条（否则这个 fixture 已经不再覆盖这条缺陷，测试会静默空转）；
//   - 去重后恰好一条；
//   - 整个列表逐条等于「定序后按三元组合并」——差异只允许是重复消失。
func TestScoreUndeterminedMergesTheSameGapFromTwoChannels(t *testing.T) {
	values, statuses := pixel6Evidence()
	// 只拿掉 overlay 代号这一条通道，其余全部可读：硬件标签的「读不到」集合就只剩它，
	// 于是 hardware 出口与 overlay 出口发出的三元组完全相同。这正是语料里 6 份报告的形状。
	delete(values, "environment.overlayDeviceCodename")
	statuses["environment.overlayDeviceCodename"] = "UNAVAILABLE"
	parameters := scoreFixture(values, statuses)
	labels := profileSignals(parameters)

	before := undeterminedBeforeDedupe(parameters, labels, 0, scoreGate{})
	after := buildDeviceScore(parameters, labels, 0).Undetermined

	target := "declaration:UNAVAILABLE:environment.overlayDeviceCodename"
	countBefore, countAfter := 0, 0
	for _, signature := range orderedGapSignatures(before) {
		if signature == target {
			countBefore++
		}
	}
	for _, signature := range orderedGapSignatures(after) {
		if signature == target {
			countAfter++
		}
	}
	if countBefore != 2 {
		t.Fatalf("fixture 已经不再覆盖这条缺陷：去重前 %d 条 %q，期望 2 条（overlay 出口 + 硬件出口）\n"+
			"如果判据被有意改动，请换一个仍然有两个出口的 fixture，不要放宽这条断言：\n%v",
			countBefore, target, orderedGapSignatures(before))
	}
	if countAfter != 1 {
		t.Fatalf("同一个键的同一个缺口出现了 %d 次，期望恰好 1 次（「a key that two channels "+
			"failed to read is one gap」）：\n%v", countAfter, orderedGapSignatures(after))
	}

	// 差异只允许是「重复消失」：定序 + 去重之后，两条列表必须逐条相等。
	want := orderedGapSignatures(dedupeScoreUndetermined(before))
	got := orderedGapSignatures(after)
	if strings.Join(want, "\n") != strings.Join(got, "\n") {
		t.Fatalf("去重结果与「定序后按三元组合并」不一致：\nwant:\n%s\n\ngot:\n%s",
			strings.Join(want, "\n"), strings.Join(got, "\n"))
	}
}

// TestScoreUndeterminedDedupeDoesNotMergeBySharedKey 用真实锚点（MI 8）证明**没有合并过头**：
// 那台机器上 environment.overlayDeviceCodename 同时出现在一条三键缺口与一条单键缺口里，
// 两条都必须留下——键有交集不等于同一条缺口。
//
// 为什么这条必须用 fixture 而不是手搓切片：手搓切片能证明函数本身，证明不了
// 「生产路径上真的存在这种形状」。合并过头的后果比重复更坏——它把未判范围缩小，
// 报告会显得比实际更干净。
func TestScoreUndeterminedDedupeDoesNotMergeBySharedKey(t *testing.T) {
	values, statuses := mi8Evidence()
	parameters := scoreFixture(values, statuses)
	labels := profileSignals(parameters)

	before := undeterminedBeforeDedupe(parameters, labels, 0, scoreGate{})
	after := buildDeviceScore(parameters, labels, 0).Undetermined

	sharing := func(gaps []scoreUndetermined) int {
		count := 0
		for _, gap := range gaps {
			if containsString(gap.Keys, "environment.overlayDeviceCodename") {
				count++
			}
		}
		return count
	}
	if sharing(before) < 2 {
		t.Fatalf("fixture 已经不再覆盖「同一个键出现在多条缺口里」：\n%v", orderedGapSignatures(before))
	}
	if sharing(after) != sharing(before) {
		t.Fatalf("键有交集的两条缺口被合并了：去重前 %d 条带这个键，去重后 %d 条\nbefore:\n%v\nafter:\n%v",
			sharing(before), sharing(after),
			orderedGapSignatures(before), orderedGapSignatures(after))
	}
	if len(after) != len(before) {
		t.Fatalf("MI 8 没有完全相同的缺口，去重不该删任何一条：%d → %d",
			len(before), len(after))
	}
}

// TestScoreUndeterminedDedupeKeepsRealDifferencesApart 是反向守卫：**不许合并过头**。
//
// 合并过头的后果比重复更坏：重复只是噪音，把「被拒绝」并进「没问」、或把「三个键没核过」
// 并进「一个键没核过」，是在缩小未判范围——报告会显得比实际更干净。
func TestScoreUndeterminedDedupeKeepsRealDifferencesApart(t *testing.T) {
	declaration := func(keys []string, reason string) scoreUndetermined {
		return scoreUndetermined{Axis: axisDeclaration, Keys: keys, Reason: reason}
	}
	cases := []struct {
		name string
		in   []scoreUndetermined
		want []string
	}{
		{
			name: "同一个键、两个 reason：两件事",
			in: []scoreUndetermined{
				declaration([]string{"environment.overlayDeviceCodename"}, "UNAVAILABLE"),
				declaration([]string{"environment.overlayDeviceCodename"}, "RESTRICTED"),
			},
			want: []string{
				"declaration:UNAVAILABLE:environment.overlayDeviceCodename",
				"declaration:RESTRICTED:environment.overlayDeviceCodename",
			},
		},
		{
			name: "同一个 reason、键集不同：回答的范围不同",
			in: []scoreUndetermined{
				declaration([]string{"cpu.cpuParts", "environment.overlayDeviceCodename"}, "UNAVAILABLE"),
				declaration([]string{"environment.overlayDeviceCodename"}, "UNAVAILABLE"),
			},
			want: []string{
				"declaration:UNAVAILABLE:cpu.cpuParts,environment.overlayDeviceCodename",
				"declaration:UNAVAILABLE:environment.overlayDeviceCodename",
			},
		},
		{
			name: "键的顺序不同、集合相同：同一条缺口",
			in: []scoreUndetermined{
				declaration([]string{"system.device", "system.model"}, "UNAVAILABLE"),
				declaration([]string{"system.model", "system.device"}, "UNAVAILABLE"),
			},
			want: []string{"declaration:UNAVAILABLE:system.device,system.model"},
		},
		{
			name: "三条相同只留第一条，顺序不变",
			in: []scoreUndetermined{
				declaration([]string{"a.one"}, "UNAVAILABLE"),
				declaration([]string{"a.one"}, "UNAVAILABLE"),
				{Axis: axisBehavior, Keys: []string{"b.two"}, Reason: "UNAVAILABLE"},
				declaration([]string{"a.one"}, "UNAVAILABLE"),
			},
			want: []string{
				"declaration:UNAVAILABLE:a.one",
				"behavior:UNAVAILABLE:b.two",
			},
		},
		{
			name: "axis 不同：两个轴各自没读到",
			in: []scoreUndetermined{
				declaration([]string{"system.device"}, "UNAVAILABLE"),
				{Axis: axisBehavior, Keys: []string{"system.device"}, Reason: "UNAVAILABLE"},
			},
			want: []string{
				"declaration:UNAVAILABLE:system.device",
				"behavior:UNAVAILABLE:system.device",
			},
		},
	}
	for _, testCase := range cases {
		got := orderedGapSignatures(dedupeScoreUndetermined(testCase.in))
		if strings.Join(got, "|") != strings.Join(testCase.want, "|") {
			t.Errorf("%s：去重结果 = %v，期望 %v", testCase.name, got, testCase.want)
		}
	}
}

// TestScoreUndeterminedDedupeOnArchivedCorpus 用 75 份归档语料证明两件事：
//
//   - 去重后的缺口总数只可能 ≤ 去重前（没有任何一条新缺口冒出来）；
//   - 每份报告的差异**只有**重复消失：去重后的列表逐条等于「定序后合并」的结果。
//     换句话说，value / band / deductions 之外没有别的地方被动过——
//     缺口列表是唯一被本改动影响的字段。
//
// 语料是外部快照，缺席时跳过：`go test ./...` 不该依赖一份 4 MB 的 var/ 导出。
// 但它一旦在场，这条断言就必须生效——跳过时不打印「通过」的假象，t.Skip 会写清原因。
func TestScoreUndeterminedDedupeOnArchivedCorpus(t *testing.T) {
	path := filepath.Join("..", "..", "var", "report-bodies.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Skipf("找不到 %s（%v）：语料守卫只在带归档快照的工作副本里生效", path, err)
	}
	var rows []replayRow
	if err := json.Unmarshal(raw, &rows); err != nil {
		t.Fatalf("解析 %s：%v", path, err)
	}
	if len(rows) == 0 {
		t.Fatal("语料是空的：空输入不能当作「零问题」")
	}

	totalBefore, totalAfter := 0, 0
	shrunk := 0
	seenCleanDuplicate := false
	for _, row := range rows {
		var doc Report
		if err := json.Unmarshal(row.Body, &doc); err != nil {
			t.Fatalf("%s：解析报告：%v", row.ID, err)
		}
		labels := profileSignals(doc.Parameters)
		gate := gateForFieldSet(doc.FieldSetVersion)
		before := undeterminedBeforeDedupe(doc.Parameters, labels, doc.CapturedAt, gate)
		after := buildDeviceScoreForFieldSet(doc.Parameters, labels, doc.CapturedAt, doc.FieldSetVersion).Undetermined

		totalBefore += len(before)
		totalAfter += len(after)
		if len(after) > len(before) {
			t.Fatalf("%s：去重后缺口变多了（%d → %d）：去重不可能新增缺口",
				row.ID, len(before), len(after))
		}
		if len(after) < len(before) {
			shrunk++
		}
		want := orderedGapSignatures(dedupeScoreUndetermined(before))
		got := orderedGapSignatures(after)
		if strings.Join(want, "\n") != strings.Join(got, "\n") {
			t.Fatalf("%s：差异不只是重复消失。\n去重期望:\n%s\n实际:\n%s",
				row.ID, strings.Join(want, "\n"), strings.Join(got, "\n"))
		}

		// 865f1255 是这次缺陷的基准样本：100/A 的干净机，账本上却有两行一样的缺口。
		// 去重前是 2 条这件事本身也要断言——否则这份语料某天换了，这条守卫会静默变成空转。
		if strings.HasPrefix(row.ID, "865f1255") {
			seenCleanDuplicate = true
			beforeCount, afterCount := 0, 0
			for _, signature := range orderedGapSignatures(before) {
				if signature == "declaration:UNAVAILABLE:environment.overlayDeviceCodename" {
					beforeCount++
				}
			}
			for _, signature := range orderedGapSignatures(after) {
				if signature == "declaration:UNAVAILABLE:environment.overlayDeviceCodename" {
					afterCount++
				}
			}
			if beforeCount != 2 {
				t.Fatalf("865f1255 去重前有 %d 条 overlayDeviceCodename 缺口，期望 2 条："+
					"语料快照变了，请按新快照核对这条基准样本", beforeCount)
			}
			if afterCount != 1 {
				t.Fatalf("865f1255 去重后仍有 %d 条 overlayDeviceCodename 缺口，期望 1 条", afterCount)
			}
		}
	}
	if !seenCleanDuplicate {
		t.Fatalf("语料里没有 865f1255 那份基准报告：这份快照已经换过，守卫必须重新指名样本")
	}
	if totalAfter > totalBefore {
		t.Fatalf("去重后缺口总数 %d > 去重前 %d：不允许。", totalAfter, totalBefore)
	}
	if shrunk == 0 {
		t.Fatalf("75 份语料里没有任何一份减少缺口——去重根本没生效（期望 6 份）：总数 %d → %d",
			totalBefore, totalAfter)
	}
	t.Logf("语料：%d 份，缺口 %d → %d（%d 份减少）", len(rows), totalBefore, totalAfter, shrunk)
}
