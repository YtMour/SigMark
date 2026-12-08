// 拆分口径：这个文件只留「状态 + 取数 + 派生值 + 页面拼装」。
// 页头与筛选栏、空态与加载态、安全读数与外部记录在 ./security-panels.tsx；
// 复测对比与证据表格行在 ./security-compare.tsx。文案和 props 契约一个字没改，只搬 JSX。
// 之所以把状态与取数留在这里而不再抽一个 hook 文件：页面仍然是唯一知道
// 「正文报告 / 对比基线 / 发布签名这三个接口各拉一次」的地方，数据流没被切成两半。
import {RiskPanel} from './risk-panel';
import {assessRisk,registeredUnlock} from './risk-assessment';
import {AcceptancePanel} from './acceptance-panel';
import {DeviceProfilePanel} from './device-profile';
import {ReportPicker} from './report-picker';
import {BaselineDialog,useBaselines,type Baseline} from './baselines';
import {useEffect,useState} from 'react';
import {useApi} from './api-cache';
import {compareSecurity,evaluateSecurity,releaseQuery,type ReleaseReference} from './security-rules';
import {type IdentityReview,type Report} from './reports';
import {parameterKey} from './compare';
import {regressionResult} from './regression';
import {hashParams,relationToAsset,reportScope,reportWorkspaceLink} from './workspace-route';
import {navigateReader} from './reader-history';
import {SecurityActions,SecurityBody,SecurityEvidencePanel,SecurityHead,SecurityImportSection,
  SecurityObservations,SecuritySampleSection,SecuritySecondaryActions} from './security-panels';
import {SecurityCompareSection} from './security-compare';

const readSelection=()=>{
  const p=hashParams(location.hash);
  return {id:p.get('report')??'',baseline:p.get('baseline')??'',saved:p.get('saved')??'',
    expectUnlock:p.has('expectUnlock')?p.get('expectUnlock')==='1':undefined,retest:p.get('mode')==='retest',
    filters:reportScope(location.hash)};
};

export function SecurityPage(){
  const w=useSecurityWorkspace();
  return <main className="workspace security-workspace">
    <SecurityHead report={w.inspected} retest={w.retest} filters={w.selection.filters}/>
    <SecurityActions report={w.inspected} retest={w.retest} libraryOpen={w.libraryOpen} libraryCount={w.library.items.length}
      showCurrentPicker={w.showCurrentPicker} onRetest={()=>w.changeSelection({retest:true})}
      onCurrentPicker={()=>w.setShowCurrentPicker(open=>!open)} onLibrary={w.toggleLibrary}/>
    <SecuritySampleSection id={w.id} baseline={w.baseline} profileName={w.profile?.name} libraryOpen={w.libraryOpen}
      library={w.library} asset={w.profile?.assetId??undefined}
      onCancel={()=>w.changeSelection({baseline:'',saved:'',expectUnlock:false})}
      onChoose={w.chooseCurrent} onUseSaved={w.useSaved}/>
    <SecurityImportSection show={!w.id}/>
    <SecurityBody id={w.id} error={w.error} report={w.inspected}>
      {report=><>
        {w.showCurrentPicker&&<section className="panel inset">
          <ReportPicker label="分析样本" value={w.id} select={w.chooseCurrent} exclude={w.baseline} fallback={report.report.model}/>
        </section>}
        {w.assessment&&<RiskPanel key={report.id} data={w.assessment}/>}
        {w.notice&&<p className="panel inset" role="status">{w.notice}</p>}
        {w.retest&&<SecurityCompareSection report={report} baseline={w.baseline} profileName={w.profile?.name}
          asset={w.asset} library={w.library} matching={w.matching} others={w.others} useSaved={w.useSaved}
          left={w.left} referenceError={w.referenceError} result={w.result} pair={w.pair} relation={w.relation}
          expectUnlock={w.expectUnlock} changes={w.changes} select={w.changeSelection}
          showHistoryPicker={w.showHistoryPicker} setShowHistoryPicker={w.setShowHistoryPicker}
          showOtherBaselines={w.showOtherBaselines} setShowOtherBaselines={w.setShowOtherBaselines}/>}
        <DeviceProfilePanel key={'profile-'+report.id} reportId={report.id}/>
        <AcceptancePanel row={report}/>
        <SecurityEvidencePanel reportId={w.id} checks={w.checks} evidence={w.evidence} legacy={w.legacy}
          signer={w.signerReference}/>
        <SecurityObservations key={'observation-'+report.id} report={report} onSaveIdentityReview={w.saveIdentityReview}/>
        <SecuritySecondaryActions onSave={()=>w.setSaveOpen(true)} onManage={w.manageLibrary}/>
        {w.saveOpen&&<BaselineDialog reportId={report.id} model={report.report.model} expectUnlock={false}
          close={()=>w.setSaveOpen(false)} saved={w.saveSavedBaseline}/>}
      </>}
    </SecurityBody>
  </main>;
}

// 状态、取数与派生值都在这一个 hook 里：它们互相咬合（selection 决定总是拉哪三个接口，
// 三个接口的结果又决定 assessment/changes/result），拆成两个 hook 只会让「哪一帧读的是哪份报告」
// 更难追。页面对它只做展开与拼装，所以 SecurityPage 本身才只剩几十行。
function useSecurityWorkspace(){
  const [selection,setSelection]=useState(readSelection);
  const {id,baseline,saved}=selection;
  const [libraryOpen,setLibraryOpen]=useState(false);
  const retest=selection.retest||!!baseline;
  const library=useBaselines(retest||libraryOpen);
  const profile=library.items.find(item=>item.id===saved&&item.reportId===baseline);
  const expectUnlock=selection.expectUnlock??profile?.expectUnlock??false;
  const [saveOpen,setSaveOpen]=useState(false);
  const [showCurrentPicker,setShowCurrentPicker]=useState(false);
  const [showHistoryPicker,setShowHistoryPicker]=useState(false);
  const [showOtherBaselines,setShowOtherBaselines]=useState(false);
  const [notice,setNotice]=useState('');
  useEffect(()=>{
    const follow=()=>setSelection(readSelection());
    window.addEventListener('hashchange',follow);
    return ()=>window.removeEventListener('hashchange',follow);
  },[]);
  // 三个接口各一个 useApi：正文报告、对比基线、发布签名。
  // 合成一个 state 会让「正文读不到」和「签名读不到」共用同一个错误位，
  // 界面上就分不清是哪一段没进来，也分不清「重试」该重试谁；
  // 而且签名本来就是可选证据，它失败不该把整页变成错误页。
  const invalidReport=!!id&&!/^[0-9a-f-]{36}$/.test(id);
  const reportApi=useApi<Report>('/api/admin/reports/'+id+'?include=asset',{enabled:!!id&&!invalidReport});
  // 回收站里的报告是「取到了但不能用」：重试也不会变，所以仍然算错误，
  // 同时不能顺手当成一份可分析的证据，否则下面整套安全判定都会对着一份已删的数据下结论。
  const trashedReport=reportApi.data?.trashedAt?'报告已移入回收站，请从资产管理恢复后再分析。':'';
  const error=invalidReport?'报告编号无效。':trashedReport||reportApi.error;
  // 保存过外部记录之后只需要本地补一行 identityReview，为它重取整份报告不值得。
  // 原来直接改 state 里那行数据；现在 data 来自共享层，改成一份「跟着报告 id 走」的补丁：
  // 换一份报告补丁自然失效，读数效果与就地改那行一致。
  const [reviewPatch,setReviewPatch]=useState<Report>();
  const report=trashedReport?undefined:reviewPatch&&reviewPatch.id===reportApi.data?.id?reviewPatch:reportApi.data;
  const inspected=report?.id===id?report:undefined;
  const query=inspected?releaseQuery(inspected.report.appVersion,inspected.report.parameters??[]):'';
  const signerPath=query?'/api/admin/release-signer?'+query:'';
  const signerApi=useApi<ReleaseReference>(signerPath,{enabled:!!query});
  // 换报告后的那一帧，useApi 手里还捏着上一份的签名结果（state 只在下一次 effect 里换掉）。
  // path 对上了才算数：否则会把上一台机器的发布证书套到这一份报告的安全检查上，
  // 而「签名是否与发布登记一致」恰好是这一页结论里最重的一条。
  const signerReady=!!query&&signerApi.path===signerPath;
  const signerReference:ReleaseReference|undefined=!query?undefined:
    signerReady?(signerApi.data??(signerApi.error?{state:'error'}:{state:'loading'})):{state:'loading'};
  const asset=inspected?.assetId;
  const invalidBaseline=!!baseline&&(baseline===id||!/^[0-9a-f-]{36}$/.test(baseline));
  const baselineApi=useApi<Report>('/api/admin/reports/'+baseline+'?include=asset',
    {enabled:!!baseline&&!!id&&!invalidBaseline});
  const trashedBaseline=baselineApi.data?.trashedAt?'基线已移入回收站，请另选报告。':'';
  const referenceError=invalidBaseline?'请选择不同的基线报告。':trashedBaseline||baselineApi.error;
  // 同样按 id 认领：换基线的第一帧，useApi 交回来的还是上一条基线的行，
  // 拿它做对比等于把两份不相干的报告排在一起算变化。
  const left=!invalidBaseline&&!trashedBaseline&&baselineApi.data?.id===baseline?baselineApi.data:undefined;
  const relation=relationToAsset(asset,left?.assetId);
  const pair=relation==='same';
  const savedCandidates=library.items.filter(item=>item.state==='ready'&&item.reportId!==id);
  const matching=savedCandidates.filter(item=>relationToAsset(asset,item.assetId)==='same');
  const others=savedCandidates.filter(item=>relationToAsset(asset,item.assetId)!=='same');
  const changeSelection=(changes:Partial<typeof selection>)=>{
    const next={...selection,...changes};
    setSelection(next);
    const hash=reportWorkspaceLink('security',next.filters,{report:next.id,baseline:next.baseline,
      saved:next.saved,retest:next.retest,expectUnlock:next.expectUnlock});
    if(next.id===id&&history.state?.sigmarkOrigin)navigateReader(hash);
    else location.hash=hash;
  };
  const useSaved=(item:Baseline)=>{
    changeSelection({id:id===item.reportId?'':id,baseline:item.reportId,saved:item.id,retest:true,expectUnlock:item.expectUnlock});
    setLibraryOpen(false);setShowHistoryPicker(false);setShowOtherBaselines(false);setNotice('');
  };
  const chooseCurrent=(value:string)=>{
    setNotice('');setShowCurrentPicker(false);setShowHistoryPicker(false);setShowOtherBaselines(false);
    changeSelection(value===baseline?{id:value,baseline:'',saved:'',expectUnlock:false}:{id:value});
  };
  // 三个按钮的副作用（首次展开要 reload、管理基线要回到页首）收在这里，
  // 这样按钮组件只负责 aria-expanded 与文案，不自己藏状态。
  const toggleLibrary=()=>{if(!libraryOpen)library.reload();setLibraryOpen(open=>!open);};
  const manageLibrary=()=>{setLibraryOpen(true);library.reload();window.scrollTo(0,0);};
  const saveSavedBaseline=()=>{setSaveOpen(false);library.reload();setNotice('已保存回归基线。可在页面顶部使用它复测。');};
  // 外部记录的补丁只在「有当前报告」时才有意义；回调挂载时 inspected 必然存在。
  const saveIdentityReview=(identityReview:IdentityReview)=>{if(inspected)setReviewPatch({...inspected,identityReview});};
  const evidence=new Map(inspected?.report.parameters?.map(row=>[parameterKey(row),row]));
  const legacy=new Map(inspected?.report.schemaVersion===1?inspected.report.metrics.map(row=>[row.key,row]):[]);
  const priority={review:0,unknown:1,observed:2,context:3};
  const assessment=inspected?assessRisk(inspected,signerReference,registeredUnlock(inspected,left,profile,selection.expectUnlock)):undefined;
  const checks=inspected?evaluateSecurity(inspected.report,signerReference)
    .map(check=>check.id==='boot'&&assessment?.rules.find(rule=>rule.code==='BOOT_STATE')?.state==='expected'?
      {...check,state:'context' as const,finding:'本次观察到解锁，符合已选同资产实验基线的登记预期。'}:check)
    .sort((a,b)=>priority[a.state]-priority[b.state]):[];
  const changes=left&&inspected?compareSecurity(left.report.parameters??[],inspected.report.parameters??[],expectUnlock&&pair):[];
  const result=left&&inspected?regressionResult(left,inspected,changes,{sameAsset:pair,expectUnlock,
    baseline:profile?{id:profile.id,name:profile.name}:undefined,expectedNetwork:profile?.expectedNetwork}):undefined;
  return {selection,id,baseline,saved,retest,expectUnlock,library,libraryOpen,profile,notice,setNotice,
    saveOpen,setSaveOpen,showCurrentPicker,setShowCurrentPicker,showHistoryPicker,setShowHistoryPicker,
    showOtherBaselines,setShowOtherBaselines,inspected,error,asset,left,referenceError,relation,pair,
    matching,others,assessment,checks,changes,result,evidence,legacy,signerReference,
    changeSelection,useSaved,chooseCurrent,toggleLibrary,manageLibrary,saveSavedBaseline,saveIdentityReview};
}
