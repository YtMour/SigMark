// 全部 scoreReason* / scoreCode* 原因码（以及它们的分值）常量，集中一处。
//
// 从 score.go 拆出。跨语言守卫（reason_labels_crosslang_test.go）和可达性探针
// 都以这张表为对账基准：码散在 3667 行里时，「新增一个码」和「登记一个码」分不清，
// 前端缺文案也看不出来。集中后词表守卫只需要读一个文件。
package main

// scoreReasonProfileUnset is the fifth undetermined reason (§13 F12). The other four are
// field states (UNAVAILABLE / RESTRICTED / ERROR / NOT_ARCHIVED) and answer "why could the
// app not read it". This one answers a different question: the app read it fine, and *we*
// never wrote down what it should have been. Collapsing the two would tell an operator to
// go re-sample a device when the actual fix is to fill in the registry.
//
// The frontend enumerates this code explicitly (§8.4); a value outside the known set falls
// through to showing the raw code, which is the safe direction.
const scoreReasonProfileUnset = "PROFILE_UNSET"

// scoreReasonModelCodenameMismatch 是「型号与代号对不上」的**缺口**原因码，本身 0 分。
//
// 「缺口 0 分」不等于「这一对键不扣分」：同一对 `system.model` / `system.device`
// 在两侧都登记过时由 modelCodenameConflict 另出一条 10 分的
// MODEL_CODENAME_CONFLICT（见 model_codenames.go）。两条并存、不重复计价——缺口回答
// 「这条通道核过没有」，矛盾回答「核出了什么」。
//
// 所以「表覆盖不全、所以不敢扣分」这个说法是错的：表覆盖到的形态（`lemonadep` 属于
// `le2123`、`NE2213` 的代号应是 `ovaltine`）判得出来，也确实在扣分；只有表里认不出
// 的那个代号才停在缺口。缺口不是免罚通知，它只是账本上「核过」那一行。
const scoreReasonModelCodenameMismatch = "MODEL_CODENAME_MISMATCH"

// scoreReasonModelProductDirMismatch 是 R1③（2026-12-15）：型号在登记表里、
// overlay 的 product_dir 也有回答，但目录名不在这个型号登记的两栏（代号 / 目录）里。
//
// 只有缺口一档：目录名与代号不同名是真实存在的（NE2213 目录 ym、代号 ovaltine），
// 矛盾档要等第二家 OEM 的目录登记齐、标定零误报之后才谈——与 R1②「确认误报为零
// 再给它分值」是同一条纪律。product_dir=unknown / denied、行不存在、型号不在表里
// → 一个字都不说。
const scoreReasonModelProductDirMismatch = "MODEL_PRODUCT_DIR_MISMATCH"

// scoreCodeModelCodenameConflict：型号与代号各自都在登记表里，却属于不同的型号。
// 2026-12-08：这条从「只报缺口」升成「矛盾扣分」——因为它不依赖表覆盖够全：
// 两侧都是我们认识的事实，凑在一份报告里只能说明其中一个是改的。
const scoreCodeModelCodenameConflict = "MODEL_CODENAME_CONFLICT"

// scoreCodeBuildIdCodenameConflict：构建号里带着别的已登记代号。
// 10 分、不压档：与型号↔代号同档——它证明「有一处声明是改的」，不指认整台机器是假的。
const scoreCodeBuildIdCodenameConflict = "BUILD_ID_CODENAME_CONFLICT"

const scoreBuildIdCodenameConflictPoints = 10

// scoreCodeBoardProductCodenameConflict：板级与产品级都写着另一台已登记机型的代号。
// 10 分、不压档：它是「整机抄了另一台的身份」的硬证据，但不指认虚拟化。
const scoreCodeBoardProductCodenameConflict = "BOARD_PRODUCT_CODENAME_CONFLICT"

const scoreBoardProductCodenamePoints = 10

// scoreCodeHardwareCodenameConflict：cpu.hardware 写着另一台已登记机型的代号。
// 10 分、不压档；平台名（qcom/mtk/exynos）不在登记集合里，因此不会误报。
const scoreCodeHardwareCodenameConflict = "HARDWARE_CODENAME_CONFLICT"

const scoreHardwareCodenamePoints = 10

// scoreReasonDisplayGeometryInconsistent：分辨率 / 密度 / 物理尺寸三者算不到一起。
// 纯几何关系，不依赖登记表；容差 25%，只记缺口不扣分（真机的密度桶与物理 dpi 本来就不等）。
const scoreReasonDisplayGeometryInconsistent = "DISPLAY_GEOMETRY_INCONSISTENT"

// scoreReasonGraphicsStackInconsistent：图形栈自己前后不一致（vendor 与 renderer 不是一家，
// 或探测结果 pass 但读数其实是垃圾）。只记缺口：vendor↔renderer 的对应不是硬规则。
const scoreReasonGraphicsStackInconsistent = "GRAPHICS_STACK_INCONSISTENT"

// scoreReasonHeapLimitInconsistent：heapAllocated > heapMax（真机不可能）。
// scoreReasonRefreshNotInModes：当前刷新率不在可用模式列表里。
// 两条都是「同一份报告内部的算术」，不需要基线；都只记缺口。
const scoreReasonHeapLimitInconsistent = "HEAP_LIMIT_INCONSISTENT"

// scoreReasonWindowLargerThanDisplay：窗口比屏幕还大（纯几何包含关系，真机不可能）。
// 窗口与屏幕相等或更小则沉默——60px 的差异在真机上是导航栏算进窗口高度，不是缺陷。
const scoreReasonWindowLargerThanDisplay = "WINDOW_LARGER_THAN_DISPLAY"

// scoreReasonWifiFrequencyOutOfBand：Wi-Fi 频率不在任何合法频段（2.4/5/6 GHz）。
// 频段是标准规定的，不是厂商自由发挥，所以这两条不依赖机型表；都只记缺口。
const scoreReasonWifiFrequencyOutOfBand = "WIFI_FREQUENCY_OUT_OF_BAND"

// scoreReasonAbiInconsistent：ABI 列表与 arch 互相对不上（abi64 不在 abis 里，或 64 位 ABI 配 32 位 arch）。
// ABI 名是 Android NDK 的标准枚举，不是厂商自由发挥，所以这条不依赖机型表；只记缺口。
const scoreReasonAbiInconsistent = "ABI_INCONSISTENT"

// scoreReasonSensorFifoCountExceedsTotal：支持 FIFO 的传感器数超过传感器总数（子集关系被违反）。
// 改写 sensors.count 伪造机型档次是最省事的手法之一，而 fifoCount 往往不跟着改。只记缺口。
const scoreReasonSensorFifoCountExceedsTotal = "SENSOR_FIFO_COUNT_EXCEEDS_TOTAL"

// scoreReasonPrivilegedSelinuxDomain：采集器的 SELinux 域不是普通应用域。
// 说明这份报告不是由普通应用上下文读出来的——其中读数不能当「App 可获得的值」。只记缺口。
const scoreReasonPrivilegedSelinuxDomain = "PRIVILEGED_SELINUX_DOMAIN"

// scoreReasonCoreCountMismatch：可用核数 cpu.cores 大于内核配置核数 cpu.coresConfigured
// （能用的核不可能是硬件里没有的）。只记缺口。
const scoreReasonCoreCountMismatch = "CPU_CORE_COUNT_MISMATCH"

// scoreReasonBootStateUnknown：verifiedBoot 的取值不在已知词表里。
// scoreReasonVerityNotEnforcingWhileVerified：verifiedBoot=green 但 dm-verity 没在强制执行。
// 两条都只记缺口：它们证明启动状态自相矛盾或不认识，不证明设备是假的。
const scoreReasonBootStateUnknown = "BOOT_STATE_UNKNOWN"

// scoreReasonForeignPackage：报告的包名不是我们的采集器。
// scoreReasonUnknownSigner：报告的签名不在已知签名表里（改包/重签名的典型形状）。
// 两条都只记缺口：它们证明「这份报告不是官方 APK 产生的」，不证明设备是假的。
const scoreReasonForeignPackage = "FOREIGN_PACKAGE"

// scoreReasonBitnessMismatch：64 位进程却报 32 位 arch，或 abi64 里没有 64 位 ABI。
// 只判 64 位方向：32 位进程跑在 64 位内核上是正常的。只记缺口。
const scoreReasonBitnessMismatch = "PROCESS_BITNESS_MISMATCH"

// scoreReasonGlesVersionMismatch：系统声明的 GLES 版本与驱动实测的版本不一样。
// 只在探测通过时比；只记缺口（厂商声明保守/驱动高一级是可能的）。
const scoreReasonGlesVersionMismatch = "GLES_VERSION_MISMATCH"

// scoreReasonDisplayResolutionMismatch：DisplayMetrics 的宽高与 visibleDisplays 里
// 「默认显示」那一项不一致——同一块屏的两次读数对不上。只记缺口。
const scoreReasonDisplayResolutionMismatch = "DISPLAY_RESOLUTION_MISMATCH"

// scoreReasonDisplayRefreshMismatch：display.refresh 与 visibleDisplays 里默认项的刷新率不一致。
// 改刷新率（90→120）能让机器看起来更新，而当前模式不会跟着改。只记缺口。
const scoreReasonDisplayRefreshMismatch = "DISPLAY_REFRESH_MISMATCH"

// scoreReasonReleaseApiMismatch：Android 版本名与 API 级别不成对（标准映射表里对不上）。
// 表外的版本名一律沉默（认不出就不判）；只记缺口。
const scoreReasonReleaseApiMismatch = "RELEASE_API_MISMATCH"

const scoreReasonUnknownSigner = "UNKNOWN_SIGNER"

const scoreReasonVerityNotEnforcingWhileVerified = "VERITY_NOT_ENFORCING_WHILE_VERIFIED"

// scoreReasonCodecVendorMismatch：编解码器厂商前缀与 cpu.hardware 的厂商关键字不一致。
// 只认 qcom/exynos/mtk 三个明确关键字，认不出的 hardware 一律沉默；只记缺口。
const scoreReasonCodecVendorMismatch = "CODEC_VENDOR_MISMATCH"

const scoreReasonRefreshNotInModes = "REFRESH_NOT_IN_MODES"

// scoreReasonBoardProductCodenameMismatch：板级/产品级代号与设备代号不同族。
// 只记缺口：板级命名与设备名不相等在真机上是真实存在的，不能当罪名。
const scoreReasonBoardProductCodenameMismatch = "BOARD_PRODUCT_CODENAME_MISMATCH"

// 10 分、不压档：与 overlay 路径冲突同档。它证明「有一处声明是改的」，
// 但不指认整台机器是假的（那要决定性上限，见 R11 的取舍）。
const scoreModelCodenameConflictPoints = 10

// scoreReasonImplausibleRam 回答「这个内存数值不可能是它声称的那个量」。
//
// 与 UNPARSEABLE_RAM 分开：那个是「按它声明的单位读不出数」，这个读得出、只是不合理
// （0.10 GiB 的 RAM）。两者的修法不同——补解析器 vs 查采集端单位。
// 语料里还没有这个形状，但它是「四份内存读数一起被改成 0.1」那条进路的唯一出口。
const scoreReasonImplausibleRam = "IMPLAUSIBLE_RAM_VALUE"

// scoreReasonUnparseableValue 是字段无关的「值读不懂」。
//
// 与 UNPARSEABLE_RAM 分开的理由是**文案指路**：UNPARSEABLE_RAM 说「读到内存值」，
// 而这条出口也覆盖 cpu.cpuCapacity / memory.cmaTotal / glesRenderer 之类的垃圾值。
// 把非内存字段报成「内存解析不了」，会让运维去查一个根本不存在的那条解析器。
const scoreReasonUnparseableValue = "UNPARSEABLE_VALUE"

// scoreReasonAttestationUnsubmitted is documented but deliberately NOT emitted as a gap
// reason, because undetermined[].reason is pinned to a closed set: the four field states plus
// PROFILE_UNSET and SOC_FREQ_UNCOMPARABLE, each with a hand-written sentence in the frontend's
// reasonLabels table. Introducing a seventh code means the operator sees a raw identifier
// instead of a sentence, and a test in score_test.go asserts the four-state invariant.
//
// So the absence of attestation material is reported with NOT_ARCHIVED, which is literally
// true — the certificate chain is not in this report, because no wire field carries it — and
// the nuance that the four-state word cannot express travels in two dedicated fields instead:
// attestationState (NOT_SUBMITTED vs REJECTED vs UNBOUND vs VERIFIED) and evidenceTierNote
// (one sentence naming what was and was not checked). That split is deliberate: the gap list
// says *that* a dimension was not covered, the two fields say *which* dimension and why.
const scoreReasonAttestationUnsubmitted = scoreReasonNotArchived

// scoreReasonNotArchived is the field state for "this report does not contain the field".
const scoreReasonNotArchived = "NOT_ARCHIVED"

// scoreReasonUnparseable names a row that answered in a unit the parser does not recognise.
//
// It is a bookkeeping gap, not a field state: the device answered, and *we* could not read the
// answer. The four field states would all misreport it — UNAVAILABLE and RESTRICTED say the
// capture failed, NOT_ARCHIVED says the field is not in this report, ERROR says collection
// threw. None of those is true. The precedent is UNPARSEABLE_PARTITION_DATES in the usage axis,
// and the rule is the same one this whole batch of patches is about: "unreadable" must never
// render as "clean".
//
// Why it is a separate code rather than reusing PROFILE_UNSET: that one tells an operator to go
// fill in `socProfiles`, which is a fix on our side. This one says the archived value is not in
// the documented format, which is a fix on the client's side — or evidence that the client was
// not the one that wrote the report. Sending someone to edit the registry when the report has
// been doctored would waste the one lead worth following.
//
// The frontend's reasonLabels table does not know this code yet (adding it means editing
// backend/web, which this batch does not touch); an unknown reason falls through to showing the
// raw identifier, which score-view.ts documents as the safe direction.
const scoreReasonUnparseable = "UNPARSEABLE_RAM"

// scoreReasonBelowAttributionFloor：读了策略文件、命中了可指认的厂商词，但次数不到
// 指控下限（5 次）。
//
// ## 为什么必须单列一个原因码
//
// 这种情况现在是**完全沉默**的：它既不是冲突（不进矛盾清单），也不是 UNAVAILABLE
// （证据行状态是 AVAILABLE，scoreUndeterminedFor 不会把它列进缺口），
// 更不是 profile_unset（登记表有值）。结果是「我们读了、也看见了词、但不敢下结论」
// 这件事在报告上一个字都没有。
//
// 那正是仓库反复在修的形状：**沉默被读成干净**。以前是「读不到被算成没问题」，
// 这次是「读到但不敢判被算成没问题」。
//
// 前端 undecidedReasonLabels / reasonLabels 必须同步加两条，否则操作员看到的是原始码。
const scoreReasonBelowAttributionFloor = "BELOW_ATTRIBUTION_FLOOR"

// scoreReasonAmbiguousPolicyTokens：命中的全是 mali / tensor 这类不可归族的词。
//
// 与上一条分开，因为修法相反：上一条补采或复核阈值有用；
// 这一条再采一万次也还是同一个答案——那些词本身就不属于任何一家。
const scoreReasonAmbiguousPolicyTokens = "AMBIGUOUS_POLICY_TOKENS"

// scoreReasonSocUnregistered：声明的 SoC 在登记表里**没有条目**。
//
// 与 PROFILE_UNSET 严格分开：那个是「条目在、某个期望值留空」，这个是「条目根本不存在」。
// 两者的修法不同（新增一条 vs 补一个字段），合成一句会让人改错地方。
const scoreReasonSocUnregistered = "SOC_UNREGISTERED"

// scoreReasonUnclassifiedBasis：Basis 里出现了判据不认识的名字。
//
// ## 为什么它必须是一条缺口，而不是被当成冲突或被丢掉
//
// 通道冲突那一档的判定依据（Basis）用白名单取「真分歧」：只有明确列出的名字才算矛盾。
// 默认值是**不指控** —— 这是对的，因为反向（默认指控）会因为一个拼错的字符串
// 把诚实设备判成自相矛盾，这个仓库为此踩过四次。
//
// 但「默认不指控」有一个代价：漏登记一个真冲突的名字，后果是**漏判**。
// 而漏判正是「沉默被读成干净」—— 另一个已经踩过多次的坑。
//
// 两条路都走不通，所以走第三条：**不指控，但报出来**。
// 这条缺口不扣分（它是我们自己的登记问题，不是设备的错），只让那个名字现形。
const scoreReasonUnclassifiedBasis = "UNCLASSIFIED_BASIS"

// scoreReasonProbeFailed：字段带了，但**一个探针都没拿到**。
//
// 与 UNPARSEABLE_* 严格分开，因为修法相反：
//   - probe_failed：客户端读文件失败（权限、路径、ROM 删了文件）。**重采可能有用。**
//   - unparseable：字段串形状不合法（客户端拼串代码错了）。**重采一定没用**，
//     它会原样再错一次。
//
// 以前两者共用一个 unparseable: 前缀，运维看到同一个词、做同一件事，
// 而其中一半情况下那件事是白做的。
const scoreReasonProbeFailed = "PROBE_FAILED"

// scoreReasonProbeSkipped：探针**没跑**——第三种「没结论」（B5，2026-12-15）。
//
// 采集端对每个探针单独取身份，取不到就跳过它、不编占位值，跳过记录以 `~path`
// 记在串尾。于是三种「没结论」各有形状，修法各不相同：
//   - probe_skipped：这个内核版本没有这条伪文件（或该 uid 看不见它）。**重采没用**，
//     查内核版本与 SELinux 策略才有用；核对过的探针照旧给结论。
//   - probe_failed：字段带了但一个探针都没拿到（或全落在缓存类）。重采可能有用。
//   - unparseable：串形状读不懂（客户端拼串代码错了）。重采一定没用。
//
// 与 probe_failed 分开的理由和当年把它从 unparseable 里分出来一样：运维看到同一个词
// 会做同一件事，而其中一类（文件不在这个内核上）做那件事是白做的。
const scoreReasonProbeSkipped = "PROBE_SKIPPED"
