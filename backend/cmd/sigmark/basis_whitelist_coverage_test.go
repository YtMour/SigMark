package main

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// 白名单必须覆盖 hardware_facts.go 里**实际会发出的每一个冲突 basis**。
//
// ## 这条测试防的是白名单最危险的失败模式
//
// `conflictBasisOf` 的默认值是「不指控」。所以漏登记一个真冲突 → 漏判。
// 而漏判在报告上的表现是「这台设备没问题」，比误判更难发现。
//
// ## 怎么做到穷举
//
// 直接扫 `hardware_facts.go` 的源码，把所有 `conflict: true` 旁边出现的
// basis 字符串抓出来，逐个喂给 `conflictBasisOf`，断言它被认成冲突。
//
// 这样做的意义：**新增一条冲突分支时，即使忘了更新白名单，这条测试会红**。
// 手工维护的期望清单做不到这一点——它只覆盖写下来的那些。
func TestConflictBasisWhitelistCoversEveryProducer(t *testing.T) {
	source := readHardwareFactsSource(t)

	// 抓 `basis: "xxx"` 与 `basis: "prefix:" + ...` 两种形态。
	//
	// 正则刻意宽松：只要**同一个 channel 字面量**里出现 conflict 与 basis 就算。
	// 因为 conflict 的写法不止一种：
	//   channel{conflict: true,  basis: "cpu_core_set"}
	//   channel{conflict: !hit, confirmed: hit, basis: "gpu_family"}   ← 三态
	//   channel{conflict: true,  basis: "foreign_policy:" + ...}       ← 前缀
	// 写死成 `conflict: true,\s*basis:` 会漏掉三态那一种，而漏掉的表现正是
	// 「这条测试变成摆设」——它绿着，但什么都没检查。
	channelLiteral := regexp.MustCompile(`channel\{[^}]*conflict:[^}]*basis:\s*"([^"]+)"`)
	prefixSplit := regexp.MustCompile(`^([a-z_]+:)$`)

	produced := map[string]bool{}
	prefixes := map[string]bool{}
	for _, m := range channelLiteral.FindAllStringSubmatch(source, -1) {
		if p := prefixSplit.FindStringSubmatch(m[1]); p != nil {
			prefixes[p[1]] = true
			continue
		}
		produced[m[1]] = true
	}

	if len(produced) == 0 {
		t.Fatal("没从 hardware_facts.go 抓到任何冲突 basis：正则失效了，这条测试会变成摆设")
	}

	// 每一个字面量 basis 都必须被白名单认成冲突 —— **除了刻意排除的那一个**。
	//
	// overlay_codename 也是 `conflict: true` 发出的，但它**故意**不进 30 分那一档：
	// 它按 15 分单独计价，混进来等于同一件事收两次（R2）。
	// 所以它是「会发出冲突、但不算通道冲突」的唯一一个，必须在这里显式豁免。
	deliberatelyPricedSeparately := map[string]bool{
		"overlay_codename": true,
	}
	names := make([]string, 0, len(produced))
	for name := range produced {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if deliberatelyPricedSeparately[name] {
			// 反向断言：它确实不该被认成冲突。
			if conflicts, _ := conflictBasisOf([]string{name}); len(conflicts) != 0 {
				t.Errorf("%q 单独计价，不该进 30 分的通道冲突", name)
			}
			continue
		}
		conflicts, unclassified := conflictBasisOf([]string{name})
		if len(conflicts) != 1 {
			t.Errorf("hardware_facts.go 会发出 conflict basis %q，但白名单不认它 → 漏判。\n"+
				"要么加进 conflictBasisOf 的 exact 表，要么加进 deliberatelyPricedSeparately 并说明理由。", name)
		}
		if len(unclassified) != 0 {
			t.Errorf("%q 是真冲突，不该落进「未归类」：%v", name, unclassified)
		}
	}

	// 每一个前缀都要能被白名单匹配（用一个合成实例试）。
	for prefix := range prefixes {
		instance := prefix + "cpu.cpuParts"
		conflicts, _ := conflictBasisOf([]string{instance})
		if len(conflicts) != 1 {
			t.Errorf("hardware_facts.go 会发出 %q 开头的冲突 basis，但白名单不认它 → 漏判。", prefix)
		}
	}

	// 反向：白名单里写了一个 hardware_facts.go 从不发出的名字 —— 死条款。
	// 死条款不危险，但它会让人以为某条分支还在用。
	// 只检查 exact 表里的名字（前缀类没法静态验证）。
	for _, name := range []string{
		"ram_dispersion", "cpu_core_set", "gpu_family",
		"cpu_capacity_mismatch", "cma_total_mismatch",
		"kernel_projection", "file_identity_inconsistent",
	} {
		if !produced[name] {
			t.Errorf("白名单里的 %q 在 hardware_facts.go 里找不到对应的 conflict 分支：死条款？", name)
		}
	}
}

// readHardwareFactsSource 读 hardware_facts.go 的源码。
func readHardwareFactsSource(t *testing.T) string {
	t.Helper()
	// **扫整个包，不只扫 hardware_facts.go。**
	// 2026-12-09 拆上帝模块时，这个文件被拆成 hardware_facts.go / _labels / _profile / _ladder 四份。
	// 原来写死读单文件的后果是：判据被挪走一部分，这条守卫**静默变窄**（还是绿的，但看不见了）。
	// 当时为了让守卫不红，拆分者被迫把所有 basis 字面量留在原文件里——那是让代码迁就测试，
	// 方向反了。改成遍历包内全部非测试源文件：以后谁再挪判据，守卫自己跟过去。
	paths, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatalf("枚举包内源文件失败：%v", err)
	}
	var builder strings.Builder
	scanned := 0
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("读 %s 失败：%v", path, err)
		}
		scanned++
		builder.Write(data)
		builder.WriteString("\n")
	}
	if scanned == 0 {
		t.Fatalf("一个源文件都没扫到——守卫失去保护面")
	}
	return builder.String()
}

// 反过来：hardware_facts.go 里每一个 `unset: true` 的 basis 前缀，
// 都必须在 isUndecidedBasis 的清单里。
//
// 否则白名单会把它当「未归类」——那不是指控，是一条噪音告警。
// 噪音比指控轻，但仍然让人去查一个不存在的问题。
func TestUndecidedPrefixesCoverEveryUnsetProducer(t *testing.T) {
	source := readHardwareFactsSource(t)
	prefixed := regexp.MustCompile(`unset:\s*true,\s*\n?\s*basis:\s*"([a-z_]+:)"\s*\+`)
	found := map[string]bool{}
	for _, m := range prefixed.FindAllStringSubmatch(source, -1) {
		found[m[1]] = true
	}
	if len(found) == 0 {
		t.Fatal("没抓到任何 unset 前缀：正则失效")
	}
	known := map[string]bool{}
	for _, prefix := range undecidedBasisPrefixes() {
		known[prefix] = true
	}
	for prefix := range found {
		if !known[prefix] {
			t.Errorf("hardware_facts.go 会发出 %q 开头的 unset basis，但它不在 undecidedBasisPrefixes 里 → "+
				"会被报成「未归类」（噪音告警）", prefix)
		}
	}
	_ = filepath.Join // 保留 import，路径工具将来会用到
	_ = strings.TrimSpace
}
