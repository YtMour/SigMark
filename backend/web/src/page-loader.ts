import type { Section } from './workspace-ui';

// 页面预取表：把「切页要等下载」变成「已经点下去就在内存里」。
//
// 为什么单独一个模块而不是写在 main.tsx 里：
//   1. 预取和 lazy() 必须用**同一批 import 说明符**，这样 Vite 会把它们编进同一个 chunk，
//      浏览器模块表也只存一份——所以这里刻意重复写 import('./x')，而不是导入 main.tsx 里的 lazy 包装。
//   2. 预取要能被导航栏的 hover/focus 触发，也得能在空闲时批量触发；把这张表放在 main.tsx
//      会让组件文件必须导出内部实现细节。
//
// 为什么只预取「很可能点」的几页而不是全部：全部预取等于取消分包，回到首屏 597 KB 的老路。
// 每页 chunk 6–58 KB（gzip 后 3–18 KB），点之前那一瞬拉一次，LAN 上是几毫秒。

const loaders: Partial<Record<Section, () => Promise<unknown>>> = {
  assets: () => import('./assets'),
  security: () => import('./security'),
  lab: () => import('./lab'),
  clusters: () => import('./device-clusters'),
  compare: () => import('./report-compare'),
  consistency: () => import('./consistency'),
  adversary: () => import('./adversary'),
};

const started = new Set<Section>();

/** 预取一页的代码。失败不抛：预取失败只是回到「点了再等」，不该影响任何交互。 */
export function preloadPage(section: Section): void {
  const loader = loaders[section];
  if (!loader || started.has(section)) return;
  started.add(section);
  void loader().catch(() => {
    // 网络抖动时允许下次重试；成功则永远只拉一次。
    started.delete(section);
  });
}

/** 空闲时预取「看过的概率最高」的几页。requestIdleCallback 不存在时退化成延时。 */
export function preloadIdle(sections: Section[]): void {
  const run = () => sections.forEach(preloadPage);
  const idle = (window as Window & { requestIdleCallback?: (cb: () => void, opts?: { timeout: number }) => void })
    .requestIdleCallback;
  if (idle) idle(run, { timeout: 2000 });
  else window.setTimeout(run, 1200);
}
