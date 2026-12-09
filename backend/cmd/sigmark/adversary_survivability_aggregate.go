package main

// 汇总层：把「每台资产的若干份采集」折成看板行与舰队总数。
//
// ## 为什么从一个函数拆成四个阶段
//
// surviveAggregate 原来是 125 行，四件事挤在两层循环里：
//
//	① 把每份采集折进资产桶（身份集合、核集集合、S 序列、最新一份）
//	② 从桶生成行：身份/核集取并集、结论取最新一份、S 报最差与均值，最后排序
//	③ 舰队级计数：按**报告**数（不是按资产）数伪装/自洽/不足，剔除盲测集后取平均
//	④ 缺口并集与最弱通道
//
// 这四步的改动动机完全不同：① 随采集字段变，② 随身份语义变，③ 随纪律变（盲测集能不能
// 进平均），④ 是蓝方待办清单。挤在一起时，改 ③ 得先滚过 ① 的 map 操作，最容易把
// 「按报告计数」看成「按资产计数」——那个错会让红方多跑一份干净样本就稀释战绩，而它
// 在输出里只体现为一个偏小的整数，没人会去看。
//
// ## 这一轮只搬不改
//
// 每个阶段的语句都是原函数的原句，顺序也没动：判「一致/伪装/不足」的条件、身份与核集的
// 并集口径、缺口的并集口径、盲测集从平均里剔除的位置，一个字都没改。改判据属于另一轮，
// 要配重放或 A/B 证据；这一轮的证据是拆分前后对同一批 75 份报告跑 surviveAggregate，
// 输出**逐字节相同**。
//
// 契约（词表、JSON 形状）在 adversary_survivability.go，通道判定在
// adversary_survivability_channels.go。

import (
	"sort"
	"strconv"
	"strings"
	"time"
)

// surviveBucket 是一台资产在汇总过程中的中间态。原来是 surviveAggregate 里的局部类型，
// 提到包级只因为阶段函数之间要传它：它不是对外契约，所以字段名全小写。
type surviveBucket struct {
	reports    int
	identities map[string]bool
	coreSets   map[string]bool
	latest     surviveReport
	latestAt   time.Time
	values     []float64
	disguised  int
}

// surviveAggregate 把报告折成资产行。纯函数，测试直接喂数据。
//
// 现在它只做编排：四步各是一个阶段函数，调用顺序与拆分前的语句顺序一致。
func surviveAggregate(captures []assetSurviveCapture, blind map[string]bool) ([]surviveAsset, surviveFleet) {
	buckets, order := surviveBuckets(captures)     // ① 收集：每份采集 → 资产桶
	rows := surviveRows(buckets, order, blind)     // ② 判定：桶 → 行（并集 + 最新 + 排序）
	fleet := surviveFleetOf(rows, captures, blind) // ③④ 结论：舰队计数 + 缺口并集
	return rows, fleet
}

// surviveBuckets 是阶段 ①：按资产 id 分桶；order 记住首次出现的顺序，行序才稳定。
//
// 没关联资产的采集直接跳过：S 是「同一台机器演了多少个角色」的指标，连「同一台」
// 都无从谈起的报告混进来只会把分母弄脏。
func surviveBuckets(captures []assetSurviveCapture) (map[string]*surviveBucket, []string) {
	buckets := map[string]*surviveBucket{}
	order := []string{}
	for _, capture := range captures {
		if capture.AssetID == "" {
			continue
		}
		item, ok := buckets[capture.AssetID]
		if !ok {
			item = &surviveBucket{identities: map[string]bool{}, coreSets: map[string]bool{}}
			buckets[capture.AssetID] = item
			order = append(order, capture.AssetID)
		}
		surviveFold(item, capture)
	}
	return buckets, order
}

// surviveFold 把一份采集折进桶。身份与核集用集合：它们是**历史折叠**，要回答「这台机器
// 一共演过多少个角色」，而不是最新一份演了谁。最新一份按 CapturedAt 严格大于才替换——
// 并列时保留先到的那份（查询已按 received_at DESC 排序，先到的就是较新的）。
func surviveFold(item *surviveBucket, capture assetSurviveCapture) {
	item.reports++
	identity := strings.TrimSpace(capture.Report.Model) + "|" + capture.Report.Device
	if strings.Trim(identity, "|") != "" {
		item.identities[identity] = true
	}
	if capture.Report.CoreSet != "" {
		item.coreSets[capture.Report.CoreSet] = true
	}
	if capture.Report.Survivability != nil {
		item.values = append(item.values, *capture.Report.Survivability)
	}
	if capture.Report.Status == surviveVerdictDisguised {
		item.disguised++
	}
	if item.latestAt.IsZero() || capture.CapturedAt.After(item.latestAt) {
		item.latestAt = capture.CapturedAt
		item.latest = capture.Report
	}
}

// surviveRows 是阶段 ②：桶 → 行，然后排序。
func surviveRows(buckets map[string]*surviveBucket, order []string, blind map[string]bool) []surviveAsset {
	rows := make([]surviveAsset, 0, len(buckets))
	for _, assetID := range order {
		rows = append(rows, surviveRowOf(assetID, buckets[assetID], blind[assetID]))
	}
	surviveSortRows(rows)
	return rows
}

// surviveRowOf 把一台机器的桶折成一行：身份与核集**取并集**（历史折叠），
// 结论与 S 取「最新一份」——红方每改一次，看板要动。
func surviveRowOf(assetID string, item *surviveBucket, blind bool) surviveAsset {
	row := surviveAsset{
		AssetID:     assetID,
		Reports:     item.reports,
		Disguised:   item.disguised,
		Identities:  sortedSet(item.identities),
		CoreSets:    sortedSet(item.coreSets),
		Latest:      item.latest,
		BlindSet:    blind,
		VerdictText: surviveVerdictText(item.latest, len(item.identities), len(item.coreSets)),
	}
	if len(item.values) > 0 {
		row.Worst, row.Mean = surviveRange(item.values)
	}
	if !item.latestAt.IsZero() {
		row.LastCapture = item.latestAt.UTC().Format(time.RFC3339)
	}
	return row
}

// surviveRange 返回最差与均值。最差的那一份才是这台机器的真实战绩：只报告最新一份，
// 红方换回「清白身份」就能把看板刷绿，而这恰恰是伪装实验台最常做的事。
func surviveRange(values []float64) (*float64, *float64) {
	sum, worst := 0.0, values[0]
	for _, value := range values {
		sum += value
		if value < worst {
			worst = value
		}
	}
	mean := sum / float64(len(values))
	return &worst, &mean
}

// surviveSortRows 排序：先按 S 从低到高（最惨的最需要看），再按报告数降序。
// SliceStable 是有意的：两个键都相等时保留桶的首次出现顺序，输出才可逐字节比对。
func surviveSortRows(rows []surviveAsset) {
	sort.SliceStable(rows, func(i, j int) bool {
		left, right := rows[i].Latest.Survivability, rows[j].Latest.Survivability
		if left == nil || right == nil {
			return (left == nil) != (right == nil) && right == nil
		}
		if *left != *right {
			return *left < *right
		}
		return rows[i].Reports > rows[j].Reports
	})
}

// surviveFleetOf 是阶段 ③ + ④：舰队级结论与缺口并集。
//
// 顺序与拆分前一致：先立行数与缺口并集，再数盲测集行，再按报告计数，最后定最弱通道。
func surviveFleetOf(rows []surviveAsset, captures []assetSurviveCapture, blind map[string]bool) surviveFleet {
	fleet := surviveFleet{
		Version: adversarySurvivabilityVersion,
		Assets:  len(rows),
		Gaps:    missingChannelGaps(rows),
		Note: "S = 一致通道 / (一致 + 冲突)。未读与无参照的通道不进分母，单列为缺口。" +
			"盲测集计入行数但不计入平均——那是用来打分的，不是用来调规则的。",
	}
	for _, row := range rows {
		if row.BlindSet {
			fleet.BlindSetAssets++
		}
	}
	surviveCountReports(&fleet, captures, blind)
	fleet.WeakestChannel = weakestChannelOf(rows)
	return fleet
}

// surviveCountReports 计数按**报告**而不是按资产：一个资产下混着「清白样本」和
// 「伪装样本」时，按资产数会把两者折成一个数，红方只要多跑一份干净样本就能稀释战绩。
//
// 盲测集在这里剔除，而不是在上面计数之后再减：它既不该进报告数，也不该进平均。
func surviveCountReports(fleet *surviveFleet, captures []assetSurviveCapture, blind map[string]bool) {
	total, counted := 0.0, 0
	for _, capture := range captures {
		if blind[capture.AssetID] {
			continue
		}
		fleet.Reports++
		switch capture.Report.Status {
		case surviveVerdictDisguised:
			fleet.Disguised++
		case surviveVerdictConsistent:
			fleet.Consistent++
		default:
			fleet.Insufficient++
		}
		if capture.Report.Survivability != nil {
			total += *capture.Report.Survivability
			counted++
		}
	}
	if counted > 0 {
		value := total / float64(counted)
		fleet.AverageSurvivability = &value
	}
}

var blindSetLabels = map[string]bool{}

func sortedSet(set map[string]bool) []string {
	out := make([]string, 0, len(set))
	for key := range set {
		if strings.TrimSpace(key) != "" {
			out = append(out, key)
		}
	}
	sort.Strings(out)
	return out
}

func surviveVerdictText(report surviveReport, identities, coreSets int) string {
	switch report.Status {
	case surviveVerdictDisguised:
		return "伪装没守住：" + strconv.Itoa(report.Conflicts) + " 条独立通道与声明冲突（声明 " +
			strconv.Itoa(identities) + " 个身份，实测 " + strconv.Itoa(coreSets) + " 套核集）"
	case surviveVerdictConsistent:
		return "这一轮伪装在 " + strconv.Itoa(report.Evaluated) + " 条可判定通道上自洽；不能推出「是真的」"
	default:
		return "没有可判定通道：这台机器的读数为空或 SoC 未登记，先补采集再谈存活率"
	}
}

// missingChannelGaps 收齐所有行里「我们还没实现」的通道，去重后返回。这就是蓝方的待办清单。
func missingChannelGaps(rows []surviveAsset) []string {
	seen := map[string]bool{}
	for _, row := range rows {
		for _, gap := range row.Latest.Gaps {
			seen[gap] = true
		}
	}
	return sortedSet(seen)
}

// weakestChannelOf 找出冲突最多的通道。红方看这个知道往哪打，蓝方看这个知道哪里薄。
func weakestChannelOf(rows []surviveAsset) string {
	counts := map[string]int{}
	for _, row := range rows {
		for _, channel := range row.Latest.Channels {
			if channel.State == surviveConflict {
				counts[channel.Key]++
			}
		}
	}
	best, bestCount := "", 0
	for key, count := range counts {
		if count > bestCount || (count == bestCount && key < best) {
			best, bestCount = key, count
		}
	}
	return best
}
