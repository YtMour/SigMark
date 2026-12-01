import {useState} from 'react';
import {invalidateApi,useApi} from './api-cache';
import {errorMessage,request,RequestError} from './console';
import {EmptyState,MetricCards,PageHead} from './workspace-ui';

// 对抗攻防页：红蓝双向攻坚共用的一块记分板。
//
// 为什么要有这一页：
//   检测器（蓝）和自定义系统（红）轮流改的时候，最容易发生的退化是「各说各话」——
//   蓝方说「我加了三条通道」，红方说「我改了十处属性」，但没人能回答那个唯一重要的问题：
//   这一轮伪装之后，还剩几条独立通道在说同一个谎？
//   答案就是 S（身份存活率）= 一致 / (一致 + 冲突)。
//
// 三个刻意的取舍：
//   1. 通道按「真相层」分组显示（内核 / 构建产物 / 驱动 / TEE）。同样的 S，代价完全不同：
//      伪造内核通道要做自定义内核，伪造属性只是改几行 —— 这个差别比 S 本身更有用。
//   2. 未读与无参照的通道不进分母，单列为「缺口」。把它们算成一致，S 会虚高，
//      红方从此不用干活，而看板还会一直是绿的。
//   3. 盲测集照常显示但标出来，并明确说明它不进平均。纪律要写在页面上，
//      否则下一次改规则的人会顺手拿它调参。

type Channel = {key:string;label:string;layer:string;state:string;detail?:string};
type Report = {
  status:string;reason?:string;model?:string;device?:string;socDeclared?:string;
  coreSet?:string;channels:Channel[];survivability:number|null;evaluated:number;
  agree:number;conflicts:number;gaps?:string[];
};
type Asset = {
  assetId:string;reports:number;identities:string[];coreSets:string[];lastCapturedAt?:string;
  latest:Report;blindSet:boolean;verdictText:string;
  // 这三项是后端按历史折叠出来的：只看 latest 会被「换回清白身份」骗过去，
  // 而那恰好是伪装实验台最常做的动作，所以导出时必须带上。
  disguisedReports?:number;worstSurvivability?:number|null;meanSurvivability?:number|null;
};
type Fleet = {
  version:string;reports:number;assets:number;disguised:number;consistent:number;
  insufficient:number;blindSetAssets:number;averageSurvivability:number|null;
  weakestChannel?:string;gaps:string[];note:string;
};
type Move = {
  seq:number;ref:string;side:string;change:string;channelSeen?:string;
  survivabilityBefore:number|null;survivabilityAfter:number|null;nextMove?:string;
  note?:string;createdAt:string;
};
type BlindEntry = {label:string;kind:string;note?:string;createdAt?:string};

const layerNames:Record<string,string>={declared:'声明层',kernel:'内核层','build-artifact':'构建产物','vendor-blob':'驱动层',tee:'TEE'};
const stateNames:Record<string,string>={agree:'一致',conflict:'冲突',unread:'未读到','no-reference':'无参照',missing:'还没做'};

function percent(value:number|null|undefined){
  if(value===null||value===undefined)return '—';
  return (value*100).toFixed(0)+'%';
}

function tone(state:string){
  if(state==='conflict')return 'error';
  if(state==='agree')return 'available';
  return '';
}

const LEDGER='/api/admin/adversary';

// 文件名与文件内日期都用本地时区：晚上八点以后 toISOString 已经是 UTC 的第二天，
// 导出的名字会跟人当天看到的日期差一天，对不上就没人敢贴进群里。
function dateStamp(){
  const now=new Date();
  const pad=(value:number)=>String(value).padStart(2,'0');
  return now.getFullYear()+'-'+pad(now.getMonth()+1)+'-'+pad(now.getDate());
}

function saveText(text:string,filename:string,mime:string){
  const blob=new Blob([text],{type:mime+';charset=utf-8'});
  const url=URL.createObjectURL(blob);
  const link=document.createElement('a');
  link.href=url;
  link.download=filename;
  // 先挂进文档再点：游离节点的 click 在部分浏览器里不触发下载。
  document.body.appendChild(link);
  link.click();
  link.remove();
  // 立刻 revoke 可能赶在浏览器读完流之前，留一段时间再回收。
  setTimeout(()=>URL.revokeObjectURL(url),1500);
}

// 表格单元格里的竖线会把 Markdown 表格拆列，而资产号这类文本来自数据，不受我们控制。
function cell(value:string){
  return value.replace(/\|/g,'\\|');
}

function survivabilityMarkdown(fleet:Fleet|null,assets:Asset[]){
  const lines=[
    '# SigMark · S 看板（'+dateStamp()+'）',
    '',
    // 口径写在文件最上面：这份表会被贴进群聊、贴进 issue，
    // 一个没有口径的百分比，第二天就会被当成另一件事的论据。
    '口径：S = 一致 /（一致 + 冲突）。未读与无参照的通道不进分母，单列为缺口；盲测集只打分，不计入平均。',
    '',
  ];
  if(fleet){
    lines.push('## 全库存活率','',
      '- 数据版本：'+(fleet.version||'—'),
      '- 报告 / 资产：'+fleet.reports+' / '+fleet.assets,
      '- 伪装未守住 / 自洽 / 无法判定：'+fleet.disguised+' / '+fleet.consistent+' / '+fleet.insufficient,
      '- 平均 S（已剔除盲测集）：'+percent(fleet.averageSurvivability),
      '- 盲测集资产：'+fleet.blindSetAssets);
    if(fleet.weakestChannel)lines.push('- 最弱通道：'+fleet.weakestChannel);
    if(fleet.gaps.length)lines.push('- 通道缺口：'+fleet.gaps.join('、'));
    if(fleet.note)lines.push('- 服务端口径说明：'+fleet.note);
    lines.push('');
  }
  lines.push('## 按机器看存活率','',
    '| 资产 | 报告 | 伪装报告数 | 身份数 | 核集数 | 最近S | 最差S | 均值S |',
    '| --- | --- | --- | --- | --- | --- | --- | --- |');
  // 最差 S / 均值 S 取后端折叠的历史值：只看最近一份，会被「换回清白身份」骗过去。
  for(const asset of assets)lines.push('| '+[
    cell(asset.assetId)+(asset.blindSet?'（盲测集）':''),
    String(asset.reports),
    String(asset.disguisedReports??0),
    String(asset.identities.length),
    String(asset.coreSets.length),
    percent(asset.latest.survivability),
    percent(asset.worstSurvivability),
    percent(asset.meanSurvivability),
  ].join(' | ')+' |');
  if(!assets.length)lines.push('| （暂无） | — | — | — | — | — | — | — |');
  return lines.join('\n')+'\n';
}

// 字段一律加引号、内部引号翻倍：台账里的「改了什么」常年带逗号、引号和换行，
// 不转义的结果是 Excel 里整行错位，而错位的表通常没人发现，直到有人按列做统计。
function csvCell(value:string|number|null|undefined){
  if(value===null||value===undefined)return '""';
  return '"'+String(value).replace(/"/g,'""')+'"';
}

function movesCsv(moves:Move[]){
  // side 与两个 S 都导原值（red/blue、0–1 浮点），不做「红/60%」的界面化：
  // 这份表是拿去排序、求均值、画曲线的，"60%" 在 Excel 里连大小都比不了。
  // 未填写的 S 输出空单元格而不是 0，否则「没测」会被算成「一路归零」。
  const rows=[['ref','side','change','channelSeen','survivabilityBefore','survivabilityAfter','nextMove','createdAt'].map(csvCell).join(',')];
  for(const move of moves)rows.push([
    move.ref,move.side,move.change,move.channelSeen??'',
    move.survivabilityBefore??'',move.survivabilityAfter??'',
    move.nextMove??'',move.createdAt,
  ].map(csvCell).join(','));
  // 带 BOM：Windows 上双击打开 UTF-8 CSV 会按本地代码页解码，中文台账直接变乱码。
  return '\ufeff'+rows.join('\r\n')+'\r\n';
}

export function AdversaryPage(){
  // 三个接口分三个 useApi：缓存、失败态、并发合并都由共享层负责，
  // 页面只管把三份数据拼成一个结论，不再自己写一遍 loading + error + 429 退避。
  const survive=useApi<{fleet:Fleet;assets:Asset[]}>('/api/admin/adversary/survivability');
  const ledger=useApi<{items:Move[]}>('/api/admin/adversary/moves?limit=30');
  const blindSet=useApi<{items:BlindEntry[]}>('/api/admin/adversary/blind-set');
  const fleet=survive.data?.fleet??null;
  const assets=survive.data?.assets??[];
  const moves=ledger.data?.items??[];
  const blind=blindSet.data?.items??[];
  // 三份数据在页面上是一个结论：任一份失败都要说出来，不能只报第一份的错。
  const error=survive.error||ledger.error||blindSet.error;
  const loading=survive.loading||ledger.loading||blindSet.loading;

  const refreshAll=()=>{survive.refresh();ledger.refresh();blindSet.refresh();};
  // 先失效再刷新：失效让还在飞的旧响应失去写缓存的资格，
  // 刷新让自己立刻看到新行。少任何一步，刚记的一笔要么看不见，要么过一会儿又被旧缓存盖回去。
  const invalidateAndRefresh=async()=>{invalidateApi(LEDGER);refreshAll();};

  return <div className="workspace adversary-workspace">
    <PageHead section="adversary"
      title="这一轮伪装，还剩几条通道在说同一个谎"
      description="S = 一致通道 /（一致 + 冲突）。未读与无参照不进分母，单列为缺口；盲测集计入行数但不计入平均——那是用来打分的，不是用来调规则的。">
      <button type="button" className="secondary" disabled={loading}
        onClick={()=>saveText(survivabilityMarkdown(fleet,assets),'SigMark-S看板-'+dateStamp()+'.md','text/markdown')}>导出 S 看板（Markdown）</button>
      <button type="button" className="secondary" disabled={loading}
        onClick={()=>saveText(movesCsv(moves),'SigMark-对抗台账-'+dateStamp()+'.csv','text/csv')}>导出台账（CSV）</button>
    </PageHead>
    <MetricCards label="全库存活率" items={[
      {label:'报告',value:fleet?.reports},
      {label:'资产',value:fleet?.assets},
      {label:'伪装未守住',value:fleet?.disguised,hint:'至少一条通道与声明冲突'},
      {label:'自洽',value:fleet?.consistent,hint:'所有可判定通道一致（≠ 是真的）'},
      {label:'无法判定',value:fleet?.insufficient,hint:'读数为空或 SoC 未登记'},
      {label:'平均 S',value:fleet?.averageSurvivability==null?undefined:Math.round(fleet.averageSurvivability*100),hint:'已剔除盲测集'},
      {label:'盲测集',value:fleet?.blindSetAssets,hint:'只打分，不调参'},
    ]}/>
    {fleet?.weakestChannel&&<p className="muted">最弱通道：<strong>{fleet.weakestChannel}</strong>。红方看这个知道往哪打，蓝方看这个知道哪里薄。</p>}
    {fleet?.gaps?.length?<p className="muted">通道缺口：{fleet.gaps.map(gap=><span key={gap} className="tag warn">{gap}</span>)}</p>:null}
    {error&&<p className="tag warn" role="alert">{error}</p>}

    <section className="panel" aria-labelledby="survive-table">
      <div className="pane-title"><h2 id="survive-table">按机器看存活率</h2>
        <div className="actions">{loading&&<span className="tag">读取中…</span>}
          <button className="secondary" onClick={()=>refreshAll()} disabled={loading}>刷新</button></div></div>
      {assets.length?<div className="table-wrap"><table>
        <thead><tr><th>资产</th><th>报告</th><th>身份</th><th>核集</th><th>S</th><th>结论</th><th>通道</th></tr></thead>
        <tbody>{assets.map(asset=><tr key={asset.assetId}>
          <td><code>{asset.assetId.slice(0,8)}</code>{asset.blindSet&&<span className="tag warn">盲测集</span>}</td>
          <td>{asset.reports}</td>
          <td>{asset.identities.length}</td>
          <td>{asset.coreSets.length}</td>
          <td><strong>{percent(asset.latest.survivability)}</strong><small className="muted">（{asset.latest.agree}/{asset.latest.evaluated}）</small></td>
          <td>{asset.verdictText}</td>
          <td>{asset.latest.channels.map(channel=>
            <span key={channel.key} className={'tag '+tone(channel.state)} title={channel.detail}>
              {layerNames[channel.layer]??channel.layer}·{channel.label}：{stateNames[channel.state]??channel.state}
            </span>)}</td>
        </tr>)}</tbody>
      </table></div>:<EmptyState title={loading?'正在算存活率…':'还没有可判定的资产'} loading={loading}>
        只有已关联资产的报告参与统计：S 是「同一台机器演了多少个角色」的指标，没关联的报告连「同一台」都谈不上。</EmptyState>}
    </section>

    <MovePanel moves={moves} onAppended={invalidateAndRefresh}/>
    <BlindSetPanel entries={blind} onAppended={invalidateAndRefresh}/>
  </div>;
}

function MovePanel({moves,onAppended}:{moves:Move[];onAppended:()=>Promise<void>}){
  const [side,setSide]=useState('red');
  const [change,setChange]=useState('');
  const [channel,setChannel]=useState('');
  const [before,setBefore]=useState('');
  const [after,setAfter]=useState('');
  const [next,setNext]=useState('');
  const [error,setError]=useState('');
  const [saving,setSaving]=useState(false);

  const submit=async()=>{
    setSaving(true);
    try{
      await request('/api/admin/adversary/moves',{method:'POST',body:JSON.stringify({
        side,change,channelSeen:channel,nextMove:next,
        survivabilityBefore:before===''?null:Number(before),
        survivabilityAfter:after===''?null:Number(after),
      })});
      setChange('');setChannel('');setBefore('');setAfter('');setNext('');setError('');
      await onAppended();
    }catch(cause){
      setError(cause instanceof RequestError?errorMessage(cause):'台账写入失败');
    }finally{
      setSaving(false);
    }
  };

  return <section className="panel" aria-labelledby="move-ledger">
    <div className="pane-title"><h2 id="move-ledger">对抗台账</h2>
      <p className="muted">只追加，一行只能属于一方。两边同一轮一起改，结果就归因不清了；改错了就再记一条更正，错也留痕。</p></div>
    <div className="adversary-form">
      <label>哪一方<select value={side} onChange={event=>setSide(event.target.value)}>
        <option value="red">红方（自定义系统）</option><option value="blue">蓝方（检测器）</option></select></label>
      <label>改了什么<input required maxLength={600} value={change} placeholder="例：按 UID 改写 model/device（用户空间）" onChange={event=>setChange(event.target.value)}/></label>
      <label>哪条通道看见<input maxLength={200} value={channel} placeholder="例：hardware.coreSet 看见，cpuCapacity 没看见" onChange={event=>setChannel(event.target.value)}/></label>
      <label>改前 S<input type="number" min={0} max={1} step={0.01} value={before} placeholder="0.20" onChange={event=>setBefore(event.target.value)}/></label>
      <label>改后 S<input type="number" min={0} max={1} step={0.01} value={after} placeholder="0.60" onChange={event=>setAfter(event.target.value)}/></label>
      <label>下一招<input maxLength={300} value={next} onChange={event=>setNext(event.target.value)}/></label>
      <button onClick={()=>void submit()} disabled={saving||!change.trim()}>{saving?'写入中…':'记一笔'}</button>
    </div>
    {error&&<p className="tag warn" role="alert">{error}</p>}
    {moves.length?<div className="table-wrap"><table>
      <thead><tr><th>编号</th><th>方</th><th>改了什么</th><th>通道</th><th>S</th><th>时间</th></tr></thead>
      <tbody>{moves.map(move=><tr key={move.seq}>
        <td><code>{move.ref}</code></td>
        <td>{move.side==='red'?'红':'蓝'}</td>
        <td>{move.change}{move.nextMove?<><br/><small className="muted">下一招：{move.nextMove}</small></>:null}</td>
        <td>{move.channelSeen||'—'}</td>
        <td>{percent(move.survivabilityBefore)} → {percent(move.survivabilityAfter)}</td>
        <td>{move.createdAt}</td>
      </tr>)}</tbody>
    </table></div>:<EmptyState title="台账还是空的">记下第一笔，循环才有起点。</EmptyState>}
  </section>;
}

function BlindSetPanel({entries,onAppended}:{entries:BlindEntry[];onAppended:()=>Promise<void>}){
  const [label,setLabel]=useState('');
  const [kind,setKind]=useState('model');
  const [note,setNote]=useState('');
  const [error,setError]=useState('');
  const [saving,setSaving]=useState(false);

  const submit=async()=>{
    setSaving(true);
    try{
      await request('/api/admin/adversary/blind-set',{method:'POST',body:JSON.stringify({label,kind,note})});
      setLabel('');setNote('');setError('');
      await onAppended();
    }catch(cause){
      setError('登记失败：检查标签与类型');
    }finally{
      setSaving(false);
    }
  };

  return <section className="panel" aria-labelledby="blind-set">
    <div className="pane-title"><h2 id="blind-set">盲测集</h2>
      <p className="muted">留作打分、不参与规则设计的设备/机型/ROM 版本。它照常出现在上面的表里，但从平均 S 里剔除——这条纪律一旦破，之前所有对比都白做。</p></div>
    <div className="adversary-form">
      <label>类型<select value={kind} onChange={event=>setKind(event.target.value)}>
        <option value="model">机型</option><option value="asset">资产编号</option><option value="rom">ROM 版本</option></select></label>
      <label>标签<input required maxLength={120} value={label} placeholder="例：MI 8 或 1.21.2-rom" onChange={event=>setLabel(event.target.value)}/></label>
      <label>备注<input maxLength={400} value={note} placeholder="例：未改装对照组，只用来看分数" onChange={event=>setNote(event.target.value)}/></label>
      <button onClick={()=>void submit()} disabled={saving||!label.trim()}>{saving?'登记中…':'登记'}</button>
    </div>
    {error&&<p className="tag warn" role="alert">{error}</p>}
    {entries.length?<div className="table-wrap"><table>
      <thead><tr><th>标签</th><th>类型</th><th>备注</th><th>登记时间</th></tr></thead>
      <tbody>{entries.map(entry=><tr key={entry.label+entry.kind}>
        <td>{entry.label}</td><td>{entry.kind}</td><td>{entry.note||'—'}</td><td>{entry.createdAt||'—'}</td>
      </tr>)}</tbody>
    </table></div>:<EmptyState title="还没有盲测集">没有保留集的时候，平均 S 会被用来调参，看板就失去了意义。</EmptyState>}
  </section>;
}
