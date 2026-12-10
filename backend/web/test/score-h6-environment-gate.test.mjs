import {test} from 'node:test';
import assert from 'node:assert/strict';
import {
  environmentIncompleteNote, scoreView, unscoredGateNote, unscoredNote,
} from '../src/score-view.ts';
import {gateBlocked, verdictWithholdingReasonCodes} from '../src/score-view-sections.ts';
import {render} from './render-panel.mjs';

// H6：`field_set_no_environment` 不是「有没有结论」的闸门。
//
// 后端事实（score_assembly.go）：`scoreWithholdsVerdict` 只看字段集 < 24、覆盖不足、
// 权重全零、声明轴盲且无决定性项；`field_set_no_environment` 只是 fs<26 时追加的一句
// 「环境通道不完整」，**不会收分**。前端过去把它并进 gateBlocked，于是 fs=25 的
// A/100 报告会同时显示「一致 / 100」和「这份报告没有结论，原因如下」——两个互相矛盾
// 的结论出现在同一屏。
//
// 这个文件钉住两件事：
//   1. 已给分 + 只有环境缺口 → 任何地方都不出现「没有结论」；环境缺口只作为附注。
//   2. 未给分 + declaration_blind → 说「读到的数据不够」，不许说「缺通道」。
//
// 反证：把 gateBlocked 改回包含 field_set_no_environment，或用 gateBlocked 挑 note
// 文案，本文件的第 1、2 条断言都会变红。

// 已给分的形状照着 6954b0c9 这份真实报告：fs=25、A/100、只有环境缺口。
const scoredWithEnvironmentGap = () => ({
  version: 'sigmark-score/10', value: 100, band: 'A', bandLabel: '一致',
  coverage: 0.81, coverageLabel: '部分可判', decisive: false,
  axes: [
    {code: 'declaration', label: '声明一致性', weight: 40, score: 100, coverage: 1, deductions: []},
    {code: 'behavior', label: '行为风险', weight: 35, score: 100, coverage: 0.9, deductions: []},
    {code: 'usage', label: '使用真实性', weight: 25, score: 100, coverage: 0.7, deductions: []},
  ],
  caps: [],
  undetermined: [{axis: 'behavior', keys: ['system.bootQemu'], reason: 'field_set_no_environment'}],
  undecidedReasons: ['field_set_no_environment'],
});

const unscoredDeclarationBlind = () => ({
  ...scoredWithEnvironmentGap(),
  value: null, band: '?', bandLabel: '未知',
  axes: scoredWithEnvironmentGap().axes.map(axis => ({...axis, score: null})),
  undetermined: [],
  undecidedReasons: ['declaration_blind_and_undecisive'],
});

test('only the four backend verdict-withholding codes count as gates', () => {
  // 清单必须与 scoreWithholdsVerdict 一一对应。多一个（例如环境缺口）会把已给分的
  // 报告说成没有结论；少一个会把真正停分的报告说成「数据不足」以外的原因。
  assert.deepEqual([...verdictWithholdingReasonCodes].sort(), [
    'coverage_below_floor',
    'declaration_blind_and_undecisive',
    'field_set_too_old',
    'weights_all_zero',
  ].sort());
  assert.equal(gateBlocked([{code: 'field_set_no_environment'}]), false,
    '环境缺口不是闸门：后端不因它收分');
  for (const code of ['field_set_too_old', 'coverage_below_floor',
    'weights_all_zero', 'declaration_blind_and_undecisive']) {
    assert.equal(gateBlocked([{code}]), true, code + ' 是后端真正会收分的原因');
  }
});

test('a scored report with only the environment gap never says 没有结论', t => {
  const raw = scoredWithEnvironmentGap();
  const view = scoreView(raw);

  // 前置：这份样本必须真的是「已给分 + 只有环境缺口」，否则断言在测空气。
  assert.equal(view.scored, true);
  assert.equal(view.band, 'A');
  assert.equal(view.scoreText, '100');
  assert.deepEqual(view.undecidedReasons.map(reason => reason.code), ['field_set_no_environment']);
  assert.equal(view.note, null, '已给分的报告不该有未给分说明');

  // 环境缺口必须作为附注出现，而且要说清影响哪些判断（虚拟化/模拟环境）。
  assert.equal(view.environmentNote, environmentIncompleteNote);
  assert.match(view.environmentNote, /环境通道不完整/);
  assert.match(view.environmentNote, /虚拟化/);
  assert.equal(view.verdictReasons.length, 0, '已给分时 verdictReasons 必须为空');
  assert.equal(view.advisoryReasons.length, 0, '环境缺口走独立附注，不再重复列成原因');
  // 连视图数据里都不许留下「没有结论」：面板之外的人也可能读这份对象。
  assert.equal(JSON.stringify(view).includes('没有结论'), false,
    '已给分的视图数据里还带着「没有结论」');

  const html = render('ScorePanel', {score: raw});
  if (html === null) { t.skip('render harness unavailable'); return; }

  // 面板确实画出了结论（否则「没有结论」缺席只是因为整块没渲染）。
  assert.equal(html.includes('data-score-scored="true"'), true);
  assert.ok(html.includes('100'), '分数没有上屏');
  assert.ok(html.includes('环境通道不完整'), '环境附注没有上屏');
  assert.ok(html.includes('虚拟化'), '附注没有说明影响哪些判断');
  // 任何一个「没有结论」的句子都不许可出现在已给分的页面上。
  assert.equal(html.includes('没有结论'), false, '已给分的面板出现了「没有结论」');
  assert.equal(html.includes('判定不足'), false, '已给分的面板出现了「判定不足」');
  assert.equal(html.includes('data-undecided-reasons'), false,
    '已给分的面板长出了「为什么没有结论」块');
});

test('unscored + declaration_blind says 读到的数据不够, not 缺通道', t => {
  const raw = unscoredDeclarationBlind();
  const view = scoreView(raw);

  assert.equal(view.scored, false);
  // 停分原因只有声明轴盲：它不是「字段集里没有那条通道」，而是读了但证据不够。
  assert.equal(view.note, unscoredNote);
  assert.match(view.note, /读到的数据不够/);
  assert.equal(view.note.includes('缺少判定需要的那条通道'), false,
    'declaration_blind 被说成了缺通道');
  assert.notEqual(view.note, unscoredGateNote);
  assert.deepEqual(view.verdictReasons.map(reason => reason.code),
    ['declaration_blind_and_undecisive']);

  const html = render('ScorePanel', {score: raw});
  if (html === null) { t.skip('render harness unavailable'); return; }

  assert.ok(html.includes('读到的数据不够'), '面板没有说「读到的数据不够」');
  assert.equal(html.includes('缺少判定需要的那条通道'), false,
    '面板把 declaration_blind 说成缺通道');
  assert.equal(html.includes('缺通道'), false, '面板出现了「缺通道」');
  // 原因块仍然在，但它只列真正停分的那一条。
  assert.ok(html.includes('data-undecided-reason="declaration_blind_and_undecisive"'));
});

test('an unscored report does not use the environment gap to explain the stop', t => {
  // 未给分时环境缺口仍要诚实展示，但必须放在「不是停分原因」的附注里；
  // 它不能出现在「这份报告为什么没有结论」的原因清单里。
  const raw = {
    ...unscoredDeclarationBlind(),
    undetermined: [{axis: 'behavior', keys: ['system.bootQemu'], reason: 'field_set_no_environment'}],
    undecidedReasons: ['field_set_no_environment', 'declaration_blind_and_undecisive'],
  };
  const view = scoreView(raw);
  assert.equal(view.environmentNote, null, '未给分时不走「已给分附注」');
  assert.deepEqual(view.verdictReasons.map(reason => reason.code),
    ['declaration_blind_and_undecisive']);
  assert.deepEqual(view.advisoryReasons.map(reason => reason.code),
    ['field_set_no_environment']);
  assert.match(view.advisoryReasonsLead, /不是本次停分的原因/);
  // 真正的停分原因是 declaration_blind，不是环境缺口：整体说明必须说「读到的数据不够」。
  // 旧代码把 field_set_no_environment 算进闸门，这里会变成 unscoredGateNote（「缺通道」）。
  assert.equal(view.note, unscoredNote);
  assert.match(view.note, /读到的数据不够/);
  assert.equal(view.note.includes('缺少判定需要的那条通道'), false);

  const html = render('ScorePanel', {score: raw});
  if (html === null) { t.skip('render harness unavailable'); return; }
  assert.ok(html.includes('data-advisory-reason="field_set_no_environment"'),
    '环境缺口必须仍然可见');
  assert.ok(html.includes('但它们不是本次停分的原因'));
  assert.ok(html.includes('读到的数据不够'), '停分说明被环境缺口带偏了');
  assert.equal(html.includes('缺少判定需要的那条通道'), false,
    '环境缺口被当成了停分原因（旧行为）');
});
