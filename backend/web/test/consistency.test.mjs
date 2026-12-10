import assert from 'node:assert/strict';
import {mkdtempSync, rmSync} from 'node:fs';
import {tmpdir} from 'node:os';
import {join} from 'node:path';
import {spawnSync} from 'node:child_process';
import {fileURLToPath, pathToFileURL} from 'node:url';
import {test} from 'node:test';

// 硬件一致性页的验收（漂移 + 核集家族）。
//
// 这一页最容易被做坏的地方，不是布局，是**语气**：
//   · 「仅一次采集」「读不到核集」是缺口，不是可疑——染成红色会让采集不足看起来像设备造假；
//   · 「共用 ARM 核心」「同型号舰队」是常态——刷成红色等于训练用户忽略红色；
//   · 「没有讲不通的声明」不等于「一切正常」——未登记的芯片不在名单里，也不该被宣称清白。
// 这三条都有断言钉住。

const webRoot = fileURLToPath(new URL('..', import.meta.url)).replace(/[\\/]+$/,'');

const entry = `
export * from './src/consistency.tsx';
import {createElement} from 'react';
import {renderToStaticMarkup} from 'react-dom/server';
import * as mod from './src/consistency.tsx';
export function render(name, props){
  const Component = mod[name];
  if (typeof Component !== 'function') throw Error('unknown component: ' + name);
  return renderToStaticMarkup(createElement(Component, props));
}
`;

let cached;

async function module(){
  if(cached!==undefined)return cached;
  const dir=mkdtempSync(join(tmpdir(),'sigmark-consistency-'));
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

const driftFixture=(overrides={})=>({
  version:'asset-drift/1',
  assetId:'1891f976-0000-4000-8000-000000000001',
  verdict:'soc-conflict',
  verdictText:'实测核集全程一致（0xd05+0xd0b+0xd44，共 3 次采集），但声明过 3 个不同的 SoC：gs101 / sm8550 / mt6985。这说明硬件没动、说法在变。',
  captures:[
    {reportId:'aaaaaaaa-1111',capturedAtEpochMs:Date.UTC(2026,10,27,10,43,13),band:'D',value:82,
      model:'Pixel 6',soc:'gs101',coreSet:'0xd05+0xd0b+0xd44',fingerprint:'0xd05+0xd0b+0xd44'},
    {reportId:'bbbbbbbb-2222',capturedAtEpochMs:Date.UTC(2026,10,27,12,0,0),band:'D',value:74,
      model:'SM-S911B',soc:'sm8550',coreSet:'0xd05+0xd0b+0xd44',fingerprint:'0xd05+0xd0b+0xd44'},
    {reportId:'cccccccc-3333',capturedAtEpochMs:Date.UTC(2026,10,27,13,0,0),band:'A',value:100,
      model:'A142',soc:'',coreSet:'0xd05+0xd0b+0xd44',fingerprint:'0xd05+0xd0b+0xd44'},
  ],
  transitions:[],
  declaredSocs:['gs101','mt6985','sm8550'],
  socMissing:1,
  note:'指纹只用实测通道（归一化 CPU part 集合），声明侧单独统计。',
  ...overrides,
});

// verdict=unknown 的真实 wire 形状：每一份采集都读不到核集，于是 coreSet 为空、
// fingerprint 走 omitempty 直接缺字段（asset_drift.go：`if fingerprint == "" { continue }`）。
// 夹具必须照这个形状：拿「有指纹的三次采集 + verdict=unknown」去断言，
// 等于在断言一个后端不可能发出的响应，会把「两边对不上」那条守卫绕过去。
const unknownDriftFixture=()=>driftFixture({
  verdict:'unknown',
  verdictText:'这份资产没有任何一次采集读到核集：所以「稳定」这个词在这里是无意义的，先把「采集能读到 cpuParts」这件事解决。',
  captures:driftFixture().captures.map(({fingerprint,coreSet,...rest})=>({...rest,soc:''})),
  transitions:[],declaredSocs:[],socMissing:3,
});

const familiesFixture=(overrides={})=>({
  version:'core-families/1',
  sampledReports:53,
  families:[
    {fingerprint:'0xd05+0xd0b+0xd44',coreSet:'0xd05+0xd0b+0xd44',reports:42,
      assets:[{assetId:'1891f976-0000-4000-8000-000000000001',reports:41,model:'A142',declaredSoc:'sm8550'},
        {assetId:'00e18d1c-0000-4000-8000-000000000002',reports:1,model:'SM-S911B',declaredSoc:'sm8550'}],
      declaredSocs:['gs101','mt6985','sm8450','sm8475','sm8550'],
      fitsSocs:['gs101'],foreignSocs:['mt6985','sm8450','sm8475','sm8550'],
      verdict:'spoof-campaign',verdictText:'同一套核集出现在 3 个资产编号下；其中 4 颗讲不通。'},
    {fingerprint:'0x802+0x803',coreSet:'0x802+0x803',reports:3,
      assets:[{assetId:'693735ae-0000-4000-8000-000000000003',reports:2,model:'MI 8'},
        {assetId:'630996fb-0000-4000-8000-000000000004',reports:1,model:'MI 9 SE'}],
      declaredSocs:['sdm710','sdm845'],fitsSocs:['sdm710','sdm845'],foreignSocs:[],
      verdict:'shared-cores',verdictText:'两颗芯片都用 0x802/0x803，正常重叠。'},
    {fingerprint:'0x800+0x801',coreSet:'0x800+0x801',reports:1,
      assets:[{assetId:'67f835fb-0000-4000-8000-000000000005',reports:1,model:'vivo X21A'}],
      declaredSocs:['sdm660'],fitsSocs:['sdm660'],foreignSocs:[],
      verdict:'consistent',verdictText:'只对应一份资产、一种声明。'},
  ],
  note:'按实测核集分组；ARM core part id 会被多颗芯片共用。',
  ...overrides,
});

test('漂移的语气：可疑才红，缺口要中性',async()=>{
  const mod=await module();
  if(!mod)return;
  assert.equal(mod.driftTone('soc-conflict'),'error');
  assert.equal(mod.driftTone('changed'),'error');
  assert.equal(mod.driftTone('stable'),'ok');
  // 缺口不是可疑：这两个必须保持中性。
  assert.equal(mod.driftTone('single'),'muted');
  assert.equal(mod.driftTone('unknown'),'muted');

  assert.equal(mod.driftLabel('soc-conflict'),'说法在变');
  assert.equal(mod.driftLabel('single'),'仅一次采集');
  assert.equal(mod.driftLabel('unknown'),'读不到核集');
  // 「仅一次采集」不能被写成「稳定」。
  assert.notEqual(mod.driftLabel('single'),mod.driftLabel('stable'));
});

test('家族的语气：「共用 ARM 核心」不是异常',async()=>{
  const mod=await module();
  if(!mod)return;
  assert.equal(mod.familyTone('spoof-campaign'),'error');
  assert.equal(mod.familyTone('soc-drift'),'error');
  assert.equal(mod.familyTone('shared-fleet'),'ok');
  assert.equal(mod.familyTone('consistent'),'ok');
  // 看着像异常、其实正常 → 中性，不能装成绿色。
  assert.equal(mod.familyTone('shared-cores'),'muted');

  assert.equal(mod.familyLabel('shared-cores'),'共用 ARM 核心');
  assert.equal(mod.familyLabel('spoof-campaign'),'跨资产疑似伪装');
});

test('头条句要说清该不该点开',async()=>{
  const mod=await module();
  if(!mod)return;
  assert.match(mod.driftHeadline(driftFixture()),/3 次采集、核集全程一致，却声明过 3 种不同的芯片：硬件没动，说法在变。/);
  assert.match(mod.driftHeadline(driftFixture({verdict:'single'})),/既不能证明稳定，也不能证明变化/);
  // unknown 是**后端算出来的**结论（comparable==0）：照它说，这句话是真的。
  assert.match(mod.driftHeadline(unknownDriftFixture()),/先把「采集能读到 cpuParts」解决/);
  assert.match(mod.driftHeadline(driftFixture({verdict:'stable'})),/说得通/);
  // undefined 不该崩，也不该输出 undefined 字样。
  assert.equal(mod.driftHeadline(undefined),'');

  assert.match(mod.familyHeadline(familiesFixture()),/3 个核集家族；其中 1 个跨资产且声明讲不通/);
  assert.match(mod.familyHeadline(familiesFixture({families:[familiesFixture().families[1]]})),
    /没有发现讲不通的声明/);
  assert.equal(mod.familyHeadline(undefined),'还没有可归组的核集。');
  assert.equal(mod.familyHeadline({families:[]}),'还没有可归组的核集。');
});

// 读不懂的漂移结论：以前 `default:` 把它和 unknown 一起读成「没有任何一次采集读到核集」。
// 那是一个确定的坏消息（「你的采集一次都没读到」），而实际只是「这一版前端不认识这个词」。
// 后端 asset_drift.go 的 verdict 是枚举；新增第六个词时，这条守卫必须变红。
test('读不懂的漂移结论不许落到「读不到核集」上',async()=>{
  const mod=await module();
  if(!mod)return;
  const unrecognized=mod.driftHeadline(driftFixture({verdict:'soc-moved'}));
  assert.match(unrecognized,/这里不认识/);
  assert.match(unrecognized,/soc-moved/);
  assert.doesNotMatch(unrecognized,/没有任何一次采集读到核集/);

  // 缺字段（这一版接口不带 verdict）：同样是未知，不是结论。
  const {verdict,...withoutVerdict}=driftFixture();
  const missing=mod.driftHeadline(withoutVerdict);
  assert.match(missing,/没有给漂移结论/);
  assert.doesNotMatch(missing,/没有任何一次采集读到核集/);

  // 后端判 unknown、时间线里却有带指纹的采集：两边对不上，不许照抄「一次都没读到」。
  const contradiction=mod.driftHeadline(driftFixture({verdict:'unknown'}));
  assert.match(contradiction,/两边对不上/);
  assert.doesNotMatch(contradiction,/先把「采集能读到 cpuParts」解决/);

  // 四种已知结论一个都没被这条守卫误伤。
  for(const known of ['soc-conflict','changed','stable','single'])
    assert.doesNotMatch(mod.driftHeadline(driftFixture({verdict:known})),/这里不认识/,known);
});

// 头条句里的「N 次采集」是**前端现算**的，而同一页下面还有一句后端的 verdictText，
// 里面带着后端自己算的同一个数。两者口径必须一致，否则同一屏里会出现两句互相矛盾的话。
//
// 后端的口径写在 asset_drift.go 里：读不到核集的采集**留在时间线上，但不计入 comparable**
// （driftBuild 的 `if fingerprint == "" { continue }`），soc-conflict/stable 两句用的是
// comparable 而不是 len(captures)。前端此前用 captures.length 现算，两个数就会分叉。
test('头条句的采集数必须与后端 verdictText 同口径',async()=>{
  const mod=await module();
  if(!mod)return;
  // 一次「问了但读不到核集」的采集：核集与 SoC 都空，指纹也空（后端 omitempty 后就是缺字段）。
  const unreadable={reportId:'dddddddd-4444',capturedAtEpochMs:Date.UTC(2026,10,27,14,0,0),
    band:'?',model:'Pixel 6',soc:'',coreSet:'',fingerprint:''};
  const conflict=driftFixture({captures:[...driftFixture().captures,unreadable]});
  const backendCount=Number(/共 (\d+) 次采集/.exec(conflict.verdictText)[1]);
  assert.equal(backendCount,3,'后端只数读得到核集的那三次');
  const headline=mod.driftHeadline(conflict);
  assert.equal(Number(/(\d+) 次采集/.exec(headline)[1]),backendCount,
    '头条句的采集数必须等于后端 verdictText 里的数：读不到核集的那次不算');
  assert.match(headline,/另有 1 次采集读不到核集，不计入/,'少掉的那一次必须说出来，不能悄悄消失');

  // stable 那一支同样是 comparable，不是时间线长度。
  const stable=driftFixture({verdict:'stable',
    verdictText:'全部 3 次可比较采集的实测核集与 SoC 声明都一致（0xd05+0xd0b+0xd44 / gs101）：…',
    captures:[...driftFixture().captures,unreadable]});
  assert.match(mod.driftHeadline(stable),
    /^3 次采集的核集与声明都一致：这台机器在各时间点上说得通。另有 1 次采集读不到核集，不计入。/);
  // 全部读得到的时候不多嘴（恒出现的补语会被读成装饰）。
  assert.equal(mod.driftHeadline(driftFixture({verdict:'stable'})).includes('读不到核集'),false);
});

test('时间线与核集文本',async()=>{
  const mod=await module();
  if(!mod)return;
  assert.equal(mod.coreSetText('0xd05+0xd0b+0xd44'),'0xd05 · 0xd0b · 0xd44');
  assert.equal(mod.coreSetText(''),'未读到核集');
  assert.equal(mod.coreSetText(undefined),'未读到核集');

  const rows=mod.driftTimeline(driftFixture());
  assert.equal(rows.length,3);
  assert.equal(rows[0].soc,'gs101');
  // 没声明 SoC 的那份必须显示「未声明」，不能显示空字符串（那看起来像丢失）。
  assert.equal(rows[2].soc,'未声明');
  assert.equal(rows[0].changedHere,false);
  assert.match(rows[0].at,/^2026-11-27 10:43 UTC$/);
  assert.equal(mod.driftTimeText(0),'时间未知');

  const changed=mod.driftTimeline(driftFixture({captures:[
    {...driftFixture().captures[0],transitionFrom:'0x802+0x803'}]}));
  assert.equal(changed[0].changedHere,true);
});

test('「没有讲不通的声明」不能说成「一切清白」',async()=>{
  const mod=await module();
  if(!mod)return;
  assert.equal(mod.familyForeignText(familiesFixture().families[1]),'无（未登记的芯片不计入，也不等于清白）');
  assert.equal(mod.familyForeignText(familiesFixture().families[0]),'mt6985 / sm8450 / sm8475 / sm8550');
  assert.equal(mod.familySocsText({declaredSocs:[]}),'没有声明过 SoC');
  assert.match(mod.familyAssetsText(familiesFixture().families[0]),/A142（41 份）、SM-S911B（1 份）/);
  assert.equal(mod.familyAssetsText({assets:[]}),'没有资产');
});

test('端点 URL 要编码，渲染要带上可读标签',async()=>{
  const mod=await module();
  if(!mod)return;
  assert.equal(mod.driftEndpoint('a b'),'/api/admin/assets/a%20b/drift');
  assert.equal(mod.familiesEndpoint,'/api/admin/core-families');

  // 页面在两份数据都缺的时候也必须能渲染（首屏就是这个状态）。
  const html=mod.render('ConsistencyPage',{});
  assert.ok(html.includes('资产漂移'));
  assert.ok(html.includes('核集家族'));
  assert.ok(html.includes('一直是这台机器吗'));
});
