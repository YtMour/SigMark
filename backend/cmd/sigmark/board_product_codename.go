package main

import "strings"

// 产品级代号与设备代号的自洽检查（BL3）。
//
// ## 只比 `system.product`，不比 `system.board`
//
// 第一版把 `board` 也拉进来，结果**在诚实机上报了缺口**：MI 8 的
// `board=sdm845`（SoC 平台名）、`device=dipper`（代号）——小米/多数 OEM 的 `ro.board.platform`
// 写的是芯片名，不是代号。拿它跟代号比同族，等于给每台非 Pixel 机器加一条噪音。
//
// AOSP 里真正稳定的是 `ro.product.name`（= `system.product`）：它在各家都填代号。
// 所以只比 product；`board` 那条留作以后有「板级名 ↔ 代号」登记表时再说。
//
// ## 判据分两档
//
//   - **硬**：product 是某个**已登记**、且不属于本机的代号 → 10 分不压档。
//     这是「整机抄了另一台的身份」，不是命名差异。
//   - **其它一律沉默**：未登记的 product 名（`lineage_dipper` 这类）无法判断，
//     报缺口只会制造噪音；这一档选择不说。
func boardProductCodenameConflict(parameters []Parameter) *scoreDeduction {
	read := func(key string) string {
		for _, parameter := range parameters {
			if parameter.Group+"."+parameter.Key != key {
				continue
			}
			if parameter.Status == "AVAILABLE" && parameter.Value != nil {
				return identityComparableForm(strings.TrimSpace(*parameter.Value))
			}
			return ""
		}
		return ""
	}
	device := read("system.device")
	product := read("system.product")
	if device == "" || product == "" {
		// 任一侧读不到：identity_coverage 已经点名，这里不重复。
		return nil
	}
	if codenameSameFamily(product, device) {
		return nil
	}
	// 只有「product 是另一台已登记机型的代号」才算硬证据。
	if foreign := registeredModelOfCodename(product); foreign != "" {
		return &scoreDeduction{
			Code: scoreCodeBoardProductCodenameConflict, Label: "board_product_codename_conflict",
			Axis: axisDeclaration, Points: scoreBoardProductCodenamePoints,
			Keys: []string{"system.product", "system.device"},
			Detail: "产品名写着 " + product + "（那是另一台已登记机型 " + foreign +
				" 的代号），设备却声明自己是 " + device +
				"。产品名由镜像决定，改属性不会跟着改——这一处只能是被改过的",
		}
	}
	return nil
}

// codenameSameFamily 判断两个代号是否「同族」：相等，或同属一个已登记型号的代号集合。
func codenameSameFamily(left, right string) bool {
	if left == "" || right == "" {
		return false
	}
	if left == right {
		return true
	}
	for _, family := range modelCodenameExpectations {
		hasLeft, hasRight := false, false
		for _, codename := range family.codenames {
			key := identityComparableForm(codename)
			if key == left {
				hasLeft = true
			}
			if key == right {
				hasRight = true
			}
		}
		if hasLeft && hasRight {
			return true
		}
	}
	return false
}

// registeredModelOfCodename 反查代号属于哪个已登记型号（没有就返回空串）。
func registeredModelOfCodename(codename string) string {
	for model, family := range modelCodenameExpectations {
		for _, candidate := range family.codenames {
			if identityComparableForm(candidate) == codename {
				return model
			}
		}
	}
	return ""
}
