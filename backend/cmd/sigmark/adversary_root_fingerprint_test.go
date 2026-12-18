package main

// R5·L2 链根交叉检查的测试。
//
// 现场教材（2026-12-18 取证，13 条活体链）：叶证书每次采集现签（md5 全不同），
// 根证书按置备稳定。dm1q（916f5143）与真 OP10Pro 报告共享设备根 fab2f4ed…，
// oriole 诚实报告（5a03dfbc）与 OP10Pro 报告（e57ef97e 等）共享根 f92009e8…，
// 相隔 6 秒的两份报告是同一块硬件的两副面具。链根是全报告唯一的硬件绑定身份，
// 跨资产共享 = 同一块硬件在演第二个角色。

import (
	"crypto/sha256"
	"encoding/hex"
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