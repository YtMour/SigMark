package main

// 仓库级身份视图。它回答三件「按单份报告看」看不到的事：一个资产有没有声明过不同身份、
// 一个声明有没有出现在多个资产下、哪些报告自己跟自己矛盾。
// 这里的一切都是档案里的声明，从来不是物理证明。
//
// 拆分（file 拆分说明）：本文件是**对外契约与接线**——JSON 字段、版本号、比较键，
// 以及 buildIdentitySummary 的三阶段接线。三张列表的排序与截断在 identity_summary_group.go，
// 读库与出口在 identity_summary_query.go。
//
// 为什么这样切：本视图所有取值都由「排序 → 截断」决定（读者看到的 20 条是哪 20 条），
// 而那套排序必须和「收集」放在一起读，才能确认权重没被搬家搬歪；契约单列则保证
// 改字段名的人不会顺手改排序。

import (
	"sort"
	"strings"
)

const (
	identitySummaryVersion = "sigmark-identity/2"
	identitySummaryLimit   = 20
)

type identityValues struct {
	Model         string `json:"model,omitempty"`
	Device        string `json:"device,omitempty"`
	Board         string `json:"board,omitempty"`
	BoardPlatform string `json:"boardPlatform,omitempty"`
	BootHardware  string `json:"bootHardware,omitempty"`
	HardwareSku   string `json:"hardwareSku,omitempty"`
}

type identityDecl struct {
	identityValues
	Reports        int    `json:"reports"`
	LastCapturedAt int64  `json:"lastCapturedAtEpochMs"`
	LastReportID   string `json:"lastReportId"`
}

type identityShared struct {
	identityValues
	AssetCount     int    `json:"assetCount"`
	Reports        int    `json:"reports"`
	LastCapturedAt int64  `json:"lastCapturedAtEpochMs"`
	LastReportID   string `json:"lastReportId"`
}

type identityDrift struct {
	AssetID        string         `json:"assetId"`
	Identities     []identityDecl `json:"identities"`
	Reports        int            `json:"reports"`
	LastCapturedAt int64          `json:"lastCapturedAtEpochMs"`
}

type identityPair struct {
	LeftKey  string `json:"leftKey"`
	RightKey string `json:"rightKey"`
	Left     string `json:"left"`
	Right    string `json:"right"`
}

type identityConflictSample struct {
	ReportID   string         `json:"reportId"`
	AssetID    string         `json:"assetId,omitempty"`
	CapturedAt int64          `json:"capturedAtEpochMs"`
	Pairs      []identityPair `json:"pairs"`
}

type identitySummary struct {
	SchemaVersion       int                      `json:"schemaVersion"`
	RuleVersion         string                   `json:"ruleVersion"`
	GeneratedAt         int64                    `json:"generatedAtEpochMs"`
	Reports             int                      `json:"reports"`
	Assets              int                      `json:"assets"`
	MultiIdentityAssets []identityDrift          `json:"multiIdentityAssets"`
	SharedIdentities    []identityShared         `json:"sharedIdentities"`
	ConflictReports     int                      `json:"conflictReports"`
	ConflictSamples     []identityConflictSample `json:"conflictSamples"`
	Truncated           bool                     `json:"truncated"`
}

// identityRow is one archived report reduced to what this view needs.
type identityRow struct {
	ReportID   string
	AssetID    *string
	CapturedAt int64
	Values     identityValues
	Pairs      []identityPair
}

var identityValueKeys = [][2]string{
	{"model", "system.model"},
	{"device", "system.device"},
	{"board", "system.board"},
	{"boardPlatform", "system.boardPlatform"},
	{"bootHardware", "system.bootHardware"},
	{"hardwareSku", "system.hardwareSku"},
}

// identityConflicts returns only pairs where both sides are usable. A restricted
// or absent side is not a disagreement, exactly like the per-report rule.
func identityConflicts(values map[string]string) []identityPair {
	read := func(key string) string { return values[key] }
	_, conflicts := compareAppIdentity(applicableIdentityPairs(read), read)
	return conflicts
}

func identityValuesFrom(values map[string]string) identityValues {
	pick := func(key string) string { return strings.TrimSpace(values[key]) }
	return identityValues{pick("system.model"), pick("system.device"), pick("system.board"),
		pick("system.boardPlatform"), pick("system.bootHardware"), pick("system.hardwareSku")}
}

func identityTuple(v identityValues) string {
	return strings.ToLower(strings.Join([]string{v.Model, v.Device, v.Board, v.BoardPlatform,
		v.BootHardware, v.HardwareSku}, "\x1f"))
}

func assetKey(id *string) string {
	if id == nil {
		return ""
	}
	return *id
}

func capIdentity[T any](rows []T, limit int) ([]T, bool) {
	if len(rows) > limit {
		return rows[:limit], true
	}
	return rows, false
}

// buildIdentitySummary is pure so the aggregation rules are testable without a DB.
//
// 三个阶段的接线都在这十行里：收集（identity_summary_group.go）→ 三张列表（同文件）
// → 截断标志。Truncated 是「有没有任何一张列表被砍」的或，三处都必须经过它。
func buildIdentitySummary(rows []identityRow, generatedAt int64) identitySummary {
	accumulated := newIdentityAccumulation()
	for _, row := range rows {
		accumulated.addRow(row)
	}
	out := identitySummary{SchemaVersion: 1, RuleVersion: identitySummaryVersion, GeneratedAt: generatedAt,
		Reports: len(rows), MultiIdentityAssets: []identityDrift{}, SharedIdentities: []identityShared{},
		ConflictSamples: []identityConflictSample{}}
	out.Assets = len(accumulated.assetSet)
	out.ConflictReports = accumulated.conflictReports

	drifts, cut := identityDriftList(accumulated)
	out.MultiIdentityAssets = drifts
	out.Truncated = out.Truncated || cut
	shared, cut := identitySharedList(accumulated)
	out.SharedIdentities = shared
	out.Truncated = out.Truncated || cut
	samples, cut := identityConflictSamples(accumulated)
	out.ConflictSamples = samples
	out.Truncated = out.Truncated || cut
	return out
}

// sortIdentityDecls 是「同一资产内声明变化」这张表的顺序：最新在前，同刻按报告号升序。
// 它决定读者先读到哪一条变化，所以和收集放在同一个文件里，谁改都能看见彼此。
func sortIdentityDecls(decls []identityDecl) {
	sort.Slice(decls, func(i, j int) bool {
		if decls[i].LastCapturedAt != decls[j].LastCapturedAt {
			return decls[i].LastCapturedAt > decls[j].LastCapturedAt
		}
		return decls[i].LastReportID < decls[j].LastReportID
	})
}
