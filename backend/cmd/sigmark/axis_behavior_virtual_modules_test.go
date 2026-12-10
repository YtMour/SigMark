package main

// H1：`system.virtualModules` 被拒时，判定文档一个字都不说。
//
// 这条通道由 firmwareVirtualDeductions 通过 availableParameter 读取，而后者只接受
// AVAILABLE。RESTRICTED / UNAVAILABLE / ERROR 全部静默跳过，于是「问了、被拒」和
// 「没这条通道」在文档上逐字节相同——正是本仓库反复在修的「沉默被读成干净」。
//
// 本文件的断言成对出现：
//   - 行存在且读不到 → 必须有**一条**命名缺口，原因码用现成的字段四态；
//   - 同时 value / band / coverage / deductions / caps 一处都不许动；
//   - 行不存在 → 必须继续沉默（不能把「没采集」读成「被拒绝」）；
//   - AVAILABLE 且值可读 → 走原来的 VIRTIO 判定，不许多一条缺口；
//   - AVAILABLE 但值是空串 → 报「读不懂」，不许当成 none 沉默。

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const virtualModulesKey = "system.virtualModules"

// gapForVirtualModules returns every gap that names this key alone. A gap that names it
// together with another key would be a different shape and should fail the count assertions.
func gapForVirtualModules(gaps []scoreUndetermined) []scoreUndetermined {
	out := []scoreUndetermined{}
	for _, gap := range gaps {
		if len(gap.Keys) == 1 && gap.Keys[0] == virtualModulesKey {
			out = append(out, gap)
		}
	}
	return out
}

// TestVirtualModulesRestrictedLeavesANamedGap is the measured corpus shape: the row exists,
// SELinux denied the listing, and before this fix the judgement document said nothing.
func TestVirtualModulesRestrictedLeavesANamedGap(t *testing.T) {
	values, statuses := mi8Evidence()
	base := scoreDevice(values, statuses)
	values, statuses = withStatusOnly(values, statuses, virtualModulesKey, "RESTRICTED")
	score := scoreDevice(values, statuses)

	gaps := gapForVirtualModules(score.Undetermined)
	if len(gaps) != 1 {
		t.Fatalf("RESTRICTED virtualModules produced %d gaps, want exactly 1: %+v\n"+
			"「问了、被拒」不留痕，运维只能读成「没这条通道」", len(gaps), score.Undetermined)
	}
	if gaps[0].Axis != axisBehavior {
		t.Errorf("gap axis = %q, want %q", gaps[0].Axis, axisBehavior)
	}
	if gaps[0].Reason != "RESTRICTED" {
		t.Errorf("gap reason = %q, want RESTRICTED (the archived status is the reason)", gaps[0].Reason)
	}
	if !oneOf(gaps[0].Reason, undeterminedReasonVocabulary()...) {
		t.Errorf("gap reason %q 不在缺口原因词表里，操作员会看到原始码", gaps[0].Reason)
	}
	if !sameNumber(score.Value, base.Value) || score.Band != base.Band ||
		score.Coverage != base.Coverage || score.Decisive != base.Decisive {
		t.Fatalf("a named gap moved the verdict: %v/%q/%.2f/%v → %v/%q/%.2f/%v",
			base.Value, base.Band, base.Coverage, base.Decisive,
			score.Value, score.Band, score.Coverage, score.Decisive)
	}
	assertNothingMovedButTheGap(t, base, score, len(base.Undetermined)+1)
}

// UNAVAILABLE and ERROR are different field states from RESTRICTED, but both are still
// "the row was there and we could not use it". Filing either under the wrong reason would
// send the operator to the wrong fix.
func TestVirtualModulesUnavailableOrErrorLeavesANamedGap(t *testing.T) {
	values, statuses := mi8Evidence()
	base := scoreDevice(values, statuses)
	for _, status := range []string{"UNAVAILABLE", "ERROR"} {
		t.Run(status, func(t *testing.T) {
			caseValues, caseStatuses := withStatusOnly(values, statuses, virtualModulesKey, status)
			score := scoreDevice(caseValues, caseStatuses)

			gaps := gapForVirtualModules(score.Undetermined)
			if len(gaps) != 1 {
				t.Fatalf("%s virtualModules produced %d gaps, want exactly 1: %+v",
					status, len(gaps), score.Undetermined)
			}
			if gaps[0].Reason != status {
				t.Errorf("gap reason = %q, want %s: 拒绝与没读到是两种修法", gaps[0].Reason, status)
			}
			assertNothingMovedButTheGap(t, base, score, len(base.Undetermined)+1)
		})
	}
}

// An AVAILABLE row with an empty value is not "none". The row exists, the device claims it
// answered, and the answer is unreadable — that is our parser's problem, and it must be
// named rather than collapsed into the handset reading.
func TestVirtualModulesAvailableEmptyIsUnparseable(t *testing.T) {
	values, statuses := mi8Evidence()
	base := scoreDevice(values, statuses)
	values[virtualModulesKey] = ""
	score := scoreDevice(values, statuses)

	gaps := gapForVirtualModules(score.Undetermined)
	if len(gaps) != 1 {
		t.Fatalf("AVAILABLE empty virtualModules produced %d gaps, want exactly 1: %+v",
			len(gaps), score.Undetermined)
	}
	if gaps[0].Reason != scoreReasonUnparseableValue {
		t.Errorf("gap reason = %q, want %q: 空串不是 none，也不是被拒绝",
			gaps[0].Reason, scoreReasonUnparseableValue)
	}
	behavior := scoreAxisByCode(t, score, axisBehavior)
	if got := scoreDeductionsByCode(behavior, "VIRTIO_DRIVER_LOADED"); len(got) != 0 {
		t.Fatalf("an empty listing was priced as loaded virtio modules: %+v", got)
	}
	assertNothingMovedButTheGap(t, base, score, len(base.Undetermined)+1)
}

// The guard against the opposite error: a report that never carried the row must stay
// silent. "This capture predates field set 27" is not "the device refused to answer".
func TestVirtualModulesAbsentStaysSilent(t *testing.T) {
	values, statuses := mi8Evidence()
	if _, exists := values[virtualModulesKey]; exists {
		t.Fatalf("fixture changed: mi8Evidence is supposed not to carry %s", virtualModulesKey)
	}
	if _, exists := statuses[virtualModulesKey]; exists {
		t.Fatalf("fixture changed: mi8Evidence is supposed not to carry %s", virtualModulesKey)
	}
	score := scoreDevice(values, statuses)
	if gaps := gapForVirtualModules(score.Undetermined); len(gaps) != 0 {
		t.Fatalf("a key the report never carried was reported as an unreadable channel: %+v\n"+
			"没采集不等于被拒绝", gaps)
	}
}

// The original judgement must be untouched when the firmware actually answers. This is the
// legacy VIRTIO branch, and it must not grow a gap for saying something readable.
func TestVirtualModulesAvailableValueKeepsTheVirtioJudgement(t *testing.T) {
	params := firmwareReport("", "virtio_blk,virtio_gpu")
	axis, caps, gaps := behaviorAxis(nil, params)

	if got := scoreDeductionsByCode(axis, "VIRTIO_DRIVER_LOADED"); len(got) != 1 {
		t.Fatalf("a readable virtio listing lost its deduction: %+v", axis.Deductions)
	} else if got[0].Points != firmwareVirtualPoints {
		t.Errorf("points = %d, want %d", got[0].Points, firmwareVirtualPoints)
	}
	if len(caps) != 1 || caps[0].Band != bandD {
		t.Errorf("caps = %+v, want one decisive D cap", caps)
	}
	if axis.Score == nil || *axis.Score != 100-firmwareVirtualPoints {
		t.Errorf("behaviour score = %v, want %d", axis.Score, 100-firmwareVirtualPoints)
	}
	for _, gap := range gaps {
		if len(gap.Keys) == 1 && gap.Keys[0] == virtualModulesKey {
			t.Fatalf("a priced, readable listing also produced a gap: %+v", gap)
		}
	}
}

// The visibility fix must not drift back into a pricing fix. `virtualModules` was removed
// from firmwareReadDeniedDeductions on 2026-12-07 because RESTRICTED is the honest reading
// on a stock Pixel 6; re-adding it here would fine every honest phone ten points.
func TestVirtualModulesGapIsNeverPriced(t *testing.T) {
	params := firmwareRow(firmwareReport("none", "none"), virtualModulesKey, "RESTRICTED")

	if got := firmwareReadDeniedDeductions(params, false); len(got) != 0 {
		t.Fatalf("virtualModules was priced as FIRMWARE_READ_DENIED again: %+v\n"+
			"这会把每台原厂机的诚实 RESTRICTED 都扣 10 分", got)
	}
	if got := firmwareVirtualDeductions(params, false); len(got) != 0 {
		t.Fatalf("a denial was priced as a confirmed emulator: %+v", got)
	}

	values, statuses := mi8Evidence()
	base := scoreDevice(values, statuses)
	values, statuses = withStatusOnly(values, statuses, virtualModulesKey, "RESTRICTED")
	score := scoreDevice(values, statuses)
	behavior := scoreAxisByCode(t, score, axisBehavior)
	if got := scoreDeductionsByCode(behavior, "FIRMWARE_READ_DENIED"); len(got) != 0 {
		t.Fatalf("the behaviour ledger gained a FIRMWARE_READ_DENIED deduction: %+v", got)
	}
	assertNothingMovedButTheGap(t, base, score, len(base.Undetermined)+1)
}

// A gap is not proof of virtualisation. If it counted as confirmation, a locked-down but
// honest handset would suppress its own FRESH_BOOT_ON_AGED_ROM charge — one wrong answer
// silently cancelling another.
func TestVirtualModulesGapIsNotVirtualEvidence(t *testing.T) {
	values, statuses := mi8Evidence()
	values, statuses = withStatusOnly(values, statuses, virtualModulesKey, "RESTRICTED")
	params := scoreFixture(values, statuses)
	if virtualEvidenceConfirmed(nil, params) {
		t.Fatalf("a RESTRICTED virtualModules confirmed virtualisation")
	}
}

// The corpus guard: every one of the 75 archived reports must obey the same contract.
//
// For a report that carries the row unreadably, removing the row must change exactly one
// thing — the gap list grows by one. value / band / coverage / deductions / caps stay
// byte-identical. For a report that never carried it, both runs must be identical and no
// gap may appear.
//
// The snapshot is external, so it is skipped when absent; when present, it must not be
// vacuous: it has to contain both shapes (row present and row absent) or this test has
// stopped proving anything.
func TestVirtualModulesGapOnTheArchivedCorpus(t *testing.T) {
	path := filepath.Join("..", "..", "var", "report-bodies.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Skipf("找不到 %s（%v）：语料守卫只在带归档快照的工作副本里生效", path, err)
	}
	var rows []replayRow
	if err := json.Unmarshal(raw, &rows); err != nil {
		t.Fatalf("解析 %s：%v", path, err)
	}
	if len(rows) == 0 {
		t.Fatal("语料是空的：空输入不能当作「零变化」")
	}

	absent, notAvailable, unparseable := 0, 0, 0
	for _, row := range rows {
		var doc Report
		if err := json.Unmarshal(row.Body, &doc); err != nil {
			t.Fatalf("%s：解析报告：%v", row.ID, err)
		}
		present := false
		status := ""
		for _, p := range doc.Parameters {
			if p.Group+"."+p.Key == virtualModulesKey {
				present = true
				status = p.Status
				break
			}
		}

		full := buildDeviceScoreForFieldSet(doc.Parameters, profileSignals(doc.Parameters),
			doc.CapturedAt, doc.FieldSetVersion)
		withoutParams := parametersWithoutKey(doc.Parameters, virtualModulesKey)
		without := buildDeviceScoreForFieldSet(withoutParams, profileSignals(withoutParams),
			doc.CapturedAt, doc.FieldSetVersion)
		gaps := gapForVirtualModules(full.Undetermined)

		if !present {
			absent++
			if len(gaps) != 0 {
				t.Fatalf("%s：行不存在却报了缺口 %+v——没采集被读成了被拒绝", row.ID, gaps)
			}
			assertNothingMovedButTheGap(t, without, full, len(without.Undetermined))
			continue
		}

		if status == "AVAILABLE" && parameterValueNotEmpty(doc.Parameters, virtualModulesKey) {
			// The readable branch is the old VIRTIO judgement: it may legitimately differ
			// from the row-less run (a real virtio listing is a deduction), and it must not
			// carry a gap. The corpus has no such report today, but the contract is stated.
			if len(gaps) != 0 {
				t.Fatalf("%s：可读的 virtualModules 也报了缺口 %+v", row.ID, gaps)
			}
			continue
		}

		wantReason := status
		if status == "AVAILABLE" {
			unparseable++
			wantReason = scoreReasonUnparseableValue
		} else {
			notAvailable++
		}
		if len(gaps) != 1 {
			t.Fatalf("%s（status=%q）：缺口 %d 条，期望 1 条：%+v",
				row.ID, status, len(gaps), full.Undetermined)
		}
		if gaps[0].Reason != wantReason {
			t.Fatalf("%s：缺口原因 = %q，期望 %q", row.ID, gaps[0].Reason, wantReason)
		}
		assertNothingMovedButTheGap(t, without, full, len(without.Undetermined)+1)
	}

	if absent == 0 || notAvailable == 0 {
		t.Fatalf("语料形状变了：absent=%d notAvailable=%d——守卫必须同时覆盖「没采集」与「被拒绝」，"+
			"缺一种就变成自说自话", absent, notAvailable)
	}
	t.Logf("语料：%d 份；virtualModules 行 absent=%d、非 AVAILABLE=%d（其中空的 AVAILABLE=%d）",
		len(rows), absent, notAvailable, unparseable)
}

// parametersWithoutKey removes every row for one key. Used to build the "the report never
// carried this row" control for the corpus guard.
func parametersWithoutKey(parameters []Parameter, key string) []Parameter {
	out := make([]Parameter, 0, len(parameters))
	for _, p := range parameters {
		if p.Group+"."+p.Key != key {
			out = append(out, p)
		}
	}
	return out
}

// parameterValueNotEmpty reports whether the archived row carries a non-blank value. An
// AVAILABLE row with a null or empty value is the unparseable shape, not the readable one.
func parameterValueNotEmpty(parameters []Parameter, key string) bool {
	for _, p := range parameters {
		if p.Group+"."+p.Key != key {
			continue
		}
		return p.Status == "AVAILABLE" && p.Value != nil &&
			strings.TrimSpace(*p.Value) != ""
	}
	return false
}
