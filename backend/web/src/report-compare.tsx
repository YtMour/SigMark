import {useEffect,useState} from 'react';
import {errorMessage,request} from './console-api';
import {shortDate,type Report} from './reports';
// 三态口径与文案集中在 unknown-states.mjs：这一页以前把「没拿到」读成
// 「判定输入没有变化」与「相同 0 · 变化 0（共 0 条通道）」——两句都是替后端下的结论。
import {
  compareDiffState,
  compareDiffUnknownText,
  compareRelevantText,
  compareTotalsState,
  compareTotalsText,
} from './unknown-states.mjs';

// 报告对比页（v1.5 第 8 条的前端）。
//
// 这一页的排版顺序本身就是结论的一部分，不能调换：
//   ① 能不能比（comparable + comparabilityNotes）
//   ② 一句话结论（verdict）
//   ③ 计数与逐通道差异
//   ④ 只有「参与判定的通道」变化
//
// 为什么顺序不能换：读者看到两个分数（74 / 82）的第一反应是「差 8 分」，第二反应是
// 「这 8 分是我改出来的吗」。如果先给差异表，他会把 22 条通道变化逐条读成「我的改动」，
// 而真相可能是两份来自不同安装、字段集也不同。不可比这件事必须先说，且要说出
// 「所以这份对比能回答什么、不能回答什么」。
//
// 三个刻意的取舍：
//   1. status_changed 单独一种 kind，不用 changed。通道从 AVAILABLE 变 RESTRICTED 时
//      值也确实「变了」（有值→没值），但把它写成「数值变化」会让读者以为读数在波动，
//      而真相是这扇门被关上了。
//   2. 判定相关性只列真正参与判定的通道。改了 50 个美化属性但没一个是判定输入，
//      结论「判定输入没有变化」是正常的、也是最有用的回答。
//   3. 空状态不用一句「暂无数据」带过：没填 id 和查过但没有差异是两件事。

export type CompareKind='same'|'changed'|'only_a'|'only_b'|'status_changed';
export type CompareChannel={status:string;value?:string|null};
export type CompareEntry={group:string;key:string;a:CompareChannel;b:CompareChannel;kind:CompareKind};
export type CompareGroup={group:string;entries:CompareEntry[]};
export type CompareTotals={same:number;changed:number;onlyA:number;onlyB:number;statusChanged:number;total:number};
export type CompareSide={
  reportId:string;assetId?:string|null;fieldSetVersion:number;
  buildId?:string;model?:string;capturedAtEpochMs?:number;trashed?:boolean;
  source?:string;shape?:string;
};
export type CompareScoreSide={
  version:string;band:string;value?:number|null;coverage:number;undecidedReasons?:string[]|null;
};
export type ReportCompare={
  version:string;
  comparable:boolean;
  comparabilityNotes:string[]|null;
  reports:{a:CompareSide;b:CompareSide};
  fieldSet:{a:number;b:number;same:boolean};
  score:{a:CompareScoreSide;b:CompareScoreSide;deltaValue?:number|null;sameBand:boolean};
  channelDiff:CompareGroup[]|null;
  totals:CompareTotals;
  verdict:string;
  scoringRelevant:string[]|null;
};

export const compareEndpoint='/api/admin/reports';
export const compareNotArchived='NOT_ARCHIVED';

// comparePath 只拼 id，不拼任何可选参数：对比的输入就是「哪两份」，多余参数会让
// 缓存键和语义都对不上。
export function comparePath(left:string,right:string):string{
  return compareEndpoint+'/'+encodeURIComponent(left.trim())+'/compare?with='+encodeURIComponent(right.trim());
}

// kindLabel 是给人看的分类名。四种「变化」的说法刻意不一样，因为它们的处置不一样。
export function kindLabel(kind:CompareKind):string{
  switch(kind){
    case 'same':return '相同';
    case 'changed':return '数值变化';
    case 'only_a':return '只在旧报告';
    case 'only_b':return '只在新报告';
    case 'status_changed':return '状态变化（通道被开/关）';
    default:return String(kind);
  }
}

// kindTone 决定语气：状态变化最重（它可能意味着权限或 ROM 策略被改），
// 「只在旧/新报告」次之（多半是字段集换了），数值变化最轻。
export function kindTone(kind:CompareKind):'ok'|'warn'|'error'{
  if(kind==='same')return 'ok';
  if(kind==='status_changed')return 'error';
  return 'warn';
}

// channelText 一侧的文字：有读数给读数，没有就读数缺席的原因。
// 把「未归档」和「被拒绝」分开，是这套产品从第一天起的口径。
export function channelText(channel:CompareChannel|undefined):string{
  if(!channel)return '未归档';
  const value=(channel.value??'').trim();
  if(channel.status===compareNotArchived)return '未归档';
  if(value)return value;
  return channel.status||'未归档';
}

export function diffTotals(document:ReportCompare):string{
  // 后端 `totals` 是结构体、六个 int 都没有 omitempty：缺字段 = 本该有却没有。
  // 以前 `document.totals||{全 0}` 会把「没拿到」印成「相同 0 · 变化 0（共 0 条通道）」。
  return compareTotalsText(document);
}

// notesText 原样透传后端给出的可比性说明，并保证「不可比」时一定有话说。
// 后端漏了理由时如实说「没附理由」，绝不用一句「可以对比」把缺失盖过去。
export function notesText(document:ReportCompare):string[]{
  const notes=(document.comparabilityNotes??[]).map(item=>String(item).trim()).filter(Boolean);
  if(notes.length)return notes;
  if(document.comparable)return ['后端没有附可比性说明：这里只保证「接口认为可比」，不保证两份来自同一台机器。'];
  return ['后端判了不可比，但没附原因：先别把差异读成 ROM 改动。'];
}

// relevantText 回答「这些变化里，哪些真的会影响判定」。
// 空数组不是「没查到」，而是一个结论：判定输入没动（后端算过才会给空数组）。
// null / 缺字段不是结论：那时只能说「这次说不了」（见 unknown-states.mjs）。
export function relevantText(document:ReportCompare):string{
  return compareRelevantText(document);
}

// changeRows 只留变化行：差异表里 190 条「相同」不该和 22 条变化占用同样的视觉权重。
export function changeRows(groups:CompareGroup[]|null|undefined):CompareEntry[]{
  const rows:CompareEntry[]=[];
  for(const group of groups??[]){
    for(const entry of group.entries??[]){
      if(entry.kind!=='same')rows.push(entry);
    }
  }
  return rows;
}

export function compareEmptyText(state:{left:string;right:string;loaded:boolean}):string{
  if(!state.loaded)return '填入两份报告 id 后点「对比」。';
  if(!state.left.trim()||!state.right.trim())return '需要两份报告的 id。';
  return '这两份报告之间没有任何通道差异（后面的计数会显示通道总数）。';
}

export function scoreLine(side:CompareScoreSide|undefined):string{
  if(!side)return '未评分';
  const value=typeof side.value==='number'?String(side.value):'—';
  return side.band+' / '+value+' · 覆盖 '+(Math.round((side.coverage??0)*100))+'% · '+side.version;
}

export function deltaText(document:ReportCompare):string{
  const delta=document.score?.deltaValue;
  if(typeof delta!=='number')return '新旧分数无法相减（有一侧没有数值结论）。';
  if(delta===0)return '新旧分数相同（0）。';
  const direction=delta>0?'新报告更高 +':'新报告更低 ';
  return direction+delta+'。注意这是 B 减 A，不是绝对好坏。';
}

function ReportSide({label,side}:{label:string;side:CompareSide|undefined}){
  if(!side)return <div className="muted">{label}：未读入</div>;
  return <div>
    <strong>{label}</strong> <code>{side.reportId||side.source||'—'}</code>
    <small>
      {side.model?side.model+' · ':''}{'字段集 v'+side.fieldSetVersion}
      {side.buildId?' · '+side.buildId:''}
      {side.assetId?' · 资产 '+side.assetId.slice(0,8):' · 无资产编号'}
      {side.shape?' · '+side.shape:''}
    </small>
  </div>;
}

// CompareTable 是纯展示组件：测试直接渲染它，不必起请求。
export function CompareTable({document}:{document:ReportCompare}){
  const diffState=compareDiffState(document.channelDiff);
  // 「表没拿到」与「表里没有变化」是两件事：以前两者都印「没有任何通道差异」。
  if(diffState!=='known')
    return <p className="empty" role="status" data-diff-state={diffState}>{compareDiffUnknownText(diffState)}</p>;
  const rows=changeRows(document.channelDiff);
  if(!rows.length)return <p className="empty" role="status">{compareEmptyText({left:'a',right:'b',loaded:true})}</p>;
  return <div className="table-wrap">
    <table>
      <thead><tr>
        <th scope="col">通道</th><th scope="col">旧报告</th><th scope="col">新报告</th><th scope="col">分类</th>
      </tr></thead>
      <tbody>{rows.map(entry=><tr key={entry.key} data-kind={entry.kind} data-tone={kindTone(entry.kind)}>
        <td><code>{entry.key}</code><small>{entry.group}</small></td>
        <td><span className={entry.a.value?'value':'muted'}>{channelText(entry.a)}</span></td>
        <td><span className={entry.b.value?'value':'muted'}>{channelText(entry.b)}</span></td>
        <td><span className={'state '+kindTone(entry.kind)}>{kindLabel(entry.kind)}</span></td>
      </tr>)}</tbody>
    </table>
  </div>;
}

// ReportComparePage 挂在「报告对比」页：两个 id 输入框 + 结果。
// 不自动拉列表、不做自动配对——「拿哪两份比」是人的判断，不是猜出来的。
export function ReportComparePage(){
  const [left,setLeft]=useState('');
  const [right,setRight]=useState('');
  const [data,setData]=useState<ReportCompare>();
  const [error,setError]=useState('');
  const [loading,setLoading]=useState(false);
  // 在库列表：UUID 手填是最差的输入方式——眼睛要对着档案页抄。下拉里是「型号 · 时间」，
  // 选完直接落进 id；手填输入框保留，从链接或档案里抄来的 UUID 仍然走得通。
  const [picks,setPicks]=useState<Report[]>();
  useEffect(()=>{
    const controller=new AbortController();
    request<{items:Report[]}>('/api/admin/reports?limit=50',{signal:controller.signal})
      .then(page=>{if(!controller.signal.aborted)setPicks(page.items);}).catch(()=>{});
    return ()=>controller.abort();
  },[]);

  async function run(){
    if(loading)return;
    if(!left.trim()||!right.trim()){setError('需要两份报告的 id。');return;}
    setLoading(true);setError('');
    try{
      const value=await request<ReportCompare>(comparePath(left,right),{signal:AbortSignal.timeout(15000)});
      setData(value);
    }catch(err){setError(errorMessage(err));}
    finally{setLoading(false);}
  }

  return <main className="workspace">
    <section className="panel" aria-labelledby="report-compare">
    <div className="pane-title">
      <div><h2 id="report-compare" tabIndex={-1}>报告对比</h2>
        <p className="muted">两份报告逐通道对比。先回答「能不能比」，再回答「差在哪」。</p></div>
      <div className="actions"><span className="tag">只读</span></div>
    </div>
    <form className="reference-filters" role="search" aria-label="对比两份报告"
      onSubmit={event=>{event.preventDefault();void run();}}>
      <label>旧报告 id
        <input value={left} maxLength={64} placeholder="报告 UUID"
          onChange={event=>setLeft(event.target.value)}/></label>
      {picks&&<label>或从在库选择
        <select value="" onChange={event=>{if(event.target.value)setLeft(event.target.value);}}><option value="">选择报告…</option>
          {picks.map(item=><option key={item.id} value={item.id}>{(item.report.model||item.id.slice(0,8))+' · '+shortDate(item.report.capturedAtEpochMs>0?new Date(item.report.capturedAtEpochMs).toISOString():item.receivedAt)}</option>)}
        </select></label>}
      <label>新报告 id
        <input value={right} maxLength={64} placeholder="报告 UUID"
          onChange={event=>setRight(event.target.value)}/></label>
      {picks&&<label>或从在库选择
        <select value="" onChange={event=>{if(event.target.value)setRight(event.target.value);}}><option value="">选择报告…</option>
          {picks.map(item=><option key={item.id} value={item.id}>{(item.report.model||item.id.slice(0,8))+' · '+shortDate(item.report.capturedAtEpochMs>0?new Date(item.report.capturedAtEpochMs).toISOString():item.receivedAt)}</option>)}
        </select></label>}
      <div className="actions">
        <button type="submit" disabled={loading}>{loading?'对比中…':'对比'}</button>
        <button type="button" className="secondary" disabled={loading}
          onClick={()=>{setLeft('');setRight('');setData(undefined);setError('');}}>清空</button>
      </div>
    </form>
    {error&&<p className="panel inset error" role="alert">{error}</p>}
    {data?<>
      <p className="inset" data-comparable={data.comparable?'true':'false'} role={data.comparable?undefined:'alert'}>
        <strong>{data.comparable?'可比：可以做「改动前 / 改动后」读':'不可比：差异不能归因于 ROM 改动'}</strong>
      </p>
      <ul className="inset muted" aria-label="可比性说明">
        {notesText(data).map((note,index)=><li key={index}>{note}</li>)}
      </ul>
      <p className="inset" data-verdict role="status">{data.verdict}</p>
      <div className="inset muted">
        <ReportSide label="旧报告" side={data.reports?.a}/>
        <ReportSide label="新报告" side={data.reports?.b}/>
        <p>{'分数：'+scoreLine(data.score?.a)+' → '+scoreLine(data.score?.b)}</p>
        <p>{deltaText(data)}</p>
      </div>
      <p className="muted inset" data-totals-state={compareTotalsState(data.totals)}>{diffTotals(data)}</p>
      {/* 三种状态：true=有变化、false=后端算过且没有、unknown=没拿到。
          以前只有 true/false，「没拿到」被画成「没有变化」。 */}
      <p className="inset" data-scoring-relevant={
        Array.isArray(data.scoringRelevant)?(data.scoringRelevant.length?'true':'false'):'unknown'}>
        {relevantText(data)}
      </p>
      <CompareTable document={data}/>
    </>:<p className="empty" role="status">{loading?'正在对比…':compareEmptyText({left,right,loaded:false})}</p>}
    </section>
  </main>;
}
