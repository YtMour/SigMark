package main

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// 元守卫：**测试不许写死单个源文件名**。
//
// ## 为什么需要它
//
// 2026-12-09 这一轮重构里，同一个形状的缺陷出现了 **五次**：
//
//  1. judgement_nesting_test.go 写死 score.go      → 拆完后守卫看不见新文件（静默变窄）
//  2. baseline_accuracy_test.go 手写判定文件清单    → 新文件漏检（静默变窄）
//  3. basis_whitelist_coverage_test.go 写死 hardware_facts.go → 拆分者为迁就它不敢搬
//  4. reason_labels_crosslang_test.go 写死 score-view.ts      → 拆完后直接变红
//  5. device-profile-evidence.test.mjs 写死 hardware_facts.go → 拆完后 TypeError
//
// 前三次是「守卫还在跑，但保护面少了一半」；后两次是「直接红」。
// 两种都源于同一句话：**测试把「代码放在哪个文件」当成了契约**。
//
// 代码会继续被拆（这一轮就拆了七个上帝模块）。所以把这件事做成元守卫：
// 测试里凡是「按名字读某个源文件」的写法都要报出来，逼作者改成 glob 或补一条豁免理由。
//
// ## 它自己的边界
//
// 这是正则检查，不是 AST：能抓 `os.ReadFile("x.go")` 与 `filepath.Join(..., "x.go")`，
// 抓不到拼接出来的路径。接受这个边界——它的目的是在 review 之前喊一声，不是证明不存在。
func TestNoTestPinsASingleSourceFile(t *testing.T) {
	// 豁免：这些文件名是**数据/契约**而不是实现文件，按名字读它们是对的。
	// 注意：加进来必须写清为什么；「谁红就加谁」会让这条守卫死掉。
	exempt := map[string]string{
		"report-bodies.json": "语料快照：它是测试输入，不是实现文件",
	}
	// 数据文件也是输入而非实现：`fixtures-*.json` 一类的固定语料按名字读是对的。
	isDataFile := func(name string) bool {
		return strings.HasPrefix(name, "fixtures-") || strings.HasSuffix(name, ".json")
	}
	// **已知欠账**：这些位置今天仍按名字读单个实现文件，但把它们全部改成 glob
	// 需要动五个前端测试文件，超出本轮范围。列在这里而不是从守卫里放行，
	// 是为了让欠账**可见且带数字**——新出现的违规照样会红。
	// 参见 docs/DEFECT-LEDGER.md「第十类缺陷」。
	knownDebt := map[string]string{
		"release_contract_test.go:LanReport.kt":               "读 App 侧字段集常量；应改成扫 app/.../lan/*.kt",
		"accuracy-panel.test.mjs:honest-baseline.tsx":         "应改成 honest-baseline*.tsx",
		"device-profile-evidence.test.mjs:device-profile.tsx": "应改成 device-profile*.tsx",
		"firmware-channels.test.mjs:device-dossier.tsx":       "应改成 device-dossier*.tsx",
		"honest-baseline.test.mjs:honest-baseline.tsx":        "应改成 honest-baseline*.tsx",
		"score-view.test.mjs:score-panel.tsx":                 "应改成 score-panel*.tsx",
	}
	allowedSuffix := "_test.go"

	// 正则要覆盖**三种实际出现过的写法**，而不是只有我最初想到的那一种：
	//   os.ReadFile("x.go")                    ← Go 测试
	//   filepath.Join("..", "x.go")            ← Go 测试的另一半
	//   readFileSync(new URL('../src/x.tsx'))  ← web 测试（2026-12-09 这里曾漏掉一条：
	//                                             score-view.test.mjs 按名字读 score-panel.tsx，
	//                                             因为函数名是 readFileSync 且路径带斜杠，旧正则抓不到）
	// 抓不到的写法（拼接出来的路径）仍然是这条守卫的已知边界，写在文件头注释里。
	pattern := regexp.MustCompile(`(?:os\.ReadFile|ReadFile|readFileSync|readFile)\s*\(\s*(?:new\s+URL\(\s*)?(?:filepath\.Join\([^)]*)?["'']([^"'']*\.(?:go|ts|tsx|mjs|kt|json))["'']`)
	violations := []string{}

	scanFile := func(path string) {
		source, err := os.ReadFile(path)
		if err != nil {
			return
		}
		for lineNumber, line := range strings.Split(string(source), "\n") {
			trimmed := strings.TrimSpace(line)
			if strings.HasPrefix(trimmed, "//") {
				continue
			}
			for _, match := range pattern.FindAllStringSubmatch(line, -1) {
				name := match[1]
				if slash := strings.LastIndexAny(name, "/\\"); slash >= 0 {
					name = name[slash+1:]
				}
				if strings.HasSuffix(name, allowedSuffix) {
					continue
				}
				if _, ok := exempt[name]; ok {
					continue
				}
				if isDataFile(name) {
					continue
				}
				if _, ok := knownDebt[filepath.Base(path)+":"+name]; ok {
					continue
				}
				violations = append(violations, path+":"+itoaLine(lineNumber+1)+"  读死文件 "+name)
			}
		}
	}

	// 后端测试
	goTests, _ := filepath.Glob("*_test.go")
	sort.Strings(goTests)
	for _, path := range goTests {
		scanFile(path)
	}
	// 前端测试（同一条纪律跨语言）
	webTests, _ := filepath.Glob(filepath.Join("..", "..", "web", "test", "*.mjs"))
	sort.Strings(webTests)
	for _, path := range webTests {
		scanFile(path)
	}

	if len(violations) > 0 {
		t.Fatalf("有测试写死了单个源文件名——那会让下一次拆分要么静默变窄、要么直接变红：\n  %s\n\n"+
			"改法：用 filepath.Glob / readdirSync 枚举一类文件（例如 score-view*.ts、hardware_facts*.go），\n"+
			"或把该文件加进本测试的 exempt 表并写清为什么它是数据而不是实现。",
			strings.Join(violations, "\n  "))
	}
}

// itoaLine 只是为了让报错信息里带行号（避免引入 strconv 与包内既有符号冲突）。
func itoaLine(value int) string {
	if value == 0 {
		return "0"
	}
	digits := []byte{}
	for value > 0 {
		digits = append([]byte{byte('0' + value%10)}, digits...)
		value /= 10
	}
	return string(digits)
}
