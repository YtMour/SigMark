import type { Parameter } from './compare';

type Metric = {key:string;status:string;reason?:string};
export type Row = {id:string;batch:string;receivedAt:string;trashedAt?:string;report:{schemaVersion:number;model:string;androidApi:number;appVersion:string;network:string;collectorVersion?:string|null;fieldSetVersion?:number|null;brand?:string|null;android?:string|null;device?:string|null;assetId?:string|null;capturedAtEpochMs?:number|null;buildId?:string|null;romHint?:string|null;challengeBinding?:string|null}};
export type CoverageGroup = {group:string;available:number;restricted:number;unavailable:number;errors:number};
export type IdentityReview = {reportId:string; capturedAtEpochMs:number; observedAtEpochMs:number; compared:number; different:number;
  pairs:{key:string; app:string|null; shell:string|null; state:'matching'|'different'|'missing'}[]};
export type Report = Row & {assetId?:string;identityReview?:IdentityReview;report:{capturedAtEpochMs:number;feedback?:string;metrics:Metric[];parameters?:Parameter[];coverage?:CoverageGroup[]}};
// `active` / `trashed` are counts over the same batch+facet scope as `items`, but without the
// view filter. They exist because an empty `items` used to be all a caller got: on 2026-11-27
// every report in the library was soft-deleted, the endpoint answered `{"items":[],...}`, and
// that was indistinguishable from an empty library. The backend now always sends both.
//
// `offset`/`total`/`rangeStart`/`rangeEnd` are what makes "第 X–Y / 共 N" possible. They are
// computed by the server, not by `pageNumber × pageSize`, because a live collector keeps
// inserting reports: a client-side position drifts on every refresh and would print a range
// that points at rows the reader is not looking at. `total` is view-aware (active or trashed),
// unlike the two legacy counts.
export type Page = {items:Row[];nextCursor:string;active:number;trashed:number;
  pageSize?:number;offset?:number;total?:number;rangeStart?:number;rangeEnd?:number};

// hiddenReportsNotice turns those two counts into the one sentence a reader needs.
//
// The three shapes it separates are the three that used to look identical:
//   - nothing hidden            → no notice at all (silence is the honest answer)
//   - some hidden, page nonempty→ a quiet note under the count
//   - nothing visible, all hidden → the incident. It must not read as "no data".
// A page that is empty only because of paging or filters gets the third sentence, which names
// both numbers so the reader can tell "not on this page" from "not in the archive".
export function hiddenReportsNotice(page:{items:unknown[];active?:number;trashed?:number}):string|null{
  const {active,trashed}=page;
  // An older server without the two fields: say nothing rather than invent a count. This is the
  // one place where silence is correct, because guessing would be worse than the old behaviour.
  if(typeof active!=='number'||typeof trashed!=='number')return null;
  if(trashed<=0)return null;
  if(active<=0)return `库里 ${trashed} 份报告全部在回收站，一份可见的都没有——这不是「没有数据」。`;
  if(page.items.length===0)return `本页为空：当前筛选下有 ${active} 份可见报告（不在这一页），另有 ${trashed} 份在回收站。`;
  return `另有 ${trashed} 份报告在回收站，列表默认不显示。`;
}
// pageRangeText renders "第 X–Y / 共 N 份". It is a function rather than inline JSX because the
// three numbers have to agree with each other, and only the server can make them agree: it
// counts the rows the cursor already skipped under the same filters, so the range keeps
// pointing at the rows on screen even while a live collector keeps inserting reports. The
// obvious client-side alternative — pageNumber × pageSize — drifts on the next refresh and
// then prints a range for reports the reader cannot see.
//
// A page with no rows (empty result, or an old server that sends no position) falls back to
// the page number. Inventing "第 1–0 / 共 0" out of missing fields would be worse than the
// coarse answer, because it looks like a measurement.
export function pageRangeText(page:{rangeStart?:number;rangeEnd?:number;total?:number},pageNumber:number):string{
  const {rangeStart,rangeEnd,total}=page;
  if(typeof rangeStart!=='number'||typeof rangeEnd!=='number'||typeof total!=='number'||rangeStart<=0){
    return `第 ${pageNumber} 页`;
  }
  const n=(value:number)=>value.toLocaleString('zh-CN');
  return `第 ${n(rangeStart)}–${n(rangeEnd)} / 共 ${n(total)} 份`;
}

export type Summary = {total:number;status:Record<string,number>;network:Record<string,number>};
export const groups:Record<string,string>={system:'系统与固件',cpu:'内核与 CPU',memory:'内存与存储',display:'屏幕与显示',battery:'电池',sensors:'传感器',network:'Wi-Fi 与网络',cellular:'移动网络',runtime:'系统能力与运行时',media:'相机、音频与外设',environment:'安全与环境线索',app:'应用与权限'};
const labels:Record<string,string>={AVAILABLE:'可用',RESTRICTED:'受限',UNAVAILABLE:'暂无数据',ERROR:'读取异常',wifi:'Wi-Fi',cellular:'移动网络',ethernet:'以太网',vpn:'VPN',none:'离线',unknown:'未知',other:'其他',
  PERMISSION_REQUIRED:'需用户授权',LOCATION_DISABLED:'系统位置关闭',ACCESS_DENIED:'系统拒绝访问',NOT_REPORTED:'未上报或未暴露',READ_FAILED:'读取失败',OPTIONAL_UNSET:'可选字段未提供',INTERFACE_UNSUPPORTED:'接口不提供',MODEM_NOT_REPORTED:'调制解调器未上报',NO_REGISTERED_LTE:'无已注册 LTE 小区',NODE_MISSING:'节点未暴露',INVALID_VALUE:'状态未确认',
  'system.selinux':'SELinux 实时模式','cpu.kernelFull':'内核编译信息','network.wifiFrequency':'Wi-Fi 频率','network.internetValidation':'互联网验证','cellular.dataRat':'蜂窝制式','cellular.cellDiagnostics':'小区无线参数',
  // 证明链的挑战值来源。两个值都会出现在报告里，且都能配上 evidenceTier=ATTESTED，
  // 所以必须各给一句人话——只显示英文原值，读者会把两者当成同一件事。
  'server-issued':'服务端下发（绑定本次采集）','self-issued':'客户端自生成（未绑定本次采集）',
  replayed:'已重放（已拒收）',expired:'已过期（已拒收）'};
export const caption=(value:string)=>labels[value]??value;
export const date=(value:string|number)=>new Date(value).toLocaleString('zh-CN',{hour12:false});
export const shortDate=(v:string)=>new Date(v).toLocaleString('zh-CN',{year:'numeric',month:'2-digit',day:'2-digit',hour:'2-digit',minute:'2-digit',second:'2-digit',hour12:false});

export function saveJson(data:Report){
  saveDownload(new Blob([JSON.stringify(data,null,2)],{type:'application/json'}),'SigMark-'+data.id+'.json');
}

export function saveDownload(blob:Blob, filename:string){
  const url=URL.createObjectURL(blob);
  const link=document.createElement('a');
  link.href=url;
  link.download=filename;
  link.click();
  setTimeout(()=>URL.revokeObjectURL(url),1500);
}
