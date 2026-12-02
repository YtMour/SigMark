package main

import (
	"crypto/x509"
	"encoding/base64"
	"os"
	"strings"
	"testing"
)

// 输出真机链顶端根的公钥（base64 PKIX），供运营者写进
// SIGMARK_ATTESTATION_EXTRA_ROOTS。写成测试而不是脚本，是为了让它和
// 验证器用同一套解析代码——用另一条代码路径生成信任锚，是自找的不一致。
func TestPrintPinnedRootKey(t *testing.T) {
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
	pkix, err := x509.MarshalPKIXPublicKey(root.PublicKey)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	encoded := base64.StdEncoding.EncodeToString(pkix)
	t.Logf("根 Subject: %s", root.Subject.String())
	t.Logf("SIGMARK_ATTESTATION_EXTRA_ROOTS=%s", encoded)
	if err := os.WriteFile("output/root-spki.b64", []byte(encoded), 0o600); err != nil {
		t.Logf("写文件失败（不影响结论）：%v", err)
	}
}
