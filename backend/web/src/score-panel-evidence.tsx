// **证据区**：真伪轴、证据层级（含认证四态）、打分轴与扣分账本、缺口摘要。
//
// 为什么这四块放一个文件：它们回答的是同一个问题——「这些结论是从哪来的、漏了什么」。
// 这与 score-view-sections.ts 的 buildEvidence 是同一条缝（那边归一，这边画）。
// 与结论区不同，这里每一块都**不是**结论的一部分：真伪轴与 band 并列、层级与 band 正交、
// 缺口是「判断没覆盖」而不是「这些通道正常」——把这条「不改上面的等级」的约束写在
// 它们各自旁边，比散在 152 行 JSX 里更难被改错。
//
// 每个子组件自带「该不该渲染」的判断（authenticity 为 null / 没有 tier / 缺口为空），
// 好处是旧报告缺字段时整块不出现，而不是出现一个空壳——「没记录」不等于「记录为正常」。
//
// 这里不 import score-view.ts，只 import 类型层。

import type {AuthenticityView, AxisView, UndeterminedView} from './score-view-types';

// 真伪轴。三种状态刻意用三种呈现（样式与语义都是原样搬过来的）：
//   contradictory → 结论级警告（role=alert，与决定性项同一档重量）：可复核的发现，不埋进详情；
//   unknown       → 中性虚线块 + 点名「缺什么所以判不了」：缺的是登记值或读数，
//                   修法是补数据，不是怀疑设备；
//   consistent    → 不刷存在感，只收在详情里：它是默认状态，做成大块会被读成「已证明是真机」。
export function ScoreAuthenticity({auth}:{auth:AuthenticityView|null}){
  if(!auth)return null;
  if(auth.state==='contradictory')return <div className="score-cap score-authenticity"
    role="alert" data-authenticity-state="contradictory" data-authenticity-tone={auth.tone}
    data-authenticity-conflicts={auth.conflicts}>
    <h3>真伪轴 · {auth.label}</h3>
    <p>{auth.note}</p>
    <details className="score-ledger">
      <summary>逐对证据 · 矛盾 {auth.conflicts} 对 / 一致 {auth.agreements} 对 / 未判 {auth.undecided} 对</summary>
      <ul>{auth.evidence.map(row=><li key={row.pair} className="score-deduction"
        data-authenticity-pair={row.pair} data-authenticity-pair-state={row.state}>
        <p className="score-deduction-head"><b>{row.stateLabel}</b> <code>{row.pair}</code></p>
        {row.detail&&<p>{row.detail}</p>}
      </li>)}</ul>
    </details>
  </div>;
  if(auth.state==='unknown')return <section className="score-undetermined score-authenticity"
    role="note" aria-label="真伪轴为什么判不了" data-authenticity-state="unknown"
    data-authenticity-tone={auth.tone}>
    <h3>真伪轴 · {auth.label}</h3>
    <p>{auth.note}</p>
    {/* 「缺什么所以判不了」必须点名：否则读者看到的只是一个和「一切正常」长得一样的结论。 */}
    {!!auth.missing.length&&<ul>{auth.missing.map(item=>{
      const key=item.split('：')[0];
      return <li key={key}><code>{key}</code><span className="score-undetermined-reason">{item.slice(key.length+1)}</span></li>;
    })}</ul>}
    <p className="muted">未判的对不是「没问题」：它们缺登记值或读数，补上之后才谈得上一致。</p>
  </section>;
  return <details className="score-tier score-authenticity"
    data-authenticity-state="consistent" data-authenticity-tone={auth.tone}>
    <summary>真伪轴 · {auth.label}（一致 {auth.agreements} 对 / 未判 {auth.undecided} 对）</summary>
    <p>{auth.note}</p>
    <ul>{auth.evidence.map(row=><li key={row.pair}
      data-authenticity-pair={row.pair} data-authenticity-pair-state={row.state}>
      <code>{row.pair}</code><span className="score-undetermined-reason">{row.stateLabel}{row.detail&&' · '+row.detail}</span>
    </li>)}</ul>
  </details>;
}

// 证据层级与 band 正交：band 说「有多可疑」，层级说「这些结论里有多少是设备自己编不出来的」。
// 旧报告没有这个字段（hasTier=false）整块不渲染——「没记录」不是「仅自述」。
// 状态行回答「查到哪一步了」：没提交链、提交了但验签失败、验签通过但没绑定、验签通过并绑定。
export function ScoreEvidenceTier({hasTier,tier,label,note,hasState,state,stateText}:{
  hasTier:boolean;tier:string;label:string;note:string;
  hasState:boolean;state:string;stateText:string}){
  if(!hasTier)return null;
  return <div className="score-tier" role="note" data-evidence-tier={tier}>
    <h3>证据层级 · {label||tier}</h3>
    {hasState&&<p className="score-tier-state" data-attestation-state={state}>
      {stateText}</p>}
    {note&&<p>{note}</p>}
    <p className="muted">层级只说这些结论从哪来，不改上面的等级和颜色，也不进排序。同一台设备前后两次层级不同，说明的是证据查到了哪一步，不是设备变好或变坏。</p>
  </div>;
}

// 打分轴与扣分账本。账本是逐条的，不折叠成一个合计：管理员按界面复算时必须对得上总分。
// 每条轴都渲染 coverage：未给分时分数位写「未给分」，但覆盖照常显示——coverage 是
// 「这一轴读到了多少」，正是没给分的原因，不能跟着被抹掉。
export function ScoreAxes({axes}:{axes:AxisView[]}){
  return <>
    <ul className="score-axes" aria-label="打分轴">
      {axes.map(axis=><li key={axis.code} className="score-axis"
        data-axis={axis.code} data-axis-counted={axis.counted?'true':'false'}>
        <div className="score-axis-head">
          <span className="score-axis-name">{axis.label}</span>
          <span className="score-axis-score">{axis.scoreText??'未给分'}</span>
          <span className="score-axis-coverage">覆盖 {axis.coverageText}</span>
        </div>
        {axis.note&&<p className="score-axis-flag" role="note">{axis.note}</p>}
        <details className="score-ledger">
          <summary>扣分账本 · {axis.deductions.length} 条</summary>
          {axis.deductions.length?<ul>{axis.deductions.map(deduction=><li key={deduction.code+'|'+deduction.label}
            className="score-deduction" data-deduction={deduction.code}>
            {/* 主标题是分支代码，不是标签名：hardware_declaration_conflict 下面挂着三条
                不同的分支（FOREIGN_PROFILE / HARDWARE_CHANNEL_CONFLICT /
                OVERLAY_CODENAME_MISMATCH），只写标签会让三条看起来一模一样。 */}
            <p className="score-deduction-head"><b>{deduction.pointsText}</b> <code>{deduction.code}</code></p>
            {!!deduction.keys.length&&<ul className="score-deduction-keys">
              {deduction.keys.map(key=><li key={key}><code>{key}</code></li>)}</ul>}
            {deduction.detail&&<p>{deduction.detail}</p>}
            <small>来源标签 <code>{deduction.label}</code> · {axis.weightText}</small>
          </li>)}</ul>:<p>本轴本次没有扣分项。</p>}
        </details>
      </li>)}
    </ul>
    {axes.length===0&&<p className="muted">后端没有给出打分轴。</p>}
  </>;
}

// 缺口摘要。undetermined 是判断缺口，不是「这些通道正常」——所以标题写的不是「正常通道」。
// 轴名从 axes 里反查：缺口只带轴的 code，读者要看到人话轴名（查不到就退回 code，不编）。
// 未给分且一条缺口都没列出来时补一句「后端没有列出」，避免一块空白被读成「没有缺口」。
export function ScoreGaps({axes,items,lead,note,scored}:{
  axes:AxisView[];items:UndeterminedView[];lead:string;note:string;scored:boolean}){
  const axisLabel=(code:string)=>axes.find(axis=>axis.code===code)?.label||code;
  // 一条缺口该说的话：后端改过口（detail 非空）就用后端的原话，否则回落到 reason 码的
  // 静态标签。detail 只有后端能填——前端不许拿它拼任何自己的判断。
  // 旧报告没有这个字段，所以回落分支必须与加 detail 之前逐字节相同；空串（含只有空白）
  // 也视同没有，不能在屏上留一个空白段落。
  const gapText=(item:UndeterminedView)=>item.detail.trim()?item.detail:item.reasonText;
  return <>
    {!!items.length&&<section className="score-undetermined" aria-label="本次判断未覆盖的通道">
      <h3>本次判断不覆盖的通道</h3>
      <p>{lead}</p>
      <ul>{items.map((item,index)=><li key={item.axis+'|'+item.reason+'|'+index}>
        <strong>{axisLabel(item.axis)}</strong><span className="score-undetermined-reason">{gapText(item)}</span>
        {!!item.keys.length&&<span className="score-undetermined-keys">
          {item.keys.map(key=><code key={key}>{key}</code>)}</span>}
      </li>)}</ul>
      <p className="muted">{note}</p>
    </section>}
    {!scored&&!items.length&&<p className="muted">后端没有列出具体缺了哪些通道。</p>}
  </>;
}
