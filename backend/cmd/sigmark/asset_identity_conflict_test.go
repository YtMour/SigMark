package main

import (
	"strings"
	"testing"
)

// 资产身份冲突判定的回归测试。
//
// 这一组钉住的是「证据不被静默丢掉」：同一把安装键下出现几套核集，必须被数出来、
// 必须被说清，而且空核集不许被算成一台正常机器。

func identityCapture(id, model, cores string, at int64) driftCapture {
	return driftCapture{
		ReportID:    id,
		Model:       model,
		CoreSet:     cores,
		Fingerprint: driftFingerprint(cores),
		CapturedAt:  at,
	}
}

func TestIdentityGroupsByFingerprint(t *testing.T) {
	captures := []driftCapture{
		identityCapture("r1", "SM-S911B", "0x41:0xd4e×3 / 0x41:0xd4d×4 / 0x41:0xd46×1", 1_700_000_000_000),
		identityCapture("r2", "SM-S911B", "0x41:0xd4d×4 / 0x41:0xd46×1 / 0x41:0xd4e×3", 1_700_000_100_000),
		identityCapture("r3", "NE2213", "0x41:0xd46×1 / 0x41:0xd47×3 / 0x41:0xd48×4", 1_700_000_200_000),
	}
	groups := identityGroupCaptures(captures)
	if len(groups) != 2 {
		t.Fatalf("应分成 2 套核集，实际 %d：%+v", len(groups), groups)
	}
	// 顺序：按采集数降序。SM-S911B 有两份，应排在前。
	if groups[0].Reports != 2 || len(groups[0].Models) != 1 || groups[0].Models[0] != "SM-S911B" {
		t.Fatalf("第一组应是 SM-S911B×2：%+v", groups[0])
	}
	// 同一套核集的两种写法必须并成一组，否则「写法不同」会被误读成「换了机器」。
	if groups[0].FirstSeen == "" || groups[0].LastSeen == "" {
		t.Fatalf("首末采集时间不该为空：%+v", groups[0])
	}
}

func TestIdentityMissingCoreSetIsItsOwnGroup(t *testing.T) {
	captures := []driftCapture{
		identityCapture("r1", "MI 8", "0x41:0x802×4 / 0x41:0x803×4", 1_700_000_000_000),
		identityCapture("r2", "MI 8", "", 1_700_000_100_000),
	}
	groups := identityGroupCaptures(captures)
	if len(groups) != 2 {
		t.Fatalf("空核集必须单独成组，实际 %d 组：%+v", len(groups), groups)
	}
	verdict, text := identityVerdictOf(groups)
	if verdict != identityVerdictSingle {
		t.Fatalf("只有一套真实核集时不许判成键复用：%s（%s）", verdict, text)
	}
}

func TestIdentityVerdictCountsOnlyRealHardware(t *testing.T) {
	groups := []identitySplitGroup{
		{Fingerprint: "0xd4d+0xd4e+0xd46", Reports: 2},
		{Fingerprint: "(核集缺失)", Reports: 1},
	}
	if verdict, _ := identityVerdictOf(groups); verdict != identityVerdictSingle {
		t.Fatalf("「核集缺失」不是另一台机器：%s", verdict)
	}
	groups = append(groups, identitySplitGroup{Fingerprint: "0xd46+0xd47+0xd48", Reports: 1})
	verdict, text := identityVerdictOf(groups)
	if verdict != identityVerdictReused {
		t.Fatalf("两套真实核集必须判成 reused-across-hardware：%s", verdict)
	}
	if !strings.Contains(text, "键是从别的设备搬来的") {
		t.Fatalf("结论要说明成因，不能只报数字：%s", text)
	}
}

func TestIdentityVerdictWithoutAnyHardware(t *testing.T) {
	verdict, text := identityVerdictOf([]identitySplitGroup{{Fingerprint: "(核集缺失)", Reports: 3}})
	if verdict != identityVerdictSplit {
		t.Fatalf("全是空核集时应如实说无法判断：%s（%s）", verdict, text)
	}
	if !strings.Contains(text, "缺的是证据") {
		t.Fatalf("要说清缺的是证据而不是结论：%s", text)
	}
	if verdict, _ := identityVerdictOf(nil); verdict != identityVerdictSplit {
		t.Fatalf("没有采集时也应给无法判断：%s", verdict)
	}
}

func TestIdentityMaskDigestKeepsOnlyPrefix(t *testing.T) {
	full := "9f2c1e4b8a7d6c5f4e3b2a1908070605f4e3d2c1b0a99887766554433221100"
	masked := identityMaskDigest(full)
	if masked != full[:8] {
		t.Fatalf("应只保留前 8 位：%q", masked)
	}
	if strings.Contains(full, masked) && len(masked) != 8 {
		t.Fatalf("掩码后长度不该是 %d", len(masked))
	}
	// 短摘要不许 panic，也不许被补零成 8 位（补零会造出并不存在的键）。
	if got := identityMaskDigest("abc"); got != "abc" {
		t.Fatalf("短摘要应原样返回：%q", got)
	}
}

func TestIdentityStampTextRejectsZero(t *testing.T) {
	if got := identityStampText(0); got != "" {
		t.Fatalf("没有采集时间时不该渲染成 1970：%q", got)
	}
	if got := identityStampText(1_700_000_000_000); !strings.HasPrefix(got, "2023-") {
		t.Fatalf("毫秒时间戳应渲染成 RFC 3339：%q", got)
	}
}
