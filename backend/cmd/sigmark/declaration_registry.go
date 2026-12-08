package main

// 声明轴判据注册表。
//
// ## 要解决的问题：判据没有名字，只有位置
//
// `declarationAxis` 是一个 400 多行的顺序函数，二十多条判据以内联 if 的形式排在它里面：
//
//	if gap := displayGeometryFinding(parameters); gap != nil { ... }
//	if deduction, gap := declarationTimeline(parameters); deduction != nil { ... } else if gap != nil { ... }
//
// 在这个形状下，「加一条判据」的唯一动作是**在某一行旁边插一个 if**。而一个 if 语句
// 在任何一层嵌套里都是合法的：插在函数体顶层能跑，插进别人的 `else if` 分支内部
// 同样能编译、同样过 vet、同样过 lint——只是它从此**只在那个分支成立时才执行**。
//
// 这不是假设。本批 26 条判据的开发过程中，**六次**把新判据误插进了别人的
// `if deduction, gap := ...` 分支内部。每一次都是
// TestNoFindingCallNestsInsideAnotherBranch 事后抓出来的（它扫 score.go 的 AST，
// 找「IfStmt 的 Body 里出现了 *Finding / *Conflict / *Mismatch 调用」）。
//
// ## 那条守卫治不了根
//
// 它是**事后检测**，而且边界写在命名约定上：只认 Finding / Conflict / Mismatch 三种后缀。
// 一条「不产生新原因码、名字也不带这些后缀」的判据藏在别人的分支里，它一个字都不会说。
// 更根本的是：守卫回答的是「有没有插错」，而插错这件事本身仍然可能发生——每次加判据，
// 作者仍然要在一个 400 行的函数里自己找「我该插在哪一行」，而正确答案不在类型里、
// 不在签名里，只在别人的注释里。
//
// ## 注册表做了什么：把「位置」这个变量删掉
//
// 判据不再是一个语句的位置，而是**一个列表元素**。列表元素没有「里面」：
//
//   - 要加一条判据，就在 declarationProbes() 的返回值里加一个元素；
//   - 要调整顺序，就移动元素；
//   - 语法上不存在「把一条判据插进另一条判据的分支内部」这个动作——它根本不成句。
//
// 所以「插错位置」不是被检测出来的，而是**写不出来**。这是它与守卫的本质区别：
// 守卫要求作者不犯错，注册表让这类错误没有语法表示。
//
// 三个附带收益，都是内联形状给不了的：
//
//  1. **顺序是数据**。declarationProbes() 的返回顺序就是执行顺序，可以被测试逐条钉住
//     （TestDeclarationRegistryPreservesExecutionOrder），而不是靠读 400 行代码确认。
//  2. **判据有稳定标识**。Code 让守卫能查「唯一且非空」（declarationProbeCodes），
//     也让一条判据能在报告、日志、缺陷台账里被指名，而不必说「declarationAxis 里第 N 个 if」。
//  3. **输入是只读参数包**。每条判据只拿到 declarationArgs，看不到上一条判据的局部变量，
//     也就不可能「顺手复用」别人的中间结果——那正是判据之间长成意大利面的起点。
//
// ## 分批迁移（2026-12-09 已完成：18 → 30 条）
//
// 本文件最初只登记一条判据（PRIVILEGED_SELINUX_DOMAIN），其余由维护者分批搬。
// 一次搬完会让「哪条判据变了行为」无法逐条核对：顺序内联与注册表两种形状在迁移窗口内
// 必须能共存，而共存的前提是每批只动一两条、每批都有独立的 diff 与测试。
//
// 四批落地顺序与条数：
//
//	初始 1 条  PRIVILEGED_SELINUX_DOMAIN
//	批 1 3 条  三条纯算术缺口（display / window / abi）
//	批 2 6 条  graphics / heap / refresh / wifi / codec / sensor
//	批 3 8 条  cores / boot / appProvenance / bitness / gles / 默认分辨率 / 默认刷新率 / release-api
//	批 4 12 条 overlay 缺口 → 型号↔代号缺口 → 身份覆盖缺口 → …→ 认证未提交（第一批搬扣分的）
//
// ## 现在的布局：一批一个文件（2026-12-09 拆分）
//
// 30 条挤在一个函数里时，函数本体 579 行——它是数据表，但「想加一条判据要滚过 30 条已有
// 条目」和「diff 里永远看不出这一批加了什么」这两件事，与「语法上插不进别人的分支」
// 是两种不同的失败。所以按上面的批次切开，每批一个文件：
//
//	declaration_registry_batch1.go  SELinux 域 + display / window / abi
//	declaration_registry_batch2.go  graphics / heap / refresh / wifi / codec / sensor
//	declaration_registry_batch3.go  cores / boot / appProvenance / bitness / gles / 两个默认 / release-api
//	declaration_registry_batch4.go  overlay / 型号↔代号 / 身份覆盖 / 时间线 / 频表 / attestation
//
// 本文件从此只留：类型定义、declarationProbes() 的**拼接**、以及执行器。
// 拼接顺序 = 原内联顺序 = 原单函数里的元素顺序，这一点由注册表顺序守卫逐批钉住；
// 它也是硬约束，因为 identityCoverageGap 读 args.Undetermined 去重，「排第几位」是可观察语义
// （见 declarationProbes 上面那段警示）。
//
// **还剩三条内联，且它们不该进注册表**：hardware_declaration_conflict、
// identity_conflict、overlay_codename 三块「标签出口」在 declarationAxis 里仍然内联。
// 原因不是没搬完，而是 `Run` 的签名表达不了它们要产出的东西：它们各自还要写
// scoreCap（DECISIVE_FOREIGN_PROFILE / DECISIVE_KERNEL_PROJECTION / DECISIVE_IDENTITY_APP_UID…）
// 并参与 decided/total 的分母记账。硬塞进注册表只能靠「判据偷偷改轴的状态」—
// 那正是本文件开头要消灭的耦合，所以宁可让它们留在轴上，也不把注册表撑成一个万能盒子。

// declarationProbe 是一条声明轴判据。
//
// 它只描述两件事：稳定的 Code，和「跑一次要追加什么」。刻意不提供的：RequiresAttestation
// 之类的开关、优先级、权重、是否参与分母——每多一个字段，注册表就多一条「必须按规矩填」
// 的隐性契约，而隐性契约正是这次重构要消灭的东西。判据需要更多输入时，加的是
// declarationArgs 的字段（一处），不是每个 probe 上的开关（二十多处）。
type declarationProbe struct {
	// Code 是稳定标识：报告、日志、缺陷台账都用它指名这条判据。
	//
	// 它不参与计分，所以改它不会移动任何历史报告的数值——也正因如此，改名必须同时
	// 改引用它的地方（台账、守卫、探针测试），否则名字与产物就对不上号，而那种
	// 「对不上号」在台账里表现为「这条已修」，实际上没有任何东西被验证过。
	Code string
	// Run 返回这条判据要追加的东西。nil 表示什么也没有。
	//
	// 两个返回值都是**追加量**，不是最终值：判据不许返回整条轴的最终状态，也不许
	// 自己去读别的判据产出了什么（唯一例外是 Undetermined 的去重，见 declarationArgs）。
	// 允许「判据改写另一条判据的结论」，等于把顺序依赖从「列表位置」搬回「数据流」，
	// 换个地方重新长出耦合。
	Run func(args declarationArgs) (deductions []scoreDeduction, gaps []scoreUndetermined)
}

// declarationArgs 是一条判据能看到的全部输入。
//
// 它是**值**，不是指针：判据拿到的是一份副本，改不动调用方的东西，也改不动下一条判据。
// 唯一会随执行推进的字段是 Undetermined（见 runProbes 的注释）。
type declarationArgs struct {
	// Parameters 是这份报告的原始字段行。
	Parameters []Parameter
	// Hardware 是硬件声明标签（hardware_declaration_conflict）的判定结果。
	// 声明轴的多条判据都要读它，所以在这里传一次，而不是每条判据自己再 scoreLabelByCode 一遍。
	Hardware profileLabel
	// Labels 是全部画像标签，供需要**别的**标签的判据按 Code 取用。
	Labels []profileLabel
	// Gate 是字段集闸门：判据据此判断某条通道在这份字段集里到底存不存在。
	// 「不存在」与「读了但读不到」是两种缺口，修法不同，不能混成一句。
	Gate scoreGate
	// Undetermined 是**到这条判据执行前**为止已经产生的全部缺口。
	//
	// 存在的理由只有一个：identityCoverageGap 要按「已经被点过名的键」去重——同一个键
	// 在缺口列表里出现两次，读者会以为有两件事，实际是一件。去重必须看全局，所以这个
	// 字段必须在每条判据执行前刷新，而不能只是调用方传进来的初始值：那样第 5 条判据
	// 就看不见第 2 条刚产生的缺口，去重直接失效。
	Undetermined []scoreUndetermined
}

// declarationProbes 是注册表本体：**返回顺序即执行顺序**，各批按原内联顺序首尾相接。
//
// 每次调用都从各批函数拿到全新的字面量切片，再拼进一个新建的切片，而不是维护一个包级
// var。理由：包级切片会被任何拿到它的人原地改（append 进 cap 里、换掉某个元素），于是
// 「注册表」变成一份谁都能改的全局状态，顺序也就不再可测。代价是每次多分配几次——
// 注册表只有三十条，且它在一份报告的评分里只被调用一次。
//
// 拼接用的是 make 出来的零长切片，不是 append(批一, 批二...)：后者在批一留出剩余容量时
// 会写进批一的底层数组，那就把「每批返回新字面量」这个保证又还给了 append 的运气。
//
// ## ⚠ 往表里插判据之前先读这段：identityCoverageGap 的「第几位」是可观察语义
//
// 有一条判据的特殊性必须点破：**identityCoverageGap 读 args.Undetermined 做去重**——
// 它按「已经被点过名的键」跳过重复缺口。内联时代它读的是 declarationAxis 里此刻的
// 局部累加器；搬进注册表之后，runProbes 会**边跑边把当前已产出的缺口灌进 args.Undetermined**
// （见 runProbes 里那行赋值）。于是它「排在注册表第几位」第一次变成了**可观察语义**：
// 排在它前面的判据产出的缺口，它看得见、会去重；排在它后面的，它看不见。
//
// 这一点在内联形状下是隐性的（顺序藏在 400 行代码里，谁也说不清），在注册表里却是
// 一行列表位置就能改变的**行为差异**。所以：以后往 identityCoverageGap **前面**插任何判据，
// 都必须先想清楚——那条判据产出的缺口键，会不会刚好是 identityCoverageGap 也要点名的键？
// 会的话，插前面就会让它的缺口被提前「占名」而被去重掉，报告里少一条、且没有任何报错。
// 新增判据默认加在表尾，就是想改变这条顺序时再显式移动元素。
//
// 分批之后这条警示多了一层含义：现在的「第几位」是**批序 + 批内序**，改批顺序和改批内
// 顺序一样会动它；而且它是批 4 的第三条，前面必然压着批 1–3 的十七条——这正是它比内联
// 时代多看见那些缺口的原因，逐键核对写在 batch4 里那条条目上。
func declarationProbes() []declarationProbe {
	batches := [][]declarationProbe{
		declarationProbesBatchOne(),
		declarationProbesBatchTwo(),
		declarationProbesBatchThree(),
		declarationProbesBatchFour(),
	}
	total := 0
	for _, batch := range batches {
		total += len(batch)
	}
	probes := make([]declarationProbe, 0, total)
	for _, batch := range batches {
		probes = append(probes, batch...)
	}
	return probes
}

// declarationProbeCodes 按注册顺序返回全部 Code，供守卫检查「唯一且非空」。
//
// 单独开一个函数，而不是让守卫直接遍历 declarationProbes()：守卫要查的是「注册表这个
// 数据结构对不对」，不该为了取一串字符串就把全部闭包构造出来。
func declarationProbeCodes() []string {
	probes := declarationProbes()
	codes := make([]string, 0, len(probes))
	for _, probe := range probes {
		codes = append(codes, probe.Code)
	}
	return codes
}

// runDeclarationProbes 按注册表顺序执行全部判据，把 deductions 与 gaps 依次追加。
//
// 返回值永远是**非 nil 空切片**：调用方会把它直接接进 axis.Deductions / undetermined，
// 而 JSON 里 `[]` 与 `null` 是两种东西——null 会被前端读成「这个后端不认识这个字段」，
// `[]` 才是「查了，没有」。
func runDeclarationProbes(args declarationArgs) ([]scoreDeduction, []scoreUndetermined) {
	return runProbes(declarationProbes(), args)
}

// runProbes 是执行器本体，判据列表由调用方给。
//
// 单独抽出来只有一个理由：测试要能塞两条假判据进去，验证「第二条看得见第一条的缺口」
// 与「执行顺序 == 列表顺序」。这两件事没法靠「搬完 26 条再看」验证——那时已经晚了。
func runProbes(probes []declarationProbe, args declarationArgs) ([]scoreDeduction, []scoreUndetermined) {
	deductions := []scoreDeduction{}
	gaps := []scoreUndetermined{}

	for _, probe := range probes {
		// Run 为 nil 的条目当作「这条判据还没写」直接跳过，不 panic。
		// 生产路径上 panic 会让一份报告的评分整个崩掉，而空 Run 只可能来自
		// declarationProbes() 里的手误——那由 TestDeclarationRegistryCodesUniqueAndNonEmpty
		// 在 CI 里钉住。运行期不崩、测试期必红，两边各守一段，谁也不替谁兜底。
		if probe.Run == nil {
			continue
		}
		// 关键：在**这条判据执行前**把「到目前为止的全部缺口」灌进去。
		//
		// 而且是复制，不是共享底层数组。共享时，判据对 Undetermined 的写入就是写进
		// 累加器本身——改一条已有缺口的原因码会直接改掉报告里那条缺口，而一条写坏的
		// 判据只会在报告里留下一句没人写过的理由（测试里的 hostile 假判据正是这么干的）。
		// 复制让「判据只能读」成为结构事实，而不是注释里的一句纪律。
		//
		// 这是浅复制：Keys 的底层数组仍是共享的。要绕开它得故意往共享切片里写字，
		// 那已经不属于「手滑」的范围；这条注释写出来，是为了下一个人知道边界在哪。
		args.Undetermined = append([]scoreUndetermined{}, gaps...)

		probeDeductions, probeGaps := probe.Run(args)
		deductions = append(deductions, probeDeductions...)
		gaps = append(gaps, probeGaps...)
	}

	return deductions, gaps
}
