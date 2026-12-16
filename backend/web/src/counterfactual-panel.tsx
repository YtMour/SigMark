import {useEffect,useState} from 'react';
import {errorMessage,request} from './console-api';

// 反事实探针面板：改一个字段，看判定会怎么变。
//
// 为什么要有这一块：现有界面都在回答「这台机现在被判成什么」，
// 而红队要问的是「如果只改这一处，会不会被抓」。API 已经在了（POST …/counterfactual），
// 没有界面就等于只有会写 curl 的人能用。
//
// 它是**只读**的：只算不改，不落库。文案里必须写这句，否则读者会以为自己在改报告。

type CounterfactualResult = {
  schema:string;
  reportId:string;
  baseValue:number|null;
  baseBand:string;
  trialValue:number|null;
  trialBand:string;
  valueDelta:number;
  bandChanged:boolean;
  addedCodes:string[];
  removedCodes:string[];
  addedGaps:string[];
  removedGaps:string[];
  applied:string[];
  ignored:string[];
  // H16：Applied 里「值根本没进判定」的那些键（判据在用它，但内核来源的值
  // 在判定之前被丢弃）。不渲染它，读者只会看到 note 与 ignored——
  // 被丢弃的行会同时出现在「没影响」的读法里。
  downgraded?:string[];
  note:string;
};

// 结果区拆成独立组件：首帧测试与降级形状测试都要能直接喂 result 渲染，
// 而不必经过一次真的 POST。面板自己只负责表单与状态。
export function CounterfactualResult({result}:{result:CounterfactualResult}) {
  const lower=(result.valueDelta??0)<0;
  return <div className="counterfactual-result">
    <p className="counterfactual-verdict">
      <span className="muted">基准</span> <b>{result.baseValue??'—'}/{result.baseBand}</b>
      <span className="muted"> → 试算</span> <b>{result.trialValue??'—'}/{result.trialBand}</b>
      <span className={'counterfactual-delta '+(lower?'is-worse':'is-better')}>
        Δ{result.valueDelta>0?'+':''}{result.valueDelta}
      </span>
      {result.bandChanged&&<span className="tag security-review">跨档</span>}
    </p>

    <p className="muted">{result.note}</p>

    {!!result.removedCodes?.length&&<p><b>撤掉的扣分</b>：{result.removedCodes.join('、')}</p>}
    {!!result.addedCodes?.length&&<p><b>新增的扣分</b>：{result.addedCodes.join('、')}</p>}
    {!!result.removedGaps?.length&&<p><b>消失的缺口</b>：{result.removedGaps.join('；')}</p>}
    {!!result.addedGaps?.length&&<p><b>新增的缺口</b>：{result.addedGaps.join('；')}</p>}
    {!!result.ignored?.length&&<p className="muted"><b>被忽略</b>：{result.ignored.join('、')}（报告里没有这些行）</p>}
    {!!result.downgraded?.length&&<p className="counterfactual-downgraded"><b>被降级</b>：
      {result.downgraded.join('、')}（判据在用这些字段，但改进去的值在判定之前就被丢弃了——不是「没影响」）</p>}
  </div>;
}

export function CounterfactualPanel({reportId}:{reportId:string}) {
  const [expression,setExpression]=useState('system.device=ovaltine');
  const [result,setResult]=useState<CounterfactualResult|null>(null);
  const [busy,setBusy]=useState(false);
  const [error,setError]=useState('');

  // 换报告就清空：上一份的试算结果挂在新报告上，比不显示更糟。
  useEffect(()=>{setResult(null);setError('');},[reportId]);

  const run=async()=>{
    const split=expression.indexOf('=');
    if(split<1){setError('格式应为 group.key=值，例如 system.device=ovaltine');return;}
    const key=expression.slice(0,split).trim();
    const value=expression.slice(split+1).trim();
    if(!key.includes('.')){setError('键要写成 group.key（带点号），例如 system.device');return;}
    setBusy(true);setError('');
    try{
      const data=await request<CounterfactualResult>('/api/admin/reports/'+reportId+'/counterfactual',{
        method:'POST',
        body:JSON.stringify({overrides:[{key,value}]}),
      });
      setResult(data);
    }catch(err){setError(errorMessage(err));setResult(null);}
    finally{setBusy(false);}
  };

  return <section className="panel counterfactual-panel" aria-label="反事实探针">
    <div className="pane-title">
      <div>
        <h3>反事实探针</h3>
        <p className="muted">改一个字段，看判定会怎么变。<b>只算不改，不落库</b>——它是「如果」，不是「事实」。</p>
      </div>
    </div>

    <form className="counterfactual-form" onSubmit={event=>{event.preventDefault();void run();}}>
      <label>
        <span>字段覆盖</span>
        <input value={expression} spellCheck={false}
          placeholder="system.device=ovaltine"
          onChange={event=>setExpression(event.target.value)}/>
      </label>
      <button type="submit" className="primary" disabled={busy}>{busy?'正在试算…':'试算'}</button>
    </form>
    {error&&<p role="alert" className="error">{error}</p>}

    {result&&<CounterfactualResult result={result}/>}
  </section>;
}
