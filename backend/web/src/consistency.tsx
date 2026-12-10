import {useEffect,useMemo,useState} from 'react';
import {useApi} from './api-cache';
// 漂移结论的三态口径在 unknown-states.mjs：`unknown` 是后端算出来的结论（照它说），
// 读不懂的 verdict 与缺字段不是结论（不许落到同一句话上）。
import {
  driftMissingVerdictHeadline,
  driftUnrecognizedHeadline,
  driftUnknownHeadline,
  driftVerdictState,
} from './unknown-states.mjs';

// 硬件一致性页：把「资产漂移」与「核集家族」放在一起看。
//
// 为什么合成一页：两者问的是同一个问题的两端——
//   漂移（时间轴）：这份资产在各个时间点上是不是同一套硬件？
//   家族（资产轴）：这个核集被多少份资产、多少种芯片声明共用？
// 拆成两页会让读者以为它们是两个无关的功能，而它们共享同一份「实测核集」证据。
//
// 三个刻意的取舍：
//   1. 家族结论分「讲得通 / 讲不通」两组显示，而不是只给一个 verdict。读者要能看见
//      我们为什么说一颗芯片讲不通——那句话就是可复核的推理（它的核集里没有这些 part）。
//   2. 「同型号舰队」与「共用 ARM part」都用中性语气。一批真机共享核集是常态；
//      把常态刷成红色，等于训练用户忽略红色。
//   3. 漂移时间线按采样时间正序，最新的一份在最后。人读时间线是从上往下，
//      而「哪里开始变的」需要上一份与当前份挨着看。
//
// 取数为什么改走 api-cache：
//   这一页有三个独立接口（资产列表、单份资产的漂移、核集家族），以前各自 useEffect + fetch。
//   每次从别的页切回来都是一次重新挂载，于是又原样打一遍——而漂移与家族都是分钟级的分析结果，
//   15 秒内不可能已经不同，重打只是拿限流预算换一次「表格先闪成空白再长回来」。
//   换到共享层之后：切回来先吃缓存，失败保留上一次算好的表，同一个 path 只飞一条请求。
//   一处代价要说清：原来三个 GET 各自带 15/20 秒的前端超时，现在归共享层管
//   （浏览器自己的连接超时）。换来的是同一个接口在所有页面只有一套取数语义；
//   代价是网络真卡死时页面会停在「读取中…」，而不是 15 秒后自己报错——这一条记在这里，
//   别把它当成迁移漏掉的分支。

export type DriftCapture={
  reportId:string;capturedAtEpochMs:number;band?:string;value?:number;model?:string;
  soc?:string;coreSet?:string;fingerprint?:string;transitionFrom?:string;
};
export type DriftTransition={fromReportId:string;toReportId:string;from:string;to:string;at:string};
export type DriftPayload={
  version?:string;assetId:string;verdict:string;verdictText:string;
  captures?:DriftCapture[];transitions?:DriftTransition[];declaredSocs?:string[];socMissing?:number;note?:string;
};
export type FamilyAsset={assetId:string;reports:number;model?:string;declaredSoc?:string};
export type CoreFamily={
  fingerprint:string;coreSet:string;assets?:FamilyAsset[];declaredSocs?:string[];
  fitsSocs?:string[];foreignSocs?:string[];reports:number;verdict:string;verdictText:string;
};
export type FamiliesPayload={version?:string;families?:CoreFamily[];sampledReports?:number;note?:string};

export const driftEndpoint=(assetId:string)=>'/api/admin/assets/'+encodeURIComponent(assetId)+'/drift';
export const familiesEndpoint='/api/admin/core-families';
export const assetsEndpoint='/api/admin/device-assets';

export function driftLabel(verdict:string):string{
  switch(verdict){
    case 'stable':return '稳定';
    case 'changed':return '核集变了';
    case 'soc-conflict':return '说法在变';
    case 'single':return '仅一次采集';
    case 'unknown':return '读不到核集';
    default:return String(verdict||'未知');
  }
}

// driftTone：只有真正可能出事的两档才用红/黄。「仅一次采集」与「读不到核集」是缺口，
// 不是异常——把它们染红会让「采集不够」看起来像「设备可疑」。
export function driftTone(verdict:string):'ok'|'warn'|'error'|'muted'{
  if(verdict==='soc-conflict'||verdict==='changed')return 'error';
  if(verdict==='stable')return 'ok';
  return 'muted';
}

export function familyLabel(verdict:string):string{
  switch(verdict){
    case 'spoof-campaign':return '跨资产疑似伪装';
    case 'soc-drift':return '说法在变';
    case 'shared-fleet':return '同型号舰队';
    case 'shared-cores':return '共用 ARM 核心';
    case 'consistent':return '无异常';
    default:return String(verdict||'未知');
  }
}

export function familyTone(verdict:string):'ok'|'warn'|'error'|'muted'{
  if(verdict==='spoof-campaign'||verdict==='soc-drift')return 'error';
  if(verdict==='consistent'||verdict==='shared-fleet')return 'ok';
  // shared-cores 是「看着像异常、其实正常」：用中性色，别用绿色装作一切正常。
  return 'muted';
}

// coreSetText 把 `0xd05+0xd0b+0xd44` 读成人能扫的形式；空值明确写「未读到」。
export function coreSetText(value:string|undefined|null):string{
  const text=(value??'').trim();
  return text?text.replace(/\+/g,' · '):'未读到核集';
}

export function driftTimeText(epochMs:number|undefined):string{
  if(!epochMs)return '时间未知';
  return new Date(epochMs).toISOString().replace('T',' ').slice(0,16)+' UTC';
}

// driftHeadline 是这一页最重要的一句话：它要说清「这份资产值不值得点开」。
//
// 采集数不能用 `captures.length` 现算，而要用后端已经算好的那一个。
// 后端的口径写在 asset_drift.go 的 driftBuild 里：读不到核集的采集**留在时间线上**，
// 但 `if fingerprint == "" { continue }` 把它排除在 comparable 之外，而 soc-conflict /
// stable 两句 verdictText 用的正是 comparable。这一页下面同时渲染 verdictText，
// 于是两处各算一次的结果会并排出现在同一屏：时间线 4 行、头条说「4 次采集、核集全程一致」、
// 后端结论说「共 3 次采集」——同一件事三个数，而「核集全程一致」也被悄悄放宽成
// 「包括那几次根本没读到核集的采集」。
//
// 所以这里数的是**后端随每份采集返回的 `fingerprint`**（driftCapture.Fingerprint），
// 不是在前端重做一遍指纹归一化：重做一套算法必然与 Go 侧分叉（driftCoreTokens 处理
// `0x51:0x802×4`、`0xd05+0xd0b+0xd44` 两种写法），而它已经算过并落在 wire 上了。
//
// 少掉的那几次必须点名：头条说 3 次、表格里却有 4 行，读者会以为多出来的一行是脏数据。
// 全部读得到的时候一个字都不加——恒出现的补语会被读成装饰。
export function driftHeadline(payload:DriftPayload|undefined):string{
  if(!payload)return '';
  const captures=payload.captures??[];
  const withFingerprint=captures.filter(capture=>(capture.fingerprint??'').trim()!=='').length;
  // 没有一份携带 fingerprint（更早的后端）：退回时间线长度，而不是把「读不到字段」
  // 说成「一次都没读到核集」——那是两句意思相反的结论。
  const comparable=withFingerprint>0?withFingerprint:captures.length;
  const unreadable=captures.length-comparable;
  const tail=unreadable>0?'另有 '+unreadable+' 次采集读不到核集，不计入。':'';
  const socs=(payload.declaredSocs??[]).length;
  switch(payload.verdict){
    case 'soc-conflict':
      return comparable+' 次采集、核集全程一致，却声明过 '+socs+' 种不同的芯片：硬件没动，说法在变。'+tail;
    case 'changed':
      return '核集在 '+(payload.transitions??[]).length+' 处发生了变化：先按时间顺序核对两次采集之间做过什么。'+tail;
    case 'stable':
      return comparable+' 次采集的核集与声明都一致：这台机器在各时间点上说得通。'+tail;
    case 'single':
      return '只有一次读到核集的采集：既不能证明稳定，也不能证明变化。'+tail;
    case 'unknown':
      // 这是**后端算出来的**结论（asset_drift.go：comparable==0 才判 unknown），
      // 所以照它说。唯一例外是时间线里明明有带指纹的采集：那时两边对不上，
      // 既不照抄「没有任何一次采集读到核集」，也不自己改判（见 unknown-states.mjs）。
      return driftUnknownHeadline(withFingerprint);
    default:
      // 以前这里就是最后那行「没有任何一次采集读到核集」——一个确定的坏消息，
      // 而实际上只是「这一版前端不认识后端给的结论」。新增第六个 verdict 时，
      // 它会静默变成一句假话，所以现在必须自己说出来。
      return driftVerdictState(payload.verdict)==='unrecognized'
        ?driftUnrecognizedHeadline(String(payload.verdict))
        :driftMissingVerdictHeadline();
  }
}

// familyHeadline 用一组计数说话，避免让读者自己去数表格。
export function familyHeadline(payload:FamiliesPayload|undefined):string{
  const families=payload?.families??[];
  if(!families.length)return '还没有可归组的核集。';
  const campaigns=families.filter(family=>family.verdict==='spoof-campaign').length;
  const drifts=families.filter(family=>family.verdict==='soc-drift').length;
  const foreign=families.filter(family=>(family.foreignSocs??[]).length>0).length;
  if(campaigns)return families.length+' 个核集家族；其中 '+campaigns+' 个跨资产且声明讲不通——这是最该先看的一栏。';
  if(drifts)return families.length+' 个核集家族；'+drifts+' 个在同一资产内出现了讲不通的声明。';
  if(foreign)return families.length+' 个核集家族，其中 '+foreign+' 个含讲不通的声明。';
  return families.length+' 个核集家族，没有发现讲不通的声明：跨资产的核集重叠都是共用 ARM part 造成的正常现象。';
}

export function familySocsText(family:CoreFamily):string{
  const socs=family.declaredSocs??[];
  return socs.length?socs.join(' / '):'没有声明过 SoC';
}

export function familyForeignText(family:CoreFamily):string{
  const foreign=family.foreignSocs??[];
  // 「没有讲不通的声明」不是「一切正常」：未登记的芯片不会出现在这里，也不该被宣称清白。
  return foreign.length?foreign.join(' / '):'无（未登记的芯片不计入，也不等于清白）';
}

export function familyAssetsText(family:CoreFamily):string{
  const assets=family.assets??[];
  if(!assets.length)return '没有资产';
  return assets.map(asset=>{
    const label=asset.model||asset.assetId.slice(0,8);
    return label+'（'+asset.reports+' 份）';
  }).join('、');
}

// driftTimeline 只保留画时间线需要的列，顺带算出「这一份是不是变化的起点」。
export type DriftRow={reportId:string;at:string;coreSet:string;soc:string;band:string;value:string;changedHere:boolean};
export function driftTimeline(payload:DriftPayload|undefined):DriftRow[]{
  return (payload?.captures??[]).map(capture=>({
    reportId:capture.reportId,
    at:driftTimeText(capture.capturedAtEpochMs),
    coreSet:coreSetText(capture.coreSet),
    soc:(capture.soc??'').trim()||'未声明',
    band:(capture.band??'').trim()||'—',
    value:typeof capture.value==='number'?String(capture.value):'—',
    changedHere:Boolean(capture.transitionFrom),
  }));
}

function DriftPanel(){
  // 两个接口各一个 useApi：资产列表决定「能选谁」，漂移决定「选中的那份怎么变」。
  // 合成一个 state 就得让它们共用错误位与 loading，
  // 那样「列表读不到」和「漂移读不到」在界面上就分不开了。
  const assetsApi=useApi<{items?:FamilyAsset[]}>(assetsEndpoint);
  const assets=assetsApi.data?.items??[];
  const [selected,setSelected]=useState('');

  // 默认选第一份资产，但只在读者还没选过的时候补：列表每刷新一次都会回来一次，
  // 无条件覆盖的话，正在看第三台机器的人会被悄悄弹回第一台。
  useEffect(()=>{
    const items=assetsApi.data?.items;
    if(!items||!items.length)return;
    setSelected(current=>current||items[0].assetId);
  },[assetsApi.data]);

  // enabled 让「还没选中资产」时不去打一条 /assets//drift 的空请求；
  // 关掉之后 useApi 会把 loading 收成 false，页面才敢直接说「选一份资产」，而不是一直转。
  const drift=useApi<DriftPayload>(driftEndpoint(selected),{enabled:Boolean(selected)});
  // 三个本地别名把读法收敛回原来的名字：下面整段 JSX 一行不用动，
  // 迁移只换数据来源，不顺手改任何一处界面语义。
  const payload=drift.data;
  const loading=drift.loading;
  const error=drift.error;
  const listError=assetsApi.error;

  const rows=useMemo(()=>driftTimeline(payload),[payload]);

  return <section className="panel" aria-labelledby="asset-drift">
    <div className="pane-title">
      <div><h2 id="asset-drift" tabIndex={-1}>资产漂移（时间轴）</h2>
        <p className="muted">同一份资产在各时间点上是不是同一套硬件。指纹只用实测核集，声明单独统计。</p></div>
      <div className="actions">{listError&&<span className="tag warn">资产列表读取失败</span>}
        {loading&&<span className="tag">读取中…</span>}</div>
    </div>
    {listError&&<p className="panel inset error" role="alert">{listError}</p>}
    {assets.length?<div className="consistency-picker" role="group" aria-label="选择资产">
      {assets.slice(0,12).map(asset=><button key={asset.assetId} type="button"
        className={asset.assetId===selected?'chip active':'chip'}
        aria-pressed={asset.assetId===selected}
        onClick={()=>setSelected(asset.assetId)}>
        {asset.model||asset.assetId.slice(0,8)}
        <small>{asset.reports} 份</small>
      </button>)}
    </div>:<p className="empty" role="status">{listError?'资产列表读不到，先修连接。':'库里还没有资产。'}</p>}
    {error&&<p className="panel inset error" role="alert">{error}</p>}
    {payload?<>
      <p className="consistency-headline" data-tone={driftTone(payload.verdict)}>
        <span className={'state '+driftTone(payload.verdict)}>{driftLabel(payload.verdict)}</span>
        {driftHeadline(payload)}
      </p>
      <p className="muted inset">{payload.verdictText}</p>
      {rows.length?<div className="table-wrap"><table>
        <thead><tr><th scope="col">采样时间</th><th scope="col">实测核集</th><th scope="col">声明 SoC</th>
          <th scope="col">等级</th><th scope="col">分数</th><th scope="col">变化</th></tr></thead>
        <tbody>{rows.map(row=><tr key={row.reportId} data-changed={row.changedHere?'true':'false'}>
          <td><code>{row.reportId.slice(0,8)}</code><small>{row.at}</small></td>
          <td>{row.coreSet}</td><td>{row.soc}</td><td>{row.band}</td><td>{row.value}</td>
          <td>{row.changedHere?<span className="state warn">核集在此改变</span>:'—'}</td>
        </tr>)}</tbody>
      </table></div>:<p className="empty" role="status">这份资产没有采集记录。</p>}
      {payload.note&&<p className="inset muted">{payload.note}</p>}
    </>:!loading&&<p className="empty" role="status">选一份资产看它的时间线。</p>}
  </section>;
}

function FamiliesPanel(){
  const familiesApi=useApi<FamiliesPayload>(familiesEndpoint);
  // 「刷新」交给共享层：refresh() 本身就是绕缓存重取，等价于原来 setRetry(v=>v+1) 那一次，
  // 但不用再养一个只为触发 effect 而存在的计数器。
  const {refresh}=familiesApi;
  const payload=familiesApi.data;
  const error=familiesApi.error;
  const loading=familiesApi.loading;

  const families=payload?.families??[];
  return <section className="panel" aria-labelledby="core-families">
    <div className="pane-title">
      <div><h2 id="core-families" tabIndex={-1}>核集家族（资产轴）</h2>
        <p className="muted">一个实测核集被多少份资产编号、多少种芯片声明共用；只有「声明的芯片长不出这些 part」才算讲不通。</p></div>
      <div className="actions"><button type="button" className="secondary" disabled={loading}
        onClick={()=>refresh()}>{loading?'读取中…':'刷新'}</button></div>
    </div>
    {error&&<p className="panel inset error" role="alert">{error}</p>}
    {payload?<p className="consistency-headline" data-tone={families.some(family=>familyTone(family.verdict)==='error')?'error':'ok'}>
      {familyHeadline(payload)}
    </p>:<p className="empty" role="status">{loading?'正在归组核集…':'还没有读到核集家族。'}</p>}
    {families.length?<div className="table-wrap"><table>
      <thead><tr><th scope="col">实测核集</th><th scope="col">资产</th><th scope="col">声明过的 SoC</th>
        <th scope="col">讲不通的声明</th><th scope="col">读法</th></tr></thead>
      <tbody>{families.map(family=><tr key={family.fingerprint} data-verdict={family.verdict} data-tone={familyTone(family.verdict)}>
        <td><code>{coreSetText(family.coreSet)}</code><small>{family.reports} 份报告</small></td>
        <td>{familyAssetsText(family)}</td>
        <td><small>{familySocsText(family)}</small></td>
        <td><small>{(family.foreignSocs??[]).length?familyForeignText(family):'无'}</small></td>
        <td><span className={'state '+familyTone(family.verdict)}>{familyLabel(family.verdict)}</span></td>
      </tr>)}</tbody>
    </table></div>:null}
    {families.length?<ul className="inset muted" aria-label="家族的详细结论">
      {families.filter(family=>family.verdict==='spoof-campaign'||family.verdict==='soc-drift').map(family=>
        <li key={family.fingerprint}><strong>{familyLabel(family.verdict)}</strong>：{family.verdictText}</li>)}
    </ul>:null}
    {payload?.note&&<p className="inset muted">{payload.note}</p>}
  </section>;
}

export function ConsistencyPage(){
  return <div className="workspace consistency-workspace">
    <header className="workspace-heading">
      <div className="heading-copy">
        <p className="eyebrow">分析 · 硬件一致性</p>
        <h1>这台机器，一直是这台机器吗</h1>
        <p className="muted">判定只看一次采集；这里把同一份资产的多次采集、以及同一个核集跨资产的声明放在一起。两个视角共用同一份实测核集。</p>
      </div>
    </header>
    <DriftPanel/>
    <FamiliesPanel/>
  </div>;
}
