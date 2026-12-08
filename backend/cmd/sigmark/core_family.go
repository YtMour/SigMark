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
//
// 拆分（file 拆分说明）：本文件只做「观测 → 族累计 → 排序键」这一半。
// 一半是纯计数、一半是权重（排序比较器），它们决定族的划分与先后——**这部分一个字不许动**，
// 所以单独成文件，和文案、读库代码隔开；动文案的人不会顺手碰到权重。

import (
	"sort"
	"strings"
)

const coreFamilyVersion = "core-families/1"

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

// coreFamilyAccumulator 是「一个实测核集到目前为止攒到的东西」。
// 它刻意只存计数与集合，不存任何结论：结论要在整批观测进来之后才能算。
type coreFamilyAccumulator struct {
	coreSet string
	parts   map[string]bool
	assets  map[string]*coreFamilyAsset
	socs    map[string]bool
	reports int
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
//
// 三个阶段各自成函数，是为了让「归组」「排序」「组装」可以分别被读：
//
//	收集  collectCoreFamilies —— 同一指纹累加报告数/资产/声明集合
//	排序  orderedCoreFamilyKeys —— 唯一决定输出顺序的地方（权重在这里）
//	组装  assembleCoreFamily（core_family_verdict.go）—— 只产生结论与文案
func buildCoreFamiliesWith(observations []coreFamilyObservation,
	profileCores func(string) (map[string]bool, bool)) coreFamilyReport {

	families := collectCoreFamilies(observations)
	report := coreFamilyReport{
		Version: coreFamilyVersion,
		Sampled: len(observations),
		Note:    coreFamilyNote,
	}
	for _, fingerprint := range orderedCoreFamilyKeys(families, profileCores) {
		report.Families = append(report.Families,
			assembleCoreFamily(fingerprint, families[fingerprint], profileCores))
	}
	return report
}

func newCoreFamilyAccumulator(observation coreFamilyObservation) *coreFamilyAccumulator {
	return &coreFamilyAccumulator{
		coreSet: observation.CoreSet,
		parts:   driftCoreTokens(observation.CoreSet),
		assets:  make(map[string]*coreFamilyAsset, 2),
		socs:    make(map[string]bool, 2),
	}
}

// add 把一份观测并进族。顺序敏感的两处（机型/声明的「最后被看到」语义）都在这里，
// 所以它和收集循环绑在一起，不许被别处复用。
func (accumulator *coreFamilyAccumulator) add(observation coreFamilyObservation) {
	accumulator.reports++
	asset := accumulator.assets[observation.AssetID]
	if asset == nil {
		asset = &coreFamilyAsset{AssetID: observation.AssetID}
		accumulator.assets[observation.AssetID] = asset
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
		accumulator.socs[strings.ToLower(soc)] = true
	}
}

// collectCoreFamilies 只负责归组，不做任何判断。
//
// 读不到核集的报告不进家族：一个「空核集家族」会把几十份无关报告捆成一组，
// 让真正的同核集证据淹没在里面。
func collectCoreFamilies(observations []coreFamilyObservation) map[string]*coreFamilyAccumulator {
	families := make(map[string]*coreFamilyAccumulator, 8)
	for _, observation := range observations {
		if observation.Fingerprint == "" {
			continue
		}
		entry := families[observation.Fingerprint]
		if entry == nil {
			entry = newCoreFamilyAccumulator(observation)
			families[observation.Fingerprint] = entry
		}
		entry.add(observation)
	}
	return families
}

// orderedCoreFamilyKeys 是**唯一**决定家族先后顺序的地方：
// 最可疑的排前面——讲不通的声明数 > 资产数 > 声明数。同分按指纹字典序，保证输出稳定。
//
// 注意 foreignCount 在比较器里被调用了四次：这是原有写法，改它属于改权重，
// 拆分时原样保留（它仍是纯函数，只是重复计算）。
func orderedCoreFamilyKeys(families map[string]*coreFamilyAccumulator,
	profileCores func(string) (map[string]bool, bool)) []string {

	keys := make([]string, 0, len(families))
	for fingerprint := range families {
		keys = append(keys, fingerprint)
	}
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
	return keys
}
