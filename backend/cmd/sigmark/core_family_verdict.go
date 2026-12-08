package main

// 核集家族的组装与判定：把「攒到的计数」变成一句人话。
//
// 拆分（file 拆分说明）：这里**只**决定 verdict 与文案，不碰归组、不碰排序权重——
// 族的划分与先后全在 core_family.go 里。这样改文案的人不可能顺手改掉排序，
// 改排序的人也不会因为文案比较长而不敢动比较器。
//
// 判定的三段各自成函数：算明细（assembleCoreFamily 的两处排序）→ 分讲得通/讲不通
// （classifySocs）→ 出结论（coreFamilyVerdict）。中间那步必须独立，因为它是
// 「核集相同不等于造假」这条修正唯一的落地点。

import (
	"fmt"
	"sort"
	"strings"
)

// 结论码与口径说明都是「对外说出来的东西」，所以和文案住在同一个文件里：
// 改判定的人一定会看见它们，不会出现「代码改了，口径说明没跟上」。
const (
	familyConsistent  = "consistent"     // 一个资产、一个声明
	familySharedFleet = "shared-fleet"   // 多资产、同一声明：同型号舰队（正常）
	familySharedParts = "shared-cores"   // 多声明，但都是共用同一批 ARM part 的芯片（正常）
	familySocDrift    = "soc-drift"      // 有声明在核集上讲不通（单资产）
	familyCampaign    = "spoof-campaign" // 有声明讲不通，且跨资产
)

// coreFamilyNote 是响应的口径说明。它和结论一起构成对外契约，所以独立成常量：
// 以后动文案的人改的是变量名之外的地方，这条口径不会在一次编辑里被顺手改掉半个字。
const coreFamilyNote = "按实测核集分组；声明侧只用来回答两件事：「同一个核集被说成了几种芯片」，" +
	"以及「这些说法在核集上讲不讲得通」。ARM core part id（如 0x802/0x803 = A75/A55）" +
	"会被多颗芯片共用，所以「核集相同」本身不是造假证据；只有「声明的芯片长不出这些 part」才是。"

// noDeclarationNote 追加在「声明一致」类结论后面：没有任何声明时，「一致」是假命题，
// 读者会把它读成「我们确认过」，所以必须当场注掉。
const noDeclarationNote = "（没有任何一份报告声明过 SoC，所以「声明一致」这句话在这里无意义。）"

// assembleCoreFamily 把一族的累计值摊成对外结构。
// 两处排序（资产、声明）是输出稳定的另一半：一个资产两个声明时，先看谁就决定读者先读哪句。
func assembleCoreFamily(fingerprint string, entry *coreFamilyAccumulator,
	profileCores func(string) (map[string]bool, bool)) coreFamily {

	assets := sortedCoreFamilyAssets(entry.assets)
	socs := sortedCoreFamilySocs(entry.socs)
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
	family.Verdict, family.VerdictText = coreFamilyVerdict(entry.coreSet, len(assets), socs, foreign)
	if len(socs) == 0 {
		family.VerdictText += noDeclarationNote
	}
	return family
}

// sortedCoreFamilyAssets 按报告数降序、资产号升序摊平资产明细（同分靠资产号，输出才稳定）。
func sortedCoreFamilyAssets(assets map[string]*coreFamilyAsset) []coreFamilyAsset {
	sorted := make([]coreFamilyAsset, 0, len(assets))
	for _, asset := range assets {
		sorted = append(sorted, *asset)
	}
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].Reports != sorted[j].Reports {
			return sorted[i].Reports > sorted[j].Reports
		}
		return sorted[i].AssetID < sorted[j].AssetID
	})
	return sorted
}

// sortedCoreFamilySocs 给出字典序的声明列表：结论文案里引用它，顺序必须是确定的。
func sortedCoreFamilySocs(socs map[string]bool) []string {
	sorted := make([]string, 0, len(socs))
	for soc := range socs {
		sorted = append(sorted, soc)
	}
	sort.Strings(sorted)
	return sorted
}

// coreFamilyVerdict 是判定表本体：五种结论与它们的文案。
//
// 顺序即优先级——「讲不通」永远压过「跨资产」，因为前者的证据强度更高；
// 这个顺序改了，接口对外的结论就会整体偏移，所以它单独一个函数、只读参数。
func coreFamilyVerdict(coreSet string, assetCount int, socs, foreign []string) (verdict, text string) {
	switch {
	case len(foreign) > 0 && assetCount > 1:
		return familyCampaign, fmt.Sprintf(
			"同一套核集（%s）出现在 %d 个资产编号下；其中 %s 讲不通——这些芯片的核集里没有这台机器实测到的 part。一台设备的核集是固定的，所以要么采集端把同一台机器重复建了资产，要么这是一批共用同一套伪装的报告被换着机型灌进来。先核对这几个资产编号是不是同一台机器。",
			coreSet, assetCount, strings.Join(foreign, " / "))
	case len(foreign) > 0:
		return familySocDrift, fmt.Sprintf(
			"同一套核集（%s）始终归在同一个资产下，但期间声明过讲不通的芯片：%s——这些芯片长不出实测到的 part。硬件没动、说法在变；处置方式与资产漂移一致，按时间顺序核对什么时候开始变的。",
			coreSet, strings.Join(foreign, " / "))
	case assetCount > 1 && len(socs) > 1:
		return familySharedParts, fmt.Sprintf(
			"同一套核集（%s）出现在 %d 个资产编号下，声明过 %d 种芯片（%s），但这些芯片的核集里都有这台机器实测到的 part：它们本来就会长得一样。这是共用 ARM core part 造成的正常重叠，不是异常。",
			coreSet, assetCount, len(socs), strings.Join(socs, " / "))
	case assetCount > 1:
		return familySharedFleet, fmt.Sprintf(
			"同一套核集（%s）出现在 %d 个资产编号下，声明一致（%s）：这是同型号舰队的正常形态，不是异常。只有当你把「一台机器」和「一个资产编号」当成一回事时，它才值得处理（那属于资产合并的事）。",
			coreSet, assetCount, strings.Join(socs, " / "))
	default:
		return familyConsistent, fmt.Sprintf(
			"同一套核集（%s）只对应一份资产、一种声明（%s）：没有跨资产的迹象。这不证明机器诚实，只说明它在核集这一维上没有矛盾。",
			coreSet, strings.Join(socs, " / "))
	}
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
