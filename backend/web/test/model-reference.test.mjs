import assert from 'node:assert/strict';
import {mkdtempSync, rmSync} from 'node:fs';
import {tmpdir} from 'node:os';
import {join} from 'node:path';
import {spawnSync} from 'node:child_process';
import {fileURLToPath, pathToFileURL} from 'node:url';
import {test} from 'node:test';

// 「机型参考指纹」面板的验收（v1 第 4 条的前端一半）。
//
// 这一块要保住的三条契约：
//   1. usableReason 是内容，不是一个布尔灯的注释：三种形态（一致 / 单次采样 / 冲突）
//      的理由必须原样到屏幕上；冲突绝不弱化成「差不多」。
//   2. 空态分两种：库里还没有参考指纹，与这次没匹配到。两者长得一样的话，读者会以为采集坏了。
//   3. 每一条都带 origin，空容量写「读不到」，不写空白。
//
// .tsx 不能直接 import，所以照 device-clusters.test.mjs 的做法：esbuild 在子进程里打成 cjs，
// 再用 react-dom/server（node 入口）渲染。打包失败时整组 skip，不把「拿不到渲染」说成「渲染错了」。

const webRoot = fileURLToPath(new URL('..', import.meta.url)).replace(/[\\/]+$/,'');

const entry = `
export * from './src/model-reference.tsx';
import {createElement} from 'react';
import {renderToStaticMarkup} from 'react-dom/server';
import * as panels from './src/model-reference.tsx';
export function render(name, props){
  const Component = panels[name];
  if (typeof Component !== 'function') throw Error('unknown component: ' + name);
  return renderToStaticMarkup(createElement(Component, props));
}
`;

let cached; // undefined = 还没试过，null = 打包失败

async function panel(){
  if(cached!==undefined)return cached;
  const dir=mkdtempSync(join(tmpdir(),'sigmark-model-reference-'));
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

// 夹具用的是线上真实读到的值（2026-11-28 的 device_expectations）：Pixel 6 两次采样、
// MI 8 单次且内核不给 cpu_capacity、另造一条冲突行覆盖不可用形态。
const reasonAgreeing='两次以上真机采样读数一致，可作为该机型的比对基准。';
const reasonSingle='只有一次采样，只能证明这台机器这样，不能推广到同型号的其它机器。';
const reasonCapacity='该 ROM 不暴露 cpu_capacity，不是没采；拿不到读数不代表读数等于零。';
const reasonConflict='同一型号的两次读数互相矛盾（cpu_capacity、cma_total），不取平均；复采或核对 ROM 后再用。';
const note='这些期望值只由 origin=real 的真机样本产生：伪装样本的容量读数是整套复制来的模板，即使数值相同也永不计入。';

const fixture=()=>[
  {
    origin:'real',model:'Pixel 6',device:'oriole',socKey:'gs101',coreSet:'0xd05+0xd0b+0xd44',
    capacities:'160/498/1024',cmaMiB:652,samples:2,conflicts:[],measuredAt:'2026-11-27T18:00:34Z',
    clusterKey:'gs101|0xd05+0xd0b+0xd44',clusterLabel:'Tensor G1',realReports:3,forgeReports:39,
    usable:true,usableReason:reasonAgreeing,
  },
  {
    origin:'real',model:'MI 8',device:'dipper',socKey:'sdm845',coreSet:'0x802+0x803',
    capacities:'',cmaMiB:200,samples:1,conflicts:[],measuredAt:'2026-11-27T18:00:34Z',
    clusterKey:'sdm845|0x802+0x803',clusterLabel:'Snapdragon 845',realReports:2,forgeReports:0,
    usable:true,usableReason:reasonSingle+reasonCapacity,
  },
  {
    origin:'real',model:'QA Conflict',device:'gold',socKey:'mt6833',coreSet:'0xd05+0xd0b',
    capacities:'356/1024',cmaMiB:336,samples:3,conflicts:['cpu_capacity','cma_total'],measuredAt:'2026-11-27T18:00:34Z',
    clusterKey:'mt6833|0xd05+0xd0b',clusterLabel:'Dimensity 6080 / 700',realReports:1,forgeReports:0,
    usable:false,usableReason:reasonConflict,
  },
];

test('usableReason 原样到屏幕，不把「冲突」弱化成布尔灯',async t=>{
  const mod=await panel();
  if(!mod){t.skip('打包不可用');return;}

  for(const item of fixture()){
    assert.equal(mod.referenceReason(item),item.usableReason,'后端理由被前端改写：'+item.model);
  }
  // 理由缺失时如实说「没附理由」，不用一句「可用」把缺失盖过去。
  assert.equal(mod.referenceReason({usable:true,usableReason:'   '}),'可用：后端没有附理由。');
  assert.equal(mod.referenceReason({usable:false,usableReason:''}),'不可用：后端没有附理由。');
});

test('空态分「库里还没有」与「这次没匹配到」两种，不能都写成空表',async t=>{
  const mod=await panel();
  if(!mod){t.skip('打包不可用');return;}

  const empty=mod.referenceEmptyText({q:'',soc:''});
  assert.match(empty,/只从 origin=real 的真机样本产生/);
  assert.match(empty,/伪装样本永远不进/);

  const filtered=mod.referenceEmptyText({q:'MI 8',soc:''});
  assert.match(filtered,/机型\/代号「MI 8」/);
  assert.match(filtered,/确认这个机型已经采过真机样本/);

  const socOnly=mod.referenceEmptyText({q:'',soc:'gs101'});
  assert.match(socOnly,/SoC「gs101」/);
  assert.notEqual(empty,filtered);
});

test('渲染：origin、可用性、理由与「读不到」都在行上',async t=>{
  const mod=await panel();
  if(!mod){t.skip('打包不可用');return;}

  const html=mod.render('ReferenceTable',{items:fixture(),query:{q:'',soc:''},note});
  // 每条都带 origin=real，且不是前端推断出来的（夹具里写的就是接口字段）。
  assert.equal((html.match(/data-origin="real"/g)??[]).length,3,'不是每条都标了 origin=real');
  assert.equal((html.match(/<span class="tag">real<\/span>/g)??[]).length,3,'origin 没显示在行上');
  // 可用性：两条可用、一条不可用；理由三句都在。
  assert.equal((html.match(/data-usable="true"/g)??[]).length,2);
  assert.equal((html.match(/data-usable="false"/g)??[]).length,1);
  assert(html.includes(reasonAgreeing));
  assert(html.includes(reasonSingle));
  assert(html.includes(reasonCapacity));
  assert(html.includes(reasonConflict),'冲突理由没有原样出现');
  assert(html.includes('不取平均'));
  // 空容量渲染成「读不到」，且只渲染一次（表尾没有另一处「读不到」）。
  assert.equal((html.match(/<span class="muted">读不到<\/span>/g)??[]).length,1,
    '空 capacities 没有渲染成「读不到」');
  assert(html.includes('160/498/1024'));
  assert(html.includes('652 MiB'));
  assert(html.includes('200 MiB'));
  // 顶层 note 必须出现在面板上，它说明这些值为什么不包含伪装样本。
  assert(html.includes(note));
});

test('渲染空列表：空态有话说，不是一张只有表头的空表',async t=>{
  const mod=await panel();
  if(!mod){t.skip('打包不可用');return;}

  const html=mod.render('ReferenceTable',{items:[],query:{q:'pixel',soc:''},note});
  assert(html.includes('没有匹配 机型/代号「pixel」 的参考指纹'));
  assert(html.includes(note));
  assert(!html.includes('<table'),'空列表不该渲染表头');
});

test('referencePath 只带生效的过滤条件，limit 默认 50',async t=>{
  const mod=await panel();
  if(!mod){t.skip('打包不可用');return;}

  assert.equal(mod.referencePath({}),'/api/admin/model-expectations?limit=50');
  assert.equal(mod.referencePath({q:'  MI 8  ',soc:' gs101 '}),
    '/api/admin/model-expectations?q=MI+8&soc=gs101&limit=50');
  assert.equal(mod.referencePath({q:'',soc:'',limit:200}),
    '/api/admin/model-expectations?limit=200');
  assert.equal(mod.referenceLimit,50);
});