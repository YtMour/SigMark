package main

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

// rankFixtureReport 把一份真实归档读数包成 Report。
//
// FieldSetVersion 必须显式给：字段集 0 会触发 verdictWithheld，整份报告变成「没有
// 结论」，于是每一行的 ValueDelta 都是 0、Rows 恒空——那种测试会绿，但它证明的是
// 「空排行榜不 panic」，不是「排序对不对」。这里统一用当前字段集。
func rankFixtureReport(requestID string, values, statuses map[string]string) Report {
	return Report{
		SchemaVersion:   4,
		RequestID:       requestID,
		CapturedAt:      1754620800000,
		FieldSetVersion: latestFieldSet,
		Parameters:      scoreFixture(values, statuses),
	}
}

// rankDeepCopyParameters 深拷参数行，用来验证排行榜没动入参。
//
// 浅拷不够：applyCounterfactualOverrides 替换的是 Value 指针本身，浅拷只能发现
// 「行被删了」，发现不了「指针被改了」——而后者才是真实会发生的越界。
func rankDeepCopyParameters(parameters []Parameter) []Parameter {
	out := make([]Parameter, len(parameters))
	for i, parameter := range parameters {
		out[i] = parameter
		if parameter.Value != nil {
			value := *parameter.Value
			out[i].Value = &value
		}
		if parameter.Errno != nil {
			errno := *parameter.Errno
			out[i].Errno = &errno
		}
	}
	return out
}

// 幂等：同一份报告跑两次，结果必须逐字段相同，且原报告一个字都不能变。
//
// 这不是形式主义。排行榜内部有一次 map（trialBands）和一次依赖遍历顺序的排序风险：
// 只要任何一处让同分行的先后取决于 map 顺序，两次调用就会给出不同的榜首，
// 而前端会把它读成「判定在抖」。
func TestCounterfactualRankIsIdempotent(t *testing.T) {
	pixelValues, pixelStatus := pixel6Evidence()
	cases := []struct {
		name string
		doc  Report
	}{
		{"honest-pixel6", rankFixtureReport("00000000-0000-4000-8000-00000000000a", honestPixel6Evidence(), nil)},
		{"disguised-pixel6", rankFixtureReport("00000000-0000-4000-8000-00000000000b", pixelValues, pixelStatus)},
	}
	for _, c := range cases {
		before := rankDeepCopyParameters(c.doc.Parameters)
		first := counterfactualRankOf(c.doc)
		second := counterfactualRankOf(c.doc)
		if !reflect.DeepEqual(first, second) {
			t.Fatalf("%s：同一份报告跑两次结果不同\nfirst=%+v\nsecond=%+v", c.name, first, second)
		}
		if !reflect.DeepEqual(before, c.doc.Parameters) {
			t.Fatalf("%s：排行榜改动了原报告的参数行", c.name)
		}
	}
}

// 排序规则：跨档优先 → ValueDelta 升序 → Key 升序。
//
// 直接钉比较器而不是钉某份报告的行顺序：报告内容是活的（判据一改，谁有影响就变），
// 但「第一名凭什么排在第二名前面」是产品口径，不该跟着判定链一起漂。
func TestCounterfactualRankSortsByBandThenDeltaThenKey(t *testing.T) {
	rows := []counterfactualRankRow{
		{Key: "system.b", ValueDelta: 0},
		{Key: "system.c", ValueDelta: -12},
		{Key: "system.a", ValueDelta: -12},
		{Key: "system.d", ValueDelta: 0, BandChanged: true},
		{Key: "system.e", ValueDelta: -3, BandChanged: true},
		{Key: "system.f", ValueDelta: 7},
	}
	counterfactualRankSort(rows)

	want := []string{
		"system.e", // 跨档优先，即使它只掉 3 分
		"system.d", // 也跨档，但分数没动，排在同为跨档的 e 之后
		"system.a", // 同分按 Key 升序
		"system.c",
		"system.b", // 分数没动
		"system.f", // 涨分的排最后（负得更少 = 更靠后）
	}
	got := make([]string, 0, len(rows))
	for _, row := range rows {
		got = append(got, row.Key)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("排序结果 = %v，想要 %v", got, want)
	}

	// 全量输出也必须满足同一条比较器：任何一次改动若绕开 counterfactualRankSort，
	// 这条断言会立刻发现（而不是等前端发现榜首忽上忽下）。
	rank := counterfactualRankOf(rankFixtureReport("00000000-0000-4000-8000-00000000000c", honestPixel6Evidence(), nil))
	for i := 1; i < len(rank.Rows); i++ {
		prev, cur := rank.Rows[i-1], rank.Rows[i]
		if prev.BandChanged != cur.BandChanged {
			if !prev.BandChanged {
				t.Fatalf("第 %d 行 %s 未跨档却排在跨档的 %s 前面", i, prev.Key, cur.Key)
			}
			continue
		}
		if prev.ValueDelta != cur.ValueDelta {
			if prev.ValueDelta > cur.ValueDelta {
				t.Fatalf("第 %d 行 %s(%d) 排在 %s(%d) 前面，但分掉得更少",
					i, prev.Key, prev.ValueDelta, cur.Key, cur.ValueDelta)
			}
			continue
		}
		if prev.Key > cur.Key {
			t.Fatalf("第 %d 行 %s 与 %s 同分同档却未按 Key 升序", i, prev.Key, cur.Key)
		}
	}
}

// 无影响的行被过滤，且计数如实写进 Note。
//
// 造数据的方式是「加两行本来就读不到的字段」：它们已经被记成 UNAVAILABLE，再改成
// 读不到就是原样——这正是真实报告里绝大多数行的形状（采集失败的通道一大把），
// 所以这条测试守的是最常见的那条路径，不是边角。
func TestCounterfactualRankFiltersRowsWithoutEffect(t *testing.T) {
	// 底稿用真实归档读数：一份只有四五个字段的报告什么判据都撑不起来，全行无影响，
	// 那样的夹具只能证明「过滤把一切都滤掉了」，证明不了「该留的留下了」。
	values := honestPixel6Evidence()
	// 这两行永远读不到：把它们改成读不到，等于什么都没改。这条是硬保证，不是巧合——
	// 状态已经是 UNAVAILABLE，覆盖写进去的还是 UNAVAILABLE，参数表逐字相同。
	statuses := map[string]string{
		"display.fontScale": "UNAVAILABLE",
		"battery.voltage":   "UNAVAILABLE",
	}
	doc := rankFixtureReport("00000000-0000-4000-8000-00000000000d", values, statuses)
	rank := counterfactualRankOf(doc)

	tried := len(doc.Parameters)
	if tried != len(values)+len(statuses) {
		t.Fatalf("试算行数 = %d，想要 %d", tried, len(values)+len(statuses))
	}

	// 逐行重算：进了 Rows 的必须有影响，没进 Rows 的必须没影响。
	// 这条双向断言才是「过滤正确」的定义；只查「某一行不在 Rows 里」会把
	// 「整个过滤逻辑被删掉」也判成通过。
	inRows := make(map[string]counterfactualRankRow, len(rank.Rows))
	for _, row := range rank.Rows {
		inRows[row.Key] = row
	}
	affected := 0
	for _, parameter := range doc.Parameters {
		key := parameter.Group + "." + parameter.Key
		result := counterfactualOf(doc, []counterfactualOverride{{Key: key, Value: ""}})
		matters := counterfactualRankRowMatters(result)
		if matters {
			affected++
		}
		if _, ok := inRows[key]; ok != matters {
			t.Fatalf("%s：有影响=%v，但进 Rows=%v", key, matters, ok)
		}
	}
	if affected == 0 {
		t.Fatal("这份夹具应该有至少一行有影响，否则过滤测试什么也没测到")
	}
	if affected == tried {
		t.Fatal("这份夹具应该有至少一行无影响，否则过滤测试什么也没测到")
	}

	// Note 必须同时说出「试了几行」和「几行没影响」，两个数字都要对得上。
	if want := "把报告里 " + itoa(tried) + " 行逐行各试一次"; !strings.Contains(rank.Note, want) {
		t.Fatalf("Note 没写试算行数 %d：%s", tried, rank.Note)
	}
	if want := itoa(tried-affected) + " 行没影响"; !strings.Contains(rank.Note, want) {
		t.Fatalf("Note 没写无影响行数 %d：%s", tried-affected, rank.Note)
	}
	if len(rank.Rows) > counterfactualRankMaxRows {
		t.Fatalf("Rows 有 %d 行，超过上限 %d", len(rank.Rows), counterfactualRankMaxRows)
	}
}

// 空报告不 panic，且 Rows 必须是 [] 而不是 null。
//
// 前端拿到的如果是 null，`rows.map(...)` 会直接炸；契约里 Rows 是数组，
// 所以这条断言钉的是 JSON 形状，不是 Go 的零值。
func TestCounterfactualRankEmptyReport(t *testing.T) {
	rank := counterfactualRankOf(Report{})
	if rank.Schema != counterfactualRankSchema {
		t.Fatalf("Schema = %q，想要 %q", rank.Schema, counterfactualRankSchema)
	}
	if rank.Rows == nil {
		t.Fatal("Rows 是 nil，JSON 会输出 null")
	}
	if len(rank.Rows) != 0 {
		t.Fatalf("空报告给出了 %d 行", len(rank.Rows))
	}
	if rank.Note == "" {
		t.Fatal("空报告没有 Note")
	}
	raw, err := json.Marshal(rank)
	if err != nil {
		t.Fatalf("序列化失败：%v", err)
	}
	if !strings.Contains(string(raw), `"rows":[]`) {
		t.Fatalf("JSON 里的 rows 不是空数组：%s", raw)
	}

	// 参数全是读不到的行也一样：不 panic、Rows 为空、Note 说清「没有一行有影响」。
	doc := rankFixtureReport("00000000-0000-4000-8000-00000000000e", nil,
		map[string]string{"system.device": "UNAVAILABLE"})
	rank = counterfactualRankOf(doc)
	if len(rank.Rows) != 0 {
		t.Fatalf("全不可读的报告给出了 %d 行", len(rank.Rows))
	}
	if !strings.Contains(rank.Note, "没有任何单点改动能") {
		t.Fatalf("全不可读的 Note 没说清结论：%s", rank.Note)
	}
}

// 上限 40 行：截断逻辑单独测，因为真实报告里凑不出 40 行以上「删掉就动判定」的字段，
// 靠造数据去覆盖它只会造出一份谁都不信的假报告。
func TestCounterfactualRankLimitCapsRows(t *testing.T) {
	rows := make([]counterfactualRankRow, 0, counterfactualRankMaxRows+5)
	for i := 0; i < counterfactualRankMaxRows+5; i++ {
		rows = append(rows, counterfactualRankRow{Key: "system.f" + itoa(i), ValueDelta: -i})
	}
	limited := counterfactualRankLimit(rows)
	if len(limited) != counterfactualRankMaxRows {
		t.Fatalf("截断后 %d 行，想要 %d", len(limited), counterfactualRankMaxRows)
	}
	if limited[0].Key != rows[0].Key {
		t.Fatal("截断动了顺序：它只该砍尾巴")
	}
	if len(counterfactualRankLimit(rows[:3])) != 3 {
		t.Fatal("不足上限时不该被改动")
	}
}

// 实测：拿两份真实归档读数跑一遍排行榜——一份诚实 Pixel 6（报告 5a03dfbc 的字段值），
// 一份伪装机（corot 镜像套 oriole overlay 却声明 Dimensity 9200+）。
//
// 只钉结构与口径一致，不钉具体名次——名次会跟着判据走，钉住它等于每改一条判据都要
// 重写一份「期望榜首」，最后所有人都会去更新期望值，而不是去想判据改对没有。
//
// 两份都要跑，因为它们是两种形状：诚实机上一个字段都动不了分（ValueDelta 恒 0，
// 排行榜靠「跨档」分先后），伪装机上才有非零的 ValueDelta。只测一种，另一半的
// 排序分支就没人走。
func TestCounterfactualRankOnArchivedReports(t *testing.T) {
	pixelValues, pixelStatus := pixel6Evidence()
	cases := []struct {
		name string
		doc  Report
	}{
		{"honest-pixel6", rankFixtureReport("00000000-0000-4000-8000-00000000000f", honestPixel6Evidence(), nil)},
		{"disguised-pixel6", rankFixtureReport("00000000-0000-4000-8000-000000000010", pixelValues, pixelStatus)},
	}
	for _, c := range cases {
		rank := counterfactualRankOf(c.doc)
		base := scoreReportDocument(c.doc)
		if !reflect.DeepEqual(rank.BaseValue, base.Value) || rank.BaseBand != base.Band {
			t.Fatalf("%s：基准 (%v/%s) 与 scoreReportDocument (%v/%s) 不同口径", c.name,
				derefScore(rank.BaseValue), rank.BaseBand, derefScore(base.Value), base.Band)
		}
		if rank.ReportID != c.doc.RequestID {
			t.Fatalf("%s：ReportID = %q，想要 %q", c.name, rank.ReportID, c.doc.RequestID)
		}
		if rank.Note == "" {
			t.Fatalf("%s：Note 为空", c.name)
		}
		// 每一行都必须「有影响」，否则过滤没生效。
		for _, row := range rank.Rows {
			if !counterfactualRankRowMatters(counterfactualResult{
				ValueDelta: row.ValueDelta, BandChanged: row.BandChanged,
				AddedCodes: row.AddedCodes, RemovedCodes: row.RemovedCodes,
			}) {
				t.Fatalf("%s：%s 没有影响却进了 Rows", c.name, row.Key)
			}
		}
		// 扣分码必须是数组：前端直接渲染，null 会让 .length 直接炸。
		raw, err := json.Marshal(rank)
		if err != nil {
			t.Fatalf("%s：序列化失败：%v", c.name, err)
		}
		if strings.Contains(string(raw), `"addedCodes":null`) || strings.Contains(string(raw), `"removedCodes":null`) {
			t.Fatalf("%s：扣分码字段出现了 null：%s", c.name, raw)
		}

		t.Logf("%s：基准 %v/%s，试了 %d 行，有影响 %d 行", c.name,
			derefScore(rank.BaseValue), rank.BaseBand, len(c.doc.Parameters), len(rank.Rows))
		for i, row := range rank.Rows {
			if i >= 3 {
				break
			}
			t.Logf("  #%d %s delta=%d bandChanged=%v +%v -%v", i+1, row.Key, row.ValueDelta,
				row.BandChanged, row.AddedCodes, row.RemovedCodes)
		}
		t.Logf("  Note: %s", rank.Note)
	}
}
