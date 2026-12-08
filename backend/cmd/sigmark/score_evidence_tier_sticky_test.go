package main

import "testing"

// 「拒绝是粘性的」在**证据档位层**的可执行版本。
//
// score_hardening_test.go 的 TestHardeningRestrictedRowSurvivesAvailableRow 钉的是
// parameterStatus（读状态名的那个入口）；证据档位层另有一条自己的读循环，它同时读链、
// 挑战值和 keyProtection，并且自己维护 refused 标记。2026-12-09 把 attestationEvidence
// 拆成四个读面时，这条纪律是唯一「看起来像顺手可以简化」的地方：谁把 `refused` 改成
// 「最后一个 AVAILABLE 行说了算」，链就会在被拒之后重新算成已提交。
//
// 为什么必须和 parameterStatus 分开钉：两个入口处理的是**不同字段**。链与挑战值根本没有
// AVAILABLE/RESTRICTED 之外的语义，parameterStatus 那条测试的 fixture 用的是 system.model，
// 它永远走不到证据档位层的读循环——那条绿了，这里红了也照样上线。
//
// 判据的形状：同一份报告先给一条 RESTRICTED 链行、再给一条带值的 AVAILABLE 链行。
// 期望是 NOT_SUBMITTED（压根没看），而不是 REJECTED（看了并否定）。
// 两种结果的差别正是「拒绝被读成干净」的样子：REJECTED 意味着一份被拒绝的读取，
// 变成了对设备提交内容的判决——那等于让后一行 AVAILABLE 替设备翻案。
func TestEvidenceTierRefusalIsStickyAcrossRowOrder(t *testing.T) {
	// usable 是一段合法 base64、但不是证书链的值：单独给它时验签必然失败（REJECTED）。
	// 用它而不是空值，是为了让「没被读」和「读了并否定」在断言上可区分。
	usable := chainParam([]byte("this is not a certificate chain"))
	refused := Parameter{
		Group: "environment", Key: "attestationChain", Label: "认证证书链",
		Status: "RESTRICTED", Reason: "ACCESS_DENIED", Source: "AndroidKeyStore",
	}

	// 先确认这段值单独出现时确实会被判成 REJECTED——否则下面的断言是空断言。
	if alone := attestationEvidence([]Parameter{usable}); alone.State != AttestationStateRejected {
		t.Fatalf("这个 fixture 单独出现时状态是 %q，期望 %q；"+
			"它必须先是一份「会被判」的材料，粘性测试才有区分力", alone.State, AttestationStateRejected)
	}

	orders := []struct {
		name   string
		params []Parameter
	}{
		{"RESTRICTED 行在前、AVAILABLE 行在后", []Parameter{refused, usable}},
		{"AVAILABLE 行在前、RESTRICTED 行在后", []Parameter{usable, refused}},
	}
	for _, order := range orders {
		evidence := attestationEvidence(order.params)
		if evidence.State != AttestationStateAbsent {
			t.Fatalf("%s：状态是 %q，期望 %q——拒绝被后一行 AVAILABLE 覆盖了",
				order.name, evidence.State, AttestationStateAbsent)
		}
		if tier := tierForState(evidence.State); tier != TierSelfReported {
			t.Fatalf("%s：档位是 %q，期望 %q——被拒的读取不该买到档位",
				order.name, tier, TierSelfReported)
		}
	}
}
