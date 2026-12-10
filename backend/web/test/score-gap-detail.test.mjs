import assert from 'node:assert/strict';
import {existsSync} from 'node:fs';
import {test} from 'node:test';
import {reasonLabelOf, scoreView} from '../src/score-view.ts';
import {render} from './render-panel.mjs';

// 缺口的 detail：后端已经会改口，前端不许还在说旧话。
//
// 背景：`scoreUndetermined.detail` 是后端给**同一条缺口**的改口说明。目前只有
// SOC_UNREGISTERED 会填——当同一份报告已经通过 FOREIGN_PROFILE 指认了某颗已登记 SoC 时，
// 「声明的 SoC 未登记，没有可对照的硬件基准」这句静态标签就不成立了（基准其实有，只是
// 不在声明名下面），后端于是补一句「实测画像匹配 gs101，所以不是无基准」。
//
// 三条契约 + 两条边界，各一个用例：
//   1. 有 detail → 缺口上屏的是后端原话，旧标签不再出现（且只影响它自己那条）；
//   2. 没有 detail（旧报告）→ 渲染必须与加 detail 之前**逐字节相同**；
//   3. detail 是空串 → 视同没有，回落旧标签，不留空段落。
//
// 第 2 条用的是改造前从真实渲染里抄下来的 markup（BASELINE 常量），不是「两边都跑新代码
// 比一比」——后者在回落被改坏时会一起变，等于没测。

// 一份能画出缺口块的最小报告；缺口由参数注入，其余字段固定。
const report = (undetermined) => ({
  version: 'sigmark-score/10', value: 72, band: 'C', bandLabel: '可疑',
  coverage: 0.9, coverageLabel: '大部分可判', decisive: false,
  axes: [{
    code: 'declaration', label: '声明一致性', weight: 40, score: 72, coverage: 0.9, deductions: [],
  }],
  caps: [], undetermined,
});

// 按后端 socUnregisteredDetail 的拼法构造的实例（前半句是声明的名字，后半句是改口）。
const DETAIL = 'system.socModel=gs101 不在登记表里；但实测画像匹配 Google Tensor（见 FOREIGN_PROFILE），'
  + '所以不是「无基准」，而是「声明名与实测画像不一致」';

// 改造前（detail 未接线）渲染出的缺口块，逐字节抄录。这是「老报告一字不差」的基线。
const BASELINE = '<section class="score-undetermined" aria-label="本次判断未覆盖的通道">'
  + '<h3>本次判断不覆盖的通道</h3>'
  + '<p>这些项没有进入本次判断，所以结论不覆盖它们。</p>'
  + '<ul><li><strong>声明一致性</strong>'
  + '<span class="score-undetermined-reason">声明的 SoC 未登记，没有可对照的硬件基准</span>'
  + '<span class="score-undetermined-keys"><code>system.socModel</code></span>'
  + '</li></ul>'
  + '<p class="muted">没进入判断不等于正常：这里列的是判断缺口，不是「已通过」。</p>'
  + '</section>';

const esbuildInstalled = () => existsSync(new URL('../node_modules/esbuild/package.json', import.meta.url));

const gapSection = html => {
  const start = html.indexOf('<section class="score-undetermined" aria-label="本次判断未覆盖的通道">');
  if (start < 0) return null;
  const end = html.indexOf('</section>', start);
  return html.slice(start, end + '</section>'.length);
};

const renderGap = async (undetermined, t) => {
  const html = await render('ScorePanel', {score: report(undetermined)});
  if (html === null) {
    // 只有缺 esbuild（devDependency 没装）才允许跳过。渲染器在的时候返回 null 意味着
    // 面板渲染崩了——那必须红，否则一条把缺口块渲染没了的回归会悄悄变成 skip。
    assert.ok(esbuildInstalled(), 'render harness unavailable: esbuild is not installed');
    assert.fail('ScorePanel failed to render: the gap block crashed');
  }
  return html;
};

test('scoreView keeps the backend detail instead of dropping it at the section layer', () => {
  const view = scoreView(report([
    {axis: 'declaration', keys: ['system.socModel'], reason: 'SOC_UNREGISTERED', detail: DETAIL},
    {axis: 'declaration', keys: ['cpu.cpuCapacity'], reason: 'UNAVAILABLE'},
  ]));
  // detail 原样保留：前端不做改写，也不把它塞进 reasonText（reason 码仍要能查词表）。
  assert.equal(view.undetermined[0].detail, DETAIL);
  assert.equal(view.undetermined[0].reason, 'SOC_UNREGISTERED');
  assert.equal(view.undetermined[0].reasonText, reasonLabelOf('SOC_UNREGISTERED'));
  // 旧报告没有这个字段 → 空串，不是 undefined，也不是编出来的一句话。
  assert.equal(view.undetermined[1].detail, '');
  assert.equal(view.undetermined[1].reasonText, reasonLabelOf('UNAVAILABLE'));
  // 静态标签不能被删：它是没有 detail 时的回落文案（上面那条已经在用它）。
  assert.equal(reasonLabelOf('SOC_UNREGISTERED'), '声明的 SoC 未登记，没有可对照的硬件基准');
});

test('a gap with a detail prints the backend sentence and drops the stale label', async t => {
  const html = await renderGap([
    {axis: 'declaration', keys: ['system.socModel'], reason: 'SOC_UNREGISTERED', detail: DETAIL},
  ], t);
  if (html === null) return;

  // 后端改的那句话必须上屏，而且就在缺口那一行里（不是别处碰巧出现）。
  assert.ok(html.includes(`<span class="score-undetermined-reason">${DETAIL}</span>`),
    'the backend detail was not rendered in the gap row');
  // 旧的那句断言「没有基准」必须消失：后面的事情已经证明基准是有的。
  assert.equal(html.includes('没有可对照的硬件基准'), false,
    'the stale "no baseline" sentence is still on screen beside the backend correction');
});

test('a detail only affects its own gap, not every gap in the list', async t => {
  const html = await renderGap([
    {axis: 'declaration', keys: ['system.socModel'], reason: 'SOC_UNREGISTERED', detail: DETAIL},
    {axis: 'declaration', keys: ['cpu.cpuCapacity'], reason: 'UNAVAILABLE'},
  ], t);
  if (html === null) return;

  assert.ok(html.includes(`<span class="score-undetermined-reason">${DETAIL}</span>`));
  // 第二条没有 detail：照旧用自己的静态标签，不能被上一条的 detail 覆盖。
  assert.ok(html.includes(`<span class="score-undetermined-reason">${reasonLabelOf('UNAVAILABLE')}</span>`),
    'a gap without a detail lost its own fallback label');
  assert.equal(html.includes('没有可对照的硬件基准'), false);
});

test('an old report without detail renders exactly the pre-detail markup, byte for byte', async t => {
  const html = await renderGap([
    {axis: 'declaration', keys: ['system.socModel'], reason: 'SOC_UNREGISTERED'},
  ], t);
  if (html === null) return;

  assert.equal(gapSection(html), BASELINE,
    'the no-detail fallback changed: old reports no longer render byte-identically');
});

test('an empty detail is treated as absent: fallback markup, no empty paragraph', async t => {
  const empty = await renderGap([
    {axis: 'declaration', keys: ['system.socModel'], reason: 'SOC_UNREGISTERED', detail: ''},
  ], t);
  if (empty === null) return;
  assert.equal(gapSection(empty), BASELINE, 'detail:"" did not fall back to the static label');
  assert.equal(empty.includes('score-undetermined-reason"></span>'), false, 'an empty span was rendered');

  // 只有空白也一样：屏上不能出现一段看起来「有 detail」的空白。
  const blank = await renderGap([
    {axis: 'declaration', keys: ['system.socModel'], reason: 'SOC_UNREGISTERED', detail: '  \n '},
  ], t);
  if (blank === null) return;
  assert.equal(gapSection(blank), BASELINE, 'a whitespace-only detail was treated as content');
});
