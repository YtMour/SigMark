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
	if len(deductions) != 0 {
		t.Fatalf("空参数下不该有任何扣分，却产出了 %+v", deductions)
	}
	// 空参数下**唯一**允许出声的是批 4 的 ATTESTATION_UNSUBMITTED：一份连认证材料都没有的
	// 报告，正是「压根没有东西可验」这个缺口最该说话的形状（见 score_reasons.go 里
	// scoreReasonAttestationUnsubmitted 的说明）。它回答的不是「这台机可不可疑」，
	// 所以它不是「示例判据在读数缺失时说话了」的反例。其余判据必须沉默。
	if rest := declarationGapsWithoutAttestationUnsubmitted(t, gaps); len(rest) != 0 {
		t.Fatalf("空参数下除「认证未提交」外不该有缺口，却还有 %+v", rest)
	}
}

// declarationGapsWithoutAttestationUnsubmitted 摘掉「这份报告根本没有认证材料」那一条缺口，
// 并断言它恰好出现一次、点名的是客户端将来会填的那一列。
//
// 为什么需要这个过滤器：①–⑤ 造的都是「只有几条字段行」的合成载荷，本来就不带认证链，
// 所以 ATTESTATION_UNSUBMITTED 在它们身上**必然**出一次。它证明的是「这次没有东西可验」，
// 与这些结构测试要守的事（Code 可指名、顺序即语义、空表不崩）互不相干。
// 把这一条显式摘掉，而不是把断言放宽成「有缺口也行」：后者会让这几条测试再也看不出
// 别的判据什么时候开始说话——那正是本仓库最怕的「绿着但不管事」。
func declarationGapsWithoutAttestationUnsubmitted(t *testing.T, gaps []scoreUndetermined) []scoreUndetermined {
	t.Helper()
	out := make([]scoreUndetermined, 0, len(gaps))
	found := 0
	for _, gap := range gaps {
		if gap.Reason != scoreReasonAttestationUnsubmitted {
			out = append(out, gap)
			continue
		}
		found++
		if gap.Axis != axisDeclaration {
			t.Fatalf("「认证未提交」的缺口落在 %q 轴上，应当在声明轴 %q 上", gap.Axis, axisDeclaration)
		}
		if !sameStrings(gap.Keys, []string{attestationChainParameter}) {
			t.Fatalf("「认证未提交」的缺口点名了 %v，应当是 %q（那是客户端将来会填的那一列）",
				gap.Keys, attestationChainParameter)
		}
	}
	if found != 1 {
		t.Fatalf("「认证未提交」的缺口出现了 %d 次，应当在每份不带认证材料的载荷上恰好一次", found)
	}
	return out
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
	gaps = declarationGapsWithoutAttestationUnsubmitted(t, gaps)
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
		gaps = declarationGapsWithoutAttestationUnsubmitted(t, gaps)
		if len(gaps) != 0 {
			t.Fatalf("%q 是普通应用域，却报了缺口：%+v", domain, gaps)
		}
	}

	// 读不到 → 沉默（那是 SELinux 通道自己的缺口，不是这一条）。
	_, gaps = runDeclarationProbes(declarationArgs{
		Parameters: scoreFixture(map[string]string{}, nil),
	})
	gaps = declarationGapsWithoutAttestationUnsubmitted(t, gaps)
	if len(gaps) != 0 {
		t.Fatalf("没有读数却报了缺口：%+v", gaps)
	}
}

// ⑥ 批 1 的三条纯算术判据必须真的接上末端：只认 runDeclarationProbes 的产物。
//
// 与 ⑤ 同一个理由（包一层不能变成空转），但这里多守一件事：这三条**只读
// parameters**，所以 Run 里用 args.Parameters 就够——一旦哪天有人顺手改成读
// Gate / Labels，这份用例仍然绿（它只造 parameters），而真实报告里那条判据会
// 开始因为闸门而沉默或乱说。所以下面的载荷刻意只填字段行，不填任何标签。
func TestDeclarationRegistryArithmeticProbesEmitGap(t *testing.T) {
	cases := []struct {
		code   string
		values map[string]string
		keys   []string
	}{
		{
			// 真实值 420 被改成 160：界面像另一台机器，分辨率与尺寸不会跟着变。
			code: scoreReasonDisplayGeometryInconsistent,
			values: map[string]string{
				"display.resolution":   "1080 × 2400",
				"display.densityDpi":   "160 dpi",
				"display.sizeEstimate": "6.4 英寸",
			},
			keys: []string{"display.resolution", "display.densityDpi", "display.sizeEstimate"},
		},
		{
			// 窗口是屏幕的两倍面积。
			code: scoreReasonWindowLargerThanDisplay,
			values: map[string]string{
				"display.windowSize": "2160 × 4800 px",
				"display.resolution": "1080 × 2400",
			},
			keys: []string{"display.windowSize", "display.resolution"},
		},
		{
			// abi64 不在 abis 里：只中①，缺口点名两个字段。
			// 刻意不叠加「64 位 ABI 配 32 位 arch」，因为那样会同时中②，
			// 而这一层要证明的是「注册表接上了」，不是「判据怎么排序键」。
			code: scoreReasonAbiInconsistent,
			values: map[string]string{
				"cpu.abi64": "arm64-v8a",
				"cpu.abis":  "armeabi-v7a, armeabi",
			},
			keys: []string{"cpu.abi64", "cpu.abis"},
		},
	}

	for _, c := range cases {
		deductions, gaps := runDeclarationProbes(declarationArgs{
			Parameters: scoreFixture(c.values, nil),
		})
		if len(deductions) != 0 {
			t.Fatalf("%s 是只记缺口的判据，却产出了 %d 条扣分：%+v", c.code, len(deductions), deductions)
		}
		found := false
		for _, gap := range gaps {
			if gap.Reason != c.code {
				continue
			}
			found = true
			if gap.Axis != axisDeclaration {
				t.Fatalf("%s 的缺口落在 %q 轴上，应当在声明轴 %q 上", c.code, gap.Axis, axisDeclaration)
			}
			if len(gap.Keys) != len(c.keys) {
				t.Fatalf("%s 点名了 %v，应当是 %v", c.code, gap.Keys, c.keys)
			}
			for index, key := range c.keys {
				if gap.Keys[index] != key {
					t.Fatalf("%s 第 %d 个字段是 %q，应当是 %q（顺序也要对）",
						c.code, index, gap.Keys[index], key)
				}
			}
		}
		if !found {
			t.Fatalf("%s 没有从注册表产出缺口——包一层之后判据就不执行了：%+v", c.code, gaps)
		}
	}
}

// ⑦ 批 1 的三条顺序必须等于原来内联的顺序。
//
// 顺序是语义：这条用例把它变成数据。写成「定位到批 1 的第一条再比后两条」而不是
// 「钉死整张表」，是因为后面还有二十多条等着分批搬，钉死整张表会让每一批都要改这里
// ——那不是守卫，那是搬家时的额外负担。
//
// 也不能再写成「尾部三条」了：批 2 的六条已经接在批 1 后面（见 ⑧），批 1 不再是尾部。
// 所以这里改成「按 Code 定位批 1 起始位置，再逐条比后两条」，无论后面再接多少批都成立。
func TestDeclarationRegistryBatchOneKeepsInlineOrder(t *testing.T) {
	codes := declarationProbeCodes()
	want := []string{
		scoreReasonDisplayGeometryInconsistent,
		scoreReasonWindowLargerThanDisplay,
		scoreReasonAbiInconsistent,
	}
	start := -1
	for index, code := range codes {
		if code == want[0] {
			start = index
			break
		}
	}
	if start < 0 {
		t.Fatalf("注册表里找不到批 1 的第一条 %q：%v", want[0], codes)
	}
	if start+len(want) > len(codes) {
		t.Fatalf("批 1 从位置 %d 开始，但注册表只有 %d 条，放不下三条：%v", start, len(codes), codes)
	}
	for index := range want {
		if codes[start+index] != want[index] {
			t.Fatalf("注册表位置 %d 是 %q，原来内联的顺序是 %q（顺序变了，deductions/gaps 的次序就变了）",
				start+index, codes[start+index], want[index])
		}
	}
}

// ⑧ 批 2 六条的顺序必须等于原来内联的顺序。
//
// 照 ⑦ 的写法：只钉这六条，因为前面还有二十多条等着分批搬，钉死整张表会让每一批
// 都要改这里。这里额外守一件事——批 2 的六条里，heap 与 refresh 虽然同在
// runtime_consistency.go 一个文件、共用一段文件头注释，但它们是**两个独立函数**，
// 所以必须是**两条**注册条目（顺序 heap 在 refresh 前）。如果哪天有人「为了好看」
// 把它们合并成一条，这里的长度/顺序断言会立刻红。
//
// ⚠ 这一条原来写的是 `codes[len(codes)-len(want):]`（「尾部六条」）。批 3 接上之后
// 尾部就不是批 2 了，那个写法会立刻红——而它红的原因是**写法过期**，不是判据错了。
// 所以改成和 ⑦ 一样的「按 Code 定位起点」：钉的是「这六条相邻且顺序如此」，
// 与它们后面还有没有别的批无关。
func TestDeclarationRegistryBatchTwoKeepsInlineOrder(t *testing.T) {
	codes := declarationProbeCodes()
	want := []string{
		scoreReasonGraphicsStackInconsistent,
		scoreReasonHeapLimitInconsistent,
		scoreReasonRefreshNotInModes,
		scoreReasonWifiFrequencyOutOfBand,
		scoreReasonCodecVendorMismatch,
		scoreReasonSensorFifoCountExceedsTotal,
	}
	start := -1
	for index, code := range codes {
		if code == want[0] {
			start = index
			break
		}
	}
	if start < 0 {
		t.Fatalf("注册表里找不到批 2 的第一条 %q：%v", want[0], codes)
	}
	if start+len(want) > len(codes) {
		t.Fatalf("批 2 从位置 %d 开始，但注册表只有 %d 条，放不下六条：%v", start, len(codes), codes)
	}
	for index := range want {
		if codes[start+index] != want[index] {
			t.Fatalf("注册表位置 %d 是 %q，原来内联的顺序是 %q（顺序变了，gaps 的次序/去重就变了）",
				start+index, codes[start+index], want[index])
		}
	}
	// 批 2 必须紧跟在批 1 之后：批 1 的三条是原内联顺序里更早的那一段，
	// 六条不能越过它们跑到更前面去（那会和 ⑦ 撞车，两批的顺序语义就互相矛盾了）。
	batchOne := []string{
		scoreReasonDisplayGeometryInconsistent,
		scoreReasonWindowLargerThanDisplay,
		scoreReasonAbiInconsistent,
	}
	before := start - len(batchOne)
	if before < 0 {
		t.Fatalf("批 2 从位置 %d 开始，前面放不下批 1 的三条：%v", start, codes)
	}
	for index := range batchOne {
		if codes[before+index] != batchOne[index] {
			t.Fatalf("批 1 第 %d 条在注册表位置 %d 是 %q，应当是 %q（批 2 不该插到批 1 中间）",
				index, before+index, codes[before+index], batchOne[index])
		}
	}
}

// ⑨ 批 3 八条的顺序必须等于原来内联的顺序。
//
// 与 ⑦⑧ 同一个理由：只钉这八条，不钉整张表。
//
// 这里还钉两件本批特有的事：
//
//  1. **两条「一个函数两种原因码」的判据必须是相邻的两条**，且 Code 不是任何一个原因码。
//     bootStateFinding 与 appProvenanceFinding 各自会写 BOOT_STATE_UNKNOWN /
//     VERITY_NOT_ENFORCING_WHILE_VERIFIED、FOREIGN_PACKAGE / UNKNOWN_SIGNER 里的一个。
//     如果哪天有人「为了对称」把它们拆成四条，这条断言会红——拆分会让同一个函数在一次
//     评分里被调两遍，而函数是短路的，第二遍永远是空转。
//  2. 八条都排在这两张「一个函数两条码」的位置上，顺序必须是原来的内联顺序，
//     不是字母序、也不是「缺口优先/扣分优先」那种想当然的分组。
func TestDeclarationRegistryBatchThreeKeepsInlineOrder(t *testing.T) {
	codes := declarationProbeCodes()
	want := []string{
		scoreReasonCoreCountMismatch,
		"BOOT_STATE_SELF_CONSISTENCY",
		"APP_PROVENANCE",
		scoreReasonBitnessMismatch,
		scoreReasonGlesVersionMismatch,
		scoreReasonDisplayResolutionMismatch,
		scoreReasonDisplayRefreshMismatch,
		scoreReasonReleaseApiMismatch,
	}
	start := -1
	for index, code := range codes {
		if code == want[0] {
			start = index
			break
		}
	}
	if start < 0 {
		t.Fatalf("注册表里找不到批 3 的第一条 %q：%v", want[0], codes)
	}
	if start+len(want) > len(codes) {
		t.Fatalf("批 3 从位置 %d 开始，但注册表只有 %d 条，放不下八条：%v", start, len(codes), codes)
	}
	for index := range want {
		if codes[start+index] != want[index] {
			t.Fatalf("注册表位置 %d 是 %q，原来内联的顺序是 %q（顺序变了，gaps 的次序就变了）",
				start+index, codes[start+index], want[index])
		}
	}

	// 多码判据的 Code 不得与任何一个它可能写下的原因码相同：登记项的身份是「一次判据
	// 调用」，不是「一个原因码」。取等就等于宣称「这条探针只会产出那个码」，而它不会。
	multiCodeProbes := []string{"BOOT_STATE_SELF_CONSISTENCY", "APP_PROVENANCE"}
	reasonCodes := []string{
		scoreReasonBootStateUnknown, scoreReasonVerityNotEnforcingWhileVerified,
		scoreReasonForeignPackage, scoreReasonUnknownSigner,
	}
	for _, probeCode := range multiCodeProbes {
		for _, reasonCode := range reasonCodes {
			if probeCode == reasonCode {
				t.Fatalf("多码判据的 Code %q 与原因码同名：它会在报告里被读成「只出这一个码」", probeCode)
			}
		}
	}
}

// ⑩ 批 4 十二条的顺序必须等于原来内联的顺序。
//
// 与 ⑦⑧⑨ 同一个理由（顺序即语义），但这一批多守两件事：
//
//  1. **这是第一批搬扣分的判据**。前三批十七条只产出缺口，顺序错了最多少一条提示；
//     这一批的扣分进轴分、轴分进总分、总分进 band，而 R2 的「同一根因只算一次」正是靠
//     「哪条判据先定价」维持的（例如硬通道冲突先于 overlay 定价、认证矛盾先于缺口）。
//  2. 其中两条是**双返回值**（DECLARATION_TIMELINE / SOC_FREQ_TABLE）。它们「要么扣分、
//     要么缺口」的纪律由 ⑪ 单独钉住，这里只钉位置。
//
// 定位方式仍是「按 Code 找起点」，不假定自己在尾部：将来再有批次接在后面，这条不会
// 因为它不再是尾部而红（⑧ 曾经写成「尾部六条」，批 3 接上就红了一次——红的原因是写法
// 过期，不是判据错了）。
func TestDeclarationRegistryBatchFourKeepsInlineOrder(t *testing.T) {
	codes := declarationProbeCodes()
	want := []string{
		"OVERLAY_EVIDENCE_GAP",
		scoreReasonModelCodenameMismatch,
		"IDENTITY_COVERAGE_GAP",
		scoreCodeModelCodenameConflict,
		scoreCodeBuildIdCodenameConflict,
		scoreCodeBoardProductCodenameConflict,
		scoreCodeHardwareCodenameConflict,
		"DECLARATION_TIMELINE",
		"SOC_FREQ_TABLE",
		"ATTESTATION_CONFLICT",
		"ATTESTATION_GAP",
		"ATTESTATION_UNSUBMITTED",
	}
	start := -1
	for index, code := range codes {
		if code == want[0] {
			start = index
			break
		}
	}
	if start < 0 {
		t.Fatalf("注册表里找不到批 4 的第一条 %q：%v", want[0], codes)
	}
	if start+len(want) > len(codes) {
		t.Fatalf("批 4 从位置 %d 开始，但注册表只有 %d 条，放不下十二条：%v", start, len(codes), codes)
	}
	for index := range want {
		if codes[start+index] != want[index] {
			t.Fatalf("注册表位置 %d 是 %q，原来内联的顺序是 %q（顺序变了，扣分的先后与 R2 的「只算一次」就变了）",
				start+index, codes[start+index], want[index])
		}
	}

	// 批 4 必须紧跟在批 3 之后：批 3 是原内联顺序里紧邻的上一段，
	// 十二条不能越过它们跑到更前面去（那会和 ⑨ 撞车，两批的顺序语义互相矛盾）。
	batchThree := []string{
		scoreReasonCoreCountMismatch,
		"BOOT_STATE_SELF_CONSISTENCY",
		"APP_PROVENANCE",
		scoreReasonBitnessMismatch,
		scoreReasonGlesVersionMismatch,
		scoreReasonDisplayResolutionMismatch,
		scoreReasonDisplayRefreshMismatch,
		scoreReasonReleaseApiMismatch,
	}
	before := start - len(batchThree)
	if before < 0 {
		t.Fatalf("批 4 从位置 %d 开始，前面放不下批 3 的八条：%v", start, codes)
	}
	for index := range batchThree {
		if codes[before+index] != batchThree[index] {
			t.Fatalf("批 3 第 %d 条在注册表位置 %d 是 %q，应当是 %q（批 4 不该插到批 3 中间）",
				index, before+index, codes[before+index], batchThree[index])
		}
	}
}

// ⑪ 双返回值判据必须二选一：`(deduction, gap)` 在 Run 里不许两边同时吐。
//
// 为什么值得单独立一条：declarationTimeline / declarationFreqTable 的返回值形状本来是
// 「要么矛盾、要么缺口」。搬进注册表时最容易犯的错是「反正 Run 能返回两个切片，那就都
// 返回」——那样同一件事既扣 5 / 12 分、又算作未定，读者只能得出「扣分是猜的」：
// 扣分要进 band，缺口要进「这次没核成」的叙事，两个结论互相打架。
//
// 所以这条用例对每条判据各造两组载荷：一组必然扣分、一组必然缺口，然后断言
// **另一侧是空的**。只断言「扣分那一组扣了分」不够——那证明不了它没有顺手也吐一条缺口。
func TestDeclarationRegistryDoubleReturnProbesEmitExactlyOneSide(t *testing.T) {
	cases := []struct {
		code        string
		deductPays  map[string]string
		gapPays     map[string]string
		deductCode  string
		gapContains string
	}{
		{
			// 真实伪装样本的形状：buildTime 2024-08-13 / patch 2026-07-05，晚 23 个月。
			code:       "DECLARATION_TIMELINE",
			deductPays: map[string]string{"system.buildTime": "2024-08-13T01:28:42Z", "system.patch": "2026-07-05"},
			// 行在档、值读不懂 → 缺口（不是沉默）。patch 缺席不算缺口，所以只造一侧坏值。
			gapPays:     map[string]string{"system.buildTime": "不是时间"},
			deductCode:  "DECLARATION_TIMELINE_INVERSION",
			gapContains: "system.buildTime",
		},
		{
			// 声明的 SoC 已登记、而阶梯是另一颗芯片的 → 矛盾。
			code:       "SOC_FREQ_TABLE",
			deductPays: map[string]string{"system.socModel": "gs101", "cpu.cpufreqTable": sdm845Table},
			// 阶梯读了，但声明里没有一颗登记过的 SoC → SOC_FREQ_UNCOMPARABLE。
			gapPays:     map[string]string{"cpu.cpufreqTable": sdm845Table},
			deductCode:  "SOC_FREQ_TABLE_MISMATCH",
			gapContains: "cpu.cpufreqTable",
		},
	}

	for _, c := range cases {
		probe := declarationProbeByCode(t, c.code)

		deductions, gaps := probe.Run(declarationArgs{Parameters: scoreFixture(c.deductPays, nil)})
		if len(deductions) != 1 || deductions[0].Code != c.deductCode {
			t.Fatalf("%s 的扣分侧应当恰好一条 %s，实际 %+v", c.code, c.deductCode, deductions)
		}
		if len(gaps) != 0 {
			t.Fatalf("%s 已经扣分了，却又吐了 %d 条缺口：%+v（同一件事既扣分又算未定，读者只会认为扣分是猜的）",
				c.code, len(gaps), gaps)
		}

		deductions, gaps = probe.Run(declarationArgs{Parameters: scoreFixture(c.gapPays, nil)})
		if len(deductions) != 0 {
			t.Fatalf("%s 的缺口侧不该扣分，却扣了 %+v（缺口是 0 分的判据，扣分说明两侧都吐了）",
				c.code, deductions)
		}
		if len(gaps) != 1 {
			t.Fatalf("%s 的缺口侧应当恰好一条缺口，实际 %d 条：%+v", c.code, len(gaps), gaps)
		}
		if !containsString(gaps[0].Keys, c.gapContains) {
			t.Fatalf("%s 的缺口点名了 %v，应当含 %q", c.code, gaps[0].Keys, c.gapContains)
		}
	}
}

// declarationProbeByCode 按 Code 取一条判据，取不到就 Fatal。
//
// 取不到时 Fatal 而不是 Skip：上面那些用例守的是「这条判据还在注册表里、位置还对",
// 一条被改名或被删掉的判据必须红，否则守卫会安静地不再检查任何东西。
func declarationProbeByCode(t *testing.T, code string) declarationProbe {
	t.Helper()
	for _, probe := range declarationProbes() {
		if probe.Code == code {
			return probe
		}
	}
	t.Fatalf("注册表里找不到判据 %q：%v", code, declarationProbeCodes())
	return declarationProbe{}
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
