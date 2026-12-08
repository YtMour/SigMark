package main

import (
	"strings"
	"testing"
)

// 报告来源：包名必须是我们的，签名必须在已知签名表里。
//
// 实测（库里 5 份报告）：com.sigmark.app + e424900e…3904，全部在表里。
func TestProvenanceFlagsForeignPackage(t *testing.T) {
	gap := appProvenanceFinding(scoreFixture(map[string]string{
		"app.package": "com.evil.collector",
	}, nil))
	if gap == nil || gap.Reason != scoreReasonForeignPackage {
		t.Fatalf("别的包名没有报缺口：%+v", gap)
	}
}

func TestProvenanceFlagsUnknownSigner(t *testing.T) {
	gap := appProvenanceFinding(scoreFixture(map[string]string{
		"app.certSha256": strings.Repeat("a", 64),
	}, nil))
	if gap == nil || gap.Reason != scoreReasonUnknownSigner {
		t.Fatalf("未知签名没有报缺口：%+v", gap)
	}
}

// 反向：真实组合必须沉默；证书指纹的大小写与冒号写法也必须认（同一条证书三种写法）。
func TestProvenanceSilentOnKnownBuilds(t *testing.T) {
	known := "e424900e635efe79ab05f904d6436394e980e26246085ac39f5ec9cc50463904"
	formatted := strings.ToUpper(known)
	var withColons strings.Builder
	for i, r := range formatted {
		if i > 0 && i%2 == 0 {
			withColons.WriteRune(':')
		}
		withColons.WriteRune(r)
	}
	for _, cert := range []string{known, formatted, withColons.String()} {
		values := map[string]string{"app.package": "com.sigmark.app", "app.certSha256": cert}
		if gap := appProvenanceFinding(scoreFixture(values, nil)); gap != nil {
			t.Fatalf("已知签名 %q 被报成未知：%+v", cert[:12], gap)
		}
	}
}

// 读不到 → 沉默（那是 app 通道自己的缺口）。
func TestProvenanceSilentWhenMissing(t *testing.T) {
	if gap := appProvenanceFinding(scoreFixture(map[string]string{}, nil)); gap != nil {
		t.Fatalf("没有读数却报了缺口：%+v", gap)
	}
}
