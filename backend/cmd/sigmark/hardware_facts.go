package main

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
)

// Field set 22 adds readings that do not come from the device's own declarations.
// The phone already derives a verdict; the archive recomputes it from the stored
// rows so a report cannot carry a claim its own evidence contradicts.

// Only SoCs with a written reference are listed. An unlisted chip stays
// insufficient instead of being guessed from a similar-looking string.
type socProfile struct {
	label string
	cores map[string]bool
	gpus  []string
	// capacities is the distinct cpu_capacity profile in core order; cmaMiB is the
	// contiguous pool the kernel reserved at boot. Both come from the SoC layout.
	capacities string
	cmaMiB     int
}

var socProfiles = map[string]socProfile{
	// Pixel 6 / 6 Pro: Cortex-X1 + A76 + A55, Mali-G78. Measured on a Pixel 6:
	// cpu0-3 = 160, cpu4-5 = 498, cpu6-7 = 1024; CmaTotal 667648 kB = 652 MiB.
	"gs101": {"Tensor G1", set("0xd44", "0xd0b", "0xd05"), []string{"mali-g78"}, "160/498/1024", 652},
	// Redmi K60 Ultra class: Cortex-X3 + A715 + A510, Immortalis-G715.
	"mt6985": {"Dimensity 9200+", set("0xd4e", "0xd4d", "0xd46"), []string{"mali-g715", "immortalis-g715"}, "", 0},
	// Snapdragon 8 Gen 2. Four part numbers, not three: 1×X3 + 2×A715 + 2×A710 + 3×A510.
	//
	// This entry used to carry mt6985's three-part set (X3 + A715 + A510) because the two
	// chips share those three clusters and the difference was never checked. Corrected on
	// 2026-11-28 against public specifications while cross-checking the newly registered
	// SoCs: a genuine 8 Gen 2 reports an A710 part as well, so under the three-part entry
	// that fourth part would be "a part the declared SoC does not have" — i.e. every real
	// 8 Gen 2 device would have been convicted by the exact rule this batch just tightened.
	// No sample in the corpus is a real 8 Gen 2, which is why it had never shown up.
	"sm8550": {"Snapdragon 8 Gen 2", set("0xd4e", "0xd4d", "0xd47", "0xd46"), []string{"adreno"}, "", 0},
	// Snapdragon 8 Gen 1.
	"sm8450": {"Snapdragon 8 Gen 1", set("0xd48", "0xd47", "0xd46"), []string{"adreno"}, "", 0},
	// Snapdragon 865.
	"sm8250": {"Snapdragon 865", set("0xd0d", "0xd05"), []string{"adreno"}, "", 0},
	// Snapdragon 845: Cortex-A75 + A55, Adreno 630. Measured on a Mi 8 running the
	// stock kernel 4.9, which exposes no cpu_capacity at all, so only the two channels
	// that device actually answers for are registered. CmaTotal is a device-tree value
	// rather than a SoC constant, so it is left unset instead of guessed.
	"sdm845": {"Snapdragon 845", set("0x802", "0x803"), []string{"adreno"}, "", 0},

	// The entries below were added on 2026-11-28 from second-hand devices that were
	// collected as *real* samples and then judged band D by the reverse-MIDR path,
	// because their own SoC was not on file and their core set happened to look like a
	// registered one. Registering the SoC is the honest fix: the device stops being
	// "unknown SoC that resembles X" and starts being "known SoC that matches itself".
	//
	// Only `cores` and `gpus` are filled. capacities and cmaMiB stay empty because one
	// capture per model is not enough to promote them to invariants — see
	// docs/DEVICE-LIBRARY.md §二/§三. Empty means "never measured", which the channels
	// already treat as silence rather than as a pass.
	//
	// Measured values (report id prefix → declared model), cross-checked against public
	// specifications on 2026-11-28 — the device model names come from the spec sheets, the
	// part numbers from the captures:
	//   sm8350 ← Xiaomi 11, M2011K2C: 0xd05×4 / 0xd41×3 / 0xd44×1, Adreno 660  (1×X1+3×A78+4×A55)
	//   sm8475 ← Xiaomi 12S Pro, 2206122SC: 0xd46×4 / 0xd47×3 / 0xd48×1, Adreno 730 (1×X2+3×A710+4×A510)
	//   mt6833 ← Redmi Note 13 5G, 2312DRAABC: 0xd05×6 / 0xd0b×2, Mali-G57 MC2 (2×A76+6×A55)
	//   sm4450 ← Redmi Note 12R, 23076RA4BC: 0xd05×6 / 0xd41×2, Adreno 613 (2×A78+6×A55)
	//   sdm710 ← Mi 9 SE, no SOC_MODEL on Android 10: 0x802×2 / 0x803×6, Adreno 616
	//   sdm660 ← vivo X21A: 0x800×4 / 0x801×4, Adreno 512 (4×A73+4×A53)
	//
	// Two naming traps worth keeping in the comments, because both made an earlier draft
	// wrong: the Mi 9 SE ships Snapdragon 712, which is a binned sdm710 and still reports
	// `ro.board.platform=sdm710`, so the registry key stays `sdm710`; and 2312DRAABC is a
	// Redmi Note 13 5G, whose Dimensity 6080 is an mt6833, not a Dimensity 700 handset.
	//
	// The 0x80x part numbers are Qualcomm's own Kryo identifiers, not ARM's: sdm845 and
	// sdm710 both report {0x802, 0x803} for A75 + A55, where a MediaTek or Samsung part
	// would report the ARM numbers. That is why a shared set is treated as ambiguous below
	// rather than as a positive identification.
	"sm8350": {"Snapdragon 888", set("0xd05", "0xd41", "0xd44"), []string{"adreno"}, "", 0},
	"sm8475": {"Snapdragon 8+ Gen 1", set("0xd46", "0xd47", "0xd48"), []string{"adreno"}, "", 0},
	"mt6833": {"Dimensity 6080 / 700", set("0xd05", "0xd0b"), []string{"mali-g57"}, "", 0},
	"sm4450": {"Snapdragon 4 Gen 2", set("0xd05", "0xd41"), []string{"adreno"}, "", 0},
	"sdm710": {"Snapdragon 712 / 710", set("0x802", "0x803"), []string{"adreno"}, "", 0},
	"sdm660": {"Snapdragon 660", set("0x800", "0x801"), []string{"adreno"}, "", 0},
}

var socAliases = map[string]string{
	"tensor": "gs101", "tensor g1": "gs101", "google tensor": "gs101",
	"dimensity 9200+": "mt6985", "dimensity 9200": "mt6985",
	"snapdragon 8 gen 2": "sm8550", "snapdragon 8 gen 1": "sm8450", "snapdragon 865": "sm8250",
	"snapdragon 845": "sdm845",
	// Added with the 2026-11-28 registry batch. Marketing names matter because Android 10
	// and older report no Build.SOC_MODEL at all — the Mi 9 SE only says "sdm710" through
	// ro.board.platform, and a Xiaomi 12S Pro only says "SM8475".
	"snapdragon 888": "sm8350", "snapdragon 8+ gen 1": "sm8475",
	"dimensity 700": "mt6833", "dimensity 6080": "mt6833", "snapdragon 4 gen 2": "sm4450",
	// Snapdragon 712 is a binned sdm710 (same two clusters, higher clocks) and the kernel
	// on the Mi 9 SE still reports `sdm710`, so both names have to land on the same entry —
	// otherwise a device that names the marketing part would be "unregistered" again.
	"snapdragon 710": "sdm710", "sdm712": "sdm710", "snapdragon 712": "sdm710",
	"snapdragon 660": "sdm660",
}

// socFreqTable is the measured OPP ladder of a registered SoC, used to check the one
// fingerprint a property-level disguise cannot reach.
//
// `scaling_available_frequencies` is written by the kernel from the device tree at boot and
// is world-readable on every shipping handset, so a fake `ro.board.platform` cannot move it.
// Forging it means editing the DTB or intercepting the sysfs read. That makes it a real
// cross-check on the SoC declaration rather than another property in disguise.
//
// Only values that were actually measured are listed, and the two fields are independently
// optional — the same convention socProfile already uses for capacities and cmaMiB. An empty
// prefix or a zero peak means "we never measured this SoC's ladder", and a check that has
// nothing to compare stays silent instead of guessing.
type socFreqTable struct {
	// prefix is cpu0's four lowest frequencies then cpu4's, semicolon-separated, in exactly
	// the form the collector emits. The low end of a ladder is set by the DTB's OPP nodes and
	// differs sharply between SoCs even when the peak does not.
	prefix string
	// clusterPeaks is the top of each measured cluster, in cluster order. Per-cluster rather
	// than one aggregate maximum, because an aggregate cannot be compared fairly: gs101's
	// registry entry was built from a two-cluster capture, so a real Pixel 6's third cluster
	// (2802000 kHz) looks like the device exceeding its own SoC. Measured 2026-11-27: that
	// comparison rejected the undisguised Pixel 6 report against itself.
	//
	// Nil means "we never measured this SoC's peaks", and the peak check stays silent — the
	// same convention prefix already uses. A guessed peak would be a fabricated constant in a
	// comparison table, which is worse than no entry.
	clusterPeaks []int
}

var socFreqTables = map[string]socFreqTable{
	// Pixel 6, measured 2026-11-27 from two independent reports of the same handset
	// (c2bee523 undisguised, be09b564 disguised as an SM-S911B — the ladder was byte-identical
	// in both, which is why the ladder is the channel a property disguise cannot reach):
	//   cpu0 300000 574000 738000 930000 … 1803000
	//   cpu4 400000 553000 696000 799000 … 2253000
	//   cpu7 500000 851000 984000 1106000 … 2802000
	// The earlier entry recorded only the first two clusters, which made the honest device look
	// like it exceeded its own SoC. The third cluster is not a guess: it is in the capture above.
	"gs101": {
		prefix:       "300/574/738/930;400/553/696/799;500/851/984/1106",
		clusterPeaks: []int{1803000, 2253000, 2802000},
	},
	// Mi 8, measured 2026-11-26, truncated at the eleventh and thirteenth entry:
	//   cpu0 300000 403200 480000 576000 … 1420800 …
	//   cpu4 825600 902400 979200 1056000 … 1843200 …
	// The prefixes are complete. The peaks are NOT, and clusterPeaks stays nil.
	//
	// 2026-11-27: I briefly recorded {1420800, 1843200} here, reading those as the cluster
	// maxima. A real Mi 8 capture (`748b904d`) shows cpu0 tops out at 1766400 and cpu4 at
	// 2649600 — the capture had simply been cut short after eleven and thirteen entries. The
	// guessed pair produced a SOC_FREQ_TABLE_MISMATCH of -12 on an honest device, dropping it
	// from 100/A to 92/B. This is exactly the failure the comment above warns about, and it was
	// caught by real data rather than by review.
	//
	// An unset peak means the peak check stays silent for this SoC. That is the honest state:
	// the prefix still identifies the SoC, and silence is not a pass.
	"sdm845": {
		prefix: "300/403/480/576;825/902/979/1056",
	},
}

func set(values ...string) map[string]bool {
	out := make(map[string]bool, len(values))
	for _, v := range values {
		out[v] = true
	}
	return out
}

var corePartToken = regexp.MustCompile(`0x[0-9a-f]{1,4}`)
var gibPattern = regexp.MustCompile(`^([0-9]+(?:\.[0-9]+)?) GiB$`)

// unparseableBasisPrefix names a channel whose row the archive filled but whose value this
// package could not read. It rides the `unset` arm so the label's aggregate state is not
// disturbed — an unreadable memory figure is not a conflict and not a confirmation, exactly
// like a registry entry with no expectation — and the prefix is what lets score.go tell the
// two apart: `profile_unset:` means "our registry has nothing to compare against",
// `unparseable:` means "the device answered in a unit we do not recognise". Different facts,
// different fixes, so they must not share a reason code.
const unparseableBasisPrefix = "unparseable:"

// implausibleValuePrefix 是第三种形状：**单位读懂了，但数值不可能是它声称的那个量**。
//
// 例：`memory.totalRam = 0.10 GiB`。`gibValue` 能解析它，可它不可能是 RAM 容量；
// 旧实现直接把它从离散度比较里丢掉，于是「四份内存读数全被改成 0.1」与「一切正常」
// 在报告上一模一样（无通道、无缺口、低覆盖率也没有）。
//
// 它与 unparseable 分开，因为修法不同：unparseable 要补解析器，这个要查采集端的单位。
const implausibleValuePrefix = "implausible_value:"

// cpuFreqBlockPattern is one cluster block as the collector emits it: four ascending low
// frequencies, "..", then the cluster peak. Parsed strictly — a value that does not match is
// not compared at all, because a half-understood ladder would produce a confident mismatch.
var cpuFreqBlockPattern = regexp.MustCompile(`^([0-9]{1,7})/([0-9]{1,7})/([0-9]{1,7})/([0-9]{1,7})\.\.([0-9]{1,7})$`)

// cpuFreqBlocks splits a `cpu.cpufreqTable` value into per-cluster blocks. An empty slice
// means the value is not a ladder this code understands.
func cpuFreqBlocks(value string) []string {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return nil
	}
	blocks := strings.Split(trimmed, ";")
	for _, block := range blocks {
		if !cpuFreqBlockPattern.MatchString(strings.TrimSpace(block)) {
			return nil
		}
	}
	return blocks
}

// cpuFreqNormalize rewrites a low-end fingerprint into the single form the comparison uses:
// whole MHz, truncated.
//
// Two spellings reach this function and both are legitimate. The collector emits raw kHz
// (`300000/574000/738000/930000`) because that is literally what the node contains, and
// socFreqTables records MHz (`300/574/738/930`) because that is how a person writes down a
// datasheet number. Comparing the two spellings directly would report a mismatch on every
// honest device — a 100% false-positive rate that the first version of this check had, hidden
// by fixtures that were written in the registry's spelling rather than the collector's.
//
// Normalising here rather than at one call site means the registry may be written in either
// form and the wire value may arrive in either form, so the "which spelling" question stops
// being something a future edit can get wrong.
//
// Truncation, not rounding: 403200 kHz is 403 MHz for the purpose of a low-end fingerprint, and
// rounding 403.2 up to 403 in one place and down in another is how two correct sources start
// disagreeing. The low four rungs are what identify a SoC; three digits is the resolution the
// registry was measured at, so it is the resolution the comparison runs at.
//
// The unit is decided by magnitude, and the threshold is 100000 rather than 1000 on purpose.
// Real kHz rungs are six or seven digits (300000 … 2253000) and real MHz rungs are three or four
// (300 … 1056), so anything below 100000 is already MHz. A 1000 threshold would have divided the
// 1056 MHz rung by a thousand and turned a genuine Snapdragon cluster into "1" — which is exactly
// the kind of plausible-looking wrong number this function exists to prevent.
func cpuFreqNormalize(prefix string) string {
	if prefix == "" {
		return ""
	}
	blocks := strings.Split(prefix, ";")
	out := make([]string, 0, len(blocks))
	for _, block := range blocks {
		tokens := strings.Split(strings.TrimSpace(block), "/")
		normalised := make([]string, 0, len(tokens))
		for _, token := range tokens {
			n, err := strconv.Atoi(strings.TrimSpace(token))
			switch {
			case err != nil:
				return ""
			// kHz: six or seven digits, the form the node contains.
			case n >= 100_000 && n <= 9_999_999:
				n /= 1000
			// MHz: three or four digits, the form a datasheet and the registry use.
			case n >= 100 && n <= 9_999:
				// already normalised
			default:
				// Not a frequency rung in either form. Coercing it would let a malformed value
				// compare equal to something.
				return ""
			}
			normalised = append(normalised, strconv.Itoa(n))
		}
		out = append(out, strings.Join(normalised, "/"))
	}
	return strings.Join(out, ";")
}

// cpuFreqPrefix reduces a ladder to its low-end fingerprint: the first four frequencies of
// each cluster, joined by ";", in the normalised MHz form. That is the part of the table a
// device tree author must get right, and it differs between SoCs even when the peaks are close.
func cpuFreqPrefix(value string) string {
	blocks := cpuFreqBlocks(value)
	if len(blocks) == 0 {
		return ""
	}
	out := make([]string, 0, len(blocks))
	for _, block := range blocks {
		m := cpuFreqBlockPattern.FindStringSubmatch(strings.TrimSpace(block))
		out = append(out, strings.Join(m[1:5], "/"))
	}
	return cpuFreqNormalize(strings.Join(out, ";"))
}

// cpuFreqPeak returns the highest frequency anywhere in the ladder, or 0 when the value is
// not a ladder. The peak is the weakest of the three signals (several SoCs share a round
// number) but it is the one an attacker is most likely to get wrong while forging.
func cpuFreqPeak(value string) int {
	peak := 0
	for _, block := range cpuFreqBlocks(value) {
		m := cpuFreqBlockPattern.FindStringSubmatch(strings.TrimSpace(block))
		value, err := strconv.Atoi(m[5])
		if err != nil {
			return 0
		}
		if value > peak {
			peak = value
		}
	}
	return peak
}

// socFreqComparison compares an archived ladder against the registered one.
//
// Three answers, and the distinction between the last two is the point:
//   - compared == false: nothing to compare. Either the SoC has no measured ladder, or the
//     value is not a ladder this code parses. The caller must stay silent — inventing a
//     verdict from an unmeasured registry entry is how a comparison table starts lying.
//   - compared && agree: the ladder matches the declared SoC. This is a real result and the
//     caller records it as such.
//   - compared && !agree: the declared SoC and the kernel's own OPP table disagree.
func socFreqComparison(socID, value string) (compared, agree bool, detail string) {
	registered, ok := socFreqTables[socID]
	if !ok || (registered.prefix == "" && len(registered.clusterPeaks) == 0) {
		// The declaration names an SoC this registry has never measured, so there is nothing to
		// compare against — but silence here was a hole, and a cheap one.
		//
		// Measured 2026-11-27: a Pixel 6 disguised as SM-S911B (boardPlatform=kalama/sm8550)
		// carried a `cpu.cpufreqTable` byte-identical to the same handset's undisguised capture.
		// The disguise did not defeat the comparison; it deleted it, because the comparison's
		// anchor was the declared SoC and sm8550 has no measured ladder. The report came back
		// with SOC_FREQ_UNCOMPARABLE — "could not tell", rendered as if there were nothing to
		// tell. One property write was enough to switch the channel off.
		//
		// So when the declaration has no ladder, ask the ladder itself. socFreqLadderOwner takes
		// no declaration argument at all — the disguise has nothing to reach into — and names the
		// registered SoC whose measured ladder this is. If it names a different SoC, the two
		// claims contradict each other and the contradiction is the finding.
		//
		// It stays silent when no registered SoC claims the ladder (this registry knows two
		// ladders out of the thousands of SoCs in the field) and when the attribution needs
		// clusters the measurement did not cover. Silence is not a pass; it is "no opinion".
		if owner := socFreqLadderOwner(value); owner != "" && owner != socID {
			return true, false, fmt.Sprintf("声明的 SoC 是 %s，但这份内核频率表是 %s 的实测阶梯：%s 在登记表里没有实测阶梯，所以不是「无法比较」，而是「声明的不是它」",
				socID, owner, socID)
		}
		return false, false, ""
	}
	prefix := cpuFreqPrefix(value)
	if prefix == "" {
		return false, false, ""
	}
	// The registry may be written in either spelling; normalise it through the same function so
	// the two sides are compared in one unit. Without this an honest device mismatches every
	// time, because the collector emits kHz and the table records MHz.
	expected := cpuFreqNormalize(registered.prefix)
	expectedBlocks, actualBlocks := strings.Split(expected, ";"), strings.Split(prefix, ";")
	if registered.prefix != "" && expected != "" {
		agrees, measurable := sharedLowEnd(expectedBlocks, actualBlocks)
		if measurable && !agrees {
			return true, false, fmt.Sprintf("声明的 SoC 是 %s，但内核频率表低端为 %s MHz，而该 SoC 登记为 %s MHz",
				socID, prefix, expected)
		}
	}
	// Cluster peaks, compared per cluster and in both directions.
	//
	// Each registered peak is the top of one cluster, so a device claiming the SoC must reach
	// it exactly: higher means it is not this SoC's ladder (forged or inflated), lower means the
	// kernel cannot reach a frequency its own SoC has. Comparing one aggregate maximum instead
	// would have failed open in both directions — measured 2026-11-27, the undisguised Pixel 6
	// report was rejected against its own SoC because the registry only knew two of its three
	// clusters.
	//
	// Clusters the registry never described are not compared, and the comparison runs over the
	// shared clusters rather than requiring the measurement to be at least as long: a forged
	// ladder that reports fewer clusters must not escape by being short.
	if len(registered.clusterPeaks) > 0 {
		measured := cpuFreqClusterPeaks(value)
		shared := len(registered.clusterPeaks)
		if len(measured) < shared {
			shared = len(measured)
		}
		for i := 0; i < shared; i++ {
			want := registered.clusterPeaks[i]
			if measured[i] > 0 && measured[i] != want {
				verb := "只有"
				if measured[i] > want {
					verb = "达到"
				}
				return true, false, fmt.Sprintf("声明的 SoC 是 %s，但第 %d 个簇的频率上限%s %d kHz，而该 SoC 登记为 %d kHz",
					socID, i+1, verb, measured[i], want)
			}
		}
	}
	return true, true, ""
}

// cpuFreqClusterPeaks returns each cluster's top frequency in kHz, in cluster order.
// Returns nil when the value is not a ladder this code parses — the caller must then stay
// silent rather than compare a half-understood table.
func cpuFreqClusterPeaks(value string) []int {
	blocks := cpuFreqBlocks(value)
	if len(blocks) == 0 {
		return nil
	}
	peaks := make([]int, 0, len(blocks))
	for _, block := range blocks {
		m := cpuFreqBlockPattern.FindStringSubmatch(strings.TrimSpace(block))
		if m == nil {
			return nil
		}
		v, err := strconv.Atoi(m[5])
		if err != nil {
			return nil
		}
		peaks = append(peaks, v)
	}
	return peaks
}

// sharedLowEnd compares the cluster blocks both sides know about.
//
// The registry entries were filled from captures that did not always cover every cluster:
// gs101 used to record two blocks while a real Pixel 6 emits three. Requiring full equality
// therefore rejected the honest device on every capture — measured 2026-11-27, the undisguised
// Pixel 6 report was flagged as a frequency mismatch against its own SoC.
//
// Comparing only the shared blocks is the conservative reading of a partial measurement: it
// still catches a ladder whose low end belongs to another SoC, and it cannot fire merely
// because a device answers for more clusters than the registry was told about.
//
// ok is false only when there is nothing to compare at all (either side empty). It is NOT
// false when the measurement is shorter than the registry: those shared blocks are still
// comparable, and refusing to compare them would let a forged ladder escape by reporting fewer
// clusters. An earlier version of this function returned "unmeasurable" in that case, which
// silently disarmed the whole channel — caught by four existing fixtures dropping to zero
// deductions, not by reasoning.
func sharedLowEnd(expected, actual []string) (agrees, ok bool) {
	if len(expected) == 0 || len(actual) == 0 {
		return false, false
	}
	shared := len(expected)
	if len(actual) < shared {
		shared = len(actual)
	}
	for i := 0; i < shared; i++ {
		if strings.TrimSpace(expected[i]) != strings.TrimSpace(actual[i]) {
			return false, true
		}
	}
	return true, true
}

// socFreqLadderOwner answers a different question from socFreqComparison, and the
// difference is the point.
//
// socFreqComparison asks "does the kernel's ladder agree with the SoC the device *says* it
// has". That question can be disarmed by the answer: declare a registered SoC whose ladder
// was never measured, and the comparison returns "nothing to compare" — silent. Measured on
// 2026-11-27 with the Pixel 6 disguised as an SM-S911B (`boardPlatform=kalama`, i.e. sm8550,
// which has no registered ladder): `cpu.cpufreqTable` still carried gs101's exact ladder, and
// the channel reported SOC_FREQ_UNCOMPARABLE. The disguise did not fool the check, it
// *removed* the check, and the strongest physical tell in the product went quiet by editing a
// property.
//
// This function never looks at the declaration. It asks "which registered SoC owns this
// ladder", so a disguised declaration cannot make it silent. The caller compares the two
// answers: a ladder that belongs to a *different* registered SoC than the declared one is
// evidence, whichever of the two carries the ladder.
//
// Returns "" when no registered SoC claims the value, or when the value is not a ladder this
// code parses. Both mean "no opinion", never "clean".
//
// Unlike the comparison, ownership requires the measurement to cover EVERY cluster the registry
// describes. Attribution is an accusation aimed at a specific SoC, so a two-cluster table that
// happens to start like a three-cluster one is not evidence that it *is* that SoC — it is only
// evidence that nobody can claim it. Getting this wrong would name the wrong chip.
func socFreqLadderOwner(value string) string {
	prefix := cpuFreqPrefix(value)
	if prefix == "" {
		return ""
	}
	actual := strings.Split(prefix, ";")
	for socID, registered := range socFreqTables {
		if registered.prefix == "" {
			continue
		}
		expected := cpuFreqNormalize(registered.prefix)
		if expected == "" {
			continue
		}
		blocks := strings.Split(expected, ";")
		if len(actual) < len(blocks) {
			continue
		}
		if agrees, measurable := sharedLowEnd(blocks, actual); measurable && agrees {
			return socID
		}
	}
	return ""
}

// "0x41:0xd05×4 / 0x41:0xd0b×2" -> {"0xd05", "0xd0b"}
func coreParts(signature string) map[string]bool {
	out := map[string]bool{}
	for _, chunk := range strings.Split(signature, "/") {
		chunk = strings.TrimSpace(chunk)
		if cut := strings.Index(chunk, "×"); cut >= 0 {
			chunk = chunk[:cut]
		}
		if cut := strings.LastIndex(chunk, ":"); cut >= 0 {
			chunk = chunk[cut+1:]
		}
		if corePartToken.MatchString(chunk) && corePartToken.FindString(chunk) == chunk {
			out[chunk] = true
		}
	}
	return out
}

func gibValue(raw string) (float64, bool) {
	m := gibPattern.FindStringSubmatch(strings.TrimSpace(raw))
	if m == nil {
		return 0, false
	}
	value, err := strconv.ParseFloat(m[1], 64)
	return value, err == nil
}

// declaredSoc resolves the archived declaration to a known profile. The order
// mirrors the phone so both sides pick the same claim when several disagree.
func declaredSoc(read func(string) string) (string, socProfile, bool) {
	for _, key := range []string{"system.socModel", "system.boardPlatform", "cpu.hardware", "system.board"} {
		value := strings.ToLower(strings.TrimSpace(read(key)))
		if value == "" {
			continue
		}
		if _, ok := socProfiles[value]; ok {
			return value, socProfiles[value], true
		}
		if id, ok := socAliases[value]; ok {
			return id, socProfiles[id], true
		}
	}
	return "", socProfile{}, false
}

// socDeclared reports whether the report names an SoC at all. declaredSoc returning
// `known == false` conflates two different situations — "no declaration was archived" and
// "a declaration exists but the registry has never heard of it" — and only the second is a
// gap in our coverage. This separates them without changing the resolution order.
func socDeclared(read func(string) string) bool {
	for _, key := range []string{"system.socModel", "system.boardPlatform", "cpu.hardware", "system.board"} {
		if strings.TrimSpace(read(key)) != "" {
			return true
		}
	}
	return false
}

// hardwareFactsLabel mirrors the on-device rule. Any conflict is a reason to
// re-check the test conditions; it is not a verdict about the physical device.
// hardwareKeys is the evidence list in wire order; every row is a real archived
// reading, never a placeholder, so a reviewer can trace the verdict to a field.
var hardwareKeys = []string{"memory.totalRam", "memory.physicalRam", "memory.kernelMemTotal",
	"cpu.cpuParts", "system.socModel", "runtime.glesRenderer", "system.device", "environment.overlayDeviceCodename",
	"cpu.cpuCapacity", "memory.cmaTotal"}

func hardwareFactsLabel(lookup func(string) profileEvidence) profileLabel {
	out := profileLabel{Code: "hardware_declaration_conflict", State: "insufficient", Evidence: []profileEvidence{}}
	read := func(key string) string {
		row := lookup(key)
		if row.Status != "AVAILABLE" {
			return ""
		}
		return row.Value
	}
	for _, key := range hardwareKeys {
		out.Evidence = append(out.Evidence, lookup(key))
	}
	// 文件身份这一行只在报告真的带了它的时候才进证据表。
	// 放进 hardwareKeys 会让字段集 31 及以前的报告凭空多一条 NOT_ARCHIVED 缺口——
	// 那些报告采集时这条通道还不存在，给它们记一笔「读不到」等于替历史编一次检测。
	// 带了就要露出来（哪怕 status 是 UNAVAILABLE，那正是「探针失败了」该被看见的样子）。
	if row := lookup(kernelProvenanceParameter); row.Status != "" && row.Status != "NOT_ARCHIVED" {
		out.Evidence = append(out.Evidence, row)
	}
	// 策略指纹同理。它必须进证据表，否则扣分明细里点不到这一条——
	// 一份「策略来自别的厂商」的判决却指不出是哪个字段，等于让人自己去翻参数表。
	if row := lookup(selinuxVendorParameter); row.Status != "" && row.Status != "NOT_ARCHIVED" {
		out.Evidence = append(out.Evidence, row)
	}
	// 文件长度交叉校验同理：它必须能出现在扣分明细里。
	if row := lookup(fileIntegrityParameter); row.Status != "" && row.Status != "NOT_ARCHIVED" {
		out.Evidence = append(out.Evidence, row)
	}

	type channel struct {
		conflict  bool
		confirmed bool
		// unset marks a channel the declared SoC *does* register but whose expected value
		// was left blank. It is neither a conflict nor a confirmation: there is nothing to
		// compare against. Before this existed the channel was skipped silently, which made
		// an unmeasured expectation indistinguishable from a channel that had been checked
		// and agreed — the label reported not_observed for a question nobody asked.
		unset bool
		// basis names the branch that produced this channel. It is carried all the way
		// out to the label so a consumer never has to re-derive the reason: the score
		// layer needs to tell a foreign-profile identification apart from an ordinary
		// dispersion conflict, and guessing that by re-running this function with a
		// restricted evidence view was a second, weaker implementation of the same
		// question.
		basis string
	}
	channels := make([]channel, 0, 6)

	ramKeys := []string{"memory.totalRam", "memory.physicalRam", "memory.kernelMemTotal"}
	var ram []float64
	var ramUnparseable []string
	var ramImplausible []string
	for _, key := range ramKeys {
		value, ok := gibValue(read(key))
		if ok {
			// Parsed, so the unit was understood. A figure too small to be a real RAM
			// reading is unusable for a dispersion comparison, but it is not a *parse*
			// failure, and filing it under UNPARSEABLE would be the same lie this patch
			// exists to remove — just pointed the other way.
			if value > 0.5 {
				ram = append(ram, value)
			} else {
				// 解析成功但数值不可能：不参与离散度比较，也**不许**静默。
				ramImplausible = append(ramImplausible, key)
			}
			continue
		}
		// A row that answered in a unit we cannot parse is not a row that never answered.
		// Before this arm the two were indistinguishable from here down: the value was
		// dropped, no channel was appended, and a device whose memory readings had all been
		// rewritten to junk was graded on its remaining channels alone — same value, same
		// band, same coverage and the same gap list as an untouched handset. Measured
		// 2026-11-27 on report c2bee523 (Pixel 6): all four memory values rewritten to
		// `not-a-size` moved nothing at all, because nothing was ever recorded.
		//
		// Only a row the archive actually filled is named. A report that never carried the
		// field is a different case and stays silent — the same line drawn between "no such
		// field" and "we asked and could not read the answer" that `unregistered_soc` and
		// `profile_unset` above already respect. A RESTRICTED or UNAVAILABLE row is also
		// silent here: it has a field state of its own, and the score layer already prices it.
		if row := lookup(key); row.Status == "AVAILABLE" && strings.TrimSpace(row.Value) != "" {
			ramUnparseable = append(ramUnparseable, key)
		}
	}
	if len(ram) >= 2 {
		low, high := ram[0], ram[0]
		for _, value := range ram[1:] {
			low = math.Min(low, value)
			high = math.Max(high, value)
		}
		channels = append(channels, channel{conflict: (high-low)/high > 0.08, confirmed: (high-low)/high <= 0.08,
			basis: "ram_dispersion"})
	}
	// Published through the same `channels` list the rest of this function uses, so the
	// label's basis carries the fact. It is neither a conflict nor a confirmation, so it
	// rides the `unset` arm: `unset` already means "this channel contributed no verdict",
	// and the prefix keeps it out of PROFILE_UNSET, which means something else entirely.
	for _, key := range ramUnparseable {
		channels = append(channels, channel{unset: true, basis: unparseableBasisPrefix + key})
	}
	for _, key := range ramImplausible {
		channels = append(channels, channel{unset: true, basis: implausibleValuePrefix + key})
	}

	declaredID, profile, known := declaredSoc(read)
	// Every branch below is gated on `known`. When the registry does not know the SoC those
	// branches are skipped, and before this block nothing recorded that fact: the label
	// aggregated only ram_dispersion and overlay_codename, and a device whose four SoC
	// channels were never compared came out not_observed — indistinguishable from one that
	// was compared and agreed. Same shape of error as PROFILE_UNSET above, one level up.
	//
	// The fix does not guess expected values for unknown SoCs; that would invent facts. It
	// publishes the omission so a reviewer can see which questions were never asked.
	// A declaration that names an SoC we do not know is a gap worth naming. A report that
	// names no SoC at all is a different case: there is nothing to have looked up, so
	// inventing four gap markers there would turn "this old report has no such field" into
	// "we tried and failed". Only the first case gets markers.
	if !known && socDeclared(read) {
		// 后面跟的必须是**字段名**，不是通道名。
		//
		// 这里原来写的是 `cpu_core_set` / `gpu_family` / `cpu_capacity` / `cma_total`
		// 四个通道名，而下游 `basisKeys` 是按**证据行的 Key**（`cpu.cpuParts`、
		// `runtime.glesRenderer`…）去找行的，两套名字永远对不上，于是
		// 「这颗 SoC 我们根本没有参照值」这件事在报告里一个字都不出现——
		// 缺口代码写好了，触发不了。
		//
		// 通道名与字段名不是一回事，而这个仓库里两套并存是常态，所以映射写全：
		//   cpu_core_set   → cpu.cpuParts
		//   gpu_family     → runtime.glesRenderer
		//   cpu_capacity   → cpu.cpuCapacity
		//   cma_total      → memory.cmaTotal
		for _, skipped := range []string{"cpu.cpuParts", "runtime.glesRenderer",
			"cpu.cpuCapacity", "memory.cmaTotal"} {
			channels = append(channels, channel{unset: true, basis: "unregistered_soc:" + skipped})
		}
	}
	parts := coreParts(read("cpu.cpuParts"))
	if known && len(parts) > 0 {
		// Three outcomes, not two. Only a part the declared SoC does *not* have can prove a
		// different chip, so that is the only arm allowed to conflict. A reading that is a
		// proper subset proves nothing — /proc/cpuinfo can be truncated, and the registry
		// lists distinct parts rather than core counts — so it is published as a gap. Exact
		// equality is the only confirmation.
		//
		// Measured 2026-11-28: the old "any part hits" rule would pass a Tensor-G1 device
		// declaring sm8350, because {0xd05, 0xd44} are shared between the two. That hole was
		// unreachable while gs101 was the only fully-populated entry; registering real SoCs
		// is exactly what makes overlapping core sets reachable, so the rule had to get
		// stricter in the same batch.
		extra := false
		for part := range parts {
			if !profile.cores[part] {
				extra = true
				break
			}
		}
		switch {
		case extra:
			channels = append(channels, channel{conflict: true, basis: "cpu_core_set"})
		case len(parts) == len(profile.cores):
			channels = append(channels, channel{confirmed: true, basis: "cpu_core_set"})
		default:
			channels = append(channels, channel{unset: true, basis: "profile_unset:cpu.cpuParts"})
		}
	}
	// Reverse MIDR identification: the declared SoC is unknown, but the measured core parts
	// belong to some SoC we *do* have on file. Without this, an adversary could claim an
	// unregistered SoC and then forge cpuCapacity/cmaTotal to non-registry values, leaving
	// every hardware channel silent — the residual attack surface documented in
	// 本地专题文档 downgrade-attack-surface.md（不进版本库） §2.
	//
	// This is a positive identification, so it fires the same conflict arm as a foreign
	// capacity match. It deliberately requires a *complete* subset relationship: every
	// measured part must be a part of that one candidate SoC, so a device reporting a
	// superset (a newer SoC that happens to share some cores) is not misidentified.
	if !known && len(parts) > 0 {
		if candidate, ok := foreignCores(declaredID, parts); ok {
			channels = append(channels, channel{conflict: true, basis: "foreign_profile:cpu.cpuParts"})
			_ = candidate
		}
	}
	// 占位词不是「换了一块 GPU」的证据：`unknown` 是驱动没给出字符串，不是另一片芯片。
	// 2026-12-08 审计发现的 A 类反向缺陷：任何不在登记族里的字符串都走 `conflict: true`，
	// 而 gpu_family 是身份级通道 → 直接 DECISIVE_PROFILE_UNMATCHED 压 D。
	// 语料里 18 个取值都是真渲染器串，所以至今没炸；但一条诚实设备的驱动返回 `unknown`
	// 就会被判成「换了芯片」。判据与 identity 一致：占位词归一为空 → 这条通道不参与。
	renderer := strings.ToLower(strings.TrimSpace(read("runtime.glesRenderer")))
	// 一个渲染器串里连一个 ASCII 字母都没有（纯数字、纯标点）时，它不是 GPU 名字，
	// 而是探针读到的垃圾。旧实现把它当「不在登记族里」→ 身份级冲突 → 直接压 D。
	// 认不出与「换了芯片」不是一件事：这条记为 unparseable，由缺口说出来。
	if known && usableIdentity(renderer) != "" && !hasASCIILetter(renderer) {
		channels = append(channels, channel{unset: true, basis: unparseableBasisPrefix + "runtime.glesRenderer"})
	} else if known && usableIdentity(renderer) != "" {
		hit := false
		for _, gpu := range profile.gpus {
			if strings.Contains(renderer, gpu) {
				hit = true
				break
			}
		}
		channels = append(channels, channel{conflict: !hit, confirmed: hit, basis: "gpu_family"})
	}

	// The overlay file name is a build artifact: it is written into the image, not
	// read back from a property, so a rewritten codename leaves it untouched.
	device, overlay := strings.TrimSpace(read("system.device")), strings.TrimSpace(read("environment.overlayDeviceCodename"))
	if device != "" && overlay != "" {
		same := identityComparableForm(device) == identityComparableForm(overlay)
		channels = append(channels, channel{conflict: !same, confirmed: same, basis: "overlay_codename"})
	}

	// Field set 24. The capacity profile and the reserved contiguous pool are fixed by
	// the SoC's own core and memory layout. A match against a *different* registered SoC
	// is a positive identification, so no expected value is guessed for the others.
	//
	// Order matters and is not arbitrary: confirmed → foreign → unset. Putting the unset
	// arm first silently killed every FOREIGN_PROFILE on every SoC whose registry entry
	// has no capacities/cmaMiB — which is all of them except gs101, i.e. exactly the
	// devices where foreign identification is the only thing that can fire. A positive
	// identification must always beat "we have nothing to compare against".
	//
	// The unset arm is the PROFILE_UNSET case (§13 F12): the SoC is registered, the
	// reading is present, but the registry never recorded what this SoC should measure.
	// Skipping it silently was wrong — it made "we never wrote this down" look exactly
	// like "we checked and it agreed".
	// The foreign-profile arm is deliberately NOT gated on `known`. A positive
	// identification is a comparison against the registry, and it does not need the
	// declared SoC to be in that registry to be meaningful: "the measured value matches
	// another registered SoC exactly" is just as true when the declared name is unknown.
	//
	// Gating it was a real misjudgement, not a style choice. It meant an adversary could
	// downgrade a decisive verdict by renaming the declared SoC to any string the registry
	// has never heard of: the measured channels would fall into `unregistered_soc:` gaps,
	// `nonOverlayBasis` would drop them, and only ram_dispersion plus overlay_codename
	// would remain — enough for the 30-point HARDWARE_CHANNEL_CONFLICT but never for the
	// decisive FOREIGN_PROFILE cap. Measured on 2026-11-26: the same Pixel 6 scored band D
	// while disguised as an unregistered Xiaomi, then band B after being disguised as an
	// equally unregistered Samsung, with identical measured hardware in both reports.
	// 同上：`unknown` 这类占位值不是「算力权重改过」，它只是没读到。
	if capacity := strings.TrimSpace(read("cpu.cpuCapacity")); usableIdentity(capacity) != "" {
		switch {
		case known && profile.capacities == capacity:
			channels = append(channels, channel{confirmed: true, basis: "cpu_capacity"})
		case foreignProfile(declaredID, capacity, func(p socProfile) string { return p.capacities }):
			channels = append(channels, channel{conflict: true, basis: "foreign_profile:cpu.cpuCapacity"})
		case known && profile.capacities != "":
			// The declared SoC *is* registered and we *did* write down what it should
			// measure, but the reading matches neither that expectation nor any other
			// entry. Before this arm existed the switch had no case for this and appended
			// nothing at all — so the one SoC whose registry entry is complete (gs101) was
			// also the only one that went completely silent when its readings were edited.
			// Measured 2026-11-26: an honest gs101 scored 100/A, and the same device with
			// only cpuCapacity and cmaTotal edited away from the registry values *also*
			// scored 100/A, the sole difference being two missing basis entries.
			//
			// Ordering matters and is pinned by score_profile_unset_test.go:120:
			// confirmed → foreign → mismatch → unset. Putting unset first once silently
			// killed every FOREIGN_PROFILE while all unit tests stayed green.
			channels = append(channels, channel{conflict: true, basis: "cpu_capacity_mismatch"})
		case known && profile.capacities == "":
			channels = append(channels, channel{unset: true, basis: "profile_unset:cpu.cpuCapacity"})
		}
	}
	// The `if cma, ok := ...; ok` initialiser had to be split in two: the `!ok` arm needs to
	// look at the row's status, and a switch guarded by `ok` can never see the case where the
	// row answered and we failed to read it. Same defect, same fix, as the RAM loop above —
	// and it has to be both, because they fail independently: measured 2026-11-27, breaking
	// cmaTotal alone on a foreign-SoC report silenced the foreign_profile branch just as
	// completely as breaking all three RAM fields did.
	cma, cmaOK := cmaValue(read("memory.cmaTotal"))
	if !cmaOK {
		if row := lookup("memory.cmaTotal"); row.Status == "AVAILABLE" && strings.TrimSpace(row.Value) != "" {
			channels = append(channels, channel{unset: true, basis: unparseableBasisPrefix + "memory.cmaTotal"})
		}
	}
	if cmaOK {
		switch {
		case known && profile.cmaMiB == cma:
			channels = append(channels, channel{confirmed: true, basis: "cma_total"})
		case foreignProfile(declaredID, cmaText(cma), func(p socProfile) string {
			if p.cmaMiB == 0 {
				return ""
			}
			return cmaText(p.cmaMiB)
		}):
			channels = append(channels, channel{conflict: true, basis: "foreign_profile:memory.cmaTotal"})
		case known && profile.cmaMiB != 0:
			// Same missing arm as cpuCapacity above, and the same 2026-11-26 measurement:
			// editing memory.cmaTotal alone left a registered, fully-specified SoC with an
			// empty basis array.
			channels = append(channels, channel{conflict: true, basis: "cma_total_mismatch"})
		case known && profile.cmaMiB == 0:
			channels = append(channels, channel{unset: true, basis: "profile_unset:memory.cmaTotal"})
		}
	}

	// 内核通道的「文件身份」。这条通道问的不是「值对不对」，而是
	// 「这个值到底是不是内核给的」。2026-12-03 之前这个区别不存在——那时没人能在
	// 应用进程里换掉 /proc 的内容。自定义 ROM 在 bionic open() 处按 uid 投影之后，
	// 「值对得上」不再等于「内核说了这句话」。
	//
	// 三种结果必须分开，且与其它通道的语义保持一致：
	//   - 带了且全部核对通过 → confirmed（内核确实回答了）
	//   - 带了且有任一探针不一致 → conflict，basis 写 kernel_projection
	//   - 没带（旧报告）→ 什么都不追加。没有这条通道的年代不存在这个问题，
	//     给它们补一个缺口等于替旧报告编一次检测
	//
	// 带了但解析不出来 → unset，并且理由写明 unparseable：半份身份证据不能当成通过。
	provenance := kernelProvenance{}
	provenanceRow := lookup(kernelProvenanceParameter)
	switch {
	case provenanceRow.Status == "" || provenanceRow.Status == "NOT_ARCHIVED":
		// 旧报告没有这一项，什么都不追加：给它补一个缺口等于替旧报告编一次检测。
	case provenanceRow.Status != "AVAILABLE" || strings.TrimSpace(provenanceRow.Value) == "":
		// 字段在、但没拿到：探针失败。这与「没带」是两件事，要留成缺口。
		provenance = kernelProvenance{Present: true}
	default:
		provenance = parseKernelProvenance(provenanceRow.Value)
	}
	switch {
	case !provenance.Present:
	case !provenance.Parsed:
		// 两种「没拿到结论」，修法完全不同，所以不能共用一个前缀：
		//
		//   - 值是空白（trim 后为空）：客户端连串都没拼出来，探针一个都没成功。
		//     要查权限、查路径、查 ROM 有没有删掉这些文件。**重采可能有用。**
		//   - 有内容但形状读不懂：客户端拼串的代码错了。**重采一定没用**，
		//     它会原样再错一次。
		//
		// 以前两者都是 unparseable:，运维看到同一个词、做同一件事，
		// 而其中一半情况下那件事是白做的。
		//
		// 注意不能用 `len(provenance.Probes) == 0` 判断：解析失败时
		// parseKernelProvenance 返回的是 `{Present:true}`，Probes 也是空的，
		// 于是「空串」和「garbage」会落进同一支。必须在**解析前**看原始值。
		if strings.TrimSpace(provenanceRow.Value) == "" {
			channels = append(channels, channel{unset: true,
				basis: "probe_failed:" + kernelProvenanceParameter})
			break
		}
		channels = append(channels, channel{unset: true,
			basis: unparseableBasisPrefix + kernelProvenanceParameter})
	case len(provenance.projected()) > 0:
		channels = append(channels, channel{conflict: true, basis: "kernel_projection"})
	default:
		channels = append(channels, channel{confirmed: true, basis: "kernel_projection"})
	}

	// 字段集 34：文件长度与路径一致性。
	//
	// 这条通道问的是「读到的字节是不是 stat 描述的那个对象的」。
	// 它抓一个很具体的失误：libc 换了 open() 的返回内容、忘了改 stat 的 st_size。
	//
	// 三种结果，与本文件其它通道语义一致：
	//   带了且全部一致 → confirmed
	//   带了且有任一不一致 → conflict，决定性
	//   没带（旧报告）   → 什么都不追加，不替历史编一次检测
	//   带了但解析不了   → unset + unparseable 前缀，绝不当作通过
	fi := fileIntegrityFromRow(lookup(fileIntegrityParameter))
	domain := fileIntegrityDomainFromRow(lookup(fileIntegrityParameter))
	switch {
	case !fi.Present && !domain.Present:
	case fi.Present && !fi.Parsed && !domain.Parsed:
		channels = append(channels, channel{unset: true, basis: unparseableBasisPrefix + fileIntegrityParameter})
	case len(fi.mismatches()) > 0 || (domain.Parsed && len(domain.mismatches()) > 0):
		// 两类不一致共用一个通道：它们回答同一个问题（读到的对象是不是这个路径该有的那个），
		// 分开列会让同一台机器因为同一件事扣两次分。
		channels = append(channels, channel{conflict: true, basis: "file_identity_inconsistent"})
	case (fi.Present && !fi.Parsed && domain.Parsed) || (domain.Present && !domain.Parsed && fi.Parsed):
		// 一半读懂了、另一半**带了却读不懂**：已解析的那一半确实核过（confirmed），
		// 但另一半必须单独记成 unparseable，让缺口把它点出来。
		//
		// 2026-12-08 审计：旧实现落进下面那个 `fi.Parsed || domain.Parsed` 分支，只留了一条
		// confirmed —— 半份证据被当成了整条通道「核过且一致」。
		channels = append(channels, channel{confirmed: true, basis: "file_integrity"})
		channels = append(channels, channel{unset: true, basis: unparseableBasisPrefix + fileIntegrityParameter})
	case fi.Parsed || domain.Parsed:
		channels = append(channels, channel{confirmed: true, basis: "file_integrity"})
	}

	// 字段集 33：SELinux 策略里的厂商指纹。
	//
	// 这条通道问的与前三条内核通道完全不同：那三条问「值对不对」，这条问
	// 「这个镜像属于哪个厂商」。它之所以单独一条，是因为它能答出内核通道答不出的
	// 一件事——**当内容已经被投影、值又编得完全自洽时，镜像里还有没被编的东西**。
	//
	// 四种状态（见 本地专题文档 SELinux策略采集设计建议.md（不进版本库） §5.3）：
	//   CONFIRMED      声明家族在策略里命中 → confirmed
	//   FOREIGN_POLICY 命中的是**别的**家族  → conflict，决定性
	//   AMBIGUOUS      只有歧义词（mali 之类）命中 → unset，不指认
	//   UNSET          读不到 / 解析不了        → unset，沉默绝不等于通过
	sel := selinuxVendorFromRow(lookup(selinuxVendorParameter))
	if sel.Present {
		socID, _, family := declaredSocFamily(read)
		_ = socID
		switch {
		case !sel.Parsed:
			channels = append(channels, channel{unset: true, basis: unparseableBasisPrefix + selinuxVendorParameter})
		case family == "":
			// 声明 SoC 未登记 → 没有可对的家系。但「命中了某个已登记家族」仍然是
			// 一个正面观察，所以记下来而不判冲突：我们不知道它该是哪家，只知道它像哪家。
			channels = append(channels, channel{unset: true, basis: "unregistered_soc:" + selinuxVendorParameter})
		default:
			// 先看本家族：阈值 1，它不指控任何人。
			if len(sel.confirmedFamily(family)) > 0 {
				channels = append(channels, channel{confirmed: true, basis: "selinux_vendor"})
				break
			}
			// 再看别的家族：阈值 5，它是压档依据，单个 token 的巧合不能定罪。
			foreign := sel.foreignFamilies(family)
			switch {
			case len(foreign) > 0:
				channels = append(channels, channel{conflict: true,
					basis: "foreign_policy:" + sortedFamilyNames(foreign)[0]})
			case sel.onlyAmbiguousPresent():
				// 命中的全是 mali / tensor：这两个词不属于任何一家，再读一万次
				// 也还是这个答案。与下面的「次数不够」分开报，因为修法不同——
				// 那个补采有用，这个补采没用。
				channels = append(channels, channel{unset: true, basis: "ambiguous_tokens:" + selinuxVendorParameter})
			case sel.anyTokenPresent():
				// 有可指认的厂商词出现，但既不够确认本家族、也不够指控别的家族
				// （计数都在 1–4 之间）。这是真正的「不足以判定」：不能算确认，也不能算清白。
				channels = append(channels, channel{unset: true, basis: "below_attribution_floor:" + selinuxVendorParameter})
			default:
				// 读了文件但一个厂商词都没有：也是信息缺失，不是清白。
				channels = append(channels, channel{unset: true, basis: "profile_unset:" + selinuxVendorParameter})
			}
		}
	}

	// A conflict outranks agreement: one contradictory pair is enough to review. Every
	// conflicting channel is published, not just the first, so the deduction ledger can
	// name the exact branches that disagreed instead of inferring them.
	conflicts, confirmed, unset := []string{}, []string{}, []string{}
	for _, c := range channels {
		switch {
		case c.conflict:
			conflicts = append(conflicts, c.basis)
		case c.unset:
			unset = append(unset, c.basis)
		case c.confirmed:
			confirmed = append(confirmed, c.basis)
		}
	}
	// The aggregate state and the unset channels are published together, never one instead
	// of the other. `unset` answers "was this channel compared to anything at all?", which
	// stays a real gap even when another channel already settled the state — the first
	// version returned early on the confirmed branch and the unset basis vanished, which
	// is exactly the silent-omission bug this reason code was added to fix.
	if len(conflicts) > 0 {
		out.State = "hit"
		out.Basis = append(conflicts, unset...)
		return out
	}
	if len(confirmed) > 0 {
		out.State = "not_observed"
		out.Basis = append(confirmed, unset...)
		return out
	}
	// Nothing was compared because the registry has no expected value for this SoC. The
	// state stays insufficient — that part was always right — but the *reason* is now
	// nameable instead of being an unexplained blank. The basis carries the
	// `profile_unset:` prefix so the score layer can map it to the PROFILE_UNSET reason
	// without re-deriving anything.
	out.Basis = unset
	return out
}

var cmaPattern = regexp.MustCompile(`^([0-9]+) MiB$`)

func cmaValue(raw string) (int, bool) {
	m := cmaPattern.FindStringSubmatch(strings.TrimSpace(raw))
	if m == nil {
		return 0, false
	}
	value, err := strconv.Atoi(m[1])
	return value, err == nil
}

func cmaText(mib int) string { return strconv.Itoa(mib) + " MiB" }

// foreignProfile reports whether the measured value equals a registered SoC other than
// the declared one. That is a positive identification, so nothing has to be assumed
// about what the declared SoC should measure.
func foreignProfile(declaredID, measured string, field func(socProfile) string) bool {
	if measured == "" {
		return false
	}
	for id, candidate := range socProfiles {
		if id == declaredID {
			continue
		}
		if want := field(candidate); want != "" && want == measured {
			return true
		}
	}
	return false
}

// foreignCores answers the reverse-MIDR question: the declared SoC is not in the registry,
// but do the measured core parts match exactly one SoC that is? It returns that candidate's
// registry id so the caller can name it in the deduction detail.
//
// Four guards keep this from turning into a false-positive machine, all learned the hard way:
//
//  1. **The set must be equal, not a subset.** Requiring only "every measured part appears
//     in the candidate" identified a MediaTek Dimensity 6080 (0xd05×6 / 0xd0b×2) as Google
//     Tensor, because gs101 registers {0xd44, 0xd0b, 0xd05}. Measured 2026-11-28 on a real
//     Redmi (2312DRAABC) that was charged band D by exactly that overlap. A proper subset is
//     not evidence of anything: it is what a *smaller* chip looks like next to a bigger one.
//  2. **A single part is not an identification.** `0xd46` (Cortex-A510) alone appears in
//     mt6985, sm8550 and sm8450, so one shared little-core part would identify an unregistered
//     Exynos 2200 as three different Qualcomm SoCs at once.
//  3. **The match must be unique.** Registry entries legitimately share a set — sdm845 and
//     sdm710 both report Qualcomm's {0x802, 0x803}, sm8450 and sm8475 both report
//     {0xd46, 0xd47, 0xd48} — and when two entries fit, the core set cannot say which chip
//     this is. Returning either one would be a coin flip dressed as a finding: the same
//     reading would convict a genuine Snapdragon 670 as an 845 depending on map iteration
//     order. Ambiguity is therefore reported as "no identification", which the caller turns
//     into a gap rather than a charge.
//  4. **The declared id is skipped**, like foreignProfile does, so a registered device can
//     never be identified as itself through this path.
//
// This never invents expected values. It only reuses core sets already recorded in the
// registry, which is why it is safe to run when `known == false` — unlike the capacity and
// CMA comparisons, it needs no per-SoC expectation for the *declared* device.
func foreignCores(declaredID string, parts map[string]bool) (string, bool) {
	if len(parts) < 2 {
		return "", false
	}
	found, ambiguous := "", false
	for id, candidate := range socProfiles {
		if id == declaredID || len(candidate.cores) == 0 || len(candidate.cores) != len(parts) {
			continue
		}
		matches := true
		for part := range parts {
			if !candidate.cores[part] {
				matches = false
				break
			}
		}
		if !matches {
			continue
		}
		if found != "" {
			ambiguous = true
			break
		}
		found = id
	}
	if ambiguous {
		return "", false
	}
	if found == "" {
		return "", false
	}
	return found, true
}

// hasASCIILetter 判断一个串里有没有 ASCII 字母。
//
// 用它把「渲染器串」与「探针垃圾」分开：`Mali-G78`、`Adreno (TM) 730`、`PowerVR Rogue GE8320`
// 都有字母；纯数字或纯标点的输出（`12345`、`---`）没有——那不是 GPU 名字，不该被当成
// 「换了芯片」，否则一条诚实设备的驱动返回垃圾就会判 D。
func hasASCIILetter(s string) bool {
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
			return true
		}
	}
	return false
}
