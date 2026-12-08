package main

// 批 3：八条缺口判据（无扣分）—— cores → boot → appProvenance → bitness → gles
// → 默认分辨率 → 默认刷新率 → release/api。
//
// 为什么这八条一起：仍然全部只读 args.Parameters，仍然不产扣分。与批 2 的差别在于
// 这八条的对象是「同一个事实的两次读数」（系统声明 vs 驱动实测、DisplayMetrics vs
// visibleDisplays）和「成对字段」（版本名↔API、abi64↔abis），所以单独成批。
//
// ## 关于「一个函数产出两种原因码」（本批有两条）
//
// bootStateFinding 与 appProvenanceFinding 各自**按顺序短路**，先命中的那条子判据决定
// 原因码：前者是 BOOT_STATE_UNKNOWN 或 VERITY_NOT_ENFORCING_WHILE_VERIFIED，后者是
// FOREIGN_PACKAGE 或 UNKNOWN_SIGNER。两条都仍然各登记成**一条**注册项。
//
// 为什么不能拆成两条：注册项的身份是「一次判据调用」，不是「一个原因码」。拆开之后同一个
// 函数在一次评分里会被调两遍，而函数的短路结构决定了第二遍永远拿不到它自己那个原因码
// （第一遍已经把能命中的分支命中了），于是注册表里多出一条**永远产不出东西**的条目——
// 那正是缺陷台账最怕的「看起来修了」。反过来说，拆开还会让「同一条判据被执行两次」变成
// 默认形状，而这正是本文件开头要消灭的那类隐性契约。
// 代价说清楚：这两条的 Code 不能借用原因码常量（一个函数两个码，借哪个都是错的），
// 所以它们用描述性的稳定名字；其余六条继续直接写原因码常量。

func declarationProbesBatchThree() []declarationProbe {
	return []declarationProbe{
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
