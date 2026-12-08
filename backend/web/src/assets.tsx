import { useEffect, useState } from 'react';
import { request, requestResponse, errorMessage } from './console-api';
import { invalidateApi, useApi } from './api-cache';
import { saveJson, saveDownload, type Page, type Report, type Row } from './reports';
import {linkedReportFilters,reportWorkspaceLink,type ReportFilters} from './facets';
// 这一页的轮询随取数一起交给共享层（useApi 的 pollSeconds），只剩「读用户设的间隔」还用 live。
import { refreshSeconds } from './live';
import { RepositoryStats } from './stats';
import {IdentitySummaryPage} from './identity-summary';
import { DeviceInventory, AssignDevice, InventorySummary } from './device-assets';
import {assetTab,hashParams} from './workspace-route';
import {listPages,useRestoreList} from './reader-history';
import {PageHead,WorkspaceTabs} from './workspace-ui';
import {AssetEmptyState,AssetFiltersHead,AssetNotices,AssetPager,AssetTable,AssetToolbar,type Action,type View} from './assets-parts';
import {Confirm} from './assets-dialogs';

// 这三个文件的边界是「谁必须知道什么」：
//   assets-parts.tsx   只知道要画什么（纯表现，props 进出，没有一处取数）
//   assets-dialogs.tsx 只知道一次危险操作怎么确认（自己管模态生命周期）
//   assets.tsx         只知道数据从哪来、写完要失效什么（本文件）
// 页头、表格、对话框原先都在 AssetsPage 那一段 JSX 里，加起来 150 行；
// 拆开的直接收益是「改版式」和「改取数」不再需要同时在一段代码里数括号。

export function AssetsWorkspace(){
  const hash=()=>location.hash;
  const [route,setRoute]=useState(hash);
  const [inventoryVersion,invalidateInventory]=useState(0);
  useEffect(()=>{
    const change=()=>setRoute(hash());
    window.addEventListener('hashchange',change);
    return ()=>window.removeEventListener('hashchange',change);
  },[]);
  const tab=assetTab(route);
  const filters=linkedReportFilters();
  const reports=reportWorkspaceLink('assets',filters,{view:'archive'});
  const coverage=reportWorkspaceLink('stats',filters);
  const sampleAsset=hashParams(route).get('sampleAsset')??'';
  return <main className="workspace assets-workspace">
    <PageHead section="assets">
      <a className="button-link secondary" href={reportWorkspaceLink('reports',tab==='devices'?undefined:filters)}>查看报告档案 →</a>
    </PageHead>
    {tab==='devices'&&!sampleAsset&&<InventorySummary revision={inventoryVersion}/>}
    <WorkspaceTabs label="资产工作区" items={[
      {label:'设备档案',href:reportWorkspaceLink('assets'),active:tab==='devices'},
      {label:'在库报告',href:reports,active:tab==='reports'},
      {label:'字段覆盖',href:tab==='coverage'?route:coverage,active:tab==='coverage'},
      {label:'身份分布',href:'#assets?tab=identity',active:tab==='identity'},
      {label:'回收站',href:reportWorkspaceLink('assets',filters,{view:'trash'}),active:tab==='trash'},
    ]}/>
    {tab==='identity'?<IdentitySummaryPage/>:tab==='coverage'?<RepositoryStats key={route}/>:tab==='devices'?
      <DeviceInventory sampleAsset={sampleAsset} changed={()=>invalidateInventory(i=>i+1)}/>:
      <AssetsPage key={route} view={tab==='trash'?'trash':'archive'} changed={()=>invalidateInventory(i=>i+1)}/>}
  </main>;
}

// 取数与写入收在一个 hook 里。
// 为什么合成一处：page / total / busy / error 本来就是同一份读数的四个副本，
// 改一次口径要四处同步，漏一处不报错、只会静默不一致；而「写完先失效再重取」
// 也是对同一批 path 的一次动作，拆成两半就有一次忘掉失效的机会。
// 原来那九个 state 直接摊在组件里，JSX 因此长到 150 行——现在它们只在这里出现一次。
function useAssets(view:View){
  const [filter]=useState<ReportFilters>(linkedReportFilters);
  const [cursors,setCursors]=useState(listPages);
  const [checked,setChecked]=useState<string[]>([]);
  const [pending,setPending]=useState<{action:Action;rows:Row[]}>();
  const [assign,setAssign]=useState<Row[]>();
  const [notice,setNotice]=useState('');
  // 导出/下载失败是「这一次点击」的结果，列表读不到是「这一页」的状态，两位分开存：
  // 共用一位的话，一次失败的导出会被下一轮轮询的成功抹掉，读者再也看不到原因了。
  const [actionError,setActionError]=useState('');
  const [downloadId,setDownloadId]=useState('');
  const [exporting,setExporting]=useState(false);
  const cursor=cursors[cursors.length-1];
  // 筛选条件、视图、游标全都进 path——path 就是缓存键。
  // 条件不进 path 的话，读者改完筛选会吃到上一个条件的行，而且不会报错：这种静默错配比崩溃难查。
  // 进 path 之后条件一变就是换了数据源，useApi 自己重取，不需要谁再点一次「刷新」。
  const scope=new URLSearchParams({...filter,view});
  const pageParams=new URLSearchParams(scope);
  // 游标同样不能共用一份缓存：第 3 页和第 1 页是两个数据源，混用会把行读到错的页码上。
  if(cursor)pageParams.set('before',cursor);
  // 轮询只在「首页、没勾选、没弹窗、不在导出」时开着：勾选之后还在换数据，
  // 读者勾中的那些行会凭空消失。暂停用 pollSeconds=0，不用 enabled=false——
  // enabled=false 会把换页取数一起关掉，换到下一页就没有行可显示；轮询是可选的，取数是必选的。
  // 也不再拿 busy 当暂停条件：同一 path 上等待中的请求由共享层合并，不会真的多打一条。
  const polling=!cursor&&!checked.length&&!pending&&!assign&&!exporting;
  const pollSeconds=polling?refreshSeconds():0;
  const pageApi=useApi<Page>('/api/admin/reports?'+pageParams,{pollSeconds});
  const countApi=useApi<{total:number}>('/api/admin/report-count?'+scope,{pollSeconds});
  const page=pageApi.data;
  const total=countApi.data?.total;
  // busy / error 收敛回原来的名字，表现层不必知道数据来自共享层还是本地 state：
  // busy 就是共享层的 loading——首次加载、换页、手动刷新都算它；
  // 轮询那一轮不置 loading，所以首页不会每 N 秒把表格闪成一次空白。
  const busy=pageApi.loading;
  const error=actionError||pageApi.error;
  // 计数是辅助读数：它失败不抢错误位（迁移前那条请求的失败也是静默丢掉的）。
  const reload=()=>{pageApi.refresh();countApi.refresh();};
  // 写操作改的是库：先按前缀失效，再绕缓存重取。
  // 少了失效这一步，一条早发起、晚返回的旧回答会把刚删掉的行写回缓存。
  const reloadAfterWrite=()=>{invalidateApi('/api/admin/report');reload();};
  const selected=page?.items.filter(row=>checked.includes(row.id))??[];
  // 只有恰好两份才谈得上「对比安全变化」，并按采集时间排好：基线在前、重测在后。
  // 排错顺序会让读者把后来的一次当成基线，看到一组反过来的「退步」。
  const securityPair=view==='archive'&&selected.length===2?[...selected].sort((a,b)=>
    (a.report.capturedAtEpochMs??Date.parse(a.receivedAt))-(b.report.capturedAtEpochMs??Date.parse(b.receivedAt))):undefined;
  const securityHref=securityPair&&!busy?reportWorkspaceLink('security',filter,
    {baseline:securityPair[0].id,report:securityPair[1].id,retest:true}):undefined;
  useRestoreList(!busy&&!!page);
  function resetSelection(){setChecked([]);setCursors(['']);}
  function navigateScope(next:ReportFilters,nextView=view){
    location.hash=reportWorkspaceLink('assets',next,{view:nextView});
  }
  function propose(action:Action){if(selected.length)setPending({action,rows:selected});}
  function toggleRow(id:string,next:boolean){setChecked(prev=>next?[...prev,id]:prev.filter(item=>item!==id));}
  function prevPage(){setChecked([]);setCursors(p=>p.slice(0,-1));}
  // 下一页只认服务端给的游标：客户端自己算「还有没有下一页」在实时插入报告时会算错。
  function nextPage(){const next=page?.nextCursor;if(next){setChecked([]);setCursors(p=>[...p,next]);}}
  async function exportZip(mode:'selected'|'filtered'){
    setExporting(true);setActionError('');setNotice('');
    try{
      const response=await requestResponse('/api/admin/reports/export?'+new URLSearchParams({...filter,view}),{
        method:'POST',body:JSON.stringify(mode==='selected'?{mode,ids:selected.map(row=>row.id)}:{mode}),
        signal:AbortSignal.timeout(30000),
      });
      const name=response.headers.get('Content-Disposition')?.match(/filename="(SigMark-reports-[0-9-]+\.zip)"/)?.[1]??'SigMark-reports.zip';
      saveDownload(await response.blob(),name);
      setNotice(`已导出 ${response.headers.get('X-SigMark-Report-Count')??''} 份报告。`);
    }catch(err){setActionError(errorMessage(err));}
    finally{setExporting(false);}
  }
  async function download(row:Row){
    setDownloadId(row.id);setActionError('');
    try{saveJson(await request<Report>('/api/admin/reports/'+row.id));}
    catch(err){setActionError(errorMessage(err));}
    finally{setDownloadId('');}
  }
  return {filter,cursors,checked,setChecked,page,total,busy,error,notice,setNotice,exporting,downloadId,
    pending,setPending,assign,setAssign,selected,securityHref,refresh:refreshSeconds(),
    assignBusy:selected.some(row=>row.report.assetId),
    resetSelection,reload,reloadAfterWrite,navigateScope,propose,toggleRow,prevPage,nextPage,exportZip,download};
}

// 主组件只剩「拼装」：读一组数，按区块发下去。
// 这里不应该出现第二轮判断——每个区块的门槛（有没有行、是不是在加载、有没有错误）
// 都跟着区块走，否则门槛会散在两处，改一处就出现「空态和表格同时出现」。
function AssetsPage({view,changed}:{view:View;changed:()=>void}) {
  const a=useAssets(view);
  return <>
    <section className="panel asset-panel" aria-label="报告资产列表">
      <AssetFiltersHead view={view} total={a.total} busy={a.busy} checkedCount={a.checked.length}
        canExport={!!a.page?.items.length} exporting={a.exporting} filters={a.filter} apply={a.navigateScope}
        refresh={()=>{a.resetSelection();a.reload();}} exportFiltered={()=>void a.exportZip('filtered')}/>
      <AssetToolbar view={view} busy={a.busy} count={a.checked.length} cursorBeyondFirst={a.cursors.length>1}
        refresh={a.refresh} securityHref={a.securityHref} assignBusy={a.assignBusy} exporting={a.exporting}
        assign={()=>a.setAssign(a.selected)} exportSelected={()=>void a.exportZip('selected')}
        propose={a.propose} clear={()=>a.setChecked([])}/>
      <AssetNotices total={a.total} notice={a.notice} error={a.error}/>
      {!a.busy&&!a.error&&!a.page?.items.length&&<AssetEmptyState view={view}/>}
      {!a.busy&&!!a.page?.items.length&&<AssetTable view={view} items={a.page.items} checked={a.checked}
        downloadId={a.downloadId} filters={a.filter} history={a.cursors} onCheckAll={a.setChecked}
        onToggleRow={a.toggleRow} onDownload={a.download}
        onRestore={row=>a.setPending({action:'restore',rows:[row]})}/>}
      <AssetPager busy={a.busy} pageNumber={a.cursors.length} nextCursor={a.page?.nextCursor??''}
        prev={a.prevPage} next={a.nextPage}/>
    </section>
    {a.pending&&<Confirm {...a.pending} close={()=>a.setPending(undefined)} done={()=>{
      const {rows,action}=a.pending!;
      a.setPending(undefined);a.resetSelection();a.reloadAfterWrite();changed();
      a.setNotice(`${rows.length} 份报告${action==='trash'?'已移入回收站':action==='restore'?'已恢复':'已永久删除'}。`);
    }}/>}
    {a.assign&&<AssignDevice rows={a.assign} close={()=>a.setAssign(undefined)} done={()=>{
      a.setAssign(undefined);a.resetSelection();a.reloadAfterWrite();
      a.setNotice(`已归组 ${a.assign!.length} 份报告，原始报告均保留。`);changed();
    }}/>}
  </>;
}
