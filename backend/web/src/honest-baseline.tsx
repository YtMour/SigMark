import {useEffect,useState} from 'react';
import {errorMessage,request} from './console-api';

// 诚实基准面板：误报率的**分母**。
//
// ## 这一块为什么要存在
//
// 到 2026-12-05 为止，库里的全部报告都来自改装设备。这意味着
// 「把一台诚实机器判成可疑」的概率**无法估计**——算不出来，不是算出来不好看。
//
// 后端已经给出 n 与误报数，但这个面板的存在理由不是「显示数字」，
// 而是**拦住三种把数字说漂亮的做法**：
//
//   1. n=0 时不许显示「误报 0」——那是「没测」，不是「没问题」。
//      所以 n=0 时整块面板只显示后端的 note，不显示任何 0。
//   2. 样本少时不许报「准确率」。n<3 只能说流程跑通。
//   3. 缺席（missing）不许算进通过。它单独占一栏，和通过、误报并列。
//
// 三种都是同一个错误的变体：**用缺席当合格**。

export type HonestBaselineItem={
  assetId:string;deviceModel:string;soc:string;romKind:string;
  expectedBand:string;note:string;collectedAt:string;
  reportId?:string;band?:string;value?:number|null;
  falsePositive?:boolean;missing?:boolean;
};

export type HonestBaselinePayload={
  schema:string;n:number;bands:Record<string,number>|null;
  falsePositives:number;missing:number;
  items:HonestBaselineItem[]|null;note:string;
};

export const honestBaselineEndpoint='/api/admin/baseline/accuracy';

// honestBaselineVerdict 把 payload 折成一句能直接读的话。
//
// 刻意返回结构化结果而不是直接拼字符串：测试要能分别断言
// 「n=0 时不提误报」和「n>0 时才提误报」这两件事。
export type HonestBaselineVerdict={
  kind:'untested'|'thin'|'measured';
  headline:string;
  // showFalsePositives 决定前端要不要显示误报那一栏。
  // n=0 时它必须是 false——显示「误报 0」会让读者以为测过了。
  showFalsePositives:boolean;
};

export function honestBaselineVerdict(payload:HonestBaselinePayload):HonestBaselineVerdict{
  const n=Number(payload.n)||0;
  if(n===0){
    return {kind:'untested',headline:'还没有诚实基准设备：误报率**没测**，不是零',showFalsePositives:false};
  }
  const falsePositives=Number(payload.falsePositives)||0;
  if(n<3){
    return {kind:'thin',headline:`已测 ${n} 台诚实设备（样本太少，不能当误报率）`,showFalsePositives:true};
  }
  return {kind:'measured',headline:`已测 ${n} 台诚实设备，误报 ${falsePositives} 起`,showFalsePositives:true};
}

// honestBaselineTone 是语气：untested 不是错误，是「还没开始」。
// 用 error 语气会让一个诚实的空白看起来像故障。
export function honestBaselineTone(kind:HonestBaselineVerdict['kind']):'ok'|'warn'|'error'|'muted'{
  if(kind==='measured')return 'ok';
  if(kind==='thin')return 'warn';
  return 'muted';
}

export function HonestBaselinePanel(){
  const [payload,setPayload]=useState<HonestBaselinePayload|null>(null);
  const [error,setError]=useState('');
  const [loading,setLoading]=useState(true);

  useEffect(()=>{
    const control=new AbortController();
    setError('');setLoading(true);
    request<HonestBaselinePayload>(honestBaselineEndpoint,{signal:control.signal}).then(data=>{
      if(!control.signal.aborted)setPayload(data);
    }).catch(error=>{if(!control.signal.aborted)setError(errorMessage(error));})
      .finally(()=>{if(!control.signal.aborted)setLoading(false);});
    return()=>control.abort();
  },[]);

  if(loading)return <section className="panel" aria-label="诚实基准"><p className="muted">正在读取诚实基准…</p></section>;
  if(error)return <section className="panel" aria-label="诚实基准"><p className="error">{error}</p></section>;
  if(!payload)return null;

  const verdict=honestBaselineVerdict(payload);
  const tone=honestBaselineTone(verdict.kind);
  const items=payload.items??[];

  return <section className="panel" aria-label="诚实基准">
    <h3>诚实基准（误报率的分母）</h3>
    <p className={`honest-baseline-headline ${tone}`}><b>{verdict.headline}</b></p>

    {/* n=0 时只显示后端那句话，不显示任何 0。
        显示「误报 0 / 缺失 0」会让读者以为测过了。 */}
    {verdict.showFalsePositives
      ? <dl className="honest-baseline-counts">
          <div><dt>已测</dt><dd>{payload.n}</dd></div>
          <div><dt>误报（C/D）</dt><dd className={payload.falsePositives>0?'error':''}>{payload.falsePositives}</dd></div>
          <div><dt>尚无报告</dt><dd>{payload.missing}</dd></div>
        </dl>
      : null}

    <p className="muted">{payload.note}</p>

    {items.length>0
      ? <table className="honest-baseline-table">
          <thead><tr>
            <th>设备</th><th>SoC</th><th>ROM</th><th>实测</th><th>结果</th>
          </tr></thead>
          <tbody>{items.map(item=><tr key={item.assetId}>
            <td>{item.deviceModel}</td>
            <td><code>{item.soc}</code></td>
            <td>{item.romKind==='stock'?'原厂':'第三方'}</td>
            <td>{item.missing?'（无报告）':`${item.band??'?'}${item.value==null?'':` / ${item.value}`}`}</td>
            <td className={item.missing?'muted':item.falsePositive?'error':''}>
              {item.missing?'尚无报告（不算通过）':item.falsePositive?'误报':'通过'}
            </td>
          </tr>)}</tbody>
        </table>
      : null}

    <p className="muted">
      基准设备的「诚实」是**采集者的声明**，不是报告自身的属性；判定链不读这张表
      （`TestJudgmentPathNeverReadsGroundTruth` 扫源码守着）。
    </p>
  </section>;
}