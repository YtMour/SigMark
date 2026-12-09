// 盲测集口径文案：这几句话只能由后端的状态字段决定，不许在组件里写死。
//
// ## 为什么单独成文件
//
// 同一句「已剔除盲测集」在同一个页面出现三处：指标卡的 hint、Markdown 导出的表头、
// 以及页头那句「盲测集只打分、不计入平均」。写死在组件里时，后端改口之后必然漏改其中
// 一两处，而漏掉的那一处就是一句**当时已经为假**的话。
//
// 上一轮就是这个形状：后端已经发得出 `blindSetStatus: "unavailable"`（清单读失败，
// 保留样本被算进了计数与平均 S，note 也改口了），控制台还在两处硬编码
// 「（已剔除盲测集）」——见缺陷总账「数据误导专项审计 · 路二」。
// 收敛到这一个小模块之后，屏幕上说什么由这里 + 它的测试决定。
//
// 用 .mjs 而不是 .tsx 的两个理由：`node --test` 能直接 import（先例：observation.mjs），
// 不必为一个纯文本函数把整页打包一遍；类型由旁边的 .d.mts 提供，tsx 侧照常受 tsc 约束。
//
// ## 三条纪律
//
//  1. `unavailable` 必须改口：这一版的平均 S **包含**保留样本，不能与前几轮对比。
//     「读失败」不许显示成「正常没有」——这是缺陷总账里 2026-12 错误吞噬审计的那一条。
//  2. 字段缺失（旧后端）保持原话。拿不到这个字段说明服务端还没上这一版，不是
//     「清单没读到」；凭空吓人会让升级前每一次本来正常的看板都变得可疑。
//  3. 未识别的取值（既不是 excluded 也不是 unavailable）同样保持原话——理由和第 2 条是
//     同一个的镜像：真·读失败由后端明说 `unavailable`，我们不替它猜原因。
//     编一句「未读到」和硬编码「已剔除」一样是假话，只是方向相反。
//     取值只有两个来源：adversary_survivability.go 的
//     surviveBlindSetExcluded / surviveBlindSetUnavailable。
//
// 这条分支不是「宁可漏报」：后端已经把「读到了没有」做成了独立字段（surviveBlindSet
// 把清单内容与读取错误绑成同一个值），所以只要真读失败，走的必然是 unavailable 那一支。

export const BLIND_SET_EXCLUDED = 'excluded';
export const BLIND_SET_UNAVAILABLE = 'unavailable';

// blindSetClaim 是「平均 S」旁边那句口径。
//
// 三处共用：指标卡的 hint、Markdown 里的「平均 S（…）」、以及任何需要复述它的地方。
export function blindSetClaim(status) {
  if (status === BLIND_SET_UNAVAILABLE)
    // 原话照抄后端读失败时的口径（adversary_survivability_aggregate.go 的 note）：
    // 「包含保留样本」与「不可与前几轮对比」必须同时出现——
    // 只说前者会让人以为样本变多了，只说后者会让人以为只是结论保守了。
    return '盲测集未读到：这里的平均 S 包含保留样本，不可与前几轮对比';
  return '已剔除盲测集';
}

// blindSetWarning 只回答「要不要按未读到来说话」，给需要额外强调/配色的地方用。
export function blindSetWarning(status) {
  return status === BLIND_SET_UNAVAILABLE;
}

// blindSetCountHint 是「盲测集」那张计数卡的注解。
//
// 为什么需要它：读失败时剔除清单是空的 → blindSetAssets 恒为 0，与「真的没有保留样本」
// 一模一样（后端测试 TestSurvivabilityBlindSetReadFailureIsMarkedNotSilent 里那条「假零」）。
// 所以卡片的值显示成「—」（未知），这一句负责解释那个「—」：
// 不是「没有保留样本」，是「不知道哪些设备是」。
export function blindSetCountHint(status) {
  if (status === BLIND_SET_UNAVAILABLE)
    return '未读到清单：不知道哪些设备是保留样本';
  return '只打分，不调参';
}

// blindSetScopeRule 是页头说明与导出表头里那句「盲测集怎么参与统计」。
//
// 与 blindSetClaim 分开，是因为两处说的是不同的东西：claim 管的是「这个数字能不能用」，
// scope 管的是「纪律是什么」。但它们必须**同一个状态出同一口气**——
// 一边写「已剔除」、另一边写「计入行数但不计入平均」，读失败时这两句就一起变成假话。
export function blindSetScopeRule(status) {
  if (status === BLIND_SET_UNAVAILABLE)
    return '盲测集清单这次没读到：这一版的报告计数与平均 S 把保留样本也算了进去——不能与前几轮对比，也不能拿它给规则打分。';
  return '盲测集计入行数但不计入平均——那是用来打分的，不是用来调规则的。';
}

// unreadableSentence 是「读不懂的报告」那句。
//
// 「读不懂」与「没有采集」是两件事：前者是我们看过但没看懂，样本比看到的少；
// 后者是我们根本不知道有它。把前者说成 0，或者干脆不说，都会让平均 S 的分母
// 看起来刚好合适——那是这份看板最不应该发生的事。
export function unreadableSentence(count) {
  const n = Number(count);
  if (!Number.isFinite(n) || n <= 0) return '';
  return '另有 ' + n + ' 份读不懂——不是没采集，是我们没读懂';
}