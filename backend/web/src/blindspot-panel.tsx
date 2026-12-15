import {useEffect,useState} from 'react';
import {errorMessage,request} from './console-api';

// 判据盲区面板：哪些字段「改了也没人发现」。
//
// ## 这块面板回答什么
//
// 报告页上其余所有东西都在说「判成了什么」。这块说的是**「没判什么」**：
// 逐个字段换成另一个合理值后，如果判定完全不动，那个字段就是判据的盲区。
//
// ## 三条纪律（都写进界面文案，不让读者自己猜）
//
// 1. **沉默 ≠ 无害**。它只说明现在没有判据在看这个字段；改了没人发现，不等于改了安全。
// 2. 这是**待办清单**，不是「可以随便改」的许可。
// 3. 只读：只算不改，不落库。
//
// ## H15（2026-12-15 收）：downgraded 上屏
//
// 后端 note 明写「还有 K 个字段…（见 downgraded），既不算探过也不算沉默」，
// 而这块面板此前既没声明也没渲染 `scan.downgraded`——**屏幕上没有 downgraded 可看**，
// 「探了 N 个」的分母也静默少了那几行。现在视图组件单独导出（BlindspotView），
// 测试拿真实响应形状渲它：缺失 / 空数组与「没有降级」逐字节同形，有行才出块。

type BlindspotRow = {key:string; trial:string; detected:boolean; addedCodes:string[]|null};
type BlindspotDowngradedRow = {key:string; reason?:string};
type BlindspotScan = {
  schema:string;
  reportId:string;
  probes:number;
  detected:number;
  silent:BlindspotRow[]|null;
  downgraded?:BlindspotDowngradedRow[]|null;
  note:string;
};

// BlindspotView 是面板的结果区：说明、计数、沉默表、降级块。
// scan 为 null 时只有按钮壳（首帧基线钉的就是这一形状）。
export function BlindspotView({scan}:{scan:BlindspotScan}){
  const silent=scan.silent??[];
  const downgraded=scan.downgraded??[];
  return <>
    <p className="blindspot-summary">
      探了 <b>{scan.probes}</b> 个字段，<b>{scan.detected}</b> 个被发现，
      <b className={silent.length?'blindspot-count-warn':''}>{silent.length}</b> 个沉默
    </p>
    <p className="muted">{scan.note}</p>
    {silent.length>0&&<table className="blindspot-table">
      <caption>改了没人发现的字段</caption>
      <thead><tr><th>字段</th><th>试算值</th></tr></thead>
      <tbody>
        {silent.map(row=><tr key={row.key}>
          <td><code>{row.key}</code></td>
          <td>{row.trial}</td>
        </tr>)}
      </tbody>
    </table>}
    {downgraded.length>0&&<div className="blindspot-downgraded">
      <p><b>这些字段的值在判定之前就被丢弃了</b>（{downgraded.length} 行）：既不算探过也不算沉默——
        判据在用它们，只是这次拿不到可信的值（内核来源被判成投影）。要查的是那条内核通道
        为什么被换掉，不是去补一条判据。</p>
      <dl>
        {downgraded.map((row,index)=><div key={row.key+'#'+index}>
          <dt><code>{row.key}</code></dt>
          <dd>{row.reason||'这次采集里它的来源被判为投影，内容没有进判定'}</dd>
        </div>)}
      </dl>
    </div>}
  </>;
}

export function BlindspotPanel({reportId}:{reportId:string}) {
  const [scan,setScan]=useState<BlindspotScan|null>(null);
  const [busy,setBusy]=useState(false);
  const [error,setError]=useState('');

  // 换报告就清空：上一份的扫描结果挂在新报告上，比不显示更糟。
  useEffect(()=>{setScan(null);setError('');},[reportId]);

  const run=async()=>{
    setBusy(true);setError('');
    try{
      setScan(await request<BlindspotScan>('/api/admin/reports/'+reportId+'/blindspot',{method:'POST'}));
    }catch(err){setError(errorMessage(err));setScan(null);}
    finally{setBusy(false);}
  };

  return <section className="panel blindspot-panel" aria-label="判据盲区">
    <div className="pane-title">
      <div>
        <h3>判据盲区</h3>
        <p className="muted">逐个字段换成另一个合理值，看哪些改动<b>没人发现</b>。只算不改，不落库。</p>
      </div>
      <button type="button" className="primary" disabled={busy} onClick={()=>void run()}>
        {busy?'正在扫描…':(scan?'重新扫描':'开始扫描')}
      </button>
    </div>

    {error&&<p role="alert" className="error">{error}</p>}

    {scan&&<BlindspotView scan={scan}/>}
  </section>;
}