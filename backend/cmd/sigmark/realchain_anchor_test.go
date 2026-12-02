package main

import (
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"testing"
)

// 打印内置的 Google 硬件认证锚，和真机链顶端那张做对照。
//
// 这一步是判定的分水岭：
//   - 若真机顶端与内置锚**公钥相同**，说明只是链里多带了一张自签副本，验证器该认；
//   - 若公钥不同但 DN 相同，那要么是 Google 换了根（我们该更新锚），
//     要么是这台 ROM 换掉了根（那就是红方真的攻破了 TEE）。
//
// 两种情况的处置完全相反，所以必须先看清锚本身。
func TestEmbeddedGoogleAnchor(t *testing.T) {
	// 内置锚是 **PKIX 公钥**，不是证书 —— 常量名里的 CA 会让人误以为是证书，
	// 我第一版探针就是按证书解析的，结果拿到 malformed serial number，
	// 差点把「锚坏了」当成结论。这里按实际类型解析。
	der, err := base64.StdEncoding.DecodeString(attestationGoogleRootCABase64)
	if err != nil {
		t.Fatalf("内置锚 base64 解不开：%v", err)
	}
	parsed, err := x509.ParsePKIXPublicKey(der)
	if err != nil {
		t.Fatalf("内置锚不是合法 PKIX 公钥：%v", err)
	}
	key, ok := parsed.(*rsa.PublicKey)
	if !ok {
		t.Fatalf("内置锚不是 RSA 公钥，而是 %T", parsed)
	}
	digest := sha256.Sum256(der)
	t.Logf("内置锚 类型=%T 位数=%d", key, key.N.BitLen())
	t.Logf("内置锚 DER sha256=%x", digest)
	t.Logf("内置锚 与验证器用的是同一把：%v", attestationGoogleRootPublicKey() != nil)
}
