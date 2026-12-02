import {useState} from 'react';
import {invalidateApi,useApi} from './api-cache';
import {errorMessage,request} from './console-api';
import {date} from './reports';
import {EmptyState,MetricCards,PageHead} from './workspace-ui';
import {ModelReferencePanel} from './model-reference';
import {ChannelCoveragePanel} from './channel-coverage';

// 设备库的硬件簇读法（批次 B 第一段的前端）。
//
// 这一页的顺序是刻意的：**首屏放缺口，不放心机型目录。**
// 机型目录只能读——「我们有 8 个簇」读完没有任何下一步。缺口能决策——「下一步去采哪台机器」。
// 所以页面从上到下是：缺口队列 → 统计条 → 簇表。反过来就是一张好看的目录加一堆没人处理的数字。
//
// 缺口按**可执行性**分成三组，顺序固定（见 gapGroupOrder）：
//   1. model_repeat        同一台机器再采一次就能关        —— 今天就能做
//   2. capacity_unreadable 换 ROM 才能关                  —— 要动设备
//   3. soc_cross_model     需要另一台同 SoC 的机器；不影响使用 —— 要买/找机器，且不阻塞结论
// 三组混成一张清单，运维会以为全部都要去买机器。

export type ClusterGap={channel:string;reason:string;openedAt:string};
export type ClusterExpectation={
  model:string;device:string;socKey:string;coreSet:string;
  capacities:string;cmaMiB:number;samples:number;conflicts:string[];measuredAt:string;
};
export type DeviceCluster={
  id:string;clusterKey:string;label:string;socKey:string;coreSet:string;
  reports:number;real:number;forge:number;unknown:number;
  gpuVariants:string[]|null;firstSeen:string;lastSeen:string;
  gaps:ClusterGap[]|null;expectations:ClusterExpectation[]|null;
};
// rebuiltAt 可能是 null：库里一条簇都没有时 `max(rebuilt_at)` 就是 NULL。
// 「没算过」和「算过但没结果」是两件事，界面必须能分开说。
export type ClustersPayload={clusters:DeviceCluster[];rebuiltAt:string|null;staleReports?:number;staleHint?:string;classifiedBy?:string;isDerivedData?:boolean};
// 重算接口返回的 clusters 是**数量**（后端 rebuildClusters 的 map），不是簇数组。
// 与列表接口同名字段不同形状，类型上就必须分开写，否则读的人会把它当数组去遍历。
export type RebuildSummary={
  scannedReports:number;clusters:number;gapsOpened:number;gapsClosed:number;expectations:number;
  limit?:number;truncated?:boolean;classifiedBy?:string;
};

const clustersPath='/api/admin/device-clusters';

// 固定的三组顺序。数组顺序即界面顺序，测试按它断言。
export const gapGroupOrder=['model_repeat','capacity_unreadable','soc_cross_model'] as const;
export type GapChannel=typeof gapGroupOrder[number];

export type GapGroupCopy={title:string;hint:string};
const knownGapCopy:Record<GapChannel,GapGroupCopy>={
  model_repeat:{
    title:'同一台机器再采一次就能关',
    hint:'这些簇里的机型只有一次真机采样。同一台机器隔天或重启后再采一次即可关闭。它证明的是「这台机器稳定这样」，不是「这颗芯片都这样」。',
  },
  capacity_unreadable:{
    title:'换 ROM 才能关',
    hint:'这台 ROM 的内核不暴露 cpu_capacity。不是没采，是内核没给——换一个暴露该字段的 ROM 才能关；在那之前重算多少次都不会关。',
  },
  soc_cross_model:{
    title:'需要另一台同 SoC 的机器；不影响使用',
    hint:'这些 SoC 只有一个机型。要用第二台同 SoC 的机器才能验证跨机型是否一致。数据本身没有问题，这条缺口不阻塞结论，也不影响使用。',
  },
};
// 后端加了新通道而界面还没跟上时：如实显示通道名，不编一个假的下一步动作。
export function gapGroupCopy(channel:string):GapGroupCopy{
  return (knownGapCopy as Record<string,GapGroupCopy>)[channel]??{
    title:'未归类的缺口通道 · '+channel,
    hint:'后端新加的通道，界面还没有能解释的下一步。先按原始通道名处理，等它有了具体补采动作再归组。',
  };
}

export type GapEntry={
  channel:string;reason:string;openedAt:string;
  clusterId:string;clusterLabel:string;clusterKey:string;
};
export type GapGroup={channel:string;title:string;hint:string;items:GapEntry[]};

// opened_at 是「这个缺口开了多久」的唯一证据，所以组内按它升序：等最久的排最前，先被处理。
// 解析不了的（理论上不该出现）排到最后，不因为一条坏数据把整队的顺序打乱。
function openedAtTime(value:string):number{
  const parsed=Date.parse(value);
  return Number.isNaN(parsed)?Number.POSITIVE_INFINITY:parsed;
}
function compareGaps(left:GapEntry,right:GapEntry):number{
  const byTime=openedAtTime(left.openedAt)-openedAtTime(right.openedAt);
  if(byTime)return byTime;
  // 同一时刻（批量重算会在同一秒里开一批缺口）按簇名、再按 clusterKey 兜底：
  // 不兜底的话顺序取决于 Map 插入顺序，重算前后同一条缺口会跳位置。
  const byLabel=left.clusterLabel.localeCompare(right.clusterLabel,'zh-CN');
  if(byLabel)return byLabel;
  return left.clusterKey.localeCompare(right.clusterKey);
}

// groupGaps 把簇上的未关闭缺口摊平成分组队列。
// 三组**始终存在**（哪怕一条缺口都没有），因为组本身是有信息的：某组为空说明这一类缺口
// 已经关干净了，读者不需要自己核对「是不是漏了一组」。
export function groupGaps(clusters:DeviceCluster[]):GapGroup[]{
  const buckets=new Map<string,GapEntry[]>();
  for(const channel of gapGroupOrder)buckets.set(channel,[]);
  for(const cluster of clusters){
    for(const gap of cluster.gaps??[]){
      const channel=String(gap.channel??'').trim();
      const entry:GapEntry={
        channel,reason:String(gap.reason??''),openedAt:String(gap.openedAt??''),
        clusterId:cluster.id,clusterLabel:cluster.label||cluster.socKey||cluster.clusterKey,clusterKey:cluster.clusterKey,
      };
      const bucket=buckets.get(channel);
      if(bucket)bucket.push(entry);
      else buckets.set(channel,[...(buckets.get(channel)??[]),entry]);
    }
  }
  const known:string[]=[...gapGroupOrder];
  const extra=[...buckets.keys()].filter(channel=>!known.includes(channel)).sort((a,b)=>a.localeCompare(b));
  return [...known,...extra].map(channel=>({
    channel,...gapGroupCopy(channel),
    items:(buckets.get(channel)??[]).slice().sort(compareGaps),
  }));
}

export type ClusterTotals={clusters:number;openGaps:number;expectations:number};
export function clusterTotals(clusters:DeviceCluster[]):ClusterTotals{
  let openGaps=0,expectations=0;
  for(const cluster of clusters){
    openGaps+=(cluster.gaps??[]).length;
    expectations+=(cluster.expectations??[]).length;
  }
  return {clusters:clusters.length,openGaps,expectations};
}

export const missingReading='读不到';

// 空白容量读数不是「0」，也不是「未知」：是内核根本没给。空着会被读成「还没填」，
// 所以这里必须替读者把话说出来。
export function capacitiesText(value:string|undefined|null):string{
  const text=(value??'').trim();
  return text||missingReading;
}
// cmaMiB 为 0 同样是「没取到」（后端把取不到的 CMA 记 0），不是 0 MiB 的容量。
export function cmaText(value:number|undefined|null):string{
  return typeof value==='number'&&value>0?value.toLocaleString('zh-CN')+' MiB':missingReading;
}
export function conflictText(conflicts:string[]|undefined|null):string{
  return (conflicts??[]).map(item=>String(item).trim()).filter(Boolean).join('、');
}
export function gpuFamilyCount(cluster:DeviceCluster):number{
  return (cluster.gpuVariants??[]).length;
}
export function gpuFamilyText(cluster:DeviceCluster):string{
  const families=(cluster.gpuVariants??[]).filter(Boolean);
  return families.length?families.join('、'):'未记录';
}
export function openGapCount(cluster:DeviceCluster):number{
  return (cluster.gaps??[]).length;
}

const fmt=(value:number|undefined)=>value==null?'—':value.toLocaleString('zh-CN');
const amounts=(value:number)=>Number(value||0).toLocaleString('zh-CN');
export function rebuildSentence(result:RebuildSummary):string{
  const truncated=result.truncated&&result.limit
    ?'只处理了最近 '+amounts(result.limit)+' 份，更早的报告要再重算一次才进得来。':'';
  return '已重算 '+amounts(result.scannedReports)+' 份报告：'+amounts(result.clusters)+' 个簇、'
    +amounts(result.expectations)+' 条机型期望值；新开缺口 '+amounts(result.gapsOpened)+' 条、关闭 '
    +amounts(result.gapsClosed)+' 条。'+truncated;
}

const jump=(id:string)=>{
  const heading=document.getElementById(id);
  heading?.focus({preventScroll:true});
  heading?.scrollIntoView({block:'start'});
};

// GapQueue 是首屏那块内容。每条缺口带簇名 + clusterKey + 开启时间：
// 只说「有 3 条 model_repeat」是没法执行的，读者要能立刻找到那台机器。
export function GapQueue({groups}:{groups:GapGroup[]}){
  const total=groups.reduce((sum,group)=>sum+group.items.length,0);
  return <>
    {!total&&<p className="muted inset">当前没有未关闭缺口。缺口会在重算时按簇的状态重新开出。</p>}
    {groups.map(group=><section key={group.channel} aria-label={group.title}>
      <div className="pane-title">
        <div><h3>{group.title}</h3><p className="muted">{group.hint}</p></div>
        <div className="actions"><code>{group.channel}</code><span className="tag">{group.items.length} 条</span></div>
      </div>
      {group.items.length?<ul className="identity-list">{group.items.map(item=><li key={item.clusterId+'|'+item.channel}>
        <strong>{item.clusterLabel}</strong>{' '}<code>{item.clusterKey}</code>{' · '}
        自 {date(item.openedAt)} 起未关闭{' '}<span className="tag">{item.reason||'原因未记录'}</span>
      </li>)}</ul>:<p className="muted inset">这一组目前没有缺口。</p>}
    </section>)}
  </>;
}

// ExpectationTable 是「这台机器量出来多少」，不是「这颗芯片应该多少」。
// 期望值只从真机样本推出来：伪装样本的容量读数是整套复制的模板，拿它当基准等于把模板当标准答案。
export function ExpectationTable({expectations}:{expectations:ClusterExpectation[]}){
  if(!expectations.length)return <p className="muted inset">
    这个簇还没有机型期望值：期望值只从真机样本推出来，伪装样本不参与；没有真机样本就一条都没有。</p>;
  return <>
    <div className="table-wrap">
      <table>
        <thead><tr>
          <th scope="col">机型</th><th scope="col">设备代号</th><th scope="col">容量读数</th>
          <th scope="col">CMA</th><th scope="col">真机样本</th><th scope="col">冲突</th>
        </tr></thead>
        <tbody>{expectations.map(row=>{
          const conflicts=conflictText(row.conflicts);
          return <tr key={row.model+'|'+row.device}>
            <td><strong>{row.model||'未记录型号'}</strong><small>{row.socKey||'—'} · {row.coreSet||'—'}</small></td>
            <td>{row.device?<code>{row.device}</code>:<span className="muted">未记录</span>}</td>
            <td><span className={row.capacities&&row.capacities.trim()?'value':'muted'}>{capacitiesText(row.capacities)}</span></td>
            <td><span className={row.cmaMiB>0?'value':'muted'}>{cmaText(row.cmaMiB)}</span></td>
            <td>{fmt(row.samples)}</td>
            <td data-conflict={conflicts?'true':'false'}>
              {conflicts?<span className="state error">冲突：{conflicts}</span>:<span className="state">一致</span>}
            </td>
          </tr>;
        })}</tbody>
      </table>
    </div>
    <p className="muted inset">容量读数与 CMA 是机型级的实测值：内核没给就是「{missingReading}」，不是 0。
      冲突是结论不是噪声——同一机型两次读数互相矛盾时不下结论、也不取平均，请复采或核对 ROM。</p>
  </>;
}

// staleBanner 决定「派生数据陈旧」要不要说、怎么说。返回空串表示不说：
// 恒出现在页面上的「数据正常」会被读成装饰，久了就没人看。
// 后端已经算好了 staleReports 与 staleHint，前端不再自己比时间——两处各算一次必然有一天不一致。
export function staleBanner(stale:number|undefined,hint:string|undefined):string{
  if(!stale||stale<=0)return '';
  const base=hint&&hint.trim()?hint.trim():'簇表比库里的报告旧：有报告是在上次重算之后入库的，下面的计数暂不包含它们。';
  return base+'（'+fmt(stale)+' 份待纳入，点「重算」即可）';
}

// ClusterTable 是目录，排在缺口之后。点一行展开该簇的机型期望值。
export function ClusterTable({clusters}:{clusters:DeviceCluster[]}){
  const [open,setOpen]=useState<string[]>([]);
  if(!clusters.length)return <EmptyState title="还没有硬件簇">
    先把报告入库，再点页头的「重算」把簇算出来。簇是派生数据，重算不会改动报告本身。</EmptyState>;
  const toggle=(id:string)=>setOpen(current=>current.includes(id)
    ?current.filter(item=>item!==id):[...current,id]);
  return <div className="table-wrap">
    <table>
      <thead><tr>
        <th scope="col">簇</th><th scope="col">SoC</th><th scope="col">核集</th>
        <th scope="col">报告 · 真机 / 伪装 / 未归类</th><th scope="col">GPU 家族</th><th scope="col">未关闭缺口</th>
      </tr></thead>
      <tbody>{clusters.map(cluster=>{
        const expanded=open.includes(cluster.id);
        const gaps=openGapCount(cluster);
        const families=gpuFamilyCount(cluster);
        const panelId='cluster-expectations-'+cluster.id;
        return [
          <tr key={cluster.id} data-expanded={expanded} data-cluster-key={cluster.clusterKey}
            onClick={()=>toggle(cluster.id)}>
            <td>
              <div className="actions"><button type="button" className="secondary" aria-expanded={expanded}
                aria-controls={panelId} onClick={event=>{event.stopPropagation();toggle(cluster.id);}}>
                {expanded?'收起':'展开'}</button></div>
              <strong>{cluster.label||cluster.socKey}</strong>{' '}<code>{cluster.clusterKey}</code>
            </td>
            <td><code>{cluster.socKey||'—'}</code></td>
            <td><code>{cluster.coreSet||'—'}</code></td>
            <td>{fmt(cluster.real)} / {fmt(cluster.forge)} / {fmt(cluster.unknown)}
              <small>共 {fmt(cluster.reports)} 份</small></td>
            <td>{fmt(families)}<small>{gpuFamilyText(cluster)}</small></td>
            <td><span className={gaps?'state error':'state'}>{fmt(gaps)} 条</span></td>
          </tr>,
          expanded?<tr key={cluster.id+'|panel'} id={panelId} className="cluster-expectations-row">
            <td colSpan={6}><ExpectationTable expectations={cluster.expectations??[]}/></td>
          </tr>:null,
        ];
      })}</tbody>
    </table>
  </div>;
}

export function DeviceClustersPage(){
  // 列表取数交给共享缓存：这一页从别的页切回来就是一次重新挂载，以前每次都要重打一遍，
  // 而簇表只在「重算」之后才会变——15 秒内的重打除了抢限流预算，什么也没换来。
  // 原来 GET 上那条 12 秒前端超时随迁移一起交给了共享层（浏览器自己的连接超时）：
  // 同一个接口只能有一套超时语义，页面各带一套的话，两处迟早给出不同的判断。
  const clustersApi=useApi<ClustersPayload>(clustersPath);
  const [notice,setNotice]=useState('');
  const [rebuilding,setRebuilding]=useState(false);
  // 重算失败与读取失败分开存：读取失败来自缓存层（列表/簇表这一份数据），
  // 重算失败是这一次点击的结果。共用一位的话，一次点失败的重算会把「列表读不到」的告警顶掉，
  // 读者就再也看不到真正的原因了。
  const [rebuildError,setRebuildError]=useState('');
  // 重算会写库，所以它不走 GET；request 对非 GET 自带 Content-Type 与 X-SigMark-Admin 头。
  // 服务端给到 120 秒，前端超时按同一个量级设，免得先把自己掐断。
  async function rebuild(){
    setRebuilding(true);setRebuildError('');setNotice('');
    try{
      const result=await request<RebuildSummary>(clustersPath+'/rebuild',
        {method:'POST',signal:AbortSignal.timeout(120000)});
      setNotice(rebuildSentence(result));
      // 先失效再刷新，两步都不能省：失效让还在飞的旧响应失去写缓存资格，
      // 也让别的页面下一次挂载拿到的是重算后的簇；刷新让自己这一次绕开缓存。
      // 少了失效，刚算出的结果会在 15 秒后被一份更早发出的回答盖回去。
      invalidateApi(clustersPath);
      clustersApi.refresh();
    }catch(err){setRebuildError(errorMessage(err));}
    finally{setRebuilding(false);}
  }
  const data=clustersApi.data;
  const loading=clustersApi.loading;
  // 两种失败合成一个提示位，与迁移前只有一处错误段落的样子保持一致。
  const error=clustersApi.error||rebuildError;
  const refresh=clustersApi.refresh;
  const clusters=data?.clusters??[];
  const groups=groupGaps(clusters);
  const totals=data?clusterTotals(clusters):undefined;
  return <main className="workspace">
    <PageHead section="clusters" description="设备库按 SoC 与核集分组。先看还差什么（缺口能决定下一步采哪台），再看已经有什么（簇表只是目录）。">
      <small className="muted">最近重算 · {data?.rebuiltAt?date(data.rebuiltAt):'还没有重算记录'}</small>
      <button type="button" className="secondary" disabled={loading} onClick={()=>refresh()}>
        {loading?'读取中…':'刷新'}</button>
      <button type="button" disabled={rebuilding||loading} onClick={()=>void rebuild()}>
        {rebuilding?'正在重算…':'重算'}</button>
    </PageHead>
    {error&&<p className="panel inset error" role="alert">{error}</p>}
    {notice&&<p className="panel inset text-available" role="status">{notice}</p>}
    {staleBanner(data?.staleReports,data?.staleHint)!==''&&
      <p className="panel inset" role="status" data-stale-reports={data?.staleReports}>
        <strong>数据不是最新的：</strong>{staleBanner(data?.staleReports,data?.staleHint)}
      </p>}

    <section className="panel" aria-labelledby="cluster-gaps">
      <div className="pane-title">
        <div><h2 id="cluster-gaps" tabIndex={-1}>未关闭缺口</h2>
          <p className="muted">按「下一步能不能关」分三组，顺序固定。每条缺口都写着属于哪个簇、开了多久。</p></div>
        <div className="actions">{totals&&<span className="tag">{fmt(totals.openGaps)} 条未关闭</span>}</div>
      </div>
      {!data?<p className="empty" role="status">{loading?'正在读取缺口队列…':'还没有读到缺口数据。'}</p>:
        !clusters.length?<EmptyState title="还没有硬件簇">
          没有簇就没有缺口。先从手机上传报告，再点页头的「重算」把簇和缺口一起算出来。</EmptyState>:
        <GapQueue groups={groups}/>}
    </section>

    <section className="panel" aria-label="硬件簇统计">
      <MetricCards label="硬件簇统计" items={[
        {label:'硬件簇',value:totals?.clusters,hint:'SoC 与核集相同的报告'},
        {label:'未关闭缺口',value:totals?.openGaps,onSelect:()=>jump('cluster-gaps'),hint:'回到缺口队列'},
        {label:'机型期望值',value:totals?.expectations,hint:'只取真机样本'},
      ]}/>
    </section>

    <section className="panel" aria-labelledby="cluster-table">
      <div className="pane-title">
        <div><h2 id="cluster-table" tabIndex={-1}>硬件簇目录</h2>
          <p className="muted">派生数据：重算会覆盖计数，簇编号与缺口的开启时间保持不变。点一行展开该簇的机型期望值。</p></div>
        <div className="actions">
          {data?.classifiedBy&&<span className="tag">规则 {data.classifiedBy}</span>}
          {totals&&<span className="tag">{fmt(totals.clusters)} 个簇</span>}</div>
      </div>
      {data?<ClusterTable clusters={clusters}/>:<p className="empty" role="status">{loading?'正在读取簇表…':'还没有读到簇表数据。'}</p>}
    </section>

    <ModelReferencePanel/>
    <ChannelCoveragePanel/>
  </main>;
}
