package main

import (
	"strings"
	"testing"
)

// authenticity 轴的验收。这个文件只做五件事，每件都对应一条真实可用性风险：
//
//  1. 六对判据各自的 agree / conflict / unknown 都是表驱动的 (§TestAuthenticityPairs)。
//     一对判据只有一次实测是不够的：伪装报告最常走的路径不是「矛盾被认出」，而是
//     「一个读数被抹掉，于是判据沉默」，所以每一对都必须钉住「缺一侧记 unknown」。
//  2. 汇总规则（任一对 conflict → contradictory；一对都判不了 → unknown）单独钉
//     (§TestAuthenticitySummaryRules)。它和逐对判定是两件事，混在一张表里会互相对冲。
//  3. 证据行数是 wire 契约：8 行、名字固定、state 只有三态、detail 不许为空
//     (§TestAuthenticityEvidenceShape)。前端原样显示这些字符串。
//  4. 字段集 <26 时环境对跳过但其余照判 (§TestAuthenticityTracksTheFieldSetGate)。
//  5. band 与 value 一个字节都不许动 (§TestAuthenticityLeavesBandAndValueAlone)。
//     这条是本轮最容易被后来者破坏的约束：真伪轴一旦「顺手」折进分数，
//     低分与真伪不明就再也分不开了。
//
// 另外一条独有样本：真实矛盾形状（SM-S911B + Tensor 核集 + Pixel 容量 + oriole），
// 见 §TestAuthenticityReproducesTheRealSamsungDisguise。

// authenticityOf 是一次完整判定里的真伪轴，字段集按现行 29 处理。
func authenticityOf(values, statuses map[string]string) scoreAuthenticity {
	return authenticityOfFieldSet(values, statuses, 29)
}

// authenticityOfFieldSet 让字段集可指定。字段集只影响环境那一对，其它对必须照判——
// 这正是 §TestAuthenticityTracksTheFieldSetGate 要证的事。
func authenticityOfFieldSet(values, statuses map[string]string, fieldSetVersion int) scoreAuthenticity {
	parameters := scoreFixture(values, statuses)
	return buildDeviceScoreForFieldSet(parameters, profileSignals(parameters), 0, fieldSetVersion).Authenticity
}

// authenticityPairOf 取某一对判据的证据行。找不到直接失败：pair 名是契约，
// 悄悄改名会让前端显示空行而不是红一条测试。
func authenticityPairOf(t *testing.T, auth scoreAuthenticity, pair string) authenticityPair {
	t.Helper()
	for _, row := range auth.Evidence {
		if row.Pair == pair {
			return row
		}
	}
	t.Fatalf("evidence 里没有 %q 这一对（共 %d 行）", pair, len(auth.Evidence))
	return authenticityPair{}
}

// The table is grouped by pair so a failure names the judgement that broke, not just a
// fixture. Every pair gets at least one agree, one conflict and one unknown, because the
// three arms are three different claims and only the conflict arm is allowed to convict.
func TestAuthenticityPairs(t *testing.T) {
	tensorParts := "0x41:0xd05×4 / 0x41:0xd0b×2 / 0x41:0xd44×2"
	cases := []struct {
		name   string
		pair   string
		values map[string]string
		status map[string]string
		want   string
		detail string // substring the detail must contain
	}{
		// ---- 第 1 对：机型名/代号 ↔ 核集 -------------------------------------
		// 这一对查的是 authenticity_model_cores.go 的私有表，不是 socAliases：型号与代号
		// （Pixel 6 / oriole）本来就不该出现在共享的 SoC 登记表里——declaredSoc 还查
		// cpu.hardware，混进去会让 band/value 跟着动。
		{
			name:   "both the model and the codename name the core set's SoC",
			pair:   authenticityPairModelCores,
			values: map[string]string{"system.model": "Pixel 6", "system.device": "oriole", "cpu.cpuParts": tensorParts},
			want:   authenticityPairAgree,
			detail: "完全一致",
		},
		{
			name: "only the model is registered and it matches the core set",
			// MI 9 SE 在表里（sdm710），grus 不在；核集与 sdm710 的登记核集精确相等。
			pair:   authenticityPairModelCores,
			values: map[string]string{"system.model": "MI 9 SE", "system.device": "grus", "cpu.cpuParts": "0x51:0x802×4 / 0x51:0x803×4"},
			want:   authenticityPairAgree,
			detail: "未参与本次比对",
		},
		{
			name: "the model and the codename point at two different SoCs",
			// H5 的真实形状：NE2213（一加 10 Pro，SM8450）自称 lemonadep（一加 9 Pro，SM8350）。
			// 两侧都登记且交集为空 → conflict，不需要核集也能判。
			pair:   authenticityPairModelCores,
			values: map[string]string{"system.model": "NE2213", "system.device": "lemonadep", "cpu.cpuParts": "0x41:0xd46×4 / 0x41:0xd47×3 / 0x41:0xd48×1"},
			want:   authenticityPairConflict,
			detail: "两颗不同的硅",
		},
		{
			name:   "model names another chip than the core set",
			pair:   authenticityPairModelCores,
			values: map[string]string{"system.model": "Pixel 6", "system.device": "oriole", "cpu.cpuParts": "0x51:0x802×4 / 0x51:0x803×4"},
			want:   authenticityPairConflict,
			detail: "0x802",
		},
		{
			name:   "an unregistered model name is a gap, not a contradiction",
			pair:   authenticityPairModelCores,
			values: map[string]string{"system.model": "SM-S911B", "system.device": "dm1q", "cpu.cpuParts": tensorParts},
			want:   authenticityPairUnknown,
			detail: "型号/代号不在映射表里（登记缺口",
		},
		{
			name:   "no model declaration at all",
			pair:   authenticityPairModelCores,
			values: map[string]string{"cpu.cpuParts": tensorParts},
			want:   authenticityPairUnknown,
			detail: "没有声明值",
		},
		{
			name:   "core set missing on a named chip",
			pair:   authenticityPairModelCores,
			values: map[string]string{"system.model": "Pixel 6"},
			status: map[string]string{"cpu.cpuParts": "UNAVAILABLE"},
			want:   authenticityPairUnknown,
			detail: "cpu.cpuParts 未读到",
		},
		{
			name: "a proper subset is not an exact match",
			pair: authenticityPairModelCores,
			// 这一对要求核集精确等于登记核集；子集既证明不了、也对不上，所以记 conflict。
			// （第 2 对的 coresPair 把子集记 unknown，两种规则刻意不同，见实现注释。）
			values: map[string]string{"system.model": "Pixel 6", "cpu.cpuParts": "0x41:0xd05×4"},
			want:   authenticityPairConflict,
			detail: "真子集",
		},

		// ---- 第 2 对：SoC/主板声明 ↔ 核集 ------------------------------------
		{
			name: "board platform matches the core set",
			pair: authenticityPairSocCores,
			values: map[string]string{
				"system.board": "sdm845", "cpu.cpuParts": "0x51:0x802×4 / 0x51:0x803×4",
			},
			want:   authenticityPairAgree,
			detail: "完全一致",
		},
		{
			name: "socModel SM8550 against a Tensor core set",
			pair: authenticityPairSocCores,
			values: map[string]string{
				"system.socModel": "SM8550", "cpu.cpuParts": tensorParts,
			},
			want:   authenticityPairConflict,
			detail: "不属于声明的芯片",
		},
		{
			name: "an unregistered socModel stays unknown",
			pair: authenticityPairSocCores,
			values: map[string]string{
				"system.socModel": "Exynos 2400", "cpu.cpuParts": tensorParts,
			},
			want:   authenticityPairUnknown,
			detail: "覆盖缺口",
		},
		{
			name:   "declared board with no core parts",
			pair:   authenticityPairSocCores,
			values: map[string]string{"system.board": "gs101"},
			status: map[string]string{"cpu.cpuParts": "RESTRICTED"},
			want:   authenticityPairUnknown,
			detail: "系统拒绝读取",
		},

		// ---- 第 3 对（容量）：声明 SoC ↔ cpuScale ----------------------------
		{
			name:   "capacity equals the declared SoC's own baseline",
			pair:   authenticityPairCapacity,
			values: map[string]string{"system.socModel": "gs101", "cpu.cpuCapacity": "160/498/1024"},
			want:   authenticityPairAgree,
			detail: "登记值一致",
		},
		{
			name: "capacity equals another registered SoC's baseline",
			pair: authenticityPairCapacity,
			// The disguise template's signature: declared Dimensity, but the numbers are
			// a Pixel 6's, exactly.
			values: map[string]string{"system.socModel": "Dimensity 9200+", "cpu.cpuCapacity": "160/498/1024"},
			want:   authenticityPairConflict,
			detail: "gs101",
		},
		{
			name:   "capacity matches neither side of a fully specified SoC",
			pair:   authenticityPairCapacity,
			values: map[string]string{"system.socModel": "gs101", "cpu.cpuCapacity": "100/200/300"},
			want:   authenticityPairConflict,
			detail: "不一致",
		},
		{
			name:   "registered SoC with no capacity baseline is our gap, not a conflict",
			pair:   authenticityPairCapacity,
			values: map[string]string{"system.socModel": "SM8550", "cpu.cpuCapacity": "100/200/300"},
			want:   authenticityPairUnknown,
			detail: "登记缺口",
		},
		{
			name:   "no declaration and no foreign match",
			pair:   authenticityPairCapacity,
			values: map[string]string{"cpu.cpuCapacity": "100/200/300"},
			want:   authenticityPairUnknown,
			detail: "没有声明 SoC",
		},
		{
			name:   "capacity unreadable",
			pair:   authenticityPairCapacity,
			values: map[string]string{"system.socModel": "gs101"},
			status: map[string]string{"cpu.cpuCapacity": "UNAVAILABLE"},
			want:   authenticityPairUnknown,
			detail: "采样时未取得读数",
		},

		// ---- 第 3 对（CMA）：声明 SoC ↔ memory.cmaTotal ----------------------
		{
			name:   "cma equals the declared SoC's own baseline",
			pair:   authenticityPairCMA,
			values: map[string]string{"system.socModel": "gs101", "memory.cmaTotal": "652 MiB"},
			want:   authenticityPairAgree,
			detail: "登记值一致",
		},
		{
			name:   "cma equals another registered SoC's baseline",
			pair:   authenticityPairCMA,
			values: map[string]string{"system.socModel": "Dimensity 9200+", "memory.cmaTotal": "652 MiB"},
			want:   authenticityPairConflict,
			detail: "gs101",
		},
		{
			name:   "cma matches neither side of a fully specified SoC",
			pair:   authenticityPairCMA,
			values: map[string]string{"system.socModel": "gs101", "memory.cmaTotal": "300 MiB"},
			want:   authenticityPairConflict,
			detail: "不一致",
		},
		{
			name:   "registered SoC with no CMA baseline is our gap",
			pair:   authenticityPairCMA,
			values: map[string]string{"system.socModel": "SM8550", "memory.cmaTotal": "300 MiB"},
			want:   authenticityPairUnknown,
			detail: "登记缺口",
		},
		{
			name:   "cma answered in a unit we cannot parse",
			pair:   authenticityPairCMA,
			values: map[string]string{"system.socModel": "gs101", "memory.cmaTotal": "not-a-size"},
			want:   authenticityPairUnknown,
			detail: "解析缺口",
		},

		// ---- 第 4 对：声明 SoC ↔ GPU 族 --------------------------------------
		{
			name:   "renderer falls inside the declared GPU family",
			pair:   authenticityPairGPU,
			values: map[string]string{"system.socModel": "gs101", "runtime.glesRenderer": "Mali-G78 MP20"},
			want:   authenticityPairAgree,
			detail: "mali-g78",
		},
		{
			name:   "renderer names a foreign GPU family",
			pair:   authenticityPairGPU,
			values: map[string]string{"system.socModel": "gs101", "runtime.glesRenderer": "Adreno (TM) 740"},
			want:   authenticityPairConflict,
			detail: "Adreno",
		},
		{
			name:   "unregistered SoC has no GPU family to compare against",
			pair:   authenticityPairGPU,
			values: map[string]string{"system.socModel": "Exynos 2400", "runtime.glesRenderer": "Xclipse 940"},
			want:   authenticityPairUnknown,
			detail: "未登记",
		},
		{
			name:   "renderer unreadable",
			pair:   authenticityPairGPU,
			values: map[string]string{"system.socModel": "gs101"},
			status: map[string]string{"runtime.glesRenderer": "UNAVAILABLE"},
			want:   authenticityPairUnknown,
			detail: "runtime.glesRenderer 未读到",
		},

		// ---- 第 5 对：device ↔ overlay 代号 ----------------------------------
		{
			name: "device and overlay codename agree",
			pair: authenticityPairOverlay,
			values: map[string]string{
				"system.device": "oriole", "environment.overlayDeviceCodename": "oriole",
			},
			want:   authenticityPairAgree,
			detail: "同一个",
		},
		{
			name: "a rewritten codename disagrees with the image's overlay name",
			pair: authenticityPairOverlay,
			values: map[string]string{
				"system.device": "dm1q", "environment.overlayDeviceCodename": "oriole",
			},
			want:   authenticityPairConflict,
			detail: "代号被改过",
		},
		{
			name:   "overlay side unreadable is unknown, never agree",
			pair:   authenticityPairOverlay,
			values: map[string]string{"system.device": "corot"},
			status: map[string]string{"environment.overlayDeviceCodename": "UNAVAILABLE"},
			want:   authenticityPairUnknown,
			detail: "缺 environment.overlayDeviceCodename 一侧",
		},
		{
			name:   "device side unreadable",
			pair:   authenticityPairOverlay,
			values: map[string]string{"environment.overlayDeviceCodename": "corot"},
			status: map[string]string{"system.device": "RESTRICTED"},
			want:   authenticityPairUnknown,
			detail: "缺 system.device 一侧",
		},

		// ---- 第 6 对：同一份声明被读两遍 ------------------------------------
		{
			name:   "Build.MODEL and the property agree",
			pair:   authenticityPairModelProp,
			values: map[string]string{"system.model": "MI 8", "system.propertyModel": "MI 8"},
			want:   authenticityPairAgree,
			detail: "一致",
		},
		{
			name:   "Build.MODEL and the property disagree",
			pair:   authenticityPairModelProp,
			values: map[string]string{"system.model": "23078PND5G", "system.propertyModel": "Pixel 6"},
			want:   authenticityPairConflict,
			detail: "同一份声明被读出了两个值",
		},
		{
			name:   "one side missing is unknown, not agreement",
			pair:   authenticityPairModelProp,
			values: map[string]string{"system.model": "MI 8"},
			status: map[string]string{"system.propertyModel": "UNAVAILABLE"},
			want:   authenticityPairUnknown,
			detail: "缺一侧记 unknown 而不是 agree",
		},
		{
			name:   "device and propertyDevice agree",
			pair:   authenticityPairDeviceProp,
			values: map[string]string{"system.device": "corot", "system.propertyDevice": " COROT "},
			want:   authenticityPairAgree,
			detail: "一致",
		},
		{
			name:   "device and propertyDevice disagree",
			pair:   authenticityPairDeviceProp,
			values: map[string]string{"system.device": "dm1q", "system.propertyDevice": "oriole"},
			want:   authenticityPairConflict,
			detail: "不一致",
		},
	}
	for _, c := range cases {
		c := c
		t.Run(c.name, func(t *testing.T) {
			auth := authenticityOf(c.values, c.status)
			row := authenticityPairOf(t, auth, c.pair)
			if row.State != c.want {
				t.Fatalf("%s: state = %q, want %q（detail: %s）", c.pair, row.State, c.want, row.Detail)
			}
			if !strings.Contains(row.Detail, c.detail) {
				t.Fatalf("%s: detail = %q, want it to contain %q", c.pair, row.Detail, c.detail)
			}
		})
	}
}

// The aggregation rule is asymmetric on purpose, and each arm is asserted separately:
// one conflict outweighs every agreement, and zero judged pairs is unknown — never consistent.
func TestAuthenticitySummaryRules(t *testing.T) {
	t.Run("any conflict makes the whole axis contradictory", func(t *testing.T) {
		// Everything else agrees: model/propertyModel, device/propertyDevice, CPU family,
		// CMA — the only disagreement is the compute-weight profile.
		values := map[string]string{
			"system.model": "Tensor", "system.propertyModel": "Tensor",
			"system.device": "oriole", "system.propertyDevice": "oriole",
			"environment.overlayDeviceCodename": "oriole",
			"memory.cmaTotal":                   "652 MiB",
			"cpu.cpuCapacity":                   "100/200/300",
			"system.socModel":                   "gs101",
		}
		auth := authenticityOf(values, nil)
		if auth.State != authenticityContradictory {
			t.Fatalf("state = %q, want %q（一对矛盾必须压过其余一致）", auth.State, authenticityContradictory)
		}
		if !strings.Contains(auth.Note, "没有参与 band 与 value 的计算") {
			t.Fatalf("note = %q, want it to say the axis is additive, not a weight", auth.Note)
		}
	})
	t.Run("nothing judged is unknown, and says so", func(t *testing.T) {
		auth := authenticityOf(map[string]string{}, nil)
		if auth.State != authenticityUnknown {
			t.Fatalf("state = %q, want %q（没有一对能判时不许说一致）", auth.State, authenticityUnknown)
		}
		if !strings.Contains(auth.Note, "未知不是一致") {
			t.Fatalf("note = %q, want it to spell out that unknown is not agreement", auth.Note)
		}
	})
	t.Run("only agreements make it consistent without claiming a real device", func(t *testing.T) {
		values := map[string]string{
			"system.model": "MI 8", "system.propertyModel": "MI 8",
			"system.device": "dipper", "system.propertyDevice": "dipper",
		}
		auth := authenticityOf(values, nil)
		if auth.State != authenticityConsistent {
			t.Fatalf("state = %q, want %q", auth.State, authenticityConsistent)
		}
		if !strings.Contains(auth.Note, "不等于证明是真机") {
			t.Fatalf("note = %q, want it to refuse the stronger claim", auth.Note)
		}
	})
}

// The evidence list is a wire contract: the frontend renders these strings verbatim and
// branches on the three states, so its length, names and value set must not drift.
func TestAuthenticityEvidenceShape(t *testing.T) {
	auth := authenticityOf(map[string]string{}, nil)
	want := []string{
		authenticityPairModelCores,
		authenticityPairSocCores,
		authenticityPairCapacity,
		authenticityPairCMA,
		authenticityPairGPU,
		authenticityPairOverlay,
		authenticityPairModelProp,
		authenticityPairDeviceProp,
	}
	if len(auth.Evidence) != len(want) {
		t.Fatalf("evidence rows = %d, want %d", len(auth.Evidence), len(want))
	}
	for i, pair := range want {
		if auth.Evidence[i].Pair != pair {
			t.Errorf("evidence[%d].pair = %q, want %q（顺序也是契约）", i, auth.Evidence[i].Pair, pair)
		}
	}
	for _, row := range auth.Evidence {
		switch row.State {
		case authenticityPairAgree, authenticityPairConflict, authenticityPairUnknown:
		default:
			t.Errorf("%s: state = %q, not one of agree/conflict/unknown", row.Pair, row.State)
		}
		if strings.TrimSpace(row.Detail) == "" {
			t.Errorf("%s: empty detail — a verdict without its reason cannot be reviewed", row.Pair)
		}
	}
	if !strings.Contains(auth.Note, "未知") {
		t.Errorf("note = %q, want a one-sentence conclusion", auth.Note)
	}
}

// Field set <26 has no environment channel (system.bootQemu arrives at 26, and the overlay
// codename at 23). The axis must still be produced — it does not rest on the environment
// axis — but that one pair must be skipped and say why. The other pairs are unaffected:
// this is the assertion that stops a field-set gate from silently swallowing the axis.
func TestAuthenticityTracksTheFieldSetGate(t *testing.T) {
	values, statuses := pixel6Evidence()
	for _, fieldSet := range []int{24, 25} {
		auth := authenticityOfFieldSet(values, statuses, fieldSet)
		overlay := authenticityPairOf(t, auth, authenticityPairOverlay)
		if overlay.State != authenticityPairUnknown {
			t.Fatalf("fs=%d: overlay pair = %q, want unknown（没有环境通道就不许判这一对）", fieldSet, overlay.State)
		}
		if !strings.Contains(overlay.Detail, "没有环境通道") {
			t.Fatalf("fs=%d: overlay detail = %q, want it to name the missing channel", fieldSet, overlay.Detail)
		}
		if !strings.Contains(auth.Note, "涉及环境的那一对跳过未判") {
			t.Fatalf("fs=%d: note = %q, want it to mention the skipped pair", fieldSet, auth.Note)
		}
	}
	// The remaining pairs are judged exactly as they are at fs=29 — the gate is narrow.
	gated := authenticityOfFieldSet(values, statuses, 25)
	full := authenticityOfFieldSet(values, statuses, 29)
	for i := range full.Evidence {
		if full.Evidence[i].Pair == authenticityPairOverlay {
			continue
		}
		if gated.Evidence[i].State != full.Evidence[i].State {
			t.Errorf("%s: fs=25 state = %q, fs=29 state = %q — 字段集闸门只该影响环境那一对",
				full.Evidence[i].Pair, gated.Evidence[i].State, full.Evidence[i].State)
		}
	}
	// And the conclusion survives the gate: a Pixel 6 declared as a Dimensity still has a
	// contradiction on channels that have nothing to do with the environment axis.
	if gated.State != authenticityContradictory {
		t.Fatalf("fs=25: state = %q, want %q", gated.State, authenticityContradictory)
	}
	// 字段集 <24 是结论闸门（band 已经变成 ?），轴仍然必须给：它问的是「能不能比对」，
	// 不是「能不能下结论」，而这个区间的报告恰恰最需要一句「这里没有矛盾，只是没证据」。
	old := authenticityOfFieldSet(values, statuses, 0)
	if len(old.Evidence) != 8 {
		t.Fatalf("fs=0: evidence rows = %d, want 8（闸门不许吞掉真伪轴）", len(old.Evidence))
	}
	if overlay := authenticityPairOf(t, old, authenticityPairOverlay); overlay.State != authenticityPairUnknown {
		t.Fatalf("fs=0: overlay pair = %q, want unknown", overlay.State)
	}
	if old.State != authenticityContradictory {
		t.Fatalf("fs=0: state = %q, want %q（结论闸门不改写「矛盾」这件事）", old.State, authenticityContradictory)
	}
	// 上界：现行字段集上环境对必须真的被判过，否则「跳过」这句话没有对照物。
	if overlay := authenticityPairOf(t, full, authenticityPairOverlay); overlay.State != authenticityPairConflict {
		t.Fatalf("fs=29: overlay pair = %q, want conflict（%s）", overlay.State, overlay.Detail)
	}
}

// The axis must never move band or value. This is the only assertion in the batch that can
// prove the additive axis did not quietly become a fourth weighted term: the five literals
// below are the band/value of the five golden files **before** the axis existed (measured
// from testdata/score-*.golden.json at sigmark-score/9: D/52, D/75, D/80, A/100, D/82).
//
// They are written down here, not read from the golden files, on purpose: a golden file is
// regenerated whenever a rule changes, so a test that compared the axis' output against it
// would agree with any change. These numbers are the frozen baseline a human checked.
func TestAuthenticityLeavesBandAndValueAlone(t *testing.T) {
	pixelValues, pixelStatus := pixel6Evidence()
	mi8Values, mi8Status := mi8Evidence()
	emuValues, emuStatus := emulatorEvidence()
	u10Values, u10Status := user10()
	pmValues, pmStatus := permissive()
	cases := []struct {
		name   string
		values map[string]string
		status map[string]string
		band   string
		value  int
	}{
		{"pixel6", pixelValues, pixelStatus, bandD, 82},
		{"mi8", mi8Values, mi8Status, bandA, 100},
		{"emulator", emuValues, emuStatus, bandD, 80},
		{"emulator-user10", u10Values, u10Status, bandD, 75},
		{"emulator-permissive", pmValues, pmStatus, bandD, 52},
	}
	for _, c := range cases {
		score := scoreDevice(c.values, c.status)
		if score.Band != c.band {
			t.Errorf("%s: band = %q, want %q（真伪轴不许改判）", c.name, score.Band, c.band)
		}
		if score.Value == nil {
			t.Errorf("%s: value = null, want %d", c.name, c.value)
		} else if *score.Value != c.value {
			t.Errorf("%s: value = %d, want %d（真伪轴不许改判）", c.name, *score.Value, c.value)
		}
		// The axis must actually have been computed: a no-op would pass the two assertions
		// above for the wrong reason.
		if len(score.Authenticity.Evidence) != 8 {
			t.Errorf("%s: evidence rows = %d, want 8", c.name, len(score.Authenticity.Evidence))
		}
		switch score.Authenticity.State {
		case authenticityConsistent, authenticityContradictory, authenticityUnknown:
		default:
			t.Errorf("%s: authenticity state = %q", c.name, score.Authenticity.State)
		}
	}
}

// A disguise that names one phone while carrying another phone's kernel-level fingerprint.
//
// Every value below is from a real capture, not invented — the report the design docs call
// the "SM-S911B" sample (docs/DEVICE-LIBRARY.md §「一份真实的自定义 ROM 自测报告」,
// 本地专题文档 README.md（不进版本库）): declared Samsung Galaxy S23 (SM-S911B / dm1q / SM8550 /
// kalama / Adreno 740) while the kernel reports a Tensor G1 core set, Pixel 6 compute
// weights and Pixel 6 CMA, and the overlay file inside the image is still named oriole.
//
// This is the shape the axis exists for, and it must reach contradictory with real
// conflicts on independent channels — not one channel counted three times.
func TestAuthenticityReproducesTheRealSamsungDisguise(t *testing.T) {
	values := map[string]string{
		// Declaration surface: Samsung S23.
		"system.model":          "SM-S911B",
		"system.propertyModel":  "SM-S911B",
		"system.device":         "dm1q",
		"system.propertyDevice": "dm1q",
		"system.socModel":       "SM8550",
		"system.board":          "kalama",
		"runtime.glesRenderer":  "Adreno (TM) 740",
		// Measured surface: the Pixel 6 the phone actually is.
		"cpu.cpuParts":                      "0x41:0xd05×4 / 0x41:0xd0b×2 / 0x41:0xd44×2",
		"cpu.cpuCapacity":                   "160/498/1024",
		"memory.cmaTotal":                   "652 MiB",
		"environment.overlayDeviceCodename": "oriole",
	}
	auth := authenticityOf(values, nil)
	if auth.State != authenticityContradictory {
		t.Fatalf("state = %q, want %q（这是本轮唯一一份真实矛盾形状）", auth.State, authenticityContradictory)
	}
	conflicts := []string{}
	for _, row := range auth.Evidence {
		if row.State == authenticityPairConflict {
			conflicts = append(conflicts, row.Pair)
		}
	}
	if len(conflicts) < 3 {
		t.Fatalf("conflicts = %d (%v), want at least 3", len(conflicts), conflicts)
	}
	// The conflicts must be on different channels: core set, compute weight, CMA, codename.
	for _, pair := range []string{
		authenticityPairSocCores, authenticityPairCapacity, authenticityPairCMA, authenticityPairOverlay,
	} {
		row := authenticityPairOf(t, auth, pair)
		if row.State != authenticityPairConflict {
			t.Errorf("%s: state = %q, want conflict（detail: %s）", pair, row.State, row.Detail)
		}
	}
	// And the disguise did copy the GPU string, so that pair must agree — an axis that
	// reported five conflicts here would be counting copies as evidence.
	if gpu := authenticityPairOf(t, auth, authenticityPairGPU); gpu.State != authenticityPairAgree {
		t.Errorf("gpu pair = %q, want agree（伪装层把渲染器字符串一起抄了，这里一致才是诚实）", gpu.State)
	}
	// The model/device names themselves are not in the model/codename table, so that pair
	// is a registration gap — not a contradiction, and exactly the case the axis must not
	// turn into a charge.
	if model := authenticityPairOf(t, auth, authenticityPairModelCores); model.State != authenticityPairUnknown {
		t.Errorf("model pair = %q, want unknown（SM-S911B / dm1q 不在型号/代号映射表里）", model.State)
	}
}
