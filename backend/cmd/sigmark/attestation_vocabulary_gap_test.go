package main

import "testing"

// (c) 证书那侧的取值落在词表之外：`attestationConflict` 两个 case 都不命中、返回 nil，
// 报告上既无扣分也无缺口。这里直接测 attestationGap——它的入参就是解析结果本身，
// 不需要造一份真实证书链（造不出来也不该造假）。
func TestUnrecognisedCertificateBootStateBecomesAGap(t *testing.T) {
	gap := attestationGap(nil, AttestationEvidence{VerifiedBootState: "GARBAGE"})
	if gap == nil {
		t.Fatal("词表外的证书取值没有缺口：读者会以为比过了")
	}
	if gap.Reason != scoreReasonUnparseableValue {
		t.Fatalf("原因码 = %q，想要 %q（认不出 ≠ 矛盾）", gap.Reason, scoreReasonUnparseableValue)
	}
	if len(gap.Keys) != 1 || gap.Keys[0] != "environment.keyProtection" {
		t.Fatalf("keys = %v，想要 [environment.keyProtection]（证书那侧的证据行）", gap.Keys)
	}
}

// 反向：认得出的取值不许报缺口，否则每份带链报告都会多一条噪音。
func TestRecognisedCertificateBootStateStaysQuiet(t *testing.T) {
	// 属性那一侧必须可读：否则会命中另一条缺口（「材料有值、属性读不到」），那是另一回事。
	claimed := "orange"
	parameters := []Parameter{{Group: "environment", Key: "verifiedBoot", Status: "AVAILABLE", Value: &claimed}}
	for _, state := range []string{"Verified", "Unverified", "SelfSigned", "Failed"} {
		if gap := attestationGap(parameters, AttestationEvidence{VerifiedBootState: state}); gap != nil {
			t.Fatalf("%q 被报了缺口：%+v", state, gap)
		}
	}
}
