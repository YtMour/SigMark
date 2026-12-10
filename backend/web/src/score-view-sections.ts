// **分区组装**：把 payload 里的每个数组各自归一成一块视图行（cap / 轴+账本 / 缺口 /
// 可判定性原因 / 证据层级 / 认证状态），最后按「结论块」与「证据块」两块拼好。
//
// 为什么单独一层：这些归一规则每条都有独立的判定知识（薄轴例外、决定性项并集、
// 两族缺口分开说），过去它们和主入口共处一室，于是「再加一条规则」永远发生在同一个
// 652 行的文件里。每类行一个函数之后，主入口只剩一件事：把两块合并起来。
//
// 为什么还要分成「结论」与「证据」两块：scoreView() 的返回字面量有 36 个字段，光这个
// 字面量就超过「一个函数 60 行」的上限。结论块（大字/语气/数字/决定性项/未给分说明）
// 与证据块（轴、缺口、层级、认证、真伪轴）改动的理由从来不同，分开拼也让 diff 只看一半。

import {
  advisoryReasonsLeadScored, advisoryReasonsLeadUnscored, bandLabels, bandTones, capExplanation,
  coverageFloor, environmentIncompleteNote, evidenceTierNotes, attestationStateLabels,
  modelCodenameConflictBesideGap, reasonLabelOf, scoreQualifier, undecidedReasonText,
  undecidedReasonsLead, undeterminedLead, undeterminedNote, unscoredGateNote, unscoredHeadline,
  unscoredNote,
} from './score-view-labels.ts';
import {bandOf, finite, percent, strings, list} from './score-view-format.ts';
import {buildAuthenticityView} from './score-view-authenticity.ts';
import type {
  AxisView, Band, CapView, Deduction, DeductionView, LedgerRow, ScoreAxis, ScoreCap,
  ScorePayload, ScoreUndetermined, UndecidedReasonView, UndeterminedView,
} from './score-view-types';

// 决定性项（cap）。band 用同一套五档映射，所以不认识的档也照 '?' 处理，不猜。
export const buildCaps = (raw: unknown): CapView[] =>
  list<ScoreCap>(raw).map(cap => {
    const capBand = bandOf(cap.band);
    return {
      code: typeof cap.code === 'string' ? cap.code : '',
      band: capBand,
      bandLabel: bandLabels[capBand],
      reason: typeof cap.reason === 'string' ? cap.reason : '',
    };
  });

// 轴与扣分账本。两者必须同源：账本是轴的扣分逐条摊平出来的，任何一条扣分在轴上出现过
// 就必须在账本里出现一次，否则管理员按界面复算会对不上总分。
export function buildAxes(raw: unknown, scored: boolean): {axes: AxisView[]; ledger: LedgerRow[]} {
  const ledger: LedgerRow[] = [];
  const axes: AxisView[] = list<ScoreAxis>(raw).map(axis => {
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
  return {axes, ledger};
}

// 判断缺口。reason 的兜底与 reasonLabelOf 必须是同一个表达式——同一个码在缺口表和
// 可判定性原因表里不能有两种说法。
//
// 第二个参数是「这份报告里有没有 MODEL_CODENAME_CONFLICT 扣分」。有的话，缺口那条要
// 明说二者是同一件事的两个面向：后端对同一对键（system.model / system.device）会同时
// 发一条缺口和一条 10 分扣分，读者不该把它们读成两条独立发现。
export const buildUndetermined = (raw: unknown, modelCodenameConflict = false): UndeterminedView[] =>
  list<ScoreUndetermined>(raw).map(item => {
    const reason = typeof item.reason === 'string' ? item.reason : '';
    const base = reasonLabelOf(reason);
    return {
      axis: typeof item.axis === 'string' ? item.axis : '',
      axisLabel: typeof item.axis === 'string' ? item.axis : '',
      keys: strings(item.keys),
      reason,
      reasonText: reason === 'MODEL_CODENAME_MISMATCH' && modelCodenameConflict
        ? base + modelCodenameConflictBesideGap
        : base,
      // 后端对这条缺口的改口，原样带上来（不做措辞加工）。缺失 = 旧报告，归一成空串，
      // 由渲染层回落 reasonText——这里的 reasonText 不能被 detail 顶掉，它是兜底文案。
      detail: typeof item.detail === 'string' ? item.detail : '',
    };
  });

// 可判定性原因。顺序照后端给的原样，不在这里重排：两份同样的报告必须给出同样的
// 原因序列，排序属于后端契约（见 score.go 的 undecided 注释）。
export const buildUndecidedReasons = (raw: unknown): UndecidedReasonView[] =>
  strings(raw).map(code => ({ code, text: undecidedReasonText(code) }));

// 真正决定「有没有结论」的原因码，必须与后端 scoreWithholdsVerdict 的判定一一对应：
//   field_set_too_old             —— 字段集 < 24，连结论闸门都过不了；
//   coverage_below_floor          —— R8，总体覆盖低于下限；
//   weights_all_zero              —— 没有一条轴进入加权平均；
//   declaration_blind_and_undecisive —— R10，声明轴盲且没有决定性项兜底。
//
// `field_set_no_environment` **故意不在这里**：后端对 fs<26 追加它，但
// scoreWithholdsVerdict 并不因它收分（环境维度记 unknown，数值分照给）。把它算成闸门，
// 会让 6954b0c9 这种 A/100 的报告同时显示「一致 / 100」和「这份报告没有结论」。
export const verdictWithholdingReasonCodes: readonly string[] = [
  'field_set_too_old',
  'coverage_below_floor',
  'weights_all_zero',
  'declaration_blind_and_undecisive',
];

export const gateBlocked = (reasons: UndecidedReasonView[]): boolean =>
  reasons.some(reason => verdictWithholdingReasonCodes.includes(reason.code));

// 字段集过期是「缺通道」，其余三条是「读到的数据不够」：note 文案必须跟着真正的原因走，
// 否则 declaration_blind 的报告会被说成「缺少判定需要的那条通道」——正好说反。
const fieldSetTooOld = (reasons: UndecidedReasonView[]): boolean =>
  reasons.some(reason => reason.code === 'field_set_too_old');

// 决定性项的标题。有 cap 但等级是 ? 时，cap 只是证据而不是结论（字段集闸门压过 R5），
// 标题必须跟着变，否则界面会一边说「已直接压到 D」一边显示「判定不足」。
export const capHeadingOf = (caps: CapView[], band: Band): string =>
  caps.length && band === '?'
    ? '决定性项命中，但本轮不出版等级'
    : '决定性项命中：等级已直接压到 D';

export const capNoticeOf = (caps: CapView[], band: Band): string | null =>
  caps.length
    ? (band === '?'
      ? '决定性项命中 ' + caps.length + ' 条：它们仍是证据，但这份报告不足以让它们成为结论。'
      : '决定性项命中 ' + caps.length + ' 条：这一条不参与平均，直接把等级压到 D。')
    : null;

// 证据层级与认证状态。两者都按「缺失即空」归一，绝不补默认值：
// 旧报告没有这些字段，替它写一个 SELF_REPORTED / NOT_SUBMITTED 就是替设备补结论。
export type EvidenceTierView = { tier: string; label: string; note: string; has: boolean };

export function buildEvidenceTier(payload: ScorePayload): EvidenceTierView {
  const tier = typeof payload.evidenceTier === 'string' ? payload.evidenceTier : '';
  const backendTierNote = typeof payload.evidenceTierNote === 'string' ? payload.evidenceTierNote.trim() : '';
  return {
    tier,
    label: typeof payload.evidenceTierLabel === 'string' ? payload.evidenceTierLabel : '',
    // 说明文字优先用后端那句：只有它知道这份报告提交了什么、验签过没过、卡在哪个阶段。
    // 静态表是「这一档一般意味着什么」，说不出单份报告的原因，所以只当回退。
    note: backendTierNote || (evidenceTierNotes[tier] ?? ''),
    has: tier !== '',
  };
}

export type AttestationView = { state: string; text: string; has: boolean };

export function buildAttestation(payload: ScorePayload): AttestationView {
  const attestationState = typeof payload.attestationState === 'string' ? payload.attestationState : '';
  return {
    state: attestationState,
    has: attestationState !== '',
    // 没有这个字段的旧报告不显示状态行，而不是默认成「没提交」；不认识的取值原样透出。
    text: attestationStateLabels[attestationState] ?? attestationState,
  };
}

// 主入口已经决定好的那一小撮结论：band 与分值、版本协商结果、cap、可判定性原因。
// 打成一个包传下去，两个拼装函数就不必各自再算一遍，签名也不会长成十参数。
export type ResolvedCore = {
  band: Band; bandLabel: string; value: number | null; scored: boolean;
  coverage: number | null; caps: CapView[]; undecidedReasons: UndecidedReasonView[];
  version: string; versionSupported: boolean; versionWarning: string | null;
};

// 结论块：大字、语气、数字、覆盖率、决定性项徽标，以及「未给分」到底为什么。
export function buildConclusion(payload: ScorePayload, core: ResolvedCore) {
  const {band, bandLabel, value, scored, caps, coverage} = core;
  // 把原因码劈成两堆：
  //   verdictReasons —— 后端 scoreWithholdsVerdict 真正会收分的那四条，只有未给分时才配
  //                     说「这份报告没有结论」；
  //   advisoryReasons —— 其余说明（目前是 field_set_no_environment）。已给分时它是附注，
  //                      未给分时它也不是停分原因，必须单独说，不能混进「没有结论」清单。
  const blockingReasons = core.undecidedReasons.filter(reason => gateBlocked([reason]));
  const verdictReasons = scored ? [] : blockingReasons;
  // 环境缺口在已给分时走独立附注（environmentNote），不再重复列成一条原因；
  // 其余非闸门原因（含后端将来新增的码）照实列出，不猜它是不是闸门。
  const advisoryReasons = scored
    ? core.undecidedReasons.filter(reason => reason.code !== 'field_set_no_environment')
    : core.undecidedReasons.filter(reason => !gateBlocked([reason]));
  const hasEnvironmentGap = core.undecidedReasons.some(
    reason => reason.code === 'field_set_no_environment');
  return {
    scored,
    band,
    bandLabel,
    // 大字跟 band 走，不跟 scored 走：band=D、value=null 的报告（决定性项命中但覆盖率不够
    // 出版分数）确实有结论，只是没有数字；判 scored 会把后端已给的 D 抹成「数据不足」。
    headline: band === '?' ? unscoredHeadline : bandLabel,
    // 版本不认识就不上色：颜色是「按当前阈值它属于哪一档」的判断，阈值可能已经变了。
    tone: core.versionSupported ? bandTones[band] : bandTones['?'],
    score: scored ? value : null,
    scoreText: scored ? String(value) : null,
    scoreQualifier: scored ? scoreQualifier : null,
    coverageText: percent(coverage) ?? '未记录',
    coverageLabel: typeof payload.coverageLabel === 'string' ? payload.coverageLabel : '',
    // 契约（定死）：decisive 不是独立信号，它是「caps 非空」的派生布尔。前端一律取并集
    // （caps 优先）：decisive:false 但 caps 非空 → 后端自相矛盾，这里仍按决定性项渲染。
    decisive: payload.decisive === true || caps.length > 0,
    caps,
    hasCaps: caps.length > 0,
    capHeading: capHeadingOf(caps, band),
    capNotice: capNoticeOf(caps, band),
    capExplanation,
    warnings: caps.map(cap => cap.code).filter(Boolean),
    // 未给分的说明分两种：字段集过期（缺通道）不能用「读到的数据不够」来解释；
    // 反过来，覆盖率/权重/声明盲也不能被说成「缺少判定需要的那条通道」。
    note: scored ? null : (fieldSetTooOld(core.undecidedReasons) ? unscoredGateNote : unscoredNote),
    // 原因块按「是否真的决定结论」拆开渲染：verdictReasons 才进「为什么没有结论」，
    // advisoryReasons 进附注。已给分时 verdictReasons 恒为空——任何地方都不出现「没有结论」。
    verdictReasons,
    advisoryReasons,
    advisoryReasonsLead: scored ? advisoryReasonsLeadScored : advisoryReasonsLeadUnscored,
    // 已给分 + 环境通道不完整：只留一句「这会影响哪些判断」的附注。
    environmentNote: scored && hasEnvironmentGap ? environmentIncompleteNote : null,
    version: core.version,
    versionSupported: core.versionSupported,
    versionWarning: core.versionWarning,
  };
}

// 这份报告的扣分账本里有没有 MODEL_CODENAME_CONFLICT。后端对同一对键会同时发缺口与
// 扣分，缺口那条要据此补一句「同屏的扣分项可能已就此扣分」，否则读者会以为这是两条
// 互相独立的发现。code 与 label 两种写法都认：code 是后端常量，label 是它给的中文键。
const hasModelCodenameConflictDeduction = (payload: ScorePayload): boolean =>
  list<ScoreAxis>(payload.axes).some(axis =>
    list<Deduction>(axis.deductions).some(deduction => {
      const code = typeof deduction.code === 'string' ? deduction.code.toUpperCase() : '';
      const label = typeof deduction.label === 'string' ? deduction.label.toLowerCase() : '';
      return code === 'MODEL_CODENAME_CONFLICT' || label === 'model_codename_conflict';
    }));

// 证据块：轴与账本、判断缺口、可判定性原因、证据层级、认证状态、真伪轴。
export function buildEvidence(payload: ScorePayload, core: ResolvedCore) {
  const {axes, ledger} = buildAxes(payload.axes, core.scored);
  const tier = buildEvidenceTier(payload);
  const attestation = buildAttestation(payload);
  return {
    axes,
    ledger,
    undetermined: buildUndetermined(payload.undetermined, hasModelCodenameConflictDeduction(payload)),
    undeterminedLead,
    undeterminedNote,
    undecidedReasons: core.undecidedReasons,
    // 已给分时连视图里都不留「没有结论」这句话：面板本来就不渲染原因块，
    // 但数据层也必须是自洽的，免得将来有人把它读到别处去。
    undecidedReasonsLead: core.scored ? advisoryReasonsLeadScored : undecidedReasonsLead,
    // 证据层级与认证状态：旧报告没有这些字段，has* 为 false，界面不得显示任何结论——
    // 「没记录」和「记录为仅自述」是两件事，把前者渲染成后者就是「未知被渲染成干净」。
    evidenceTier: tier.tier,
    evidenceTierLabel: tier.label,
    hasEvidenceTier: tier.has,
    evidenceTierNote: tier.note,
    attestationState: attestation.state,
    hasAttestationState: attestation.has,
    attestationStateText: attestation.text,
    // 真伪轴。字段缺失 → null（不是 consistent）：/9 及更早的后端没做过这次比对，替它补
    // 一个「未见矛盾」就是替设备补一句我们没做过的断言。
    authenticity: payload.authenticity && typeof payload.authenticity === 'object'
      ? buildAuthenticityView(payload.authenticity)
      : null,
  };
}
