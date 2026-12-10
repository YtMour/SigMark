package main

import (
	"fmt"
	"sort"
	"strings"
)

// authenticity 轴：真伪（authenticity）× 证据（evidence）双轴里的第一根。
//
// 一句话：band 回答「有多可疑」，authenticity 回答「它说的和它做的是不是同一件事」，
// 两者都是结论，但处置完全不同。
//
// 为什么必须是**附加结论**，而不是第四条加权轴（这一段是整个文件的存在理由）：
//
//	矛盾一旦被折进分数，读者就再也分不开「分数低」和「真伪不明」了：
//	  - 矛盾（contradictory）是**可疑**：这里有一份能说清的证据链——声明指向 A，
//	    实测指向 B，两个事实同时成立。低分的原因可被指认、可被复核。
//	  - 不明（unknown）是**采集或登记不足**：没有一对判据能下结论，缺的是登记值或读数。
//	    修法是补采集/补登记表，而不是怀疑这台设备。
//	把它们混成同一个数字，运维看到 74 分就不知道该去查设备还是去补登记表；
//	更糟的是，折进加权平均之后「矛盾」会被其它轴的高分稀释——一份只矛盾一对、
//	其余全干净的伪装机，分数会比一台到处是疑点的真机更高。这正是 R2（一个原因
//	只扣一次）想避免、而加权平均恰恰会重新引入的错误。
//
// 所以本轴的三个硬约束：
//
//  1. **band 与 value 一个字节都不变。** 本文件只读参数、只产结论，不返回任何分数，
//     也不向三条轴写任何东西（回归断言见 TestAuthenticityLeavesBandAndValueAlone）。
//  2. **unknown 不是 agree。** 缺登记值、缺读数、只读到一侧，全部记 unknown：
//     「没判」与「判了没问题」是两件事，把前者渲染成后者，就是本仓库反复踩过的
//     「未知被渲染成干净」。
//  3. **判据复用 hardware_facts.go 的比对函数**（coreParts / cmaValue / cmaText /
//     foreignProfile / declaredSoc / socDeclared / socProfiles / socAliases），
//     这里只负责把「某一对通道指向哪颗已登记 SoC」这件事问清楚。**唯一的例外是第 1 对**：
//     它的输入是手机型号与出厂代号，不是 SoC 名，所以用 authenticity_model_cores.go 里
//     一张私有表；把型号塞进 socAliases 会连带改掉 declaredSoc 的基准，让 band/value 跟着动。
//     其它任何一对都不许另建登记表，否则判定链会有两份真相。
//
// 六对判据（pair 名是线上契约，前端原样显示，不许改写）。第 3 对与第 6 对各写成两行
// evidence，因为它们是两条独立通道：「只改了容量没改 CMA」是最常见的半伪装形态，混成
// 一行会把它抹平。合计 8 行 evidence。
//
//	第 1 对  system.model/system.device ↔ cpu.cpuParts        机型名/代号是否指向与核集同一颗已登记 SoC（私有映射表）
//	第 2 对  system.socModel/system.board ↔ cpu.cpuParts      主板/SoC 声明是否指向同一颗已登记 SoC
//	第 3 对  declared.soc ↔ cpu.cpuCapacity                   实测算力权重是否等于该 SoC（或另一颗已登记 SoC）的基准
//	         declared.soc ↔ memory.cmaTotal                   实测 CMA 是否等于该 SoC（或另一颗已登记 SoC）的基准
//	第 4 对  declared.soc ↔ runtime.glesRenderer              渲染器里的 GPU 族是否属于该 SoC 登记族
//	第 5 对  system.device ↔ environment.overlayDeviceCodename 设备代号与镜像 overlay 代号是否同一台
//	第 6 对  system.model ↔ system.propertyModel              同一份声明被读两遍，两遍是否一致
//	         system.device ↔ system.propertyDevice            同上（device 那一侧）
//
// 字段集闸门（与 score.go 的 scoreGate 同一套边界，不另立一套）：
//
//	字段集 <26 时 system.bootQemu 还不存在，环境维度无法判定。本轴照给——它不依赖环境轴，
//	声明面与实测面的比对在 fs=24/25 上依然成立——但涉及环境通道的第 6 对跳过并注明。
//	字段集 <24 时 band 已经是 `?`（结论闸门），本轴仍然照给：真伪轴问的是「能不能比对」，
//	不是「能不能下结论」，而 fs<24 的报告恰恰最需要一句「这里没有矛盾，只是没证据」。
const (
	// authenticityConsistent：所有能判的对都一致。注意它**不是**「证明是真机」——
	// 未判的那几对仍然是 unknown，句子里必须说清。
	authenticityConsistent = "consistent"
	// authenticityContradictory：至少一对声明与实测指向不同的事实。
	authenticityContradictory = "contradictory"
	// authenticityUnknown：没有任何一对能判。缺数据，不是缺矛盾。
	authenticityUnknown = "unknown"
)

// 单对判据的三态。与 authenticity 的三态刻意同名但不同层：一对的 unknown 不会
// 把整条轴拖成 contradictory，整条轴的 unknown 只由「一对都没判成」产生。
const (
	authenticityPairAgree    = "agree"
	authenticityPairConflict = "conflict"
	authenticityPairUnknown  = "unknown"
)

// pair 名是 wire 契约：前端把这串原样显示，改名字等于改接口。
const (
	authenticityPairModelCores = "system.model/system.device ↔ cpu.cpuParts"
	authenticityPairSocCores   = "system.socModel/system.board ↔ cpu.cpuParts"
	authenticityPairCapacity   = "declared.soc ↔ cpu.cpuCapacity"
	authenticityPairCMA        = "declared.soc ↔ memory.cmaTotal"
	authenticityPairGPU        = "declared.soc ↔ runtime.glesRenderer"
	authenticityPairOverlay    = "system.device ↔ environment.overlayDeviceCodename"
	authenticityPairModelProp  = "system.model ↔ system.propertyModel"
	authenticityPairDeviceProp = "system.device ↔ system.propertyDevice"
)

// authenticityPair is one judged pair: what was compared, what it concluded, and the
// sentence a reviewer needs to check the conclusion without re-running anything.
type authenticityPair struct {
	Pair   string `json:"pair"`
	State  string `json:"state"`
	Detail string `json:"detail"`
}

// scoreAuthenticity is the wire shape of the axis. It is a value, not a pointer: the axis is
// always computable (even for a report with no parameters at all it says "unknown"), and a
// missing block would have to mean "old backend", which is exactly the distinction the
// frontend needs — so the field is always emitted and the frontend treats its absence as
// "this report predates the axis".
type scoreAuthenticity struct {
	State    string             `json:"state"`
	Evidence []authenticityPair `json:"evidence"`
	Note     string             `json:"note"`
}

// authenticityInput is the read-only view one judgement pass needs. It exists so the pair
// builders stay one-argument and so "which key did we read" is decided in exactly one place.
type authenticityInput struct {
	get    func(string) string
	status func(string) string
	parts  map[string]bool
	// declaredID/declaredProfile/declaredKnown are declaredSoc's answer — the same
	// resolution the score chain itself uses (system.socModel → system.boardPlatform →
	// cpu.hardware → system.board). Reusing it is the point: two resolvers would drift.
	declaredID      string
	declaredProfile socProfile
	declaredKnown   bool
	// declaredRaw is what the declaration literally said, for the detail sentence.
	declaredRaw string
	// socDeclared separates "no SoC was declared at all" from "a SoC was declared and the
	// registry has never heard of it". Only the second one is a coverage gap.
	socDeclared bool
	gate        scoreGate
}

// authenticityDeclaration is one narrow declaration read (a pair asks about specific keys,
// not the whole declaration surface).
type authenticityDeclaration struct {
	values  []string
	id      string
	profile socProfile
	known   bool
}

// readAuthenticityDeclaration resolves an ordered key list against the registry, using the
// same lowercase-then-alias resolution declaredSoc uses. Every value that was actually read
// is reported back — including the ones that resolve to nothing — because "we read SM-S911B
// and it is not in the registry" is a different fact from "we read nothing".
func readAuthenticityDeclaration(get func(string) string, keys []string) authenticityDeclaration {
	out := authenticityDeclaration{}
	for _, key := range keys {
		raw := strings.TrimSpace(get(key))
		if raw == "" {
			continue
		}
		out.values = append(out.values, key+"="+raw)
		if out.known {
			continue
		}
		lower := strings.ToLower(raw)
		if profile, ok := socProfiles[lower]; ok {
			out.id, out.profile, out.known = lower, profile, true
			continue
		}
		if id, ok := socAliases[lower]; ok {
			if profile, found := socProfiles[id]; found {
				out.id, out.profile, out.known = id, profile, true
			}
		}
	}
	return out
}

// authenticityAxis is the whole axis. It reads parameters only — never the score it is
// attached to — so it cannot move band or value even by accident.
func authenticityAxis(parameters []Parameter, gate scoreGate) scoreAuthenticity {
	get := func(key string) string {
		value, ok := availableParameter(parameters, key)
		if !ok {
			return ""
		}
		return value
	}
	declaredID, declaredProfile, declaredKnown := declaredSoc(get)
	declaredValues := []string{}
	for _, key := range []string{"system.socModel", "system.boardPlatform", "cpu.hardware", "system.board"} {
		if raw := strings.TrimSpace(get(key)); raw != "" {
			declaredValues = append(declaredValues, key+"="+raw)
		}
	}
	in := authenticityInput{
		get:             get,
		status:          func(key string) string { return parameterStatus(parameters, key) },
		parts:           coreParts(get("cpu.cpuParts")),
		declaredID:      declaredID,
		declaredProfile: declaredProfile,
		declaredKnown:   declaredKnown,
		declaredRaw:     strings.Join(declaredValues, " / "),
		socDeclared:     socDeclared(get),
		gate:            gate,
	}
	evidence := []authenticityPair{
		in.modelCoresPair(),
		in.coresPair(authenticityPairSocCores, []string{"system.socModel", "system.board"}),
		in.capacityPair(),
		in.cmaPair(),
		in.gpuPair(),
		in.overlayPair(),
		in.identityPair(authenticityPairModelProp, "system.model", "system.propertyModel"),
		in.identityPair(authenticityPairDeviceProp, "system.device", "system.propertyDevice"),
	}
	return summarizeAuthenticity(evidence, gate)
}

// summarizeAuthenticity is the aggregation rule, and it is deliberately asymmetric:
// one conflict outweighs any number of agreements, because a contradiction is a positive
// finding; and zero judged pairs is unknown, not consistent, because nothing was compared.
func summarizeAuthenticity(evidence []authenticityPair, gate scoreGate) scoreAuthenticity {
	conflicted := []string{}
	unknown := []string{}
	agreed := 0
	for _, pair := range evidence {
		switch pair.State {
		case authenticityPairConflict:
			conflicted = append(conflicted, pair.Pair)
		case authenticityPairAgree:
			agreed++
		default:
			unknown = append(unknown, pair.Pair)
		}
	}
	out := scoreAuthenticity{Evidence: evidence}
	switch {
	case len(conflicted) > 0:
		out.State = authenticityContradictory
		out.Note = fmt.Sprintf("声明与实测在 %d 对判据上指向不同的事实（%s）；这条轴是附加结论，没有参与 band 与 value 的计算。",
			len(conflicted), strings.Join(conflicted, "、"))
	case agreed == 0:
		out.State = authenticityUnknown
		out.Note = fmt.Sprintf("没有一对判据能判：%d 对全部缺登记值或读数，所以真伪未知——未知不是一致。", len(unknown))
	default:
		out.State = authenticityConsistent
		out.Note = fmt.Sprintf("%d 对判据一致、%d 对无法判定；这只能说明读到的那几条通道没有互相矛盾，不等于证明是真机。", agreed, len(unknown))
	}
	// 环境通道缺失要单独说一句：它不是「这台设备有问题」，而是这份字段集里没有那条通道，
	// 修法是重采/换字段集，与「矛盾」的修法完全不同。
	if authenticityEnvironmentSkipped(gate) {
		out.Note += fmt.Sprintf(" 字段集 %d 没有环境通道（system.bootQemu 自字段集 %d 起才有），涉及环境的那一对跳过未判。",
			gate.fieldSet, minFieldSetForEnvironment)
	}
	return out
}

// coresPair judges "does this declaration point at the same registered SoC the measured
// core set points at?", reusing coreParts + the registry's core sets. It serves the second
// pair (system.socModel/system.board). The first pair deliberately does NOT come through
// here: its inputs are phone models and codenames, not SoC names — see
// authenticity_model_cores.go for that private table and its resolution rules.
//
// Three outcomes, and the third one matters as much as the other two:
//
//   - a measured part the declared SoC does not own  → conflict. This is the same criterion
//     hardware_facts' cpu_core_set channel uses, and it is the only arm that proves a
//     *different* chip: a part the declared SoC does not have cannot come from that SoC.
//   - an exact set match → agree. Exact, not "any part hits": gs101 and sm8350 share
//     0xd05/0xd44, so an overlap proves nothing (see hardware_facts.go, measured 2026-11-28).
//   - a proper subset → unknown. /proc/cpuinfo can be truncated, and a smaller chip's core
//     set is a subset of a bigger one's, so a subset is not an identification.
//
// A declaration that names nothing registered stays unknown: an unregistered name cannot
// prove "not the same chip", it is a gap in our registry, and turning a gap into a charge is
// exactly the misjudgement the foreign_profile path in hardware_facts.go documents.
func (in authenticityInput) coresPair(pair string, keys []string) authenticityPair {
	declared := readAuthenticityDeclaration(in.get, keys)
	switch {
	case len(declared.values) == 0:
		return authenticityPair{pair, authenticityPairUnknown,
			"没有声明值（" + strings.Join(keys, " / ") + " 都没读到），本对未判"}
	case !declared.known:
		return authenticityPair{pair, authenticityPairUnknown,
			"声明值 " + strings.Join(declared.values, " / ") +
				" 不是登记表里的 SoC 名，无法判定它指向哪颗芯片（覆盖缺口，不是矛盾）"}
	case len(in.parts) == 0:
		return authenticityPair{pair, authenticityPairUnknown,
			"cpu.cpuParts 未读到（" + authenticityGapText(in.status("cpu.cpuParts")) +
				"），无法与 " + declared.id + " 的登记核集比对"}
	}
	measured := sortedCoreParts(in.parts)
	want := sortedCoreParts(declared.profile.cores)
	extra := []string{}
	for _, part := range measured {
		if !declared.profile.cores[part] {
			extra = append(extra, part)
		}
	}
	switch {
	case len(extra) > 0:
		return authenticityPair{pair, authenticityPairConflict, fmt.Sprintf(
			"实测核集 %s 含有 %s（%s）登记核集 %s 里没有的 %s：这份核集不属于声明的芯片",
			strings.Join(measured, "+"), declared.id, declared.profile.label,
			strings.Join(want, "+"), strings.Join(extra, "+"))}
	case len(in.parts) == len(declared.profile.cores):
		return authenticityPair{pair, authenticityPairAgree, fmt.Sprintf(
			"实测核集 %s 与 %s（%s）的登记核集 %s 完全一致",
			strings.Join(measured, "+"), declared.id, declared.profile.label, strings.Join(want, "+"))}
	default:
		return authenticityPair{pair, authenticityPairUnknown, fmt.Sprintf(
			"实测核集 %s 是 %s 登记核集 %s 的真子集（读到 %d/%d 个 part），子集不构成识别",
			strings.Join(measured, "+"), declared.id, strings.Join(want, "+"),
			len(in.parts), len(declared.profile.cores))}
	}
}

// capacityPair judges the compute-weight profile against the declaration. The switch order
// mirrors hardware_facts.go on purpose (confirmed → foreign → mismatch → unset): putting the
// "unset" arm first once silenced every foreign profile while all unit tests stayed green.
//
// The foreign arm is deliberately not gated on declaredKnown. "The measured value equals a
// *different* registered SoC exactly" is a positive identification whether or not the
// declared name is in our registry — and it is the signature of a disguise template that
// copies one phone's numbers onto another phone's name.
func (in authenticityInput) capacityPair() authenticityPair {
	const pair = authenticityPairCapacity
	raw := strings.TrimSpace(in.get("cpu.cpuCapacity"))
	if raw == "" {
		return authenticityPair{pair, authenticityPairUnknown,
			"cpu.cpuCapacity 未读到（" + authenticityGapText(in.status("cpu.cpuCapacity")) +
				"），没有可比对的实测算力权重"}
	}
	owner, foreign := foreignProfileOwner(in.declaredID, raw, func(p socProfile) string { return p.capacities })
	switch {
	case in.declaredKnown && in.declaredProfile.capacities == raw:
		return authenticityPair{pair, authenticityPairAgree, fmt.Sprintf(
			"实测算力权重 %s 与 %s（%s）的登记值一致", raw, in.declaredID, in.declaredProfile.label)}
	case foreign:
		return authenticityPair{pair, authenticityPairConflict, fmt.Sprintf(
			"实测算力权重 %s 等于另一颗已登记 SoC %s（%s）的登记值，而声明侧是 %s：不是同一颗芯片",
			raw, owner, socProfiles[owner].label, in.declaredPhrase())}
	case in.declaredKnown && in.declaredProfile.capacities != "":
		return authenticityPair{pair, authenticityPairConflict, fmt.Sprintf(
			"实测算力权重 %s 与 %s 的登记值 %s 不一致", raw, in.declaredID, in.declaredProfile.capacities)}
	case in.declaredKnown:
		return authenticityPair{pair, authenticityPairUnknown, fmt.Sprintf(
			"%s 的登记表没有算力权重基准，本对无法比对（登记缺口，不是矛盾）", in.declaredID)}
	case in.socDeclared:
		return authenticityPair{pair, authenticityPairUnknown,
			"声明的 SoC（" + in.declaredRaw + "）未登记，且实测值不等于任何已登记基准，无法比对"}
	default:
		return authenticityPair{pair, authenticityPairUnknown,
			"本报告没有声明 SoC，没有可对照的算力权重期望值"}
	}
}

// cmaPair is the same judgement on the reserved contiguous pool. Same ordering rationale.
func (in authenticityInput) cmaPair() authenticityPair {
	const pair = authenticityPairCMA
	raw := strings.TrimSpace(in.get("memory.cmaTotal"))
	mib, ok := cmaValue(raw)
	if !ok {
		if raw == "" {
			return authenticityPair{pair, authenticityPairUnknown,
				"memory.cmaTotal 未读到（" + authenticityGapText(in.status("memory.cmaTotal")) +
					"），没有可比对的实测 CMA"}
		}
		return authenticityPair{pair, authenticityPairUnknown, fmt.Sprintf(
			"读到了 memory.cmaTotal=%s，但格式不是 `N MiB`，无法比对（解析缺口，不是矛盾）", raw)}
	}
	measured := cmaText(mib)
	owner, foreign := foreignProfileOwner(in.declaredID, measured, func(p socProfile) string {
		if p.cmaMiB == 0 {
			return ""
		}
		return cmaText(p.cmaMiB)
	})
	switch {
	case in.declaredKnown && in.declaredProfile.cmaMiB == mib:
		return authenticityPair{pair, authenticityPairAgree, fmt.Sprintf(
			"实测 CMA %s 与 %s（%s）的登记值一致", measured, in.declaredID, in.declaredProfile.label)}
	case foreign:
		return authenticityPair{pair, authenticityPairConflict, fmt.Sprintf(
			"实测 CMA %s 等于另一颗已登记 SoC %s（%s）的登记值，而声明侧是 %s：不是同一颗芯片",
			measured, owner, socProfiles[owner].label, in.declaredPhrase())}
	case in.declaredKnown && in.declaredProfile.cmaMiB != 0:
		return authenticityPair{pair, authenticityPairConflict, fmt.Sprintf(
			"实测 CMA %s 与 %s 的登记值 %s 不一致", measured, in.declaredID, cmaText(in.declaredProfile.cmaMiB))}
	case in.declaredKnown:
		return authenticityPair{pair, authenticityPairUnknown, fmt.Sprintf(
			"%s 的登记表没有 CMA 基准，本对无法比对（登记缺口，不是矛盾）", in.declaredID)}
	case in.socDeclared:
		return authenticityPair{pair, authenticityPairUnknown,
			"声明的 SoC（" + in.declaredRaw + "）未登记，且实测值不等于任何已登记基准，无法比对"}
	default:
		return authenticityPair{pair, authenticityPairUnknown,
			"本报告没有声明 SoC，没有可对照的 CMA 期望值"}
	}
}

// gpuPair judges the GPU family named by the GLES renderer against the declared SoC's
// registered families, exactly as hardware_facts' gpu_family channel does (lowercase
// substring, because vendors suffix the string variously).
func (in authenticityInput) gpuPair() authenticityPair {
	const pair = authenticityPairGPU
	raw := strings.TrimSpace(in.get("runtime.glesRenderer"))
	if raw == "" {
		return authenticityPair{pair, authenticityPairUnknown,
			"runtime.glesRenderer 未读到（" + authenticityGapText(in.status("runtime.glesRenderer")) +
				"），没有可比对的 GPU 族"}
	}
	if !in.declaredKnown {
		return authenticityPair{pair, authenticityPairUnknown, fmt.Sprintf(
			"声明的 SoC（%s）未登记，没有 GPU 族基准可对照", in.declaredRawOrNone())}
	}
	lower := strings.ToLower(raw)
	hit := false
	for _, gpu := range in.declaredProfile.gpus {
		if strings.Contains(lower, gpu) {
			hit = true
			break
		}
	}
	if hit {
		return authenticityPair{pair, authenticityPairAgree, fmt.Sprintf(
			"渲染器「%s」落在 %s（%s）登记的 GPU 族 %s 里",
			raw, in.declaredID, in.declaredProfile.label, strings.Join(in.declaredProfile.gpus, " / "))}
	}
	return authenticityPair{pair, authenticityPairConflict, fmt.Sprintf(
		"渲染器「%s」不属于 %s（%s）登记的 GPU 族 %s",
		raw, in.declaredID, in.declaredProfile.label, strings.Join(in.declaredProfile.gpus, " / "))}
}

// overlayPair judges the build-artifact codename against the declared device. The overlay
// file name is written into the image rather than read back from a property, so a rewritten
// codename leaves it untouched — same channel hardware_facts' overlay_codename uses.
//
// Field-set gate: system.bootQemu arrives in field set 26, and before that the environment
// dimension cannot be judged at all. The pair is still emitted (as unknown, with the reason)
// rather than dropped, so the evidence list has the same length for every report and a
// reader can see *why* it was skipped instead of noticing a gap.
func (in authenticityInput) overlayPair() authenticityPair {
	const pair = authenticityPairOverlay
	if authenticityEnvironmentSkipped(in.gate) {
		return authenticityPair{pair, authenticityPairUnknown, fmt.Sprintf(
			"字段集 %d 没有环境通道（system.bootQemu 自字段集 %d 起才有），本对跳过未判",
			in.gate.fieldSet, minFieldSetForEnvironment)}
	}
	device := usableIdentity(in.get("system.device"))
	overlay := usableIdentity(in.get("environment.overlayDeviceCodename"))
	switch {
	case device == "" && overlay == "":
		return authenticityPair{pair, authenticityPairUnknown,
			"system.device 与 environment.overlayDeviceCodename 都没有可读值，本对未判"}
	case device == "":
		return authenticityPair{pair, authenticityPairUnknown,
			"缺 system.device 一侧（" + authenticityGapText(in.status("system.device")) +
				"），只有 overlay 一侧，缺一侧记 unknown 而不是 agree"}
	case overlay == "":
		return authenticityPair{pair, authenticityPairUnknown,
			"缺 environment.overlayDeviceCodename 一侧（" + authenticityGapText(in.status("environment.overlayDeviceCodename")) +
				"），只有 device 一侧，缺一侧记 unknown 而不是 agree"}
	case identityComparableForm(device) == identityComparableForm(overlay):
		return authenticityPair{pair, authenticityPairAgree, fmt.Sprintf(
			"system.device=%s 与镜像 overlay 代号 %s 是同一个", device, overlay)}
	default:
		return authenticityPair{pair, authenticityPairConflict, fmt.Sprintf(
			"system.device=%s 与镜像 overlay 代号 %s 不是同一个：代号被改过，或镜像是别人的", device, overlay)}
	}
}

// identityPair judges one declaration read twice (Build.* vs the ro.product.* property).
//
// Both sides must be readable. A blank side is unknown, never agree: one side being readable
// while the other is blank is an asymmetry the reading process cannot produce on its own, but
// it is also not proof of what the missing side would have said — that finding belongs to the
// identity_conflict label, which the score chain already prices. This axis reports what can
// be compared, and only that.
func (in authenticityInput) identityPair(pair, leftKey, rightKey string) authenticityPair {
	left := usableIdentity(in.get(leftKey))
	right := usableIdentity(in.get(rightKey))
	switch {
	case left == "" && right == "":
		return authenticityPair{pair, authenticityPairUnknown,
			"两侧都没有可读值（" + leftKey + " / " + rightKey + "），本对未判"}
	case left == "":
		return authenticityPair{pair, authenticityPairUnknown,
			"缺 " + leftKey + " 一侧（" + authenticityGapText(in.status(leftKey)) + "），缺一侧记 unknown 而不是 agree"}
	case right == "":
		return authenticityPair{pair, authenticityPairUnknown,
			"缺 " + rightKey + " 一侧（" + authenticityGapText(in.status(rightKey)) + "），缺一侧记 unknown 而不是 agree"}
	case identityComparableForm(left) == identityComparableForm(right):
		return authenticityPair{pair, authenticityPairAgree, leftKey + "=" + left + " 与 " + rightKey + "=" + right + " 一致"}
	default:
		return authenticityPair{pair, authenticityPairConflict,
			leftKey + "=" + left + " 与 " + rightKey + "=" + right + " 不一致：同一份声明被读出了两个值"}
	}
}

// authenticityEnvironmentSkipped reports whether this report's field set has no environment
// channel at all.
//
// It is deliberately stricter than scoreGate.environmentUnknown(): that method goes silent
// once the verdict gate (field set < 24) has fired, because there one older gate already
// explains everything. This axis is asked to say *why* the environment pair was not judged,
// and for fs<24 the answer is still "the channel does not exist in this field set" — the
// verdict gate does not create the channel, it only explains why there is no conclusion.
func authenticityEnvironmentSkipped(gate scoreGate) bool {
	return gate.enabled && gate.fieldSet < minFieldSetForEnvironment
}

// declaredPhrase names the declaration side of a foreign-profile conflict, in one of the
// three shapes that actually occur: a registered SoC, an unregistered name, or nothing.
func (in authenticityInput) declaredPhrase() string {
	if in.declaredKnown {
		return in.declaredID + "（" + in.declaredProfile.label + "）"
	}
	if strings.TrimSpace(in.declaredRaw) != "" {
		return in.declaredRaw + "（未登记）"
	}
	return "未声明的 SoC"
}

// declaredName is "the declared SoC" as a sentence fragment for the unknown branches.
func (in authenticityInput) declaredName() string {
	if in.declaredKnown {
		return " " + in.declaredID + "（" + in.declaredProfile.label + "）"
	}
	if in.socDeclared {
		return " " + in.declaredRaw
	}
	return " SoC（未声明）"
}

// declaredRawOrNone names the declaration or says there was none.
func (in authenticityInput) declaredRawOrNone() string {
	if strings.TrimSpace(in.declaredRaw) != "" {
		return in.declaredRaw
	}
	return "未声明"
}

// authenticityGapText turns a row status into the sentence a reviewer needs. The four states
// are not interchangeable: a refusal is the device answering, an unarchived row is a field
// set that never asked.
func authenticityGapText(status string) string {
	switch status {
	case "RESTRICTED":
		return "系统拒绝读取"
	case "UNAVAILABLE":
		return "采样时未取得读数"
	case "ERROR":
		return "采集出错"
	case "NOT_ARCHIVED", "":
		return "这份报告没有这个字段"
	default:
		return status
	}
}

// sortedCoreParts turns a part set into a stable sequence. Order is part of the contract:
// two captures of the same device must produce byte-identical documents, so a map must never
// reach the wire directly.
func sortedCoreParts(parts map[string]bool) []string {
	out := make([]string, 0, len(parts))
	for part := range parts {
		out = append(out, part)
	}
	sort.Strings(out)
	return out
}

// foreignProfileOwner answers "is this measured value another registered SoC's expectation,
// and whose?" — foreignProfile decides, this only names the owner for the detail sentence.
// The boolean comes from foreignProfile itself so the two can never disagree; the scan is
// sorted so the same input always names the same SoC.
func foreignProfileOwner(declaredID, measured string, field func(socProfile) string) (string, bool) {
	if !foreignProfile(declaredID, measured, field) {
		return "", false
	}
	ids := make([]string, 0, len(socProfiles))
	for id := range socProfiles {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		if id == declaredID {
			continue
		}
		if want := field(socProfiles[id]); want != "" && want == measured {
			return id, true
		}
	}
	return "", false
}
