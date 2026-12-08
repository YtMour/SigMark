// 声明轴：把「设备说的」和「量出来的」逐条对账，外加证据档位与时间线。
//
// 原先长在 score.go 里，和另外两根轴挤在同一份 3667 行文件中。2026-12-08 那一轮，
// ABI 检查被插进了 declarationTimeline 的 if 分支，只在「时间线有问题」时才跑
// （judgement_nesting_test.go 的由来）。三根轴各占一个文件后，「这条判据属于哪根轴」
// 只看文件名即可，插入点有了物理边界，混插别人分支的改动在评审里一眼可见。
//
// ## 2026-12-09 第二轮：声明轴自己也拆了
//
// 上一轮把轴分开了，但声明轴内部仍然是「一个 909 行的文件 + 一个 374 行的
// declarationAxis」。那 374 行混着字段集闸门、身份通道、时间线、频率表、证明通道，
// 以及十几处 `if gap := ...` 的内联判据出口——注册表接管了单条判据之后，剩下的
// 主体反而是最难读的部分：读者要记住整整 374 行才知道「这条 if 属于哪套语义」。
//
// 于是按**短路语义**（而不是按行数平均）再切一刀：
//
//	axis_declaration.go              ← 你在这里：只决定按什么顺序问哪几个问题
//	axis_declaration_outlets.go      ← 三条标签出口：状态机 + scoreCap + 覆盖率分母
//	axis_declaration_timeline.go     ← 时间线与频率表：「要么扣分、要么缺口」的二选一
//	axis_declaration_attestation.go  ← 证明通道：alreadyPriced 一票否决 + 两套启动词表
//
// 为什么切在这四条线上：这四块的返回形状与失败方向各不相同。标签出口是一整套状态机
// （可同时产出扣分、上限、缺口，还参与分母），时间线/频率表永远只产出一侧，
// 证明通道会被别处的结论一票否决。形状不同的东西放在同一个函数里，每读一处
// `if deduction, gap := ...` 都要重新确认「这条到底允许两个都报吗」，而答案不在签名里。
//
// 三条标签出口**仍然不进注册表**：它们的 Run 签名表达不了 scoreCap 与 decided/total
// 记账。这条分工没有变，变的只是它们从「另一个 374 行函数的中间」搬到了自己有名字的
// 文件里。
package main

// usageFreshBootPoints 属于**使用轴**，却从 2026-12-08 拆分起就声明在本文件里。
//
// 为什么不顺手搬到 axis_usage.go：那是别人的文件（本轮写作用域只有 axis_declaration*.go），
// 而一个跨轴的常量搬错地方不会报错，只会让下一次「这个数从哪来」的搜索多绕一圈。
// 留在这里至少它的来历写在同一行注释里；真要搬，得两边一起改（usageFreshBootPoints
// 的使用点在 axis_usage.go，测试也在那边钉着它的值）。
const usageFreshBootPoints = 12

// declarationAxis prices what the device *says* about itself. It takes the raw parameters as
// well as the labels because the timeline cross-check (buildTime vs patch) reads two archived
// rows directly: neither is a profile label, and inventing a label for them would put a
// twelfth name in the ledger that no document lists.
//
// gates 是可选闸门（见 scoreGateOf）：只测一条轴的单元测试不传，闸门保持 no-op。
//
// 本函数只做**编排**：顺序、落账、收尾。它不自己判断任何一件事——判断都在下面三个
// 出口函数和注册表里。这样做的直接好处是「把新判据插进别人的 if 分支」在这里没有语法
// 表示：本函数体里没有一个可以插判据的嵌套分支（原来的十几处都在出口函数与注册表里）。
func declarationAxis(labels []profileLabel, parameters []Parameter, gates ...scoreGate) (scoreAxis, []scoreCap, []scoreUndetermined) {
	gate := scoreGateOf(gates)
	axis := newScoreAxis(axisDeclaration)
	caps := []scoreCap{}
	undetermined := []scoreUndetermined{}

	// 顺序即语义：硬件声明 → 身份 → overlay 是原内联的段序，三段各自产出、这里统一落账。
	//
	// 出口函数只报「自己产出了什么」，不碰 axis：谁按什么顺序往轴上写扣分、
	// caps 与缺口，在这十来行里一眼可见，而不是散在四个函数里各写一次 append。
	// 分母也由这里统一累加——覆盖率是「这台机器上能问几个问题」，只有编排层看得全。
	hardware, _ := scoreLabelByCode(labels, "hardware_declaration_conflict")
	identity, _ := scoreLabelByCode(labels, "identity_conflict")
	portions := []declarationPortion{
		declarationHardwareOutlet(hardware),
		declarationIdentityOutlet(identity),
		declarationOverlayOutlet(parameters, hardware),
	}
	for _, portion := range portions {
		axis.Deductions = append(axis.Deductions, portion.deductions...)
		caps = append(caps, portion.caps...)
		undetermined = append(undetermined, portion.gaps...)
	}
	decided, total := declarationUnits(portions...)

	// ── 下面这一整段原本是十三条内联判据，批 2 / 批 3 / 批 4 已把它们全部搬进
	// declarationProbes()，这里只剩一次遍历调用。 ─────────────────────────────────
	//
	// 原内联顺序（也就是注册表里的顺序，逐条都有 Code 可查）：
	//   批 2：graphics → heap → refresh → wifi → codec → sensor
	//   批 3：cores → boot → appProvenance → bitness → gles → 默认分辨率 → 默认刷新率 → release/api
	//   批 4：overlay 缺口 → 型号↔代号缺口 → 身份覆盖缺口 → 型号↔代号矛盾 → 构建号代号 →
	//         product 代号 → hardware 代号 → 时间线 → 频率表 → 认证矛盾 → 认证缺口 → 认证未提交
	//
	// 三条需要单独记住的事，细节都在注册表对应条目上：
	//   - IDENTITY_COVERAGE_GAP 读 args.Undetermined 去重，**它的位置就是语义**（文件头警示）；
	//   - DECLARATION_TIMELINE / SOC_FREQ_TABLE 是「要么扣分、要么缺口」的二选一；
	//   - ATTESTATION_CONFLICT 与 ATTESTATION_GAP 原内联是 else if，两条互斥（证明见注册表）。
	//
	// 要改这些判据，改的是 declarationProbes() 里的那一条，不是这里：
	// 「把新判据插进别人的 if 分支」这个动作在本函数里已经没有语法表示——本批之前
	// 为此踩过六次，而结构守卫只能事后抓，注册表是事前根除。
	if probeDeductions, probeGaps := runDeclarationProbes(declarationArgs{
		Parameters: parameters, Hardware: hardware, Labels: labels, Gate: gate,
		Undetermined: undetermined,
	}); len(probeDeductions) > 0 || len(probeGaps) > 0 {
		axis.Deductions = append(axis.Deductions, probeDeductions...)
		undetermined = append(undetermined, probeGaps...)
	}

	finalizeScoreAxis(&axis, decided, total)
	return axis, caps, undetermined
}
