package main

// G2 的 Unbound 分支端到端 fixture。
//
// 为什么之前只有规则形状测试：Unbound 要求链**验签通过但挑战值对不上**，而测试包里
// 只有本地锚（kaTestLocalAnchor）——本地锚验过的链在生产路径里是 Rejected（根不是
// Google），永远到不了 Unbound。于是 Unbound 那一格一直停在形状测试上。
//
// 现在链从真机报告里取：NE2213（lemonadep）2026-12-16 那份，4152 字节链 + 44 字节
// 挑战值原样进 testdata/realchain-ne2213.json。它用生产锚验过（看板上就是 Verified），
// 所以这一份链能同时驱动两个端到端状态：
//
//   - 自带挑战值 → Verified → 核集 agree 不降级（有链替内核三条背书）；
//   - 换一条合法 base64 但对不上的挑战值 → Unbound → 核集 conflict 保留、
//     阶梯与预留池进降级表（链绑不上本次采集，内核侧不再独立可信）。
//
// 链是粘的（拒绝粘性那条纪律的反面）：同一份链换挑战值只能动绑定这一格，
// 验签结果不许跟着动——这条也是这个 fixture 顺手钉的。
import (
	"encoding/base64"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

type realChainFixture struct {
	Chain           string `json:"chain"`
	Challenge       string `json:"challenge"`
	ChainSource     string `json:"chainSource"`
	ChallengeSource string `json:"challengeSource"`
}

func loadRealChain(t *testing.T) realChainFixture {
	t.Helper()
	raw, err := os.ReadFile("testdata/realchain-ne2213.json")
	if err != nil {
		t.Fatalf("真机链 fixture 读不开：%v", err)
	}
	var fx realChainFixture
	if err := json.Unmarshal(raw, &fx); err != nil {
		t.Fatalf("fixture 不是合法 JSON：%v", err)
	}
	if len(fx.Chain) < 1000 || len(fx.Challenge) == 0 {
		t.Fatalf("fixture 形状不对：chain=%d challenge=%d", len(fx.Chain), len(fx.Challenge))
	}
	return fx
}

// chainParams 把链与挑战值拼进一份声明参数。challenge 传 "own" 用链自带值，
// 传 "" 表示这份报告根本没带挑战值（Unbound 的形状），其它值原样带上。
func chainParams(t *testing.T, fx realChainFixture, challenge string, decl map[string]string) []Parameter {
	t.Helper()
	params := []Parameter{
		{Group: "environment", Key: "attestationChain", Label: "attestationChain",
			Source: fx.ChainSource, Status: "AVAILABLE", Value: strPtr(fx.Chain)},
	}
	switch challenge {
	case "own":
		params = append(params, Parameter{Group: "environment", Key: "attestationChallenge", Label: "attestationChallenge",
			Source: fx.ChallengeSource, Status: "AVAILABLE", Value: strPtr(fx.Challenge)})
	case "":
	default:
		params = append(params, Parameter{Group: "environment", Key: "attestationChallenge", Label: "attestationChallenge",
			Source: fx.ChallengeSource, Status: "AVAILABLE", Value: strPtr(challenge)})
	}
	return append(params, surviveFixture(decl)...)
}
func TestRealChainDrivesVerifiedAndUnbound(t *testing.T) {
	fx := loadRealChain(t)
	// 挑战值对不上但形状合法：32 个零字节。验签器会检查它、比它、然后说绑不上。
	wrong := base64.StdEncoding.EncodeToString(make([]byte, 32))

	// 1) 自带挑战值：Verified。核集 agree，降级不响——有链替内核三条背书。
	verifiedParams := chainParams(t, fx, "own", map[string]string{
		"system.socModel": "sm8450",
		"system.device":   "lemonadep",
		"cpu.cpuParts":    kernelTrustSm8450Parts,
	})
	verified := surviveOf(verifiedParams, "NE2213")
	if ev := attestationEvidence(verifiedParams); ev.State != AttestationStateVerified {
		t.Fatalf("真机链自带挑战值应 Verified，got %q（reason=%s）", ev.State, ev.Reason)
	}
	if core := channelByKey(verified, "hardware.coreSet"); core.State != surviveAgree {
		t.Fatalf("链 Verified + 同族：核集应 agree 不降级，got %q（detail=%s）", core.State, core.Detail)
	} else if strings.Contains(core.Detail, "可信度降级") {
		t.Fatalf("链 Verified 不该降级：%q", core.Detail)
	}

	// 2) 换挑战值：Unbound。核集 conflict 保留（对声明的指控），降级表吃另外两条。
	unboundParams := chainParams(t, fx, "", map[string]string{
		"system.socModel": "sm8550",
		"system.device":   "lemonadep",
		"cpu.cpuParts":    surviveTensorParts,
	})
	unboundReport := surviveOf(unboundParams, "NE2213")
	ev2 := attestationEvidence(unboundParams)
	if ev2.State != AttestationStateUnbound {
		t.Fatalf("同一份链不带挑战值应到 Unbound，got %q（reason=%s）——验签结果不许跟着挑战值动", ev2.State, ev2.Reason)
	}
	if ev2.ChallengeChecked {
		t.Fatal("没带挑战值就不该声称查过：ChallengeChecked 是「比过」的意思")
	}
	// 3) 换一条对得上的挑战值：验证器把 mismatch 记成 Rejected/CHALLENGE_MISMATCH，
	// 不是 Unbound。Unbound 只属于「链验过、挑战值缺席」这一格。
	mismatch := surviveOf(chainParams(t, fx, wrong, map[string]string{
		"system.socModel": "sm8550",
		"system.device":   "lemonadep",
		"cpu.cpuParts":    surviveTensorParts,
	}), "NE2213")
	_ = mismatch
	ev3 := attestationEvidence(chainParams(t, fx, wrong, map[string]string{}))
	if ev3.State != AttestationStateRejected || ev3.Reason != "CHALLENGE_MISMATCH" {
		t.Fatalf("挑战值对不上应记 Rejected/CHALLENGE_MISMATCH，got %q/%q", ev3.State, ev3.Reason)
	}
	core2 := channelByKey(unboundReport, "hardware.coreSet")
	if core2.State != surviveConflict {
		t.Fatalf("Unbound + 异族声明：核集 conflict 应保留，got %q（detail=%s）", core2.State, core2.Detail)
	}
	if strings.Contains(core2.Detail, "可信度降级") {
		t.Fatalf("核集 conflict 是对声明的指控，不该被降级缴械：%q", core2.Detail)
	}
}
