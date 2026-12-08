package main

import "testing"

// 窗口不可能比屏幕大。
//
// 实测（库里 5 份报告）：三份窗口 1080×2400 与屏幕 1080×2400 相等；
// 两份窗口 1080×2400 而屏幕 1080×2340——窗口高 60px，那是导航栏算进窗口高度，
// **不是缺陷**，所以这条只抓「越界」，不抓「比例不同」。
func TestWindowLargerThanDisplayFiresOnOverflow(t *testing.T) {
	gap := windowFitsDisplayFinding(scoreFixture(map[string]string{
		"display.windowSize": "2160 × 4800 px",
		"display.resolution": "1080 × 2400",
	}, nil))
	if gap == nil || gap.Reason != scoreReasonWindowLargerThanDisplay {
		t.Fatalf("窗口是屏幕两倍，没有报缺口：%+v", gap)
	}
}

// 反向：库里真实的两种组合必须沉默（含「窗口比屏幕高 60px」那一档）。
func TestWindowFitsDisplaySilentOnRealValues(t *testing.T) {
	for _, pair := range [][2]string{
		{"1080 × 2400 px", "1080 × 2400"},
		{"1080 × 2400 px", "1080 × 2340"}, // 高 60px：导航栏，不是缺陷
		{"1080 × 2160 px", "1080 × 2400"},
	} {
		values := map[string]string{"display.windowSize": pair[0], "display.resolution": pair[1]}
		if gap := windowFitsDisplayFinding(scoreFixture(values, nil)); gap != nil {
			t.Fatalf("%v 是真实组合，却被报了缺口：%+v", pair, gap)
		}
	}
}

// 解析器必须能吃真实格式（乘号两侧有空格、带 px 后缀）——第一版就错在这里。
func TestParsePixelPairHandlesRealFormats(t *testing.T) {
	for _, raw := range []string{"1080 × 2400 px", "1080×2400", "1080 x 2400", "1080 * 2400"} {
		width, height, ok := parsePixelPair(raw)
		if !ok || width != 1080 || height != 2400 {
			t.Fatalf("%q 解析成 (%v,%v,%v)", raw, width, height, ok)
		}
	}
	if _, _, ok := parsePixelPair("垃圾"); ok {
		t.Fatal("垃圾串被当成合法像素对")
	}
}
