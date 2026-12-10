package main

import (
	"fmt"
	"sort"
	"strings"
)

// 真伪轴第 1 对的私有登记表：机型名 / 出厂代号 → 允许的 SoC 集合。
//
// ## 为什么必须私有（H5）
//
// 这一对问的是「system.model / system.device 这两个人类可读的名字指向哪颗硅」。而
// declaredSoc 解析的是 `system.socModel / system.boardPlatform / cpu.hardware /
// system.board` 这四条 **SoC 声明**通道，只查 socProfiles（`gs101` 这类 SoC id）与
// socAliases（`Tensor G1` 这类营销名）。手机型号（Pixel 6 / NE2213）与出厂代号
// （oriole / lemonadep）都不在其中，于是 declared.known 恒为 false：真实语料上
// 这一对 75/75 unknown，而三个输入键全都 AVAILABLE——不是没读到，是判据认不出。
//
// 把型号塞进 socAliases 是**错误**的修法，不是省事的修法：declaredSoc 还查
// `system.board` 与 `cpu.hardware`，而快照里 `cpu.hardware` 有 12 份本身就是代号。
// 混进共享表会让 capacity / CMA / GPU 三对同时换基准，band 与 value 跟着动；而 H5
// 只该影响 authenticity 块。所以这张表只服务第 1 对，别处一律不读。
//
// ## 为什么是集合而不是单值
//
// 同一型号在不同地区/运营商真的可能换 SoC（同一代的三星旗舰就是现成的例子）。
// 表里现在每条都只有一颗，但类型保留集合：判定时先取型号侧与代号侧的交集，交集为
// 空 = 两个声明互相矛盾；交集非空 = 实测核集必须精确等于交集里的某一颗。
//
// ## 两档证据
//
//   - verified：我们自己的真机/自有采集核过（Pixel 6、MI 8）；
//   - public：公开规格。hardware_facts_profile.go 的 2026-11-28 注释写明了来源：
//     型号名取自规格表，part 号取自采集。
//
// TestModelCoresTableStaysSmallAndSourced 卡住「不超过 modelCoresTableLimit 条键」
// 「至少一条 verified」「每条 SoC 都已登记且有核集」，避免这张表在没有复核的情况下长大。
type modelCoresFamily struct {
	// socs 是允许的 SoC id（小写，必须在 socProfiles 里）。多值 = 地区版/运营商版换 SoC。
	socs []string
	// modelCoresEvidenceVerified 或 modelCoresEvidencePublic。
	evidence string
}

const (
	modelCoresEvidenceVerified = "verified"
	modelCoresEvidencePublic   = "public"
	// modelCoresTableLimit 与 modelCodenameExpectations 的 12 条同口径。当前 12 个键来自
	// 9 条登记：Pixel 6 与 oriole、MI 8 与 dipper、M2011K2C 与 lemonadep 这三组各占两个键
	// （最后一组是两颗同硅机型，不是一个型号的代号），其余六条各一个键。
	// 到顶就停下——加一条之前必须先在测试里承认它是什么档的证据。
	modelCoresTableLimit = 12
)

// modelCoresExpectations 是第 1 对唯一的型号/代号登记表。
var modelCoresExpectations = map[string]modelCoresFamily{
	// Pixel 6（我们自己的原版机，实测 model=Pixel 6 / device=oriole）→ gs101。
	// model_codenames.go 里同一条也是 verified：那台机器零扣分。
	"pixel 6": {socs: []string{"gs101"}, evidence: modelCoresEvidenceVerified},
	"oriole":  {socs: []string{"gs101"}, evidence: modelCoresEvidenceVerified},
	// MI 8（2026-11-26 自有采集，kernel 4.9，核集 0x802×4 / 0x803×4）→ sdm845。
	"mi 8":   {socs: []string{"sdm845"}, evidence: modelCoresEvidenceVerified},
	"dipper": {socs: []string{"sdm845"}, evidence: modelCoresEvidenceVerified},
	// 以下来自 hardware_facts_profile.go 2026-11-28 注释里的「报告 id 前缀 → 声明型号」
	// 对照：sm8350 ← M2011K2C（Xiaomi 11），sm8475 ← 2206122SC（Xiaomi 12S Pro），
	// mt6833 ← 2312DRAABC（Redmi Note 13 5G），sm4450 ← 23076RA4BC（Redmi Note 12R），
	// sdm710 ← MI 9 SE，sdm660 ← vivo X21A。型号名取自规格表，按 public 档登记。
	//
	// lemonadep 是 LE2123 / 一加 9 Pro 的代号，Snapdragon 888（sm8350）——与 M2011K2C
	// 同一颗硅、不同机型；这张表只回答「名字指向哪颗硅」，不回答「名字是谁」。
	"m2011k2c":   {socs: []string{"sm8350"}, evidence: modelCoresEvidencePublic},
	"lemonadep":  {socs: []string{"sm8350"}, evidence: modelCoresEvidencePublic},
	"2206122sc":  {socs: []string{"sm8475"}, evidence: modelCoresEvidencePublic},
	"2312draabc": {socs: []string{"mt6833"}, evidence: modelCoresEvidencePublic},
	"23076ra4bc": {socs: []string{"sm4450"}, evidence: modelCoresEvidencePublic},
	"mi 9 se":    {socs: []string{"sdm710"}, evidence: modelCoresEvidencePublic},
	"vivo x21a":  {socs: []string{"sdm660"}, evidence: modelCoresEvidencePublic},
	// NE2213 = 一加 10 Pro，SM8450。它的出厂代号是 ovaltine（model_codenames.go 已登记），
	// 而 lemonadep 属于 LE2123 / 一加 9 Pro（SM8350）。这里**刻意不给 NE2213 配代号**：
	// 一旦配上 lemonadep，20 份「NE2213 却报 lemonadep」的报告会从「两颗不同的硅」
	// 变成一致，这条 pair 就又瞎了。
	"ne2213": {socs: []string{"sm8450"}, evidence: modelCoresEvidencePublic},
}

// modelCoresSide 是一侧声明（system.model 或 system.device）的解析结果。
// known=false 且 raw 非空 = 未登记：那是登记缺口，不是「没读到」。
type modelCoresSide struct {
	key   string
	raw   string
	socs  []string
	known bool
}

// phrase 把一侧写成句子片段。
func (s modelCoresSide) phrase() string {
	if s.raw == "" {
		return s.key + " 没有声明值"
	}
	return s.key + "=" + s.raw
}

// unregisteredPhrase 用于「另一侧没参与比对」的句子：缺值与未登记是两件事。
func (s modelCoresSide) unregisteredPhrase() string {
	if s.raw == "" {
		return s.key + " 没有声明值"
	}
	return s.key + "=" + s.raw + " 未登记"
}

// readModelCoresSide 只查 modelCoresExpectations，**不**回落到 socProfiles / socAliases：
// 这一对的输入是机型名与代号，回落到 SoC 表会把 H5 的老毛病带回来（把型号当 SoC 查）。
func readModelCoresSide(get func(string) string, key string) modelCoresSide {
	side := modelCoresSide{key: key}
	raw := strings.TrimSpace(get(key))
	if raw == "" {
		return side
	}
	side.raw = raw
	family, ok := modelCoresExpectations[identityComparableForm(raw)]
	if !ok {
		return side
	}
	side.known = true
	side.socs = append([]string(nil), family.socs...)
	sort.Strings(side.socs)
	return side
}

// modelCoresPair 判第 1 对。解析规则（这一对私有，不复用 coresPair / declaredSoc）：
//
//   - model 与 device 各自查表，查不到的一侧记「未登记」；
//   - 两侧都登记：交集为空 → conflict（机型与代号指向两颗不同的硅）；交集非空 →
//     实测核集必须精确等于交集里的某一颗，否则 conflict；
//   - 只有一侧登记：核集与那一侧比对；
//   - 两侧都没登记：unknown，并说明是「不在型号/代号映射表里」的登记缺口。
//
// 与 coresPair 的差别是刻意的：coresPair 把「真子集」记 unknown（/proc/cpuinfo 可能
// 截断），这一对要求核集**精确等于**登记核集，否则 conflict——型号表登记的是整机型号，
// 不是靠核集去猜 SoC；而且这一对只是附加结论，不改 band/value，判错的代价是一句提示。
func (in authenticityInput) modelCoresPair() authenticityPair {
	const pair = authenticityPairModelCores
	model := readModelCoresSide(in.get, "system.model")
	device := readModelCoresSide(in.get, "system.device")
	values := []string{}
	for _, side := range []modelCoresSide{model, device} {
		if side.raw != "" {
			values = append(values, side.key+"="+side.raw)
		}
	}
	switch {
	case len(values) == 0:
		return authenticityPair{pair, authenticityPairUnknown,
			"没有声明值（system.model / system.device 都没读到），本对未判"}
	case !model.known && !device.known:
		// 旧版本在这里说「不是登记表里的 SoC 名」——那是把型号当 SoC 查时说反的话。
		// 这张表登记的是型号/代号，认不出就是登记缺口，不是「名字不像 SoC」。
		return authenticityPair{pair, authenticityPairUnknown,
			"声明值 " + strings.Join(values, " / ") +
				" —— 型号/代号不在映射表里（登记缺口，不是矛盾）：这张表只登记核实过的机型与代号，认不出不等于它是假的"}
	}

	allowed := model.socs
	if model.known && device.known {
		allowed = modelCoresIntersection(model.socs, device.socs)
		if len(allowed) == 0 {
			return authenticityPair{pair, authenticityPairConflict, fmt.Sprintf(
				"%s 指向 %s，%s 指向 %s：自称的机型和自称的代号指向两颗不同的硅（两侧允许的 SoC 集合没有交集）",
				model.phrase(), strings.Join(model.socs, " / "),
				device.phrase(), strings.Join(device.socs, " / "))}
		}
	} else if device.known {
		allowed = device.socs
	}
	if len(in.parts) == 0 {
		return authenticityPair{pair, authenticityPairUnknown,
			"cpu.cpuParts 未读到（" + authenticityGapText(in.status("cpu.cpuParts")) +
				"），无法与 " + strings.Join(allowed, " / ") + " 的登记核集比对"}
	}

	measured := sortedCoreParts(in.parts)
	if hit, ok := exactModelCoresMatch(measured, allowed); ok {
		return authenticityPair{pair, authenticityPairAgree,
			modelCoresAgreeDetail(model, device, allowed, hit, measured)}
	}
	return authenticityPair{pair, authenticityPairConflict,
		modelCoresConflictDetail(measured, allowed)}
}

// modelCoresIntersection 返回两侧允许集合的交集，顺序稳定（两个输入都已排序）。
func modelCoresIntersection(left, right []string) []string {
	seen := make(map[string]bool, len(left))
	for _, id := range left {
		seen[id] = true
	}
	out := []string{}
	for _, id := range right {
		if seen[id] {
			out = append(out, id)
		}
	}
	sort.Strings(out)
	return out
}

// exactModelCoresMatch 回答「实测核集是否精确等于允许集合里的某一颗 SoC」。
// 精确：part 集合完全相等，不是子集、不是超集；多个 SoC 共享同一核集时取排序后第一颗
// （调用方按 id 排序，结果稳定）。
func exactModelCoresMatch(measured, allowed []string) (string, bool) {
	for _, id := range allowed {
		profile, ok := socProfiles[id]
		if !ok || len(profile.cores) == 0 || len(profile.cores) != len(measured) {
			continue
		}
		matches := true
		for _, part := range measured {
			if !profile.cores[part] {
				matches = false
				break
			}
		}
		if matches {
			return id, true
		}
	}
	return "", false
}

// modelCoresAgreeDetail 写清「与哪颗 SoC 的登记核集一致」，以及另一侧有没有参与。
func modelCoresAgreeDetail(model, device modelCoresSide, allowed []string, hit string, measured []string) string {
	profile := socProfiles[hit]
	cores := strings.Join(sortedCoreParts(profile.cores), "+")
	parts := strings.Join(measured, "+")
	if model.known && device.known {
		return fmt.Sprintf(
			"实测核集 %s 与 %s（%s）的登记核集 %s 完全一致；%s 与 %s 登记的 SoC 集合在 %s 上相交",
			parts, hit, profile.label, cores, model.phrase(), device.phrase(), strings.Join(allowed, " / "))
	}
	other := device
	if !model.known {
		other = model
	}
	return fmt.Sprintf(
		"实测核集 %s 与 %s（%s）的登记核集 %s 完全一致（另一侧 %s，未参与本次比对）",
		parts, hit, profile.label, cores, other.unregisteredPhrase())
}

// modelCoresConflictDetail 区分两种对不上：
//
//  1. 实测核集含有允许集合里任何一颗都不认识的 part —— 正向证明「不是那颗硅」；
//  2. 真子集 —— 核集没有精确对上（这一对不接受子集，见 modelCoresPair 的注释）。
func modelCoresConflictDetail(measured, allowed []string) string {
	extra := []string{}
	for _, part := range measured {
		owned := false
		for _, id := range allowed {
			if socProfiles[id].cores[part] {
				owned = true
				break
			}
		}
		if !owned {
			extra = append(extra, part)
		}
	}
	if len(extra) > 0 {
		return fmt.Sprintf("实测核集 %s 含有 %s 登记核集里都没有的 %s：这份核集不属于声明的芯片",
			strings.Join(measured, "+"), strings.Join(allowed, " / "), strings.Join(extra, "+"))
	}
	for _, id := range allowed {
		profile := socProfiles[id]
		if len(profile.cores) != 0 && len(measured) < len(profile.cores) {
			return fmt.Sprintf(
				"实测核集 %s 是 %s 登记核集 %s 的真子集（读到 %d/%d 个 part）：本对要求核集精确等于一颗登记 SoC，子集不算对上",
				strings.Join(measured, "+"), id, strings.Join(sortedCoreParts(profile.cores), "+"),
				len(measured), len(profile.cores))
		}
	}
	return fmt.Sprintf("实测核集 %s 与 %s 的登记核集都不相等",
		strings.Join(measured, "+"), strings.Join(allowed, " / "))
}
