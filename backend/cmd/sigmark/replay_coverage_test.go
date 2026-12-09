package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// 守卫：`docs/RESTRUCTURE-CHECKLIST.md` 里那份「哪些路径被离线重放覆盖」的清单必须与代码一致。
//
// ## 为什么需要它
//
// 那份清单是人写的，而人会记错。2026-12-09 拆了 22 个文件，其中一半以上的路径
// **不在离线重放覆盖内**——那些都得靠自建 A/B 证明。清单写错任何一个方向都会造成误判：
//
//   - 把「没覆盖」写成「覆盖」→ 有人只跑一次重放就宣布重构安全（最危险）；
//   - 把「覆盖」写成「没覆盖」→ 白做一遍 A/B（浪费，但不出错）。
//
// 所以把清单变成可执行断言：从判定链入口做**调用图可达性分析**，
// 逐条核对声明。函数改名/搬家会让这条守卫红，而不是让清单悄悄过期。
//
// ## 它自己怎么算
//
// 解析包内全部非测试源文件，建立 `函数名 → 它调用了哪些函数名` 的图，
// 从 `scoreReportDocument` 与 `buildDeviceScoreForFieldSet` 出发做 BFS。
// 只看函数名（不含接收者），因为本包内同名方法极少，且这里判的是「可达/不可达」，
// 精度够用——写清这一点，免得下一个人以为它有类型解析。
func TestReplayCoverageDeclarationMatchesCode(t *testing.T) {
	reachable, allFuncs := functionsReachableFromScoringRoots(t)

	// 「离线重放真的覆盖」的：它们必须从判定链入口可达。
	covered := []string{
		"profileSignals",
		"declarationAxis",
		"behaviorAxis",
		"usageAxis",
		"attestationEvidence",
		"runDeclarationProbes",
	}
	for _, name := range covered {
		if !reachable[name] {
			t.Errorf("%s 被声明为「重放覆盖」，但从判定链入口不可达——"+
				"要么它被挪出了判定链（那重放就不再覆盖它），要么清单过期了。"+
				"先查清是哪种，再改这条断言或改清单。", name)
		}
	}

	// 「不在重放覆盖内」的：它们**不许**出现在判定链可达集里。
	//
	// 若哪天某条变成了可达，那是好消息（重放开始覆盖它），但清单必须同步更新，
	// 否则下一个人会照着旧清单白做 A/B，或者更糟：以为某条没被覆盖而忽略了它。
	notCovered := []string{
		"diagnoseROM",           // romcheck：只走 CLI 与 HTTP
		"rebuildClusters",       // 分簇与落库
		"validAcceptanceValue",  // 上报校验：值词表的最外层判定（Parameter.valid 调它）
		"runEvidenceLogVerify",  // 离线证据日志 CLI
		"buildCoreFamiliesWith", // 聚合端点
		"buildIdentitySummary",  // 身份汇总端点
		"surviveAggregate",      // 对抗存活汇总
	}
	// **先查清单里的名字是否真的存在。**
	// 这一条是后补的：第一版清单里我把「上报校验的最外层函数」写成了
	// alidateParameterValue——那个函数在包里根本不存在，于是
	// `reachable[name]` 恒为 false，那一条**静默空转通过了**。
	// 名字写错的清单比没有清单更糟：它看起来核过了。
	for _, name := range append(append([]string{}, covered...), notCovered...) {
		if !allFuncs[name] {
			t.Errorf("清单里的 %q 在包内不存在——名字写错了，这一条正在空转通过。"+
				"改清单，不要删检查。", name)
		}
	}

	for _, name := range notCovered {
		if reachable[name] {
			t.Errorf("%s 被声明为「重放不覆盖」，但它现在从判定链入口可达了。"+
				"这不是错误本身——但它意味着 docs/RESTRUCTURE-CHECKLIST.md 第二节的清单已经过期，"+
				"必须同步更新（否则有人会白做 A/B，或误判某条已被覆盖）。", name)
		}
	}

	// 防御：可达集不能为空。空集说明解析失败或入口改名，
	// 那时上面两段都会"通过"——那是最糟的一种绿。
	if len(reachable) < 20 {
		t.Fatalf("可达集只有 %d 个函数（下限 20）：解析失败或入口改名了，这条守卫正在空转", len(reachable))
	}
}

// functionsReachableFromScoringRoots 从判定链入口做调用图可达性分析。
func functionsReachableFromScoringRoots(t *testing.T) (map[string]bool, map[string]bool) {
	t.Helper()
	paths, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatalf("枚举包内源文件失败：%v", err)
	}
	fset := token.NewFileSet()
	calls := map[string]map[string]bool{}
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		if _, err := os.Stat(path); err != nil {
			continue
		}
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatalf("解析 %s 失败：%v", path, err)
		}
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Name == nil {
				continue
			}
			name := fn.Name.Name
			if calls[name] == nil {
				calls[name] = map[string]bool{}
			}
			ast.Inspect(fn, func(node ast.Node) bool {
				call, ok := node.(*ast.CallExpr)
				if !ok {
					return true
				}
				if callee := callName(call); callee != "" {
					calls[name][callee] = true
				}
				return true
			})
		}
	}

	roots := []string{"scoreReportDocument", "scoreReportDocumentWithLabels", "buildDeviceScoreForFieldSet"}
	allFuncs := map[string]bool{}
	for name := range calls {
		allFuncs[name] = true
	}
	seen := map[string]bool{}
	queue := append([]string{}, roots...)
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		if seen[current] {
			continue
		}
		seen[current] = true
		targets := make([]string, 0, len(calls[current]))
		for callee := range calls[current] {
			targets = append(targets, callee)
		}
		sort.Strings(targets)
		for _, callee := range targets {
			if !seen[callee] {
				queue = append(queue, callee)
			}
		}
	}
	return seen, allFuncs
}
