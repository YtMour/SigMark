package main

// Red team finding 1: an unregistered SoC silently skips four channels.
//
// Two of the four SoC-conditional branches in hardwareFactsLabel are gated on `known &&`:
//
//	hardware_facts.go  cpu_core_set    (cpu.cpuParts)
//	                   gpu_family      (runtime.glesRenderer)
//
// The other two — cpu_capacity and cma_total — used to be gated as well, inside a single
// `if known { ... }` block. That gating was itself a vulnerability, found on 2026-11-26:
// the foreign-profile arm compares the measured value against *every other* registered SoC,
// which is a meaningful comparison whether or not the declared SoC is in the registry. With
// the gate in place, renaming the declared SoC to any unregistered string dropped the device
// from band D to band B while every measured hardware value stayed identical. Those two arms
// now run unconditionally, and only their confirmed/profile_unset halves remain gated (see
// hardware_foreign_unregistered_test.go for the regression tests).
//
// When declaredSoc cannot resolve the declaration to an entry in socProfiles, the remaining
// gated branches are skipped and nothing is written down. The label then aggregates only the
// channels that did run and reports `not_observed` if they agreed.
//
// That is the same shape of error as F12: "we never compared anything" is rendered
// identically to "we compared it and it agreed". A device whose SoC is not in the registry
// (six entries: gs101, mt6985, sm8550, sm8450, sm8250, sdm845) gets a clean hardware verdict
// for free, and the only way to notice is to know the registry by heart.
//
// The fix is not to guess expected values for unknown SoCs — that would invent facts. It is
// to publish the omission: each skipped channel records an `unregistered_soc:` basis so a
// reviewer can see exactly which questions were never asked.

import "testing"

// unregisteredFixture is a coherent-looking device whose SoC is deliberately absent from
// socProfiles. The RAM and overlay channels agree, so before the fix the label came out
// not_observed — a clean bill of health from a comparison that never happened.
func unregisteredFixture() map[string]string {
	return map[string]string{
		"memory.totalRam":       "11.20 GiB",
		"memory.physicalRam":    "11.20 GiB",
		"memory.kernelMemTotal": "11.20 GiB",
		// A real SoC that this repository has never registered.
		"system.socModel":                   "Snapdragon 8 Gen 3",
		"cpu.cpuParts":                      "0x41:0xd4e×1 / 0x41:0xd4d×3 / 0x41:0xd46×4",
		"runtime.glesRenderer":              "Adreno (TM) 750",
		"system.device":                     "aurora",
		"environment.overlayDeviceCodename": "aurora",
		"cpu.cpuCapacity":                   "178/422/1024",
		"memory.cmaTotal":                   "1024 MiB",
	}
}

func TestRedteamUnregisteredSocNamesTheChannelsItSkipped(t *testing.T) {
	label := factsFrom(unregisteredFixture())

	// The premise: the SoC really is unregistered, so every gated branch is dead.
	if _, _, known := declaredSoc(func(key string) string {
		return unregisteredFixture()[key]
	}); known {
		t.Fatal("fixture SoC is registered; it no longer demonstrates the gap")
	}

	want := []string{
		// 名字从通道名改成了**字段名**（2026-12-04）。
		//
		// 原来的四个名字是 `cpu_core_set` / `gpu_family` / `cpu_capacity` / `cma_total`。
		// 它们能出现在 Basis 里，但下游 `basisKeys` 是按**证据行的 Key** 找行的，
		// 而证据行的 Key 是 `cpu.cpuParts` / `runtime.glesRenderer` /
		// `cpu.cpuCapacity` / `memory.cmaTotal`。两套名字永远匹配不上，于是：
		//
		//   - 这条测试是绿的（它只看 Basis 里有没有那个字符串）；
		//   - 报告上却一条缺口都没有（basisKeys 找不到行）。
		//
		// 也就是说**这条测试自己掩盖了缺陷**：它断言的东西确实发生了，
		// 但断言的东西没有用。现在改成字段名，并把「必须真的变成缺口」也一起断言（见下）。
		"unregistered_soc:cpu.cpuParts",
		"unregistered_soc:runtime.glesRenderer",
		"unregistered_soc:cpu.cpuCapacity",
		"unregistered_soc:memory.cmaTotal",
	}
	for _, basis := range want {
		if !containsString(label.Basis, basis) {
			t.Errorf("basis = %v, missing %q: a skipped channel must be named, not "+
				"silently dropped", label.Basis, basis)
		}
	}

	// 光有 Basis 不算数：必须真的变成一条能被阅卷人看见的缺口。
	//
	// 这一句是这次修补的重点。上面那段循环在改名前也是绿的，
	// 而报告上什么都没有——「写了名字」与「名字到了读者手里」是两件事。
	gaps := policyUndecidedGaps(axisDeclaration, label)
	found := false
	for _, gap := range gaps {
		if gap.Reason != scoreReasonSocUnregistered {
			continue
		}
		found = true
		if len(gap.Keys) < 4 {
			t.Errorf("SOC_UNREGISTERED 缺口只指向 %v，四条被跳过的通道都要在", gap.Keys)
		}
	}
	if !found {
		t.Fatalf("Basis 里有 unregistered_soc，但一条缺口都没有：读者看不到这次遗漏（gaps=%v）", gaps)
	}
}

// The aggregate state must not be moved by *naming* an omission. Publishing a gap is an
// audit improvement, not a new verdict.
//
// This test used to assert `not_observed` for the fixture below, and that assertion was
// itself the residual vulnerability: the fixture declares "Snapdragon 8 Gen 3" (unregistered)
// while reporting core parts 0xd4e / 0xd4d / 0xd46 — the exact set sm8550 registers. An
// adversary could therefore claim an unregistered SoC and forge cpuCapacity/cmaTotal to
// non-registry values, and every hardware channel would stay silent.
//
// `foreignCores` (hardware_facts.go) now closes that: when the declared SoC is unknown but
// every measured part belongs to exactly one registered SoC, the conflict arm fires. So this
// fixture is now correctly `hit`, and the honest statement of the invariant is the one below:
// the verdict may only move when a *positive identification* is made, never merely because a
// gap marker was added. `TestRedteamUnregisteredSocNamesTheChannelsItSkipped` keeps the
// gap-naming half honest, and the `nothing to compare` half is pinned separately.
func TestRedteamUnregisteredSocKeepsTheAggregateState(t *testing.T) {
	// A device whose measured cores match no registered SoC combination: naming the omission
	// must leave the verdict alone.
	unidentified := map[string]string{
		"memory.totalRam":                   "11.20 GiB",
		"memory.physicalRam":                "11.20 GiB",
		"memory.kernelMemTotal":             "11.20 GiB",
		"system.socModel":                   "Exynos 2400",
		"cpu.cpuParts":                      "0x41:0xd85×1 / 0x41:0xd87×3 / 0x41:0xd88×4",
		"runtime.glesRenderer":              "Xclipse 940",
		"system.device":                     "e3q",
		"environment.overlayDeviceCodename": "e3q",
	}
	label := factsFrom(unidentified)
	if label.State != "not_observed" {
		t.Fatalf("state = %q, want not_observed: naming an omission must not change the "+
			"verdict when nothing identifies the SoC", label.State)
	}
	gaps := 0
	for _, basis := range label.Basis {
		if hasPrefix(basis, "unregistered_soc:") {
			gaps++
		}
	}
	if gaps == 0 {
		t.Fatalf("basis = %v, want the skipped channels named", label.Basis)
	}

	// The fixture that used to sit here is now a positive identification, not a gap: its
	// core set is sm8550's. That is the point of the fix, so pin it.
	identifiable := unregisteredFixture()
	identified := factsFrom(identifiable)
	if identified.State != "hit" {
		t.Fatalf("state = %q, want hit: an unregistered declaration whose core set matches a "+
			"registered SoC must be identified, not silently skipped", identified.State)
	}
	if !containsString(identified.Basis, "foreign_profile:cpu.cpuParts") {
		t.Fatalf("basis = %v, want foreign_profile:cpu.cpuParts", identified.Basis)
	}
}

// The dangerous half of the fix. `unregistered_soc:` entries live in the same Basis slice
// as real conflict bases, and declarationAxis prices a non-overlay basis at 30 points. If
// the prefix is not excluded there, every unregistered device starts paying 30 points for
// a channel that was never compared — the exact opposite of the bug being fixed.
func TestRedteamUnregisteredSocDoesNotPayTheChannelConflictPrice(t *testing.T) {
	// A real conflict on a device whose SoC is also unregistered. The label is `hit`, so its
	// Basis holds conflicts followed by unset entries — both kinds present at once, which is
	// exactly the collision this test exists for.
	conflicting := unregisteredFixture()
	conflicting["memory.kernelMemTotal"] = "7.44 GiB" // disagrees with totalRam/physicalRam
	label := factsFrom(conflicting)
	if label.State != "hit" {
		t.Fatalf("state = %q, want hit: fixture must produce a real conflict", label.State)
	}

	priced, _ := conflictBasisOf(label.Basis)
	for _, basis := range priced {
		if hasPrefix(basis, "unregistered_soc:") {
			t.Fatalf("conflictBasisOf = %v kept %q: an unregistered channel is not a "+
				"conflict and must never reach the 30-point deduction", priced, basis)
		}
	}
	// The genuine conflict must survive the exclusion, or it is too broad.
	if !containsString(priced, "ram_dispersion") {
		t.Fatalf("conflictBasisOf = %v dropped the real conflict ram_dispersion", priced)
	}

	// The same exclusion on a registered device, where no gap marker exists at all.
	real := factsFrom(map[string]string{
		"memory.totalRam": "12.00 GiB", "memory.physicalRam": "12.00 GiB",
		"memory.kernelMemTotal":             "7.44 GiB",
		"system.socModel":                   "Tensor",
		"cpu.cpuParts":                      "0x41:0xd05×4 / 0x41:0xd0b×2 / 0x41:0xd44×2",
		"runtime.glesRenderer":              "Immortalis-G715",
		"system.device":                     "corot",
		"environment.overlayDeviceCodename": "oriole",
	})
	if got, _ := conflictBasisOf(real.Basis); !containsString(got, "ram_dispersion") {
		t.Fatalf("conflictBasisOf dropped a real conflict: basis = %v", real.Basis)
	}
}

// A registered SoC must be untouched by this change: its branches all ran, so no
// unregistered_soc: entry may appear.
func TestRedteamRegisteredSocPublishesNoUnregisteredBasis(t *testing.T) {
	label := factsFrom(map[string]string{
		"memory.totalRam": "7.44 GiB", "memory.physicalRam": "7.43 GiB", "memory.kernelMemTotal": "7.44 GiB",
		"system.socModel": "Tensor", "cpu.cpuParts": "0x41:0xd05×4 / 0x41:0xd0b×2 / 0x41:0xd44×2",
		"runtime.glesRenderer": "Mali-G78", "system.device": "oriole",
		"environment.overlayDeviceCodename": "oriole",
		"cpu.cpuCapacity":                   "160/498/1024", "memory.cmaTotal": "652 MiB",
	})
	for _, basis := range label.Basis {
		if hasPrefix(basis, "unregistered_soc:") {
			t.Fatalf("registered SoC published %q; the gap marker must only appear when "+
				"the SoC is unknown", basis)
		}
	}
}

func hasPrefix(value, prefix string) bool {
	return len(value) >= len(prefix) && value[:len(prefix)] == prefix
}
