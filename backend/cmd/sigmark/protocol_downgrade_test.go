package main

// 字段级降级的三条边界，外加一条**真实语料**的护栏。
//
// 这个文件的重心不是「降级能工作」，而是**它不会在别处工作**：
//
//   - 结构性问题（键不认识、状态不认识、状态与值自相矛盾）必须仍然整份 400——
//     否则这次改动就从「救旧版采集器的写法」变成「什么都收」；
//   - 洪水上限要钉在 8 的**两侧**（8 收、9 拒），只测一侧等于没测；
//   - 75 份合法报告跑一遍，降级列表必须为空。这条防的是误伤：降级判据写宽一点
//     （比如把「值不在词表里」也当成值不合法），仓库里现有的报告会被悄悄改写，
//     而那种改写不会让任何一条测试变红——它只会让库里的证据慢慢变成「没读到」。

import (
	"bytes"
	"encoding/json"
	"log"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

// oldFileIntegrity 是 2026/12/4 那批旧采集器写出来的形状：没有 `sizes=` 前缀，
// 也不是六段探针串。它现在的唯一去处是被降级。
const oldFileIntegrity = "abc|def"

// downgradeFixture 是「字段集 34 的最小合法报告」：四行参数、三行账本，能过 valid()。
//
// 为什么不用 synthetic() 加几行就完事：合成的那份是 schema 1，没有账本、没有字段集，
// 而这次改动全部发生在 schema 4 + 字段集 34 的形状上（fileIntegrity 是 34 才有的键）。
// fixture 与真机报告差得越远，测试证明的东西就越少。
func downgradeFixture() Report {
	report := synthetic()
	report.SchemaVersion = 4
	report.CollectorVersion = "1.28.2"
	report.FieldSetVersion = 34
	report.Parameters = []Parameter{
		available("environment", "capturePlan", "standard"),
		available("environment", "fileIntegrity", "sizes=/vendor/etc/media_codecs_c2.xml|fe09|2b5|327f|327f|fe09"),
		available("system", "model", "Pixel 6"),
		available("cpu", "cores", "8"),
	}
	report.Coverage = []Coverage{
		{Group: "environment", Available: 2},
		{Group: "system", Available: 1},
		{Group: "cpu", Available: 1},
	}
	return report
}

// available 造一行「读到了」的参数。Source 用 fixture：这些键没有 sysfs 登记，
// 所以不做通道准入检查（有登记的那几条会要求精确路径）。
func available(group, key, text string) Parameter {
	return Parameter{Group: group, Key: key, Label: key, Source: "fixture", Status: "AVAILABLE", Value: &text}
}

// parameterNamed 按 group.key 取一行；取不到就让测试失败，而不是回一个零值让断言去猜。
func parameterNamed(t *testing.T, parameters []Parameter, group, key string) Parameter {
	t.Helper()
	for _, p := range parameters {
		if p.Group == group && p.Key == key {
			return p
		}
	}
	t.Fatalf("参数表里没有 %s.%s", group, key)
	return Parameter{}
}

// loadSnapshotBodies 读 backend/var/report-bodies.json（75 份真实报告）。
//
// 读不到就跳过：那份快照是某次采样的产物，不是常驻仓库资产；它的作用是在真实语料上
// 再钉一遍，缺了它不影响上面那些纯函数断言。
func loadSnapshotBodies(t *testing.T) []Report {
	t.Helper()
	raw, err := os.ReadFile("../../var/report-bodies.json")
	if err != nil {
		t.Skip("没有 report-bodies.json 快照，跳过真实语料这一条")
	}
	var payload []struct {
		ID   string `json:"id"`
		Body Report `json:"body"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		t.Fatalf("快照解析失败：%v", err)
	}
	docs := make([]Report, 0, len(payload))
	for _, item := range payload {
		docs = append(docs, item.Body)
	}
	return docs
}

// 1 + 2：旧格式的 fileIntegrity 被降级，其余字段原样保留，且这份报告仍然合法。
//
// 「其余字段保留」是这条测试真正的断言：这次修复的全部意义是**别把其余 224 条证据
// 一起丢掉**，所以降级之外一个字都不许动。
func TestDowngradeKeepsTheRestOfTheEvidence(t *testing.T) {
	report := downgradeFixture()
	if !report.valid() {
		t.Fatalf("fixture 本身不合法：firstInvalid=%s", firstInvalidParameter(report))
	}
	old := oldFileIntegrity
	report.Parameters[1].Value = &old
	if report.valid() {
		t.Fatal("旧格式的 fileIntegrity 居然通过了校验：这条测试的前提没了")
	}

	repaired, keys, shouldReject := downgradeReportValues(report)
	if shouldReject {
		t.Fatal("只坏了一个值的报告被整份拒收：降级没有生效")
	}
	if len(keys) != 1 || keys[0] != "environment.fileIntegrity" {
		t.Fatalf("降级列表 = %v，想要 [environment.fileIntegrity]", keys)
	}
	if !repaired.valid() {
		t.Fatalf("降级后的报告自己仍不合法：firstInvalid=%s", firstInvalidParameter(repaired))
	}
	if len(repaired.Parameters) != len(report.Parameters) {
		t.Fatalf("参数条数从 %d 变成 %d：降级不许删行", len(report.Parameters), len(repaired.Parameters))
	}
	// 没被降级的每一行都必须逐字段不变。
	for i, before := range report.Parameters {
		if before.Group == "environment" && before.Key == "fileIntegrity" {
			continue
		}
		after := repaired.Parameters[i]
		if after.Group != before.Group || after.Key != before.Key ||
			after.Status != before.Status || after.Reason != before.Reason ||
			after.Note != before.Note || after.Label != before.Label || after.Source != before.Source ||
			(after.Value == nil) != (before.Value == nil) ||
			(after.Value != nil && *after.Value != *before.Value) {
			t.Errorf("第 %d 行（%s.%s）被降级波及：%+v → %+v", i, before.Group, before.Key, before, after)
		}
	}
	// 原报告不能被就地改写：调用方要拿它去写 firstInvalid 那行日志，也拿它做比对。
	if v := report.Parameters[1].Value; v == nil || *v != oldFileIntegrity {
		t.Fatalf("降级改写了入参：value = %v", v)
	}
}

// 2：降级后的那一行长什么样——UNAVAILABLE、没有值、原因码在词表里、账本跟着挪一格。
func TestDowngradedRowSaysUnreadAndKeepsNoValue(t *testing.T) {
	report := downgradeFixture()
	old := oldFileIntegrity
	report.Parameters[1].Value = &old
	repaired, _, shouldReject := downgradeReportValues(report)
	if shouldReject {
		t.Fatal("不该拒收")
	}
	row := parameterNamed(t, repaired.Parameters, "environment", "fileIntegrity")
	if row.Status != "UNAVAILABLE" {
		t.Errorf("status = %q，想要 UNAVAILABLE", row.Status)
	}
	if row.Value != nil {
		t.Errorf("value = %q，降级后必须是 nil（值不入库）", *row.Value)
	}
	// 原因码必须在 stateValid 的词表里：否则这条正文过不了自己的校验，
	// 每一次降级都会在复验里被整份退回——功能等于不存在。
	if !stateValid(row.Status, row.Reason) {
		t.Errorf("reason = %q 不在状态词表里", row.Reason)
	}
	if !row.valid(report.SchemaVersion, report.FieldSetVersion) {
		t.Error("降级后的行仍然不合法")
	}
	if strings.TrimSpace(row.Note) == "" {
		t.Error("降级行没有留下说明：库里看起来会像「手机读到了但解析不了」，那是不对的")
	}
	if !textValid(row.Note, 280) {
		t.Errorf("说明超过备注上限：%d 字符", len([]rune(row.Note)))
	}
	// 覆盖率账本必须跟着挪一格，否则正文自相矛盾。
	for _, ledgerRow := range repaired.Coverage {
		if ledgerRow.Group == "environment" && (ledgerRow.Available != 1 || ledgerRow.Unavailable != 1) {
			t.Fatalf("environment 账本 = %+v，想要 available=1 / unavailable=1", ledgerRow)
		}
	}
}

// 3：结构性错误一律不降级。这是整个改动最危险的边界——判据宽一寸，400 就形同虚设。
func TestStructuralRejectionsAreNotDowngraded(t *testing.T) {
	for _, tc := range []struct {
		name   string
		damage func(report *Report)
	}{
		{"状态不存在", func(r *Report) { r.Parameters[1].Status = "BOGUS" }},
		{"键不在这一版字段集里", func(r *Report) { r.Parameters[1].Key = "fileIntegrityV2" }},
		{"AVAILABLE 却没有值", func(r *Report) { r.Parameters[1].Value = nil }},
		{"非 AVAILABLE 却带值", func(r *Report) {
			r.Parameters[1].Status = "RESTRICTED"
			r.Parameters[1].Reason = "ACCESS_DENIED"
		}},
		{"AVAILABLE 却带 errno", func(r *Report) {
			errno := 13
			r.Parameters[1].Errno = &errno
		}},
		{"label 为空", func(r *Report) { r.Parameters[1].Label = "  " }},
		{"source 为空", func(r *Report) { r.Parameters[1].Source = "" }},
		{"重复键", func(r *Report) { r.Parameters = append(r.Parameters, r.Parameters[2]) }},
		{"账本扣不动", func(r *Report) {
			r.Coverage[0].Available = 0
			r.Coverage[0].Unavailable = 2
		}},
	} {
		report := downgradeFixture()
		old := oldFileIntegrity
		report.Parameters[1].Value = &old
		tc.damage(&report)
		_, keys, shouldReject := downgradeReportValues(report)
		if !shouldReject {
			t.Errorf("%s：居然被降级放过了（降级列表 %v），应当整份拒收", tc.name, keys)
		}
		if len(keys) != 0 {
			t.Errorf("%s：拒收时不该带回降级列表，拿到 %v", tc.name, keys)
		}
	}
	// 单独钉「状态不存在」这一条：它最容易被写成「先改状态再看」的实现，
	// 那样 BOGUS 会被顺手改成 UNAVAILABLE 然后一路放行。
	report := downgradeFixture()
	old := oldFileIntegrity
	report.Parameters[1].Value = &old
	report.Parameters[1].Status = "BOGUS"
	if report.Parameters[1].valueRejected(report.SchemaVersion, report.FieldSetVersion) {
		t.Error("BOGUS 状态被认成了「只是值不合法」：未知状态是结构问题，不是值问题")
	}
}

// 4：洪水上限卡在 8 的两侧。
//
// 用 9 个**形状被钉死**的键来造坏值（枚举 / 正则 / 结构串）。随便挑几个自由文本键
// 是不行的：那类键认任何字符串，造出来的值本来就合法，测的会是空气。
func TestDowngradeLimitStopsAFlood(t *testing.T) {
	shaped := []string{
		"environment.fileIntegrity",
		"environment.attestationChain",
		"environment.attestationChallenge",
		"environment.kernelProvenance",
		"environment.selinuxVendorEvidence",
		"environment.capturePlan",
		"environment.capturePhoneAccess",
		"environment.captureLocationAccess",
		"environment.captureLocationSwitch",
	}
	flood := func(count int) Report {
		report := synthetic()
		report.SchemaVersion = 4
		report.CollectorVersion = "1.28.2"
		report.FieldSetVersion = 34
		for i := 0; i < count; i++ {
			group, key, _ := strings.Cut(shaped[i], ".")
			report.Parameters = append(report.Parameters, available(group, key, oldFileIntegrity))
		}
		report.Coverage = []Coverage{{Group: "environment", Available: count}}
		return report
	}
	// 先自证 fixture：这 count 条坏值必须是「值不合法」，而不是键不认识。
	eight := flood(8)
	if eight.valid() {
		t.Fatal("8 条坏值居然合法：fixture 没造对")
	}
	for _, p := range eight.Parameters {
		if !p.valueRejected(4, 34) {
			t.Fatalf("%s.%s 不是「只是值不合法」（status=%s），fixture 选错了键", p.Group, p.Key, p.Status)
		}
	}
	repaired, got, reject := downgradeReportValues(eight)
	if reject || len(got) != 8 {
		t.Fatalf("8 条降级 = (%d 条, reject=%v)，想要 (8, false)", len(got), reject)
	}
	if !repaired.valid() {
		t.Fatalf("8 条降级后的报告不合法：firstInvalid=%s", firstInvalidParameter(repaired))
	}
	nine := flood(9)
	if _, got, reject := downgradeReportValues(nine); !reject || len(got) != 0 {
		t.Fatalf("9 条降级 = (%d 条, reject=%v)，想要 (0, true)：洪水上限是 8", len(got), reject)
	}
}

// 5：合法报告一次都不该被碰。降级列表为空，返回的正文逐字段相同。
func TestValidReportSurvivesUntouched(t *testing.T) {
	report := downgradeFixture()
	if !report.valid() {
		t.Fatalf("fixture 不合法：firstInvalid=%s", firstInvalidParameter(report))
	}
	repaired, keys, shouldReject := downgradeReportValues(report)
	if shouldReject {
		t.Fatal("合法报告被判成应拒收")
	}
	if len(keys) != 0 {
		t.Fatalf("合法报告产生了降级：%v", keys)
	}
	if len(repaired.Parameters) != len(report.Parameters) {
		t.Fatalf("参数表被换掉了：%d 行", len(repaired.Parameters))
	}
	for i := range report.Parameters {
		before, after := report.Parameters[i], repaired.Parameters[i]
		if before.Status != after.Status || before.Reason != after.Reason || before.Note != after.Note ||
			(after.Value == nil) != (before.Value == nil) ||
			(after.Value != nil && *after.Value != *before.Value) {
			t.Errorf("合法报告的第 %d 行被改写：%+v → %+v", i, before, after)
		}
	}
	if len(repaired.Coverage) != len(report.Coverage) {
		t.Fatalf("账本行数变了：%d → %d", len(report.Coverage), len(repaired.Coverage))
	}
	for i := range report.Coverage {
		if repaired.Coverage[i] != report.Coverage[i] {
			t.Errorf("合法报告的账本被改写：%+v → %+v", report.Coverage[i], repaired.Coverage[i])
		}
	}
}

// 6：75 份真实报告跑一遍，降级列表必须为空。
func TestRealSnapshotIsNeverDowngraded(t *testing.T) {
	docs := loadSnapshotBodies(t)
	if len(docs) == 0 {
		t.Fatal("快照里没有报告：空输入不能证明「零误伤」")
	}
	valid := 0
	for i, doc := range docs {
		if doc.valid() {
			valid++
		}
		_, keys, shouldReject := downgradeReportValues(doc)
		if len(keys) != 0 {
			t.Errorf("第 %d 份（fs=%d）被降级了 %v：降级逻辑误伤了合法报告", i, doc.FieldSetVersion, keys)
		}
		if doc.valid() && shouldReject {
			t.Errorf("第 %d 份本来就合法，却被判成应拒收", i)
		}
		if !doc.valid() && !shouldReject {
			t.Errorf("第 %d 份本来不合法（firstInvalid=%s），却没有拒收", i, firstInvalidParameter(doc))
		}
	}
	t.Logf("%d 份真实报告：%d 份合法，降级列表全部为空", len(docs), valid)
}

// 7：真实语料上的**正向**证明——拿一份 fs=34 的真报告，把 fileIntegrity 换成旧写法，
// 整条链路必须接受它。
//
// 这条是这次改动唯一能证明「那两份 2026/12/4 的报告真的会进库」的测试：合成 fixture
// 只能证明逻辑自洽，证明不了真报告的账本扣得动、跨行约束过得去。
func TestRealSnapshotOldFileIntegrityIsAccepted(t *testing.T) {
	var target Report
	found := false
	for _, doc := range loadSnapshotBodies(t) {
		if doc.FieldSetVersion != 34 || !doc.valid() {
			continue
		}
		for _, p := range doc.Parameters {
			if p.Group == "environment" && p.Key == "fileIntegrity" && p.Status == "AVAILABLE" {
				target, found = doc, true
			}
		}
		if found {
			break
		}
	}
	if !found {
		t.Skip("快照里没有「本来就合法、且带 fileIntegrity」的字段集 34 报告")
	}
	before := len(target.Parameters)
	var environmentBefore Coverage
	for _, row := range target.Coverage {
		if row.Group == "environment" {
			environmentBefore = row
		}
	}
	old := oldFileIntegrity
	for i := range target.Parameters {
		if target.Parameters[i].Group == "environment" && target.Parameters[i].Key == "fileIntegrity" {
			target.Parameters[i].Value = &old
		}
	}
	if target.valid() {
		t.Fatal("旧格式居然合法：这条正向用例的前提没了")
	}
	repaired, keys, shouldReject := downgradeReportValues(target)
	if shouldReject {
		t.Fatalf("真报告被拒收（firstInvalid=%s）：这份降级救不了它", firstInvalidParameter(target))
	}
	if len(keys) != 1 || keys[0] != "environment.fileIntegrity" {
		t.Fatalf("降级列表 = %v，真报告上只该降级那一条", keys)
	}
	if !repaired.valid() {
		t.Fatalf("降级后的真报告自己仍不合法：firstInvalid=%s", firstInvalidParameter(repaired))
	}
	if len(repaired.Parameters) != before {
		t.Fatalf("参数条数从 %d 变成 %d", before, len(repaired.Parameters))
	}
	row := parameterNamed(t, repaired.Parameters, "environment", "fileIntegrity")
	if row.Status != "UNAVAILABLE" || row.Value != nil {
		t.Fatalf("降级后的行 = %+v", row)
	}
	var environmentAfter Coverage
	for _, candidate := range repaired.Coverage {
		if candidate.Group == "environment" {
			environmentAfter = candidate
		}
	}
	if environmentAfter.Available != environmentBefore.Available-1 ||
		environmentAfter.Unavailable != environmentBefore.Unavailable+1 {
		t.Fatalf("账本没有跟着挪：%+v → %+v", environmentBefore, environmentAfter)
	}
	availableRows := 0
	for _, p := range repaired.Parameters {
		if p.Status == "AVAILABLE" {
			availableRows++
		}
	}
	t.Logf("真报告：%d 行，降级 1 行，仍可用 %d 行；environment 账本 %+v → %+v",
		before, availableRows, environmentBefore, environmentAfter)
}

// 8：submit 入口的行为——放行、改写交给下游、打出那行日志。
//
// 这里只测 submitDecode，因为它不碰 s、不碰库（整条 submit 需要一个真数据库），
// 而这次会变的行为全在这一段。日志文本被钉住，是因为运维靠 `grep downgraded`
// 回答「哪些报告是被服务端改过才进库的」。
func TestSubmitDecodeAcceptsOldValueAndLogsTheKey(t *testing.T) {
	report := downgradeFixture()
	old := oldFileIntegrity
	report.Parameters[1].Value = &old
	body, err := json.Marshal(report)
	if err != nil {
		t.Fatalf("编码：%v", err)
	}
	request := httptest.NewRequest("POST", "/api/v1/reports", bytes.NewReader(body))
	request.Header.Set("X-SigMark-Client", "android-lan")
	request.Header.Set("Content-Type", "application/json")

	var logged bytes.Buffer
	previous := log.Writer()
	log.SetOutput(&logged)
	defer log.SetOutput(previous)

	recorder := httptest.NewRecorder()
	decoded, ok := submitDecode(recorder, request)
	if !ok {
		t.Fatalf("旧格式的值仍然被拒：code=%d body=%s", recorder.Code, recorder.Body.String())
	}
	if recorder.Code != 200 || recorder.Body.Len() != 0 {
		t.Fatalf("放行时不该写响应：code=%d body=%s", recorder.Code, recorder.Body.String())
	}
	if got := parameterNamed(t, decoded.Parameters, "environment", "fileIntegrity"); got.Status != "UNAVAILABLE" || got.Value != nil {
		t.Fatalf("交给下游的仍是原值：%+v", got)
	}
	if !decoded.valid() {
		t.Fatalf("交给下游的报告不合法：firstInvalid=%s", firstInvalidParameter(decoded))
	}
	want := "submit report accepted with downgraded fields: environment.fileIntegrity"
	if !strings.Contains(logged.String(), want) {
		t.Fatalf("日志里没有 %q：\n%s", want, logged.String())
	}
	// 日志里不许出现值本身：这次降级的理由就是「我们不收它」，而它可能含用户数据。
	if strings.Contains(logged.String(), oldFileIntegrity) {
		t.Error("日志泄漏了被拒的值")
	}
}

// 8 的反面：结构性错误仍然走原来那条 400，日志仍然是原来那一行。
func TestSubmitDecodeKeepsTheFourHundredForStructure(t *testing.T) {
	for _, tc := range []struct {
		name   string
		damage func(report *Report)
	}{
		{"状态不存在", func(r *Report) { r.Parameters[1].Status = "BOGUS" }},
		{"键不认识", func(r *Report) { r.Parameters[1].Key = "fileIntegrityV2" }},
	} {
		report := downgradeFixture()
		old := oldFileIntegrity
		report.Parameters[1].Value = &old
		tc.damage(&report)
		body, err := json.Marshal(report)
		if err != nil {
			t.Fatalf("编码：%v", err)
		}
		request := httptest.NewRequest("POST", "/api/v1/reports", bytes.NewReader(body))
		request.Header.Set("X-SigMark-Client", "android-lan")
		request.Header.Set("Content-Type", "application/json")

		var logged bytes.Buffer
		previous := log.Writer()
		log.SetOutput(&logged)
		recorder := httptest.NewRecorder()
		_, ok := submitDecode(recorder, request)
		log.SetOutput(previous)

		if ok {
			t.Fatalf("%s：结构性问题被放行了", tc.name)
		}
		if recorder.Code != 400 || !strings.Contains(recorder.Body.String(), "invalid_report") {
			t.Fatalf("%s：错误码变了：code=%d body=%s", tc.name, recorder.Code, recorder.Body.String())
		}
		if strings.Contains(logged.String(), "downgraded") {
			t.Errorf("%s：拒收路径不该打降级日志：\n%s", tc.name, logged.String())
		}
		if !strings.Contains(logged.String(), "submit report rejected") {
			t.Errorf("%s：拒收日志不见了：\n%s", tc.name, logged.String())
		}
		if !strings.Contains(logged.String(), "firstInvalid=") {
			t.Errorf("%s：拒收日志丢了 firstInvalid：\n%s", tc.name, logged.String())
		}
	}
}

// 9：wrapper 与报告级入口必须是同一套判定，不许长出第二个实现。
func TestDowngradeInvalidValuesMatchesTheReportLevelEntry(t *testing.T) {
	report := downgradeFixture()
	old := oldFileIntegrity
	report.Parameters[1].Value = &old
	parameters, keys, shouldReject := downgradeInvalidValues(report)
	repaired, reportKeys, reportReject := downgradeReportValues(report)
	if shouldReject != reportReject || strings.Join(keys, ",") != strings.Join(reportKeys, ",") {
		t.Fatalf("两个入口不一致：(%v,%v) vs (%v,%v)", keys, shouldReject, reportKeys, reportReject)
	}
	if len(parameters) != len(repaired.Parameters) {
		t.Fatalf("行数不一致：%d vs %d", len(parameters), len(repaired.Parameters))
	}
	for i := range parameters {
		if parameters[i].Status != repaired.Parameters[i].Status ||
			parameters[i].Reason != repaired.Parameters[i].Reason {
			t.Fatalf("第 %d 行不一致：%+v vs %+v", i, parameters[i], repaired.Parameters[i])
		}
	}
}
