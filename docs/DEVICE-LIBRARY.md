# 设备信息库（Device Library）· 设计定稿与实施批次

本文是 SigMark 从「单部手机打分」转为「设备信息库」的**设计定稿**。所有条目都是 2026-11-27 与需求方逐条确认过的决策，不再讨论替代方案；未开工，代码零改动。

配套阅读：

- 判定现状与整改证据：[`report-library-trash-incident.md`](report-library-trash-incident.md)
- 采集契约与字段集：[`LAN-PILOT.md`](LAN-PILOT.md)
- 评分口径：[`SECURITY-SCORE.md`](SECURITY-SCORE.md)
- ROM 侧对接需求（另一个仓库）：`D:\pixel6AOSP\02-项目文档\20261127-SigMark设备库对接-ROM侧必答清单.md`

## 一、目标与边界

库的客户是**我们自己**；用途是长期保存设备样本，为后续伪装设备与指纹安全提供数据支撑；服务器长期保留，不做定期清空。

三类样本必须分开记：

| 类别 | 定义 | 判据（实测） | 用途 |
| --- | --- | --- | --- |
| `real` | 真机采集 | 声明与内核面自洽（`cpuParts`/`cpuCapacity`/`CmaTotal` 指向同一 SoC） | 正样本，唯一可以作为「参考指纹」的来源 |
| `forge` | 伪装采集（自家 ROM 或改机） | 声明 SoC 与内核面矛盾 | 负样本，只证明「改机能做到什么」 |
| `virtual` | 虚拟化环境 | `ro.boot.qemu` 有值、`/proc` 面大面积 `UNAVAILABLE` | 环境类型样本，不作为机型证据 |

**检测已经成立**，这一点是实测的、不是判断的：现有 `score/8` 对本地 61 份语料离线复算，28 份伪装里 22 份判 D（`DECISIVE_FOREIGN_PROFILE` 18 + `DECISIVE_PROFILE_UNMATCHED` 4），23 份虚拟化全部判 D（`DECISIVE_VIRTUAL_BUILD` 21），10 份真机零 cap。所以库 v1 的交付物是**来源、目录、环境维度**，不是新判定规则。

## 二、三层主键

一个问题一个主键，不要混：

| 层 | 表 | 含义 | 现状 |
| --- | --- | --- | --- |
| L1 实例 | `device_assets` + `asset_installations` | **一次安装**：同一 `sha256(install key)` 归并到同一 asset | 已存在（`device_assets.go:40-62`） |
| L2 观察 | `reports` | 一次采集 = 一份报告 | 已存在（`schema.sql:1-12`） |
| L3 声明 | `device_identities`（新） | 报告声称自己是谁：`brand`+`model`+分区指纹+`socModel`，带 `state` | 需新建；`identity_summary.go` 已有展示层聚合可复用 |
| L4 硬件簇 | `device_clusters`（新） | **真主键**：`socKey`+`cores`+`gpuFamily`+`capacities`+`cmaMiB`+频率峰值 | 需新建；`socProfiles`（`hardware_facts.go:30-51`）可直接迁出 |

规则：

- **判定的唯一事实来源是 L4**。声明（L3）只用于比对，永远不参与「这是哪台机器」的结论。
- `device_clusters` 允许**占位行**：未登记 SoC 建 `unknown_profile`（`capacities`/`cmaMiB` 为空），并发一条缺口，不拒绝入库。
- 同一台手机的多次上传必须用**同一个 install key**，否则一台机器会裂成多个 asset（这是 L1 的归并条件，采集侧必须遵守）。

## 三、判定语义（闸门与双轴）

| 项 | 规则 | 依据 |
| --- | --- | --- |
| 结论闸门 | `fieldSetVersion < 24` → `insufficient`，不产出 A/B/C/D | 实测：fs<22 无 `cpuParts`，fs<24 无 `cpuCapacity`/`cmaTotal` |
| 环境闸门 | `fieldSetVersion < 26` → 无法判定环境 | 实测：`system.bootQemu` 自 fs=26 起存在 |
| 覆盖闸门 | `coverage < 0.30` → 不产出数值分数，只给 `?` + 缺口 | 实测：fs=20 的报告 `coverage 0.00` 仍产出 `98`（仅由一条 `DECLARATION_TIMELINE_INVERSION/5` 决定） |
| 分数存储 | **不落库**；展示时用当前规则复算，不可复算显示「无法复算」 | 长期保存的库里不能有「当年那版 App 判的」数字 |
| 双轴 | `authenticity`（`consistent`/`contradictory`/`unknown`）× `evidence`（覆盖率、可读字段数）为主结论 | 真机 Pixel 6 现在只有 B/97（`FIRMWARE_READ_DENIED/10`），band 单轴会把「读得少」说成「可疑」 |
| `band` | 保留，供旧界面与既有测试使用，不删除 | 不破坏现有契约 |
| 版本 | `scoreVersion → sigmark-score/9`；`releaseContractVersion → 2`；`fieldSetVersion` 不动 | band 语义与闸门变了，采集字段没变 |

## 四、来源画像（real / forge 不合表）

- `origin=real` 的簇画像才是「参考指纹」；`origin=forge` 只能标为「我们的伪装成果」。
- 检测在两个画像冲突时**永远信 real**；缺 real 时输出「没有该机型的真机画像」，**不许拿 forge 顶上**。
- **没有 real 画像的机型禁止当伪装目标**；`Build.*` 层可由公开固件支撑，**内核面（`CmaTotal`/`cpu_capacity`/`cpuinfo`）必须有真机样本才允许伪装**。
- 动机很具体：库里某机型的画像若来自自家伪装机，伪装机与检测器会互相背书，而在一台真正的同型号机型面前一个 `CmaTotal` 就露馅。

## 五、缺口队列

- 缺口挂在 `device_clusters` 上，语义是「这个硬件簇还缺哪些不变式」。
- 关闭条件：有新的 `origin=real` 报告补齐该字段，**自动关闭**；不允许人工写「已补齐」。
- `device_identities` 的缺口只有一种「没有 real 画像」，用布尔标记表达，不进队列。
- 回填时记 `classified_by=rule/1`，分类可重跑；只有 `unknown` 进人工复核列。

## 六、后台体验（分页）

现状：`main.go:374` 写死 `const pageSize = 30`；`main.go:386` 有 cursor 分页（`before` + `LIMIT pageSize+1`）；前端有翻页栈（`reader-history.ts`）但没有每页条数与显式控件。

改造：

- 每页 30 / 50 / 100 可选，默认 50，服务端上限 200（`limit` 参数需校验，越界回落到默认值）。
- 保留 cursor 分页语义，前端显式三个控件：每页条数、「下一页」、「回到最新」。
- 列表顶部显示「第 X–Y 条 / 共 N 条」，与「另有 M 份在回收站」并存不冲突。

## 七、实施批次

### 批次 A · 判定层（可独立验收）

1. 闸门常量：`minFieldSetForVerdict = 24`、`minFieldSetForEnvironment = 26`、`minCoverageForScore = 0.30`，集中一处定义并在 `/readyz`、报告详情、统计三处引用。
2. 分数改为展示时复算；`reports` 不再写入分数（历史分数列如存在，改为只读遗留）。
3. `authenticity` × `evidence` 双轴输出，先落 `/api/admin/reports/{id}/device-profile` 与 `device_dossier`。
4. `insufficient` 展示：band 列留空，新增「可判定性」列 + 人话原因（`fieldSetVersion`、缺哪个字段），不用 `?`。
5. `scoreVersion → /9`、`releaseContractVersion → 2`。
6. 分页改造（服务端 `limit` 校验 + 前端三个控件 + 计数文案）。

**验收**：61 份语料离线复算与懒加载复算逐条一致；闸门开启后那 7 份（6 份 fs<24 伪装 + 1 份 MI 8 fs=16）变 `insufficient` 且计数可解释；`go test -count=1 ./...` 与 `npm test` 全绿；`/readyz` 反映新版本号。

### 批次 B · 数据层

1. 新建 `device_clusters`、`device_identities`、`cluster_gaps` 三表；`socProfiles` 数据迁出（`gs101` 四项不变式完整，其余 SoC 建占位行）。
2. 回填：41 份线上报告自动分类（`real`/`forge`/`virtual`）并写入 `reports.environment`；`classified_by=rule/1`。
3. 缺口：为每个占位簇生成「缺 capacities/cmaMiB/频率峰值/真机样本」条目。
4. 来源画像：`origin=real` 与 `origin=forge` 分开存储与查询，接口层禁止混用。

**验收**：41 份全部能落到某个簇（或明确 `unknown_profile` + 缺口）；每份报告能回答「归属哪个 asset」；按机型查询「参考指纹」时不会返回任何 `forge` 画像；回填可重跑且结果幂等。

### 批次 C · 数据处置（先归档再删）

1. 导出 61 份为不可变快照：`output/corpus-archive-20261127/`，每份 JSON + 全目录 `sha256sum`。
2. 把 7 份误导样本移入回收站：6 份 `fs<24` 的伪装报告（`2b5f56eb`/`55b00f37`/`890f2714`/`e538c2a2`/`3791eb62`/`a65bfefe`）+ 1 份 MI 8 `fs=16`（`ed0d9ff6`）。
3. 核对 `report_mutations` 账本行数（trash 7 条）与两侧计数（`active`/`trashed`）。
4. 校验通过后 purge；其余 54 份一份不删。

**验收**：归档 sha256 逐个校验通过；账本 7 行、`active` 与 `trashed` 计数与操作一致；删除后伪装族从 28 降到 22，统计页能说明「负样本集在演进」而不是看起来丢了数据。

## 八、依赖与未决

| 依赖 | 影响 | 现状 |
| --- | --- | --- |
| Docker 引擎 | 所有线上回归、`/api/admin/device-assets` 级核对、真实计数校验 | **可用**（2026-11-27 23:5x 起 `sigmark-lan-api-1` / `sigmark-lan-db-1` 均 Up，`/readyz` = `status: ready`） |
| 真机样本 | `origin=real` 画像与伪装目标白名单 | **已到位 9 台**（1 台伪装机 + 8 台真机，见 §十），小米/红米由需求方手动采集上传 |
| ROM 侧答案 | 伪装覆盖面的机制结论（模板写哪些属性、`/proc` 与 DMI 能否改） | 已出 Q1–Q8 清单，等源码核对会话回复 |

未决（不在本版本范围）：L1 证据前移、L2 隐私页与自检、L4 擦除实验；`cpu_capacity_mismatch` 进 `DECISIVE_PROFILE_UNMATCHED` 仍需两个不同 OEM 的同 SoC 样本。

## 八点五、首批真机入库实测（2026-11-28，`sigmark-profile/10`）

线上 49 份报告、9 个 asset。**8 台真机**（各自独立 asset，说明 install key 按设备区分正确），另有 1 个 asset 承载 41 份不同身份的报告——那是伪装机，不是 41 台设备。

真机的实测原子（`/api/admin/reports/{id}` 的 `parameters`）：

| 机型 | asset | 声明 SoC | `cpuParts` | `cpuCapacity` | `CmaTotal` | GPU |
| --- | --- | --- | --- | --- | --- | --- |
| Pixel 6（原厂） | `9ce43551` | Tensor / gs101 | `0xd05×4 / 0xd0b×2 / 0xd44×2` | 160/498/1024 | 652 MiB | Mali-G78 |
| MI 8 | `693735ae` | sdm845 | `0x802×2 / 0x803×6` | 空 | — | Adreno 630 |
| vivo X21A | `67f835fb` | sdm660 | `0x800×4 / 0x801×4` | 空 | 172 MiB | Adreno 512 |
| MI 9 SE（骁龙 712，sdm710 平台） | `630996fb` | 无 SOC_MODEL，`boardPlatform=sdm710` | `0x802×2 / 0x803×6` | 空 | 196 MiB | Adreno 616 |
| M2011K2C（小米 11） | `63a0aa58` | SM8350 | `0xd05×4 / 0xd41×3 / 0xd44×1` | 325/828/1024 | 360 MiB | Adreno 660 |
| 2206122SC（小米 12S Pro，`device=unicorn`） | `1de2c12a` | SM8475 | `0xd46×4 / 0xd47×3 / 0xd48×1` | 277/832/1024 | 488 MiB | Adreno 730 |
| 2312DRAABC（Redmi Note 13 5G） | `38ddf790` | MT6833 | `0xd05×6 / 0xd0b×2` | 356/1024 | 336 MiB | Mali-G57 MC2 |
| 23076RA4BC（Redmi Note 12R） | `842a4dc2` | SM4450 | `0xd05×6 / 0xd41×2` | 478/1024 | 244 MiB | Adreno 613 |

### 这次采集推翻了一个上线中的误报

上线版本（`profile/9`）把这 8 台真机里的 **3 台判成了 `D`**，理由都是 `DECISIVE_FOREIGN_PROFILE`「实测 cpuParts 与另一颗已登记 SoC 的画像值一致」：

| 设备 | 实测核集 | 被“识别”成 | 为什么错 |
| --- | --- | --- | --- |
| 2312DRAABC | `{0xd05,0xd0b}` | gs101（Tensor） | 是真子集：`{0xd05,0xd0b} ⊂ {0xd44,0xd0b,0xd05}`。Dimensity 6080（mt6833 家族）本来就是 2+6、少一颗大核 |
| MI 9 SE | `{0x802,0x803}` | sdm845 | sdm710 与 sdm845 **核 part 完全相同**（2×A75 + 6×A55），只能靠核数 2+6 / 4+4 区分 |
| 2206122SC | `{0xd46,0xd47,0xd48}` | sm8450 | SM8475（8+ Gen 1）与 SM8450（8 Gen 1）同核集，是版本关系不是伪装 |

根因在 `foreignCores`（`hardware_facts.go`）：旧规则「测到的 part 全部属于某登记条目」允许**真子集**成立，而 ARM core part 在 SoC 之间大量复用，于是「小芯片像大芯片」被当成「伪装成大芯片」。

同批还发现反向的漏洞：旧规则另一侧 `known && 任一 part 命中` 太松。一旦登记表里出现与 gs101 共享 part 的条目，一台 Tensor 机声明 `SM8350` 就会因为 `{0xd05,0xd44}` 重叠而通过。登记真机 SoC 正是让这种重叠可达的动作，所以两条规则必须在同一批收紧。

### 落地改动（`sigmark-profile/10`）

1. `cpu_core_set` 三态化：测到登记表里**没有**的 part → 冲突；集合**相等** → 确认；读到**真子集** → 记 `profile_unset:cpu.cpuParts` 缺口（cpuinfo 可能被截断，读得少不定罪）。
2. `foreignCores` 从「子集匹配」改成「**集合相等**」。
3. 登记 6 颗实测 SoC：`sm8350` / `sm8475` / `mt6833` / `sm4450` / `sdm710` / `sdm660`。**只填 `cores` 与 `gpus`**，`capacities`/`cmaMiB` 留空——一台一份样本不足以升级成不变量，留空即「未测量」，四条通道会如实保持沉默并进缺口队列。

### 上线后逐份复算（49 份，实测）

改动 5 份，其余 44 份零漂移：

| 报告 | 改前 | 改后 | 性质 |
| --- | --- | --- | --- |
| MI 9 SE | D / 88 | **A / 100** | 误报消除 |
| 2206122SC | D / 79 | **B / 91** | 误报消除 |
| 2312DRAABC | D / 75 | **? / 无分** | 误报消除，转为「可判定性不足」 |
| CPH2607 | D / 79 | D / 74 | 仍是伪装（声明 SM8475，容量仍指向 Tensor） |
| A065 | D / 79 | D / 74 | 同上 |

**39 份伪装报告一份没跑掉，全部仍 D。** 这三台真机的改判不是靠放宽判定换来的，是靠「登记表补齐 + 核集必须相等」。

### 2312DRAABC 为什么变成 `?`

它是一台被改过的真机：`rootManagerVisible=kernelsu`、`rootMountHints=overlay_system / overlay_product`（行为轴 25 + 12 分有扣分），同时声明轴只有 1/3 可判（没有认证链、没有 `overlayDeviceCodename`、没有 SKU）。按现行 R8 规则「声明轴盲且无决定性证据 → 不给分」，它落到 `?`。

这是**诚实**的结论——ROM 被替换过，我们确实无法对它做认证级判断——但界面上目前只显示一个空档，看不出是「没看」还是「看了但不够」。这正是批次 A 要补的「可判定性」列：这一行应该写「判定不足：声明轴 3 项仅读到 1 项」而不是留白。

### 还没关掉的缺口

- **同 SoC 换名**：伪装机声明 `Pixel 6 Pro` 时拿 **B / 79**（`raven` 与 `oriole` 同为 gs101，`128GiB`→`12.00 GiB` 是自述值），声明 `Pixel 6` 时 B / 97。这条要等「同 SoC 异 OEM」样本，或等 ROM 侧给出模板写哪些属性的答案。
- **6 颗新 SoC 的 `capacities`/`cmaMiB` 全空**：`mt6833` / `sm4450` / `sdm710` / `sdm660` / `sm8475` / `sm8350` 都还进不了「期望值比对」，缺口队列要为每条建一行，等第二台同 SoC 真机来关。
- **`sm8475` 与 `sm8450` 核集相同**：两者只能靠频率阶梯或容量区分，而这两样目前都没测到。

## 八点六、用公开资料补登记表（2026-11-28，同批上线）

没有新设备可采，所以这一轮做的是「把能核对的核对掉」。公开资料只能补两样东西——**核集**和**营销名**；`capacities` 与 `cmaMiB` 只认实测。完整核对表与来源见 [`DEVICE-REFERENCES.md`](DEVICE-REFERENCES.md)。

核出四处必须改的：

1. **`sm8550` 的核集是错的**。真 Snapdragon 8 Gen 2 是 1×X3 + 2×A715 + 2×A710 + 3×A510（1+2+2+3），part 集合应为 `{0xd4e,0xd4d,0xd47,0xd46}`；登记表照抄了 `mt6985` 的三 part 集合。按本批刚收紧的规则，**任何一台真 8 Gen 2 都会因为多出一个 `0xd47` 被判「测到声明 SoC 没有的 part」**——一个还没发生、但一定会发生的误报。语料里没有真 8 Gen 2，所以它一直没暴露。
2. **MI 9 SE 是骁龙 712**（sdm710 提频版），`ro.board.platform` 仍报 `sdm710`，所以登记键不动，补 `sdm712` / `snapdragon 712` 别名。
3. **2206122SC 是小米 12S Pro**（unicorn），不是 12S。这一条本仓库自己的采集给了独立旁证：报告里 `system.device` 就是 `unicorn`。
4. **2312DRAABC 是 Redmi Note 13 5G**（Dimensity 6080，mt6833 家族），不是 13C；23076RA4BC 是 Redmi Note 12R。

### 共享核集：从「掷硬币」改成「识别不出」

`sdm845` 与 `sdm710` 都报 Qualcomm 自定义的 `{0x802,0x803}`，`sm8450` 与 `sm8475` 都报 `{0xd46,0xd47,0xd48}`。旧 `foreignCores` 返回**先遍历到的那一个**——同一份读数在两次运行里可能是 845，也可能是 710，取决于 map 迭代顺序。

现在要求**恰好一个登记条目匹配**；两个都匹配就返回「识别不出」，由调用方记缺口而不是扣分。代价是这类共享核集的识别能力归零，收益是不会把将来的 Snapdragon 670 判成 845。用核数（2+6 vs 4+4）区分是可行方向，但 `cpuinfo` 截断和「本来就更少」长得一样，等样本够了再单独做通道。

### 后台分页（批次 A 的第一项，已上线）

原来每页写死 30 份、没有 page size 参数，49 份的库只能看到最新 30 份。现在：

- `limit` 参数：默认 **50**，可选 30/50/100，中间值也接受，上限 **200**，越界返回 `400 invalid_limit`（不静默截断）。
- 响应新增 `pageSize` / `offset` / `total` / `rangeStart` / `rangeEnd`，界面显示「每页 N 份」+「第 X–Y / 共 N 份」。
- 位置由**服务端**算：`offset` 是「游标及之前的行数」，不是客户端的「页码 × 每页条数」——后者在采集器持续入库时会整体偏格。

实测（49 份库，limit=20）：第 1 页 `1–20`、第 2 页 `21–40`、第 3 页 `41–49`；`limit=0` 与 `limit=500` 均 `400`。

## 八点七、硬件簇 v0：先用纯函数把簇算出来（2026-11-28）

簇是第三层主键。建表之前先把它做成**纯函数**（`backend/cmd/sigmark/cluster.go`），因为簇划分必须
能从一份报告独立算出、不依赖别的报告先入库；否则入库顺序不同会让同一份报告掉进不同的簇。
落库与界面留到批次 B，先看它对真实数据的划分对不对。

### 实测划分：49 份报告 → 8 个簇

| 簇 | 展示名 | real | forge | unknown | GPU 家族数 |
| --- | --- | --- | --- | --- | --- |
| `gs101｜0xd05+0xd0b+0xd44` | Tensor G1 | 3 | **39** | 0 | **8** |
| `mt6833｜0xd05+0xd0b` | Dimensity 6080 / 700 | 1 | 0 | 0 | 1 |
| `sm4450｜0xd05+0xd41` | Snapdragon 4 Gen 2 | 1 | 0 | 0 | 1 |
| `sm8350｜0xd05+0xd41+0xd44` | Snapdragon 888 | 1 | 0 | 0 | 1 |
| `sm8475｜0xd46+0xd47+0xd48` | Snapdragon 8+ Gen 1 | 1 | 0 | 0 | 1 |
| `sdm845｜0x802+0x803` | Snapdragon 845 | 1 | 0 | 0 | 1 |
| `sdm710｜0x802+0x803` | Snapdragon 712 / 710 | 1 | 0 | 0 | 1 |
| `sdm660｜0x800+0x801` | Snapdragon 660 | 1 | 0 | 0 | 1 |

49 份、9 个 asset、几十个机型声明，落到 8 个簇：**8 台真机各 1 簇，那台伪装机与 Pixel 6 共用 gs101 那 1 簇**。
这正是这一层要的效果——声明是几十个，硬件只有一块。

### 主键里刻意不放的三样

写这一层时先后把三样东西放进主键，又逐个拿掉，每一次都是被实测数据打回来的：

1. **origin**。origin 是「这份报告是谁给的」，不是「这是哪块主板」。同一块 Pixel 6 Pro 主板既产出
   真机报告也产出改装报告，按 origin 拆簇会让同一块主板出现两行。现在 origin 记在「报告 → 簇」的
   关系上，取真实画像时按它过滤（`real` 与 `forge` 仍然永不合表，只是不合在样本层而不是簇层）。
2. **核数**。`/proc/cpuinfo` 可能被截断，「读到 2 个大核」和「只有 2 个大核」长得一样。核数放进主键，
   一次截断就会分出一个假的第二簇。需要核数区分时（`sdm710` 的 2+6 与 `sdm845` 的 4+4）由声明 SoC 承担。
3. **GPU 家族**。这条最值钱。同一台机器（asset `1891f976`）的 41 份报告里，核集**始终**是 Tensor G1 的
   `{0xd44,0xd0b,0xd05}`，而渲染器串给出了 **8 种不同家族**：adreno(28)、mali-g715(5)、mali-g78(3)、
   mali-g710(2)、immortalis-g715、immortalis-g720、mali-g610、xclipse 各 1。一块主板不可能有八种 GPU。
   - 所以 `runtime.glesRenderer` 在这批样本里**本身就是伪装的一部分**——它是自述串，不是测出来的量。
   - 带 GPU 的旧主键把这 49 份切成了 15 个簇（其中 8 个是同一块板子），去掉后是 8 个。
   - 反过来，「同一簇内报告了几种 GPU 家族」成了最干净的一条改装证据：`gs101` 那簇的读数不是
     「8 种 GPU」，是「同一个核集带 8 张皮」。

### 已知局限（下一批修）

- **共享核集仍会误判**。`foreignCores` 只比 part 集合，而 `Exynos 1480`（4×A78+4×A55）与
  `SM4450`（2×A78+6×A55）集合相同。一台真 Exynos 1480 声明自己的型号（未登记）、实测命中
  `sm4450`，会被判改装。修法是把登记表从「part 集合」升级成「part → 核数」，计数不同就不算命中；
  计数的方向是安全的——**计数不符只会少识别，不会多指控**。
- **簇的粒度是「可区分硬件配置」，不是「一台物理板子」**。读数里没有任何量能唯一标识一块板子，
  「一次安装」由 asset 承担。两台同型号 Pixel 6 会落进同一个簇，这是诚实的写法。

### 落库与接口（2026-11-28 同批上线）

三张表：`device_clusters`（簇）、`device_cluster_reports`（报告 → 簇，**origin 记在这里**）、
`cluster_gaps`（缺口队列）。全部是派生数据，随时可重算。

- `POST /api/admin/device-clusters/rebuild`（admin）：全量重算，`classified_by=rule/1`。
- `GET /api/admin/device-clusters`（read）：簇 + 来源计数 + 渲染器家族 + 未关闭缺口 + `rebuiltAt`。

簇 id 稳定：重算走 `ON CONFLICT (cluster_key)` upsert，只有真正消失的簇才删——否则每次重算
换一批 uuid，报告与簇的关系和缺口的 `opened_at` 都会失去意义。

缺口只在能说出具体补采动作时才建行：`cpu_capacity` / `cma_total`（没量过，已登记的 SoC 记
`never_measured`，未登记的记 `soc_unregistered`）、`second_sample`（只有一条样本，不能升格成
不变量）。补上后关行不删行——「什么时候缺、什么时候补的」本身就是要留下的记录。

线上实测：49 份 → 8 簇、21 条缺口（7 个只有单样本的簇 × 3 条；`gs101` 那簇 42 份样本、容量
已量过，所以 0 条）。连跑两次重算，第二次 `gapsOpened=0` 且 `opened_at` 保持不变——重算幂等。

### 期望值粒度：SoC → 机型（2026-11-28 第二次修正）

第一版缺口把 `cpu_capacity` / `cma_total` 当成「这颗 SoC 还没量过」，于是要求「同 SoC 的
第二台机器」。**这个要求是错的**，而且不是数据不够，是结论不存在。实测 8 台真机的
`(cpu_capacity, CmaTotal)` 是 8 组互不相同的值：

| 机型 | cpu_capacity | CmaTotal |
| --- | --- | --- |
| Pixel 6 / 6 Pro（gs101） | `160/498/1024` | 652 MiB |
| M2011K2C（小米 11，sm8350） | `325/828/1024` | 360 MiB |
| 2206122SC（小米 12S Pro，sm8475） | `277/832/1024` | 488 MiB |
| 23076RA4BC（Note 12R，sm4450） | `478/1024` | 244 MiB |
| 2312DRAABC（Note 13 5G，mt6833） | `356/1024` | 336 MiB |
| MI 8（sdm845） | 读不到 | 200 MiB |
| vivo X21A（sdm660） | 读不到 | 172 MiB |
| MI 9 SE（sdm710） | 读不到 | 196 MiB |

`cpu_capacity` 来自内核 OPP 表、`CmaTotal` 来自设备树，**都是机型级常量**。所以「同 SoC 的第二个
机型」既证明不了也不能产生 SoC 级不变量——等再久也等不到。

改法：期望值降到**机型级**（`device_expectations` 表，一台真机量一次即可）。缺口因此拆成三条，
可执行性完全不同，名字就分开：

| 通道 | 含义 | 怎么关 |
| --- | --- | --- |
| `model_repeat` | 这个机型只采过一次 | **同一台机器**隔天或重启后再采一次，不用买机器 |
| `soc_cross_model` | 这个 SoC 只有 1 个机型 | 需要另一台同 SoC 的机器；挂着不影响使用 |
| `capacity_unreadable` | 这台 ROM 不暴露 `cpu_capacity` | 换 ROM；不是没采，是内核没给 |

线上现状（重算后）：21 条旧缺口关闭、17 条新缺口打开；`gs101` 那簇 **0 条**——Pixel 6 有 2 条
样本（`model_repeat` 自然关）、且 Pixel 6 / Pixel 6 Pro 两个机型容量一致（`soc_cross_model` 也关）。
这也是目前唯一能观察到「同 SoC 跨机型一致」的簇。

顺带一个反证：39 份伪装报告的 `cpu_capacity` 全是 `160/498/1024`、`CmaTotal` 全是 `652 MiB`，
正是那台 Pixel 6 的值——模板把容量读数整套复制了。所以容量通道抓不到「整体复制」，
但它能证明模板的来源机型；而且这类样本一律不进期望值（只吃 `origin=real`）。

### 采样进度与缺口现状（2026-11-28 晚，50 份）

需求方对 **MI 8 做了第二次采集**（同一台机器、同一次安装 → asset 仍是 `693735ae`，报告从 1 份变 2 份）。
这正是 `model_repeat` 想要的那一次重复采样，结果：

- `sdm845` 簇 `real=2`，期望值 `MI 8 / dipper` 的 `samples=2`、`conflicts=[]`（两次 `CmaTotal` 都是 200 MiB）；
- **`model_repeat` 自动关闭**（`gapsClosed=1`、`gapsOpened=0`）——缺口队列第一次被真实采样关掉；
- 仍然挂着的 `capacity_unreadable`（这颗内核两次都没给 `cpu_capacity`）和 `soc_cross_model`（没有第二台同 SoC 机器）都是**对的**，不该关。

现状：**50 份报告 / 9 个 asset / 8 个簇 / 9 条机型期望值 / 16 条未关闭缺口**。
8 个簇里 `gs101` 已 0 缺口（Pixel 6 两条样本 + Pixel 6 / Pixel 6 Pro 两个机型容量一致），
其余 7 簇各 2~3 条。

界面已上线（后台「硬件簇」页）：首屏是**未关闭缺口队列**，按可执行性分三组固定顺序
（`model_repeat` → `capacity_unreadable` → `soc_cross_model`），组内按 `openedAt` 升序（等最久的先处理，
同刻按簇名兜底，重算不会让行跳位置）；下方是簇目录，点开看机型期望值（`capacities` 空显示「读不到」，
`conflicts` 非空高亮——冲突是结论，不取平均）。

## 九、v1 完成的定义

| # | 判据 | 现状（2026-11-28 晚） |
| --- | --- | --- |
| 1 | 41 份（及此后新到）报告 100% 能回答三件事：归属哪个 asset、声称是谁、实际是哪个硬件簇 | **达成**：50 份活跃报告 / 9 个 asset / 8 个簇，三类归属都有接口 |
| 2 | 任何一份报告都不会展示「不可复算」之外的分数 | **达成**：分数不落库，按 `sigmark-score/9` 每请求复算 |
| 3 | `fs<24` 的报告表现为「判定性：insufficient + 原因」，不出现 A/B | **达成**（闸门已上线），但活跃库当前**没有** fs<24 的报告（分布 25×7 / 28×2 / 29×41），所以这条在线上是 no-op，只有单测构造验证过 |
| 4 | 按机型查询参考指纹时，返回的每一条都是 `origin=real` | 接口 `GET /api/admin/model-expectations` 已存在；数据源 `device_expectations` 只由 real 样本产生 |
| 5 | 缺口队列里没有「人工已补齐」的行；每条关闭都有对应的新到 real 报告 | **达成**：唯一关闭的一条（sdm845 / `model_repeat`）由 MI 8 第二次真实上传触发 |
| 6 | 后台能按 30/50/100 翻页，并显示「第 X–Y / 共 N」 | **达成**（2026-11-28 上线，越界 400 `invalid_limit`） |
| 7 | 归档快照存在且 sha256 校验通过；被删的报告在 `report_mutations` 有账 | **快照达成**（见下）；**「被删的 7 份」不存在**，见下一节 |

### 批次 C 的实际结论：那 7 份被删的样本不在这个库里

计划里写的是「先归档再 trash 7 份误导样本（`2b5f56eb` / `55b00f37` / `890f2714` / `e538c2a2` /
`3791eb62` / `a65bfefe` + MI 8 `ed0d9ff6`）」。逐个核对后发现：**这 7 个 id 在活跃库里一个都不存在**
（活跃 50 份、回收站 0 份）。

`report_mutations` 台账里确实有 21 条记录，但全部集中在 2026-11-27 13:39–14:03，是接口冒烟测试留下的
（单条 trash → restore → purge 的循环，5 次 purge 真正生效，id 为 `82585206` / `198f9c2a` / `576f3043` /
`ff28efd9` / `cc7fe0f3`），**不是批次 C 的处置记录**。

所以批次 C 在本库无事可做，而这个结论必须写下来：如果照计划「执行处置」，我会去删一批不存在的 id，
然后在报告里写「已清理 7 份」——那是假账。那 7 份应当来自 61 份**离线语料**
（`output/corpus-archive-20261127`，不在仓库内），不在这台部署机的数据库里。

同时钉一条纪律：`1891f976` 那个 asset 上的 **41 份伪装报告必须留着**。它们是 `origin=forge` 的证据，
证明陷阱有效；删掉它们不是「清理误导数据」，是销毁证据。会让读者误以为有 41 台设备的，从来不是这些行，
而是「不看 asset 只看报告条数」的读法。

### 派生数据怎么跟上：三条路径，不是三选一

簇表是派生数据。2026-11-28 的事故：一份 19:40 入库的报告，簇表还是 19:34 算的，于是「簇内计数之和」
比「活跃报告数」少一份——读者第一反应会是「有一台设备没归属」，真相只是「表旧了六分钟」。

| 路径 | 触发 | 延迟 | 覆盖谁 |
| --- | --- | --- | --- |
| ① 手动重算 | 人点「重算」/ `POST /device-clusters/rebuild` | 取决于人 | 兜底与强制入口 |
| ② 上传后自动 | 报告写入成功 → `nudgeClusters("ingest")` | 秒级 | 常见路径（采集端上传） |
| ③ 定时兜底 | `startClusterGuard`，每 2 分钟 | ≤2 分钟 | 恢复回收站、撤销合并、改归属 |

②③ 共用一把 `clusterGuard` 互斥锁：已有重算在跑就直接跳过（TryLock）——那次重算扫的是同一份库，
算完本来就包含后到的报告，排队只会把 N 次上传变成 N 次全量扫描。② 不阻塞上报响应，失败只记日志：
重算失败的后果是「表旧了」，不是「报告丢了」，把上报改成 503 是本末倒置。

判据用 `received_at` 而不是 `captured_at`：簇表是「按库里有什么算的」，采集完隔几天才上传是常态，
拿采样时间比会把刚上传的旧报告永远判成陈旧。

陈旧状态会被**说出来**，不只藏在时间戳里：`GET /device-clusters` 增加 `staleReports` 与 `staleHint`
（不陈旧时 `staleHint` 是空串，不塞恒存在的「一切正常」），后台「硬件簇」页顶部出现提示条，
v1 验收脚本第 1 条会把陈旧原因直接写进证据行并提示跑 `--rebuild`。

实测（把 `rebuilt_at` 回拨到 2026-11-27 00:00）：`staleReports=51` + 提示语出现 → **40 秒后**
兜底 ticker 自动重算，`rebuiltAt` 前移、`staleReports=0`、提示消失。② 路径另有真库用例：
只调 `nudgeClusters` 不上传，10 秒内陈旧归零，日志留下
`cluster rebuild after test: 1 stale reports, clusters=1 expectations=0`。

### 一份真实的自定义 ROM 自测报告（SM-S911B）

2026-11-28 02:40 收到的第 51 份报告是需求方 ROM 团队的自测样本，它自己就是最好的教材：

| 通道 | 读数 |
| --- | --- |
| `system.model` / `system.board` | **SM-S911B** / **kalama**（三星 S23，骁龙 8 Gen 2） |
| `runtime.glesRenderer` | **Adreno 740** |
| `cpu.cpuParts` | **0xd05 / 0xd0b / 0xd44**（Tensor G1 的核集） |
| `cpu.cpuCapacity` | **160/498/1024**（Pixel 6 的算力权重） |
| `memory.cmaTotal` | **652 MiB**（Pixel 6 的 CMA） |
| `environment.overlayDeviceCodename` | **oriole**（Pixel 6 的代号） |

结论 `sigmark-score/9` → **D / 82（高度可疑）**，归到 `gs101|0xd05+0xd0b+0xd44` 簇、`origin=forge`。
这不是误判：一块 kalama 板子长着 Tensor G1 的核集和 Pixel 6 的容量/代号，报告自相矛盾。
**注意 `cpuParts` 的读法**：它来自 `/proc/cpuinfo`，ROM 侧 hook 可以伪造——所以它和 `cpuCapacity`
一起被伪造时，簇会跟着假证据走（归到 gs101），但 `origin=forge` 与 D 结论同时成立：
「它声称是什么」和「它实际像什么」是两件事，两者都要留痕。
### 归档快照（v1 第 7 条的前半）

| 项 | 值 |
| --- | --- |
| 位置 | `backend/var/archive/20261128-v1/reports-20261127T193029Z.zip`（不进仓库，`.gitignore` 已排除 `backend/var/`） |
| 大小 | 790177 字节 |
| 内容 | `reports/*.json` 50 份 + `manifest.json`，共 51 条目 |
| sha256 | `bce8fa447a9240d23c20d8597291ee02ffc319e6aaa0c857a4888b75c68f0724` |
| 校验方式 | 写盘后**重新读回文件**再算一遍，与写入时摘要一致（复用内存里的字节不算校验） |
| 生成方式 | `POST /api/admin/reports/export {"mode":"filtered"}` |

注意一条 AGENTS 纪律：JSON/ZIP 下载**不等于**数据库备份，PostgreSQL 卷才是。这份快照的用途是
「某一时刻的归档内容可被第三方核对」，不是恢复手段。

## 变更记录

| 日期 | 变更 |
| --- | --- |
| 2026-11-27 | 初版：18 条决策定稿、A/B/C 批次与验收判据、61 份语料离线复算证据、旧数据处置流程 |
| 2026-11-28 | 新增 §八点五：首批 8 台真机入库实测；3 台真机被 `profile/9` 误判 D 的根因、修复与上线后逐份复算（改动 5/49，39 份伪装零漂移）；登记 6 颗实测 SoC |
| 2026-11-28 | 新增 §八点六：用公开资料核对登记表（`sm8550` 核集改正、712/12S Pro/Note 13 5G 三处命名修正）；共享核集改为「歧义不识别」；后台分页 30/50/100 + 「第 X–Y / 共 N」上线 |
| 2026-11-28 | 字段集闸门上线（score/9）：`fieldSetVersion<24` 不出结论、`<26` 不判环境轴但照给数值；新增 `undecidedReasons`，界面把裸 `?` 改成「判定不足 + 具体原因」。实测 50 份报告 band 与 value 全部未动 |
| 2026-11-28 | MI 8 第二次采样 → `model_repeat` 首次被真实采样关闭；缺口 17 → 16；后台「硬件簇」页上线（首屏缺口队列，按可执行性分三组） |
| 2026-11-28 | 派生数据自动跟上：上传后异步重算 + 2 分钟兜底 ticker（共用 TryLock），`/device-clusters` 增加 `staleReports`/`staleHint`，页面顶部提示条；实测回拨 `rebuilt_at` 后 40 秒自愈 |
| 2026-11-28 | v1 第 4 条：`GET /api/admin/model-expectations`（只由 `origin=real` 产生，带 `usable`/`usableReason`）；`sigmark romcheck` 本地 ROM 体检工具 + `docs/ROM-TESTING.md`；`backend/scripts/v1_acceptance.py` 一键七条验收 |
| 2026-11-28 | 可复核证据包接口 `GET /api/admin/reports/{id}/evidence-package`：原始输入 + 中间推导 + 版本号 + `inputDigest`，缺任何一样就只能相信导出人 |
| 2026-11-28 | 期望值粒度从 SoC 降到机型：实测 8 台真机 8 组不同容量值，证明 `cpu_capacity`/`CmaTotal` 是机型级常量；缺口拆成 `model_repeat`（同一台机器再采一次即可关）/ `soc_cross_model`（要新硬件）/ `capacity_unreadable`（换 ROM）；新增 `device_expectations` 表 |
| 2026-11-28 | 簇落库：`device_clusters` / `device_cluster_reports` / `cluster_gaps` 三表 + 重算与只读接口；线上 49 份 → 8 簇、21 条缺口，重算幂等 |
| 2026-11-28 | 新增 §八点七：硬件簇 v0 纯函数；49 份 → 8 簇实测；主键里刻意放不进去的三样（origin / 核数 / GPU 家族），其中 GPU 家族由「同一核集 8 种渲染器」实测证实是自述串 |
