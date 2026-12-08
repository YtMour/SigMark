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

export function HonestBaselinePanel({payload:injected}:{payload?:HonestBaselinePayload}={}){
  const [payload,setPayload]=useState<HonestBaselinePayload|null>(injected??null);
  const [error,setError]=useState('');
  const [loading,setLoading]=useState(!injected);

  useEffect(()=>{
    if(injected)return;
    const control=new AbortController();
    setError('');setLoading(true);
    request<HonestBaselinePayload>(honestBaselineEndpoint,{signal:control.signal}).then(data=>{
      if(!control.signal.aborted)setPayload(data);
    }).catch(error=>{if(!control.signal.aborted)setError(errorMessage(error));})
      .finally(()=>{if(!control.signal.aborted)setLoading(false);});
    return()=>control.abort();
  },[injected]);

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


/* ───────────────────────── 准确率（混淆矩阵） ─────────────────────────

   与诚实基准的分工：诚实基准回答「诚实设备有没有被冤枉」，一块矩阵回答
   「伪装有没有被抓到、诚实有没有被放过」。两个数字合起来才是准确率的样子。

   三条纪律，和 Go 侧 accuracy.go 一一对应：
     1. accuracy 为 null 时显示「没测」，不显示 0；
     2. 没结论的报告单列，不并进任何一格；
     3. 样本少于 10 份时不许把它叫「准确率」。                              */

export type AccuracyCell = {n:number; items:string[]|null};
export type AccuracyPayload = {
  schema:string; n:number;
  disguised:{caught:AccuracyCell; missed:AccuracyCell};
  honest:{passed:AccuracyCell; falseAlarm:AccuracyCell};
  undecided:number;
  accuracy:number|null;
  // byCode：每一条扣分判据的真值对照，误报多的排前面（后端已排序）。
  // 矩阵只说「这台诚实机器掉到 B」，这张表说「是 MODEL_CODENAME_CONFLICT 扣的」——
  // 没有它，一条判据冤枉了几台诚实机器无法统计，只能等用户投诉。
  byCode?:{code:string; caught:number; falseAlarm:number; falseAlarmItems:string[]}[];
  // 标注覆盖率：分母必须摆在数字旁边，否则 accuracy=1.0 会被读成「全对」。
  coverage?:{labelled:number; active:number; note:string};
  note:string;
};

export const accuracyEndpoint='/api/admin/adversary/accuracy';

// accuracyItems 把一格里的报告 ID 折成「显示哪几个 + 还剩几个」。
//
// 为什么非要把 ID 摆出来：这张表的读者是运维，他要做的下一步是「去核对那一份报告」。
// 只给数字的话，唯一的出路是再 curl 一次 API —— 而取代那个 curl 正是这个面板存在的
// 理由（2026-12-07：面板上线时只显示计数，仍然要 curl 才知道是哪几份）。
// 一格里超过 6 份就折叠：面板是概览，不是清单页。
export type AccuracyItemView={shown:string[];hidden:number};
export function accuracyItems(cell?:AccuracyCell):AccuracyItemView{
  const items=(cell?.items??[]).filter(Boolean);
  const shown=items.slice(0,6);
  return {shown,hidden:Math.max(0,items.length-shown.length)};
}


// accuracyHeadline 是给人看的一句话。
//
// 刻意不返回百分比：调用方要先把「能不能报比例」这件事决定掉，
// 再决定显示什么。把 null 当 0 显示、把 n=2 说成「准确率 100%」都是骗人。
export type AccuracyVerdict = {kind:'untested'|'thin'|'measured'; headline:string};

export function accuracyVerdict(payload:AccuracyPayload):AccuracyVerdict{
  const n=Number(payload.n)||0;
  const decided=(Number(payload.disguised?.caught?.n)||0)
    +(Number(payload.disguised?.missed?.n)||0)
    +(Number(payload.honest?.passed?.n)||0)
    +(Number(payload.honest?.falseAlarm?.n)||0);
  if(n===0)return {kind:'untested',headline:'还没有带真值标注的报告：准确率**没测**'};
  if(decided===0)return {kind:'untested',
    headline:`已标注 ${n} 份，但都没有产生结论，准确率算不出来`};
  if(decided<10)return {kind:'thin',
    headline:`已标注 ${n} 份，其中有结论 ${decided} 份（样本太少，不能叫准确率）`};
  const caught=Number(payload.disguised?.caught?.n)||0;
  const passed=Number(payload.honest?.passed?.n)||0;
  return {kind:'measured',headline:`有结论 ${decided} 份，判对 ${caught+passed} 份`};
}

export function AccuracyPanel({payload:injected}:{payload?:AccuracyPayload}={}){
  const [payload,setPayload]=useState<AccuracyPayload|null>(injected??null);
  const [error,setError]=useState('');
  const [loading,setLoading]=useState(!injected);

  useEffect(()=>{
    if(injected)return;
    const control=new AbortController();
    setError('');setLoading(true);
    request<AccuracyPayload>(accuracyEndpoint,{signal:control.signal}).then(data=>{
      if(!control.signal.aborted)setPayload(data);
    }).catch(error=>{if(!control.signal.aborted)setError(errorMessage(error));})
      .finally(()=>{if(!control.signal.aborted)setLoading(false);});
    return()=>control.abort();
  },[injected]);

  if(loading)return <section className="panel" aria-label="判准程度"><p className="muted">正在读取混淆矩阵…</p></section>;
  if(error)return <section className="panel" aria-label="判准程度"><p className="error">{error}</p></section>;
  if(!payload)return null;

  const verdict=accuracyVerdict(payload);
  const cell=(label:string,value:AccuracyCell|undefined,bad:boolean)=>{
    const count=Number(value?.n)||0;
    const items=accuracyItems(value);
    return <div>
      <dt>{label}</dt>
      <dd className={bad&&count>0?'error':''}>{count}{count>0&&items.shown.length>0
        ? <ul className="hits" aria-label={`${label}的报告`}>
            {items.shown.map(id=><li key={id}><code title={id}>{id.slice(0,8)}</code></li>)}
            {items.hidden>0&&<li className="muted">还有 {items.hidden} 份</li>}
          </ul>
        : null}</dd>
    </div>;
  };

  return <section className="panel" aria-label="判准程度">
    <h3>判准程度（混淆矩阵）</h3>
    <p><b>{verdict.headline}</b></p>
    {/* n=0 时不显示任何 0：那会被读成「都错」或「都对」，而事实是「没测」。 */}
    {verdict.kind==='untested'
      ? null
      : <dl className="honest-baseline-counts">
          {cell('伪装·抓到',payload.disguised?.caught,false)}
          {cell('伪装·漏掉',payload.disguised?.missed,true)}
          {cell('诚实·通过',payload.honest?.passed,false)}
          {cell('诚实·误报',payload.honest?.falseAlarm,true)}
          {cell('没结论',{n:payload.undecided,items:null},false)}
        </dl>}
      {/* 覆盖率：分母摆出来，避免「只标了 2 份」被读成「全对」。 */}
      {payload.coverage
        ? <p className="muted honest-baseline-coverage">
            已标注 <b>{payload.coverage.labelled}</b> / {payload.coverage.active} 份 —— {payload.coverage.note}
          </p>
        : null}
      {/* 逐条判据的误报账：只在有数据时出现。误报不等于判错，但它是「该复核」的信号。 */}
      {(payload.byCode??[]).length>0
        ? <table className="honest-baseline-by-code">
            <caption>逐条判据：抓到 / 误报</caption>
            <thead><tr><th>判据</th><th>抓到</th><th>误报</th></tr></thead>
            <tbody>
              {(payload.byCode??[]).map(row=>
                <tr key={row.code} className={row.falseAlarm>0?'warn':''}>
                  <td>{row.code}</td>
                  <td>{row.caught}</td>
                  <td title={(row.falseAlarmItems??[]).join("、")}>{row.falseAlarm}</td>
                </tr>)}
            </tbody>
          </table>
        : null}
    <p className="muted">{payload.note}</p>
    <p className="muted">
      真值存在 report_truth，判定每次实时算；判定链**不读**真值
      （TestJudgmentPathNeverReadsGroundTruth 扫源码守着）。
      没结论的报告不计入任何一格，也不计入分母。
    </p>
  </section>;
}
