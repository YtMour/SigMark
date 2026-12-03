# 测试、压力与安全：三支脚本与它们测出来的东西

三支脚本都在 `backend/scripts/`，都只用标准库（环境里不保证有 requests），
都从 `backend/.env` 读地址与令牌，末尾退出码可直接进 CI。

| 脚本 | 回答什么 | 当前结果 |
| --- | --- | --- |
| `e2e_check.py` | 部署后的服务是否按文档在干活 | 26 PASS / 0 FAIL |
| `load_test.py` | 延迟分布、限流是否真在拦、压力下会不会坏 | 全部判定通过 |
| `security_check.py` | 我们以为关着的门，是不是真的关着 | 32 PASS / 0 FAIL |

跑法：

```powershell
cd D:\SigMark\backend
python -B scripts/e2e_check.py
python -B scripts/load_test.py --out output/load-report.json
python -B scripts/security_check.py
```

## 一、端到端（e2e_check.py）

它与 Go 单元测试分工明确：Go 测试证明**函数**对（进程内、假库、假 HTTP）；
这支脚本证明**部署后**对（真库、真令牌、真限流、真 JSON 形状）。

覆盖：健康检查、管理端鉴权、分页、rom-review（GET 与已知反例）、
安装键冲突与拆分预演（必须 `dryRun=true`）、证据公钥与包签发、透明日志
（列表 / checkpoint / 收录证明 / 一致性证明）、资产漂移、ROM 产物绑定
（字段在字典里且 observer=DECLARED、`reportsWithArtifact + reportsWithout == reportsTotal`、
空通道必须被显式标出）。

其中一条值得单独说：**收录证明用 Python 独立重写的树算法验一遍**。
Go 生成路径、Python 重算根，两种语言两份实现给出同一个根，才算证明了「路径是对的」；
只用同一段代码自证等于什么也没证明。反过来，这也验证了 `canonicalEvidenceJSON`
的规范化规则（尤其是「不转义非 ASCII」这一条）没有被我理解错。

## 二、压力（load_test.py）

### 一个必须纠正的测法

第一版用「6 并发、不加控速」当稳态档，测出成功率 21.7%。那不是服务能力，
而是在复述限流器工作正常：每个请求 10ms，6 并发等于要求 600 rps，是 6 rps 额度的 100 倍。

改成**按目标速率发**（`--steady-rps 4`，并发只用于补位）之后：

```
稳态：120 请求 / 4 rps / 4 并发补位
  成功 120/120（100%）  429=0  5xx=0  传输错误=0
  p50 39ms  p95 814ms  p99 825ms

冲击：300 请求 / 40 并发（刻意超限）
  成功 21  429=279  5xx=0
  p50 14.5ms  p95 98ms  p99 932ms

压后 /readyz：200，4.0ms
```

判定：5xx 必须为 0；无传输错误；稳态成功率 ≥95% 且 p95 <3s；
**冲击档必须出现 429**（挡不住才是问题）；压后服务必须恢复。

### 测出来的真问题：`core-families` 慢 26 倍

稳态档 p95 814ms 说明有端点是长尾。逐端点量了一遍：

| 端点 | 三次耗时（ms） |
| --- | --- |
| `/api/admin/reports?limit=20` | 47.7, 32.3, 31.1 |
| `/api/admin/core-families` | **805.7, 773.8, 793.5** |
| `/api/admin/field-coverage` | 61.6, 40.1, 34.3 |
| `/api/admin/asset-identity/conflicts` | 47.2, 38.5, 37.1 |
| `/api/admin/asset-identity/split-preview` | 48.7, 54.0, 57.2 |
| `/api/admin/evidence-log?limit=50` | 3.5, 26.0, 3.0 |

`EXPLAIN (ANALYZE, BUFFERS)` 定位到根因：

```
Nested Loop (actual time=0.509..818.799 rows=11510 loops=1)
  Buffers: shared hit=58471
  ->  Seq Scan on reports r (actual time=0.009..0.149 rows=53)
  ->  Function Scan on jsonb_array_elements p (actual time=0.193..0.218 rows=217 loops=53)
```

53 份报告里每份 217 个参数，`LATERAL jsonb_array_elements` 展开成 11,510 行，
而聚合键 `p->>'group'||'.'||(p->>'key')` 对每个元素都要重新 detoast 那个被压到 TOAST 的数组
（58471 次 buffer hit）。**成本与参数个数成正比，而不是与报告数成正比**——所以报告库再小也慢。

这不是「优化一下」的事，而是这个查询的形状问题。**已修（见下），改法是三案里的第三种形态**：
不改 schema，只把数组先物化。核心在于 `jsonb_array_elements` 在 `FROM` 里是 ValuePerCall SRF，
每输出一个元素就重新求值实参表达式，所以同一份 TOAST body 被 detoast 了约 217 次；把
`body->'parameters'` 放进必须显式 `MATERIALIZED` 的 CTE 之后，每份报告只 detoast 一次。

```sql
WITH src AS MATERIALIZED (
  SELECT id, asset_id, received_at, coalesce(body->'parameters','[]'::jsonb) AS params
    FROM reports WHERE trashed_at IS NULL AND asset_id IS NOT NULL
), folded AS (
  SELECT id, ..., jsonb_object_agg(p->>'group'||'.'||(p->>'key'), p->>'value')
         FILTER (WHERE p->>'group' IN ('system','cpu')) AS params
    FROM src, LATERAL jsonb_array_elements(src.params) p GROUP BY ...
)
```

实测（容器内 `EXPLAIN (ANALYZE, BUFFERS)`，交错 5 轮取中位）：

| | Execution Time | shared hit | Function Scan |
| --- | --- | --- | --- |
| 旧 SQL | 851.0 ms | 58 315 | 17 ms/loop，11 510 行 |
| 新 SQL | **25.8 ms** | **571** | 0.026 ms/loop |

接口实测从 **793 ms → 23.1 ms**（中位，同一实例）。结果一致性用双向 `EXCEPT` 差集确认：
两侧各 53 行、差集为空、md5 相同（`b25de307…`）。

`MATERIALIZED` 不能省：PG12+ 默认会内联 CTE，一旦内联计划就退回旧形状，性能又掉回去（代码注释里写了这一条）。

原本列的三条候选，现在只剩第一条仍有价值（把五个键在写入时投影到小表，能把成本压到真正的
O(报告数) 并让更多端点共用）；它需要改写入路径，本轮的收益/风险比不划算，留作备份方案。


### 第二轮：同一形状又出现两次

修完 core-families 后把所有管理端端点过了一遍中位延迟，又抓到两条同形状的慢查询：

| 端点 | 修前 | 修后 | 改法 | 输出一致性 |
| --- | --- | --- | --- | --- |
| /api/admin/repository-stats | **2271.9 ms** | **38.8 ms** | params AS MATERIALIZED 先物化 metrics/parameters 数组 | 结构完全一致（忽略 generatedAt） |
| /api/admin/rom-artifacts | 165.0 ms | **9.2 ms** | WITH src AS MATERIALIZED 再 CROSS JOIN LATERAL jsonb_array_elements(src.docs) | 结构完全一致 |

两次的根因和第一次一模一样：jsonb_array_elements 在 FROM 里是 ValuePerCall SRF。
所以新增了 query_shape_test.go 守卫：这三条 SQL 必须含 MATERIALIZED，并且不许再直接
在 body->'parameters' 上开 SRF。**这类回归不会报错**，只会让页面重新慢回一两秒。

同一轮还量到：/api/admin/reports?limit=20 36 ms、field-coverage 54 ms、asset-identity/split-preview 57 ms、
summary 58 ms、core-families 41 ms、adversary/survivability 43 ms、报告详情/画像/复测均 < 60 ms。
当前最慢的就是 
epository-stats 的 39 ms。

### 静态资源缓存

headers 中间件原来把所有响应（含静态资源）都设成 
o-store，于是**每次刷新都重新下载**
vendor(222 KB) + index(190 KB) + 用到的页面 chunk —— 而 Vite 产物文件名本来就带内容哈希。
现在 /assets/* 返回 Cache-Control: public, max-age=31536000, immutable，
index.html 等未哈希资源返回 
o-cache（升级后必须能立刻拿到新外壳）。实测响应头已生效。

## 三、安全（security_check.py）

判定原则：**用错误的状态码正确拒绝才算通过**；返回 500 也算失败，因为它意味着输入把
服务推到了未处理状态，可能连栈一起泄漏。

实测（32 项全通过）中的关键几条：

- 无令牌 / 错令牌 / **令牌放查询串** → 全部 401（令牌只认 Authorization 头，不会进访问日志）
- 只读令牌打管理端 → 401/403（未配置该变量时跳过并明说跳过）
- 报告 id 注入：`1 OR 1=1`、`1' UNION SELECT NULL--`、`../../etc/passwd`、5000 字符 id → 全 400
- 非法 JSON / 顶层不是对象 → 400；超 512KB → 413
- 只读端点 POST / DELETE → 405
- 响应头：`Server` 不暴露版本、管理端无通配 CORS、证据公钥响应不含任何 private/seed 字段
- 40 次密集调用 → 37 次 429、**0 次 5xx**，退避 2 秒后恢复 200
- 证据篡改：改动 `reportId` 一位后 signedDigest 必然不同；并用**真实二进制**跑 `evidence-verify`，
  未改动的包 exit=0、被改动的包 exit=1

最后一条是整套取证叙事的地基，所以它被单独再验一次（不只依赖 e2e 里的 Python 哈希比较）。

## 四、这套测试自己踩的两个坑（写下来免得下次再踩）

1. **测试自己的令牌**。`check_auth` 第一版忘了传 `token=None`，于是「无令牌被拒」这项
   实际带着令牌请求，拿到 200 后报了一个假 FAIL。
2. **测试自己撞限流**。安全脚本连发几十个请求，前面几组把突发额度用光，
   后面的「证据篡改」拿到 429 却读成「报告库为空」。修法是在请求层统一对 429 退避，
   而限流那一组显式关掉退避——它要的正是数 429。

## 五、还没覆盖的

- **Android 侧真机**：`assembleDebug` + 单元测试通过不等于真机结论。设备盐绑定
  （`AssetIdentityBindingTest`，4 用例）目前只有 JVM 测试，没有在真机上验证
  「换机后 key 轮换、旧 key 进 retired」。
- **并发写入**：压力测试只压了只读端点。报告写入路径有 advisory lock，
  但「同一资产并发入库」这个场景还没有专门的并发测试。
- **MCP 客户端的兼容性**：只在自写探针 + 进程内 JSON-RPC 往返上验证过，
  没有接第三方 MCP 客户端实测。
- **透明日志的删除语义**：「删 nonce = 遗忘」设计好了，但没有做端到端演练。
