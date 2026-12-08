package main

// 频率阶梯通道（socFreqComparison / socFreqLadderOwner）。
//
// 单独一个文件，因为这条通道跟其它十一条不是一类东西：其它通道判的是「声明里写的值对不对」，
// 这条判的是「内核自己的 OPP 表属于谁」——一个属性级伪装碰不到的量。
// 它也是唯一一条会**反过来**给声明者定名的通道（socFreqLadderOwner 不看声明），
// 所以它的解析函数（cpuFreq* 系列）只服务它一个，混进 label 文件会让人以为别的通道也用它。
//
// 落在哪一层：`socFreqComparison` 由 axis_declaration.go 的判定链直接调用，不经
// hardwareFactsLabel，所以它既不是判据层（不产出 channel）、也不在编排序列里。
// 登记表里它要用的两张表在 hardware_facts_profile.go。
//
// 拆分的硬约束：函数体一行没改，只换了位置与文件头注释。顺序上
// cpuFreqBlocks → prefix/peak → comparison，与原来一致。

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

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
