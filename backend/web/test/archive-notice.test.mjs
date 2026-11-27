import {test} from 'node:test';
import assert from 'node:assert/strict';
import {hiddenReportsNotice} from '../src/reports.ts';

// 2026-11-27 16:32：报告库里 61 份真实报告被一次性软删，接口随即返回
// {"items":[],"nextCursor":""}。数据库里 80 行全在，只是 trashed_at 非空。
// 那一刻接口说的每一句都是真的，读的人却得出「库空了」——因为「没有」和「被隐藏」长得一样。
//
// 这组断言锁的就是那两种形态必须长得不一样。

const row={};

test('all hidden is never reported as an empty archive',()=>{
  const notice=hiddenReportsNotice({items:[],active:0,trashed:80});
  assert.ok(notice,'全被软删时必须说话');
  assert.match(notice,/全部在回收站/);
  assert.match(notice,/80/);
  // 最关键的一句：不能让人读成「没有数据」。
  assert.match(notice,/不是「没有数据」/);
  assert.doesNotMatch(notice,/没有匹配/);
});

test('a genuinely empty archive stays silent',()=>{
  // 全新部署：active=0 且 trashed=0。这里沉默是对的——确实没有数据，也无需解释。
  assert.equal(hiddenReportsNotice({items:[],active:0,trashed:0}),null);
});

test('some hidden on a normal page is one quiet sentence',()=>{
  const notice=hiddenReportsNotice({items:[row,row],active:61,trashed:19});
  assert.ok(notice);
  assert.match(notice,/19/);
  assert.match(notice,/回收站/);
  // 有可见报告时不该喊「本页为空」。
  assert.doesNotMatch(notice,/本页为空/);
});

test('an empty page with visible reports names both numbers',()=>{
  // 分页翻过头、或筛选把可见的排除了。此时 active>0 但 items 为空，
  // 说「没有匹配」是错的：库里明明有 61 份。
  const notice=hiddenReportsNotice({items:[],active:61,trashed:19});
  assert.ok(notice);
  assert.match(notice,/61/);
  assert.match(notice,/19/);
  assert.match(notice,/不在这一页/);
});

test('a server that does not send the counts gets no invented number',()=>{
  // 老后端没有这两个字段。宁可沉默，也不能编一个计数——猜出来的数字比旧行为更糟。
  assert.equal(hiddenReportsNotice({items:[]}),null);
  assert.equal(hiddenReportsNotice({items:[],active:undefined,trashed:undefined}),null);
  // 只给一半也不算数：active 和 trashed 必须成对，否则两句话互相矛盾。
  assert.equal(hiddenReportsNotice({items:[],active:61}),null);
  assert.equal(hiddenReportsNotice({items:[],trashed:19}),null);
});
