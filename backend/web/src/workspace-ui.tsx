import {useEffect,useId,useRef,useState,type ReactNode} from 'react';
import {Archive, ArrowLeft, ArrowRight, Cpu, Download, Fingerprint, FlaskConical, GitCompareArrows, LockKeyhole, Menu, Settings2, ShieldCheck, Smartphone, SquareTerminal, Waves} from 'lucide-react';

// 导航按「现在要干什么」排，不按「数据从哪来」排：
//   看证据（收到的原始材料）→ 判真伪（对材料下结论）→ 做工具（维护采集与发布链路）。
//   一个人的动作顺序本来就是这样，导航顺序跟他一致，就不用先背下 12 个页签各属于哪类。
// 只动 label 与 group：id 是路由契约，改一个就会让旧书签和导出链接全部落到别的页。
export const workspaces=[
  {id:'reports',label:'报告档案',icon:'archive',group:'evidence'},
  {id:'assets',label:'资产管理',icon:'devices',group:'evidence'},
  {id:'clusters',label:'硬件簇',icon:'cpu',group:'evidence'},
  {id:'consistency',label:'硬件一致性',icon:'consistency',group:'evidence'},
  {id:'identity',label:'身份分布',icon:'identity',group:'judge'},
  {id:'security',label:'指纹安全',icon:'shield',group:'judge'},
  {id:'adversary',label:'对抗攻防',icon:'consistency',group:'judge'},
  {id:'compare',label:'报告对比',icon:'compare',group:'judge'},
  {id:'lab',label:'验收工作台',icon:'lab',group:'tool'},
  {id:'builds',label:'构建中心',icon:'build',group:'tool'},
  {id:'downloads',label:'应用下载',icon:'download',group:'tool'},
  {id:'settings',label:'设置',icon:'settings',group:'tool'},
] as const;
export type Section=typeof workspaces[number]['id'];
// 三组标题就是三个动词。键名保持短英文，因为它同时是导航渲染的分组键；
// 以前这里只有 collection / tools 两个键，analysis 里的六页因此根本渲染不出来。
const navigationGroups={
  evidence:'看证据',
  judge:'判真伪',
  tool:'做工具',
} as const;
type IconName=typeof workspaces[number]['icon']|'lock'|'menu'|'arrow'|'back';
const icons={archive:Archive,devices:Smartphone,cpu:Cpu,shield:ShieldCheck,identity:Fingerprint,lab:FlaskConical,compare:GitCompareArrows,consistency:Waves,
  build:SquareTerminal,download:Download,settings:Settings2,lock:LockKeyhole,menu:Menu,arrow:ArrowRight,back:ArrowLeft};
export function Icon({name}:{name:IconName}){
  const Glyph=icons[name];
  return <Glyph aria-hidden="true" size={19} strokeWidth={1.8}/>;
}

export function WorkspaceNav({section,active,busy,lock,onIntent}:{section:Section;active:boolean;busy:boolean;lock:()=>void;onIntent?:(section:Section)=>void}){
  const primary=section==='identity'?'assets':section==='security'||section==='lab'?'reports':section;
  const [expanded,expand]=useState(false);
  const navigationId=useId();
  const trigger=useRef<HTMLButtonElement>(null);
  useEffect(()=>{
    const close=()=>expand(false);
    window.addEventListener('hashchange',close);
    return ()=>window.removeEventListener('hashchange',close);
  },[]);
  return <header className="workspace-rail" data-console-design="2026-11" onKeyDown={event=>{
    if(event.key==='Escape'&&expanded){event.preventDefault();expand(false);trigger.current?.focus();}
  }}>
    <a className="rail-brand" href="#reports"><img src="/sigmark-icon.png" alt="" width="36" height="36"/>
      <strong>SigMark <span>印迹</span></strong></a>
    <button ref={trigger} className="secondary rail-trigger" type="button" aria-expanded={expanded}
      aria-controls={navigationId} onClick={()=>expand(!expanded)}>
      <Icon name="menu"/><span>工作区</span>
    </button>
    <nav id={navigationId} aria-label="工作区导航" className="rail-nav" data-expanded={expanded}>
      {(Object.keys(navigationGroups) as (keyof typeof navigationGroups)[]).map(group=><div className="rail-group" key={group}>
        <p aria-hidden="true">{navigationGroups[group]}</p>
        {/* 分组标题在紧凑导航里被 CSS 隐藏（display:none），读屏也跟着读不到分组。
            这里给 ul 一个 aria-label，让「看证据 / 判真伪 / 做工具」这层结构对 AT 仍然存在。 */}
        <ul aria-label={navigationGroups[group]}>{workspaces.filter(item=>item.group===group).map(item=><li key={item.id}>
          <a href={'#'+item.id} aria-current={primary===item.id?'page':undefined} onClick={()=>expand(false)}
            onPointerEnter={()=>onIntent?.(item.id)} onFocus={()=>onIntent?.(item.id)}>
            <Icon name={item.icon}/><span>{item.label}</span>
          </a>
        </li>)}</ul>
      </div>)}
      {active&&<div className="rail-session">
        <button type="button" className="secondary" onClick={lock} disabled={busy}><Icon name="lock"/>{busy?'正在锁定…':'锁定'}</button>
      </div>}
    </nav>
  </header>;
}


/**
 * 页面骨架屏：切页时先占住版式，再填内容。
 *
 * 为什么不是再写一句「正在加载页面…」：一行文字的高度和真实页面差很多，内容一到会把整页往下推，
 * 观感就是「跳一下」。骨架屏按真实版式（标题条 + 指标卡 + 数据面板）占位，
 * 内容替换时不产生位移——用户感觉到的「快」很大程度上来自「没有跳动」。
 *
 * aria：整块 role=status 让读屏播报一次；内部装饰块 aria-hidden，避免读屏念一堆空盒子。
 */
export function PageSkeleton({label='正在加载页面…'}:{label?:string}){
  return <div className="workspace page-skeleton" role="status" aria-live="polite">
    <div className="skeleton-heading" aria-hidden="true">
      <span className="skeleton-line skeleton-line-sm"/>
      <span className="skeleton-line skeleton-line-lg"/>
    </div>
    <ul className="skeleton-metrics" aria-hidden="true">
      {[0,1,2,3].map(index=><li key={index}>
        <span className="skeleton-line skeleton-line-sm"/>
        <span className="skeleton-line skeleton-line-lg"/>
      </li>)}
    </ul>
    <div className="skeleton-panel" aria-hidden="true">
      <span className="skeleton-line skeleton-line-sm"/>
      {[0,1,2,3,4].map(index=><span key={index} className="skeleton-line"/>)}
    </div>
    <p className="muted page-skeleton-label">{label}</p>
  </div>;
}

export function PageHead({section,title,description,children,className=''}:{
  section:Section;title?:string;description?:string;children?:ReactNode;className?:string;
}){
  const info=workspaces.find(item=>item.id===section)!;
  return <header className={'workspace-heading '+className}>
    <div className="heading-copy min-w-0">
      {/* 斜切母题：每个工作区标题前的 0.571 平行四边形，几何身份的唯一来源 */}
      <h1><span className="slash" aria-hidden="true"/>{title??info.label}</h1>{description&&<p>{description}</p>}
    </div>
    {children&&<div className="heading-actions">{children}</div>}
  </header>;
}

export function WorkspaceTabs({label,items}:{label:string;items:{label:string;href:string;active:boolean}[]}){
  return <nav className="workspace-tabs" aria-label={label}>
    {items.map(item=><a key={item.label} href={item.href} aria-current={item.active?'page':undefined}>{item.label}</a>)}
  </nav>;
}

export function EmptyState({title,children,loading=false}:{title:string;children?:ReactNode;loading?:boolean}){
  return <div className="workspace-empty" role={loading?'status':undefined}><strong>{title}</strong>{children&&<div>{children}</div>}</div>;
}

type Metric = {label:string;value:number|undefined;hint?:string} &
  ({href:string;onSelect?:never}|{href?:never;onSelect:()=>void}|{href?:never;onSelect?:never});

export function MetricCards({label,items}:{label:string;items:Metric[]}){
  return <ul className="metric-grid" aria-label={label}>
    {items.map(({label,value,hint,href,onSelect})=>{
      const content=<>
        <span className="metric-label">{label}</span>
        <strong>{value?.toLocaleString('zh-CN')??'—'}</strong>
        {hint&&<span className="metric-hint">{hint}{(href||onSelect)&&<span aria-hidden="true"> {href?'→':'↓'}</span>}</span>}
      </>;
      return <li key={label}>
        {href?<a className="metric-card" href={href}>{content}</a>:
          onSelect?<button className="metric-card" type="button" onClick={onSelect}>{content}</button>:
          <div className="metric-card">{content}</div>}
      </li>;
    })}
  </ul>;
}
