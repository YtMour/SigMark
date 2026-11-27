package main

// 硬件簇（cluster）：设备信息库的第三层主键，指「同一台物理硬件」，而不是「同一个声明」。
//
// 为什么需要它：伪装采集的那台机器在库里留下了 41 份报告、几十个不同的机型声明（Pixel 6、
// Pixel 6 Pro、SM8550、GS201……），但它们全部来自**同一块主板**——核集是 Tensor G1、
// GPU 是 Mali-G78。按 asset 看是 1 台机器，按 identity 看是几十台，按 cluster 看还是 1 台。
// 只有 cluster 这一层能把「他说自己是谁」和「它实际是什么」分开记账。
//
// 这一层**不产生新结论**：它把既有结论（核集比对、GPU 家族、决定性项）按硬件归堆。
// 所以每一簇都能从一份报告独立算出，不依赖别的报告先入库——否则同一份报告在入库顺序
// 不同时会掉进不同的簇。

import (
	"sort"
	"strings"
)

// 簇的来源。两种来源永不合表：用真机采出来的画像去给「伪装目标」当基准，等于拿被告的
// 口供当证据。
const (
	// clusterReal：声明与实测同属一颗已登记 SoC，且没有任何决定性项。
	clusterReal = "real"
	// clusterForge：实测硬件与声明的 SoC 不是同一颗（含「声明未登记但实测命中登记表」），
	// 或有决定性项命中。这类样本描述的是改机手段，不是设备。
	clusterForge = "forge"
	// clusterUnknown：读数不足，既不能证明也不能否定。单独一档，因为把「没读到」记成
	// real 或 forge 都是替设备补一句我们没做过的判断。
	clusterUnknown = "unknown"
)

// 归到 unknown 的具体原因。运维需要知道该补采什么，而不是只看到「不明」。
const (
	// clusterDeferredNeverRead：连核集都没读到。
	clusterDeferredNeverRead = "never_read"
	// clusterDeferredPartial：读到了，但不是完整集合（截断，或与登记表不等）。
	clusterDeferredPartial = "partial_core_set"
	// clusterDeferredUnregistered：声明了 SoC，但登记表没有它，实测也没命中别的条目。
	clusterDeferredUnregistered = "unregistered"
)

// clusterKind 是一份报告对硬件簇的贡献。
//
// Key = `socKey|coreSet`。
//
// 三样东西刻意不在主键里：
//   - **核数**。/proc/cpuinfo 可能被截断，「读到 2 个大核」和「只有 2 个大核」长得一样，
//     把核数放进主键会让同一台设备因一次截断裂成两个簇。需要核数区分时（sdm710 的 2+6 与
//     sdm845 的 4+4）由声明 SoC 那一层承担。
//   - **origin**。origin 是「这份报告是谁给的」，不是「这是哪块主板」。同一块 Pixel 6 Pro
//     主板既产出真机报告，也产出改装报告；按 origin 拆簇会让同一块主板出现两行，而那正是
//     这一层要消灭的重复。origin 记在报告与簇的关系上，取真实画像时按它过滤。
//   - **GPU 家族**。这一条是 2026-11-28 实测出来的：同一个 asset（`1891f976`，一台真机）
//     的 41 份报告里，核集**始终**是 Tensor G1 的 {0xd44,0xd0b,0xd05}，而渲染器串给出了
//     8 种不同家族（adreno / immortalis-g715 / immortalis-g720 / mali-g610 / mali-g710 /
//     mali-g715 / mali-g78 / xclipse）。一块主板不可能有八种 GPU，所以 `runtime.glesRenderer`
//     在这批样本里**本身就是伪装的一部分**，它是自述串而不是测出来的量。
//     GPU 家族因此降级为簇上的观察值：同一簇报告出多种家族，恰恰是最干净的一条改装证据。
type clusterKind struct {
	Key      string
	Origin   string
	SocKey   string // 登记表 id；未登记时是声明原文的小写形式
	SocLabel string // 展示名
	CoreSet  string // 排序后的 part 列表，如 0xd05+0xd41+0xd44
	Gpu      string // 归一化家族，如 mali-g78；只作观察值，不作主键
	Deferred string // 为什么是 unknown；real/forge 时为空
}

// classifyCluster 从一份已归档报告算出它的硬件簇。参数与打分链路完全一致，
// 所以簇划分永远和「这份报告被判成什么」同源——不会出现「判定说是 A 芯片、聚类说是 B 芯片」。
func classifyCluster(parameters []Parameter, capturedAt int64) clusterKind {
	read := func(key string) string {
		for i := range parameters {
			// 键的拼接必须与 profileSignals 完全一致（group + "." + key）。两处拼法一旦
			// 不同，簇会读到空值，而空值看起来和「设备没回答」一模一样。
			if parameters[i].Group+"."+parameters[i].Key != key {
				continue
			}
			if parameters[i].Status != "AVAILABLE" || parameters[i].Value == nil {
				return ""
			}
			return strings.TrimSpace(*parameters[i].Value)
		}
		return ""
	}
	declaredID, profile, known := declaredSoc(read)
	declared := ""
	for _, key := range []string{"system.socModel", "system.boardPlatform", "cpu.hardware", "system.board"} {
		if value := strings.ToLower(read(key)); value != "" {
			declared = value
			break
		}
	}

	parts := coreParts(read("cpu.cpuParts"))
	gpu := gpuFamilyOf(read("runtime.glesRenderer"))

	score := buildDeviceScore(parameters, profileSignals(parameters), capturedAt)
	forge := false
	for _, cap := range score.Caps {
		if strings.HasPrefix(cap.Code, "DECISIVE_") {
			forge = true
			break
		}
	}

	socKey, socLabel, origin, deferred := declaredID, profile.label, clusterUnknown, ""
	switch {
	case forge:
		// 决定性项已经证明「声明不是这台机器」，所以簇必须挂在**实测**那一边。
		// 只挂未登记的声明是不够的：伪装语料里最常见的形状是「声明一颗已登记的大 SoC，
		// 实测却是 Tensor」——那时 declaredID 非空，若照抄声明就会把改装样本记到被冒充的
		// 那颗芯片名下，等于让伪装者给自己的簇投票。
		origin = clusterForge
		if id, ok := foreignCores("", parts); ok {
			socKey, socLabel = id, socProfiles[id].label+"（实测）"
		} else if !known {
			socKey, socLabel = declared, declared
		}
	case known:
		socKey, socLabel = declaredID, profile.label
		if len(parts) == 0 {
			deferred = clusterDeferredNeverRead
		} else if sameCoreSet(profile.cores, parts) {
			origin = clusterReal
		} else {
			deferred = clusterDeferredPartial
		}
	default:
		// 声明未登记。核集若恰好命中某个登记条目，这份样本就是改装样本；否则只是覆盖缺口。
		socKey, socLabel = declared, declared
		if socKey == "" {
			deferred = clusterDeferredNeverRead
		} else if id, ok := foreignCores("", parts); ok {
			origin = clusterForge
			socKey, socLabel = id, socProfiles[id].label+"（实测）"
		} else {
			deferred = clusterDeferredUnregistered
		}
	}
	if socLabel == "" {
		socLabel = socKey
	}

	coreSet := coreSetText(parts)
	if coreSet == "" {
		coreSet = "unread"
	}
	if gpu == "" {
		gpu = "unknown"
	}
	return clusterKind{
		Key:      socKey + "|" + coreSet,
		Origin:   origin,
		SocKey:   socKey,
		SocLabel: socLabel,
		CoreSet:  coreSet,
		Gpu:      gpu,
		Deferred: deferred,
	}
}

// sameCoreSet 是「恰好一样」，与硬件通道的判据同义：少一个 part 是截断，多一个 part 是别的芯片。
func sameCoreSet(expected, measured map[string]bool) bool {
	if len(expected) != len(measured) || len(expected) == 0 {
		return false
	}
	for part := range measured {
		if !expected[part] {
			return false
		}
	}
	return true
}

// coreSetText 把核集写成稳定字符串：排序后拼接，保证同一份读数永远得到同一个主键。
func coreSetText(parts map[string]bool) string {
	if len(parts) == 0 {
		return ""
	}
	list := make([]string, 0, len(parts))
	for part := range parts {
		list = append(list, part)
	}
	sort.Strings(list)
	return strings.Join(list, "+")
}

// gpuFamilyOf 归一化渲染器串。簇主键只需要「哪一家、哪个型号段」：
// `Mali-G78`、`Mali-G78 MP20`、`Mali-G78MC20` 是同一家族，写成三种格式不该分成三个簇。
// 品牌级 GPU（Adreno / Xclipse / PowerVR）只取品牌名，因为它们的型号段不带簇信息。
func gpuFamilyOf(renderer string) string {
	value := strings.ToLower(strings.TrimSpace(renderer))
	if value == "" {
		return ""
	}
	for _, family := range []string{"immortalis-g", "mali-g", "adreno", "xclipse", "powervr"} {
		index := strings.Index(value, family)
		if index < 0 {
			continue
		}
		if family == "adreno" || family == "powervr" || family == "xclipse" {
			return family
		}
		// 型号段只取紧跟的那串数字：`Mali-G78MC20` 与 `Mali-G78 MP20` 是同一簇，
		// 而 `Mali-G710` 与 `Mali-G78` 不是。多吃的字母会把两个不同型号拼成一个簇。
		rest := value[index+len(family):]
		end := 0
		for end < len(rest) && rest[end] >= '0' && rest[end] <= '9' {
			end++
		}
		return family + rest[:end]
	}
	return "other"
}
