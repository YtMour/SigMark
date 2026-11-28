import assert from 'node:assert/strict';
import {mkdtempSync, rmSync} from 'node:fs';
import {tmpdir} from 'node:os';
import {join} from 'node:path';
import {spawnSync} from 'node:child_process';
import {fileURLToPath, pathToFileURL} from 'node:url';
import {test} from 'node:test';

// 设备库（硬件簇）页的验收。
//
// 这一页要保住的三条契约，每条一组用例：
//   1. 缺口队列的分组与顺序是**固定的**：model_repeat → capacity_unreadable → soc_cross_model。
//      顺序不是排版偏好——它按「下一步能不能关」排，混成一张清单运维会以为都要去买机器。
//   2. 读不到就是读不到：capacities 为空必须渲染成「读不到」，不能是空白（空白会被读成「还没填」）。
//   3. 冲突是结论：conflicts 非空必须标出来，不能和其他行长得一样。
//
// device-clusters.tsx 里既有纯函数也有组件。.tsx 无法被 .mjs 直接 import（JSX 不是类型语法），
// 所以先用 esbuild 打成一个模块再 import。两个都必须注意的点：
//   1. esbuild 放在**子进程**里跑，否则它的服务进程会拖住 `node --test` 的退出（见 render-harness.mjs）。
//   2. 渲染入口用 `react-dom/server`（node），不是 `react-dom/server.browser`。后者会留下一个
//      被引用的 MessageChannel，测试跑完进程不肯退出——实测只有 node 入口能让 --test 正常收尾。
// 打包失败时整组用例 skip，而不是把「拿不到渲染」说成「渲染错了」。

// 打包入口用 cjs：react-dom/server 在 ESM 产物里会走 esbuild 的 __require 垫片，
// 一 import 就抛「Dynamic require of "util" is not supported」。cjs 产物直接 require 内置模块。
const webRoot = fileURLToPath(new URL('..', import.meta.url)).replace(/[\\/]+$/,'');

const entry = `
export * from './src/device-clusters.tsx';
import {createElement} from 'react';
import {renderToStaticMarkup} from 'react-dom/server';
import * as panels from './src/device-clusters.tsx';
export function render(name, props){
  const Component = panels[name];
  if (typeof Component !== 'function') throw Error('unknown component: ' + name);
  return renderToStaticMarkup(createElement(Component, props));
}
`;

let cached; // undefined = 还没试过，null = 打包失败

async function panel(){
  if(cached!==undefined)return cached;
  const dir=mkdtempSync(join(tmpdir(),'sigmark-clusters-'));
  const bundlePath=join(dir,'module.cjs');
  const script=`
import {build} from 'esbuild';
import {writeFileSync} from 'node:fs';
const built = await build({
  stdin: {contents: ${JSON.stringify(entry)}, resolveDir: ${JSON.stringify(webRoot)}, loader: 'tsx'},
  bundle: true, format: 'cjs', platform: 'node', write: false, jsx: 'automatic',
  target: 'es2022', loader: {'.css': 'empty'}, logLevel: 'silent',
});
writeFileSync(process.argv[1], built.outputFiles[0].text);
process.exit(0);
`;
  const child=spawnSync(process.execPath,['--input-type=module','-e',script,bundlePath],
    {cwd:webRoot,stdio:'ignore',timeout:180000});
  if(child.status!==0){rmSync(dir,{recursive:true,force:true});cached=null;return cached;}
  try{
    const mod=await import(pathToFileURL(bundlePath).href);
    cached=mod.default??mod;
  }catch{
    cached=null;
  }finally{
    rmSync(dir,{recursive:true,force:true});
  }
  return cached;
}

// 一份够用的夹具：两个簇，一个簇三条缺口（三种通道），另一个只有一条。
// 缺口故意打乱顺序写进去，好让「组内按开启时间排」这件事真的被测到，而不是被输入顺序蒙对。
const fixture=()=>[
  {
    id:'cluster-a', clusterKey:'sdm845|0x802+0x803', label:'Snapdragon 845', socKey:'sdm845', coreSet:'0x802+0x803',
    reports:2, real:2, forge:0, unknown:0, gpuVariants:['adreno'],
    firstSeen:'2026-11-20T10:00:00+08:00', lastSeen:'2026-11-27T10:00:00+08:00',
    gaps:[
      {channel:'soc_cross_model', reason:'needs_hardware', openedAt:'2026-11-27T09:00:00+08:00'},
      {channel:'capacity_unreadable', reason:'kernel_or_rom', openedAt:'2026-11-25T09:00:00+08:00'},
      {channel:'model_repeat', reason:'single_capture', openedAt:'2026-11-26T09:00:00+08:00'},
    ],
    expectations:[{
      model:'MI 8', device:'dipper', socKey:'sdm845', coreSet:'0x802+0x803',
      capacities:'', cmaMiB:200, samples:2, conflicts:[], measuredAt:'2026-11-27T09:00:00+08:00',
    }],
  },
  {
    id:'cluster-b', clusterKey:'sdm710|0x802+0x803', label:'Snapdragon 710', socKey:'sdm710', coreSet:'',
    reports:1, real:1, forge:0, unknown:0, gpuVariants:null,
    firstSeen:'2026-11-22T10:00:00+08:00', lastSeen:'2026-11-24T10:00:00+08:00',
    gaps:[{channel:'model_repeat', reason:'single_capture', openedAt:'2026-11-24T09:00:00+08:00'}],
    expectations:[],
  },
];

const titles=groups=>groups.map(group=>group.title);

test('三组缺口顺序固定，组标题就是可执行性说明',async t=>{
  const mod=await panel();
  if(!mod){t.skip('打包不可用');return;}

  // 导出常量本身也是契约的一部分：界面用哪一份顺序，测试就断言哪一份。
  assert.deepEqual([...mod.gapGroupOrder],['model_repeat','capacity_unreadable','soc_cross_model']);

  const groups=mod.groupGaps(fixture());
  assert.deepEqual(groups.map(group=>group.channel),['model_repeat','capacity_unreadable','soc_cross_model']);
  assert.deepEqual(titles(groups),[
    '同一台机器再采一次就能关',
    '换 ROM 才能关',
    '需要另一台同 SoC 的机器；不影响使用',
  ]);
  // 每组都要有一句解释「为什么这么关」，否则组标题会被当成三个随机分类。
  for(const group of groups)assert(group.hint.length>10,'组「'+group.channel+'」缺解释文字');
});

test('组内按缺口开启时间升序，等最久的排最前',async t=>{
  const mod=await panel();
  if(!mod){t.skip('打包不可用');return;}

  const repeat=mod.groupGaps(fixture())[0];
  assert.equal(repeat.channel,'model_repeat');
  // cluster-b 是 11-24 开、cluster-a 是 11-26 开：输入顺序反着写，输出必须是时间顺序。
  assert.deepEqual(repeat.items.map(item=>item.clusterId),['cluster-b','cluster-a']);

  // 每条缺口都带着「属于哪个簇」和「开了多久」——只说「有 3 条」是没法执行的。
  assert.deepEqual(
    repeat.items.map(item=>[item.clusterLabel,item.clusterKey,item.openedAt]),
    [
      ['Snapdragon 710','sdm710|0x802+0x803','2026-11-24T09:00:00+08:00'],
      ['Snapdragon 845','sdm845|0x802+0x803','2026-11-26T09:00:00+08:00'],
    ]);
});

test('计时相同的一组按簇名兜底，重算前后顺序不抖',async t=>{
  const mod=await panel();
  if(!mod){t.skip('打包不可用');return;}

  const same='2026-11-27T09:00:00+08:00';
  const clusters=[
    {id:'z',clusterKey:'b-key',label:'Second',socKey:'b',coreSet:'',reports:1,real:1,forge:0,unknown:0,
      gpuVariants:null,firstSeen:same,lastSeen:same,gaps:[{channel:'model_repeat',reason:'single_capture',openedAt:same}],expectations:[]},
    {id:'a',clusterKey:'a-key',label:'First',socKey:'a',coreSet:'',reports:1,real:1,forge:0,unknown:0,
      gpuVariants:null,firstSeen:same,lastSeen:same,gaps:[{channel:'model_repeat',reason:'single_capture',openedAt:same}],expectations:[]},
  ];
  assert.deepEqual(mod.groupGaps(clusters)[0].items.map(item=>item.clusterId),['a','z']);
  assert.deepEqual(mod.groupGaps([...clusters].reverse())[0].items.map(item=>item.clusterId),['a','z']);
});

test('界面没见过的通道排在固定三组之后，不丢也不猜',async t=>{
  const mod=await panel();
  if(!mod){t.skip('打包不可用');return;}

  const clusters=fixture();
  clusters[1].gaps.push({channel:'frequency_peak',reason:'never_measured',openedAt:'2026-11-23T09:00:00+08:00'});
  const groups=mod.groupGaps(clusters);
  assert.deepEqual(groups.map(group=>group.channel),
    ['model_repeat','capacity_unreadable','soc_cross_model','frequency_peak']);
  const extra=groups[3];
  assert.match(extra.title,/未归类/);
  assert.match(extra.title,/frequency_peak/);
  assert.equal(extra.items[0].clusterId,'cluster-b');
});

test('capacities 为空渲染成「读不到」，不是空白',async t=>{
  const mod=await panel();
  if(!mod){t.skip('打包不可用');return;}

  assert.equal(mod.capacitiesText(''),'读不到');
  assert.equal(mod.capacitiesText('   '),'读不到');
  assert.equal(mod.capacitiesText(null),'读不到');
  assert.equal(mod.capacitiesText(undefined),'读不到');
  assert.equal(mod.capacitiesText('160/498/1024'),'160/498/1024');

  const empty=mod.render('ExpectationTable',{expectations:[{
    model:'MI 8', device:'dipper', socKey:'sdm845', coreSet:'0x802+0x803',
    capacities:'', cmaMiB:200, samples:2, conflicts:[], measuredAt:'2026-11-27T09:00:00+08:00',
  }]});
  // 表尾那句解释里也含「读不到」，所以按单元格断句：<span class="muted">读不到</span> 只该出现一次。
  assert.equal((empty.match(/<span class="muted">读不到<\/span>/g)??[]).length,1,
    '空 capacities 没有渲染成「读不到」');
  assert(empty.includes('MI 8'));
  assert(empty.includes('200 MiB'));

  const readable=mod.render('ExpectationTable',{expectations:[{
    model:'MI 8', device:'dipper', socKey:'sdm845', coreSet:'0x802+0x803',
    capacities:'160/498/1024', cmaMiB:200, samples:2, conflicts:[], measuredAt:'2026-11-27T09:00:00+08:00',
  }]});
  assert(readable.includes('160/498/1024'));
  assert.equal((readable.match(/<span class="muted">读不到<\/span>/g)??[]).length,0,
    '读得到的时候反而说了「读不到」');
});

test('conflicts 非空被标成冲突，空的不冒充一致结论之外的别的东西',async t=>{
  const mod=await panel();
  if(!mod){t.skip('打包不可用');return;}

  assert.equal(mod.conflictText(['cpu_capacity','cma_total']),'cpu_capacity、cma_total');
  assert.equal(mod.conflictText([]),'');
  assert.equal(mod.conflictText(undefined),'');

  const html=mod.render('ExpectationTable',{expectations:[
    {model:'MI 8', device:'dipper', socKey:'sdm845', coreSet:'0x802+0x803', capacities:'160/498/1024',
      cmaMiB:200, samples:3, conflicts:['cpu_capacity','cma_total'], measuredAt:'2026-11-27T09:00:00+08:00'},
    {model:'MI 9 SE', device:'sirius', socKey:'sdm845', coreSet:'0x802+0x803', capacities:'277/832/1024',
      cmaMiB:488, samples:2, conflicts:[], measuredAt:'2026-11-27T09:00:00+08:00'},
  ]});
  assert.equal((html.match(/data-conflict="true"/g)??[]).length,1,'有冲突的行没被标出来');
  assert.equal((html.match(/data-conflict="false"/g)??[]).length,1,'没有冲突的行被标成了冲突');
  assert(html.includes('冲突：cpu_capacity、cma_total'),'冲突通道没有写在行里');
  assert(html.includes('一致'));
});

test('0 簇不崩：三组空队列、统计全零、空态有话说',async t=>{
  const mod=await panel();
  if(!mod){t.skip('打包不可用');return;}

  const groups=mod.groupGaps([]);
  assert.equal(groups.length,3);
  assert.deepEqual(groups.map(group=>group.items.length),[0,0,0]);
  assert.deepEqual(mod.clusterTotals([]),{clusters:0,openGaps:0,expectations:0});

  const queue=mod.render('GapQueue',{groups});
  for(const title of titles(groups))assert(queue.includes(title),'空队列没有画出组标题：'+title);
  assert(queue.includes('这一组目前没有缺口'));

  const table=mod.render('ClusterTable',{clusters:[]});
  assert(table.includes('还没有硬件簇'));

  const expectations=mod.render('ExpectationTable',{expectations:[]});
  assert(expectations.includes('还没有机型期望值'));
});

test('统计条三个数：簇、未关闭缺口、机型期望值',async t=>{
  const mod=await panel();
  if(!mod){t.skip('打包不可用');return;}

  assert.deepEqual(mod.clusterTotals(fixture()),{clusters:2,openGaps:4,expectations:1});
  assert.equal(mod.openGapCount(fixture()[1]),1);
  assert.equal(mod.gpuFamilyCount(fixture()[0]),1);
  assert.equal(mod.gpuFamilyCount(fixture()[1]),0);
});

test('缺口队列的渲染顺序与分组顺序一致',async t=>{
  const mod=await panel();
  if(!mod){t.skip('打包不可用');return;}

  const groups=mod.groupGaps(fixture());
  const html=mod.render('GapQueue',{groups});
  const positions=titles(groups).map(title=>html.indexOf(title));
  assert(positions.every(position=>position>=0),'有组标题没渲出来');
  assert.deepEqual([...positions].sort((left,right)=>left-right),positions,'DOM 顺序和分组顺序不一致');
  // 每条缺口都要落在屏幕上：簇名 + clusterKey 都在。
  assert(html.includes('Snapdragon 710'));
  assert(html.includes('sdm710|0x802+0x803'));
  assert(html.includes('sdm845|0x802+0x803'));
});

test('重算结果用一句话回显，截断时说出来',async t=>{
  const mod=await panel();
  if(!mod){t.skip('打包不可用');return;}

  const full=mod.rebuildSentence({scannedReports:49,clusters:8,gapsOpened:17,gapsClosed:21,expectations:8});
  assert(full.includes('49 份报告'));
  assert(full.includes('8 个簇'));
  assert(full.includes('新开缺口 17 条、关闭 21 条'));
  assert(!full.includes('只处理了最近'));

  const cut=mod.rebuildSentence({scannedReports:20000,clusters:8,gapsOpened:0,gapsClosed:0,expectations:8,limit:20000,truncated:true});
  assert(cut.includes('只处理了最近 20,000 份'));
});

// 陈旧提示：空串表示「不说」，非空必须同时给出「缺了几份」和「怎么修」。
// 这三件事缺一件，读者就会把「表旧了」读成「有设备没归属」或者「系统坏了」。
test('stale banner stays silent when fresh and names the fix when stale',async()=>{
  const mod=await panel();
  assert.equal(mod.staleBanner(0,''),'');
  assert.equal(mod.staleBanner(undefined,undefined),'');
  assert.equal(mod.staleBanner(-2,'x'),'');

  const text=mod.staleBanner(3,'簇表比库里的报告旧：有报告是在上次重算之后入库的，下面这些计数暂不包含它们。');
  assert(text.includes('簇表比库里的报告旧'),'必须点明是哪张表旧了');
  assert(text.includes('3 份待纳入'),'必须给出缺了几份');
  assert(text.includes('重算'),'必须给出修法');

  // 后端没给 hint 时前端要能自己说清，而不是显示一个空的「数据不是最新的：」。
  const fallback=mod.staleBanner(1,undefined);
  assert(fallback.includes('簇表比库里的报告旧'));
  assert(fallback.includes('1 份待纳入'));
});
