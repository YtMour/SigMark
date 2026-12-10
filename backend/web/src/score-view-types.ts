// 判定视图的**类型层**：后端 score JSON 的线上形状（ScorePayload）与渲染用的视图形状。
//
// 为什么单独成一个文件：拆分后词表、格式化、分区组装、主入口四层都要引用这些名字。
// 把它们留在任何一个实现文件里，其余文件就只能反向依赖那个实现（词表依赖组装、组装依赖
// 主入口），那种依赖是循环的起点。类型层没有运行时代码，单独一层既不会产生运行时循环依赖，
// 也让 score-view.ts 的 re-export 只剩一行 `export type {...}`，主入口不必再背 100 行类型。

export type Band = 'A' | 'B' | 'C' | 'D' | '?';

export type Deduction = {
  code: string; label?: string; points?: number; keys?: string[]; detail?: string;
};
export type ScoreAxis = {
  code: string; label?: string; weight?: number; score?: number | null;
  coverage?: number; deductions?: Deduction[];
};
export type ScoreCap = { code: string; band?: string; reason?: string };
// detail 是后端对静态标签的**改口**：同样的 reason 码，这份报告的实际情况和通用文案
// 对不上时由后端补一句更准确的话（目前只有 SOC_UNREGISTERED 会带——声明未登记、但实测
// 画像匹配到某颗已登记 SoC 时，「没有可对照的硬件基准」就不成立了）。
// 它是可选的：旧报告没有这个字段，此时必须原样回落到 reasonText 的静态标签，
// 一个字节都不许变。reason 码与 keys 不动——前端靠 reason 查词表，纠正只能走 detail。
export type ScoreUndetermined = { axis: string; keys?: string[]; reason?: string; detail?: string };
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
  // 可判定性原因码（后端 undecidedReasons），取值是 field_set_too_old /
  // field_set_no_environment / coverage_below_floor / weights_all_zero /
  // declaration_blind_and_undecisive。注意只有后三 + field_set_too_old 决定「有没有结论」；
  // field_set_no_environment 只是环境通道不完整的说明，后端不因它收分。
  // 旧报告没有这个字段，按缺失处理——不给原因，也不许编一条出来。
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
// detail 归一成字符串：空串 = 后端没给（旧报告）或给了空串，渲染层据此回落到 reasonText。
// 空缺口的通用文案（reasonText）仍然照旧算好：它是有 detail 时的兜底，不是被删掉的旧话。
export type UndeterminedView = { axis: string; axisLabel: string; keys: string[]; reason: string; reasonText: string; detail: string };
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
  // 可判定性原因（后端原样全部透出，顺序不动）。旧报告（后端没有 undecidedReasons）
  // 是空数组，此时界面只说「判定不足」，不编原因——「没说为什么」和「理由是这些」是两件事。
  undecidedReasons: UndecidedReasonView[]; undecidedReasonsLead: string;
  // 按「是否真的决定结论」拆开的两个视图：
  //   verdictReasons —— 只有后端 scoreWithholdsVerdict 会收分的那四条；已给分时恒为空，
  //                     界面据此关闭「这份报告没有结论」这块，绝不把附注读成停分。
  //   advisoryReasons —— 非闸门说明（field_set_no_environment 等），永远不当停分原因。
  verdictReasons: UndecidedReasonView[];
  advisoryReasons: UndecidedReasonView[];
  advisoryReasonsLead: string;
  // 已给分且环境通道不完整时的附注；其余情形为 null。它回答「影响哪些判断」，
  // 不是「为什么没有结论」。
  environmentNote: string | null;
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
