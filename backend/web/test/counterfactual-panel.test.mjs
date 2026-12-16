import {test} from 'node:test';
import assert from 'node:assert/strict';
import {render} from './render-panel.mjs';

// 反事实面板：第一帧必须是「空表单 + 只读说明」。
//
// 这块面板存在的唯一理由是让人自己试「改这一处会怎样」，所以三件事必须在第一帧就有：
// 输入框、试算按钮、以及「只算不改，不落库」这句话——没有最后一句，
// 读者会以为自己刚改了一份归档报告。
test('反事实面板首帧：输入框在、只读说明在、没有结果区', () => {
  const html = render('CounterfactualPanel', {reportId: '00000000-0000-4000-8000-000000000001'});
  if (html === null) return; // esbuild 不可用：跳过，不让环境问题变成失败
  assert.match(html, /反事实探针/);
  assert.match(html, /只算不改，不落库/, '必须写清它不改任何东西');
  assert.match(html, /system\.device=ovaltine/, '要给一个可直接照抄的例子');
  assert.match(html, /试算/);
  assert.doesNotMatch(html, /counterfactual-result/, '首帧不该有结果区');
});

// H16（V3-W4 分诊后修）：结果区此前只认 note 与 ignored——`downgraded`
// 那些「判据在用它、但值在判定之前就被丢弃」的行不渲染，读起来与「没影响」同形。
// 基线纪律：缺失 / [] / null 三形状逐字节同形；有行时点名字段并否定「没影响」。
const cfBase = {
  schema: 'sigmark-counterfactual/1', reportId: '00000000-0000-4000-8000-000000000001',
  baseValue: 94, baseBand: 'A', trialValue: 94, trialBand: 'A', valueDelta: 0, bandChanged: false,
  addedCodes: [], removedCodes: [], addedGaps: [], removedGaps: [],
  applied: ['system.device'], ignored: [], note: '试算说明。',
};

test('CounterfactualResult：downgraded 缺失 / [] / null 三形状同形且不出降级块', () => {
  const shapes = [
    {...cfBase},
    {...cfBase, downgraded: []},
    {...cfBase, downgraded: null},
  ];
  const htmls = shapes.map((result) => render('CounterfactualResult', {result}));
  if (htmls[0] === null) return;
  for (const html of htmls) {
    assert.equal(html, htmls[0], '三形状必须逐字节同形');
    assert.doesNotMatch(html, /被降级/);
  }
});

test('CounterfactualResult：有降级行时点名字段并否定「没影响」', () => {
  const html = render('CounterfactualResult', {result: {...cfBase, downgraded: ['system.device']}});
  if (html === null) return;
  assert.match(html, /被降级/);
  assert.match(html, /system\.device/, '必须点名是哪几行的值被丢弃');
  assert.match(html, /没影响/, '降级行与「没影响」的区分必须写在屏幕上');
});
