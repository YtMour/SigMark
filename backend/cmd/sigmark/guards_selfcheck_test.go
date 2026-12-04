package main

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// 守卫有效性自检：这条测试**证明其他守卫不是摆设**。
//
// ## 为什么需要它
//
// 这个仓库反复出现同一类事故：一条测试绿着，但它检查的东西没有用
// （断言的是通道名而生产写的是字段名；断言「上限提高了」而没断言「提到够用」）。
//
// 单条守卫无法自证有效。能自证的只有一件事：**把被检查的东西改坏，它会不会红。**
// 这里不真去改代码（测试不该产生副作用），而是静态核对三件事：
//
//  1. 每个「穷举型」守卫确实在扫源码（不是查一份手写清单）；
//  2. 每个「反向型」守卫确实有对应的失败分支；
//  3. 没有人把穷举守卫改成「跳过」。
func TestGuardsAreNotPlaceholders(t *testing.T) {
	sources := readTestSources(t)

	// 每个守卫必须满足的要求。语义是「这条测试里必须出现某个字符串」——
	// 出现不了就说明它被改成了查手写清单，或者干脆被跳过。
	requirements := map[string][]string{
		// 白名单必须覆盖 hardware_facts.go 实际发出的每一个冲突 basis。
		"TestConflictBasisWhitelistCoversEveryProducer": {
			"os.ReadFile",                  // 真的读了源码
			`basis:\s*"`,                   // 真的抓了 basis 字面量
			"t.Errorf",                     // 真的会失败
			"deliberatelyPricedSeparately", // overlay_codename 的豁免是显式的
		},
		// unset 前缀同理。
		"TestUndecidedPrefixesCoverEveryUnsetProducer": {
			"readHardwareFactsSource", // 读源码的包装
			"undecidedBasisPrefixes",
			"t.Errorf",
		},
		// 每个 basis 名字都必须被分类（穷举）。
		"TestEveryBasisStringIsClassified": {
			"registry",
			"prefixRegistry",
			"knownUnsetBasisProducers",
		},
		// 跨语言：后端原因码必须在前端有文案（双向）。
		"TestEveryBackendReasonCodeHasAFrontendLabel": {
			"frontendScoreViewSource", // 读源码的包装（避免重复写路径）
			"score-view.ts",
			"t.Errorf",
		},
		"TestFrontendLabelsHaveNoOrphanCodes": {
			"frontendScoreViewSource",
			"orphans",
			"t.Errorf",
		},
		// 白名单匹配规则不能过宽。
		"TestPrefixedBasisNeedsALooksLikeFieldNameTail": {
			"looksLikeFieldName",
			"t.Errorf",
		},
	}

	for name, mustContain := range requirements {
		body, ok := sources[name]
		if !ok {
			t.Errorf("守卫 %q 不见了：它保护的缺陷会回来", name)
			continue
		}
		for _, needle := range mustContain {
			if !strings.Contains(body, needle) {
				t.Errorf("守卫 %q 里找不到 %q：它可能被改成了查手写清单，或被削弱成摆设", name, needle)
			}
		}
		// 不许有无条件 t.Skip：那等于把守卫关掉。
		//
		// 条件式 Skip 是允许的：跨语言守卫在「只构建后端、没有 web/src」的环境里
		// 会 Skip，那是正确行为，不是把守卫关掉。所以只查一种形态——
		// 函数体第一句就是 t.Skip（没有任何前提）。
		if regexp.MustCompile(`(?s)^func Test\w+\([^)]*\)\s*\{\s*t\.Skip`).MatchString(body) {
			t.Errorf("守卫 %q 一开头就 t.Skip：它现在是关掉的", name)
		}
	}
}

// 反过来也要防：测试文件里不许出现「永远为真」的断言。
//
// 常见的空断言形态：
//
//	if true { ... }            恒真分支
//	_ = x                      把要检查的东西丢掉
//	assert.True(t, true)       同上
//
// 这一条只看明显的形态。它挡不住全部，但挡住「写了一个不检查任何东西的测试」。
func TestNoTriviallyTrueAssertions(t *testing.T) {
	sources := readTestSources(t)
	patterns := []struct {
		re  *regexp.Regexp
		why string
	}{
		{regexp.MustCompile(`(?m)^\s*if\s+true\s*\{`), "恒真分支：里面的断言永远不会失败"},
		{regexp.MustCompile(`(?m)^\s*if\s+1\s*==\s*1\b`), "恒真比较"},
		{regexp.MustCompile(`(?m)^\s*t\.Logf\(.*\)\s*$`), ""}, // Logf 单独出现不算错，忽略
	}
	names := make([]string, 0, len(sources))
	for name := range sources {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		body := sources[name]
		for _, p := range patterns {
			if p.why == "" {
				continue
			}
			if p.re.MatchString(body) {
				t.Errorf("%s: %s", name, p.why)
			}
		}
	}
}

// readTestSources 把本包所有 _test.go 读进来，按顶层函数名索引。
//
// 索引到函数级而不是文件级：同一个文件里可能有多个测试，
// 按文件查「有没有 os.ReadFile」会被别的测试满足，等于没查。
func readTestSources(t *testing.T) map[string]string {
	t.Helper()
	out := map[string]string{}
	entries, err := filepath.Glob("*_test.go")
	if err != nil || len(entries) == 0 {
		t.Fatalf("读不到测试源码：%v", err)
	}
	funcHeader := regexp.MustCompile(`(?m)^func (Test\w+)\(`)
	for _, path := range entries {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("读 %s：%v", path, err)
		}
		body := string(data)
		locs := funcHeader.FindAllStringSubmatchIndex(body, -1)
		for i, loc := range locs {
			name := body[loc[2]:loc[3]]
			end := len(body)
			if i+1 < len(locs) {
				end = locs[i+1][0]
			}
			out[name] = body[loc[0]:end]
		}
	}
	if len(out) < 100 {
		t.Fatalf("只索引到 %d 个测试函数，明显不对", len(out))
	}
	return out
}
