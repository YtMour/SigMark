package main

// report_compare.go answers the one question a ROM team actually asks between two
// captures of the same phone: **what changed, and does any of it move the verdict?**
//
// Why this is not "diff the JSON". Two real archived reports —
// `1283d576` (field set 29, band D, value 74) and `e81b58de` (field set 25, band D,
// value 82) — carry the same `system.buildId=UP1A.231005.007` and the same disguise
// (`oriole`, `160/498/1024`, `652 MiB`, `Adreno 740`) yet differ by 8 points. The
// difference is the field set and the install, not a ROM edit. A naive side-by-side
// table shows two numbers and lets the reader conclude "my change bought 8 points",
// which is the opposite of the truth. So the same three rules are baked in here:
//
//  1. Comparability is published **before** any difference. `comparable` plus
//     `comparabilityNotes` say whether the two documents may be read as "before" and
//     "after" at all, and every note ends with what the comparison can therefore
//     support. They are conclusions, not warnings.
//  2. `scoringRelevant` names the changed channels that the judgement actually reads.
//     Fifty changed channels with none of them judged means the verdict is unchanged,
//     and that is a normal result — not a bug to explain away. The judged set is
//     derived from the code (score.go's direct reads + device_profile.go's
//     profileSignals + hardware_facts.go's hardwareKeys), never from a hand-written
//     list of "things that feel important".
//  3. The verdict is a pure function of (comparable, judged changes). No language model
//     phrasing, no "might", no "consider". Three branches, pinned by tests.
//
// The diff itself is one set of pure functions shared by the HTTP endpoint and by the
// `romdiff` CLI (see rom_diff.go). There is no second implementation of the comparison
// logic anywhere in this repository, which is the only way the CLI and the console can
// be guaranteed to agree.

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
)

const reportCompareVersion = "sigmark-report-compare/1"

// The five and only five kinds a channel row can have. `status_changed` exists because
// "the previous capture could read it and this one is RESTRICTED" is a *bigger* finding
// than any value moving: a ROM edit that closes a channel removes evidence, and a
// reader who only sorts by value differences would miss it entirely.
const (
	compareKindSame          = "same"
	compareKindChanged       = "changed"
	compareKindOnlyA         = "only_a"
	compareKindOnlyB         = "only_b"
	compareKindStatusChanged = "status_changed"
)

// compareCaptureSpanLimit is where "two captures of one phone" stops being "before and
// after one edit". A day is the point at which a nightly ROM build, a system update or a
// rebooted phone with a different SELinux state has had a chance to move readings on its
// own, so the note fires there rather than at an arbitrary hour count.
const compareCaptureSpanLimit = 24 * time.Hour

// The verdict sentences are constants, not templates for prose. Each one is a claim the
// data supports; adding "maybe" to any of them would make the sentence unfalsifiable,
// which is exactly the failure this endpoint exists to prevent.
const (
	compareVerdictDifferentAssets = "两份来自不同安装，差异不能归因于 ROM 改动；要看改动效果，请在同一台机器上改动前/后各采一份。"
	compareVerdictNoJudgedChange  = "判定输入没有变化，分数差异只可能来自字段集、采样条件或权限，不是你的改动。"
	compareVerdictJudgedChange    = "判定输入有变化：%s；分数差异要对到这些通道上看，不能只看总分。"
)

// scoreDirectChannels are the channels score.go reads straight out of the parameter
// list, without going through a profile label. They are the half of the judged set that
// device_profile.go cannot reveal, so each one is cited where it is read:
//
//	cpu.cpuInfo / system.boardPlatform      score.go structuralVirtualRead, structuralChannelGaps
//	system.bootQemu                        score.go qemuBootFlagDeduction, qemuBootFlagGaps
//	system.dmiIdentity                     score.go firmwareVirtualDeductions, firmwareReadDeniedDeductions
//	system.virtualModules                  score.go firmwareVirtualDeductions（VIRTIO 模块列表）
//
// 2026-12-07：`virtualModules` 曾经也挂在 firmwareReadDeniedDeductions 上，那条分支已被删除
// （实测原版 Pixel 6 上 /sys/module 对 untrusted_app 就是 Permission denied，于是「拒绝读取」
// 在诚实设备上必然发生，那个扣分是 100% 误报）。它现在**只**作为「内核模块列表里出现 virtio」
// 的证据参与判定，不再参与「拒绝读取」的定价。
//	system.bootCount / system.partitionBuildDates / system.initialSdk  score.go usageAxis
//	system.buildTime / system.patch        score.go declarationTimeline
//	cpu.cpufreqTable                       score.go declarationFreqTable
//	system.api                             score.go applicableIdentityPairs (it decides whether the SKU pair is judged at all)
//	environment.attestationChain           score.go attestationEvidence (attestationChainParameter)
//	environment.keyProtection              score.go attestationEvidence (the device's own claim, matched by key name)
//	environment.verifiedBoot               score.go attestationConflict (the property side)
//	environment.overlayEvidence            score.go:2169 names it in the environment gate's undetermined keys
//	system.board                           hardware_facts.go:520/540 declaredSoc/socDeclared resolve the claim from it
//
// The other half — every key a profile label's evidence cites, identity pairs and the
// ten hardwareKeys included — is derived at call time from profileSignals(), so this
// list can only go stale by omission, and an omission fails closed (a changed channel
// is reported as "not judged" rather than silently claimed).
var scoreDirectChannels = []string{
	"cpu.cpuInfo",
	"system.boardPlatform",
	"system.bootQemu",
	"system.dmiIdentity",
	"system.virtualModules",
	"system.bootCount",
	"system.partitionBuildDates",
	"system.initialSdk",
	"system.buildTime",
	"system.patch",
	"cpu.cpufreqTable",
	"system.api",
	"system.board",
	"environment.attestationChain",
	"environment.keyProtection",
	"environment.verifiedBoot",
	"environment.overlayEvidence",
}

// ---------------------------------------------------------------------------
// Wire model
// ---------------------------------------------------------------------------

type compareChannel struct {
	// Status is the archived status, or NOT_ARCHIVED when this report never carried the
	// row. That is the same vocabulary romcheck uses, deliberately: "we asked and the OS
	// refused" and "this capture has no such field" must never look alike.
	Status string  `json:"status"`
	Value  *string `json:"value"`
}

type compareEntry struct {
	Group string         `json:"group"`
	Key   string         `json:"key"`
	A     compareChannel `json:"a"`
	B     compareChannel `json:"b"`
	Kind  string         `json:"kind"`
}

// compareGroup is one `group` segment of the diff. The groups keep the archive's own
// display order (dossierGroups) so the console and the CLI never disagree about where
// `cpu` goes.
type compareGroup struct {
	Group   string         `json:"group"`
	Entries []compareEntry `json:"entries"`
}

type compareTotals struct {
	Same          int `json:"same"`
	Changed       int `json:"changed"`
	OnlyA         int `json:"onlyA"`
	OnlyB         int `json:"onlyB"`
	StatusChanged int `json:"statusChanged"`
	Total         int `json:"total"`
}

type compareSide struct {
	ReportID        string  `json:"reportId"`
	AssetID         *string `json:"assetId"`
	FieldSetVersion int     `json:"fieldSetVersion"`
	BuildID         string  `json:"buildId,omitempty"`
	Model           string  `json:"model,omitempty"`
	CapturedAt      int64   `json:"capturedAtEpochMs,omitempty"`
	Trashed         bool    `json:"trashed,omitempty"`
	// Source and Shape are filled by `romdiff` only: a local file has no report id and no
	// asset, and the reader still has to know which file is which.
	Source string `json:"source,omitempty"`
	Shape  string `json:"shape,omitempty"`
}

type compareSides struct {
	A compareSide `json:"a"`
	B compareSide `json:"b"`
}

type compareFieldSet struct {
	A    int  `json:"a"`
	B    int  `json:"b"`
	Same bool `json:"same"`
}

type compareScore struct {
	Version          string   `json:"version"`
	Band             string   `json:"band"`
	Value            *int     `json:"value"`
	Coverage         float64  `json:"coverage"`
	UndecidedReasons []string `json:"undecidedReasons"`
}

type compareScores struct {
	A compareScore `json:"a"`
	B compareScore `json:"b"`
	// DeltaValue is B minus A, i.e. "new minus old". A positive number means the newer
	// capture scored higher, which on this scale means *better*, so the sign is stated in
	// the field name's documentation rather than left to the reader.
	DeltaValue *int `json:"deltaValue"`
	SameBand   bool `json:"sameBand"`
}

type reportCompare struct {
	Version string `json:"version"`
	// Comparable comes first on the wire because it is the first question: may these two
	// documents be read as one machine changing?
	Comparable         bool            `json:"comparable"`
	ComparabilityNotes []string        `json:"comparabilityNotes"`
	Reports            compareSides    `json:"reports"`
	FieldSet           compareFieldSet `json:"fieldSet"`
	Score              compareScores   `json:"score"`
	ChannelDiff        []compareGroup  `json:"channelDiff"`
	Totals             compareTotals   `json:"totals"`
	Verdict            string          `json:"verdict"`
	ScoringRelevant    []string        `json:"scoringRelevant"`
}

// compareInput is one side of a comparison: what the archive (or a local file) holds.
type compareInput struct {
	ID      string
	AssetID *string
	Report  Report
	Trashed bool
	Source  string
	Shape   string
}

// ---------------------------------------------------------------------------
// Pure diff
// ---------------------------------------------------------------------------

// compareParameters diffs two parameter lists keyed by `group.key`.
//
// A duplicate key inside one report keeps the last row. That matches every other reader
// in this package (parameterStatus, profileSignals, the configuration code), and a
// comparison that silently disagreed with the scorer about which row counts would be
// worse than the duplicate itself.
func compareParameters(a, b []Parameter) []compareEntry {
	index := func(parameters []Parameter) map[string]Parameter {
		out := make(map[string]Parameter, len(parameters))
		for _, parameter := range parameters {
			out[parameter.Group+"."+parameter.Key] = parameter
		}
		return out
	}
	left, right := index(a), index(b)
	keys := make([]string, 0, len(left)+len(right))
	for key := range left {
		keys = append(keys, key)
	}
	for key := range right {
		if _, exists := left[key]; !exists {
			keys = append(keys, key)
		}
	}
	entries := make([]compareEntry, 0, len(keys))
	for _, key := range keys {
		group, _, _ := strings.Cut(key, ".")
		rowA, inA := left[key]
		rowB, inB := right[key]
		entry := compareEntry{Group: group, Key: key, A: compareChannelOf(rowA, inA), B: compareChannelOf(rowB, inB)}
		entry.Kind = compareKindOf(entry.A, entry.B)
		entries = append(entries, entry)
	}
	sortCompareEntries(entries)
	return entries
}

func compareChannelOf(parameter Parameter, present bool) compareChannel {
	if !present {
		return compareChannel{Status: romStatusNotArchived}
	}
	return compareChannel{Status: parameter.Status, Value: parameter.Value}
}

// compareKindOf classifies one row. Status outranks value on purpose: a row that was
// AVAILABLE and is now RESTRICTED has also "changed value" in the loose sense, but
// reporting it as `changed` would hide that the channel was closed, which is the finding.
func compareKindOf(a, b compareChannel) string {
	switch {
	case a.Status == romStatusNotArchived && b.Status == romStatusNotArchived:
		return compareKindSame
	case a.Status == romStatusNotArchived:
		return compareKindOnlyB
	case b.Status == romStatusNotArchived:
		return compareKindOnlyA
	case a.Status != b.Status:
		return compareKindStatusChanged
	}
	if compareValuesEqual(a.Value, b.Value) {
		return compareKindSame
	}
	return compareKindChanged
}

// compareValuesEqual trims before comparing. cpu.cpuInfo and cpu.cpufreqTable are
// multi-kilobyte listings whose trailing newline is a formatting detail of the node, not
// a reading; treating that as a change would bury the real ones.
func compareValuesEqual(a, b *string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return strings.TrimSpace(*a) == strings.TrimSpace(*b)
}

// sortCompareEntries keeps groups in the archive's display order (dossierGroups), then
// sorts keys inside the group — the same rule sortROMChannels uses for romcheck, so the
// two tools never present the same archive in two different orders.
func sortCompareEntries(entries []compareEntry) {
	rank := func(group string) int {
		for i, candidate := range dossierGroups {
			if candidate == group {
				return i
			}
		}
		return len(dossierGroups)
	}
	sort.SliceStable(entries, func(i, j int) bool {
		if left, right := rank(entries[i].Group), rank(entries[j].Group); left != right {
			return left < right
		}
		if entries[i].Group != entries[j].Group {
			return entries[i].Group < entries[j].Group
		}
		return entries[i].Key < entries[j].Key
	})
}

func compareGroupedEntries(entries []compareEntry) []compareGroup {
	groups := make([]compareGroup, 0, len(dossierGroups))
	index := make(map[string]int, len(dossierGroups))
	for _, entry := range entries {
		at, seen := index[entry.Group]
		if !seen {
			at = len(groups)
			index[entry.Group] = at
			groups = append(groups, compareGroup{Group: entry.Group, Entries: []compareEntry{}})
		}
		groups[at].Entries = append(groups[at].Entries, entry)
	}
	return groups
}

func compareTotalsOf(entries []compareEntry) compareTotals {
	totals := compareTotals{Total: len(entries)}
	for _, entry := range entries {
		switch entry.Kind {
		case compareKindSame:
			totals.Same++
		case compareKindChanged:
			totals.Changed++
		case compareKindOnlyA:
			totals.OnlyA++
		case compareKindOnlyB:
			totals.OnlyB++
		case compareKindStatusChanged:
			totals.StatusChanged++
		}
	}
	return totals
}

// compareFlatEntries turns the grouped wire form back into one ordered list. Both the
// verdict and the CLI renderer need it, and both need the *same* order.
func compareFlatEntries(groups []compareGroup) []compareEntry {
	out := make([]compareEntry, 0, len(groups))
	for _, group := range groups {
		out = append(out, group.Entries...)
	}
	return out
}

// ---------------------------------------------------------------------------
// Judgement relevance
// ---------------------------------------------------------------------------

// judgmentInputKeys is what the verdict is allowed to depend on: every key a profile
// label cites as evidence (that is where score.go's declaration and behaviour axes read
// from, identity pairs and hardwareFactsLabel included) plus the channels score.go reads
// directly. Nothing else can move a band or a value, so nothing else is listed in
// scoringRelevant.
func judgmentInputKeys(parameters []Parameter) map[string]bool {
	keys := make(map[string]bool, 64)
	for _, label := range profileSignals(parameters) {
		for _, row := range label.Evidence {
			// Pseudo-evidence rows such as `identity_asymmetry` are not channel keys; a
			// channel key always carries its group prefix.
			if strings.Contains(row.Key, ".") {
				keys[row.Key] = true
			}
		}
	}
	for _, key := range scoreDirectChannels {
		keys[key] = true
	}
	return keys
}

func compareScoringRelevant(entries []compareEntry, judged map[string]bool) []string {
	out := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.Kind == compareKindSame || !judged[entry.Key] {
			continue
		}
		out = append(out, entry.Key)
	}
	return out
}

// compareVerdict is the whole verdict rule, in one place, as a pure function.
//
// Three branches, no hedging:
//
//	!comparable        → these are two different installs; nothing here is a ROM effect.
//	comparable, none   → no judged input moved; any score difference came from the field
//	                     set, the sampling conditions or a permission change.
//	comparable, some   → name the channels and the direction.
func compareVerdict(comparable bool, judgedChanges []compareEntry) string {
	if !comparable {
		return compareVerdictDifferentAssets
	}
	if len(judgedChanges) == 0 {
		return compareVerdictNoJudgedChange
	}
	return fmt.Sprintf(compareVerdictJudgedChange, compareDirectionList(judgedChanges, 4))
}

// compareDirectionList renders "key: old → new" for the judged channels that moved.
// Values are cut at the same 48 runes romcheck uses, because cpu.cpuInfo is kilobyte
// scale and one such value would push the sentence off the screen.
func compareDirectionList(entries []compareEntry, limit int) string {
	shown := entries
	suffix := ""
	if len(shown) > limit {
		suffix = fmt.Sprintf("（另有 %d 条同类变化）", len(shown)-limit)
		shown = shown[:limit]
	}
	parts := make([]string, 0, len(shown))
	for _, entry := range shown {
		parts = append(parts, fmt.Sprintf("%s: %s → %s",
			entry.Key, compareChannelText(entry.A), compareChannelText(entry.B)))
	}
	return strings.Join(parts, "；") + suffix
}

// compareChannelText is the human form of one side of a row: the reading when there is
// one, otherwise the status that explains why there is not.
func compareChannelText(channel compareChannel) string {
	if channel.Status == romStatusNotArchived {
		return "未归档"
	}
	if channel.Value != nil {
		if text := strings.TrimSpace(*channel.Value); text != "" {
			display, _ := truncateROMValue(text)
			return display
		}
	}
	return channel.Status
}

// ---------------------------------------------------------------------------
// Comparability
// ---------------------------------------------------------------------------

// compareComparability answers "may these two be read as before/after at all", and every
// note ends with the conclusion it licenses. Order matters: the asset note runs first
// because a different asset invalidates every other observation below it.
func compareComparability(a, b compareInput) (bool, []string) {
	notes := make([]string, 0, 6)
	comparable := true
	assetA, assetB := compareAssetID(a), compareAssetID(b)
	fieldSetSame := a.Report.FieldSetVersion == b.Report.FieldSetVersion
	buildA := romParamValue(a.Report.Parameters, "system.buildId")
	buildB := romParamValue(b.Report.Parameters, "system.buildId")

	switch {
	case assetA != "" && assetB != "" && assetA != assetB:
		comparable = false
		notes = append(notes, fmt.Sprintf(
			"两份报告的资产编号不同（A %s / B %s）：它们来自不同的安装（不同设备，或同一台机器上的两次刷机），"+
				"读数差异不能归因于 ROM 改动。所以这份对比只能回答「通道本身变了什么」，不能回答「改动有没有用」——"+
				"要看改动效果，请在同一台机器上改动前/后各采一份。", assetA, assetB))
	case assetA == "" || assetB == "":
		notes = append(notes, "有一份报告没有资产编号（本地导出，或从未归属到资产）：无法证明两份来自同一台机器。"+
			"所以下面的逐通道差异只有在你能确认是同一台机器时才有意义，否则它和「两台不同机器的读数」没有区别。")
	}

	if !fieldSetSame {
		notes = append(notes, fmt.Sprintf(
			"字段集不同（A v%d / B v%d）：两份报告采集的通道清单不一样，缺失通道、覆盖度和部分结论都会跟着不同。"+
				"所以这个分差不能直接读成 ROM 效果——先拿两份同字段集的报告复核一遍，再谈改动。",
			a.Report.FieldSetVersion, b.Report.FieldSetVersion))
	}

	switch {
	case buildA != "" && buildB != "" && buildA != buildB:
		notes = append(notes, fmt.Sprintf(
			"构建号不同（A %s / B %s）：这是两个 ROM 版本。所以对比仍然可比，但差异要归因到「换了版本」，"+
				"不能归因到同一版本内的某一次改动。", buildA, buildB))
	case buildA == "" || buildB == "":
		notes = append(notes, "有一份报告没有可读的 system.buildId：无法确认两份是不是同一个 ROM 版本。"+
			"所以先把构建号补上，再解释分数差。")
	}

	switch {
	case a.Report.CapturedAt > 0 && b.Report.CapturedAt > 0:
		span := b.Report.CapturedAt - a.Report.CapturedAt
		if span < 0 {
			span = -span
		}
		text := compareDurationText(span)
		switch {
		case span > compareCaptureSpanLimit.Milliseconds():
			notes = append(notes, fmt.Sprintf(
				"两次采集相隔 %s（A %s / B %s）：这期间的系统更新、运行状态与权限变化都会混进差异里。"+
					"所以先把两次采集压到同一时段重采，再谈改动效果。",
				text, romCapturedAt(a.Report.CapturedAt), romCapturedAt(b.Report.CapturedAt)))
		case b.Report.CapturedAt < a.Report.CapturedAt:
			notes = append(notes, fmt.Sprintf(
				"B 的采样时间早于 A（相隔 %s）：方向是反的。所以「改动前 / 改动后」要按采样时间读，"+
					"不是按接口参数里的先后读。", text))
		}
	default:
		notes = append(notes, "有一份报告没有采样时间（capturedAtEpochMs 缺失）：先后与跨度都无法判断。"+
			"所以先确认哪一份是「改动前」的那份，再读下面的差异。")
	}

	// A report with no parameters cannot show channel differences at all. Saying that out
	// loud is cheaper than letting an empty diff read as "the ROM did not change".
	if len(a.Report.Parameters) == 0 || len(b.Report.Parameters) == 0 {
		side, report := "A", a.Report
		if len(a.Report.Parameters) > 0 {
			side, report = "B", b.Report
		}
		notes = append(notes, fmt.Sprintf(
			"%s 报告没有归档参数明细（schemaVersion %d 只有 metrics）：所以通道差异是空的——"+
				"那不代表 ROM 没变，只代表这一份没采参数。", side, report.SchemaVersion))
	}

	if comparable && assetA != "" && assetA == assetB && fieldSetSame && buildA != "" && buildA == buildB {
		notes = append(notes, "资产、字段集、构建号三项都一致：所以这份对比可以直接读成这台机器的「改动前 / 改动后」，"+
			"分数差可以归因到改动本身。")
	}
	return comparable, notes
}

func compareAssetID(side compareInput) string {
	if side.AssetID == nil {
		return ""
	}
	return strings.TrimSpace(*side.AssetID)
}

// compareDurationText renders a span in the unit a person would say it in.
func compareDurationText(ms int64) string {
	if ms < 0 {
		ms = -ms
	}
	minutes := ms / 60000
	switch {
	case minutes < 1:
		return "不到 1 分钟"
	case minutes < 60:
		return fmt.Sprintf("%d 分钟", minutes)
	case minutes < 60*24:
		return fmt.Sprintf("%d 小时 %d 分钟", minutes/60, minutes%60)
	}
	days := minutes / (60 * 24)
	return fmt.Sprintf("%d 天 %d 小时", days, (minutes-days*60*24)/60)
}

// ---------------------------------------------------------------------------
// Document
// ---------------------------------------------------------------------------

func compareSideOf(side compareInput) compareSide {
	return compareSide{
		ReportID:        side.ID,
		AssetID:         side.AssetID,
		FieldSetVersion: side.Report.FieldSetVersion,
		BuildID:         romParamValue(side.Report.Parameters, "system.buildId"),
		Model:           side.Report.Model,
		CapturedAt:      side.Report.CapturedAt,
		Trashed:         side.Trashed,
		Source:          side.Source,
		Shape:           side.Shape,
	}
}

// compareScoreOf runs the same judgement entry point the device profile uses
// (buildDeviceScoreForFieldSet, with the report's own field set passed into the gate), so
// the numbers in a comparison cannot drift from the numbers on the report page.
func compareScoreOf(a, b Report) compareScores {
	document := compareScores{
		A: compareScoreFrom(buildDeviceScoreForFieldSet(a.Parameters, profileSignals(a.Parameters), a.CapturedAt, a.FieldSetVersion)),
		B: compareScoreFrom(buildDeviceScoreForFieldSet(b.Parameters, profileSignals(b.Parameters), b.CapturedAt, b.FieldSetVersion)),
	}
	if document.A.Value != nil && document.B.Value != nil {
		delta := *document.B.Value - *document.A.Value
		document.DeltaValue = &delta
	}
	document.SameBand = document.A.Band == document.B.Band
	return document
}

func compareScoreFrom(score deviceScore) compareScore {
	reasons := score.UndecidedReasons
	if reasons == nil {
		reasons = []string{}
	}
	return compareScore{
		Version:          score.Version,
		Band:             score.Band,
		Value:            score.Value,
		Coverage:         score.Coverage,
		UndecidedReasons: reasons,
	}
}

// buildReportCompare is the single entry point both the endpoint and the CLI call.
func buildReportCompare(a, b compareInput) reportCompare {
	entries := compareParameters(a.Report.Parameters, b.Report.Parameters)
	judged := judgmentInputKeys(a.Report.Parameters)
	for key := range judgmentInputKeys(b.Report.Parameters) {
		judged[key] = true
	}
	judgedChanges := make([]compareEntry, 0, len(entries))
	for _, entry := range entries {
		if entry.Kind != compareKindSame && judged[entry.Key] {
			judgedChanges = append(judgedChanges, entry)
		}
	}
	comparable, notes := compareComparability(a, b)
	return reportCompare{
		Version:            reportCompareVersion,
		Comparable:         comparable,
		ComparabilityNotes: notes,
		Reports:            compareSides{A: compareSideOf(a), B: compareSideOf(b)},
		FieldSet: compareFieldSet{
			A:    a.Report.FieldSetVersion,
			B:    b.Report.FieldSetVersion,
			Same: a.Report.FieldSetVersion == b.Report.FieldSetVersion,
		},
		Score:           compareScoreOf(a.Report, b.Report),
		ChannelDiff:     compareGroupedEntries(entries),
		Totals:          compareTotalsOf(entries),
		Verdict:         compareVerdict(comparable, judgedChanges),
		ScoringRelevant: compareScoringRelevant(entries, judged),
	}
}

// ---------------------------------------------------------------------------
// HTTP
// ---------------------------------------------------------------------------

// compareReports serves GET /api/admin/reports/{id}/compare?with={id2}.
//
// Both rows are read in one statement so the two documents come from the same snapshot: a
// report trashed between two separate queries would produce a comparison against a row
// that no longer exists. A missing `with` is a 400 rather than a 404 because it is the
// caller's argument that is absent, not a report; answering 404 there sends the operator
// looking for a report that was never named.
func (s server) compareReports(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if !requestPattern.MatchString(id) {
		fail(w, 400, "invalid_report_id")
		return
	}
	other := strings.TrimSpace(r.URL.Query().Get("with"))
	if other == "" {
		fail(w, 400, "missing_comparison")
		return
	}
	if !requestPattern.MatchString(other) {
		fail(w, 400, "invalid_comparison_id")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
	defer cancel()
	rows, err := s.db.Query(ctx,
		`SELECT id,asset_id,body,trashed_at FROM reports WHERE id=ANY($1::text[]::uuid[])`,
		[]string{id, other})
	if err != nil {
		fail(w, 503, "storage_unavailable")
		return
	}
	defer rows.Close()
	found := make(map[string]compareInput, 2)
	for rows.Next() {
		var row compareInput
		var trashed *time.Time
		if rows.Scan(&row.ID, &row.AssetID, &row.Report, &trashed) != nil {
			fail(w, 503, "storage_unavailable")
			return
		}
		row.Trashed = trashed != nil
		found[row.ID] = row
	}
	if rows.Err() != nil {
		fail(w, 503, "storage_unavailable")
		return
	}
	left, ok := found[id]
	if !ok {
		fail(w, 404, "report_not_found")
		return
	}
	right, ok := found[other]
	if !ok {
		fail(w, 404, "report_not_found")
		return
	}
	send(w, 200, buildReportCompare(left, right))
}
