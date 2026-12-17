import {useEffect,useState} from 'react';
import {errorMessage,request} from './console-api';

// ROM 产物面板：G6「真哈希伪声明」边界的 web 消费者。
//
// ## 这一块为什么要存在
//
// 端点 /api/admin/rom-artifacts 从波2 就有了，`originSplit` 分显也加上了，
// 但**没有 web 消费者**——管理员与 QA 脚本只能 curl。记名残余写在缺陷总账
// 里：「端点仍无 web 消费者，分显给管理员与 QA 脚本读」。这一块把它接进
// 对抗攻防页，残余自己说话。
//
// ## 面板拦的三种读法（与诚实基准同族的纪律）
//
//   1. reportsWithArtifact=0 不许读成「没人用过」。闸（origin='real'）
//      外面的 forge 声明不抬计数——不分显的话 0 看起来像没人碰过这条通道，
//      实际可能是一堆 forge 声明在闸门外排队。originSplit 让这件事可见。
//   2. 全零时不许显示「产物 0」当结论。全是 0 = 还没人声明产物哈希，
//      不是「一切正常」。所以 untested 时只显示后端那句话。
//   3. conflicts>0 必须说出来。同一份产物报出不同 buildId 是自相矛盾，
//      它藏在「artifacts=1」这种好看的数字里。
//
// 三种都是同一个错误的变体：**用闸门的闸当通道的闸**。

export type RomArtifactBuild={
  buildId:string;incremental?:string;release?:string;reports:number;
};

export type RomArtifactItem={
  sha256:string;reports:number;assets:number;models?:string[];
  builds:RomArtifactBuild[];verdict:string;verdictText:string;
  firstSeen?:string;lastSeen?:string;
};

export type RomArtifactPayload={
  schema:string;field:string;
  reportsTotal:number;reportsWithArtifact:number;reportsWithout:number;
  artifacts:number;conflicts:number;
  originSplit:Record<string,number>;
  items:RomArtifactItem[];note:string;
};

export const romArtifactEndpoint='/api/admin/rom-artifacts';

export type RomArtifactVerdict={
  kind:'untested'|'split'|'measured'|'conflict';
  headline:string;
  // showSplit 决定要不要渲染 originSplit 分显行。untested 且闸门外也没
  // forge 时，分显行只会渲染一排 0——那是「没测」，不是「分显」。
  showSplit:boolean;
};

// romArtifactVerdict 把 payload 折成一句能直接读的话。
//
// 刻意返回结构化结果而不是直接拼字符串：测试要能分别断言「全零时说没声明」
// 「闸门外有 forge 时说排队」「有冲突时说冲突」这三件事。
export function romArtifactVerdict(payload:RomArtifactPayload):RomArtifactVerdict{
  const total=Number(payload.reportsTotal)||0;
  const bound=Number(payload.reportsWithArtifact)||0;
  const conflicts=Number(payload.conflicts)||0;
  const split=payload.originSplit??{};
  const forge=Number(split.forge)||0;
  const real=Number(split.real)||0;
  if(conflicts>0){
    return {kind:'conflict',
      headline:`产物冲突 ${conflicts} 起：同一份产物报出不同 build 身份`,
      showSplit:true};
  }
  if(bound===0){
    if(forge>0){
      return {kind:'split',
        headline:`闸内 0 份产物声明，闸门外 ${forge} 份 forge 声明在排队（real ${real}）`,
        showSplit:true};
    }
    return {kind:'untested',
      headline:'还没有人声明产物哈希：withArtifact=0 是「没测」，不是「正常」',
      showSplit:false};
  }
  const forgeNote=forge>0?`，闸门外 ${forge} 份 forge 声明`:'';
  return {kind:'measured',
    headline:`${total} 份 real 声明，${bound} 份绑到产物，${payload.artifacts} 个产物身份${forgeNote}`,
    showSplit:true};
}

export function romArtifactTone(kind:RomArtifactVerdict['kind']):'ok'|'warn'|'muted'{
  if(kind==='measured')return 'ok';
  if(kind==='split'||kind==='conflict')return 'warn';
  return 'muted';
}

export function RomArtifactPanel({payload:injected}:{payload?:RomArtifactPayload}={}){
  const [payload,setPayload]=useState<RomArtifactPayload|null>(injected??null);
  const [error,setError]=useState('');
  const [loading,setLoading]=useState(!injected);

  useEffect(()=>{
    if(injected)return;
    const control=new AbortController();
    setError('');setLoading(true);
    request<RomArtifactPayload>(romArtifactEndpoint,{signal:control.signal}).then(data=>{
      if(!control.signal.aborted)setPayload(data);
    }).catch(error=>{if(!control.signal.aborted)setError(errorMessage(error));})
      .finally(()=>{if(!control.signal.aborted)setLoading(false);});
    return()=>control.abort();
  },[injected]);

  if(loading)return <section className="panel" aria-label="ROM 产物"><p className="muted">正在读取 ROM 产物…</p></section>;
  if(error)return <section className="panel" aria-label="ROM 产物"><p className="error">{error}</p></section>;
  if(!payload)return null;

  const verdict=romArtifactVerdict(payload);
  const tone=romArtifactTone(verdict.kind);
  const items=payload.items??[];
  const split=payload.originSplit??{};
  const splitKeys=Object.keys(split).sort();

  return <section className="panel" aria-label="ROM 产物">
    <h3>ROM 产物（G6 真哈希伪声明边界）</h3>
    <p className={`rom-artifact-headline ${tone}`}><b>{verdict.headline}</b></p>

    {/* untested 时只显示后端那句话，不显示任何 0。
        「产物 0 / 冲突 0」会让读者以为核对过了。 */}
    {verdict.kind!=='untested'
      ? <dl className="rom-artifact-counts">
          <div><dt>real 声明</dt><dd>{payload.reportsTotal}</dd></div>
          <div><dt>绑到产物</dt><dd>{payload.reportsWithArtifact}</dd></div>
          <div><dt>未声明</dt><dd>{payload.reportsWithout}</dd></div>
          <div><dt>产物身份</dt><dd>{payload.artifacts}</dd></div>
          <div><dt>冲突</dt><dd className={payload.conflicts>0?'error':''}>{payload.conflicts}</dd></div>
        </dl>
      : null}

    {verdict.showSplit&&splitKeys.length>0
      ? <p className="rom-artifact-split">分显（按簇来源）：{splitKeys.map(key=>
          <span key={key} className={'tag '+(key==='real'?'ok':'warn')}
            title={key==='real'?'进计数与 verdict 的来源':'闸门外排队的来源，不抬计数'}>
            {key} {split[key]}
          </span>)}</p>
      : null}

    {items.length>0
      ? <table className="rom-artifact-table">
          <thead><tr>
            <th>sha256</th><th>报告</th><th>资产</th><th>机型</th><th>build</th><th>判定</th>
          </tr></thead>
          <tbody>{items.map(item=><tr key={item.sha256}>
            <td><code title={item.sha256}>{item.sha256.slice(0,12)}…</code></td>
            <td>{item.reports}</td>
            <td>{item.assets}</td>
            <td>{(item.models??[]).join('、')||'—'}</td>
            <td>{(item.builds??[]).map(build=>
              <span key={build.buildId} className="tag" title={build.incremental??''}>
                {build.buildId}{build.reports>1?` ×${build.reports}`:''}
              </span>)}</td>
            <td title={item.verdictText}>{item.verdict==='consistent'?'一致':item.verdict}</td>
          </tr>)}</tbody>
        </table>
      : null}

    <p className="muted">{payload.note}</p>
  </section>;
}