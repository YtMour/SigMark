// **中文标签词表**：所有「后端枚举 → 一句人话」的映射都在这里，一个值只抄一次。
//
// 为什么单独一层：这些表是判定结论的一部分，界面不得把 `field_set_too_old`、
// `UNCLASSIFIED_BASIS` 这类码原样端给运维；但也不能让面板自己再写一套解释（那就有两套
// 真相）。所以规矩是「只有这一张表，面板只负责画」——把表集中在一个文件里，这条规矩才
// 有地方可查。纯常量 + 纯函数，node:test 直接 import 就能逐码断言，不需要浏览器。

import type {AuthenticityPairState, AuthenticityState, Band} from './score-view-types';

// 五档映射：band 是主产物，label 只是它的中文名。
export const bandLabels: Record<Band, string> = {
  A: '一致', B: '有疑点', C: '可疑', D: '高度可疑', '?': '未知',
};
export const bandTones: Record<Band, string> = {
  A: 'consistent', B: 'doubt', C: 'suspect', D: 'high', '?': 'unknown',
};
export const bandOrder: Band[] = ['A', 'B', 'C', 'D', '?'];

// coverage 低于这个门槛的轴，明确不计入总分，而不是悄悄显示一个漂亮分数。
export const coverageFloor = 0.5;
export const scoreQualifier = '仅用于排序';
// 等级为 ? 时的大字。它不再是一个光秃秃的问号：`?` 在中文界面里会被读成「我漏看了
// 什么」，而这四个字说的是判定结论本身——判定不足，不是数据损坏，也不是待填。
export const unscoredHeadline = '判定不足';
// 未给分的第一族：读了，但证据不够平均出一个数（R8 / 权重全零 / 声明轴盲且无决定性项）。
// 它说的是「没有数字」，不是「没有结论」：band=D、value=null 的报告有结论（D），
// 只是不出版分数。所以这里不能写「没有给结论」，否则又会和上方的大字打架。
export const unscoredNote = '本次没有给分：读到的数据不够平均出一个数。这不等于 0 分，也不等于满分。';
// 未给分的第二族：字段集过期（fs < 24），缺的是决定设备身份的硬件通道。
// 和「读到的数据不够」必须分开说：前者要换字段集重采，后者要补采集面——混成一句话，
// 运维会去重采一台采集完全正常的设备。
export const unscoredGateNote = '本次没有给结论：不是读到的数据不够，而是这份报告的字段集里缺少判定需要的那条通道（cpu.cpuCapacity / memory.cmaTotal，字段集 24 起才有）。这不等于 0 分，也不等于满分。';

// 已给分报告的附注引导语。`field_set_no_environment` 只在这条路径上出现：
// 后端从不因它收分（scoreWithholdsVerdict 不读它），所以它不能出现在「为什么没有结论」里。
// 这句话本身也不许含「没有结论」——否则一份 A/100 的报告会被它读成停分。
export const advisoryReasonsLeadScored = '以下是本次没有覆盖到的部分，不影响上面已经给出的等级和分数：';
// 未给分时，非闸门原因仍要展示（诚实），但必须明说它们不是停分的原因。
export const advisoryReasonsLeadUnscored = '另有以下说明，但它们不是本次停分的原因：';

// 环境通道不完整（字段集 24/25）：这句话回答的是「这会影响哪些判断」，
// 而不是「为什么没有结论」。它只在 scored === true 时作为附注渲染。
export const environmentIncompleteNote = '环境通道不完整：字段集 24/25 没有 system.bootQemu（自字段集 26 起才有），所以「这份报告是否来自虚拟化/模拟环境」这一类判断本次无法作出；这不影响已经读到的声明轴、行为轴、使用轴，也不改变已经给出的等级和分数。';
export const capExplanation = '决定性项不参与三条轴的平均：它单独命中，等级就直接压到 D。九条合格项平均不掉一条致命项——平均只会稀释证据，不会消除证据。';
export const undeterminedNote = '没进入判断不等于正常：这里列的是判断缺口，不是「已通过」。';

// 缺口列表的引导语。
//
// ## 为什么不能写「这些通道没读到」
//
// 缺口有两族，第二族根本不是「没读到」：
//   - 字段四态（UNAVAILABLE / RESTRICTED / ERROR / NOT_ARCHIVED）：确实没读到；
//   - 记账码（PROFILE_UNSET / UNCLASSIFIED_BASIS / PROBE_FAILED…）：读到了，
//     问题在我们这边（登记表没写、判据没归类、串拼错了）。
//
// 原来这句写的是「这些通道没读到」，于是 `UNCLASSIFIED_BASIS` 那条会被读成
// 「那条通道采集失败了」——而实际上通道读得好好的，是我们自己的白名单漏了名字。
// 一句话把人送去重采一台采集完全正常的设备。
//
// 现在只说「这些项没进入判断」，把「为什么」留给每条缺口自己的 reasonText。
export const undeterminedLead = '这些项没有进入本次判断，所以结论不覆盖它们。';

// 可判定性原因码 → 人话（后端 undecidedReasons 的五个码，枚举完整）。
//
// 这一层为什么必须在前端有一张表、而且必须是导出的纯函数：
//   - 原因码是判定的一部分，界面不能把 `field_set_too_old` 原样端给运维看；
//   - 但也不能让面板自己再写一套解释（那就会有两套真相），所以只有这一张表，
//     score-panel.tsx 只负责把它画出来；
//   - 纯函数、可单测：node:test 直接 import 这个 .ts 跑断言，不需要浏览器。
//
// 这张表要同时服务「未给分的原因」和「已给分的附注」，所以每条文案只能陈述事实，
// 不能替读者断言「这份报告有没有结论」——那句话由 score-view-sections.ts 按 scored 决定。
// 分族（修法完全不同）：
//   field_set_too_old → 字段集里没有决定身份的通道，换字段集重采；
//   coverage_below_floor / weights_all_zero / declaration_blind_and_undecisive → 读了，
//   但证据不够平均出一个数，要补采集面，不是换字段集；
//   field_set_no_environment → 环境通道不完整（fs 24/25）。后端**不会**因为它收分，
//   它既不是停分原因，也不是「环境正常」——只是这次判不了环境维度。
export const undecidedReasonLabels: Record<string, string> = {
  field_set_too_old: '报告字段集过旧：没有决定设备身份的硬件通道（cpu.cpuCapacity / memory.cmaTotal，字段集 24 起才有），所以不出结论。修法是用新字段集重采，补不了别的。',
  field_set_no_environment: '报告字段集没有环境通道（system.bootQemu 自字段集 26 起才有），环境维度本次未判，因此判不了这份报告是否来自虚拟化/模拟环境。',
  coverage_below_floor: '覆盖率低于判定下限：读到的证据不够平均出一个数。',
  weights_all_zero: '三条轴一条都没进入加权平均，没有可平均的东西。',
  declaration_blind_and_undecisive: '声明轴几乎没读到，而且没有任何决定性项兜底——没人看过的画面不能出版一个舒服的结论。',
};
export const undecidedReasonsLead = '这份报告没有结论，原因如下：';

// 不认识的码原样透出（与 reasonLabelOf 的兜底约定一致）：猜含义比留白更危险。
export const undecidedReasonText = (code: string): string =>
  undecidedReasonLabels[code] ?? (code || '未记录原因');

// 证据层级的中文说明。键是后端 evidenceTier 的取值，只写「这一层意味着什么」，
// 不写分数、不写建议——层级不是分数，不该被读成「可信度百分比」。
//
// 这是**回退表**：/7 起每份报告都带 evidenceTierNote，那句才是「这份为什么是这一档」
// （提交了什么、验签结果、被拒在哪个阶段）。本地表只能说「这一档一般意味着什么」，
// 说不出单份报告的原因，所以 scoreView() 优先用后端那句，这里只服务老报告。
export const evidenceTierNotes: Record<string, string> = {
  SELF_REPORTED: '本报告的结论全部来自设备自己声明的值（属性、Build、/proc 读数）。改一处会和另一处矛盾，但整体仍可被同一套改机手段一起改写。',
  PARTIALLY_ATTESTED: '本次采集提交过认证材料，但没通过验签，或者通过了却没绑定到本次采集。伪造它比改属性贵，但它仍不足以单独采信。',
  ATTESTED: '本次采集提交了证书链，服务端验签通过，信任根是 Google 硬件认证根，并且绑定到了这次采集。这类声明改属性改不出来。',
};

// 认证证据的四态。层级回答「结论有多硬」，状态回答「我们查到哪一步了」——
// 这两种走不通的路，修法完全不同：
//   NOT_SUBMITTED → 采集侧根本没拿到链（探针失败、协议还没传），要补采集；
//   REJECTED      → 拿到链了但验签不过，这是对证据本身的否定，要查为什么被拒；
//   UNBOUND       → 链自洽但没绑定本次采集（可能从别的设备抄来），要补挑战值比对；
//   VERIFIED      → 验签通过且已绑定，这一态才能支撑 ATTESTED。
// 不认识的取值原样透出（不猜含义），与 reasonLabelOf 的兜底约定一致。
export const attestationStateLabels: Record<string, string> = {
  NOT_SUBMITTED: '本次未提交可验签的证书链',
  REJECTED: '提交了证书链，但验签没通过',
  UNBOUND: '证书链验签通过，但没绑定到本次采集',
  VERIFIED: '证书链验签通过，并绑定到本次采集',
};

// 真伪轴的两张词表。三条规则（结论 / 缺数据 / 安静）的论证在
// score-view-authenticity.ts 里，因为那里才是这套文案被拼成一句话的地方；词表放这里，
// 是为了让「后端每个取值都有中文」这件事只在一个文件里可查。
export const authenticityStateLabels: Record<AuthenticityState, string> = {
  consistent: '声明与实测未见矛盾',
  contradictory: '声明与实测矛盾',
  unknown: '真伪未知',
};

// 单对判据的三态。agree 不叫「通过」、unknown 不叫「没问题」：它们都是「这一对怎么判的」。
export const authenticityPairStateLabels: Record<AuthenticityPairState, string> = {
  agree: '一致',
  conflict: '矛盾',
  unknown: '未判',
};

// undetermined[].reason 有两族，必须分开显示，否则运维会去重采一台采集完全正常的设备。
//   - 字段状态（UNAVAILABLE / RESTRICTED / ERROR / NOT_ARCHIVED）回答「App 为什么没读到」。
//   - 我们自己的记账缺口（PROFILE_UNSET / SOC_FREQ_UNCOMPARABLE / UNPARSEABLE_RAM /
//     UNMAPPED_SDK_LEVEL / UNPARSEABLE_PARTITION_DATES / QEMU_FLAG_ZERO /
//     UNRECOGNISED_BOOT_FLAG）回答「读到了，但判据这边没东西可对」。
//     这几个的修法都是补登记表或补解析器，不是重采设备，所以文案要说得出来。
// 不认识的 reason 原样透出是安全的兜底（不猜含义）——所以这张表不必枚举穷尽，宁缺勿猜。
const reasonLabels: Record<string, string> = {
  // 闸门原因码也会出现在 undetermined[].reason 里（环境缺口就是一条）。同一个码在
  // 两处必须是同一句话，所以直接指向上面那张表，而不是再抄一遍文案。
  field_set_too_old: undecidedReasonLabels.field_set_too_old,
  field_set_no_environment: undecidedReasonLabels.field_set_no_environment,
  UNAVAILABLE: '采样时未取得读数',
  RESTRICTED: '系统限制读取',
  NOT_ARCHIVED: '这份报告未保存该字段',
  ERROR: '采集出错',
  PROFILE_UNSET: '该 SoC 已登记但缺期望值',
  // 频率表读到了，但 socFreqTables 里这颗 SoC 没有实测阶梯，或者值不是可解析的阶梯格式。
  // 与 PROFILE_UNSET 同类：该补的是登记表，不是重采设备。
  SOC_FREQ_UNCOMPARABLE: '读到内核频率表，但该 SoC 缺实测阶梯可对照',
  // 内存字段有值，但这个字符串按它自己声明的单位读不出数（例如 `8 GB`、`not-a-size`）。
  // 与 PROFILE_UNSET 同类：该补的是解析器，不是重采设备。过去这种值被静默丢弃，
  // 于是「把内存全改乱」和「一切正常」在报告上长得一模一样。
  UNPARSEABLE_RAM: '读到内存值，但按它声明的单位读不出数',
  // 读得出、但不合理：例如 totalRam = 0.10 GiB。与上一条分开——修法不同（补解析器 vs 查采集端单位）。
  IMPLAUSIBLE_RAM_VALUE: '读到内存值，但数值不可能是它声称的那个量（查采集端单位）',
  // 分辨率 ÷ 密度 算不出声明的对角线尺寸。改 densityDpi 是最省事的「换一台机器」手法。
  DISPLAY_GEOMETRY_INCONSISTENT: '屏幕分辨率、密度与声明的对角线尺寸算不到一起（容差 25%）',
  // vendor 与 renderer 不是一家：把 GPU 字符串改成另一家，vendor 往往没跟着改。
  GRAPHICS_STACK_INCONSISTENT: '图形栈自己前后不一致（vendor 与 renderer 不是同一家）',
  // 同一份报告内部的算术：真机不可能违反。改一处不改另一处就会露。
  HEAP_LIMIT_INCONSISTENT: '堆分配量超过堆上限（真机不可能出现）',
  REFRESH_NOT_IN_MODES: '当前刷新率不在可用显示模式列表里',
  // 窗口比屏幕大：纯几何包含关系，真机不可能。
  WINDOW_LARGER_THAN_DISPLAY: '窗口尺寸大于屏幕分辨率（真机不可能出现）',
  // 频段是标准规定的，不是厂商自由发挥。
  WIFI_FREQUENCY_OUT_OF_BAND: 'Wi-Fi 频率不在任何合法频段（2.4/5/6 GHz）',
  // ABI 名是 NDK 的标准枚举：abi64 必须是 abis 的子集，且与 arch 位数一致。
  ABI_INCONSISTENT: 'CPU ABI 列表与架构声明互相矛盾',
  // 支持 FIFO 的传感器数不可能超过传感器总数。
  SENSOR_FIFO_COUNT_EXCEEDS_TOTAL: '支持批处理的传感器数超过传感器总数（子集关系被违反）',
  // 采集器不是普通应用视角：报告里的读数不能当「App 可获得的值」。
  PRIVILEGED_SELINUX_DOMAIN: '采集器运行在特权 SELinux 域（不是普通应用视角）',
  // 可用核数大于内核配置的核数：能用的核不可能是硬件里没有的。
  CPU_CORE_COUNT_MISMATCH: '可用核数大于内核配置的核数（能用的核不可能是硬件里没有的）',
  // 启动状态的两条：取值不认识，或 green 却没在强制执行 dm-verity。
  BOOT_STATE_UNKNOWN: '启动状态取值不在已知词表里（green/orange/yellow/red）',
  VERITY_NOT_ENFORCING_WHILE_VERIFIED: '启动链自称已验证，但 dm-verity 没有在强制执行',
  // 报告来源：包名/签名不是我们发布过的那个 App。
  FOREIGN_PACKAGE: '报告的包名不是官方采集器',
  UNKNOWN_SIGNER: '报告的签名不在已知签名表里（改包或重签名）',
  // 64 位进程却报 32 位能力：只判这个方向，32 位进程跑 64 位内核是正常的。
  PROCESS_BITNESS_MISMATCH: '64 位进程却报 32 位架构或 ABI',
  // 同一个事实的两次读数：系统声明的 GLES 版本 vs 驱动实测。
  GLES_VERSION_MISMATCH: '系统声明的 GLES 版本与驱动实测不一致',
  // 同一块屏的两次读数对不上（DisplayMetrics vs visibleDisplays）。
  DISPLAY_RESOLUTION_MISMATCH: 'DisplayMetrics 与默认显示的分辨率对不上',
  // 同一块屏的刷新率对不上（改刷新率能让机器看起来更新）。
  DISPLAY_REFRESH_MISMATCH: '当前刷新率与默认显示项的刷新率对不上',
  // Android 版本名与 API 级别不成对（标准映射）。
  RELEASE_API_MISMATCH: 'Android 版本名与 API 级别不成对',
  // 编解码器厂商前缀（qti/exynos/mtk）与 SoC 厂商不一致。
  CODEC_VENDOR_MISMATCH: '编解码器厂商与 SoC 厂商声明不一致',
  // 非内存字段的「值读不懂」。与 UNPARSEABLE_RAM 分开，因为那条的文案说的是「内存」。
  UNPARSEABLE_VALUE: '读到了，但值不是这个字段该有的形状',
  // ro.boot.qemu 存在但值是 0。属性存在本身就是偏离：库里的 14 份真机全是 UNAVAILABLE，
  // 带值的采集全部来自模拟器会话。所以这不是「干净」，是「这个通道的形状不对」。
  QEMU_FLAG_ZERO: '启动标记存在但值为 0（真机上该属性通常不存在）',
  // 读了策略文件、也命中了可指认的厂商词，但次数不到指控下限（5 次）。
  // 与 PROFILE_UNSET 不同：登记表有值，只是这一次读数不够定案——补采有用。
  BELOW_ATTRIBUTION_FLOOR: '策略里命中了可指认的厂商词，但次数不到指控下限',
  // 命中的全是 mali / tensor 这类不可归族的词。与上一条相反：补采没用，
  // 因为那些词本身就不属于任何一家，再读一万次也是同一个答案。
  AMBIGUOUS_POLICY_TOKENS: '策略里只有 mali / tensor 这类无法归族的词',
  // 声明的 SoC 在 socProfiles 里**没有条目**，四条按 SoC 门控的通道全部跳过。
  // 与 PROFILE_UNSET 严格区分：那个是「条目在、某个期望值留空」，
  // 这个是「条目根本不存在」。修法不同（新增一条 vs 补一个字段）。
  SOC_UNREGISTERED: '声明的 SoC 未登记，没有可对照的硬件基准',
  // ro.boot.qemu 的值不是 AOSP 会写的 "1"。App 端白名单只放行 [01]，所以这种值只可能来自
  // 改过的客户端或伪造的报告——服务端必须自己判断，不能信客户端的过滤。
  UNRECOGNISED_BOOT_FLAG: '启动标记的取值格式无法识别',
  // 分区构建日期读到了，但格式解析不了。与 UNPARSEABLE_RAM 同类：该补的是解析器。
  // 这条一直存在，只是从来没有中文文案——是 2026-12-04 加跨语言守卫时才发现的。
  UNPARSEABLE_PARTITION_DATES: '读到分区构建日期，但格式解析不了',
  // SDK 等级不在映射表里，算不出对应的 Android 版本。
  // 与上一条同类：缺的是我们这边的对照表。同样是这次守卫发现的。
  UNMAPPED_SDK_LEVEL: 'SDK 等级不在映射表里，无法对照 Android 版本',
  // overlay 路径通道的两条「没核成」。它们既不是设备的问题，也不是登记表的问题，
  // 而是**这一条证据本身不够**。文案必须让运维分清「核过了、一致」与「压根没法核」——
  // 普查 77 份活跃报告里有 30 份属于这两类（18 只有一条可读路径 + 12 该行 UNAVAILABLE），
  // 而此前账本一个字都没说。
  OVERLAY_PATHS_UNCORROBORATED: 'overlay 证据串只有一条可读路径，没有第二条可比对（不等于一致）',
  OVERLAY_EVIDENCE_TRUNCATED: 'overlay 证据串撞到长度上限，末尾的冲突行可能已被截掉',
  // 型号与代号对不上：型号一栏写一加 10 Pro（NE2213），代号却是 9 Pro 的 lemonadep。
  // 这条缺口只说明**这两个字段互相打架**，不说明对照表缺条目——lemonadep 明确登记在
  // le2123（一加 9 Pro）名下，表是覆盖到的。若该代号属于另一台已登记机型，后端会
  // **同时**再发一条 10 分扣分（model_codename_conflict）；缺口与扣分是同一件事的
  // 两个面向，不是两条独立发现，所以这里绝不能写「不扣分」或「表未覆盖」。
  MODEL_CODENAME_MISMATCH: '型号与设备代号对不上：这是两个字段互相打架，不是表里没有这个型号。若该代号属于另一台已登记机型，会另记一条扣分；同屏出现扣分项时，两者说的是同一件事的两个面向。',
  // 代号是**另一台已登记型号**的代号：两个已知事实互相矛盾，10 分、不压档。
  // 它与上面的 MODEL_CODENAME_MISMATCH 是同一对字段的计分面，不是另一条独立发现。
  model_codename_conflict: '型号与设备代号属于两台不同的已登记机型（其中一个是被改的；二手机/工程机/第三方 ROM 也会这样）',
  // 判定依据里出现了判据不认识的名字。**不扣分**——这是我们自己的登记问题，
  // 不是设备的错。它存在的意义是：白名单默认「不指控」，若漏登记一个真冲突，
  // 后果是漏判；这条缺口让那个名字现形，避免漏判无人可见。
  UNCLASSIFIED_BASIS: '判定依据里有未归类的名字，可能漏判（不扣分）',
  // 字段带了，但一个探针都没拿到（客户端读文件失败）。与「读不懂」分开：
  // 这一条重采可能有用，那一条重采一定没用。
  PROBE_FAILED: '探针一个都没成功，没读到文件（重采可能有用）',
  PROBE_SKIPPED: '探针没跑：这个内核版本没有这些伪文件（重采没用，查内核版本）',
  MODEL_PRODUCT_DIR_MISMATCH: '型号与 overlay 的 product_dir 对不上（目录名不在这个型号的登记两栏里）',
};

// 同一份报告里同时出现 MODEL_CODENAME_MISMATCH（缺口）与 MODEL_CODENAME_CONFLICT（10 分扣分）
// 时，补在缺口文案后面的那句：让读者看出这是同一对字段的两个面向，不是两条独立发现。
export const modelCodenameConflictBesideGap =
  ' 同屏的扣分项可能已就此扣分——两者是同一对字段的两个面向，不是两条独立发现。';

// reasonLabelOf 给缺口原因码取一句人话；不认识的原样透出（不猜含义）。
//
// 导出它是为了两件事：测试能逐码检查「后端能发的每一个码都有中文」；
// 组装层（score-view-sections.ts）也只调它，不再自己维护一份同样的兜底表达式——
// 两份兜底就是两套真相，改一处漏一处。
export const reasonLabelOf = (code: string): string =>
  reasonLabels[code] ?? (code || '未记录原因');
