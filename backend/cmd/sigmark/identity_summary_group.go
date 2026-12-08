package main

// 身份视图的归组与归一化：一行报告落进累加器，累加器再摊成三张列表。
//
// 拆分（file 拆分说明）：这里是**唯一**决定归组口径与列表顺序的地方——
//   - identityTuple 的小写化与 \x1f 分隔由 identity_summary.go 提供（契约）；
//   - 本文件只管「谁和谁算同一个元组」「这份报告算不算冲突」「20 条里留哪 20 条」。
// 所以收集与排序必须住在同一个文件：它们是一对，拆开就容易出现
// 「收集时按 A 归一化、排序时按 B 归一化」这种只有线上才看得见的错位。
//
// 三张列表各自一个函数（drift / shared / conflict），因为它们对应的读者问题不同：
// 谁在变、谁撞车、哪份报告自己跟自己矛盾。

import "sort"

// identityAccumulation 是汇总的全部中间状态。它不做判断，只按行累加：
// 所有取值规则都在 addRow / addAssetRow 里，任何「先归一再计数」的顺序都必须原样保留。
type identityAccumulation struct {
	assetIdentities map[string]map[string]*identityDecl
	assetReports    map[string]int
	assetLast       map[string]int64
	tupleShared     map[string]*identityShared
	tupleAssets     map[string]map[string]bool
	assetSet        map[string]bool
	conflicts       []identityConflictSample
	conflictReports int
}

func newIdentityAccumulation() *identityAccumulation {
	return &identityAccumulation{
		assetIdentities: map[string]map[string]*identityDecl{},
		assetReports:    map[string]int{},
		assetLast:       map[string]int64{},
		tupleShared:     map[string]*identityShared{},
		tupleAssets:     map[string]map[string]bool{},
		assetSet:        map[string]bool{},
		conflicts:       []identityConflictSample{},
	}
}

// addRow 把一份报告并进来：没有资产编号的报告仍可能自相矛盾，所以冲突这一侧独立于资产。
func (accumulated *identityAccumulation) addRow(row identityRow) {
	if asset := assetKey(row.AssetID); asset != "" {
		accumulated.addAssetRow(asset, row)
	}
	if len(row.Pairs) > 0 {
		accumulated.conflictReports++
		accumulated.conflicts = append(accumulated.conflicts, identityConflictSample{
			ReportID: row.ReportID, AssetID: assetKey(row.AssetID), CapturedAt: row.CapturedAt, Pairs: row.Pairs})
	}
}

// addAssetRow 是「同一资产内」与「跨资产」两侧共用的那份元组。
//
// 两处 `>=` 而不是 `>`：同一毫秒的两份报告，后读到的那个报告号才算「最后被看到」。
// 这条曾经是线上争议点（列表里显示的 LastReportId 与读者以为的最新不一致），所以保留原状。
func (accumulated *identityAccumulation) addAssetRow(asset string, row identityRow) {
	accumulated.assetSet[asset] = true
	accumulated.assetReports[asset]++
	if row.CapturedAt > accumulated.assetLast[asset] {
		accumulated.assetLast[asset] = row.CapturedAt
	}
	if accumulated.assetIdentities[asset] == nil {
		accumulated.assetIdentities[asset] = map[string]*identityDecl{}
	}
	key := identityTuple(row.Values)
	decl := accumulated.assetIdentities[asset][key]
	if decl == nil {
		decl = &identityDecl{identityValues: row.Values}
		accumulated.assetIdentities[asset][key] = decl
	}
	decl.Reports++
	if row.CapturedAt >= decl.LastCapturedAt {
		decl.LastCapturedAt, decl.LastReportID = row.CapturedAt, row.ReportID
	}
	shared := accumulated.tupleShared[key]
	if shared == nil {
		shared = &identityShared{identityValues: row.Values}
		accumulated.tupleShared[key] = shared
	}
	shared.Reports++
	if row.CapturedAt >= shared.LastCapturedAt {
		shared.LastCapturedAt, shared.LastReportID = row.CapturedAt, row.ReportID
	}
	if accumulated.tupleAssets[key] == nil {
		accumulated.tupleAssets[key] = map[string]bool{}
	}
	accumulated.tupleAssets[key][asset] = true
}

// identityDriftList 回答「谁在变」：同一资产下出现过两个以上身份的才算漂移。
// 只有一个身份是正常状态，不该占一张告警列表的位置。
func identityDriftList(accumulated *identityAccumulation) ([]identityDrift, bool) {
	drifts := []identityDrift{}
	for asset, identities := range accumulated.assetIdentities {
		if len(identities) < 2 {
			continue
		}
		part := identityDrift{AssetID: asset, Reports: accumulated.assetReports[asset],
			LastCapturedAt: accumulated.assetLast[asset]}
		for _, decl := range identities {
			part.Identities = append(part.Identities, *decl)
		}
		sortIdentityDecls(part.Identities)
		drifts = append(drifts, part)
	}
	// 最新变过的资产排前面：读者要先看「刚发生的事」。同刻按资产号，输出才稳定。
	sort.Slice(drifts, func(i, j int) bool {
		if drifts[i].LastCapturedAt != drifts[j].LastCapturedAt {
			return drifts[i].LastCapturedAt > drifts[j].LastCapturedAt
		}
		return drifts[i].AssetID < drifts[j].AssetID
	})
	return capIdentity(drifts, identitySummaryLimit)
}

// identitySharedList 回答「谁撞车」：同一个身份元组被两个以上资产声明过。
func identitySharedList(accumulated *identityAccumulation) ([]identityShared, bool) {
	sharedRows := []identityShared{}
	for key, shared := range accumulated.tupleShared {
		if len(accumulated.tupleAssets[key]) < 2 {
			continue
		}
		copied := *shared
		copied.AssetCount = len(accumulated.tupleAssets[key])
		sharedRows = append(sharedRows, copied)
	}
	// 权重：资产数 > 报告数 > 最后出现时间。三条都相同时没有稳定顺序（沿用原状，
	// 补一个字典序会改变「20 条里留哪 20 条」的结果，属于改口径）。
	sort.Slice(sharedRows, func(i, j int) bool {
		if sharedRows[i].AssetCount != sharedRows[j].AssetCount {
			return sharedRows[i].AssetCount > sharedRows[j].AssetCount
		}
		if sharedRows[i].Reports != sharedRows[j].Reports {
			return sharedRows[i].Reports > sharedRows[j].Reports
		}
		return sharedRows[i].LastCapturedAt > sharedRows[j].LastCapturedAt
	})
	return capIdentity(sharedRows, identitySummaryLimit)
}

// identityConflictSamples 回答「哪份报告自己跟自己矛盾」：最新的在前，同刻按报告号升序。
func identityConflictSamples(accumulated *identityAccumulation) ([]identityConflictSample, bool) {
	conflicts := accumulated.conflicts
	sort.Slice(conflicts, func(i, j int) bool {
		if conflicts[i].CapturedAt != conflicts[j].CapturedAt {
			return conflicts[i].CapturedAt > conflicts[j].CapturedAt
		}
		return conflicts[i].ReportID < conflicts[j].ReportID
	})
	return capIdentity(conflicts, identitySummaryLimit)
}
