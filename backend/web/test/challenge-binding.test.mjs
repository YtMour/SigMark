import {test} from 'node:test';
import assert from 'node:assert/strict';
import {caption} from '../src/reports.ts';

// 证明链挑战值来源的文案。
//
// 为什么这值得一条测试：`caption()` 查不到就**原样返回英文**，页面不会报错、不会空白，
// 只会让「server-issued」和「self-issued」以两个几乎一样的英文单词并排出现。
// 而这两个值的差别恰恰是「这条 ATTESTED 值不值钱」——读者分不出来，这个字段就白加了。
//
// 两种来源都可能配上 evidenceTier=ATTESTED，所以文案不能靠「ATTESTED 就是强」来猜。

test('server-issued reads as bound to this capture',()=>{
  const text = caption('server-issued');
  assert.notEqual(text, 'server-issued', '没翻译就等于没这个字段');
  assert.match(text, /服务端下发/);
  assert.match(text, /绑定本次采集/);
});

test('self-issued reads as not bound to this capture',()=>{
  const text = caption('self-issued');
  assert.notEqual(text, 'self-issued');
  assert.match(text, /自生成/);
  // 「未绑定」必须出现：少了这三个字，两档在页面上看起来只是措辞不同。
  assert.match(text, /未绑定本次采集/);
});

test('the two accepted sources never render the same text',()=>{
  // 两档都收，都能配 ATTESTED。文案相同等于把「绑定强度低一档」这件事抹掉。
  assert.notEqual(caption('server-issued'), caption('self-issued'));
});

test('rejected sources say they were rejected',()=>{
  // 这两个值不会出现在入库报告里（上传时就被 400 拒了），
  // 但历史数据和手工回放里可能有，落到页面上不能是一串英文。
  assert.match(caption('replayed'), /已重放/);
  assert.match(caption('expired'), /已过期/);
});

test('an unknown value is passed through, not invented',()=>{
  // 后端将来加了新档位而前端还没跟上：原样显示比编一句「未知」好——
  // 编出来的文案会让人以为我们知道那是什么。
  assert.equal(caption('future-source'), 'future-source');
});
