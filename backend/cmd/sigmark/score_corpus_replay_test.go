package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// This is the 61-report replay: the acceptance criterion the plan calls stronger than any
// single unit test (§8.5, §9.4). It is opt-in because the corpus is real customer data and
// must not live in the repository.
//
//	SIGMARK_CORPUS_DIR=<dir of report JSON files> go test -run TestCorpusReplay ./cmd/sigmark
//
// Each file is one `GET /api/admin/reports/{id}` body. The test scores it in-process through
// the same `buildDeviceScore` the server uses, so it exercises the real collection path rather
// than a fixture that was shaped to suit the rule under test — the mistake that let eleven
// green tests hide a wrong premise in an earlier round.
//
// ## What defect ② is expected to do to real data
//
// Nothing. All 61 active reports carry memory values in the documented format (`7.44 GiB`,
// `652 MiB`), measured field-set by field-set in §9.2. So the patch should add zero gaps and
// move zero numbers. This test therefore asserts two things at once, and both matter:
//
//  1. No report gains an UNPARSEABLE_RAM gap. If one does, the parser has been loosened or the
//     AVAILABLE guard has been broken, and the golden files are about to move for a reason
//     nobody intended.
//  2. Every report's (value, band, coverage, evidenceTier) is recorded, so a future patch can
//     diff against the numbers this run prints instead of re-deriving them.
//
// It also counts the per-field-set population so a reviewer can see the corpus actually had
// the shape the plan claims: fs<=20 reports that never carried physicalRam, fs>=25 reports
// whose cmaTotal is UNAVAILABLE. A corpus that silently changed shape would make the "0/61"
// result meaningless, and this is where that shows up.
func TestCorpusReplay(t *testing.T) {
	dir := strings.TrimSpace(os.Getenv("SIGMARK_CORPUS_DIR"))
	if dir == "" {
		t.Skip("set SIGMARK_CORPUS_DIR to a directory of report JSON bodies to run the 61-report replay")
	}
	files, err := filepath.Glob(filepath.Join(dir, "*.json"))
	if err != nil {
		t.Fatalf("glob: %v", err)
	}
	if len(files) == 0 {
		t.Fatalf("no report JSON files under %s", dir)
	}

	type row struct {
		id          string
		fieldSet    int
		device      string
		value       *int
		band        string
		coverage    float64
		tier        string
		gaps        int
		unparseable []string
		bootGaps    []string
		memStatus   map[string]string
	}
	rows := make([]row, 0, len(files))
	fieldSetSizes := map[int]int{}
	memoryPresence := map[string]map[string]int{}
	for _, key := range []string{"memory.totalRam", "memory.physicalRam",
		"memory.kernelMemTotal", "memory.cmaTotal"} {
		memoryPresence[key] = map[string]int{}
	}

	for _, file := range files {
		body, err := os.ReadFile(file)
		if err != nil {
			t.Fatalf("%s: %v", file, err)
		}
		var envelope struct {
			ID     string `json:"id"`
			Report struct {
				FieldSet   int         `json:"fieldSetVersion"`
				Parameters []Parameter `json:"parameters"`
			} `json:"report"`
		}
		if err := json.Unmarshal(body, &envelope); err != nil {
			t.Fatalf("%s: %v", file, err)
		}
		parameters := envelope.Report.Parameters
		score := buildDeviceScore(parameters, profileSignals(parameters), 0)
		device := ""
		for _, p := range parameters {
			if p.Group+"."+p.Key == "system.device" && p.Value != nil {
				device = *p.Value
				break
			}
		}

		r := row{
			id:        envelope.ID,
			fieldSet:  envelope.Report.FieldSet,
			device:    device,
			value:     score.Value,
			band:      score.Band,
			coverage:  score.Coverage,
			tier:      score.EvidenceTier,
			gaps:      len(score.Undetermined),
			memStatus: map[string]string{},
		}
		for _, gap := range score.Undetermined {
			if gap.Reason == scoreReasonUnparseable {
				r.unparseable = append(r.unparseable, gap.Keys...)
			}
			if gap.Reason == scoreReasonBootFlagZero || gap.Reason == scoreReasonUnrecognisedBootFlag {
				r.bootGaps = append(r.bootGaps, gap.Reason)
			}
		}
		fieldSetSizes[r.fieldSet]++
		for _, key := range []string{"memory.totalRam", "memory.physicalRam",
			"memory.kernelMemTotal", "memory.cmaTotal"} {
			status := "absent"
			for _, p := range parameters {
				if p.Group+"."+p.Key == key {
					status = p.Status
					break
				}
			}
			r.memStatus[key] = status
			memoryPresence[key][status]++
		}
		rows = append(rows, r)
	}

	// ---- 1. the defect must be invisible on real data ----
	totalGaps := 0
	for _, r := range rows {
		if len(r.unparseable) > 0 {
			totalGaps++
			t.Errorf("%s (fs=%d): a real report sprouted an UNPARSEABLE_RAM gap: %v",
				r.id, r.fieldSet, r.unparseable)
		}
	}

	// ---- 2. print the per-report table so a future run can be diffed ----
	t.Logf("=== %d reports replayed ===", len(rows))
	t.Logf("%-38s %3s %5s %2s %6s %-16s %4s %-10s %s", "id", "fs", "value", "b", "cov", "tier", "gaps", "device", "bootGap")
	for _, r := range rows {
		value := "?"
		if r.value != nil {
			value = strconv.Itoa(*r.value)
		}
		boot := "-"
		if len(r.bootGaps) > 0 {
			boot = strings.Join(r.bootGaps, ",")
		}
		t.Logf("%-38s %3d %5s %2s %6.2f %-16s %4d %-10s %s",
			r.id, r.fieldSet, value, r.band, r.coverage, r.tier, r.gaps, r.device, boot)
	}

	// ---- 2b. a boot flag gap must only ever land on an emulator session ----
	//
	// Measured 2026-11-27: every report carrying ro.boot.qemu at all is a `unicorn` device
	// (the LDPlayer profile), 15 with "1" and 6 with "0". All 14 real handset reports read
	// UNAVAILABLE. So a QEMU_FLAG_ZERO / UNRECOGNISED_BOOT_FLAG gap on a device other than
	// unicorn would mean either the collector changed or the rule is misreading real data,
	// and neither should slip through as a silent gap.
	//
	// The band is deliberately NOT asserted here. Two of the six "0" reports (32632a5c,
	// 77ac0fc8) score B/76-80 — they are the RMX5010 arms running a device-spoofing toolkit,
	// and they sit above D precisely because the decisive rule only accepts positive
	// identification. That is the A′ gap in docs/score/conflict-decisive-design.md, not a
	// defect of this channel; asserting D here would fail for the wrong reason and tempt
	// somebody to loosen the rule until it passed.
	for _, r := range rows {
		if len(r.bootGaps) == 0 {
			continue
		}
		if r.device != "unicorn" {
			t.Errorf("%s: boot flag gap %v on device %q, which is not the emulator profile — "+
				"a real handset must read UNAVAILABLE for ro.boot.qemu",
				r.id, r.bootGaps, r.device)
		}
	}

	// ---- 3. the corpus shape must match the census, or the 0/61 means nothing ----
	t.Logf("=== field-set population ===")
	for fs := 0; fs <= 30; fs++ {
		if n := fieldSetSizes[fs]; n > 0 {
			t.Logf("fs=%d: %d reports", fs, n)
		}
	}
	t.Logf("=== memory row status by key ===")
	for _, key := range []string{"memory.totalRam", "memory.physicalRam",
		"memory.kernelMemTotal", "memory.cmaTotal"} {
		parts := []string{}
		for _, status := range []string{"AVAILABLE", "UNAVAILABLE", "RESTRICTED", "absent"} {
			if n := memoryPresence[key][status]; n > 0 {
				parts = append(parts, status+"="+strconv.Itoa(n))
			}
		}
		t.Logf("%-24s %s", key, strings.Join(parts, " "))
	}

	if totalGaps != 0 {
		t.Fatalf("%d/%d reports gained an unparseable gap; expected 0 — the patch is "+
			"touching real data", totalGaps, len(rows))
	}
}
