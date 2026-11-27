package main

import "testing"

// 簇主键的作用是把「几十个声明」压回「一块主板」。伪装语料里 41 份报告声明了几十个机型，
// 实测全是 Tensor G1 + Mali-G78——它们必须是同一个簇，否则簇这一层就没有存在意义。
func TestClusterCollapsesManyIdentitiesIntoOneMotherboard(t *testing.T) {
	keys := map[string]bool{}
	for _, declared := range []string{"Pixel 6 Pro", "Pixel 6", "SM8550", "SM8650", "GS201"} {
		values := map[string]string{
			"system.socModel":      declared,
			"system.boardPlatform": "gs101",
			"cpu.cpuParts":         "0x41:0xd44×2 / 0x41:0xd0b×2 / 0x41:0xd05×4",
			"runtime.glesRenderer": "Mali-G78 MP20",
			"system.model":         declared,
		}
		got := classifyCluster(scoreFixture(values, nil), 1_700_000_000_000)
		keys[got.Key] = true
		if got.Origin != clusterReal && got.Origin != clusterForge {
			t.Fatalf("%s: origin = %q, want real or forge", declared, got.Origin)
		}
	}
	if len(keys) != 1 {
		t.Fatalf("五套声明得到 %d 个簇，want 1: %v", len(keys), keys)
	}

	// 但 origin 不同：同一块主板既产出真机样本，也产出改装样本。
	// 合并主键不等于合并来源——真机画像只取 origin=real 的那些报告。
	realCount, forgeCount := 0, 0
	for _, declared := range []string{"Pixel 6 Pro", "Pixel 6", "SM8550", "SM8650", "GS201"} {
		got := classifyCluster(scoreFixture(map[string]string{
			"system.socModel":      declared,
			"system.boardPlatform": "gs101",
			"cpu.cpuParts":         "0x41:0xd44×2 / 0x41:0xd0b×2 / 0x41:0xd05×4",
			"runtime.glesRenderer": "Mali-G78 MP20",
			"system.model":         declared,
		}, nil), 1_700_000_000_000)
		switch got.Origin {
		case clusterReal:
			realCount++
		case clusterForge:
			forgeCount++
		}
	}
	if realCount == 0 || forgeCount == 0 {
		t.Fatalf("real=%d forge=%d，want 两种来源都有且分开计数", realCount, forgeCount)
	}
}

// 声明未登记、实测命中登记表 —— 这是改装样本，簇必须挂在实测那颗芯片上，
// 且 origin=forge。挂到声明上会让「无 real 画像不许当伪装目标」这条纪律失效。
func TestClusterPutsADisguisedSampleOnTheMeasuredSoC(t *testing.T) {
	values := map[string]string{
		"system.socModel":      "SM8650",
		"system.boardPlatform": "pineapple",
		"cpu.cpuParts":         "0x41:0xd44×2 / 0x41:0xd0b×2 / 0x41:0xd05×4",
		"runtime.glesRenderer": "Mali-G78 MP20",
	}
	got := classifyCluster(scoreFixture(values, nil), 1_700_000_000_000)
	if got.Origin != clusterForge {
		t.Fatalf("origin = %q, want forge", got.Origin)
	}
	if got.SocKey != "gs101" {
		t.Fatalf("SocKey = %q, want gs101 (measured, not declared)", got.SocKey)
	}
}

// 真机声明自己的 SoC、核集完全相等 —— real，且不带 deferred。
func TestClusterMarksAGenuineCaptureReal(t *testing.T) {
	values := map[string]string{
		"system.socModel":      "SM8475",
		"cpu.cpuParts":         "0x41:0xd46×4 / 0x41:0xd47×3 / 0x41:0xd48×1",
		"runtime.glesRenderer": "Adreno (TM) 730",
	}
	got := classifyCluster(scoreFixture(values, nil), 1_700_000_000_000)
	if got.Origin != clusterReal {
		t.Fatalf("origin = %q, want real", got.Origin)
	}
	if got.Deferred != "" {
		t.Fatalf("deferred = %q, want empty", got.Deferred)
	}
	if got.SocLabel != "Snapdragon 8+ Gen 1" {
		t.Fatalf("label = %q", got.SocLabel)
	}
}

// 核集读到一半不能算 real，也不能算 forge —— 只能是 unknown，且说清缺哪一项。
// MI 9 SE 的 {0x802×2} 就是这个形状：声明 sdm710 只有两个 part 完全相等才算确认。
func TestClusterRefusesToGuessFromAPartialCoreSet(t *testing.T) {
	values := map[string]string{
		"system.socModel":      "SM8475",
		"cpu.cpuParts":         "0x41:0xd46×4",
		"runtime.glesRenderer": "Adreno (TM) 730",
	}
	got := classifyCluster(scoreFixture(values, nil), 1_700_000_000_000)
	if got.Origin != clusterUnknown || got.Deferred != clusterDeferredPartial {
		t.Fatalf("origin/deferred = %q/%q, want unknown/partial_core_set", got.Origin, got.Deferred)
	}
}

// 完全没读到核集的报告不该和「读到一半」混在一起：补采动作不一样。
func TestClusterSeparatesNeverReadFromPartial(t *testing.T) {
	got := classifyCluster(scoreFixture(map[string]string{
		"system.socModel": "SM8475",
	}, nil), 1_700_000_000_000)
	if got.Origin != clusterUnknown || got.Deferred != clusterDeferredNeverRead {
		t.Fatalf("origin/deferred = %q/%q, want unknown/never_read", got.Origin, got.Deferred)
	}
}

// 声明的 SoC 我们没登记、实测也没命中任何条目 —— 这是覆盖缺口，不是改装。
// 把它记成 forge 会让缺口永远关不上（缺口需要真机样本，而 forge 样本不算）。
func TestClusterKeepsAnUnregisteredSocAsACoverageGap(t *testing.T) {
	got := classifyCluster(scoreFixture(map[string]string{
		"system.socModel":      "MT6989",
		"cpu.cpuParts":         "0x41:0xd4e×1 / 0x41:0xd4d×3",
		"runtime.glesRenderer": "Immortalis-G720 MC12",
	}, nil), 1_700_000_000_000)
	if got.Origin != clusterUnknown || got.Deferred != clusterDeferredUnregistered {
		t.Fatalf("origin/deferred = %q/%q, want unknown/unregistered", got.Origin, got.Deferred)
	}
	if got.SocKey != "mt6989" {
		t.Fatalf("SocKey = %q, want the declared string lowercased", got.SocKey)
	}
}

// GPU 串的书写差异不能拆簇：同一块 Mali-G78 有 MP20 / MC20 / 无后缀三种写法。
func TestGpuFamilyIgnoresTheCoreCountSuffix(t *testing.T) {
	for _, renderer := range []string{"Mali-G78 MP20", "Mali-G78MC20", "mali-g78"} {
		if got := gpuFamilyOf(renderer); got != "mali-g78" {
			t.Errorf("gpuFamilyOf(%q) = %q, want mali-g78", renderer, got)
		}
	}
	if got := gpuFamilyOf("Adreno (TM) 660"); got != "adreno" {
		t.Errorf("gpuFamilyOf(adreno) = %q, want adreno", got)
	}
	if got := gpuFamilyOf(""); got != "" {
		t.Errorf("gpuFamilyOf(empty) = %q, want empty", got)
	}
}

// 主键必须稳定：同一份读数两次算出同一个键，否则「簇」会随运行次数增长。
func TestClusterKeyIsStableAcrossRuns(t *testing.T) {
	values := map[string]string{
		"system.socModel":      "SM6833",
		"cpu.cpuParts":         "0x41:0xd0b×2 / 0x41:0xd05×6",
		"runtime.glesRenderer": "Mali-G57 MC2",
	}
	first := classifyCluster(scoreFixture(values, nil), 1_700_000_000_000)
	for i := 0; i < 20; i++ {
		if got := classifyCluster(scoreFixture(values, nil), 1_700_000_000_000); got.Key != first.Key {
			t.Fatalf("run %d: key %q != %q", i, got.Key, first.Key)
		}
	}
}

// 2026-11-28 实测：同一个 asset 的 41 份报告里，核集始终是 Tensor G1，而渲染器给出了 8 种
// 不同家族。一块主板不可能有八种 GPU——所以渲染器是自述串，不能进簇主键，否则同一台设备
// 会被自己的伪装拆成八个簇（这天真的发生过：51 份报告一度被分成 15 个簇，其中 8 个是同一块
// 主板的不同 GPU 声明）。
func TestClusterKeepsOneMotherboardDespiteEightRendererClaims(t *testing.T) {
	keys := map[string]bool{}
	for _, renderer := range []string{"Mali-G78 MP20", "Adreno (TM) 730", "Immortalis-G715 MC11",
		"Immortalis-G720 MC12", "Mali-G610 MC4", "Mali-G710 MP7", "Mali-G715 MC11", "Xclipse 530"} {
		got := classifyCluster(scoreFixture(map[string]string{
			"system.socModel":      "SM8550",
			"system.boardPlatform": "gs101",
			"cpu.cpuParts":         "0x41:0xd44×2 / 0x41:0xd0b×2 / 0x41:0xd05×4",
			"runtime.glesRenderer": renderer,
		}, nil), 1_700_000_000_000)
		keys[got.Key] = true
	}
	if len(keys) != 1 {
		t.Fatalf("八种渲染器声明得到 %d 个簇，want 1: %v", len(keys), keys)
	}
}

// 期望值只吃真机样本。伪装样本的容量读数是整套复制来的——39 份伪装报告的 cpu_capacity
// 全是 160/498/1024、CmaTotal 全是 652 MiB，正是那台 Pixel 6 的值。把它当期望值，
// 等于把模板当基准。
func TestModelExpectationsIgnoreForgedSamples(t *testing.T) {
	samples := []clusterSample{
		{Origin: clusterReal, Model: "Redmi Note 12R", Device: "sky", Capacities: "478/1024", CmaMiB: 244,
			Kind: clusterKind{SocKey: "sm4450", CoreSet: "0xd05+0xd41"}, Gpu: "adreno"},
		{Origin: clusterForge, Model: "Pixel 6 Pro", Device: "raven", Capacities: "160/498/1024", CmaMiB: 652,
			Kind: clusterKind{SocKey: "gs101", CoreSet: "0xd05+0xd0b+0xd44"}, Gpu: "mali-g78"},
	}
	got := buildModelExpectations(samples)
	if len(got) != 1 || got[0].Model != "Redmi Note 12R" {
		t.Fatalf("期望值不该包含伪装样本: %+v", got)
	}
}

// 同一型号两次采样不一致时不取平均、不合并，把矛盾本身记下来。
// 取平均会把「两台机器读数不同」抹成「差不多」，而不同本身就是结论。
func TestModelExpectationsKeepConflictingReadingsAsAConflict(t *testing.T) {
	kind := clusterKind{SocKey: "sm4450", CoreSet: "0xd05+0xd41"}
	samples := []clusterSample{
		{Origin: clusterReal, Model: "Redmi Note 12R", Device: "sky", Capacities: "478/1024", CmaMiB: 244, Kind: kind},
		{Origin: clusterReal, Model: "Redmi Note 12R", Device: "sky", Capacities: "470/1024", CmaMiB: 232, Kind: kind},
	}
	got := buildModelExpectations(samples)
	if len(got) != 1 || got[0].Samples != 2 {
		t.Fatalf("want 一条 2 样本的期望值: %+v", got)
	}
	if !containsChannel(got[0].Conflicts, "cpu_capacity") || !containsChannel(got[0].Conflicts, "cma_total") {
		t.Fatalf("两次读数不同必须记矛盾: %+v", got[0].Conflicts)
	}
}

// 第一次读不到 capacity、第二次读到了：这是内核/ROM 差异，不是矛盾。
func TestModelExpectationsTreatUnreadableThenReadableAsProgress(t *testing.T) {
	kind := clusterKind{SocKey: "sdm845", CoreSet: "0x802+0x803"}
	samples := []clusterSample{
		{Origin: clusterReal, Model: "MI 8", Device: "dipper", Capacities: "", CmaMiB: 200, Kind: kind},
		{Origin: clusterReal, Model: "MI 8", Device: "dipper", Capacities: "1024", CmaMiB: 200, Kind: kind},
	}
	got := buildModelExpectations(samples)
	if len(got) != 1 || got[0].Capacities != "1024" {
		t.Fatalf("want 补上的 1024: %+v", got)
	}
	if len(got[0].Conflicts) != 0 {
		t.Fatalf("读到 vs 没读到不是矛盾: %+v", got[0].Conflicts)
	}
}

// 单一机型只采过一次 —— 这条缺口**现在就能关**：同一台机器隔天再采一次即可。
func TestGapsAskForARepeatCaptureNotANewMachine(t *testing.T) {
	models := []modelExpectation{{Key: "mi 8|dipper", Samples: 1}}
	got := desiredGaps(models, 1, true)
	if got[gapChannelModelRepeat] != "single_capture" {
		t.Fatalf("want model_repeat/single_capture: %v", got)
	}
	// 同 SoC 只有一个机型：这条要新硬件，必须与上一条分开报。
	if got[gapChannelSocCrossModel] != "needs_hardware" {
		t.Fatalf("want soc_cross_model/needs_hardware: %v", got)
	}

	// 采第二次（同一台机器）——第一条关，第二条仍然挂着。
	models = []modelExpectation{{Key: "mi 8|dipper", Samples: 2}}
	got = desiredGaps(models, 2, true)
	if _, ok := got[gapChannelModelRepeat]; ok {
		t.Fatalf("同一台机器采两次后不该再要重复采样: %v", got)
	}
	if got[gapChannelSocCrossModel] != "needs_hardware" {
		t.Fatalf("跨机型那条不该被同一台机器的重复采样关掉: %v", got)
	}
}

// 两个机型同一 SoC：跨机型那条才关得掉。
func TestGapsDropTheCrossModelAskWhenTwoModelsExist(t *testing.T) {
	models := []modelExpectation{{Key: "a|x", Samples: 1}, {Key: "b|y", Samples: 1}}
	got := desiredGaps(models, 2, true)
	if _, ok := got[gapChannelSocCrossModel]; ok {
		t.Fatalf("两个机型后不该再要跨机型样本: %v", got)
	}
}

// 内核不暴露 cpu_capacity：这不是「没采」，是「读不到」，补采也关不掉，要换 ROM。
func TestGapsNameAnUnreadableCapacityChannel(t *testing.T) {
	models := []modelExpectation{{Key: "mi 8|dipper", Samples: 2}}
	got := desiredGaps(models, 2, false)
	if got[gapChannelCapacityUnreadable] != "kernel_or_rom" {
		t.Fatalf("want capacity_unreadable/kernel_or_rom: %v", got)
	}
	if _, ok := desiredGaps(models, 2, true)[gapChannelCapacityUnreadable]; ok {
		t.Fatal("读到 capacity 时不该报这条")
	}
}
