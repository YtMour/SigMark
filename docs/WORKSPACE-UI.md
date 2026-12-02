# 后台工作台：页面职责与验收

一级入口分为报告档案和资产管理。报告档案按采样查阅。资产管理按设备归组，提供顶部去重统计、批量报告管理、字段覆盖、身份分布和回收站。

打开报告后，使用页头的「参数」「指纹安全」「验收工作台」切换当前样本的视图。页头的返回入口回到打开报告的列表，恢复原页码、滚动位置和焦点。直接打开报告链接时，返回入口指向报告档案并保留筛选条件。旧的 `#security`、`#lab`、`#identity` 入口可继续使用。

验收工作台的「查看风险依据」原地展开需核查的项目和下一步。每项可打开「原始读数」查看字段和来源。验收证据包保留规则版本、观察视角、采样时间和原始状态，自动化按规则代码与字段键核对。切到指纹安全会带上验收时的对照报告，再切回验收工作台会恢复原目标和基线。

首屏保留设备、采样时间、关键结果和操作提示。报告编号、采集器与字段集可在「采样条件 → 报告技术详情」查询。自动同步设置在设置页配置。

## 页面入口

| 页面 | 放在首屏的内容 | 后续操作 |
| --- | --- | --- |
| 报告档案 | 搜索、Android／API／品牌／型号／设备代号筛选、匹配总数与采样列表 | 打开报告后查看参数及来源、下载 JSON 或做单份安全分析 |
| 资产管理 | 全库统计、设备档案（默认） / 在库报告 / 字段覆盖 / 回收站 | 筛选后整批导出；勾选后显示归组、对比、导出或回收动作 |
| 指纹安全 | 当前样本或选样入口 | 查看证据；显式选择同机基线或对照其他设备；不作硬件认证 |
| 身份分布 | 全库概览、多身份资产、跨资产同一声明、内部冲突报告 | 打开报告或资产档案；导出 JSON；只读统计 |
| 硬件簇 | **未关闭缺口队列**（按可执行性分三组）、统计条、硬件簇目录 | 展开簇查看机型期望值；手动重算（派生数据，随时可重建） |
| 构建中心 | 当前内网发布、工作进程状态、构建记录 | 主动打开构建表单，指定已登记源码及版本；独立下载和确认发布 |
| 应用下载 | 当前版本、兼容范围和 APK 下载 | 展开内部版本号、哈希和签名信息；该页无需管理令牌 |
| 设置 | 服务器接收、本浏览器偏好 | 接收改动明确保存或放弃；浏览器刷新频率单独保存 |

### 查一份报告

从顶部分类缩小报告范围。进入详情后，默认显示参数搜索与归档读数；「采样条件」集中展示采样时间、网络、版本、反馈和验收证据。

1. 在档案、资产管理或设备采样中打开报告。所有尺寸都用整块工作区读这一份报告；不在旁边留一个列表，也不在参数内另设纵向滚动条。
2. 找已知参数用搜索（如 `cellular.dataRat` 或 `errno=13`），按模块浏览用「定位分类」。列表默认展现所有实际归档的分类；小屏将值放到参数名下方，长值自然换行。状态旁有文字，不只靠颜色。
3. 受限、未上报等先显示报告记录的原因；点整行「依据」可核对完整字段键、来源、原因码、errno 与说明。历史报告只有状态时不生成参数。切换到「手机快照覆盖」再回来会保留本报告的搜索与状态筛选。
4. 从列表进入后，使用阅读页顶部的返回按钮回原入口；浏览器后退则按实际路径往回走。从列表直接进详情再后退时，两种返回都恢复页码、原行和焦点。分享链接不携带其他人的阅读位置。主导航仍用于主动换工作区。

### 范围与联动

- 全库统计按已归组的设备数和报告数分别计数。未归组报告不能折算为实际设备数。分类分布按报告显示；同一手机跨 Android 版本或批次时，分类设备数不相加。
- 报告档案跳到管理或字段覆盖时带上报告筛选。资产的在库、覆盖和回收站之间沿用报告条件；设备清单独立搜索。主导航总是指向默认入口。
- 资产批量操作只针对明确勾选的当前页记录。「导出筛选结果 ZIP」按实际筛选匹配所有页，不受当前勾选影响，但仍受服务端 250 份／32 MiB 单次导出上限约束。
- 裸入口 #assets 按设备一行展示，行内份数是采样数。#assets?tab=reports 是未筛选的报告管理；旧的批次或资产筛选书签仍进入报告管理。报告档案 #reports 逐份显示。
- `#assets?tab=devices&sampleAsset=<uuid>` 打开指定设备的采样列表。刷新或从报告详情使用浏览器后退可回到这个设备；URL 不保存临时勾选。
- 有效状态、空结果、读数受限和报告未归档分别展示。界面文字不是 API 契约；自动化使用原始 JSON 和 `group + key`。

### 身份提示

报告详情在归档参数前显示「身份声明不一致」提示（三对声明中任一对两侧都有值且不同），列出字段与两值并链接到 `#identity`。设备风险画像在 `identity_conflict` 命中时在顶部提示。两者都不改变报告或风险分级。

### 身份分布（`#identity`）

用概览卡片定位相应明细。表格按可用宽度切换为窄屏纵向记录，保留字段名。服务端截断时，页头说明哪些数字只代表已列项。

概览显示在库报告、已归组设备、多身份资产、跨资产同身份与内部冲突报告数；三张表分别列出多身份资产（每套声明、份数、最近报告）、跨资产同一声明（设备数、报告数）、内部冲突报告（采样时间、冲突对、报告与资产链接）。只读，可导出 JSON；声明不等于物理设备认证。

## 实现与验收

- `backend/web/src/workspace-ui.tsx` / `workspace-ui.css` 持有公共导航、页头、子页链接和空态组件。各业务页保留自己的数据请求、标签及工作流；新增一级页面应复用这些公共组件。
- `workspace-route.ts` 集中管理报告筛选、详情标识、资产子页和复测入口。导航使用链接，筛选控制和写操作使用原生表单控件，不用可点击的布局元素代替。
- 验收覆盖桌面侧栏、窄屏可折叠导航、键盘可见焦点、同页筛选与浏览器历史。用独立合成批次检查 ZIP、回收／恢复、设备采样深链接和复测；构建中心的预发布确认可用浏览器响应夹具检查，不触发真实发布。

### 复现阅读页回归

先运行 Web 单测和生产构建。浏览器回归从仓库根目录执行，使用 Node、Playwright 和本机 Chrome；若 Playwright 不在默认模块搜索路径，可通过 `NODE_PATH` 指向单独安装的测试依赖。该依赖不需要打进后台镜像。

```powershell
$env:SIGMARK_QA_URL = 'http://192.168.1.114:48272'
$env:SIGMARK_QA_BROWSER = 'chrome'
$env:SIGMARK_QA_OUTPUT = 'D:\SigMark\app\build\lan-qa\reader-focused' # 可省略
node backend/web/qa/report-reader.cjs
```

脚本拦截 API，仅使用本地响应夹具：65 份报告、跨页游标、126 项参数、旧协议及错误状态。检查浏览器前台真实布局、分类搜索、键盘展开、返回焦点与滚动偏差，不验证数据库写入。

如需核对某份**现有归档**，在同一环境另设本地会话变量 `SIGMARK_QA_TOKEN`，执行 `node backend/web/qa/check-archived-fields.cjs <报告UUID> [更多UUID]`。第二个脚本仅 GET 指定后台，对每个归档字段校验页面的键、值、状态和来源；只打印数量，不保存或打印参数值。它不验证手机本地快照，也不重新上传。

---

## 本轮改动：任务分组、数据层与分包

### 一、导航按任务分组

原来 `workspaces` 分成 `collection / analysis / tools` 三组，但 `navigationGroups` 里**漏了 `analysis`**，
于是那六页在导航里根本不渲染——不是样式问题，是数据问题。现在按「人打开控制台要干什么」重排：

| 组 | 页面 |
| --- | --- |
| 看证据 | 报告档案、资产管理、硬件簇、硬件一致性 |
| 判真伪 | 身份分布、指纹安全、对抗攻防、报告对比 |
| 做工具 | 验收工作台、构建中心、应用下载、设置 |

约束：**所有 `id` 一字未改**，因为 id 是 `#section` 路由契约；只改 label 与归属。
`.rail-nav` 补了 `flex-wrap`：12 项三组在窄屏上会溢出，之前只有两位数时是碰巧没露出来。

### 二、共享数据层 `api-cache.ts`

```ts
const {data, error, loading, refresh} = useApi<T>(path, {pollSeconds?: number; enabled?: boolean});
invalidateApi(prefix?: string);
```

要这一层的原因不是「代码好看」，而是**每个页面各抄一遍 fetch + loading + error + 429 退避**：
加一页就抄一遍，抄错了不会有任何报错，只会让两个页面在同一个接口上给出不一致的状态。具体做法：

- 复用 `console.tsx` 的 `request` / `requestResponse`（GET 的 429 退避已经在那里），不另写一套退避。
- 同 path 的并发请求合并（in-flight 去重），一页多组件拉同一接口只发一次。
- 模块级缓存 TTL 15 秒；`refresh()` 绕过缓存；`invalidateApi(prefix)` 按前缀失效。
- 轮询：卸载清定时器；`document.hidden` 时跳过这一轮（但**首次加载不跳**，否则后台标签页会永久空白）。
- 错误不清已有数据：断网不该把算好的表擦成空白。
- 代次计数：失效之后晚归的旧响应没有写缓存资格。

目前只把「对抗攻防」页迁到这一层。其余页面按同一份配方逐页迁移，迁移一页删一页的旧样板。

### 三、对抗攻防页的导出

这一页的用途是「给人看、给下一轮当基线」，所以导出比再加新页面值钱：

- **导出 S 看板（Markdown）**：八列 = 资产 / 报告 / 伪装报告数 / 身份数 / 核集数 / 最近S / 最差S / 均值S，
  顶部带 fleet 汇总与口径（S = 一致/(一致+冲突)；未读与无参照不进分母；盲测集不计入平均）。
- **导出台账（CSV）**：`ref,side,change,channelSeen,survivabilityBefore,survivabilityAfter,nextMove,createdAt`。
  字段全部双引号包裹、内部双引号翻倍、CRLF 记录分隔、带 BOM 防 Excel 乱码 —— 台账里的 `change`
  经常含逗号和换行，不做这层处理导出的表会错列。

### 四、路由级分包

`main.tsx` 里 7 个分析页改成 `React.lazy` + 按需 `import()`，渲染处统一 `Suspense`（占位是
`role="status"` 的「正在加载页面…」，不是空白）；`vite.config.ts` 把 react / react-dom / scheduler 归到 `vendor`。
`console.tsx`（构建 / 下载 / 设置）保持静态：本文件在模块层就要用它的 `request` 与错误文案，
对同一模块再写 lazy 只多一次请求。

实测（`npm run build`）：

| 产物 | 体积 | gzip |
| --- | --- | --- |
| `vendor-*.js` | 222.24 kB | 69.18 kB |
| `index-*.js`（外壳 + 静态页） | 190.62 kB | 67.90 kB |
| `assets-*.js` | 58.38 kB | 17.95 kB |
| `security-*.js` | 39.01 kB | 13.85 kB |
| `lab-*.js` | 28.64 kB | 10.74 kB |
| `device-clusters-*.js` | 22.68 kB | 7.25 kB |
| `adversary-*.js` | 12.95 kB | 5.07 kB |
| `consistency-*.js` | 9.86 kB | 3.52 kB |
| `report-compare-*.js` | 6.67 kB | 2.92 kB |

改之前是**单包 597 kB / gzip 192 kB**；现在首屏只拉 `index + vendor + 主 CSS`（约 413 kB / gzip 137 kB），
没点过的页面不再付下载和解析成本。

### 五、验收

| 项 | 结果 |
| --- | --- |
| `npx tsc --noEmit` | 零错误 |
| `npm test` | 188 通过 / 0 失败 |
| `npm run build` | ✓ 2.31s，产物如上表 |
| 首页 HTML | 490 字节，预载 `vendor`，**不预载** `adversary`（证明 lazy 生效） |
| e2e / 安全 | `e2e_check.py` 35/35、`security_check.py` 32/32 |

**未验证**：没有用真实浏览器点过这些页面。tsc、单测、构建产物、接口都验过，
但「点开对抗攻防页、按导出、看文件落盘」这一步需要人打开控制台确认。

---

## 现代 Web 基线（可测量的那一版）

`modern-web-guidance` 这类技能在本会话与 DSH 插件目录里都不存在（`list_bundles` / `list_plugins` 里没有），
所以这一段不引用任何「最佳实践清单」，而是把能测的东西钉成测试。新增
`test/a11y-contrast.test.mjs`（11 个用例，随 `npm test` 跑），它直接读 `console-design.css` 的 token 算 WCAG 对比度。

### 一、补上的四条（都是真实缺陷）

| 问题 | 之前 | 现在 |
| --- | --- | --- |
| `color-scheme` 未声明 | 原生滚动条、下拉箭头、日期选择器在深色面板上闪白 | `:root { color-scheme: dark }` |
| `.skip-workspace` **完全没有样式** | 「跳到工作区内容」这条链接常驻页面顶部，鼠标用户也看得见，像 bug | 视觉隐藏 + `:focus-visible` 时滑入，带焦点环 |
| 导航分组标题 `display:none` | 紧凑导航里分组标题对读屏也不存在 | `<ul aria-label="看证据">`，结构对 AT 保留；`<p aria-hidden="true">` 只作视觉装饰 |
| 高对比模式 | 标签与描边被系统色替换后糊成一片 | `@media (forced-colors: active)` 下描边跟随 `currentColor`，错误态加粗描边 |

顺带补的三条低成本改动：`accent-color`（复选框跟随强调色）、`scrollbar-gutter: stable`（表格撑长时页面不再横向抖）、
`text-wrap: pretty`（中文长句在窄栏里少一个孤字）。

### 二、对比度实测（AA 门槛 4.5:1）

| 前景 / 背景 | 结果 |
| --- | --- |
| `--muted` / `--panel` | PASS |
| `--muted` / `--canvas` | PASS |
| `--mint` / `--panel` | PASS |
| `--tone-ok-fg` / `--tone-ok-bg` | PASS |
| `--tone-warn-fg` / `--tone-warn-bg` | PASS |
| `--tone-error-fg` / `--tone-error-bg` | PASS |
| `--tone-muted-fg` / `--tone-muted-bg` | PASS |
| `--border` / `--panel`（≥1.3，描边只需可见） | PASS |

这些都曾经是「人肉看着还行」的取值，现在改成「改坏了就红」。深色界面上最典型的退化就是
次要文字被调淡——它不报错，只让人眯眼。

### 三、验收

| 项 | 结果 |
| --- | --- |
| `node --test test/a11y-contrast.test.mjs` | 11/11 |
| `npm test` | **199 通过 / 0 失败**（188 旧 + 11 新） |
| `npx tsc --noEmit` | 零错误 |
| `npm run build` | ✓ 3.80s，`index` 190.66 kB / gzip 67.89 kB，`vendor` 222.24 kB / gzip 69.18 kB |
| 产物检查 | 主 CSS 里含 `skip-workspace`、`color-scheme:dark`、`forced-colors` |
| `e2e_check.py` | 35 PASS / 0 FAIL |

**仍未验证**：没有真实浏览器里的视觉与键盘走查（Tab 顺序、跳转链接出现时机、高对比模式观感）。
测试能证明 token 比例与规则存在，证明不了「看起来对不对」——这一步要人打开页面。

---

## 布局修复：三个新页面紧贴视口

用户截图反馈：硬件一致性 / 对抗攻防 / 报告对比三页内容紧贴视口边缘、右侧被切掉一截。

根因有两条，都是「新页面没继承老页面的容器约定」：

1. **页面根元素缺 .workspace**。内边距与栅格间隙全部来自 style.css 的
   .workspace{padding:clamp(10px,1.5vw,26px);display:grid;gap:12px}，而这几个页面
   直接把根元素写成 .consistency-workspace / .adversary-workspace / <section class=panel>，
   于是 padding 为 0。
2. **.table-wrap 没有 overflow 容器**。通道表有 6–8 列，宽度超过视口后把整页顶宽，
   表现为「卡片伸到屏幕外 + 页面能横向拖动」。

修法：三个页面根元素补 workspace 类；.table-wrap 加
overflow-x:auto; overscroll-behavior-inline:contain; max-inline-size:100%。

守卫（`test/a11y-contrast.test.mjs`，现在 15 个用例）：断言 `.table-wrap` 有 `overflow-x: auto`，
并逐页断言三个页面根元素含 `workspace` 类——这两条坏掉时页面不会报错，只会难看。

**未验证**：仍没有真实浏览器截图复核（本轮修复依据是 CSS 规则与类名，不是目视）。

---

## 切页体验：压缩、预取、骨架屏、视图过渡

反馈是「切换页面时加载有点慢，或者不够丝滑」。把它拆成四个可独立验证的原因，逐个修：

### 一、字节数：静态资源此前根本没压缩

`headers` 中间件把包括静态资源在内的所有响应设成 `no-store`，且没有任何压缩层 ——
Vite 报的 `gzip: 68 kB` 只是「压缩后会多大」，服务端**从来没压过**。

现在 `compressStatic` 对 `/assets/*.js|.css`、`*.html` 与 `/` 做 gzip（图片不压，压了白烧 CPU），
并在 200 时删掉未压缩的 `Content-Length`（留着会被浏览器按旧长度截断）、补 `Vary: Accept-Encoding`；
304 与其它状态码不标 `Content-Encoding`。实测：

| 资源 | 裸传 | gzip |
| --- | --- | --- |
| `index-*.js` | 192 541 B | **68 647 B** |
| `vendor-*.js` | 222 244 B | **69 372 B** |
| `index-*.css` | 58 673 B | **12 269 B** |
| 首屏合计 | **473 458 B** | **150 288 B（省 68%）** |

配合上一轮的 `immutable` 缓存：第一次 150 KB，之后 0。

### 二、点击时才开始下载：`page-loader.ts` 预取

新增 `preloadPage(section)` / `preloadIdle([...])`：导航链接 `onPointerEnter` / `onFocus` 时提前拉那一页的 chunk，
首屏空闲后再预热「看过的概率最高」的几页（assets / security / clusters / consistency / adversary）。
每页 chunk 6–58 KB（gzip 后 3–18 KB），LAN 上几乎无感，但把「点下去再等」变成「点下去就有」。

只预热五页而不是全部：全预取等于取消分包，回到首屏 597 KB 的老路。

### 三、内容到达时整页跳一下：骨架屏

原来的 Suspense 占位是一行「正在加载页面…」，高度和真实页面差很多，内容一到整页下推 ——
**跳动比慢更容易被感知成卡**。现在 `PageSkeleton` 按真实版式占位（标题条 + 四张指标卡 + 数据面板），
内容替换时不产生位移；扫光动画在 `prefers-reduced-motion: reduce` 下关掉。

### 四、硬切：视图过渡

`section` 切换统一走 `applySection()`：支持 `document.startViewTransition` 且用户没关动效时，
给一个 100–160 ms 的淡入 + 3px 上移；否则直接切。CSS 里 `::view-transition-*` 也包在
`@media (prefers-reduced-motion: no-preference)` 内 —— 动效是装饰，不是功能。

### 五、守卫

`test/a11y-contrast.test.mjs` 扩到 **19 项**，新增：骨架屏样式与扫光关键帧存在、减少动效下关动画、
视图过渡有 `no-preference` 守卫、`main.tsx` 仍用 `<PageSkeleton/>` 且接了 `preloadPage`/`preloadIdle`、
`page-loader` 覆盖全部 7 个按需页面。Go 侧 `static_cache_test.go` 守卫缓存头与压缩分支
（含「200 必须删 Content-Length」「304 不许标 gzip」「`identity` 客户端不许给压缩体」）。

**未验证**：仍没有真实浏览器下的主观体感核对（切换动画、骨架屏高度是否贴合各页）。

---

## 间距体检：纵向节奏统一

反馈是「有些界面里参数、功能贴得很紧，没有上下间距」。修法是**把节奏交给容器**，
而不是给每个子元素各写一条 margin（那种写法总会漏掉一个）。三层间距：

- 块与块：`--space-stack`（约 12–20 px）
- 标题与说明、同一张参数表的行：`--space-2`（7 px）
- `dt`/`dd` 这种成对关系：`--space-1`

| 位置 | 之前 | 现在 |
| --- | --- | --- |
| `.pane-title` 内标题→说明 | 3.08 px | 7 px |
| 带 `.pane-title` 的面板（标题与下方表单/列表） | **0**（只有一条 1px 下边框） | 13.8 px row-gap |
| `.reference-filters`（通道覆盖 / 参考指纹 / 报告对比共用） | **完全没有样式** | 组间 10.5 px，上下 10.5 px |
| 相邻 `.inset` 块 | **0**（盒子边贴边） | 13.8 px |
| 报告读取器内无类名 div（controls / extension / 参数组） | **0** | 7–18 px |
| `.field-evidence dl` 行距 | 4.2 px | 7 px |
| `.release-data`（采样时间/批次/App 版本） | 6 px | 7 px |
| `.workspace-empty` 标题与说明 | 5.6 px | 7 px |

两个必须记住的坑：

1. `.reading-panel > div` 上加 `display: grid` 会覆盖 UA 的 `[hidden]{display:none}`，
   切页签时参数会**留在页面上**。规则里必须排除 `[hidden]`（已用 Playwright 专项验证
   `shown/hidden/restored` 三态）。
2. `.panel:has(> .pane-title)` 统一加 row-gap 时要排除 `.workspace` / `.verification` /
   `.risk-panel` / `.profile-panel`（它们已有自己的 gap，会变两倍）与 `.report-index`
   （表头必须贴着列表）。

验证：`npx tsc --noEmit` 零错误、207 项单测全过、`vite build` 成功且规则确实进包；
并用 Playwright + 编译后的 dist CSS 在 1024 / 390 / 320 三个宽度量了实际像素，
三档均无横向溢出。**未做**：真实部署上的目视复核。

---

## 数据层迁移：硬件一致性与硬件簇两页

`consistency.tsx`（资产列表 / 单资产漂移 / 核集家族）与 `device-clusters.tsx` 迁到
`api-cache.ts` 的 `useApi`。原来这两页每切回来一次就重打一次接口，而数据 15 秒内不会变。
迁移后 `loading / error / 空态` 语义不变，错误不再把已有表格擦成空白；漂移那条用
`enabled: Boolean(selected)` 避免空 path 请求；重算这类写操作成功后 `invalidateApi` 再 refresh。

已知边界：GET 的前端超时随迁移归共享层（原 15/12/20 秒），`api-cache` 目前没有 timeout 选项。

---

## 表单设计：从「六条横杠叠在一起」到可读的表单

用户截图指向对抗台账的表单：六个字段竖着贴在一起，label 与上面的输入框几乎零距离。
根因不是间距值太小，而是 **`.adversary-form` 在 CSS 里一条规则都没有**，退回块流：
全局 `label` 只有 4px 内部间距、label 与 label 之间没有间隔、`input` 是 `width:100%`。

三条设计规矩（不是补 margin，而是定结构）：

1. **字段之间用栅格 gap**，不给每个 label 加 margin（加 margin 一定漏掉某一个）；
2. **长文本跨整行、短数值收窄**：`改了什么` / `下一招` 用 `.wide` 跨列并换成 `textarea`，
   `改前 S` / `改后 S` 限宽 9rem —— 信息密度按内容分配，不是所有东西一样宽；
3. **动作行单独一行**（`.form-actions`）：填完 → 提交在视觉上有段落感，
   并把「只追加，写错也留痕」「盲测集只打分不调参」这类约束放在按钮旁边。

同时把控件尺寸统一（高度 2.5rem、圆角 .6rem、字号 .92rem、textarea 最小 4.75rem 可纵向拉伸），
并把全局 `label` 内部间距从 4px 提到 `--space-2`（7px）——这一条同时修好了所有页面的
「标签像贴在输入框里」。

### 全站审计：谁还没有样式

写了个一次性审计（类名来自 tsx 的 `className`，与全部 CSS 求差集，跳过工具类），得到 10 个
有语义但零规则的容器类。补了 7 个真正需要布局的：`.adversary-workspace`（grid gap）、
`.cluster-expectations-row`（两列 + padding）、`.page-size`、`.reader-return`、
`.release-panel`、`.merge-impact`、`.score-authenticity / .score-undecided / .verification-coverage`。
剩下 3 个（`.archive-heading`、`.score-*` 之外的两个）只作语义钩子，子元素已有样式，不动。

守卫：`test/a11y-contrast.test.mjs` 加到 **21 项**，新增「`.adversary-form` 必须是 grid 且有 gap」与
「`label` 间距必须是 `--space-2`」，坏掉即红。

**未验证**：真实浏览器目视（用 dist CSS + 类名核对，未截图）。

---

## 数据层收口：timeout 进共享层 + 全站引用纠正

### 一、timeoutMs 归位

`useApi(path, {pollSeconds, enabled, timeoutMs})`，默认 20000。超时统一抛
`ApiTimeoutError` 并转成人话「请求超时（20s），可重试」——不再由每个页面自己决定等多久。
原来 security / lab 各自写 `AbortSignal.timeout(8000)`、别的页面干脆没有超时，
「一个接口该等多久」变成了页面的即兴发挥。现在各页只在自己确有理由时传：
lab 的字段字典与发布签名传 8000（本就该毫秒级返回）。

### 二、迁到 useApi 的页面（累计）

| 页面 | 接口数 | 说明 |
| --- | --- | --- |
| 对抗攻防 | 4 | 存活率 / 台账 / 盲测集 / 趋势 |
| 硬件一致性 | 3 | 资产列表 / 漂移 / 核集家族 |
| 硬件簇 | 1 | 列表（重算后 invalidate 再 refresh） |
| 指纹安全 | 3 | 报告 / 基线 / 发布签名 |
| 验收工作台 | 3 | 验收单 / 字典 / 发布签名 |
| 资产管理 | 2 | 报告页 / 计数（筛选变即重取） |
| 身份分布 | 1 | 全库统计 |
| 设备画像 | 1 | 保留「画像与报告必须对得上」的校验 |

### 三、两个被修掉的真问题

1. **`reports.ts` 行尾混乱**：79 个 CRLF 与 79 个 LF 混在同一个文件里。已统一为 LF。
   混用的直接后果是 git diff 噪声与 `gofmt`/编辑器的行尾提示不一致。
2. **请求层引错模块**：17 个文件写的是 `from './console'`，而 `console.tsx` 里装着
   构建/下载/设置三页的代码。从那里引 `request`，等于把这三页拖回每个页面的 chunk ——
   **上一轮的懒加载等于白做**。全部改为 `from './console-api'`。

第 2 条现在有守卫：`test/a11y-contrast.test.mjs` 断言「除 console.tsx 外，任何文件都不得
`from './console'`」，坏掉即红。

### 四、仍然手写请求的地方（有意保留）

`device-assets.tsx`、`report-picker.tsx`、`channel-coverage.tsx`、`model-reference.tsx`、
`stats.tsx`、`observation-panel.tsx`、`asset-merge.tsx`、`console.tsx`。
这些页面的取数要么带游标分页（自己维护 cursor 栈）、要么是「提交后才查」的形态，
硬塞进 useApi 会把分页状态藏进缓存键里，反而更难读。**迁移不是目的，减少重复才是。**

### 五、验证

| 项 | 结果 |
| --- | --- |
| `npx tsc --noEmit` | 零错误 |
| `npm test` | **210 通过 / 0 失败**（含 22 项前端守卫） |
| `npm run build` | ✓，`index` 179.37 kB / gzip 64.60，`console` 13.88 kB / gzip 5.08（仍独立成包） |
| `go vet` / `go test ./...` | 干净 / 全过 |
| `e2e_check.py` / `security_check.py` | 37 PASS / 32 PASS |

### 一页纸导出（资产级）

S 看板是横向对比（哪台最惨），而拿给人看的材料需要纵向完整（这一台到底干了什么）。
所以每行加了一个「一页纸」按钮，导出一份 Markdown：资产编号、报告数、**身份数 vs 核集数**、
S 的最近/最差/均值、它演过的每一个身份、实测核集、通道明细（含真相层），
以及**单独一节列出没参与判定的通道** —— 不写那一节，等于把「没验」说成「验过了」。

纯前端生成，不加接口、不加表：数据本来就在 GET /api/admin/adversary/survivability 的响应里。
