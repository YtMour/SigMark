package main

import (
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// 守卫：上帝模块扫描器**不许退化成什么都不报**。
//
// ## 为什么需要它
//
// 2026-12-09 给 `backend/scripts/god_module_scan.py` 加「数据型不参与打分」时，
// 第一次跑出 **178 个数据型文件**——判据只看「函数少、无长函数」，于是 60 行 2 函数的小文件
// 全被算成数据。如果不复核输出量级，那次修改会被当成「优化了扫描器」，
// 实际是把大部分真实超标项藏起来了。
//
// 这类失败和本仓库最怕的缺陷同型：**没有任何东西报错，但保护面没了**。
// 所以给扫描器本身加一条守卫：它的输出必须落在合理区间里。
//
// ## 它检查什么
//
//  1. 脚本能跑通（没有 python 就跳过——这是本地工具，不在 CI 关键路径上）；
//  2. 输出里有「超标文件：N 个」与「数据型」两个数字，且都能解析；
//  3. **双向区间**：执行型超标 ≤ 3（现在实际是 0），数据型在 [3, 20] 之间。
//     数据型下限保证「字面量识别」确实在工作（注册表登记表、原因码常量表至少几个）；
//     上限挡住的正是那次 178 的退化。
func TestGodModuleScanKeepsItsReportingShape(t *testing.T) {
	python, err := exec.LookPath("python")
	if err != nil {
		t.Skip("没有 python，跳过扫描器守卫")
	}
	script := filepath.Join("..", "..", "scripts", "god_module_scan.py")
	output, err := exec.Command(python, "-B", script).CombinedOutput()
	if err != nil {
		t.Fatalf("扫描器跑不通：%v\n%s", err, output)
	}
	text := string(output)

	offenders, ok := parseScanCount(text, `超标文件：(\d+) 个`)
	if !ok {
		t.Fatalf("输出里没有「超标文件：N 个」——扫描器的报告形状变了，守卫读不到结论：\n%s", text)
	}
	dataFiles, ok := parseScanCount(text, `另有 (\d+) 个数据型文件`)
	if !ok {
		t.Fatalf("输出里没有「另有 N 个数据型文件」——同上：\n%s", text)
	}

	// 执行型超标：允许少量波动（拆分过程中间态），但超过 3 个说明又长回去了。
	if offenders > 3 {
		t.Fatalf("执行型超标文件涨到 %d 个（上限 3）：要么真长回去了，要么数据型识别坏了", offenders)
	}
	// 数据型下限：字面量识别必须实际在工作。
	if dataFiles < 3 {
		t.Fatalf("数据型只有 %d 个（下限 3）：字面量识别可能失效了，`Code:` 密度判据没生效", dataFiles)
	}
	// 数据型上限：挡住又一次「178 个数据型」那种退化。
	if dataFiles > 20 {
		t.Fatalf("数据型有 %d 个（上限 20）：判据退化了——小文件被误判成数据型，真实超标项会被藏起来", dataFiles)
	}
}

// parseScanCount 从扫描器输出里抠一个数字。
func parseScanCount(text, pattern string) (int, bool) {
	match := regexp.MustCompile(pattern).FindStringSubmatch(text)
	if len(match) < 2 {
		return 0, false
	}
	value, err := strconv.Atoi(strings.TrimSpace(match[1]))
	if err != nil {
		return 0, false
	}
	return value, true
}
