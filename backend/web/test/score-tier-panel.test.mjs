import assert from 'node:assert/strict';
import {test} from 'node:test';
import {render} from './render-panel.mjs';

// 证据层级（evidenceTier）在控制台的渲染。
//
// 这一层回答的问题和 band 不同：band 说「这台设备有多可疑」，tier 说「这些结论里有多少
// 是设备自己编不出来的东西」。两者正交，所以面板必须并排显示、互不染色。
//
// 四条契约，每条一个用例：
//   1. 旧报告没有这个字段 → 整块不渲染。「没记录」不等于「仅设备自述」。
//   2. 有字段 → 显示后端给的 label + 我们写的 note，原样，不改写。
//   3. tier 不得影响 tone / band / 分数。
//   4. 不认识的 tier → label 原样显示（后端给的），note 留空，不编解释。

// 一份「已给分」的报告，tier 由参数注入；其余字段固定，好让 tone 的差异只能来自 tier。
const report = (extra = {}) => ({
  version: 'sigmark-score/6', value: 72, band: 'C', bandLabel: '可疑',
  coverage: 0.9, coverageLabel: '大部分可判', decisive: false,
  axes: [{
    code: 'declaration', label: '声明一致性', weight: 40, score: 72, coverage: 0.9, deductions: [],
  }],
  caps: [], undetermined: [],
  ...extra,
});

const tierReport = (tier, label) => report({evidenceTier: tier, evidenceTierLabel: label});

// 从渲染结果里取一个属性值；取不到就返回 null，让断言直接说清楚缺了什么。
const attr = (html, name) => (html.match(new RegExp('data-' + name + '="([^"]*)"')) ?? [])[1] ?? null;

test('a report captured before evidenceTier existed renders no tier text at all', t => {
  const html = render('ScorePanel', {score: report()});
  if (html === null) { t.skip('render harness unavailable'); return; }

  // 面板本身画出来了 —— 否则「没有 tier 文案」是因为整块没渲染，断言就是空的。
  assert(html.includes('设备安全打分'), 'the panel did not render at all');
  assert.equal(attr(html, 'score-band'), 'C');

  // 一条都不能有：包裹元素、标签文字、以及任何一层的说明。
  assert.equal(html.includes('data-evidence-tier'), false, 'an old report grew a tier block');
  assert.equal(html.includes('证据层级'), false, 'an old report claimed an evidence tier');
  assert.equal(html.includes('仅设备自述'), false, 'absence was rendered as SELF_REPORTED');
  assert.equal(html.includes('含硬件签名证据'), false, 'absence was rendered as ATTESTED');
  assert.equal(html.includes('含不可伪造渠道'), false, 'absence was rendered as PARTIALLY_ATTESTED');
});

test('ATTESTED renders the label and the note that explains what it covers', t => {
  const html = render('ScorePanel', {score: tierReport('ATTESTED', '含硬件签名证据')});
  if (html === null) { t.skip('render harness unavailable'); return; }

  assert.equal(attr(html, 'evidence-tier'), 'ATTESTED');
  assert(html.includes('证据层级 · 含硬件签名证据'), 'the tier label is missing');
  // note 来自 score-view.ts 的 evidenceTierNotes，面板不得自己另写一套解释。
  assert(html.includes('由 Google 硬件认证根签发的证书链'), 'the ATTESTED note is missing');
  // 面板补的那句话必须说清正交性，否则读者会把层级当成第二个等级。
  assert(html.includes('不改上面的等级和颜色'), 'the orthogonality sentence is missing');
});

test('SELF_REPORTED is stated only when the backend actually sent it', t => {
  const html = render('ScorePanel', {score: tierReport('SELF_REPORTED', '仅设备自述')});
  if (html === null) { t.skip('render harness unavailable'); return; }

  assert.equal(attr(html, 'evidence-tier'), 'SELF_REPORTED');
  assert(html.includes('证据层级 · 仅设备自述'));
  assert(html.includes('本报告的结论全部来自设备自己声明的值'));

  // 同一个 tier 字符串在旧报告上是「不显示」—— 这个区别就是契约 1 的全部意义。
  const old = render('ScorePanel', {score: report()});
  if (old === null) return;
  assert.equal(old.includes('仅设备自述'), false);
});

test('the evidence tier never alters tone, band, score or the card class list', t => {
  const reports = {
    absent: report(),
    self: tierReport('SELF_REPORTED', '仅设备自述'),
    partial: tierReport('PARTIALLY_ATTESTED', '含不可伪造渠道，但未验签'),
    attested: tierReport('ATTESTED', '含硬件签名证据'),
    unknownTier: tierReport('HSM_QUOTED', '硬件安全模块'),
  };
  const rendered = {};
  for (const [name, score] of Object.entries(reports)) {
    const html = render('ScorePanel', {score});
    if (html === null) { t.skip('render harness unavailable'); return; }
    rendered[name] = html;
  }

  // tone / band / 分数 / 根节点 class 四样都必须一模一样：tier 只增加信息，不改结论。
  for (const [name, html] of Object.entries(rendered)) {
    assert.equal(attr(html, 'tone'), 'suspect', name + ' changed the card tone');
    assert.equal(attr(html, 'score-band'), 'C', name + ' changed the band');
    assert.equal(attr(html, 'score-scored'), 'true', name + ' changed whether the report is scored');
    assert(html.includes('<b>72</b>'), name + ' changed the score figure');
  }
  const rootClass = html => (html.match(/<section class="([^"]*)"/) ?? [])[1];
  for (const [name, html] of Object.entries(rendered)) {
    assert.equal(rootClass(html), rootClass(rendered.absent), name + ' changed the card class list');
  }

  // 断言不能是空转：同一个 tone 是因为 band 没变，不是因为属性根本没渲染。
  const d = render('ScorePanel', {score: report({band: 'D', bandLabel: '高度可疑', value: 20})});
  if (d === null) return;
  assert.equal(attr(d, 'tone'), 'high', 'band D did not change the tone — the tone check is vacuous');
  // 决定性项也只由 caps 决定，tier 不该碰它。
  assert.equal(attr(d, 'score-caps'), null);
});

test('an unrecognised tier keeps the backend label and invents no explanation', t => {
  const html = render('ScorePanel', {score: tierReport('HSM_QUOTED', '硬件安全模块')});
  if (html === null) { t.skip('render harness unavailable'); return; }

  assert.equal(attr(html, 'evidence-tier'), 'HSM_QUOTED');
  assert(html.includes('证据层级 · 硬件安全模块'), 'a known-to-the-backend label was dropped');
  // 我们不为这一档编说明：任何一档已知 note 都不该出现。
  assert.equal(html.includes('本报告含'), false, 'an explanation was invented for an unknown tier');
  assert.equal(html.includes('本报告的结论全部来自'), false, 'an explanation was invented for an unknown tier');
});

test('a tier without a label falls back to the raw code instead of an empty heading', t => {
  const html = render('ScorePanel', {score: tierReport('PARTIALLY_ATTESTED', '')});
  if (html === null) { t.skip('render harness unavailable'); return; }

  // 后端理论上总会发 label；万一没发，宁可显示代码，也不要留一个空标题。
  assert(html.includes('证据层级 · PARTIALLY_ATTESTED'), 'an empty label produced an empty heading');
  // 已知档位的 note 仍然要显示 —— 缺 label 不等于缺信息。
  assert(html.includes('未通过签名校验'));
});
