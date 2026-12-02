import {useEffect,useId,useMemo,useState} from 'react';
import {useApi} from './api-cache';
import {caption,date,groups,saveDownload,type Report} from './reports';
import {PageHead} from './workspace-ui';
import {navigateReader,followReadLink} from './reader-history';
import {hashParams,reportScope,reportWorkspaceLink} from './workspace-route';
import {ReportFlow,reportLabLink} from './report-flow';
import {ReportPicker} from './report-picker';
import {buildLab,suggestedBaseline,type LabSheet} from './lab-model';
import type {Parameter} from './compare';
import {AcceptanceComparison,AcceptancePanel} from './acceptance-panel';
import {buildVerification,objectiveOf,objectives,type FieldCatalog,type Objective} from './verification-package';
import {releaseQuery,type ReleaseReference} from './security-rules';
import {VerificationPanel} from './verification-panel';
import './lab.css';

const verdicts={lost:'失去读数',restored:'恢复读数',changed:'值变化',unchanged:'未变化',provenance:'来源或状态变化',not_comparable:'缺一侧档案'};
const renderState=(p:Parameter|undefined)=>p?(p.status==='AVAILABLE'?(p.value??'未取得读数'):caption(p.reason??p.status)):'未归档';
const keyValid=(id:string)=>/^[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}$/i.test(id);

export function LabPage(){
  const [hash,setHash]=useState(()=>location.hash);
  useEffect(()=>{const change=()=>setHash(location.hash);window.addEventListener('hashchange',change);return()=>window.removeEventListener('hashchange',change);},[]);
  const params=hashParams(hash),id=params.get('report')??'',saved=params.get('saved')??'';
  const objective=objectiveOf(params.get('objective'));
  const selected=params.get('baseline');
  // 验收单就一个接口：id/saved 变了就是换 path，原来那套 requestKey + state.id 的手写代次比对，
  // 换成「path 对上了」这一个判断，语义完全一样但少一份需要自己维护的状态。
  const keyOk=keyValid(id)&&(!saved||keyValid(saved));
  const sheetPath='/api/admin/reports/'+id+'/lab'+(saved?'?'+new URLSearchParams({saved}):'');
  const sheetApi=useApi<LabSheet>(sheetPath,{enabled:keyOk});
  // path 换过之后的那一帧，useApi 手里交回来的还是上一份验收单；
  // 不认领就给下面的 LabSheetView 喂了「A 的报告配 B 的基线」。
  const fresh=sheetApi.path===sheetPath;
  const data=fresh?sheetApi.data:undefined;
  // 重试走 refresh()：它本身就是绕缓存重取，等价于原来 setState(undefined)+retry(n+1)，
  // 而且读的时候 loading 会自己立起来，界面回到「正在核对…」而不是一直停在错误上。
  const err=fresh&&!sheetApi.loading?sheetApi.error:undefined;
  return <main className="workspace lab">
    {!data&&<PageHead section="lab" description="选择样本后，核对实验结果并导出验收证据。">
      <a className="button-link" href={reportWorkspaceLink('reports',reportScope(hash))}>浏览报告档案</a>
    </PageHead>}
    {!id?<section className="panel inset"><h2>选择待验收报告</h2>
      <ReportPicker label="验收样本" value="" select={value=>{if(value)navigateReader(reportLabLink(value));}}/></section>:
      !keyValid(id)||saved&&!keyValid(saved)?<p role="alert">报告或基线编号格式有误。<a href="#lab">重新选择</a></p>:
      err?<p role="alert">{err} <button type="button" className="secondary" onClick={()=>sheetApi.refresh()}>重试</button></p>:
      data?<LabSheetView key={id} sheet={data} savedId={saved} selected={selected} objective={objective}/>:<p role="status">正在核对当前报告及同设备历史…</p>}
  </main>;
}

function LabSheetView({sheet,savedId,selected,objective}:{sheet:LabSheet;savedId:string;selected:string|null;objective:Objective}){
  const uid=useId(),current=sheet.current;
  const baselineID=selected??(savedId?'':suggestedBaseline(sheet)?.id??'');
  const [scope,setScope]=useState('delta'),[group,setGroup]=useState(''),[keyword,setKeyword]=useState('');
  const [inputs,setInputs]=useState({scope:'delta',group:'',keyword:''});
  const query=releaseQuery(current.report.appVersion,current.report.parameters??[]);
  // 两个接口各一个 useApi，都保留原来那个 8 秒：字典和签名本来就该是毫秒级返回，
  // 让它们跟着 20 秒的默认值走，只会让验收单在服务真不通时白等一场。
  const dictionary=useApi<FieldCatalog>('/api/admin/field-dictionary',{timeoutMs:8000});
  // 字典读不到不算失败页：验收单照常出，只是字段解释缺席（原来 catch 里 setCatalog({}) 就是这个意思）。
  // 这里用 useMemo 保住引用，否则下游 buildVerification 的记忆每帧都会失效。
  const catalog=useMemo<{value?:FieldCatalog}|undefined>(
    ()=>dictionary.error?{}:dictionary.data===undefined?undefined:{value:dictionary.data},
    [dictionary.error,dictionary.data]);
  const signerPath=query?'/api/admin/release-signer?'+query:'';
  const signerApi=useApi<ReleaseReference>(signerPath,{enabled:!!query,timeoutMs:8000});
  // path 还没跟上的那一帧先当「读取中」：拿上一份报告的证书去判当前这份，
  // 会让验收单上多出一条不属于它的签名结论。
  const signer:ReleaseReference|undefined=!query?undefined:
    signerApi.path!==signerPath?{state:'loading'}:
    signerApi.data??(signerApi.error?{state:'error'}:{state:'loading'});
  const packet=useMemo(()=>buildVerification(sheet,baselineID,savedId,objective,catalog?.value,signer),[sheet,baselineID,savedId,objective,catalog,signer]);
  const baseline=packet.source.baseline?[...sheet.history,sheet.registeredReport].find(row=>row?.id===packet.source.baseline?.reportId):undefined;
  const result=useMemo(()=>buildLab({...sheet,history:baseline?[baseline]:[]},baseline),[sheet,baseline]);
  const dispositions=new Map(packet.fields.map(f=>[f.key,f]));
  const rows=result.rows.filter(row=>(!group||row.group===group)&&(!keyword||[row.key,row.label,row.before?.value,row.after?.value,row.after?.source]
    .some(value=>value?.toLowerCase().includes(keyword)))&&
    (scope==='all'||(scope==='delta'&&(!baseline||(dispositions.get(row.key)?.temporal==='configuration'&&row.delta!=='unchanged'&&row.delta!=='not_comparable')))||
      (scope==='lost'&&row.delta==='lost')||(scope==='blocked'&&row.after?.status==='RESTRICTED')||
      (scope==='fieldset'&&dispositions.get(row.key)?.comparison==='field_set_gap')||
      (scope==='context'&&dispositions.get(row.key)?.comparison==='context_or_experiment')||
      (scope==='coverage'&&row.delta==='not_comparable')));
  const link=(row:Report)=>reportWorkspaceLink('reports',reportScope(location.hash),{report:row.id});
  const securityLink=reportWorkspaceLink('security',reportScope(location.hash),{
    report:current.id,baseline:baseline?.id,saved:packet.policy?.id});
  const pick=savedId?'saved:'+savedId:baselineID;
  const r=result.restricted,t=result.transition;
  const validation=(value:string|null)=>value==='yes'?'已验证联网':value==='no'?'未验证联网':'未记录';
  const summary=baseline?[
    ['失去读数',result.counts.lost],['恢复读数',result.counts.restored],['值变化',result.counts.changed],['仅一侧归档',result.counts.not_comparable],
  ]:[['需用户授权',r.permission],['位置未开',r.location],['系统拒读',r.policy],['其他受限',r.other]];
  return <>
    <ReportFlow report={current} view="lab" securityHref={securityLink}/>
    <VerificationPanel packet={packet} pending={!catalog||signer?.state==='loading'}
      conditions={<section className="lab-hero" aria-labelledby={uid+'-run'}>
      <div><h2 id={uid+'-run'}>验收条件</h2>
        <p className="muted">选择目标和同设备基线，更新下方证据。</p>
      </div>
      <form aria-label="切换复测基线" action="#lab" onSubmit={event=>{
        event.preventDefault();
        const values=new FormData(event.currentTarget);
        const next=String(values.get('baseline')??'');
        navigateReader(reportLabLink(current.id,{objective:objectiveOf(String(values.get('objective')??'')),
          ...(next.startsWith('saved:')?{saved:next.slice(6)}:{baseline:next})}));
      }}>
        <label htmlFor={uid+'-objective'}>验收目标</label>
        <select key={objective} id={uid+'-objective'} name="objective" defaultValue={objective}>
          {Object.entries(objectives).map(([value,label])=><option key={value} value={value}>{label}</option>)}
        </select>
        <label htmlFor={uid+'-base'}>同一资产的基线</label>
        <div className="lab-inline"><select key={pick} id={uid+'-base'} name="baseline" defaultValue={pick}>
          <option value="">仅看当前</option>
          {packet.baselineUnavailable&&pick&&<option value={pick}>原基线已失效 · 请选择其他基线</option>}
          {!!sheet.registeredBaselines?.length&&<optgroup label="已登记的 ROM 基线">{sheet.registeredBaselines.map(x=>
            <option key={x.id} value={'saved:'+x.id}>{x.name} · {x.reportId.slice(0,8)}</option>)}</optgroup>}
          {sheet.history.map(row=><option key={row.id} value={row.id}>{date(row.report.capturedAtEpochMs)} · v{row.report.fieldSetVersion??'旧'} · {row.id.slice(0,8)}</option>)}
        </select><button type="submit">应用基线</button></div>
        <small>{!current.assetId?'当前报告未归组，不按型号推断同机。':!sheet.history.length?'没有更早且在库的同设备报告。':sheet.hasEarlier?'显示最近 '+sheet.historyLimit+' 份同设备旧报告。':'已列出更早、且在当前样本接收前已入库的同设备报告。'}</small>
        {baseline&&<a href={link(baseline)} onClick={followReadLink}>查看基线原报告</a>}
      </form>
      </section>}/>
    <section className="lab-kpis" aria-label={baseline?'读数变化统计':'当前受限原因'}>{summary.map(([title,count])=>
      <div key={title} className="panel"><strong>{count}</strong><span>{title}</span></div>)}</section>
    {result.hasTransition&&<section className="panel inset" aria-label="网络切换实验">
      <h2>网络切换实验</h2><p>{caption(t.before??'unknown')} → {caption(t.after??'unknown')} · {t.elapsed??'间隔未记录'}</p>
      <p className="muted">联网验证：{validation(t.beforeValidated)} → {validation(t.afterValidated)}。这是两次观测，间隔不是断网时长。</p>
    </section>}
    {result.acceptance?<AcceptanceComparison result={result.acceptance}/>:<AcceptancePanel row={current}/>}
    <section className="panel lab-evidence" aria-label="复测证据清单">
      <div className="pane-title"><div><h2>复测证据清单</h2><p className="muted">关注失值、受限和来源变化。网络、电量等即时波动不默认列作变化。</p></div>
        <button type="button" className="secondary" onClick={()=>saveDownload(new Blob([JSON.stringify(result,null,2)],{type:'application/json'}),
          'SigMark-lab-'+current.id.slice(0,8)+'.json')}>导出证据单 JSON</button></div>
      <search><form className="lab-filters" aria-label="筛选证据" action="#lab" onSubmit={event=>{
        event.preventDefault();setScope(inputs.scope);setGroup(inputs.group);setKeyword(inputs.keyword.trim().toLowerCase());
      }}>
        <div><label htmlFor={uid+'-scope'}>显示</label><select id={uid+'-scope'} name="scope" value={inputs.scope} onChange={e=>setInputs({...inputs,scope:e.target.value})}>
          <option value="delta">静态变化（无基线时显示当前）</option><option value="lost">失去读数</option>
          <option value="blocked">当前受限</option><option value="coverage">仅一侧归档</option><option value="all">全部</option>
          <option value="fieldset">跨字段集缺行</option><option value="context">瞬时或实验差异</option>
        </select></div>
        <div><label htmlFor={uid+'-group'}>分类</label><select id={uid+'-group'} name="group" value={inputs.group} onChange={e=>setInputs({...inputs,group:e.target.value})}>
          <option value="">所有分类</option>{[...new Set(result.rows.map(row=>row.group))].map(key=><option key={key} value={key}>{groups[key]??key}</option>)}
        </select></div>
        <label>字段或读数<input name="q" type="search" value={inputs.keyword} maxLength={80} onChange={e=>setInputs({...inputs,keyword:e.target.value})}/></label>
        <button type="submit">应用筛选</button>
      </form></search>
      <p role="status" className="muted lab-result-count">{rows.length} / {result.rows.length} 项</p>
      {rows.length?<div className="lab-table" tabIndex={0} role="region" aria-label="复测证据，可横向滚动">
        <table><thead><tr><th scope="col">字段</th>{baseline&&<th scope="col">基线</th>}<th scope="col">当前</th><th scope="col">结果</th></tr></thead>
          <tbody>{rows.map(row=><tr key={row.key}><th scope="row">{row.label}<small><code>{row.key}</code></small></th>
            {baseline&&<td>{renderState(row.before)}{row.before?.source&&<small>{row.before.source}</small>}</td>}
            <td>{renderState(row.after)}{row.after?.source&&<small>{row.after.source}{row.after.errno!=null?' · errno='+row.after.errno:''}</small>}</td>
            <td>{baseline?dispositions.get(row.key)?.comparison==='field_set_gap'?'字段在较新的协议中引入':
              dispositions.get(row.key)?.comparison==='context_or_experiment'?'瞬时或实验差异':verdicts[row.delta]:
              row.after?caption(row.after.status):'未归档'}</td></tr>)}</tbody>
        </table>
      </div>:<p className="muted">没有符合条件的字段。可在「显示」切换到全部或仅一侧归档。</p>}
    </section>
  </>;
}
