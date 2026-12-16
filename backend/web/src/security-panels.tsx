// 为什么单开这个文件：页头与筛选栏、空态与加载态、安全读数面板、外部记录面板，
// 原来全铺在 SecurityPage 同一段 215 行 JSX 里。它们只吃 props：不发请求、
// 不读 location.hash、不持状态，所以搬出来不会把数据流切碎。
// 结果是页面文件只剩「取数据 + 往这些盒子里塞」，改文案也不用一路翻数据逻辑。
import type {ReactNode} from 'react';
import {BaselineLibrary,useBaselines,type Baseline} from './baselines';
import {LocalIdentityComparison,ObservationPanel,SavedIdentityReview} from './observation-panel';
import {PageHead} from './workspace-ui';
import {ReportFlow} from './report-flow';
import {ReportPicker} from './report-picker';
import {caption,type IdentityReview,type Report} from './reports';
import {reportWorkspaceLink,type ReportFilters} from './workspace-route';
import type {Parameter} from './compare';
import type {ReleaseReference} from './security-rules';

// 证据柜的四种读数状态。文案属于页面契约，原样搬过来，一个字都没改。
const labels={observed:'有读数',review:'建议复核',unknown:'证据不足',context:'环境线索'};
type CheckRow={id:string;title:string;state:keyof typeof labels;finding:string;fields:string[]};
type Library=ReturnType<typeof useBaselines>;

export function SecurityHead({report,retest,filters}:{report?:Report;retest:boolean;filters:ReportFilters}){
  // 有报告时页头让位给报告自身的信息条；没有报告才由本页自己出标题与筛选入口。
  if(report)return <ReportFlow report={report} view="security"/>;
  return <PageHead section="security" title={retest?'安全复测':undefined}
    description="选择已上传的 App 报告，自动检查启动链、保护状态和调试读数。">
    <a className="button-link" href={reportWorkspaceLink('reports',filters)}>浏览报告档案</a>
  </PageHead>;
}

export function SecurityActions({report,retest,libraryOpen,libraryCount,showCurrentPicker,onRetest,onCurrentPicker,onLibrary}:{
  report?:Report;retest:boolean;libraryOpen:boolean;libraryCount:number;showCurrentPicker:boolean;
  onRetest:()=>void;onCurrentPicker:()=>void;onLibrary:()=>void;
}){
  // 「已保存的基线」按钮的开关副作用（首次展开要 reload）留在页面层，这里只负责按下去。
  return <div className="analysis-actions actions">
    {/* 没选报告时这条动作栏只剩一枚基线按钮，整张卡看起来像坏了：补一句它现在能干什么。 */}
    {!report&&!retest&&<span className="muted">选一份报告后，这里会出现复测与更换当前报告的动作；已保存的基线可随时展开取用。</span>}
    {report&&!retest&&<button type="button" onClick={onRetest}>与基线复测</button>}
    {report&&<button type="button" className="secondary" aria-expanded={showCurrentPicker}
      onClick={onCurrentPicker}>更换当前报告</button>}
    <button type="button" className="secondary" aria-expanded={libraryOpen} aria-controls={libraryOpen?'baseline-library':undefined}
      onClick={onLibrary}>已保存的基线{libraryCount?' · '+libraryCount:''}</button>
  </div>;
}

export function SecuritySampleSection({id,baseline,profileName,libraryOpen,library,asset,onCancel,onChoose,onUseSaved}:{
  id:string;baseline:string;profileName?:string;libraryOpen:boolean;library:Library;
  asset?:string;onCancel:()=>void;onChoose:(value:string)=>void;onUseSaved:(item:Baseline)=>void;
}){
  // 两种进入方式共用同一张卡：还没选样本（!id），或者从顶部按钮打开基线库（libraryOpen）。
  if(id&&!libraryOpen)return null;
  return <section className="panel" aria-label="选择安全分析样本">
    <div className="pane-title"><div><h2>{id?'管理回归基线':'选择待分析报告'}</h2><p className="muted">{baseline?
      (profileName?`当前基线：${profileName}`:`已选基线 · ${baseline.slice(0,8)}`):'单份检查不需要基线。'}</p></div>
      <div className="actions">
        {baseline&&<button type="button" className="text-button" onClick={onCancel}>取消对比</button>}
      </div></div>
    {libraryOpen&&<div id="baseline-library"><BaselineLibrary {...library} use={onUseSaved}/></div>}
    {!id&&<ReportPicker label="分析样本" value="" select={onChoose} exclude={baseline} asset={asset}/>}
  </section>;
}

export function SecurityImportSection({show}:{show:boolean}){
  if(!show)return null;
  return <details className="panel"><summary>辅助对照 · 导入外部记录</summary>
    <p className="muted">App 采集和安全检查无需导入文件。</p>
    <LocalIdentityComparison/>
  </details>;
}

export function SecurityBody({id,error,report,children}:{
  id:string;error:string;report?:Report;children:(report:Report)=>ReactNode;
}){
  // 用渲染函数而不是普通 children：这里一旦确认报告存在，下面那段才能安全地读 report.model，
  // 而普通 children 在父层就已求值，拿不到这里的收窄。
  // 回收站里的报告和无效编号都属于「取到了也不能用」，所以和加载中分开：一个要换报告，一个是等。
  if(!id)return null;
  if(error)return <p className="panel inset error" role="alert">{error} <a className="subtle-link" href="#security">选择其他报告</a></p>;
  if(!report)return <p className="panel empty" role="status">正在读取归档证据…</p>;
  return <>{children(report)}</>;
}

export function SecurityEvidencePanel({reportId,checks,evidence,legacy,signer}:{
  reportId:string;checks:CheckRow[];evidence:Map<string,Parameter>;legacy:Map<string,{status:string}>;signer?:ReleaseReference;
}){
  // key 用「报告 id + 检查 id」：换报告时整柜读数重建，不会把上一台的展开状态带过来。
  return <details className="panel security-card" data-section="security-evidence">
    <summary>更多安全读数</summary>
    <div className="security-readings">
    {checks.map(check=><details key={reportId+check.id} className="panel security-card" data-card={check.id}>
      <summary><strong>{check.title}</strong> <span className={'tag security-'+check.state}>{labels[check.state]}</span><span className="security-finding">{check.finding}</span></summary>
        <dl>{check.fields.map(key=>{
          const field=evidence.get(key),record=legacy.get(key);
          return <div key={key}><dt>{field?.label??key} <code>{field?key:''}</code></dt>
            <dd>{field?<><strong>{field.value??caption(field.status)}</strong>
              <small>{field.source}{field.reason?' · '+caption(field.reason):''}{field.errno!=null?' · errno='+field.errno:''}</small>
              {field.note&&<small>{field.note}</small>}</>:record?<small>旧协议仅保存：{caption(record.status)}</small>:<small>未归档</small>}</dd></div>;
        })}{check.id==='signer'&&signer?.state==='registered'&&
          <div><dt>对应发布证书 SHA-256 · 内网发布登记</dt><dd><code>{signer.signerSha256}</code></dd></div>}</dl>
    </details>)}</div>
  </details>;
}

export function SecurityObservations({report,onSaveIdentityReview}:{
  report:Report;onSaveIdentityReview:(review:IdentityReview)=>void;
}){
  return <details className="panel" data-section="external-observations">
    <summary>辅助对照 · 外部记录</summary>
    <p className="muted">此处是独立的外部对照；App 采集和安全检查无需 ADB 或导入文件。</p>
    {report.identityReview&&<SavedIdentityReview reportId={report.id} review={report.identityReview}/>}
    <ObservationPanel report={report} onSaveIdentityReview={onSaveIdentityReview}/>
  </details>;
}

export function SecuritySecondaryActions({onSave,onManage}:{onSave:()=>void;onManage:()=>void}){
  return <div className="actions security-secondary"><button className="secondary" type="button" onClick={onSave}>保存当前为回归基线</button>
    <button className="text-button" type="button" onClick={onManage}>管理已保存的基线</button></div>;
}
