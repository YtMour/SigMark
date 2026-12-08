package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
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
	// **扫描面必须是整个包，不是单个文件。**
	// 2026-12-09 拆分 score.go（3667 → 754 行）之后，这里原来写死的 `const path = "score.go"`
	// 会让守卫**静默变窄**：新文件 axis_declaration.go 里的 14 处判据调用直接脱离视野，
	// 而测试仍然是绿的——「守卫还在跑」和「守卫还在保护」是两件事。
	// 所以改成遍历包内全部非测试源文件：以后谁再拆文件，不需要回来改这里。
	paths, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatalf("枚举包内源文件失败：%v", err)
	}
	scanned := 0
	violations := []string{}
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		scanned++
		violations = append(violations, nestingViolationsIn(t, path)...)
	}
	// 防御：如果哪天所有源文件都被排除（例如改成子包），这条会立刻发现「0 个文件被扫」，
	// 而不是继续绿着什么都没检查。
	if scanned == 0 {
		t.Fatalf("一个源文件都没扫到——守卫失去保护面，必须先修它")
	}
	if len(violations) > 0 {
		t.Fatalf("判据调用藏在了别人的分支里（它们只会在那条分支成立时才执行）：\n  %s",
			strings.Join(violations, "\n  "))
	}
}

// nestingViolationsIn 扫描单个源文件，返回「判据调用藏在别人 if 分支里」的违规描述。
//
// 抽成 helper 是为了让上面对整包遍历：文件数与判据数都在涨，扫描面不能靠人手维护。
func nestingViolationsIn(t *testing.T, path string) []string {
	t.Helper()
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
	return violations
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
