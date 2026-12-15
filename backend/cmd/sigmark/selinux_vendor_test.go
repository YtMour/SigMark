package main

import (
	"strings"
	"testing"
)

// SELinux 策略厂商指纹（字段集 33）的测试。
//
// 这一组钉三件事，每一件都对应一个真实会犯的错：
//
//  1. **mali 不能指认 Exynos**。Mali 是 ARM 的 GPU，三星与联发科都在用。
//     拿它指认会让所有 MediaTek 设备被判成三星——和仓库里 sm8550 误用 mt6985
//     三件套那次是同一类错，只是换了一层。
//  2. **gs101 属于 samsung 家族**。Tensor G1/G2 由三星代工，策略里留的是三星类型名。
//     把 gs101 单列成 google 会让每一台真 Pixel 6 都被判成 FOREIGN_POLICY。
//  3. **沉默 ≠ 通过**。文件读不到、读了但没命中、解析不了，三者都不能算 confirmed。

// selinuxSample 拼一条线上格式的词表计数。
func selinuxSample(files, bytes int, counts map[string]int) string {
	var sb strings.Builder
	sb.WriteString("tier=t1")
	sb.WriteString(";files=")
	sb.WriteString(selinuxItoa(files))
	sb.WriteString(";bytes=")
	sb.WriteString(selinuxItoa(bytes))
	for _, token := range selinuxVendorTokens {
		sb.WriteString(";")
		sb.WriteString(token)
		sb.WriteString("=")
		sb.WriteString(selinuxItoa(counts[token]))
	}
	return sb.String()
}

// selinuxItoa 避开 paging_test.go 里的 itoa：同名会在同包里冲突。
func selinuxItoa(n int) string {
	if n == 0 {
		return "0"
	}
	digits := "0123456789"
	out := ""
	for n > 0 {
		out = string(digits[n%10]) + out
		n /= 10
	}
	return out
}

// 真机实测的计数（Pixel 6 伪装 OnePlus 10 Pro，T1 三个文件 16959 字节）。
// 声明的 SM8450 属于 qualcomm 家族，而策略里一个高通词都没有，三星词却一堆。
const realSamsungPolicy = "tier=t1;files=3;bytes=16959" +
	";exynos=12;slsi=11;gs101=12;tensor=0;qti=0;adreno=0;msm=0;kalama=0;mtk=0;mt6=0;kirin=0;mali=4"

// 同一份真机载荷掺进联发科词：samsung 族自 2026-12-15 语料校准起只确认、不指控
// （AOSP 模板带进 vendor_hwservice_contexts 的 rild_exynos / libion_exynos /
// vendor.samsung_slsi.* 每台设备都在场，Pixel 6 与 NE2213 逐 token 相同），
// 所以「策略指纹判外来」的守卫用例必须让**另一个**家族够数地出现。
const realMediatekLacedPolicy = "tier=t1;files=3;bytes=16959" +
	";exynos=12;slsi=11;gs101=12;tensor=0;qti=0;adreno=0;msm=0;kalama=0;mtk=9;mt6=9;kirin=0;mali=4"

func TestSelinuxVendorWireFormatParses(t *testing.T) {
	value := realSamsungPolicy
	row := Parameter{Group: "environment", Key: "selinuxVendorEvidence", Label: "SELinux 策略厂商指纹",
		Source: "FileInputStream(/vendor/etc/selinux/*_contexts)", Status: "AVAILABLE", Value: &value}
	if !row.valid(4, 33) {
		t.Fatal("真机载荷过不了字段集 33 的校验：现场表现就是「一直上传失败」")
	}
	if row.valid(4, 32) {
		t.Fatal("字段集 32 不该接受字段集 33 才有的键")
	}
	// 形状钉死的意义：这条值的全部用途是「只报计数」。允许任意 key 等于让它
	// 退化成第二个备注字段，而备注字段不能当证据用。
	for _, bad := range []string{
		"tier=t1;files=3;bytes=100;shellHacked=1",
		"files=3;bytes=100",
		"tier=t1;files=3;bytes=abc",
		"tier=t1;files=3;bytes=100;exynos=-1",
		"tier=t1;files=3;bytes=100;exynos=1;exynos=2",
	} {
		bad := bad
		row := Parameter{Group: "environment", Key: "selinuxVendorEvidence", Label: "x",
			Source: "s", Status: "AVAILABLE", Value: &bad}
		if row.valid(4, 33) {
			t.Fatalf("不该接受 %q", bad)
		}
	}
}

func TestSelinuxVendorParsesCounts(t *testing.T) {
	reading := parseSelinuxVendor(realSamsungPolicy)
	if !reading.Present || !reading.Parsed {
		t.Fatalf("真机载荷应可解析：%+v", reading)
	}
	if reading.Files != 3 || reading.Bytes != 16959 {
		t.Fatalf("files=%d bytes=%d", reading.Files, reading.Bytes)
	}
	if reading.Counts["exynos"] != 12 || reading.Counts["slsi"] != 11 || reading.Counts["mali"] != 4 {
		t.Fatalf("计数不对：%+v", reading.Counts)
	}
	if reading.Counts["qti"] != 0 || reading.Counts["mtk"] != 0 {
		t.Fatalf("零命中也必须被记录：%+v", reading.Counts)
	}
}

func TestSelinuxVendorMissingIsNotAPass(t *testing.T) {
	// 三种「没数据」都要与「读了且确认」分开。
	if reading := parseSelinuxVendor(""); reading.Present || reading.Parsed {
		t.Fatalf("空值不该算 Present：%+v", reading)
	}
	for _, raw := range []string{"tier=t1", "tier=t1;files=0;bytes=0", "garbage", "files=3;bytes=x"} {
		reading := parseSelinuxVendor(raw)
		if !reading.Present {
			t.Fatalf("%q 应当算 Present（带了这个字段）", raw)
		}
		if reading.Parsed {
			t.Fatalf("%q 不该被当成解析成功：沉默不能当通过", raw)
		}
	}
	// 字段在但状态不是 AVAILABLE：也是 Present，不是缺失。
	if reading := selinuxVendorFromRow(profileEvidence{Key: selinuxVendorParameter, Status: "RESTRICTED"}); !reading.Present {
		t.Fatal("RESTRICTED 应当算 Present（接了这条通道但没读到）")
	}
	if reading := selinuxVendorFromRow(profileEvidence{Key: selinuxVendorParameter, Status: "NOT_ARCHIVED"}); reading.Present {
		t.Fatal("NOT_ARCHIVED 是旧报告没这个字段，不该算 Present")
	}
}

// mali 是歧义词：它照常计数，但永远不能把设备指认成任何家族。
func TestSelinuxVendorMaliIsAmbiguous(t *testing.T) {
	reading := parseSelinuxVendor(selinuxSample(3, 16959, map[string]int{"mali": 13}))
	// mali 无论出现多少次都不能确认或指控任何家族。
	for family := range selinuxVendorFamilies {
		if got := reading.confirmedFamily(family); len(got) != 0 {
			t.Fatalf("mali 不该确认 %s：%+v", family, got)
		}
	}
	if foreign := reading.foreignFamilies("samsung"); len(foreign) != 0 {
		t.Fatalf("mali 不该指控任何家族：%+v", foreign)
	}
	// 而它确实被记了数——「歧义词出现了」本身是事实。
	if reading.Counts["mali"] != 13 {
		t.Fatalf("mali 计数丢失：%+v", reading.Counts)
	}
	// 而它确实在歧义清单里——不靠「不在 families 里」推断，
	// 那样将来加词时漏登记会静默变成「不指认」，看起来像没问题。
	found := false
	for _, token := range ambiguousSelinuxTokens {
		if token == "mali" {
			found = true
		}
	}
	if !found {
		t.Fatal("mali 必须在显式歧义清单里")
	}
}

// gs101 属于 samsung 家族：Tensor G1/G2 由三星代工，策略里留的是三星类型名。
// 这一条一旦写错，每一台诚实的 Pixel 6 都会被判成 FOREIGN_POLICY。
func TestSelinuxVendorGenuinePixelIsNotForeign(t *testing.T) {
	for _, id := range []string{"gs101", "GS101", " gs101 "} {
		if family := socFamily(id); family != "samsung" {
			t.Fatalf("socFamily(%q) = %q，应为 samsung（Tensor 由三星代工）", id, family)
		}
	}
	// 声明 gs101 时，真机那份三星策略应当判 confirmed，而不是 foreign。
	values := map[string]string{
		"system.socModel":                   "gs101",
		"cpu.cpuParts":                      "0x41:0xd05×4 / 0x41:0xd0b×2 / 0x41:0xd44×2",
		"runtime.glesRenderer":              "Mali-G78 MP20",
		"system.device":                     "oriole",
		"environment.overlayDeviceCodename": "oriole",
		"memory.totalRam":                   "7.44 GiB", "memory.physicalRam": "7.43 GiB", "memory.kernelMemTotal": "7.44 GiB",
		"cpu.cpuCapacity": "160/498/1024", "memory.cmaTotal": "652 MiB",
		selinuxVendorParameter: realSamsungPolicy,
	}
	label := factsFrom(values)
	if label.State == "hit" {
		for _, basis := range label.Basis {
			if strings.HasPrefix(basis, "foreign_policy:") {
				t.Fatalf("诚实的 Pixel 6 被判成策略来自别的厂商：%v", label.Basis)
			}
		}
	}
	if !containsString(label.Basis, "selinux_vendor") {
		t.Fatalf("声明 gs101 时策略通道应判 confirmed，实际 basis = %v", label.Basis)
	}
}

// 读不到策略文件时绝不能判通过。
// 声明高通、策略里掺了够数的联发科词：这才是真矛盾，而且要给决定性上限。
// 后半段是校准的反向断言：同一台声明高通、策略里只有 samsung 词（AOSP 模板残留的
// 形状，语料里 NE2213 三份 FOREIGN_POLICY 的现场）——samsung 只确认不指控，不许压档。
func TestScoreForeignPolicyIsDecisive(t *testing.T) {
	values := map[string]string{
		"system.socModel":                   "SM8450",
		"cpu.cpuParts":                      "0x41:0xd46×4 / 0x41:0xd47×3 / 0x41:0xd48×1",
		"runtime.glesRenderer":              "Adreno (TM) 730",
		"system.device":                     "lemonadep",
		"environment.overlayDeviceCodename": "lemonadep",
		"memory.totalRam":                   "12.00 GiB", "memory.physicalRam": "7.44 GiB", "memory.kernelMemTotal": "7.44 GiB",
		"cpu.cpuCapacity": "256/640/1024", "memory.cmaTotal": "448 MiB",
		selinuxVendorParameter: realMediatekLacedPolicy,
	}
	statuses := map[string]string{}
	score := scoreDevice(values, statuses)
	found := false
	for _, cap := range score.Caps {
		if cap.Code == "DECISIVE_FOREIGN_POLICY" {
			found = true
			if cap.Band != bandD {
				t.Fatalf("策略矛盾的压档 = %v，应为 D", cap.Band)
			}
			if !strings.Contains(cap.Reason, "mediatek") {
				t.Fatalf("压档理由该点名命中的家族：%q", cap.Reason)
			}
		}
	}
	if !found {
		t.Fatalf("缺 DECISIVE_FOREIGN_POLICY 上限：caps=%+v", score.Caps)
	}

	// 反向断言：samsung 词单独在场（AOSP 模板形状）不指控。
	values[selinuxVendorParameter] = realSamsungPolicy
	score = scoreDevice(values, statuses)
	for _, cap := range score.Caps {
		if cap.Code == "DECISIVE_FOREIGN_POLICY" {
			t.Fatalf("只有 samsung 词（模板残留）也压了档：%+v", cap)
		}
	}
}

// 看板口径：策略指纹要单独成一条通道，且沉默不能算一致。
func TestSurvivabilitySelinuxPolicyChannel(t *testing.T) {
	channelOf := func(report surviveReport, key string) (surviveChannel, bool) {
		for _, channel := range report.Channels {
			if channel.Key == key {
				return channel, true
			}
		}
		return surviveChannel{}, false
	}

	base := func(declared string, policy string) map[string]string {
		return map[string]string{
			"system.socModel":      declared,
			"cpu.cpuParts":         surviveTensorParts,
			selinuxVendorParameter: policy,
		}
	}

	// 声明 gs101（三星代工的 Tensor）：策略里的三星词正是本家族，判 agree。
	genuine := surviveOf(surviveFixture(base("gs101", realSamsungPolicy)), "Pixel 6")
	if channel, ok := channelOf(genuine, "kernel.selinuxPolicy"); !ok || channel.State != surviveAgree {
		t.Fatalf("诚实 Pixel 6 的策略指纹应判 agree：%+v", genuine.Channels)
	}

	// 声明高通、策略掺了够数的联发科词：判 conflict，且明细要说出命中的是哪一家。
	// samsung 词单独在场是指控不了任何东西的模板残留（见 realMediatekLacedPolicy）。
	disguised := surviveOf(surviveFixture(base("SM8450", realMediatekLacedPolicy)), "OnePlus 10 Pro")
	channel, ok := channelOf(disguised, "kernel.selinuxPolicy")
	if !ok || channel.State != surviveConflict {
		t.Fatalf("策略与声明不符时应判 conflict：%+v", disguised.Channels)
	}
	if !strings.Contains(channel.Detail, "mediatek") || !strings.Contains(channel.Detail, "qualcomm") {
		t.Fatalf("明细该同时说出命中哪家、声明哪家：%q", channel.Detail)
	}
	if disguised.Status != surviveVerdictDisguised {
		t.Fatalf("有冲突时整台机器应判 disguised：%s", disguised.Status)
	}

	// 旧报告没有这一项：missing，不进分母，也不许在没有任何读数时声称一致。
	legacy := surviveOf(surviveFixture(map[string]string{
		"system.socModel": "gs101",
		"cpu.cpuParts":    surviveTensorParts,
	}), "Pixel 6")
	if channel, ok := channelOf(legacy, "kernel.selinuxPolicy"); !ok || channel.State != surviveMissing {
		t.Fatalf("旧报告应记 missing：%+v", channel)
	}
}

func TestSelinuxVendorUnreadableIsAGapNotAPass(t *testing.T) {
	values := map[string]string{
		"system.socModel":                   "gs101",
		"cpu.cpuParts":                      "0x41:0xd05×4 / 0x41:0xd0b×2 / 0x41:0xd44×2",
		"runtime.glesRenderer":              "Mali-G78 MP20",
		"system.device":                     "oriole",
		"environment.overlayDeviceCodename": "oriole",
		// 带了字段但解析不了（模拟被截断）。
		selinuxVendorParameter: "tier=t1;files=0;bytes=0",
	}
	label := factsFrom(values)
	if containsString(label.Basis, "selinux_vendor") {
		t.Fatalf("解析不了的策略证据被当成确认：%v", label.Basis)
	}
	if !containsString(label.Basis, unparseableBasisPrefix+selinuxVendorParameter) {
		t.Fatalf("应当记成 unparseable 缺口：%v", label.Basis)
	}
}

// 声明未登记的 SoC：没有家族可对。有读数就记缺口，不能猜、也不能判冲突。
func TestSelinuxVendorUnregisteredSocIsSilence(t *testing.T) {
	values := map[string]string{
		"system.socModel":      "exynos9999",
		selinuxVendorParameter: realSamsungPolicy,
	}
	label := factsFrom(values)
	for _, basis := range label.Basis {
		if strings.HasPrefix(basis, "foreign_policy:") {
			t.Fatalf("未登记声明不该判 foreign_policy：%v", label.Basis)
		}
	}
	// basis 里跟的是**字段名**而不是通道名：score.go 的 basisKeys 按证据行的
	// Key 找行，写成通道名（selinux_vendor）就永远找不到，缺口也就永远出不来。
	// 这条曾经真的错了——缺口代码写好了但一条都不显示。
	if !containsString(label.Basis, "unregistered_soc:"+selinuxVendorParameter) {
		t.Fatalf("应当记 unregistered_soc 缺口：%v", label.Basis)
	}
}
