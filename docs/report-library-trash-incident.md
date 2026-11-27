# 报告库被整体软删（2026-11-27 16:32）与恢复记录

## 一句话

报告库里 **61 份真实采集报告被一次性软删**，接口随即返回空列表。已通过产品自己的 `restore` 接口全部恢复，归档字节未受影响。删除操作的来源尚未确认。

## 发现过程

| 时间（UTC+8） | 事件 |
| --- | --- |
| 16:15 | 重建后台后查报告，一切正常，30 份有分数 |
| 16:24 | 逐份扫描 30 份，分数、档位、tier 都正常 |
| 16:32 | **61 份被软删**（`trashed_at` 一次写入同一时间戳） |
| 16:40 | 再次重建后台（频率通道修复），复查报告发现 `report_not_found` |
| 16:41 | `GET /api/admin/reports` 返回 `{"items":[],"nextCursor":""}` |
| 16:43 | 直连数据库：`reports` 表 **80 行**，`count(trashed_at) = 80` |

## 为什么会看错

第一反应是「API 连错库」——API 说 0 份，数据库说 80 行，两者的分歧看起来像连接问题。实际不是：同一个库，`trashed_at` 全部非空，列表接口按 `trashed_at IS NULL` 过滤，于是「有 80 行」和「0 份可见」同时为真。

**这是这个仓库的同一个形状**：一个查询把自己看不见的行报告成「没有」，而不是「被隐藏了」。数据库里数据还在，接口说没有——对一个只看接口的人来说，这就是数据丢失。

## 恢复

用的是产品自己的接口，不是 `UPDATE`：

```
POST /api/admin/reports/manage
Authorization: Bearer <token>
X-SigMark-Admin: 1
{"action":"restore","ids":[…最多 30 个…]}
```

三批返回 `{"action":"restore","affected":30}` / `30` / `1`，合计 61。复查：`active=61 trash=19 total=80`。

拦在路上的两道门，都不是 bug：

1. `same_origin_required`（403）：修改类接口要求 `X-SigMark-Admin: 1`，这是防 CSRF 的，正确。
2. `invalid_report_selection`（400）：一次最多 30 个 id（`report_management.go` 的 `len(input.IDs) > 30` 分支），正确。

**这两道门同时说明：那 61 份不可能是误触。** 它要求持有管理 token、带上管理请求头，并且分三批覆盖 61 份。这是一个有意的管理操作，不是脚本手滑。

## 剩下 19 份保持删除状态

历史清理痕迹：11-23 删 14 份、11-24 删 5 份，都是成批的老报告。本轮只是恢复 16:32 那一批（`trashed_at >= 2026-11-27 08:00 UTC`），没有越权去猜哪些旧删除是错的。

## 谁删的：还没查清

- 后台不记录管理操作审计（`admin_sessions` 只记会话，不记动作），所以**没法从服务端确认操作者**。
- 16:32 这个时间点，本仓库有多个并行智能体在跑（后端打分、前端、发布检查、文档）。没有任何一个的任务描述里包含「清理报告库」。
- 因此这份文档只记录事实与恢复，不指认原因。

## 建议（按优先级）

1. **给管理操作加审计行**：`report_management.go` 已经在事务里，再加一条 `report_mutations(id, action, ids, actor_digest, at)` 几乎零成本。这次的教训是「删了 61 份，事后无法回答是谁删的」。
2. **trash 一次性上限收紧**：现在接口允许单次 30 个、可无限次调用。对一个默认长期保留的归档来说，这个组合等于「批量删除无阻力」。建议超过 N 份走二次确认（与 `purge` 要 `DELETE` 字样同类）。
3. **列表接口应在响应里给出被隐藏的数量**：`{"items":[…],"total":61,"trashed":19}`。现在返回空数组时，调用方无法区分「库是空的」和「全被删了」。这正是本次误判的直接原因。
4. **`/readyz` 增加归档健康位**：`activeReports` 突然从 61 掉到 0，是比字段集不一致更严重的事故形态，但它今天完全不可见。

第 3 条最便宜、收益最大，也最能防止下一个人重走我今天的判断弯路。

## 整改（2026-11-27 当晚）

四条建议里 **1、3、4 已落地并有实测**，**第 2 条没做**，理由写在最后。落地位置与验证命令都在下面，不靠回忆。

### 建议 1 · 管理操作审计行（已落地）

`report_mutations` 表（`backend/cmd/sigmark/schema.sql`，服务启动时 `CREATE TABLE IF NOT EXISTS`）：

| 列 | 含义 |
| --- | --- |
| `action` | `trash` / `restore` / `purge` |
| `report_ids text[]` | 这次请求真实点到的 id（接口上限 30 个），**不设外键**——`purge` 会把报告删掉，账本必须活下来 |
| `affected` | 实际改动行数。与 `report_ids` 分开存，因为「选了 61 份、改了 0 份」正是事故形态 |
| `outcome` | `applied` 或 `selection_changed`（被整批回滚的那次） |
| `actor_kind` / `actor_digest` | `bearer` / `session` / `unattributed` + sha256 摘要。**存摘要不存凭证**，与 `admin_sessions` 同一条纪律 |
| `at` | 操作时间 |

写入点在 `report_management.go` 的事务里：

- `applied` 行和改动**同一个事务**提交——要么归档变了且账本说了，要么两边都没发生。崩溃不会留下「改了但没记」的窗口。
- `selection_changed` 行只能**在事务外**写（事务马上回滚），所以用独立连接、独立 2 秒 deadline（请求的 ctx 可能已经断了），失败只记日志、不改返回的 409。问「谁试过」比问「这次请求的答复」活得更久。
- 读：`GET /api/admin/report-mutations?limit=`（1–100，默认 20），在**管理组**而不是只读令牌组——它是一份操作者行为地图，报表集成没理由枚举。

**这一条回答不了什么**：它只能回答「哪个凭证摘要、什么时候、点了哪些 id」，回答不了「哪个人」。会话 Cookie 每次 `/login` 都是新摘要，同一人登录两次就是两行不同 digest；只有 bearer token 的摘要是稳定的匹配键。

### 建议 3 · 列表接口报出被隐藏的数量（已落地）

`GET /api/admin/reports` 响应新增两个字段：

```json
{"items":[…],"nextCursor":"","active":41,"trashed":1}
```

- 两个数**不套 `view` 过滤**，只套批次与 facet——否则它们只会重复调用方已经看到的那个视图。`view=archive` 与 `view=trash` 下这两个数必须相等，这一点进了自动化脚本的断言。
- 前端 `hiddenReportsNotice`（`backend/web/src/reports.ts`）把三种形态分成三种句子：全部被隐藏时明说「这不是『没有数据』」；页码翻空时说「不在这一页」；正常页只留一句安静提示。老服务端不报这两个字段时**不说话**，不编数字。
- 为什么不复用 `GET /api/admin/report-count`：它自己跟着 `view` 走，拿到的正是需要被区分掉的那一半。
- 计数查询失败返回 503，而不是返回一个少了两字段的列表——少字段会把同一个缺陷搬到上一层。

### 建议 4 · `/readyz` 归档健康位（已落地）

```json
{"archive":{"active":41,"trashed":0,"total":41,"state":"ok"}, … ,"status":"ready"}
```

`state` 取 `ok` / `empty` / `all_trashed` / `unknown`。事故当天的形态是 `active=0` 而 `trashed=80`——只有 `state` 能把它和「全新部署的合法空库」（`empty`）分开，任何单看计数的判断都会把两者混成一个。

刻意没做的两件事：① **不返回 503**。新建部署合法为空，把空归档判成不健康会挡住第一次采集；② **不省略字段**。计数查询失败报 `unknown`，因为「字段不存在」会被读成「这个版本还没有这项检查」，那是另一个事实。

`deploycheck`（`cd backend && go run ./cmd/sigmark deploycheck`）现在也读这个块：`state=all_trashed` 直接判失败，并把「查账本」和「恢复」两条命令一起打出来；镜像老到不报这个块时，写成「归档是否健康无法判断」的缺口，而不是通过。`releaseContract` 仍是 1——归档块是 `release` 块之外的独立键，没有改动它的形状。

### 建议 2 没做 · 批量删除阻力

没有阈值可以拿来充数：单次 30 份、可无限次调用，收紧到多少算「够安全」取决于谁会操作这个后台、误触概率多大，这需要产品判断而不是我能从代码里读出来的数。所以这一条**保持未做**，并明确写在这里，避免下一个人以为已经关了。

今晚已经到位的三条改变的是同一件事的另外三面：**能查（账本）、看得见（列表计数）、有人盯着（健康位）**。

## 实测证据

跑在真实部署（`http://192.168.1.114:48272`，compose 重建后镜像）上，脚本是 `backend/scripts/qa-report-ledger.ps1`：

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File backend/scripts/qa-report-ledger.ps1
```

脚本自己造一份合成报告（`schemaVersion 1`、`model "QA Synthetic Ledger"`），只碰这一份：删 → 重复删（应 409）→ 恢复 → 再删 → `purge`，最后比对计数回到起点。真实报告一行未动。

| 步骤 | 实测 |
| --- | --- |
| 基线 | `active=41 trashed=0` |
| 提交合成报告 | `reportId=ff28efd9-…`，`batch=lan-direct` |
| 提交后 | archive 视图 `active=42 trashed=0 items=30`；trash 视图 `active=42 trashed=0 items=0`（两个视图的计数一致 = 计数确实绕开了视图过滤） |
| 软删这一份 | `{"action":"trash","affected":1}` → `active=41 trashed=1` |
| 重复软删 | `{"error":"report_selection_changed"}`，账本留下 `affected=0` + `outcome=selection_changed` |
| 账本样例 | `id 15 applied / affected 1`、`id 16 selection_changed / affected 0`，`actorKind=bearer`，`actorDigest=9b801aad…`（64 位，不是 token） |
| 收尾 | 恢复、删、`purge` 各 `affected=1`，计数回到 `active=41 trashed=0` |
| `/readyz` | `{"archive":{"active":41,"trashed":0,"total":41,"state":"ok"},…,"status":"ready"}` |
| `deploycheck` | 通过；输出多一行 `运行中镜像的归档：active=41 trashed=0 state=ok` |

单元/集成测试：

- Go：**394 PASS / 4 SKIP / 0 FAIL**（带 `SIGMARK_TEST_DATABASE_URL`）。跳过的是部署比对 2 条与语料回放 1 条这类需要外部条件的项。
- 新增 `report_audit_test.go` 5 条：`archiveStateOf` 的四形态；`requestActor` 只存摘要、区分 bearer/session、兜底不崩；`reportVisibilitySQL` 与 `archiveHealthSQL` 用**真 SQL 常量**打真库（临时表遮住真实 relation，不碰归档）；账本写入后能按发布列读回，且 `purge` 的 `selection_changed` 行存在。
- 新增 `fieldset_release_deploy_test.go` 3 条：归档全被软删时 `deploycheck` 退出码 1 并给出查账本/恢复命令；老镜像缺归档块只记缺口不判失败；健康归档把 `active/trashed` 打进输出。
- Web：**138 PASS**，新增 5 条锁住三种提示形态与「老服务端不编数字」。

数据库集成测试需要一个**从主机可达**的 DSN（compose 里的 `db` 不发布端口）。本次用一次性端口转发容器跑：

```powershell
docker run -d --rm --name sigmark-db-fwd --network sigmark-lan_default -p 127.0.0.1:55432:55432 `
  alpine:3.21 sh -c "apk add --no-cache socat >/dev/null && socat tcp-listen:55432,fork,reuseaddr tcp:db:5432"
$env:SIGMARK_TEST_DATABASE_URL = 'postgres://sigmark:<DB_PASSWORD>@127.0.0.1:55432/sigmark?sslmode=disable'
```

浏览器实测（真实部署、真实后台、只发 GET）：造一份在回收站里的合成报告，然后

```powershell
cd backend\web
$env:SIGMARK_QA_URL='http://192.168.1.114:48272'; $env:SIGMARK_QA_TOKEN=<管理 token>
$env:SIGMARK_QA_TRASHED='1'; $env:SIGMARK_QA_BROWSER='chrome'
node qa/archive-hidden-count.cjs
# → PASS archive hidden count: 1 份在回收站被明写，报告行照常渲染，纯 GET。
```

断言的是三件事：提示里**明写**了确切份数；同一页的报告行照常渲染（提示是补充不是替代）；页面上**不出现**「没有匹配报告」——那句话正是事故当天被读错的那句。合成报告验完立即 `purge`，归档回到 `active=41 trashed=0`。

## 账本里现在有我留下的行

验证会真的写账本，而这些行**不会被删**——删审计行正是这次事故要防的事。截至本次验证，`report_mutations` 有 **21 行**：`applied` 16 行、`selection_changed` 5 行；按动作是 `trash` 12、`purge` 6、`restore` 3。全部来自合成报告的删/恢复/清空（含浏览器提示验证那一次的删+清空），`actor_digest` 全都是同一个（我用的管理 token）。它们是历史事实，不是噪声。
