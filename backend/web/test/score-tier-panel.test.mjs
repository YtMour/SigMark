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
  version: 'sigmark-score/10', value: 72, band: 'C', bandLabel: '可疑',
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
  // /7 起这句话必须说「验签通过」，不能再挂着「尚未校验」的旧免责。
  assert(html.includes('服务端验签通过'), 'the ATTESTED note is missing or still says it was not verified');
  assert.equal(html.includes('尚未在服务端校验签名链'), false, 'the stale disclaimer is still on screen');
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
  // 认证状态行也不能凭空出现：旧报告没有 attestationState。
  assert.equal(old.includes('data-attestation-state'), false);
});

// ===== /7：后端说明优先 + 认证四态上屏 =====
//
// 以前 ATTESTED 是拿设备自己写的一句话做子串匹配判出来的，所以界面只能给一句笼统的
// 「含硬件签名证据」。现在后端会说明「提交了什么、验签过没过、卡在哪个阶段」，
// 界面要把它显示出来，而不是继续用本地静态表编。

test('the backend note is printed instead of the local table sentence', t => {
  const note = '提交了认证证书链，但验签失败（chain[0]: signature mismatch，失败阶段 chain[0]）。';
  const html = render('ScorePanel', {score: report({
    evidenceTier: 'PARTIALLY_ATTESTED', evidenceTierLabel: '含不可伪造渠道，但未验签',
    evidenceTierNote: note, attestationState: 'REJECTED',
  })});
  if (html === null) { t.skip('render harness unavailable'); return; }

  assert(html.includes(note), 'the backend reason was not rendered');
  // 静态表的通用句子不能再顶上去：读者需要的是这一份为什么被拒。
  assert.equal(html.includes('伪造它比改属性贵'), false, 'the local fallback overrode the backend note');
  // 失败阶段是运维排查的入口，不能被截断。
  assert(html.includes('chain[0]'));
});

test('NOT_SUBMITTED and REJECTED read differently on screen', t => {
  const notSubmitted = render('ScorePanel', {score: report({
    evidenceTier: 'SELF_REPORTED', evidenceTierLabel: '仅设备自述', attestationState: 'NOT_SUBMITTED',
  })});
  const rejected = render('ScorePanel', {score: report({
    evidenceTier: 'SELF_REPORTED', evidenceTierLabel: '仅设备自述', attestationState: 'REJECTED',
  })});
  if (notSubmitted === null || rejected === null) { t.skip('render harness unavailable'); return; }

  assert.equal(attr(notSubmitted, 'attestation-state'), 'NOT_SUBMITTED');
  assert.equal(attr(rejected, 'attestation-state'), 'REJECTED');
  // 「没提交链」要去补采集，「提交了但验签失败」要去查被拒原因——两种修法，两句话。
  assert(notSubmitted.includes('本次未提交可验签的证书链'));
  assert(rejected.includes('提交了证书链，但验签没通过'));
  assert.equal(notSubmitted.includes('提交了证书链，但验签没通过'), false);
  assert.equal(rejected.includes('本次未提交可验签的证书链'), false);
});

test('a tier drop from ATTESTED to SELF_REPORTED is not framed as the device getting worse', t => {
  // 实测过的真实变化：be09b564 与 c2bee523 从 ATTESTED 掉到 SELF_REPORTED。
  // 那是「以前那个 ATTESTED 是假的」被修正，不是设备变差。界面不得出现升降措辞。
  const now = render('ScorePanel', {score: report({
    evidenceTier: 'SELF_REPORTED', evidenceTierLabel: '仅设备自述', attestationState: 'NOT_SUBMITTED',
  })});
  const before = render('ScorePanel', {score: report({
    evidenceTier: 'ATTESTED', evidenceTierLabel: '含硬件签名证据', attestationState: 'VERIFIED',
  })});
  if (now === null || before === null) { t.skip('render harness unavailable'); return; }

  for (const [name, html] of [['now', now], ['before', before]]) {
    for (const word of ['变差', '下降', '退化', '更差', '降低了']) {
      assert.equal(html.includes(word), false, name + ' uses the word ' + word);
    }
    // 反过来必须明说：变的是证据查到了哪一步，不是设备好坏。
    assert(html.includes('不是设备变好或变坏'), name + ' does not defuse the drop reading');
  }
  // 两份报告除了这一块，结论部分必须一致——降档不动 band 和分数。
  assert.equal(attr(now, 'score-band'), attr(before, 'score-band'));
  assert.equal(attr(now, 'tone'), attr(before, 'tone'));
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
  assert(html.includes('没通过验签'));
});
