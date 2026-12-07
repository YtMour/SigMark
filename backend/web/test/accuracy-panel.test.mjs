import {test} from 'node:test';
import assert from 'node:assert/strict';
import {readFileSync} from 'node:fs';

// 判准程度面板的三条纪律，与 Go 侧 accuracy.go 一一对应。
//
// 它们都能靠「显示一个 0」实现，而 0 看起来像结论：
//   accuracy=null 显示成 0  → 读成「全错」
//   没结论并进某一格        → 分母被污染
//   n=2 说成「准确率 100%」 → 把流程跑通当成统计

const source = readFileSync(new URL('../src/honest-baseline.tsx', import.meta.url), 'utf8');

// 从源码里取出纯函数。必须做大括号配对——函数体里嵌了 if/return 块。
function loadFunction(name) {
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
  return new Function(`return function(payload){${body}};`)();
}

const accuracyVerdict = loadFunction('accuracyVerdict');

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

test('面板在 untested 时不渲染计数栏（源码层面也守住）', () => {
  // 只测 verdict 而渲染忽略它，等于仪表盘知道该沉默却照样喊。
  assert.match(source, /verdict\.kind==='untested'/);
  assert.match(source, /verdict\.kind==='untested'\s*\?\s*null/);
});

test('面板文案把「判定链不读真值」说出来', () => {
  assert.match(source, /report_truth/);
  assert.match(source, /TestJudgmentPathNeverReadsGroundTruth/);
});
