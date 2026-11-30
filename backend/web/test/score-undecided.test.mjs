import {test} from 'node:test';
import assert from 'node:assert/strict';
import {
  undecidedReasonLabels,undecidedReasonText,undecidedReasonsLead,
  unscoredGateNote,unscoredHeadline,unscoredNote,scoreView,
} from '../src/score-view.ts';
import {render} from './render-panel.mjs';

// 可判定性原因（后端 sigmark-score 的 undecidedReasons）。
//
// `?` 过去在界面上只是一个问号，读者分不清三件完全不同的事：
//   1. 这份报告的字段集里没有那条通道（我们没看）——要换字段集重采；
//   2. 读了，但证据不够平均出一个数（读了但不够）——要补采集面；
//   3. 界面出错了。
// 后端现在把这三种收缩成一组原因码，这个文件钉住前端那一半：码必须翻成人话、
// 必须挂在等级旁边、旧报告不许被编一个理由。

// 一份「未给分」的最小报告，原因码由参数注入；其余字段固定，好让差异只能来自原因。
const payload = (extra = {}) => ({
  version: 'sigmark-score/10', value: null, band: '?', bandLabel: '未知',
  coverage: 0.67, coverageLabel: '部分可判', decisive: false,
  axes: [{code: 'declaration', label: '声明一致性', weight: 40, score: null, coverage: 0.8, deductions: []}],
  caps: [], undetermined: [], undecidedReasons: ['field_set_too_old'],
  ...extra,
});

// 后端枚举里的五个码，一个都不能少。写成字面量是有意的：后端新增一个码时，这条
// 断言必须红一次，逼人补文案，而不是让界面原样端一个 CODE_LIKE_THIS 给运维。
const CODES = [
  'field_set_too_old',
  'field_set_no_environment',
  'coverage_below_floor',
  'weights_all_zero',
  'declaration_blind_and_undecisive',
];

test('each undecided reason code becomes one distinct Chinese sentence', () => {
  assert.deepEqual(Object.keys(undecidedReasonLabels).sort(), [...CODES].sort());
  const texts = new Set();
  for (const code of CODES) {
    const text = undecidedReasonText(code);
    assert.ok(text && text.length > 8, code + ' 没有翻译成一句话');
    // 人话里不能再出现代码本身：那说明这张表只是把码抄了一遍。
    assert.equal(text.includes(code), false, code + ' 的文案里还带着代码');
    texts.add(text);
  }
  assert.equal(texts.size, CODES.length, '五个码的文案必须互不相同，否则等于没分族');
});

test('an unknown code passes through instead of being explained away', () => {
  // 与我们不认识的版本沟通时，猜含义比留白更危险——同 reasonLabels 的兜底约定。
  assert.equal(undecidedReasonText('SOMETHING_NEW'), 'SOMETHING_NEW');
  assert.equal(undecidedReasonText(''), '未记录原因');
});

test('a bare question mark becomes 判定不足 and keeps its reasons beside it', () => {
  const view = scoreView(payload());
  assert.equal(unscoredHeadline, '判定不足', '大字本身必须是一句判定，不是一个问号');
  assert.equal(view.scored, false);
  assert.equal(view.headline, unscoredHeadline);
  assert.equal(view.band, '?');
  // 原因必须进视图，而且是一条一条的，不是一句合计。
  assert.deepEqual(view.undecidedReasons.map(reason => reason.code), ['field_set_too_old']);
  assert.match(view.undecidedReasons[0].text, /字段集/);
  assert.equal(undecidedReasonsLead, '这份报告没有结论，原因如下：');
  // 未给分的说明必须区分「没读到足够的数据」和「字段集里没有那条通道」：
  // 前者的修法是补采集，后者是换字段集重采，混成一句会让运维白跑一趟。
  assert.equal(view.note, unscoredGateNote);
  assert.notEqual(unscoredGateNote, unscoredNote);
  assert.match(unscoredGateNote, /缺少判定需要的那条通道/);
  assert.equal(unscoredGateNote.includes('0 分'), true, '仍然要说清不等于 0 分');
});

test('the reason order is the backend contract and the client does not re-sort it', () => {
  // 顺序在 score.go 里定死（字段集 → 覆盖 → 权重 → 声明盲），前端重排会让同一份报告
  // 在不同版本的控制台上看起来像换了原因。
  const view = scoreView(payload({undecidedReasons: ['field_set_no_environment', 'coverage_below_floor']}));
  assert.deepEqual(view.undecidedReasons.map(reason => reason.code),
    ['field_set_no_environment', 'coverage_below_floor']);
});

test('an old report without the field gets no invented reason', () => {
  const legacy = scoreView({...payload(), undecidedReasons: undefined});
  assert.deepEqual(legacy.undecidedReasons, []);
  // 「没说为什么」和「理由是这些」是两件事：这里只能走老文案。
  assert.equal(legacy.note, unscoredNote);
  assert.equal(legacy.headline, unscoredHeadline);
  // 后端将来把一个我们不认识的码塞进来，也不能让整块崩掉或变成空字符串。
  const future = scoreView(payload({undecidedReasons: ['SOMETHING_NEW']}));
  assert.equal(future.undecidedReasons[0].text, 'SOMETHING_NEW');
});

test('an unrecognised band from a newer backend degrades instead of crashing', () => {
  // 旧客户端读新后端：band 多了个 'E'。不能抛，也不能把它当「已给分」。
  const view = scoreView({...payload(), band: 'E', bandLabel: '新的档', value: 12});
  assert.equal(view.band, '?');
  assert.equal(view.scored, false);
  assert.equal(view.headline, unscoredHeadline);
  // band 整个缺失同理（旧后端）。
  assert.equal(scoreView({...payload(), band: undefined}).headline, unscoredHeadline);
});

test('a decisive cap beside a withheld verdict is evidence, not a conclusion', () => {
  // 字段集闸门优先于 R5：cap 还在（它是证据），但等级是 ?，标题不能再说「已压到 D」，
  // 否则界面会一边写「判定不足」一边写「已直接压到 D」。
  const withheld = scoreView(payload({
    decisive: true, undecidedReasons: ['field_set_too_old'],
    caps: [{code: 'DECISIVE_VIRTUAL_BUILD', band: 'D', reason: '镜像自称模拟器'}],
  }));
  assert.equal(withheld.hasCaps, true, 'cap 不该被闸门删掉');
  assert.equal(withheld.capHeading, '决定性项命中，但本轮不出版等级');
  assert.equal(/压到 D/.test(withheld.capNotice), false, 'capNotice 不能声称已压到 D');
  // 一旦等级真的是 D，旧文案必须原样回来：这是既有契约，不是新分支。
  const decided = scoreView(payload({
    band: 'D', bandLabel: '高度可疑', value: 20, decisive: true, undecidedReasons: [],
    caps: [{code: 'DECISIVE_VIRTUAL_BUILD', band: 'D', reason: '镜像自称模拟器'}],
  }));
  assert.equal(decided.capHeading, '决定性项命中：等级已直接压到 D');
  assert.match(decided.capNotice, /不参与平均/);
});

test('the panel prints 判定不足 with every reason code beside it', t => {
  const html = render('ScorePanel', {score: payload({
    undecidedReasons: ['field_set_too_old', 'declaration_blind_and_undecisive'],
  })});
  if (html === null) { t.skip('render harness unavailable'); return; }

  // 大字：不再是问号。
  assert.ok(html.includes('判定不足'), '面板没有把 ? 渲染成判定不足');
  // 原因逐条上屏，并且带着代码（运维要能把它贴给后端去 grep）。
  assert.ok(html.includes('data-undecided-reasons="2"'), '原因块没有渲染或条数不对');
  assert.ok(html.includes('data-undecided-reason="field_set_too_old"'));
  assert.ok(html.includes('data-undecided-reason="declaration_blind_and_undecisive"'));
  assert.ok(html.includes('字段集过旧'), '原因码没有翻成人话就上屏了');
  assert.ok(html.includes('这份报告没有结论，原因如下：'));
  // cap 与原因并存时，标题说的是「证据」而不是「结论」。
  const capped = render('ScorePanel', {score: payload({
    decisive: true, caps: [{code: 'DECISIVE_VIRTUAL_BUILD', band: 'D', reason: '镜像自称模拟器'}],
  })});
  if (capped === null) return;
  assert.ok(capped.includes('决定性项命中，但本轮不出版等级'));
  assert.equal(capped.includes('决定性项命中：等级已直接压到 D'), false,
    '等级是 ? 时不许再声称已压到 D');
  // 旧报告：整块不渲染，而不是渲染一个空壳。
  const legacy = render('ScorePanel', {score: {...payload(), undecidedReasons: undefined}});
  if (legacy === null) return;
  assert.equal(legacy.includes('data-undecided-reasons'), false, '旧报告长出了一个原因块');
  assert.ok(legacy.includes('判定不足'), '旧报告仍然要说判定不足，只是不列原因');
});
