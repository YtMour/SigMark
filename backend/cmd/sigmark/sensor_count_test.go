package main

import "testing"

// 传感器：FIFO 数不可能超过总数（子集关系）。
//
// 实测（库里 5 份报告）：count=35/fifoCount=29、count=37/fifoCount=31——都满足，且都是真子集
// （不是「全有或全无」），说明它对真实设备有区分力。
func TestSensorFifoCountFlagsImpossibleTotal(t *testing.T) {
	gap := sensorFifoCountFinding(scoreFixture(map[string]string{
		"sensors.count":     "10",
		"sensors.fifoCount": "20",
	}, nil))
	if gap == nil || gap.Reason != scoreReasonSensorFifoCountExceedsTotal {
		t.Fatalf("FIFO 数超过总数，没有报缺口：%+v", gap)
	}
}

// 反向：库里两组真实值必须沉默（含相等的情形）。
func TestSensorFifoCountSilentOnRealValues(t *testing.T) {
	for _, pair := range [][2]string{
		{"35", "29"}, {"37", "31"}, {"35", "35"}, {"35", "0"},
	} {
		values := map[string]string{"sensors.count": pair[0], "sensors.fifoCount": pair[1]}
		if gap := sensorFifoCountFinding(scoreFixture(values, nil)); gap != nil {
			t.Fatalf("%v 是合理组合，却被报了缺口：%+v", pair, gap)
		}
	}
}

// 任一侧读不到或读不懂 → 沉默（那是别的通道的事）。
func TestSensorFifoCountSilentWhenPartMissing(t *testing.T) {
	for _, values := range []map[string]string{
		{"sensors.count": "35"},
		{"sensors.fifoCount": "29"},
		{"sensors.count": "三十五", "sensors.fifoCount": "29"},
	} {
		if gap := sensorFifoCountFinding(scoreFixture(values, nil)); gap != nil {
			t.Fatalf("%v 不该报缺口：%+v", values, gap)
		}
	}
}
