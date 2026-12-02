package main

import (
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"os"
	"strings"
	"testing"
)

// 诊断工具：把真机链的每一张证书打出来（谁签谁、公钥算法、指纹）。
//
// 保留它是因为「链的形状」是这类问题的第一手材料：Google 换根那次，
// 正是靠这里看到「顶端是 ECDSA 自签」才定位到锚过期，而不是设备造假。
func TestRealChainShape(t *testing.T) {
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
	t.Logf("共 %d 张证书", len(certs))
	for i, cert := range certs {
		self := cert.Subject.String() == cert.Issuer.String()
		// 关键：Google 硬件认证根是 RSA-4096；TEE 自签根也是 RSA，但公钥不同。
		// 打印指纹，方便和 Google 公布的根做人工比对。
		t.Logf("[%d] Subject=%s", i, cert.Subject.String())
		t.Logf("     Issuer =%s", cert.Issuer.String())
		t.Logf("     selfSigned=%v keyType=%T pubBits=%d",
			self, cert.PublicKey, publicKeyBits(cert))
		digest := sha256.Sum256(cert.Raw)
		t.Logf("     sha256=%x", digest)
	}
}

func publicKeyBits(cert *x509.Certificate) int {
	type biter interface{ BitLen() int }
	if key, ok := cert.PublicKey.(biter); ok {
		return key.BitLen()
	}
	return 0
}
