import assert from 'node:assert/strict';
import {test} from 'node:test';
import {
  authenticityLabel, authenticityNote, authenticityPairStateLabels, authenticityStateLabels,
  bandTones, scoreView,
} from '../src/score-view.ts';
import {render} from './render-panel.mjs';

// 真伪轴（authenticity，后端 sigmark-score/10）在前端的契约。
//
// 这条轴和 band 并列，回答的是另一个问题：band 说「有多可疑」，它说「声明与实测是不是
// 同一件事」。三个状态不是三档严重度，而是三种**处置**：
//   contradictory → 结论级发现，要查设备（面板给醒目块，role=alert）
//   unknown       → 缺登记值或读数，要补数据（面板中性显示，并点名缺什么）
//   consistent    → 能判的都一致，**不刷存在感**（收在详情里，不做大标签）
// 外加一条：旧报告没有这个字段 → 整块不渲染，绝不默认成 consistent。
//
// 每条契约一个用例，另加纯函数与「不影响 band」两条。

// 一份已给分的报告，authenticity 由参数注入；其余字段固定，好让差异只能来自这条轴。
const report = (authenticity) => ({
  version: 'sigmark-score/10', value: 62, band: 'C', bandLabel: '可疑',
  coverage: 0.73, coverageLabel: '部分可判', decisive: false,
  axes: [{code: 'declaration', label: '声明一致性', weight: 40, score: 52, coverage: 0.9, deductions: []}],
  caps: [], undetermined: [],
  ...(authenticity === undefined ? {} : {authenticity}),
});

const evidence = [
  {pair: 'system.socModel/system.board ↔ cpu.cpuParts', state: 'conflict',
    detail: '实测核集 0xd05+0xd0b+0xd44 含有 sm8550 登记核集里没有的 0xd05'},
  {pair: 'declared.soc ↔ cpu.cpuCapacity', state: 'conflict',
    detail: '实测算力权重 160/498/1024 等于另一颗已登记 SoC gs101（Tensor G1）的登记值'},
  {pair: 'declared.soc ↔ runtime.glesRenderer', state: 'agree',
    detail: '渲染器「Adreno (TM) 740」落在 sm8550 登记的 GPU 族 adreno 里'},
  {pair: 'system.model/system.device ↔ cpu.cpuParts', state: 'unknown',
    detail: '声明值 system.model=SM-S911B 不是登记表里的 SoC 名'},
];

const attr = (html, name) => (html.match(new RegExp('data-' + name + '="([^"]*)"')) ?? [])[1] ?? null;

// 契约 1：contradictory 是结论，不是「分低的原因」。它必须醒目，且必须说清「不参与 band」。
test('contradictory renders as a conclusion-level warning, not as a colouring hint', t => {
  const view = scoreView(report({
    state: 'contradictory',
    evidence,
    note: '声明与实测在 2 对判据上指向不同的事实；这条轴是附加结论，没有参与 band 与 value 的计算。',
  }));
  assert.equal(view.authenticity.state, 'contradictory');
  assert.equal(view.authenticity.label, authenticityStateLabels.contradictory);
  assert.equal(view.authenticity.tone, 'error', 'contradictory 必须是 error 语气');
  assert.equal(view.authenticity.showBadge, true);
  assert.equal(view.authenticity.conflicts, 2);
  assert.equal(view.authenticity.agreements, 1);
  assert.equal(view.authenticity.undecided, 1);
  // 后端那句优先：只有它知道这份报告里哪几对真的判过。
  assert.ok(view.authenticity.note.includes('没有参与 band 与 value 的计算'));
  // 逐对证据原样保留，pair 名是 wire 契约，前端不许改写。
  assert.equal(view.authenticity.evidence[0].pair, evidence[0].pair);
  assert.equal(view.authenticity.evidence[0].stateLabel, '矛盾');

  // 这条轴不许顺手改了 band / 分数 / 颜料：它与 band 正交。
  assert.equal(view.band, 'C');
  assert.equal(view.score, 62);
  assert.equal(view.tone, bandTones.C);

  const html = render('ScorePanel', {score: report({
    state: 'contradictory', evidence, note: '声明与实测在 2 对判据上指向不同的事实；这条轴是附加结论，没有参与 band 与 value 的计算。',
  })});
  if (html === null) { t.skip('render harness unavailable'); return; }
  assert.equal(attr(html, 'authenticity-state'), 'contradictory');
  assert(html.includes('真伪轴 · 声明与实测矛盾'), 'the axis label is missing from the panel');
  assert(html.includes('逐对证据'), 'the per-pair evidence must be reachable');
  assert(html.includes('role="alert"'), 'a contradiction is a finding and must not be silent');
});

// 契约 2：unknown 是缺数据，不是「没问题」。面板必须点名缺什么，而不是只给一句结论。
test('unknown names what is missing instead of reading as "no problem found"', t => {
  const view = scoreView(report({
    state: 'unknown',
    evidence: [
      {pair: 'declared.soc ↔ cpu.cpuCapacity', state: 'unknown', detail: 'cpu.cpuCapacity 未读到（采样时未取得读数）'},
      {pair: 'system.device ↔ environment.overlayDeviceCodename', state: 'unknown',
        detail: '字段集 25 没有环境通道（system.bootQemu 自字段集 26 起才有），本对跳过未判'},
    ],
  }));
  assert.equal(view.authenticity.state, 'unknown');
  assert.equal(view.authenticity.tone, 'neutral');
  assert.equal(view.authenticity.showBadge, true);
  assert.equal(view.authenticity.missing.length, 2);
  assert.ok(view.authenticity.missing[0].startsWith('declared.soc ↔ cpu.cpuCapacity：'));
  // 后端没给 note 时，纯函数兜底也必须说「未知不是一致」（不许留一句空的结论）。
  assert.ok(view.authenticity.note.includes('未知不是一致'));

  const html = render('ScorePanel', {score: report({state: 'unknown', evidence: [
    {pair: 'declared.soc ↔ cpu.cpuCapacity', state: 'unknown', detail: 'cpu.cpuCapacity 未读到（采样时未取得读数）'},
  ]})});
  if (html === null) { t.skip('render harness unavailable'); return; }
  assert.equal(attr(html, 'authenticity-state'), 'unknown');
  assert(html.includes('真伪轴 · 真伪未知'));
  assert(html.includes('cpu.cpuCapacity'), 'the missing channel must be named');
  assert(html.includes('未判的对不是「没问题」'), 'the panel must refuse to read unknown as clean');
});

// 契约 3：consistent 不刷存在感。结论仍可查（详情里有逐对证据），但不做醒目块、不当大字。
test('consistent stays quiet: a details line, no badge, no headline', t => {
  const view = scoreView(report({
    state: 'consistent',
    evidence: [
      {pair: 'system.model ↔ system.propertyModel', state: 'agree', detail: 'system.model=MI 8 与 system.propertyModel=MI 8 一致'},
      {pair: 'declared.soc ↔ memory.cmaTotal', state: 'unknown', detail: 'sdm845 的登记表没有 CMA 基准'},
    ],
  }));
  assert.equal(view.authenticity.state, 'consistent');
  assert.equal(view.authenticity.tone, 'quiet');
  assert.equal(view.authenticity.showBadge, false, '一致是默认状态，不该做成大标签');
  assert.ok(view.authenticity.note.includes('不等于证明是真机'), '一致不是「已证明是真机」');

  const html = render('ScorePanel', {score: report({state: 'consistent', evidence: [
    {pair: 'system.model ↔ system.propertyModel', state: 'agree', detail: 'system.model=MI 8 与 system.propertyModel=MI 8 一致'},
  ]})});
  if (html === null) { t.skip('render harness unavailable'); return; }
  assert.equal(attr(html, 'authenticity-state'), 'consistent');
  assert(html.includes('<details'), 'the evidence must stay reachable in a details block');
  assert.equal(html.includes('<h3>真伪轴'), false, '一致不许出现大标题');
  assert.equal(html.includes('role="alert"'), false, '一致不是警告');
});

// 契约 4：缺字段 = 没做过这次比对。旧报告（/9 及更早）不许被补一个 consistent。
test('a report without the field renders no axis at all', t => {
  const view = scoreView(report(undefined));
  assert.equal(view.authenticity, null, '缺少 authenticity 字段时必须留空，不许补默认值');
  const html = render('ScorePanel', {score: report(undefined)});
  if (html === null) { t.skip('render harness unavailable'); return; }
  assert.equal(html.includes('data-authenticity-state'), false, 'an old report grew an authenticity block');
  assert.equal(html.includes('真伪轴'), false, 'an old report claimed a judgement nobody made');
});

// 纯函数：三态 + 不认识的值。不认识的 state 一律按 unknown，不猜、也不沿用上一版含义。
test('authenticityLabel/authenticityNote are pure and never invent a state', () => {
  assert.equal(authenticityLabel('consistent'), '声明与实测未见矛盾');
  assert.equal(authenticityLabel('contradictory'), '声明与实测矛盾');
  assert.equal(authenticityLabel('unknown'), '真伪未知');
  assert.equal(authenticityLabel('something-new'), '真伪未知', '不认识的 state 必须退到 unknown');
  assert.equal(authenticityPairStateLabels.agree, '一致');
  assert.equal(authenticityPairStateLabels.conflict, '矛盾');
  assert.equal(authenticityPairStateLabels.unknown, '未判');

  const unknown = authenticityNote('unknown', [
    {pair: 'declared.soc ↔ cpu.cpuCapacity', state: 'unknown', stateLabel: '未判', detail: ''},
  ]);
  assert.ok(unknown.includes('declared.soc ↔ cpu.cpuCapacity'), 'unknown 必须点名缺哪一对');
  assert.ok(unknown.includes('未知不是一致'));
  const conflict = authenticityNote('contradictory', [
    {pair: 'declared.soc ↔ memory.cmaTotal', state: 'conflict', stateLabel: '矛盾', detail: ''},
  ]);
  assert.ok(conflict.includes('declared.soc ↔ memory.cmaTotal'));
  assert.ok(conflict.includes('不参与 band 与 value 的计算'));
  const consistent = authenticityNote('consistent', [
    {pair: 'system.model ↔ system.propertyModel', state: 'agree', stateLabel: '一致', detail: ''},
  ]);
  assert.ok(consistent.includes('1 对'));
  assert.ok(consistent.includes('不等于证明是真机'));
});
