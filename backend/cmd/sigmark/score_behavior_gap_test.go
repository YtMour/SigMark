package main

import (
	"testing"
)

// ③ 与 ④ 的护栏：两条「读到了但判据读不懂」的通道，必须留下**命名**的缺口，而且
// 一分都不能扣。
//
// 这两条和 UNPARSEABLE_RAM 是同一个形状：采集成功、判定沉默，沉默和「一致」在报告上
// 逐字节相同。区别只在于沉默的位置——②在硬件层的解析器，③在直接读 parameters 绕过
// 标签表的两条结构通道，④在只看一个字符串字面量的启动标记。
//
// 全部断言都成对出现：**新增一条 gap** + **分数/档位/扣分一处不动**。只断言前者会让
// 「顺手加了扣分」这种改动混过去，只断言后者则会在修复被回退时仍然绿。

// withStatusOnly 把某个键从 values 挪到 statuses。两处同时存在时 scoreFixture 会造出
// 两行，而 parameterStatus 偏好 RESTRICTED、structuralVirtualRead 偏好 AVAILABLE ——
// 那不是一个能被断言的真实采集形态，所以测试里必须先删再加。
func withStatusOnly(values, statuses map[string]string, key, status string) (map[string]string, map[string]string) {
	delete(values, key)
	moved := make(map[string]string, len(statuses)+1)
	for k, v := range statuses {
		moved[k] = v
	}
	moved[key] = status
	return values, moved
}

func gapKeyPresent(score deviceScore, key string) bool {
	for _, gap := range score.Undetermined {
		if containsString(gap.Keys, key) {
			return true
		}
	}
	return false
}

func capCodes(score deviceScore) []string {
	codes := make([]string, 0, len(score.Caps))
	for _, cap := range score.Caps {
		codes = append(codes, cap.Code)
	}
	return codes
}

// sameNumber compares the pointer-valued score so a nil keeps its own identity. Value is a
// *int on purpose — "no number" is a different verdict from zero — so `!=` compares addresses.
func sameNumber(want, got *int) bool {
	if want == nil || got == nil {
		return want == got
	}
	return *want == *got
}

// assertNothingMovedButTheGap is the half of the contract that keeps this a visibility fix
// rather than a scoring change. It compares every number the operator sees.
func assertNothingMovedButTheGap(t *testing.T, want, got deviceScore, wantGaps int) {
	t.Helper()
	if !sameNumber(want.Value, got.Value) || got.Band != want.Band || got.Coverage != want.Coverage {
		t.Fatalf("a named gap moved the verdict: value %v→%v band %q→%q coverage %v→%v",
			want.Value, got.Value, want.Band, got.Band, want.Coverage, got.Coverage)
	}
	if len(got.Caps) != len(want.Caps) {
		t.Fatalf("caps changed: %v → %v", capCodes(want), capCodes(got))
	}
	for _, axisName := range []string{axisDeclaration, axisBehavior, axisUsage} {
		wantAxis := scoreAxisByCode(t, want, axisName)
		gotAxis := scoreAxisByCode(t, got, axisName)
		if len(gotAxis.Deductions) != len(wantAxis.Deductions) {
			t.Fatalf("%s axis deductions changed: %d → %d", axisName,
				len(wantAxis.Deductions), len(gotAxis.Deductions))
		}
		if !sameNumber(gotAxis.Score, wantAxis.Score) || gotAxis.Coverage != wantAxis.Coverage {
			t.Fatalf("%s axis moved: score %v→%v coverage %v→%v", axisName,
				wantAxis.Score, gotAxis.Score, wantAxis.Coverage, gotAxis.Coverage)
		}
	}
	if len(got.Undetermined) != wantGaps {
		t.Fatalf("undetermined count is %d, want exactly %d: %+v",
			len(got.Undetermined), wantGaps, got.Undetermined)
	}
}

// ---- ③ structural channels -------------------------------------------------

func TestScoreRestrictedCpuInfoIsNamed(t *testing.T) {
	values, statuses := pixel6Evidence()
	base := scoreDevice(values, statuses)
	values, statuses = withStatusOnly(values, statuses, "cpu.cpuInfo", "RESTRICTED")
	score := scoreDevice(values, statuses)

	keys := gapKeysByReason(score, "RESTRICTED")
	if !containsString(keys, "cpu.cpuInfo") {
		t.Fatalf("a RESTRICTED cpuInfo left no gap; the channel said nothing and the axis "+
			"looked identical to a handset that was read. gaps=%+v", score.Undetermined)
	}
	assertNothingMovedButTheGap(t, base, score, len(base.Undetermined)+1)
}

func TestScoreUnavailableBoardPlatformIsNamed(t *testing.T) {
	values, statuses := mi8Evidence()
	base := scoreDevice(values, statuses)
	values, statuses = withStatusOnly(values, statuses, "system.boardPlatform", "UNAVAILABLE")
	score := scoreDevice(values, statuses)

	keys := gapKeysByReason(score, "UNAVAILABLE")
	if !containsString(keys, "system.boardPlatform") {
		t.Fatalf("an UNAVAILABLE boardPlatform left no gap; gaps=%+v", score.Undetermined)
	}
	assertNothingMovedButTheGap(t, base, score, len(base.Undetermined)+1)
}

// A field the report never carried is a different fact from a field that was asked for and
// refused, and the plan's line is explicit: the first must stay silent.
func TestScoreAbsentStructuralKeyStaysSilent(t *testing.T) {
	values, statuses := pixel6Evidence()
	if _, ok := values["cpu.cpuInfo"]; ok {
		t.Fatal("fixture changed: pixel6Evidence is supposed not to carry cpu.cpuInfo")
	}
	score := scoreDevice(values, statuses)
	if gapKeyPresent(score, "cpu.cpuInfo") {
		t.Fatalf("a key the report never carried was reported as a read failure: %+v",
			score.Undetermined)
	}
}

// The emulator fixture carries boardPlatform=UNAVAILABLE and is the one golden file this
// patch is expected to move — by one gap and nothing else. Pinning it here means the golden
// diff is explained by a test rather than by a regenerated file nobody read.
func TestScoreEmulatorBoardPlatformGap(t *testing.T) {
	values, statuses := emulatorEvidence()
	score := scoreDevice(values, statuses)

	gaps := 0
	for _, gap := range score.Undetermined {
		if gap.Reason == "UNAVAILABLE" && containsString(gap.Keys, "system.boardPlatform") {
			gaps++
			if gap.Axis != axisBehavior {
				t.Errorf("gap filed on axis %q, want %q", gap.Axis, axisBehavior)
			}
		}
	}
	if gaps != 1 {
		t.Fatalf("emulator boardPlatform produced %d gaps, want exactly 1: %+v",
			gaps, score.Undetermined)
	}
	// value/band/coverage must still equal the same fixture without the row at all: the gap
	// explains an unreadable channel, it does not change what the readable channels said.
	delete(statuses, "system.boardPlatform")
	without := scoreDevice(values, statuses)
	if !sameNumber(score.Value, without.Value) || score.Band != without.Band ||
		score.Coverage != without.Coverage {
		t.Fatalf("the gap moved the verdict: %v/%q/%v → %v/%q/%v",
			without.Value, without.Band, without.Coverage,
			score.Value, score.Band, score.Coverage)
	}
	if len(score.Undetermined) != len(without.Undetermined)+1 {
		t.Fatalf("undetermined %d → %d, want exactly one more",
			len(without.Undetermined), len(score.Undetermined))
	}
}

func TestScoreStructuralGapNeverDeducts(t *testing.T) {
	cases := []struct {
		name     string
		fixture  func() (map[string]string, map[string]string)
		key      string
		status   string
		behavior int
	}{
		{"cpuInfo restricted", pixel6Evidence, "cpu.cpuInfo", "RESTRICTED", 1},
		{"boardPlatform unavailable", mi8Evidence, "system.boardPlatform", "UNAVAILABLE", 1},
	}
	for _, tc := range cases {
		values, statuses := tc.fixture()
		base := scoreDevice(values, statuses)
		values, statuses = withStatusOnly(values, statuses, tc.key, tc.status)
		score := scoreDevice(values, statuses)
		want := behaviorDeductionCodes(base)
		got := behaviorDeductionCodes(score)
		if len(got) != len(want) {
			t.Fatalf("%s: behaviour deductions changed %v → %v", tc.name, want, got)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("%s: behaviour deductions changed %v → %v", tc.name, want, got)
			}
		}
		if codes := capCodes(score); len(codes) != len(capCodes(base)) {
			t.Fatalf("%s: caps changed %v → %v", tc.name, capCodes(base), codes)
		}
	}
}

// ---- ④ qemu boot flag ------------------------------------------------------

func TestScoreZeroBootFlagIsNamedNotPriced(t *testing.T) {
	values, statuses := emulatorEvidence()
	base := scoreDevice(values, statuses)
	values["system.bootQemu"] = "0"
	score := scoreDevice(values, statuses)

	if !gapKeyPresent(score, "system.bootQemu") {
		t.Fatalf("bootQemu=0 left no gap: the value is present on an emulator-only property "+
			"and must not read as clean. gaps=%+v", score.Undetermined)
	}
	if !containsString(gapKeysByReason(score, scoreReasonBootFlagZero), "system.bootQemu") {
		t.Fatalf("bootQemu=0 was filed under the wrong reason: %+v", score.Undetermined)
	}
	if deductions := scoreDeductionsFor(scoreAxisByCode(t, score, axisBehavior), "qemu_boot_flag"); len(deductions) != 0 {
		t.Fatalf("bootQemu=0 was priced: %+v", deductions)
	}
	assertNothingMovedButTheGap(t, base, score, len(base.Undetermined)+1)
}

func TestScoreUnrecognisedBootFlagIsNamed(t *testing.T) {
	values, statuses := emulatorEvidence()
	base := scoreDevice(values, statuses)
	values["system.bootQemu"] = "true"
	score := scoreDevice(values, statuses)

	if !containsString(gapKeysByReason(score, scoreReasonUnrecognisedBootFlag), "system.bootQemu") {
		t.Fatalf("an unrecognised boot flag left no gap: gaps=%+v", score.Undetermined)
	}
	if deductions := scoreDeductionsFor(scoreAxisByCode(t, score, axisBehavior), "qemu_boot_flag"); len(deductions) != 0 {
		t.Fatalf("an unrecognised spelling was priced as QEMU: %+v", deductions)
	}
	assertNothingMovedButTheGap(t, base, score, len(base.Undetermined)+1)
}

// The old path must not be disturbed: a real "1" is still 35 points and a decisive cap, and
// it must not also sprout a gap for saying so. The fixture is the minimal one from
// score_qemu_flag_test.go, because on the emulator fixture the blocklist marker fires first
// and the flag never gets its turn (R2) — asserting there would test the wrong branch.
func TestScoreQemuOneStaysPricedNotGapped(t *testing.T) {
	params := qemuFlagReport("1", "AVAILABLE")
	score := buildDeviceScore(params, profileSignals(params), 0)

	behavior := scoreAxisByCode(t, score, axisBehavior)
	deductions := scoreDeductionsFor(behavior, "qemu_boot_flag")
	if len(deductions) != 1 {
		t.Fatalf("bootQemu=1 no longer priced: %+v", behavior.Deductions)
	}
	if !containsString(capCodes(score), "DECISIVE_VIRTUAL_BUILD") {
		t.Fatalf("bootQemu=1 lost its cap: %v", capCodes(score))
	}
	for _, gap := range score.Undetermined {
		if containsString(gap.Keys, "system.bootQemu") {
			t.Fatalf("a priced boot flag also produced a gap, which double-reports one fact: %+v",
				gap)
		}
	}
}

func TestScoreAbsentBootFlagStaysSilent(t *testing.T) {
	values, statuses := pixel6Evidence()
	score := scoreDevice(values, statuses)
	if gapKeyPresent(score, "system.bootQemu") {
		t.Fatalf("a key the report never carried was reported as a read failure: %+v",
			score.Undetermined)
	}
}
