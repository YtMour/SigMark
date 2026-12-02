package main

import (
	"crypto/x509"
	"encoding/base64"
	"os"
	"strings"
	"testing"
)

// 证明「ECDSA 外部锚」这条新路径真的能走通：
// 把真机链顶端那张自签根的公钥注入 SIGMARK_ATTESTATION_EXTRA_ROOTS，
// 再用同一个挑战值跑一次验证。若整条链验过且 ChallengeChecked=true，
// 说明验证器本身没问题，卡住的是「我们只钉了旧 RSA 锚」。
//
// 注意这不是在生产里从设备链提取根——测试里这么干是为了定位，
// 生产路径要求运营者从 Google 官方渠道取根后自己钉。
func TestRealChainVerifiesUnderPinnedEcdsaRoot(t *testing.T) {
	raw, err := os.ReadFile("output/chain.b64")
	if err != nil {
		t.Skip("没有真机链样本")
	}
	der, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(raw)))
	if err != nil {
		t.Fatalf("base64: %v", err)
	}
	certs, err := x509.ParseCertificates(der)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	root := certs[len(certs)-1]

	// 把根的公钥按 PKIX 编码、base64，塞进环境变量。
	pkix, err := x509.MarshalPKIXPublicKey(root.PublicKey)
	if err != nil {
		t.Fatalf("marshal root key: %v", err)
	}
	t.Setenv("SIGMARK_ATTESTATION_EXTRA_ROOTS", base64.StdEncoding.EncodeToString(pkix))
	// 缓存按 env 原值记忆，所以只要 env 变了就会重算，测试之间不再串味。
	// 这里仍显式清一次，是为了让「这个测试依赖 env 被重新读取」这件事写在代码里。
	attestationExtraMu.Lock()
	attestationExtraSource = ""
	attestationExtraKeys = nil
	attestationExtraErr = nil
	attestationExtraMu.Unlock()

	challengeRaw, err := os.ReadFile("output/challenge.b64")
	if err != nil {
		t.Skip("没有挑战值样本")
	}
	challenge, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(challengeRaw)))
	if err != nil {
		t.Fatalf("challenge base64: %v", err)
	}

	result := VerifyAttestationChain(der, AttestationOptions{ExpectedChallenge: challenge})
	t.Logf("Trusted=%v RootKind=%s Reason=%s FailedAt=%s",
		result.Trusted, result.RootKind, result.Reason, result.FailedAt)
	t.Logf("SecurityLevel=%s BootState=%s ChallengeChecked=%v",
		result.SecurityLevel, result.VerifiedBootState, result.ChallengeChecked)
	t.Logf("Detail: %s", result.Detail)

	if !result.Trusted {
		t.Fatalf("注入真机根之后仍然不可信：%s / %s", result.FailedAt, result.Reason)
	}
	if !result.ChallengeChecked {
		t.Error("链验过了但没做挑战值比对——那等于任何人的链都能冒用")
	}
}
