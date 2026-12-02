import {useEffect,useState} from 'react';
import {errorMessage,request} from './console-api';
import {date} from './reports';

// 机型参考指纹面板（v1 验收第 4 条的前端）。
//
// 这一页不重算、不推断：device_expectations 是后端从真机样本推出来的派生数据，
// 这里只负责按机型/设备代号查询，并把「凭什么可信」摆在每一行上。
//
// 三个刻意的取舍：
//   1. origin=real 直接显示，不在前端推断。它是接口给的结论，不是界面猜的。
//   2. usable 与 usableReason 分开显示。只画一个「可用/不可用」的灯，读者看不到
//      「单次采样可用但只能证明这一台」与「两次读数矛盾所以不可用」的区别。
//   3. 空容量写「读不到」，不是空白也不是 0：那是内核没暴露通道，不是没采。

export type ModelReference={
  origin:string;
  model:string;device:string;socKey:string;coreSet:string;
  capacities:string;cmaMiB:number;samples:number;conflicts:string[];measuredAt:string;
  clusterKey:string;clusterLabel:string;realReports:number;forgeReports:number;
  usable:boolean;usableReason:string;
};
export type ModelReferenceQuery={q:string;soc:string;limit:number};
export type ModelReferencePayload={
  items:ModelReference[];total:number;query:ModelReferenceQuery;note:string;
};

export const referenceEndpoint='/api/admin/model-expectations';
export const referenceLimit=50;
export const referenceNotRead='读不到';

// referencePath 只带实际生效的过滤条件：空 q / 空 soc 不写进 URL。
// 把空串也带上会让「全部」与「q=」在日志里长得一样，排查时分不清是没传还是传了空。
export function referencePath(query:{q?:string;soc?:string;limit?:number}):string{
  const params=new URLSearchParams();
  const q=(query.q??'').trim();
  const soc=(query.soc??'').trim();
  if(q)params.set('q',q);
  if(soc)params.set('soc',soc);
  params.set('limit',String(query.limit??referenceLimit));
  return referenceEndpoint+'?'+params;
}

export function readingText(value:string|undefined|null):string{
  const text=(value??'').trim();
  return text||referenceNotRead;
}

// cmaMiB 为 0 是「后端没取到」（表默认值），不是 0 MiB 的容量。
export function cmaText(value:number|undefined|null):string{
  return typeof value==='number'&&value>0?value.toLocaleString('zh-CN')+' MiB':referenceNotRead;
}

export function conflictText(conflicts:string[]|undefined|null):string{
  return (conflicts??[]).map(item=>String(item).trim()).filter(Boolean).join('、');
}

// referenceReason 原样展示后端给出的理由。前端不重新判定 usable——
// 判定在推导期望值的那一侧，界面重新算一遍只会多出一套会分叉的规则。
// 后端漏了理由时如实说「没附理由」，不用一句「可用」把缺失盖过去。
export function referenceReason(item:{usable:boolean;usableReason:string}):string{
  const reason=(item.usableReason??'').trim();
  if(reason)return reason;
  return item.usable?'可用：后端没有附理由。':'不可用：后端没有附理由。';
}

// referenceEmptyText 把两种空态分开：
//   - 没有过滤条件：库里的参考指纹是空的——这张表只从真机样本产生，伪装样本永远不进；
//   - 有过滤条件：这一次没匹配到，换一个机型名或清空 SoC 再查。
// 两者都显示「空表」的话，读者会以为采集坏了。
export function referenceEmptyText(query:{q:string;soc:string}):string{
  const q=(query.q??'').trim();
  const soc=(query.soc??'').trim();
  if(!q&&!soc)return '库里还没有参考指纹。这张表只从 origin=real 的真机样本产生，伪装样本永远不进；还没有真机样本时它就是空的。';
  const filter=[q?'机型/代号「'+q+'」':'',soc?'SoC「'+soc+'」':''].filter(Boolean).join('、');
  return '没有匹配 '+filter+' 的参考指纹。换一个机型名、清空 SoC，或确认这个机型已经采过真机样本。';
}

export function referenceSummary(payload:ModelReferencePayload):string{
  const total=Number(payload.total||0);
  const shown=payload.items?.length??0;
  const q=(payload.query?.q??'').trim();
  const soc=(payload.query?.soc??'').trim();
  const filter=[q?'机型/代号「'+q+'」':'',soc?'SoC「'+soc+'」':''].filter(Boolean).join('、');
  const scope=filter?'匹配 '+filter+' 的':'全部';
  const cut=total>shown?' 列表只显示前 '+shown+' 条，还有 '+(total-shown)+' 条没显示。':'';
  return scope+'参考指纹 '+total+' 条（本次显示 '+shown+' 条）。'+cut;
}

// ReferenceTable 是纯展示组件，方便测试直接渲染，不必起请求。
export function ReferenceTable({items,query,note}:{
  items:ModelReference[];query:{q:string;soc:string};note?:string;
}){
  if(!items.length)return <>
    <p className="empty" role="status">{referenceEmptyText(query)}</p>
    {note&&<p className="muted inset">{note}</p>}
  </>;
  return <>
    <div className="table-wrap">
      <table>
        <thead><tr>
          <th scope="col">机型 · 设备代号</th><th scope="col">SoC · 核集</th>
          <th scope="col">容量读数</th><th scope="col">CMA</th><th scope="col">真机采样</th>
          <th scope="col">冲突</th><th scope="col">可用性</th><th scope="col">所属簇</th>
        </tr></thead>
        <tbody>{items.map(item=>{
          const conflicts=conflictText(item.conflicts);
          return <tr key={item.clusterKey+'|'+item.model+'|'+item.device}
            data-origin={item.origin} data-usable={item.usable?'true':'false'}>
            <td><strong>{item.model||'未记录型号'}</strong>
              <small>{item.device?<code>{item.device}</code>:<span className="muted">未记录代号</span>}
                {' · '}<span className="tag">{item.origin}</span>{' · '}{date(item.measuredAt)}</small></td>
            <td><code>{item.socKey||'—'}</code><small><code>{item.coreSet||'—'}</code></small></td>
            <td><span className={item.capacities&&item.capacities.trim()?'value':'muted'}>{readingText(item.capacities)}</span></td>
            <td><span className={item.cmaMiB>0?'value':'muted'}>{cmaText(item.cmaMiB)}</span></td>
            <td>{item.samples.toLocaleString('zh-CN')}</td>
            <td data-conflict={conflicts?'true':'false'}>
              {conflicts?<span className="state error">{conflicts}</span>:<span className="state">无</span>}</td>
            <td><span className={item.usable?'state':'state error'}>{item.usable?'可用':'不可用'}</span>
              <small>{referenceReason(item)}</small></td>
            <td><code>{item.clusterKey}</code>
              <small>{item.clusterLabel||'未记录 SoC'} · 真机 {item.realReports} / 伪装 {item.forgeReports}</small></td>
          </tr>;
        })}</tbody>
      </table>
    </div>
    {note&&<p className="muted inset">{note}</p>}
  </>;
}

// ModelReferencePanel 挂在「硬件簇」页尾部：簇目录回答「我们有哪些硬件」，
// 这块回答「某个机型量出来是多少」。查询是只读的，刷新不会改动任何派生数据。
export function ModelReferencePanel(){
  const [q,setQ]=useState('');
  const [soc,setSoc]=useState('');
  // applied 与输入框分开：只有提交时才查，避免每敲一个字打一次数据库。
  const [applied,setApplied]=useState({q:'',soc:''});
  const [data,setData]=useState<ModelReferencePayload>();
  const [error,setError]=useState('');
  const [loading,setLoading]=useState(true);
  const [retry,setRetry]=useState(0);
  useEffect(()=>{
    const controller=new AbortController();
    setLoading(true);
    request<ModelReferencePayload>(referencePath(applied),{signal:AbortSignal.any([controller.signal,AbortSignal.timeout(12000)])})
      .then(value=>{if(!controller.signal.aborted){setData(value);setError('');}})
      .catch(err=>{if(!controller.signal.aborted)setError(errorMessage(err));})
      .finally(()=>{if(!controller.signal.aborted)setLoading(false);});
    return ()=>controller.abort();
  },[applied,retry]);

  function search(){
    setApplied({q:q.trim(),soc:soc.trim()});
  }
  function reset(){
    setQ('');setSoc('');
    setApplied({q:'',soc:''});
  }

  return <section className="panel" aria-labelledby="model-reference">
    <div className="pane-title">
      <div><h2 id="model-reference" tabIndex={-1}>机型参考指纹</h2>
        <p className="muted">按机型或设备代号查真机量出来的参考值。每一条都写明来源、采样数与可用性理由。</p></div>
      <div className="actions"><span className="tag">只读 · origin=real</span>
        <button type="button" className="secondary" disabled={loading} onClick={()=>setRetry(value=>value+1)}>
          {loading?'读取中…':'刷新'}</button></div>
    </div>
    <form className="reference-filters" role="search" aria-label="按机型查询参考指纹"
      onSubmit={event=>{event.preventDefault();search();}}>
      <label>机型 / 设备代号
        <input value={q} maxLength={80} placeholder="MI 8、dipper、Pixel"
          onChange={event=>setQ(event.target.value)}/></label>
      <label>SoC id
        <input value={soc} maxLength={40} placeholder="gs101、sdm845"
          onChange={event=>setSoc(event.target.value)}/></label>
      <div className="actions">
        <button type="submit" disabled={loading}>{loading?'查询中…':'查询'}</button>
        <button type="button" className="secondary" disabled={loading} onClick={reset}>清空</button>
      </div>
    </form>
    {error&&<p className="panel inset error" role="alert">{error}</p>}
    {data?<>
      <p className="muted inset">{referenceSummary(data)}</p>
      <ReferenceTable items={data.items} query={data.query} note={data.note}/>
    </>:<p className="empty" role="status">{loading?'正在查询参考指纹…':'还没有读到参考指纹。'}</p>}
  </section>;
}