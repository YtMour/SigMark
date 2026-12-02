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
	// 官方 ECDSA 根（Key Attestation CA1）已内置，所以**不设任何环境变量也必须验过**。
	//
	// 这条断言的方向变过一次，值得记下来：起初它是「必须失败在 ROOT_NOT_GOOGLE」，
	// 用来钉住「我们的锚过期了」这个事实；内置官方根之后，它反过来钉「内置的根是对的」。
	// 两个方向都有价值，但**必须同时存在**——
	//   · 这一条保证「什么都不配置时，现代设备能验过」；
	//   · TestRealChainFailsWithNoAnchors 保证「把锚拿掉时，必须失败」。
	// 只有前者会漏掉「锚其实是从设备抄的」；只有后者会漏掉「锚过期了」。
	if !result.Trusted {
		t.Fatalf("内置了官方根却验不过：%s / %s — %s", result.FailedAt, result.Reason, result.Detail)
	}
	if result.RootKind != AttestationRootGoogleHardware {
		t.Fatalf("RootKind = %s，应为 GOOGLE_HARDWARE", result.RootKind)
	}
}
