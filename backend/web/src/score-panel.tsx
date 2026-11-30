import {useId} from 'react';
import {scoreView,type ScorePayload} from './score-view';
import './score-view.css';

// 打分区只做一件事：把 scoreView() 的结果画出来。
// 所有判断（未给分、未计入总分、决定性项）都在 score-view.ts 里算好，这里不重新推导。
export function ScorePanel({score}:{score?:ScorePayload|null}){
  const id=useId();
  const view=scoreView(score);
  // 旧报告没有 score 字段：整块缺省，不报错也不留空壳。
  if(!view)return null;
  const axisLabel=(code:string)=>view.axes.find(axis=>axis.code===code)?.label||code;
  return <section className="panel score-panel" aria-labelledby={id}
    data-score-band={view.band} data-score-scored={view.scored?'true':'false'}>
    <div className="pane-title">
      <div><h2 id={id}>设备安全打分</h2>
        <p className="muted">等级是主结论；分数只用于同一批设备之间排序，不代表通过率。
          这套判定只看本次采样看见的痕迹，<b>不能证明是真机</b>，也不能证明设备没有被改装。</p></div>
      <span className={'tag score-tag'} data-tone={view.tone}>{view.scored?'已给分':'未给分'}</span>
    </div>
    <div className="score-body">
      {/* 版本不认识时置顶说明：颜色已经停用，但等级和数字仍是后端原样给的。
          放在最上面，是因为它改变的是「这整块颜色该怎么读」，不是某个轴的细节。 */}
      {view.versionWarning&&<div className="score-version" role="note" data-score-version={view.version}>
        <h3>打分规则版本不一致，颜色已停用</h3>
        <p>{view.versionWarning}</p>
      </div>}
      {/* 决定性命中置顶：一条致命项不能被九条合格项平均掉。
          等级是 ? 时标题要跟着变：字段集闸门压过 R5，cap 还在，但它不再是结论。 */}
      {view.hasCaps&&<div className="score-cap" role="note" data-score-caps={view.caps.length}>
        <h3>{view.capHeading}</h3>
        <p>{view.capNotice}</p>
        <ul>{view.caps.map(cap=><li key={cap.code}>
          <code>{cap.code}</code>{cap.reason&&<span>{cap.reason}</span>}
        </li>)}</ul>
        <p className="muted">{view.capExplanation}</p>
      </div>}
      <div className="score-headline">
        <strong className="score-band" data-band={view.band}>{view.headline}</strong>
        {view.scored&&<p className="score-figure">
          <b>{view.scoreText}</b><small>{view.scoreQualifier}</small>
        </p>}
      </div>
      {/* 可判定性原因紧贴在等级下面：`?` 本身只会让读者猜「是不是界面没读完」，
          而这几条说的是判定链自己为什么停在这里（字段集没有那条通道 / 覆盖不足 /
          没有可平均的东西 / 声明轴盲且没人兜底）。旧报告没有这个字段，空数组时
          整块不渲染——没给原因不等于没有原因，界面不许自己编一条。
          样式复用 undetermined 那块（同样的「缺口清单」形状），不新增 CSS。 */}
      {!!view.undecidedReasons.length&&<section className="score-undetermined score-undecided"
        role="note" aria-label="这份报告为什么没有结论" data-undecided-reasons={view.undecidedReasons.length}>
        <h3>{view.undecidedReasonsLead}</h3>
        <ul>{view.undecidedReasons.map(reason=><li key={reason.code} data-undecided-reason={reason.code}>
          <code>{reason.code}</code><span className="score-undetermined-reason">{reason.text}</span>
        </li>)}</ul>
      </section>}
      <p className="score-meta">覆盖 {view.coverageText}
        {view.coverageLabel&&' · '+view.coverageLabel}
        {view.decisive&&' · 含决定性项'}</p>
      {/* 真伪轴：与 band 并列的第二根结论，紧贴 band/覆盖信息、放在证据层级之前——
          它比「证据有多硬」更靠近「这台设备可不可信」。三种状态刻意用三种呈现：
            contradictory → 结论级警告（role=alert，与决定性项同一档重量）：这是可复核的发现，
                            不该被埋在详情里；
            unknown       → 中性虚线块 + 点名「缺什么所以判不了」：缺的是登记值或读数，
                            修法是补数据，不是怀疑设备；
            consistent    → 不刷存在感，只收在详情里：它是默认状态，做成大块会被读成
                            「已证明是真机」。 */}
      {view.authenticity&&view.authenticity.state==='contradictory'&&<div className="score-cap score-authenticity"
        role="alert" data-authenticity-state="contradictory" data-authenticity-tone={view.authenticity.tone}
        data-authenticity-conflicts={view.authenticity.conflicts}>
        <h3>真伪轴 · {view.authenticity.label}</h3>
        <p>{view.authenticity.note}</p>
        <details className="score-ledger">
          <summary>逐对证据 · 矛盾 {view.authenticity.conflicts} 对 / 一致 {view.authenticity.agreements} 对 / 未判 {view.authenticity.undecided} 对</summary>
          <ul>{view.authenticity.evidence.map(row=><li key={row.pair} className="score-deduction"
            data-authenticity-pair={row.pair} data-authenticity-pair-state={row.state}>
            <p className="score-deduction-head"><b>{row.stateLabel}</b> <code>{row.pair}</code></p>
            {row.detail&&<p>{row.detail}</p>}
          </li>)}</ul>
        </details>
      </div>}
      {view.authenticity&&view.authenticity.state==='unknown'&&<section className="score-undetermined score-authenticity"
        role="note" aria-label="真伪轴为什么判不了" data-authenticity-state="unknown"
        data-authenticity-tone={view.authenticity.tone}>
        <h3>真伪轴 · {view.authenticity.label}</h3>
        <p>{view.authenticity.note}</p>
        {/* 「缺什么所以判不了」必须点名：否则读者看到的只是一个和「一切正常」长得一样的结论。 */}
        {!!view.authenticity.missing.length&&<ul>{view.authenticity.missing.map(item=>{
          const key=item.split('：')[0];
          return <li key={key}><code>{key}</code><span className="score-undetermined-reason">{item.slice(key.length+1)}</span></li>;
        })}</ul>}
        <p className="muted">未判的对不是「没问题」：它们缺登记值或读数，补上之后才谈得上一致。</p>
      </section>}
      {view.authenticity&&view.authenticity.state==='consistent'&&<details className="score-tier score-authenticity"
        data-authenticity-state="consistent" data-authenticity-tone={view.authenticity.tone}>
        <summary>真伪轴 · {view.authenticity.label}（一致 {view.authenticity.agreements} 对 / 未判 {view.authenticity.undecided} 对）</summary>
        <p>{view.authenticity.note}</p>
        <ul>{view.authenticity.evidence.map(row=><li key={row.pair}
          data-authenticity-pair={row.pair} data-authenticity-pair-state={row.state}>
          <code>{row.pair}</code><span className="score-undetermined-reason">{row.stateLabel}{row.detail&&' · '+row.detail}</span>
        </li>)}</ul>
      </details>}
      {/* 证据层级与 band 正交：band 说「有多可疑」，层级说「这些结论里有多少是设备自己
          编不出来的东西」。旧报告没有这个字段（hasEvidenceTier=false），此时整块不渲染——
          「没记录」不是「仅自述」，把前者画成后者等于替设备补了一句我们没做过的判断。 */}
      {view.hasEvidenceTier&&<div className="score-tier" role="note" data-evidence-tier={view.evidenceTier}>
        <h3>证据层级 · {view.evidenceTierLabel||view.evidenceTier}</h3>
        {/* 状态行回答「查到哪一步了」：没提交链、提交了但验签失败、验签通过但没绑定、
            验签通过并绑定。这四种在运维眼里是四件不同的事，不能压成一句「层级低」。 */}
        {view.hasAttestationState&&<p className="score-tier-state" data-attestation-state={view.attestationState}>
          {view.attestationStateText}</p>}
        {view.evidenceTierNote&&<p>{view.evidenceTierNote}</p>}
        <p className="muted">层级只说这些结论从哪来，不改上面的等级和颜色，也不进排序。同一台设备前后两次层级不同，说明的是证据查到了哪一步，不是设备变好或变坏。</p>
      </div>}
      {view.note&&<p className="score-note">{view.note}</p>}
      <ul className="score-axes" aria-label="打分轴">
        {/* 每条轴都渲染 coverage：未给分时分数位置写「未给分」，但覆盖照常显示——
            coverage 是「这一轴读到了多少」，正是没给分的原因，不能跟着被抹掉。 */}
        {view.axes.map(axis=><li key={axis.code} className="score-axis"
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
      {view.axes.length===0&&<p className="muted">后端没有给出打分轴。</p>}
      {/* undetermined 是判断缺口，不是「这些通道正常」。 */}
      {!!view.undetermined.length&&<section className="score-undetermined" aria-label="本次判断未覆盖的通道">
        <h3>本次判断不覆盖的通道</h3>
        <p>{view.undeterminedLead}</p>
        <ul>{view.undetermined.map((item,index)=><li key={item.axis+'|'+item.reason+'|'+index}>
          <strong>{axisLabel(item.axis)}</strong><span className="score-undetermined-reason">{item.reasonText}</span>
          {!!item.keys.length&&<span className="score-undetermined-keys">
            {item.keys.map(key=><code key={key}>{key}</code>)}</span>}
        </li>)}</ul>
        <p className="muted">{view.undeterminedNote}</p>
      </section>}
      {!view.scored&&!view.undetermined.length&&<p className="muted">后端没有列出具体缺了哪些通道。</p>}
    </div>
  </section>;
}
