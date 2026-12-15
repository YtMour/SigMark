package main

// 内核通道的「文件身份」：内容之外的第二层证据。
//
// ## 为什么需要它（2026-12-03）
//
// 蓝方原来把 `/proc/cpuinfo`、`cpu_capacity`、`/proc/meminfo` 当成「红方碰不到的内核层」。
// 这个判断已经被推翻：自定义 ROM 在 bionic 的 `open()` 处按 uid 拦截，
// 就能让应用进程读到编造的内容，而 `adb shell`（uid 2000）读到真值。
// 实测见 本地专题文档 已勘误结论清单.md（不进版本库） §1。
//
// 也就是说：**内容是可以被编的**。继续用内容比对，红方只需要编得更像。
//
// ## 但拦截只编了内容，没编「这个文件是谁」
//
// 一次读文件不止产出字节，还产出这个字节属于哪个内核对象：
//
//   - `fstat(fd)`: st_dev / st_ino / st_size / st_blocks
//   - `stat(path)`: 路径侧的另一份元数据，必须和 fd 侧指向同一个对象
//   - `readlink("/proc/self/fd/N")`: 这个 fd 到底指向哪
//   - 同文件系统参考目录的 st_dev: procfs 的所有文件共享一个 dev
//
// 拦截 `open()` 返回一份 memfd，内容和真值可以一模一样，但这四项会立刻露馅：
// memfd 的 st_dev 是 tmpfs、st_size 是内容长度（而 procfs 恒为 0）、st_blocks 非零、
// readlink 出来是 `/memfd:xxx (deleted)` 而不是 `/proc/cpuinfo`。
//
// ## 为什么这比内容比对难对付
//
// 红方要掩盖它，必须在 `open()` 之外再拦 `fstat`、`stat`、`readlink` 三个符号，
// 而且要保证三者互相自洽 —— 其中 `stat` 是 Android 全局最热的符号之一，
// 全局拦截 `stat` 的副作用远比拦截三个 `/proc` 路径大。这不是「做不到」，
// 是「每多一项就多一处必须自洽的地方，而任何一处漏了都是硬证据」。
//
// **仍不是绝对**：libc 层能做到的事，装到 libc 里就都能做。彻底绕开这一层要靠
// 直接发系统调用（不经过 libc 的包装），那需要 NDK 增加一个 native 探针。
// 本轮没做，理由记在 docs/KERNEL-PROVENANCE.md 的「还没做的」一节。

import (
	"strconv"
	"strings"
)

const (
	// kernelProvenanceParameter 是承载这条证据的字段名。
	kernelProvenanceParameter = "environment.kernelProvenance"
	// 5 个探针，每个约 100–130 字符。
	kernelProvenanceMaxLen = 1024
	// path|fddev|fdino|size|blocks|statdev|statino|fsdev
	kernelProvenanceFieldCount = 8
)

// 依赖某条内核伪文件产出的参数。只有这几项需要因为「文件不是它声称的那个」而降级：
// 其余参数要么来自框架 API，要么来自 sysfs 的别的节点，与本证据无关。
var kernelProvenanceDependents = map[string][]string{
	"/proc/cpuinfo": {"cpu.cpuInfo", "cpu.cpuParts"},
	"/proc/meminfo": {"memory.kernelMemTotal", "memory.cmaTotal"},
}

const kernelCapacityPrefix = "/sys/devices/system/cpu/"
const kernelCapacitySuffix = "/cpu_capacity"

// kernelProbe 是一个探针的完整身份快照。
type kernelProbe struct {
	Path    string
	FDDev   uint64
	FDIno   uint64
	Size    uint64
	Blocks  uint64
	StatDev uint64
	StatIno uint64
	FSDev   uint64
}

// kernelProvenance 是解析结果。Present 与 Parsed 分开：前者回答「报告有没有带这一项」，
// 后者回答「带的东西能不能读」。旧报告是 Present=false（不问，也不算缺口），
// 带了垃圾是 Present=true/Parsed=false（要记成 unparseable，不能当成通过）。
//
// Skipped 是第三种「没结论」：探针**没跑**，不是跑坏了。采集端对每个探针单独取身份，
// 取不到就跳过它、不编占位值（占位值会让「文件不存在」和「身份对不上」同形）；
// 跳过的那条以 `~path` 记在串尾。于是「这个内核版本没有 cpu7 的 cpu_capacity」
// 与「探针坏了」与「身份对不上」三件事各有自己的形状——B5 要的就是第一件。
type kernelProvenance struct {
	Present bool
	Parsed  bool
	Probes  []kernelProbe
	Skipped []string
}

// parseKernelProvenance 解析线上格式。任何一条探针写坏都让整体 Parsed=false：
// 半份身份证据比没有更糟 —— 它会让人以为剩下的都核对过。
func parseKernelProvenance(raw string) kernelProvenance {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return kernelProvenance{}
	}
	out := kernelProvenance{Present: true}
	for _, entry := range strings.Split(raw, ";") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		fields := strings.Split(entry, "|")
		if len(fields) != kernelProvenanceFieldCount {
			// `~path` 是跳过记录，不是坏行：采集端对取不到身份的探针记一条，
			// 串尾集中放。坏行与跳过记录必须分开认，否则一条 `~` 打头就废掉整份证据。
			if skipped, ok := strings.CutPrefix(entry, "~"); ok {
				skipped = strings.TrimSpace(skipped)
				if skipped == "" {
					return kernelProvenance{Present: true}
				}
				out.Skipped = append(out.Skipped, skipped)
				continue
			}
			return kernelProvenance{Present: true}
		}
		numbers := make([]uint64, 7)
		for i, cell := range fields[1:] {
			value, err := strconv.ParseUint(cell, 16, 64)
			if err != nil {
				return kernelProvenance{Present: true}
			}
			numbers[i] = value
		}
		path := fields[0]
		if !strings.HasPrefix(path, "/") {
			return kernelProvenance{Present: true}
		}
		out.Probes = append(out.Probes, kernelProbe{
			Path: path, FDDev: numbers[0], FDIno: numbers[1], Size: numbers[2],
			Blocks: numbers[3], StatDev: numbers[4], StatIno: numbers[5], FSDev: numbers[6],
		})
	}
	out.Parsed = len(out.Probes) > 0
	return out
}

func isProcFile(path string) bool {
	return strings.HasPrefix(path, "/proc/")
}

// verdict 判断一个探针拿到的到底是不是它声称的那个文件。
//
// 返回的 basis 是**给排查用的具体原因**，不是分类标签：读报告的人需要知道
// 「是 fd 指向别处」还是「size 不对」，因为这两种指向红方不同的遗漏点。
func (p kernelProbe) verdict() (bool, string) {
	// 路径侧和 fd 侧必须是同一个对象。这是最硬的一条：只拦 open() 的投影，
	// stat(path) 仍然报 procfs 的 ino，而 fstat(fd) 报 memfd 的 —— 两者必然不一致。
	if p.FDDev != p.StatDev || p.FDIno != p.StatIno {
		return false, "fd_stat_disagree"
	}
	// 同一个文件系统里 st_dev 必须一致。memfd 落在 tmpfs 上，dev 与 procfs/sysfs 都不同。
	if p.FDDev != p.FSDev {
		return false, "foreign_filesystem"
	}
	// procfs 与 sysfs 都不占数据块。memfd 会占。
	if p.Blocks != 0 {
		return false, "allocated_blocks"
	}
	// procfs 是动态生成的，内核口径的 st_size 恒为 0。有长度说明背后是个真实文件。
	if isProcFile(p.Path) && p.Size != 0 {
		return false, "proc_size"
	}
	return true, ""
}

// dependents 回答「这条伪文件被投影了，哪些参数跟着不可信」。
func (p kernelProbe) dependents() []string {
	if keys, ok := kernelProvenanceDependents[p.Path]; ok {
		return keys
	}
	if strings.HasPrefix(p.Path, kernelCapacityPrefix) && strings.HasSuffix(p.Path, kernelCapacitySuffix) {
		return []string{"cpu.cpuCapacity"}
	}
	return nil
}

// projected 列出所有判定失败的探针，顺序即线上顺序（报告要可复现）。
func (k kernelProvenance) projected() []kernelProbe {
	out := []kernelProbe{}
	for _, probe := range k.Probes {
		if ok, _ := probe.verdict(); !ok {
			out = append(out, probe)
		}
	}
	return out
}

// fdOnlyDisagreement 回答「这条不一致是不是只在 fd 侧」：fstat(fd) 指向别的文件系统，
// 而 stat(path) 仍看见真伪文件（StatDev==FSDev 且 StatIno 非零）——open() 被一层
// open 侧缓存服务着，stat() 没被碰。
//
// ## 为什么这一类不算投影（2026-12-15 语料校准）
//
// NE2213（stock OxygenOS）17 份采集 13 份翻：五条探针的 fd 全落在 rootfs 上**连续**
// 的 inode（一次采集 4c4-4c8，下一次 4d9-4dd，再下一次 8b9-8bd——每次五条连续），
// size 与真实内容长度逐条相符（capacity 4/4/5 字节、meminfo 0x50a、cpuinfo 0x768），
// stat 侧全是真伪文件，blocks=8。连续 inode 的小文件 + 内容长度与真机相符，是
// 「把伪文件读出来物化成 rootfs 小文件再服务 open()」的缓存层形状；libc 投影钩子
// 服务的是攻击者的内容，stat 侧要么一起被钩（fd 与 stat 一致、同属外来），要么
// 内容被换掉。本文件头那段「realProjectedProvenance 是真投影载荷」的旧注释就是
// 在这里错的：它把 dev=1 当 tmpfs，把缓存层的形状读成了钩子的形状。
//
// 残余洞记在总账：只钩 open 侧、把内容换成声明画像的钩子会留下同样的形状——
// 但那种钩子的 dependents 值与声明完全自洽，身份类是最后一道能看见它的防线。
func (p kernelProbe) fdOnlyDisagreement() bool {
	if p.FDDev == p.StatDev && p.FDIno == p.StatIno {
		return false
	}
	return p.StatDev == p.FSDev && p.StatIno != 0
}

// projectedAdversarial 从不一致集合里留下身份**不是** open 侧缓存类能解释的探针。
// 空集 = 翻的全是缓存类（NE2213 的形状）；非空 = 至少一条探针的 fd/stat 身份是外来的。
func (k kernelProvenance) projectedAdversarial() []kernelProbe {
	out := []kernelProbe{}
	for _, probe := range k.projected() {
		if !probe.fdOnlyDisagreement() {
			out = append(out, probe)
		}
	}
	return out
}

// kernelProvenanceOf 从参数里取出这条证据。
func kernelProvenanceOf(parameters []Parameter) kernelProvenance {
	for _, p := range parameters {
		if p.Group != "environment" || p.Key != "kernelProvenance" {
			continue
		}
		if p.Status != "AVAILABLE" || p.Value == nil {
			// 字段在但没值：接了这条通道却没拿到东西。与「没带」不同，
			// 这里要算 Present —— 否则「探针坏了」会被读成「旧报告」。
			return kernelProvenance{Present: true}
		}
		return parseKernelProvenance(*p.Value)
	}
	return kernelProvenance{}
}

// suppressProjectedKernelChannels 把「读到的不是内核，是投影」的那些参数降级成未读。
//
// ## 为什么是降级，不是判成矛盾
//
// 内容不可信 ≠ 内容与声明矛盾。这台机器到底是不是它声明的 SoC，我们**已经不知道了**——
// 因为唯一能回答的文件被换掉了。诚实的说法是「这条通道读不到」，
// 而不是「读到了一个不一样的值」。后者会凭空造出一条不一致，把「红方藏住了」
// 说成「红方露馅了」，方向正好相反。
//
// 真正的露馅由 kernel_projection 那条通道单独承担：它证明的不是「设备不对」，
// 而是「采集时内核没有回答，回答的是别的东西」。
//
// 返回新切片，不修改调用方的数据：同一份参数会同时被多个轴读过。
func suppressProjectedKernelChannels(parameters []Parameter) ([]Parameter, []kernelProbe) {
	projected := kernelProvenanceOf(parameters).projected()
	if len(projected) == 0 {
		return parameters, nil
	}
	affected := map[string]kernelProbe{}
	for _, probe := range projected {
		for _, key := range probe.dependents() {
			affected[key] = probe
		}
	}
	if len(affected) == 0 {
		return parameters, projected
	}
	out := make([]Parameter, len(parameters))
	copy(out, parameters)
	for i, p := range out {
		probe, hit := affected[p.Group+"."+p.Key]
		if !hit || p.Status != "AVAILABLE" {
			// 本来就没读到的东西不需要再降级，也不需要改写理由：
			// 覆盖一个真实的 NO_REGISTERED_LTE 之类的理由，会把两件事混成一件。
			continue
		}
		out[i].Status = "UNAVAILABLE"
		out[i].Reason = "INVALID_VALUE"
		out[i].Value = nil
		out[i].Note = "采集时 " + probe.Path + " 的文件身份与它声称的不一致（" + probe.Basis() + "），" +
			"内容不是内核给出的，按未读处理。"
	}
	return out, projected
}

// Basis 让上面那句说明能写出具体原因，而不是一个笼统的「被投影」。
func (p kernelProbe) Basis() string {
	_, basis := p.verdict()
	return basis
}

// kernelProjectionIn 回答「这次硬件冲突里有没有内核投影这一条」。
// 用精确相等而不是前缀匹配：`kernel_projection` 只有一种写法，
// 前缀匹配会把将来可能出现的 `kernel_projection_xxx` 之类误认成它。
func kernelProjectionIn(basis []string) bool {
	for _, b := range basis {
		if b == "kernel_projection" {
			return true
		}
	}
	return false
}

// fileIdentityIn 回答「这次冲突里有没有文件长度交叉校验这一条」。
// 精确相等，与 kernelProjectionIn 同理：前缀匹配会把将来的变体误认成它。
func fileIdentityIn(basis []string) bool {
	for _, b := range basis {
		if b == "file_identity_inconsistent" {
			return true
		}
	}
	return false
}

// foreignPolicyIn 回答「这次冲突里有没有策略厂商指纹这一条」，并回命中的家族名。
//
// 这一条与前缀匹配的 `foreign_profile:` 是两件事，不能合并：
// foreign_profile 说的是「实测值撞上了另一颗登记 SoC 的画像值」，
// foreign_policy 说的是「镜像的策略里写着另一个厂商的类型名」。前者可以被
// 「厂商口径不同」解释，后者不能——策略类型名是编译产物，改了系统起不来。
func foreignPolicyIn(basis []string) (bool, string) {
	const prefix = "foreign_policy:"
	for _, b := range basis {
		if family, ok := strings.CutPrefix(b, prefix); ok && family != "" {
			return true, family
		}
	}
	return false, ""
}
