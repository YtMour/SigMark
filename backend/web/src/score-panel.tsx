import {useId} from 'react';
import {scoreView,type ScorePayload} from './score-view';
import {ScoreAdvisory,ScoreBand,ScoreCaps,ScoreCoverage,ScoreEnvironmentNote,ScoreHeader,
  ScoreNote,ScoreUndecided,ScoreVersion} from './score-panel-conclusion';
import {ScoreAuthenticity,ScoreAxes,ScoreEvidenceTier,ScoreGaps} from './score-panel-evidence';
import './score-view.css';

// 打分区只做一件事：把 scoreView() 的结果画出来。所有判断（未给分、未计入总分、
// 决定性项）都在 score-view.ts 里算好，这里不重新推导。下面只解释「为什么只剩块序列」：
// 原来是一个组件 152 行 JSX、11 个穿插条件，改「决定性项怎么说」的人和改「缺口怎么列」
// 的人永远撞同一段 diff。而这一块真正只属于它自己的属性是**先后顺序**，且顺序即语义：
// 版本注记置顶（它改变整块颜色的读法）、决定性项置顶（一条致命项不能被九条合格项平均掉）、
// 可判定性原因紧跟等级（否则 `?` 只是「界面没读完」）、证据层级在账本之前。
// 所以顺序留在这里一眼看完，每块的内部（含「该不该渲染」）关进子组件：
//   score-panel-conclusion.tsx  标题/版本注记/决定性项/大字与档位/原因/覆盖率/未给分说明
//   score-panel-evidence.tsx    真伪轴/证据层级/打分轴与账本/缺口摘要
// 缝与 score-view-sections.ts 的 buildConclusion / buildEvidence 一致：那边算，这边画。
//
// props 仍是 {score?: ScorePayload|null}；文案、属性名、属性顺序原样，token 消费方式不变。
export function ScorePanel({score}:{score?:ScorePayload|null}){
  const id=useId();
  const view=scoreView(score);
  // 旧报告没有 score 字段：整块缺省，不报错也不留空壳。
  if(!view)return null;
  return <section className="panel score-panel" aria-labelledby={id}
    data-score-band={view.band} data-score-scored={view.scored?'true':'false'}>
    <ScoreHeader id={id} scored={view.scored} tone={view.tone}/>
    <div className="score-body">
      {/* 版本不认识时置顶说明、决定性项置顶、原因紧跟等级——顺序即语义，见文件头。 */}
      <ScoreVersion version={view.version} versionWarning={view.versionWarning}/>
      <ScoreCaps caps={view.caps} capHeading={view.capHeading}
        capNotice={view.capNotice} capExplanation={view.capExplanation}/>
      <ScoreBand band={view.band} headline={view.headline} scored={view.scored}
        scoreText={view.scoreText} scoreQualifier={view.scoreQualifier}/>
      {/* 原因块只收「真正决定结论」的四条；环境缺口是附注，不是停分理由。 */}
      <ScoreUndecided reasons={view.verdictReasons} lead={view.undecidedReasonsLead}
        scored={view.scored}/>
      <ScoreEnvironmentNote note={view.environmentNote}/>
      <ScoreAdvisory reasons={view.advisoryReasons} lead={view.advisoryReasonsLead}/>
      <ScoreCoverage coverageText={view.coverageText}
        coverageLabel={view.coverageLabel} decisive={view.decisive}/>
      <ScoreAuthenticity auth={view.authenticity}/>
      <ScoreEvidenceTier hasTier={view.hasEvidenceTier} tier={view.evidenceTier}
        label={view.evidenceTierLabel} note={view.evidenceTierNote}
        hasState={view.hasAttestationState} state={view.attestationState}
        stateText={view.attestationStateText}/>
      <ScoreNote note={view.note}/>
      <ScoreAxes axes={view.axes}/>
      <ScoreGaps axes={view.axes} items={view.undetermined}
        lead={view.undeterminedLead} note={view.undeterminedNote} scored={view.scored}/>
    </div>
  </section>;
}
