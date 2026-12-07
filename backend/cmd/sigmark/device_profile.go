package main

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strconv"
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
func profileSignals(parameters []Parameter) []profileLabel {
	// 先扣除「文件不是它声称的那个」的读数，再建证据表。
	// 位置在这里而不是在每条轴里：真伪轴、硬件轴、打分轴读的是同一张表，
	// 在入口扣一次，三者才不会各自漏一处、各自说一套。
	parameters, _ = suppressProjectedKernelChannels(parameters)
	fields := map[string]profileEvidence{}
	for _, p := range parameters {
		k := p.Group + "." + p.Key
		e := profileEvidence{Key: k, Status: p.Status, Source: p.Source, Reason: p.Reason, Errno: p.Errno}
		if p.Status == "AVAILABLE" && p.Value != nil {
			e.Value = strings.TrimSpace(*p.Value)
		}
		fields[k] = e
	}
	eval := func(code string, keys []string, classify func(string) string) profileLabel {
		out := profileLabel{Code: code, State: "insufficient", Evidence: []profileEvidence{}}
		negative := 0
		for _, k := range keys {
			v, ok := fields[k]
			if !ok {
				out.Evidence = append(out.Evidence, profileEvidence{Key: k, Status: "NOT_ARCHIVED"})
				continue
			}
			out.Evidence = append(out.Evidence, v)
			if v.Status != "AVAILABLE" || v.Value == "" || strings.EqualFold(v.Value, "unknown") {
				continue
			}
			switch classify(v.Value) {
			case "hit":
				out.State = "hit"
			case "not_observed":
				negative++
			}
		}
		if out.State != "hit" && negative == len(keys) {
			out.State = "not_observed"
		}
		return out
	}
	basis, hasBasis := fields["system.selinuxEvidence"]
	selinux := eval("selinux_permissive", []string{"system.selinux"}, func(s string) string {
		if strings.Contains(s, "推断") || (basis.Status == "AVAILABLE" &&
			(basis.Value == "inferred_mac" || basis.Value == "inferred_disabled")) {
			return "insufficient"
		}
		switch {
		case strings.HasPrefix(s, "Permissive"):
			return "hit"
		case strings.HasPrefix(s, "Enforcing"):
			return "not_observed"
		default:
			return "insufficient"
		}
	})
	if hasBasis {
		selinux.Evidence = append(selinux.Evidence, basis)
	}
	// Debug.isDebuggerConnected reports 是/否; TracerPid is a bare decimal where
	// 0 means no tracer. An unparsable value is insufficient evidence, not a hit.
	attached := func(s string) string {
		switch s {
		case "是":
			return "hit"
		case "否":
			return "not_observed"
		}
		if n, err := strconv.Atoi(s); err == nil && strconv.Itoa(n) == s {
			if n == 0 {
				return "not_observed"
			}
			return "hit"
		}
		return "insufficient"
	}
	// Ordered observation codes only produce none/one-or-more codes. Any archived
	// code that is not the literal "none" is a positive clue; a missing row simply
	// does not complete the negative side of the label.
	notNone := func(s string) string {
		if s == "none" {
			return "not_observed"
		}
		return "hit"
	}
	// Only two usable reads of the same declaration can disagree. They may share
	// a backing source. Partial agreement does not complete a negative.
	value := func(k string) profileEvidence {
		if v, ok := fields[k]; ok {
			return v
		}
		return profileEvidence{Key: k, Status: "NOT_ARCHIVED"}
	}
	identity := profileLabel{Code: "identity_conflict", State: "insufficient", Evidence: []profileEvidence{}}
	readIdentity := func(key string) string { return value(key).Value }
	pairs := applicableIdentityPairs(readIdentity)
	for _, pair := range pairs {
		identity.Evidence = append(identity.Evidence, value(pair[0]), value(pair[1]))
	}
	compared, conflicts := compareAppIdentity(pairs, readIdentity)
	// A pair with one side readable and the other blank — where the field set *does* define
	// both keys — is itself a finding. Without this, deleting one property made the pair look
	// unreadable, the label fell to insufficient, and the report became indistinguishable from
	// a clean one (measured: a confirmed 90/D disguise washed back to 100/A).
	oneSided, pairsPresent := oneSidedIdentity(pairs, func(key string) (string, string) {
		evidence := value(key)
		return evidence.Value, evidence.Status
	})
	if len(oneSided) > 0 {
		identity.State = "hit"
		identity.Evidence = append(identity.Evidence, profileEvidence{
			Key:    "identity_asymmetry",
			Status: "AVAILABLE",
			Value:  fmt.Sprintf("%d 对身份读数只有一侧可读（共 %d 对在档）", len(oneSided), pairsPresent),
		})
	} else if len(conflicts) > 0 {
		identity.State = "hit"
	} else if compared == len(pairs) {
		identity.State = "not_observed"
	}
	return append([]profileLabel{
		eval("virtual_build_markers", []string{"cpu.hardware", "system.product", "system.device"}, func(s string) string {
			s = strings.ToLower(s)
			if s == "ranchu" || s == "goldfish" || s == "vbox86" || s == "emulator" || strings.HasPrefix(s, "sdk_gphone") {
				return "hit"
			}
			return "not_observed"
		}),
		selinux,
		eval("debugger_attached", []string{"app.debuggerConnected", "environment.tracerPid"}, attached),
		eval("hook_injection", []string{"environment.hookSignals", "environment.rootMountHints"}, notNone),
		eval("root_manager_visible", []string{"environment.rootManagerVisible"}, notNone),
		eval("multi_open", []string{"environment.userProfile"}, func(s string) string {
			switch s {
			case "secondary", "managed":
				return "hit"
			case "owner":
				return "not_observed"
			}
			return "insufficient"
		}),
		eval("rom_verification", []string{"environment.verityMode", "environment.buildDebuggable"}, func(s string) string {
			switch s {
			case "disabled", "logging", "开启":
				return "hit"
			case "enforcing", "关闭":
				return "not_observed"
			}
			return "insufficient"
		}),
		eval("software_drm", []string{"environment.drmSecurityLevel"}, func(s string) string {
			switch s {
			case "L3":
				return "hit"
			case "L1", "L2":
				return "not_observed"
			}
			return "insufficient"
		}),
	}, identity, hardwareFactsLabel(value))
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
