// 七处「三态同形」的统一口径：**算不出来 ≠ 一种具体结论**。
//
// ## 这批函数解决什么
//
// 同一个错误在七处重复过：接口没给、或者明确说算不出来，界面却把它读成
// 「没有 / 0 / 打平 / 一切正常」。最刺眼的一句在通道覆盖矩阵里——
// 「没有被阻断的判定输入：这批设备上参与判定的通道都采到了。」那是一句**好消息**，
// 而在 `blockedButScored` 缺失时我们什么都不知道。同类还有：
// 报告对比里「判定输入没有变化…不是你的改动」、硬件一致性里「没有任何一次采集读到核集」、
// 趋势表把读不懂的方向画成「打平」、导出的表把缺字段印成 0。
//
// 修法不是把默认值换成另一个更好听的默认值，而是让「不知道」有一个**能表达的状态**。
// 这里把它收敛成两种成因 + 一句人话，七处共用同一套词：
//
//   · explicit —— 后端**明确**说这次算不出来（wire 上是 `null`，或枚举里的 `unknown`）。
//     这时可以照着说「后端说这次算不出来」。
//   · absent   —— 这个字段**本该有却没有**（半截响应 / 这一版接口不带它）。必须显示「未知」。
//   · 有值     —— 照旧原话输出，一个字不改。
//
// 三态之外没有第四态。
//
// ## 为什么 absent 不一律当「旧后端」
//
// 纪律是：旧后端缺字段时保持原话，不许凭空吓人（先例见 adversary-blind-set.mjs 第 2 条）。
// 所以每一处都要先回答「旧后端会不会不发这个字段」，判据写在该处的注释里，一律是
// **Go 结构体里没有 omitempty + 前端类型里是必填** —— 那就意味着「只要拿到 200，这个字段就该在」。
// 真有旧后端不发的情形（例如 `blindSetStatus`）照旧走原话分支，不在这里。
//
// ## 为什么用 .mjs
//
// 与 adversary-blind-set.mjs / observation.mjs 同一个理由：`node --test` 能直接 import，
// 不必为一个纯文本函数把整页打包一遍；类型由旁边的 .d.mts 提供，tsx 侧照常受 tsc 约束。

// 表格里放不下解释时用的那个词。全站统一用它表示「不知道」，不用 0、不用空串、不用 —。
export const UNKNOWN = '未知';

// 两种「不知道」的成因。值本身是给 data 属性与测试用的，不是给人读的文案。
export const UNKNOWN_EXPLICIT = 'explicit';
export const UNKNOWN_ABSENT = 'absent';

function isFiniteNumber(value) {
  return typeof value === 'number' && Number.isFinite(value);
}

// cause 把成因翻成一句能挂在句子后半截的话。
// 两种成因对读者的用处不同：explicit 是「这次没算出来」（等下一次），
// absent 是「这一版没这个字段」（该看接口版本），所以不许合并成一句。
function cause(state) {
  return state === UNKNOWN_EXPLICIT ? '后端明确说这次算不出来' : '这一版接口没有给这个字段';
}

// ---------------------------------------------------------------------------
// 1. 通道覆盖矩阵：「被阻断且参与判定」的清单（channel-coverage.tsx）
// ---------------------------------------------------------------------------

// 后端 channel_coverage.go：`BlockedButScored []string` 由 `make([]string,0,8)` 产出，
// 没有 omitempty —— 空清单在 wire 上是 `[]`，**不是 null**。
// 所以：数组 = 后端算过（空数组才代表「没有」）；null = 后端明确说不知道；
// 字段缺失 = 本该有却没有（这一版接口不带，或响应是半截的）。
export function coverageBlockedState(value) {
  if (Array.isArray(value)) return value.filter(Boolean).length ? 'blocked' : 'none';
  if (value === null) return UNKNOWN_EXPLICIT;
  return UNKNOWN_ABSENT;
}

// blockedSummary 把「被阻断且参与判定」变成一句能直接照做的事。
// 空的时候也要说话：空不是「没查到」，是「没有这种通道」——这是好消息。
// 但「没拿到」不是「没有」：那种情况只能说不知道。
export function coverageBlockedSummary(payload) {
  const value = payload ? payload.blockedButScored : undefined;
  const state = coverageBlockedState(value);
  if (state === 'none') return '没有被阻断的判定输入：这批设备上参与判定的通道都采到了。';
  if (state === 'blocked') {
    const keys = value.filter(Boolean);
    return keys.length + ' 条通道既被系统性阻断、又参与判定：' + keys.join('、') +
      '。这些通道读不到时，判定只能靠剩下的证据，结论会更保守。';
  }
  return '「被阻断且参与判定」的清单这次没拿到（' + cause(state) +
    '）：不知道有没有，不能读成「没有」。';
}

// 2. 通道覆盖矩阵：可用率（channel-coverage.tsx）
//
// 后端 `AvailabilityRate float64` 也没有 omitempty，且 0 是一个**合法读数**（整列被阻断）。
// 于是「0」与「没给」必须分开：以前 `typeof rate==='number'?rate:0` 把两者压成同一格 0%。
export function coverageRateState(value) {
  if (isFiniteNumber(value)) return 'known';
  if (value === null) return UNKNOWN_EXPLICIT;
  return UNKNOWN_ABSENT;
}

// coverageRate 是表格单元格：放不下一句解释，只说「未知」；成因落在 data 属性上（见面板）。
export function coverageRate(key) {
  const value = key ? key.availabilityRate : undefined;
  if (!isFiniteNumber(value)) return UNKNOWN;
  return Math.round(value * 1000) / 10 + '%';
}

// ---------------------------------------------------------------------------
// 3. 报告对比：通道计数（report-compare.tsx）
// ---------------------------------------------------------------------------

// 后端 report_compare.go：`Totals compareTotals` 是结构体、六个 int 全无 omitempty，
// 前端类型里 `totals:CompareTotals` 也是必填。所以缺字段 = 本该有却没有。
// 逐字段检查，而不是只看对象在不在：半截响应（只有 total）同样不能印「相同 0 · 变化 0」。
const TOTALS_FIELDS = ['same', 'changed', 'onlyA', 'onlyB', 'statusChanged', 'total'];

export function compareTotalsState(totals) {
  if (totals === null) return UNKNOWN_EXPLICIT;
  if (!totals || typeof totals !== 'object') return UNKNOWN_ABSENT;
  return TOTALS_FIELDS.every((field) => isFiniteNumber(totals[field])) ? 'known' : UNKNOWN_ABSENT;
}

export function compareTotalsText(document) {
  const totals = document ? document.totals : undefined;
  const state = compareTotalsState(totals);
  if (state !== 'known') {
    // 「这不等于 0 条通道」必须写在句子里：0 是这张表最容易出现的误读。
    return '通道计数这次没拿到（' + cause(state) + '）：这不等于「0 条通道」，逐通道的差异仍按下面显示。';
  }
  return '相同 ' + totals.same + ' · 数值变化 ' + totals.changed + ' · 只在旧报告 ' + totals.onlyA +
    ' · 只在新报告 ' + totals.onlyB + ' · 状态变化 ' + totals.statusChanged +
    '（共 ' + totals.total + ' 条通道）';
}

// 4. 报告对比：参与判定的变化（report-compare.tsx）
//
// 后端 `ScoringRelevant []string` 来自 `make([]string,0,len(entries))`，没有 omitempty：
// 空数组 = 「判定输入没有变化」这个**结论**（后端算过了），null/缺失 = 没算出来。
// 以前两者都渲染成「判定输入没有变化…不是你的改动」——那是替后端下了它没下的结论。
export function compareRelevantText(document) {
  const value = document ? document.scoringRelevant : undefined;
  if (Array.isArray(value)) {
    const keys = value.map((item) => String(item).trim()).filter(Boolean);
    if (!keys.length) {
      return '判定输入没有变化：这次差异里没有一条通道参与 band 与 value 的计算。分数若不同，来自字段集、采样条件或权限，不是你的改动。';
    }
    return '参与判定的变化 ' + keys.length + ' 条：' + keys.join('、') +
      '。分数差异要对到这些通道上看，不能只看总分。';
  }
  return '判定输入有没有变化，这次说不了（' + cause(value === null ? UNKNOWN_EXPLICIT : UNKNOWN_ABSENT) +
    '）：不能读成「没有变化」。';
}

// ---------------------------------------------------------------------------
// 5. 硬件一致性：漂移结论（consistency.tsx）
// ---------------------------------------------------------------------------

// 后端 asset_drift.go 的 verdict 只有五个词：stable / changed / soc-conflict / single / unknown，
// 且 `unknown` 是**后端自己算出来的结论**（comparable==0）。所以：
//   · 'unknown'  → 照后端说「没有任何一次采集读到核集」，这句话是真的；
//   · 别的词     → 这里不认识，不替它解释（新增第六个词时不许被悄悄读成 unknown）；
//   · 缺字段     → 本该有却没有。
export const DRIFT_VERDICTS = ['stable', 'changed', 'soc-conflict', 'single', 'unknown'];

export function driftVerdictState(verdict) {
  if (typeof verdict !== 'string' || !verdict.trim()) return UNKNOWN_ABSENT;
  if (verdict === 'unknown') return 'unknown';
  if (DRIFT_VERDICTS.indexOf(verdict) >= 0) return 'known';
  return 'unrecognized';
}

// 后端判了 unknown，但时间线里明明有带指纹的采集：两边对不上。
// 这时既不能照抄「没有任何一次采集读到核集」，也不能自己改判——只能说对不上。
export function driftUnknownHeadline(withFingerprint) {
  if (withFingerprint > 0) {
    return '后端判了「没有任何一次采集读到核集」，但时间线里有 ' + withFingerprint +
      ' 份带核集指纹：两边对不上，先别把这一页当结论读。';
  }
  return '没有任何一次采集读到核集：先把「采集能读到 cpuParts」解决，再谈稳定与否。';
}

export function driftUnrecognizedHeadline(verdict) {
  return '后端给的漂移结论是「' + String(verdict) +
    '」，这里不认识：不替它解释，先核对接口版本（asset-drift/1 只有 stable / changed / soc-conflict / single / unknown）。';
}

export function driftMissingVerdictHeadline() {
  return '后端没有给漂移结论（这一版接口没有这个字段）：这次不知道这台机器算不算漂移。';
}

// ---------------------------------------------------------------------------
// 6. 对抗页：趋势方向（adversary.tsx）
// ---------------------------------------------------------------------------

// 后端 adversary_history.go 的方向只有三个词，空串表示「没有可比的上一行」——
// 那是**后端明说的状态**，不是省略（注释原文：「把它写成 flat 等于声称这一轮和上一轮一样」）。
// 于是：'' = 没有可比的上一轮（原话）；up/down/flat + delta = 照旧；
// 别的词 / 缺字段 / 有方向没幅度 = 未知，且**不许画箭头、不许报 delta**。
// 以前 `trendArrows[direction] ?? '→'` 把任何读不懂的方向画成「打平」，同一行还报具体 delta。
export const TREND_NO_PREVIOUS = '没有可比的上一轮';

function trendArrow(direction) {
  if (direction === 'up') return '↑';
  if (direction === 'down') return '↓';
  if (direction === 'flat') return '→';
  return '';
}

export function trendComparison(point, previous) {
  const direction = point ? point.direction : undefined;
  const delta = point ? point.delta : undefined;
  if (direction === '') {
    // 空串的三种成因要分得开：没有可比的上一轮；「两侧有一侧盲测集清单没读到、
    // 平均 S 换了总体」（§1738）；以及「判定规则换版」（波0）——规则换版那天同一台
    // 资产的 S 会跳一格，照比就会把规则的功劳记到机器头上。后端对前两者也不给 delta，
    // 但原因不同，读者该知道。
    if (point && point.blindSetStatus === 'unavailable')
      return {state: 'none', arrow: '', reason: '', text: '盲测集清单没读到，不可比'};
    if (previous && previous.blindSetStatus === 'unavailable')
      return {state: 'none', arrow: '', reason: '', text: '盲测集清单没读到，不可比'};
    const rvPoint = point && point.ruleVersion ? point.ruleVersion : '';
    const rvPrev = previous && previous.ruleVersion ? previous.ruleVersion : '';
    if (point && previous && rvPoint !== rvPrev)
      return {state: 'none', arrow: '', reason: '',
        text: '判定规则换版（' + (rvPrev || '旧版') + ' → ' + (rvPoint || '旧版') + '），不可比'};
    return {state: 'none', arrow: '', reason: '', text: TREND_NO_PREVIOUS};
  }
  if (direction === undefined || direction === null) {
    return {state: 'unknown', arrow: '', reason: '这一版接口没有给方向', text: ''};
  }
  const arrow = trendArrow(direction);
  if (!arrow) {
    return {state: 'unknown', arrow: '', reason: '后端返回「' + String(direction) + '」', text: ''};
  }
  if (!isFiniteNumber(delta)) {
    // 有方向没幅度：把箭头单独印出来，读者会以为「+0」，所以整格按未知处理。
    return {state: 'unknown', arrow: '', reason: '方向「' + arrow + '」但没有幅度（缺 delta）', text: ''};
  }
  return {state: 'compared', arrow: arrow, reason: '', text: arrow + ' ' + trendDeltaText(delta)};
}

// trendDeltaText 是「比上一轮」的幅度文案。
// S 本身就是百分比，所以报「个百分点」：说「提升了 0.35」没人能在脑子里换成条形的长度。
// 精确到 0.1 个百分点：资产的 S 是若干比值的平均，舍成整数会出现「↑ +0」。
export function trendDeltaText(delta) {
  if (!isFiniteNumber(delta)) return '无从比较';
  const points = Math.round(delta * 1000) / 10;
  if (points === 0) return '变化小于 0.1 个百分点';
  return (points > 0 ? '+' : '') + points + ' 个百分点';
}

// trendUnknownText 是「方向读不出来」时那一格的整句。
export function trendUnknownText(comparison) {
  return '方向未知（' + (comparison && comparison.reason ? comparison.reason : '原因未给出') + '）';
}

// ---------------------------------------------------------------------------
// 7. 对抗页导出：伪装报告数（adversary.tsx 的 survivabilityMarkdown）
// ---------------------------------------------------------------------------

// 后端 `Disguised int json:"disguisedReports"` 没有 omitempty，前端类型却是 `?:number`——
// 这恰好是「本该有却可能没有」的形状。以前 `String(x ?? 0)` 把缺字段印成 0，
// 而 0 是一个**确定结论**（这台机器一份伪装报告都没有），会被贴进 issue 当证据。
// 同一行的最差 S / 均值 S 缺字段时已经印「—」（percent()），这一格用「未知」与之对齐。
export function disguisedReportsText(value) {
  if (!isFiniteNumber(value)) return UNKNOWN;
  return String(value);
}

// disguisedReportsCaveat 是表格下面那句注释：只在真有未知时才出现。
export function disguisedReportsCaveat(assets) {
  const rows = Array.isArray(assets) ? assets : [];
  const unknown = rows.filter((asset) => !isFiniteNumber(asset ? asset.disguisedReports : undefined)).length;
  if (!unknown) return '';
  return '「伪装报告数」有 ' + unknown + ' 台是未知：后端没有给这个数，不是 0。';
}

// ---------------------------------------------------------------------------
// 8 / 9 / 10. 顺手收掉的同形状（不在上一轮清单里，但和上面七处是同一个错误）
// ---------------------------------------------------------------------------
//
// 「差异表 / 通道表 / 抽样信息本身没拿到」以前都和「表是空的」走同一个分支：
// 报告对比会印「这两份报告之间没有任何通道差异」，通道矩阵会印「这份抽样里没有任何通道数据」
// 与「抽样 0 份报告、0 个机型」。三者都是后端的对象/数组字段（Go 侧都是 make 或结构体、
// 没有 omitempty），所以 null / 缺失同样只有一种诚实读法：不知道。

export function compareDiffState(groups) {
  if (Array.isArray(groups)) return 'known';
  if (groups === null) return UNKNOWN_EXPLICIT;
  return UNKNOWN_ABSENT;
}

export function compareDiffUnknownText(state) {
  return '差异表这次没拿到（' + cause(state) + '）：不知道有没有通道差异，不能读成「没有差异」。';
}

export function coverageGroupsState(groups) {
  if (Array.isArray(groups)) return 'known';
  if (groups === null) return UNKNOWN_EXPLICIT;
  return UNKNOWN_ABSENT;
}

export function coverageGroupsUnknownText(state) {
  return '通道表这次没拿到（' + cause(state) + '）：不知道这批设备有哪些通道，不能读成「没有任何通道数据」。';
}

// 抽样信息：Go 侧 `Sampled coverageSampled` 是结构体，reports / models 都没有 omitempty。
// 以前缺它时印「抽样 0 份报告、0 个机型」——一句「库里是空的」的结论。
export function coverageSampleState(sampled) {
  if (sampled === null) return UNKNOWN_EXPLICIT;
  if (!sampled || typeof sampled !== 'object') return UNKNOWN_ABSENT;
  return isFiniteNumber(sampled.reports) && isFiniteNumber(sampled.models) ? 'known' : UNKNOWN_ABSENT;
}

export function coverageSampleText(payload) {
  const sampled = payload ? payload.sampled : undefined;
  const state = coverageSampleState(sampled);
  if (state !== 'known') {
    return '抽样信息这次没拿到（' + cause(state) + '）：不知道这一版统计了几份报告，下面的比例也不能按「全库」读。';
  }
  const versions = (sampled.fieldSets ?? []).join(' / ') || '—';
  return '抽样 ' + sampled.reports + ' 份报告、' + sampled.models + ' 个机型；字段集 ' + versions + '。';
}

