package main

// 判据层：硬件声明的十一条通道，一条通道一个函数。
//
// ## 为什么判据仍然住在这个文件里（拆分时唯一没有自由度的决定）
//
// `basis_whitelist_coverage_test.go` 按**本文件的源码字面量**穷举「实际会发出的每一个
// basis」，再逐个喂给白名单，断言没有一条被漏登记。它的读法写死成
// `os.ReadFile("hardware_facts.go")`，所以它覆盖的正是这个文件名下的每一个
// `channel{... conflict ... basis: "..."}` 字面量。
//
// 把通道判据挪到 `hardware_facts_scan.go` 之类的文件里，那条守卫会**静默变窄**：
// 测试仍然绿着（甚至更绿，因为它什么都没扫到就直接失败——这次幸好它失败了），
// 而「新加一条冲突分支」不再有人替你检查白名单。守卫还在跑 ≠ 守卫还在保护。
//
// 所以分工是：**判据（会发出 basis 的那一层）留在本文件**，其余按职责外迁：
//
//	hardware_facts.go           ← 本文件。十一条通道的判据 + 通道结果类型。
//	                              只判「这条通道开口说什么」，不决定顺序、不决定最终状态。
//	hardware_facts_labels.go    label 本体（十来行顺序调用）+ 证据表 + 汇总，
//	                              加上 `hardwareKeys` 这份 wire order 清单。
//	hardware_facts_profile.go   登记表（SoC 画像 / 别名 / 实测阶梯表）+ 理由码前缀
//	                              + 把读数与声明变成画像的解析原语。
//	hardware_facts_ladder.go    频率阶梯（socFreq*）：唯一会反向给声明者定名的通道。
//
// ## 每条通道的写法约定（本批六次事故换来的）
//
//   - 前提先写，不成立就 `return nil`。原来这些前提是一条条叠起来的 if 缩进，
//     插一条新判据进去时没人看得出它是不是成了别人的子分支。
//   - 一个函数只回答一个问题，结论用 `[]channel` 返回；顺序与短路由 label 统一编排。
//   - 注释只写「为什么这么判」，不写「这个函数做什么」——后者看名字。

import (
	"math"
	"strings"
)

// hardwareFactsReader 是「读一个字段，只取 AVAILABLE 的值，否则空串」的视角。
//
// 单独起一个命名类型，是为了让每条通道的签名读起来还是「读一个字段」，而不是每行都
// 重复一遍 `func(string) string`；同时它也钉住了一件事：通道只允许通过这个视角看报告，
// RESTRICTED / UNAVAILABLE 的行在这里就已经是空串，任何一条通道都不可能「顺手」
// 把被拒绝的行当成值来用。
type hardwareFactsReader func(string) string

// channel 是一条通道的判定结果。
//
// 类型名保持 `channel`（原来是 `hardwareFactsLabel` 里的局部类型）有两个原因：
// 一是它确实只在这个包里当通道结果用，二是上面那份白名单守卫的正则按
// `channel{...}` 这个字面量扫源码——改名会让守卫失去保护面（注释见文件头）。
type channel struct {
	conflict  bool
	confirmed bool
	// unset marks a channel the declared SoC *does* register but whose expected value
	// was left blank. It is neither a conflict nor a confirmation: there is nothing to
	// compare against. Before this existed the channel was skipped silently, which made
	// an unmeasured expectation indistinguishable from a channel that had been checked
	// and agreed — the label reported not_observed for a question nobody asked.
	unset bool
	// basis names the branch that produced this channel. It is carried all the way
	// out to the label so a consumer never has to re-derive the reason: the score
	// layer needs to tell a foreign-profile identification apart from an ordinary
	// dispersion conflict, and guessing that by re-running this function with a
	// restricted evidence view was a second, weaker implementation of the same
	// question.
	basis string
}

// hardwareFactsScanRAM 判「四份内存读数彼此自洽吗」。
//
// 它是唯一不需要登记表的取值通道（离散度是读数之间的关系，不是与某个期望值的比较），
// 所以永远不会被 known 门控带走；在序列里排在声明通道之前。
//
// 三种「没得出冲突」的形状必须分开，因为修法不同：
//   - 只解析出不到两份读数   → 不开口（比较没有意见可发表）
//   - 解析失败（单位不认识） → unparseable:<字段>
//   - 解析成功但数值不可能   → implausible_value:<字段>
func hardwareFactsScanRAM(read hardwareFactsReader, lookup func(string) profileEvidence) []channel {
	ramKeys := []string{"memory.totalRam", "memory.physicalRam", "memory.kernelMemTotal"}
	var ram []float64
	var ramUnparseable []string
	var ramImplausible []string
	for _, key := range ramKeys {
		value, ok := gibValue(read(key))
		if ok {
			// Parsed, so the unit was understood. A figure too small to be a real RAM
			// reading is unusable for a dispersion comparison, but it is not a *parse*
			// failure, and filing it under UNPARSEABLE would be the same lie this patch
			// exists to remove — just pointed the other way.
			if value > 0.5 {
				ram = append(ram, value)
			} else {
				// 解析成功但数值不可能：不参与离散度比较，也**不许**静默。
				ramImplausible = append(ramImplausible, key)
			}
			continue
		}
		// A row that answered in a unit we cannot parse is not a row that never answered.
		// Before this arm the two were indistinguishable from here down: the value was
		// dropped, no channel was appended, and a device whose memory readings had all been
		// rewritten to junk was graded on its remaining channels alone — same value, same
		// band, same coverage and the same gap list as an untouched handset. Measured
		// 2026-11-27 on report c2bee523 (Pixel 6): all four memory values rewritten to
		// `not-a-size` moved nothing at all, because nothing was ever recorded.
		//
		// Only a row the archive actually filled is named. A report that never carried the
		// field is a different case and stays silent — the same line drawn between "no such
		// field" and "we asked and could not read the answer" that `unregistered_soc` and
		// `profile_unset` below already respect. A RESTRICTED or UNAVAILABLE row is also
		// silent here: it has a field state of its own, and the score layer already prices it.
		if row := lookup(key); row.Status == "AVAILABLE" && strings.TrimSpace(row.Value) != "" {
			ramUnparseable = append(ramUnparseable, key)
		}
	}
	channels := make([]channel, 0, 4)
	if len(ram) >= 2 {
		low, high := ram[0], ram[0]
		for _, value := range ram[1:] {
			low = math.Min(low, value)
			high = math.Max(high, value)
		}
		channels = append(channels, channel{conflict: (high-low)/high > 0.08, confirmed: (high-low)/high <= 0.08,
			basis: "ram_dispersion"})
	}
	// Published through the same `channels` list the rest of the label uses, so the basis
	// carries the fact. It is neither a conflict nor a confirmation, so it rides the `unset`
	// arm: `unset` already means "this channel contributed no verdict", and the prefix keeps
	// it out of PROFILE_UNSET, which means something else entirely.
	for _, key := range ramUnparseable {
		channels = append(channels, channel{unset: true, basis: unparseableBasisPrefix + key})
	}
	for _, key := range ramImplausible {
		channels = append(channels, channel{unset: true, basis: implausibleValuePrefix + key})
	}
	return channels
}

// hardwareFactsCheckUnregisteredSoc 判「声明了一颗我们不认识的 SoC」。
//
// 只在「声明里确实有 SoC 名字，但登记表查不到」时开口。两种情况必须分开：
// 报告压根没声明 → 没有可查的东西，补四个缺口等于把「这份旧报告没有这个字段」
// 编成「我们查过、失败了」；声明了却不认识 → 这是我们覆盖率上的缺口，要留记号。
//
// 记号的必要性：known 不为真时下面几条 registry 通道全部不执行，于是
// 「四个问题一个都没问」与「问了且一致」在标签上一模一样。补期望值不行——那是编事实；
// 把没问过的问号公布出来才行。
func hardwareFactsCheckUnregisteredSoc(read hardwareFactsReader, decl hardwareFactsDecl) []channel {
	if decl.known || !socDeclared(read) {
		return nil
	}
	// 后面跟的必须是**字段名**，不是通道名。
	//
	// 这里原来写的是 `cpu_core_set` / `gpu_family` / `cpu_capacity` / `cma_total`
	// 四个通道名，而下游 `basisKeys` 是按**证据行的 Key**（`cpu.cpuParts`、
	// `runtime.glesRenderer`…）去找行的，两套名字永远对不上，于是
	// 「这颗 SoC 我们根本没有参照值」这件事在报告里一个字都不出现——
	// 缺口代码写好了，触发不了。
	//
	// 通道名与字段名不是一回事，而这个仓库里两套并存是常态，所以映射写全：
	//   cpu_core_set   → cpu.cpuParts
	//   gpu_family     → runtime.glesRenderer
	//   cpu_capacity   → cpu.cpuCapacity
	//   cma_total      → memory.cmaTotal
	return []channel{
		{unset: true, basis: "unregistered_soc:cpu.cpuParts"},
		{unset: true, basis: "unregistered_soc:runtime.glesRenderer"},
		{unset: true, basis: "unregistered_soc:cpu.cpuCapacity"},
		{unset: true, basis: "unregistered_soc:memory.cmaTotal"},
	}
}

// hardwareFactsCheckCoreSet 判「读到的核心 part 集合是不是声明那颗 SoC 的」。
//
// Three outcomes, not two. Only a part the declared SoC does *not* have can prove a
// different chip, so that is the only arm allowed to conflict. A reading that is a
// proper subset proves nothing — /proc/cpuinfo can be truncated, and the registry
// lists distinct parts rather than core counts — so it is published as a gap. Exact
// equality is the only confirmation.
//
// Measured 2026-11-28: the old "any part hits" rule would pass a Tensor-G1 device
// declaring sm8350, because {0xd05, 0xd44} are shared between the two. That hole was
// unreachable while gs101 was the only fully-populated entry; registering real SoCs
// is exactly what makes overlapping core sets reachable, so the rule had to get
// stricter in the same batch.
func hardwareFactsCheckCoreSet(decl hardwareFactsDecl) []channel {
	parts := decl.parts
	if !decl.known || len(parts) == 0 {
		return nil
	}
	extra := false
	for part := range parts {
		if !decl.profile.cores[part] {
			extra = true
			break
		}
	}
	switch {
	case extra:
		return []channel{{conflict: true, basis: "cpu_core_set"}}
	case len(parts) == len(decl.profile.cores):
		return []channel{{confirmed: true, basis: "cpu_core_set"}}
	default:
		return []channel{{unset: true, basis: "profile_unset:cpu.cpuParts"}}
	}
}

// hardwareFactsCheckForeignCoreSet 是反向 MIDR 定名：声明的 SoC 我们不认识，
// 但实测的核集合恰好是某颗**登记过**的芯片的全部核。
//
// 没有这条，对手只要声明一颗没登记过的 SoC，就可以把 cpuCapacity/cmaTotal 改成
// 登记表外的值，让每一条硬件通道都沉默——本地专题文档 downgrade-attack-surface.md
// §2 记的正是这块残余攻击面。
//
// 这是**正面定名**，所以与 foreign-profile 的容量命中同走冲突支；判据要求
// 「全部量到的 part 都属于同一颗候选芯片」，多于候选的核（更新的芯片恰好共享几个核）
// 不会被误认。
func hardwareFactsCheckForeignCoreSet(decl hardwareFactsDecl) []channel {
	if decl.known || len(decl.parts) == 0 {
		return nil
	}
	if _, ok := foreignCores(decl.id, decl.parts); !ok {
		return nil
	}
	return []channel{{conflict: true, basis: "foreign_profile:cpu.cpuParts"}}
}

// hardwareFactsCheckGPUFamily 判「渲染器串属于声明那颗 SoC 的 GPU 族吗」。
//
// 占位词不是「换了一块 GPU」的证据：`unknown` 是驱动没给出字符串，不是另一片芯片。
// 2026-12-08 审计发现的 A 类反向缺陷：任何不在登记族里的字符串都走 `conflict: true`，
// 而 gpu_family 是身份级通道 → 直接 DECISIVE_PROFILE_UNMATCHED 压 D。
// 语料里 18 个取值都是真渲染器串，所以至今没炸；但一条诚实设备的驱动返回 `unknown`
// 就会被判成「换了芯片」。判据与 identity 一致：占位词归一为空 → 这条通道不参与。
//
// 一个渲染器串里连一个 ASCII 字母都没有（纯数字、纯标点）时，它不是 GPU 名字，
// 而是探针读到的垃圾。旧实现把它当「不在登记族里」→ 身份级冲突 → 直接压 D。
// 认不出与「换了芯片」不是一件事：这条记为 unparseable，由缺口说出来。
func hardwareFactsCheckGPUFamily(read hardwareFactsReader, decl hardwareFactsDecl) []channel {
	renderer := strings.ToLower(strings.TrimSpace(read("runtime.glesRenderer")))
	if !decl.known || usableIdentity(renderer) == "" {
		return nil
	}
	if !hasASCIILetter(renderer) {
		return []channel{{unset: true, basis: unparseableBasisPrefix + "runtime.glesRenderer"}}
	}
	hit := false
	for _, gpu := range decl.profile.gpus {
		if strings.Contains(renderer, gpu) {
			hit = true
			break
		}
	}
	return []channel{{conflict: !hit, confirmed: hit, basis: "gpu_family"}}
}

// hardwareFactsCheckCodename 判「设备码名与 overlay 镜像文件名是否指向同一台机器」。
//
// The overlay file name is a build artifact: it is written into the image, not
// read back from a property, so a rewritten codename leaves it untouched.
//
// 这条**不受 known 门控**：它比的是报告里两个字段之间的关系，与登记表认识哪颗 SoC 无关。
func hardwareFactsCheckCodename(read hardwareFactsReader) []channel {
	device, overlay := strings.TrimSpace(read("system.device")), strings.TrimSpace(read("environment.overlayDeviceCodename"))
	if device == "" || overlay == "" {
		return nil
	}
	same := identityComparableForm(device) == identityComparableForm(overlay)
	return []channel{{conflict: !same, confirmed: same, basis: "overlay_codename"}}
}

// hardwareFactsCheckCapacity 判 cpu_capacity 画像是不是声明那颗 SoC 的。
//
// Field set 24。容量画像由 SoC 自己的核布局决定；命中**另一颗**登记芯片是正面定名，
// 所以不给其它 SoC 猜期望值。
//
// Order matters and is not arbitrary: confirmed → foreign → mismatch → unset.
//   - 把 unset 放前面会静默杀掉所有 FOREIGN_PROFILE：除 gs101 外每条登记都没有
//     capacities，于是「正面定名」永远输给「我们没写下来该测多少」。
//   - mismatch 这一支曾经整支缺失：声明的 SoC 已登记、期望值也写了，读数却既不等于它、
//     也不等于任何别的登记值——旧实现什么都不 append。于是唯一登记完整的 gs101
//     （100/A）在 cpuCapacity 被改掉之后**也**是 100/A，差别只在两条 basis 不见了。
//     顺序被 score_profile_unset_test.go:120 钉死。
//
// foreign 支不要求 known 成立：正面定名是「这个实测值等于另一颗登记芯片的期望」，
// 不需要声明本身可解析才成立。把这一支门控起来曾经是一次真实的误判——
// 对手只要把声明的 SoC 改成任意没登记过的名字，实测通道就全落进 unregistered_soc 缺口，
// 只剩 ram_dispersion 与 overlay_codename 还能说话，够 30 分的通道冲突、但永远够不到
// 决定性的 FOREIGN_PROFILE 压档。2026-11-26 实测：同一台 Pixel 6 伪装成没登记的小米是
// D 档，伪装成同样没登记的三星就是 B 档，两次的实测硬件一模一样。
//
// 同上：`unknown` 这类占位值不是「算力权重改过」，它只是没读到。
func hardwareFactsCheckCapacity(read hardwareFactsReader, decl hardwareFactsDecl) []channel {
	capacity := strings.TrimSpace(read("cpu.cpuCapacity"))
	if usableIdentity(capacity) == "" {
		return nil
	}
	switch {
	case decl.known && decl.profile.capacities == capacity:
		return []channel{{confirmed: true, basis: "cpu_capacity"}}
	case foreignProfile(decl.id, capacity, func(p socProfile) string { return p.capacities }):
		return []channel{{conflict: true, basis: "foreign_profile:cpu.cpuCapacity"}}
	case decl.known && decl.profile.capacities != "":
		return []channel{{conflict: true, basis: "cpu_capacity_mismatch"}}
	case decl.known && decl.profile.capacities == "":
		return []channel{{unset: true, basis: "profile_unset:cpu.cpuCapacity"}}
	}
	return nil
}

// hardwareFactsCheckCMA 判预留连续内存池是不是声明那颗 SoC 的。
//
// 与 capacity 同一套四支顺序（confirmed → foreign → mismatch → unset），理由相同：
// 把 unset 放前面会静默杀掉所有 FOREIGN_PROFILE，而 cmaMiB 只有 gs101 登记过；
// mismatch 这一支曾经缺失，2026-11-26 实测：单独改掉 memory.cmaTotal，
// 一颗登记完整、写全期望值的 SoC 会留下空的 basis 数组。
//
// 「解析失败」必须单独一支：原来的 `if cma, ok := ...; ok` 写法让 `!ok` 分支
// 根本看不到那一行其实回答了——guarded by ok 的 switch 永远看不见「答了但我们读不懂」。
// 与 hardwareFactsScanRAM 同一个缺陷、同一个修法，而且两处都得修：它们独立失效——
// 2026-11-27 实测，只破坏 cmaTotal 就能把 foreign_profile 支整条静默掉，
// 效果与把三份内存读数全破坏一样彻底。
func hardwareFactsCheckCMA(read hardwareFactsReader, lookup func(string) profileEvidence, decl hardwareFactsDecl) []channel {
	cma, cmaOK := cmaValue(read("memory.cmaTotal"))
	if !cmaOK {
		// 只在报告真的填了这一行时才点名；「没带」与「答了但读不懂」是两件事。
		if row := lookup("memory.cmaTotal"); row.Status == "AVAILABLE" && strings.TrimSpace(row.Value) != "" {
			return []channel{{unset: true, basis: unparseableBasisPrefix + "memory.cmaTotal"}}
		}
		return nil
	}
	switch {
	case decl.known && decl.profile.cmaMiB == cma:
		return []channel{{confirmed: true, basis: "cma_total"}}
	case foreignProfile(decl.id, cmaText(cma), func(p socProfile) string {
		if p.cmaMiB == 0 {
			return ""
		}
		return cmaText(p.cmaMiB)
	}):
		return []channel{{conflict: true, basis: "foreign_profile:memory.cmaTotal"}}
	case decl.known && decl.profile.cmaMiB != 0:
		return []channel{{conflict: true, basis: "cma_total_mismatch"}}
	case decl.known && decl.profile.cmaMiB == 0:
		return []channel{{unset: true, basis: "profile_unset:memory.cmaTotal"}}
	}
	return nil
}

// hardwareFactsCheckKernelProjection 判「这些值到底是不是内核给的」。
//
// 2026-12-03 之前这个区别不存在——那时没人能在应用进程里换掉 /proc 的内容。
// 自定义 ROM 在 bionic open() 处按 uid 投影之后，「值对得上」不再等于「内核说了这句话」。
//
// 四种结果，与其它通道语义一致：
//   - 没带（旧报告）        → 什么都不追加：没有这条通道的年代不存在这个问题，
//     补一个缺口等于替旧报告编一次检测
//   - 带了但没拿到          → probe_failed：探针失败，重采可能有用
//   - 带了但读不懂          → unparseable：客户端拼串的代码错了，重采一定没用
//   - 投影命中 / 全部核对通过 → kernel_projection 的 conflict / confirmed
func hardwareFactsCheckKernelProjection(lookup func(string) profileEvidence) []channel {
	provenance := kernelProvenance{}
	row := lookup(kernelProvenanceParameter)
	switch {
	case row.Status == "" || row.Status == "NOT_ARCHIVED":
		// 旧报告没有这一项，什么都不追加：给它补一个缺口等于替旧报告编一次检测。
		return nil
	case row.Status != "AVAILABLE" || strings.TrimSpace(row.Value) == "":
		// 字段在、但没拿到：探针失败。这与「没带」是两件事，要留成缺口。
		provenance = kernelProvenance{Present: true}
	default:
		provenance = parseKernelProvenance(row.Value)
	}
	switch {
	case !provenance.Present:
		return nil
	case !provenance.Parsed:
		// 两种「没拿到结论」，修法完全不同，所以不能共用一个前缀：
		//
		//   - 值是空白（trim 后为空）：客户端连串都没拼出来，探针一个都没成功。
		//     要查权限、查路径、查 ROM 有没有删掉这些文件。**重采可能有用。**
		//   - 有内容但形状读不懂：客户端拼串的代码错了。**重采一定没用**，
		//     它会原样再错一次。
		//
		// 以前两者都是 unparseable:，运维看到同一个词、做同一件事，
		// 而其中一半情况下那件事是白做的。
		//
		// 注意不能用 `len(provenance.Probes) == 0` 判断：解析失败时
		// parseKernelProvenance 返回的是 `{Present:true}`，Probes 也是空的，
		// 于是「空串」和「garbage」会落进同一支。必须在**解析前**看原始值。
		if strings.TrimSpace(row.Value) == "" {
			return []channel{{unset: true, basis: "probe_failed:" + kernelProvenanceParameter}}
		}
		return []channel{{unset: true, basis: unparseableBasisPrefix + kernelProvenanceParameter}}
	}
	// 2026-12-15 语料校准：不一致分两类，只有「身份类」才算投影。
	//
	// open 侧缓存类（fdOnlyDisagreement）：fd 落在 rootfs 的缓存小文件上，stat 侧
	// 仍是真伪文件，缓存内容长度与真机相符——NE2213 十三份采集的形状（每次五条
	// 连续 inode、size 逐条等于真实内容长度）。这一类读数内容没被换过，是缓存层
	// 物化了伪文件读；记 probe_failed 缺口：重采可能有用，NE2213 那 4 份干净采集
	// 就是重采的证据。
	// 身份类（fd 或 stat 至少一侧是外来文件系统）才是钩子/投影的形状：冲突 + 压档。
	projected := provenance.projected()
	var channels []channel
	switch {
	case len(projected) == 0:
		channels = append(channels, channel{confirmed: true, basis: "kernel_projection"})
	case len(provenance.projectedAdversarial()) == 0:
		channels = append(channels, channel{unset: true, basis: "probe_failed:" + kernelProvenanceParameter})
	default:
		channels = append(channels, channel{conflict: true, basis: "kernel_projection"})
	}
	// B5：探针没跑是第三种「没结论」。采集端对取不到身份的探针跳过它、不编占位值，
	// 跳过记录以 `~path` 记在串尾。于是「这个内核版本没有这条伪文件」与「探针坏了」
	// 与「身份对不上」三件事各有自己的形状：核对过的探针照旧给 confirmed/conflict，
	// 没跑的那几条另记一条 probe_skipped 缺口——重采对它没用（文件不在这个内核上），
	// 查内核版本才有用。
	if len(provenance.Skipped) > 0 {
		channels = append(channels, channel{unset: true, basis: "probe_skipped:" + kernelProvenanceParameter})
	}
	return channels
}

// hardwareFactsCheckFileIdentity 判「读到的字节是不是 stat 描述的那个对象」。
//
// 字段集 34。它抓一个很具体的失误：libc 换了 open() 的返回内容、忘了改 stat 的 st_size。
//
// 四种结果：带了且全部一致 → confirmed；带了且有任一不一致 → conflict（决定性）；
// 没带（旧报告）→ 什么都不追加，不替历史编一次检测；带了但解析不了 →
// unset + unparseable 前缀，绝不当作通过。
func hardwareFactsCheckFileIdentity(lookup func(string) profileEvidence) []channel {
	fi := fileIntegrityFromRow(lookup(fileIntegrityParameter))
	domain := fileIntegrityDomainFromRow(lookup(fileIntegrityParameter))
	switch {
	case !fi.Present && !domain.Present:
		return nil
	case fi.Present && !fi.Parsed && !domain.Parsed:
		return []channel{{unset: true, basis: unparseableBasisPrefix + fileIntegrityParameter}}
	case len(fi.mismatches()) > 0 || (domain.Parsed && len(domain.mismatches()) > 0):
		// 两类不一致共用一个通道：它们回答同一个问题（读到的对象是不是这个路径该有的那个），
		// 分开列会让同一台机器因为同一件事扣两次分。
		return []channel{{conflict: true, basis: "file_identity_inconsistent"}}
	case (fi.Present && !fi.Parsed && domain.Parsed) || (domain.Present && !domain.Parsed && fi.Parsed):
		// 一半读懂了、另一半**带了却读不懂**：已解析的那一半确实核过（confirmed），
		// 但另一半必须单独记成 unparseable，让缺口把它点出来。
		//
		// 2026-12-08 审计：旧实现落进下面那个 `fi.Parsed || domain.Parsed` 分支，只留了一条
		// confirmed —— 半份证据被当成了整条通道「核过且一致」。
		return []channel{
			{confirmed: true, basis: "file_integrity"},
			{unset: true, basis: unparseableBasisPrefix + fileIntegrityParameter},
		}
	case fi.Parsed || domain.Parsed:
		return []channel{{confirmed: true, basis: "file_integrity"}}
	}
	return nil
}

// hardwareFactsCheckSelinuxVendor 判「这个镜像属于哪家厂商」。
//
// 它与上面两条内核通道问的不是同一件事：那两条问「值对不对」，这条问「镜像属于谁」。
// 单独一条，是因为它能答出内核通道答不出的东西——**当内容已经被投影、值又编得完全自洽时，
// 镜像里还有没被编的东西**。
//
// 四种状态（见 本地专题文档 SELinux策略采集设计建议.md（不进版本库） §5.3）：
//
//	CONFIRMED      声明家族在策略里命中 → confirmed
//	FOREIGN_POLICY 命中的是**别的**家族  → conflict，决定性
//	AMBIGUOUS      只有歧义词（mali 之类）命中 → unset，不指认
//	UNSET          读不到 / 解析不了        → unset，沉默绝不等于通过
func hardwareFactsCheckSelinuxVendor(read hardwareFactsReader, lookup func(string) profileEvidence) []channel {
	sel := selinuxVendorFromRow(lookup(selinuxVendorParameter))
	if !sel.Present {
		return nil
	}
	_, _, family := declaredSocFamily(read)
	switch {
	case !sel.Parsed:
		return []channel{{unset: true, basis: unparseableBasisPrefix + selinuxVendorParameter}}
	case family == "":
		// 声明 SoC 未登记 → 没有可对的家系。但「命中了某个已登记家族」仍然是
		// 一个正面观察，所以记下来而不判冲突：我们不知道它该是哪家，只知道它像哪家。
		return []channel{{unset: true, basis: "unregistered_soc:" + selinuxVendorParameter}}
	}
	// 先看本家族：阈值 1，它不指控任何人。
	if len(sel.confirmedFamily(family)) > 0 {
		return []channel{{confirmed: true, basis: "selinux_vendor"}}
	}
	// 再看别的家族：阈值 5，它是压档依据，单个 token 的巧合不能定罪。
	foreign := sel.foreignFamilies(family)
	switch {
	case len(foreign) > 0:
		return []channel{{conflict: true, basis: "foreign_policy:" + sortedFamilyNames(foreign)[0]}}
	case sel.onlyAmbiguousPresent():
		// 命中的全是 mali / tensor：这两个词不属于任何一家，再读一万次
		// 也还是这个答案。与下面的「次数不够」分开报，因为修法不同——
		// 那个补采有用，这个补采没用。
		return []channel{{unset: true, basis: "ambiguous_tokens:" + selinuxVendorParameter}}
	case sel.anyTokenPresent():
		// 有可指认的厂商词出现，但既不够确认本家族、也不够指控别的家族
		// （计数都在 1–4 之间）。这是真正的「不足以判定」：不能算确认，也不能算清白。
		return []channel{{unset: true, basis: "below_attribution_floor:" + selinuxVendorParameter}}
	default:
		// 读了文件但一个厂商词都没有：也是信息缺失，不是清白。
		return []channel{{unset: true, basis: "profile_unset:" + selinuxVendorParameter}}
	}
}
