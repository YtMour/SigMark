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
