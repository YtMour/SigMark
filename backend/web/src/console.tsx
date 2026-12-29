import { useEffect, useRef, useState } from 'react';
import { errorMessage, request } from './console-api';
import { BuildCreateForm, BuildHead, BuildHistory, BuildPublishDialog, BuildStatusStrip } from './console-builds';
import type { Builds, Job } from './console-builds';

// 兼容导出：历史代码里还有 `from './console'` 拿 request 的写法，
// 但新代码请直接引 console-api，否则会把三页代码一起拉进首屏。
export { RequestError, errorMessage, request, requestResponse } from './console-api';
// 下载页与设置页搬到了 console-pages，这里保留同名再导出：
// main.tsx 的三条 lazy 导入仍然指向 './console'，门面不动，分包边界就不动。
export { Downloads, SettingsPage } from './console-pages';

// 构建中心的取数留在本文件，而不是散进各区块。理由：这 15 个状态互相咬合
// （发布成功要关表单、要清错误、要刷新列表），把它们分给五个组件等于把耦合复制五份；
// 拆出去的是「怎么画」（console-builds），留下的是「取什么、什么时候取」。
// 状态声明的顺序也不能动：hook 顺序是 React 认状态的方式，换序就会串位。
function useBuildConsole() {
  const [data, setData] = useState<Builds>();
  const [commit, setCommit] = useState('');
  const [error, setError] = useState('');
  const [actionError,setActionError]=useState('');
  const [notice, setNotice] = useState('');
  const [action, setAction] = useState(false);
  const [revision, refresh] = useState(0);
  const [label,setLabel]=useState('');
  const [custom,setCustom]=useState(false);
  const [name,setName]=useState('');
  const [code,setCode]=useState('');
  const [checks,setChecks]=useState(true);
  const [filter,setFilter]=useState('all');
  // 构建记录会一直长：90 条记录不分页就是九千像素的滚动墙。
  // 页码跟着筛选重置——在「失败」里翻到第 4 页再切到「成功」，第 4 页可能是空的。
  const [page,setPage]=useState(0);
  const [publish,setPublish]=useState<Job>();
  const [create,setCreate]=useState(false);
  const publishDialog=useRef<HTMLDialogElement>(null);
  const publishId=publish?.id;
  useEffect(()=>{
    if(!publishId)return;
    const node=publishDialog.current;node?.showModal();
    return ()=>node?.close();
  },[publishId]);
  useEffect(() => {
    const controller = new AbortController();
    let timer: ReturnType<typeof setTimeout> | undefined;
    async function load() {
      try {
        const result = await request<Builds>('/api/admin/builds', {signal: controller.signal});
        if (controller.signal.aborted) return;
        setData(result); setError('');
        setCommit(current => result.versions.some(version => version.commit === current) ?
          current : result.versions[0]?.commit ?? '');
      } catch (error) { if (!controller.signal.aborted) setError(errorMessage(error)); }
      finally {
        schedule();
      }
    }
    function schedule(){if(!controller.signal.aborted)timer=setTimeout(()=>{if(document.hidden)schedule();else void load();},2500);}
    void load();
    return () => { controller.abort(); clearTimeout(timer); };
  }, [revision]);
  async function submit(path: string, body?: object) {
    setAction(true); setNotice('');setActionError('');
    try {
      await request(path, {method:'POST', body:body ? JSON.stringify(body) : undefined});
      setNotice(body ? '构建已排队。' : '下载页已切换到此构建。');
      if(!body)publishDialog.current?.close();
      setPublish(undefined);
      if(body)setCreate(false);
      refresh(value => value + 1);
    } catch (error) { setActionError(errorMessage(error)); }
    finally { setAction(false); }
  }
  const pending = data?.jobs.some(job => job.state === 'queued' || job.state === 'running');
  const selected=data?.versions.find(row=>row.commit===commit);
  const current=data?.jobs.find(job=>job.id===data.publishedId);
  const filtered=data?.jobs.filter(job=>filter==='all'||job.state===filter)??[];
  const pageCount=Math.max(1,Math.ceil(filtered.length/15));
  const safePage=Math.min(page,pageCount-1);
  const jobs=filtered.slice(safePage*15,safePage*15+15);
  // 表单提交的身体留在这里：它要读 selected / custom / name / code，
  // 也要决定发不发 profile——那是「取什么」，不是「怎么画」，放进视图就等于把判定埋进 markup。
  function submitBuild(){
    const override=!!selected?.profiles&&custom;
    void submit('/api/admin/builds',{commit,profile:{label:label.trim(),checks,version:override?name:'',versionCode:override?Number(code):0}});
  }
  function publishJob(){ if(publish) void submit('/api/admin/builds/'+publish.id+'/publish'); }
  return {
    data, error, notice, action, actionError, filter, create, publish, publishDialog, pending, selected, current, jobs,
    page: safePage, pageCount,
    commit, label, custom, name, code, checks,
    setCommit, setLabel, setCustom, setName, setCode, setChecks,
    setFilter: (value: string)=>{setPage(0);setFilter(value);}, setPage,
    bump:()=>refresh(value => value + 1),
    submitBuild, publishJob,
    toggleCreate:()=>{setCreate(!create);setActionError('');},
    closeCreate:()=>setCreate(false),
    preparePublish:(job:Job)=>{setActionError('');setPublish(job);},
    cancelDialog:()=>publishDialog.current?.close(),
    dismissPublish:()=>{setPublish(undefined);setActionError('');},
  };
}

// BuildPage 只做拼装：把这个页面的五个区块按原来的顺序排好，一个状态都不持有。
// ≤50 行在这里是契约而不是体面——往里加状态或请求，说明它本该进 useBuildConsole。
export function BuildPage() {
  const b = useBuildConsole();
  return <main className="workspace workspace-builds">
    <BuildHead create={b.create} action={b.action} onToggle={b.toggleCreate}/>
    <BuildStatusStrip data={b.data} current={b.current}/>
    {b.error&&<p className="panel inset error" role="alert">{b.error}</p>}
    {b.notice&&<p className="panel inset text-available" role="status">{b.notice}</p>}
    {b.create&&<BuildCreateForm data={b.data} commit={b.commit} label={b.label} custom={b.custom} name={b.name}
      code={b.code} checks={b.checks} selected={b.selected} current={b.current} pending={b.pending} action={b.action}
      actionError={b.actionError} suppressed={!!b.publish} onCommit={b.setCommit} onLabel={b.setLabel}
      onCustom={b.setCustom} onName={b.setName} onCode={b.setCode} onChecks={b.setChecks}
      onSubmit={b.submitBuild} onClose={b.closeCreate}/>}
    {b.publish&&<BuildPublishDialog publish={b.publish} action={b.action} actionError={b.actionError}
      dialogRef={b.publishDialog} onDismiss={b.dismissPublish} onCancelDialog={b.cancelDialog} onPublish={b.publishJob}/>}
    <BuildHistory jobs={b.jobs} filter={b.filter} data={b.data} action={b.action} current={b.current}
      page={b.page} pageCount={b.pageCount} onPage={b.setPage}
      onFilter={b.setFilter} onRefresh={b.bump} onPrepare={b.preparePublish}/>
  </main>;
}
