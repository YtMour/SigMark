package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// 身份存活率 S 的测试。
//
// 这里要钉住的核心不是算术，而是**诚实度**：
//   - 算不出来的通道不能变成「一致」（那会让 S 虚高，红方从此不用干活）；
//   - 冲突必须压过一切（有一条通道说不是同一台机器，S 就不是 1）；
//   - 盲测集必须真的从平均里剔除（纪律要能被机器执行，不然只是一句口号）。

const (
	surviveTensorParts = "0x41:0xd05×4 / 0x41:0xd0b×2 / 0x41:0xd44×2"
	surviveTensorGpu   = "Mali-G78 MP20"
	surviveTensorCaps  = "160/498/1024"
	surviveTensorCma   = "652 MiB" // CmaTotal 667648 kB = 652 MiB
)

func surviveFixture(values map[string]string) []Parameter {
	return scoreFixture(values, nil)
}

// 真机 Pixel 6（声明 gs101，实测也确实是 Tensor G1）：四条通道全部一致。
func TestSurvivabilityOfAGenuinePixelIsOne(t *testing.T) {
	report := surviveOf(surviveFixture(map[string]string{
		"system.socModel":      "gs101",
		"system.device":        "oriole",
		"cpu.cpuParts":         surviveTensorParts,
		"cpu.cpuCapacity":      surviveTensorCaps,
		"memory.cmaTotal":      surviveTensorCma,
		"runtime.glesRenderer": surviveTensorGpu,
	}), "Pixel 6")
	if report.Status != surviveVerdictConsistent {
		t.Fatalf("verdict = %s，应为 consistent：%+v", report.Status, report.Channels)
	}
	if report.Survivability == nil || *report.Survivability != 1 {
		t.Fatalf("S = %v，应为 1.0", report.Survivability)
	}
	// G2 之后分母只剩 gpu.family：这份样本不带链，核集/阶梯/预留池三条被降成
	// no-reference（红方内核写得出来的东西不再当独立证据），S 的分子分母一起缩。
	// S 本身还是 1——没带链的真机不该因此读成伪装失败，只是内核侧不再背书。
	if report.Evaluated != 1 {
		t.Fatalf("可判定通道 = %d，应为 1（内核三条被 G2 降级、overlay 未读不进分母）：%+v", report.Evaluated, report.Channels)
	}
	// 未读的通道（这次没数据）也必须出现在缺口里，否则 S=1 会被读成「全部验过」。
	// 这份样本没有 overlay 证据、也不带证明链，所以两条都该在缺口里，而不是消失。
	gaps := map[string]bool{}
	for _, gap := range report.Gaps {
		gaps[gap] = true
	}
	for _, want := range []string{"tee.attestation", "build.overlaySoc"} {
		if !gaps[want] {
			t.Fatalf("缺口清单 = %v，应含 %s", report.Gaps, want)
		}
	}
}

// 红方现状：声明骁龙 8 Gen 2，实测 Tensor G1。核集与 GPU 两条硬通道直接冲突。
func TestSurvivabilityOfTheDisguisedTensorIsZero(t *testing.T) {
	report := surviveOf(surviveFixture(map[string]string{
		"system.socModel":      "sm8550",
		"system.device":        "dm1q",
		"cpu.cpuParts":         surviveTensorParts,
		"cpu.cpuCapacity":      surviveTensorCaps,
		"memory.cmaTotal":      surviveTensorCma,
		"runtime.glesRenderer": surviveTensorGpu,
	}), "SM-S911B")
	if report.Status != surviveVerdictDisguised {
		t.Fatalf("verdict = %s，应为 disguised", report.Status)
	}
	if report.Survivability == nil || *report.Survivability != 0 {
		t.Fatalf("S = %v，应为 0（有冲突就不能是 1）", report.Survivability)
	}
	// sm8550 没有登记 capacities / CmaTotal，所以这两条是 no-reference 而不是「一致」。
	// 把它们算成一致，是这套记分板最容易被自欺的地方。
	states := map[string]string{}
	for _, channel := range report.Channels {
		states[channel.Key] = channel.State
	}
	if states["hardware.coreSet"] != surviveConflict || states["gpu.family"] != surviveConflict {
		t.Fatalf("核集与 GPU 都应 conflict：%v", states)
	}
	if states["hardware.cpuCapacity"] != surviveNoReference || states["hardware.cmaTotal"] != surviveNoReference {
		t.Fatalf("未登记的量应记 no-reference：%v", states)
	}
	if report.Evaluated != 2 || report.Conflicts != 2 {
		t.Fatalf("evaluated=%d conflicts=%d，应为 2/2", report.Evaluated, report.Conflicts)
	}
}

// 什么都没读到：S 必须是 null，不是 0，也不是 1。
// 0 会被读成「伪装彻底失败」，1 会被读成「完美」，两者都是凭空造的结论。
func TestSurvivabilityWithoutReadingsIsNull(t *testing.T) {
	report := surviveOf(surviveFixture(map[string]string{"system.model": "Pixel 6"}), "Pixel 6")
	if report.Status != surviveVerdictInsufficient {
		t.Fatalf("verdict = %s，应为 insufficient", report.Status)
	}
	if report.Survivability != nil {
		t.Fatalf("S = %v，应为 null", *report.Survivability)
	}
}

// 声明未登记的 SoC 有两种情况，必须分开：
//   - 完全没读数 → 无从判定，S 是 null（不是 0，也不是 1）；
//   - 有核集且实测命中另一颗登记芯片 → 这就是正面识别，判冲突，而不是装看不见。
func TestSurvivabilityOfUnregisteredSocWithoutReadingsStaysUnknown(t *testing.T) {
	report := surviveOf(surviveFixture(map[string]string{"system.socModel": "exynos9999"}), "Mystery")
	if report.Status != surviveVerdictInsufficient || report.Survivability != nil {
		t.Fatalf("没读数时不该得出 S：status=%s S=%v", report.Status, report.Survivability)
	}
	if report.Evaluated != 0 {
		t.Fatalf("evaluated = %d，应为 0", report.Evaluated)
	}
}

func TestSurvivabilityOfUnregisteredDeclarationWithKnownCoresIsConflict(t *testing.T) {
	report := surviveOf(surviveFixture(map[string]string{
		"system.socModel": "exynos9999",
		"cpu.cpuParts":    surviveTensorParts,
	}), "Mystery")
	if report.Status != surviveVerdictDisguised {
		t.Fatalf("实测命中登记芯片而声明不是它，应判 disguised：%+v", report.Channels)
	}
	if report.Evaluated != 1 || report.Conflicts != 1 {
		t.Fatalf("evaluated=%d conflicts=%d", report.Evaluated, report.Conflicts)
	}
}

// overlay 命中/未命中：构建产物通道单独生效，能抓到「属性改了、镜像没改」。
func TestSurvivabilityOverlayChannel(t *testing.T) {
	base := map[string]string{
		"system.socModel": "gs101",
		"cpu.cpuParts":    surviveTensorParts,
	}
	agree := base
	agree["environment.overlayEvidence"] = "rro:oriole / product_dir:oriole / soc:gs101"
	if report := surviveOf(surviveFixture(agree), "Pixel 6"); report.Conflicts != 0 {
		t.Fatalf("overlay 与声明一致时不该冲突：%+v", report.Channels)
	}
	conflict := base
	conflict["environment.overlayEvidence"] = "rro:corot / product_dir:corot / soc:mt6985"
	report := surviveOf(surviveFixture(conflict), "Pixel 6")
	if report.Status != surviveVerdictDisguised {
		t.Fatalf("overlay 说是别的芯片时必须判 disguised：%+v", report.Channels)
	}
}

func TestSurvivabilityAggregateCountsIdentitiesAndCoreSets(t *testing.T) {
	at := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	disguised := surviveReport{Model: "SM-S911B", Device: "dm1q", CoreSet: "0xd05+0xd0b+0xd44",
		Status: surviveVerdictDisguised, Evaluated: 2, Conflicts: 2,
		Channels: []surviveChannel{{Key: "hardware.coreSet", State: surviveConflict}}}
	s := 0.0
	disguised.Survivability = &s
	genuine := surviveReport{Model: "Pixel 6", Device: "oriole", CoreSet: "0xd05+0xd0b+0xd44",
		Status: surviveVerdictConsistent, Evaluated: 3, Agree: 3}
	one := 1.0
	genuine.Survivability = &one

	rows, fleet := surviveAggregate([]assetSurviveCapture{
		{AssetID: "asset-a", CapturedAt: at, Report: disguised},
		{AssetID: "asset-a", CapturedAt: at.Add(-time.Hour), Report: disguised},
		{AssetID: "asset-b", CapturedAt: at, Report: genuine},
	}, surviveBlindSet{Excluded: map[string]bool{}})

	// 计数按报告：asset-a 的两份都是伪装，asset-b 的一份自洽 → 2 伪装 / 1 自洽。
	if len(rows) != 2 || fleet.Assets != 2 || fleet.Disguised != 2 || fleet.Consistent != 1 {
		t.Fatalf("聚合不对：rows=%d fleet=%+v", len(rows), fleet)
	}
	// 排序：S 低的在前——最惨的最需要先看。
	if rows[0].AssetID != "asset-a" {
		t.Fatalf("S=0 的资产应排第一：%+v", rows)
	}
	if rows[0].Reports != 2 || len(rows[0].Identities) != 1 {
		t.Fatalf("同一身份的两份报告应折成一个身份：%+v", rows[0])
	}
	if fleet.AverageSurvivability == nil || *fleet.AverageSurvivability-1.0/3.0 > 1e-9 {
		t.Fatalf("平均 S = %v，应为 1/3（按报告算）", fleet.AverageSurvivability)
	}
	// 只看最新一份会被「换回清白身份」骗过，所以资产行必须同时报最差与均值。
	if rows[0].Worst == nil || *rows[0].Worst != 0 || rows[0].Mean == nil || *rows[0].Mean != 0 {
		t.Fatalf("asset-a 的 S 区间不对：worst=%v mean=%v", rows[0].Worst, rows[0].Mean)
	}
	if rows[0].Disguised != 2 {
		t.Fatalf("asset-a 伪装报告数 = %d，应为 2", rows[0].Disguised)
	}
	if fleet.WeakestChannel != "hardware.coreSet" {
		t.Fatalf("最弱通道 = %q", fleet.WeakestChannel)
	}
}

// 盲测集必须真的从平均里剔除。这条测试就是纪律的可执行版本。
func TestSurvivabilityBlindSetIsExcludedFromAverage(t *testing.T) {
	at := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	mk := func(status string, value float64) surviveReport {
		report := surviveReport{Status: status, Evaluated: 2}
		report.Survivability = &value
		return report
	}
	rows, fleet := surviveAggregate([]assetSurviveCapture{
		{AssetID: "held-out", CapturedAt: at, Report: mk(surviveVerdictConsistent, 1)},
		{AssetID: "in-play", CapturedAt: at, Report: mk(surviveVerdictDisguised, 0)},
	}, surviveBlindSet{Excluded: map[string]bool{"held-out": true}})

	if fleet.BlindSetAssets != 1 {
		t.Fatalf("盲测集行数 = %d，应为 1", fleet.BlindSetAssets)
	}
	if !rows[0].BlindSet && !rows[1].BlindSet {
		t.Fatal("盲测集标记丢了")
	}
	if fleet.AverageSurvivability == nil || *fleet.AverageSurvivability != 0 {
		t.Fatalf("平均 S = %v，应为 0（只算在用的那台）", fleet.AverageSurvivability)
	}
}

func TestAdversaryMoveRefAndValidation(t *testing.T) {
	if got := adversaryMoveRef(adversarySideRed, 14); got != "R-014" {
		t.Fatalf("red ref = %q", got)
	}
	if got := adversaryMoveRef(adversarySideBlue, 7); got != "B-007" {
		t.Fatalf("blue ref = %q", got)
	}
	half := 0.5
	good := adversaryMoveInput{Side: adversarySideRed, Change: "按 UID 改写 model/device", SurvivabilityAfter: &half}
	if code := validateAdversaryMove(good); code != "" {
		t.Fatalf("合法行被判错：%s", code)
	}
	bad := []struct {
		name  string
		input adversaryMoveInput
		want  string
	}{
		{"side", adversaryMoveInput{Side: "purple", Change: "x"}, "invalid_side"},
		{"empty change", adversaryMoveInput{Side: adversarySideBlue}, "invalid_change"},
		{"range", func() adversaryMoveInput {
			value := 1.5
			return adversaryMoveInput{Side: adversarySideBlue, Change: "x", SurvivabilityBefore: &value}
		}(), "invalid_survivability"},
	}
	for _, item := range bad {
		if code := validateAdversaryMove(item.input); code != item.want {
			t.Fatalf("%s: code = %q，应为 %q", item.name, code, item.want)
		}
	}
}

// =============================================================================
// 盲测集读失败不许静默（2026-12 错误吞噬审计的修复点）
// =============================================================================
//
// ## 修的是哪一处
//
// `adversarySurvivability` 里 `blindSetFlags` 失败时只写了一行日志，然后把 blind 设成
// 空 map 继续算。空 map 在数据上与「真的没有保留样本」同形，于是：
//
//  1. `surviveCountReports` 的 `if blind[capture.AssetID] { continue }` 不再跳过任何人，
//     保留样本全部进入 Reports/Disguised/Consistent 与**平均 S**；
//  2. 响应里的 note 仍然写着「盲测集计入行数但不计入平均」——一句当时已经为假的话。
//
// 也就是说：读失败 → 「没有保留样本」→ 平均 S 换了一个总体 → 而说明照旧。
// 这比「数字算不出来」危险得多，因为读者没有任何线索去怀疑它。
//
// ## 这条测试钉什么
//
//   - 读成功：平均只算在用的那台，状态 excluded，note 保留原话；
//   - 读失败：**同一批数据**算出来的平均必须不同（证明偏差真实存在，不是措辞问题），
//     状态必须变 unavailable，note 必须改口（不能再声称已剔除）。
func TestSurvivabilityBlindSetReadFailureIsMarkedNotSilent(t *testing.T) {
	at := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	mk := func(status string, value float64) surviveReport {
		report := surviveReport{Status: status, Evaluated: 2}
		report.Survivability = &value
		return report
	}
	captures := []assetSurviveCapture{
		{AssetID: "held-out", CapturedAt: at, Report: mk(surviveVerdictConsistent, 1)},
		{AssetID: "in-play", CapturedAt: at, Report: mk(surviveVerdictDisguised, 0)},
	}

	// 读到了清单：保留样本被剔除，平均只算 in-play。
	_, healthy := surviveAggregate(captures, surviveBlindSet{Excluded: map[string]bool{"held-out": true}})
	if healthy.BlindSetStatus != surviveBlindSetExcluded {
		t.Fatalf("读成功时 blindSetStatus = %q，应为 %q", healthy.BlindSetStatus, surviveBlindSetExcluded)
	}
	if healthy.AverageSurvivability == nil || *healthy.AverageSurvivability != 0 {
		t.Fatalf("读成功时平均 S = %v，应为 0（只算在用的那台）", healthy.AverageSurvivability)
	}
	if !strings.Contains(healthy.Note, "不计入平均") {
		t.Fatalf("读成功时 note 应保留「不计入平均」的原话：%q", healthy.Note)
	}

	// 清单读失败：保留样本被算进平均——这正是要标出来的偏差。
	_, broken := surviveAggregate(captures, surviveBlindSet{Excluded: map[string]bool{}, Err: errors.New("db down")})
	if broken.AverageSurvivability == nil || *broken.AverageSurvivability != 0.5 {
		t.Fatalf("读失败时平均 S = %v，应为 0.5（保留样本被算了进去）；"+
			"若这里还是 0，说明剔除没被绕过，那这条测试就失去了区分力", broken.AverageSurvivability)
	}
	if broken.BlindSetStatus != surviveBlindSetUnavailable {
		t.Fatalf("读失败时 blindSetStatus = %q，应为 %q——"+
			"状态不立起来，读者就只能看到一个换过总体的数字", broken.BlindSetStatus, surviveBlindSetUnavailable)
	}
	// 这一条是「假零」：读失败时它掉成 0，与「真的没有保留样本」一模一样。
	if broken.BlindSetAssets != 0 {
		t.Fatalf("读失败时保留集行数 = %d，应为 0（这正是需要状态字段的原因）", broken.BlindSetAssets)
	}
	if strings.Contains(broken.Note, "不计入平均") {
		t.Fatalf("读失败时 note 还在声称剔除盲测集，而实际上没剔除：%q", broken.Note)
	}
	if !strings.Contains(broken.Note, "不能与前几轮对比") {
		t.Fatalf("读失败时 note 必须说明这个数字不能与前几轮对比：%q", broken.Note)
	}

	// 接线也要钉住：上面这些字段只有 handler 把错误传下来才会出现。
	//
	// 按**一族文件**枚举，不写死单个文件名：这条路以后被拆成几个文件时，写死名字的断言
	// 要么静默漏掉新文件，要么直接变红（见 TestNoTestPinsASingleSourceFile）。
	handlerPaths, err := filepath.Glob("adversary_survivability*.go")
	if err != nil || len(handlerPaths) == 0 {
		t.Fatalf("枚举 handler 源文件失败：%v（%d 个）", err, len(handlerPaths))
	}
	body := ""
	for _, path := range handlerPaths {
		raw, readErr := os.ReadFile(path)
		if readErr != nil {
			t.Fatalf("读 %s 失败：%v", path, readErr)
		}
		body += string(raw)
	}
	if !strings.Contains(body, "blind.Err = blindErr") {
		t.Error("handler 没有把盲测集读取错误传下去——状态字段就永远是 excluded")
	}
	if !strings.Contains(body, "surviveUnreadableReports(fleet, unreadable)") {
		t.Error("handler 没有把「读不懂的 body 数」写进回执")
	}
}

// 读不懂的 body 必须被点名，而不是从分母里静静消失。
func TestSurvivabilityUnreadableReportsAreNamed(t *testing.T) {
	base := surviveFleet{Note: "base", BlindSetStatus: surviveBlindSetExcluded}
	if got := surviveUnreadableReports(base, 0); got.UnreadableReports != 0 || got.Note != "base" {
		t.Fatalf("没有读不懂的报告时不许往 note 里加话：%+v", got)
	}
	got := surviveUnreadableReports(base, 3)
	if got.UnreadableReports != 3 {
		t.Fatalf("unreadableReports = %d，应为 3", got.UnreadableReports)
	}
	if !strings.Contains(got.Note, "读不懂") || !strings.Contains(got.Note, "3") {
		t.Fatalf("note 必须点出有几份没读懂：%q", got.Note)
	}
	if !strings.Contains(got.Note, "不是「没有采集」") {
		t.Fatalf("note 必须把「没读懂」与「没有采集」分开：%q", got.Note)
	}
}
