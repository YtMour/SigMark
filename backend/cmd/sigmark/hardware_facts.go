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
	// Snapdragon 8 Gen 2.
	"sm8550": {"Snapdragon 8 Gen 2", set("0xd4e", "0xd4d", "0xd46"), []string{"adreno"}, "", 0},
	// Snapdragon 8 Gen 1.
	"sm8450": {"Snapdragon 8 Gen 1", set("0xd48", "0xd47", "0xd46"), []string{"adreno"}, "", 0},
	// Snapdragon 865.
	"sm8250": {"Snapdragon 865", set("0xd0d", "0xd05"), []string{"adreno"}, "", 0},
	// Snapdragon 845: Cortex-A75 + A55, Adreno 630. Measured on a Mi 8 running the
	// stock kernel 4.9, which exposes no cpu_capacity at all, so only the two channels
	// that device actually answers for are registered. CmaTotal is a device-tree value
	// rather than a SoC constant, so it is left unset instead of guessed.
	"sdm845": {"Snapdragon 845", set("0x802", "0x803"), []string{"adreno"}, "", 0},
}

var socAliases = map[string]string{
	"tensor": "gs101", "tensor g1": "gs101", "google tensor": "gs101",
	"dimensity 9200+": "mt6985", "dimensity 9200": "mt6985",
	"snapdragon 8 gen 2": "sm8550", "snapdragon 8 gen 1": "sm8450", "snapdragon 865": "sm8250",
	"snapdragon 845": "sdm845",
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
	// peakKhz is the highest frequency anywhere in the table. Measured for gs101 only: the
	// Mi 8 capture was truncated before the top of its ladder, and a guessed peak would be a
	// fabricated constant in a comparison table, which is worse than no entry.
	peakKhz int
}

var socFreqTables = map[string]socFreqTable{
	// Pixel 6, measured 2026-11-26:
	//   cpu0 300000 574000 738000 930000 … 1803000
	//   cpu4 400000 553000 696000 799000 … 2253000
	"gs101": {prefix: "300/574/738/930;400/553/696/799", peakKhz: 2253000},
	// Mi 8, measured the same day, truncated at the eleventh and thirteenth entry:
	//   cpu0 300000 403200 480000 576000 … 1420800 …
	//   cpu4 825600 902400 979200 1056000 … 1843200 …
	// The prefixes are complete; the peaks are not, so peakKhz stays 0.
	"sdm845": {prefix: "300/403/480/576;825/902/979/1056"},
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
	if !ok || (registered.prefix == "" && registered.peakKhz == 0) {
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
	if registered.prefix != "" && expected != "" && expected != prefix {
		return true, false, fmt.Sprintf("声明的 SoC 是 %s，但内核频率表低端为 %s MHz，而该 SoC 登记为 %s MHz",
			socID, prefix, expected)
	}
	if registered.peakKhz > 0 {
		if peak := cpuFreqPeak(value); peak > 0 && peak != registered.peakKhz {
			return true, false, fmt.Sprintf("声明的 SoC 是 %s，但内核频率表上限为 %d kHz，而该 SoC 登记为 %d kHz",
				socID, peak, registered.peakKhz)
		}
	}
	return true, true, ""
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

	var ram []float64
	for _, key := range []string{"memory.totalRam", "memory.physicalRam", "memory.kernelMemTotal"} {
		if value, ok := gibValue(read(key)); ok && value > 0.5 {
			ram = append(ram, value)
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
		for _, skipped := range []string{"cpu_core_set", "gpu_family", "cpu_capacity", "cma_total"} {
			channels = append(channels, channel{unset: true, basis: "unregistered_soc:" + skipped})
		}
	}
	parts := coreParts(read("cpu.cpuParts"))
	if known && len(parts) > 0 {
		hit := false
		for part := range parts {
			if profile.cores[part] {
				hit = true
				break
			}
		}
		channels = append(channels, channel{conflict: !hit, confirmed: hit, basis: "cpu_core_set"})
	}
	// Reverse MIDR identification: the declared SoC is unknown, but the measured core parts
	// belong to some SoC we *do* have on file. Without this, an adversary could claim an
	// unregistered SoC and then forge cpuCapacity/cmaTotal to non-registry values, leaving
	// every hardware channel silent — the residual attack surface documented in
	// docs/disguise/downgrade-attack-surface.md §2.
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
	renderer := strings.ToLower(strings.TrimSpace(read("runtime.glesRenderer")))
	if known && renderer != "" {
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
	if capacity := strings.TrimSpace(read("cpu.cpuCapacity")); capacity != "" {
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
	if cma, ok := cmaValue(read("memory.cmaTotal")); ok {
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
// but do the measured core parts all belong to some SoC that is? It returns the candidate's
// registry id so the caller can name it in the deduction detail.
//
// Two guards keep this from turning into a false-positive machine, both learned the hard way:
//
//  1. **The subset must be a proper one.** Every measured part must appear in the candidate's
//     `cores` set, so a genuine newer SoC sharing some A7xx cores reports extra parts the
//     candidate lacks and stays unidentified.
//  2. **A single part is not an identification.** `0xd46` (Cortex-A510) alone appears in
//     mt6985, sm8550 and sm8450, so one shared little-core part would identify an unregistered
//     Exynos 2200 as three different Qualcomm SoCs at once. Requiring at least two distinct
//     measured parts means the *combination* has to be distinctive, which is the only thing
//     a core-set match can honestly claim.
//
// This never invents expected values. It only reuses core sets already recorded in the
// registry, which is why it is safe to run when `known == false` — unlike the capacity and
// CMA comparisons, it needs no per-SoC expectation for the *declared* device.
func foreignCores(declaredID string, parts map[string]bool) (string, bool) {
	if len(parts) < 2 {
		return "", false
	}
	for id, candidate := range socProfiles {
		if id == declaredID || len(candidate.cores) == 0 {
			continue
		}
		matches := true
		for part := range parts {
			if !candidate.cores[part] {
				matches = false
				break
			}
		}
		if matches {
			return id, true
		}
	}
	return "", false
}
