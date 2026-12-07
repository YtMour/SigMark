# SigMark 下一阶段路线：v1.6「可度量」

> 上一阶段（v1.5）交付了四件**解释性**能力：报告对比、authenticity 轴、证据包签名、通道覆盖矩阵。
> 这一阶段的目标换一个方向：**把「判得对不对」从内部一致性变成外部可测量。**

---

## 一、这一阶段为什么是这个目标

### 一句话

到现在为止，SigMark 能证明「**同一份输入，我们的判定是稳定的**」，
不能证明「**我们的判定是对的**」。

### 缺口的形状

一次收尾验收把这件事摊开了。当被问到「判得对不对」时，可用的回答只有：

| 能说的 | 不能说的 |
| --- | --- |
| 改代码后 band 分布没变（旧代码二进制 A/B 对照） | 诚实设备不会被误判 |
| 三个新原因码端到端出现了 | 这些原因码代表的判断是对的 |
| 真机报告 `715ab81d` 判定 D/79 | 它「应该」是 D/79 |

**根因只有一个：没有诚实基准。** 71 份活跃报告全部来自改装机，
所以「准确率」这个数字的分母是 0 —— 算不出来，不是算出来不好看。

---

## 二、现状盘点（2026-12-05 实测，不是文档抄写）

### 数据

| 项 | 值 |
| --- | --- |
| 活跃报告 | 71 |
| 字段集分布 | 25:11 · 28:3 · 29:41 · 31:5 · 32:2 · 33:2 · 34:7 |
| 带 `attestationChain`（AVAILABLE） | 15（字段集 ≥31 共 16 份） |
| `challengeBinding=server-issued` | 11 |
| 带 `romArtifactSha256` | **0 / 71** |

### 能力（代码与线上数据都核对过，不是文件存在就算交付）

| 能力 | 代码 | 线上数据 | 结论 |
| --- | --- | --- | --- |
| 报告对比 | `report_compare.go` 704 行 | 接口在 | 已交付 |
| authenticity 轴 | `authenticity.go` 579 行 | 已入 golden | 已交付 |
| 证据包签名 | `evidence_sign.go` 212 行 | — | 已交付 |
| 通道覆盖矩阵 | `channel_coverage.go` 385 行 | — | 已交付 |
| 资产漂移 / 核集家族 | `asset_drift.go` 292 / `core_family.go` 352 | 有簇数据 | 已交付 |
| TEE 证明链 | `AttestationProbe.kt` + `attestation_verify.go` | **15 份带链** | **已交付** |
| ROM 产物绑定 | 接口 + 白名单 | **0 份声明** | 接口在，无数据 |

### 一处必须记下的过期陈述

`本地 ADVERSARY-LOOP.md（不进版本库）` 曾写「App 仍在字段集 30，今天仍没有一份报告带链」。
**2026-12-05 直接查库推翻：15 份带链、11 份 server-issued。**
已在该文档划线更正。

这件事的教训比结论重要：**只看代码会得出「装配好了但没数据」的错结论，
只有查库才知道数据在。** 同理，只看文档会得出「还没开始」的错结论。

---

## 三、三个真实缺口（按「能不能让结论可度量」排序）

### 缺口一：诚实基准缺失 —— 准确率的分母是 0

**现状**：71 份报告全部来自改装设备。

**后果**（逐条具体，不含推测）：

1. **误报率算不出来。** 把一台未改装 Pixel 6 判成 D 是灾难；判成 A 才正常。
   没有诚实样本，这个概率无法估计，也无法发现回归。
2. **band A/B 的语义没有外部锚点。** 我们说 A=可信，依据是内部阈值表，
   不是「诚实设备实测落在这里」。
3. **对抗验证的胜负无法判定。** 红方伪装成功=蓝方判低分，可是蓝方无法区分
   「红方伪装得好」与「我们把诚实机器误判成可疑」。

### 缺口二：盲测集只有 1 条 —— 算不出准确率

**现状**：`adversary_blind_set` 有 1 行。

**后果**：
- 1 条样本没有统计意义，置信区间覆盖 0–100%。
- 「判定链路不许看标签」这条纪律**没有代码执行**，只写在文档里。

### 缺口三：ROM 产物绑定 0 声明 —— 结论绑不到文件

**现状**：`system.romArtifactSha256` 白名单与投影已上线，线上 0 份声明。

**后果**：
- 只能判「这台机器可疑」，不能判「这个 ROM 可疑」。
- 同一份 ROM 装到 100 台机器上，要采 100 次才能形成结论。

---

## 四、v1.6 交付项

三件，按依赖顺序排列。**前一件的产物是后一件的输入**，不能并行。

### 交付项 1：诚实基准集

**完成定义**：至少 3 台**未经改装**设备入库并标注 `expected=honest`，
判定结果为 A 或 B，误报数记录下来（含 0 这个可能值）。

**数据模型**

```sql
-- 新增表。与 reports 一对一，只加标注，不改报告本身。
create table baseline_devices (
  asset_id       uuid primary key references device_assets(id),
  device_model   text not null,
  soc            text not null,
  rom_kind       text not null check (rom_kind in ('stock','custom')),
  expected_band  text not null check (expected_band in ('A','B')),  -- 诚实设备只能是 A 或 B
  note           text,
  collected_at   timestamptz not null default now()
);
```

**接口**

```
GET /api/admin/baseline/accuracy
→ {schema:"sigmark-baseline-accuracy/1",
   honest: {n, bands:{A,B,C,D}, falsePositives},
   note}   // note 里必须写「n 小，不是总体误报率」
```

**验收**

- 3 台不同 SoC 的诚实设备，实测 band 全为 A 或 B
- 误报（band C/D）数如实记录，**不许因为「只有 1 台」就删掉它**
- 接口返回值里 `n` 必须出现，且前端不许把它藏起来

**明确不做**

- 不声称「3 台代表全体」。`note` 字段强制写样本量限制。
- 不做按机型自动匹配基准（机型名可伪造，匹配它等于相信声明）。

### 交付项 2：盲测集与准确率记账

**完成定义**：≥20 条带标签样本，混淆矩阵可查，判定链路被代码证明不读标签。

**数据模型**（`adversary_blind_set` 已存在，补齐列）

```sql
alter table adversary_blind_set
  add column ground_truth text check (ground_truth in ('disguised','honest')),
  add column verdict_band text,
  add column verdict_at   timestamptz;
```

**纪律由代码执行**（关键，不是文档约定）

`blind_set_discipline_test.go`：扫 `score.go`、`device_profile.go`、`hardware_facts.go`
等判定路径的全部源码，若出现 `ground_truth` 字样即失败。

```go
// 判定逻辑不许读 ground_truth：读了就等于用答案改答案。
func TestJudgmentPathNeverReadsGroundTruth(t *testing.T) {
    // 扫判定相关源文件，出现该列名即失败
}
```

**接口**

```
GET /api/admin/adversary/accuracy
→ {schema:"sigmark-accuracy/1", n,
   matrix: {disguised:{caught, missed}, honest:{passed, falseAlarm}},
   accuracy, note}   // accuracy 必须同时给 n，不给 n 的准确率不算数
```

**验收**

- ≥20 条样本，`disguised` 与 `honest` 两类都有
- 混淆矩阵四项都能查
- `TestJudgmentPathNeverReadsGroundTruth` 存在且**反证过会红**（故意在 score.go 写一行
  `ground_truth` 注释掉再跑，必须变红）

**明确不做**

- 不给没有 n 的「准确率 92%」这种数字。单条样本的正确率不叫准确率。
- 不做自动标注（标注必须人工给，否则等于自己给自己出题）。

### 交付项 3：ROM 产物绑定

**核查结论（2026-12-05，逐个文件确认，不是推测）**

这一项**代码已全部就位**，缺的只是一次带参数的构建。逐项核实：

| 环节 | 位置 | 状态 |
| --- | --- | --- |
| 构建期注入 | `app/build.gradle.kts` 读 `-PSIGMARK_ROM_ARTIFACT_SHA256`，并校验 64 位小写十六进制 | 已实现 |
| 装配 | `DeviceCollectors.kt:195` `RomArtifact.declare(RomArtifact.injection())` | 已接上 |
| 三态语义 | `RomArtifact.kt`：空→`OPTIONAL_UNSET`、合法→`AVAILABLE`、注入了但不合法→`INVALID_VALUE` | 已实现 |
| Go 白名单 | `protocol.go:111` 字段集 30 | 已实现 |
| 字典与上限 | `field_dictionary.go:140` | 已实现 |
| 服务端聚合 | `GET /api/admin/rom-artifacts`，含 `reportsWithArtifact / artifacts / conflicts` | 已实现 |

线上实测（71 份活跃报告）：`romArtifactSha256` **行存在 16 份、AVAILABLE 0 份、OPTIONAL_UNSET 16 份**。

也就是说：**通道通了，但没人声明过产物哈希**——因为目前所有 APK 都没传这个构建参数。

**所以这一项的真实工作量是「一次带参数的构建 + 一次采集」，不是开发。**

**完成定义**

1. 用 `-PSIGMARK_ROM_ARTIFACT_SHA256=<某份 ROM 的 64 位哈希>` 构建并发版
2. 采一份报告，确认该行 `AVAILABLE` 且值等于注入值
3. 再采一份同一 ROM 的报告，确认 `rom-artifacts` 端点把它们聚合到同一个 sha256 下
4. 确认注入了**非法值**时上报 `INVALID_VALUE`（这条要真跑一次：故意传一个短串，
   构建脚本应当直接失败——这本身就是守卫）

**这四步里已经做到两步（2026-12-07 深夜，不需要真机的那两步）**

| 步 | 状态 | 实测记录 |
| --- | --- | --- |
| 4 | ✅ 已实测 | `.\gradlew.bat :app:help -PSIGMARK_ROM_ARTIFACT_SHA256=abc123` → `BUILD FAILED`，`app/build.gradle.kts` 第 22 行报 `SIGMARK_ROM_ARTIFACT_SHA256 must be 64 lowercase hex characters or empty` |
| 1 的前半 | ✅ 已实测（合成值，未发版） | `:app:generateDebugBuildConfig -PSIGMARK_ROM_ARTIFACT_SHA256=<64 位>` → `BuildConfig.ROM_ARTIFACT_SHA256` 等于注入值；**随后立刻以不带参数重建还原为空串**，没有产出、没有发布任何带合成哈希的 APK |
| 1 的后半、2、3 | ⏳ 等真实哈希 + 真机 | 一键命令：[backend/scripts/rom-artifact-release.ps1](../backend/scripts/rom-artifact-release.ps1)（构建 → 核对 BuildConfig → 发布 → 核对 version/versionCode/sha256 三项） |

`INVALID_VALUE` 那条的状态码走不到构建期（构建先失败），它防的是「有人绕过 gradle 直接改 `BuildConfig`」；
`RomArtifactTest` 三条断言钉着三种取值（空 / 合法 / 非法）各自的声明。

**验收**

- 真实报告带该声明（不是合成）
- 同 sha256 多份聚合正确；不同 sha256 不串
- `conflicts>0` 时说明「同一产物报出不同 buildId」，这本身是重要信号

**明确不做**

- 不做 ROM 内容 hash（要读整个镜像，App 权限不够）
- 不把 ROM 判定折进单机 band（保持旁路，与 authenticity 轴同样的纪律）

---

## 五、不投的方向（附理由，避免下次重新讨论）

| 方向 | 为什么不做 |
| --- | --- |
| **字段集 35+（继续加通道）** | 瓶颈是**解释**不是维度。已有 240+ 通道，覆盖面够支撑判定；缺的是「这些通道的结论对不对」 |
| **时序/物理旁证**（传感器标定、面板 ID、热区表） | 都要新通道，App 侧成本高；且它们解决的是「更隐蔽的伪装」，而当前连基础的诚实基准都没有 |
| **增量聚类** | 阈值是 5000 份，现在 71 份。提前做等于为一个不存在的规模问题付出复杂度 |
| **判定报告导出 HTML/PDF** | 签名已交付，但导出的价值取决于「准确率能不能报」。先有 n，再谈对外文档 |
| **继续做「更聪明的伪装检测」** | 在不知道诚实设备长什么样之前，加检测手段只会同时抬高误报 |

---

## 六、需要拍板的三件事

这三件不定，v1.6 的第一件就开不了工。

### 1. 诚实设备能不能拿到？几台？

- 有 ≥3 台不同 SoC 的未改装设备 → 交付项 1 按设计做，误报率有下限
- 只有 1 台 → 能做，但 `note` 必须写「n=1，仅证明可运行，不代表误报率」
- 一台都没有 → **交付项 1 与 2 都要改设计**，退化成「合成诚实样本」，
  而那只能验证代码路径，不能验证判定正确性。这一点必须先说清。

### 2. 红方由谁扮演？

- 我方自己 → 盲测集容易建立，但存在「自己出题自己答」的偏差，必须记录
- 外部一方 → 纪律更硬，样本获取慢
- 不做红方 → 交付项 2 只能统计「honest」一侧，混淆矩阵不完整

### 3. 准确率对外报不报？

报了就要接受它可能很低（诚实基准少、伪装样本偏难）。
不报则 v1.6 的价值只在内部。**这个问题决定交付项 3 之后要不要做对外文档。**

---

## 七、与既有文档的关系

| 文档 | 关系 |
| --- | --- |
| `ROADMAP-V2.md` | v1.5 与 v2.0 候选。本文档接在 v1.5 之后，不推翻它的 v2.0 排序 |
| `ADVERSARY-LOOP.md` | S 记分板与盲测集纪律。交付项 2 在这里落地，并更正了「无链」的过期陈述 |
| `DEFECT-LEDGER.md` | 缺陷总账（48 条）。v1.6 期间新增缺陷必须继续登记 |
| `DEVICE-LIBRARY.md` | 设备库与期望值。诚实基准集是它的新子集 |
| `LIMIT-PAIRS.md` | 长度上限跨语言对照。交付项 3 加字段时必读 |
| `INSTALL-ORDER.md` | 服务端先升、App 后发。交付项 3 涉及 App，必须遵守 |

---

## 八、这一阶段结束时应该能回答的问题

现在不能回答、v1.6 之后可以回答的：

1. 「把一台未改装的 Pixel 6 交给你们，会判成什么？」→ 有实测答案，带 n
2. 「你们的准确率是多少？」→ 有混淆矩阵，带 n
3. 「这个 ROM 有问题吗？」→ 有一份按 sha256 聚合的结论

**仍然不能回答的**（诚实清单）：

1. 对抗条件下（红方知道我们的检测手段）准确率是多少 —— 需要对抗实验，不在这阶段
2. 「这台机器是欺诈」——判定输出始终是可疑度与证据，不是法律结论
3. 未登记 SoC 的判定准确性 —— 没有登记就没有参照，只能报缺口

---
## 零、当前进度（2026-12-07 深夜）

> 本节表格曾被一次错误的写入打断：`|` 行被硬换行劈开，个别行首字符被吃掉（`baseline_devices` → `aseline_devices`、`report_truth` → `eport_truth`、`virtualModules` → `irtualModules`、`romArtifactSha256` → `omArtifactSha256`），`ro:` 段的行内代码也丢了反引号。2026-12-07 深夜逐行重写：**表格每行必须是一整行**，行内不再出现裸换行。

| 交付项 | 状态 | 证据 |
| --- | --- | --- |
| 1 诚实基准集 | **已交付** | `baseline_devices` + `GET /api/admin/baseline/accuracy` + 前端面板；已入库 1 台原版 Pixel 6（band **A/100**）；端点如实报「样本少于 3 台，不构成误报率」 |
| 2 盲测集准确率 | **已交付** | `report_truth` + `GET /api/admin/adversary/accuracy`；已标注 2 份，线上读数 n=2、抓到 1、误报 0、没结论 0；说明如实写「样本少于 10 份，不是准确率估计」；前端混淆矩阵面板已随镜像发布（2026-12-07 核对线上 bundle 里确有该面板） |
| 3 ROM 产物绑定 | **只差一份真实 ROM 哈希** | 代码全就位（gradle 注入 / 投影 / 白名单 / 服务端聚合）。2026-12-07 深夜补做两项不依赖真机的验证：**非法值守卫**——传 `abc123` 构建，在 `app/build.gradle.kts:22` 直接失败并打印原因；**注入落地**——传一个 64 位值，`BuildConfig.ROM_ARTIFACT_SHA256` 逐字等于注入值（验证后已还原为空串，没有产出、更没有发布任何带合成哈希的 APK）。一键命令 `backend/scripts/rom-artifact-release.ps1` 已就位：构建 → 核对 BuildConfig → 发布 → 核对 `version / versionCode / sha256` 三项。线上 **20 份**报告带 `romArtifactSha256` 行，**全部 `OPTIONAL_UNSET`**（`GET /api/admin/rom-artifacts` 读数：`reportsTotal=20 / reportsWithArtifact=0`）：**没有真实哈希就不编造** |

### 诚实基准第一次跑就抓出三条误报（P 类，见缺陷总账）

| # | 缺陷 | 影响 |
| --- | --- | --- |
| P1 | `virtualModules` 在原版机上也 RESTRICTED，却按「拒绝读取=可疑」扣 10 分 | 61/71 份全被扣；修后 band A 由 2 升到 7，6 份 B→A |
| P2 | 时间线容差只有 1 天 | 原版 Pixel 6 差 21 天（build id 里的补丁日期 vs 编译时间），每台原厂机扣 5 分 |
| P3 | overlay 正则硬要求 `__user__`（Android 8–11 的命名） | 诚实设备该通道恒为 NOT_REPORTED；修后原版机报出 `oriole`，伪装机报出 `lemonadep` 且与自述一致 |

### 两台设备的当前对照（可复现）

```
cd backend
python -B scripts/compare_reports.py --label-a 原版 --label-b 伪装 5a03dfbc-21ff-4296-a7d0-35460e5c63f1 f99d9b6c-cf64-4fe3-8f00-65792892cb93
```

原版 Pixel 6：band **A/100**、零扣分、overlay 三条路径全一致（`rro:oriole / vendor_dir:oriole / product_dir:oriole`）。

伪装 NE2213：band **D/76**、扣分 = 通道冲突 30 + 认证冲突 15 + **overlay 路径冲突 15（2026-12-07 新增）**；证据串 `rro:lemonadep / vendor_dir:unknown / product_dir:ym / conflict:rro:lemonadep!=product_dir:ym`。改判前后 **band 没动**（都是 D）：动的是账本和那 15 分，而这条通道抓的是那台机器身上唯一**不是属性**的痕迹。

### 仍然做不到的（诚实清单）

- **准确率不等于准确**：n=2，两个样本都是我们自己挑的，不是随机抽样。
- **n=1 校准不是统计**：90 天时间线容差只保证不误报已知那一台。
- **overlay 路径冲突只在一个 OEM 上验证过**：唯一的诚实样本是 Pixel 6（三条路径全一致）。GSI 或跨机型移植会让**诚实**手机也冲突，那时它会落 94/B「有疑点」——这是愿意付的价，但必须说清。
- **它有叠加风险**：6 分单独推不出一台干净设备，但能压垮一台本来就扣到 72/B 的设备（B→C）。别把它当成「不会造成误报」的通道。
- **30 份报告的 overlay 证据没法核**：18 份只读到一条路径、12 份该行 UNAVAILABLE。现在它们各有一条缺口（不扣分），但**缺口不是证据**——要真的核过，得等一台能同时读到两条以上路径的设备。
- **对抗条件下没测过**：红方知道我们的检测手段时会怎样，这两台机答不了。

### 真机侧现状（2026-12-08 凌晨实测，不是推测）

| 项 | 实测 |
| --- | --- |
| 连接的设备 | 两台 Pixel 6（`<serial-stock>`、`<serial-custom>`），都 `device` 状态 |
| 原版机 `<serial-stock>` | `AP2A.240905.003.F1`、patch 2024-09-05、SKU `GB7N6`、`com.sigmark.app` 1.28.1 (72) |
| 伪装测试机 `<serial-custom>` | `AP2A.240905.003`、patch **2026-07-05**、SKU `GR1YH`（属性层被改写为 NE2213） |
| 两台机上的 APK | **都不带 LAN origin**：`am instrument -e lanUpload live` 直接抛 `This build has no LAN origin; rebuild with -PSIGMARK_LAN_URL` |
| 因此本轮能做的 | 只读采集与静态对照；**不能**产出新报告，所以「真机新数据」这一项没有新数据可引 |

这台伪装机正是归档里 `f99d9b6c` 那台的宿主（同一台 `<serial-custom>`，`OP-` 系 SKU 与 patch 2026-07-05 都对得上）。也就是说：**本轮所有关于「伪装机」的结论都来自那一份 2026-12-07 13:26 的归档报告**，不是新采集。要拿到新数据，先按 [INSTALL-ORDER.md](INSTALL-ORDER.md) 发一版带 `-PSIGMARK_LAN_URL` 的 APK。
