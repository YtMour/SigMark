package main

import "strings"

// 型号 ↔ 代号 的交叉校验。
//
// ## 为什么需要它
//
// 2026-12-08 的自定义 ROM 样本（报告 `e5f42e59`）报 `system.model=NE2213`（一加 10 Pro）、
// `system.device=lemonadep`（一加 9 Pro 的代号），而**没有任何通道比这一对**：
//   - `identity_conflict` 比的是三对同义读数（model↔propertyModel、device↔propertyDevice、
//     sku↔hardwareSku），三对各自自洽 → 不命中；
//     （后补：报告 5a03dfbc 属于「设备名缺失」型，那一侧由 one-sided identity 处理，也不是这一条。）
//   - `hardware_declaration_conflict` 按 SoC 画像比（SM8450 的核集/GPU 都对得上）→ 不命中；
//   - overlay 通道比的是「声明代号 vs 镜像路径」，两边都是 lemonadep → 不命中。
//
// 把 `device` 抄成同族另一台机器的代号，就能在所有通道面保持沉默。
//
// ## 两档：矛盾（扣分）与缺口（不扣分）
//
// 判它需要一张 `型号 → 代号` 表。表永远不全，所以判据是**单向的**，而且分成两档：
//
//   - **矛盾（10 分，不压档）**：型号在表里、实测代号在表里、且那个代号是**另一台**已登记
//     型号的代号。这要求两侧都被我们认识——不是「不认识就算可疑」，是「两个已知事实互相矛盾」。
//   - **缺口（不扣分）**：型号在表里、但实测代号**不在**表里。表不全，认不出只是认不出。
//
// 表里没有这个型号 → 一个字都不说。
//
// ## 表为什么这么小
//
// 每加一条都要能说清来源；加错的代价是给诚实设备一条噪声（缺口）或一次扣分（矛盾）。
// `verified` 档是我们自己的真机验过的，`public` 是公开信息。守卫卡住「不超过 12 条」与
// 「至少一条 verified」，避免这张表在无人复核的情况下长大。
type codenameFamily struct {
	// 允许的代号（小写）。一个型号对应多个代号是真实存在的（地区版/运营商版）。
	codenames []string
	// "verified" 或 "public"
	evidence string
}

// modelCodenameExpectations 是「型号 → 代号」的登记表。
var modelCodenameExpectations = map[string]codenameFamily{
	// 我们自己那台原版 Pixel 6 实测：model=Pixel 6、device=oriole、零扣分。
	"pixel 6": {codenames: []string{"oriole"}, evidence: "verified"},
	// 公开信息：Pixel 6 Pro = raven。
	"pixel 6 pro": {codenames: []string{"raven"}, evidence: "public"},
	// 公开信息：一加 10 Pro（NE2213）= ovaltine；一加 9 Pro（LE2123）= lemonadep。
	// 这一条正是自定义 ROM 样本踩中的那对：它报 NE2213 却抄了 lemonadep。
	"ne2213": {codenames: []string{"ovaltine"}, evidence: "public"},
	"le2123": {codenames: []string{"lemonadep"}, evidence: "public"},
}

// modelCodenameReading 是这条通道对一份报告的全部判断，只算一次。
type modelCodenameReading struct {
	model     string // 原样（用于文案）
	device    string // 原样（用于文案）
	modelKey  string // 归一后（表键）
	deviceKey string // 归一后
	family    codenameFamily
	// modelKnown 型号在表里；否则整条通道沉默。
	modelKnown bool
	// deviceAgrees 实测代号在允许集合里。
	deviceAgrees bool
	// foreignModel 实测代号属于**另一台**已登记型号时，这里是那个型号。
	foreignModel string
}

func modelCodenameReadingOf(parameters []Parameter) modelCodenameReading {
	values := map[string]string{}
	for _, parameter := range parameters {
		key := parameter.Group + "." + parameter.Key
		if key != "system.model" && key != "system.device" {
			continue
		}
		if parameter.Status == "AVAILABLE" && parameter.Value != nil {
			values[key] = strings.TrimSpace(*parameter.Value)
		}
	}
	reading := modelCodenameReading{model: values["system.model"], device: values["system.device"]}
	reading.modelKey = identityComparableForm(reading.model)
	reading.deviceKey = identityComparableForm(reading.device)
	// 两侧都要有可读值才谈得上「对不上」；缺一侧是别的通道的缺口，不是这一条。
	if usableIdentity(reading.modelKey) == "" || usableIdentity(reading.deviceKey) == "" {
		return reading
	}
	family, ok := modelCodenameExpectations[reading.modelKey]
	if !ok {
		return reading
	}
	reading.family = family
	reading.modelKnown = true
	for _, expected := range family.codenames {
		if identityComparableForm(expected) == reading.deviceKey {
			reading.deviceAgrees = true
			return reading
		}
	}
	// 实测代号是不是**另一台**已登记型号的代号？是的话这就不再是「认不出」，而是两个
	// 已知事实互相矛盾。
	for model, other := range modelCodenameExpectations {
		if model == reading.modelKey {
			continue
		}
		for _, codename := range other.codenames {
			if identityComparableForm(codename) == reading.deviceKey {
				reading.foreignModel = model
				return reading
			}
		}
	}
	return reading
}

// modelCodenameMismatch 报缺口：型号与代号对不上时，把两侧点名。
//
// 两档都报（矛盾也报缺口），因为缺口回答的是「这条通道核过没有」，而矛盾回答的是「核出了什么」。
// 两者并存不重复计价：缺口是 0 分。
func modelCodenameMismatch(parameters []Parameter) *scoreUndetermined {
	reading := modelCodenameReadingOf(parameters)
	if !reading.modelKnown || reading.deviceAgrees {
		return nil
	}
	return &scoreUndetermined{
		Axis:   axisDeclaration,
		Keys:   []string{"system.model", "system.device"},
		Reason: scoreReasonModelCodenameMismatch,
	}
}

// modelCodenameConflict 报矛盾：型号与代号**各自都在登记表里**，却属于不同的型号。
//
// 这一档才给分（10 分、不压档）。理由：它不依赖「表覆盖够全」这个前提——两侧都被我们认识，
// 矛盾就是矛盾。表里不认识的代号只报缺口，那是对「表不全」的诚实处理。
func modelCodenameConflict(parameters []Parameter) *scoreDeduction {
	reading := modelCodenameReadingOf(parameters)
	if !reading.modelKnown || reading.deviceAgrees || reading.foreignModel == "" {
		return nil
	}
	return &scoreDeduction{
		Code: scoreCodeModelCodenameConflict, Label: "model_codename_conflict",
		Axis: axisDeclaration, Points: scoreModelCodenameConflictPoints,
		Keys: []string{"system.model", "system.device"},
		Detail: "型号 " + reading.model + " 的代号应为 " +
			strings.Join(reading.family.codenames, " / ") + "，实测却报 " + reading.device +
			"——那是另一台已登记型号 " + reading.foreignModel + " 的代号。" +
			"两个声明各自都真实存在，凑在同一份报告里只能说明其中一个是改的。" +
			"这可能由二手机、工程机、运营商定制版或第三方 ROM 造成，不必然是伪造——" +
			"人工复核时先看这台机器的来源，再决定是否采信",
	}
}
