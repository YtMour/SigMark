# 重构验收清单（A/B 与重放的正确用法）

这份清单是从 2026-12-09 那一天的重构里长出来的：那天拆了 **22 个大文件**
（`score.go` 3667 行 → `score.go` 552 行，一路到 `score-panel.tsx` 158 → 3 个文件），
中间踩过、也抓到过几类具体的错。

写下来是因为：**同一个错误在不同文件上会重复出现**，而每次都要重新想一遍该用什么证据，
就会有人用「跑几个例子」冒充验证。

---

## 一、先分清两种证据

| 证据 | 能证明什么 | 不能证明什么 |
| --- | --- | --- |
| **离线重放**（`SIGMARK_REPLAY_*` + `TestScoreReplayOffline`） | 「判定产物没变」：value / band / coverage / deductions / gaps | 不在判定链上的函数；**顺序**（写盘前会 `sort.Strings`）；文案字段（`Detail` 之类不进重放） |
| **自建 A/B 快照** | 「这个函数/组件的输出没变」：可以对任意函数、任意字段、含顺序 | 整条链的其它环节 |

**两者不能互相替代。** 2026-12-09 拆 `axis_behavior` 时就遇到了：重放只能证明扣分集合与分值，
证不了顺序；于是另外探了排序**之前**的 `scoreAssembleAxes` 状态才算过。

---

## 二、动手前先确定「这条路径有没有被重放覆盖」

判断方法：看你要拆的函数是否出现在 `buildDeviceScoreForFieldSet` 的调用链上。

已知**不被覆盖**的（都需要自建 A/B）：

- `romcheck`（`rom_diagnose.go`）——只走 CLI 与 HTTP
- `cluster_store`（分簇与落库）
- `Parameter.valid` 与 `Report.valid`（上报校验）
- `evidence-log-verify`（离线证据日志 CLI）
- `core_family` / `identity_summary`（聚合端点）
- `surviveAggregate`（对抗存活汇总）
- 前端任何 `.tsx` / `.ts` 组件

已知**被覆盖**的：`profileSignals`、`declarationAxis`、`behaviorAxis`、`usageAxis`、
`attestationEvidence`、以及判定链上调用的各条判据。

---

## 三、A/B 快照的四种正确形态（按被测对象选）

1. **纯函数**：把拆分前实现抄成 `legacyXxx`，用矩阵/语料跑新旧两遍，比 `json.MarshalIndent` 后的字节。
   - 矩阵优先于例子：`protocol_catalog` 用了 **254 键 × 5003 值 = 1,270,762 组**，
     它抓到过一次真实的**协议放宽**（device 代号正则被误用成 model 的）。
   - 工装必须是**临时文件**，跑完删除；回话里贴出哈希与用例数。

2. **CLI**：先构建旧二进制，用同一批语料分别拉起新旧两份，比 **stdout / stderr / 退出码**三条通道。
   - `evidence-log-verify` 用了 46 个用例、92 条输出流，全部逐字节相同。

3. **HTTP 端点**：用 `httptest` 打真实 handler，落盘原始响应字节。
   - `field_dictionary` 那次比的是 **51,856 字节的完整端点响应**。

4. **React 组件**：esbuild 静态渲染新旧两遍，逐字节比 markup；**并钉「必须出现的文案 token」**，
   防止两边都空也算相同。
   - `assets.tsx` 16 组场景 94 个比较项 + 30 处分支标记；`score-panel` 29 组场景。

---

## 四、四类必须自查的坑

1. **工装自己有 bug**：`protocol_catalog` 第一次红是工装把 case 标签也机械改名了。
   → 红了先怀疑工装，但**不许改断言迁就**，要查清是谁错。
2. **跨文件比字节偏移**：`challenge_binding_test.go` 改成「拼整个包」后，`reset < classify < assign`
   的偏移比较毫无意义。→ 顺序比较必须在**同一个文件内**。
3. **测试按名字读单个源文件**：那一天出现 **13 处**。`TestNoTestPinsASingleSourceFile` 在盯，
   改法是 glob 枚举一类文件，不是改断言。
4. **工具自己退化**：给扫描器加「数据型不参与打分」后跑出 178 个数据型（应为个位数）。
   → 任何「收紧/放宽检查」的改动，都要**复核输出量级**。

---

## 五、每次拆分的最小验收

```bash
cd backend && go build ./... && go vet ./cmd/sigmark && go test ./... -count=1
SIGMARK_REPLAY_IN=backend/var/report-bodies.json \
SIGMARK_REPLAY_OUT=backend/var/replay-<name>.json \
  go test ./cmd/sigmark -run TestScoreReplayOffline
Get-FileHash backend/var/replay-refresh.json, backend/var/replay-<name>.json -Algorithm SHA256
```

四次发版时的 App 侧另加：`assembleDebug` 带 `-PSIGMARK_LAN_URL`、
核对 `BuildConfig` 三行、`build_worker.py --publish`、`GET /api/downloads/current` 核对
version / versionCode / **sha256**。

---

## 六、行数不是目标

`god_module_scan.py` 的阈值（行 800 / 最长函数 120 / 函数 40 / 声明 30）是**提示**不是 KPI：

- **数据/配置型长文件不动**：注册表登记表、原因码常量表、SoC 档位表——拆开只会把同一张表摊散，
  而顺序往往就是语义；
- 该拆的信号是「**一个函数吃掉全文**」与「**几十个互不相关的函数挤在一个文件里**」；
- 切两块会超行数上限时，**切三块并说明**，不要删掉「为什么这么写」的注释来凑数。
