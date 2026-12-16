package main

import "testing"

// 投影层与协议层的长度上限必须成对钉住。
//
// ## 这条测试存在的唯一理由
//
// 「加了字段忘了加上限」在这个仓库里已经发生过两次：
//   - 2026-12-02：`attestationChain` 被 512 截断，半截 DER 被判成「链是假的」；
//   - 2026-12-04：`fileIntegrity` 被 512 截断，后半截路径断在中间，服务端 400。
//
// 第二次是第一次的翻版，而且中间隔了两周、我还在 AGENTS.md 第 11 条里写过这条规则。
// 「记得」不管用，只有成对的数字能管住。
//
// ## 为什么两侧各钉一份
//
// Go 的常量和 Kotlin 的常量在编译期互不可见。所以两侧各写一份**相同数字**的断言：
// 任何一侧改了数而另一侧没改，那侧的测试就会红。
//
// 这不是重复：这是唯一能在「没有跨语言构建」的前提下把两个数字绑在一起的办法。
// 表在 docs/LIMIT-PAIRS.md，两边都必须与它一致。
func TestProtocolLimitsArePinned(t *testing.T) {
	// 键 = 线上字段名，值与 Kotlin 侧 lanFieldLimit 完全一致。
	// 改这里之前先看 docs/LIMIT-PAIRS.md 与 LanFieldLimitTest.kt。
	pairs := []struct {
		key     string
		ceiling int
		note    string
	}{
		{"attestationChain", attestationChainMaxLen, "证书链 base64"},
		{"attestationChallenge", attestationChallengeMaxLen, "挑战值"},
		{"kernelProvenance", kernelProvenanceMaxLen, "内核伪文件身份"},
		{"selinuxVendorEvidence", selinuxVendorMaxLen, "策略厂商指纹"},
		{"fileIntegrity", fileIntegrityMaxLen, "文件长度交叉校验"},
		{"fingerprint", sensorFingerprintMaxLen, "传感器器件指纹"},
	}
	want := map[string]int{
		"attestationChain":      12288,
		"attestationChallenge":  512,
		"kernelProvenance":      1024,
		"selinuxVendorEvidence": 512,
		"fileIntegrity":         4096,
		"fingerprint":           4096,
	}
	for _, pair := range pairs {
		if pair.ceiling != want[pair.key] {
			t.Errorf("%s（%s）Go 侧上限 = %d，应为 %d；改了就往 docs/LIMIT-PAIRS.md "+
				"和 LanFieldLimitTest.kt 同步改", pair.key, pair.note, pair.ceiling, want[pair.key])
		}
		if pair.ceiling < 512 {
			t.Errorf("%s 的上限 %d 小于通用上限，等于给这一条加了更紧的约束", pair.key, pair.ceiling)
		}
	}

	// 反向：通用值的上限是 512，不许被顺手放宽。
	long := make([]byte, 600)
	for i := range long {
		long[i] = 'a'
	}
	row := Parameter{Group: "system", Key: "romHint", Label: "x", Source: "s",
		Status: "AVAILABLE", Value: strPtr(string(long))}
	if row.valid(4, latestFieldSet) {
		t.Error("通用字段的 512 上限被放宽了：一条 600 字符的普通值不该通过")
	}
}

// 每条特殊字段都必须有「形状」校验，不能只靠长度。
//
// 只有长度上限时，任何 4096 以内的一串字符都合法——包括全是垃圾。
// 那样的字段进了库也没法用，而且会掩盖「客户端根本没实现这条」。
func TestEverySpecialFieldHasAShapeCheck(t *testing.T) {
	cases := []struct {
		key   string
		shape func(string) bool
		valid string
		bad   []string
	}{
		{"attestationChain", attestationChainB64.MatchString,
			"MIICoTCCAkegAwIBAgIBATAKBggqhkjOPQQDAjA5MQwwCgYDVQQKEwNURUUx",
			[]string{"not base64!", "a b c", "中文"}},
		{"kernelProvenance", func(v string) bool {
			return kernelProvenanceWire.MatchString(v)
		}, "/proc/cpuinfo|13|1138|0|0|13|1138|13", []string{"garbage", "/proc/cpuinfo|1|2|3"}},
		{"fileIntegrity", func(v string) bool {
			return fileIntegrityWire.MatchString(v)
		}, "/vendor/etc/x.xml|fe09|2b5|327f|327f|fe09", []string{"garbage", "/vendor/x|1|2|3|4", "/vendor/x|1|2|3|4|zz"}},
		{"selinuxVendorEvidence", selinuxVendorWireValid,
			"tier=t1;files=3;bytes=16959;exynos=9;slsi=11;gs101=4;tensor=0;qti=0;adreno=0;msm=0;kalama=0;mtk=0;mt6=0;kirin=0;mali=2",
			[]string{"garbage", "tier=t1;files=3;bytes=1;exynos=1;exynos=2"}},
	}
	for _, c := range cases {
		if !c.shape(c.valid) {
			t.Errorf("%s 的正样本过不了形状校验：%q", c.key, c.valid)
		}
		for _, bad := range c.bad {
			if c.shape(bad) {
				t.Errorf("%s 接受了非法值 %q", c.key, bad)
			}
		}
	}
}
