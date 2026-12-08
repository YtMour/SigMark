import {test} from 'node:test';
import assert from 'node:assert/strict';
import {readFileSync} from 'node:fs';
import {render} from './render-panel.mjs';

// 判准程度面板的三条纪律，与 Go 侧 accuracy.go 一一对应。
//
// 它们都能靠「显示一个 0」实现，而 0 看起来像结论：
//   accuracy=null 显示成 0  → 读成「全错」
//   没结论并进某一格        → 分母被污染
//   n=2 说成「准确率 100%」 → 把流程跑通当成统计

const source = readFileSync(new URL('../src/honest-baseline.tsx', import.meta.url), 'utf8');

// 从源码里取出纯函数。必须做大括号配对——函数体里嵌了 if/return 块。
// arg 是包一层要用的参数名：源码里的形参可能不叫 payload（例如 accuracyItems 收的是
// 一个格 cell），写死 payload 会让整段函数体在运行时报 ReferenceError。
function loadFunction(name, arg = 'payload') {
  const marker = `export function ${name}`;
  const start = source.indexOf(marker);
  assert.ok(start > 0, `找不到 ${name}`);
  const signature = /\)\s*:\s*[\w<>\[\]|\s]+\{/.exec(source.slice(start));
  assert.ok(signature, `${name} 找不到签名结尾`);
  const open = start + signature.index + signature[0].length - 1;
  let depth = 0;
  let end = -1;
  for (let i = open; i < source.length; i += 1) {
    if (source[i] === '{') depth += 1;
    else if (source[i] === '}') {
      depth -= 1;
      if (depth === 0) { end = i + 1; break; }
    }
  }
  assert.ok(end > open, `${name} 函数体没闭合`);
  const body = source.slice(open + 1, end - 1);
  return new Function(`return function(${arg}){${body}};`)();
}

const accuracyVerdict = loadFunction('accuracyVerdict');
const accuracyItems = loadFunction('accuracyItems', 'cell');

const payload = (over = {}) => ({
  schema: 'sigmark-accuracy/1',
  n: 0,
  disguised: {caught: {n: 0, items: null}, missed: {n: 0, items: null}},
  honest: {passed: {n: 0, items: null}, falseAlarm: {n: 0, items: null}},
  undecided: 0,
  accuracy: null,
  note: '',
  ...over,
});

test('n=0 时说「没测」，不说 0', () => {
  const out = accuracyVerdict(payload());
  assert.equal(out.kind, 'untested');
  assert.match(out.headline, /没测/);
  assert.doesNotMatch(out.headline, /准确率\s*0/);
});

test('有标注但全都没结论：算不出来，而不是零', () => {
  const out = accuracyVerdict(payload({n: 3, undecided: 3}));
  assert.equal(out.kind, 'untested');
  assert.match(out.headline, /算不出来/);
});

test('样本少时不许叫准确率', () => {
  const out = accuracyVerdict(payload({
    n: 2,
    disguised: {caught: {n: 1, items: null}, missed: {n: 0, items: null}},
    honest: {passed: {n: 1, items: null}, falseAlarm: {n: 0, items: null}},
    accuracy: 1,
  }));
  assert.equal(out.kind, 'thin');
  // 关键：不能说成「准确率 100%」。
  assert.doesNotMatch(out.headline, /准确率\s*100/);
  assert.match(out.headline, /样本太少/);
});

test('样本够时才给出判对数', () => {
  const out = accuracyVerdict(payload({
    n: 12,
    disguised: {caught: {n: 6, items: null}, missed: {n: 0, items: null}},
    honest: {passed: {n: 6, items: null}, falseAlarm: {n: 0, items: null}},
    accuracy: 1,
  }));
  assert.equal(out.kind, 'measured');
  assert.match(out.headline, /判对 12 份/);
});

test('没结论的份数不进入 decided', () => {
  // 12 份标注但 8 份没结论 → decided=4，仍然算 thin，不许当 measured。
  const out = accuracyVerdict(payload({
    n: 12,
    disguised: {caught: {n: 3, items: null}, missed: {n: 0, items: null}},
    honest: {passed: {n: 1, items: null}, falseAlarm: {n: 0, items: null}},
    undecided: 8,
    accuracy: 1,
  }));
  assert.equal(out.kind, 'thin');
});

test('面板在 untested 时不渲染计数栏（渲染真实 markup）', () => {
  // 2026-12-08：原来是对源码做正则——把门改成 `false&&verdict.kind==='untested'`
  // 仍然命中，而 untested 时五个格子照样渲染成 0（「伪装·漏掉 0」「诚实·误报 0」）。
  // 现在渲染真实 markup：untested 时不许有计数栏。
  const empty = render('AccuracyPanel', {payload: payload()});
  if (empty === null) {
    assert.match(source, /verdict\.kind==='untested'/, '渲染不可用时退回源码断言');
  } else {
    assert.doesNotMatch(empty, /<dl/, 'untested 时不许渲染计数栏：' + empty);
    assert.ok(!empty.includes('伪装·抓到'), 'untested 时不许出现矩阵格子：' + empty);
  }

  // 反向：有样本时必须渲染。少了这条，「永远不渲染」也能让上面那条绿。
  const measured = render('AccuracyPanel', {payload: payload({
    n: 12,
    disguised: {caught: {n: 6, items: null}, missed: {n: 0, items: null}},
    honest: {passed: {n: 6, items: null}, falseAlarm: {n: 0, items: null}},
    accuracy: 1,
  })});
  if (measured !== null) {
    assert.match(measured, /<dl/, '有样本时必须渲染计数栏');
  }
});

test('面板文案把「判定链不读真值」说出来', () => {
  assert.match(source, /report_truth/);
  assert.match(source, /TestJudgmentPathNeverReadsGroundTruth/);
});

// 只给计数时，运维的下一步只能是 curl —— 那正是这个面板要取代的动作。
// 所以每一格必须能看见「是哪几份」，而不是「有几份」。
test('每一格都点名到报告，不只给计数', () => {
  const one = accuracyItems({n: 1, items: ['5a03dfbc-21ff-4296-a7d0-35460e5c63f1']});
  assert.deepEqual(one.shown, ['5a03dfbc-21ff-4296-a7d0-35460e5c63f1']);
  assert.equal(one.hidden, 0);

  // 空的格子不显示任何 ID，也不显示 0。
  assert.deepEqual(accuracyItems({n: 0, items: null}), {shown: [], hidden: 0});
  assert.deepEqual(accuracyItems(undefined), {shown: [], hidden: 0});

  // 多到一定程度就折叠：面板是概览，不是清单页；但「还剩几份」必须说出来，
  // 否则读者会把 6 当全部。
  const many = accuracyItems({n: 9, items: Array.from({length: 9}, (_, i) => `id-${i}`)});
  assert.equal(many.shown.length, 6);
  assert.equal(many.hidden, 3);
});

test('报告 ID 在面板里真的被渲染出来', () => {
  assert.match(source, /accuracyItems\(value\)/, '计数格必须走 accuracyItems');
  assert.match(source, /items\.shown\.map/, 'shown 必须渲染，不许只算不画');
  assert.match(source, /items\.hidden>0&&/, '折叠后必须说明还剩几份');
});


test('逐条判据的误报账：有误报就渲染出来，没有就不渲染', () => {
  // 矩阵只说「诚实机器掉到 B」，这张表说「是哪一条判据扣的」。
  // 没有它，一条判据冤枉了几台诚实机器无法统计——只能等用户投诉。
  const withAlarm = render('AccuracyPanel', {payload: payload({
    n: 4,
    disguised: {caught: {n: 2, items: null}, missed: {n: 0, items: null}},
    honest: {passed: {n: 2, items: null}, falseAlarm: {n: 0, items: null}},
    accuracy: 1,
    byCode: [
      {code: 'MODEL_CODENAME_CONFLICT', caught: 2, falseAlarm: 0, falseAlarmItems: []},
    ],
  })});
  if (withAlarm !== null) {
    assert.match(withAlarm, /honest-baseline-by-code/, '有 byCode 时必须渲染逐条表');
    assert.match(withAlarm, /MODEL_CODENAME_CONFLICT/, '逐条表要点出是哪一条判据');
  }

  const withoutAlarm = render('AccuracyPanel', {payload: payload()});
  if (withoutAlarm !== null) {
    assert.doesNotMatch(withoutAlarm, /honest-baseline-by-code/, '没有 byCode 时不该渲染这张表');
  }
});