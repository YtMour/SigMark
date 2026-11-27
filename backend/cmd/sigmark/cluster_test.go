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

// 缺口队列只在「能说出具体补采动作」时才建行。gs101 是唯一量过 capacities/cmaMiB 的 SoC，
// 所以它的容量通道不该出现在缺口里；其余 SoC 必须出现。
func TestGapsOnlyNameChannelsWeHaveNotMeasured(t *testing.T) {
	gs101 := desiredGaps(clusterKind{SocKey: "gs101"}, 5)
	if _, ok := gs101[gapChannelCPUCapacity]; ok {
		t.Errorf("gs101 已量过 capacities，不该开缺口: %v", gs101)
	}
	if _, ok := gs101[gapChannelCMATotal]; ok {
		t.Errorf("gs101 已量过 cmaMiB，不该开缺口: %v", gs101)
	}
	other := desiredGaps(clusterKind{SocKey: "sm4450"}, 5)
	if other[gapChannelCPUCapacity] != "never_measured" || other[gapChannelCMATotal] != "never_measured" {
		t.Errorf("未量过容量的 SoC 应开两个缺口: %v", other)
	}
}

// 单条样本不能升格成不变量：任何簇都要第二条独立样本才算「够了」。这里的数字是 **real** 样本数，
// 不是簇里的报告总数——改装样本不能用来补我们的缺口。
func TestGapsAlwaysAskForASecondSampleUntilThereAreTwo(t *testing.T) {
	if got := desiredGaps(clusterKind{SocKey: "gs101"}, 1); got[gapChannelSecondSample] != "single_sample" {
		t.Fatalf("单样本簇缺 second_sample 缺口: %v", got)
	}
	if _, ok := desiredGaps(clusterKind{SocKey: "gs101"}, 2)[gapChannelSecondSample]; ok {
		t.Fatal("两条样本后不该再要第二样本")
	}
}

// 未登记的 SoC 连核集都是猜的，两个容量通道一起记，且原因不同于「已登记但没量过」。
func TestGapsForAnUnregisteredSocSaySo(t *testing.T) {
	got := desiredGaps(clusterKind{SocKey: "mt6989"}, 3)
	if got[gapChannelCPUCapacity] != "soc_unregistered" {
		t.Fatalf("want soc_unregistered, got %v", got)
	}
}
