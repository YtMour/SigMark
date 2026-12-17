import assert from 'node:assert/strict';
import {test} from 'node:test';
import {
  UNKNOWN,
  compareDiffState,
  compareDiffUnknownText,
  compareRelevantText,
  compareTotalsState,
  compareTotalsText,
  coverageBlockedState,
  coverageBlockedSummary,
  coverageGroupsState,
  coverageGroupsUnknownText,
  coverageRate,
  coverageRateState,
  coverageSampleState,
  coverageSampleText,
  disguisedReportsCaveat,
  disguisedReportsText,
  driftMissingVerdictHeadline,
  driftUnknownHeadline,
  driftUnrecognizedHeadline,
  driftVerdictState,
  trendComparison,
  trendDeltaText,
  trendUnknownText,
} from '../src/unknown-states.mjs';

// 七处「三态同形」的口径验收。
//
// ## 钉的是什么
//
// 同一个错误在七个地方重复过：接口没给、或者明确说算不出来，界面却把它读成一种
// **具体结论**——「都采到了」「判定输入没有变化」「0 条通道」「0% 可用率」
// 「没有任何一次采集读到核集」「打平」「0 份伪装报告」。
//
// 每处都按三种输入断言三种输出：
//
//   · 正常（后端给了值 / 空数组）→ 原话，一个字不改；
//   · null                       → 后端明确说算不出来，照它说；
//   · 字段缺失                   → 本该有却没有，同样不许落回原话，但成因要写成
//                                  「这一版接口没有给这个字段」（不是「读失败」）。
//
// 这三条同时是「会失败的测试」：任何一处退回旧的默认值，对应的断言立刻变红
// （例如 `coverageRate({})` 旧实现返回 '0%'，`relevantText({scoringRelevant:null})`
// 旧实现返回「判定输入没有变化…」）。
//
// 文案为什么全在这里：同一句话散在七个组件里时，后端改口之后必然漏改其中一两处，
// 而漏掉的那一处就是一句**当时已经为假**的话（先例见 adversary-blind-set.mjs）。

// ---------------------------------------------------------------- 1. 通道覆盖矩阵

test('blockedButScored：有值 / 空 / null / 缺失，四种输入不许有两个落到同一句', () => {
  const present = coverageBlockedSummary({blockedButScored: ['system.selinux']});
  assert.match(present, /1 条通道既被系统性阻断、又参与判定/);
  assert.match(present, /system\.selinux/);

  // 空数组是后端算过的结论：「没有这种通道」——这是好消息，保留原话。
  const none = coverageBlockedSummary({blockedButScored: []});
  assert.match(none, /没有被阻断的判定输入/);
  assert.match(none, /都采到了/);

  // null：后端明确说这次算不出来。
  const nullValue = coverageBlockedSummary({blockedButScored: null});
  assert.match(nullValue, /后端明确说这次算不出来/);
  assert.doesNotMatch(nullValue, /都采到了/, '「没拿到」不许读成「都采到了」');
  assert.match(nullValue, /不能读成「没有」/);

  // 字段缺失：本该有却没有。
  const missing = coverageBlockedSummary({});
  assert.match(missing, /这一版接口没有给这个字段/);
  assert.doesNotMatch(missing, /都采到了/);

  // 四句话互不相同：三种状态不能被压成一句。
  assert.equal(new Set([present, none, nullValue, missing]).size, 4);

  assert.equal(coverageBlockedState(['a']), 'blocked');
  assert.equal(coverageBlockedState([]), 'none');
  assert.equal(coverageBlockedState(null), 'explicit');
  assert.equal(coverageBlockedState(undefined), 'absent');
  // 只有空字符串/假值的清单也算「没有」，不是「有但空白」。
  assert.equal(coverageBlockedState(['']), 'none');
});

test('availabilityRate：0% 是读数，没给不是 0%', () => {
  assert.equal(coverageRate({availabilityRate: 0}), '0%');
  assert.equal(coverageRate({availabilityRate: 1}), '100%');
  assert.equal(coverageRate({availabilityRate: 0.471}), '47.1%');

  // 这两条是缺陷本身：旧实现 `typeof rate==='number'?rate:0` 把两者都印成 0%。
  assert.equal(coverageRate({availabilityRate: null}), UNKNOWN);
  assert.equal(coverageRate({}), UNKNOWN);
  assert.notEqual(coverageRate({}), '0%', '缺字段不许印成 0%');
  // NaN 也不许变成「NaN%」。
  assert.equal(coverageRate({availabilityRate: Number.NaN}), UNKNOWN);

  assert.equal(coverageRateState(0), 'known');
  assert.equal(coverageRateState(null), 'explicit');
  assert.equal(coverageRateState(undefined), 'absent');
});

// ---------------------------------------------------------------- 2. 报告对比

test('通道计数：正常 / null / 缺字段，后两种都不许印「0 条通道」', () => {
  const normal = compareTotalsText({totals: {same: 1, changed: 1, onlyA: 1, onlyB: 0, statusChanged: 1, total: 4}});
  assert.match(normal, /相同 1/);
  assert.match(normal, /共 4 条通道/);

  const nullTotals = compareTotalsText({totals: null});
  assert.match(nullTotals, /后端明确说这次算不出来/);
  assert.match(nullTotals, /不等于「0 条通道」/);

  const missing = compareTotalsText({});
  assert.match(missing, /这一版接口没有给这个字段/);
  assert.match(missing, /不等于「0 条通道」/);

  assert.doesNotMatch(nullTotals + missing, /共 0 条通道/, '没拿到计数不许印成 0 条通道');

  // 半截 totals（只有 total）同样不能当计数用：0 会让「相同 0 · 变化 0」重新出现。
  assert.equal(compareTotalsState({total: 4}), 'absent');
  assert.equal(compareTotalsState(null), 'explicit');
  assert.equal(compareTotalsState(undefined), 'absent');
});

test('参与判定的变化：空数组是结论，null / 缺字段不是', () => {
  const quiet = compareRelevantText({scoringRelevant: []});
  assert.match(quiet, /判定输入没有变化/);
  assert.match(quiet, /不是你的改动/);

  const loud = compareRelevantText({scoringRelevant: ['system.board', 'cpu.cpuCapacity']});
  assert.match(loud, /参与判定的变化 2 条/);

  const nullValue = compareRelevantText({scoringRelevant: null});
  assert.match(nullValue, /后端明确说这次算不出来/);
  assert.match(nullValue, /不能读成「没有变化」/);

  const missing = compareRelevantText({});
  assert.match(missing, /这一版接口没有给这个字段/);
  assert.match(missing, /不能读成「没有变化」/);

  // 缺陷本身：旧实现把 null 与缺字段都渲染成「判定输入没有变化…不是你的改动」。
  assert.doesNotMatch(nullValue + missing, /判定输入没有变化/);
});

// ---------------------------------------------------------------- 3. 硬件一致性

test('漂移结论：unknown 是后端的结论，读不懂的词与缺字段都不是', () => {
  // 后端自己算出来的 unknown（comparable==0）：照它说，这句话是真的。
  assert.equal(driftVerdictState('unknown'), 'unknown');
  assert.match(driftUnknownHeadline(0), /没有任何一次采集读到核集/);
  assert.match(driftUnknownHeadline(0), /先把「采集能读到 cpuParts」解决/);

  // 新增的第六个词不许被读成 unknown——那会把「这里不认识」变成一句确定的坏消息。
  assert.equal(driftVerdictState('soc-moved'), 'unrecognized');
  const unrecognized = driftUnrecognizedHeadline('soc-moved');
  assert.match(unrecognized, /这里不认识/);
  assert.match(unrecognized, /soc-moved/);
  assert.doesNotMatch(unrecognized, /没有任何一次采集读到核集/);

  // 缺字段：本该有却没有。
  assert.equal(driftVerdictState(''), 'absent');
  assert.equal(driftVerdictState(undefined), 'absent');
  assert.match(driftMissingVerdictHeadline(), /不知道/);
  assert.doesNotMatch(driftMissingVerdictHeadline(), /没有任何一次采集读到核集/);

  // 四个已知词仍然是已知。
  for (const verdict of ['stable', 'changed', 'soc-conflict', 'single']) {
    assert.equal(driftVerdictState(verdict), 'known', verdict);
  }

  // 后端判 unknown、时间线里却有带指纹的采集：两边对不上，不许照抄「一次都没读到」。
  assert.match(driftUnknownHeadline(2), /两边对不上/);
  assert.doesNotMatch(driftUnknownHeadline(2), /先把「采集能读到 cpuParts」解决/);
});

// ---------------------------------------------------------------- 4. 对抗页趋势

test('趋势方向：读不懂的方向不许画成「打平」，也不许报 delta', () => {
  const up = trendComparison({direction: 'up', delta: 0.034});
  assert.equal(up.state, 'compared');
  assert.equal(up.text, '↑ +3.4 个百分点');

  const flat = trendComparison({direction: 'flat', delta: 0});
  assert.equal(flat.state, 'compared');
  assert.equal(flat.text, '→ 变化小于 0.1 个百分点');

  // 空字符串是后端明说的「没有可比的上一行」，原话。
  const none = trendComparison({direction: '', delta: null});
  assert.equal(none.state, 'none');
  assert.equal(none.text, '没有可比的上一轮');

  // 波0：规则换版不互比。空串自成一版——legacy 与 legacy 照比，legacy 与盖章不照比。
  const ruleSwap = trendComparison(
    {direction: '', delta: null, ruleVersion: 'g7-20261217'},
    {direction: '', delta: null, ruleVersion: ''});
  assert.equal(ruleSwap.state, 'none');
  assert.match(ruleSwap.text, /判定规则换版（旧版 → g7-20261217）/);
  const sameRule = trendComparison(
    {direction: 'up', delta: 0.01, ruleVersion: 'g7-20261217'},
    {direction: 'up', delta: 0.01, ruleVersion: 'g7-20261217'});
  assert.equal(sameRule.state, 'compared');

  // 读不懂的方向：旧实现 `trendArrows[direction] ?? '→'` 把它画成打平，还报具体 delta。
  const sideways = trendComparison({direction: 'sideways', delta: 0.2});
  assert.equal(sideways.state, 'unknown');
  assert.match(trendUnknownText(sideways), /后端返回「sideways」/);
  assert.equal(sideways.arrow, '');
  assert.equal(sideways.text, '');
  assert.doesNotMatch(trendUnknownText(sideways), /打平/);

  // 缺字段：本该有却没有。
  const missing = trendComparison({delta: 0.2});
  assert.equal(missing.state, 'unknown');
  assert.match(trendUnknownText(missing), /这一版接口没有给方向/);

  // 有方向没幅度：单独印箭头会被读成「+0」，所以整格按未知处理。
  const noDelta = trendComparison({direction: 'up', delta: null});
  assert.equal(noDelta.state, 'unknown');
  assert.match(trendUnknownText(noDelta), /没有幅度/);

  // 幅度文案本身：0 附近说「小于 0.1 个百分点」，不印「↑ +0」。
  assert.equal(trendDeltaText(0.0004), '变化小于 0.1 个百分点');
  assert.equal(trendDeltaText(-0.034), '-3.4 个百分点');
});

// ---------------------------------------------------------------- 5. 对抗页导出

test('导出的「伪装报告数」：缺字段不许印 0', () => {
  assert.equal(disguisedReportsText(0), '0');
  assert.equal(disguisedReportsText(3), '3');
  assert.equal(disguisedReportsText(null), UNKNOWN);
  assert.equal(disguisedReportsText(undefined), UNKNOWN);
  assert.notEqual(disguisedReportsText(undefined), '0', '缺字段不许印成 0 份伪装报告');

  // 没有未知时不多嘴；有未知时在纸面上解释那个「未知」。
  assert.equal(disguisedReportsCaveat([{disguisedReports: 1}, {disguisedReports: 0}]), '');
  assert.match(disguisedReportsCaveat([{disguisedReports: 1}, {}]), /1 台是未知/);
  assert.match(disguisedReportsCaveat([{disguisedReports: null}]), /不是 0/);
});

// ---------------------------------------------------------------- 6. 顺手收掉的两处

test('表本身没拿到 ≠ 表是空的（差异表 / 通道表 / 抽样信息）', () => {
  assert.equal(compareDiffState([]), 'known');
  assert.equal(compareDiffState(null), 'explicit');
  assert.equal(compareDiffState(undefined), 'absent');
  assert.match(compareDiffUnknownText('absent'), /不能读成「没有差异」/);
  assert.doesNotMatch(compareDiffUnknownText('absent'), /没有任何通道差异/);

  assert.equal(coverageGroupsState([]), 'known');
  assert.equal(coverageGroupsState(null), 'explicit');
  assert.equal(coverageGroupsState(undefined), 'absent');
  assert.match(coverageGroupsUnknownText('explicit'), /不能读成「没有任何通道数据」/);
  assert.doesNotMatch(coverageGroupsUnknownText('explicit'), /这份抽样里没有任何通道数据/);

  // 抽样信息：缺它时旧实现印「抽样 0 份报告、0 个机型」——一句「库里是空的」。
  const sampled = {reports: 51, models: 12, fieldSets: [25, 28, 29]};
  assert.match(coverageSampleText({sampled}), /抽样 51 份报告/);
  assert.match(coverageSampleText({sampled: null}), /后端明确说这次算不出来/);
  assert.match(coverageSampleText({}), /这一版接口没有给这个字段/);
  assert.doesNotMatch(coverageSampleText({}) + coverageSampleText({sampled: null}), /抽样 0 份报告/);
  // 半截 sampled（只有 reports）同样不能当统计结果印。
  assert.equal(coverageSampleState({reports: 51}), 'absent');
});
