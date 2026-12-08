package main

import "testing"

// Wi-Fi 频率必须落在合法频段里，且与声明一致。
//
// 实测（库里 5 份报告）：2437 / 2462 MHz（2.4G）、5220 MHz（5G），全部合法。
func TestWifiBandFlagsOutOfBandFrequency(t *testing.T) {
	gap := wifiBandFinding(scoreFixture(map[string]string{
		"network.wifiFrequency": "900 MHz",
	}, nil))
	if gap == nil || gap.Reason != scoreReasonWifiFrequencyOutOfBand {
		t.Fatalf("900 MHz 不在任何合法频段，却没有报缺口：%+v", gap)
	}
}

// **这条判据的一半已被删除**（第 18 轮）：`network.wifiBand` 不在字段集 34 里，
// 依赖它的「频段不符」分支永不触发。这里改成钉住「删掉之后不许复活」——
// 如果谁又把 wifiBand 加回判据，这条会红。
func TestWifiBandMismatchBranchStaysRemoved(t *testing.T) {
	gap := wifiBandFinding(scoreFixture(map[string]string{
		"network.wifiFrequency": "5220 MHz",
		"network.wifiBand":      "2.4GHz",
	}, nil))
	if gap != nil {
		t.Fatalf("wifiBand 又参与判定了——那个字段根本没被采集：%+v", gap)
	}
}

// 反向：库里真实组合必须沉默。
func TestWifiBandSilentOnRealValues(t *testing.T) {
	for _, pair := range [][2]string{
		{"2437 MHz", "2.4GHz"}, {"2462 MHz", "2.4GHz"}, {"5220 MHz", "5GHz"},
		{"2437 MHz", ""}, {"5220 MHz", "unknown"},
	} {
		values := map[string]string{"network.wifiFrequency": pair[0], "network.wifiBand": pair[1]}
		if gap := wifiBandFinding(scoreFixture(values, nil)); gap != nil {
			t.Fatalf("%v 是真实组合，却被报了缺口：%+v", pair, gap)
		}
	}
}

// 6E 频段（5925–7125）必须被认成合法，不能算越界。
func TestWifiBandAcceptsSixGhz(t *testing.T) {
	if gap := wifiBandFinding(scoreFixture(map[string]string{
		"network.wifiFrequency": "6135 MHz", "network.wifiBand": "6GHz",
	}, nil)); gap != nil {
		t.Fatalf("6 GHz 被当成越界：%+v", gap)
	}
}
