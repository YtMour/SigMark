import { useEffect, useRef } from 'react';
import { caption, date, type Row } from './reports';
import {reportWorkspaceLink,type ReportFilters} from './facets';
import {ReportFiltersBar} from './asset-filters';
import {openFromList} from './reader-history';
import {EmptyState} from './workspace-ui';

// 这一页原来是 228 行一个文件：页头、筛选、工具栏、表格行、分页全在 AssetsPage 那一段
// 150 行的 JSX 里，改一个 class 要数括号数到失去上下文，改一处状态要往上看八十行才知道
// 它从哪来。拆成三层：本文件只放「看到的东西」（表现层，无副作用、无取数），
// 对话框在 assets-dialogs.tsx，取数与写入留在 assets.tsx。
//
// 为什么 props 全是显式参数而不是继续读闭包：闭包里的 state 无法从外部注入，
// 表现层一旦能独立渲染，就可能被逐字节比对（见本次 A/B 快照），
// 而「整页对着屏幕看一遍」是发现不了多一个空格、少一个 aria-label 的。
export type View = 'archive' | 'trash';
export type Action = 'trash' | 'restore' | 'purge';

// 页头 + 筛选栏：两者共一个 pane-title 的视觉分组，拆开就没人负责这条分隔线。
// 刷新按钮同时清游标与勾选，所以它拿到的不是一个 setState 而是完整的 refresh 动作——
// 让调用方决定「刷新」意味着什么，比在这里猜更可靠。
export function AssetFiltersHead({view,total,busy,checkedCount,canExport,exporting,filters,apply,refresh,exportFiltered}:{
  view:View;total:number|undefined;busy:boolean;checkedCount:number;canExport:boolean;exporting:boolean;
  filters:ReportFilters;apply:(next:ReportFilters)=>void;refresh:()=>void;exportFiltered:()=>void;
}){
  return <>
    <div className="pane-title"><div><h2>{view==='trash'?'回收站':'在库报告'}</h2>
      <small>{total!=null?`${total} 份匹配报告`:'按当前筛选查询'}</small></div>
      <div className="actions">
        <button className="secondary" onClick={refresh} disabled={busy||!!checkedCount}>刷新</button>
        <button className="secondary" disabled={busy||exporting||!canExport||(total??0)>250}
          onClick={exportFiltered}>{exporting?'正在打包…':'导出筛选结果 ZIP'}</button>
      </div>
    </div>
    <ReportFiltersBar filters={filters} view={view} apply={apply}/>
  </>;
}

// 加载态：读数据时这一格先说「正在读取…」，读完了才报已选数量。
// 两个分支必须落在同一个 <strong> 里——分行写会同时出现两句话，读者会以为选了 0 份还在读。
export function AssetLoadingState({busy,count}:{busy:boolean;count:number}){
  if(!busy&&!count)return null;
  return <strong>{busy?'正在读取…':`本页已选 ${count} 份`}</strong>;
}

// 工具栏：不勾选时只有一行说明，勾选后整排动作才出现。
// 说明那半句是四选一（勾选中 / 自动刷新关了 / 在历史页 / 首页同步），
// 四个条件写在一处才不会出现「既说已暂停又说每 10 秒同步」这种自相矛盾。
export function AssetToolbar({view,busy,count,cursorBeyondFirst,refresh,securityHref,assignBusy,exporting,
  assign,exportSelected,propose,clear}:{
  view:View;busy:boolean;count:number;cursorBeyondFirst:boolean;refresh:number;securityHref:string|undefined;
  assignBusy:boolean;exporting:boolean;
  assign:()=>void;exportSelected:()=>void;propose:(action:Action)=>void;clear:()=>void;
}){
  return <div className="asset-toolbar" data-selection={count>0}>
    <div className="asset-selection">
      <AssetLoadingState busy={busy} count={count}/>
      <span>{count?'已暂停刷新，保护当前勾选':!refresh?'自动刷新已关闭':cursorBeyondFirst?'历史页保持当前位置':`首页每 ${refresh} 秒同步`}</span></div>
    {count>0&&<div className="actions" role="group" aria-label="所选报告操作">
      {view==='archive'&&<button className="secondary" disabled={busy||!count||assignBusy}
        onClick={assign}>归入同一设备</button>}
      {securityHref&&<a className="subtle-link" href={securityHref}>对比安全变化 →</a>}
      <button className="secondary" disabled={busy||exporting||!count} onClick={exportSelected}>导出所选 ZIP</button>
      {view==='archive'?<button className="secondary" disabled={busy||!count} onClick={()=>propose('trash')}>移入回收站</button>:<>
        <button disabled={busy||!count} onClick={()=>propose('restore')}>恢复</button>
        <button className="danger" disabled={busy||!count} onClick={()=>propose('purge')}>永久删除</button>
      </>}
      <button type="button" className="text-button" onClick={clear}>取消选择</button>
    </div>}
  </div>;
}

// 三条提示各管一件事：上限提示是常量说明，notice 是「上一次操作成了」，error 是「这一次失败了」。
// 合成一条会让成功的导出把上一条错误顶掉，读者再也看不到为什么没导出来。
export function AssetNotices({total,notice,error}:{total:number|undefined;notice:string;error:string}){
  return <>
    {(total??0)>250&&<p className="hint inset">单次导出上限为 250 份。请缩小范围或仅导出本页所选。</p>}
    {notice&&<p className="asset-notice" role="status">{notice}</p>}
    {error&&<p className="error inset" role="alert">{error}</p>}
  </>;
}

// 空态：回收站和在库报告各有各的说法。用同一个「没有数据」会把「回收站是空的」
// 讲成「库里没有报告」，那两件事对读者的意义完全不同。
export function AssetEmptyState({view}:{view:View}){
  return <EmptyState title={view==='trash'?'回收站中没有匹配报告':'没有匹配的在库报告'}>试试调整上方筛选条件。</EmptyState>;
}

// 行内详情面板：型号 + 编号 + 网络 + 归组状态。
// 归组那一段是「有设备就给链接、没有就写未归组」，这个二选一原来夹在行里，
// 单独拿出来是因为它是这一行唯一会因为归组状态而变形的格子。
export function AssetRowDetail({row}:{row:Row}){
  return <td><strong>{row.report.model}</strong><small><code>{row.id.slice(0,8)}</code> · {caption(row.report.network)}
    {' · '}{row.report.assetId?<a className="subtle-link" href={'#assets?q=asset%3A'+row.report.assetId}>设备 {row.report.assetId.slice(0,8)}</a>:'未归组'}</small></td>;
}

// 资产行：一次点击换来一次回调（onToggle/onDownload/onRestore），
// 行内不再直接改父级 state——这样行的渲染只取决于它自己的 props，
// 翻页时不会因为别的行被勾选而整表重画。
export function AssetRow({view,row,selected,downloadBusy,downloading,filters,history,onToggle,onDownload,onRestore}:{
  view:View;row:Row;selected:boolean;downloadBusy:boolean;downloading:boolean;
  filters:ReportFilters;history:string[];onToggle:(next:boolean)=>void;onDownload:()=>void;onRestore:()=>void;
}){
  return <tr data-selected={selected}>
    <td><input type="checkbox" aria-label={`选择 ${row.report.model} ${row.id.slice(0,8)}`} checked={selected}
      onChange={e=>onToggle(e.target.checked)}/></td>
    <AssetRowDetail row={row}/>
    <td data-label="批次">{row.batch}</td>
    <td data-label="版本">API {row.report.androidApi||'—'}<small>App {row.report.appVersion}</small></td>
    <td data-label={view==='trash'?'移入时间':'接收时间'}>{date(row.trashedAt??row.receivedAt)}</td>
    <td><div className="actions">{view==='archive'?<>
      <a id={'asset-read-'+row.id} className="subtle-link" onClick={e=>openFromList(e,history,'返回资产管理')}
        href={reportWorkspaceLink('reports',filters,{report:row.id})}>查看报告</a>
    </>:
      <button className="secondary" onClick={onRestore}>恢复此报告</button>}
      <button className="text-button" disabled={downloadBusy} onClick={onDownload}>{downloading?'下载中…':'下载 JSON'}</button>
    </div></td>
  </tr>;
}

// 表格：唯一知道「本页共有几行」的地方，所以表头的 indeterminate 也跟着它走。
// indeterminate 没有 JSX 属性可写，只能落到 DOM 上，离不开这个 ref + effect。
// onCheckAll 收的是最终的 id 数组而不是布尔：全选就是「本页所有 id」，
// 让表自己算出这份名单，父级就不必再知道「本页」是多少行。
export function AssetTable({view,items,checked,downloadId,filters,history,onCheckAll,onToggleRow,onDownload,onRestore}:{
  view:View;items:Row[];checked:string[];downloadId:string;filters:ReportFilters;history:string[];
  onCheckAll:(ids:string[])=>void;onToggleRow:(id:string,next:boolean)=>void;
  onDownload:(row:Row)=>void;onRestore:(row:Row)=>void;
}){
  const all=useRef<HTMLInputElement>(null);
  useEffect(()=>{if(all.current)all.current.indeterminate=checked.length>0&&checked.length!==items.length;},
    [checked.length,items.length]);
  return <div className="asset-table-frame"><table className="asset-table">
    <thead><tr>
      <th scope="col"><input type="checkbox" aria-label="选择本页" ref={all} checked={checked.length===items.length}
        onChange={e=>onCheckAll(e.target.checked?items.map(row=>row.id):[])}/></th>
      <th scope="col">设备 / 报告编号</th><th scope="col">批次</th><th scope="col">版本</th>
      <th scope="col">{view==='trash'?'移入时间':'接收时间'}</th><th scope="col">操作</th>
    </tr></thead>
    <tbody>{items.map(row=><AssetRow key={row.id} view={view} row={row} selected={checked.includes(row.id)}
      downloadBusy={!!downloadId} downloading={downloadId===row.id} filters={filters} history={history}
      onToggle={next=>onToggleRow(row.id,next)} onDownload={()=>onDownload(row)} onRestore={()=>onRestore(row)}/>)}</tbody>
  </table></div>;
}

// 分页：上一页用「是否在首页」判断，下一页用「服务端有没有给游标」判断。
// 这两个条件不能互换——游标是服务端发的，客户端猜「还有下一页」在实时插入报告时会猜错。
export function AssetPager({busy,pageNumber,nextCursor,prev,next}:{
  busy:boolean;pageNumber:number;nextCursor:string;prev:()=>void;next:()=>void;
}){
  return <nav className="pages" aria-label="资产分页">
    <button className="secondary" disabled={busy||pageNumber===1} onClick={prev}>上一页</button>
    <span>第 {pageNumber} 页 · 每页 30 份</span>
    <button className="secondary" disabled={busy||!nextCursor} onClick={next}>下一页</button>
  </nav>;
}
