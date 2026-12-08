package main

import "sort"

// 身份与构建类字段的覆盖缺口。
//
// ## 为什么需要它
//
// 2026-12-08 的盲区扫描（`blindspot_sweep.ps1`，5 份在库报告）显示：**179 个字段改了没人发现**，
// 其中 5/5 全沉默的包含 `system.buildId`、`system.brand`、`system.type`。
//
// 这三个字段不是没人用——`rom_review` 拿 buildId 与基线比、`configuration_evidence` 用
// brand/model/device 算配置一致码。它们的问题是：**读不到的时候没人说话**。
// 于是「这台机没交构建号」与「这台机构建号与基线一致」在报告上长得一模一样。
//
// ## 口径：缺口，不扣分
//
// 它证明的是「这条通道这次没核成」，不是「这台机是假的」。所以 0 分，只进缺口——
// 与 hardware 的 not_observed 出口、overlay 的两条缺口同一个纪律。
//
// ## 三条沉默边界
//
//  1. 行**不在档**（旧字段集）→ 沉默。不替历史编一次检测。
//  2. 行在档且 AVAILABLE → 沉默（那是别的通道的事）。
//  3. 这个键**已经被别的缺口点名**了 → 不重复报。缺口列表里同一个键出现两次，
//     读者会以为有两件事，实际是一件。
//
// 第 3 条是这一层唯一的复杂度，也是它值得单独成函数的原因：去重必须看**已经生成的全部缺口**，
// 而不是只看自己这一批。
var identityCoverageKeys = []string{
	"system.buildId",
	"system.brand",
	"system.type",
	"system.board",
	"system.product",
	"cpu.hardware",
}

// identityCoverageGap 返回一条缺口（keys 是上面那些里「在档但读不到、且还没被点名」的）。
// 没有任何这样的键时返回 nil——空缺口比没有缺口更糟，它会让读者以为有件事没说清。
func identityCoverageGap(parameters []Parameter, existing []scoreUndetermined) *scoreUndetermined {
	named := map[string]bool{}
	for _, gap := range existing {
		for _, key := range gap.Keys {
			named[key] = true
		}
	}

	keys := []string{}
	reason := ""
	for _, wanted := range identityCoverageKeys {
		for _, parameter := range parameters {
			if parameter.Group+"."+parameter.Key != wanted {
				continue
			}
			// 行在档：只有 AVAILABLE 才算读到。
			if parameter.Status == "AVAILABLE" && parameter.Value != nil {
				break
			}
			if !named[wanted] {
				keys = append(keys, wanted)
				reason = scoreReasonRank(parameter.Status, reason)
			}
			break
		}
	}
	if len(keys) == 0 {
		return nil
	}
	sort.Strings(keys)
	if reason == "" {
		reason = "UNAVAILABLE"
	}
	return &scoreUndetermined{Axis: axisDeclaration, Keys: keys, Reason: reason}
}
