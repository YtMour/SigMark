package main

import (
	"strings"
	"testing"
)

// 第 1 对私有映射表的守卫。三条要求各对应一种真实事故：
//
//  1. **表不能悄悄长大**：每加一条都要能说清来源，否则「诚实设备被当成缺口」或更糟的
//     「两台不同硅被写成同一颗」会随着表增长混进来。上限与 modelCodenameExpectations 同口径。
//  2. **SoC id 必须真的已登记且有核集**：一个指向 socProfiles 里不存在的 id 的条目，
//     会让这一对永远落在 unknown 分支，看起来「在工作」其实什么都没判（H5 的老形状）。
//  3. **型号/代号不许进 socAliases**：declaredSoc 还查 cpu.hardware 与 system.board，
//     共享表被污染会让 band/value 跟着动——H5 的修复只允许改 authenticity 块。
func TestModelCoresTableStaysSmallAndSourced(t *testing.T) {
	if len(modelCoresExpectations) > modelCoresTableLimit {
		t.Fatalf("表里有 %d 条键，超过上限 %d：加一条之前先说明它是什么档的证据，并复核每条都指向对的硅",
			len(modelCoresExpectations), modelCoresTableLimit)
	}
	verified := 0
	for name, family := range modelCoresExpectations {
		if identityComparableForm(name) != name {
			t.Errorf("键 %q 不是 identityComparableForm 归一后的形态，readModelCoresSide 会永远查不到它", name)
		}
		if len(family.socs) == 0 {
			t.Errorf("%q 没有 SoC 集合", name)
		}
		if family.evidence != modelCoresEvidenceVerified && family.evidence != modelCoresEvidencePublic {
			t.Errorf("%q 的证据档 = %q，只能是 %s / %s", name, family.evidence,
				modelCoresEvidenceVerified, modelCoresEvidencePublic)
		}
		if family.evidence == modelCoresEvidenceVerified {
			verified++
		}
		seen := map[string]bool{}
		for _, id := range family.socs {
			if seen[id] {
				t.Errorf("%q 的 SoC 集合里 %q 重复", name, id)
			}
			seen[id] = true
			profile, ok := socProfiles[id]
			if !ok {
				t.Errorf("%q 指向未登记的 SoC id %q：这一对会永远判不出", name, id)
				continue
			}
			if len(profile.cores) == 0 {
				t.Errorf("%q 指向的 %q 没有登记核集：与它比对只能落在 unknown，等于没判", name, id)
			}
		}
	}
	// 至少一条要来自我们自己的设备，否则这张表全是二手信息。
	if verified == 0 {
		t.Fatal("表里没有一条 verified：没有任何一条来自我们自己的真机")
	}
	// 私有性：这张表的键只属于第 1 对，不许和共享登记表重叠。
	for name := range modelCoresExpectations {
		if _, ok := socAliases[name]; ok {
			t.Errorf("型号/代号 %q 被塞进了 socAliases：declaredSoc 还查 cpu.hardware，会让 band/value 跟着动", name)
		}
		if _, ok := socProfiles[name]; ok {
			t.Errorf("%q 同时是 socProfiles 的 SoC id：型号/SoC 两个命名空间混在一起了", name)
		}
	}
}

// 解析规则的表驱动断言。每条都对应 modelCoresPair 注释里的一行规则。
func TestModelCoresResolutionRules(t *testing.T) {
	const (
		gs101Parts  = "0x41:0xd05×4 / 0x41:0xd0b×2 / 0x41:0xd44×2"
		sdm845Parts = "0x51:0x802×4 / 0x51:0x803×4"
		sm8350Parts = "0x41:0xd05×4 / 0x41:0xd41×3 / 0x41:0xd44×1"
		sm8450Parts = "0x41:0xd46×4 / 0x41:0xd47×3 / 0x41:0xd48×1"
	)
	cases := []struct {
		name   string
		values map[string]string
		status map[string]string
		want   string
		detail string
	}{
		{
			name:   "两侧都登记且核心集精确相等 → agree",
			values: map[string]string{"system.model": "Pixel 6", "system.device": "oriole", "cpu.cpuParts": gs101Parts},
			want:   authenticityPairAgree,
			detail: "完全一致",
		},
		{
			name:   "两侧都登记但交集为空 → conflict（H5 的 NE2213/lemonadep 形状）",
			values: map[string]string{"system.model": "NE2213", "system.device": "lemonadep", "cpu.cpuParts": sm8450Parts},
			want:   authenticityPairConflict,
			detail: "指向两颗不同的硅",
		},
		{
			name:   "交集非空且核集精确等于交集里的 SoC → agree",
			values: map[string]string{"system.model": "M2011K2C", "system.device": "lemonadep", "cpu.cpuParts": sm8350Parts},
			want:   authenticityPairAgree,
			detail: "完全一致",
		},
		{
			name:   "交集非空但核集不是交集里的硅 → conflict",
			values: map[string]string{"system.model": "M2011K2C", "system.device": "lemonadep", "cpu.cpuParts": gs101Parts},
			want:   authenticityPairConflict,
			detail: "不属于声明的芯片",
		},
		{
			name:   "只有 model 登记，核集与它比对 → agree",
			values: map[string]string{"system.model": "MI 9 SE", "system.device": "grus", "cpu.cpuParts": sdm845Parts},
			want:   authenticityPairAgree,
			detail: "未参与本次比对",
		},
		{
			name:   "只有 device 登记，核集与它比对 → agree",
			values: map[string]string{"system.model": "SM-S911B", "system.device": "oriole", "cpu.cpuParts": gs101Parts},
			want:   authenticityPairAgree,
			detail: "未参与本次比对",
		},
		{
			name:   "只有一侧登记且核集不符 → conflict",
			values: map[string]string{"system.model": "MI 9 SE", "system.device": "grus", "cpu.cpuParts": gs101Parts},
			want:   authenticityPairConflict,
			detail: "不属于声明的芯片",
		},
		{
			name:   "两侧都没登记 → unknown，话术是登记缺口",
			values: map[string]string{"system.model": "SM-S911B", "system.device": "dm1q", "cpu.cpuParts": gs101Parts},
			want:   authenticityPairUnknown,
			detail: "型号/代号不在映射表里（登记缺口",
		},
		{
			name:   "没有声明值 → unknown",
			values: map[string]string{"cpu.cpuParts": gs101Parts},
			want:   authenticityPairUnknown,
			detail: "没有声明值",
		},
		{
			name:   "核集未读到 → unknown（即使型号已登记）",
			values: map[string]string{"system.model": "Pixel 6", "system.device": "oriole"},
			status: map[string]string{"cpu.cpuParts": "UNAVAILABLE"},
			want:   authenticityPairUnknown,
			detail: "cpu.cpuParts 未读到",
		},
		{
			name:   "真子集不算精确相等 → conflict",
			values: map[string]string{"system.model": "Pixel 6", "system.device": "oriole", "cpu.cpuParts": "0x41:0xd05×4"},
			want:   authenticityPairConflict,
			detail: "真子集",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			row := authenticityPairOf(t, authenticityOf(c.values, c.status), authenticityPairModelCores)
			if row.State != c.want {
				t.Fatalf("state = %q, want %q（detail: %s）", row.State, c.want, row.Detail)
			}
			if !strings.Contains(row.Detail, c.detail) {
				t.Fatalf("detail = %q, want it to contain %q", row.Detail, c.detail)
			}
			if row.State == authenticityPairUnknown && strings.Contains(row.Detail, "不是登记表里的 SoC 名") {
				t.Fatalf("unknown 话术倒退了：型号/代号不是 SoC 名，不该用「不是登记表里的 SoC 名」说反话（%s）", row.Detail)
			}
		})
	}
}

// 交集必须真的起约束作用：型号一侧允许 {gs101, sm8450}、代号一侧只允许 sm8450 时，
// 核集即使精确等于 gs101 也不算对上——因为代号已经排除了 gs101。
func TestModelCoresIntersectionConstrainsTheExactMatch(t *testing.T) {
	const (
		model    = "test region model"
		codename = "test region codename"
	)
	modelCoresExpectations[model] = modelCoresFamily{
		socs: []string{"gs101", "sm8450"}, evidence: modelCoresEvidencePublic}
	modelCoresExpectations[codename] = modelCoresFamily{
		socs: []string{"sm8450"}, evidence: modelCoresEvidencePublic}
	t.Cleanup(func() {
		delete(modelCoresExpectations, model)
		delete(modelCoresExpectations, codename)
	})

	// 交集 = {sm8450}：sm8450 核集 → agree。
	agree := authenticityPairOf(t, authenticityOf(map[string]string{
		"system.model": model, "system.device": codename,
		"cpu.cpuParts": "0x41:0xd46×4 / 0x41:0xd47×3 / 0x41:0xd48×1",
	}, nil), authenticityPairModelCores)
	if agree.State != authenticityPairAgree {
		t.Fatalf("sm8450 核集：state = %q, want agree（detail: %s）", agree.State, agree.Detail)
	}
	// gs101 在型号自己的集合里，但不在交集里：必须 conflict，而不是 agree。
	conflict := authenticityPairOf(t, authenticityOf(map[string]string{
		"system.model": model, "system.device": codename,
		"cpu.cpuParts": "0x41:0xd05×4 / 0x41:0xd0b×2 / 0x41:0xd44×2",
	}, nil), authenticityPairModelCores)
	if conflict.State != authenticityPairConflict {
		t.Fatalf("gs101 核集：state = %q, want conflict（交集只剩 sm8450，detail: %s）", conflict.State, conflict.Detail)
	}
}

// 反证：这一对必须真的由表驱动。把 lemonadep 错配到 NE2213 的 SoC（sm8450，等于
// 「给 NE2213 配上 lemonadep 这个代号」）后，同一份 NE2213/lemonadep 输入必须从
// conflict 变成 agree——也就是说，如果有人把映射改坏，TestModelCoresResolutionRules
// 里那条 conflict 用例会立刻变红，不会静默放过。
func TestModelCoresVerdictFollowsTheTable(t *testing.T) {
	values := map[string]string{
		"system.model": "NE2213", "system.device": "lemonadep",
		"cpu.cpuParts": "0x41:0xd46×4 / 0x41:0xd47×3 / 0x41:0xd48×1",
	}
	before := authenticityPairOf(t, authenticityOf(values, nil), authenticityPairModelCores)
	if before.State != authenticityPairConflict {
		t.Fatalf("改坏之前 state = %q, want conflict（detail: %s）", before.State, before.Detail)
	}
	original := modelCoresExpectations["lemonadep"]
	modelCoresExpectations["lemonadep"] = modelCoresFamily{socs: []string{"sm8450"}, evidence: modelCoresEvidencePublic}
	t.Cleanup(func() { modelCoresExpectations["lemonadep"] = original })

	after := authenticityPairOf(t, authenticityOf(values, nil), authenticityPairModelCores)
	if after.State != authenticityPairAgree {
		t.Fatalf("把 lemonadep 改配到 sm8450 之后 state = %q, want agree：说明判定没有读表，改坏映射不会红", after.State)
	}
}
