package main

// 编排层：`hardwareFactsLabel` 本体、证据表、以及把通道结论汇总成标签。
//
// ## 这个文件存在的理由
//
// 拆分前这是 1138 行文件里的一个 467 行函数。通道彼此的关系（谁先判、命中后还继续吗、
// 谁被 `known` 门控）只体现在**缩进层次**上：第 N 条通道是不是第 N-1 条的 else 分支，
// 要从括号往回数才知道。本批 26 条判据里有六次把新判据插进了别人已有的 if 分支，
// 每一次都是「编译通过、单测全绿、那一条几乎永不执行」。
//
// 现在这里只有一层缩进：摆证据 → 按顺序调用十一条通道 → 汇总。
// 每条通道的判据在 hardware_facts.go，加判据只能加进下面这串调用里，加不进别人的分支。
//
// ## 顺序与短路（原样保留，不许重排）
//
//	 1. 证据表           先摆出来，后面每条通道的行都能在里面点到
//	 2. ram_dispersion   唯一不依赖登记表的取值通道；其它通道都要 known 才能开口
//	 3. unregistered_soc 声明了却不认识 → 四条缺口，之后 registry 通道全部静默
//	 4. cpu_core_set     仅在 known 时判；extra / 相等 / 子集 三种结论
//	 5. foreign_profile:cpu.cpuParts  仅在 !known 时判（反向 MIDR 定名）
//	 6. gpu_family       仅在 known 时判；占位词与垃圾串各走 unset
//	 7. overlay_codename 不受 known 门控（构建产物 vs 属性，两件事都可能没带）
//	 8. cpu_capacity     confirmed → foreign → mismatch → unset（顺序被单测钉死）
//	 9. cma_total        同上，另加「解析失败」单独一支
//	10. kernel_projection 字段集 33：值是不是内核给的
//	11. file_identity     字段集 34：读到的字节是不是 stat 描述的那个对象
//	12. selinux_vendor    字段集 33：镜像属于哪家厂商
//	13. 汇总           conflict 压过 confirmed；unset 永远跟着一起发
//
// 每条通道都以「返回空切片」表示「这条通道不开口」，与拆分前「不进 append」等价：
// 不开口既不产生理由码，也不改变任何状态。

// hardwareKeys is the evidence list in wire order; every row is a real archived
// reading, never a placeholder, so a reviewer can trace the verdict to a field.
var hardwareKeys = []string{"memory.totalRam", "memory.physicalRam", "memory.kernelMemTotal",
	"cpu.cpuParts", "system.socModel", "runtime.glesRenderer", "system.device", "environment.overlayDeviceCodename",
	"cpu.cpuCapacity", "memory.cmaTotal"}

// hardwareFactsLabel mirrors the on-device rule. Any conflict is a reason to
// re-check the test conditions; it is not a verdict about the physical device.
//
// 本体只做三件事：摆证据、按固定顺序问十一条通道、汇总。它自己不含任何判据，
// 所以「新判据挤进别人分支」在这里结构上不可能发生。
func hardwareFactsLabel(lookup func(string) profileEvidence) profileLabel {
	out := profileLabel{Code: "hardware_declaration_conflict", State: "insufficient", Evidence: []profileEvidence{}}
	read := func(key string) string {
		row := lookup(key)
		if row.Status != "AVAILABLE" {
			return ""
		}
		return row.Value
	}
	out.Evidence = append(out.Evidence, hardwareFactsEvidenceRows(lookup)...)
	decl := hardwareFactsParseReport(read)
	channels := make([]channel, 0, 6)
	channels = append(channels, hardwareFactsScanRAM(read, lookup)...)
	channels = append(channels, hardwareFactsCheckUnregisteredSoc(read, decl)...)
	channels = append(channels, hardwareFactsCheckCoreSet(decl)...)
	channels = append(channels, hardwareFactsCheckForeignCoreSet(decl)...)
	channels = append(channels, hardwareFactsCheckGPUFamily(read, decl)...)
	channels = append(channels, hardwareFactsCheckCodename(read)...)
	channels = append(channels, hardwareFactsCheckCapacity(read, decl)...)
	channels = append(channels, hardwareFactsCheckCMA(read, lookup, decl)...)
	channels = append(channels, hardwareFactsCheckKernelProjection(lookup)...)
	channels = append(channels, hardwareFactsCheckFileIdentity(lookup)...)
	channels = append(channels, hardwareFactsCheckSelinuxVendor(read, lookup)...)
	return hardwareFactsAggregate(out, channels)
}

// hardwareFactsEvidenceRows 摆出证据表：固定十行 + 三条「带了才露」的通道行。
//
// 后面三条没有进 hardwareKeys，因为字段集 31 及以前的报告采集时这三条通道还不存在：
// 放进固定列表会让那些报告凭空多一条 NOT_ARCHIVED 缺口，等于替历史编一次检测。
// 但带了就要露出来——哪怕 status 是 UNAVAILABLE，那正是「探针失败了」该被看见的样子；
// 也正因为要露，扣分明细里才点得到「策略来自别的厂商」「长度对不上」这些判决，
// 否则一份判决指不出是哪个字段，等于让人自己去翻参数表。
//
// 顺序（内核身份 → 策略指纹 → 文件长度）就是拆分前三处独立 append 的先后，不动。
func hardwareFactsEvidenceRows(lookup func(string) profileEvidence) []profileEvidence {
	rows := make([]profileEvidence, 0, len(hardwareKeys)+3)
	for _, key := range hardwareKeys {
		rows = append(rows, lookup(key))
	}
	for _, key := range []string{kernelProvenanceParameter, selinuxVendorParameter, fileIntegrityParameter} {
		if row := lookup(key); row.Status != "" && row.Status != "NOT_ARCHIVED" {
			rows = append(rows, row)
		}
	}
	return rows
}

// hardwareFactsAggregate 把各通道的结论汇总成标签。
//
// A conflict outranks agreement: one contradictory pair is enough to review. Every
// conflicting channel is published, not just the first, so the deduction ledger can
// name the exact branches that disagreed instead of inferring them.
//
// 聚合状态与 unset 通道**一起**发布，不许用其中一个代替另一个：`unset` 回答的是
// 「这条通道到底有没有跟什么东西比过」，即使另一条通道已经把状态定死，它仍然是真缺口。
// 第一版在 confirmed 分支上提前 return，unset basis 就此消失——那正是这个理由码
// 要修的「静默省略」缺陷。
//
// 所以入参带上 out：Evidence（以及将来任何由本体填好的字段）必须原样穿过去，
// 汇总只负责 State 与 Basis。
func hardwareFactsAggregate(out profileLabel, channels []channel) profileLabel {
	conflicts, confirmed, unset := []string{}, []string{}, []string{}
	for _, c := range channels {
		switch {
		case c.conflict:
			conflicts = append(conflicts, c.basis)
		case c.unset:
			unset = append(unset, c.basis)
		case c.confirmed:
			confirmed = append(confirmed, c.basis)
		}
	}
	if len(conflicts) > 0 {
		out.State = "hit"
		out.Basis = append(conflicts, unset...)
		return out
	}
	if len(confirmed) > 0 {
		out.State = "not_observed"
		out.Basis = append(confirmed, unset...)
		return out
	}
	// Nothing was compared because the registry has no expected value for this SoC. The
	// state stays insufficient — that part was always right — but the *reason* is now
	// nameable instead of being an unexplained blank. The basis carries the
	// `profile_unset:` prefix so the score layer can map it to the PROFILE_UNSET reason
	// without re-deriving anything.
	out.Basis = unset
	return out
}
