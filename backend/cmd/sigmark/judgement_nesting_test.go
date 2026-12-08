package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"strings"
	"testing"
)

// 结构守卫：判据调用不许藏在别人的 `if a, b := ...` 分支里。
//
// ## 为什么需要它
//
// 2026-12-08 第 12 轮：ABI 检查被插进了 `declarationTimeline` 的 if 分支内部，
// 于是它只在「时间线有问题」时才执行——代码看着在，实际几乎永不运行。
// 那一次是探针测试抓到的（原因码没有真实路径能产生它），但探针只覆盖**登记过**的码；
// 一条「压根不产生新码」的判据藏进去，就没人抓得住。
//
// 所以这里直接扫语法树：凡是在 `if <x>, <y> := <call>(...); ...` 形式的 IfStmt 的
// **Body 内部**调用的 `*Finding` / `*Conflict` / `*Mismatch` 系列函数，都记一条错误。
//
// 例外：那个 IfStmt 自己的条件里调用的函数是合法的（它就是这条分支的判据）。
func TestNoFindingCallNestsInsideAnotherBranch(t *testing.T) {
	const path = "score.go"
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, path, nil, 0)
	if err != nil {
		t.Fatalf("解析 %s 失败：%v", path, err)
	}
	source, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读 %s 失败：%v", path, err)
	}
	lines := strings.Split(string(source), "\n")

	violations := []string{}
	ast.Inspect(file, func(node ast.Node) bool {
		ifStmt, ok := node.(*ast.IfStmt)
		if !ok || ifStmt.Init == nil {
			return true
		}
		// 只关心「两返回值 + 初始化」的形状（`if deduction, gap := f(); ...`）。
		assign, ok := ifStmt.Init.(*ast.AssignStmt)
		if !ok || len(assign.Lhs) != 2 {
			return true
		}
		// 条件里调用的函数名：那是这条分支自己的判据，合法。
		allowed := map[string]bool{}
		ast.Inspect(ifStmt.Cond, func(inner ast.Node) bool {
			if call, ok := inner.(*ast.CallExpr); ok {
				if name := callName(call); name != "" {
					allowed[name] = true
				}
			}
			return true
		})
		ast.Inspect(ifStmt.Body, func(inner ast.Node) bool {
			call, ok := inner.(*ast.CallExpr)
			if !ok {
				return true
			}
			name := callName(call)
			if name == "" || allowed[name] || !isJudgementCall(name) {
				return true
			}
			position := fset.Position(call.Pos())
			violations = append(violations, name+" @ "+position.String()+
				"  行内容: "+strings.TrimSpace(lineAt(lines, position.Line)))
			return true
		})
		return true
	})
	if len(violations) > 0 {
		t.Fatalf("判据调用藏在了别人的分支里（它们只会在那条分支成立时才执行）：\n  %s",
			strings.Join(violations, "\n  "))
	}
}

// isJudgementCall 只认本仓库的判据命名约定。
//
// 约定本身就是这条守卫的边界：新判据必须按 `xxxFinding` / `xxxConflict` / `xxxMismatch` 命名，
// 否则它逃过检查。这一点写在注释里，因为「约定靠人记」是这条守卫唯一的弱点。
func isJudgementCall(name string) bool {
	for _, suffix := range []string{"Finding", "Conflict", "Mismatch"} {
		if strings.HasSuffix(name, suffix) {
			return true
		}
	}
	return false
}

func callName(call *ast.CallExpr) string {
	switch fun := call.Fun.(type) {
	case *ast.Ident:
		return fun.Name
	case *ast.SelectorExpr:
		return fun.Sel.Name
	}
	return ""
}

// lineAt 取第 line 行（1-based）。行号来自 fset.Position，不再从字符串里抠。
func lineAt(lines []string, line int) string {
	if line < 1 || line > len(lines) {
		return ""
	}
	return lines[line-1]
}
