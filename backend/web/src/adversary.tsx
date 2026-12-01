import {useCallback,useEffect,useState} from 'react';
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

export function AdversaryPage(){
  const [fleet,setFleet]=useState<Fleet|null>(null);
  const [assets,setAssets]=useState<Asset[]>([]);
  const [moves,setMoves]=useState<Move[]>([]);
  const [blind,setBlind]=useState<BlindEntry[]>([]);
  const [error,setError]=useState('');
  const [loading,setLoading]=useState(true);

  const load=useCallback(async()=>{
    setLoading(true);
    try{
      const [survive,moveList,blindList]=await Promise.all([
        request<{fleet:Fleet;assets:Asset[]}>('/api/admin/adversary/survivability'),
        request<{items:Move[]}>('/api/admin/adversary/moves?limit=30'),
        request<{items:BlindEntry[]}>('/api/admin/adversary/blind-set'),
      ]);
      setFleet(survive.fleet);
      setAssets(survive.assets||[]);
      setMoves(moveList.items||[]);
      setBlind(blindList.items||[]);
      setError('');
    }catch(cause){
      setError(errorMessage(cause));
    }finally{
      setLoading(false);
    }
  },[]);

  useEffect(()=>{void load();},[load]);

  return <div className="adversary-workspace">
    <PageHead section="adversary"
      title="这一轮伪装，还剩几条通道在说同一个谎"
      description="S = 一致通道 /（一致 + 冲突）。未读与无参照不进分母，单列为缺口；盲测集计入行数但不计入平均——那是用来打分的，不是用来调规则的。"/>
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
          <button className="secondary" onClick={()=>void load()} disabled={loading}>刷新</button></div></div>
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

    <MovePanel moves={moves} onAppended={load}/>
    <BlindSetPanel entries={blind} onAppended={load}/>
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
