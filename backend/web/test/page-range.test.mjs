import {test} from 'node:test';
import assert from 'node:assert/strict';
import {pageRangeText} from '../src/reports.ts';

// The list used to say 「第 N 页」 and nothing else, because the API only ever returned thirty
// rows with a cursor. A reviewer could not tell whether 「第 3 页」 was rows 61–90 of 300 or
// rows 61–90 of 61. The server now sends offset/total so the range can be stated exactly.

test('a normal page states the exact slice and the exact total',()=>{
  assert.equal(pageRangeText({rangeStart:51,rangeEnd:100,total:200},2),'第 51–100 / 共 200 份');
});

test('the first page starts at one',()=>{
  assert.equal(pageRangeText({rangeStart:1,rangeEnd:50,total:49},1),'第 1–50 / 共 49 份');
});

test('large totals keep the zh-CN separator',()=>{
  // 千分位不是装饰：1234 和 1234 在两个显示宽度下会被读成不同量级。
  assert.match(pageRangeText({rangeStart:1,rangeEnd:50,total:1234},1),/1,234/);
});

test('a server without the position fields falls back to the page number',()=>{
  // 宁可给一个粗答案，也不能把缺失的字段拼成「第 1–0 / 共 0」——那看起来像一次测量结果。
  assert.equal(pageRangeText({},3),'第 3 页');
  assert.equal(pageRangeText({rangeStart:0,rangeEnd:0,total:0},3),'第 3 页');
  assert.equal(pageRangeText({rangeStart:1,total:10},1),'第 1 页');
});
