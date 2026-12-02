package main

import (
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"os"
	"testing"
)

// 把 Google 官方 roots.json 里的两个根转成 PKIX 公钥 base64，
// 供内置进二进制或写进 SIGMARK_ATTESTATION_EXTRA_ROOTS。
//
// 为什么要有这个测试：根必须来自 Google 官方发布的文件，不能来自被测设备的链。
// 用代码转一遍而不是手抄，是因为手抄 PEM 会被换行/截断弄坏，
// 而「坏掉的锚」在运行时只表现为「所有链都验不过」——看起来像设备问题。
func TestConvertOfficialRoots(t *testing.T) {
	for _, name := range []string{"output/root-0.pem", "output/root-1.pem"} {
		raw, err := os.ReadFile(name)
		if err != nil {
			t.Skipf("没有官方根样本 %s", name)
		}
		block, _ := pem.Decode(raw)
		if block == nil {
			t.Fatalf("%s 不是 PEM", name)
		}
		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			t.Fatalf("%s 解析失败：%v", name, err)
		}
		pkix, err := x509.MarshalPKIXPublicKey(cert.PublicKey)
		if err != nil {
			t.Fatalf("%s 公钥编码失败：%v", name, err)
		}
		t.Logf("%s", name)
		t.Logf("  Subject = %s", cert.Subject.String())
		t.Logf("  keyType = %T", cert.PublicKey)
		t.Logf("  NotAfter= %s", cert.NotAfter.Format("2006-01-02"))
		t.Logf("  base64  = %s", base64.StdEncoding.EncodeToString(pkix))
	}
}
