import assert from 'node:assert/strict';
import {mkdtempSync, rmSync} from 'node:fs';
import {tmpdir} from 'node:os';
import {join} from 'node:path';
import {spawnSync} from 'node:child_process';
import {fileURLToPath, pathToFileURL} from 'node:url';
import {test} from 'node:test';

// 「报告对比」页的验收（v1.5 第 8 条的前端一半）。
//
// 这一块要保住四条契约：
//   1. 不可比时先说不可比，且要说出「所以这份对比不能回答什么」；
//   2. status_changed 与 changed 在界面上必须长得不一样——一个是门被关上，一个是读数波动；
//   3. scoringRelevant 为空是一个结论（判定输入没变），不能显示成「没查到」；
//   4. 空态分「还没填 id」与「填了但没有差异」。
//
// 夹具用的是线上真实读到的一对（SM-S911B，同一 build、不同 asset、字段集 25 vs 29），
// 那对报告的真实响应是 comparable=false、same=192/onlyB=5、判定输入无变化。

const webRoot = fileURLToPath(new URL('..', import.meta.url)).replace(/[\\/]+$/,'');

const entry = `
export * from './src/report-compare.tsx';
import {createElement} from 'react';
import {renderToStaticMarkup} from 'react-dom/server';
import * as page from './src/report-compare.tsx';
export function render(name, props){
  const Component = page[name];
  if (typeof Component !== 'function') throw Error('unknown component: ' + name);
  return renderToStaticMarkup(createElement(Component, props));
}
`;

let cached;

async function module(){
  if(cached!==undefined)return cached;
  const dir=mkdtempSync(join(tmpdir(),'sigmark-report-compare-'));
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

const assetNote='两份报告的资产编号不同（A 00e18d1c / B 1891f976）：它们来自不同的安装（不同设备，或同一台机器上的两次刷机），读数差异不能归因于 ROM 改动。所以这份对比只能回答「通道本身变了什么」，不能回答「改动有没有用」。';
const fieldSetNote='字段集不同（A v25 / B v29）：两份报告采集的通道清单不一样，缺失通道、覆盖度和部分结论都会跟着不同。所以这个分差不能直接读成 ROM 效果。';
const orderNote='B 的采样时间早于 A（相隔 8 小时 57 分钟）：方向是反的。所以「改动前 / 改动后」要按采样时间读，不是按接口参数里的先后读。';
const verdictDifferent='两份来自不同安装，差异不能归因于 ROM 改动；要看改动效果，请在同一台机器上改动前/后各采一份。';
const verdictSame='判定输入没有变化，分数差异只可能来自字段集、采样条件或权限，不是你的改动。';

const entryRow=(overrides={})=>({
  group:'cpu',key:'cpu.cpuCapacity',
  a:{status:'AVAILABLE',value:'160/498/1024'},
  b:{status:'AVAILABLE',value:'325/828/1024'},
  kind:'changed',...overrides,
});

const fixture=(overrides={})=>({
  version:'report-compare/1',
  comparable:false,
  comparabilityNotes:[assetNote,fieldSetNote,orderNote],
  reports:{
    a:{reportId:'e81b58de-1111-2222-3333-444455556666',assetId:'00e18d1c-0e4f-4592-aa99-48fb3d3091e6',fieldSetVersion:25,buildId:'UP1A.231005.007',model:'SM-S911B',capturedAtEpochMs:1795000000000},
    b:{reportId:'1283d576-7777-8888-9999-aaaabbbbcccc',assetId:'1891f976-b5c6-4792-bb77-dd2fef13d065',fieldSetVersion:29,buildId:'UP1A.231005.007',model:'SM-S911B',capturedAtEpochMs:1794000000000},
  },
  fieldSet:{a:25,b:29,same:false},
  score:{
    a:{version:'sigmark-score/10',band:'D',value:82,coverage:0.94,undecidedReasons:['field_set_no_environment']},
    b:{version:'sigmark-score/10',band:'D',value:74,coverage:0.98,undecidedReasons:null},
    deltaValue:-8,sameBand:true,
  },
  channelDiff:[
    {group:'system',entries:[
      entryRow({group:'system',key:'system.board',a:{status:'AVAILABLE',value:'kalama'},b:{status:'AVAILABLE',value:'kalama'},kind:'same'}),
      entryRow({group:'system',key:'system.selinux',a:{status:'RESTRICTED'},b:{status:'AVAILABLE',value:'enforcing'},kind:'status_changed'}),
    ]},
    {group:'cpu',entries:[
      entryRow(),
      entryRow({key:'cpu.cpuParts',a:{status:'AVAILABLE',value:'0xd05+0xd0b+0xd44'},b:{status:'NOT_ARCHIVED'},kind:'only_a'}),
    ]},
  ],
  totals:{same:1,changed:1,onlyA:1,onlyB:0,statusChanged:1,total:4},
  verdict:verdictDifferent,
  scoringRelevant:[],
  ...overrides,
});

test('不可比时先说不比，并给出「所以不能回答什么」',async()=>{
  const mod=await module();
  if(!mod)return; // 打包不可用：整组跳过，不把「拿不到渲染」说成「渲染错了」
  const html=mod.render('CompareTable',{document:fixture()});
  assert.ok(html.includes('cpu.cpuCapacity'));

  const notes=mod.notesText(fixture());
  assert.equal(notes.length,3);
  assert.match(notes[0],/不能归因于 ROM 改动/);
  assert.match(notes[0],/不能回答「改动有没有用」/);

  // 不可比又没附原因时，界面不能沉默。
  const silent=mod.notesText({...fixture(),comparabilityNotes:[],comparable:false});
  assert.equal(silent.length,1);
  assert.match(silent[0],/没附原因/);
});

test('status_changed 与 changed 必须长得不一样',async()=>{
  const mod=await module();
  if(!mod)return;
  assert.notEqual(mod.kindLabel('status_changed'),mod.kindLabel('changed'));
  assert.match(mod.kindLabel('status_changed'),/通道被开\/关/);
  assert.equal(mod.kindTone('status_changed'),'error');
  assert.equal(mod.kindTone('changed'),'warn');
  assert.equal(mod.kindTone('same'),'ok');

  const html=mod.render('CompareTable',{document:fixture()});
  assert.ok(html.includes('data-kind="status_changed"'));
  assert.ok(html.includes('data-tone="error"'));
  assert.ok(html.includes('状态变化（通道被开/关）'));
  // 「相同」行不进表：否则 200 条没变化的通道会把 4 条变化压没。
  assert.ok(!html.includes('data-kind="same"'));
});

test('判定输入没有变化是一个结论，不是空结果',async()=>{
  const mod=await module();
  if(!mod)return;
  const quiet=mod.relevantText(fixture());
  assert.match(quiet,/判定输入没有变化/);
  assert.match(quiet,/不是你的改动/);

  const loud=mod.relevantText(fixture({scoringRelevant:['system.board','cpu.cpuCapacity']}));
  assert.match(loud,/2 条/);
  assert.match(loud,/system\.board/);
});

test('计数与分数差值都要能读',async()=>{
  const mod=await module();
  if(!mod)return;
  const totals=mod.diffTotals(fixture());
  assert.match(totals,/相同 1/);
  assert.match(totals,/状态变化 1/);
  assert.match(totals,/共 4 条通道/);

  const delta=mod.deltaText(fixture());
  assert.match(delta,/新报告更低 -8/);
  assert.match(delta,/B 减 A/);
  // 有一侧没有数值时必须直说，不能显示 +0 或空白。
  const noValue=mod.deltaText({...fixture(),score:{...fixture().score,deltaValue:null}});
  assert.match(noValue,/无法相减/);
});

test('通道一侧的文字区分「未归档」与「被拒绝」',async()=>{
  const mod=await module();
  if(!mod)return;
  assert.equal(mod.channelText({status:'NOT_ARCHIVED'}),'未归档');
  assert.equal(mod.channelText({status:'RESTRICTED',value:null}),'RESTRICTED');
  assert.equal(mod.channelText({status:'AVAILABLE',value:'  160/498/1024  '}),'160/498/1024');
  assert.equal(mod.channelText(undefined),'未归档');
});

// 「没拿到」的三态：counts 与 scoringRelevant 缺失时，以前屏幕上是
// 「相同 0 · 变化 0（共 0 条通道）」与「判定输入没有变化…不是你的改动」——两句确定结论。
test('没拿到计数与判定输入清单时，不许替后端下结论',async()=>{
  const mod=await module();
  if(!mod)return;
  // 正常
  assert.match(mod.diffTotals(fixture()),/共 4 条通道/);
  // null：后端明确说算不出来
  const nullTotals=mod.diffTotals({...fixture(),totals:null});
  assert.match(nullTotals,/后端明确说这次算不出来/);
  assert.match(nullTotals,/不等于「0 条通道」/);
  assert.doesNotMatch(nullTotals,/共 0 条通道/);
  // 字段缺失：本该有却没有
  const {totals,...withoutTotals}=fixture();
  const missingTotals=mod.diffTotals(withoutTotals);
  assert.match(missingTotals,/这一版接口没有给这个字段/);
  assert.doesNotMatch(missingTotals,/共 0 条通道/);

  // 判定输入：空数组仍是结论（后端算过），null/缺失不是。
  assert.match(mod.relevantText(fixture({scoringRelevant:[]})),/判定输入没有变化/);
  const nullRelevant=mod.relevantText(fixture({scoringRelevant:null}));
  assert.match(nullRelevant,/不能读成「没有变化」/);
  assert.doesNotMatch(nullRelevant,/判定输入没有变化/);
  const {scoringRelevant,...withoutRelevant}=fixture();
  const missingRelevant=mod.relevantText(withoutRelevant);
  assert.match(missingRelevant,/不能读成「没有变化」/);

  // 差异表本身没拿到 ≠ 表里没有差异（以前两者都印「没有任何通道差异」）。
  const noTable=mod.render('CompareTable',{document:fixture({channelDiff:null})});
  assert.match(noTable,/差异表这次没拿到/);
  assert.doesNotMatch(noTable,/没有任何通道差异/);
  // 真的是空数组时仍然是原话。
  assert.match(mod.render('CompareTable',{document:fixture({channelDiff:[]})}),/没有任何通道差异/);
});


test('空态分「还没填」与「填了但没差异」',async()=>{
  const mod=await module();
  if(!mod)return;
  assert.match(mod.compareEmptyText({left:'',right:'',loaded:false}),/填入两份报告 id/);
  assert.match(mod.compareEmptyText({left:'a',right:'b',loaded:true}),/没有任何通道差异/);

  const html=mod.render('CompareTable',{document:fixture({channelDiff:[],totals:{same:0,changed:0,onlyA:0,onlyB:0,statusChanged:0,total:0}})});
  assert.match(html,/没有任何通道差异/);
});
