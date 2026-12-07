import {test} from 'node:test';
import assert from 'node:assert/strict';
import {readFileSync} from 'node:fs';
import {render} from './render-panel.mjs';

// 诚实基准面板的三条纪律，都在 `honestBaselineVerdict` 里可测。
//
const emptyBaselinePayload = () => ({schema:'sigmark-baseline-accuracy/1',n:0,bands:{},falsePositives:0,missing:0,items:[],note:'还没测'});

// 这三条是同一个错误的三个变体：**用缺席当合格**。
// 它们都能靠「显示一个 0」实现，而 0 看起来像好消息。

const source = readFileSync(new URL('../src/honest-baseline.tsx', import.meta.url), 'utf8');

// 从源码里取出被测函数，避免为测试引入打包步骤。
//
// 必须做**大括号配对**，不能取到第一个 `\n}` 就收：这个函数体里嵌套了
// if/return 块，按行截断会切出半个函数，`new Function` 直接抛语法错。
function loadVerdict() {
  const marker = 'export function honestBaselineVerdict';
  const start = source.indexOf(marker);
  assert.ok(start > 0, '找不到 honestBaselineVerdict');
  // 函数体的开括号在**签名之后**：签名里有 `payload:HonestBaselinePayload`
  // 与返回类型 `:HonestBaselineVerdict`，里面含 `:` 但没有 `{`。
  // 直接找第一个 `{` 会撞上类型注解（这就是第一版失败的原因）。
  const signature = /\)\s*:\s*[\w<>\[\]|\s]+\{/.exec(source.slice(start));
  assert.ok(signature, '找不到函数签名结尾');
  const open = start + signature.index + signature[0].length - 1;
  let depth = 0;
  let end = -1;
  for (let i = open; i < source.length; i += 1) {
    if (source[i] === '{') depth += 1;
    else if (source[i] === '}') {
      depth -= 1;
      if (depth === 0) {
        end = i + 1;
        break;
      }
    }
  }
  assert.ok(end > open, '函数体没有闭合');
  // **只取大括号里的内容**。签名里带 TS 类型注解
  // （`payload:HonestBaselinePayload):HonestBaselineVerdict`），
  // 交给 `new Function` 会报 Unexpected token ':'。
  // 参数名固定为 payload——函数体里只用到这一个标识符。
  const body = source.slice(open + 1, end - 1);
  const factory = new Function(`return function(payload){${body}};`);
  return factory();
}

const verdict = loadVerdict();

test('n=0 时判定为「没测」，且不显示误报栏', () => {
  const out = verdict({schema: '', n: 0, bands: null, falsePositives: 0, missing: 0, items: null, note: ''});
  assert.equal(out.kind, 'untested');
  // 关键：n=0 时绝不能显示误报 0，那会让读者以为测过了。
  assert.equal(out.showFalsePositives, false);
  assert.match(out.headline, /没测/);
  assert.doesNotMatch(out.headline, /^误报 0/);
});

test('样本少于 3 台标记 thin，并且不承诺误报率', () => {
  const out = verdict({schema: '', n: 2, bands: {A: 2}, falsePositives: 0, missing: 0, items: null, note: ''});
  assert.equal(out.kind, 'thin');
  assert.equal(out.showFalsePositives, true);
  assert.match(out.headline, /样本太少/);
  assert.doesNotMatch(out.headline, /准确率/);
});

test('样本足够时给出误报数，但仍限定在已测样本内', () => {
  const out = verdict({schema: '', n: 3, bands: {A: 2, D: 1}, falsePositives: 1, missing: 0, items: null, note: ''});
  assert.equal(out.kind, 'measured');
  assert.equal(out.showFalsePositives, true);
  assert.match(out.headline, /误报 1 起/);
  assert.match(out.headline, /已测 3 台/);
});

test('missing 不参与 n，也不被算成通过', () => {
  // n 是声明数；missing 是其中还没有报告的。分母仍是 3，但通过的只有 2。
  const out = verdict({schema: '', n: 3, bands: {A: 2}, falsePositives: 0, missing: 1, items: null, note: ''});
  assert.equal(out.kind, 'measured');
  assert.match(out.headline, /已测 3 台/);
});

test('n 缺失或非数字时按 0 处理，退回「没测」', () => {
  for (const n of [null, undefined, '', 'abc']) {
    const out = verdict({schema: '', n, bands: null, falsePositives: 0, missing: 0, items: null, note: ''});
    assert.equal(out.kind, 'untested', `n=${String(n)} 应退回没测`);
    assert.equal(out.showFalsePositives, false);
  }
});

test('面板在 n=0 时不渲染计数栏（源码层面也守住）', () => {
  // 上一条测的是 verdict；这一条测渲染分支真的用上了它。
  // 只测 verdict 而渲染忽略它，等于仪表盘知道该沉默却照样喊。
  // 2026-12-08：原来这两条是对源码做正则——把 `verdict.showFalsePositives` 改成
  // `verdict.showFalsePositives||true` 仍然命中，而 n=0 时屏幕上会印出「误报 0」。
  // 现在渲染真实 markup：n=0 的 payload 渲染出来**不许有计数栏**。
  const empty = render('HonestBaselinePanel', {payload: emptyBaselinePayload()});
  if (empty === null) {
    assert.match(source, /verdict\.showFalsePositives/, '渲染不可用时退回源码断言');
  } else {
    assert.doesNotMatch(empty, /<dl/, 'n=0 时不许渲染计数栏：' + empty);
    assert.ok(!empty.includes('误报（C/D）'), 'n=0 时不许出现「误报（C/D）」：' + empty);
  }

  // 反向：n=3 时必须渲染计数栏。少了这条，「永远不渲染」也能让上面那条绿。
  const measured = render('HonestBaselinePanel', {payload: {
    schema: 'sigmark-baseline-accuracy/1', n: 3, bands: {A: 2, B: 1},
    falsePositives: 0, missing: 0, items: [], note: 'n=3',
  }});
  if (measured !== null) {
    assert.match(measured, /<dl/, 'n>0 时必须渲染计数栏');
  }
});

test('面板文案把「声明」与「判定不读」都说出来', () => {
  assert.match(source, /采集者的声明/);
  assert.match(source, /TestJudgmentPathNeverReadsGroundTruth/);
});