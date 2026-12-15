package main

// 批 4：十二条判据（最后一批，也是唯一会动扣分的一批）。
//
// 前三批十七条全部只产出缺口，所以「搬错」的后果是弄丢一条缺口。这一批第一次把**扣分**
// 搬进注册表：OVERLAY_PATH_CONFLICT / MODEL_CODENAME_CONFLICT / BUILD_ID_CODENAME_CONFLICT /
// BOARD_PRODUCT_CODENAME_CONFLICT / HARDWARE_CODENAME_CONFLICT / DECLARATION_TIMELINE_INVERSION /
// SOC_FREQ_TABLE_MISMATCH / ATTESTATION_CONFLICT。扣分进轴分，轴分进总分，总分进 band——
// golden 风险全在这一批，所以顺序在这里比前三批更硬：R2 的「同一根因只算一次」正是靠
// 「哪条判据先定价」维持的。
//
// 顺序上的讲究（照抄原内联，不许重排）：
//   overlay 缺口 → 型号↔代号缺口 → 身份覆盖缺口 → 型号↔代号矛盾 → 构建号代号 →
//   product 代号 → hardware 代号 → 时间线 → 频率表 → 认证矛盾 → 认证缺口 → 认证未提交
//
// 三类要特别当心的判据，各自的账记在对应条目上：
//  1. **双返回值**（declarationTimeline / declarationFreqTable）：`Run` 的签名本来就能同时
//     表达 deductions 与 gaps，所以搬得动；但这两条是**二选一**，搬过来必须保住
//     「先扣分、否则缺口」的互斥——两边都吐就等于同一件事既扣分又算未定。
//  2. **读 args.Undetermined 去重**（identityCoverageGap）：位置即语义，见注册表本体上
//     那条警示；它必须排在 overlay 缺口与型号↔代号缺口**之后**，否则看不见那两条的产出。
//  3. **读 labels / gate / evidence**（attestationConflict / attestationGap）：所需输入全在
//     declarationArgs 里（Parameters / Labels / Gate），evidence 由
//     attestationEvidence(args.Parameters) 现算即可——没有为了搬运改任何接口语义。

func declarationProbesBatchFour() []declarationProbe {
	return []declarationProbe{
		// 「没核成」的三种形状各说一句：只有一条可读路径、行本身没读到、证据串被截断。
		// 不扣分——它们的意义是让沉默现形，而不是给设备加罪。2026-12-08 普查：77 份活跃报告里
		// 18 份只有一条可读路径、12 份该行 UNAVAILABLE，此前账本一个字都没说。
		//
		// Code 用描述性名字而不是借原因码：这一条会写下三种原因码
		// （OVERLAY_EVIDENCE_TRUNCATED / OVERLAY_PATHS_UNCORROBORATED / 行自己的字段四态）。
		{
			Code: "OVERLAY_EVIDENCE_GAP",
			Run: func(args declarationArgs) ([]scoreDeduction, []scoreUndetermined) {
				gap := overlayEvidenceReadingOf(args.Parameters).gap()
				if gap == nil {
					return nil, nil
				}
				return nil, []scoreUndetermined{*gap}
			},
		},

		// 型号 ↔ 代号：只报缺口、不扣分。判它要一张覆盖不全的表，所以判据是单向的
		// （表里没这个型号就一个字都不说）。见 model_codenames.go。
		// 只有一种原因码，所以 Code 直接用原因码常量。
		{
			Code: scoreReasonModelCodenameMismatch,
			Run: func(args declarationArgs) ([]scoreDeduction, []scoreUndetermined) {
				gap := modelCodenameMismatch(args.Parameters)
				if gap == nil {
					return nil, nil
				}
				return nil, []scoreUndetermined{*gap}
			},
		},

		// 身份与构建类字段的覆盖缺口（2026-12-08 盲区扫描的产出）：buildId / brand / type /
		// board / product / cpu.hardware 读不到时，rom-review 与配置一致码都无法比对，
		// 而报告上一个字都没有。只记缺口、不扣分。
		//
		// ## ⚠ 这一条的位置就是语义（注册表本体那条警示的落地实例）
		//
		// 它读 args.Undetermined 做去重，所以「它排第几」是可观察行为：排它前面的判据
		// 产出的缺口键被它看见、会跳过；后面的看不见。原内联时代它排在
		// overlay 缺口与型号↔代号缺口之后（本批照抄），所以它看见的仍然是那两条 ——
		// runProbes 把此前累积的缺口灌进 args.Undetermined，语义等价。
		//
		// 它比内联时代**多看见**批 1–3 的十七条探针缺口，这一点必须说清而不是含糊过去：
		// 那些缺口里唯一可能与 identityCoverageKeys 撞键的是 CODEC_VENDOR_MISMATCH
		// （它点名 cpu.hardware），而 codec 判据只在 cpu.hardware **可读**时才可能出声
		// （见 codec_vendor.go：hardware 为空直接 return nil）。identityCoverageGap 又只在
		// 该键「在档但不是 AVAILABLE」时才收它——两个条件互斥，所以看见更多缺口不会
		// 让任何一个键被提前占名。离线重放逐字节相同，是这句话的实测证据。
		//
		// 原因码按字段四态排序（scoreReasonRank），不是单一码，所以 Code 用描述性名字。
		{
			Code: "IDENTITY_COVERAGE_GAP",
			Run: func(args declarationArgs) ([]scoreDeduction, []scoreUndetermined) {
				gap := identityCoverageGap(args.Parameters, args.Undetermined)
				if gap == nil {
					return nil, nil
				}
				return nil, []scoreUndetermined{*gap}
			},
		},

		// 同一个读数，两档口径：表里认不出代号 → 缺口（0 分）；代号是另一台已登记型号的
		// → 扣 10 分。缺口与矛盾**并存也不重复计价**，因为缺口是 0 分。
		// 只有一种扣分码，所以 Code 直接用扣分码常量。
		{
			Code: scoreCodeModelCodenameConflict,
			Run: func(args declarationArgs) ([]scoreDeduction, []scoreUndetermined) {
				deduction := modelCodenameConflict(args.Parameters)
				if deduction == nil {
					return nil, nil
				}
				return []scoreDeduction{*deduction}, nil
			},
		},

		// 构建号里带着别的已登记代号：不需要基线，靠的是构建号自身与声明代号的自洽。
		// 只做反向的一件事——出现了某个已登记代号、而它不是本机声明的代号时报矛盾；
		// 没出现任何登记代号 → 一个字都不说。见 buildid_codename.go。
		{
			Code: scoreCodeBuildIdCodenameConflict,
			Run: func(args declarationArgs) ([]scoreDeduction, []scoreUndetermined) {
				deduction := buildIdCodenameConflict(args.Parameters)
				if deduction == nil {
					return nil, nil
				}
				return []scoreDeduction{*deduction}, nil
			},
		},

		// 产品级代号与设备代号：只有「product 是另一台已登记机型的代号」才扣分。
		// 不比 board —— 多数 OEM 的 ro.board.platform 写的是 SoC 名（MI 8 是 sdm845），
		// 拿它跟代号比同族，等于给每台非 Pixel 机器加一条噪音（第一版就这么错了）。
		{
			Code: scoreCodeBoardProductCodenameConflict,
			Run: func(args declarationArgs) ([]scoreDeduction, []scoreUndetermined) {
				deduction := boardProductCodenameConflict(args.Parameters)
				if deduction == nil {
					return nil, nil
				}
				return []scoreDeduction{*deduction}, nil
			},
		},

		// cpu.hardware：只认「另一台已登记机型的代号」，平台名一律沉默。
		// qcom / mtk / exynos 这类平台名不在登记表里 → 一个字都不说（见 hardware_codename.go：
		// 「hardware 必须等于 device」是错的判据，库里 3/5 的报告会被它误报）。
		{
			Code: scoreCodeHardwareCodenameConflict,
			Run: func(args declarationArgs) ([]scoreDeduction, []scoreUndetermined) {
				deduction := hardwareCodenameConflict(args.Parameters)
				if deduction == nil {
					return nil, nil
				}
				return []scoreDeduction{*deduction}, nil
			},
		},

		// timeline：声明的安全补丁是否比声明的构建更新？
		//
		// ## 双返回值的第一条：二选一必须原样保住
		//
		// Run 的签名同时能表达 deductions 与 gaps，所以这条搬得动；但它在本体里就是
		// 「要么矛盾、要么缺口」——两条都返回会让同一件事既扣 5 分又算作未定，
		// 读者只会得出「扣分是猜的」。这段 if / else if 的形状是判据语义的一部分，
		// 不是调用方的写法。
		//
		// 权重、90 天窗口与「为什么不是决定性的」见 declarationTimelinePoints /
		// declarationTimelineTolerance（同一个文件），这里不重复。
		{
			Code: "DECLARATION_TIMELINE",
			Run: func(args declarationArgs) ([]scoreDeduction, []scoreUndetermined) {
				deduction, gap := declarationTimeline(args.Parameters)
				if deduction != nil {
					return []scoreDeduction{*deduction}, nil
				}
				if gap != nil {
					return nil, []scoreUndetermined{*gap}
				}
				return nil, nil
			},
		},

		// freq table：内核自己的 OPP 阶梯与声明的 SoC 是否一致？
		//
		// ## 双返回值的第二条：三态纪律原样搬
		//
		// declarationFreqTable 的返回值同样是二选一（矛盾 12 分 / 缺口），但它的缺口有
		// 三种来源，搬过来一条都不能丢：
		//   - RESTRICTED / ERROR / UNAVAILABLE：问了没答，必须说出来（后两种是 2026-12-08
		//     审计补的）；
		//   - AVAILABLE 但登记表里没有这台 SoC（SOC_FREQ_UNCOMPARABLE）：读到了却无从
		//     比较，沉默会被读成「核过了」；
		//   - 行不在档（空状态）：字段集比这条通道更旧，一个字都不说。
		// 三态纪律与 declarationTimeline 同源，理由见 declarationFreqTable 的文件头。
		{
			Code: "SOC_FREQ_TABLE",
			Run: func(args declarationArgs) ([]scoreDeduction, []scoreUndetermined) {
				deduction, gap := declarationFreqTable(args.Parameters)
				if deduction != nil {
					return []scoreDeduction{*deduction}, nil
				}
				if gap != nil {
					return nil, []scoreUndetermined{*gap}
				}
				return nil, nil
			},
		},

		// attestation：设备自述的启动链与认证材料记录的那一条是否一致？
		//
		// ## 这一类判据要读 declarationArgs 的「其它字段」，本批的核对结论
		//
		// 本体需要三个输入：parameters、evidence（认证材料）、以及 R2 用的
		// virtualEvidenceConfirmed(labels, parameters, gate)。前两个里的 parameters 是
		// args.Parameters，evidence 由 attestationEvidence(args.Parameters) 现算
		// （纯函数，buildDeviceScoreGated 里本来也另算了一次），labels 与 gate 都在
		// declarationArgs 里。**没有为了搬运改动任何接口语义**，也没有把 attestation 的
		// 解析结果塞进 declarationArgs 变成一条「必须按规矩填」的隐式契约。
		//
		// 为什么它不能和下面那条缺口判据合成一条：它们是**两次独立调用**（与批 3 的
		// bootStateFinding / appProvenanceFinding 不同，那两条是同一个函数的两条码）。
		// 合成一条会让 attestationGap 再也拿不到自己的调用记录，也让「哪条判据响了」
		// 在报告与台账里分不开。
		//
		// 两条判据的互斥性（原内联是 if / else if）：认证矛盾成立时，attestationGap
		// 必然返回 nil —— 矛盾要求 environment.verifiedBoot 是 AVAILABLE 且非空，
		// 而缺口的第一层判断（证书侧取值认不出）在那种情况下不成立，第三层判断
		// （属性侧读不到）也不成立。反过来，缺口出声的每一种形状下矛盾都不成立。
		// 唯一不互斥的形状是同一份报告里有两行 environment.verifiedBoot（第一行空、
		// 第二行有值）：那只可能来自合成 fixture，生产参数表按键唯一。这一点记在这里，
		// 而不是假装它不存在。
		{
			Code: "ATTESTATION_CONFLICT",
			Run: func(args declarationArgs) ([]scoreDeduction, []scoreUndetermined) {
				evidence := attestationEvidence(args.Parameters)
				deduction := attestationConflict(args.Parameters, evidence,
					virtualEvidenceConfirmed(args.Labels, args.Parameters, args.Gate))
				if deduction == nil {
					return nil, nil
				}
				return []scoreDeduction{*deduction}, nil
			},
		},

		// 认证通道这次到底核过没有？
		//
		// 没扣分不等于「核过了」：认证材料有值、而 environment.verifiedBoot 这一侧读不到时，
		// 旧实现一声不响（attestationConflict 直接 return nil，注释还写着「由轴自己的覆盖率
		// 记账」——可 verifiedBoot 不在任何 label 的 Evidence 里，根本没有谁替他记账）。
		// 2026-12-08 审计发现的 B 类：不扣分，只进缺口。
		//
		// 三种形态各说一句：证书侧取值落在词表之外（UNPARSEABLE_VALUE）、属性侧读了没答
		// （行自己的字段四态）、行根本不在档（NOT_ARCHIVED —— 认证材料有值却没有对照物，
		// 同样是没比成，得写清是哪一侧缺席）。
		//
		// 只有「一种原因码」不成立，所以 Code 用描述性名字，不借任何一个码。
		{
			Code: "ATTESTATION_GAP",
			Run: func(args declarationArgs) ([]scoreDeduction, []scoreUndetermined) {
				gap := attestationGap(args.Parameters, attestationEvidence(args.Parameters))
				if gap == nil {
					return nil, nil
				}
				return nil, []scoreUndetermined{*gap}
			},
		},

		// The attestation gap is recorded whenever nothing was submitted for verification, and it is
		// keyed on the field the report would carry once the client transports it — that is
		// environment.attestationChain, not environment.keyProtection.
		//
		// Measured 2026-11-27, report c2bee523: the gap read
		//   declaration: environment.keyProtection → NOT_ARCHIVED
		// while the same document carried
		//   [AVAILABLE] environment.keyProtection = TEE
		// A gap that names a row the report actually archived, and calls it not-archived, contradicts
		// the evidence in its own response. An operator reading it would go looking for a collection
		// bug that does not exist, while the real hole — no chain bytes were ever sent — stayed
		// unnamed. The key below is the one the client would fill; until it does, NOT_ARCHIVED is
		// literally true of it.
		//
		// The gap still exists for the reason it was added: a tier of SELF_REPORTED must not look
		// like a quiet, unremarkable result. "We never had anything to verify" is a gap in the
		// judgement, and this package's convention is that gaps are listed.
		//
		// REJECTED and UNBOUND are deliberately NOT gaps: something *was* checked and it failed,
		// which is a finding, not a hole. Those travel on the tier note and the conflict
		// deduction if the two statements disagree.
		//
		// 它与上面那条缺口判据**不是**同一条：那条回答「两侧有值却没比成」，这条回答
		// 「压根没有材料可验」，两条可以同时成立，也可以各自沉默。
		// 原因码 scoreReasonAttestationUnsubmitted 就是 NOT_ARCHIVED（与其他缺口共用），
		// 借它当 Code 会让「这条判据」与「那个状态」混成一件事，所以用描述性名字。
		{
			Code: "ATTESTATION_UNSUBMITTED",
			Run: func(args declarationArgs) ([]scoreDeduction, []scoreUndetermined) {
				evidence := attestationEvidence(args.Parameters)
				if evidence.State != AttestationStateAbsent {
					return nil, nil
				}
				return nil, []scoreUndetermined{{
					Axis:   axisDeclaration,
					Keys:   []string{attestationChainParameter},
					Reason: scoreReasonAttestationUnsubmitted,
				}}
			},
		},

		// R1③（2026-12-15）：同一张表顺手核 overlay 的 product_dir。只有缺口一档，
		// 矛盾档与 R1② 一起等标定。见 model_codenames.go 的 modelProductDirMismatch。
		//
		// 接在批 4 尾部而不是插在中间：批 4 十二条的顺序钉着原内联顺序（⑩），
		// 而这条既不读 args.Undetermined 也不扣分——顺序对它没有语义，插进去只会
		// 把那份内联顺序文档改掉。新批次接在尾部是注册表自己写好的生长路径。
		{
			Code: scoreReasonModelProductDirMismatch,
			Run: func(args declarationArgs) ([]scoreDeduction, []scoreUndetermined) {
				gap := modelProductDirMismatch(args.Parameters)
				if gap == nil {
					return nil, nil
				}
				return nil, []scoreUndetermined{*gap}
			},
		},
	}
}
