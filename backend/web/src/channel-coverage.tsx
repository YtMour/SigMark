import {useEffect,useState} from 'react';
import {errorMessage,request} from './console-api';

// 通道覆盖矩阵面板（v1.5 第 11 条的前端）。
//
// 这一块回答 ROM 团队最常问的两句话：「这条通道我采不到要紧吗」「我该优先放开哪几个」。
//
// 三个刻意的取舍：
//   1. blocked 与 unarchived 用两种语气。blocked 是系统/策略拒绝了读取（改 ROM 或 SELinux
//      可能能开，是能动手的）；unarchived 是这份报告的字段集里根本没有这条通道
//      （要升级 App，改 ROM 一点用都没有）。用同一种颜色会把两件事混成一件事。
//   2. 「被阻断且参与判定」单独提到最上面。它是唯一一栏「不改会出事」的组合：
//      判定依赖它，而它在这些设备上系统性地读不到。
//   3. 可用率直接显示后端算好的数，不在前端重算。两个地方各算一遍，迟早会分叉。

export type CoverageKey={
  key:string;available:number;restricted:number;unavailable:number;missing:number;seen:number;
  availabilityRate:number;scoringWeight:string;verdict:string;
};
export type CoverageGroup={group:string;keys:CoverageKey[]};
export type ChannelCoveragePayload={
  sampled:{reports:number;models:number;fieldSets:number[]|null};
  groups:CoverageGroup[]|null;
  blockedButScored:string[]|null;
  notes:string[]|null;
};

export const coverageEndpoint='/api/admin/field-coverage';

export function coveragePath(query:{model?:string;soc?:string;limit?:number}):string{
  const params=new URLSearchParams();
  const model=(query.model??'').trim();
  const soc=(query.soc??'').trim();
  if(model)params.set('model',model);
  if(soc)params.set('soc',soc);
  if(query.limit)params.set('limit',String(query.limit));
  const search=params.toString();
  return coverageEndpoint+(search?'?'+search:'');
}

export function coverageVerdictLabel(verdict:string):string{
  switch(verdict){
    case 'healthy':return '可用';
    case 'degraded':return '部分可用';
    case 'blocked':return '被阻断';
    case 'unarchived':return '字段集未包含';
    default:return String(verdict||'未知');
  }
}

// coverageTone 是语气，不是颜色：blocked 要人动手，degraded 值得看一眼，
// unarchived 是中性事实（它不是这台机器的问题）。
export function coverageTone(verdict:string):'ok'|'warn'|'error'|'muted'{
  if(verdict==='blocked')return 'error';
  if(verdict==='degraded')return 'warn';
  if(verdict==='healthy')return 'ok';
  return 'muted';
}

export function coverageRate(key:CoverageKey):string{
  const rate=typeof key.availabilityRate==='number'?key.availabilityRate:0;
  return Math.round(rate*1000)/10+'%';
}

// blockedSummary 把「被阻断且参与判定」变成一句能直接照做的事。
// 空的时候也要说话：空不是「没查到」，是「没有这种通道」——这是好消息。
export function blockedSummary(payload:ChannelCoveragePayload):string{
  const keys=(payload.blockedButScored??[]).filter(Boolean);
  if(!keys.length)return '没有被阻断的判定输入：这批设备上参与判定的通道都采到了。';
  return keys.length+' 条通道既被系统性阻断、又参与判定：'+keys.join('、')+
    '。这些通道读不到时，判定只能靠剩下的证据，结论会更保守。';
}

export function coverageSampleText(payload:ChannelCoveragePayload):string{
  const sampled=payload.sampled??{reports:0,models:0,fieldSets:null};
  const versions=(sampled.fieldSets??[]).join(' / ')||'—';
  return '抽样 '+sampled.reports+' 份报告、'+sampled.models+' 个机型；字段集 '+versions+'。';
}

// coverageEmptyText 把两种空态分开：库是空的，与过滤条件把结果筛空了。
export function coverageEmptyText(query:{model:string;soc:string}):string{
  const model=(query.model??'').trim();
  const soc=(query.soc??'').trim();
  if(!model&&!soc)return '库里还没有可统计的报告。采集并上传一份之后，这张矩阵就有数据了。';
  const filter=[model?'机型「'+model+'」':'',soc?'SoC「'+soc+'」':''].filter(Boolean).join('、');
  return '没有匹配 '+filter+' 的报告。换一个机型或清空过滤条件。';
}

export function CoverageTable({groups}:{groups:CoverageGroup[]|null|undefined}){
  const rows=(groups??[]).flatMap(group=>(group.keys??[]).map(key=>({group:group.group,key})));
  if(!rows.length)return <p className="empty" role="status">这份抽样里没有任何通道数据。</p>;
  return <div className="table-wrap">
    <table>
      <thead><tr>
        <th scope="col">通道</th><th scope="col">可用率</th><th scope="col">可用 / 被拒 / 其它</th>
        <th scope="col">未归档</th><th scope="col">读法</th><th scope="col">判定权重</th>
      </tr></thead>
      <tbody>{rows.map(({group,key})=><tr key={key.key} data-verdict={key.verdict} data-tone={coverageTone(key.verdict)}>
        <td><code>{key.key}</code><small>{group}</small></td>
        <td><span className="value">{coverageRate(key)}</span></td>
        <td>{key.available} / {key.restricted} / {key.unavailable}</td>
        <td>{key.missing}</td>
        <td><span className={'state '+coverageTone(key.verdict)}>{coverageVerdictLabel(key.verdict)}</span></td>
        <td><small>{key.scoringWeight}</small></td>
      </tr>)}</tbody>
    </table>
  </div>;
}

// ChannelCoveragePanel 挂在「硬件簇」页尾部：簇目录回答「我们有哪些硬件」，
// 这块回答「这些硬件上哪些通道读不到、读不到要不要紧」。
export function ChannelCoveragePanel(){
  const [model,setModel]=useState('');
  const [soc,setSoc]=useState('');
  const [applied,setApplied]=useState({model:'',soc:''});
  const [data,setData]=useState<ChannelCoveragePayload>();
  const [error,setError]=useState('');
  const [loading,setLoading]=useState(true);
  const [retry,setRetry]=useState(0);
  useEffect(()=>{
    const controller=new AbortController();
    setLoading(true);
    request<ChannelCoveragePayload>(coveragePath(applied),{signal:AbortSignal.any([controller.signal,AbortSignal.timeout(15000)])})
      .then(value=>{if(!controller.signal.aborted){setData(value);setError('');}})
      .catch(err=>{if(!controller.signal.aborted)setError(errorMessage(err));})
      .finally(()=>{if(!controller.signal.aborted)setLoading(false);});
    return ()=>controller.abort();
  },[applied,retry]);

  return <section className="panel" aria-labelledby="channel-coverage">
    <div className="pane-title">
      <div><h2 id="channel-coverage" tabIndex={-1}>通道覆盖矩阵</h2>
        <p className="muted">哪些通道在这批设备上采不到，以及采不到要不要紧。被阻断与字段集未包含分开显示。</p></div>
      <div className="actions"><span className="tag">只读</span>
        <button type="button" className="secondary" disabled={loading} onClick={()=>setRetry(value=>value+1)}>
          {loading?'读取中…':'刷新'}</button></div>
    </div>
    <form className="reference-filters" role="search" aria-label="按机型过滤通道覆盖"
      onSubmit={event=>{event.preventDefault();setApplied({model:model.trim(),soc:soc.trim()});}}>
      <label>机型 / 设备代号
        <input value={model} maxLength={80} placeholder="MI 8、dipper、SM-S911B"
          onChange={event=>setModel(event.target.value)}/></label>
      <label>SoC 关键字
        <input value={soc} maxLength={40} placeholder="sdm845、gs101"
          onChange={event=>setSoc(event.target.value)}/></label>
      <div className="actions">
        <button type="submit" disabled={loading}>{loading?'查询中…':'查询'}</button>
        <button type="button" className="secondary" disabled={loading}
          onClick={()=>{setModel('');setSoc('');setApplied({model:'',soc:''});}}>清空</button>
      </div>
    </form>
    {error&&<p className="panel inset error" role="alert">{error}</p>}
    {data?<>
      <p className="muted inset">{coverageSampleText(data)}</p>
      <p className="inset" data-blocked-scored={(data.blockedButScored??[]).length?'true':'false'}>
        {blockedSummary(data)}
      </p>
      {(data.groups??[]).length?<CoverageTable groups={data.groups}/>:
        <p className="empty" role="status">{coverageEmptyText(applied)}</p>}
      <ul className="inset muted" aria-label="矩阵的局限">
        {(data.notes??[]).map((note,index)=><li key={index}>{note}</li>)}
      </ul>
    </>:<p className="empty" role="status">{loading?'正在统计通道覆盖…':'还没有读到矩阵。'}</p>}
  </section>;
}
