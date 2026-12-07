package main

import "strings"

// 型号 ↔ 代号 的交叉校验：只报缺口，不扣分。
//
// ## 为什么需要它
//
// 2026-12-08 的自定义 ROM 样本（报告 `e5f42e59`）暴露了一个空白：它报 `system.model=NE2213`
// （一加 10 Pro）却报 `system.device=lemonadep`（一加 9 Pro 的代号），而**没有任何通道比这一对**：
//
//   - `identity_conflict` 比的是三对**同义**读数（model↔propertyModel、device↔propertyDevice、
//     sku↔hardwareSku），三对各自自洽 → 不命中；
//   - `hardware_declaration_conflict` 按 SoC 画像比（SM8450 的核集/GPU 都对得上）→ 不命中；
//   - overlay 通道比的是「声明代号 vs 镜像路径」，两边都是 lemonadep → 不命中。
//
// 结果是：把 `device` 抄成同族另一台机器的代号，就能在所有通道面保持沉默。
//
// ## 为什么只报缺口、不扣分（这是刻意的，不是没做完）
//
// 判它需要一张 `型号 → 代号` 表，而**这张表只能手抄或从厂商公开数据抓**，覆盖永远不全，
// 且二手/工程机存在同一型号多代号的真实情况（运营商版、地区版）。用一张不全的表去扣分，
// 就是「单厂商证据」那个毛病再犯一次（见 docs/DEFECT-LEDGER.md 的 R1）。
//
// 所以这里的判据是**单向的**：表里没这个型号 → **一个字都不说**（不是「可疑」）；
// 表里有、且实测代号不在允许集合里 → 报一条缺口，写明依据来自哪一档证据。
//
// ## 表的来源分两档，缺口文案会说出来
//
//   - `verified`：我们在真机上验过（型号与代号成对出现，且判定为零扣分）；
//   - `public`：来自厂商公开信息，未经我们自己的设备验证。
//
// 两档都只影响文案，不影响是否报警——但在运维眼里，「我们验过的」和「公开抄来的」
// 该被区别对待，否则一次误报会让人怀疑整张表。
type codenameFamily struct {
	// 允许的代号（小写）。一个型号对应多个代号是真实存在的（地区版/运营商版）。
	codenames []string
	// "verified" 或 "public"
	evidence string
}

// modelCodenameExpectations 是「型号 → 代号」的**局部**登记表。
//
// 故意小：每加一条都要能说清来源。加错一条的代价不是扣分，而是给诚实设备加一条噪声缺口，
// 但那同样是在教运维忽略缺口。
var modelCodenameExpectations = map[string]codenameFamily{
	// 我们自己那台原版 Pixel 6 实测：model=Pixel 6、device=oriole、零扣分。
	"pixel 6": {codenames: []string{"oriole"}, evidence: "verified"},
	// 公开信息：Pixel 6 Pro = raven；两台机同代，核对资料一致。
	"pixel 6 pro": {codenames: []string{"raven"}, evidence: "public"},
	// 公开信息：一加 10 Pro（NE2213）= ovaltine；一加 9 Pro（LE2123）= lemonadep。
	// 这一条正是自定义 ROM 样本踩中的那对：它报 NE2213 却抄了 lemonadep。
	"ne2213": {codenames: []string{"ovaltine"}, evidence: "public"},
	"le2123": {codenames: []string{"lemonadep"}, evidence: "public"},
}

// modelCodenameMismatch 比较 `system.model` 与 `system.device`。
//
// 返回 nil 的情况（都必须保持沉默，而不是报「可疑」）：
//   - 型号或代号有一侧读不到（空 / unknown / 占位词）；
//   - 型号不在表里（表不全，不能拿「不认识」当证据）；
//   - 代号在允许集合里（含多代号型号）。
func modelCodenameMismatch(parameters []Parameter) *scoreUndetermined {
	values := map[string]string{}
	status := map[string]string{}
	for _, parameter := range parameters {
		key := parameter.Group + "." + parameter.Key
		if key != "system.model" && key != "system.device" {
			continue
		}
		status[key] = parameter.Status
		if parameter.Status == "AVAILABLE" && parameter.Value != nil {
			values[key] = strings.TrimSpace(*parameter.Value)
		}
	}
	model := identityComparableForm(values["system.model"])
	device := identityComparableForm(values["system.device"])
	if usableIdentity(model) == "" || usableIdentity(device) == "" {
		// 两侧都要有可读值才谈得上「对不上」；缺一侧是别的通道的缺口，不是这一条。
		return nil
	}
	family, ok := modelCodenameExpectations[model]
	if !ok {
		return nil
	}
	for _, expected := range family.codenames {
		if identityComparableForm(expected) == device {
			return nil
		}
	}
	return &scoreUndetermined{
		Axis:   axisDeclaration,
		Keys:   []string{"system.model", "system.device"},
		Reason: scoreReasonModelCodenameMismatch,
	}
}
