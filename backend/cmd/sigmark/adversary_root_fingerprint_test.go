package main

// R5·L2 链根交叉检查的测试。
//
// 现场教材（2026-12-18 取证，13 条活体链）：叶证书每次采集现签（md5 全不同），
// 根证书按置备稳定。dm1q（916f5143）与真 OP10Pro 报告共享设备根 fab2f4ed…，
// oriole 诚实报告（5a03dfbc）与 OP10Pro 报告（e57ef97e 等）共享根 f92009e8…，
// 相隔 6 秒的两份报告是同一块硬件的两副面具。链根是全报告唯一的硬件绑定身份，
// 跨资产共享 = 同一块硬件在演第二个角色。

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"math/big"
	"strings"
	"testing"
	"time"
)

func rootFixtureTeeChannel(state, detail string) surviveChannel {
	return surviveChannel{Key: teeAttestationChannelKey, Label: "TEE 硬件证明",
		Layer: layerTEE, State: state, Detail: detail}
}

func rootFixtureReport(model, device, root, state string) surviveReport {
	report := surviveReport{Model: model, Device: device, RootFingerprint: root,
		Channels: []surviveChannel{
			rootFixtureTeeChannel(state, "链条已验签：GOOGLE_HARDWARE"),
			{Key: "hardware.coreSet", Label: "核集", Layer: layerKernel, State: surviveAgree},
		},
		Evaluated: 2, Agree: 2}
	one := 1.0
	report.Survivability = &one
	return report
}

// TestRootCrossAssetSharedRootFlipsToConflict：两个资产的最新报告共享同一个链根
// → 两条 tee.attestation 都从 agree 翻 conflict，分母重算（S 1.0 → 0.5）。
func TestRootCrossAssetSharedRootFlipsToConflict(t *testing.T) {
	at := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	rows, _ := surviveAggregate([]assetSurviveCapture{
		{AssetID: "aaaaaaaa-0000-0000-0000-000000000001", CapturedAt: at,
			Report: rootFixtureReport("NE2213", "lemonadep", "fab2f4ed879269f0", surviveAgree)},
		{AssetID: "bbbbbbbb-0000-0000-0000-000000000002", CapturedAt: at,
			Report: rootFixtureReport("Pixel 6", "oriole", "fab2f4ed879269f0", surviveAgree)},
	}, surviveBlindSet{Excluded: map[string]bool{}})

	if len(rows) != 2 {
		t.Fatalf("应有两行：%+v", rows)
	}
	for _, row := range rows {
		tee := ""
		for _, channel := range row.Latest.Channels {
			if channel.Key == teeAttestationChannelKey {
				tee = channel.State
				if !strings.Contains(channel.Detail, "链根是硬件身份证") {
					t.Fatalf("资产 %s 的 detail 要点名链根身份证：%q", row.AssetID[:8], channel.Detail)
				}
				if !strings.Contains(channel.Detail, "fab2f4ed879269f0") {
					t.Fatalf("detail 要点名共享的根指纹：%q", channel.Detail)
				}
			}
		}
		if tee != surviveConflict {
			t.Fatalf("资产 %s 的 tee 应翻 conflict，实为 %q", row.AssetID[:8], tee)
		}
		if row.Latest.Agree != 1 || row.Latest.Conflicts != 1 || row.Latest.Evaluated != 2 {
			t.Fatalf("分母没重算：%+v", row.Latest)
		}
		if row.Latest.Survivability == nil || *row.Latest.Survivability != 0.5 {
			t.Fatalf("S 应重算为 0.5：%v", row.Latest.Survivability)
		}
	}
}

// TestRootCrossAssetUniqueRootStaysAgree：根唯一的资产不动。
// 反向守卫——少了它，「永远翻 conflict」也能让上面那条绿。
func TestRootCrossAssetUniqueRootStaysAgree(t *testing.T) {
	at := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	rows, _ := surviveAggregate([]assetSurviveCapture{
		{AssetID: "aaaaaaaa-0000-0000-0000-000000000001", CapturedAt: at,
			Report: rootFixtureReport("NE2213", "lemonadep", "aaaaf4ed879269f0", surviveAgree)},
		{AssetID: "bbbbbbbb-0000-0000-0000-000000000002", CapturedAt: at,
			Report: rootFixtureReport("Pixel 6", "oriole", "bbbbf4ed879269f0", surviveAgree)},
	}, surviveBlindSet{Excluded: map[string]bool{}})

	for _, row := range rows {
		for _, channel := range row.Latest.Channels {
			if channel.Key == teeAttestationChannelKey {
				if channel.State != surviveAgree {
					t.Fatalf("资产 %s 根唯一，tee 应保持 agree：%q", row.AssetID[:8], channel.State)
				}
				if strings.Contains(channel.Detail, "链根是硬件身份证") {
					t.Fatalf("根唯一时不该出现升格注记：%q", channel.Detail)
				}
			}
		}
	}
}

// TestRootCrossAssetUnreadLatestOnlyNotes：最新报告没带链（unread），
// 但历史报告里有跨资产的根 → 只注记，不升格。缺证据不冒充冲突。
func TestRootCrossAssetUnreadLatestOnlyNotes(t *testing.T) {
	at := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	// asset-b 的历史报告：带链、根与 asset-a 共享。
	history := rootFixtureReport("SM-S911B", "dm1q", "fab2f4ed879269f0", surviveAgree)
	// asset-b 的最新报告：没带链。unread 的报告 RootFingerprint 为空。
	latest := rootFixtureReport("SM-S911B", "dm1q", "", surviveUnread)
	latest.Channels[0] = rootFixtureTeeChannel(surviveUnread, "这次采集没带证明链")
	rows, _ := surviveAggregate([]assetSurviveCapture{
		{AssetID: "aaaaaaaa-0000-0000-0000-000000000001", CapturedAt: at,
			Report: rootFixtureReport("NE2213", "lemonadep", "fab2f4ed879269f0", surviveAgree)},
		{AssetID: "bbbbbbbb-0000-0000-0000-000000000002", CapturedAt: at.Add(-time.Hour), Report: history},
		{AssetID: "bbbbbbbb-0000-0000-0000-000000000002", CapturedAt: at, Report: latest},
	}, surviveBlindSet{Excluded: map[string]bool{}})

	var assetB *surviveAsset
	for i, row := range rows {
		if strings.HasPrefix(row.AssetID, "bbbbbbbb") {
			assetB = &rows[i]
		}
	}
	if assetB == nil {
		t.Fatal("找不到 asset-b")
	}
	for _, channel := range assetB.Latest.Channels {
		if channel.Key != teeAttestationChannelKey {
			continue
		}
		if channel.State != surviveUnread {
			t.Fatalf("最新报告没链：状态应保持 unread，实为 %q", channel.State)
		}
		if !strings.Contains(channel.Detail, "历史链根") {
			t.Fatalf("unread + 历史根跨资产：应注记历史链根：%q", channel.Detail)
		}
	}
}

// TestRootCrossAssetDriftNotes：资产内两份报告各有一个根（都不跨资产）
// → 注记「资产内链根 2 个」，不升格。重新置备或换过硬件。
func TestRootCrossAssetDriftNotes(t *testing.T) {
	at := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	rows, _ := surviveAggregate([]assetSurviveCapture{
		{AssetID: "aaaaaaaa-0000-0000-0000-000000000001", CapturedAt: at.Add(-time.Hour),
			Report: rootFixtureReport("Pixel 6", "oriole", "ccccf4ed879269f0", surviveAgree)},
		{AssetID: "aaaaaaaa-0000-0000-0000-000000000001", CapturedAt: at,
			Report: rootFixtureReport("Pixel 6", "oriole", "ddddf4ed879269f0", surviveAgree)},
	}, surviveBlindSet{Excluded: map[string]bool{}})

	if len(rows) != 1 {
		t.Fatalf("应折成一行：%+v", rows)
	}
	for _, channel := range rows[0].Latest.Channels {
		if channel.Key == teeAttestationChannelKey {
			if channel.State != surviveAgree {
				t.Fatalf("漂移只注记不升格：%q", channel.State)
			}
			if !strings.Contains(channel.Detail, "资产内链根 2 个") {
				t.Fatalf("应注记漂移：%q", channel.Detail)
			}
		}
	}
}

// TestVerifyAttestationChainSetsRootFingerprint：验签器把根证书的身份带出来——
// 指纹 = sha256(根 RawSubject) 前 16 位 hex，且被拒的链（自签根）也带得上。
func TestVerifyAttestationChainSetsRootFingerprint(t *testing.T) {
	fixture := kaTestBuildChain(t, kaTestChainOptions{})
	result := VerifyAttestationChain(fixture.DER, AttestationOptions{})
	sum := sha256.Sum256(fixture.Root.RawSubject)
	want := hex.EncodeToString(sum[:])[:16]
	if result.RootFingerprint != want {
		t.Fatalf("RootFingerprint = %q，应为根 RawSubject 的 sha256 前 16 位 %q（RootKind=%s）",
			result.RootFingerprint, want, result.RootKind)
	}
	// 稳定性：同一条链验两次，指纹是身份不是随机数。
	again := VerifyAttestationChain(fixture.DER, AttestationOptions{})
	if again.RootFingerprint != result.RootFingerprint {
		t.Fatalf("同链两次指纹不同：%q vs %q", result.RootFingerprint, again.RootFingerprint)
	}
}

// TestDeviceIdentityFingerprintSkipsGoogleSharedCerts：五条链
// （叶 → 设备 TEE 中间 O=TEE → Droid CA3 → Droid CA2 → Key Attestation CA1）。
// 指纹必须落在第一个非共享证书（设备 TEE 中间证书）上，不是 Google 顶根——
// 顶根全舰队共享，拿它当身份证等于给所有设备发同一张卡。
// 2026-12-21 链级取证钉住：39a60d64 实链 cert[1]=CN=56cc01ca…,O=TEE →
// 4CA2DAF5A0BB03BD；5aaaa50e cert[1]=CN=912c3f51…,O=TEE → CF3953D41AAC04F2。
func TestDeviceIdentityFingerprintSkipsGoogleSharedCerts(t *testing.T) {
	gen := func() *rsa.PrivateKey {
		k, err := rsa.GenerateKey(rand.Reader, 2048)
		if err != nil {
			t.Fatalf("gen key: %v", err)
		}
		return k
	}
	leafKey, teeKey, ca3Key, ca2Key, rootKey := gen(), gen(), gen(), gen(), gen()
	nb := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	na := time.Date(2035, 1, 1, 0, 0, 0, 0, time.UTC)
	mk := func(tmpl, parent *x509.Certificate, pub any, priv *rsa.PrivateKey) *x509.Certificate {
		der, err := x509.CreateCertificate(rand.Reader, tmpl, parent, pub, priv)
		if err != nil {
			t.Fatalf("create: %v", err)
		}
		c, err := x509.ParseCertificate(der)
		if err != nil {
			t.Fatalf("parse: %v", err)
		}
		return c
	}
	base := func(sn int64) x509.Certificate {
		return x509.Certificate{SerialNumber: big.NewInt(sn), NotBefore: nb, NotAfter: na,
			KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
			BasicConstraintsValid: true, IsCA: true, SignatureAlgorithm: x509.SHA256WithRSA}
	}
	rootT := base(5)
	rootT.Subject = pkix.Name{CommonName: "Key Attestation CA1", OrganizationalUnit: []string{"Android"},
		Organization: []string{"Google LLC"}, Country: []string{"US"}}
	root := mk(&rootT, &rootT, &rootKey.PublicKey, rootKey)
	ca2T := base(4)
	ca2T.Subject = pkix.Name{CommonName: "Droid CA2", Organization: []string{"Google LLC"}}
	ca2 := mk(&ca2T, root, &ca2Key.PublicKey, rootKey)
	ca3T := base(3)
	ca3T.Subject = pkix.Name{CommonName: "Droid CA3", Organization: []string{"Google LLC"}}
	ca3 := mk(&ca3T, ca2, &ca3Key.PublicKey, ca2Key)
	teeT := base(2)
	teeT.Subject = pkix.Name{CommonName: "56cc01ca97c18a657a76448f16e737b6", Organization: []string{"TEE"}}
	tee := mk(&teeT, ca3, &teeKey.PublicKey, ca3Key)
	leafT := base(1)
	leafT.Subject = pkix.Name{CommonName: "Android Keystore Key"}
	leafT.IsCA = false
	leaf := mk(&leafT, tee, &leafKey.PublicKey, teeKey)

	certs := []*x509.Certificate{leaf, tee, ca3, ca2, root}
	fp := attestationDeviceIdentityFingerprint(certs)
	teeSum := sha256.Sum256(tee.RawSubject)
	want := hex.EncodeToString(teeSum[:])[:16]
	if fp != want {
		t.Fatalf("fingerprint = %q, want cert[1] (TEE intermediate) %q", fp, want)
	}
	rootSum := sha256.Sum256(root.RawSubject)
	rootFP := hex.EncodeToString(rootSum[:])[:16]
	if fp == rootFP {
		t.Fatalf("fingerprint = Google root %q — shared-skip broken", fp)
	}
}

// TestGoogleSharedCertOrgFallback：CA rotation 兜底——CN 名单外的新 Google CA
// （Droid CA4 之类）只要挂 O=Google LLC 就判共享；设备 TEE 中间证书挂 O=TEE
// 不判共享。2026-12-21 修：CN 名单是主判据，组织名是 rotation 后的第二道闸。
func TestGoogleSharedCertOrgFallback(t *testing.T) {
	rotated := &x509.Certificate{Subject: pkix.Name{CommonName: "Droid CA4", Organization: []string{"Google LLC"}}}
	if !attestationIsGoogleSharedCert(rotated) {
		t.Fatal("O=Google LLC 的新 CA 应判共享（rotation 兜底）")
	}
	tee := &x509.Certificate{Subject: pkix.Name{CommonName: "56cc01ca97c18a657a76448f16e737b6", Organization: []string{"TEE"}}}
	if attestationIsGoogleSharedCert(tee) {
		t.Fatal("设备 TEE 中间证书（O=TEE）不该判共享")
	}
	known := &x509.Certificate{Subject: pkix.Name{CommonName: "Droid CA3", Organization: []string{"Google LLC"}}}
	if !attestationIsGoogleSharedCert(known) {
		t.Fatal("已知 Droid CA3 仍应判共享")
	}
	device := &x509.Certificate{Subject: pkix.Name{CommonName: "Android Keystore Key"}}
	if attestationIsGoogleSharedCert(device) {
		t.Fatal("叶证书不该判共享")
	}
}
// TestDeviceIdentityFingerprintFourCertStaticChain：四证书 SERIALNUMBER 静态链
// （叶 → SERIALNUMBER TEE 中间 → SERIALNUMBER 中间 → SERIALNUMBER 自签根）。
// 与五条链（O=TEE 设备中间 + Google 共享段）不同：四证书链没有 Google 共享段
// 可跳，SERIALNUMBER 根本身就是顶——attestationIsGoogleSharedCert 不认它
// （无 O=Google LLC、CN 不在名单），于是从根下走第一个非共享就是根本身。
// 2026-12-21 链级取证钉住：5feb967f（OnePlus NE2213，12-21 重新置换）4 证书链，
// root SERIALNUMBER=f92009e853b6b045 → 5A4D038B5F527D8B，与 oriole/OP10Pro 早期
// 静态链同根——rootCrossAssetRewrite 跨资产改写抓住。
// RawSubject 抗重签：根每份报告现签（notBefore 变），subject DN 不变，指纹稳定。
func TestDeviceIdentityFingerprintFourCertStaticChain(t *testing.T) {
	gen := func() *rsa.PrivateKey {
		k, err := rsa.GenerateKey(rand.Reader, 2048)
		if err != nil {
			t.Fatalf("gen key: %v", err)
		}
		return k
	}
	leafKey, teeKey, midKey, rootKey := gen(), gen(), gen(), gen()
	nb := time.Date(2022, 1, 25, 23, 29, 0, 0, time.UTC)
	na := time.Date(2032, 1, 23, 0, 0, 0, 0, time.UTC)
	mk := func(tmpl, parent *x509.Certificate, pub any, priv *rsa.PrivateKey) *x509.Certificate {
		der, err := x509.CreateCertificate(rand.Reader, tmpl, parent, pub, priv)
		if err != nil {
			t.Fatalf("create: %v", err)
		}
		c, err := x509.ParseCertificate(der)
		if err != nil {
			t.Fatalf("parse: %v", err)
		}
		return c
	}
	base := func(sn int64) x509.Certificate {
		return x509.Certificate{SerialNumber: big.NewInt(sn), NotBefore: nb, NotAfter: na,
			KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
			BasicConstraintsValid: true, IsCA: true, SignatureAlgorithm: x509.SHA256WithRSA}
	}
	// root: SERIALNUMBER=f92009e853b6b045, self-signed, no O=Google LLC
	rootT := base(9)
	rootT.Subject = pkix.Name{SerialNumber: "f92009e853b6b045"}
	root := mk(&rootT, &rootT, &rootKey.PublicKey, rootKey)
	// intermediate: SERIALNUMBER=dcae60d3
	midT := base(8)
	midT.Subject = pkix.Name{SerialNumber: "dcae60d37a5279d50b65477621a60160"}
	mid := mk(&midT, root, &midKey.PublicKey, rootKey)
	// tee: SERIALNUMBER=f4933424 (device TEE intermediate, static 2022 dates)
	teeT := base(7)
	teeT.Subject = pkix.Name{SerialNumber: "f4933424f4b13f6ebcbd06be22111582"}
	tee := mk(&teeT, mid, &teeKey.PublicKey, midKey)
	// leaf
	leafT := base(1)
	leafT.Subject = pkix.Name{CommonName: "Android Keystore Key"}
	leafT.IsCA = false
	leaf := mk(&leafT, tee, &leafKey.PublicKey, teeKey)

	certs := []*x509.Certificate{leaf, tee, mid, root}
	fp := attestationDeviceIdentityFingerprint(certs)
	rootSum := sha256.Sum256(root.RawSubject)
	want := hex.EncodeToString(rootSum[:])[:16]
	if fp != want {
		t.Fatalf("fingerprint = %q, want root (cert[3]) %q — four-cert chain root is the top", fp, want)
	}
	// stability: re-sign root with same subject DN, different notBefore → RawSubject stable
	root2T := rootT
	root2T.NotBefore = nb.Add(24 * time.Hour)
	root2T.NotAfter = na.Add(48 * time.Hour)
	root2 := mk(&root2T, &root2T, &rootKey.PublicKey, rootKey)
	root2Sum := sha256.Sum256(root2.RawSubject)
	if hex.EncodeToString(root2Sum[:])[:16] != want {
		t.Fatalf("re-signed root fingerprint drifted: %q vs %q — RawSubject must be stable",
			hex.EncodeToString(root2Sum[:])[:16], want)
	}
}
