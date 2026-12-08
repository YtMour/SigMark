package main

import "testing"

// 编解码器厂商前缀必须与 SoC 厂商一致。
//
// 实测（库里 5 份报告）：Pixel 6（hardware=oriole）→ c2.exynos.h264.decoder（Tensor 沿用 Exynos 组件，
// 沉默因为 oriole 不是厂商关键字）；NE2213（qcom）→ c2.qti ✓；SM-S911B（qcom）→ c2.exynos ✗。
func TestCodecVendorFlagsMismatch(t *testing.T) {
	gap := codecVendorFinding(scoreFixture(map[string]string{
		"cpu.hardware":     "qcom",
		"media.avcDecoder": "c2.exynos.h264.decoder",
	}, nil))
	if gap == nil || gap.Reason != scoreReasonCodecVendorMismatch {
		t.Fatalf("qcom 配 exynos 解码器，没有报缺口：%+v", gap)
	}
}

// 反向：库里真实组合必须沉默（含 Pixel 的 oriole + exynos 组件）。
func TestCodecVendorSilentOnRealValues(t *testing.T) {
	for _, pair := range [][2]string{
		{"oriole", "c2.exynos.h264.decoder"}, // Pixel 6：Tensor 沿用 Exynos 组件
		{"qcom", "c2.qti.avc.decoder"},
		{"exynos", "c2.exynos.h264.decoder"},
		{"mtk", "c2.mtk.avc.decoder"},
		{"", "c2.exynos.h264.decoder"},
	} {
		values := map[string]string{"cpu.hardware": pair[0], "media.avcDecoder": pair[1]}
		if gap := codecVendorFinding(scoreFixture(values, nil)); gap != nil {
			t.Fatalf("%v 是真实/无法判断的组合，却被报了缺口：%+v", pair, gap)
		}
	}
}

// 认不出的组件前缀一律放过。
func TestCodecVendorPassesUnknownComponents(t *testing.T) {
	for _, component := range []string{"c2.android.avc.decoder", "OMX.google.h264.decoder", "奇怪的名字"} {
		values := map[string]string{"cpu.hardware": "qcom", "media.avcDecoder": component}
		if gap := codecVendorFinding(scoreFixture(values, nil)); gap != nil {
			t.Fatalf("%q 认不出厂商，却报了缺口：%+v", component, gap)
		}
	}
}
