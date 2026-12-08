package main

import "testing"

// 图形栈自洽：vendor 与 renderer 必须指向同一家。
//
// 伪装机最省事的做法之一是把 GPU 字符串改成另一家的（Mali-G78 → Adreno (TM) 740），
// 而 glesVendor 不一定跟着改。这条抓的就是这种「改一半」。
func TestGraphicsStackFlagsVendorRendererMismatch(t *testing.T) {
	gap := graphicsStackFinding(scoreFixture(map[string]string{
		"runtime.glesVendor":   "Qualcomm",
		"runtime.glesRenderer": "Mali-G78",
	}, nil))
	if gap == nil {
		t.Fatal("Qualcomm 的 vendor 配 Mali 的 renderer，没有报缺口")
	}
	if gap.Reason != scoreReasonGraphicsStackInconsistent {
		t.Fatalf("原因码 = %q", gap.Reason)
	}
}

// 反向：库里真实的四种组合必须沉默（含 ARM+Mali、Qualcomm+Adreno、模拟器）。
func TestGraphicsStackSilentOnRealCombinations(t *testing.T) {
	cases := [][2]string{
		{"ARM", "Mali-G78"},
		{"Qualcomm", "Adreno (TM) 740"},
		{"ARM", "Immortalis-G715"},
		{"Google (Android Emulator)", "Android Emulator OpenGL ES Translator"},
		{"", "Mali-G78"},
	}
	for _, c := range cases {
		values := map[string]string{"runtime.glesVendor": c[0], "runtime.glesRenderer": c[1]}
		if gap := graphicsStackFinding(scoreFixture(values, nil)); gap != nil {
			t.Fatalf("%v 是真实/无法判断的组合，却被报了缺口：%+v", c, gap)
		}
	}
}

// 认不出的厂商名一律放过：认不出不等于矛盾。
// 注意 Imagination 是**认得出**的厂商（PowerVR），所以它配 Mali 会被判矛盾——那是对的，
// 这一条不能把 Imagination 放进「认不出」的名单里，否则测的是错的期望。
func TestGraphicsStackPassesUnknownVendors(t *testing.T) {
	for _, vendor := range []string{"NVIDIA", "Apple GPU", "未知厂商"} {
		values := map[string]string{"runtime.glesVendor": vendor, "runtime.glesRenderer": "Mali-G78"}
		if gap := graphicsStackFinding(scoreFixture(values, nil)); gap != nil {
			t.Fatalf("%q 是认不出的厂商，却报了缺口：%+v", vendor, gap)
		}
	}
}
