package main

import (
	"fmt"
	"sort"
	"strings"
	"testing"
)

// /8 的核心测试：DECISIVE_PROFILE_UNMATCHED。
//
// 设计稿在 docs/score/conflict-decisive-design.md，本文按它的 T2–T8 落地。T1（真实报告
// c2bee523 的整份 deviceScore 逐字段不变）由 TestScoreGoldenFreezesRealDevices 承担：
// 黄金文件就是实现前的快照，`git diff backend/cmd/sigmark/testdata` 为空即证明一字未动。
//
// 这个 cap 的存在理由只有一条，而且是被实测逼出来的：
//
//	同一台 Pixel 6，老老实实留着 gs101 的 cpuCapacity/cmaTotal → 74/D
//	把这两个值改成谁也不是的 77/333/999、700 MiB → 80/B
//
// 伪装没有变得更高明，是判定变轻了——唯一能压档的规则要求**正面识别**（foreign_profile
// 命中另一条登记画像），而「改成谁也不是」恰好绕开了正面识别。所以修法不是加权重，而是
// 承认这类矛盾本身就能定性：只要有一条**身份级**通道（MIDR 核集 / GPU 家族）说实测硬件
// 不属于声明的这颗 SoC，那就是另一颗芯片，不是「一台我们没核对的手机」。

// profileUnmatchedReport 是 T3 形态：声明一颗已登记的 SoC（sm8550），实测却是 Tensor G1
// 的核集与 GPU，而 cpuCapacity/cmaTotal 被改成登记表里谁也不是的值。
func profileUnmatchedReport() (map[string]string, map[string]string) {
	values, statuses := pixel6Evidence()
	values["system.socModel"] = "sm8550"
	values["system.boardPlatform"] = "sm8550"
	values["cpu.cpuParts"] = "0x41:0xd44×2 / 0x41:0xd0b×2 / 0x41:0xd05×4"
	values["runtime.glesRenderer"] = "Mali-G78 MP20"
	values["cpu.cpuCapacity"] = "77/333/999"
	values["memory.cmaTotal"] = "700 MiB"
	return values, statuses
}

// T4: 声明已登记、实测谁也不是 → 决定性。
func TestRegisteredSocWithUnmatchedProfileIsDecisive(t *testing.T) {
	values, statuses := profileUnmatchedReport()
	score := scoreDevice(values, statuses)

	if score.Band != bandD {
		t.Fatalf("band = %q, want D: an identity channel says the hardware is not the "+
			"declared chip, and the verdict stayed at %q", score.Band, score.Band)
	}
	caps := capCodes(score)
	if !containsString(caps, "DECISIVE_PROFILE_UNMATCHED") {
		t.Fatalf("caps = %v, want DECISIVE_PROFILE_UNMATCHED; the documented downgrade is back", caps)
	}
	// The cap changes the band, never the number: a reader must still be able to sort.
	if score.Value == nil {
		t.Fatalf("the cap withheld the value; band is already fixed at D, the number is the " +
			"only sort key left")
	}
	// The evidence must name the channel that carried it.
	found := false
	for _, cap := range score.Caps {
		if cap.Code != "DECISIVE_PROFILE_UNMATCHED" {
			continue
		}
		found = true
		if !strings.Contains(cap.Reason, "cpu_core_set") {
			t.Errorf("cap reason does not name cpu_core_set: %q", cap.Reason)
		}
	}
	if !found {
		t.Fatal("no DECISIVE_PROFILE_UNMATCHED cap object")
	}
}

// T5: 对手再多改一步（连 MIDR 与 GLES 渲染器一起改成声明的 sm8550），A′ 就完全失效。
//
// 这条测试的存在意义不是「验证修复」，而是**把未修的那一格钉在案上**：它必须保持
// 「不压档」，直到内核层的另一条交叉证据出现。如果有人为了让它变 D 而放宽触发集合
// （例如把 profile_unset 也算冲突），T2 会立刻红——MI 8 正是靠 profile_unset 存在的。
func TestForgedCpuInfoAndRendererEscapeTheCap(t *testing.T) {
	values, statuses := profileUnmatchedReport()
	values["cpu.cpuParts"] = "0x41:0xd4e×1 / 0x41:0xd4d×3 / 0x41:0xd46×4"
	values["runtime.glesRenderer"] = "Adreno (TM) 750"
	score := scoreDevice(values, statuses)

	if containsString(capCodes(score), "DECISIVE_PROFILE_UNMATCHED") {
		t.Fatalf("the cap fired with every identity channel forged; T5 is still open and the "+
			"rule must not pretend otherwise: %+v", score.Caps)
	}
	if score.Band == bandD {
		t.Errorf("band = D without any identity conflict; something else is charging this fixture")
	}
	// And the open gap must be visible as a gap: capacity/cmaTotal were compared to nothing.
	unset := gapKeysByReason(score, scoreReasonProfileUnset)
	if !containsString(unset, "cpu.cpuCapacity") {
		t.Errorf("PROFILE_UNSET does not name cpu.cpuCapacity: %v — the reader would think "+
			"the capacity channel was checked", unset)
	}
}

// T2: MI 8 必须一分不动，且它的 PROFILE_UNSET 缺口必须还在。
//
// 这两个断言是一体的。缺口没了就说明有人为了让 T3 通过而删掉了记账，而不是修好了规则。
func TestMi8KeepsItsHundredAndItsGap(t *testing.T) {
	values, statuses := mi8Evidence()
	score := scoreDevice(values, statuses)

	if score.Value == nil || *score.Value != 100 || score.Band != bandA {
		t.Fatalf("MI 8 = %v/%q, want 100/A: a rule that touches the honest anchor is wrong",
			score.Value, score.Band)
	}
	if caps := capCodes(score); len(caps) != 0 {
		t.Fatalf("MI 8 collected caps %v", caps)
	}
	if keys := gapKeysByReason(score, scoreReasonProfileUnset); !containsString(keys, "memory.cmaTotal") {
		t.Fatalf("MI 8 lost its memory.cmaTotal PROFILE_UNSET gap: %v — deleting the "+
			"bookkeeping is not the same as fixing the rule", keys)
	}
}

// T3: 诚实 Pixel 6 只有一个 cap，而且不是新那条。
//
// 它同时锁住 R2：pixel6Evidence 的 basis 里既有 foreign_profile: 又有 cpu_core_set 冲突，
// 如果新 cap 写在 switch 外而不是 `else if` 里，这份 fixture 会拿到两个 cap。
func TestPixel6GoldenCapsStaySingular(t *testing.T) {
	values, statuses := pixel6Evidence()
	score := scoreDevice(values, statuses)

	caps := capCodes(score)
	if len(caps) != 1 || caps[0] != "DECISIVE_FOREIGN_PROFILE" {
		t.Fatalf("caps = %v, want exactly [DECISIVE_FOREIGN_PROFILE]; two caps for one fact "+
			"violates R2", caps)
	}
	for _, cap := range score.Caps {
		if cap.Code == "DECISIVE_PROFILE_UNMATCHED" {
			t.Fatalf("the honest Pixel 6 fixture also collected the new cap: %+v", score.Caps)
		}
	}
}

// T6: RAM 离散单独一条永远不许决定性。
//
// 这是反向护栏。诚实设备的三个 RAM 读数天然不相等（kernelMemTotal 总小于 totalRam），
// 仓库里就有实测 38% 离散的诚实 Pixel 6。谁要是为了多堵一格把 ram_dispersion 加进触发
// 集合，这条必须红。
func TestRamDispersionAloneIsNeverDecisive(t *testing.T) {
	score := scoreDevice(map[string]string{
		"system.boardPlatform":  "gs101",
		"cpu.cpuParts":          "0x41:0xd44×2 / 0x41:0xd0b×2 / 0x41:0xd05×4",
		"runtime.glesRenderer":  "Mali-G78 MP20",
		"cpu.cpuCapacity":       "160/498/1024",
		"memory.cmaTotal":       "652 MiB",
		"memory.totalRam":       "12.00 GiB",
		"memory.physicalRam":    "7.44 GiB",
		"memory.kernelMemTotal": "7.44 GiB",
	}, nil)

	if caps := capCodes(score); len(caps) != 0 {
		t.Fatalf("a 38%% RAM dispersion on an otherwise honest gs101 collected caps %v; "+
			"ram_dispersion fires on real handsets and must never be decisive", caps)
	}
	if score.Band == bandD {
		t.Errorf("band = D from ram_dispersion alone")
	}
}

// ---- T7: 登记表自证 ---------------------------------------------------------

// honestRenderer maps a registered GPU token to a plausible GLES renderer that contains it.
// The registry matches by substring on the lowercased renderer, so the token itself would
// work; these are the strings real machines actually report, which makes a failure message
// readable to whoever has to fix the registry.
func honestRenderer(gpu string) string {
	switch gpu {
	case "mali-g78":
		return "Mali-G78 MP20"
	case "mali-g715":
		return "Mali-G715-Immortalis MC11"
	case "immortalis-g715":
		return "Immortalis-G715 MC11"
	case "adreno":
		return "Adreno (TM) 750"
	}
	return gpu
}

// measuredAtoms pins what a *real* machine of this SoC reports, independent of the registry.
//
// This table is what makes T7 able to catch a registry typo, and it took one failed mutation to
// find out: when the honest reading is derived from socProfiles, deleting a MIDR part deletes it
// from the fixture too, the two stay consistent, and the guard stays green. Self-consistency is
// not evidence. So for every SoC we have actually captured, the parts and the renderer are
// written here as constants — gs101 from the Pixel 6 anchor (pixel6Evidence, report 745264e0),
// sdm845 from the MI 8 anchor (mi8Evidence).
//
// SoCs with no capture are absent on purpose: inventing a part list for them would be the same
// mistake as guessing their capacities. For those the fixture falls back to the registry and the
// assertion degrades to "the entry is internally consistent", which is stated plainly below.
var measuredAtoms = map[string]struct {
	cores      []string
	renderer   string
	capacities string
	cmaMiB     int
}{
	"gs101": {
		cores: []string{"0xd44", "0xd0b", "0xd05"}, renderer: "Mali-G78 MP20",
		capacities: "160/498/1024", cmaMiB: 652,
	},
	"sdm845": {cores: []string{"0x802", "0x803"}, renderer: "Adreno (TM) 630"},
}

// honestProfileValues builds the capture an honest machine with this SoC would produce.
func honestProfileValues(id string) map[string]string {
	var cores []string
	var renderer, capacities string
	cmaMiB := 0
	if atoms, ok := measuredAtoms[id]; ok {
		cores, renderer, capacities, cmaMiB = atoms.cores, atoms.renderer, atoms.capacities, atoms.cmaMiB
	} else {
		profile := socProfiles[id]
		for part := range profile.cores {
			cores = append(cores, part)
		}
		renderer = honestRenderer(profile.gpus[0])
		capacities, cmaMiB = profile.capacities, profile.cmaMiB
	}
	sort.Strings(cores)
	parts := make([]string, 0, len(cores))
	for _, part := range cores {
		parts = append(parts, "0x41:"+part+"×2")
	}
	values := map[string]string{
		"system.boardPlatform": id,
		"cpu.cpuParts":         strings.Join(parts, " / "),
		"runtime.glesRenderer": renderer,
	}
	if capacities != "" {
		values["cpu.cpuCapacity"] = capacities
	}
	if cmaMiB != 0 {
		values["memory.cmaTotal"] = fmt.Sprintf("%d MiB", cmaMiB)
	}
	return values
}

// T7 是 A′ 唯一的新失败模式的护栏。
//
// 现有三条 cap 对登记表写错是宽容的：FOREIGN_PROFILE 要「恰好等于另一条画像」，写错只是
// 漏判。DECISIVE_PROFILE_UNMATCHED 相反——它要求「核集与登记条目无交集」，所以登记表少写
// 一个 MIDR part，诚实设备就会被判 D。这条测试对每个条目构造一份诚实读数，断言每个都
// not_observed 且零 cap。**改登记表的人先跑它。**
//
// 覆盖强度分两档，必须分清（否则会误以为四个没有真机样本的条目也被验证过）：
//
//   - gs101 / sdm845：读数取自真机常量（measuredAtoms），能抓到登记表少写或写错 part。
//   - 其余四个：读数从登记表本身推导，只能证明「条目自洽」，抓不到漏写。补真机样本的
//     那一天，把它们搬进 measuredAtoms，这条测试才真正对它们生效。
func TestEveryRegisteredSocConfirmsItsOwnProfile(t *testing.T) {
	if len(socProfiles) == 0 {
		t.Fatal("registry is empty; this guard would pass vacuously")
	}
	ids := make([]string, 0, len(socProfiles))
	for id := range socProfiles {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	// The two captured anchors must stay in the table: dropping one silently downgrades this
	// test to the self-consistent-only form for the most important SoC in the product.
	for _, id := range []string{"gs101", "sdm845"} {
		if _, ok := measuredAtoms[id]; !ok {
			t.Fatalf("%s is registered but has no measured atoms; T7 would only prove "+
				"self-consistency for it", id)
		}
	}

	for _, id := range ids {
		values := honestProfileValues(id)
		labels := profileSignals(scoreFixture(values, nil))
		hardware, ok := scoreLabelByCode(labels, "hardware_declaration_conflict")
		if !ok {
			t.Fatalf("%s: no hardware label at all", id)
		}
		if hardware.State != "not_observed" {
			t.Errorf("%s: honest capture graded %q, want not_observed: basis=%v\n"+
				"the registry entry and the honest reading no longer agree — fix the entry, "+
				"do not loosen the cap", id, hardware.State, hardware.Basis)
		}
		score := buildDeviceScore(scoreFixture(values, nil), labels, 0)
		for _, cap := range score.Caps {
			if cap.Code == "DECISIVE_PROFILE_UNMATCHED" {
				t.Errorf("%s: honest capture convicted: %q", id, cap.Reason)
			}
		}
	}
}

// T7 的牙齿：它必须能抓到「期望值写错」，而抓不到的东西必须写清楚。
//
// 2026-11-28 更新：`cpu_core_set` 的语义从「至少一个 part 对得上就算属于这颗 SoC」改成
// 「测到的 part 必须全部属于该 SoC，且集合相等才算确认」。旧语义会在登记表里出现**共享
// part** 的新条目时变成漏洞：真机实测一台 Tensor G1 设备声明 sm8350，因 {0xd05,0xd44} 重叠
// 而通过。因此现在三种结局分开：
//
//	测到登记表里没有的 part   → 冲突（这才是「不是这颗 SoC」的定义）
//	集合相等                  → 确认
//	测到的是真子集            → 证据不足（cpuinfo 可能被截断，不能反过来定罪）
//
// 这条测试把边界钉成三句可执行的断言：写错**期望值**（capacities）必须红；登记表**少写**
// 一个 part（设备测到了多出来的 part）也必须红——这正是抓错字的能力；而**读数**是真子集时
// 不判冲突、只记缺口。
func TestProfileGuardCatchesAWrittenWrongExpectation(t *testing.T) {
	saved := socProfiles["gs101"]
	dropped := saved
	dropped.cores = set() // 完全认不出这台机器
	honest := honestProfileValues("gs101")

	// 1) 期望值写错（capacities 与真机读数不同）→ 必须判冲突，且必须出 cap。
	corrupted := saved
	corrupted.capacities = "1/2/3"
	socProfiles["gs101"] = corrupted
	labels := profileSignals(scoreFixture(honest, nil))
	hardware, _ := scoreLabelByCode(labels, "hardware_declaration_conflict")
	score := buildDeviceScore(scoreFixture(honest, nil), labels, 0)
	socProfiles["gs101"] = saved
	if hardware.State != "hit" {
		t.Fatalf("a corrupted capacities expectation left the label at %q; T7 cannot catch a "+
			"registry typo and the guard is decorative", hardware.State)
	}
	// 但**不会**出 cap，因为 cpu_capacity_mismatch 按裁定不在触发集合里（缺同 SoC 异 OEM
	// 实测样本）。这条断言把两件事分开：登记表写错会被标签抓到、会让 T7 变红，但这个 cap
	// 不负责它。等第二条 OEM 样本到位、capacity 进入触发集合时，这条断言会自己变红。
	if containsString(capCodes(score), "DECISIVE_PROFILE_UNMATCHED") {
		t.Fatalf("cpu_capacity_mismatch now produces a cap; the exclusion decision changed and "+
			"SECURITY-SCORE.md §6.1 must be updated in the same commit: %+v", score.Caps)
	}

	// 2) 一个 part 都认不出 → 必然判冲突（空交集，这才是 cpu_core_set 的定义）。
	socProfiles["gs101"] = dropped
	labels = profileSignals(scoreFixture(honest, nil))
	hardware, _ = scoreLabelByCode(labels, "hardware_declaration_conflict")
	socProfiles["gs101"] = saved
	if hardware.State != "hit" {
		t.Fatalf("an empty core set did not conflict: %q %v", hardware.State, hardware.Basis)
	}

	// 3) 登记表少写单个 part → 设备测到了登记表里没有的 part，按新语义必须判冲突。
	//    这正是「登记表错字」与「设备不是这颗 SoC」共用的那条判据，也是 sm8350 那个漏洞
	//    的封口：Tensor G1 声明 sm8350 时，0xd0b 不在 sm8350 的核集里，冲突必然发生。
	oneMissing := saved
	oneMissing.cores = set("0xd0b", "0xd05") // 少了 0xd44
	socProfiles["gs101"] = oneMissing
	labels = profileSignals(scoreFixture(honest, nil))
	hardware, _ = scoreLabelByCode(labels, "hardware_declaration_conflict")
	socProfiles["gs101"] = saved
	if hardware.State != "hit" {
		t.Fatalf("a registry entry missing one part left the verdict at %q (basis %v): a measured "+
			"part the declared SoC does not have must conflict", hardware.State, hardware.Basis)
	}

	// 4) 反方向：设备只读到真子集 → 不判冲突，只记缺口。cpuinfo 可能被截断，读得少不是罪。
	partialValues := honestProfileValues("gs101")
	partialValues["cpu.cpuParts"] = "0x41:0xd0b×2 / 0x41:0xd05×4" // 少了 0xd44
	labels = profileSignals(scoreFixture(partialValues, nil))
	hardware, _ = scoreLabelByCode(labels, "hardware_declaration_conflict")
	if hardware.State == "hit" {
		t.Fatalf("a truncated cpuinfo reading was charged as a conflict: basis %v", hardware.Basis)
	}
	if !containsString(hardware.Basis, "profile_unset:cpu.cpuParts") {
		t.Fatalf("a partial core reading must publish a gap, got basis %v", hardware.Basis)
	}

	if got := socProfiles["gs101"]; got.capacities != saved.capacities || got.cmaMiB != saved.cmaMiB ||
		len(got.cores) != len(saved.cores) {
		t.Fatal("registry not restored; this test mutates package state and must not leak it")
	}
}

// The mirror of T7, and the reason it is safe to add SoCs: every entry must be distinguishable
// from every other entry on at least one identity channel.
func TestRegisteredSocsAreDistinguishableFromEachOther(t *testing.T) {
	ids := make([]string, 0, len(socProfiles))
	for id := range socProfiles {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, declared := range ids {
		for _, measured := range ids {
			if declared == measured {
				continue
			}
			values := honestProfileValues(measured)
			values["system.boardPlatform"] = declared
			delete(values, "cpu.cpuCapacity")
			delete(values, "memory.cmaTotal")
			score := scoreDevice(values, nil)
			if !containsString(capCodes(score), "DECISIVE_PROFILE_UNMATCHED") {
				// Same cores and same GPU family is a legitimate alias (mt6985/sm8550 share
				// the Cortex-X3 part set); only assert when the two entries differ on an
				// identity channel the capture actually carries.
				sharedCores, sharedGPU := false, false
				for part := range socProfiles[measured].cores {
					if socProfiles[declared].cores[part] {
						sharedCores = true
					}
				}
				a := strings.Join(socProfiles[measured].gpus, ",")
				b := strings.Join(socProfiles[declared].gpus, ",")
				sharedGPU = a == b
				if !sharedCores || !sharedGPU {
					t.Errorf("%s's hardware under a %s declaration was not convicted; the two "+
						"registry entries are indistinguishable to the identity channels",
						measured, declared)
				}
			}
		}
	}
}

// ---- T8: cap 契约 ----------------------------------------------------------

// The decisive cap list is a contract: docs/SECURITY-SCORE.md §2.3 names every one, and the
// frontend renders the code verbatim. A cap nobody documented is a verdict an operator
// cannot look up.
func TestDecisiveCapContract(t *testing.T) {
	documented := []string{
		"DECISIVE_VIRTUAL_BUILD",
		"DECISIVE_IDENTITY_APP_UID",
		"DECISIVE_FOREIGN_PROFILE",
		"DECISIVE_PROFILE_UNMATCHED",
	}
	// Reachability, one fixture per code: a documented cap no input can produce is dead text.
	reach := map[string]deviceScore{
		"DECISIVE_VIRTUAL_BUILD":     scoreDevice(map[string]string{"cpu.hardware": "goldfish", "system.product": "sdk_gphone_x86", "system.device": "generic_x86"}, nil),
		"DECISIVE_IDENTITY_APP_UID":  scoreDevice(map[string]string{"system.model": "23078PND5G", "system.propertyModel": "Pixel 6", "system.device": "corot", "system.propertyDevice": "corot", "system.api": "34"}, nil),
		"DECISIVE_FOREIGN_PROFILE":   func() deviceScore { v, s := pixel6Evidence(); return scoreDevice(v, s) }(),
		"DECISIVE_PROFILE_UNMATCHED": func() deviceScore { v, s := profileUnmatchedReport(); return scoreDevice(v, s) }(),
	}
	for _, code := range documented {
		score, ok := reach[code]
		if !ok {
			t.Fatalf("%s has no reachability fixture", code)
		}
		if !containsString(capCodes(score), code) {
			t.Errorf("%s is documented but no fixture produced it; the contract is stale", code)
		}
	}
	// And nothing undocumented: guard against a cap added in code only.
	allowed := map[string]bool{}
	for _, code := range documented {
		allowed[code] = true
	}
	for _, score := range reach {
		for _, cap := range capCodes(score) {
			if !allowed[cap] {
				t.Errorf("%q is emitted but absent from the documented cap list", cap)
			}
		}
	}
}
