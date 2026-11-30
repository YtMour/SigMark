package main

// 报告对比的测试。全部围绕「读者会不会读错」这一个问题写：
// 行分类会不会把「通道被关掉」说成「值变了」、可比性说明有没有给出结论、
// 判定相关性会不会把不影响分数的通道也算进去。

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// ---------------------------------------------------------------------------
// 行分类
// ---------------------------------------------------------------------------

func TestCompareKindClassifiesEveryRowShape(t *testing.T) {
	value := func(text string) *string { copied := text; return &copied }
	available := func(text string) compareChannel {
		return compareChannel{Status: "AVAILABLE", Value: value(text)}
	}
	cases := []struct {
		name string
		a, b compareChannel
		want string
	}{
		{"两侧都同值", available("100"), available("100"), compareKindSame},
		{"两侧都不同值", available("100"), available("200"), compareKindChanged},
		{"只在 A 侧", available("100"), compareChannel{Status: romStatusNotArchived}, compareKindOnlyA},
		{"只在 B 侧", compareChannel{Status: romStatusNotArchived}, available("100"), compareKindOnlyB},
		// 两侧都「没归档」的情况在真实数据里会出现在同一个字段集被裁掉之后，
		// 它既不是 onlyA 也不是 onlyB，必须落回 same，否则两侧的缺失会被当成一次变化。
		{"两侧都没归档", compareChannel{Status: romStatusNotArchived}, compareChannel{Status: romStatusNotArchived}, compareKindSame},
		{"状态从可用变被拒", available("100"), compareChannel{Status: "RESTRICTED"}, compareKindStatusChanged},
		{"状态从被拒变可用", compareChannel{Status: "RESTRICTED"}, available("100"), compareKindStatusChanged},
		{"两侧都被拒但状态不同", compareChannel{Status: "RESTRICTED"}, compareChannel{Status: "UNAVAILABLE"}, compareKindStatusChanged},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := compareKindOf(tc.a, tc.b); got != tc.want {
				t.Fatalf("kind=%q，想要 %q", got, tc.want)
			}
		})
	}
}

// 这条是整份对比最容易被读错的规则：一个通道从 AVAILABLE 变 RESTRICTED 时，
// 它的值也确实「变了」（有值 → 没值）。如果判成 changed，读者会以为
// 「这个读数波动了」，而真相是「系统把这扇门关上了」。
func TestCompareKindPrefersStatusOverValue(t *testing.T) {
	before := compareChannel{Status: "AVAILABLE", Value: strPtr("160/498/1024")}
	after := compareChannel{Status: "RESTRICTED", Value: strPtr("325/828/1024")}
	if kind := compareKindOf(before, after); kind != compareKindStatusChanged {
		t.Fatalf("状态翻转且值也变了，kind 必须是 %q，实得 %q", compareKindStatusChanged, kind)
	}
}

func TestCompareParametersKeepsLastDuplicateAndSorts(t *testing.T) {
	left := []Parameter{
		romTestParam("system", "model", "AVAILABLE", "SM-S911B", "Build.MODEL"),
		romTestParam("cpu", "cpuParts", "AVAILABLE", "0xd05", "cpuinfo"),
		// 重复 key：与参数读取器一致，取最后一行。
		romTestParam("system", "model", "AVAILABLE", "Pixel 6", "Build.MODEL"),
	}
	right := []Parameter{
		romTestParam("cpu", "cpuParts", "AVAILABLE", "0xd05", "cpuinfo"),
		romTestParam("system", "model", "AVAILABLE", "Pixel 6", "Build.MODEL"),
	}
	entries := compareParameters(left, right)
	if len(entries) != 2 {
		t.Fatalf("去重后应有 2 行，实得 %d：%+v", len(entries), entries)
	}
	// 组顺序按 dossierGroups：system 在 cpu 之前。
	if entries[0].Key != "system.model" || entries[1].Key != "cpu.cpuParts" {
		t.Fatalf("排序不符合归档显示顺序：%s, %s", entries[0].Key, entries[1].Key)
	}
	for _, entry := range entries {
		if entry.Kind != compareKindSame {
			t.Fatalf("%s 取最后一行后应判 same，实得 %q（值 %v / %v）",
				entry.Key, entry.Kind, entry.A.Value, entry.B.Value)
		}
	}
}

// cpu.cpuInfo / cpu.cpufreqTable 是几 KB 的清单，末尾换行是节点的排版细节。
// 把它判成变化，会把真正的变化埋进噪声里。
func TestCompareIgnoresTrailingWhitespaceOnly(t *testing.T) {
	left := []Parameter{romTestParam("cpu", "cpuInfo", "AVAILABLE", "processor : 0\nBogoMIPS : 38.40\n", "ProcCpuinfo")}
	right := []Parameter{romTestParam("cpu", "cpuInfo", "AVAILABLE", "processor : 0\nBogoMIPS : 38.40", "ProcCpuinfo")}
	entries := compareParameters(left, right)
	if len(entries) != 1 || entries[0].Kind != compareKindSame {
		t.Fatalf("只有首尾空白不同应判 same，实得 %+v", entries)
	}
	// 但中间的内容变了必须判 changed，否则这条规则会把真实改动一起吃掉。
	right[0].Value = strPtr("processor : 0\nBogoMIPS : 38.41")
	if kind := compareParameters(left, right)[0].Kind; kind != compareKindChanged {
		t.Fatalf("中间内容变了应判 changed，实得 %q", kind)
	}
}

func TestCompareTotalsCountEveryEntry(t *testing.T) {
	entries := []compareEntry{
		{Key: "a", Kind: compareKindSame}, {Key: "b", Kind: compareKindSame},
		{Key: "c", Kind: compareKindChanged}, {Key: "d", Kind: compareKindOnlyA},
		{Key: "e", Kind: compareKindOnlyB}, {Key: "f", Kind: compareKindStatusChanged},
	}
	totals := compareTotalsOf(entries)
	if totals.Total != len(entries) || totals.Same != 2 || totals.Changed != 1 ||
		totals.OnlyA != 1 || totals.OnlyB != 1 || totals.StatusChanged != 1 {
		t.Fatalf("计数不对：%+v", totals)
	}
	if sum := totals.Same + totals.Changed + totals.OnlyA + totals.OnlyB + totals.StatusChanged; sum != totals.Total {
		t.Fatalf("各分类之和 %d ≠ total %d：必有一类被漏数", sum, totals.Total)
	}
}

// ---------------------------------------------------------------------------
// 判定相关性
// ---------------------------------------------------------------------------

func TestJudgmentInputKeysCoverDirectChannelsAndNotOthers(t *testing.T) {
	judged := judgmentInputKeys(nil)
	for _, key := range scoreDirectChannels {
		if !judged[key] {
			t.Fatalf("score.go 直接读取的 %s 必须算判定输入", key)
		}
	}
	// 一条与判定无关的通道不能混进来：否则「判定输入没变」这个结论会被稀释。
	for _, key := range []string{"display.screenInches", "battery.level", "media.codecs"} {
		if judged[key] {
			t.Fatalf("%s 不参与判定，却出现在判定输入集合里", key)
		}
	}
}

func TestCompareScoringRelevantSkipsUnjudgedChanges(t *testing.T) {
	judged := judgmentInputKeys(nil)
	onlyUnjudged := []compareEntry{
		{Group: "display", Key: "display.screenInches", Kind: compareKindChanged},
		{Group: "battery", Key: "battery.level", Kind: compareKindChanged},
	}
	if got := compareScoringRelevant(onlyUnjudged, judged); len(got) != 0 {
		t.Fatalf("只改了不参与判定的通道，scoringRelevant 必须为空，实得 %v", got)
	}
	mixed := append(onlyUnjudged, compareEntry{Group: "system", Key: "system.board", Kind: compareKindChanged})
	got := compareScoringRelevant(mixed, judged)
	if len(got) != 1 || got[0] != "system.board" {
		t.Fatalf("只有 system.board 该被列出，实得 %v", got)
	}
	// same 行永远不进列表：它没有变化，列出来只会让读者去核对一件没发生的事。
	same := []compareEntry{{Group: "system", Key: "system.board", Kind: compareKindSame}}
	if got := compareScoringRelevant(same, judged); len(got) != 0 {
		t.Fatalf("same 行不该列出，实得 %v", got)
	}
}

// ---------------------------------------------------------------------------
// 结论
// ---------------------------------------------------------------------------

func TestCompareVerdictHasExactlyThreeBranches(t *testing.T) {
	if got := compareVerdict(false, nil); got != compareVerdictDifferentAssets {
		t.Fatalf("不可比必须直说「不能归因于 ROM 改动」，实得 %q", got)
	}
	if got := compareVerdict(true, nil); got != compareVerdictNoJudgedChange {
		t.Fatalf("可比且无判定变化，实得 %q", got)
	}
	changed := []compareEntry{{
		Group: "cpu", Key: "cpu.cpuCapacity", Kind: compareKindChanged,
		A: compareChannel{Status: "AVAILABLE", Value: strPtr("160/498/1024")},
		B: compareChannel{Status: "AVAILABLE", Value: strPtr("325/828/1024")},
	}}
	got := compareVerdict(true, changed)
	if !strings.Contains(got, "cpu.cpuCapacity") || !strings.Contains(got, "160/498/1024") || !strings.Contains(got, "325/828/1024") {
		t.Fatalf("有判定变化时必须点名通道与方向，实得 %q", got)
	}
	// 通道很多时只点名前几条，但必须说清还有多少条——否则读者会以为这就是全部。
	many := make([]compareEntry, 0, 8)
	for i := 0; i < 8; i++ {
		many = append(many, compareEntry{
			Key: "system.channel" + string(rune('a'+i)), Kind: compareKindChanged,
			A: compareChannel{Status: "AVAILABLE", Value: strPtr("old")},
			B: compareChannel{Status: "AVAILABLE", Value: strPtr("new")},
		})
	}
	if got := compareVerdict(true, many); !strings.Contains(got, "另有 4 条") {
		t.Fatalf("被截断的变化必须报出剩余条数，实得 %q", got)
	}
}

// ---------------------------------------------------------------------------
// 可比性
// ---------------------------------------------------------------------------

func compareTestSide(id, asset string, fieldSet int, build string, capturedAt int64) compareInput {
	side := compareInput{ID: id}
	if asset != "" {
		side.AssetID = strPtr(asset)
	}
	side.Report = romTestReport(fieldSet,
		romTestParam("system", "buildId", "AVAILABLE", build, "Build.ID"),
	)
	side.Report.CapturedAt = capturedAt
	return side
}

func TestCompareComparabilityDifferentAssetsIsNotAROMEffect(t *testing.T) {
	notes := func(a, b compareInput) (bool, []string) { return compareComparability(a, b) }
	comparable, list := notes(
		compareTestSide("r1", "asset-a", 29, "UP1A.231005.007", 1000),
		compareTestSide("r2", "asset-b", 29, "UP1A.231005.007", 2000),
	)
	if comparable {
		t.Fatal("资产不同时必须判不可比")
	}
	joined := strings.Join(list, "\n")
	if !strings.Contains(joined, "资产编号不同") || !strings.Contains(joined, "不能归因于 ROM 改动") {
		t.Fatalf("必须说明「所以这份对比能得出什么」：%s", joined)
	}
}

func TestCompareComparabilitySameAssetSameBuildIsReadable(t *testing.T) {
	comparable, list := compareComparability(
		compareTestSide("r1", "asset-a", 29, "UP1A.231005.007", 1000),
		compareTestSide("r2", "asset-a", 29, "UP1A.231005.007", 2000),
	)
	if !comparable {
		t.Fatalf("资产/字段集/构建号都一致应判可比：%v", list)
	}
	if !strings.Contains(strings.Join(list, "\n"), "可以直接读成这台机器的「改动前 / 改动后」") {
		t.Fatalf("可比时必须给出「所以可以这么读」的结论：%v", list)
	}
}

func TestCompareComparabilityFieldSetAndBuildAndOrder(t *testing.T) {
	// 字段集不同：分差不能读成 ROM 效果。
	_, list := compareComparability(
		compareTestSide("r1", "asset-a", 25, "UP1A.231005.007", 1000),
		compareTestSide("r2", "asset-a", 29, "UP1A.231005.007", 2000),
	)
	if !strings.Contains(strings.Join(list, "\n"), "字段集不同（A v25 / B v29）") {
		t.Fatalf("字段集不同必须点名版本：%v", list)
	}

	// 构建号不同：这是两个 ROM 版本，差异要归因到换版本。
	_, list = compareComparability(
		compareTestSide("r1", "asset-a", 29, "UP1A.231005.007", 1000),
		compareTestSide("r2", "asset-a", 29, "UP1A.231005.008", 2000),
	)
	if !strings.Contains(strings.Join(list, "\n"), "构建号不同") {
		t.Fatalf("构建号不同必须说明：%v", list)
	}

	// 采样时间反了：这是线上真实发生过的情况（先采的后上传）。
	_, list = compareComparability(
		compareTestSide("r1", "asset-a", 29, "UP1A.231005.007", 99000),
		compareTestSide("r2", "asset-a", 29, "UP1A.231005.007", 1000),
	)
	if !strings.Contains(strings.Join(list, "\n"), "B 的采样时间早于 A") {
		t.Fatalf("方向反了必须说「方向是反的」：%v", list)
	}

	// 没有资产编号：不能假装是同一台机器。
	comparable, list := compareComparability(
		compareTestSide("", "", 29, "UP1A.231005.007", 1000),
		compareTestSide("", "", 29, "UP1A.231005.007", 2000),
	)
	if !comparable {
		t.Fatal("没有资产编号不等于不可比，只是无法证明同一台机器")
	}
	if !strings.Contains(strings.Join(list, "\n"), "无法证明两份来自同一台机器") {
		t.Fatalf("缺资产编号必须说清限制：%v", list)
	}
}

// ---------------------------------------------------------------------------
// 整份文档
// ---------------------------------------------------------------------------

func TestBuildReportCompareWiresEverything(t *testing.T) {
	left := compareInput{ID: "r1", AssetID: strPtr("asset-a")}
	left.Report = romTestReport(29,
		romTestParam("system", "buildId", "AVAILABLE", "UP1A.231005.007", "Build.ID"),
		romTestParam("system", "board", "AVAILABLE", "kalama", "Build.BOARD"),
		romTestParam("cpu", "cpuParts", "AVAILABLE", "0xd05+0xd0b+0xd44", "cpuinfo"),
	)
	right := compareInput{ID: "r2", AssetID: strPtr("asset-a")}
	right.Report = romTestReport(29,
		romTestParam("system", "buildId", "AVAILABLE", "UP1A.231005.007", "Build.ID"),
		romTestParam("system", "board", "AVAILABLE", "kalama", "Build.BOARD"),
		romTestParam("cpu", "cpuParts", "RESTRICTED", "", "cpuinfo"),
	)
	document := buildReportCompare(left, right)
	if document.Version != reportCompareVersion {
		t.Fatalf("文档版本 %q", document.Version)
	}
	// system.board 是判定输入；cpu.cpuParts 的 part 集合也进 profileSignals 的证据行。
	if len(document.ScoringRelevant) == 0 {
		t.Fatal("cpu.cpuParts 被系统拒读属于判定相关变化，scoringRelevant 不能为空")
	}
	found := false
	for _, key := range document.ScoringRelevant {
		if key == "cpu.cpuParts" {
			found = true
		}
	}
	if !found {
		t.Fatalf("cpu.cpuParts 必须出现在 scoringRelevant 里，实得 %v", document.ScoringRelevant)
	}
	if document.Totals.Total != 3 || document.Totals.Same != 2 || document.Totals.StatusChanged != 1 {
		t.Fatalf("计数不对：%+v", document.Totals)
	}
	if document.Score.A.Version != scoreVersion || document.Score.B.Version != scoreVersion {
		t.Fatalf("对比里的分数版本必须与被测报告一致：%q / %q", document.Score.A.Version, document.Score.B.Version)
	}
	if !document.FieldSet.Same || document.FieldSet.A != 29 {
		t.Fatalf("字段集信息不对：%+v", document.FieldSet)
	}
	if len(document.ChannelDiff) == 0 || document.ChannelDiff[0].Group != "system" {
		t.Fatalf("分组顺序必须从 system 开始：%+v", document.ChannelDiff)
	}
}

// ---------------------------------------------------------------------------
// 接口
// ---------------------------------------------------------------------------

func TestCompareReportsRejectsBadArguments(t *testing.T) {
	router := (server{token: "test-token"}).routes()
	id := "3f2a1b4c-5d6e-4f70-8123-9abcdef01234"
	cases := []struct {
		query string
		code  int
	}{
		{"", 400},                 // 缺 with：是调用方没给参数，不是报告不存在
		{"?with=not-a-uuid", 400}, // 给了但不是 id
		{"?with=" + strings.Repeat("a", 20), 400}, // 长度不对
	}
	for _, tc := range cases {
		req := httptest.NewRequest("GET", "/api/admin/reports/"+id+"/compare"+tc.query, nil)
		req.Header.Set("Authorization", "Bearer test-token")
		req.Header.Set("X-SigMark-Admin", "1")
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, req)
		if recorder.Code != tc.code {
			t.Fatalf("query=%q：状态码 %d，想要 %d（%s）", tc.query, recorder.Code, tc.code, recorder.Body.String())
		}
	}
}

func TestCompareReportsRequiresAdminToken(t *testing.T) {
	router := (server{token: "test-token"}).routes()
	req := httptest.NewRequest("GET", "/api/admin/reports/3f2a1b4c-5d6e-4f70-8123-9abcdef01234/compare?with=x", nil)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, req)
	if recorder.Code != 401 {
		t.Fatalf("没有令牌必须 401，实得 %d", recorder.Code)
	}
}

// ---------------------------------------------------------------------------
// CLI
// ---------------------------------------------------------------------------

func romDiffWrite(t *testing.T, name string, payload any) string {
	t.Helper()
	data, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("序列化 %s：%v", name, err)
	}
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatalf("写入 %s：%v", name, err)
	}
	return path
}

func TestROMDiffReadsBothInputShapes(t *testing.T) {
	older := romTestReport(29,
		romTestParam("system", "board", "AVAILABLE", "kalama", "Build.BOARD"),
		romTestParam("cpu", "cpuCapacity", "AVAILABLE", "160/498/1024", "cpuCapacity"),
	)
	newer := romTestReport(29,
		romTestParam("system", "board", "AVAILABLE", "kalama", "Build.BOARD"),
		romTestParam("cpu", "cpuCapacity", "AVAILABLE", "325/828/1024", "cpuCapacity"),
	)
	for _, shape := range []string{"contract", "detail"} {
		var leftPayload, rightPayload any
		if shape == "contract" {
			leftPayload, rightPayload = older, newer
		} else {
			// 后台详情形状：外面包一层 report，assetId 在信封上。
			leftPayload = map[string]any{"id": "r1", "assetId": "asset-a", "report": older}
			rightPayload = map[string]any{"id": "r2", "assetId": "asset-a", "report": newer}
		}
		left := romDiffWrite(t, "old-"+shape+".json", leftPayload)
		right := romDiffWrite(t, "new-"+shape+".json", rightPayload)
		var stdout, stderr bytes.Buffer
		code := runROMDiff([]string{left, right}, strings.NewReader(""), &stdout, &stderr)
		if code != romCheckExitOK {
			t.Fatalf("%s 形状：退出码 %d，stderr=%s", shape, code, stderr.String())
		}
		if !strings.Contains(stdout.String(), "cpu.cpuCapacity") {
			t.Fatalf("%s 形状：输出里没有点名变化的通道：%s", shape, stdout.String())
		}
	}
}

func TestROMDiffDetailShapeDetectsDifferentAssets(t *testing.T) {
	report := romTestReport(29, romTestParam("system", "board", "AVAILABLE", "kalama", "Build.BOARD"))
	left := romDiffWrite(t, "a.json", map[string]any{"id": "r1", "assetId": "asset-a", "report": report})
	right := romDiffWrite(t, "b.json", map[string]any{"id": "r2", "assetId": "asset-b", "report": report})
	var stdout, stderr bytes.Buffer
	if code := runROMDiff([]string{left, right}, strings.NewReader(""), &stdout, &stderr); code != romCheckExitOK {
		t.Fatalf("退出码 %d，stderr=%s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "不能归因于 ROM 改动") {
		t.Fatalf("不同资产必须直说不能归因：%s", stdout.String())
	}
}

func TestROMDiffUsageAndInputErrors(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := runROMDiff([]string{"only-one.json"}, strings.NewReader(""), &stdout, &stderr); code != romCheckExitUsage {
		t.Fatalf("参数不足应退 %d，实得 %d", romCheckExitUsage, code)
	}
	bogus := filepath.Join(t.TempDir(), "bogus.json")
	if err := os.WriteFile(bogus, []byte(`{"hello":"world"}`), 0o600); err != nil {
		t.Fatalf("写入：%v", err)
	}
	var out2, err2 bytes.Buffer
	if code := runROMDiff([]string{bogus, bogus}, strings.NewReader(""), &out2, &err2); code != romCheckExitInput {
		t.Fatalf("不是报告应退 %d，实得 %d", romCheckExitInput, code)
	}
	// 缺文件也必须是「输入不是报告」而不是崩掉。
	var out3, err3 bytes.Buffer
	missing := filepath.Join(t.TempDir(), "nope.json")
	if code := runROMDiff([]string{missing, bogus}, strings.NewReader(""), &out3, &err3); code != romCheckExitInput {
		t.Fatalf("读不到文件应退 %d，实得 %d", romCheckExitInput, code)
	}
}

func TestROMDiffReadsOlderSideFromStdin(t *testing.T) {
	older := romTestReport(29, romTestParam("cpu", "cpuCapacity", "AVAILABLE", "160/498/1024", "cpuCapacity"))
	newer := romTestReport(29, romTestParam("cpu", "cpuCapacity", "AVAILABLE", "325/828/1024", "cpuCapacity"))
	payload, err := json.Marshal(older)
	if err != nil {
		t.Fatalf("序列化：%v", err)
	}
	right := romDiffWrite(t, "new.json", newer)
	var stdout, stderr bytes.Buffer
	code := runROMDiff([]string{"-", right}, bytes.NewReader(payload), &stdout, &stderr)
	if code != romCheckExitOK {
		t.Fatalf("从 stdin 读旧报告：退出码 %d，stderr=%s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "stdin") {
		t.Fatalf("输出应写明旧报告来自 stdin：%s", stdout.String())
	}
}

var _ = http.StatusOK
