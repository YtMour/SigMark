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
// ## 分批迁移
//
// 本文件先只登记一条判据（PRIVILEGED_SELINUX_DOMAIN），其余二十多条由维护者分批搬。
// 一次搬完会让「哪条判据变了行为」无法逐条核对：顺序内联与注册表两种形状在迁移窗口内
// 必须能共存，而共存的前提是每批只动一两条、每批都有独立的 diff 与测试。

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

// declarationProbes 是注册表本体：**返回顺序即执行顺序**。
//
// 每次调用返回一个新的切片字面量，而不是一个包级 var。理由：包级切片会被任何拿到它的人
// 原地改（append 进 cap 里、换掉某个元素），于是「注册表」变成一份谁都能改的全局状态，
// 顺序也就不再可测。字面量没有这个问题，代价是每次多分配一次——注册表只有二十几条，
// 且它在一份报告的评分里只被调用一次。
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
func declarationProbes() []declarationProbe {
	return []declarationProbe{
		// 采集器的 SELinux 域必须是普通应用域（untrusted_app 系列）。
		// 只记缺口、不扣分：它证明「这份报告不是普通应用视角」，不证明「设备是假的」。
		// 判据本体在 selinux_domain.go，这里只做登记。
		{
			Code: "PRIVILEGED_SELINUX_DOMAIN",
			Run: func(args declarationArgs) ([]scoreDeduction, []scoreUndetermined) {
				gap := selinuxDomainFinding(args.Parameters)
				if gap == nil {
					return nil, nil
				}
				return nil, []scoreUndetermined{*gap}
			},
		},

		// ── 批 1：三条纯算术缺口判据 ────────────────────────────────────────────
		//
		// 这三条只读 args.Parameters 的字段行，不读 Hardware / Labels / Gate；
		// 它们之间也没有先后依赖，登记顺序照抄原内联顺序（display → window → abi），
		// 所以即便将来有人把缺口按产出顺序消费，看到的仍是同一个次序。
		//
		// Code 直接用原因码常量，而不是再抄一遍字面量：判据的身份与它在报告里
		// 写下的 reason 必须是同一个字符串，抄两遍就迟早只改一边。

		// 显示几何：分辨率 ÷ 密度 与声明的对角线尺寸必须算得过来（容差 25%）。
		// 改 densityDpi 是最省事的「换一台机器」手法，而分辨率与尺寸不会跟着变。
		// 只记缺口、不扣分：真机的 densityDpi 与物理 dpi 本来就不是同一个数。
		{
			Code: scoreReasonDisplayGeometryInconsistent,
			Run: func(args declarationArgs) ([]scoreDeduction, []scoreUndetermined) {
				gap := displayGeometryFinding(args.Parameters)
				if gap == nil {
					return nil, nil
				}
				return nil, []scoreUndetermined{*gap}
			},
		},

		// 窗口面积：窗口不可能比屏幕大（允许 5% 余量）。
		// 用面积而不是逐边比较，是为了不在折叠机上把「外屏窗口配内屏分辨率」判成缺陷。
		{
			Code: scoreReasonWindowLargerThanDisplay,
			Run: func(args declarationArgs) ([]scoreDeduction, []scoreUndetermined) {
				gap := windowFitsDisplayFinding(args.Parameters)
				if gap == nil {
					return nil, nil
				}
				return nil, []scoreUndetermined{*gap}
			},
		},

		// CPU ABI：abi64 必须是 abis 的子集，且与 arch 的位数一致。
		// 判据只认标准枚举与集合关系，不查登记表，所以不需要基线。
		{
			Code: scoreReasonAbiInconsistent,
			Run: func(args declarationArgs) ([]scoreDeduction, []scoreUndetermined) {
				gap := abiConsistencyFinding(args.Parameters)
				if gap == nil {
					return nil, nil
				}
				return nil, []scoreUndetermined{*gap}
			},
		},

		// ── 批 2：六条只读 parameters 的缺口判据 ────────────────────────────────
		//
		// 这六条同样只读 args.Parameters，不读 Hardware / Labels / Gate。
		// 登记顺序照抄原内联顺序：
		//   graphics → heap → refresh → wifi → codec → sensor
		//
		// 关于「一个探针产出两条缺口」的核对结论（本批**没有**这种情况）：
		// 任务书举的例子是「heap 与 refresh 同在一个函数里」。实际代码里它们虽然同在
		// runtime_consistency.go 这一个**文件**、共用同一段文件头注释，但仍是
		// **两个独立的函数**（heapLimitFinding / refreshModeFinding），各自只返回一条
		// *scoreUndetermined。所以这里必须登记成**两条**，不能合并——合并会把两次独立
		// 调用折叠成一次，改变执行次数与去重语义。其余四条（graphics / wifi / codec /
		// sensor）也都是各一个函数、各一条缺口。

		// 图形栈自洽：glesVendor 与 glesRenderer 必须指向同一家；probeResult=pass 时
		// 两条读数不能是垃圾。原因码 GRAPHICS_STACK_INCONSISTENT。
		{
			Code: scoreReasonGraphicsStackInconsistent,
			Run: func(args declarationArgs) ([]scoreDeduction, []scoreUndetermined) {
				gap := graphicsStackFinding(args.Parameters)
				if gap == nil {
					return nil, nil
				}
				return nil, []scoreUndetermined{*gap}
			},
		},

		// 堆上限：heapAllocated 不可能大于 heapMax（容 1 MiB 舍入）。HEAP_LIMIT_INCONSISTENT。
		{
			Code: scoreReasonHeapLimitInconsistent,
			Run: func(args declarationArgs) ([]scoreDeduction, []scoreUndetermined) {
				gap := heapLimitFinding(args.Parameters)
				if gap == nil {
					return nil, nil
				}
				return nil, []scoreUndetermined{*gap}
			},
		},

		// 刷新率：当前 display.refresh 必须落在 display.modes 的某个模式里（容 0.5 Hz）。
		// REFRESH_NOT_IN_MODES。与上一条来自同一个文件，但是**另一次独立调用**。
		{
			Code: scoreReasonRefreshNotInModes,
			Run: func(args declarationArgs) ([]scoreDeduction, []scoreUndetermined) {
				gap := refreshModeFinding(args.Parameters)
				if gap == nil {
					return nil, nil
				}
				return nil, []scoreUndetermined{*gap}
			},
		},

		// Wi-Fi 频率：必须落在 2.4/5/6 GHz 的合法区间内。WIFI_FREQUENCY_OUT_OF_BAND。
		{
			Code: scoreReasonWifiFrequencyOutOfBand,
			Run: func(args declarationArgs) ([]scoreDeduction, []scoreUndetermined) {
				gap := wifiBandFinding(args.Parameters)
				if gap == nil {
					return nil, nil
				}
				return nil, []scoreUndetermined{*gap}
			},
		},

		// 编解码器厂商：media.avcDecoder 的 c2.<厂商> 前缀必须与 cpu.hardware 的厂商关键字一致。
		// CODEC_VENDOR_MISMATCH。
		{
			Code: scoreReasonCodecVendorMismatch,
			Run: func(args declarationArgs) ([]scoreDeduction, []scoreUndetermined) {
				gap := codecVendorFinding(args.Parameters)
				if gap == nil {
					return nil, nil
				}
				return nil, []scoreUndetermined{*gap}
			},
		},

		// 传感器 FIFO：fifoCount 是 count 的子集，不能超过总数。
		// SENSOR_FIFO_COUNT_EXCEEDS_TOTAL。
		{
			Code: scoreReasonSensorFifoCountExceedsTotal,
			Run: func(args declarationArgs) ([]scoreDeduction, []scoreUndetermined) {
				gap := sensorFifoCountFinding(args.Parameters)
				if gap == nil {
					return nil, nil
				}
				return nil, []scoreUndetermined{*gap}
			},
		},

		// ── 批 3：八条只读 parameters 的缺口判据 ────────────────────────────────
		//
		// 这八条同样只读 args.Parameters，不读 Hardware / Labels / Gate。
		// 登记顺序照抄原内联顺序：
		//   cores → boot → appProvenance → bitness → gles → 默认分辨率 → 默认刷新率 → release/api
		//
		// ## 关于「一个函数产出两种原因码」（本批有两条）
		//
		// bootStateFinding 与 appProvenanceFinding 各自**按顺序短路**，先命中的那条子判据
		// 决定原因码：前者是 BOOT_STATE_UNKNOWN 或 VERITY_NOT_ENFORCING_WHILE_VERIFIED，
		// 后者是 FOREIGN_PACKAGE 或 UNKNOWN_SIGNER。两条都仍然各登记成**一条**注册项。
		//
		// 为什么不能拆成两条：注册项的身份是「一次判据调用」，不是「一个原因码」。拆开之后
		// 同一个函数在一次评分里会被调两遍，而函数的短路结构决定了第二遍永远拿不到它自己那个
		// 原因码（第一遍已经把能命中的分支命中了），于是注册表里多出一条**永远产不出东西**的
		// 条目——那正是缺陷台账最怕的「看起来修了」。反过来说，拆开还会让「同一条判据被执行
		// 两次」变成默认形状，而这正是本文件开头要消灭的那类隐性契约。
		//
		// 代价说清楚：这两条的 Code 不能借用原因码常量（一个函数两个码，借哪个都是错的），
		// 所以它们用描述性的稳定名字；其余六条继续直接写原因码常量。

		// CPU 核数：可用核数不可能超过内核配置的核数（只判这个方向）。
		// 反方向不判——hotplug 掉一个核是正常状态。见 cpu_core_count.go 里
		// 「为什么不做核集之和」那一段：那种形状与「读少了一核」在算术上无法区分。
		// CPU_CORE_COUNT_MISMATCH。
		{
			Code: scoreReasonCoreCountMismatch,
			Run: func(args declarationArgs) ([]scoreDeduction, []scoreUndetermined) {
				gap := coresConfiguredFinding(args.Parameters)
				if gap == nil {
					return nil, nil
				}
				return nil, []scoreUndetermined{*gap}
			},
		},

		// 启动状态：取值必须在已知词表里；green 必须配 enforcing。
		// 一个函数两种原因码（BOOT_STATE_UNKNOWN / VERITY_NOT_ENFORCING_WHILE_VERIFIED），
		// 所以 Code 用描述性名字而不是借某一个原因码——理由见本批开头。
		{
			Code: "BOOT_STATE_SELF_CONSISTENCY",
			Run: func(args declarationArgs) ([]scoreDeduction, []scoreUndetermined) {
				gap := bootStateFinding(args.Parameters)
				if gap == nil {
					return nil, nil
				}
				return nil, []scoreUndetermined{*gap}
			},
		},

		// 报告来源：包名与签名都必须是我们发布过的那个 App。
		// 同样一个函数两种原因码（FOREIGN_PACKAGE / UNKNOWN_SIGNER）。
		{
			Code: "APP_PROVENANCE",
			Run: func(args declarationArgs) ([]scoreDeduction, []scoreUndetermined) {
				gap := appProvenanceFinding(args.Parameters)
				if gap == nil {
					return nil, nil
				}
				return nil, []scoreUndetermined{*gap}
			},
		},

		// 进程位宽：64 位进程必须跑在 64 位能力上（只判这个方向）。
		// PROCESS_BITNESS_MISMATCH。
		{
			Code: scoreReasonBitnessMismatch,
			Run: func(args declarationArgs) ([]scoreDeduction, []scoreUndetermined) {
				gap := processBitnessFinding(args.Parameters)
				if gap == nil {
					return nil, nil
				}
				return nil, []scoreUndetermined{*gap}
			},
		},

		// 同一个事实的两次读数：系统声明 vs 驱动实测的 GLES 版本。
		// GLES_VERSION_MISMATCH。
		{
			Code: scoreReasonGlesVersionMismatch,
			Run: func(args declarationArgs) ([]scoreDeduction, []scoreUndetermined) {
				gap := glesVersionFinding(args.Parameters)
				if gap == nil {
					return nil, nil
				}
				return nil, []scoreUndetermined{*gap}
			},
		},

		// 同一块屏的两次读数：DisplayMetrics vs visibleDisplays 的默认项。
		// DISPLAY_RESOLUTION_MISMATCH。
		{
			Code: scoreReasonDisplayResolutionMismatch,
			Run: func(args declarationArgs) ([]scoreDeduction, []scoreUndetermined) {
				gap := displayDefaultResolutionFinding(args.Parameters)
				if gap == nil {
					return nil, nil
				}
				return nil, []scoreUndetermined{*gap}
			},
		},

		// 同一块屏的刷新率也要对得上。DISPLAY_REFRESH_MISMATCH。
		{
			Code: scoreReasonDisplayRefreshMismatch,
			Run: func(args declarationArgs) ([]scoreDeduction, []scoreUndetermined) {
				gap := defaultDisplayRefreshFinding(args.Parameters)
				if gap == nil {
					return nil, nil
				}
				return nil, []scoreUndetermined{*gap}
			},
		},

		// Android 版本名与 API 级别必须成对（标准映射）。RELEASE_API_MISMATCH。
		{
			Code: scoreReasonReleaseApiMismatch,
			Run: func(args declarationArgs) ([]scoreDeduction, []scoreUndetermined) {
				gap := releaseApiFinding(args.Parameters)
				if gap == nil {
					return nil, nil
				}
				return nil, []scoreUndetermined{*gap}
			},
		},
	}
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
