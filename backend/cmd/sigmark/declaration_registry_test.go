package main

import (
	"sort"
	"strings"
	"testing"
)

// 注册表的结构测试。
//
// 这些测试守的不是「某条判据算得对不对」（那是每条判据自己的测试），而是
// 「注册表这个数据结构还能不能当注册表用」：Code 可指名、顺序即语义、
// 缺口随执行增长、空表不崩。四件事任何一件破了，后面搬过来的每一条判据都会跟着错。

// ① Code 必须唯一、非空、无首尾空白，且每条判据都真的有 Run。
//
// 为什么值得单独立一条：Code 是判据在报告、日志、缺陷台账里的唯一名字。两条判据共用
// 一个 Code，台账里「这条已修」就会同时勾掉两条，而其中一条可能压根没跑过——那正是
// 缺陷总账最怕的「看起来修了」。空 Code 更糟：它连被指名都做不到，台账里只能写
// 「某条判据」。
func TestDeclarationRegistryCodesUniqueAndNonEmpty(t *testing.T) {
	probes := declarationProbes()
	codes := declarationProbeCodes()
	if len(codes) != len(probes) {
		t.Fatalf("declarationProbeCodes 与注册表长度不一致：%d != %d", len(codes), len(probes))
	}

	seen := map[string]int{}
	for index, code := range codes {
		if strings.TrimSpace(code) == "" {
			t.Fatalf("第 %d 条判据的 Code 是空的：注册表里的判据必须能被指名", index)
		}
		if code != strings.TrimSpace(code) {
			t.Fatalf("第 %d 条判据的 Code %q 带首尾空白：它会被当成另一个名字", index, code)
		}
		if previous, ok := seen[code]; ok {
			t.Fatalf("Code %q 重复登记：第 %d 条与第 %d 条", code, previous, index)
		}
		seen[code] = index
	}

	// Run 为 nil 的判据，执行器会跳过（见 runProbes），于是它在报告里一个字都不会留下。
	// 运行期不崩的代价是这里必须红：注册表里一条「还没写」的占位判据是最容易被忘掉的东西。
	for index, probe := range probes {
		if probe.Run == nil {
			t.Fatalf("第 %d 条判据（%q）没有 Run：执行器会跳过它，于是它在报告里一个字都不会留下",
				index, probe.Code)
		}
	}
}

// ② 执行顺序 == 注册顺序，deductions 也按同一次序追加。
//
// 顺序即语义：声明轴的多条判据之间存在「谁先说话」的既定顺序（例如 overlay 的扣分
// 必须先于硬件冲突的定价，否则同一根因会被算两次）。顺序一旦靠读代码确认，
// 一次无关的格式化就可能把它改掉；变成列表元素之后，它可以被逐条钉住。
func TestDeclarationRegistryPreservesExecutionOrder(t *testing.T) {
	trace := []string{}
	// 用工厂函数造假判据，而不是在循环里闭包捕获循环变量：
	// 后者在旧版 Go 上会全部记成最后一条，测试就成了「顺序永远等于最后那个名字」。
	fake := func(code string) declarationProbe {
		return declarationProbe{
			Code: code,
			Run: func(args declarationArgs) ([]scoreDeduction, []scoreUndetermined) {
				trace = append(trace, code)
				return []scoreDeduction{{Code: "DEDUCTION_" + code, Axis: axisDeclaration}}, nil
			},
		}
	}
	probes := []declarationProbe{fake("alpha"), fake("beta"), fake("gamma")}

	deductions, gaps := runProbes(probes, declarationArgs{})

	want := []string{"alpha", "beta", "gamma"}
	if len(trace) != len(want) {
		t.Fatalf("执行了 %d 条判据，注册了 %d 条：%v", len(trace), len(want), trace)
	}
	for index := range want {
		if trace[index] != want[index] {
			t.Fatalf("第 %d 条执行的是 %q，注册的是 %q：跑反了就是另一套判定",
				index, trace[index], want[index])
		}
	}

	if len(deductions) != len(want) {
		t.Fatalf("扣分条数 %d != 判据条数 %d", len(deductions), len(want))
	}
	for index := range want {
		if deductions[index].Code != "DEDUCTION_"+want[index] {
			t.Fatalf("第 %d 条扣分是 %q，不是按注册顺序追加的：%+v",
				index, deductions[index].Code, deductions)
		}
	}
	if len(gaps) != 0 {
		t.Fatalf("这些假判据没有缺口，却产出了 %d 条：%+v", len(gaps), gaps)
	}
}

// ③ Undetermined 必须随执行增长：第二条判据要能看见第一条刚产生的缺口。
//
// 这是 identityCoverageGap 的硬需求。它按「已经被点过名的键」去重，而那个「已经」
// 必须包含同一次评分里排在它前面的判据。如果执行器只把调用方传进来的初始值灌给
// 每条判据，第 2 条产生的缺口对第 5 条就是不可见的——去重失效，同一个键在报告里
// 出现两次，读者会以为有两件事。
//
// 顺带钉住复制语义：第三条假判据故意往自己的参数副本上又 append 又改已有条目
// （一个写错却编译得过的判据）。它不该污染累加器——否则一条写坏的判据能凭空造出
// 一条不存在的缺口，或者把前面那条真缺口的原因码改成自己随手写的字，
// 而这两种产物在报告里长得和真的一模一样。
func TestDeclarationRegistryUndeterminedGrowsAcrossProbes(t *testing.T) {
	seen := [][]string{}

	first := declarationProbe{
		Code: "first",
		Run: func(args declarationArgs) ([]scoreDeduction, []scoreUndetermined) {
			seen = append(seen, declarationGapKeys(args.Undetermined))
			return nil, []scoreUndetermined{{
				Axis: axisDeclaration, Keys: []string{"system.buildId"}, Reason: "UNAVAILABLE",
			}}
		},
	}
	second := declarationProbe{
		Code: "second",
		Run: func(args declarationArgs) ([]scoreDeduction, []scoreUndetermined) {
			seen = append(seen, declarationGapKeys(args.Undetermined))
			return nil, []scoreUndetermined{{
				Axis: axisDeclaration, Keys: []string{"system.brand"}, Reason: "UNAVAILABLE",
			}}
		},
	}
	hostile := declarationProbe{
		Code: "hostile",
		Run: func(args declarationArgs) ([]scoreDeduction, []scoreUndetermined) {
			seen = append(seen, declarationGapKeys(args.Undetermined))
			// 更狠的一种写坏：直接改已有缺口的原因码。共享底层数组时这一行会把
			// gaps[0] 一起改掉，于是报告里第一条缺口的原因码变成了第二条判据随手写的字。
			//
			// 先改再 append：顺序不能反。共享数组时 append 会先扩容到新数组，
			// 之后的写入就落到新数组上，反而伤不到累加器——那样这条断言就废了。
			if len(args.Undetermined) > 0 {
				args.Undetermined[0].Reason = "LEAKED"
			}
			args.Undetermined = append(args.Undetermined,
				scoreUndetermined{Axis: axisDeclaration, Keys: []string{"leaked.key"}, Reason: "UNAVAILABLE"})
			return nil, nil
		},
	}

	_, gaps := runProbes([]declarationProbe{first, second, hostile}, declarationArgs{})

	if len(seen) != 3 {
		t.Fatalf("三条判据执行了 %d 次：%v", len(seen), seen)
	}
	if len(seen[0]) != 0 {
		t.Fatalf("第一条判据执行前不该有任何缺口，却看到 %v", seen[0])
	}
	if got, want := seen[1], []string{"system.buildId"}; !sameStrings(got, want) {
		t.Fatalf("第二条判据没看到第一条的缺口：看到 %v，应当是 %v", got, want)
	}
	if got, want := seen[2], []string{"system.brand", "system.buildId"}; !sameStrings(got, want) {
		t.Fatalf("第三条判据看到 %v，应当是 %v（前两条各一条，按执行顺序累积）", got, want)
	}

	if len(gaps) != 2 {
		t.Fatalf("累加器里有 %d 条缺口，应当是 2 条（写坏的那条不许写进来）：%+v", len(gaps), gaps)
	}
	for _, gap := range gaps {
		for _, key := range gap.Keys {
			if key == "leaked.key" {
				t.Fatalf("判据往参数副本上的 append 写进了累加器：%+v", gaps)
			}
		}
	}
	if gaps[0].Keys[0] != "system.buildId" || gaps[1].Keys[0] != "system.brand" {
		t.Fatalf("缺口不是按执行顺序追加的：%+v", gaps)
	}
	if gaps[0].Reason != "UNAVAILABLE" {
		t.Fatalf("第一条缺口的原因码被后面的判据改成了 %q：执行器没有把副本给判据", gaps[0].Reason)
	}
}

// ④ 空注册表不 panic，且返回空切片而不是 nil。
//
// 「迁移窗口内一条都没登记」是真实状态：维护者把某批判据从 declarationAxis 摘掉、
// 还没写进注册表时，注册表就是空的。那时评分必须照常出结果（只是少了这些缺口），
// 而不是让整台设备的报告崩掉。
//
// 返回 nil 也要挡住：调用方会把结果直接接进 axis.Deductions / undetermined，
// 而 JSON 里 null 会被前端读成「这个后端不认识这个字段」。
func TestDeclarationRegistryEmptyDoesNotPanic(t *testing.T) {
	deductions, gaps := runProbes(nil, declarationArgs{})
	if deductions == nil || gaps == nil {
		t.Fatalf("空注册表返回了 nil（%v / %v）：null 会被前端读成「这个后端不认识这个字段」",
			deductions, gaps)
	}
	if len(deductions) != 0 || len(gaps) != 0 {
		t.Fatalf("空注册表产出了 %d 条扣分、%d 条缺口", len(deductions), len(gaps))
	}

	// 真注册表 + 完全空的参数也不能 panic：示例判据在读数缺失时必须沉默。
	deductions, gaps = runDeclarationProbes(declarationArgs{
		Parameters: scoreFixture(map[string]string{}, nil),
	})
	if deductions == nil || gaps == nil {
		t.Fatalf("真注册表在空参数下返回了 nil：%v / %v", deductions, gaps)
	}
	if len(deductions) != 0 || len(gaps) != 0 {
		t.Fatalf("空参数下示例判据不该说话，却产出了 %+v / %+v", deductions, gaps)
	}
}

// ⑤ 示例判据必须是活的：包一层不能变成空转。
//
// 迁移最容易出的错不是「搬错判据」，而是「搬完之后那条判据再也不执行了」——
// 包一层闭包、忘了在 Run 里真的调用本体，代码看着在、测试全绿、报告里永远没有它。
// 所以这里从 runDeclarationProbes 这一端进，只认最终产物。
func TestDeclarationRegistryPrivilegedSelinuxProbeEmitsGap(t *testing.T) {
	// su 域 → 一条缺口，原因码就是那条判据自己的码。
	_, gaps := runDeclarationProbes(declarationArgs{
		Parameters: scoreFixture(map[string]string{"environment.selinuxDomain": "su"}, nil),
	})
	if len(gaps) != 1 {
		t.Fatalf("su 域应当产出 1 条缺口，实际 %d 条：%+v", len(gaps), gaps)
	}
	if gaps[0].Reason != scoreReasonPrivilegedSelinuxDomain {
		t.Fatalf("缺口原因码是 %q，应当是 %q", gaps[0].Reason, scoreReasonPrivilegedSelinuxDomain)
	}
	if gaps[0].Axis != axisDeclaration {
		t.Fatalf("缺口落在 %q 轴上，应当在声明轴 %q 上", gaps[0].Axis, axisDeclaration)
	}
	if !sameStrings(gaps[0].Keys, []string{"environment.selinuxDomain"}) {
		t.Fatalf("缺口指向的字段是 %v，应当是 environment.selinuxDomain", gaps[0].Keys)
	}

	// 普通应用域（含 targetSdk 后缀）→ 沉默。Android 按 targetSdk 加后缀，这是真实形状。
	for _, domain := range []string{"untrusted_app", "untrusted_app_27", "untrusted_app_32"} {
		_, gaps := runDeclarationProbes(declarationArgs{
			Parameters: scoreFixture(map[string]string{"environment.selinuxDomain": domain}, nil),
		})
		if len(gaps) != 0 {
			t.Fatalf("%q 是普通应用域，却报了缺口：%+v", domain, gaps)
		}
	}

	// 读不到 → 沉默（那是 SELinux 通道自己的缺口，不是这一条）。
	_, gaps = runDeclarationProbes(declarationArgs{
		Parameters: scoreFixture(map[string]string{}, nil),
	})
	if len(gaps) != 0 {
		t.Fatalf("没有读数却报了缺口：%+v", gaps)
	}
}

// declarationGapKeys 把一组缺口里的全部字段键摊平并排序。
// 摊平是为了断言「第二条看得见第一条的缺口」，排序是为了让断言不受键的产出顺序影响。
func declarationGapKeys(gaps []scoreUndetermined) []string {
	keys := []string{}
	for _, gap := range gaps {
		keys = append(keys, gap.Keys...)
	}
	sort.Strings(keys)
	return keys
}

// 注：字符串切片的顺序敏感比较直接用 hardware_facts_test.go 里已有的 sameStrings，
// 本文件不再定义一份——同一个包里两个同名函数会让整个包编译不过，
// 而「复制一份比较函数」正是本仓库最不需要的重复。
