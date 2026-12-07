package main

import (
	"strings"
	"testing"
)

// 认证通道的「没扣分 ≠ 核过了」。
//
// 2026-12-08 审计：`attestationConflict` 在「认证材料有值、而 environment.verifiedBoot
// 这一侧读不到」时直接 return nil，注释还写「由轴自己的覆盖率记账」——可 verifiedBoot
// 不在任何 label 的 Evidence 里，根本没有谁替它记账。于是这条通道**静默**。
func TestAttestationUnreadableSideBecomesAGap(t *testing.T) {
	// 一份带「设备自述的认证记录」的报告（没有真链，但证书侧有值），verifiedBoot 被拒读。
	values := map[string]string{
		"environment.verifiedBoot":  "", // 行在册、值为空 → 不可比
		"environment.keyProtection": "verifiedBootState=Unverified；信任根=软件认证根（无 TEE）。",
		"system.device":             "oriole",
		"system.model":              "Pixel 6",
	}
	score := scoreEvidenceAt(values, nil, 2026)
	found := false
	for _, gap := range score.Undetermined {
		if gap.Axis != axisDeclaration {
			continue
		}
		for _, key := range gap.Keys {
			if key == "environment.verifiedBoot" {
				found = true
			}
		}
	}
	if !found {
		t.Fatalf("认证材料有值、verifiedBoot 读不到时没有缺口：%+v", score.Undetermined)
	}
	// 缺口不许变成扣分：这一格是「没比成」，不是「有矛盾」。
	for _, axis := range score.Axes {
		for _, deduction := range axis.Deductions {
			if deduction.Code == "ATTESTATION_CONFLICT" {
				t.Fatalf("缺口被当成了扣分：%+v", deduction)
			}
		}
	}
}

// 反向：没有任何认证材料时保持沉默（不许把「没带链」变成一条缺口）。
// 绝大多数报告是这一档，噪声会让缺口列表失去意义。
func TestAttestationSilentWithoutAnyEvidence(t *testing.T) {
	score := scoreEvidenceAt(map[string]string{
		"system.device": "oriole",
		"system.model":  "Pixel 6",
	}, nil, 2026)
	for _, gap := range score.Undetermined {
		if strings.Contains(strings.Join(gap.Keys, ","), "environment.verifiedBoot") {
			t.Fatalf("没有任何认证材料却报了 verifiedBoot 缺口：%+v", gap)
		}
	}
}
