// 为什么单开这个文件：复测对比是整页最长的一段——基线选择、汇总行、复测计数、
// 证据对照表和每一行叠在同一棵树里。表格行拆成组件必须和表格放在一起才有意义，
// 所以整段对比独占一个文件；页面文件里它就剩一行 <SecurityCompareSection/>。
import {AcceptanceComparison} from './acceptance-panel';
import {ReportPicker} from './report-picker';
import {caption,saveDownload,type Report} from './reports';
import {regressionResult} from './regression';
import type {Baseline,useBaselines} from './baselines';
import type {Parameter} from './compare';
import {compareSummary,type CompareCategory,type CompareSummary,type CompareVerdict} from './security-rules';

type Library=ReturnType<typeof useBaselines>;
type SelectionPatch={baseline?:string;saved?:string;expectUnlock?:boolean;retest?:boolean};
type CompareRow={key:string;title:string;category:CompareCategory;baseline?:Parameter;current?:Parameter;
  verdict:CompareVerdict;note:string};

const changeLabels={unchanged:'读数一致',changed:'读数变化',review:'建议复核',expected:'预期变化',context:'读取依据变化',
  insufficient:'证据不足',not_archived:'一侧未归档',restricted:'受限'};
const changeCategories:Record<string,string>={boot:'启动链',rom:'ROM 与系统',runtime:'运行时',protection:'保护状态',identity:'身份声明'};

export function SecurityCompareSection({report,baseline,profileName,asset,library,matching,others,useSaved,
  left,referenceError,result,pair,relation,expectUnlock,changes,select,
  showHistoryPicker,setShowHistoryPicker,showOtherBaselines,setShowOtherBaselines}:{
  report:Report;baseline:string;profileName?:string;asset?:string;library:Library;
  matching:Baseline[];others:Baseline[];useSaved:(item:Baseline)=>void;
  left?:Report;
  referenceError:string;result?:ReturnType<typeof regressionResult>;pair:boolean;relation:string;
  expectUnlock:boolean;changes:CompareRow[];select:(patch:SelectionPatch)=>void;
  showHistoryPicker:boolean;setShowHistoryPicker:(value:boolean|((open:boolean)=>boolean))=>void;
  showOtherBaselines:boolean;setShowOtherBaselines:(value:boolean|((open:boolean)=>boolean))=>void;
}){
  const id=report.id;
  const summary:CompareSummary=compareSummary(changes);
  const reviewRows=changes.filter(row=>row.verdict==='review').length;
  // 汇总行的 title 提示把五个分类摊平：屏幕上只放得下总数，逐类细节留在悬停里。
  const categoryOutline=Object.entries(summary.byCategory).map(([category,counts])=>
    `${changeCategories[category]} 一致 ${counts.unchanged} / 变化 ${counts.changed} / 受限 ${counts.restricted} / 未归档 ${counts.notArchived} / 证据不足 ${counts.insufficient}`).join('；');
  return <section className="panel security-change" aria-label="安全变化对比">
    <div className="pane-title"><div><h2>{baseline?'安全变化对比':'选择复测基线'}</h2>
      <p className="muted">{baseline?(profileName??`临时基线 · ${baseline.slice(0,8)}`):'当前报告已带入。请选择一份基线，不会自动开始比较。'}</p></div>
      <div className="actions">
      {baseline&&<button className="secondary" type="button" onClick={()=>select({baseline:'',saved:'',expectUnlock:undefined,retest:true})}>更换基线</button>}
      {result&&<button type="button" className="secondary" onClick={()=>saveDownload(
        new Blob([JSON.stringify(result,null,2)],{type:'application/json'}),
        `SigMark-regression-${id.slice(0,8)}.json`)}>导出对比 JSON</button>}
      <button className="text-button" type="button" onClick={()=>select({baseline:'',saved:'',expectUnlock:undefined,retest:false})}>退出复测</button>
      </div></div>
    {left&&!referenceError&&<p className="muted comparison-summary" aria-label="安全对照汇总" title={categoryOutline}>
      共 {summary.total} 项对照 · 一致 {summary.unchanged} · 变化 {summary.changed} · 建议复核 {reviewRows} · 受限 {summary.restricted} · 一侧未归档 {summary.notArchived} · 证据不足 {summary.insufficient}
    </p>}
    {!baseline&&<div className="baseline-picker">
      <h3>同设备的已保存基线</h3>
      {library.loading?<p className="muted" role="status">正在读取已保存基线…</p>:
        library.error?<p className="error" role="alert">{library.error} <button type="button" className="secondary" onClick={library.reload}>重试</button></p>:
        matching.length?<BaselineChoices items={matching} asset={asset} use={useSaved}/>:<p className="muted">{asset?'此设备没有可用的已保存基线。':'当前报告未归组，无法识别同设备基线。'}</p>}
      <div className="actions">
        <button type="button" className="secondary" aria-expanded={showHistoryPicker} onClick={()=>setShowHistoryPicker(open=>!open)}>从历史报告选择</button>
        {!!others.length&&<button type="button" className="text-button" aria-expanded={showOtherBaselines} onClick={()=>setShowOtherBaselines(open=>!open)}>其他已保存基线 · {others.length}</button>}
      </div>
      {showOtherBaselines&&<BaselineChoices items={others} asset={asset} use={useSaved}/>}
      {showHistoryPicker&&<ReportPicker key={id} label="基线报告" value="" select={value=>{
        if(value){select({baseline:value,saved:'',expectUnlock:false,retest:true});setShowHistoryPicker(false);}
      }} exclude={id} asset={asset}/>}
    </div>}
    {referenceError?<p className="error inset" role="alert">{referenceError}</p>:baseline&&!left?
      <p className="empty" role="status">正在读取基线…</p>:left&&result&&<>
        <section className="regression-counters" aria-label="复测摘要">
          <div><b>{result.verdicts.review}</b> 建议复核</div><div><b>{result.verdicts.insufficient}</b> 安全证据不足</div>
          <div><b>{result.counts.lostValue}</b> 已归档字段失去读数</div><div><b>{result.counts.currentOnly}</b> 当前新增归档字段</div>
        </section>
        <AcceptanceComparison result={result.acceptance}/>
        <div className="security-compare-note">
          <p>{pair?'同一仓库设备的两次采样。':relation==='different'?'跨设备对照：两份报告属于不同设备，不代表同一台设备的变化。':'设备归属未确认：只做证据对照，不应视为某部手机的变化。'}</p>
          {pair&&<label className="build-check"><input type="checkbox" checked={expectUnlock} onChange={e=>select({expectUnlock:e.target.checked})}/>本次实验 ROM 预期解锁</label>}
          {(left.report.fieldSetVersion??0)!==(report.report.fieldSetVersion??0)&&
            <p>字段集不同。新增字段或缺失证据不计为变化。</p>}
          {left.report.capturedAtEpochMs>=report.report.capturedAtEpochMs&&<p>基线采样时间不早于当前样本，请检查选择顺序。</p>}
          {result.context.network.expected&&<p className={result.context.network.state==='mismatch'?'security-review':undefined}>
            预期默认网络：{caption(result.context.network.expected)} · 基线：{caption(result.context.network.baseline??'unknown')} · 当前：{caption(result.context.network.current??'unknown')} · {
              {matched:'条件一致',mismatch:'条件不一致，建议在相同网络下复测',insufficient:'证据不足',not_required:''}[result.context.network.state]}
          </p>}
          <a className="subtle-link" href={'#reports?report='+left.id}>查看基线原报告 →</a>
        </div>
        <div className="stats-table-scroll" role="region" aria-label="安全证据对照表，可横向滚动" tabIndex={0}>
          <table className="security-compare-table"><thead><tr><th>证据</th><th>基线读数</th><th>当前读数</th><th>结果</th></tr></thead>
            <tbody>{changes.map(row=><SecurityCompareRow key={row.key} row={row}/>)}</tbody></table>
        </div>
      </>}
  </section>;
}

export function SecurityCompareRow({row}:{row:CompareRow}){
  // 行内三列的顺序（证据 / 基线 / 当前 / 结果）是表格表头定下的契约，不能重排。
  return <tr><th scope="row">{row.title}<small><code>{row.key}</code> · {changeCategories[row.category]}</small></th>
    <td><CompareEvidence evidence={row.baseline}/></td><td><CompareEvidence evidence={row.current}/></td>
    <td><b className={row.verdict==='review'?'security-review':undefined}>{changeLabels[row.verdict]}</b><small>{row.note}</small></td>
  </tr>;
}

function CompareEvidence({evidence}:{evidence?:Parameter}){
  if(!evidence)return <small>未归档</small>;
  return <><span>{evidence.value??caption(evidence.status)}</span>
    <small>{evidence.source}{evidence.reason?' · '+caption(evidence.reason):''}{evidence.errno!=null?' · errno='+evidence.errno:''}</small></>;
}

function BaselineChoices({items,asset,use}:{items:Baseline[];asset?:string;use:(item:Baseline)=>void}){
  return <ul className="baseline-choices">{items.map(item=>
    <li key={item.id}>
      <div><strong>{item.name}</strong><small>{item.model} · {item.batch} · {item.reportId.slice(0,8)}{item.assetId&&asset&&item.assetId!==asset?' · 跨设备对照':''}</small></div>
      <button type="button" className="secondary" onClick={()=>use(item)} aria-label={`使用基线：${item.name}`}>使用基线</button>
    </li>)}</ul>;
}
