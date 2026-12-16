<div align="center">

<img src="assets/banner.webp" alt="SigMark banner" width="100%">

<h1><img src="assets/icon.webp" alt="SigMark icon" width="34" valign="middle"> SigMark · 印迹</h1>

<p><strong>Android 设备采集与 ROM 验收工具</strong></p>

<p><a href="README.en.md">English</a> · <a href="docs/ARCHITECTURE.md">架构</a> · <a href="docs/HANDOFF.md">当前状态</a> · <a href="#文档地图">文档地图</a></p>

<p>
<img alt="License" src="https://img.shields.io/badge/License-Apache_2.0-3DA639?style=flat-square&logo=apache&logoColor=white">
<img alt="App version" src="https://img.shields.io/badge/App-1.43.1-7FE0C4?style=flat-square&labelColor=0B1418">
<img alt="Android 8.0+ (API 26)" src="https://img.shields.io/badge/Android-8.0%2B-3DDC84?style=flat-square&logo=android&logoColor=white">
<img alt="Field set" src="https://img.shields.io/badge/LAN%20field%20set-34-7FE0C4?style=flat-square&labelColor=0B1418">
<img alt="Docs" src="https://img.shields.io/badge/docs-54%20pages-4B5563?style=flat-square">
</p>

<p>
<img alt="Kotlin" src="https://img.shields.io/badge/Kotlin-2.2.20-7F52FF?style=flat-square&logo=kotlin&logoColor=white">
<img alt="Compose" src="https://img.shields.io/badge/Jetpack%20Compose-BOM%202025.10-4285F4?style=flat-square&logo=jetpackcompose&logoColor=white">
<img alt="Go" src="https://img.shields.io/badge/Go-1.25-00ADD8?style=flat-square&logo=go&logoColor=white">
<img alt="PostgreSQL" src="https://img.shields.io/badge/PostgreSQL-17-4169E1?style=flat-square&logo=postgresql&logoColor=white">
<img alt="React" src="https://img.shields.io/badge/React-19-61DAFB?style=flat-square&logo=react&logoColor=black">
<img alt="Docker" src="https://img.shields.io/badge/Docker%20Compose-ready-2496ED?style=flat-square&logo=docker&logoColor=white">
</p>

</div>

> **一句话**：把「这台设备**声明**自己是什么」「我们**实际读到**什么」「两者的差异能不能复现」变成一份可复查、可归档、可复测的证据包 —— 而不是一个「真 / 假」的结论。

<p align="center">
<img src="assets/screenshot-app.webp" alt="App 首页截图" width="340"><br>
<sub><b>App · 本机采集与判断</b>：12 类约 290 项，逐项带来源与状态；结论与依据同屏，受限项与异常分开。</sub>
</p>

<p align="center"><sub>真机截图，已裁掉状态栏与导航栏，不含地址、序列号或账号。</sub></p>

---

## 这是什么

SigMark 是一个**「应用视角」的 Android 设备采集工具**，配一套**自托管内网后台**做归档与核查。

它在手机上以**普通第三方应用权限**读取系统、内核、硬件、网络、安全等十几类参数，把每一条读数连同**来源、状态、采集时间**一起存档；用户自己选择某份报告上传后，后台拿归档数据**独立复算**一遍，给出可展开、可导出的证据链。

它最初是为了回答一个很具体的问题：**一台被改机工具改过的手机，哪些东西它改得动，哪些改不动？** 现在这套能力被做成通用工具：日常自检、ROM 刷机前后回归、二手设备验机、批量设备盘点都能用。

<p align="center"><img src="assets/evidence-channels.webp" alt="多条独立观察通道" width="85%"></p>

## 为什么需要它

Android 上几乎每一层「设备信息」都可以被改写，而**改写者改写的是同一层**。只看 `Build.MODEL` 和 `ro.product.device` 是否一致，能得到的结论只有「改得自洽」。

| 只看声明会怎么错 | SigMark 的做法 |
| --- | --- |
| `Build.MODEL` / `ro.product.model` 一致 ⇒ 认为设备是真的 | 同义核对只证明「改写是否完整」。它**不**判定物理硬件，这里也不会把它写成「验机通过」 |
| 读不到某个节点 ⇒ 认为「该值不存在」 | `RESTRICTED`（明确拒读）与 `UNAVAILABLE`（未上报）、`ERROR`（读取失败）、`NOT_ARCHIVED`（后台缺行）严格分开，绝不把「读不到」写成「没有」 |
| 一条通道矛盾就下结论 | 除属性声明之外，至少还有五类**互相独立**的实测通道（`/proc/cpuinfo` 微架构、内存多口径、EGL GPU 字符串、RRO overlay 构建产物、内核写入的 `cpu_capacity` 与 `CmaTotal`）。任一条冲突只提示「核对测试条件」，**不判定设备真伪** |
| 截图 / 复制粘贴当证据 | 每条读数带 `source`、`status`、`time`，报告可复测、可对比、可导出，旧报告不被新规则回写 |

所以这个项目里反复出现的一句话是：**给出证据，而不是给出判决。**

## 核心能力

| 能力 | 说明 |
| --- | --- |
| **本机采集** | 一键「整体获取」，12 类约 290 项：系统与固件、内核与 CPU、内存与存储、屏幕、电池、传感器、网络与 Wi-Fi、移动网络、安全与环境、应用与权限、相机音频外设、系统能力 |
| **状态语义** | 每项四态 `AVAILABLE` / `RESTRICTED` / `UNAVAILABLE` / `ERROR` 加来源说明；界面可只筛不可用项，点开看依据，长按复制数值 |
| **独立观察通道** | 属性声明之外的实测通道：CPU 微架构签名、内存多口径、GPU 驱动字符串、RRO overlay 镜像代号、`cpu_capacity` 算力权重、`CmaTotal` 连续内存池 |
| **本机判断** | 首页直接给「本次安全检查」结论与依据，区分「优先处理」和「待核对」；不把受限项说成异常 |
| **手动上传** | 采集与上传解耦：离线采集存本机，连回后台 Wi-Fi 后按时间/网络选报告，预览字段后再确认发送 |
| **归档与核查** | 报告入库即执行安全检查；仓库总览、设备档案、身份分布、字段覆盖、回收站、批量导出 |
| **复测与回归** | 命名基线 + 新样本复测 + 差异导出；ROM 刷机前后可对比同机变化、失值与受限原因 |
| **证据包** | 单份报告生成可签名、可离线校验的证据包（JSON），含字段来源、判定依据与版本信息 |
| **只读接口 / MCP** | 后台另有只读接口与 stdio MCP server，把归档能力开放给智能体与脚本 |

## 它是怎么工作的

```mermaid
flowchart LR
    A["📱 App<br/>普通应用权限<br/>采集 + 本机判断"] -->|"用户预览后<br/>手动确认上传"| B["🛡️ Go 后台<br/>字段集校验<br/>归档复算"]
    B --> C[("🐘 PostgreSQL<br/>报告 / 资产 / 台账")]
    C --> D["🖥️ Web 控制台<br/>档案 · 对比 · 证据包"]
    C --> E["🤖 只读 API / MCP<br/>给脚本与智能体"]
    D -.->|"复测建议"| A
```

1. **采集（设备侧）**：`Collector` 分模块读 `Build`、`Settings`、`ActivityManager`、`SensorManager`、`/proc`、`/sys`、EGL 与 `getprop`。读不到不是崩溃，是**一条带原因的状态**。
2. **本机判断（设备侧）**：同义字段两两比对加实测通道核对，得到「本次安全检查」的条目，每条都能展开看到用了哪些字段、为什么这么判。
3. **上传（用户决定）**：报告先落本机独立列表；上传需要用户手选并确认，展示「发到哪、发了多少项、是否关联设备档案」。
4. **归档复算（服务端）**：后台按 `fieldSetVersion` 校验并**独立复算**，不信客户端结论；版本不匹配整份拒收而不是猜。
5. **阅读与导出（浏览器）**：控制台按资产聚合，展示同机历史、身份分布、字段覆盖与证据包。

<p align="center"><img src="assets/data-flow.webp" alt="数据流" width="80%"></p>

## 技术栈

**客户端 · Android**

<p>
<img alt="Kotlin" src="https://img.shields.io/badge/Kotlin-2.2.20-7F52FF?style=flat-square&logo=kotlin&logoColor=white">
<img alt="AGP" src="https://img.shields.io/badge/AGP-8.12.3-02303A?style=flat-square&logo=gradle&logoColor=white">
<img alt="Compose BOM" src="https://img.shields.io/badge/Compose%20BOM-2025.10.00-4285F4?style=flat-square&logo=jetpackcompose&logoColor=white">
<img alt="Material 3" src="https://img.shields.io/badge/Material%203-757575?style=flat-square&logo=materialdesign&logoColor=white">
<img alt="Coroutines" src="https://img.shields.io/badge/Coroutines-1.10.2-6E4BFF?style=flat-square">
<img alt="minSdk" src="https://img.shields.io/badge/minSdk-26-3DDC84?style=flat-square&logo=android&logoColor=white">
<img alt="targetSdk" src="https://img.shields.io/badge/targetSdk-34-3DDC84?style=flat-square&logo=android&logoColor=white">
<img alt="compileSdk" src="https://img.shields.io/badge/compileSdk-36-3DDC84?style=flat-square&logo=android&logoColor=white">
<img alt="JDK" src="https://img.shields.io/badge/JDK-17-007396?style=flat-square&logo=openjdk&logoColor=white">
</p>

**后台 · 自托管**

<p>
<img alt="Go" src="https://img.shields.io/badge/Go-1.25-00ADD8?style=flat-square&logo=go&logoColor=white">
<img alt="chi" src="https://img.shields.io/badge/chi-v5.2.3-00ADD8?style=flat-square">
<img alt="pgx" src="https://img.shields.io/badge/pgx-v5.7.6-336791?style=flat-square&logo=postgresql&logoColor=white">
<img alt="PostgreSQL" src="https://img.shields.io/badge/PostgreSQL-17-4169E1?style=flat-square&logo=postgresql&logoColor=white">
<img alt="JSON API" src="https://img.shields.io/badge/API-REST%20%2B%20JSON-4B5563?style=flat-square&logo=json&logoColor=white">
<img alt="MCP" src="https://img.shields.io/badge/MCP-stdio%20server-8B5CF6?style=flat-square">
<img alt="CGO disabled" src="https://img.shields.io/badge/CGO-disabled-00ADD8?style=flat-square&logo=go&logoColor=white">
</p>

**控制台 · Web**

<p>
<img alt="React" src="https://img.shields.io/badge/React-19.1-61DAFB?style=flat-square&logo=react&logoColor=black">
<img alt="TypeScript" src="https://img.shields.io/badge/TypeScript-5.9-3178C6?style=flat-square&logo=typescript&logoColor=white">
<img alt="Vite" src="https://img.shields.io/badge/Vite-7.3-646CFF?style=flat-square&logo=vite&logoColor=white">
<img alt="Tailwind" src="https://img.shields.io/badge/Tailwind%20CSS-4.3-06B6D4?style=flat-square&logo=tailwindcss&logoColor=white">
<img alt="Radix" src="https://img.shields.io/badge/Radix%20UI-popover-161618?style=flat-square">
<img alt="lucide" src="https://img.shields.io/badge/lucide--react-1.79-F56565?style=flat-square">
</p>

**工程化与验证**

<p>
<img alt="Gradle" src="https://img.shields.io/badge/Gradle-wrapper-02303A?style=flat-square&logo=gradle&logoColor=white">
<img alt="Docker" src="https://img.shields.io/badge/Docker-3--stage%20build-2496ED?style=flat-square&logo=docker&logoColor=white">
<img alt="Compose" src="https://img.shields.io/badge/Docker%20Compose-2%20services-2496ED?style=flat-square&logo=docker&logoColor=white">
<img alt="Playwright" src="https://img.shields.io/badge/Playwright-1.65-2EAD33?style=flat-square&logo=playwright&logoColor=white">
<img alt="Go tests" src="https://img.shields.io/badge/Go%20tests-207%20files-00ADD8?style=flat-square&logo=go&logoColor=white">
<img alt="Kotlin tests" src="https://img.shields.io/badge/Kotlin%20unit%20tests-48%20files-7F52FF?style=flat-square&logo=kotlin&logoColor=white">
<img alt="Web tests" src="https://img.shields.io/badge/Web%20tests-47%20files-3178C6?style=flat-square&logo=typescript&logoColor=white">
</p>

## 快速开始

**要求**：JDK 17+、Android SDK Platform 36、Go 1.25+、Node 20+、Docker（后台）。

### 1. 构建 App

```powershell
.\gradlew.bat :app:assembleDebug :app:testDebugUnitTest
```

产出在 `app/build/outputs/apk/debug/app-debug.apk`。Windows 用 `.\gradlew.bat`，macOS / Linux 用 `./gradlew`。

> **debug 包必须显式传后台地址**，否则 LAN 链路**静默失效**（按钮能点、报告能生成、请求根本不发，且不报错）：
>
> ```powershell
> .\gradlew.bat :app:assembleDebug -PSIGMARK_LAN_URL=http://127.0.0.1:48272
> ```

### 2. 起后台

```bash
cd backend
cp .env.example .env      # 填 DB_PASSWORD / ADMIN_TOKEN / LAN_BIND
docker compose up -d --build
curl http://<LAN_BIND>:48272/healthz
curl http://<LAN_BIND>:48272/readyz    # 会报 fieldSet / dictionaryVersion
```

### 3. 跑测试

```bash
# Go：207 个测试文件（契约、限长、白名单挂载位置）
(cd backend && go test ./...)

# 控制台单测
(cd backend/web && npm ci && npm test)

# 浏览器回归（用系统 Chrome，不下载 Chromium）
(cd backend/web && npm run qa)
```

### 4. 发布到构建中心

App 内「检查更新」只读构建中心的已发布产物，**不是**本地 `app/build/` 里的文件：

```bash
cd backend
python -B scripts/build_worker.py import-apk <apk 绝对路径> \
  --origin http://<LAN_BIND>:<LAN_PORT> --name "<版本> <一句话>" --publish
```

> **顺序：服务端先升、App 后发。** 报告的 `fieldSetVersion` 大于服务端编译进去的 `latestFieldSet` 会被 400 拒收，所以旧服务端加新 App 会让每一份报告都失败；反过来安全。详见 [安装顺序](docs/INSTALL-ORDER.md)。

## 常见问题

**上传一直失败，提示「报告未通过校验」？**
先比对 App 侧的字段集与后台 `GET /api/admin/field-dictionary` 的 `latestFieldSet`／`dictionaryVersion`，再看报告的 `capturedAt` 是否越界，最后才怀疑设备时间。字段集不一致时后台会**整份拒收**，而不是逐字段挑着收。

**App 里按钮都能点，后台却收不到报告？**
检查 debug 包是否带了 `-PSIGMARK_LAN_URL`。不传时 `BuildConfig.LAN_ORIGIN` 是空串，整条 LAN 链路**静默失效**：按钮可点、报告能生成、请求根本不发，也没有任何报错。

**某个字段显示「受限」，是 bug 吗？**
不是。`RESTRICTED` 表示路径存在但被 SELinux 或权限拒绝，记录 `errno` 才是正确行为；把它写成「不存在」才是缺陷（这正是 1.21.2 修掉的真实 bug）。

**实测通道与声明冲突，说明设备是假的吗？**
不是。冲突只表示需要核对测试条件 —— 刷机、虚拟化、机型改写都会造成同样的现象。SigMark 只给证据，不下真伪结论。

## 采集状态与边界

| 状态 | 含义 |
| --- | --- |
| `AVAILABLE` | 读到有效值 |
| `RESTRICTED` | 路径或属性存在，但当前应用被策略拒绝（带 `errno`） |
| `UNAVAILABLE` | 系统未上报、本 ROM 无此字段 |
| `ERROR` | 读取过程本身失败 |
| `NOT_ARCHIVED` | 后台判定归档缺行，**不是** App 写入的采集状态 |

**明确不做的事**（写在这里，免得被当成承诺）：

- 不给整机「真 / 假」评分或反欺诈结论；实测通道冲突只提示「核对测试条件」。
- 不用 ADB、root 或特权上下文读数冒充「App 能读到的值」；三个来源（App / ADB shell / root）分列，互不填充。
- 不做唯一设备标识，不上传序列号、账号、原始 IP、网关或 DNS 主机名。
- 不自动上传，不在后台偷偷采集；权限授权与上传互不触发。
- 不承诺覆盖率：字段可读性随 ROM、内核、SELinux 策略变化，受限项会如实记录而不是补齐。

## 隐私

采集默认**完全在设备本地完成**。报告含构建信息与可用的运营商/无线参数，只有用户在预览页确认、并选定接收方后才会发送；字段键、来源与详细原因留在可展开详情与导出里。

后台是**内网自托管**的：只接收用户确认过的最小化载荷，容器以非 root（uid 65532）运行、`read_only` 根文件系统、`cap_drop: [ALL]`。局域网 HTTP 不加密这一点在 App 的上传确认页里直接写明。

细节见 [网络诊断与隐私](docs/NETWORK-DIAGNOSTICS.md)、[内网试验手册](docs/LAN-PILOT.md)、[透明日志](docs/TRANSPARENCY-LOG.md)。

## 版本状态

| 层 | 当前 | 以什么为准 |
| --- | --- | --- |
| App | **1.43.1 (92)**，Android 8.0 / API 26 起 | [`app/build.gradle.kts`](app/build.gradle.kts) |
| LAN 协议 | 字段集 **34**，词典 `sigmark-lan-fields/25`，**246** 个固定键，单份上限 **270**（246 加最多 24 条动态分区行） | [`field_dictionary.go`](backend/cmd/sigmark/field_dictionary.go)、[`protocol.go`](backend/cmd/sigmark/protocol.go) |
| 判定规则 | `sigmark-score/10`、`sigmark-profile/10`、`sigmark-identity/2` | [`score.go`](backend/cmd/sigmark/score.go)、[`device_profile.go`](backend/cmd/sigmark/device_profile.go) |
| 已发布构建 | `1.43.1`（debug keystore 的 release 产物），15 279 323 B，`sha256=5f85975b…`，`signerSha256=e424900e…` | `GET /api/downloads/current` |
| 真机样本 | Pixel 6（改装机）与 Xiaomi MI 8（未改装，API 29） | [设备验证记录](docs/DEVICE-VALIDATION.md) |

> 逐版变更在 [版本记录](docs/RELEASE-NOTES.md)；当前待办与「已验证 / 未验证」的分界在 [交接页](docs/HANDOFF.md)。**不要**把这里的数字当实时值 —— 以构建配置与 `/readyz` 为准。

## 仓库结构

```text
SigMark/
├── app/                      # Android 客户端（Kotlin + Compose）
│   └── src/main/java/com/sigmark/app/
│       ├── collector/        # 采集器：SafeReader、/proc、/sys、EGL、属性快照
│       ├── security/         # 本机判断：身份一致性、硬件一致性、特殊权限
│       ├── lan/              # LAN 报告、字段投影、报告架、上传
│       └── model/            # 数据模型
├── backend/                  # 自托管后台（Go + PostgreSQL + React）
│   ├── cmd/sigmark/          # HTTP 服务、协议校验、判定规则、证据包
│   ├── cmd/sigmark-mcp/      # stdio MCP server（只读）
│   ├── web/                  # 控制台（React 19 + Vite + Tailwind）
│   ├── scripts/              # 构建中心、e2e / 安全 / 压测、QA 脚本
│   └── compose.yaml          # db + api 两服务
├── docs/                     # 83 篇设计与验收文档（索引见 docs/README.md）
├── assets/                   # README 展示素材（WebP）
└── tools/                    # 独立观察脚本（覆盖率、ROM、root 视角）
```

## 文档地图

| 想了解 | 读这个 |
| --- | --- |
| **全量文档索引**（83 份各管什么） | [docs/README](docs/README.md) |
| 架构与数据契约 | [ARCHITECTURE](docs/ARCHITECTURE.md) |
| 当前状态 / 交接（**先读这个**） | [HANDOFF](docs/HANDOFF.md) |
| 路线与优先级 | [ROADMAP](docs/ROADMAP.md) |
| 红队攻防路线（矩阵 / 反向索引 / fixture） | [RED-TEAM-ROUTE](docs/RED-TEAM-ROUTE.md) |
| 闭合蓝图（G1–G11 与 S 板通道） | [CLOSURE-BLUEPRINT](docs/CLOSURE-BLUEPRINT.md) |
| 采集字段逐集说明 | [FRAMEWORK-DIAGNOSTICS](docs/FRAMEWORK-DIAGNOSTICS.md) |
| 安全证据与判定口径 | [SECURITY-EVIDENCE](docs/SECURITY-EVIDENCE.md) |
| 真机验证记录 | [DEVICE-VALIDATION](docs/DEVICE-VALIDATION.md) |
| 内网部署与 API | [LAN-PILOT](docs/LAN-PILOT.md) |
| 后台与控制台 | [BACKEND-DESIGN](docs/BACKEND-DESIGN.md) · [WORKSPACE-UI](docs/WORKSPACE-UI.md) |
| 回归与对比 | [REGRESSION-WORKFLOW](docs/REGRESSION-WORKFLOW.md) |
| syscall 与原生边界 | [SYSCALL-BOUNDARIES](docs/SYSCALL-BOUNDARIES.md) |
| 已知缺陷总账 | [DEFECT-LEDGER](docs/DEFECT-LEDGER.md) |
| 版本记录 | [RELEASE-NOTES](docs/RELEASE-NOTES.md) |

## 参与贡献

- 先读 [`AGENTS.md`](AGENTS.md)：仓库协作约定（含「改 App 必须发布到构建中心」「投影层与协议层上限必须对齐」等硬规则）。
- **动判定逻辑之前先读 [缺陷总账](docs/DEFECT-LEDGER.md)**：只修同类错误中的一个实例不算修完。
- 改动采集或 JSON 契约要补单测，并跑 `.\gradlew.bat :app:assembleDebug :app:testDebugUnitTest`；真机结论和编译成功是两回事。
- 最终汇报区分**已验证 / 未验证**；Git 推送留给人工执行。
- 新增敏感标识或对外传输前，先更新用户提示与隐私文档。
- 接手或交接这个仓库时，先看 [交接页](docs/HANDOFF.md)，再从 [路线图](docs/ROADMAP.md) 选任务。

## 许可

[Apache License 2.0](LICENSE)。

---

<div align="center">
<sub>展示素材位于 <a href="assets/">assets/</a>：全部 WebP，合计约 120 KiB，首屏不会因图片变慢。</sub><br>
<sub>英文版：<a href="README.en.md">README.en.md</a></sub>
</div>
