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
	// overlaySamples 是这份资产里 build.overlaySoc 出过结论（agree/conflict）的样本数。
	// G7 的双样本阈值拿它比：不足两份，overlay 的结论在行层降为 pending-retest。
	overlaySamples int
	// overlayTokens 是出过结论的样本各自读到的构建产物代号集合。
	// 双样本阈值只保证「两份样本」，不保证「同一颗芯片」——集合大于一就是
	// 两份样本各说各的代号，洗白形状（波3 红队边界）在行层注记出来。
	overlayTokens map[string]bool
	// rootFingerprints 是这台资产历份报告证明链的链根指纹集合。链根是硬件身份
	// （叶证书每次采集现签，根按置备稳定），跨资产的交叉检查读它：同一个指纹
	// 出现在两个资产名下 = 同一块硬件在演两个角色。集合大于一 = 资产内根漂移
	// （重新置备或换过硬件）。
	rootFingerprints map[string]bool
}

// surviveAggregate 把报告折成资产行。纯函数，测试直接喂数据。
//
// 现在它只做编排：四步各是一个阶段函数，调用顺序与拆分前的语句顺序一致。
//
// blind 是**结构体而不是 map**：见 surviveBlindSet 的注释——只传 map 时，
// 「清单读失败」与「清单是空的」在下游长得一模一样，纪律就只能靠注释守。
func surviveAggregate(captures []assetSurviveCapture, blind surviveBlindSet) ([]surviveAsset, surviveFleet) {
	buckets, order := surviveBuckets(captures)     // ① 收集：每份采集 → 资产桶
	fleetRoots, models := surviveFleetRoots(buckets) // ①·半：链根 → 资产集合 + 资产 → 机型文案
	rows := surviveRows(buckets, order, blind, fleetRoots, models) // ② 判定：桶 → 行（并集 + 最新 + 排序）
	fleet := surviveFleetOf(rows, captures, blind) // ③④ 结论：舰队计数 + 缺口并集
	return rows, fleet
}

// surviveFleetRoots 是链根交叉检查的舰队半边：指纹 → 出过这个指纹的资产集合，
// 外加资产 → 机型文案（冲突注记里要点名「另一副面具长什么样」）。
func surviveFleetRoots(buckets map[string]*surviveBucket) (map[string]map[string]bool, map[string]string) {
	fleetRoots := map[string]map[string]bool{}
	models := map[string]string{}
	for assetID, item := range buckets {
		for root := range item.rootFingerprints {
			if fleetRoots[root] == nil {
				fleetRoots[root] = map[string]bool{}
			}
			fleetRoots[root][assetID] = true
		}
		identity := strings.TrimSpace(item.latest.Model) + " " + strings.TrimSpace(item.latest.Device)
		models[assetID] = strings.TrimSpace(identity)
	}
	return fleetRoots, models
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
			item = &surviveBucket{identities: map[string]bool{}, coreSets: map[string]bool{},
				overlayTokens: map[string]bool{}, rootFingerprints: map[string]bool{}}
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
	if capture.Report.RootFingerprint != "" {
		item.rootFingerprints[capture.Report.RootFingerprint] = true
	}
	if capture.Report.Survivability != nil {
		item.values = append(item.values, *capture.Report.Survivability)
	}
	if capture.Report.Status == surviveVerdictDisguised {
		item.disguised++
	}
	for _, channel := range capture.Report.Channels {
		if channel.Key == overlaySocChannelKey &&
			(channel.State == surviveAgree || channel.State == surviveConflict) {
			item.overlaySamples++
			if token := overlayTokenFromVerdictChannel(channel); token != "" {
				item.overlayTokens[token] = true
			}
			break
		}
	}
	if item.latestAt.IsZero() || capture.CapturedAt.After(item.latestAt) {
		item.latestAt = capture.CapturedAt
		item.latest = capture.Report
	}
}

// surviveRows 是阶段 ②：桶 → 行，然后排序。
func surviveRows(buckets map[string]*surviveBucket, order []string, blind surviveBlindSet,
	fleetRoots map[string]map[string]bool, models map[string]string) []surviveAsset {
	rows := make([]surviveAsset, 0, len(buckets))
	for _, assetID := range order {
		rows = append(rows, surviveRowOf(assetID, buckets[assetID], blind.excludes(assetID), fleetRoots, models))
	}
	surviveSortRows(rows)
	return rows
}

// surviveRowOf 把一台机器的桶折成一行：身份与核集**取并集**（历史折叠），
// 结论与 S 取「最新一份」——红方每改一次，看板要动。
func surviveRowOf(assetID string, item *surviveBucket, blind bool,
	fleetRoots map[string]map[string]bool, models map[string]string) surviveAsset {
	// G7 改写发生在建行之前：VerdictText 与 S 都要读改写后的通道表，
	// 否则行上会出现「pending-retest 的通道却还计在分母里」的自相矛盾行。
	latest := item.latest
	overlayPendingRetest(&latest, item)
	overlayTokenSpreadNote(&latest, item)
	// R5·L2：链根是硬件身份证。跨资产共享 → conflict；只注记不升格的形状在
	// rootCrossAssetRewrite 里分开说。同样发生在建行之前，分母才跟得上状态。
	rootCrossAssetRewrite(&latest, item, fleetRoots, models, assetID)
	row := surviveAsset{
		AssetID:     assetID,
		Reports:     item.reports,
		Disguised:   item.disguised,
		Identities:  sortedSet(item.identities),
		CoreSets:    sortedSet(item.coreSets),
		Latest:      latest,
		BlindSet:    blind,
		VerdictText: surviveVerdictText(latest, len(item.identities), len(item.coreSets)),
	}
	if len(item.values) > 0 {
		row.Worst, row.Mean = surviveRange(item.values)
	}
	if !item.latestAt.IsZero() {
		row.LastCapture = item.latestAt.UTC().Format(time.RFC3339)
	}
	return row
}

// overlayPendingRetest 是 G7 的双样本改写：同资产 overlay 样本不足两份时，
// 最新行里 build.overlaySoc 的 agree/conflict 降为 pending-retest。
//
// rro 判定在部分 ROM 上不稳定，单样本结论会翻——没复测过的翻面不该背结论。
// 三条口径一起动，少一条就是一行自相矛盾：
//
//   - 状态降档；判词尾巴写清「样本 N/2」，读的人知道差什么；
//   - 分母重算（S / evaluated / agree / conflicts）：pending 不进分母，
//     否则是一个贴在还计着它的数字上的标签；
//   - 缺口单列一行：pending 不是「没这条通道」，是「有通道、等第二份样本」。
//
// 没出过结论的样本（unread/no-reference）不算样本：读不到 overlay 的报告
// 本来就没投过票，不该把阈值垫高。
func overlayPendingRetest(report *surviveReport, item *surviveBucket) {
	// 先拷切片再写：report 是桶 latest 的结构体拷贝，Channels 与 Gaps 的后备数组
	// 仍与 capture 共享——今天一个桶只出一行、一次请求只聚合一遍，写共享数组碰巧
	// 无害；但「碰巧」不是结构，下一次有人缓存 captures 再聚合就会写穿。
	report.Channels = append([]surviveChannel(nil), report.Channels...)
	report.Gaps = append([]string(nil), report.Gaps...)
	if item.overlaySamples >= 2 {
		return
	}
	found := false
	for i, channel := range report.Channels {
		if channel.Key == overlaySocChannelKey &&
			(channel.State == surviveAgree || channel.State == surviveConflict) {
			channel.State = survivePendingRetest
			channel.Detail = channel.Detail + "；同资产 overlay 样本 " +
				strconv.Itoa(item.overlaySamples) + "/2：rro 判定在部分 ROM 上不稳定，" +
				"单样本不出结论，记待复测（不进分母）"
			report.Channels[i] = channel
			found = true
		}
	}
	if !found {
		return
	}
	agree, evaluated := 0, 0
	for _, channel := range report.Channels {
		switch channel.State {
		case surviveAgree:
			agree++
			evaluated++
		case surviveConflict:
			evaluated++
		}
	}
	report.Agree = agree
	report.Evaluated = evaluated
	report.Conflicts = evaluated - agree
	if evaluated == 0 {
		report.Survivability = nil
	} else {
		value := float64(agree) / float64(evaluated)
		report.Survivability = &value
	}
	report.Gaps = append(report.Gaps, overlaySocChannelKey+
		"：待复测（overlay 样本 "+strconv.Itoa(item.overlaySamples)+"/2）")
}

// overlayTokenSpreadNote 是波3 红队边界的软件侧：双样本阈值满足之后，
// 两份样本若各读到一个不同的构建产物代号，就把分歧注记写进行层判词。
//
// 它防的形状：红方在两次采集之间翻 overlay，让两份样本「都 conflict」——
// 阈值满足了，结论也成立了，但两份 conflict 说的不是同一颗芯片，
// 看上去像「机器换了」而不是「ROM 换了」。阈值分不出这两种，Token 集合分得出。
// 注记不改状态、不进分母：它是给读的人的线索，不是第二种判定。
func overlayTokenSpreadNote(report *surviveReport, item *surviveBucket) {
	if item.overlaySamples < 2 || len(item.overlayTokens) < 2 {
		return
	}
	tokens := sortedSet(item.overlayTokens)
	if len(tokens) < 2 {
		return
	}
	note := "；两份样本的 overlay 代号不一致（" + strings.Join(tokens, " / ") +
		"）：双样本阈值只保证两份样本，不保证同一颗芯片——看着像机器换了，其实是代号在换"
	for i, channel := range report.Channels {
		if channel.Key == overlaySocChannelKey &&
			(channel.State == surviveAgree || channel.State == surviveConflict) {
			channel.Detail = channel.Detail + note
			report.Channels[i] = channel
		}
	}
}

// rootCrossAssetRewrite 是链根交叉检查的跨资产半边（R5·L2）。
//
// ## 为什么链根是硬件身份证
//
// 证明链的叶证书每次采集都现签（13 条活体链 md5 全不同，含同一台机器的多份），
// 链 md5 当设备身份天然失效；但**根证书按置备稳定**——O=TEE 中间证书的 CN 或
// SERIALNUMBER 根是设备 TEE 密钥，硬件绑定、不可伪造。2026-12-18 的取证：
// dm1q（916f5143）与真 OP10Pro 报告（33882861 等）共享设备根 fab2f4ed…，
// oriole 诚实报告（5a03dfbc）与 OP10Pro 报告（e57ef97e 等）共享根 f92009e8…，
// 相隔 6 秒的两份报告说的是同一块硬件的两副面具。
//
// ## 四种形状，三条纪律
//
//   - 链已验签 + 根与 ≥2 个资产共享 → **conflict**（同一块硬件在演第二个角色），
//     分母重算（agree-1/conflicts+1）；
//   - 链已验签 + 根唯一 → 不动（保持 agree）；
//   - 最新报告无链、历史根跨资产 → **只注记不升格**：缺证据不冒充冲突，
//     与 overlay「unread 样本不垫高阈值」同族；
//   - 资产内多根 → **注记**（重新置备或换过硬件，根不再是单一硬件身份）。
//
// 没有缺口行：pending-retest 是「缺样本」，根冲突是「样本说了话」——
// 前者要缺口占位，后者不占。
func rootCrossAssetRewrite(report *surviveReport, item *surviveBucket,
	fleetRoots map[string]map[string]bool, models map[string]string, assetID string) {
	report.Channels = append([]surviveChannel(nil), report.Channels...)
	idx := -1
	for i, channel := range report.Channels {
		if channel.Key == teeAttestationChannelKey {
			idx = i
			break
		}
	}
	if idx < 0 {
		return
	}
	roots := sortedSet(item.rootFingerprints)
	sharedRoots := make([]string, 0, len(roots))
	for _, root := range roots {
		if len(fleetRoots[root]) >= 2 {
			sharedRoots = append(sharedRoots, root)
		}
	}
	shared := map[string]bool{}
	for _, root := range sharedRoots {
		shared[root] = true
	}
	channel := report.Channels[idx]
	// 资产内多根注记：翻不翻 conflict 都要说——8f2ff9ec 历史上换过三把设备根
	// （fab2f4ed → 08e4e25e → 912c3f51），翻 conflict 的同时也该看见「根在漂」。
	driftNote := ""
	if len(roots) >= 2 {
		driftNote = "；资产内链根 " + strconv.Itoa(len(roots)) +
			" 个：重新置备或换过硬件，链根不再是单一硬件身份"
	}
	// 升格：最新这份的链验过，且它的根在别的资产名下也出现过。
	if channel.State == surviveAgree && report.RootFingerprint != "" && shared[report.RootFingerprint] {
		others := make([]string, 0, 2)
		for other := range fleetRoots[report.RootFingerprint] {
			if other != assetID {
				if model := models[other]; model != "" {
					others = append(others, other[:8]+"（"+model+"）")
				} else {
					others = append(others, other[:8])
				}
			}
		}
		channel.State = surviveConflict
		channel.Detail += "；链根是硬件身份证：" + report.RootFingerprint +
			" 同时出现在资产 " + strings.Join(others, "、") +
			"——叶证书每次采集现签，根按置备稳定；同一个根 = 同一块硬件在演第二个角色" +
			driftNote
		report.Channels[idx] = channel
		agree, evaluated := 0, 0
		for _, c := range report.Channels {
			switch c.State {
			case surviveAgree:
				agree++
				evaluated++
			case surviveConflict:
				evaluated++
			}
		}
		report.Agree = agree
		report.Evaluated = evaluated
		report.Conflicts = evaluated - agree
		if evaluated == 0 {
			report.Survivability = nil
		} else {
			value := float64(agree) / float64(evaluated)
			report.Survivability = &value
		}
		return
	}
	// 只注记的两种形状：历史根跨资产（最新报告没链来证明它）、资产内多根。
	notes := make([]string, 0, 2)
	if channel.State != surviveAgree && len(sharedRoots) > 0 {
		notes = append(notes, "历史链根 "+strings.Join(sharedRoots, "/")+
			" 也出现在其它资产名下——这台资产是同一块硬件，只是最新报告没带链来证明它")
	}
	if driftNote != "" {
		notes = append(notes, strings.TrimSpace(driftNote))
	}
	if len(notes) > 0 {
		channel.Detail = strings.TrimSpace(channel.Detail + "；" + strings.Join(notes, "；"))
		report.Channels[idx] = channel
	}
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
// 唯一新增的是 **blindSetStatus**：读失败时把 note 改口，并立一个字段说明这一版的数字
// 不能与前几轮对比。改的是「这句话什么时候能说」，不是计数口径。
func surviveFleetOf(rows []surviveAsset, captures []assetSurviveCapture, blind surviveBlindSet) surviveFleet {
	fleet := surviveFleet{
		Version:        adversarySurvivabilityVersion,
		RuleVersion:    survivabilityRuleVersion,
		Assets:         len(rows),
		Gaps:           missingChannelGaps(rows),
		BlindSetStatus: surviveBlindSetExcluded,
		Note: "S = 一致通道 / (一致 + 冲突)。未读与无参照的通道不进分母，单列为缺口。" +
			"盲测集照常显示成资产行，但不进报告计数、也不计入平均——那是用来打分的，不是用来调规则的。",
	}
	if blind.Err != nil {
		// 清单没读到 → Excluded 是空的 → 下面每一份保留样本都会被算进计数与平均。
		// 那不是「没有保留样本」，是「我们不知道哪些是保留样本」。
		fleet.BlindSetStatus = surviveBlindSetUnavailable
		fleet.Note = "S = 一致通道 / (一致 + 冲突)。未读与无参照的通道不进分母，单列为缺口。" +
			"**盲测集清单这次没读到**：这一版的报告计数与平均 S 把保留样本也算了进去，" +
			"不能与前几轮对比，也不能拿它给规则打分。原因见服务端日志（adversary blind set query failed）。"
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

// surviveUnreadableReports 把「读不懂的 body」写进回执。
//
// 一条通道读失败被当成「没有这条通道」是这个仓库最典型的「数据错误」来源；同一形状的
// 另一处就在这里：`json.Unmarshal` 失败的报告被 `continue` 掉，于是它既不进分母、
// 也不进任何说明。这里补的不是一个数字，而是让读者能分开两件事——
// **「这台机器没有这份报告」与「有这份报告，我们没读懂」**。
func surviveUnreadableReports(fleet surviveFleet, unreadable int) surviveFleet {
	if unreadable <= 0 {
		return fleet
	}
	fleet.UnreadableReports = unreadable
	// 分母在前（2026-12-15，§2297 第 3 处）：S、平均 S、最弱通道都已经写进 Note，
	// 读不懂的报告数若是**追加**在末尾，数字先读、前提最后读——形状最像 H16。
	// 改成打头：先说「N 份没进这张表」，再读后面的公式与计数。
	fleet.Note = "先说分母：" + strconv.Itoa(unreadable) +
		" 份报告的 body 读不懂、没进这张表——它们不是「没有采集」，是「我们没读懂」。" + fleet.Note
	return fleet
}

// surviveCountReports 计数按**报告**而不是按资产：一个资产下混着「清白样本」和
// 「伪装样本」时，按资产数会把两者折成一个数，红方只要多跑一份干净样本就能稀释战绩。
//
// 盲测集在这里剔除，而不是在上面计数之后再减：它既不该进报告数，也不该进平均。
//
// 剔除判据只认 surviveBlindSet.excludes 一处：读失败时它是「一律不剔除」，
// 而这件事由 surviveFleet.BlindSetStatus 明说，不靠这个函数自己猜。
func surviveCountReports(fleet *surviveFleet, captures []assetSurviveCapture, blind surviveBlindSet) {
	total, counted := 0.0, 0
	for _, capture := range captures {
		if blind.excludes(capture.AssetID) {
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
