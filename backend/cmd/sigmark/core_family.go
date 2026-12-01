package main

// 核集家族（跨资产）：一个核集出现在多少份资产编号下、被贴过多少个不同的 SoC 标签，
// 以及**这些标签在核集上是否讲得通**。
//
// 存在的理由是一条隐含假设：「一个 asset_id = 一台机器」。所有按资产的统计（漂移、簇、
// 机型参考）都建立在这条假设上，而它从来没被验证过。线上已经出现反例：
//   核集 0xd05+0xd0b+0xd44 出现在 3 个资产编号下，声明过 5 个不同 SoC
//   （gs101 / mt6985 / sm8450 / sm8475 / sm8550）。
//
// 但第一版立刻给出一个假警报，值得写在这里：核集 0x802+0x803 出现在 2 个资产下，
// 一个声明 sdm845、一个声明 sdm710，被报成「跨资产战役」——**这是错的**。
// 0x802/0x803 是 ARM 的 core part id（Cortex-A75 / A55），sdm845 与 sdm710 都用它们。
// 「核集相同」根本不能区分芯片，更谈不上造假。所以：
//
//   - 只用「实测核集」分组不变；
//   - 但结论必须再问一次「这个声明讲得通吗」：拿声明 SoC 在登记表里的核集与本机实测核集比，
//     **声明里能长出这些 part** 的算讲得通，长不出的才算对不上；
//   - 只有出现「对不上」的声明时，才允许出现 spoof-campaign / soc-drift 这两个结论。
//
// 这条修正的价值超过功能本身：一个会说「sdm845 和 sdm710 是同一个人伪装的」的接口，
// 上线当天就会被关掉，再也没人看它第二眼。

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"
)

const coreFamilyVersion = "core-families/1"

const (
	familyConsistent  = "consistent"     // 一个资产、一个声明
	familySharedFleet = "shared-fleet"   // 多资产、同一声明：同型号舰队（正常）
	familySharedParts = "shared-cores"   // 多声明，但都是共用同一批 ARM part 的芯片（正常）
	familySocDrift    = "soc-drift"      // 有声明在核集上讲不通（单资产）
	familyCampaign    = "spoof-campaign" // 有声明讲不通，且跨资产
)

type coreFamilyAsset struct {
	AssetID     string `json:"assetId"`
	Reports     int    `json:"reports"`
	Model       string `json:"model,omitempty"`
	DeclaredSoc string `json:"declaredSoc,omitempty"`
}

type coreFamily struct {
	Fingerprint  string            `json:"fingerprint"`
	CoreSet      string            `json:"coreSet"`
	Assets       []coreFamilyAsset `json:"assets"`
	DeclaredSocs []string          `json:"declaredSocs"`
	FitsSocs     []string          `json:"fitsSocs"`
	ForeignSocs  []string          `json:"foreignSocs"`
	Reports      int               `json:"reports"`
	Verdict      string            `json:"verdict"`
	VerdictText  string            `json:"verdictText"`
}

type coreFamilyReport struct {
	Version  string       `json:"version"`
	Families []coreFamily `json:"families"`
	Sampled  int          `json:"sampledReports"`
	Note     string       `json:"note"`
}

// coreFamilyObservation 是「一份报告在这个问题上的一句话」。
type coreFamilyObservation struct {
	AssetID     string
	ReportID    string
	Model       string
	Fingerprint string
	CoreSet     string
	DeclaredSoc string
}

// buildCoreFamilies 用仓库里真实的 SoC 登记表判断声明讲不讲得通。
func buildCoreFamilies(observations []coreFamilyObservation) coreFamilyReport {
	return buildCoreFamiliesWith(observations, func(socID string) (map[string]bool, bool) {
		profile, known := socProfiles[socID]
		if !known {
			return nil, false
		}
		return profile.cores, true
	})
}

// buildCoreFamiliesWith 是纯函数，登记表由参数注入，测试可以给出假登记表。
//
// profileCores 的回答是「这颗芯片的核集是什么」。返回 false（未登记）时不当成「讲不通」——
// **未登记不是证据**，它只是我们还没把这颗芯片录进来。
func buildCoreFamiliesWith(observations []coreFamilyObservation,
	profileCores func(string) (map[string]bool, bool)) coreFamilyReport {

	type accumulator struct {
		coreSet string
		parts   map[string]bool
		assets  map[string]*coreFamilyAsset
		socs    map[string]bool
		reports int
	}
	families := make(map[string]*accumulator, 8)
	for _, observation := range observations {
		if observation.Fingerprint == "" {
			// 读不到核集的报告不进家族：一个「空核集家族」会把几十份无关报告捆成一组，
			// 让真正的同核集证据淹没在里面。
			continue
		}
		entry := families[observation.Fingerprint]
		if entry == nil {
			entry = &accumulator{
				coreSet: observation.CoreSet,
				parts:   driftCoreTokens(observation.CoreSet),
				assets:  make(map[string]*coreFamilyAsset, 2),
				socs:    make(map[string]bool, 2),
			}
			families[observation.Fingerprint] = entry
		}
		entry.reports++
		asset := entry.assets[observation.AssetID]
		if asset == nil {
			asset = &coreFamilyAsset{AssetID: observation.AssetID}
			entry.assets[observation.AssetID] = asset
		}
		asset.Reports++
		// 每个资产记它「最后一次被看到」的机型与声明：同一资产内的声明变化由漂移接口负责，
		// 这里只需要一个能读的代表值。
		if observation.Model != "" {
			asset.Model = observation.Model
		}
		if observation.DeclaredSoc != "" {
			asset.DeclaredSoc = observation.DeclaredSoc
		}
		if soc := strings.TrimSpace(observation.DeclaredSoc); soc != "" {
			entry.socs[strings.ToLower(soc)] = true
		}
	}

	report := coreFamilyReport{
		Version: coreFamilyVersion,
		Sampled: len(observations),
		Note: "按实测核集分组；声明侧只用来回答两件事：「同一个核集被说成了几种芯片」，" +
			"以及「这些说法在核集上讲不讲得通」。ARM core part id（如 0x802/0x803 = A75/A55）" +
			"会被多颗芯片共用，所以「核集相同」本身不是造假证据；只有「声明的芯片长不出这些 part」才是。",
	}
	keys := make([]string, 0, len(families))
	for fingerprint := range families {
		keys = append(keys, fingerprint)
	}
	// 最可疑的排前面：讲不通的声明数 > 资产数 > 声明数。同分按核集字典序，保证输出稳定。
	sort.Slice(keys, func(i, j int) bool {
		a, b := families[keys[i]], families[keys[j]]
		if foreignCount(a.socs, a.parts, profileCores) != foreignCount(b.socs, b.parts, profileCores) {
			return foreignCount(a.socs, a.parts, profileCores) > foreignCount(b.socs, b.parts, profileCores)
		}
		if len(a.assets) != len(b.assets) {
			return len(a.assets) > len(b.assets)
		}
		if len(a.socs) != len(b.socs) {
			return len(a.socs) > len(b.socs)
		}
		return keys[i] < keys[j]
	})

	for _, fingerprint := range keys {
		entry := families[fingerprint]
		assets := make([]coreFamilyAsset, 0, len(entry.assets))
		for _, asset := range entry.assets {
			assets = append(assets, *asset)
		}
		sort.Slice(assets, func(i, j int) bool {
			if assets[i].Reports != assets[j].Reports {
				return assets[i].Reports > assets[j].Reports
			}
			return assets[i].AssetID < assets[j].AssetID
		})
		socs := make([]string, 0, len(entry.socs))
		for soc := range entry.socs {
			socs = append(socs, soc)
		}
		sort.Strings(socs)
		fits, foreign := classifySocs(socs, entry.parts, profileCores)

		family := coreFamily{
			Fingerprint:  fingerprint,
			CoreSet:      entry.coreSet,
			Assets:       assets,
			DeclaredSocs: socs,
			FitsSocs:     fits,
			ForeignSocs:  foreign,
			Reports:      entry.reports,
		}
		switch {
		case len(foreign) > 0 && len(assets) > 1:
			family.Verdict = familyCampaign
			family.VerdictText = fmt.Sprintf(
				"同一套核集（%s）出现在 %d 个资产编号下；其中 %s 讲不通——这些芯片的核集里没有这台机器实测到的 part。一台设备的核集是固定的，所以要么采集端把同一台机器重复建了资产，要么这是一批共用同一套伪装的报告被换着机型灌进来。先核对这几个资产编号是不是同一台机器。",
				entry.coreSet, len(assets), strings.Join(foreign, " / "))
		case len(foreign) > 0:
			family.Verdict = familySocDrift
			family.VerdictText = fmt.Sprintf(
				"同一套核集（%s）始终归在同一个资产下，但期间声明过讲不通的芯片：%s——这些芯片长不出实测到的 part。硬件没动、说法在变；处置方式与资产漂移一致，按时间顺序核对什么时候开始变的。",
				entry.coreSet, strings.Join(foreign, " / "))
		case len(assets) > 1 && len(socs) > 1:
			family.Verdict = familySharedParts
			family.VerdictText = fmt.Sprintf(
				"同一套核集（%s）出现在 %d 个资产编号下，声明过 %d 种芯片（%s），但这些芯片的核集里都有这台机器实测到的 part：它们本来就会长得一样。这是共用 ARM core part 造成的正常重叠，不是异常。",
				entry.coreSet, len(assets), len(socs), strings.Join(socs, " / "))
		case len(assets) > 1:
			family.Verdict = familySharedFleet
			family.VerdictText = fmt.Sprintf(
				"同一套核集（%s）出现在 %d 个资产编号下，声明一致（%s）：这是同型号舰队的正常形态，不是异常。只有当你把「一台机器」和「一个资产编号」当成一回事时，它才值得处理（那属于资产合并的事）。",
				entry.coreSet, len(assets), strings.Join(socs, " / "))
		default:
			family.Verdict = familyConsistent
			family.VerdictText = fmt.Sprintf(
				"同一套核集（%s）只对应一份资产、一种声明（%s）：没有跨资产的迹象。这不证明机器诚实，只说明它在核集这一维上没有矛盾。",
				entry.coreSet, strings.Join(socs, " / "))
		}
		if len(socs) == 0 {
			family.VerdictText += "（没有任何一份报告声明过 SoC，所以「声明一致」这句话在这里无意义。）"
		}
		report.Families = append(report.Families, family)
	}
	return report
}

// classifySocs 把声明分成「讲得通」与「讲不通」。未登记的归入讲得通一侧并保持沉默：
// 未登记不是证据。返回值保持排序稳定。
func classifySocs(socs []string, parts map[string]bool,
	profileCores func(string) (map[string]bool, bool)) (fits, foreign []string) {
	fits = make([]string, 0, len(socs))
	foreign = make([]string, 0, len(socs))
	for _, soc := range socs {
		registered, known := profileCores(soc)
		if !known || len(registered) == 0 {
			fits = append(fits, soc)
			continue
		}
		consistent := true
		for part := range parts {
			if !registered[part] {
				consistent = false
				break
			}
		}
		if consistent {
			fits = append(fits, soc)
		} else {
			foreign = append(foreign, soc)
		}
	}
	return fits, foreign
}

func foreignCount(socs map[string]bool, parts map[string]bool,
	profileCores func(string) (map[string]bool, bool)) int {
	list := make([]string, 0, len(socs))
	for soc := range socs {
		list = append(list, soc)
	}
	_, foreign := classifySocs(list, parts, profileCores)
	return len(foreign)
}

// coreFamilySQL 一条查询拿到每份报告的核集与五个声明通道。
//
// 先把参数对象单独物化、再对它展开一次，是因为 jsonb_array_elements 在 FROM 里是按行返回的
// SRF：每输出一个元素都会重新求值一次实参表达式。直接写 coalesce(r.body->'parameters', ...)
// 时，那句表达式每份报告要被求值约 217 次，而 body 早已压进 TOAST——于是同一份 body 被反复
// detoast（实测 53 份 × 217 个参数 = 11 510 次，约 5.8 万次 buffer hits，918 ms）。
// 挪进 CTE 之后 body->'parameters' 每份报告只算一次，展开落在内存里的那份数组上（28.9 ms）。
//
// MATERIALIZED 是这件事的关键而不是修饰：PostgreSQL 12 起非递归 CTE 默认被内联，
// 一内联，函数实参又会变回 r.body->'parameters'，计划立刻退回旧形状。
//
// 后面仍用 jsonb_object_agg 在库里把参数折成 key→value，再取五个键：
// 这样 Go 侧不必读整份 body，也不必在 SQL 里写五个重复的子查询。
// jsonb_object_agg 遇到重复键保留最后一个，与判定链「后写覆盖」的读法一致。
const coreFamilySQL = `WITH src AS MATERIALIZED (
    SELECT r.asset_id, r.id, r.received_at, r.body->>'model' AS model,
           coalesce(r.body->'parameters','[]'::jsonb) AS params
      FROM reports r
     WHERE r.trashed_at IS NULL AND r.asset_id IS NOT NULL
), folded AS (
    SELECT src.asset_id, src.id, src.received_at, src.model,
           jsonb_object_agg(p->>'group'||'.'||(p->>'key'), p->>'value')
             FILTER (WHERE p->>'group' IN ('system','cpu')) AS params
      FROM src, LATERAL jsonb_array_elements(src.params) p
     GROUP BY src.asset_id, src.id, src.received_at, src.model
  )
  SELECT asset_id, id, coalesce(model,''),
         coalesce(params->>'cpu.cpuParts',''),
         coalesce(params->>'system.socModel',''),
         coalesce(params->>'system.boardPlatform',''),
         coalesce(params->>'cpu.hardware',''),
         coalesce(params->>'system.board','')
    FROM folded
   ORDER BY received_at DESC, id DESC LIMIT 2000`

// coreFamilies 是这一层的 HTTP 入口。
func (s server) coreFamilies(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	rows, err := s.db.Query(ctx, coreFamilySQL)
	if err != nil {
		fail(w, 503, "storage_unavailable")
		return
	}
	defer rows.Close()
	observations := make([]coreFamilyObservation, 0, 64)
	for rows.Next() {
		var assetID, reportID, model, parts, socModel, boardPlatform, hardware, board string
		if rows.Scan(&assetID, &reportID, &model, &parts, &socModel, &boardPlatform, &hardware, &board) != nil {
			fail(w, 503, "storage_unavailable")
			return
		}
		// 声明侧用判定链同一个解析器，顺序也一致（socModel → boardPlatform → hardware → board）。
		declared := map[string]string{
			"system.socModel":      socModel,
			"system.boardPlatform": boardPlatform,
			"cpu.hardware":         hardware,
			"system.board":         board,
		}
		id, _, _ := declaredSoc(func(key string) string { return declared[key] })
		observations = append(observations, coreFamilyObservation{
			AssetID:     assetID,
			ReportID:    reportID,
			Model:       model,
			Fingerprint: driftFingerprint(parts),
			CoreSet:     strings.Join(sortedDriftTokens(parts), "+"),
			DeclaredSoc: id,
		})
	}
	if rows.Err() != nil {
		fail(w, 503, "storage_unavailable")
		return
	}
	send(w, 200, buildCoreFamilies(observations))
}

// sortedDriftTokens 给家族展示一个可读的核集写法（与指纹同源，排序稳定）。
func sortedDriftTokens(value string) []string {
	parts := make([]string, 0, 8)
	for part := range driftCoreTokens(value) {
		parts = append(parts, part)
	}
	sort.Strings(parts)
	return parts
}
