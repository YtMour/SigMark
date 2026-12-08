import {test} from 'node:test';
import assert from 'node:assert/strict';
import {render} from './render-panel.mjs';

// 盲区面板首帧：按钮在、「沉默 ≠ 无害」这句在、没有结果区。
//
// 这句文案是这块面板的护栏：没有它，读者会把「改了没人发现」当成「这个字段可以随便改」。
test('盲区面板首帧：说明在、按钮在、没有结果区', () => {
  const html = render('BlindspotPanel', {reportId: '00000000-0000-4000-8000-000000000001'});
  if (html === null) return; // esbuild 不可用：跳过
  assert.match(html, /判据盲区/);
  assert.match(html, /只算不改，不落库/);
  assert.match(html, /没人发现/);
  assert.match(html, /开始扫描/);
  assert.doesNotMatch(html, /blindspot-table/, '首帧不该有结果表');
});
