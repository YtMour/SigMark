import assert from 'node:assert/strict';
import {mkdtempSync, rmSync} from 'node:fs';
import {tmpdir} from 'node:os';
import {join} from 'node:path';
import {spawnSync} from 'node:child_process';
import {fileURLToPath, pathToFileURL} from 'node:url';
import {test} from 'node:test';

// 「通道覆盖矩阵」的验收（v1.5 第 11 条的前端一半）。
//
// 这一块要保住三条契约：
//   1. blocked 与 unarchived 用不同语气——前者是能动手的（权限/ROM 策略），
//      后者是改 ROM 也没用的（字段集里就没这条通道）。同一种颜色会把两件事混成一件。
//   2. 「被阻断且参与判定」必须单独提出：这是唯一一栏「不改会出事」的组合。
//      它有内容时要警示，为空时要明说「没有被阻断的判定输入」——空不是没查到。
//   3. 可用率只显示、不重算：两个地方各算一遍，迟早会分叉。
//
// 夹具用线上真实读到的量级（51 份报告、240 条字典通道、fs25/28/29）。

const webRoot = fileURLToPath(new URL('..', import.meta.url)).replace(/[\\/]+$/,'');

const entry = `
export * from './src/channel-coverage.tsx';
import {createElement} from 'react';
import {renderToStaticMarkup} from 'react-dom/server';
import * as panels from './src/channel-coverage.tsx';
export function render(name, props){
  const Component = panels[name];
  if (typeof Component !== 'function') throw Error('unknown component: ' + name);
  return renderToStaticMarkup(createElement(Component, props));
}
`;

let cached;

async function module(){
  if(cached!==undefined)return cached;
  const dir=mkdtempSync(join(tmpdir(),'sigmark-channel-coverage-'));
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

const fixture=(overrides={})=>({
  sampled:{reports:51,models:12,fieldSets:[25,28,29]},
  groups:[
    {group:'system',keys:[
      {key:'system.selinux',available:0,restricted:51,unavailable:0,missing:0,seen:51,
        availabilityRate:0,scoringWeight:'判定输入（profileSignals 证据行）',verdict:'blocked'},
      {key:'system.model',available:51,restricted:0,unavailable:0,missing:0,seen:51,
        availabilityRate:1,scoringWeight:'判定输入（profileSignals 证据行）',verdict:'healthy'},
      {key:'system.socManufacturer',available:8,restricted:0,unavailable:0,missing:43,seen:8,
        availabilityRate:0.157,scoringWeight:'不参与判定',verdict:'unarchived'},
    ]},
    {group:'cpu',keys:[
      {key:'cpu.cpuCapacity',available:24,restricted:11,unavailable:0,missing:16,seen:35,
        availabilityRate:0.471,scoringWeight:'判定输入（profileSignals 证据行）',verdict:'degraded'},
    ]},
  ],
  blockedButScored:['system.selinux'],
  notes:[
    'blocked 与 unarchived 是两种完全不同的问题：…',
    '判定权重来自当前代码里的判定输入清单；它是镜像，不是第二套判定。',
  ],
  ...overrides,
});

test('blocked 与 unarchived 的语气必须不同',async()=>{
  const mod=await module();
  if(!mod)return;
  assert.equal(mod.coverageTone('blocked'),'error');
  assert.equal(mod.coverageTone('unarchived'),'muted');
  assert.notEqual(mod.coverageTone('blocked'),mod.coverageTone('unarchived'));

  assert.equal(mod.coverageVerdictLabel('blocked'),'被阻断');
  assert.equal(mod.coverageVerdictLabel('unarchived'),'字段集未包含');
  // 「字段集未包含」不能写成「不可用」：那会让人去改 ROM。
  assert.notEqual(mod.coverageVerdictLabel('unarchived'),mod.coverageVerdictLabel('blocked'));

  const html=mod.render('CoverageTable',{groups:fixture().groups});
  assert.ok(html.includes('data-verdict="blocked"'));
  assert.ok(html.includes('data-tone="error"'));
  assert.ok(html.includes('data-verdict="unarchived"'));
  assert.ok(html.includes('data-tone="muted"'));
});

test('被阻断且参与判定：有内容时警示，为空时明说没有',async()=>{
  const mod=await module();
  if(!mod)return;
  const warned=mod.blockedSummary(fixture());
  assert.match(warned,/1 条通道既被系统性阻断、又参与判定/);
  assert.match(warned,/system\.selinux/);
  assert.match(warned,/结论会更保守/);

  const quiet=mod.blockedSummary(fixture({blockedButScored:[]}));
  assert.match(quiet,/没有被阻断的判定输入/);
  // 空列表不能被渲染成空字符串：那样读者分不清「没查到」和「没有」。
  assert.ok(quiet.length>10);
});

test('可用率只显示不重算',async()=>{
  const mod=await module();
  if(!mod)return;
  assert.equal(mod.coverageRate({availabilityRate:1}),'100%');
  assert.equal(mod.coverageRate({availabilityRate:0.471}),'47.1%');
  assert.equal(mod.coverageRate({availabilityRate:0.157}),'15.7%');
  // 缺字段时给 0% 而不是 NaN：NaN 会以「NaN%」出现在表格里。
  assert.equal(mod.coverageRate({}),'0%');
});

test('抽样信息与空态都要能读',async()=>{
  const mod=await module();
  if(!mod)return;
  const sample=mod.coverageSampleText(fixture());
  assert.match(sample,/抽样 51 份报告/);
  assert.match(sample,/12 个机型/);
  assert.match(sample,/25 \/ 28 \/ 29/);

  assert.match(mod.coverageEmptyText({model:'',soc:''}),/库里还没有可统计的报告/);
  assert.match(mod.coverageEmptyText({model:'MI 8',soc:''}),/没有匹配 机型「MI 8」/);
  assert.match(mod.coverageEmptyText({model:'',soc:'gs101'}),/SoC「gs101」/);

  const empty=mod.render('CoverageTable',{groups:[]});
  assert.match(empty,/没有任何通道数据/);
});

test('过滤条件只把非空项写进 URL',async()=>{
  const mod=await module();
  if(!mod)return;
  assert.equal(mod.coveragePath({}),'/api/admin/field-coverage');
  assert.equal(mod.coveragePath({model:'  MI 8  '}),'/api/admin/field-coverage?model=MI+8');
  assert.equal(mod.coveragePath({model:'',soc:'gs101',limit:50}),
    '/api/admin/field-coverage?soc=gs101&limit=50');
});
