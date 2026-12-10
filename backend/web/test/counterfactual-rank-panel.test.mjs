import {test} from 'node:test';
import assert from 'node:assert/strict';
import {createHash} from 'node:crypto';
import {readFileSync} from 'node:fs';
import {render} from './render-panel.mjs';

// 反事实排行：rows 之外的第三个桶（降级）必须单列，而不是被读成「没影响」。
//
// ## 这个文件守什么
//
// 后端 counterfactual_rank 的 Note 已经是三桶算术（有影响 + 真没影响 + 降级 == 试算行数），
// 但「N 行没影响」里的 N 只有在界面上把降级行摊开时才是可核对的。所以这块面板必须自己
// 渲染一栏 downgraded，标题直接写「这些行被降级——不是「没影响」」：读者不该从算术里
// 自己推哪几行去了哪一桶。
//
// ## 基线怎么来的（不是手抄的）
//
// counterfactual-rank-baseline.html 是**降级栏接线前**这一版 CounterfactualRankView，
// 用下面同一份 fixture、同一个 React 版本真渲染出来的 markup。老响应（没有 downgraded
// 字段）与空数组都必须与它逐字节相同：不多一个空标题，也不多一个 0 行的表。
//
// ## 三条断言各自的反证
//
//  1. 有降级行 → 降级栏出现：把接线（downgraded.length>0 && …）删掉就红；
//  2. 空数组 → 与基线逐字节相同：把「有就渲染」写成「无条件渲染」就红；
//  3. 字段缺失 → 与基线逐字节相同：把归一化（downgradedRows）删掉、直接读 .length 就红
//     ——老响应会在这里变成 undefined.length，整块面板白屏。

const baseline = readFileSync(new URL('./counterfactual-rank-baseline.html', import.meta.url), 'utf8');
const css = readFileSync(new URL('../src/design-tokens.css', import.meta.url), 'utf8');

// 一份被内核投影的报告：rows 里有三行「改了有反应」，另有两行的值在判定入口被丢弃。
// fixture 与生成基线时用的那份逐字相同——换了 fixture，基线就不再证明任何事。
const rank = (extra = {}) => ({
  schema: 'sigmark-counterfactual-rank/1',
  reportId: '00000000-0000-4000-8000-0000000000a1',
  baseValue: 77,
  baseBand: 'D',
  rows: [
    {key: 'kernelProvenance.glesVendor', valueDelta: 12, bandChanged: true, addedCodes: [], removedCodes: ['GPU_VENDOR_CONFLICT']},
    {key: 'system.device', valueDelta: -5, bandChanged: false, addedCodes: ['MODEL_CODENAME_CONFLICT'], removedCodes: []},
    {key: 'display.densityDpi', valueDelta: 9, bandChanged: false, addedCodes: ['DISPLAY_GEOMETRY_INCONSISTENT'], removedCodes: ['DISPLAY_GEOMETRY_INCONSISTENT']},
  ],
  note: '把报告里 132 行逐行各试一次「改成读不到」（每次只改一行，不是一次全改）：3 行有影响，129 行没影响。没影响的行与被丢弃的行都不进 Rows——它们改了等于没改，列出来只会把榜首往下压。榜首是 kernelProvenance.glesVendor：改这一处就跨档了：这条判据对这台机是决定性的。',
  ...extra,
});

// 降级行的 reason 直接取后端 counterfactual.go 的两种写法：点名伪文件的那种（很长）
// 与兜底句。长的那条正是「允许折行」要照顾的形状。
const dropped = [
  {key: 'cpu.cpuParts', reason: '内核伪文件 /proc/cpuinfo 的文件身份与它声称的不一致（inode 与 /proc/mounts 记录的挂载源对不上，basis=overlay），读数按投影降级'},
  {key: 'memory.cmaTotal', reason: '这次采集里它的来源被判为投影，内容没有进判定'},
];

// 首帧：与旁边两块探针面板同一条纪律——先给按钮和说明，结果要人点。
// 断言「没有结果区」是因为空结果区会让人以为已经排过一轮了。
test('反事实排行首帧：按钮与只读说明在，没有结果区', () => {
  const html = render('CounterfactualRankPanel', {reportId: '00000000-0000-4000-8000-0000000000a1'});
  if (html === null) return; // esbuild 不可用：跳过，不让环境问题变成失败

  assert.match(html, /反事实排行/);
  assert.match(html, /只算不改，不落库/, '必须写清它不改任何东西');
  assert.match(html, /生成排行/);
  assert.doesNotMatch(html, /counterfactual-rank-result/, '首帧不该有结果区');
  // 说明书里要提「先动哪一处」，否则读者不知道这块与旁边那块探针谁先看。
  assert.match(html, /先动哪一处最值钱/);
});

// 基线自身也要钉：它是「接线前」的产物，谁把它换成新输出，「逐字节相同」就变成同义反复。
test('基线仍是降级栏接线前那一份，且不是空壳', () => {
  assert.equal(createHash('sha256').update(baseline).digest('hex'),
    '8a3a2bedf607ebbd5aff55f827ca262cfcf2183ec6e5d302fcfd7f20e75c9863');
  // 基线必须真的含有结果区的三样东西：基准分、Note、排行表——否则「相同」证明不了什么。
  assert(baseline.includes('counterfactual-rank-result'), '基线不是结果区');
  assert(baseline.includes('<b>77/D</b>'), '基线缺基准分');
  assert(baseline.includes('改了有反应的字段'), '基线缺排行表');
  assert(baseline.includes('kernelProvenance.glesVendor'), '基线缺行');
});

// —— 输入一：字段缺失（老后端 / 老响应） ——
// 后端契约写的是 []，但真正老的那一版连字段都没有。这时必须与接线前逐字节相同。
test('downgraded 字段缺失：与接线前的真实 markup 逐字节相同', () => {
  const html = render('CounterfactualRankView', {rank: rank()});
  if (html === null) return;

  assert.equal(html, baseline, '没有 downgraded 字段时结果区的 markup 变了');
  assert.equal(html.includes('counterfactual-rank-downgraded'), false, '没有降级行却渲染了降级栏');
  assert.equal(html.includes('被降级'), false, '没有降级行却出现了「被降级」');
});

// —— 输入二：空数组（新后端的常态） ——
// 空数组同样是「没有降级行」：不能因为字段存在就留一个空标题或 0 行的表。
test('downgraded 是空数组：同样逐字节相同，不留空栏', () => {
  const html = render('CounterfactualRankView', {rank: rank({downgraded: []})});
  if (html === null) return;

  assert.equal(html, baseline, 'downgraded:[] 被渲染成了非空结果区');
  assert.equal(html.includes('counterfactual-rank-downgraded'), false, '空数组渲染了降级栏');

  // 代理层把空数组归一成 null 也见过：同样当「没有降级行」，而不是当场白屏。
  const nil = render('CounterfactualRankView', {rank: rank({downgraded: null})});
  if (nil === null) return;
  assert.equal(nil, baseline, 'downgraded:null 被当成了有降级行');
});

// —— 输入三：真的有降级行 ——
test('有降级行：单列一栏，标题自解释，key 与原因逐条显示', () => {
  const html = render('CounterfactualRankView', {rank: rank({downgraded: dropped})});
  if (html === null) return;

  assert(html.includes('class="counterfactual-rank-downgraded"'), '降级栏没有渲染出来');
  // 标题必须自己说清是哪一类「没反应」——只写「降级」两个字，读者照样会去补判据。
  assert(html.includes('这些行被降级——不是「没影响」'), '降级栏标题没有自解释');
  assert(html.includes('（<b>2</b> 行）'), '降级行数没有显示出来');
  // 标题之外还要一句「为什么」和「该去查什么」，这句话是这一栏存在的理由。
  assert(html.includes('判据在用它'), '没有说明判据其实在用这些字段');
  assert(html.includes('拿不到可信的值'), '没有说明这是拿不到可信的值，而不是没影响');
  assert(html.includes('内核通道'), '没有指向真正要查的东西');

  for (const row of dropped) {
    assert(html.includes('<code>' + row.key + '</code>'), row.key + ' 的键没有显示');
    // 原因要整条显示（可能很长）——截断成一句概述，等于把「哪个伪文件对不上」丢了。
    assert(html.includes(row.reason), row.key + ' 的原因被截断或改写了');
  }

  // 降级行与「有影响」互斥：它们不许同时出现在排行表里。
  const table = html.slice(html.indexOf('<table'), html.indexOf('</table>'));
  for (const row of dropped) {
    assert.equal(table.includes(row.key), false, row.key + ' 混进了有影响的表');
  }
  assert.equal(html.split('counterfactual-rank-downgraded').length - 1, 1, '降级栏渲染了不止一处');

  // 加一栏不许动它前面的字节：基线去掉收尾的 </div> 必须是新输出的前缀。
  const head = baseline.slice(0, baseline.lastIndexOf('</div>'));
  assert(html.startsWith(head), '接上降级栏时改动了它前面的 markup');

  // 长原因必须能折行，否则一条 reason 会把整块面板顶宽、把排行表挤没。
  assert.match(css, /\.counterfactual-rank-downgraded dd \{[^}]*overflow-wrap:\s*anywhere/,
    '没有给降级原因的可折行样式');
});