import {useEffect,useState} from 'react';
import {errorMessage,request} from './console-api';

// 反事实排行榜面板：不指定字段，让后端把整份报告逐行改成「读不到」，再按影响排序。
//
// 与旁边那块「反事实探针」的分工：探针回答「改我点的这一处会怎样」，这块回答
// 「这份报告里先动哪一处最值钱」。两侧走的是后端同一条判定链（scoreReportDocument），
// 所以两处结论可以直接对着看。
//
// ## 为什么结果区要拆成一个只吃一份响应的纯组件（CounterfactualRankView）
//
// 面板自己第一帧只有按钮和说明，真正的结果要等一次 POST 回来。守卫要钉的却是**结果区
// 的 markup**（「没有降级行时一个字节都不多」），所以结果区必须能单独渲染——和
// device-profile.tsx 里 ProfileLabelCard 拆出来的理由一模一样：拿改前的真实 markup 当基线，
// 而不是手抄一份期望值再去比。渲染入口在 test/render-harness.mjs。
//
// ## 这一栏回答什么
//
// rows 只装「改了有反应」的行。没反应的行里有一类被后端单列成 downgraded：判据在用它，
// 但它的内核来源在这次采集里被判成投影，打分入口在读值之前就把整行降级成未读。
// 这种行改成什么都不会有反应——可它不是「没影响」，修法也不是去补一条判据。
//
// 它是**只读**的：只算不改，不落库。文案里要写这句，否则读者会以为自己在改报告。

type RankRow = {key:string;valueDelta:number;bandChanged:boolean;addedCodes:string[]|null;removedCodes:string[]|null};
// 降级行：试过了，但值在判定入口就被丢弃，所以改成什么都不可能有反应。
type RankDowngradedRow = {key:string;reason:string};
type CounterfactualRank = {
  schema:string;
  reportId:string;
  baseValue:number|null;
  baseBand:string;
  rows:RankRow[]|null;
  // 后端契约是 []（不是 null），但老响应可能连这个字段都没有：两种都当「没有降级行」。
  downgraded?:RankDowngradedRow[]|null;
  note:string;
};

// downgradedRows 只做一件事：把「没有这一栏」归一成空数组。
// 不归一的话，一个裸的 .length 就能把整块面板炸成白屏——运维看到的是「报告页坏了」，
// 而不是「少一栏」，那比缺少信息严重得多。
export function downgradedRows(rank:CounterfactualRank|null|undefined){
  return Array.isArray(rank?.downgraded)?rank.downgraded:[];
}

// rankCodes 把一行的扣分变化压成一句：撤掉的在前，新增的在后。
// 两侧同时出现是常态（改一处往往撤一条、又触发一条），只报一侧会把结论说反。
function rankCodes(row:RankRow){
  const parts:string[]=[];
  if(row.removedCodes?.length)parts.push('撤掉 '+row.removedCodes.join('、'));
  if(row.addedCodes?.length)parts.push('新增 '+row.addedCodes.join('、'));
  return parts.length>0?parts.join('；'):'—';
}

// CounterfactualRankView 只负责把一份响应画出来，不请求、不留状态。
// 拆开是为了让「降级栏为空时逐字节不变」这条约定能拿真实 markup 当基线（见文件头）。
export function CounterfactualRankView({rank}:{rank:CounterfactualRank}) {
  const rows=rank.rows??[];
  const downgraded=downgradedRows(rank);
  return <div className="counterfactual-rank-result">
    <p className="counterfactual-rank-summary"><span className="muted">基准</span> <b>{rank.baseValue??'—'}/{rank.baseBand}</b></p>
    <p className="muted">{rank.note}</p>
    {rows.length>0?<table className="counterfactual-rank-table">
      <caption>改了有反应的字段（按「删掉它之后分掉多少」排序）</caption>
      <thead><tr><th>字段</th><th>删掉它之后</th><th>跨档</th><th>扣分变化</th></tr></thead>
      <tbody>
        {rows.map(row=><tr key={row.key}>
          <td><code>{row.key}</code></td>
          <td className="counterfactual-rank-delta">{row.valueDelta>0?'+':''}{row.valueDelta}</td>
          <td>{row.bandChanged?<span className="tag security-review">跨档</span>:'—'}</td>
          <td>{rankCodes(row)}</td>
        </tr>)}
      </tbody>
    </table>:<p className="muted">逐行试过，没有一行的改动会移动判定。</p>}
    {/* 降级栏：只有真的有降级行时才存在。
        空数组 / 字段缺失时这里必须一个字节都不渲染——老响应与接线前的 markup 逐字节相同，
        基线是 test/counterfactual-rank-baseline.html（由接线前的真实渲染生成，不是手抄）。 */}
    {downgraded.length>0&&<div className="counterfactual-rank-downgraded">
      <h4>这些行被降级——不是「没影响」（<b>{downgraded.length}</b> 行）</h4>
      <p className="muted">它们的值在判定入口就被丢弃了（内核来源被判成投影），所以改成什么都不会有反应。判据在用它，只是这次拿不到可信的值——要查的是那条内核通道为什么被换掉，不是去补一条判据。</p>
      <dl>
        {downgraded.map((row,index)=><div key={row.key+'#'+index}>
          <dt><code>{row.key}</code></dt>
          <dd>{row.reason||'这次采集里它的来源被判为投影，内容没有进判定'}</dd>
        </div>)}
      </dl>
    </div>}
  </div>;
}

export function CounterfactualRankPanel({reportId}:{reportId:string}) {
  const [rank,setRank]=useState<CounterfactualRank|null>(null);
  const [busy,setBusy]=useState(false);
  const [error,setError]=useState('');

  // 换报告就清空：上一份的排行挂在新报告上，比不显示更糟。
  useEffect(()=>{setRank(null);setError('');},[reportId]);

  const run=async()=>{
    setBusy(true);setError('');
    try{
      setRank(await request<CounterfactualRank>('/api/admin/reports/'+reportId+'/counterfactual/rank',{method:'POST'}));
    }catch(err){setError(errorMessage(err));setRank(null);}
    finally{setBusy(false);}
  };

  return <section className="panel counterfactual-rank-panel" aria-label="反事实排行">
    <div className="pane-title">
      <div>
        <h3>反事实排行</h3>
        <p className="muted">不指定字段，逐个改成读不到，看<b>先动哪一处最值钱</b>。<b>只算不改，不落库</b>。</p>
      </div>
      <button type="button" className="primary" disabled={busy} onClick={()=>void run()}>
        {busy?'正在排行…':(rank?'重新排行':'生成排行')}
      </button>
    </div>

    {error&&<p role="alert" className="error">{error}</p>}

    {rank&&<CounterfactualRankView rank={rank}/>}
  </section>;
}