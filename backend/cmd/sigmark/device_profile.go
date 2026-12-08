package main

import (
	"context"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
)

const profileLimit = 50
const profileDays = 30

// profileVersion history — bumped whenever the same archived report would produce a
// different label set or a different label state.
//
//	/8  ten labels, identity_conflict compares two usable reads.
//	/9  identity_conflict also fires on a one-sided pair: both sides read successfully, one
//	    produced a value and the other did not. The state vocabulary is unchanged, so this is
//	    a mapping change, not a shape change — but it moves bands, so it gets a version.
//	/10 cpu_core_set became an exact-set test (an extra part conflicts, equality confirms, a
//	    proper subset is published as a gap) and the registry gained six SoCs measured on real
//	    second-hand devices. The old "any shared part" rule graded three genuine handsets band
//	    D, so this moves bands in both directions and needs its own version.
const profileVersion = "sigmark-profile/10"

type profileEvidence struct {
	Key    string `json:"key"`
	Status string `json:"status"`
	Value  string `json:"value,omitempty"`
	Source string `json:"source,omitempty"`
	Reason string `json:"reason,omitempty"`
	Errno  *int   `json:"errno,omitempty"`
}
type profileHit struct {
	ID         string `json:"id"`
	CapturedAt int64  `json:"capturedAtEpochMs"`
}
type profileLabel struct {
	Code  string `json:"code"`
	State string `json:"state"`
	// Basis lists every channel branch that produced State, in evaluation order. It is a
	// list, not one string, because a label can reach the same state through several
	// independent channels at once: the Pixel 6 disguise trips the overlay codename and
	// both foreign-profile channels together, and a consumer that only saw the first one
	// would attribute the conflict to the wrong branch. It is omitted when empty so an
	// existing shape never changes.
	Basis             []string          `json:"basis,omitempty"`
	Evidence          []profileEvidence `json:"evidence"`
	HistoryHits       int               `json:"historyHits"`
	HistoryRestricted int               `json:"historyRestricted"`
	HistoryEvaluable  int               `json:"historyEvaluable"`
	LastHit           *profileHit       `json:"lastHistoricalHit,omitempty"`
}

// profileIdentity is one distinct identity declaration seen inside the same asset
// history. It answers "did this asset ever claim a different model/board/chip?";
// it is a declaration, never a proof of the physical device.
type profileIdentity struct {
	Model          string `json:"model,omitempty"`
	Device         string `json:"device,omitempty"`
	Board          string `json:"board,omitempty"`
	BoardPlatform  string `json:"boardPlatform,omitempty"`
	BootHardware   string `json:"bootHardware,omitempty"`
	HardwareSku    string `json:"hardwareSku,omitempty"`
	Samples        int    `json:"samples"`
	LastCapturedAt int64  `json:"lastCapturedAtEpochMs"`
	LastReportID   string `json:"lastReportId"`
}

type deviceProfile struct {
	ReportID        string            `json:"reportId"`
	Version         string            `json:"ruleVersion"`
	Linked          bool              `json:"linked"`
	CapturedAt      int64             `json:"capturedAtEpochMs"`
	Days            int               `json:"historyDays"`
	Limit           int               `json:"historyLimit"`
	Samples         int               `json:"historySamples"`
	Limited         bool              `json:"historyLimited"`
	Identity        []profileIdentity `json:"identityHistory"`
	IdentityLimited bool              `json:"identityTruncated,omitempty"`
	Labels          []profileLabel    `json:"labels"`
	// Score is a projection of Labels (plus the two usage fields). It is computed
	// after the target labels so the two can never disagree.
	Score deviceScore `json:"score"`
}

const identityComboLimit = 5

// identityOf reads only available values; an absent key stays absent so two
// reports that both lack the field do not look like a change.
func identityOf(parameters []Parameter) profileIdentity {
	out := profileIdentity{}
	for _, p := range parameters {
		if p.Status != "AVAILABLE" || p.Value == nil {
			continue
		}
		value := strings.TrimSpace(*p.Value)
		if value == "" || strings.EqualFold(value, "unknown") {
			continue
		}
		switch p.Group + "." + p.Key {
		case "system.model":
			out.Model = value
		case "system.device":
			out.Device = value
		case "system.board":
			out.Board = value
		case "system.boardPlatform":
			out.BoardPlatform = value
		case "system.bootHardware":
			out.BootHardware = value
		case "system.hardwareSku":
			out.HardwareSku = value
		}
	}
	return out
}

func (p *deviceProfile) recordIdentity(id string, r Report) {
	entry := identityOf(r.Parameters)
	key := strings.ToLower(strings.Join([]string{entry.Model, entry.Device, entry.Board,
		entry.BoardPlatform, entry.BootHardware, entry.HardwareSku}, "\x00"))
	for i := range p.Identity {
		current := &p.Identity[i]
		existing := strings.ToLower(strings.Join([]string{current.Model, current.Device, current.Board,
			current.BoardPlatform, current.BootHardware, current.HardwareSku}, "\x00"))
		if existing == key {
			current.Samples++
			if r.CapturedAt >= current.LastCapturedAt {
				current.LastCapturedAt = r.CapturedAt
				current.LastReportID = id
			}
			return
		}
	}
	if len(p.Identity) >= identityComboLimit {
		p.IdentityLimited = true
		return
	}
	entry.Samples = 1
	entry.LastCapturedAt = r.CapturedAt
	entry.LastReportID = id
	p.Identity = append(p.Identity, entry)
}

// latestFirst keeps the newest declaration at the top; SQL already returns rows
// newest-first per group, and the target row is scanned first.
func (p *deviceProfile) sortIdentity() {
	sort.SliceStable(p.Identity, func(i, j int) bool {
		return p.Identity[i].LastCapturedAt > p.Identity[j].LastCapturedAt
	})
}

// A configuration declaration is an observation, not attestation. In particular,
// x86 ABI, missing sensors/SIM, developer mode and debug APKs are not emulator labels.
// A restricted read is a boundary, never a hit and never a negative: it is counted
// separately in historyRestricted instead of completing a label's missing evidence.
// The returned slice order is a wire contract: the web client maps history counters
// by position and renders metadata by code. Append labels, never reorder them.
//
// 本体只剩两件事：建一次证据表、按固定顺序问十个标签族再汇总。
// 它自己不含任何判据，所以「新判据挤进别人分支」在这里结构上不可能发生；
// 各族怎么判在 device_profile_signals.go，而**顺序只在本函数这一处**表达。
func profileSignals(parameters []Parameter) []profileLabel {
	fields := signalFieldsOf(parameters)
	// 这十行的先后就是线缆契约，逐条对应 TestDeviceProfileLabelOrderAndVersion 的 want。
	// 加标签只能加在末尾；重排会让 web 端按位置读的历史计数整体错位。
	return []profileLabel{
		signalVirtualBuildMarkers(fields),
		signalSelinuxPermissive(fields),
		signalDebuggerAttached(fields),
		signalHookInjection(fields),
		signalRootManagerVisible(fields),
		signalMultiOpen(fields),
		signalRomVerification(fields),
		signalSoftwareDRM(fields),
		signalIdentityConflict(fields),
		hardwareFactsLabel(fields.row),
	}
}

func (p *deviceProfile) addHistory(id string, r Report) {
	p.Samples++
	p.recordIdentity(id, r)
	for i, h := range profileSignals(r.Parameters) {
		v := &p.Labels[i]
		if h.State != "insufficient" {
			v.HistoryEvaluable++
		}
		if h.State == "hit" {
			v.HistoryHits++
			if v.LastHit == nil || r.CapturedAt > v.LastHit.CapturedAt {
				v.LastHit = &profileHit{id, r.CapturedAt}
			}
		}
		for _, e := range h.Evidence {
			if e.Status == "RESTRICTED" {
				v.HistoryRestricted++
				break
			}
		}
	}
}

// recordHistory keeps at most profileLimit earlier samples; the first skipped row
// only marks historyLimited. The SQL fetch already caps the query at profileLimit+1.
func (p *deviceProfile) recordHistory(id string, r Report) {
	if p.Samples >= profileLimit {
		p.Limited = true
		return
	}
	p.addHistory(id, r)
}

// One SQL snapshot; no cross-asset, trash, later-received, or later-captured rows.
// A delayed upload is compared by its phone capture time, never inferred to be a new device.
const profileSQL = `WITH anchor AS (
 SELECT id,asset_id,received_at,body,(body->>'capturedAtEpochMs')::bigint AS at_ms FROM reports WHERE id=$1 AND trashed_at IS NULL
), samples AS (
 SELECT true AS target,id,asset_id IS NOT NULL AS linked,body,at_ms FROM anchor
 UNION ALL
 SELECT false,h.id,true,h.body,h.at_ms FROM anchor a CROSS JOIN LATERAL (
   SELECT r.id,r.body,(r.body->>'capturedAtEpochMs')::bigint AS at_ms FROM reports r
   WHERE r.asset_id=a.asset_id AND r.trashed_at IS NULL AND r.id<>a.id AND r.received_at<=a.received_at
   AND (r.body->>'capturedAtEpochMs')::bigint >= a.at_ms-$2::bigint AND (r.body->>'capturedAtEpochMs')::bigint < a.at_ms
   ORDER BY at_ms DESC,r.id DESC LIMIT $3
 ) h
) SELECT target,id,linked,body FROM samples ORDER BY target DESC,at_ms DESC,id DESC`

func (s server) deviceProfile(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if !requestPattern.MatchString(id) {
		fail(w, 400, "invalid_report_id")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
	defer cancel()
	rows, err := s.db.Query(ctx, profileSQL, id, int64(profileDays)*24*60*60*1000, profileLimit+1)
	if err != nil {
		fail(w, 503, "storage_unavailable")
		return
	}
	defer rows.Close()
	out := deviceProfile{Version: profileVersion, Days: profileDays, Limit: profileLimit}
	for rows.Next() {
		var target, linked bool
		var rid string
		var doc Report
		if err := rows.Scan(&target, &rid, &linked, &doc); err != nil {
			fail(w, 503, "storage_unavailable")
			return
		}
		if target {
			out.ReportID = rid
			out.Linked = linked
			out.CapturedAt = doc.CapturedAt
			out.Labels, out.Score = deviceProfileOf(doc)
			// 判定入口必须带字段集：字段集决定这份报告有没有决定 actor 的通道
			// （<24 不出结论）以及有没有环境通道（<26 环境记 unknown）。不带字段集的
			// buildDeviceScore 只留给内部与单测，见 score.go 的 scoreGate。
			out.recordIdentity(rid, doc)
		} else {
			out.recordHistory(rid, doc)
		}
	}
	if rows.Err() != nil {
		fail(w, 503, "storage_unavailable")
		return
	}
	if out.ReportID == "" {
		fail(w, 404, "report_not_found")
		return
	}
	out.sortIdentity()
	send(w, 200, out)
}

// deviceProfileOf 是「一份归档报告 → 标签 + 判定」的唯一入口。
//
// 判定必须与快照端点同口径：两边都经过 scoreReportDocumentWithLabels，
// 任何一侧想换算法都得改这里，另一侧跟着动。2026-12-08 守卫审计指出，
// 原来的快照测试把这一行**手抄了一遍**当作对照，证明的只是「同一行跑两次相同」。
func deviceProfileOf(doc Report) ([]profileLabel, deviceScore) {
	labels := profileSignals(doc.Parameters)
	return labels, scoreReportDocumentWithLabels(doc, labels)
}
