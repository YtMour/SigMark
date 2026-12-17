import {useState} from 'react';
import {invalidateApi,useApi} from './api-cache';
import {errorMessage,request,RequestError} from './console-api';
import {EmptyState,MetricCards,PageHead} from './workspace-ui';
import {AccuracyPanel,HonestBaselinePanel} from './honest-baseline';
import {RomArtifactPanel} from './rom-artifact-panel';
// 盲测集口径的三句话全部来自后端的状态字段，不在这里硬编码：
// 后端读不到清单时会把保留样本算进平均 S 并改口，前端若还印着「已剔除」，
// 那就是一句在有错的那一版里已经为假的话（缺陷总账「路二」）。
import {blindSetClaim,blindSetCountHint,blindSetScopeRule,blindSetWarning,unreadableSentence}
  from './adversary-blind-set.mjs';
// 趋势方向与导出表格里的「伪装报告数」也走同一套三态口径（unknown-states.mjs）：
// 读不懂的方向不许画成「打平」，缺字段的计数不许印成 0。
import {
  disguisedReportsCaveat,
  disguisedReportsText,
  trendComparison,
  trendDeltaText,
  trendUnknownText,
} from './unknown-states.mjs';
// G10 同资产身份分裂告警：判词只有一份，表、一页纸、markdown 导出共用。
import {multiIdentityAlert,noCoreEvidenceNote} from './multi-identity-alert.mjs';

// 对抗攻防页：红蓝双向攻坚共用的一块记分板。
//
// 为什么要有这一页：
//   检测器（蓝）和自定义系统（红）轮流改的时候，最容易发生的退化是「各说各话」——
//   蓝方说「我加了三条通道」，红方说「我改了十处属性」，但没人能回答那个唯一重要的问题：
//   这一轮伪装之后，还剩几条独立通道在说同一个谎？
//   答案就是 S（身份存活率）= 一致 / (一致 + 冲突)。
//
// 三个刻意的取舍：
//   1. 通道按「真相层」分组显示（内核 / 构建产物 / 驱动 / TEE）。同样的 S，代价完全不同：
//      伪造内核通道要做自定义内核，伪造属性只是改几行 —— 这个差别比 S 本身更有用。
//   2. 未读与无参照的通道不进分母，单列为「缺口」。把它们算成一致，S 会虚高，
//      红方从此不用干活，而看板还会一直是绿的。
//   3. 盲测集照常显示但标出来，并明确说明它不进平均。纪律要写在页面上，
//      否则下一次改规则的人会顺手拿它调参。

type Channel = {key:string;label:string;layer:string;state:string;detail?:string};
type Report = {
  status:string;reason?:string;model?:string;device?:string;socDeclared?:string;
  coreSet?:string;channels:Channel[];survivability:number|null;evaluated:number;
  agree:number;conflicts:number;gaps?:string[];
};
type Asset = {
  assetId:string;reports:number;identities:string[];coreSets:string[];lastCapturedAt?:string;
  latest:Report;blindSet:boolean;verdictText:string;
  // 这三项是后端按历史折叠出来的：只看 latest 会被「换回清白身份」骗过去，
  // 而那恰好是伪装实验台最常做的动作，所以导出时必须带上。
  disguisedReports?:number;worstSurvivability?:number|null;meanSurvivability?:number|null;
};
type Fleet = {
  version:string;reports:number;assets:number;disguised:number;consistent:number;
  insufficient:number;blindSetAssets:number;averageSurvivability:number|null;
  // 盲测集到底读到了没有：excluded（读到了、已剔除）/ unavailable（没读到，
  // 这一版的计数与平均把保留样本也算了进去）。**缺字段＝旧后端**，那一版读得到，
  // 所以文案退回原话——这不是「静默降级」，是同一个字段以前不存在。
  blindSetStatus?:string;
  // 读不懂、没能进这张表的报告数。它与「没有这份报告」不是一件事：
  // 前者我们看过没看懂，后者我们不知道有它。
  unreadableReports?:number;
  weakestChannel?:string;gaps:string[];note:string;
};
type Move = {
  seq:number;ref:string;side:string;change:string;channelSeen?:string;
  survivabilityBefore:number|null;survivabilityAfter:number|null;nextMove?:string;
  note?:string;createdAt:string;
};
type BlindEntry = {label:string;kind:string;note?:string;createdAt?:string};
// 趋势点：一天一行。direction 与 delta 由后端算好——同一件事只该有一份实现，
// 否则前端判一套、后端判一套，早晚出现「箭头朝上、delta 为负」这种没人敢贴进群里的表。
type TrendPoint = {
  day:string;reports:number;disguised:number;averageSurvivability:number|null;
  weakestChannel?:string;direction:string;delta:number|null;
  // §1738：这一刻盲测集清单读没读到。缺字段=这一列存在之前的行（总体没换过）。
  blindSetStatus?:string;
};

const layerNames:Record<string,string>={declared:'声明层',kernel:'内核层','build-artifact':'构建产物','vendor-blob':'驱动层',tee:'TEE','device-hal':'器件层',time:'时序层',firmware:'固件层'};
const stateNames:Record<string,string>={agree:'一致',conflict:'冲突',unread:'未读到','no-reference':'无参照',missing:'还没做','pending-retest':'待复测'};

/**
 * 一台机器的「一页纸」：把「这台机器一共演过多少个角色」印出来，给不打开控制台的人看。
 *
 * 为什么值得单独一个导出：S 看板是横向对比（哪台最惨），而拿给人看的材料需要纵向完整
 * （这一台到底干了什么）。两者用同一份数据，但读取顺序相反，硬塞在一张表里两边都读不顺。
 *
 * 刻意写进去的三件事：
 *   1. 身份与核集的对照 —— 41 个身份 / 1 套核集，本身就是结论，不需要再解释；
 *   2. 每条通道的状态与真相层 —— 读的人要能判断「这条证据有多硬」；
 *   3. 未参与判定的通道单独一节 —— 不写就等于把「没验」说成「验过了」。
 */
function assetOnePager(asset: Asset): string {
  const latest = asset.latest;
  const lines: string[] = [];
  lines.push('# SigMark · 一台机器的一页纸');
  lines.push('');
  lines.push('- 资产：`' + asset.assetId + '`' + (asset.blindSet ? '（盲测集：只打分，不调参）' : ''));
  lines.push('- 报告数：' + asset.reports + '；最近采集：' + (asset.lastCapturedAt || '未知'));
  lines.push('- 声明身份：**' + asset.identities.length + '** 个；实测核集：**' + asset.coreSets.length + '** 套');
  const identityAlert = multiIdentityAlert(asset);
  if (identityAlert) lines.push('- ⚠ **' + identityAlert + '**');
  const noCore = noCoreEvidenceNote(asset);
  if (noCore) lines.push('- ⚠ **' + noCore + '**');
  lines.push('- 身份存活率 S：最近 ' + percent(latest.survivability)
    + '，最差 ' + percent(asset.worstSurvivability) + '，均值 ' + percent(asset.meanSurvivability));
  lines.push('- 判定：' + asset.verdictText);
  const pending = latest.channels.filter(channel => channel.state === 'pending-retest');
  if (pending.length) {
    lines.push('- ⏳ **待复测**：' + pending.map(channel => channel.label).join('、')
      + ' —— 单样本不出结论，样本数写在通道明细里；这一行不背结论。');
  }
  lines.push('');
  lines.push('## 它演过哪些身份');
  lines.push('');
  if (asset.identities.length) {
    for (const identity of asset.identities) lines.push('- ' + identity);
  } else {
    lines.push('- （没有记录到声明身份）');
  }
  lines.push('');
  lines.push('## 实测核集');
  lines.push('');
  for (const coreSet of asset.coreSets.length ? asset.coreSets : ['未读到']) lines.push('- `' + coreSet + '`');
  lines.push('');
  lines.push('## 通道明细（最近一次采集）');
  lines.push('');
  lines.push('| 通道 | 真相层 | 状态 | 说明 |');
  lines.push('| --- | --- | --- | --- |');
  for (const channel of latest.channels) {
    lines.push('| ' + channel.label + ' | ' + (layerNames[channel.layer] ?? channel.layer)
      + ' | ' + (stateNames[channel.state] ?? channel.state) + ' | ' + (channel.detail ?? '') + ' |');
  }
  const gaps = latest.channels.filter(channel => channel.state === 'unread' || channel.state === 'missing');
  lines.push('');
  lines.push('## 还没参与判定的通道');
  lines.push('');
  if (gaps.length) {
    lines.push('这些通道**没有**进入 S 的分母，所以上面的 S 比它看起来要弱：');
    lines.push('');
    for (const channel of gaps) {
      lines.push('- ' + channel.label + '：' + (stateNames[channel.state] ?? channel.state)
        + (channel.detail ? '（' + channel.detail + '）' : ''));
    }
  } else {
    lines.push('- 无：所有通道都参与了判定。');
  }
  lines.push('');
  lines.push('---');
  lines.push('');
  lines.push('口径：S = 一致通道 /（一致 + 冲突）。未读与无参照的通道不进分母，单列为缺口。'
    + '「自述」与「结论」分开写 —— 设备自述的值写在说明里，不作为证据。');
  return lines.join('\n');
}

function percent(value:number|null|undefined){
  if(value===null||value===undefined)return '—';
  return (value*100).toFixed(0)+'%';
}

function tone(state:string){
  if(state==='conflict')return 'error';
  if(state==='agree')return 'available';
  return '';
}

// 「比上一轮」的配色。变好不等于安全、变差也不等于失守，所以只用箭头和颜色提示方向，
// 不在这列下结论——结论留给下面那句人话总结，那里才有上下文。
// 箭头本身（↑ / ↓ / →）由 unknown-states.mjs 的 trendComparison 给：方向词与箭头必须
// 由同一处解释，否则「读不懂的词」会在这里被一个回退箭头悄悄画成「打平」。
function trendTone(direction:string){
  if(direction==='down')return 'error';
  if(direction==='up')return 'available';
  return '';
}

// 方向那一格。三种状态分开渲染：
//   compared —— 后端给了方向与幅度，照原话（箭头 + 百分点）；
//   none     —— 后端明说「没有可比的上一行」（空字符串），原话；
//   unknown  —— 方向读不懂 / 缺字段 / 有方向没幅度。以前这一格是一张箭头表加一个
//               回退到「→」的默认值：任何读不懂的方向都被画成「打平」，
//               同一行还报一个具体 delta，读起来就是「红蓝都没推进」。
function trendCell(point:TrendPoint, previous?:TrendPoint){
  const comparison=trendComparison(point,previous);
  if(comparison.state==='compared')
    return <span className={'tag '+trendTone(point.direction)} data-trend-state="compared">{comparison.text}</span>;
  if(comparison.state==='none')
    return <span className="muted" data-trend-state="none">{comparison.text}</span>;
  return <span className="muted" data-trend-state="unknown">{trendUnknownText(comparison)}</span>;
}

// 「这一轮比上一轮」的人话总结。只讲紧邻的两天：跨过没数据的空档去跟更早的日子比，
// 会把三天前说成上一轮，而那句话会被当成本轮改动的效果读走。
//
// 导出成纯函数是为了能被测试直接喂三种 payload：这句话和表格那一格必须同口径，
// 一句说「打平」、另一格说「未知」就是同一屏两句话互相打脸（缺陷总账「路三」的形状）。
export function trendSentence(points:TrendPoint[]){
  const latest=points[points.length-1];
  if(!latest)return '';
  if(latest.averageSurvivability==null)
    return '这一轮（'+latest.day+'）没有可判定的通道，算不出平均 S，既不算进步也不算退步。';
  const to=percent(latest.averageSurvivability);
  // §1738：盲测集清单没读到的那一天，平均 S 把保留样本也算了进去——数字换一个总体。
  // 这句必须排在方向判断之前：不排的话「不可比」会掉进「打平」或「不能算变好变差」
  // 两支里，各自说着错的原因。
  if(latest.blindSetStatus==='unavailable')
    return '这一轮（'+latest.day+'）盲测集清单没读到：平均 S 把保留样本也算了进去，数字本身带偏——既不算进步也不算退步，跟上一轮也不可比。';
  if(points.length===1)
    return '这是第一个快照（'+latest.day+'），还没有「上一轮」可比：再攒一天，这句话才有内容。';
  const previous=points[points.length-2];
  const from=percent(previous.averageSurvivability);
  if(previous.blindSetStatus==='unavailable')
    return '上一轮（'+previous.day+'）盲测集清单没读到（那天的平均 S 含保留样本），所以这一轮的 '+to+' 不能算变好还是变差。';
  const comparison=trendComparison(latest,previous);
  if(comparison.state==='none')
    return '上一轮（'+previous.day+'）算不出平均 S，所以这一轮的 '+to+' 不能算变好还是变差。';
  if(comparison.state==='unknown')
    // 读不懂的方向以前会掉到最后那句「打平」上：等于替这一天宣布「红蓝两边谁也没推进一步」。
    return '这一轮（'+latest.day+'）比上一轮（'+previous.day+'）的方向读不出来（'+comparison.reason
      +'）：既不报进步也不报退步，先核对接口版本。';
  if(latest.direction==='up')
    return '这一轮（'+latest.day+'）比上一轮（'+previous.day+'）好：平均 S 从 '+from+' 升到 '+to+'，'+trendDeltaText(latest.delta)+'。';
  if(latest.direction==='down')
    return '这一轮（'+latest.day+'）比上一轮（'+previous.day+'）差：平均 S 从 '+from+' 掉到 '+to+'，'+trendDeltaText(latest.delta)+'，有通道被打通了。';
  return '这一轮（'+latest.day+'）和上一轮（'+previous.day+'）打平：平均 S 都是 '+to+'，红蓝两边这一轮谁也没推进一步。';
}

// 时代边界：相邻两天的报告数掉一半以上 = 语料被裁过一次（12-08 的 65→4 就是现场）。
//
// 为什么要有这一块：裁剪前后「报告数」与「平均 S」的分母不是一个量级——裁剪前
// 51 份报告里大半是旧红队语料，裁剪后只剩活体。没有这句注记，趋势会被读成
// 「S 从 88% 掉到 40%，机器变差了」，而实际发生的是语料换了一个时代。
// 方向列已经按 ruleVersion 抑制了规则换版（§1738），时代边界是同一族纪律的
// 语料版：数字变了，先问分母变没变。
export function trendEraNotes(points:TrendPoint[]):string[]{
  const notes:string[]=[];
  for(let index=1;index<points.length;index++){
    const previous=points[index-1].reports;
    const current=points[index].reports;
    if(previous>0&&current>0&&current<previous/2){
      notes.push(points[index].day+'：报告数 '+previous+'→'+current+'（裁掉一半以上）——语料换了一个时代，边界两侧的趋势条不可直接比。');
    }
  }
  return notes;
}

const LEDGER='/api/admin/adversary';

// 文件名与文件内日期都用本地时区：晚上八点以后 toISOString 已经是 UTC 的第二天，
// 导出的名字会跟人当天看到的日期差一天，对不上就没人敢贴进群里。
function dateStamp(){
  const now=new Date();
  const pad=(value:number)=>String(value).padStart(2,'0');
  return now.getFullYear()+'-'+pad(now.getMonth()+1)+'-'+pad(now.getDate());
}

function saveText(text:string,filename:string,mime:string){
  const blob=new Blob([text],{type:mime+';charset=utf-8'});
  const url=URL.createObjectURL(blob);
  const link=document.createElement('a');
  link.href=url;
  link.download=filename;
  // 先挂进文档再点：游离节点的 click 在部分浏览器里不触发下载。
  document.body.appendChild(link);
  link.click();
  link.remove();
  // 立刻 revoke 可能赶在浏览器读完流之前，留一段时间再回收。
  setTimeout(()=>URL.revokeObjectURL(url),1500);
}

// 表格单元格里的竖线会把 Markdown 表格拆列，而资产号这类文本来自数据，不受我们控制。
function cell(value:string){
  return value.replace(/\|/g,'\\|');
}

// 导出的原因：导出文件里的这两句话和屏幕上的是同一句话（指标卡、表头各一处），
// 所以它也要能被测试直接喂三种 payload 断言，而不是只靠人读源码比对。
export function survivabilityMarkdown(fleet:Fleet|null,assets:Asset[]){
  const lines=[
    '# SigMark · S 看板（'+dateStamp()+'）',
    '',
    // 口径写在文件最上面：这份表会被贴进群聊、贴进 issue，
    // 一个没有口径的百分比，第二天就会被当成另一件事的论据。
    //
    // 这一句也必须跟着 blindSetStatus 走：清单没读到的那一版里「已剔除」是假话，
    // 而导出的文件比屏幕更容易被当成「存档证据」引走。
    '口径：S = 一致 /（一致 + 冲突）。未读与无参照的通道不进分母，单列为缺口；'
      +blindSetScopeRule(fleet?.blindSetStatus),
    '',
  ];
  if(fleet){
    // 读失败时剔除清单是空的 → blindSetAssets 恒为 0；那个 0 与「真的没有保留样本」
    // 同形，所以导出里也写「—」，把「不知道」留在纸面上。
    const blindUnknown=blindSetWarning(fleet.blindSetStatus);
    lines.push('## 全库存活率','',
      '- 数据版本：'+(fleet.version||'—'),
      '- 报告 / 资产：'+fleet.reports+' / '+fleet.assets,
      '- 伪装未守住 / 自洽 / 无法判定：'+fleet.disguised+' / '+fleet.consistent+' / '+fleet.insufficient,
      // 「已剔除盲测集」这五个字现在来自 blindSetClaim：读失败时它会变成
      // 「包含保留样本、不可与前几轮对比」，而不再是一句当时已经为假的断言。
      '- 平均 S（'+blindSetClaim(fleet.blindSetStatus)+'）：'+percent(fleet.averageSurvivability),
      '- 盲测集资产：'+(blindUnknown?'—':String(fleet.blindSetAssets))
        +(blindUnknown?'（'+blindSetCountHint(fleet.blindSetStatus)+'）':''));
    if(fleet.weakestChannel)lines.push('- 最弱通道：'+fleet.weakestChannel);
    if(fleet.gaps.length)lines.push('- 通道缺口：'+fleet.gaps.join('、'));
    // 读不懂的报告单独一行：它们没进任何分母，而「没读懂」不能只留在服务端日志里。
    const unreadable=unreadableSentence(fleet.unreadableReports);
    if(unreadable)lines.push('- '+unreadable);
    if(fleet.note)lines.push('- 服务端口径说明：'+fleet.note);
    lines.push('');
  }
  lines.push('## 按机器看存活率','',
    '| 资产 | 报告 | 伪装报告数 | 身份数 | 核集数 | 最近S | 最差S | 均值S |',
    '| --- | --- | --- | --- | --- | --- | --- | --- |');
  // 最差 S / 均值 S 取后端折叠的历史值：只看最近一份，会被「换回清白身份」骗过去。
  for(const asset of assets)lines.push('| '+[
    cell(asset.assetId)+(asset.blindSet?'（盲测集）':''),
    String(asset.reports),
    // 缺字段不再印 0：0 是「这台机器一份伪装报告都没有」这个确定结论，
    // 而缺字段只是「这一版没给这个数」。同一行的最差/均值 S 缺字段时已经印「—」。
    disguisedReportsText(asset.disguisedReports),
    String(asset.identities.length) + (multiIdentityAlert(asset) ? ' ⚠' : ''),
    String(asset.coreSets.length),
    percent(asset.latest.survivability),
    percent(asset.worstSurvivability),
    percent(asset.meanSurvivability),
  ].join(' | ')+' |');
  if(!assets.length)lines.push('| （暂无） | — | — | — | — | — | — | — |');
  // 表里的「未知」要在纸面上有解释：导出文件比屏幕更容易被当成存档证据引走。
  const caveat=disguisedReportsCaveat(assets);
  if(caveat)lines.push('','- '+caveat);
  return lines.join('\n')+'\n';
}

// 字段一律加引号、内部引号翻倍：台账里的「改了什么」常年带逗号、引号和换行，
// 不转义的结果是 Excel 里整行错位，而错位的表通常没人发现，直到有人按列做统计。
function csvCell(value:string|number|null|undefined){
  if(value===null||value===undefined)return '""';
  return '"'+String(value).replace(/"/g,'""')+'"';
}

function movesCsv(moves:Move[]){
  // side 与两个 S 都导原值（red/blue、0–1 浮点），不做「红/60%」的界面化：
  // 这份表是拿去排序、求均值、画曲线的，"60%" 在 Excel 里连大小都比不了。
  // 未填写的 S 输出空单元格而不是 0，否则「没测」会被算成「一路归零」。
  const rows=[['ref','side','change','channelSeen','survivabilityBefore','survivabilityAfter','nextMove','createdAt'].map(csvCell).join(',')];
  for(const move of moves)rows.push([
    move.ref,move.side,move.change,move.channelSeen??'',
    move.survivabilityBefore??'',move.survivabilityAfter??'',
    move.nextMove??'',move.createdAt,
  ].map(csvCell).join(','));
  // 带 BOM：Windows 上双击打开 UTF-8 CSV 会按本地代码页解码，中文台账直接变乱码。
  return '\ufeff'+rows.join('\r\n')+'\r\n';
}

// 全库指标卡。抽成独立组件（而不是留在页面里）是为了能对着三种 payload 渲染它：
// 「平均 S 旁边那句」到底说什么，只有渲染结果能证明，读源码证不了它没被覆盖。
export function FleetMetrics({fleet}:{fleet:Fleet|null}){
  // 没有 fleet（还没取到数）时不给口径：连数字都没有，先别替后端承诺它剔除了什么。
  const claim=fleet?blindSetClaim(fleet.blindSetStatus):undefined;
  // 读失败时「盲测集资产数」不可知：显示 0 就等于把「不知道」读成「没有」。
  const blindUnknown=blindSetWarning(fleet?.blindSetStatus);
  const unreadable=unreadableSentence(fleet?.unreadableReports);
  return <>
    <MetricCards label="全库存活率" items={[
      {label:'报告',value:fleet?.reports},
      {label:'资产',value:fleet?.assets},
      {label:'伪装未守住',value:fleet?.disguised,hint:'至少一条通道与声明冲突'},
      {label:'自洽',value:fleet?.consistent,hint:'所有可判定通道一致（≠ 是真的）'},
      {label:'无法判定',value:fleet?.insufficient,hint:'读数为空或 SoC 未登记'},
      // 这句以前硬编码成「已剔除盲测集」：清单读失败时它是假话，而现在由状态字段决定。
      {label:'平均 S',value:fleet?.averageSurvivability==null?undefined:Math.round(fleet.averageSurvivability*100),hint:claim},
      // 盲测集计数同样不能乱说：读失败时后端给的是 0（清单是空的），
      // 与「真的没有保留样本」同形。这里把它显示成「未知」而不是 0。
      {label:'盲测集',value:blindUnknown?undefined:fleet?.blindSetAssets,hint:fleet?blindSetCountHint(fleet.blindSetStatus):undefined},
    ]}/>
    {unreadable&&<p className="muted">{unreadable}</p>}
  </>;
}

// 页头那句口径。导出成纯函数是为了能被测试按三种 payload 断言——
// 「指标卡说一套、页头说另一套」正是缺陷总账「路三」记的形状（同一屏两句话互相打脸），
// 而页头这句是静态字符串时，读失败的那一版就会和卡片对不上。
export function adversaryPageDescription(fleet:Fleet|null){
  return 'S = 一致通道 /（一致 + 冲突）。未读与无参照不进分母，单列为缺口；'
    +blindSetScopeRule(fleet?.blindSetStatus);
}

export function AdversaryPage(){
  // 三个接口分三个 useApi：缓存、失败态、并发合并都由共享层负责，
  // 页面只管把三份数据拼成一个结论，不再自己写一遍 loading + error + 429 退避。
  const survive=useApi<{fleet:Fleet;assets:Asset[]}>('/api/admin/adversary/survivability');
  const ledger=useApi<{items:Move[]}>('/api/admin/adversary/moves?limit=30');
  const blindSet=useApi<{items:BlindEntry[]}>('/api/admin/adversary/blind-set');
  // 趋势单独一个 useApi：历史是「顺手记下来的账」，它的失败不该把当前快照一起拖进空白。
  const history=useApi<{items:TrendPoint[]}>('/api/admin/adversary/history?days=30');
  const fleet=survive.data?.fleet??null;
  const assets=survive.data?.assets??[];
  const moves=ledger.data?.items??[];
  const blind=blindSet.data?.items??[];
  const trend=history.data?.items??[];
  // 四份数据在页面上是一个结论：任一份失败都要说出来，不能只报第一份的错。
  const error=survive.error||ledger.error||blindSet.error||history.error;
  const loading=survive.loading||ledger.loading||blindSet.loading||history.loading;

  const refreshAll=()=>{survive.refresh();ledger.refresh();blindSet.refresh();history.refresh();};
  // 先失效再刷新：失效让还在飞的旧响应失去写缓存的资格，
  // 刷新让自己立刻看到新行。少任何一步，刚记的一笔要么看不见，要么过一会儿又被旧缓存盖回去。
  const invalidateAndRefresh=async()=>{invalidateApi(LEDGER);refreshAll();};

  return <div className="workspace adversary-workspace">
    <PageHead section="adversary"
      title="这一轮伪装，还剩几条通道在说同一个谎"
      // 页头这句也要跟着状态走：清单没读到的那一版里，「盲测集计入行数但不计入平均」
      // 与指标卡上的「已剔除」是同一句假话的两个说法。
      description={adversaryPageDescription(fleet)}>
      <button type="button" className="secondary" disabled={loading}
        onClick={()=>saveText(survivabilityMarkdown(fleet,assets),'SigMark-S看板-'+dateStamp()+'.md','text/markdown')}>导出 S 看板（Markdown）</button>
      <button type="button" className="secondary" disabled={loading}
        onClick={()=>saveText(movesCsv(moves),'SigMark-对抗台账-'+dateStamp()+'.csv','text/csv')}>导出台账（CSV）</button>
    </PageHead>
    <FleetMetrics fleet={fleet}/>
    {fleet?.weakestChannel&&<p className="muted">最弱通道：<strong>{fleet.weakestChannel}</strong>。红方看这个知道往哪打，蓝方看这个知道哪里薄。</p>}
    {fleet?.gaps?.length?<p className="muted">通道缺口：{fleet.gaps.map(gap=><span key={gap} className="tag warn">{gap}</span>)}</p>:null}
    {error&&<p className="tag warn" role="alert">{error}</p>}

    {/* 诚实基准是 S 看板的**分母**：S 只说「一台机器自己前后一致吗」，
        说不了「诚实机器会不会被判成可疑」。没有那一栏，误报率算不出来。 */}
    <HonestBaselinePanel/>

    {/* 判准程度：伪装有没有抓到、诚实有没有放过。两块合起来才是准确率的样子。 */}
    <AccuracyPanel/>

    {/* G6 边界：产物声明是分显的（real 进计数，forge 在闸门外排队）。
        没有这一块时 withArtifact=0 读起来像没人用过这条通道，
        实际可能是一堆 forge 声明在排队——残余自己说话。 */}
    <RomArtifactPanel/>

    <section className="panel" aria-labelledby="survive-table">
      <div className="pane-title"><h2 id="survive-table">按机器看存活率</h2>
        <div className="actions">{loading&&<span className="tag">读取中…</span>}
          <button className="secondary" onClick={()=>refreshAll()} disabled={loading}>刷新</button></div></div>
      {assets.length?<div className="table-wrap"><table>
        {/* 通道列给显式宽度：这张表是 table-layout:fixed，列宽只认表头——
            不给宽度的时候七列均分，徽章容器被挤到 175px，八枚徽章排成一柱。 */}
        <thead><tr><th>资产</th><th>报告</th><th>身份</th><th>核集</th><th>S</th><th>结论</th><th style={{width:'34%'}}>通道</th></tr></thead>
        <tbody>{assets.map(asset=><tr key={asset.assetId}>
          <td><code>{asset.assetId.slice(0,8)}</code>{asset.blindSet&&<span className="tag warn">盲测集</span>}
            <button type="button" className="secondary row-export"
              onClick={()=>saveText(assetOnePager(asset),'SigMark-一页纸-'+asset.assetId.slice(0,8)+'-'+dateStamp()+'.md','text/markdown')}>
              一页纸</button></td>
          <td>{asset.reports}</td>
          <td>{asset.identities.length}
            {/* G10：身份数 > 1 且核集唯一 = 一块主板在演多个角色；没有这一枚徽章时，
                「身份 41」只是数字，读表的人得自己把它读成结论。 */}
            {multiIdentityAlert(asset)&&<span className="tag warn" title={multiIdentityAlert(asset)!}>⚠ 多身份同器件</span>}</td>
          <td>{asset.coreSets.length}</td>
          <td><strong>{percent(asset.latest.survivability)}</strong><small className="muted">（{asset.latest.agree}/{asset.latest.evaluated}）</small></td>
          <td>{asset.verdictText}</td>
          {/* 通道徽章包进 flex 容器：不包的时候每枚徽章独占一行，两行资产能把表格撑到半屏高。 */}
          <td><div className="channel-pills">{asset.latest.channels.map(channel=>
            <span key={channel.key} className={'tag '+tone(channel.state)} title={channel.detail}>
              {layerNames[channel.layer]??channel.layer}·{channel.label}：{stateNames[channel.state]??channel.state}
            </span>)}</div></td>
        </tr>)}</tbody>
      </table></div>:<EmptyState title={loading?'正在算存活率…':'还没有可判定的资产'} loading={loading}>
        只有已关联资产的报告参与统计：S 是「同一台机器演了多少个角色」的指标，没关联的报告连「同一台」都谈不上。</EmptyState>}
    </section>

    <TrendPanel points={trend} loading={history.loading}/>
    <MovePanel moves={moves} onAppended={invalidateAndRefresh}/>
    <BlindSetPanel entries={blind} onAppended={invalidateAndRefresh}/>
  </div>;
}

// 趋势区块：每行一天，横条是当天的平均 S。
//
// 为什么要有这一块：上面的表只回答「现在是多少」，红蓝双方真正要决定的是
// 「这一轮比上一轮好还是差」。没有这一块，一次「换回清白身份」就能把看板刷绿，
// 而没人看得出它是从哪一天的什么位置爬上来的。
//
// 导出成组件（而不是留在页面里）是为了能对着三种 payload 渲染它：
// 「读不懂的方向」到底被画成什么，只有渲染结果能证明，读源码证不了它没掉到默认分支。
export function TrendPanel({points,loading}:{points:TrendPoint[];loading:boolean}){
  const summary=trendSentence(points);
  return <section className="panel" aria-labelledby="survive-trend">
    <div className="pane-title"><h2 id="survive-trend">趋势</h2>
      <p className="muted">一天一行：同一天谁来刷几次看板都只留一行——采样频率该由人定，不该由按 F5 的次数决定。</p></div>
    {summary&&<p className="muted">{summary}</p>}
    {trendEraNotes(points).map(note=><p key={note} className="muted">时代边界：{note}</p>)}
    {points.length?<div className="table-wrap"><table>
      <thead><tr><th>日期</th><th>平均 S</th><th>比上一轮</th><th>报告</th><th>最弱通道</th></tr></thead>
      <tbody>{points.map((point,index)=><tr key={point.day}>
        <td>{point.day}
          {point.blindSetStatus==='unavailable'
            ? <small className="muted" title="这一天盲测集清单没读到：平均 S 含保留样本，数字带偏，与邻居不可比"> 清单没读到</small>
            : null}
        </td>
        {/* 横条用原生 meter：长度由 value/max 交给浏览器画，纯 CSS，不引图表库、不画 SVG。
            不写成内联 style={{width:...}} 有两层理由：宽度规则会散进 JSX，跟全站 .coverage-meter
            变成两套样式；而本站 CSP 是 default-src 'self'，样式一收紧到不允许内联，那些条会静默
            变空——空条看起来和「S 掉到 0」一模一样，没人会去查 CSP。 */}
        <td>{point.averageSurvivability==null
          ? <span className="muted" title="这一天没有可判定的通道，不是 S=0">—</span>
          : <div className="coverage-meter">
            <meter min={0} max={1} value={point.averageSurvivability} aria-label={point.day+' 平均 S'}/>
            <span>{percent(point.averageSurvivability)}</span>
          </div>}</td>
        <td>{trendCell(point,points[index-1])}</td>
        <td>{point.reports}{point.disguised?<small className="muted">（伪装未守住 {point.disguised}）</small>:null}</td>
        <td>{point.weakestChannel?<code>{point.weakestChannel}</code>:<span className="muted">—</span>}</td>
      </tr>)}</tbody>
    </table></div>:<EmptyState title={loading?'正在读历史快照…':'还没有历史快照'} loading={loading}>
      快照是看板被打开时顺手记下的，一天只留一行。多跑几天，这一块才会从「只有今天」变成一条能看出方向的线。
    </EmptyState>}
  </section>;
}

function MovePanel({moves,onAppended}:{moves:Move[];onAppended:()=>Promise<void>}){
  const [side,setSide]=useState('red');
  const [change,setChange]=useState('');
  const [channel,setChannel]=useState('');
  const [before,setBefore]=useState('');
  const [after,setAfter]=useState('');
  const [next,setNext]=useState('');
  const [error,setError]=useState('');
  const [saving,setSaving]=useState(false);

  const submit=async()=>{
    setSaving(true);
    try{
      await request('/api/admin/adversary/moves',{method:'POST',body:JSON.stringify({
        side,change,channelSeen:channel,nextMove:next,
        survivabilityBefore:before===''?null:Number(before),
        survivabilityAfter:after===''?null:Number(after),
      })});
      setChange('');setChannel('');setBefore('');setAfter('');setNext('');setError('');
      await onAppended();
    }catch(cause){
      setError(cause instanceof RequestError?errorMessage(cause):'台账写入失败');
    }finally{
      setSaving(false);
    }
  };

  return <section className="panel" aria-labelledby="move-ledger">
    <div className="pane-title"><h2 id="move-ledger">对抗台账</h2>
      <p className="muted">只追加，一行只能属于一方。两边同一轮一起改，结果就归因不清了；改错了就再记一条更正，错也留痕。</p></div>
    <div className="adversary-form">
      <label>哪一方<select value={side} onChange={event=>setSide(event.target.value)}>
        <option value="red">红方（自定义系统）</option><option value="blue">蓝方（检测器）</option></select></label>
      <label className="wide">改了什么
        <textarea required maxLength={600} rows={2} value={change} placeholder="例：按 UID 改写 model/device（用户空间）" onChange={event=>setChange(event.target.value)}/>
        <small className="form-hint">一行只写一个动作；两边同一轮都改了就分成两行记，否则结果归因不清。</small>
      </label>
      <label>哪条通道看见<input maxLength={200} value={channel} placeholder="例：hardware.coreSet 看见，cpuCapacity 没看见" onChange={event=>setChannel(event.target.value)}/></label>
      <label>改前 S<input type="number" min={0} max={1} step={0.01} value={before} placeholder="0.20" inputMode="decimal" onChange={event=>setBefore(event.target.value)}/><small className="form-hint">0–1，留空表示没测</small></label>
      <label>改后 S<input type="number" min={0} max={1} step={0.01} value={after} placeholder="0.60" inputMode="decimal" onChange={event=>setAfter(event.target.value)}/><small className="form-hint">0–1，越接近 1 伪装越完整</small></label>
      <label className="wide">下一招<input maxLength={300} value={next} placeholder="例：把改写层下沉到内核" onChange={event=>setNext(event.target.value)}/></label>
      <div className="form-actions">
        <button onClick={()=>void submit()} disabled={saving||!change.trim()}>{saving?'写入中…':'记一笔'}</button>
        <small className="muted">只追加，写错也留痕</small>
      </div>
    </div>
    {error&&<p className="tag warn" role="alert">{error}</p>}
    {moves.length?<div className="table-wrap"><table>
      <thead><tr><th>编号</th><th>方</th><th>改了什么</th><th>通道</th><th>S</th><th>时间</th></tr></thead>
      <tbody>{moves.map(move=><tr key={move.seq}>
        <td><code>{move.ref}</code></td>
        <td>{move.side==='red'?'红':'蓝'}</td>
        <td>{move.change}{move.nextMove?<><br/><small className="muted">下一招：{move.nextMove}</small></>:null}</td>
        <td>{move.channelSeen||'—'}</td>
        <td>{percent(move.survivabilityBefore)} → {percent(move.survivabilityAfter)}</td>
        <td>{move.createdAt}</td>
      </tr>)}</tbody>
    </table></div>:<EmptyState title="台账还是空的">记下第一笔，循环才有起点。</EmptyState>}
  </section>;
}

function BlindSetPanel({entries,onAppended}:{entries:BlindEntry[];onAppended:()=>Promise<void>}){
  const [label,setLabel]=useState('');
  const [kind,setKind]=useState('model');
  const [note,setNote]=useState('');
  const [error,setError]=useState('');
  const [saving,setSaving]=useState(false);

  const submit=async()=>{
    setSaving(true);
    try{
      await request('/api/admin/adversary/blind-set',{method:'POST',body:JSON.stringify({label,kind,note})});
      setLabel('');setNote('');setError('');
      await onAppended();
    }catch(cause){
      setError('登记失败：检查标签与类型');
    }finally{
      setSaving(false);
    }
  };

  return <section className="panel" aria-labelledby="blind-set">
    <div className="pane-title"><h2 id="blind-set">盲测集</h2>
      <p className="muted">留作打分、不参与规则设计的设备/机型/ROM 版本。它照常出现在上面的表里，但从平均 S 里剔除——这条纪律一旦破，之前所有对比都白做。</p></div>
    <div className="adversary-form">
      <label>类型<select value={kind} onChange={event=>setKind(event.target.value)}>
        <option value="model">机型</option><option value="asset">资产编号</option><option value="rom">ROM 版本</option></select></label>
      <label>标签<input required maxLength={120} value={label} placeholder="例：MI 8 或 1.21.2-rom" onChange={event=>setLabel(event.target.value)}/></label>
      <label>备注<input maxLength={400} value={note} placeholder="例：未改装对照组，只用来看分数" onChange={event=>setNote(event.target.value)}/></label>
      <div className="form-actions">
        <button onClick={()=>void submit()} disabled={saving||!label.trim()}>{saving?'登记中…':'登记'}</button>
        <small className="muted">盲测集只打分，不调参</small>
      </div>
    </div>
    {error&&<p className="tag warn" role="alert">{error}</p>}
    {entries.length?<div className="table-wrap"><table>
      <thead><tr><th>标签</th><th>类型</th><th>备注</th><th>登记时间</th></tr></thead>
      <tbody>{entries.map(entry=><tr key={entry.label+entry.kind}>
        <td>{entry.label}</td><td>{entry.kind}</td><td>{entry.note||'—'}</td><td>{entry.createdAt||'—'}</td>
      </tr>)}</tbody>
    </table></div>:<EmptyState title="还没有盲测集">没有保留集的时候，平均 S 会被用来调参，看板就失去了意义。</EmptyState>}
  </section>;
}
