package main

import "testing"

// oriole digest 轴的登记状态（2026-12-17 注册轮）。
//
// vendor 集合与 lemonadep 实测相同——所以它只是弱证据轴；digest 轴等第一份真
// oriole 的 fs35 报告（语料探针：活跃 Pixel 6 报告全在 fs34，sensors.fingerprint
// 计数 0）。钉空串的意思是：**谁先填 digest，谁必须同时给出源报告**——
// matchSensorFingerprintDigest 只认串相等，第一次粘贴的串若没人核过来源，
// digest 轴就从「还没登记」变成「登记了某台机器的某一份串」，而这件事看不出来。
//
// fs35 报告上来之后这条测试应该跟着改：填 digest、删掉这条空串钉、
// 在 sensor_fingerprint.go 的注释里写源报告 id——三步同一提交。
func TestOrioleDigestAxisStaysEmptyUntilFirstFs35Report(t *testing.T) {
	for _, family := range sensorFingerprintFamilies {
		if family.id != "oriole" {
			continue
		}
		if family.digest != "" {
			t.Fatalf("oriole digest 轴被填了但注释没写源报告：digest=%s——"+
				"填它的那一枚提交必须同时给出 fs35 真 oriole 报告 id 与测试改钉", family.digest)
		}
		if len(family.vendors) == 0 {
			t.Fatalf("oriole 行连 vendor 弱证据轴都空了：digest 与别名轴同时为空等于没登记")
		}
		return
	}
	t.Fatalf("登记表的 oriole 行不见了")
}