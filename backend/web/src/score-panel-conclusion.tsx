// **结论区**：标题与已给分徽标、版本注记、决定性项、分数大字与档位、可判定性原因、
// 覆盖率条、未给分说明。
//
// 为什么这七块放一个文件：它们回答的是同一个问题——「这台设备是几档、为什么是这一档」。
// 这与 score-view-sections.ts 的 buildConclusion 是同一条缝（那边算，这边画），
// 于是「改语气的人」和「改账本的人」不再撞同一段 diff。
//
// 每个子组件自带「该不该渲染」的判断（versionWarning 为空 / caps 为空 / 原因数组为空
// → 返回 null），于是 score-panel.tsx 里只剩一张平铺的块序列：**先读哪一块**一眼可见，
// 而不是散在 152 行 JSX 的穿插条件里。返回 null 时不产生任何 DOM，markup 与内联写法逐字节相同。
//
// 这里不 import score-view.ts，只 import 类型层：画的部分不该反向依赖判定入口。

import type {Band, CapView, UndecidedReasonView} from './score-view-types';

// 标题块。等级是主结论这句话必须跟大字在同一个屏幕上，但「能不能证明是真机」不能省——
// 这套判定看的是本次采样看见的痕迹，不是设备的物理身份。
export function ScoreHeader({id,scored,tone}:{id:string;scored:boolean;tone:string}){
  return <div className="pane-title">
    <div><h2 id={id}>设备安全打分</h2>
      <p className="muted">等级是主结论；分数只用于同一批设备之间排序，不代表通过率。
        这套判定只看本次采样看见的痕迹，<b>不能证明是真机</b>，也不能证明设备没有被改装。</p></div>
    <span className={'tag score-tag'} data-tone={tone}>{scored?'已给分':'未给分'}</span>
  </div>;
}

// 版本注记。它改变的是「这整块颜色该怎么读」，不是某个轴的细节，所以在面板最上面。
// 颜色已经停用，但等级和数字仍是后端原样给的——这里只解释，不改数字。
export function ScoreVersion({version,versionWarning}:{version:string;versionWarning:string|null}){
  if(!versionWarning)return null;
  return <div className="score-version" role="note" data-score-version={version}>
    <h3>打分规则版本不一致，颜色已停用</h3>
    <p>{versionWarning}</p>
  </div>;
}

// 决定性项。置顶的理由：一条致命项不能被九条合格项平均掉。
// 等级是 ? 时标题要跟着变（字段集闸门压过 R5：cap 还在，但它不再是结论）——
// 文案由 score-view.ts 的 capHeading 决定，这里不重新判断 band。
export function ScoreCaps({caps,capHeading,capNotice,capExplanation}:{
  caps:CapView[];capHeading:string;capNotice:string|null;capExplanation:string}){
  if(!caps.length)return null;
  return <div className="score-cap" role="note" data-score-caps={caps.length}>
    <h3>{capHeading}</h3>
    <p>{capNotice}</p>
    <ul>{caps.map(cap=><li key={cap.code}>
      <code>{cap.code}</code>{cap.reason&&<span>{cap.reason}</span>}
    </li>)}</ul>
    <p className="muted">{capExplanation}</p>
  </div>;
}

// 分数大字与档位。大字跟 band 走、不跟 scored 走：D 档但数字缺失的报告是有结论的，
// 只是没有数字；未给分时数字位整块消失，而不是渲染成 0 或 100。
export function ScoreBand({band,headline,scored,scoreText,scoreQualifier}:{
  band:Band;headline:string;scored:boolean;scoreText:string|null;scoreQualifier:string|null}){
  return <div className="score-headline">
    <strong className="score-band" data-band={band}>{headline}</strong>
    {scored&&<p className="score-figure">
      <b>{scoreText}</b><small>{scoreQualifier}</small>
    </p>}
  </div>;
}

// 可判定性原因。紧贴等级下面：`?` 本身只会让读者猜「是不是界面没读完」，
// 而这几条说的是判定链自己为什么停在这里（字段集没有那条通道 / 覆盖不足 /
// 没有可平均的东西 / 声明轴盲且没人兜底）。
// **只在未给分时渲染**：已给分的报告没有「为什么没有结论」这个问题，
// 哪怕后端还带着 field_set_no_environment 之类的说明，也一律走下面的附注块。
// 空数组时整块不渲染——没给原因不等于没有原因，界面不许自己编一条。
// 样式复用 undetermined 那块（同样的「缺口清单」形状），不新增 CSS。
export function ScoreUndecided({reasons,lead,scored}:{
  reasons:UndecidedReasonView[];lead:string;scored:boolean}){
  if(scored||!reasons.length)return null;
  return <section className="score-undetermined score-undecided"
    role="note" aria-label="这份报告为什么没有结论" data-undecided-reasons={reasons.length}>
    <h3>{lead}</h3>
    <ul>{reasons.map(reason=><li key={reason.code} data-undecided-reason={reason.code}>
      <code>{reason.code}</code><span className="score-undetermined-reason">{reason.text}</span>
    </li>)}</ul>
  </section>;
}

// 已给分报告里的环境附注。标题与文案都由 score-view 决定，这里只负责「有才画」：
// 它回答「环境通道不完整会影响哪些判断」，不是第二份「未给分原因」。
export function ScoreEnvironmentNote({note}:{note:string|null}){
  return note?<section className="score-undetermined score-environment-note" role="note"
    aria-label="环境通道不完整的影响" data-environment-note="incomplete">
    <h3>环境通道不完整，这会影响哪些判断</h3>
    <p>{note}</p>
  </section>:null;
}

// 非闸门说明（例如 field_set_no_environment）。它们不是停分原因，所以既不进上面那块，
// 也不许借用「没有结论」的标题。空列表且无附注时整块不渲染。
export function ScoreAdvisory({reasons,lead}:{reasons:UndecidedReasonView[];lead:string}){
  if(!reasons.length)return null;
  return <section className="score-undetermined score-advisory" role="note"
    aria-label="不影响本次结论的说明" data-advisory-reasons={reasons.length}>
    <h3>{lead}</h3>
    <ul>{reasons.map(reason=><li key={reason.code} data-advisory-reason={reason.code}>
      <code>{reason.code}</code><span className="score-undetermined-reason">{reason.text}</span>
    </li>)}</ul>
  </section>;
}

// 覆盖率条。未给分时分数位写「未给分」，但覆盖照常显示——coverage 是「这一轴读到了
// 多少」，正是没给分的原因，不能跟着被抹掉。
export function ScoreCoverage({coverageText,coverageLabel,decisive}:{
  coverageText:string;coverageLabel:string;decisive:boolean}){
  return <p className="score-meta">覆盖 {coverageText}
    {coverageLabel&&' · '+coverageLabel}
    {decisive&&' · 含决定性项'}</p>;
}

// 未给分说明（note）。已给分时视图里就没有这句话，这里照旧不渲染。
export function ScoreNote({note}:{note:string|null}){
  return note?<p className="score-note">{note}</p>:null;
}
