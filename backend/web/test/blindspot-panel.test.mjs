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

// H15：downgraded 上屏。基线不是手写的——用真实渲染管线渲出「没有降级行」的
// 视图存下来；缺失 / [] / null 三种形状都与基线逐字节相等；有降级行时基线必须是
// 新输出的**前缀**（前面一个字节都没动），且降级块点名字段与原因。
const baseScan = {
  schema: 'sigmark-blindspot/1',
  reportId: '00000000-0000-4000-8000-000000000001',
  probes: 3,
  detected: 1,
  silent: [{key: 'cpu.cpuInfo', trial: 'x', detected: false, addedCodes: []}],
  note: '本次探了 3 个字段：1 个被发现，1 个沉默。沉默 ≠ 无害。',
};

test('盲区视图：没有降级行的三种形状与基线逐字节同形', () => {
  const baseline = render('BlindspotView', {scan: baseScan});
  if (baseline === null) return; // esbuild 不可用：跳过
  assert.doesNotMatch(baseline, /blindspot-downgraded/, '基线不该有降级块');
  assert.match(baseline, /cpu\.cpuInfo/);
  for (const variant of [
    {...baseScan, downgraded: []},
    {...baseScan, downgraded: null},
    {...baseScan, downgraded: undefined},
  ]) {
    const html = render('BlindspotView', {scan: variant});
    if (html === null) return;
    assert.equal(html, baseline, 'downgraded 空形状渲出了和「没有降级」不同的东西');
  }
});

test('盲区视图：有降级行时基线是前缀，且块里点名字段', () => {
  const baseline = render('BlindspotView', {scan: baseScan});
  if (baseline === null) return; // esbuild 不可用：跳过
  const html = render('BlindspotView', {scan: {
    ...baseScan,
    downgraded: [
      {key: 'cpu.cpuParts', reason: '采集时 /proc/cpuinfo 的文件身份与它声称的不一致（fd_stat_disagree），内容不是内核给出的，按未读处理。'},
      {key: 'memory.cmaTotal'},
    ],
  }});
  assert.ok(html !== null, 'harness 崩了会被 render 抛出来，走到这里还是 null 才是问题');
  assert.ok(html.startsWith(baseline), '降级块插在了别人前面：基线必须逐字节是前缀');
  assert.match(html, /blindspot-downgraded/);
  assert.match(html, /cpu\.cpuParts/);
  assert.match(html, /fd_stat_disagree/);
  // 没给 reason 的行有自己的兜底句，不许渲成空行。
  assert.match(html, /这次采集里它的来源被判为投影，内容没有进判定/);
});