package main

import "testing"

// 跨报告：同一资产下出现两种明确的编解码器族 = 冲突。
//
// 单份报告各自自洽，只有放在一起看才矛盾——这是 BL11 抓不到的那一半。
func TestCodecFamilyConflictAcrossReports(t *testing.T) {
	docs := []Report{
		{Parameters: scoreFixture(map[string]string{"media.avcDecoder": "c2.qti.avc.decoder", "system.model": "NE2213"}, nil)},
		{Parameters: scoreFixture(map[string]string{"media.avcDecoder": "c2.qti.avc.decoder", "system.model": "NE2213"}, nil)},
		{Parameters: scoreFixture(map[string]string{"media.avcDecoder": "c2.exynos.h264.decoder", "system.model": "Pixel 6"}, nil)},
	}
	result := codecFamilyConflictOf("asset-1", docs)
	if !result.Conflicting || result.Verdict != "conflicting-families" {
		t.Fatalf("两种明确的族却没有判冲突：%+v", result)
	}
	if len(result.Families) != 2 {
		t.Fatalf("族数 = %d，想要 2", len(result.Families))
	}
}

// 反向：同一族出现多次 → 不冲突。
func TestCodecFamilySingleFamilyIsNotAConflict(t *testing.T) {
	docs := []Report{
		{Parameters: scoreFixture(map[string]string{"media.avcDecoder": "c2.qti.avc.decoder"}, nil)},
		{Parameters: scoreFixture(map[string]string{"media.avcDecoder": "c2.qti.avc.decoder"}, nil)},
	}
	result := codecFamilyConflictOf("asset-2", docs)
	if result.Conflicting || result.Verdict != "single-family" {
		t.Fatalf("同一族被判成冲突：%+v", result)
	}
}

// 反向：unknown（legacy 前缀）不参与冲突判断，否则「一半报告用 OMX」会误报。
func TestCodecFamilyUnknownDoesNotCount(t *testing.T) {
	docs := []Report{
		{Parameters: scoreFixture(map[string]string{"media.avcDecoder": "c2.qti.avc.decoder"}, nil)},
		{Parameters: scoreFixture(map[string]string{"media.avcDecoder": "OMX.qcom.video.decoder.avc"}, nil)},
	}
	result := codecFamilyConflictOf("asset-3", docs)
	if result.Conflicting {
		t.Fatalf("unknown 参与了冲突判断：%+v", result)
	}
}

// 没有任何可读解码器 → insufficient，不是「单族」。
func TestCodecFamilyInsufficientWithoutReadings(t *testing.T) {
	result := codecFamilyConflictOf("asset-4", []Report{{Parameters: scoreFixture(map[string]string{}, nil)}})
	if result.Verdict != "insufficient" || result.Conflicting {
		t.Fatalf("没有读数却给了结论：%+v", result)
	}
}
