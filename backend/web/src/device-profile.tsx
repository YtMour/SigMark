import {useEffect,useState} from 'react';
import {useApi} from './api-cache';
import {errorMessage,request} from './console-api';
import {date,saveDownload} from './reports';
import {followReadLink} from './reader-history';
import {ScorePanel} from './score-panel';
import {TruthLabeller} from './truth-labeller';
import {CounterfactualPanel} from './counterfactual-panel';
import {CounterfactualRankPanel} from './counterfactual-rank-panel';
import {BlindspotPanel} from './blindspot-panel';
import type {ScorePayload} from './score-view';

type State='hit'|'not_observed'|'insufficient';
type Evidence={key:string;status:string;value?:string;source?:string;reason?:string;errno?:number};
// basis 是后端在每个标签上发的「哪条通道分支定的这个状态」（device_profile.go 的
// `Basis []string`）。任务契约把它写成 string，这里两种形状都收：数组是当前线缆形状，
// 单条字符串是历史/代理层可能归一出来的形状；不把数组直接当字符串用。
type Label={code:string;state:State;basis?: string|string[];evidence:Evidence[];historyHits:number;historyEvaluable:number;historyRestricted:number;lastHistoricalHit?:{id:string;capturedAtEpochMs:number}};
type Identity={model?:string;device?:string;board?:string;boardPlatform?:string;bootHardware?:string;hardwareSku?:string;samples:number;lastCapturedAtEpochMs:number;lastReportId:string};
type Profile={reportId:string;ruleVersion:string;linked:boolean;capturedAtEpochMs:number;historyDays:number;historyLimit:number;historySamples:number;historyLimited:boolean;identityHistory?:Identity[];identityTruncated?:boolean;labels:Label[];score?:ScorePayload};
// 规则说明按稳定代码匹配；后端维护对应历史统计。
const rules:Record<string,[string,string]>={
  virtual_build_markers:['虚拟环境声明','仅核对已归档的硬件、产品、设备代号。它们来自同一系统，不是三份独立证据；未见标记不证明是真机。'],
  selinux_permissive:['SELinux 宽容模式','此项以直接读数判定。系统拒读和历史推断均为未确认。'],
  debugger_attached:['印迹进程连接调试器','指采样时印迹进程自身的状态：调试器连接标志与 /proc/self/status 的 TracerPid。可调试的测试包、开发者选项或 USB 调试开关不代表已连接调试器。'],
  hook_injection:['注入与 Hook 线索','只扫描本进程映射、系统分区挂载线索和包可见性范围内的 Root 管理应用。这些线索不代表设备已注入或已 Root。'],
  root_manager_visible:['可见的 Root 管理应用','只匹配固定包名列表，并受 Android 11+ 包可见性限制；未见不等于未安装。'],
  multi_open:['多用户 / 分身环境','应用运行在非所有者用户或工作资料。多用户、双开和工作资料本身不是恶意结论。'],
  rom_verification:['ROM 验证与可调试声明','dm-verity 模式、可调试声明和分区构建日期来自属性快照；属性声明不证明镜像内容，属性缺失不代表分区不存在。'],
  software_drm:['DRM 密钥保护级别','系统 DRM 插件声明的密钥保护级别；L3 只表示软件级密钥保护，不等于模拟器。'],
  identity_conflict:['App 身份声明核对','只比较同义读数；一致不等于身份已验证。'],
  hardware_declaration_conflict:['实测硬件与声明核对','比较 /proc、驱动自报与内核侧读数（算力权重、连续内存池）；读数与另一已登记 SoC 相同也判冲突。冲突只提示核对测试条件，不判定设备真伪。'],
};
// basis 的前缀族是判定通道，不是给人看的名字：`foreign_profile:cpu.cpuCapacity`
// 和 `overlay_codename` 说的是两条完全不同的证据。只翻译已知前缀，后半段（字段/通道名）
// 原样保留，读的人才能把它和下面的证据行对上；认不出的 basis 一个字都不改。
const basisFamilies:[string,string][]=[
  ['foreign_profile:','实测画像'],
  // 与 foreign_profile 同族的策略指纹：语料里确实会出现（foreign_policy:samsung），
  // 不翻译就会把一条「镜像来自另一个厂商」的证据显示成裸英文。
  ['foreign_policy:','策略指纹'],
  ['unregistered_soc:','未登记 SoC'],
  ['profile_unset:','画像缺字段'],
];
// 「小 monospace 前缀」在卡片里是固定文案；翻译结果单独放 code 里。
export function basisLabel(basis:string){
  if(basis==='overlay_codename')return 'overlay 代号';
  for(const [prefix,label] of basisFamilies){
    if(basis.startsWith(prefix)){
      const key=basis.slice(prefix.length);
      return key?label+'：'+key:label;
    }
  }
  return basis;
}
// 兼容 array（当前后端）与 string（任务契约里写的形状）；空串不算一条依据。
export function basisLines(basis?: string|string[]){
  if(!basis)return [];
  const list=Array.isArray(basis)?basis:[basis];
  return list.map(item=>typeof item==='string'?item:'').filter(item=>item.trim()!=='').map(basisLabel);
}
const states:Record<State,string>={hit:'本次观察到',not_observed:'本次未见',insufficient:'本次证据不足'};
const missing:Record<string,string>={NOT_ARCHIVED:'这份报告未保存该字段',RESTRICTED:'系统限制读取',UNAVAILABLE:'采样时未取得读数',ERROR:'采集出错'};
const nextSteps:Record<string,string>={
  virtual_build_markers:'先核对采样对象是否是预期的模拟器或实验 ROM。',
  selinux_permissive:'核对本次 ROM 是否预期运行在宽容模式。',
  debugger_attached:'若当时在联调，这是预期现象；如需普通运行样本，结束调试后重新采样。',
  hook_injection:'先与同一 ROM 的基线对照，核对采样时是否在跑调试或注入工具；不要直接判为恶意。',
  root_manager_visible:'受 Android 11+ 包可见性限制，未命中不等于未安装；可结合其他证据通道复核。',
  multi_open:'核对是否为双开或工作资料测试环境；这不是恶意结论。',
  rom_verification:'核对 ROM 来源、dm-verity 与 ro.debuggable，不当作真伪结论。',
  software_drm:'L3 是软件级密钥保护，不等于模拟器；核对测试设备是否本来就没有硬件 DRM。',
  identity_conflict:'在同一测试条件下用 App 复采，并比对两次报告。',
  hardware_declaration_conflict:'先核对改机工具、虚拟化或实验 ROM，再判断是否需要继续比对。'};

// 标签卡单独拆出来，是为了让「basis 缺失时逐字节不变」能拿改前的真实 markup 当基线。
// 老报告/老后端不送 basis 时，下面那个条件分支的渲染结果必须一个字节都不多。
export function ProfileLabelCard({label:l,linked,historySamples}:{label:Label;linked:boolean;historySamples:number}) {
  const basis=basisLines(l.basis);
  return <details className="panel security-card" data-profile={l.code}>
    <summary><strong>{rules[l.code]?.[0]??l.code}</strong> <span className={'tag security-'+(l.state==='hit'?'review':l.state==='insufficient'?'unknown':'context')}>{states[l.state]}</span>
      <span className="security-finding">{!linked?'未作历史关联':historySamples===0?'暂无此前采样':!l.historyEvaluable?'此前采样证据不足':'历史观察到 '+l.historyHits+' / '+l.historyEvaluable+' 份可判断报告'}</span></summary>
    <p>{rules[l.code]?.[1]}</p>
    {basis.length>0&&<p className="profile-basis"><small>依据：</small><code>{basis.join(' · ')}</code></p>}
    {l.state==='hit'&&nextSteps[l.code]&&<p>{nextSteps[l.code]}</p>}
    {l.evidence.length?<dl>{l.evidence.map(e=><div key={e.key}><dt><code>{e.key}</code></dt><dd>{e.status==='AVAILABLE'?(e.value||'无有效读数'):(missing[e.status]??e.status)}{e.errno!=null&&'（errno='+e.errno+'）'}{e.source&&<small>来源：{e.source}</small>}</dd></div>)}</dl>:<p>本报告没有可用于此标签的读数。</p>}
    {linked&&historySamples>l.historyEvaluable&&<p>另有 {historySamples-l.historyEvaluable} 份证据不足，未计入分母。</p>}
    {typeof l.historyRestricted==='number'&&l.historyRestricted>0&&<p>历史受限 {l.historyRestricted} 份（系统拒绝读取，不计入命中）。</p>}
    {l.lastHistoricalHit&&<p>最近一次观察到：{date(l.lastHistoricalHit.capturedAtEpochMs)} · <a className="subtle-link" href={'#reports?report='+l.lastHistoricalHit.id} onClick={followReadLink}>查看当时的报告</a></p>}
  </details>;
}

export function DeviceProfilePanel({reportId}:{reportId:string}) {
  // 迁到共享数据层。这里刻意保留了原来那条「画像与报告必须对得上」的校验，
  // 只是把它从「请求回调里 throw」挪到渲染前的派生判断：换报告后的那一帧，
  // useApi 手里还捏着上一份画像，直接渲染就会把 A 机的结论挂到 B 机页面上——
  // 那比慢一拍严重得多，所以不匹配就当错处理，而不是等下一次 effect 换掉。
  const profileApi=useApi<Profile>('/api/admin/reports/'+reportId+'/device-profile');
  const rawProfile=profileApi.data;
  const mismatch=!!rawProfile&&(rawProfile.reportId!==reportId||!Array.isArray(rawProfile.labels));
  const data=mismatch?undefined:rawProfile;
  const error=mismatch?'设备画像与报告不匹配':profileApi.error;
  return <section className="panel profile-panel" aria-labelledby="device-profile-heading">
    <div className="pane-title"><div><h2 id="device-profile-heading">设备风险画像</h2><p className="muted">本次观察与过去记录分开看，不用于判定交易欺诈。</p></div>
      {data&&<button type="button" className="secondary" onClick={()=>saveDownload(new Blob([JSON.stringify(data,null,2)],{type:'application/json'}),'SigMark-profile-'+reportId+'.json')}>导出画像 JSON</button>}</div>
    {!data?(error?<div className="inset"><span role="alert">{error}</span> <button type="button" className="secondary" onClick={()=>void profileApi.refresh()}>重试读取画像</button></div>:<p role="status">正在读取画像…</p>):<>
      <p>{!data.linked?'这份报告未关联设备资产，仅分析本次；不会按型号猜测归属。':
        '同一已归组资产 · 采样前 '+data.historyDays+' 天内的 '+data.historySamples+' 份先前报告'+(data.historyLimited?'（仅计最近 '+data.historyLimit+' 份）':'')+'。'}</p>
      <div className="profile-body">
      <ScorePanel score={data.score}/>
      <TruthLabeller reportId={reportId}/>
      <CounterfactualPanel reportId={reportId}/>
      <CounterfactualRankPanel reportId={reportId}/>
      <BlindspotPanel reportId={reportId}/>
      <div className="security-readings">{data.labels.map(l=><ProfileLabelCard key={l.code} label={l} linked={data.linked} historySamples={data.historySamples}/>)}</div>
      {!!data.identityHistory?.length&&<details className="panel security-card" data-profile="identity-history" open>
        <summary><strong>历史身份声明</strong> <span className={'tag security-'+(data.identityHistory.length>1?'review':'context')}>{data.identityHistory.length>1?'出现 '+data.identityHistory.length+' 套':'1 套'}</span>
          <span className="security-finding">{data.linked?'采样前 '+data.historyDays+' 天窗口':'未作历史关联，仅本次'}</span></summary>
        <p>同一资产归档里出现过的「型号 + 主板 + 硬件声明」组合。组合不止一套时先核对 ROM 或采样来源；这只是报告里的声明，不是物理设备认证。</p>
        <ul>{data.identityHistory.map(entry=><li key={entry.lastReportId}>
          <strong>{entry.model??'型号未归档'}</strong>{entry.device?' / '+entry.device:''}
          {' · 主板 '+(entry.board??'—')+(entry.boardPlatform?' / '+entry.boardPlatform:'')}
          {' · 硬件 '+(entry.bootHardware??'—')+(entry.hardwareSku?' / '+entry.hardwareSku:'')}
          {' · '+entry.samples+' 份 · 最近 '+date(entry.lastCapturedAtEpochMs)}
          {' · '}<a className="subtle-link" href={'#reports?report='+entry.lastReportId} onClick={followReadLink}>查看当时报告</a>
        </li>)}</ul>
        {data.identityTruncated&&<p>组合超过 5 套，只列最近 5 套。</p>}
      </details>}
      <small className="muted">规则 {data.ruleVersion} · 仅使用本仓库报告；资产关系不等于物理设备认证。</small>
      </div>
    </>}
  </section>;
}
