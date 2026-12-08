package main

import "testing"

// 同一个事实的两次读数：系统声明 vs 驱动实测的 GLES 版本。
//
// 实测（库里 5 份报告）：两者都是 3.2，全部相等。
func TestGlesVersionFlagsDeclaredVsActual(t *testing.T) {
	gap := glesVersionFinding(scoreFixture(map[string]string{
		"runtime.glesProbeResult":  "pass",
		"runtime.openGlEs":         "3.2",
		"runtime.glesProbeVersion": "3.1",
	}, nil))
	if gap == nil || gap.Reason != scoreReasonGlesVersionMismatch {
		t.Fatalf("声明 3.2、实测 3.1，没有报缺口：%+v", gap)
	}
}

// 反向：库里的真实组合、以及补丁位差异（3.2 vs 3.2.0）、探测未通过 → 都沉默。
func TestGlesVersionSilentOnRealAndPlausibleValues(t *testing.T) {
	for _, values := range []map[string]string{
		{"runtime.glesProbeResult": "pass", "runtime.openGlEs": "3.2", "runtime.glesProbeVersion": "3.2"},
		{"runtime.glesProbeResult": "pass", "runtime.openGlEs": "3.2", "runtime.glesProbeVersion": "3.2.0"},
		{"runtime.glesProbeResult": "pass", "runtime.openGlEs": "OpenGL ES 3.2", "runtime.glesProbeVersion": "3.2"},
		// 探测没通过：版本可能是失败那次的残值，不拿来比。
		{"runtime.glesProbeResult": "fail", "runtime.openGlEs": "3.2", "runtime.glesProbeVersion": "3.1"},
		{"runtime.openGlEs": "3.2"},
	} {
		if gap := glesVersionFinding(scoreFixture(values, nil)); gap != nil {
			t.Fatalf("%v 不该报缺口：%+v", values, gap)
		}
	}
}
