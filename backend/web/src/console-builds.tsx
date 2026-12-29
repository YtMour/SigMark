import type { RefObject } from 'react';
import { PageHead } from './workspace-ui';

// 为什么按区块切开（原来 BuildPage 一个函数 131 行）：
//   1. 首屏三块（页头操作栏 / 版本核对 / 新建表单）挤在同一个 return 里，
//      只想在状态条加一个字段，也得先读完下面对 body、下拉框、勾选框的十几个条件分支；
//   2. 发布对话框自带 dialog 生命周期（showModal / onCancel / onClose），
//      它和列表行放在一起时，「这行该不该显示发布按钮」的判定与「对话框开着没有」的副作用互相干扰；
//   3. 列表行是唯一按 job 重复的元素，抽成 BuildRow 之后，行内的降级文案只有一处要维护。
// 这里全部是纯展示组件：只收 props、只吐 markup、不持有 hooks。
// 这一条是拆分能成立的前提——hook 顺序一旦跟着文件走，状态就会串位；
// 所以取数仍然留在 console.tsx 的 useBuildConsole 里，一个都不能搬进来。

export type Version = {name:string; commit:string; profiles?:boolean; version?:string; snapshotSha256?:string};
export type Profile = {label:string; version:string; versionCode:number; checks:boolean};
export type Job = Version & {id:string; state:string; createdAt:string; message?:string; version?:string; versionCode?:number; sha256?:string; origin?:string; signerSha256?:string; profile?:Profile};
export type Builds = {versions:Version[]; jobs:Job[]; workerOnline:boolean; publishedId?:string};
// 状态文案只在这张表里出现：筛选下拉与行内状态标签都从它取。
// 以前两处各抄一遍，加一个状态就会有一处忘写，页面于是出现「英文原样」的状态名。
export const buildStates: Record<string,string> = {queued:'排队中', running:'编译中', succeeded:'构建成功', failed:'失败'};

// 页头/操作栏：只有一个动作。展开与否是父层状态，按钮只负责把意图报上去，
// 因此这里没有本地 state——它不需要知道表单内容，也就不该能改表单内容。
export function BuildHead({create,action,onToggle}:{create:boolean;action:boolean;onToggle:()=>void}){
  return <PageHead section="builds" className="builds-heading" description="选择已登记的源码构建测试包。下载测试与正式发布是两个步骤。">
    <button type="button" className={create?'secondary':undefined} disabled={action} aria-expanded={create} onClick={onToggle}>
      {create?'收起构建表单':'新建构建'}</button>
  </PageHead>;
}

// 版本核对区：把「当前内网发布是哪个包」「构建机在不在」放到首屏。
// 这两项决定了发布按钮能不能点，用户不该靠记忆，也不该点开对话框才发现版本号更旧。
export function BuildStatusStrip({data,current}:{data?:Builds;current?:Job}){
  return <div className="panel build-status-strip">
    <div><small>当前内网发布</small><strong>{current?`SigMark ${current.version} · 内部版本号 ${current.versionCode??'—'}`:data?'暂无发布记录':'正在读取…'}</strong></div>
    <div><small>构建主机</small><strong className={data?.workerOnline?'text-available':''}>{!data?'正在连接…':data.workerOnline?'在线':'离线 · 任务仍可排队'}</strong></div>
    <a className="button-link secondary" href="#downloads">打开下载页 →</a>
  </div>;
}

// 新建构建表单：props 就是表单自己的输入项。提交时不做任何判定——
// 「要不要发自定义版本」取决于 selected.profiles 与 custom 的合取，那属于取数层
// （console.tsx 的 submitBuild）；视图只负责 preventDefault，把顺序交回给浏览器默认行为。
export function BuildCreateForm({data,commit,label,custom,name,code,checks,selected,current,pending,action,actionError,suppressed,onCommit,onLabel,onCustom,onName,onCode,onChecks,onSubmit,onClose}:{
  data?:Builds;commit:string;label:string;custom:boolean;name:string;code:string;checks:boolean;
  selected?:Version;current?:Job;pending?:boolean;action:boolean;actionError:string;suppressed:boolean;
  onCommit:(value:string)=>void;onLabel:(value:string)=>void;onCustom:(custom:boolean)=>void;
  onName:(value:string)=>void;onCode:(value:string)=>void;onChecks:(checked:boolean)=>void;
  onSubmit:()=>void;onClose:()=>void;
}){
  return <section className="panel console-panel">
    <h2>新建构建任务</h2>
    <form className="build-form" onSubmit={event => { event.preventDefault(); onSubmit(); }}>
      <label>源码版本<select value={commit} onChange={event => onCommit(event.target.value)}>
        {!data?.versions.length && <option value="">暂无登记版本</option>}
        {data?.versions.map(version => <option key={version.commit} value={version.commit}>{version.name} · {version.snapshotSha256?'工作区快照':'Git 提交'} · {version.commit.slice(0,8)}</option>)}
      </select></label>
      <label>任务名称<input value={label} maxLength={60} placeholder="例：MI 8 回归测试" onChange={e=>onLabel(e.target.value)}/></label>
      <label>版本策略<select value={custom&&selected?.profiles?'custom':'default'} onChange={event=>onCustom(event.target.value==='custom')}>
        <option value="default">沿用源码中的版本</option><option value="custom" disabled={!selected?.profiles}>自定义测试版本</option>
      </select></label>
      {custom&&selected?.profiles?<div className="version-inputs">
        <label>版本名<input required pattern="[0-9]{1,3}[.][0-9]{1,3}[.][0-9]{1,3}" placeholder="0.12.1" value={name} onChange={e=>onName(e.target.value)}/></label>
        <label>内部版本号<input required type="number" min={1} max={2100000000} placeholder={current?.versionCode?String(current.versionCode+1):'正整数'} value={code} onChange={e=>onCode(e.target.value)}/></label>
      </div>:null}
      {selected&&<small>{selected.snapshotSha256?'冻结的本地源码，不会随工作区改动。':'固定的 Git 提交。'}{selected.version&&' 默认版本 '+selected.version+'。'}
        {!selected.profiles&&' 此版本只支持默认构建；可切换到支持版本参数的源码。'}</small>}
      <label className="build-check"><input type="checkbox" checked={checks} onChange={e=>onChecks(e.target.checked)}/> 同时跑单测和 Lint</label>
      <div className="actions form-action-row"><button disabled={!commit || action || pending}>{action?'正在提交…':'加入构建队列'}</button>
        <button type="button" className="secondary" disabled={action} onClick={onClose}>收起表单</button></div>
    </form>
    {pending && <p className="muted" role="status">已有任务在排队或构建中。</p>}
    {!suppressed&&actionError&&<p className="error" role="alert">{actionError}</p>}
  </section>;
}

// 发布对话框：单独一个组件，因为它的生命周期跟列表行不是一回事。
// showModal / close 由 console.tsx 的 effect 按 publish 的 id 管，
// 这里只把三个出口（取消、被 Esc 关掉、确认发布）分别报上去——
// 混在列表里的时候，这三个出口的 setActionError 顺序没法一眼看全。
export function BuildPublishDialog({publish,action,actionError,dialogRef,onDismiss,onCancelDialog,onPublish}:{
  publish:Job;action:boolean;actionError:string;dialogRef:RefObject<HTMLDialogElement|null>;
  onDismiss:()=>void;onCancelDialog:()=>void;onPublish:()=>void;
}){
  return <dialog ref={dialogRef} className="manage-dialog" aria-labelledby="publish-title"
    onCancel={event=>{if(action)event.preventDefault();}} onClose={event=>{
      if(!event.currentTarget.open)onDismiss();
    }}>
    <div className="publish-dialog-body"><h2 id="publish-title">发布 {publish.version} 到内网下载页？</h2>
      <p className="muted">此操作会替换当前下载与在线升级包。请先确认测试包已在目标手机上验证。</p>
      {actionError&&<p className="error" role="alert">{actionError}</p>}
      <div className="actions"><button type="button" autoFocus className="secondary" disabled={action}
        onClick={onCancelDialog}>取消</button>
        <button type="button" disabled={action} onClick={onPublish}>{action?'正在发布…':'确认发布'}</button></div>
    </div>
  </dialog>;
}

// 构建记录与行：列表负责筛选项与空态/加载态，行负责一条任务的全部降级文案
// （profile 有没有、versionCode 是 0 还是缺、commit 短码、checks 是否跑过）。
export function BuildHistory({jobs,filter,data,action,current,page,pageCount,onPage,onFilter,onRefresh,onPrepare}:{
  jobs?:Job[];filter:string;data?:Builds;action:boolean;current?:Job;page:number;pageCount:number;onPage:(value:number)=>void;
  onFilter:(value:string)=>void;onRefresh:()=>void;onPrepare:(job:Job)=>void;
}){
  const total=data?.jobs.filter(job=>filter==='all'||job.state===filter).length??jobs?.length??0;
  return <section className="panel console-panel">
    <div className="build-history-head"><h2>构建记录</h2><label>状态<select value={filter} onChange={e=>onFilter(e.target.value)}>
      <option value="all">全部状态</option>{Object.entries(buildStates).map(([value,text])=><option key={value} value={value}>{text}</option>)}
    </select></label><button className="secondary" onClick={onRefresh}>刷新任务</button></div>
    <div className="build-items">{jobs?.length ? jobs.map(job => <BuildRow key={job.id} job={job} action={action} current={current} published={job.id===data?.publishedId} onPrepare={onPrepare}/>) : <p className="muted">{data ? filter==='all'?'暂无构建记录。':'没有匹配此状态的任务。' : '正在读取记录…'}</p>}</div>
    {/* 分页器：九十条记录不分页就是九千像素的滚动墙。页码与总数在这里说清，
        切筛选由父层把页码归零——视图只负责翻。 */}
    {pageCount>1&&<nav className="pages" aria-label="构建记录分页">
      <button className="secondary" disabled={page===0} onClick={()=>onPage(page-1)}>上一页</button>
      <span>第 {page+1} / {pageCount} 页 · 共 {total} 条</span>
      <button className="secondary" disabled={page>=pageCount-1} onClick={()=>onPage(page+1)}>下一页</button>
    </nav>}
  </section>;
}

// 单行的两个判定留在函数体里：published 由父层比较 id 后传进来（这样行组件不必认识 Builds），
// 「版本号不比当前发布版新就禁用发布」这条降级规则也只在这里出现一次。
function BuildRow({job,action,current,published,onPrepare}:{
  job:Job;action:boolean;current?:Job;published:boolean;onPrepare:(job:Job)=>void;
}){
  return <article className="build-item">
    <div><strong>{job.profile?.label||job.name}</strong> <span className={'state '+(job.state==='succeeded'?'available':job.state==='failed'?'error':'')}>{buildStates[job.state]??job.state}</span>
      <p className="muted">{new Date(job.createdAt).toLocaleString('zh-CN')}
      {(job.version||job.profile?.version) && ' · App ' + (job.version||job.profile?.version)}
      {(job.versionCode||job.profile?.versionCode) ? ' / '+(job.versionCode||job.profile?.versionCode) : ''}
      {job.commit && ' · ' + job.commit.slice(0,8)}{job.profile?.checks&&' · 单测 / Lint'}</p>
      {job.origin && <p><code>{job.origin}</code></p>}{job.message && <p>{job.message}</p>}
    </div>
    <div className="actions">{job.state==='succeeded'&&<a className="subtle-link" href={'/api/admin/builds/'+job.id+'/apk'} download>下载测试包</a>}
      {published?<span className="state available">已发布</span>:
        job.state==='succeeded'&&<button className="secondary" disabled={action||!!(current?.versionCode&&(!job.versionCode||job.versionCode<=current.versionCode))}
          onClick={()=>onPrepare(job)}>准备发布</button>}</div>
  </article>;
}
