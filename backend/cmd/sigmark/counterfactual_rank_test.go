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
	affected, unaffected, downgraded := 0, 0, 0
	for _, parameter := range doc.Parameters {
		key := parameter.Group + "." + parameter.Key
		result := counterfactualOf(doc, []counterfactualOverride{{Key: key, Value: ""}})
		matters := counterfactualRankRowMatters(result)
		switch {
		case matters:
			affected++
		default:
			// 没影响的还要再分一次：被投影丢弃的行不属于「没有判据在用」。
			if _, isDowngraded := counterfactualRankDowngradeOf(result, key); isDowngraded {
				downgraded++
			} else {
				unaffected++
			}
		}
		if _, ok := inRows[key]; ok != matters {
			t.Fatalf("%s：有影响=%v，但进 Rows=%v", key, matters, ok)
		}
	}
	if affected == 0 {
		t.Fatal("这份夹具应该有至少一行有影响，否则过滤测试什么也没测到")
	}
	if unaffected == 0 {
		t.Fatal("这份夹具应该有至少一行无影响，否则过滤测试什么也没测到")
	}
	// 这份底稿没有内核投影，所以第三桶必须是空的：没有投影凭空报降级，
	// 会让读者去查一件没发生的事（反向判据见 TestCounterfactualRankWithoutProjectionHasNoDowngraded）。
	if downgraded != 0 || len(rank.Downgraded) != 0 {
		t.Fatalf("这份夹具没有投影，降级行应为 0：逐行 %d、结构里 %d", downgraded, len(rank.Downgraded))
	}
	if affected+unaffected+downgraded != tried {
		t.Fatalf("三桶算术不闭合：%d+%d+%d != %d", affected, unaffected, downgraded, tried)
	}

	// Note 必须同时说出「试了几行」和「几行没影响」，两个数字都要对得上。
	if want := "把报告里 " + itoa(tried) + " 行逐行各试一次"; !strings.Contains(rank.Note, want) {
		t.Fatalf("Note 没写试算行数 %d：%s", tried, rank.Note)
	}
	if want := itoa(unaffected) + " 行没影响"; !strings.Contains(rank.Note, want) {
		t.Fatalf("Note 没写无影响行数 %d：%s", unaffected, rank.Note)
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
	// downgraded 同一条契约：空报告里也必须是 [] 而不是 null，否则前端 .length 直接炸。
	if !strings.Contains(string(raw), `"downgraded":[]`) {
		t.Fatalf("JSON 里的 downgraded 不是空数组：%s", raw)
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

// rankProjectedDoc 是一份诚实 Pixel 6 读数，只是内核通道被投影：五组探针的 fd/stat/fs
// 三方身份互相对不上（真实载荷，见 kernel_provenance_test.go 的 realProjectedProvenance）。
//
// 打分入口会先把依赖这几份伪文件的行降级成未读，然后才判。所以对这些行「改成读不到」
// 一定没有任何反应——这正是本文件里那条「两种没反应」的分界线：它没有反应，不是因为
// 没有判据在用它们（cpuParts / cpuCapacity / cmaTotal 都是判据的输入），而是因为这次
// 拿不到可信的值。
func rankProjectedDoc(requestID string) Report {
	values := honestPixel6Evidence()
	values[kernelProvenanceParameter] = realProjectedProvenance
	return Report{
		SchemaVersion:   4,
		RequestID:       requestID,
		CapturedAt:      1754620800000,
		FieldSetVersion: 34,
		Parameters:      scoreFixture(values, nil),
	}
}

// rankDowngradedFixtureKeys 是被这份投影影响到的行，按 Key 升序。
//
// 手写这份清单是**故意**的：它是对被测代码的独立期望（来自 kernelProvenanceDependents
// 与这份 fixture 里实际存在的行），不是把被测函数的输出再抄一遍。抄输出等于什么都没钉。
var rankDowngradedFixtureKeys = []string{
	"cpu.cpuCapacity", "cpu.cpuParts", "memory.cmaTotal", "memory.kernelMemTotal",
}

// 被投影降级的行必须单列一栏，而且**不许**再混进「N 行没影响」。
//
// 旧行为（红）：这四行被 counterfactualRankRowMatters 过滤掉，只计进 Note 的
// 「N 行没影响」。于是这份排行榜对一份内核被换掉的报告说「这四行没有影响」——读者会
// 得出「判据没在看它们」，去补一条本来就在的判据；而真相是判据在用它们，只是打分入口
// 在读之前就把整行丢弃了（H11/H12 在 counterfactual / blindspot 上修的是同一件事，
// 这里是第三个出口）。
//
// 这条测试在修复前**独立跑红**：rank.Downgraded 不存在（编译红），且 Note 里的
// 「没影响」比真实值多出正好这四行（行为红）。
func TestCounterfactualRankListsDowngradedApartFromUnaffected(t *testing.T) {
	doc := rankProjectedDoc("00000000-0000-4000-8000-000000000011")
	rank := counterfactualRankOf(doc)

	// ① 四行必须都在 Downgraded 里、各出现一次、带具体原因，且按 Key 升序。
	got := make([]string, 0, len(rank.Downgraded))
	reasons := map[string]string{}
	for _, row := range rank.Downgraded {
		got = append(got, row.Key)
		reasons[row.Key] = row.Reason
		if row.Reason == "" {
			t.Fatalf("%s 被列为降级却没给理由：读这份响应的人只会知道它「怪」", row.Key)
		}
	}
	if !reflect.DeepEqual(got, rankDowngradedFixtureKeys) {
		t.Fatalf("downgraded = %v，想要 %v", got, rankDowngradedFixtureKeys)
	}
	for _, key := range rankDowngradedFixtureKeys {
		if !strings.Contains(reasons[key], "内核伪文件") || !strings.Contains(reasons[key], "投影") {
			t.Fatalf("%s 的降级理由没有点名伪文件与投影：%q", key, reasons[key])
		}
	}

	// ② 它们一个都不许进 Rows：降级与「有影响」互斥，进了 Rows 就等于说它的改动被判定看见了。
	inRows := map[string]bool{}
	for _, row := range rank.Rows {
		inRows[row.Key] = true
	}
	for _, key := range rankDowngradedFixtureKeys {
		if inRows[key] {
			t.Fatalf("%s 同时进了 Rows 与 downgraded：这两个说法互相排斥", key)
		}
	}

	// ③ 三桶算术必须闭合：有影响 + 真没影响 + 降级 = 试过的行数。
	// 这是「没被数进去的行」不可能出现的硬理由，比任何注释都可靠。
	seen := map[string]bool{}
	affected, unaffected, downgraded := 0, 0, 0
	for _, parameter := range doc.Parameters {
		key := parameter.Group + "." + parameter.Key
		if seen[key] {
			continue
		}
		seen[key] = true
		result := counterfactualOf(doc, []counterfactualOverride{{Key: key, Value: ""}})
		switch {
		case counterfactualRankRowMatters(result):
			affected++
		default:
			if _, isDowngraded := counterfactualRankDowngradeOf(result, key); isDowngraded {
				downgraded++
			} else {
				unaffected++
			}
		}
	}
	tried := len(seen)
	if affected+unaffected+downgraded != tried {
		t.Fatalf("三桶算术不闭合：%d+%d+%d != %d", affected, unaffected, downgraded, tried)
	}
	if downgraded != len(rankDowngradedFixtureKeys) {
		t.Fatalf("这份夹具应有 %d 行降级，实测 %d 行", len(rankDowngradedFixtureKeys), downgraded)
	}
	if got := len(rank.Downgraded); got != downgraded {
		t.Fatalf("rank.Downgraded 有 %d 行，逐行复核是 %d 行", got, downgraded)
	}
	if got := len(rank.Rows); got != affected && affected <= counterfactualRankMaxRows {
		t.Fatalf("rank.Rows 有 %d 行，逐行复核 %d 行有影响", got, affected)
	}

	// ④ Note 里的「没影响」必须是扣掉降级之后的数，且必须把那句话说出来。
	// 这条断言就是修复本身：旧代码印的是 tried-affected，正好多出 downgraded 那么多行。
	if want := itoa(unaffected) + " 行没影响"; !strings.Contains(rank.Note, want) {
		t.Fatalf("Note 没写真实的无影响行数 %d（旧算法会写 %d）：%s",
			unaffected, tried-affected, rank.Note)
	}
	if unaffected == tried-affected {
		t.Fatalf("这份夹具的「没影响」与旧算法相同（都是 %d），这条测试就测不到那四行的去向", unaffected)
	}
	for _, want := range []string{"不是没影响", "拿不到可信的值", "downgraded", itoa(downgraded) + " 行的值在判定之前就被丢弃"} {
		if !strings.Contains(rank.Note, want) {
			t.Fatalf("Note 缺少 %q：%s", want, rank.Note)
		}
	}

	// ⑤ 逐条复核：这几行的试算**确实**不会有任何反应，而且 counterfactualOf 确实把它们
	// 标成 Downgraded。这一条挡住的是「为了让数字好看而往这一栏里塞行」。
	for _, key := range rankDowngradedFixtureKeys {
		result := counterfactualOf(doc, []counterfactualOverride{{Key: key, Value: ""}})
		if counterfactualRankRowMatters(result) {
			t.Fatalf("%s 的试算被判定发现了，它就不该被归为降级", key)
		}
		if len(result.Downgraded) != 1 || result.Downgraded[0] != key {
			t.Fatalf("%s：counterfactualOf 的 Downgraded = %v，想要 [%s]", key, result.Downgraded, key)
		}
		if _, ok := counterfactualRankDowngradeOf(result, key); !ok {
			t.Fatalf("%s 是 Downgraded，但排行榜认不出来：两份口径分叉了", key)
		}
	}

	// ⑥ JSON 形状：downgraded 必须是数组、不是 null；每行两个字段都在。
	raw, err := json.Marshal(rank)
	if err != nil {
		t.Fatalf("序列化失败：%v", err)
	}
	if strings.Contains(string(raw), `"downgraded":null`) {
		t.Fatalf("downgraded 序列化成了 null：%s", raw)
	}
	if !strings.Contains(string(raw), `"reason":`) {
		t.Fatalf("downgraded 没带原因字段：%s", raw)
	}

	// ⑦ 只读：排行榜不许改动入参（降级判定读的是参数表，很容易顺手写回去）。
	if again := counterfactualRankOf(doc); !reflect.DeepEqual(again, rank) {
		t.Fatal("同一份被投影的报告跑两次结果不同：downgraded 的顺序不确定")
	}
}

// 没有投影时不许凭空出现 downgraded 行。
//
// 反过来说的一半同样重要：一个「什么都没被丢弃，却报出 4 行被丢弃」的实现，会让读者
// 去查一条根本没发生的内核投影。这条与上一条一起把那一栏钉成**双向**判据。
func TestCounterfactualRankWithoutProjectionHasNoDowngraded(t *testing.T) {
	rank := counterfactualRankOf(rankFixtureReport("00000000-0000-4000-8000-000000000012", honestPixel6Evidence(), nil))
	if len(rank.Downgraded) != 0 {
		t.Fatalf("这份报告没有内核投影，却报出 %d 行降级：%+v", len(rank.Downgraded), rank.Downgraded)
	}
	if strings.Contains(rank.Note, "downgraded") {
		t.Fatalf("没有降级行时 Note 不许提 downgraded：%s", rank.Note)
	}
	raw, err := json.Marshal(rank)
	if err != nil {
		t.Fatalf("序列化失败：%v", err)
	}
	// 空数组而不是 null：前端直接渲染，null 会让 .length 炸掉。
	if !strings.Contains(string(raw), `"downgraded":[]`) {
		t.Fatalf("没有降级行时 downgraded 不是空数组：%s", raw)
	}
}

// 全部行都被丢弃时，结论句不许说成「一个字段都不承重」。
//
// 这两句话的方向正好相反：前者是「这份报告很干净」，后者是「我们量不到那一处」。
// 一份只带了一条投影证据的报告会让你两种都读得出来，所以必须分开写。
func TestCounterfactualRankAllRowsDowngradedSaysSo(t *testing.T) {
	// 只留被投影的那四行 + 投影证据本身：四行全部降级，剩下 kernelProvenance 一行有影响。
	values := map[string]string{
		kernelProvenanceParameter: realProjectedProvenance,
		"cpu.cpuParts":            "0x41:0xd05×4 / 0x41:0xd0b×2 / 0x41:0xd44×2",
		"cpu.cpuCapacity":         "160/498/1024",
		"memory.cmaTotal":         "652 MiB",
		"memory.kernelMemTotal":   "7.44 GiB",
	}
	doc := Report{SchemaVersion: 4, RequestID: "00000000-0000-4000-8000-000000000013",
		CapturedAt: 1754620800000, FieldSetVersion: 34, Parameters: scoreFixture(values, nil)}
	rank := counterfactualRankOf(doc)

	if len(rank.Downgraded) != len(rankDowngradedFixtureKeys) {
		t.Fatalf("downgraded = %d 行，想要 %d 行：%+v",
			len(rank.Downgraded), len(rankDowngradedFixtureKeys), rank.Downgraded)
	}
	// 这一份里 kernelProvenance 自己有影响（把它删掉，kernel_projection 那条通道就不开口了），
	// 所以 Rows 非空；真正要钉的是「就算 Rows 空了，结论句也得换一种说法」。
	// 直接把行数压到零做不到（投影证据本身必须存在），于是断言两个分支的文案不会互相冒充：
	if strings.Contains(rank.Note, "没有任何单点改动能移动分数") {
		t.Fatalf("Rows 非空却印了「没有任何单点改动能」：%s", rank.Note)
	}
	if !strings.Contains(rank.Note, "不是没影响") {
		t.Fatalf("Note 没把那四行的性质说清：%s", rank.Note)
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
