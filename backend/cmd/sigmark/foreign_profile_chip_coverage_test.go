package main

// 守卫：每一条 `foreign_profile:<key>` 通道，foreignProfileChip 都必须认识。
//
// ## 它防的是什么
//
// H3 把 SOC_FREQ_TABLE_MISMATCH 的 12 分并进 FOREIGN_PROFILE 的 30 分，前提是能回答
// 「频率表 owner 与画像指认的是不是**同一颗**芯片」。foreignProfileChip 通过
// foreignProfileChannelOwner 的 switch，把 basis 里的键翻译成「这条读数是谁的画像值」。
//
// 今天它只认识三条通道：cpu.cpuCapacity / memory.cmaTotal / cpu.cpuParts。将来若有人
// 新增第四条 `foreign_profile:` 通道而忘了在那里加分支，失败方向**不是误合并，而是
// 静默不合并**：这条通道永远指认不出芯片，H3 的「同一颗只扣一次」对它失效，而所有
// 现有测试仍然绿——没有任何一条用例知道第四条通道存在。
//
// ## 它怎么做到不靠手工清单
//
// 手工维护「已知通道清单」只能覆盖写下来的那些，漏的照样漏。所以这条守卫直接读**全包
// 非测试源码**，两头都从代码里算：
//
//  1. 扫所有字符串字面量，找出会产出 `foreign_profile:<group.key>` 的地方；
//  2. 定位 foreignProfileChip 实际使用的翻译函数 foreignProfileChannelOwner，收集它
//     switch 的 case 标签、map 字面量的键、以及 `key == "..."` 形式的比较；
//  3. 断言第 1 步的每个键都在第 2 步里，缺一个就点名一个。
//
// 这样新增第四条通道时，只要它像现有三条一样写出 `basis: "foreign_profile:xxx"`，
// 守卫就会红并说出缺的是哪个键。
//
// ## 为什么不写死源文件名
//
// 2026-12-09 的拆分里，五条守卫因为写死单个源文件名而静默变窄。这里用 glob 枚举整包
// 非测试文件、按函数名定位（函数可以随文件搬家，名字是语义锚点），
// 正是 TestNoTestPinsASingleSourceFile 要求的形状。
//
// ## 已知边界（刻意 fail-closed）
//
// 如果将来用 `"foreign_profile:" + key` 或 fmt.Sprintf 动态拼键，静态扫描不知道 key 是
// 什么。这种情况守卫会直接红，要求把键写成字面量或扩展本守卫——宁可吵，也不许它静默
// 看不见一条新通道。

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// foreignProfileGuardPrefix 是 basis 的通道前缀。它只在本文件里用，避免和生产代码的
// 常量语义混淆。
const foreignProfileGuardPrefix = "foreign_profile:"

// foreignProfileGuardSource 是一个已解析的非测试源文件。fset 与 file 一起保存，
// 报错时才能给出行号（给的是「哪个键在哪生产」，不是「哪个测试文件依赖哪个实现文件」）。
type foreignProfileGuardSource struct {
	path string
	fset *token.FileSet
	file *ast.File
}

// foreignProfileBasisSite 是一处 `foreign_profile:<key>` 的生产点。同一个键只保留
// 第一次出现的位置——报错需要的是「谁不认识它」，不是把同一句话重复三遍。
type foreignProfileBasisSite struct {
	key   string
	where string
}

// parseForeignProfileGuardSources 枚举包内全部非测试源文件并解析成 AST。
//
// 一次 ParseFile 失败就 Fatal：读不到源码等于守卫没在看，而「没在看」与「看过了没问题」
// 必须区分开。
func parseForeignProfileGuardSources(t *testing.T) []foreignProfileGuardSource {
	t.Helper()
	paths, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatalf("枚举包内源文件失败：%v", err)
	}
	sort.Strings(paths)
	fset := token.NewFileSet()
	sources := make([]foreignProfileGuardSource, 0, len(paths))
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatalf("解析 %s 失败：%v（解析不了就等于这条守卫没在看它）", path, err)
		}
		sources = append(sources, foreignProfileGuardSource{path: path, fset: fset, file: file})
	}
	if len(sources) == 0 {
		t.Fatal("一个非测试源文件都没解析到——守卫失去保护面")
	}
	return sources
}

// foreignProfileBasisSites 扫出所有会产出 `foreign_profile:<key>` 的字符串字面量。
//
// 只认**字面量**：注释里的示例（例如 score_helpers.go 文档里的写法）不算生产处，AST
// 天然把它们排除在外；而拼接/格式化出来的键无法静态确定，直接报错而不是悄悄跳过。
func foreignProfileBasisSites(t *testing.T, sources []foreignProfileGuardSource) []foreignProfileBasisSite {
	t.Helper()
	seen := map[string]bool{}
	sites := make([]foreignProfileBasisSite, 0, 4)
	for _, src := range sources {
		ast.Inspect(src.file, func(node ast.Node) bool {
			switch n := node.(type) {
			case *ast.BasicLit:
				if n.Kind != token.STRING {
					return true
				}
				value, err := strconv.Unquote(n.Value)
				if err != nil || !strings.HasPrefix(value, foreignProfileGuardPrefix) {
					return true
				}
				key := strings.TrimPrefix(value, foreignProfileGuardPrefix)
				if key == "" {
					// `"foreign_profile:"` 自身是**分类前缀**（conflictBasisOf 用），
					// 不是某条通道的生产处。
					return true
				}
				where := src.fset.Position(n.Pos()).String()
				if !isForeignProfileChannelKey(key) {
					t.Errorf("%s 出现 %q：键 %q 不像 `group.key`，守卫无法静态定位它。\n"+
						"foreign_profile 的键要写成完整字面量（例如 \"foreign_profile:cpu.cpuCapacity\"），"+
						"这样新增通道时这条守卫才看得见。", where, value, key)
					return true
				}
				if !seen[key] {
					seen[key] = true
					sites = append(sites, foreignProfileBasisSite{key: key, where: where})
				}
			case *ast.BinaryExpr:
				if n.Op != token.ADD {
					return true
				}
				// `"foreign_profile:" + key`：前缀字面量本身被跳过（空键），但拼出来的
				// 键不可知。fail-closed，不装看不见。
				for _, side := range []ast.Expr{n.X, n.Y} {
					lit, ok := side.(*ast.BasicLit)
					if !ok || lit.Kind != token.STRING {
						continue
					}
					if value, err := strconv.Unquote(lit.Value); err == nil && value == foreignProfileGuardPrefix {
						t.Errorf("%s 用拼接构造 foreign_profile basis（%q + …），"+
							"守卫无法确定键名。请把完整键写成字面量，或按新通道的形态扩展本守卫。",
							src.fset.Position(lit.Pos()).String(), foreignProfileGuardPrefix)
					}
				}
			}
			return true
		})
	}
	sort.Slice(sites, func(i, j int) bool { return sites[i].key < sites[j].key })
	return sites
}

// isForeignProfileChannelKey 判断一个键是否像 `group.key`（与 looksLikeFieldName 的字母表
// 一致，另外要求至少一个点）。它只用来判断「守卫能不能读懂」，不判断字段是否真实存在。
func isForeignProfileChannelKey(key string) bool {
	if key == "" || !strings.Contains(key, ".") {
		return false
	}
	for _, r := range key {
		switch {
		case r >= 'a' && r <= 'z':
		case r >= 'A' && r <= 'Z':
		case r >= '0' && r <= '9':
		case r == '.' || r == '_' || r == '-':
		default:
			return false
		}
	}
	return true
}

// foreignProfileChipChannelKeys 收集 foreignProfileChip 真正使用的翻译函数认识哪些键。
//
// 锚点不是「某个文件名」，而是两个函数名的**调用关系**：先确认 foreignProfileChip 还在
// 调用 foreignProfileChannelOwner，再读后者的 switch/map。任何一环被改名或拆走，这条
// 守卫都会红并指出锚点断了——那正是需要人来重新确认保护面的时刻。
func foreignProfileChipChannelKeys(t *testing.T, sources []foreignProfileGuardSource) (map[string]bool, string) {
	t.Helper()
	chip, chipWhere := findForeignProfileGuardFunc(sources, "foreignProfileChip")
	if chip == nil {
		t.Fatalf("找不到 foreignProfileChip：H3 的「同一颗芯片」判据不见了，守卫失去被测对象")
	}
	owner, ownerWhere := findForeignProfileGuardFunc(sources, "foreignProfileChannelOwner")
	if owner == nil {
		t.Fatalf("找不到 foreignProfileChannelOwner：foreignProfileChip（%s）用来把键翻译成芯片的映射不见了", chipWhere)
	}

	onPath := false
	ast.Inspect(chip.Body, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		if ident, ok := call.Fun.(*ast.Ident); ok && ident.Name == "foreignProfileChannelOwner" {
			onPath = true
		}
		return true
	})
	if !onPath {
		t.Fatalf("foreignProfileChip（%s）不再调用 foreignProfileChannelOwner（%s）："+
			"守卫的锚点断了。若这是有意重构，请把本守卫的锚点更新到新的映射函数，"+
			"否则它会绿着而保护面已经消失。", chipWhere, ownerWhere)
	}

	keys := map[string]bool{}
	add := func(expr ast.Expr) {
		lit, ok := expr.(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			return
		}
		value, err := strconv.Unquote(lit.Value)
		if err != nil || value == "" {
			return
		}
		keys[value] = true
	}
	ast.Inspect(owner.Body, func(node ast.Node) bool {
		switch n := node.(type) {
		case *ast.CaseClause:
			// switch key { case "cpu.cpuCapacity": ... }
			for _, expr := range n.List {
				add(expr)
			}
		case *ast.KeyValueExpr:
			// map[string]…{"cpu.cpuCapacity": ...}
			add(n.Key)
		case *ast.BinaryExpr:
			// 兼容 if 链：key == "cpu.cpuCapacity"
			if n.Op != token.EQL {
				return true
			}
			if ident, ok := n.X.(*ast.Ident); ok && ident.Name == "key" {
				add(n.Y)
			}
			if ident, ok := n.Y.(*ast.Ident); ok && ident.Name == "key" {
				add(n.X)
			}
		}
		return true
	})
	if len(keys) == 0 {
		t.Fatalf("%s 里没找到任何 case/map 键：foreignProfileChip 现在认不出任何通道，"+
			"守卫无法判断覆盖关系", ownerWhere)
	}
	return keys, ownerWhere
}

// findForeignProfileGuardFunc 按函数名在整包里找顶层函数（不含方法）。返回函数声明与位置。
func findForeignProfileGuardFunc(sources []foreignProfileGuardSource, name string) (*ast.FuncDecl, string) {
	for _, src := range sources {
		for _, decl := range src.file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Recv != nil || fn.Name.Name != name {
				continue
			}
			return fn, src.fset.Position(fn.Pos()).String()
		}
	}
	return nil, ""
}

// TestForeignProfileChipCoversEveryForeignProfileChannel 是这条守卫的全部内容：
// 每个 `foreign_profile:<key>` 的生产处，key 都必须在 foreignProfileChannelOwner 里
// 有分支。多一条没人认识的通道 = 静默漏合并 = 红。
func TestForeignProfileChipCoversEveryForeignProfileChannel(t *testing.T) {
	sources := parseForeignProfileGuardSources(t)
	sites := foreignProfileBasisSites(t, sources)
	recognised, mappingWhere := foreignProfileChipChannelKeys(t, sources)

	if len(sites) == 0 {
		t.Fatal("一条 foreign_profile basis 生产处都没扫到：守卫失去保护面")
	}

	produced := map[string]bool{}
	for _, site := range sites {
		produced[site.key] = true
	}
	// 保护面自检：H3 修复时存在的三条通道必须仍然被扫到。少一条说明有人把 basis 挪成
	// 了拼接/常量（守卫看不见），这不是「通道被删了」而是「守卫瞎了」，必须红。
	for _, must := range []string{"cpu.cpuCapacity", "memory.cmaTotal", "cpu.cpuParts"} {
		if !produced[must] {
			t.Errorf("没有扫到 %q 的 foreign_profile 生产处：守卫的保护面比 H3 修复时更窄了。"+
				"（basis 是不是被挪进了拼接或常量？）", must)
		}
	}

	unknown := 0
	for _, site := range sites {
		if recognised[site.key] {
			continue
		}
		unknown++
		t.Errorf("foreign_profile 通道 %q 没有被 foreignProfileChip 认识：%s 的 switch/映射里没有这个键。\n"+
			"  生产处：%s\n"+
			"  后果：这条通道永远指认不出芯片，SOC_FREQ_TABLE_MISMATCH 的 12 分不会并进 "+
			"FOREIGN_PROFILE 的 30 分——不会误合并，但这项修复对它静默失效。\n"+
			"  修法：在 foreignProfileChannelOwner 里加上这个键的分支；若键是拼出来的，请改成字面量。",
			site.key, mappingWhere, site.where)
	}

	producedNames := make([]string, 0, len(produced))
	for key := range produced {
		producedNames = append(producedNames, key)
	}
	sort.Strings(producedNames)
	recognisedNames := make([]string, 0, len(recognised))
	for key := range recognised {
		recognisedNames = append(recognisedNames, key)
	}
	sort.Strings(recognisedNames)
	if unknown == 0 {
		t.Logf("foreign_profile 生产通道 %d 条（%s），foreignProfileChip 映射 %s 认识 %d 个键（%s）",
			len(producedNames), strings.Join(producedNames, ", "), mappingWhere,
			len(recognisedNames), strings.Join(recognisedNames, ", "))
	}
}
