// 设备安全打分的视图层：把后端 score JSON 归一成「渲染需要什么」。
// 纯函数、无 React、无 DOM，node:test 可以直接 import 这个 .ts 跑断言（不连后端）。
// 契约：GET /api/admin/reports/{id}/device-profile 顶层新增 score（version=sigmark-score/1）。

export type Band = 'A' | 'B' | 'C' | 'D' | '?';

export type Deduction = {
  code: string; label?: string; points?: number; keys?: string[]; detail?: string;
};
export type ScoreAxis = {
  code: string; label?: string; weight?: number; score?: number | null;
  coverage?: number; deductions?: Deduction[];
};
export type ScoreCap = { code: string; band?: string; reason?: string };
export type ScoreUndetermined = { axis: string; keys?: string[]; reason?: string };
// 真伪轴（后端 authenticity）。与 band 并列的第二根结论：band 说「有多可疑」，
// 这一轴说「它说的和它做的是不是同一件事」。旧报告没有这个字段 —— 按缺失处理，
// 整块不渲染，绝不默认成 consistent（那等于替一份没做过的比对下结论）。
export type AuthenticityPairPayload = { pair?: string; state?: string; detail?: string };
export type AuthenticityPayload = {
  state?: string; evidence?: AuthenticityPairPayload[]; note?: string;
};
export type ScorePayload = {
  version?: string; value?: number | null; band?: string; bandLabel?: string;
  coverage?: number; coverageLabel?: string; decisive?: boolean;
  // 证据层级：回答「这个结论有多少来自设备无法自述的证据」，与 band 的
  // 「有多可疑」是正交的两个问题。旧报告没有这两个字段，必须按缺失处理。
  evidenceTier?: string; evidenceTierLabel?: string;
  // /7 起新增。evidenceTierNote 是「这份为什么是这一档」的一句话（含验签结论或失败
  // 原因）；attestationState 是四态枚举。两者都可能缺失（旧报告），按缺失处理。
  evidenceTierNote?: string; attestationState?: string;
  axes?: ScoreAxis[]; caps?: ScoreCap[]; undetermined?: ScoreUndetermined[];
  // 可判定性原因码（后端 undecidedReasons）。回答「为什么这份报告没有结论」，取值是
  // field_set_too_old / field_set_no_environment / coverage_below_floor /
  // weights_all_zero / declaration_blind_and_undecisive。旧报告没有这个字段，按缺失
  // 处理——不给原因，也不许编一条出来。
  undecidedReasons?: string[];
  // /10 起新增的真伪轴。缺失 = 这份报告出自 /9 或更早的后端。
  authenticity?: AuthenticityPayload;
};

export type DeductionView = { code: string; label: string; pointsText: string; keys: string[]; detail: string };
export type LedgerRow = DeductionView & { axis: string; axisLabel: string };
export type AxisView = {
  code: string; label: string; weight: number; weightText: string;
  score: number | null; scoreText: string | null;
  coverage: number | null; coverageText: string;
  counted: boolean; note: string | null;
  deductions: DeductionView[];
};
export type CapView = { code: string; band: string; bandLabel: string; reason: string };
export type UndeterminedView = { axis: string; axisLabel: string; keys: string[]; reason: string; reasonText: string };
export type UndecidedReasonView = { code: string; text: string };
export type AuthenticityState = 'consistent' | 'contradictory' | 'unknown';
export type AuthenticityPairState = 'agree' | 'conflict' | 'unknown';
export type AuthenticityEvidenceView = {
  pair: string; state: AuthenticityPairState; stateLabel: string; detail: string;
};
export type AuthenticityView = {
  state: AuthenticityState;
  label: string;
  // 语气：contradictory 是 error（一句「互相矛盾」的结论），unknown 中性，consistent 安静。
  // 语气不是颜色主题：它是「这块该不该抢注意力」的约定。
  tone: 'error' | 'neutral' | 'quiet';
  note: string;
  evidence: AuthenticityEvidenceView[];
  conflicts: number; agreements: number; undecided: number;
  // 一致时不刷存在感：它是默认状态，把它做成大标签会让读者把「没发现矛盾」
  // 读成「已证明是真机」。面板只在 not-consistent 时给醒目块，一致时收进详情。
  showBadge: boolean;
  // unknown 时「缺什么所以判不了」：未判的对 + 各自的 detail，原样交给面板。
  missing: string[];
};
export type ScoreView = {
  scored: boolean; band: Band; bandLabel: string; headline: string; tone: string;
  score: number | null; scoreText: string | null; scoreQualifier: string | null;
  coverageText: string; coverageLabel: string; decisive: boolean;
  axes: AxisView[]; ledger: LedgerRow[];
  caps: CapView[]; hasCaps: boolean; capNotice: string | null; capExplanation: string;
  undetermined: UndeterminedView[]; undeterminedLead: string; undeterminedNote: string;
  // 可判定性原因：band=="?" 时挂在等级旁边的人话原因。旧报告（后端没有
  // undecidedReasons）是空数组，此时界面只说「判定不足」，不编原因——「没说为什么」
  // 和「理由是这些」是两件事。
  undecidedReasons: UndecidedReasonView[]; undecidedReasonsLead: string;
  // 决定性项标题。有 cap 但等级是 ? 时，cap 只是证据而不是结论（字段集闸门压过 R5），
  // 标题必须跟着变，否则界面会一边说「已直接压到 D」一边显示「判定不足」。
  capHeading: string;
  warnings: string[]; note: string | null;
  // 版本协商：见 scoreVersion 的注释。未知版本时 band/tone 仍然给出，但 versionWarning
  // 非空，界面必须把它显示出来，且不得用本版的颜色去染色。
  version: string; versionSupported: boolean; versionWarning: string | null;
  // 证据层级。与 band 正交：band 说「有多可疑」，evidenceTier 说「有多少来自设备
  // 无法自述的证据」。旧报告没有这个字段，此时 evidenceTier 为空字符串、hasEvidenceTier
  // 为 false，界面不得显示任何层级结论（不能默认成「仅设备自述」，那也是一种断言）。
  evidenceTier: string; evidenceTierLabel: string; hasEvidenceTier: boolean;
  // 说明文字：优先取后端 evidenceTierNote，缺失时回退 evidenceTierNotes 静态表。
  evidenceTierNote: string;
  // 认证证据四态。hasAttestationState=false 时界面不显示状态行（旧报告没有这个字段，
  // 「没记录」不等于 NOT_SUBMITTED——那也是一句我们没做过的断言）。
  attestationState: string; hasAttestationState: boolean; attestationStateText: string;
  // 真伪轴。null = 这份报告没有这个字段（/9 或更早的后端）。
  // 它与 band 并列：band 是「有多可疑」，它是「声明与实测是否互相矛盾」。
  // 两者不能互相替代 —— 一份 D 报告可能只是到处有疑点却处处自洽，
  // 一份 A 报告也可能在一条独立通道上自相矛盾。
  authenticity: AuthenticityView | null;
};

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
export const unscoredNote = '本次没有读到足够的数据，所以不给分。这不等于 0 分，也不等于满分。';
// 被闸门拦下的未给分：和「读到的数据不够」必须分开说。前者要换字段集重采（或改判定
// 口径），后者要补采集面——混成一句话，运维会去重采一台采集完全正常的设备。
export const unscoredGateNote = '本次没有给结论：不是读到的数据不够，而是这份报告里缺少判定需要的那条通道。这不等于 0 分，也不等于满分。';
export const capExplanation = '决定性项不参与三条轴的平均：它单独命中，等级就直接压到 D。九条合格项平均不掉一条致命项——平均只会稀释证据，不会消除证据。';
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
// 分成「我们没看」和「读了但不够」两族，因为修法完全不同：
//   field_set_too_old / field_set_no_environment → 字段集里没有那条通道，换字段集重采；
//   coverage_below_floor / weights_all_zero / declaration_blind_and_undecisive → 读了，
//   但证据不够平均出一个数，要补采集面，不是换字段集。
export const undecidedReasonLabels: Record<string, string> = {
  field_set_too_old: '报告字段集过旧：没有决定设备身份的硬件通道（cpu.cpuCapacity / memory.cmaTotal，字段集 24 起才有），所以不出结论。修法是用新字段集重采，补不了别的。',
  field_set_no_environment: '报告字段集没有环境通道（system.bootQemu 自字段集 26 起才有），环境维度本次未判；分数仍按已读到的事实给出。',
  coverage_below_floor: '覆盖率低于判定下限：读到的证据不够平均出一个数。',
  weights_all_zero: '三条轴一条都没进入加权平均，没有可平均的东西。',
  declaration_blind_and_undecisive: '声明轴几乎没读到，而且没有任何决定性项兜底——没人看过的画面不能出版一个舒服的结论。',
};
export const undecidedReasonsLead = '这份报告没有结论，原因如下：';

// 不认识的码原样透出（与 reasonLabels 的兜底约定一致）：猜含义比留白更危险。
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
// 不认识的取值原样透出（不猜含义），与 reasonLabels 的兜底约定一致。
export const attestationStateLabels: Record<string, string> = {
  NOT_SUBMITTED: '本次未提交可验签的证书链',
  REJECTED: '提交了证书链，但验签没通过',
  UNBOUND: '证书链验签通过，但没绑定到本次采集',
  VERIFIED: '证书链验签通过，并绑定到本次采集',
};

// 真伪轴（/10）的文案层。三条规则，每一条都是为了避免一种误读：
//
//   1. contradictory 是**结论**，不是「分低的原因」。它说的是「声明指向 A，实测指向 B」，
//      可以逐对复核；扣分是另一回事。
//   2. unknown 是**缺数据**，不是「没问题」。把「没判」写成「一致」，就是本仓库从
//      `?` 被读成「干净」以来反复出错的那个方向，所以这句里必须有「未知不是一致」。
//   3. consistent 是**安静**的：它是默认状态，做成大标签会被读成「已证明是真机」。
//      结论仍可查（详情里有逐对证据），只是不抢注意力。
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

// 不认识的 state 一律按 unknown 处理，不猜、不沿用上一版的含义。
const authenticityStateOf = (raw: unknown): AuthenticityState => {
  const text = typeof raw === 'string' ? raw.trim().toLowerCase() : '';
  if (text === 'consistent' || text === 'contradictory' || text === 'unknown') return text;
  return 'unknown';
};

const authenticityPairStateOf = (raw: unknown): AuthenticityPairState => {
  const text = typeof raw === 'string' ? raw.trim().toLowerCase() : '';
  if (text === 'agree' || text === 'conflict' || text === 'unknown') return text;
  return 'unknown';
};

// authenticityLabel：一条轴的大字。导出成纯函数，测试直接调它，面板不再写第二套文案。
export const authenticityLabel = (state: string): string =>
  authenticityStateLabels[authenticityStateOf(state)];

// authenticityNote：一句话结论，且必须说清「为什么是这个结论」。
//   contradictory → 点名哪几对矛盾（可复核），并声明这条轴不参与 band/value；
//   unknown       → 点名列不出来的对，并明说未知不是一致；
//   consistent    → 说清「能判的都一致」+「不等于证明是真机」。
// evidence 省略时给一句通用话（缺字段的旧报告不会走到这里，但纯函数不该因此崩）。
export const authenticityNote = (
  state: string,
  evidence: AuthenticityEvidenceView[] = [],
): string => {
  const resolved = authenticityStateOf(state);
  const conflicts = evidence.filter(row => row.state === 'conflict').map(row => row.pair);
  const agree = evidence.filter(row => row.state === 'agree').length;
  const missing = evidence.filter(row => row.state === 'unknown');
  if (resolved === 'contradictory') {
    return '至少一对声明与实测指向不同的事实'
      + (conflicts.length ? '：' + conflicts.join('、') : '')
      + '。这条轴是附加结论，不参与 band 与 value 的计算——低分和自相矛盾是两件事，处置也不同。';
  }
  if (resolved === 'consistent') {
    return '能判的 ' + agree + ' 对都一致，另有 ' + missing.length
      + ' 对未判；这只说明读到的那几条通道没有互相矛盾，不等于证明是真机。';
  }
  return '没有一对判据能判：' + (missing.length
    ? missing.length + ' 对缺登记值或读数（' + missing.map(row => row.pair).join('、') + '）'
    : '全部判据都缺登记值或读数')
    + '。所以真伪未知——未知不是一致。';
};

// buildAuthenticityView 只把后端的结论归一成渲染需要的东西，不重新判定任何一对：
// 判据在后端（authenticity.go），前端连"什么算矛盾"都不知道，也就不可能给出第二套答案。
function buildAuthenticityView(payload: AuthenticityPayload): AuthenticityView {
  const state = authenticityStateOf(payload.state);
  const evidence: AuthenticityEvidenceView[] = list<AuthenticityPairPayload>(payload.evidence).map(row => {
    const pairState = authenticityPairStateOf(row.state);
    return {
      pair: typeof row.pair === 'string' ? row.pair : '',
      state: pairState,
      stateLabel: authenticityPairStateLabels[pairState],
      detail: typeof row.detail === 'string' ? row.detail : '',
    };
  });
  const conflicts = evidence.filter(row => row.state === 'conflict').length;
  const agreements = evidence.filter(row => row.state === 'agree').length;
  const undecided = evidence.filter(row => row.state === 'unknown').length;
  const missing = evidence
    .filter(row => row.state === 'unknown')
    .map(row => row.pair + (row.detail ? '：' + row.detail : ''));
  // 后端那句 note 优先：只有它知道这份报告里哪几对真的判过。缺失时用本地纯函数兜底，
  // 兜底也只根据逐对证据说话，不额外断言。
  const backendNote = typeof payload.note === 'string' ? payload.note.trim() : '';
  return {
    state,
    label: authenticityStateLabels[state],
    tone: state === 'contradictory' ? 'error' : state === 'unknown' ? 'neutral' : 'quiet',
    note: backendNote || authenticityNote(state, evidence),
    evidence,
    conflicts, agreements, undecided,
    showBadge: state !== 'consistent',
    missing,
  };
}

// 版本协商。这是 §8.4 的降级约定，之前只写在文档里，代码不读 version 字段。
//
// 为什么必须读：`sigmark-score/N` 的语义是「判定规则版本」。升到 /2 之后，阈值、
// 权重、决定性清单都可能变。一个还停在 /1 的前端如果照旧拿 A≥85 去染色，会把 /2
// 判成 C 的设备染成 B——**颜色是给人看的结论，染错比不染更糟**。
//
// 降级的做法是「认不出就不下结论」，不是「猜一个」：
//   - 认识的版本 → 正常渲染，versionWarning = null
//   - 不认识的版本 → 数字和 band 照原样透出（那是后端算的，不该被前端改写），
//     但 tone 强制为 'unknown'（不上色），并给出 warning 让人知道该刷新页面
//   - 没有 version 字段 → 同样按未知处理。旧后端不写这个字段，我们无法确认它用的是
//     哪套阈值，默认它和当前前端一致是错误的假设。
// /2：U2 落地后 initialSdk 参与 FRESH_BOOT_ON_AGED_ROM 判定，usage 轴能在「镜像新、世代老」
// 的设备上给出真实扣分。这是判定变化，不是形状变化 —— 旧前端若继续用 /1 阈值染色会把这种
// 设备显示成一致。
// /5：两处判定变化，都改变数字本身，不是形状变化。
//   ① 决定性命中不再吞掉 value（声明轴盲时也出版数字，因为 band 已被 cap 钉死，没有
//      「舒服的结论」可保护）。旧前端把 null 当「无结论」，现在有数字了。
//   ② 结构通道的 35 分过去在 finalizeScoreAxis 之后才 append，从未进过轴分——behavior
//      轴印 85 而它自己的账本扣了 50。修好后轴分和账本一致，总分随之下降。
//   两条都改变 band 的边界判定，所以必须升版本，不能只当前端常量不动。
// /6：三条新判据，每条都单独能把 A 带走（R11 规定任何扣分都掉 A/B 边界），所以三条合起来
// 更必须升版本。
//   ① DECLARATION_TIMELINE_INVERSION（5 分，声明轴）：system.patch 晚于 system.buildTime
//      即命中。实测 MI 8 的 100/A 变 98/B —— 5 分只值 2 个出版分，但它跨的就是 A/B 边界。
//   ② FIRMWARE_READ_DENIED（10 分，行为轴）：固件身份表与内核模块列表被系统拒绝读取。
//      过去「读不到」等于零扣分，等于告诉攻击者「拒绝就行」；现在拒绝本身要付 10 分。
//   ③ SOC_FREQ_TABLE_MISMATCH（12 分，声明轴）：内核 OPP 频率表与登记的 SoC 不符。
//      这是 setprop 改不动的指纹，和 ro.board.platform 互为独立见证。
//   三条都改变 band 的边界判定，所以必须升版本，不能只当前端常量不动。
// /7：证据层级（evidenceTier）从「字符串匹配 App 写的一句话」改成「真实验签结论」。
//   这不是形状变化，是判定变化——它直接推翻了旧报告里的 ATTESTED：旧版只要 App 在摘要里
//   写了「信任根=Google 硬件认证根」就判 ATTESTED，而那句话是设备自己写的，一个 setprop
//   级别的对手就能编。现在 ATTESTED 只来自一条验签通过、信任根是 Google 硬件认证根、且
//   绑定到本次采集的证书链，其余一律降档。实测后果：be09b564 与 c2bee523 从 ATTESTED 掉到
//   SELF_REPORTED。那是修正，不是退化——所以界面在变档时不得暗示「设备变差了」。
//   档位本身不影响 band、分数和颜色，但判定规则变了就必须升版本：一个还停在 /6 的前端会
//   继续把旧的假 ATTESTED 当成可采信的硬件签名证据展示。
// /8：新增一条决定性 cap（DECISIVE_PROFILE_UNMATCHED），落在原本只扣 30 分的那条分支里。
//   声明 SoC 已登记、但实测的身份级通道（cpu_core_set / gpu_family）指向任何登记画像之外时，
//   等级直接压 D。之所以必须升版本：这一改动会把两份 RMX5010 改机样本从 80/B、76/B 拉到 D，
//   而旧前端若继续用 /7 的 cap 清单解释新报告，会把「已经压到 D」读成「只有 30 分疑点」。
//   触发集合不含 ram_dispersion（诚实设备大量命中）与 cpu_capacity_mismatch（缺同 SoC 异 OEM
//   实测样本），这两条排除正是它不会误伤诚实设备的原因。
// /10：真伪轴（authenticity）落地。band 与 value 一字未改（五份 golden 的 band/value 全部不变），
//   但一条响应里现在有两个结论：band 是「有多可疑」，authenticity 是「声明与实测是否互相矛盾」。
//   一个还停在 /9 的前端不认这块，会把「真伪未知」和「未见矛盾」都读成「没有这个信息」；
//   反过来，按 /10 的前端遇到 /9 报告也没有 authenticity 字段可用 —— 两边的降级路径都必须
//   由版本号说清，这就是升版本的理由（与 /9 把闸门写进契约是同一种变化）。
//   本版不把矛盾折进分数：折进去之后「分数低」与「真伪不明」再也分不开，
//   而前者要怀疑设备、后者要补采集或补登记表。
export const scoreVersion = 'sigmark-score/10';
export const versionMismatchNote = (version: string) =>
  '这份打分来自 ' + version + '，当前界面只认得 ' + scoreVersion +
  '。等级和数字仍按后端原样显示，但颜色已停用——判定规则可能变了，不该用旧阈值给它上色。';
export const undeterminedNote = '没进入判断不等于正常：这里列的是判断缺口，不是「已通过」。';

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
  // 核集之和与声明核数不符，或已配置核数超过总数。
  CPU_CORE_COUNT_MISMATCH: 'CPU 核集与声明核数对不上（核数被改写的典型形状）',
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
  // **不扣分**——判它要一张「型号 → 代号」表，而那张表覆盖不全，拿不全的表扣分等于
  // 把「我们没登记」当成「设备有问题」。它存在的意义是把这类自相矛盾摆到台面上。
  MODEL_CODENAME_MISMATCH: '型号与设备代号对不上（依据：型号→代号对照表，表未全覆盖）',
  // 代号是**另一台已登记型号**的代号：两个已知事实互相矛盾，10 分、不压档。
  model_codename_conflict: '型号与设备代号属于两台不同的已登记机型（其中一个是被改的；二手机/工程机/第三方 ROM 也会这样）',
  // 判定依据里出现了判据不认识的名字。**不扣分**——这是我们自己的登记问题，
  // 不是设备的错。它存在的意义是：白名单默认「不指控」，若漏登记一个真冲突，
  // 后果是漏判；这条缺口让那个名字现形，避免漏判无人可见。
  UNCLASSIFIED_BASIS: '判定依据里有未归类的名字，可能漏判（不扣分）',
  // 字段带了，但一个探针都没拿到（客户端读文件失败）。与「读不懂」分开：
  // 这一条重采可能有用，那一条重采一定没用。
  PROBE_FAILED: '探针一个都没成功，没读到文件（重采可能有用）',
  // 字段带了，但一个探针都没拿到（客户端读文件失败）。与「读不懂」分开：
  // 这一条重采可能有用，那一条重采一定没用。

};

// reasonLabelOf 给缺口原因码取一句人话；不认识的原样透出（不猜含义）。
//
// 导出它只是为了测试能逐码检查「后端能发的每一个码都有中文」。
// 生产路径仍走 scoreView 里的内联查表，行为完全一致。
export const reasonLabelOf = (code: string): string =>
  reasonLabels[code] ?? (code || '未记录原因');


const finite = (value: unknown): number | null =>
  typeof value === 'number' && Number.isFinite(value) ? value : null;
const percent = (value: number | null): string | null => value === null ? null : Math.round(value * 100) + '%';
const strings = (value: unknown): string[] =>
  Array.isArray(value) ? value.filter((item): item is string => typeof item === 'string') : [];
const list = <T,>(value: unknown): T[] => Array.isArray(value) ? value as T[] : [];

function bandOf(raw: unknown): Band {
  const text = typeof raw === 'string' ? raw.trim() : '';
  return bandOrder.includes(text as Band) ? text as Band : '?';
}

// 无 score 字段（旧报告）→ null，调用方整块缺省，不渲染空壳。
export function scoreView(payload: ScorePayload | null | undefined): ScoreView | null {
  if (!payload || typeof payload !== 'object') return null;

  const version = typeof payload.version === 'string' ? payload.version.trim() : '';
  const versionSupported = version === scoreVersion;
  const versionWarning = versionSupported ? null : versionMismatchNote(version || '（未标注版本）');

  const band = bandOf(payload.band);
  const value = finite(payload.value);
  // band=="?" 或 value 不是数字 → 未给分。把「读不到」渲染成 0 或 100 是致命错误。
  // 契约（定死）：band=="?" 时后端把 axes[].score 置 JSON null，但 axes[].coverage 照实给数字。
  // coverage 是「这一轴读到了多少」，跟「给不给分」正交；低覆盖恰恰是没给分的原因，
  // 所以未给分时 coverage 必须照常显示，不能跟着被抹掉。
  const scored = band !== '?' && value !== null;
  const coverage = finite(payload.coverage);
  const caps = list<ScoreCap>(payload.caps).map(cap => {
    const capBand = bandOf(cap.band);
    return {
      code: typeof cap.code === 'string' ? cap.code : '',
      band: capBand,
      bandLabel: bandLabels[capBand],
      reason: typeof cap.reason === 'string' ? cap.reason : '',
    };
  });

  const ledger: LedgerRow[] = [];
  const axes: AxisView[] = list<ScoreAxis>(payload.axes).map(axis => {
    const code = typeof axis.code === 'string' ? axis.code : '';
    const label = typeof axis.label === 'string' && axis.label ? axis.label : code;
    const axisCoverage = finite(axis.coverage);
    const axisScore = finite(axis.score);
    const lowCoverage = axisCoverage !== null && axisCoverage < coverageFloor;
    const rawDeductions = list<Deduction>(axis.deductions);
    // 后端 R7 的薄轴例外：coverage < 0.5 但记了扣分的轴仍然计入总分。
    // 一条已记录的矛盾是事实，不因为它旁边几个通道读不到就作废。
    // 界面必须跟这条规则一致，否则管理员按界面复算会对不上总分。
    const thinButPriced = lowCoverage && rawDeductions.length > 0;
    const counted = scored && axisCoverage !== null && (!lowCoverage || thinButPriced);
    const deductions: DeductionView[] = rawDeductions.map(deduction => {
      const points = Math.abs(finite(deduction.points) ?? 0);
      const row: DeductionView = {
        code: typeof deduction.code === 'string' ? deduction.code : '',
        label: typeof deduction.label === 'string' && deduction.label ? deduction.label : (typeof deduction.code === 'string' ? deduction.code : ''),
        pointsText: '-' + points,
        keys: strings(deduction.keys),
        detail: typeof deduction.detail === 'string' ? deduction.detail : '',
      };
      ledger.push({ ...row, axis: code, axisLabel: label });
      return row;
    });
    // 未计入总分的原因必须写在轴上，不能只体现在一个漂亮的分数里。
    // 未给分与低覆盖可以同时成立：两条都写出来，别让「本次未给分」盖掉「覆盖不足」这个原因。
    const noteParts: string[] = [];
    if (!scored) noteParts.push('本次未给分，不参与合计');
    if (scored && axisScore === null) noteParts.push('该轴没有有效读数，未计入总分');
    if (thinButPriced) noteParts.push('覆盖不足 50%，但已记录的扣分仍计入总分');
    else if (lowCoverage) noteParts.push('覆盖不足 50%，未计入总分');
    if (axisCoverage === null) noteParts.push('覆盖未记录，未计入总分');
    const note = noteParts.length ? noteParts.join(' · ') : null;
    const weight = finite(axis.weight) ?? 0;
    return {
      code, label, weight,
      weightText: '权重 ' + weight,
      score: scored ? axisScore : null,
      scoreText: scored && axisScore !== null ? String(axisScore) : null,
      coverage: axisCoverage,
      coverageText: percent(axisCoverage) ?? '未记录',
      counted, note, deductions,
    };
  });

  const bandLabel = scored
    ? ((typeof payload.bandLabel === 'string' && payload.bandLabel.trim()) || bandLabels[band])
    : bandLabels[band];
  const undetermined: UndeterminedView[] = list<ScoreUndetermined>(payload.undetermined).map(item => {
    const reason = typeof item.reason === 'string' ? item.reason : '';
    return {
      axis: typeof item.axis === 'string' ? item.axis : '',
      axisLabel: typeof item.axis === 'string' ? item.axis : '',
      keys: strings(item.keys),
      reason,
      reasonText: reasonLabels[reason] ?? (reason || '未记录原因'),
    };
  });

  // 证据层级与认证状态。两者都按「缺失即空」归一，绝不补默认值：
  // 旧报告没有这些字段，替它写一个 SELF_REPORTED / NOT_SUBMITTED 就是替设备补结论。
  const tier = typeof payload.evidenceTier === 'string' ? payload.evidenceTier : '';
  const backendTierNote = typeof payload.evidenceTierNote === 'string' ? payload.evidenceTierNote.trim() : '';
  const attestationState = typeof payload.attestationState === 'string' ? payload.attestationState : '';

  // 可判定性原因。顺序照后端给的原样，不在这里重排：两份同样的报告必须给出同样的
  // 原因序列，排序属于后端契约（见 score.go 的 undecided 注释）。
  const undecidedReasons: UndecidedReasonView[] = strings(payload.undecidedReasons)
    .map(code => ({ code, text: undecidedReasonText(code) }));
  // 闸门拦下的未给分，和「数据不够」的未给分，文案必须不同：修法不一样。
  const gateBlocked = undecidedReasons.some(reason =>
    reason.code === 'field_set_too_old' || reason.code === 'field_set_no_environment');

  return {
    scored,
    band,
    bandLabel,
    // band=="?" 时大字就是「判定不足」，绝不出现 0 或 100。
    //
    // 这里判的是 band，不是 scored。过去判 scored：一份 band=D、value=null 的报告
    // （决定性项命中但覆盖率不够出版分数）会在大字上写「数据不足，未给分」，明明
    // 后端已经给出了 D 这个结论。结论和数字是两件事——没有数字不等于没有结论，
    // 所以大字跟 band 走，数字缺失由 tag 和下面的说明讲。
    headline: band === '?' ? unscoredHeadline : bandLabel,
    // 版本不认识就不上色：颜色是「我们按当前阈值认为它属于哪一档」的判断，
    // 阈值可能已经变了，硬染就是用一个过期结论去覆盖一个更新的事实。
    tone: versionSupported ? bandTones[band] : bandTones['?'],
    score: scored ? value : null,
    scoreText: scored ? String(value) : null,
    scoreQualifier: scored ? scoreQualifier : null,
    coverageText: percent(coverage) ?? '未记录',
    coverageLabel: typeof payload.coverageLabel === 'string' ? payload.coverageLabel : '',
    // 契约（定死）：decisive 不是独立信号，它是「caps 非空」的派生布尔。
    // 前端一律取并集（caps 优先），不依赖后端把两个字段写一致：
    //   decisive:false 但 caps 非空 → 后端自相矛盾，这里仍按决定性项渲染。
    decisive: payload.decisive === true || caps.length > 0,
    axes,
    ledger,
    caps,
    hasCaps: caps.length > 0,
    // 有 cap 但等级是 ?：cap 仍在，只是不再被读成结论。这句话的形状由后端决定
    // （闸门优先于 R5），界面不能自己把 ? 改回 D，也不能把 cap 藏起来。
    capHeading: caps.length && band === '?'
      ? '决定性项命中，但本轮不出版等级'
      : '决定性项命中：等级已直接压到 D',
    capNotice: caps.length
      ? (band === '?'
        ? '决定性项命中 ' + caps.length + ' 条：它们仍是证据，但这份报告不足以让它们成为结论。'
        : '决定性项命中 ' + caps.length + ' 条：这一条不参与平均，直接把等级压到 D。')
      : null,
    capExplanation,
    undetermined,
    undeterminedLead,
    undeterminedNote,
    undecidedReasons,
    undecidedReasonsLead,
    warnings: caps.map(cap => cap.code).filter(Boolean),
    // 未给分的说明也分两种：闸门拦下的（缺通道）不能用「没读到足够的数据」来解释。
    note: scored ? null : (gateBlocked ? unscoredGateNote : unscoredNote),
    version: version || '（未标注版本）',
    versionSupported,
    versionWarning,
    // 证据层级。旧报告（字段集 28 之前）没有这两个字段，此时 hasEvidenceTier=false，
    // 界面不得显示任何层级结论——「没记录」和「记录为仅自述」是两件事，
    // 把前者渲染成后者就是又一次「未知被渲染成干净」。
    evidenceTier: tier,
    evidenceTierLabel: typeof payload.evidenceTierLabel === 'string' ? payload.evidenceTierLabel : '',
    hasEvidenceTier: tier !== '',
    // 说明文字优先用后端那句：只有它知道这份报告提交了什么、验签过没过、卡在哪个阶段。
    // 静态表是「这一档一般意味着什么」，说不出单份报告的原因，所以只当回退。
    evidenceTierNote: backendTierNote || (evidenceTierNotes[tier] ?? ''),
    // 认证状态同理：没有这个字段的旧报告不显示状态行，而不是默认成「没提交」。
    attestationState: attestationState,
    hasAttestationState: attestationState !== '',
    attestationStateText: attestationStateLabels[attestationState] ?? attestationState,
    // 真伪轴。字段缺失 → null（不是 consistent）：/9 及更早的后端没做过这次比对，
    // 替它补一个「未见矛盾」就是替设备补一句我们没做过的断言。
    authenticity: payload.authenticity && typeof payload.authenticity === 'object'
      ? buildAuthenticityView(payload.authenticity)
      : null,
  };
}
