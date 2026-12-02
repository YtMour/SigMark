package main

import (
	"encoding/base64"
	"os"
	"testing"
)

// 用真机抓下来的链做离线验签，钉住「只钉旧 RSA 锚会让现代手机全部失败」这个回归。
//
// 真机样本在 output/ 下（git 忽略），缺文件就跳过——CI 上没有样本，
// 但它一旦存在，就必须走通下面这条断言。
func TestRealDeviceChainVerifies(t *testing.T) {
	raw, err := os.ReadFile("output/chain.b64")
	if err != nil {
		t.Skip("没有真机链样本，跳过")
	}
	chainB64 := string(raw)
	// psql -t -A 会带行尾换行，解码前必须去掉；否则 base64 解不开，
	// 而"解不开"看起来和"链是假的"一模一样——这正是要排查的那类混淆。
	for len(chainB64) > 0 && (chainB64[len(chainB64)-1] == '\n' || chainB64[len(chainB64)-1] == '\r') {
		chainB64 = chainB64[:len(chainB64)-1]
	}
	der, err := base64.StdEncoding.DecodeString(chainB64)
	if err != nil {
		t.Fatalf("链 base64 解不开：%v", err)
	}
	t.Logf("DER 字节数 %d", len(der))

	result := VerifyAttestationChain(der, AttestationOptions{})
	t.Logf("Trusted=%v RootKind=%s Reason=%s FailedAt=%s SecurityLevel=%s BootState=%s ChallengeChecked=%v",
		result.Trusted, result.RootKind, result.Reason, result.FailedAt,
		result.SecurityLevel, result.VerifiedBootState, result.ChallengeChecked)
	t.Logf("Detail: %s", result.Detail)
	// 不注入外部锚时**必须**失败在 root 阶段，且原因是 ROOT_NOT_GOOGLE。
	// 这条断言的意义：它记录了「Google 换根之后我们的默认配置已经过期」这个事实，
	// 而不是把它悄悄放过。真正让链验过的是 realchain_pinned_test.go。
	if result.Trusted {
		t.Fatal("没注入外部锚却验过了：说明内置锚被换成了设备自己的根，那是把验证器变成橡皮章")
	}
	if result.FailedAt != "root" || result.Reason != AttestationReasonRootNotGoogle {
		t.Fatalf("期望在 root 阶段以 ROOT_NOT_GOOGLE 失败，实际 %s / %s", result.FailedAt, result.Reason)
	}
}
