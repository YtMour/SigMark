package main

// 通道九（sensors.fingerprint）的形状与判据回归。
//
// 形状那半是协议层的事：这条值走 structuredValueAllowed 终局分支，只有长度上限
// 没有形状下限的话，任何 4096 以内的字符串都合法——包括一句备注。
// 判据那半是通道层的事：digest 轴与别名轴两条独立轴，五个状态各一个 fixture。
// oriole 的真机串与摘要逐字来自报告 f650cd7f（2026-12-16，无资产绑定）——
// 当年按声明层记成 lemonadep，2026-12-17 被 5aaaa50e 拆穿搬回 oriole 名下。
import (
	"strings"
	"testing"
)

// orioleRomVariantStyle 是评估文档 37 项清单的 8 行缩写：vendor 集合与真机串
// 相同（商品化厂商集合），用来走「digest 未登记」那条弱证据分支——
// ROM 升级改了浮点格式就会是这个形状：串变了、摘要没登记、vendor 还在。
const orioleRomVariantStyle = "1|STMicro|1|400.0|0.018|10.0|10000 · 2|MEMSIC|1|2000.0|0.15|5.0|20000 · " +
	"3|AMS|1|8000.0|0.01|2.0|1000 · 4|InvenSense|1|32.0|0.001|0.5|5000 · 5|Google|1|1.0|1.0|1.0|16000 · " +
	"6|STMicro|1|16.0|0.01|1.0|10000 · 8|Google|1|1.0|1.0|1.0|16000 · 32|Google|1|1.0|1.0|1.0|16000"

// orioleStyle 是真机报告 f650cd7f 的 sensors.fingerprint 原文（37 行）。
// 它曾经叫 lemonadepStyle：f650cd7f 无资产绑定、声明层写 NE2213，登记时把
// 摘要记在了 lemonadep 名下。5aaaa50e（Pixel 6 实验台伪装 NE2213 的上传）
// 带着同一串摘要进库，串首 STMicro/MEMSIC/Google 暴露了真实主人——
// 摘要归 oriole，家族跟着串走，不跟着声明层走。
const orioleStyle = "1|STMicro|1|156.9064|0.0047856453|0.001|5000 · 2|MEMSIC|1|3198.1567|0.0976|0.001|10000 · " +
	"3|Google|1|360.0|1.0E-5|0.001|5000 · 4|STMicro|1|34.906063|0.0012217305|0.001|5000 · " +
	"5|AMS|1|1000000.0|0.01|0.001|0 · 6|InvenSense|1|1100.0|1.0E-4|0.001|20000 · 8|AMS|1|5.0|1.0|0.001|0 · " +
	"9|Google|1|9.81|1.0E-5|0.001|5000 · 10|Google|1|156.96|1.0E-5|0.001|20000 · 11|Google|1|1.0|1.0E-5|0.001|5000 · " +
	"14|MEMSIC|1|3198.1567|0.0976|0.001|10000 · 15|Google|1|1.0|1.0E-5|0.001|5000 · 16|STMicro|1|34.906063|0.0012217305|0.001|5000 · " +
	"17|Google|1|1.0|1.0|0.001|-1 · 18|Google|1|1.0|1.0|0.001|0 · 19|Google|1|3.4028235E38|1.0|0.001|0 · " +
	"20|Google|1|1.0|1.0E-5|0.001|5000 · 22|Google|1|1.0|1.0|0.001|0 · 25|Google|1|1.0|1.0|0.001|-1 · " +
	"27|Google|1|3.0|1.0|0.001|0 · 32|Google|1|1.0|1.0|0.001|1000 · 35|STMicro|1|156.9064|0.0047856453|0.001|5000 · " +
	"65538|STMicro|1|85.0|0.00390625|0.001|19231 · 65539|InvenSense|1|65.0|0.01|0.001|20000 · " +
	"65541|Google|1|3.4028235E38|0.0|0.001|0 · 65541|Google|1|3.4028235E38|0.0|0.001|0 · " +
	"65541|Google|1|3.4028235E38|0.0|0.001|0 · 65541|Google|1|3.4028235E38|0.0|0.001|0 · " +
	"65545|STMicro|1|1000000.0|0.0|0.001|16000 · 65548|Google|1|1.6777216E7|1.0|0.001|2500 · " +
	"65548|Google|1|1.6777216E7|1.0|0.001|2500 · 131073|Google|1|1.0|1.0|0.001|0 · 131077|Google|1|255.0|1.0|0.001|0 · " +
	"131083|Google|1|1.0|1.0|0.001|-1 · 131085|Google|1|1.0|1.0|0.001|-1 · 131087|Google|1|1.0|1.0|0.001|-1 · " +
	"131088|Google|1|1000000.0|0.001|0.001|0"

// dipperStyle 是真机报告 bf27becf（MI 8，2026-12-17，第一份 fs35 进 kit 的机器）的
// sensors.fingerprint 原文（39 行）。它是 {1,6} 那个 bug 的现场：小米私有类型号段
// 是 8 位（33171005/33171027/…），10 行合法器件被整条拒绝、按「旧版写法」归档未读。
const dipperStyle = "1|qualcomm|257|78.4532|0.0023938033|0.44|2500 · 2|akm|10058|4912.0|0.15|1.1|10000 · " +
	"3|xiaomi|1|1.0|0.01|0.001|5000 · 4|qualcomm|257|17.452778|5.3265877E-4|2.9|2500 · " +
	"5|ams AG|256|1.0|0.01|0.08|0 · 5|ams AG|256|1.0|0.01|0.08|0 · 6|Bosch|8728|1100.0|0.01|0.72|40000 · " +
	"8|ams AG|256|5.0|0.01|1.0|0 · 8|ams AG|256|5.0|0.01|1.0|0 · 9|qualcomm|1|156.99008|0.01|0.515|5000 · " +
	"10|qualcomm|1|156.99008|0.01|0.515|5000 · 11|xiaomi|1|1.0|0.01|0.001|5000 · 14|akm|10058|4912.0|0.15|1.1|10000 · " +
	"15|qualcomm|1|1.0|0.01|0.515|5000 · 16|qualcomm|257|17.452778|5.3265877E-4|2.9|2500 · " +
	"17|qualcomm|1|1.0|1.0|0.025|-1 · 18|qualcomm|1|1.0|1.0|0.15|0 · 18|qualcomm|1|1.0|1.0|0.15|0 · " +
	"19|qualcomm|1|4.2949673E9|1.0|0.15|0 · 19|qualcomm|1|4.2949673E9|1.0|0.15|0 · 20|qualcomm|1|1.0|0.01|1.05|10000 · " +
	"22|qualcomm|1|1.0|1.0|0.025|0 · 27|xiaomi|1|1.0|1.0|0.001|0 · 27|xiaomi|1|1.0|1.0|0.001|0 · " +
	"29|qualcomm|1|1.0|1.0|0.025|-1 · 29|qualcomm|1|1.0|1.0|0.025|-1 · 30|qualcomm|1|1.0|1.0|0.025|-1 · " +
	"30|qualcomm|1|1.0|1.0|0.025|-1 · 35|qualcomm|257|78.4532|0.0023938033|0.44|2500 · " +
	"33171005|ams AG|256|1.0|0.01|1.0|10000 · 33171007|ams AG|256|1.0|0.01|0.08|10000 · " +
	"33171027|XiaoMi|1|1.0|0.01|0.001|0 · 33171027|XiaoMi|1|1.0|0.01|0.001|0 · 33171029|XiaoMi|1|1.0|0.01|0.001|0 · " +
	"33171029|XiaoMi|1|1.0|0.01|0.001|0 · 33171036|XiaoMi|1|1.0|0.01|0.001|0 · 33171036|XiaoMi|1|1.0|0.01|0.001|0 · " +
	"33171070|xiaomi|1|1.0|1.0|0.001|0 · 33171070|xiaomi|1|1.0|1.0|0.001|0"

func fingerprintFixture(t *testing.T, fingerprint string, declared ...[2]string) surviveReport {
	t.Helper()
	parameters := []Parameter{
		{Group: "cpu", Key: "cpuParts", Label: "cpuParts", Source: "s", Status: "AVAILABLE", Value: strPtr("211|211|211|211|a510|a510|a510")},
	}
	if fingerprint != "" {
		parameters = append(parameters, Parameter{Group: "sensors", Key: "fingerprint", Label: "fingerprint",
			Source: "s", Status: "AVAILABLE", Value: strPtr(fingerprint)})
	}
	for _, d := range declared {
		parameters = append(parameters, Parameter{Group: "system", Key: d[0], Label: d[0], Source: "s",
			Status: "AVAILABLE", Value: strPtr(d[1])})
	}
	return surviveOf(parameters, "test")
}

func fingerprintChannel(t *testing.T, report surviveReport) surviveChannel {
	t.Helper()
	for _, channel := range report.Channels {
		if channel.Key == "sensor.fingerprint" {
			return channel
		}
	}
	t.Fatal("报告里没有 sensor.fingerprint 通道")
	return surviveChannel{}
}

func TestSensorFingerprintShape(t *testing.T) {
	if !sensorFingerprintText(orioleStyle) {
		for _, row := range strings.Split(orioleStyle, " · ") {
			if !sensorFingerprintRow.MatchString(row) {
				t.Logf("bad row: %q", row)
			}
		}
		t.Fatal("oriole 8 行正样本过不了形状校验")
	}
	if !sensorFingerprintText(orioleStyle) {
		t.Fatal("真机 37 行正样本过不了形状校验")
	}
	// MI 8 的 39 行：小米私有类型号段 8 位（33171005/33171027/…）。
	// {1,6} 那个 bug 的现场正样本——它必须过。
	if !sensorFingerprintText(dipperStyle) {
		t.Fatal("MI 8 真机 39 行正样本过不了形状校验（厂商号段 8 位 type 被拒？）")
	}
	bad := []string{
		"",                                       // 空
		"1|STMicro|1|400.0|0.018|10.0",           // 六段
		"1|STMicro|1|400.0|0.018|10.0|1|x",       // 八段
		"1||1|400.0|0.018|10.0|10000",            // 空 vendor
		"a|STMicro|1|400.0|0.018|10.0|10000",     // type 非整数
		"1|STMicro|1|400.0|0.018|10.0|10000\n2|x|1|1|1|1|1", // 控制字符
		"1|a·b|1|1|1|1|1",                       // 段内混入行分隔符
		"33171027012|XiaoMi|1|1.0|0.01|0.001|0", // type 11 位：超出 int 位数，拒
	}
	for _, value := range bad {
		if sensorFingerprintText(value) {
			t.Errorf("形状校验接受了非法值 %q", value)
		}
	}
	// 65 行：超过 64 行上限。逐行拼出来，别手抄。
	rows := make([]string, 65)
	for i := range rows {
		rows[i] = "1|Vendor|1|1.0|1.0|1.0|1000"
	}
	if sensorFingerprintText(strings.Join(rows, " · ")) {
		t.Error("65 行应该被拒")
	}
	rows = rows[:64]
	if !sensorFingerprintText(strings.Join(rows, " · ")) {
		t.Error("64 行应该过")
	}
}

// 登记表的摘要轴必须与真机串对得上：有人改了 orioleStyle 或改了登记表，
// 这条都会红——它钉的是「摘要」与「串」是同一台机器。
func TestSensorFingerprintDigestMatchesRegistry(t *testing.T) {
	for _, pin := range []struct {
		style string
		want  string
		id    string
	}{
		{orioleStyle, "17cdde330f7ae1593809aaf88f20f1d5c6cf4645a9ce4f802dc130e81e74eeb1", "oriole"},
		// dipper 那行来自报告 4706f45f（MI 8，2026-12-17）——{1,10} 修复的真机样本。
		{dipperStyle, "c8401ec61cd5370992f8ad2a3775d4469b57a91184418d6fdd287cf1a08969a8", "dipper"},
	} {
		if got := sensorFingerprintDigest(pin.style); got != pin.want {
			t.Fatalf("%s 的摘要 = %s，登记表钉的是 %s", pin.id, got, pin.want)
		}
		family, ok := matchSensorFingerprintDigest(pin.want)
		if !ok || family.id != pin.id {
			t.Fatalf("摘要 %s 没有登记在 %s 名下", pin.want, pin.id)
		}
	}
}

func TestSensorFingerprintChannel(t *testing.T) {
	cases := []struct {
		name        string
		fingerprint string
		declared    [][2]string
		want        string
	}{
		{
			name: "器件摘要登记着而声明是改机壳",
			// 红方壳形状：NE2213 的器件描述一个字没动，声明层改成 corot / mt6985。
			fingerprint: orioleStyle,
			declared:    [][2]string{{"socModel", "mt6985"}, {"device", "corot"}, {"model", "23078PND5G"}},
			want:        surviveConflict,
		},
		{
			name:        "同族声明记一致",
			fingerprint: orioleStyle,
			declared:    [][2]string{{"model", "Pixel 6"}, {"device", "oriole"}},
			want:        surviveAgree,
		},
		{
			name: "活体红方壳：摘要登记在 oriole 名下而声明是 lemonadep 族",
			// 5aaaa50e 的形状（2026-12-17，Pixel 6 实验台伪装 NE2213 上传）：
			// 器件描述是 oriole 的真串，声明层写成 NE2213 / lemonadep / SM8450。
			// digest-hit oriole + 声明落 lemonadep 族 → conflict。这张表第一次
			// 在活体语料上定罪，不是合成 fixture 自嗨。
			fingerprint: orioleStyle,
			declared:    [][2]string{{"model", "NE2213"}, {"device", "lemonadep"}, {"socModel", "SM8450"}},
			want:        surviveConflict,
		},
		{
			name: "digest 未登记但别名与弱证据签名一致",
			// ROM 变体形状：串变了、摘要没登记、vendor 还在——别名命中 + vendor
			// 签名命中只升 agree，不定罪。
			fingerprint: orioleRomVariantStyle,
			declared:    [][2]string{{"model", "Pixel 6"}, {"device", "oriole"}},
			want:        surviveAgree,
		},
		{
			name:        "vendor 没命中任何弱证据签名记 no-reference",
			fingerprint: "1|Foo|1|1.0|1.0|1.0|1000 · 2|Bar|1|1.0|1.0|1.0|1000 · 3|Baz|1|1.0|1.0|1.0|1000 · 4|Qux|1|1.0|1.0|1.0|1000 · 5|Quux|1|1.0|1.0|1.0|1000 · 6|Thud|1|1.0|1.0|1.0|1000 · 7|Arg|1|1.0|1.0|1.0|1000 · 8|Bamlah|1|1.0|1.0|1.0|1000",
			declared:    [][2]string{{"model", "Pixel 6"}, {"device", "oriole"}},
			want:        surviveNoReference,
		},
		{
			name:        "没带这条字段记 unread 并进缺口",
			fingerprint: "",
			declared:    [][2]string{{"model", "Pixel 6"}},
			want:        surviveUnread,
		},
	}
	for _, c := range cases {
		report := fingerprintFixture(t, c.fingerprint, c.declared...)
		channel := fingerprintChannel(t, report)
		if channel.State != c.want {
			t.Errorf("%s：状态 = %q，想要 %q（detail=%s）", c.name, channel.State, c.want, channel.Detail)
		}
		if c.want == surviveUnread && !strings.Contains(strings.Join(report.Gaps, " "), "sensor.fingerprint") {
			t.Errorf("%s：unread 必须进缺口清单，got %v", c.name, report.Gaps)
		}
	}
}