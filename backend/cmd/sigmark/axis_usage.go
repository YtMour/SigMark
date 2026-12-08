// 使用轴：开机次数、分区构建日期、出厂 SDK 三者能不能自圆其说。
//
// 从 score.go 拆出。它只吃三个输入（bootCount / 分区年份 / initialSdk），与另外
// 两轴不共享中间状态；拆开的直接目的是让 U 系列判据的改动不再碰到声明轴的代码块。
package main

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// usageAgedRomYears is the "old ROM" window from the rule text: a partition built at
// least three years before the report was captured, on a device that has booted at most
// twice, is a contradiction. It is a window rather than a fixed year on purpose — a
// hardcoded 2021 silently stops firing as time passes and starts firing on devices that
// were merely sampled early.
const usageAgedRomYears = 3

// usageAgedRomFallbackYear is used only when the report carries no usable capture time.
// It matches the original fixture set so archived reports keep their historical verdicts
// instead of silently flipping when the window became relative.
const usageAgedRomFallbackYear = 2021

const usageFreshBootCeiling = 2

// usageSdkYears maps the API level a device *shipped* with to the year that API level
// was current. This is U2's whole input, and it is a table rather than `2017 + (sdk-26)`
// on purpose: the arithmetic form drifts one year off around every release cadence change
// and silently mislabels a whole generation.
//
// Why this signal is worth having at all, given U1 already reads partition dates:
// `partitionBuildDates` describes the *image*, and an attacker who flashes a current ROM
// makes it current. `initialSdk` describes the *device generation*: it reports the API level
// the hardware shipped with, so a 2017 phone running a 2024 image still reports sdk 27.
// U1 is spoofed by flashing; U2 requires additionally changing a property.
//
// Do not overstate this. An earlier version of this comment claimed U2 "is not spoofable
// without lying about the hardware itself, which the declaration axis already prices". That
// was wrong on both counts, and a red-team review caught it: `initialSdk` is read from
// `ro.product.first_api_level` (SecurityObservations.kt), which `resetprop` rewrites as
// easily as any other property, and `hardwareKeys` in hardware_facts.go does not include it,
// so the declaration axis never cross-checks it. U2 raises the cost of a disguise by one
// step; it does not make the disguise impossible, and nothing else in the pipeline would
// notice a lie here.
//
// The years are the calendar year each API level was released as stable. Only levels this
// field set can actually observe are listed; an unlisted level means "unknown generation",
// which is deliberately not the same as "new".
var usageSdkYears = map[int]int{
	26: 2017, 27: 2017, 28: 2018, 29: 2019, 30: 2020,
	31: 2021, 32: 2021, 33: 2022, 34: 2023, 35: 2024,
}

// usageSdkYear resolves an `system.initialSdk` reading to a release year.
func usageSdkYear(raw string) (int, bool) {
	sdk, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil {
		return 0, false
	}
	year, ok := usageSdkYears[sdk]
	return year, ok
}

// usageAxis v1 scores only what the current field set already archives: boot count
// against partition build dates and the shipping SDK level. It deliberately adds no
// collection.
//
// virtualized suppresses FRESH_BOOT_ON_AGED_ROM and nothing else. The rule asks whether a
// device with almost no cold boots is claiming a generation older than itself, and on an
// emulator that shape is guaranteed rather than suspicious: an AVD carries
// ro.product.first_api_level from the system image it was built from, so an android-14
// image on an "SDK 28" device is the normal, documented layout — and a freshly created
// instance starts at bootCount 1–2. Measured on LDPlayer 9: initialSdk 28 against an
// android-14 image, bootCount 2, so U2 charged 12 points for being an emulator.
//
// That is the same fact the behaviour axis already charges 35 points for, decisively. One
// cause, one deduction (R2) is the rule this file applies everywhere else, and an emulator
// is not made more suspicious by also looking like a fresh install — it *is* one.
//
// The suppression is deliberately one-way: it is gated on virtual evidence having been
// confirmed by an independent channel, so a real 2017 phone reset once still gets its 12
// points and no attacker can reach the suppression by claiming to be an emulator (claiming
// it costs 35 decisive points and a D).
func usageAxis(parameters []Parameter, capturedAt int64, virtualized bool) (scoreAxis, []scoreUndetermined) {
	axis := newScoreAxis(axisUsage)
	undetermined := []scoreUndetermined{}
	rows := map[string]profileEvidence{}
	for _, parameter := range parameters {
		row := profileEvidence{Key: parameter.Group + "." + parameter.Key, Status: parameter.Status,
			Reason: parameter.Reason, Errno: parameter.Errno}
		if parameter.Status == "AVAILABLE" && parameter.Value != nil {
			row.Value = strings.TrimSpace(*parameter.Value)
		}
		rows[row.Key] = row
	}
	readable := func(key string) (profileEvidence, bool) {
		row, ok := rows[key]
		if !ok {
			return profileEvidence{Key: key, Status: "NOT_ARCHIVED"}, false
		}
		if row.Status != "AVAILABLE" || row.Value == "" || strings.EqualFold(row.Value, "unknown") {
			return row, false
		}
		return row, true
	}

	// Coverage is the decidable rate of the axis's *derived* label, not of its raw
	// fields. The label is FRESH_BOOT_ON_AGED_ROM, and it is decidable only when a boot
	// count AND at least one generation signal are usable — a boot count alone answers
	// nothing, so counting it as half the axis handed an unearned 100 to the weighted
	// average. Reading one of two fields is 0.5, which is exactly R7's floor, so the
	// half-read axis used to pass the gate and lift a C to a B.
	//
	// The "generation signal" is now satisfied by *either* an aged partition date (U1) or
	// an old shipping SDK (U2). That is a widening of the decidable set, not a widening of
	// the deduction: a device with a current image but a 2017 SDK is now decidable and
	// clean, where before it was undecidable. Undecidable and clean must not be confused,
	// and this is the direction that makes fewer devices fall out of the total.
	decided, total := 0, 1
	bootRow, bootOK := readable("system.bootCount")
	if !bootOK {
		undetermined = append(undetermined, scoreUndetermined{Axis: axis.Code,
			Keys: []string{bootRow.Key}, Reason: scoreReasonOr(bootRow.Status, "UNAVAILABLE")})
	}
	dateRow, dateOK := readable("system.partitionBuildDates")
	sdkRow, sdkOK := readable("system.initialSdk")
	sdkYear, sdkYearOK := 0, false
	if sdkOK {
		sdkYear, sdkYearOK = usageSdkYear(sdkRow.Value)
	}
	// Every signal that was readable but unusable gets named. A readable-but-unmapped SDK
	// is its own gap: treating it as "not present" would hide the fact that we looked and
	// could not interpret what we saw.
	dateYear, dateYearOK := 0, false
	if dateOK {
		dateYear, dateYearOK = oldestPartitionYear(dateRow.Value)
		if !dateYearOK {
			undetermined = append(undetermined, scoreUndetermined{Axis: axis.Code,
				Keys: []string{dateRow.Key}, Reason: "UNPARSEABLE_PARTITION_DATES"})
		}
	} else {
		undetermined = append(undetermined, scoreUndetermined{Axis: axis.Code,
			Keys: []string{dateRow.Key}, Reason: scoreReasonOr(dateRow.Status, "UNAVAILABLE")})
	}
	if !sdkOK {
		undetermined = append(undetermined, scoreUndetermined{Axis: axis.Code,
			Keys: []string{sdkRow.Key}, Reason: scoreReasonOr(sdkRow.Status, "UNAVAILABLE")})
	} else if !sdkYearOK {
		undetermined = append(undetermined, scoreUndetermined{Axis: axis.Code,
			Keys: []string{sdkRow.Key}, Reason: "UNMAPPED_SDK_LEVEL"})
	}

	// U1 and U2 are independent *checks*, not alternatives. An earlier version chained them
	// with `else if`, which silently disabled U2 whenever the partition dates were readable
	// — i.e. exactly on the devices U2 exists for. The image date says nothing about the
	// device's generation, so one being present must never suppress the other.
	if bootOK && (dateYearOK || sdkYearOK) {
		decided = 1
		bootCount, err := strconv.Atoi(bootRow.Value)
		cutoff := usageAgedRomCutoff(capturedAt)
		// A virtualized capture keeps its coverage (the signal was readable and did answer)
		// but is not priced: see the function comment. `decided` is deliberately left at 1,
		// because "we could tell" and "we charged for it" are different statements and only
		// the second one is being suppressed.
		if err == nil && bootCount <= usageFreshBootCeiling && !virtualized {
			agedImage := dateYearOK && dateYear <= cutoff
			agedDevice := sdkYearOK && sdkYear <= cutoff
			switch {
			case agedImage:
				// U1: the image itself is old. Preferred explanation when both fire, because
				// a partition date is direct evidence rather than a release-year inference.
				keys := []string{"system.bootCount", "system.partitionBuildDates"}
				if sdkOK {
					keys = append(keys, sdkRow.Key)
				}
				axis.Deductions = append(axis.Deductions, scoreDeduction{
					Code: "FRESH_BOOT_ON_AGED_ROM", Label: "fresh_boot_on_aged_rom",
					Axis: axis.Code, Points: usageFreshBootPoints, Keys: keys,
					Detail: fmt.Sprintf("分区最早建于 %d 年，距采样已满 %d 年，开机次数只有 %d 次",
						dateYear, usageAgedRomYears, bootCount)})
			case agedDevice:
				// U2: the *device* is old while the image is current or unknown. This is the
				// shape a ROM-flashing attacker produces, and the one U1 cannot see.
				axis.Deductions = append(axis.Deductions, scoreDeduction{
					Code: "FRESH_BOOT_ON_AGED_ROM", Label: "fresh_boot_on_aged_rom",
					Axis: axis.Code, Points: usageFreshBootPoints,
					Keys: []string{"system.bootCount", sdkRow.Key},
					Detail: fmt.Sprintf("出厂 SDK %s 对应 %d 年，距采样已满 %d 年，开机次数只有 %d 次",
						sdkRow.Value, sdkYear, usageAgedRomYears, bootCount)})
			}
		}
	}
	finalizeScoreAxis(&axis, decided, total)
	return axis, undetermined
}

// usageAgedRomCutoff turns the "three years before capture" window into the oldest
// partition year that still counts as aged. A report with no usable capture time falls
// back to the original fixed boundary, so archived fixtures keep their verdicts instead
// of flipping the moment the window became relative.
func usageAgedRomCutoff(capturedAt int64) int {
	if capturedAt <= 0 {
		return usageAgedRomFallbackYear
	}
	return time.UnixMilli(capturedAt).UTC().Year() - usageAgedRomYears
}
