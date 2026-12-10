import assert from 'node:assert/strict';
import {createHash} from 'node:crypto';
import {readFileSync} from 'node:fs';
import {test} from 'node:test';
import {render} from './render-panel.mjs';

// 画像标签的「依据」行：basis 说明这个标签是哪条通道分支定的。
//
// 这块要守的不是「有 basis 时多一句话」，而是**两种证据必须长得不一样**：
// `overlay_codename`（代号对不上）与 `foreign_profile:cpu.cpuCapacity`（CPU 容量
// 与另一台已登记机型一致）在屏幕上曾经是同一句通用解释。下面三条分别钉：
//   1. 有 basis → 翻成能读的通道族，并保留字段名；
//   2. 没有 basis（老报告/老后端）→ 与改前真实 markup 逐字节相同；
//   3. 没见过的前缀 → 原样显示，不猜、不改写。
//
// 基线文件 device-profile-label-baseline.html 是改前 `DeviceProfilePanel` 直接
// 渲染出来的那一张卡（同一 fixture、同一 React 版本），不是手抄的。

const baseline=readFileSync(new URL('./device-profile-label-baseline.html',import.meta.url),'utf8');

const label=(extra={})=>({
  code:'hardware_declaration_conflict',state:'hit',
  evidence:[
    {key:'memory.totalRam',status:'AVAILABLE',value:'7.5 GiB',source:'ActivityManager.MemoryInfo'},
    {key:'environment.overlayDeviceCodename',status:'RESTRICTED',source:'/product/overlay 文件名',errno:13},
  ],
  historyHits:1,historyEvaluable:3,historyRestricted:2,
  lastHistoricalHit:{id:'prior-report',capturedAtEpochMs:3000},
  ...extra,
});
const props=extra=>({label:label(extra),linked:true,historySamples:4});

test('basis 存在时把通道前缀翻成人话，并保留字段名',t=>{
  const html=render('ProfileLabelCard',props({basis:[
    'overlay_codename',
    'foreign_profile:cpu.cpuCapacity',
    'foreign_policy:samsung',
    'unregistered_soc:memory.cmaTotal',
    'profile_unset:cpu.cpuParts',
  ]}));
  if(html===null){t.skip('render harness unavailable');return;}

  assert.match(html,/<p class="profile-basis"><small>依据：<\/small><code>/,'依据行没有渲染出来');
  assert(html.includes('overlay 代号'),'overlay_codename 没有翻成「overlay 代号」');
  assert(html.includes('实测画像：cpu.cpuCapacity'),'foreign_profile 没有翻成「实测画像」');
  assert(html.includes('策略指纹：samsung'),'foreign_policy 没有翻成「策略指纹」');
  assert(html.includes('未登记 SoC：memory.cmaTotal'),'unregistered_soc 没有翻成「未登记 SoC」');
  assert(html.includes('画像缺字段：cpu.cpuParts'),'profile_unset 没有翻成「画像缺字段」');
  // 翻译的是前缀族，不是把整条字符串删掉：原始通道名不该再出现在屏幕上。
  assert.equal(html.includes('foreign_profile:'),false,'原始前缀漏到了界面上');
  assert.equal(html.includes('unregistered_soc:'),false,'原始前缀漏到了界面上');
  assert.equal(html.includes('profile_unset:'),false,'原始前缀漏到了界面上');

  // 任务契约写的是 string；前端两种形状都认（当前后端实际发的是数组）。
  const scalar=render('ProfileLabelCard',props({basis:'foreign_profile:cpu.cpuCapacity'}));
  if(scalar===null){t.skip('render harness unavailable');return;}
  assert(scalar.includes('实测画像：cpu.cpuCapacity'),'单条字符串形状的 basis 没有被识别');
});

test('basis 缺失时与改前真实 markup 逐字节相同',t=>{
  const html=render('ProfileLabelCard',props());
  if(html===null){t.skip('render harness unavailable');return;}

  // 先钉基线本身：它必须仍是改前那一份，防止有人顺手把基线改成新输出。
  assert.equal(createHash('sha256').update(baseline).digest('hex'),
    '837bd41a45d27145c11b30e02ed4c2e5e11b49075593d2209e8782cc21f6e2f6');
  // 基线不是空壳：它包含卡片自身的文案，否则「相同」没有意义。
  assert(baseline.includes('实测硬件与声明核对')&&baseline.includes('最近一次观察到：'),'基线 fixture 不完整');
  assert.equal(html,baseline,'没有 basis 的卡片 markup 变了');
  assert.equal(html.includes('profile-basis'),false,'没有 basis 却渲染了依据行');
  assert.equal(html.includes('依据：'),false,'没有 basis 却显示了「依据：」');

  // 空数组也是「没有依据」：不能因为字段存在就留一个空行。
  const empty=render('ProfileLabelCard',props({basis:[]}));
  if(empty===null){t.skip('render harness unavailable');return;}
  assert.equal(empty,baseline,'basis:[] 被渲染成了非空卡片');
});

test('没见过的 basis 原样显示，不猜它的含义',t=>{
  const html=render('ProfileLabelCard',props({basis:['mystery_channel:cpu.cpuParts']}));
  if(html===null){t.skip('render harness unavailable');return;}

  assert(html.includes('依据：'),'依据行没有渲染出来');
  assert(html.includes('mystery_channel:cpu.cpuParts'),'没见过的 basis 被改写或吞掉了');
  // 不认识的形状不能被误当成已知前缀族。
  for(const translated of ['实测画像','策略指纹','未登记 SoC','画像缺字段','overlay 代号']){
    assert.equal(html.includes(translated),false,'不认识的 basis 被猜成了「'+translated+'」');
  }
});
