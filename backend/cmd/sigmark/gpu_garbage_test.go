package main

import (
	"strings"
	"testing"
)

// 渲染器串里连一个字母都没有时，它不是 GPU 名字，而是探针垃圾。
// 旧实现把它当「不在登记族里」→ gpu_family 是身份级通道 → 直接 DECISIVE_PROFILE_UNMATCHED 压 D。
func TestGarbageRendererIsUnparseableNotAConflict(t *testing.T) {
	values := map[string]string{
		"system.socModel":                   "Tensor",
		"runtime.glesRenderer":              "12345 / ---",
		"system.device":                     "oriole",
		"environment.overlayDeviceCodename": "oriole",
	}
	label := profileLabelByCode(t, profileSignals(scoreFixture(values, nil)), "hardware_declaration_conflict")
	for _, basis := range label.Basis {
		if basis == "gpu_family" {
			t.Fatalf("垃圾渲染器串被当成了「换了芯片」：%v", label.Basis)
		}
	}
	joined := ""
	for _, basis := range label.Basis {
		joined += basis + ","
	}
	if !strings.Contains(joined, unparseableBasisPrefix+"runtime.glesRenderer") {
		t.Fatalf("垃圾渲染器串必须记为 unparseable：%v", label.Basis)
	}
}

// 反向：真有字母的渲染器串（哪怕不匹配）仍然必须判冲突——否则「别误判」会被实现成「永远不比」。
func TestLetterBearingRendererStillConflictsWhenWrong(t *testing.T) {
	values := map[string]string{
		"system.socModel":                   "Tensor",
		"runtime.glesRenderer":              "PowerVR Rogue GE8320",
		"system.device":                     "oriole",
		"environment.overlayDeviceCodename": "oriole",
	}
	label := profileLabelByCode(t, profileSignals(scoreFixture(values, nil)), "hardware_declaration_conflict")
	found := false
	for _, basis := range label.Basis {
		if basis == "gpu_family" {
			found = true
		}
	}
	if !found {
		t.Fatalf("真渲染器串与声明不符却没判冲突：%v", label.Basis)
	}
}
