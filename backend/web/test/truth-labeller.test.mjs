import {test} from 'node:test';
import assert from 'node:assert/strict';
import {render} from './render-panel.mjs';

// 真值标注块：两个选项必须在、备注必须标成必填。
//
// 它自己发请求，所以渲染出来是「未标注 + 空表单」那一帧——正好是要断言的那一帧：
// 用户第一次看到它时，不该看到任何已选的选项。
test('标注块默认是未标注状态，两个选项都在', () => {
  const html = render('TruthLabeller', {reportId: '00000000-0000-4000-8000-000000000001'});
  if (html === null) return; // esbuild 不可用：跳过，不让环境问题变成失败
  assert.match(html, /真值标注/);
  assert.match(html, /诚实设备/);
  assert.match(html, /伪装\/改机/);
  assert.match(html, /备注（必填）/);
  assert.match(html, /未标注/, '首次渲染不该显示任何已选状态');
});
