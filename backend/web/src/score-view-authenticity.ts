// **真伪轴**（后端 authenticity，/10）：把后端那根轴的结论归一成渲染需要的样子。
//
// 为什么单独成文件：这一块从文案到组装都是自包含的——三态语义、逐对证据、缺什么所以判不了，
// 全都只服务这一个字段；而且它和 band 的关系是一条硬约束（不得互相折算），
// 单独摆在一起才看得见那条约束。
//
// 三条规则，每一条都是为了避免一种误读：
//
//   1. contradictory 是**结论**，不是「分低的原因」。它说的是「声明指向 A，实测指向 B」，
//      可以逐对复核；扣分是另一回事。
//   2. unknown 是**缺数据**，不是「没问题」。把「没判」写成「一致」，就是本仓库从
//      `?` 被读成「干净」以来反复出错的那个方向，所以这句里必须有「未知不是一致」。
//   3. consistent 是**安静**的：它是默认状态，做成大标签会被读成「已证明是真机」。
//      结论仍可查（详情里有逐对证据），只是不抢注意力。
//
// 判据在后端（authenticity.go）：前端连「什么算矛盾」都不知道，也就不可能给出第二套答案。

import {authenticityPairStateLabels, authenticityStateLabels} from './score-view-labels.ts';
import {list} from './score-view-format.ts';
import type {
  AuthenticityEvidenceView,
  AuthenticityPairPayload,
  AuthenticityPairState,
  AuthenticityPayload,
  AuthenticityState,
  AuthenticityView,
} from './score-view-types';

// 不认识的 state 一律按 unknown 处理，不猜、不沿用上一版的含义。
export const authenticityStateOf = (raw: unknown): AuthenticityState => {
  const text = typeof raw === 'string' ? raw.trim().toLowerCase() : '';
  if (text === 'consistent' || text === 'contradictory' || text === 'unknown') return text;
  return 'unknown';
};

export const authenticityPairStateOf = (raw: unknown): AuthenticityPairState => {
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

// buildAuthenticityView 只把后端的结论归一成渲染需要的东西，不重新判定任何一对。
export function buildAuthenticityView(payload: AuthenticityPayload): AuthenticityView {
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
