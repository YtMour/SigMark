package main

import (
	"strings"
	"testing"
)

// L3 语料校准（2026-12-15，基线 32 份）钉的三条规则。语料里真机假阳共四份：
// NE2213 十三份 DECISIVE_KERNEL_PROJECTION + 三份 DECISIVE_FOREIGN_POLICY，
// SM-S911B 一份 DECISIVE_FOREIGN_PROFILE。三条规则各救一族，逐条有实测出处。

// 干净的 NE2213 provenance（报告 78024d8c 原值）：五条探针全核对通过。
const cleanProvenance = "/proc/cpuinfo|13|f00000a1|0|0|13|f00000a1|13;" +
	"/sys/devices/system/cpu/cpu0/cpu_capacity|14|7c85|1000|0|14|7c85|14;" +
	"/sys/devices/system/cpu/cpu4/cpu_capacity|14|7c89|1000|0|14|7c89|14;" +
	"/sys/devices/system/cpu/cpu7/cpu_capacity|14|7c8c|1000|0|14|7c8c|14;" +
	"/proc/meminfo|13|f00000a5|0|0|13|f00000a5|13"

// flakedProvenance 把开头若干条探针换成翻过的形状。
// adversarial=false 是 NE2213 十二份采集里的真实形状：fd 落到 rootfs 连续 inode、
// stat 侧仍是真伪文件（open 侧缓存类）；adversarial=true 是钩子/投影的形状：
// fd 与 stat 一致、同属外来文件系统（身份类）。
func flakedProvenance(flakes int, adversarial bool) string {
	bad := []string{
		"/proc/cpuinfo|1|4c4|768|8|13|f00000a1|13",
		"/proc/meminfo|1|4c5|2048|16|13|f00000a5|13",
	}
	if adversarial {
		bad = []string{
			"/proc/cpuinfo|1|4c4|768|8|1|4c4|13",
			"/proc/meminfo|1|4c5|2048|16|1|4c5|13",
		}
	}
	probes := strings.Split(cleanProvenance, ";")
	for i := 0; i < flakes; i++ {
		probes[len(probes)-1-i] = bad[i%len(bad)]
	}
	return strings.Join(probes, ";")
}

func capsByCode(score deviceScore) []string {
	out := []string{}
	for _, cap := range score.Caps {
		out = append(out, cap.Code)
	}
	return out
}

// 规则一：samsung 族只确认、不指控。Pixel 6 与 NE2213 的 T1 扫描逐 token 相同
// （exynos=12 slsi=22 gs101=12，qti=0）——AOSP 模板带进 vendor_hwservice_contexts 的
// rild_exynos / libion_exynos / vendor.samsung_slsi.* 条目，每台设备都在场。
// 拿它指控等于「不是三星流片的硅就报红」。
func TestSamsungTokensConfirmButNeverAccuse(t *testing.T) {
	reading := parseSelinuxVendor("tier=t1;files=5;bytes=80609;exynos=12;slsi=22;gs101=12;tensor=0;qti=0;adreno=0;msm=0;kalama=0;mtk=0;mt6=0;kirin=0;mali=4")
	if !reading.Parsed {
		t.Fatal("NE2213 的扫描串没解析出来")
	}
	for _, declared := range []string{"qualcomm", "mediatek", "hisilicon", ""} {
		foreign := reading.foreignFamilies(declared)
		if _, ok := foreign["samsung"]; ok {
			t.Fatalf("声明 %q 时 samsung 族还在指控：%v（AOSP 模板残留没有分辨力）", declared, foreign)
		}
	}
	if got := reading.confirmedFamily("samsung"); len(got) != 3 {
		t.Fatalf("确认方向丢了：samsung 族应确认 exynos/slsi/gs101 三个 token，实得 %v", got)
	}
	// 高通族自己的 token 够数时照样能指控（只豁免 samsung 一个族）。
	qcom := parseSelinuxVendor("tier=t1;files=5;bytes=40000;exynos=0;slsi=0;gs101=0;tensor=0;qti=9;adreno=9;msm=9;kalama=0;mtk=0;mt6=0;kirin=0;mali=0")
	if got := qcom.foreignFamilies("mediatek"); len(got["qualcomm"]) != 3 {
		t.Fatalf("qualcomm 族指控失效：%v", got)
	}
}

// 规则二：FOREIGN_PROFILE 的压档要硅身份背书。核集确认声明那颗、画像值却撞上
// 别的登记芯片 = 原型值撞车（160/498/1024 与 652 MiB 这组数在 2022 年后的旗舰上
// 到处撞车），信硅：30 分 deduction 留着，压档不给。核集撞上别的登记芯片
// （SM-S911B 的核集逐字是 gs101 的那套）或核集不确认声明那颗 = 硅在说别的芯片，
// 压档保留——语料里 SM-S911B 的压档就是这一支，它没错。
func TestForeignProfileCapNeedsSiliconEndorsement(t *testing.T) {
	cases := []struct {
		name    string
		soc     string
		parts   string
		wantCap bool
	}{
		{"核集确认声明那颗 + 画像撞车：只扣分不压档", "sm8550", "0x41:0xd4e×1 / 0x41:0xd4d×2 / 0x41:0xd47×2 / 0x41:0xd46×3", false},
		{"SM-S911B：核集逐字是 gs101 的那套，压档保留", "sm8550", "0x41:0xd05×4 / 0x41:0xd0b×2 / 0x41:0xd44×2", true},
		{"Pixel 6 硅伪装 sm8450：核集不确认，压档保留", "sm8450", "0x41:0xd05×4 / 0x41:0xd0b×2 / 0x41:0xd44×2", true},
	}
	for _, tc := range cases {
		score := scoreEvidenceAt(map[string]string{
			"system.socModel":     tc.soc,
			"cpu.cpuParts":        tc.parts,
			"cpu.cpuCapacity":     "160/498/1024",
			"memory.cmaTotal":     "652 MiB",
			"runtime.glesRenderer": "Mali-G710",
		}, nil, 2026)
		var deduction, cap int
		for _, axis := range score.Axes {
			for _, d := range axis.Deductions {
				if d.Code == "FOREIGN_PROFILE" {
					deduction++
				}
			}
		}
		for _, code := range capsByCode(score) {
			if code == "DECISIVE_FOREIGN_PROFILE" {
				cap++
			}
		}
		if deduction != 1 {
			t.Fatalf("%s：FOREIGN_PROFILE deduction = %d，应为 1（画像撞车至少扣 30 分）", tc.name, deduction)
		}
		if tc.wantCap && cap != 1 {
			t.Fatalf("%s：硅身份指认了别的芯片，压档应保留：%v", tc.name, capsByCode(score))
		}
		if !tc.wantCap && cap != 0 {
			t.Fatalf("%s：核集确认了声明那颗，压档应被硅身份挡掉：%v", tc.name, capsByCode(score))
		}
	}
}

// 规则三：open 侧缓存类的身份不一致不是投影。真投影的 fd/stat 至少一侧是外来
// 文件系统（身份类）；NE2213 十三份采集是 fd 落 rootfs 连续 inode、stat 侧真伪
// 文件、缓存内容长度与真机相符（缓存类）——缺口 probe_failed，重采可能有用。
func TestKernelProjectionCacheClassIsNotProjection(t *testing.T) {
	cases := []struct {
		flakes      int
		adversarial bool
		wantCap     bool
	}{
		{1, false, false},
		{5, false, false},
		{2, true, true},
	}
	for _, tc := range cases {
		score := scoreEvidenceAt(map[string]string{
			"system.socModel":              "SM8450",
			"cpu.cpuParts":                 "0x41:0xd46×4 / 0x41:0xd47×3 / 0x41:0xd48×1",
			"environment.kernelProvenance": flakedProvenance(tc.flakes, tc.adversarial),
		}, nil, 2026)
		capped := false
		for _, code := range capsByCode(score) {
			if code == "DECISIVE_KERNEL_PROJECTION" {
				capped = true
			}
		}
		if tc.wantCap && !capped {
			t.Fatalf("%d 条身份类探针不一致：投影应压档，实得 caps=%v", tc.flakes, capsByCode(score))
		}
		if !tc.wantCap && capped {
			t.Fatalf("%d 条缓存类探针不一致：flake 不该压档，实得 caps=%v", tc.flakes, capsByCode(score))
		}
	}
	// 缓存类不能沉默：probe_failed 缺口要现形，「重采可能有用」是它的语义。
	score := scoreEvidenceAt(map[string]string{
		"system.socModel":              "SM8450",
		"cpu.cpuParts":                 "0x41:0xd46×4 / 0x41:0xd47×3 / 0x41:0xd48×1",
		"environment.kernelProvenance": flakedProvenance(5, false),
	}, nil, 2026)
	flake := false
	for _, gap := range score.Undetermined {
		if gap.Reason != scoreReasonProbeFailed {
			continue
		}
		for _, key := range gap.Keys {
			if strings.Contains(key, "kernelProvenance") {
				flake = true
			}
		}
	}
	if !flake {
		reasons := []string{}
		for _, gap := range score.Undetermined {
			reasons = append(reasons, gap.Reason+"["+strings.Join(gap.Keys, ",")+"]")
		}
		t.Fatalf("缓存类不一致没留下 probe_failed 缺口：沉默被读成了干净；undetermined=%v", reasons)
	}
}