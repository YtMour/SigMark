package main

// 批 1：最初的 SELinux 域判据 + 三条纯算术缺口判据（display / window / abi）。
//
// 为什么把 SELinux 也放这里：它是建表时就在的唯一一条，位置钉死在最前；为它单开一个
// 只装一条的文件，换来的是「加判据时多翻一个文件」而没有换来任何可读性。
//
// 为什么这四条一起：它们只读 args.Parameters 的字段行，不读 Hardware / Labels / Gate，
// 彼此之间也没有先后依赖——换句话说，把这四条的顺序任意重排，评分结果不变（但报告里
// 缺口的排列次序会变，所以仍然照抄原内联顺序，不做任何「顺手优化」）。
//
// 顺序上的讲究：PRIVILEGED_SELINUX_DOMAIN 必须排在三条之前（原内联就是它先），
// 三条内部是 display → window → abi。注册表顺序守卫按 Code 定位这后三条，不假定它们是尾部。

func declarationProbesBatchOne() []declarationProbe {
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

		// 下面三条是这个文件的「纯算术」段：只做字段之间的算术与集合关系，不查登记表。

		// 显示几何：分辨率 ÷ 密度 与声明的对角线尺寸必须算得过来（容差 25%）。
		// 改 densityDpi 是最省事的「换一台机器」手法，而分辨率与尺寸不会跟着变。
		// 只记缺口、不扣分：真机的 densityDpi 与物理 dpi 本来就不是同一个数。
		//
		// Code 直接用原因码常量，而不是再抄一遍字面量：判据的身份与它在报告里写下的
		// reason 必须是同一个字符串，抄两遍就迟早只改一边。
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
	}
}
