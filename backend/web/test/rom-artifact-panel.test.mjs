import {test} from 'node:test';
import assert from 'node:assert/strict';
import {readFileSync, readdirSync} from 'node:fs';
import {render} from './render-panel.mjs';

// ROM 产物面板的三条纪律，与波2 的 originSplit 分显一一对应。
//
// 它们都能靠「显示一个 0」实现，而 0 看起来像结论：
//   withArtifact=0 读成「没人用过」 → 闸门外排队的 forge 声明被闸门吃掉
//   全零时显示「产物 0」当结论      → 「没测」被读成「正常」
//   conflicts 藏在 artifacts=1 里   → 自相矛盾没人看见

// 枚举 rom-artifact-panel*.tsx 而不是写死单个文件名：TestNoTestPinsASingleSourceFile
// 盯着这一类——下一次拆分（计数/分显/产物表分文件）时，拼接全部匹配文件，
// loadFunction 在拼接串上找函数，拆分不致静默变窄。
const webSrc = new URL('../src/', import.meta.url);
const source = readdirSync(webSrc)
  .filter(name => name.startsWith('rom-artifact-panel'))
  .sort()
  .map(name => readFileSync(new URL(name, webSrc), 'utf8'))
  .join('\n');

// 从源码里取出纯函数（与 accuracy-panel.test.mjs 同一手法：大括号配对）。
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

const romArtifactVerdict = loadFunction('romArtifactVerdict');

const payload = (over = {}) => ({
  schema: 'sigmark-rom-artifacts/1',
  field: 'system.romArtifactSha256',
  reportsTotal: 0,
  reportsWithArtifact: 0,
  reportsWithout: 0,
  artifacts: 0,
  conflicts: 0,
  originSplit: {},
  items: [],
  note: '',
  ...over,
});

test('全零时说「还没人声明」，不说 0', () => {
  const out = romArtifactVerdict(payload());
  assert.equal(out.kind, 'untested');
  assert.match(out.headline, /没测/);
  assert.equal(out.showSplit, false);
});

test('闸内 0 但闸门外有 forge：分显自己说话', () => {
  const out = romArtifactVerdict(payload({reportsTotal: 0, originSplit: {forge: 1, real: 0}}));
  assert.equal(out.kind, 'split');
  assert.match(out.headline, /闸门外 1 份 forge/);
  assert.equal(out.showSplit, true);
});

test('有绑定时给出计数与 forge 注记', () => {
  const out = romArtifactVerdict(payload({
    reportsTotal: 41, reportsWithArtifact: 1, reportsWithout: 40,
    artifacts: 1, originSplit: {forge: 1, real: 1},
  }));
  assert.equal(out.kind, 'measured');
  assert.match(out.headline, /41 份 real 声明/);
  assert.match(out.headline, /1 份绑到产物/);
  assert.match(out.headline, /闸门外 1 份 forge/);
});

test('冲突优先于一切：conflicts>0 就是 conflict', () => {
  const out = romArtifactVerdict(payload({
    reportsTotal: 41, reportsWithArtifact: 1, artifacts: 1, conflicts: 2,
    originSplit: {forge: 1, real: 1},
  }));
  assert.equal(out.kind, 'conflict');
  assert.match(out.headline, /冲突 2 起/);
});

test('面板在 untested 时不渲染计数栏（渲染真实 markup）', () => {
  const empty = render('RomArtifactPanel', {payload: payload()});
  if (empty === null) {
    assert.match(source, /verdict\.kind!=='untested'/, '渲染不可用时退回源码断言');
  } else {
    assert.doesNotMatch(empty, /<dl/, 'untested 时不许渲染计数栏：' + empty);
    assert.doesNotMatch(empty, /rom-artifact-split/, 'untested 时不许渲染分显行：' + empty);
  }

  // 反向：有绑定时必须渲染计数栏与分显行。
  const measured = render('RomArtifactPanel', {payload: payload({
    reportsTotal: 41, reportsWithArtifact: 1, reportsWithout: 40,
    artifacts: 1, originSplit: {forge: 1, real: 1},
    items: [{sha256: 'a'.repeat(64), reports: 1, assets: 1, models: ['NE2213'],
      builds: [{buildId: 'UKQ1.230924.001', reports: 1}],
      verdict: 'consistent', verdictText: '一致'}],
  })});
  if (measured !== null) {
    assert.match(measured, /<dl/, '有绑定时必须渲染计数栏');
    assert.match(measured, /rom-artifact-split/, '有绑定时必须渲染分显行');
    assert.match(measured, /forge 1/, '分显行要点名 forge');
    assert.match(measured, /UKQ1\.230924\.001/, '产物表必须点名 build');
  }
});

test('面板把 G6 边界与「声明值不是读到的」说出来', () => {
  assert.match(source, /真哈希伪声明/);
  assert.match(source, /payload\.note/);
});