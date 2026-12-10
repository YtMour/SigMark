// 设备安全打分的**主入口**：把后端 score JSON 归一成「渲染需要什么」。
// 纯函数、无 React、无 DOM，node:test 直接 import 这个 .ts 跑断言（不连后端）。
// 契约：GET /api/admin/reports/{id}/device-profile 顶层新增 score（version=sigmark-score/10）。
//
// ## 为什么这个文件只剩这么点
// 原来 652 行、52 个函数，同时管词表、格式化、轴/缺口/扣分/cap 的组装、真伪轴，以及
// 「大字与语气」这个真正的结论——每加一条规则都落在同一个文件里，改词表的人和改判定的
// 人撞同一段 diff。现在按职责分开（各层取捨见各自文件头）：
//   词表/常量 → score-view-labels.ts、score-view-version.ts（认不出就不上色）
//   数值收窄  → score-view-format.ts      分区组装 → score-view-sections.ts
//   真伪轴    → score-view-authenticity.ts（三态语义自包含，不得折进 band）
// 类型层单独放 score-view-types.ts，避免实现文件之间互相反向依赖。
// 这里只剩三件事：版本协商的结果、band 决定的 bandLabel、把两块拼成 ScoreView。
//
// ## 公开 API 一个字都没变
// 下面的 re-export 给 main.tsx / score-panel.tsx / device-profile.tsx 与四个测试文件用：
// 拆分是内部重构，调用方不该被拖进来一起改。

export type {
  Band, Deduction, ScoreAxis, ScoreCap, ScoreUndetermined,
  AuthenticityPairPayload, AuthenticityPayload, ScorePayload,
  DeductionView, LedgerRow, AxisView, CapView, UndeterminedView, UndecidedReasonView,
  AuthenticityState, AuthenticityPairState, AuthenticityEvidenceView, AuthenticityView, ScoreView,
} from './score-view-types';
export {
  bandLabels, bandTones, bandOrder, coverageFloor, scoreQualifier,
  unscoredHeadline, unscoredNote, unscoredGateNote, capExplanation,
  advisoryReasonsLeadScored, advisoryReasonsLeadUnscored, environmentIncompleteNote,
  modelCodenameConflictBesideGap,
  undeterminedLead, undeterminedNote, undecidedReasonLabels, undecidedReasonsLead,
  undecidedReasonText, evidenceTierNotes, attestationStateLabels, reasonLabelOf,
  authenticityStateLabels, authenticityPairStateLabels,
} from './score-view-labels.ts';
export {scoreVersion, versionMismatchNote} from './score-view-version.ts';
export {authenticityLabel, authenticityNote} from './score-view-authenticity.ts';
// 闸门词表也属于公开契约：测试与调用方都该从主入口拿，避免第二份清单。
export {gateBlocked, verdictWithholdingReasonCodes} from './score-view-sections.ts';

import {bandLabels} from './score-view-labels.ts';
import {bandOf, finite} from './score-view-format.ts';
import {scoreVersion, versionMismatchNote} from './score-view-version.ts';
import {buildCaps, buildConclusion, buildEvidence, buildUndecidedReasons,
  type ResolvedCore} from './score-view-sections.ts';
import type {ScorePayload, ScoreView} from './score-view-types';

// 无 score 字段（旧报告）→ null，调用方整块缺省，不渲染空壳。
export function scoreView(payload: ScorePayload | null | undefined): ScoreView | null {
  if (!payload || typeof payload !== 'object') return null;
  const version = typeof payload.version === 'string' ? payload.version.trim() : '';
  const versionSupported = version === scoreVersion;
  const band = bandOf(payload.band);
  const value = finite(payload.value);
  // band=="?" 或 value 不是数字 → 未给分，把「读不到」渲染成 0 或 100 是致命错误。
  // 契约（定死）：band=="?" 时后端把 axes[].score 置 JSON null，但 axes[].coverage 照实给数字
  // ——coverage 是「这一轴读到了多少」，跟「给不给分」正交，低覆盖恰恰是没给分的原因。
  const scored = band !== '?' && value !== null;
  const core: ResolvedCore = {
    band,
    // 后端给了 bandLabel 且已给分就用它（后端可能比前端更懂这一档怎么说）；未给分时用本地表，
    // 因为那时大字不是等级而是「判定不足」，标签不能替它下结论。
    bandLabel: scored
      ? ((typeof payload.bandLabel === 'string' && payload.bandLabel.trim()) || bandLabels[band])
      : bandLabels[band],
    value,
    scored,
    coverage: finite(payload.coverage),
    caps: buildCaps(payload.caps),
    // 顺序照后端给的原样，不在这里重排：两份同样的报告必须给出同样的原因序列，
    // 排序属于后端契约（见 score.go 的 undecided 注释）。
    undecidedReasons: buildUndecidedReasons(payload.undecidedReasons),
    version: version || '（未标注版本）',
    versionSupported,
    versionWarning: versionSupported ? null : versionMismatchNote(version || '（未标注版本）'),
  };
  return {...buildConclusion(payload, core), ...buildEvidence(payload, core)};
}
