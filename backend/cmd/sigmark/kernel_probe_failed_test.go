package main

import (
	"strings"
	"testing"
)

// 「探针全失败」与「读到了但读不懂」必须分开报。
//
// ## 为什么分开
//
// 两者现在的表现都是 unset（都不指控），但**修法相反**：
//
//   - probe_failed：客户端连串都没拼出来，一个探针都没成功。
//     要查权限、查路径、查 ROM 有没有删掉这些文件。**重采可能有用。**
//   - unparseable：有内容但形状读不懂。客户端拼串的代码错了。
//     **重采一定没用**，它会原样再错一次。
//
// 以前两者共用一个 `unparseable:` 前缀，运维看到同一个词、做同一件事，
// 而其中一半情况下那件事是白做的。
//
// ## 为什么这个 bug 曾经存在
//
// `parseKernelProvenance` 在解析失败时返回 `kernelProvenance{Present: true}`——
// Probes 是空的。于是解析之后，「空串」和「garbage」长得一模一样，
// 用 `len(Probes) == 0` 区分必然判错。必须在**解析前**看原始值。
func TestKernelProvenanceProbeFailedVersusUnparseable(t *testing.T) {
	cases := []struct {
		name  string
		value string
		want  string
	}{
		{"空白值：探针一个都没成功", " ", "probe_failed:" + kernelProvenanceParameter},
		{"空串：同上", "", "probe_failed:" + kernelProvenanceParameter},
		{"garbage：读到了但读不懂", "garbage", unparseableBasisPrefix + kernelProvenanceParameter},
		{"字段数不够：读不懂", "/proc/cpuinfo|13|1138", unparseableBasisPrefix + kernelProvenanceParameter},
		{"不是十六进制：读不懂", "/proc/cpuinfo|zz|1138|0|0|13|1138|13", unparseableBasisPrefix + kernelProvenanceParameter},
		{"相对路径：读不懂", "proc/cpuinfo|13|1138|0|0|13|1138|13", unparseableBasisPrefix + kernelProvenanceParameter},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			label := factsFrom(map[string]string{kernelProvenanceParameter: c.value})
			if !containsString(label.Basis, c.want) {
				t.Fatalf("值 %q 的 basis = %v，缺少 %q", c.value, label.Basis, c.want)
			}
			// 反向：两条不能同时出现，否则「分开」这件事没做到。
			other := "probe_failed:" + kernelProvenanceParameter
			if strings.HasPrefix(c.want, "probe_failed:") {
				other = unparseableBasisPrefix + kernelProvenanceParameter
			}
			if containsString(label.Basis, other) {
				t.Fatalf("值 %q 同时落进了两种原因：%v", c.value, label.Basis)
			}
		})
	}
}

// 诚实载荷必须走到 confirmed，不能落进任何一种缺口。
func TestKernelProvenanceHonestPayloadIsNotAGap(t *testing.T) {
	honest := "/proc/cpuinfo|13|1138|0|0|13|1138|13"
	label := factsFrom(map[string]string{kernelProvenanceParameter: honest})
	for _, prefix := range []string{"probe_failed:", unparseableBasisPrefix} {
		if containsString(label.Basis, prefix+kernelProvenanceParameter) {
			t.Fatalf("诚实载荷被判成缺口 %q：%v", prefix, label.Basis)
		}
	}
	if !containsString(label.Basis, "kernel_projection") {
		t.Fatalf("诚实载荷应记一条 kernel_projection：%v", label.Basis)
	}
}

// PROBE_FAILED 必须是已登记的缺口原因码，且要能被产出来。
func TestProbeFailedIsRegisteredAndReachable(t *testing.T) {
	label := factsFrom(map[string]string{kernelProvenanceParameter: " "})
	gaps := policyUndecidedGaps(axisDeclaration, label)
	found := false
	for _, gap := range gaps {
		if gap.Reason != scoreReasonProbeFailed {
			continue
		}
		found = true
		if !containsString(gap.Keys, kernelProvenanceParameter) {
			t.Fatalf("PROBE_FAILED 缺口没指向内核身份字段：%v", gap.Keys)
		}
	}
	if !found {
		t.Fatalf("basis 里有 probe_failed，但一条缺口都没有：读者看不到这次失败（gaps=%v）", gaps)
	}
	if !containsString(undeterminedBookkeepingReasons(), scoreReasonProbeFailed) {
		t.Fatal("PROBE_FAILED 没有登记进词表")
	}
}
