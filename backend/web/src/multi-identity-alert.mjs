/**
 * G10 · 同资产身份分裂告警：判词只有这一份。
 *
 * S 板资产行早就印着「身份 41」，但没有任何一行说这意味着什么——41 个身份 /
 * 1 套核集本身就是结论（一块主板在演多个角色），可它以前要靠读表的人自己算。
 *
 * 判据刻意只有两条轴：
 *   - 身份数 > 1：这台资产报出过多种声明身份；
 *   - 核集数 === 1：而实测核集只有一套。
 * 两条同时成立才是「多身份同器件」：同一块主板换了脸。核集多于一条是另一回事
 * （换机器、核集截断或读错），那种情况印告警会把两种故事混成一种。
 *
 * 判词是渲染层的事，不动通道口径（CLOSURE-BLUEPRINT G10）：后端照旧给
 * identities / coreSets 两个数组，读法归这里。抽成 .mjs 是因为 web 测试
 * 直接 import 它（adversary-blind-set 那套做法），tsx 里的判词改不改都钉得住。
 */

/**
 * @param {{identities: string[], coreSets: string[]}} asset
 * @returns {string|null} 告警判词；不成立返回 null。
 */
// 波3 红队边界的另一半（G10 的告警盲区）：多身份但核集一套都没读到。
// 主告警的两条轴是「身份>1 且核集===1」——核集全空时第二条轴不成立，告警沉默；
// 沉默不等于没嫌疑，等于没有证据。这一条把盲区本身说出来，而不是装看不见。
export function noCoreEvidenceNote(asset) {
  const identities = asset?.identities?.length ?? 0;
  const coreSets = asset?.coreSets?.length ?? 0;
  if (identities > 1 && coreSets === 0) {
    return '无核集证据：' + identities + ' 个声明身份共用这台资产，却一套实测核集都没读到——'
      + '主告警的两条轴在这里是盲的（核集轴不成立），不是没嫌疑，是没有证据。';
  }
  return null;
}

export function multiIdentityAlert(asset) {
  if (!asset) return null;
  const identities = asset.identities ?? [];
  const coreSets = asset.coreSets ?? [];
  if (identities.length > 1 && coreSets.length === 1) {
    return '多身份同器件：' + identities.length + ' 个声明身份共用同一套实测核集'
      + '——一块主板在演多个角色，不是多台机器（台账 R-001 形状）。';
  }
  return null;
}