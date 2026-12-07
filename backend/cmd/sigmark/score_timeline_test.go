package main

import "testing"

// The declaration timeline cross-check: `system.patch` must not be newer than
// `system.buildTime`.
//
// Every value below is copied from the archive (2026-11-26), not invented, because the whole
// point is that the *measured* shape decides this rule:
//
//	dd334a08  MI 8, factory ROM      buildTime 2021-10-28T07:01:40Z  patch 2020-12-01  clean
//	6642e350  LDPlayer 9             buildTime 2026-06-15T02:46:59Z  patch 2024-02-05  clean
//	2a3d84b6  Samsung-shaped model   buildTime 2024-08-13T01:28:42Z  patch 2026-07-05  contradiction
//	867ad26e  Pixel 6 test unit      buildTime 2024-08-09T12:44:12Z  patch 2026-07-05  contradiction
//
// Two of the four archived machines invert, which is exactly why the rule is worth five points
// and not thirty: it fires often enough to be useful and often enough that "one device" is not
// a calibration.

// timelineScore projects a fixture that carries only the two rows this rule reads. Keeping the
// fixture minimal is deliberate: any other row could contribute a deduction and make a failure
// here ambiguous.
func timelineScore(values, statuses map[string]string) deviceScore {
	parameters := scoreFixture(values, statuses)
	return buildDeviceScore(parameters, profileSignals(parameters), 0)
}

func timelineDeductions(t *testing.T, score deviceScore) []scoreDeduction {
	t.Helper()
	return scoreDeductionsByCode(scoreAxisByCode(t, score, axisDeclaration),
		"DECLARATION_TIMELINE_INVERSION")
}

// timelineGaps returns only the declaration gaps that concern the two timeline rows. The
// declaration axis emits gaps for its own units too (hardware, identity, overlay), and a test
// about the timeline must not read those as its own.
func timelineGaps(t *testing.T, score deviceScore) []scoreUndetermined {
	t.Helper()
	out := []scoreUndetermined{}
	for _, gap := range scoreUndeterminedForAxis(score, axisDeclaration) {
		if containsString(gap.Keys, "system.buildTime") || containsString(gap.Keys, "system.patch") {
			out = append(out, gap)
		}
	}
	return out
}

// A patch date later than the build date is a date that cannot be true: a ROM cannot ship a
// fix that did not exist when it was compiled. Both archived machines that show this shape are
// graded as contradictions.
func TestScoreDeclarationTimelinePatchAfterBuildIsAPaidFinding(t *testing.T) {
	cases := []struct{ name, buildTime, patch string }{
		{"samsung-shaped-2a3d84b6", "2024-08-13T01:28:42Z", "2026-07-05"},
		{"pixel6-unit-867ad26e", "2024-08-09T12:44:12Z", "2026-07-05"},
	}
	for _, c := range cases {
		score := timelineScore(map[string]string{
			"system.buildTime": c.buildTime,
			"system.patch":     c.patch,
		}, nil)
		deductions := timelineDeductions(t, score)
		if len(deductions) != 1 {
			t.Fatalf("%s: deductions = %+v, want exactly one timeline inversion", c.name, deductions)
		}
		got := deductions[0]
		if got.Points != declarationTimelinePoints {
			t.Errorf("%s: points = %d, want %d", c.name, got.Points, declarationTimelinePoints)
		}
		if got.Axis != axisDeclaration {
			t.Errorf("%s: axis = %q, want %q", c.name, got.Axis, axisDeclaration)
		}
		if len(got.Keys) != 2 || !containsString(got.Keys, "system.buildTime") ||
			!containsString(got.Keys, "system.patch") {
			t.Errorf("%s: keys = %v, want both timeline rows", c.name, got.Keys)
		}
		if got.Detail == "" {
			t.Errorf("%s: a paid finding must explain itself", c.name)
		}
		// Non-decisive by design: a vendor can push a patch-only OTA without rebuilding
		// ro.build.date, so this may never cap a band on its own.
		if score.Decisive || len(score.Caps) != 0 {
			t.Errorf("%s: caps = %+v, want none — the timeline rule is auxiliary", c.name, score.Caps)
		}
	}
}

// What the five points actually cost, measured on a device that otherwise scores a clean A.
//
// R11 forbids band A as soon as any axis carries a deduction, so the real consequence of this
// branch is "loses the A", not "loses five points". That is the intended behaviour — a date
// pair that cannot both be true means "nothing disagreed" cannot honestly be claimed — but it
// is a consequence the weight does not advertise, so it is asserted rather than assumed.
func TestScoreDeclarationTimelineCostsTheTopBandOnAnOtherwiseCleanDevice(t *testing.T) {
	values, statuses := mi8Evidence()
	clean := buildDeviceScore(scoreFixture(values, statuses), profileSignals(scoreFixture(values, statuses)), 0)
	if clean.Value == nil || *clean.Value != 100 || clean.Band != bandA {
		t.Fatalf("the MI 8 anchor is no longer 100/A (got %v/%q); this test needs a clean "+
			"baseline to measure against", clean.Value, clean.Band)
	}

	// The same device, with only its declared timeline rewritten into the contradiction seen
	// on 2a3d84b6. Every other row is untouched, so the delta is attributable to this branch.
	values["system.buildTime"] = "2024-08-13T01:28:42Z"
	values["system.patch"] = "2026-07-05"
	parameters := scoreFixture(values, statuses)
	hit := buildDeviceScore(parameters, profileSignals(parameters), 0)

	if got := timelineDeductions(t, hit); len(got) != 1 {
		t.Fatalf("deductions = %+v, want exactly one timeline inversion", got)
	}
	// Deduction points live on a 0–100 scale *inside* the axis, and the published value is the
	// weight-averaged combination of the axes (declaration 40 / behavior 35 / usage 25). So a
	// five-point declaration deduction costs 5 × 40/100 = 2 points of the total, not 5. This
	// assertion pins that conversion: it is the difference between "low weight" being true and
	// being a word in a comment.
	if hit.Value == nil || *hit.Value != 98 {
		t.Errorf("value = %v, want 98 (100 − %d×40/100)", hit.Value, declarationTimelinePoints)
	}
	if hit.Band != bandB {
		t.Errorf("band = %q, want %q: R11 drops the A on any deduction, so a five-point "+
			"finding still costs the top band", hit.Band, bandB)
	}
	if len(hit.Caps) != 0 {
		t.Errorf("caps = %+v, want none — the drop to B must come from R11, not from a cap",
			hit.Caps)
	}
}

// The two clean machines: the patch predates the build by months, which is the ordinary case
// for every factory ROM and for an emulator image.
func TestScoreDeclarationTimelinePatchBeforeBuildIsClean(t *testing.T) {
	cases := []struct{ name, buildTime, patch string }{
		{"mi8-factory-dd334a08", "2021-10-28T07:01:40Z", "2020-12-01"},
		{"ldplayer-6642e350", "2026-06-15T02:46:59Z", "2024-02-05"},
	}
	for _, c := range cases {
		score := timelineScore(map[string]string{
			"system.buildTime": c.buildTime,
			"system.patch":     c.patch,
		}, nil)
		if got := timelineDeductions(t, score); len(got) != 0 {
			t.Errorf("%s: a patch older than the build was priced: %+v", c.name, got)
		}
		// Clean and readable is not a gap: the check answered, so it must not appear in
		// undetermined either.
		if gaps := timelineGaps(t, score); len(gaps) != 0 {
			t.Errorf("%s: clean timeline produced gaps: %+v", c.name, gaps)
		}
	}
}

// Same day is not a contradiction. A ROM built and patched on the same date is unremarkable.
func TestScoreDeclarationTimelineSameDayIsClean(t *testing.T) {
	score := timelineScore(map[string]string{
		"system.buildTime": "2024-08-13T01:28:42Z",
		"system.patch":     "2024-08-13",
	}, nil)
	if got := timelineDeductions(t, score); len(got) != 0 {
		t.Errorf("patch == build was priced: %+v", got)
	}
	if gaps := timelineGaps(t, score); len(gaps) != 0 {
		t.Errorf("patch == build produced gaps: %+v", gaps)
	}
}

// The boundary, and the reason it sits at one day rather than zero.
//
// 2026-12-07 重写：容差从 1 天改成 90 天，本测试钉住**新窗口的两侧**，
// 并把这台原版 Pixel 6 的实测值作为回归样本写死。
//
// 原版 Pixel 6（oriole，AP2A.240905.003.F1）实测：
//
//	ro.build.date.utc               = 2024-08-15（编译时间）
//	ro.build.version.security_patch = 2024-09-05（补丁级别）
//	ro.build.id                     = AP2A.240905.003.F1  ← 240905 就是补丁日期
//
// 差 21 天。旧的一天空差把它判成「时间线矛盾」，扣 5 分、踢出 A 档——
// **这是对诚实设备的误报**，诚实基准第一次跑就抓到了。
// build id 取的是发布的补丁级别、ro.build.date 取的是编译时间，三周差是 Google 的正常节奏。
func TestScoreDeclarationTimelineWindow(t *testing.T) {
	base := "2024-08-15T20:56:17Z"
	cases := []struct {
		patch string
		want  bool
		why   string
	}{
		{"2024-08-16", false, "one day later: inside the timezone slack"},
		// 这一条是**实测样本**：原版 Pixel 6 的真实值。它必须干净。
		{"2024-09-05", false, "原版 Pixel 6 实测：补丁比编译时间晚 21 天，这是原厂正常节奏"},
		{"2024-11-13", false, "90 天：仍在窗口内（<=）"},
		{"2024-11-14", true, "91 天：超出窗口，可以要求人工确认"},
		// 这一条是**已知伪装样本**：三星形状伪装机的真实值，晚约 23 个月。必须仍然被抓到。
		{"2026-07-05", true, "伪装样本实测：晚约 23 个月，远在窗口外"},
	}
	for _, c := range cases {
		score := timelineScore(map[string]string{
			"system.buildTime": base,
			"system.patch":     c.patch,
		}, nil)
		got := len(timelineDeductions(t, score)) == 1
		if got != c.want {
			t.Errorf("patch %s: hit = %v, want %v (%s)", c.patch, got, c.want, c.why)
		}
	}
}

// The comparison must reduce `system.buildTime` in UTC, not in whatever zone the process runs
// in and not in the offset the string happens to carry.
//
// 2026-12-07：这个断言必须**跨在 90 天窗口的两侧**才有分辨力，否则它只是在测一个
// 永远不会触发的边界。用 2026-09-14 作分界：
//
//	buildTime 2026-06-15T23:00:00-05:00 = 2026-06-16T04:00:00Z
//	按 UTC 折算：09-14 − 06-16 04:00 = 89 天 20 小时  → 窗口内，不报
//	按印刷日期：09-14 − 06-15     = 91 天          → 窗口外，会报
//
// 所以「不报」这一结果只能来自 UTC 折算，用印刷日期实现的版本会在这里报出来 ——
// 这才区分了「转成 UTC」与「保留了印刷日期」，并且不依赖测试机器的时区。
func TestScoreDeclarationTimelineComparesInUTC(t *testing.T) {
	score := timelineScore(map[string]string{
		"system.buildTime": "2026-06-15T23:00:00-05:00",
		"system.patch":     "2026-09-14",
	}, nil)
	if got := timelineDeductions(t, score); len(got) != 0 {
		t.Fatalf("offset buildTime was not converted to UTC: %+v. The printed date is "+
			"2026-06-15 but the instant is 2026-06-16T04:00Z; against 2026-09-14 the UTC gap "+
			"is 89d20h (inside the 90-day window) while the printed-date gap is 91 days", got)
	}

	// The same instant, expressed in Z, must behave identically. Two spellings of one
	// instant cannot produce two verdicts.
	zulu := timelineScore(map[string]string{
		"system.buildTime": "2026-06-16T04:00:00Z",
		"system.patch":     "2026-09-14",
	}, nil)
	if got := timelineDeductions(t, zulu); len(got) != 0 {
		t.Fatalf("the same instant spelled in Z was priced: %+v", got)
	}

	// And pushing the patch one more day must fire for both spellings, so the agreement above
	// is not two implementations that are both asleep.
	for _, buildTime := range []string{"2026-06-15T23:00:00-05:00", "2026-06-16T04:00:00Z"} {
		hit := timelineScore(map[string]string{
			"system.buildTime": buildTime,
			"system.patch":     "2026-09-15",
		}, nil)
		if len(timelineDeductions(t, hit)) != 1 {
			t.Errorf("buildTime %s with patch 2026-09-15 (just past 90 days) must be priced", buildTime)
		}
	}
}

// Missing rows are a gap, never a contradiction. This is the case that matters most: a
// collector that was refused `/proc` or that ran on an old field set must not be accused of
// lying about its timeline.
func TestScoreDeclarationTimelineMissingRowsAreAGapNotAVerdict(t *testing.T) {
	cases := []struct {
		name     string
		values   map[string]string
		statuses map[string]string
		wantKeys []string
		wantWhy  string
	}{
		{
			name:     "both unavailable",
			statuses: map[string]string{"system.buildTime": "UNAVAILABLE", "system.patch": "UNAVAILABLE"},
			wantKeys: []string{"system.buildTime", "system.patch"},
			wantWhy:  "UNAVAILABLE",
		},
		{
			name:     "patch restricted",
			values:   map[string]string{"system.buildTime": "2024-08-13T01:28:42Z"},
			statuses: map[string]string{"system.patch": "RESTRICTED"},
			wantKeys: []string{"system.patch"},
			wantWhy:  "RESTRICTED",
		},
		{
			name:     "buildTime not archived at all",
			values:   map[string]string{"system.patch": "2024-08-13"},
			wantKeys: []string{"system.buildTime"},
			wantWhy:  "NOT_ARCHIVED",
		},
		{
			// A readable-but-unparsable row is its own gap: pretending it was absent would
			// hide that we looked and could not interpret what we saw.
			name:     "buildTime unparsable",
			values:   map[string]string{"system.buildTime": "13/08/2024", "system.patch": "2024-08-13"},
			wantKeys: []string{"system.buildTime"},
			wantWhy:  "UNPARSEABLE_TIMELINE",
		},
	}
	for _, c := range cases {
		score := timelineScore(c.values, c.statuses)
		if got := timelineDeductions(t, score); len(got) != 0 {
			t.Errorf("%s: missing evidence was priced as a contradiction: %+v", c.name, got)
		}
		gaps := timelineGaps(t, score)
		if len(gaps) != 1 {
			t.Fatalf("%s: gaps = %+v, want exactly one timeline gap", c.name, gaps)
		}
		gap := gaps[0]
		if gap.Reason != c.wantWhy {
			t.Errorf("%s: reason = %q, want %q", c.name, gap.Reason, c.wantWhy)
		}
		for _, key := range c.wantKeys {
			if !containsString(gap.Keys, key) {
				t.Errorf("%s: gap keys = %v, want %q named", c.name, gap.Keys, key)
			}
		}
	}
}

// Absent is not the same fact as unreadable, and the difference has to be visible on the wire.
//
// A report that carries neither row was captured before these fields existed (or is a synthetic
// fixture); there was nothing to compare, so the check is not applicable and must stay silent.
// Emitting a gap for it would put two keys into every such document and — worse — would read as
// "we looked and the device refused", which is a different and much stronger claim. The
// asymmetric case above is the opposite: one row answered, so the missing side really is a hole
// in the timeline.
func TestScoreDeclarationTimelineIsSilentWhenNeitherRowExists(t *testing.T) {
	score := timelineScore(map[string]string{
		// A device that answered everything else but carries no timeline rows at all.
		"cpu.hardware":  "qcom",
		"system.device": "corot",
	}, nil)
	if got := timelineDeductions(t, score); len(got) != 0 {
		t.Errorf("a device with no timeline rows was priced: %+v", got)
	}
	if gaps := timelineGaps(t, score); len(gaps) != 0 {
		t.Errorf("a device with no timeline rows produced a timeline gap: %+v. Nothing was "+
			"compared, so claiming an unreadable row would overstate what happened", gaps)
	}
}

// R2: one cause, one deduction. The timeline rows are not part of any label, so this finding
// cannot be the same root cause as a hardware conflict or an overlay mismatch — but it also
// must not *become* one by accident, e.g. by reusing their codes. This pins the independence
// in the direction that matters: a device can carry all three findings at once and each is
// charged once.
func TestScoreDeclarationTimelineIsNotDoubleCountedWithOtherDeclarationBranches(t *testing.T) {
	score := timelineScore(map[string]string{
		// The Pixel 6 test unit, which carries a hardware conflict and a timeline
		// inversion at the same time.
		"system.buildTime":                  "2024-08-09T12:44:12Z",
		"system.patch":                      "2026-07-05",
		"system.device":                     "corot",
		"environment.overlayDeviceCodename": "oriole",
		"cpu.hardware":                      "mtk",
		"system.socModel":                   "Dimensity 9200+",
		"cpu.cpuCapacity":                   "160/498/1024",
		"memory.cmaTotal":                   "652 MiB",
	}, nil)
	declaration := scoreAxisByCode(t, score, axisDeclaration)
	count := map[string]int{}
	for _, deduction := range declaration.Deductions {
		count[deduction.Code]++
	}
	for _, code := range []string{"DECLARATION_TIMELINE_INVERSION", "FOREIGN_PROFILE",
		"OVERLAY_CODENAME_MISMATCH"} {
		if count[code] != 1 {
			t.Errorf("%s appears %d times, want exactly once: %+v", code, count[code],
				declaration.Deductions)
		}
	}
	// Three distinct root causes, three distinct key sets: none may cite another's rows.
	for _, deduction := range declaration.Deductions {
		switch deduction.Code {
		case "DECLARATION_TIMELINE_INVERSION":
			if !containsString(deduction.Keys, "system.patch") ||
				containsString(deduction.Keys, "cpu.cpuCapacity") {
				t.Errorf("timeline deduction cites the wrong rows: %v", deduction.Keys)
			}
		case "FOREIGN_PROFILE":
			if containsString(deduction.Keys, "system.patch") {
				t.Errorf("the hardware branch absorbed the timeline rows: %v", deduction.Keys)
			}
		}
	}
}

// The timeline is a cross-check, not a fourth declaration unit, so it must not move the
// coverage denominator. If it did, every device's coverage would drop the moment the rule
// shipped, and the fingerprint numbers in docs/SECURITY-SCORE.md §9.1.1 would silently change
// meaning. Both the hit and the gap case are checked, because a unit could sneak in through
// either.
func TestScoreDeclarationTimelineDoesNotChangeAxisCoverage(t *testing.T) {
	// Two units decidable (hardware not_observed, identity not_observed), overlay blind.
	baseline := timelineScore(map[string]string{
		"cpu.hardware":  "qcom",
		"system.device": "corot",
	}, nil)
	wantCoverage := scoreAxisByCode(t, baseline, axisDeclaration).Coverage

	for _, c := range []struct {
		name     string
		values   map[string]string
		statuses map[string]string
	}{
		{"hit", map[string]string{
			"cpu.hardware": "qcom", "system.device": "corot",
			"system.buildTime": "2024-08-13T01:28:42Z", "system.patch": "2026-07-05",
		}, nil},
		{"gap", map[string]string{"cpu.hardware": "qcom", "system.device": "corot"},
			map[string]string{"system.buildTime": "UNAVAILABLE", "system.patch": "UNAVAILABLE"}},
		{"clean", map[string]string{
			"cpu.hardware": "qcom", "system.device": "corot",
			"system.buildTime": "2021-10-28T07:01:40Z", "system.patch": "2020-12-01",
		}, nil},
	} {
		got := scoreAxisByCode(t, timelineScore(c.values, c.statuses), axisDeclaration).Coverage
		if got != wantCoverage {
			t.Errorf("%s: declaration coverage = %v, want %v — the timeline is a cross-check, "+
				"not a unit in the denominator", c.name, got, wantCoverage)
		}
	}
}
