package main

import "testing"

// digest 轴的登记状态（2026-12-17 改钉轮）。
//
// 注册轮钉的是 oriole 的空 digest 轴；同一轮它被报告 f650cd7f 填上了——
// 那枚摘要逐字来自 f650cd7f（2026-12-16，无资产绑定），当年按声明层记成
// lemonadep 家族。2026-12-17 报告 5aaaa50e（Pixel 6 实验台伪装 NE2213 的
// 上传）带着同一串摘要进库，串首 STMicro/MEMSIC/Google 暴露真实主人：
// 摘要归 oriole，家族跟着串走。守卫跟着改钉，方向反过来——
//
//   - oriole 的 digest 轴钉死 17cdde33…（源 f650cd7f，拆穿报告 5aaaa50e）；
//   - lemonadep 的 digest 轴空着：**谁先填 lemonadep 的 digest，谁必须同时
//     给出第一份真 NE2213 的 fs35 报告 id 与测试改钉**——和当初钉 oriole
//     空轴是同一条纪律，只是换了个受害者。vendor 轴也空着（那组
//     stmicro/memsic 清单是 Pixel 6 的器件，真 lemonadep 没有书面参照）。
//
// 钉空串的意思是：matchSensorFingerprintDigest 只认串相等，第一次粘贴的串
// 若没人核过来源，digest 轴就从「还没登记」变成「登记了某台机器的某一份串」，
// 而这件事看不出来——f650cd7f 就是这样把 oriole 的串记到 lemonadep 名下的。
func TestLemonadepDigestAxisStaysEmptyUntilFirstFs35Report(t *testing.T) {
	var oriole, lemonadep *sensorFingerprintFamily
	for i, family := range sensorFingerprintFamilies {
		switch family.id {
		case "oriole":
			oriole = &sensorFingerprintFamilies[i]
		case "lemonadep":
			lemonadep = &sensorFingerprintFamilies[i]
		}
	}
	if oriole == nil || lemonadep == nil {
		t.Fatalf("登记表少了 oriole 或 lemonadep 行")
	}
	if oriole.digest != "17cdde330f7ae1593809aaf88f20f1d5c6cf4645a9ce4f802dc130e81e74eeb1" {
		t.Fatalf("oriole digest 轴 = %s，钉的是 f650cd7f 那一份（5aaaa50e 拆穿后搬回）", oriole.digest)
	}
	if lemonadep.digest != "" {
		t.Fatalf("lemonadep digest 轴被填了但注释没写源报告：digest=%s——"+
			"填它的那一枚提交必须同时给出第一份真 NE2213 的 fs35 报告 id 与测试改钉", lemonadep.digest)
	}
	if len(lemonadep.vendors) != 0 {
		t.Fatalf("lemonadep 的 vendor 轴还挂着 stmicro/memsic 清单——那是 Pixel 6 的器件集合，"+
			"真 lemonadep 拿到第一份 fs35 报告之前没有书面参照")
	}
}