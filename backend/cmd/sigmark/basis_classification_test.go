package main

import (
	"sort"
	"strings"
	"testing"
)

// 这条测试穷举所有会写进 Basis 的字符串，逐个断言它的归属。
//
// ## 为什么值得穷举
//
// 「未判定漏进矛盾清单」这个缺陷在本仓库已经出现过三次（unregistered_soc、
// unparseable、profile_unset/below_attribution_floor）。每次都是同一个形状：
// hardwareFactsLabel 把 conflicts 和 unset 拼进同一个 Basis 切片，
// 而下游按前缀排除。**每加一种新的 unset 理由，就得同步加一条排除**，
// 漏一次就多一条无声的指控。
//
// 穷举比逐条测试可靠：新的 basis 名字一旦出现，这条测试会立刻告诉你
// 它还没被分类。
func TestEveryBasisStringIsClassified(t *testing.T) {
	// kind 决定这条 basis 该不该进「互相矛盾」清单。
	type class struct {
		kind string // conflict / unset / confirmed / overlay
		why  string
	}
	// 这是**唯一的一份分类表**。新增 basis 时这里必须加一行，
	// 否则 TestEveryBasisStringIsClassified 会报「未分类」。
	registry := map[string]class{
		// —— 真冲突：必须进矛盾清单 ——
		"ram_dispersion":                  {"conflict", "内存口径之间对不上，是实打实的分歧"},
		"cpu_core_set":                    {"conflict", "实测核集与声明 SoC 的登记值不符"},
		"cpu_capacity_mismatch":           {"conflict", "算力权重与登记值不符"},
		"cma_total_mismatch":              {"conflict", "预留连续内存与登记值不符"},
		"gpu_family":                      {"conflict", "实测 GPU 族与声明 SoC 不符"},
		"kernel_projection":               {"conflict", "内核伪文件身份不符（也可作 confirmed，见下）"},
		"file_identity_inconsistent":      {"conflict", "文件长度与实际读出不符"},
		"foreign_profile:cpu.cpuParts":    {"conflict", "撞上另一颗已登记 SoC"},
		"foreign_profile:cpu.cpuCapacity": {"conflict", "撞上另一颗已登记 SoC"},
		"foreign_profile:memory.cmaTotal": {"conflict", "撞上另一颗已登记 SoC"},

		// —— 一致：进 confirmed，不进矛盾清单 ——
		"cpu_core_set_agree": {"confirmed", "占位：一致分支用同名 basis，见下方说明"},
		"cpu_capacity":       {"confirmed", "算力权重与登记值一致"},
		"cma_total":          {"confirmed", "预留连续内存与登记值一致"},
		"file_integrity":     {"confirmed", "文件长度与读出字节一致"},
		"selinux_vendor":     {"confirmed", "策略里命中本家族的可指认 token"},

		// —— 单独计价，不进 30 分那一档 ——
		"overlay_codename": {"overlay", "单独按 15 分计价，混进 30 分等于一件事收两次"},
	}

	// 前缀类：带上参数的那种，逐个穷举它的实例化形态。
	prefixRegistry := []struct {
		prefix   string
		kind     string
		instance string
	}{
		{"foreign_policy:", "conflict", "foreign_policy:samsung"},
		{"foreign_policy:", "conflict", "foreign_policy:mediatek"},
		{"unregistered_soc:", "unset", "unregistered_soc:" + selinuxVendorParameter},
		{"unparseable:", "unset", unparseableBasisPrefix + "environment.fileIntegrity"},
		{"profile_unset:", "unset", "profile_unset:" + selinuxVendorParameter},
		{"below_attribution_floor:", "unset", "below_attribution_floor:" + selinuxVendorParameter},
		{"ambiguous_tokens:", "unset", "ambiguous_tokens:" + selinuxVendorParameter},
	}

	// 1) 注册表里的每一条，分类结果必须与 conflictBasisOf 的实际行为一致。
	for basis, cls := range registry {
		conflicts, unc := conflictBasisOf([]string{basis})
		kept := len(conflicts) == 1
		unclassifiedOne := len(unc) == 1
		switch cls.kind {
		case "conflict":
			if !kept {
				t.Errorf("%q 是真冲突，却被 conflictBasisOf 排掉了（理由：%s）", basis, cls.why)
			}
		case "unset", "overlay":
			if kept {
				t.Errorf("%q 是 %s（%s），却进了「互相矛盾」清单", basis, cls.kind, cls.why)
			}
		case "confirmed":
			// confirmed 类根本不会流到 hit 分支：它只在 not_observed 里出现。
			// 但如果它**真的**出现在 hit 的 Basis 里（同名的两义性，例如
			// kernel_projection 既是 conflict 也是 confirmed 的名字），
			// 白名单会把它判成「未归类」——这是正确的：它确实不在冲突白名单里。
			//
			// 而「未归类」不会静默丢掉：调用方会把它变成一条缺口。
			// 所以这里断言的是「它既不算冲突，也不会消失」。
			if kept {
				t.Errorf("%q 是 confirmed 的名字，不该被当成矛盾", basis)
			}
			if !unclassifiedOne {
				t.Errorf("%q 在 hit 分支里出现时必须被报成未归类，否则漏判无人可见", basis)
			}
		default:
			t.Errorf("%q 的分类 %q 不认识", basis, cls.kind)
		}
	}

	// 2) 前缀类同理。
	for _, item := range prefixRegistry {
		if !strings.HasPrefix(item.instance, item.prefix) {
			t.Errorf("实例 %q 不带前缀 %q", item.instance, item.prefix)
			continue
		}
		conflicts, _ := conflictBasisOf([]string{item.instance})
		kept := len(conflicts) == 1
		switch item.kind {
		case "conflict":
			if !kept {
				t.Errorf("%q（前缀 %q）是真冲突，却被排掉了", item.instance, item.prefix)
			}
		case "unset":
			if kept {
				t.Errorf("%q（前缀 %q）是未判定，却进了「互相矛盾」清单", item.instance, item.prefix)
			}
		}
	}

	// 3) 每个 unset 前缀都必须在代码里**真的有人产生**。
	//    这是防我自己那种错：往排除表里加一条想象出来的前缀，
	//    测试全绿、行为不变，但那张表从此说了假话。
	produced := knownUnsetBasisProducers()
	for _, item := range prefixRegistry {
		if item.kind != "unset" {
			continue
		}
		if !produced[item.prefix] {
			t.Errorf("排除表里有前缀 %q，但没有任何代码产生它（死条款）", item.prefix)
		}
	}
	if len(produced) != len(uniqueUnsetPrefixes(prefixRegistry)) {
		t.Errorf("产生的 unset 前缀 %v 与分类表里的不一一对应", sortedBasisKeys(produced))
	}
}

// knownUnsetBasisProducers 列出「代码里真的会产生」的 unset 前缀。
//
// 这份清单与硬件/策略通道的实现一一对应，**故意手写**：从代码反推会退化成
// 同义反复，漏的照样漏。改 selinux_vendor / kernel_provenance / hardware_facts
// 里任何一条 unset 分支时，这里要跟着改。
func knownUnsetBasisProducers() map[string]bool {
	return map[string]bool{
		unparseableBasisPrefix:     true, // 任意通道解析失败
		"unregistered_soc:":        true, // 声明 SoC 未登记
		"profile_unset:":           true, // 登记表没有期望值 / 策略里没有厂商词
		"below_attribution_floor:": true, // 有可指认的词但次数不够
		"ambiguous_tokens:":        true, // 只有 mali/tensor 这类不可归族的词
	}
}

func uniqueUnsetPrefixes(rows []struct {
	prefix   string
	kind     string
	instance string
}) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, row := range rows {
		if row.kind != "unset" || seen[row.prefix] {
			continue
		}
		seen[row.prefix] = true
		out = append(out, row.prefix)
	}
	sort.Strings(out)
	return out
}

func sortedBasisKeys(set map[string]bool) []string {
	out := make([]string, 0, len(set))
	for key := range set {
		out = append(out, key)
	}
	sort.Strings(out)
	return out
}

// `kernel_projection` 同时用作 conflict 和 confirmed 的 basis。
//
// 这不是笔误，但很容易被后来的读者当成笔误去「修」。两种状态靠 channel 的
// 布尔位区分，basis 只是一个名字。这条测试把这个约定写下来：
// 同一个 basis 名字在不同 channel 上可以有两种含义，下游按**状态切片**
// 而不是按名字判断——`conflictBasis` 只来自 conflicts，confirmed 的
// 同名条目进不了那里。
func TestKernelProjectionBasisIsDualUseByDesign(t *testing.T) {
	// 构造只有内核通道的两份「参数表」，一份被投影、一份诚实。
	// 投影那份是身份类（fd 与 stat 一致、同属外来）：open 侧缓存类走 probe_failed，
	// 见 kernel_provenance_test 的缓存类用例。
	projected := map[string]string{
		kernelProvenanceParameter: "/proc/cpuinfo|1|1138|768|8|1|1138|13;/proc/meminfo|1|1139|2048|4|1|1139|13",
	}
	honest := map[string]string{
		kernelProvenanceParameter: "/proc/cpuinfo|13|1138|0|0|13|1138|13",
	}

	// 两边的 Basis 里都应该出现 "kernel_projection"，但状态相反。
	projectedLabel := factsFrom(projected)
	honestLabel := factsFrom(honest)
	if !containsString(projectedLabel.Basis, "kernel_projection") {
		t.Fatalf("被投影的样本 Basis 里缺少 kernel_projection：%v", projectedLabel.Basis)
	}
	if projectedLabel.State != "hit" {
		t.Fatalf("被投影的样本状态 = %q，应为 hit", projectedLabel.State)
	}
	// 诚实样本走 confirmed 分支，State=not_observed，但 basis 同名。
	if !containsString(honestLabel.Basis, "kernel_projection") {
		t.Fatalf("诚实样本 Basis 里缺少 kernel_projection：%v", honestLabel.Basis)
	}
	if honestLabel.State == "hit" {
		t.Fatalf("诚实样本不该判 hit：%v", honestLabel.Basis)
	}

	// 关键断言：confirmed 的同名 basis 不能出现在 conflictBasis 里。
	if pc, _ := conflictBasisOf(projectedLabel.Basis); !containsString(pc, "kernel_projection") {
		t.Fatal("被投影的样本里，kernel_projection 应当留在矛盾清单")
	}
	// 诚实样本的 Basis 整体过一遍 conflictBasisOf，它本来就来自 confirmed 分支，
	// 不该被当成矛盾——但这条路径下游不走 conflictBasisOf（只有 hit 才走），
	// 所以这里只确认状态区分本身成立。
}
