package main

import (
	"strings"
	"testing"
)

// 占位值不是证据（2026-12-08 审计的 A 类反向缺陷）。
//
// `runtime.glesRenderer = "unknown"` 与 `cpu.cpuCapacity = "unknown"` 都不是「换了一块 GPU /
// 改过算力权重」，它们是**驱动或内核没给出字符串**。旧实现把它们当成真读数去比对：
//   - gpu_family 是身份级通道 → 直接 DECISIVE_PROFILE_UNMATCHED 压 D；
//   - cpu_capacity 走 `known && profile.capacities != ""` 那一支 → 30 分的通道冲突。
//
// 一条诚实设备的驱动返回 `unknown` 就会被判成「换了芯片」。判据与 identity 一致：
// 占位词归一为空 → 这条通道不参与判定（也就不出现在 basis 里）。
func TestPlaceholderRenderingsNeverBecomeEvidence(t *testing.T) {
	// gs101 在登记表里，且它的 capacities 与 gpus 都写了值（这是最容易被误判的一档）。
	cases := []struct {
		name   string
		extra  map[string]string
		absent []string
	}{
		{
			name:   "渲染器是 unknown",
			extra:  map[string]string{"runtime.glesRenderer": "unknown"},
			absent: []string{"gpu_family"},
		},
		{
			name:   "算力权重是 unknown",
			extra:  map[string]string{"cpu.cpuCapacity": "unknown"},
			absent: []string{"cpu_capacity_mismatch", "foreign_profile:cpu.cpuCapacity"},
		},
		{
			name:   "两个都是占位词",
			extra:  map[string]string{"runtime.glesRenderer": "-", "cpu.cpuCapacity": "n/a"},
			absent: []string{"gpu_family", "cpu_capacity_mismatch", "foreign_profile:cpu.cpuCapacity"},
		},
	}
	for _, c := range cases {
		values := map[string]string{
			"system.socModel":                   "Tensor",
			"system.device":                     "oriole",
			"environment.overlayDeviceCodename": "oriole",
		}
		for key, value := range c.extra {
			values[key] = value
		}
		label := profileLabelByCode(t, profileSignals(scoreFixture(values, nil)), "hardware_declaration_conflict")
		joined := strings.Join(label.Basis, ",")
		for _, forbidden := range c.absent {
			if strings.Contains(joined, forbidden) {
				t.Errorf("%s：basis 里出现了 %q（占位值被当成了证据）：%v",
					c.name, forbidden, label.Basis)
			}
		}
	}
}

// 反面：真的给了渲染器串、且与声明 SoC 不符时，仍然必须判冲突。
// 少了这一条，上面那条「别误判」就可能被实现成「永远不比」。
func TestRealRendererStillConflictsWithTheWrongSoC(t *testing.T) {
	values := map[string]string{
		"system.socModel":                   "Tensor",       // gs101，登记 GPU 是 mali-g78
		"runtime.glesRenderer":              "adreno (tm) 730", // 明显不是 Mali
		"system.device":                     "oriole",
		"environment.overlayDeviceCodename": "oriole",
	}
	label := profileLabelByCode(t, profileSignals(scoreFixture(values, nil)), "hardware_declaration_conflict")
	if !strings.Contains(strings.Join(label.Basis, ","), "gpu_family") {
		t.Fatalf("真渲染器串与声明不符时没有判冲突：%v", label.Basis)
	}
}
