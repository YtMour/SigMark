package main

import "testing"

// 屏幕几何：分辨率 ÷ 密度 与声明的对角线尺寸必须算得过来。
//
// 真机容差实测（库里 5 份报告）：1080×2400@420 算出 6.27 英寸、报告写 6.4；
// 1440×3216 算出 6.29、报告写 6.7 —— 偏差 2%~6% 是正常的（密度桶 ≠ 物理 dpi）。
// 所以容差 25%，只抓「差得像另一台机器」。
func TestDisplayGeometryFlagsRewrittenDensity(t *testing.T) {
	values := map[string]string{
		"display.resolution":   "1080 × 2400",
		"display.densityDpi":   "160 dpi", // 真实值 420：把界面改成另一台机器的观感
		"display.sizeEstimate": "6.4 英寸",
	}
	gap := displayGeometryFinding(scoreFixture(values, nil))
	if gap == nil {
		t.Fatal("把 420 改成 160 之后，几何关系已经不成立，却没有报缺口")
	}
	if gap.Reason != scoreReasonDisplayGeometryInconsistent {
		t.Fatalf("原因码 = %q", gap.Reason)
	}
	if len(gap.Keys) != 3 {
		t.Fatalf("缺口要点名三个字段，实际 %v", gap.Keys)
	}
}

// 反向：库里真实的三个组合必须沉默（含 2%~6% 的正常偏差）。
func TestDisplayGeometrySilentOnRealCombinations(t *testing.T) {
	cases := [][3]string{
		{"1080 × 2400", "420 dpi", "6.4 英寸"},
		{"1440 × 3216", "560 dpi", "6.7 英寸"},
		{"1080 × 2340", "440 dpi", "6.1 英寸"},
	}
	for _, c := range cases {
		values := map[string]string{
			"display.resolution": c[0], "display.densityDpi": c[1], "display.sizeEstimate": c[2],
		}
		if gap := displayGeometryFinding(scoreFixture(values, nil)); gap != nil {
			t.Fatalf("%v 是真实组合，却被报了缺口：%+v", c, gap)
		}
	}
}

// 任一侧缺失或读不懂 → 沉默（那是别的通道的事，不是几何矛盾）。
func TestDisplayGeometrySilentWhenAnyPartMissing(t *testing.T) {
	for _, values := range []map[string]string{
		{"display.densityDpi": "420 dpi", "display.sizeEstimate": "6.4 英寸"},
		{"display.resolution": "1080 × 2400", "display.sizeEstimate": "6.4 英寸"},
		{"display.resolution": "1080 × 2400", "display.densityDpi": "420 dpi"},
		{"display.resolution": "垃圾", "display.densityDpi": "420 dpi", "display.sizeEstimate": "6.4 英寸"},
	} {
		if gap := displayGeometryFinding(scoreFixture(values, nil)); gap != nil {
			t.Fatalf("%v 不该报缺口：%+v", values, gap)
		}
	}
}
