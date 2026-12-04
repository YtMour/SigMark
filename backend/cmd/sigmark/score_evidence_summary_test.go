package main

import (
	"strings"
	"testing"
)

// 扣分明细里的证据值必须有上限。
//
// 这不是排版问题：一条 4 KB 的证书链原样塞进 `detail`，会让整段结论被淹没在
// 十六进制里，而 detail 的作用是指出**是哪条通道**，不是复述那条通道的全部内容。
// 更实际的后果是它会被导出成证据包、被智能体整段读进上下文。
func TestEvidenceSummaryIsBounded(t *testing.T) {
	cases := []struct {
		name     string
		key      string
		value    string
		mustHave string
	}{
		{"证书链只报长度", "environment.attestationChain", strings.Repeat("MIICoTCCAkeg", 300), "字符的证书链"},
		{"内核身份只报第一组", "environment.kernelProvenance",
			"/proc/cpuinfo|1|914|768|8|13|f00000a1|13;/proc/meminfo|1|918|50a|8|13|f00000a5|13", "/proc/cpuinfo"},
		{"策略指纹报计数", "environment.selinuxVendorEvidence",
			"tier=t1;files=3;bytes=16959;exynos=9;slsi=11;gs101=4;mali=2", "samsung"},
	}
	for _, c := range cases {
		label := profileLabel{
			Code: "hardware_declaration_conflict",
			Evidence: []profileEvidence{
				{Key: c.key, Status: "AVAILABLE", Value: c.value},
			},
		}
		got := scoreEvidenceSummary(label, []string{c.key})
		if len([]rune(got)) > evidenceValueCap+40 {
			t.Fatalf("%s：明细长度 %d 超过上限（值 %d 字符）", c.name, len([]rune(got)), len(c.value))
		}
	}
	// 策略指纹的摘要必须按**结论**排，不按词表排：
	// 原样截断会让前 96 字符全是 	ensor=0;qti=0;adreno=0;...，
	// 而结论恰恰是命中的那几个。
	sample := profileLabel{Evidence: []profileEvidence{
		{Key: "environment.selinuxVendorEvidence", Status: "AVAILABLE",
			Value: "tier=t1;files=3;bytes=16959;exynos=9;slsi=11;gs101=4;tensor=0;qti=0;adreno=0;msm=0;kalama=0;mtk=0;mt6=0;kirin=0;mali=2"},
	}}
	got := scoreEvidenceSummary(sample, []string{"environment.selinuxVendorEvidence"})
	for _, want := range []string{"exynos=9", "slsi=11", "files=3"} {
		if !strings.Contains(got, want) {
			t.Fatalf("摘要漏了命中项 %s：%q", want, got)
		}
	}
	if strings.Contains(got, "qti=0") {
		t.Fatalf("摘要不该列零命中的词：%q", got)
	}

	// 证书链那条：不能把 base64 本体带进来。
	chain := profileLabel{Evidence: []profileEvidence{
		{Key: "environment.attestationChain", Status: "AVAILABLE", Value: strings.Repeat("MIICoTCCAkeg", 300)},
	}}
	summary := scoreEvidenceSummary(chain, []string{"environment.attestationChain"})
	if strings.Contains(summary, "MIICo") {
		t.Fatalf("证书链本体被写进了明细：%q", summary[:60])
	}
	if !strings.Contains(summary, "3600") {
		t.Fatalf("应当报出链的长度，实际：%q", summary)
	}
}

// 未读的行不进明细：明细列的是「哪些通道互相矛盾」，读不到的东西不矛盾。
func TestEvidenceSummarySkipsUnreadable(t *testing.T) {
	label := profileLabel{Evidence: []profileEvidence{
		{Key: "cpu.cpuParts", Status: "UNAVAILABLE", Value: ""},
		{Key: "memory.totalRam", Status: "AVAILABLE", Value: "12.00 GiB"},
	}}
	got := scoreEvidenceSummary(label, []string{"cpu.cpuParts", "memory.totalRam"})
	if strings.Contains(got, "cpu.cpuParts") {
		t.Fatalf("未读的通道被写进了矛盾清单：%q", got)
	}
	if !strings.Contains(got, "memory.totalRam=12.00 GiB") {
		t.Fatalf("可读的通道必须留下：%q", got)
	}
}
