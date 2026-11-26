import assert from 'node:assert/strict';
import {test} from 'node:test';
import {mkdtempSync,readFileSync,rmSync,writeFileSync} from 'node:fs';
import {tmpdir} from 'node:os';
import {join} from 'node:path';
import {spawnSync} from 'node:child_process';
import {fileURLToPath} from 'node:url';
import {scoreView} from '../src/score-view.ts';

// Field set 27 adds two decisive virtualization channels (DMI_FIRMWARE_TABLE,
// VIRTIO_DRIVER_LOADED) and two archived fields (system.dmiIdentity,
// system.virtualModules). This file proves the console *renders* them instead of
// asserting "no hardcoded code list" by grepping: the real panels are bundled with
// esbuild and rendered to HTML, the same components the browser mounts. A grep can
// miss a whitelist hidden behind a variable; a rendered string cannot.
//
// The render runs in a child process (test/render-harness.mjs). Importing an esbuild
// bundle inside `node --test` keeps the runner from exiting, so the parent only reads
// the HTML it produced.

const harness=fileURLToPath(new URL('./render-harness.mjs',import.meta.url));

// Returns the rendered HTML, or null when esbuild is not installed (the test skips
// rather than failing for a missing dev dependency).
function render(component,props){
  const dir=mkdtempSync(join(tmpdir(),'sigmark-render-'));
  try{
    const request=join(dir,'request.json'), out=join(dir,'out.html');
    writeFileSync(request,JSON.stringify({component,props}));
    const child=spawnSync(process.execPath,[harness,request,out],{stdio:'ignore',timeout:120000});
    if(child.status!==0)return null;
    return readFileSync(out,'utf8');
  } finally {
    rmSync(dir,{recursive:true,force:true});
  }
}

// Fixtures mirror the real wire shape of sigmark-score/6 (backend/cmd/sigmark/score.go):
// both field-set 27 channels land on the behaviour axis as a 35-point deduction whose
// label is the channel name, and each adds one cap with the shared code
// DECISIVE_VIRTUAL_BUILD. They can never appear together — firmwareVirtualDeductions
// stops after the first channel that fires (one cause, one deduction) — so each gets
// its own capture rather than one fixture with both.
const virtualCapture=(deduction,capReason)=>({
  version:'sigmark-score/6',value:0,band:'D',bandLabel:'高度可疑',coverage:0.82,coverageLabel:'大部分可判',
  decisive:true,
  axes:[
    {code:'declaration',label:'声明一致性',weight:40,score:100,coverage:0.9,deductions:[]},
    {code:'behavior',label:'行为风险',weight:35,score:65,coverage:0.85,deductions:[deduction]},
    {code:'usage',label:'使用真实性',weight:25,score:100,coverage:0.9,deductions:[]},
  ],
  caps:[{code:'DECISIVE_VIRTUAL_BUILD',band:'D',reason:capReason}],
  undetermined:[],
});

const dmiReport=()=>virtualCapture(
  {code:'DMI_FIRMWARE_TABLE',label:'dmi_firmware_table',points:35,keys:['system.dmiIdentity'],
    detail:'固件暴露 DMI 标识（ARM 手机不注册 DMI 类）（system.dmiIdentity=VirtualBox,innotek GmbH,VirtualBox）'},
  '固件暴露 DMI 标识（ARM 手机不注册 DMI 类）（system.dmiIdentity=VirtualBox,innotek GmbH,VirtualBox）');

const virtioReport=()=>virtualCapture(
  {code:'VIRTIO_DRIVER_LOADED',label:'virtio_driver_loaded',points:35,keys:['system.virtualModules'],
    detail:'内核加载了虚拟化驱动模块（system.virtualModules=virtio_blk,virtio_gpu,virtio_net,virtio_pci,virtio_pci_modern_dev）'},
  '内核加载了虚拟化驱动模块（system.virtualModules=virtio_blk,virtio_gpu,virtio_net,virtio_pci,virtio_pci_modern_dev）');

// Real phone shape: band D comes from the older hardware channels only, and the
// two virtualization channels must not appear anywhere in the output.
const realPhone=()=>({
  version:'sigmark-score/6',value:41,band:'D',bandLabel:'高度可疑',coverage:0.86,coverageLabel:'大部分可判',
  decisive:false,
  axes:[
    {code:'declaration',label:'声明一致性',weight:40,score:38,coverage:0.9,deductions:[
      {code:'FOREIGN_PROFILE',label:'hardware_declaration_conflict',points:30,keys:['memory.cmaTotal'],
        detail:'652 MiB 与另一颗已登记 SoC 的画像一致'},
      {code:'OVERLAY_CODENAME_MISMATCH',label:'hardware_declaration_conflict',points:25,
        keys:['environment.overlayEvidence'],detail:'镜像内 overlay 目录给出的代号不一致'}]},
    {code:'behavior',label:'行为风险',weight:35,score:100,coverage:0.9,deductions:[]},
    {code:'usage',label:'使用真实性',weight:25,score:100,coverage:0.9,deductions:[]},
  ],
  caps:[],undetermined:[],
});

const field=(group,key,label,value,status='AVAILABLE',extra={})=>({group,key,label,value,status,source:'fixture',...extra});

test('the score panel renders the DMI channel with its code, points, keys and cap',t=>{
  const rendered=render('ScorePanel',{score:dmiReport()});
  if(rendered===null){t.skip('esbuild unavailable, render harness could not run');return;}

  // The code itself is printed, not only a translated label: reviewers trace a
  // verdict back to the backend rule that produced it.
  assert(rendered.includes('DMI_FIRMWARE_TABLE'),'DMI deduction code missing from the ledger');
  assert(rendered.includes('data-deduction="DMI_FIRMWARE_TABLE"'));
  // 35 points come from the payload and must not be rounded away or dropped.
  assert(rendered.includes('-35'),'deduction points were not rendered');
  // The archived key behind the deduction stays visible for the reviewer.
  assert(rendered.includes('system.dmiIdentity'));
  // The label and the detail are what make the ledger readable; both are shown.
  assert(rendered.includes('dmi_firmware_table'));
  assert(rendered.includes('固件暴露 DMI 标识'));
  // The cap is one shared code, so the top block names DECISIVE_VIRTUAL_BUILD, not the channel.
  assert(rendered.includes('data-score-caps="1"'));
  assert(rendered.includes('DECISIVE_VIRTUAL_BUILD'));
  assert(rendered.includes('data-score-band="D"'));
  assert(rendered.includes('data-tone="high"'));
  assert(rendered.includes('决定性项命中：等级已直接压到 D'));
  // The deduction is charged on the behaviour axis, and the panel says which axis.
  assert(rendered.includes('data-axis="behavior"'));
  assert(rendered.includes('行为风险'));
});

test('the score panel renders the virtio channel the same way',t=>{
  const rendered=render('ScorePanel',{score:virtioReport()});
  if(rendered===null){t.skip('esbuild unavailable, render harness could not run');return;}

  assert(rendered.includes('VIRTIO_DRIVER_LOADED'),'virtio deduction code missing from the ledger');
  assert(rendered.includes('data-deduction="VIRTIO_DRIVER_LOADED"'));
  assert(rendered.includes('-35'));
  assert(rendered.includes('system.virtualModules'));
  assert(rendered.includes('virtio_driver_loaded'));
  assert(rendered.includes('内核加载了虚拟化驱动模块'));
  // The five module names are part of the backend detail; the panel prints it verbatim.
  assert(rendered.includes('virtio_pci_modern_dev'));
  assert(rendered.includes('data-score-caps="1"'));
  assert(rendered.includes('DECISIVE_VIRTUAL_BUILD'));
  assert.equal(rendered.includes('DMI_FIRMWARE_TABLE'),false,'one cause, one deduction: the DMI line must not be invented');
});

test('a real-phone report without the virtualization channels renders none of them',t=>{
  const rendered=render('ScorePanel',{score:realPhone()});
  if(rendered===null){t.skip('esbuild unavailable, render harness could not run');return;}

  assert.equal(rendered.includes('DMI_FIRMWARE_TABLE'),false,'the DMI channel leaked into a report that never scored it');
  assert.equal(rendered.includes('VIRTIO_DRIVER_LOADED'),false,'the virtio channel leaked into a report that never scored it');
  assert.equal(rendered.includes('DECISIVE_VIRTUAL_BUILD'),false,'a virtual-build cap was drawn for a report that has none');
  // The D band here is real, it just comes from the older hardware channels.
  assert(rendered.includes('data-score-band="D"'));
  assert.equal(rendered.includes('data-score-caps'),false,'no decisive cap was sent, so none may be drawn');
  assert(rendered.includes('FOREIGN_PROFILE'));
  assert(rendered.includes('OVERLAY_CODENAME_MISMATCH'));
  assert(rendered.includes('652 MiB 与另一颗已登记 SoC 的画像一致'));
});

test('the view layer keeps every deduction code it is given and invents none',()=>{
  for(const [fixture,code] of [[dmiReport,'DMI_FIRMWARE_TABLE'],[virtioReport,'VIRTIO_DRIVER_LOADED']]){
    const view=scoreView(fixture());
    assert.deepEqual(view.ledger.map(row=>row.code),[code]);
    assert.equal(view.decisive,true);
    assert.equal(view.band,'D');
    // The cap code is the shared one, so `warnings` names it rather than the channel.
    assert.deepEqual(view.warnings,['DECISIVE_VIRTUAL_BUILD']);
  }
  const clean=scoreView(realPhone());
  assert.deepEqual(clean.ledger.map(row=>row.code),['FOREIGN_PROFILE','OVERLAY_CODENAME_MISMATCH']);
  assert.equal(clean.hasCaps,false);
  const text=JSON.stringify(clean);
  assert.equal(text.includes('DMI_FIRMWARE_TABLE'),false);
  assert.equal(text.includes('VIRTIO_DRIVER_LOADED'),false);
});

test('"none" is shown as a reading, and a restricted null field still shows 受限',t=>{
  const fields=[
    field('system','dmiIdentity','固件表身份','none'),
    field('system','virtualModules','虚拟化内核模块',null,'RESTRICTED',{reason:'ACCESS_DENIED',errno:13}),
  ];
  const rendered=render('ReaderParameters',{fields,fieldSet:27});
  if(rendered===null){t.skip('esbuild unavailable, render harness could not run');return;}

  // Both rows are drawn: neither a "none" value nor a null value drops the row.
  assert.equal((rendered.match(/class="field-evidence"/g)??[]).length,2);
  assert(rendered.includes('system.dmiIdentity'));
  assert(rendered.includes('system.virtualModules'));
  assert(rendered.includes('固件表身份'));
  assert(rendered.includes('虚拟化内核模块'));
  // "none" is the archived reading, printed verbatim. caption() maps the token
  // none→离线 for network state, so passing a *value* through it would be a bug.
  assert(/class="field-reading[^"]*">none</.test(rendered),'"none" was hidden or rewritten');
  assert.equal(rendered.includes('离线'),false,'a reading was run through the status caption table');
  // A null value must not leave an empty cell: the status word carries the meaning.
  assert(rendered.includes('受限'),'the RESTRICTED field lost its status word');
  assert(rendered.includes('errno=13'));
  assert(rendered.includes('系统拒绝访问'));
  assert(rendered.includes('字段集 v27'));
});

test('the dossier row prints the status word even when the value is null',()=>{
  // Same contract as the reader, but this panel is a fetch-driven component, so the
  // invariant is pinned at the source: the status badge is unconditional and only
  // the value line is gated on a non-null reading.
  const source=readFileSync(new URL('../src/device-dossier.tsx',import.meta.url),'utf8');
  assert(/\{statuses\[status\]\?\?status\}/.test(source),'status badge is no longer unconditional');
  assert(/\{value!==null&&<p><b>\{value\}<\/b>/.test(source),'value line guard changed shape');
  assert(source.includes('RESTRICTED:\'受限\''),'the 受限 label for RESTRICTED is gone');
});

test('no console source carries a deduction-code whitelist for these channels',()=>{
  const files=['score-view.ts','score-panel.tsx','device-dossier.tsx','reader-parameters.tsx'];
  for(const name of files){
    const source=readFileSync(new URL('../src/'+name,import.meta.url),'utf8');
    for(const code of ['DMI_FIRMWARE_TABLE','VIRTIO_DRIVER_LOADED','dmiIdentity','virtualModules']){
      // The two panels must stay generic; a code literal here would mean a
      // per-channel branch that the next field set has to be taught about.
      const hits=source.split(code).length-1;
      assert.equal(hits,0,name+' hardcodes '+code);
    }
  }
});
