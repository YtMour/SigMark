package main

import (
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
	if report.Evaluated != 4 {
		t.Fatalf("可判定通道 = %d，应为 4（overlay 未读不进分母）：%+v", report.Evaluated, report.Channels)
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
	}, map[string]bool{})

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
	}, map[string]bool{"held-out": true})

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
