# 功能闭合与扩展蓝图

> 2026-12-16（Asia/Shanghai）。这份文档回答三个问题：**哪些功能已经闭合、哪些是半开**；
>
> **迭代一闭合记录（2026-12-16 晚）**：G1（传感器器件指纹通道九，字段集 35）、
> G4（命名沉默登记表）、G11（漂移档：ADVERSARY-LOOP §6 划掉 + qa 脚本 fs35 探针）已落地，
> 真机闭环见 §6。G1 的判据在真机报告 f650cd7f 上被改过一次形状：草稿的「vendor 零交集」
> 被 NE2213 打回（商品化厂商集合跨 OEM 相同），改成 **digest 轴 + 别名轴**双轴登记，
> 见 §6 与 `sensor_fingerprint.go` 头注。
> **检测点地图**——SigMark 读设备的每一层，与对手伪造一份报告时能动的每一处，各自现在被谁挡住；
> **指纹安全及其余功能的完善清单**——每条带现状、补法、验收标准与它结掉的残余。
>
> 口径沿用仓库惯例：结论要能指回代码文件、文档节或实测记录；指不回的一律进 §5「推断，未验证」。
> 证据来源：`docs/SECURITY-SCORE.md`（打分契约与 F 系列）、`docs/ADVERSARY-LOOP.md`（S 板与台账）、
> `docs/FIELD-CHANNEL-AUDIT.md`（硬通道审计）、`docs/SENSOR-CAMERA-FINGERPRINT.md`（传感器/相机评估）、
> `docs/DEFECT-LEDGER.md`（逐条状态）、以及 `backend/cmd/sigmark`、`app/src/main/java/com/sigmark/app` 的当轮走读。

---

## 1. 闭合矩阵

状态三档：**闭合**（有守卫 + 有真机或黄金文件证据）、**半开**（采集/实现有了，消费方或纪律缺一块）、
**未开**（明确不做或明确还没做，写出来防止被当成已做）。

| # | 功能域 | 状态 | 闭合证据 | 还开口子 |
| --- | --- | --- | --- | --- |
| 1 | 采集与字段集 | 闭合 | 字段集 29→30（romArtifact）→31（证明链+挑战值）；`LanFieldLimitTest` 钉住双侧上限 | 传感器逐条描述**不在 LAN 白名单**（见 §3 G1） |
| 2 | 报告库与 LAN 上传 | 闭合 | 上传批次、本机报告库、回收站、分页搜索对比；`field_set_ahead` 拒收纪律 | — |
| 3 | 构建中心与发布链 | 闭合 | `import-apk --publish` + `downloads/current` 三项核对；1.43.6 一路 97→100 走过 | 发布纪律靠人守（AGENTS 10），无自动化守卫 |
| 4 | 打分与画像 | 闭合 | `sigmark-score/8` + `sigmark-profile/10`；五份黄金文件逐字节冻结；383 Go 测试 | F13 行为轴「簇内待标定」 |
| 5 | 身份一致性 | 闭合 | `IdentityConsistency.kt` + 后端 `identity_consistency.go`，逐对声明 vs 实测 | 跨报告 per-UID 分裂无告警（G10） |
| 6 | 硬件一致性 / overlay 代号 | 闭合 | 核集集合判定、overlay 多路径、sku 分裂；真机 R-001 样本 41 份 | 登记表容量阶梯 4 颗空（G4） |
| 7 | TEE 硬件证明 | 闭合 | 链 + 挑战值 + 锚泛化 + `SIGMARK_ATTESTATION_EXTRA_ROOTS`；真机 `Trusted=true` | 挑战覆盖率 11/16 不是 100%（G6 同族） |
| 8 | GNSS 与路由实验 | 闭合 | `GnssCheckPanel` + 路由实验面板 + 硬件通道表 | — |
| 9 | 固件 / 虚拟化（DMI / virtio / hypervisor） | 半开 | 采集 + `score.go` 扣分 + `TestFirmwareChannelsTreatRestrictedAsAGap` | **只进打分，不进 S 板**（G5） |
| 10 | 传感器指纹 | 半开 | `SensorsCollector.kt:24-30` 逐条采 vendor·量程·分辨率·功耗；评估文档证明改机层抹不掉 | **判定层零消费**；LAN 白名单只送 `count`（G1） |
| 11 | 相机指纹 | 未开（明确不做） | 评估文档：App 侧两路摄像头逐字段命中注入的 `ym` provider——红方已接管 | 结论本身要随评估文档一起被引用 |
| 12 | S 板 / 台账 / 盲测 / 趋势 | 闭合 | 8 条通道（coreSet / cpuCapacity / cmaTotal / gpu.family / overlaySoc / tee / kernel.provenance / kernel.selinuxPolicy）+ 只追加台账 + 盲测集剔算 + 按天趋势 | 文档 §6「Unbound 不算 conflict」已落地但没划掉（G11 漂移） |
| 13 | 安全页（Web） | 闭合 | posture / 证据行 / 复测基线对比 / 反事实 / 盲点 / 观察保存 | 亮主题没逐页走过 |
| 14 | 指纹安全（App 对话框） | 闭合 | 五组字段 + posture 三态 + 身份对 + keyProtection + 诊断展开 | 没有传感器指纹行（随 G1） |
| 15 | 本机判定（wasm） | 闭合 | `VerdictPanel` 跑与后端同源的判定链，离线出档 | — |
| 16 | EVO 换骨 | 闭合 | 双端令牌单权威；287/287 + 322/322；web6 全页截图 + 真机复拍 | 窄屏只拍三页；App 无内嵌字体 |
| 17 | QA 工具链 | 闭合 | `shoot-console.cjs` + `reader-interactions.cjs`（8 断言）+ a11y 对比度守卫 + 黄金文件 | `qa_device_profile.py` 过期（G11） |
| 18 | 数据卫生 | 未开 | — | 容量表 4 空、samsung codename、matrix profile 列表、`qa_device_profile.py` |
| 19 | 真机门禁（W5） | 未开 | MI 8 盲测对照组已登记，只用来「看分数」 | 新规则上线前的硬件门禁没做（G8） |

---

## 2. 检测点地图

### 2.1 设备 → 真相：SigMark 读什么

按「红方伪造代价」排，不按强度排。最后两列是现在的消费方——**同一条读数在两边都有才算进了体系**。

| 通道 | 载体 | 真相层 | 红方伪造代价 | S 板 | 打分/画像 |
| --- | --- | --- | --- | --- | --- |
| `tee.attestation` | KeyMint 签名链 + 挑战值 | TEE | 要安全世界配合，最硬 | ✅ | ✅ 证据档 |
| `hardware.coreSet` | `/proc/cpuinfo` CPU part（内核文本 · observer=KERNEL_TEXT） | 内核文本 | R-001 之后退化成「内核文本」；无链时 G2 降级 | ✅ | ✅ |
| `hardware.cpuCapacity` | 逐核 `cpu_capacity`（内核文本） | 内核文本 | 同上（红方内核按自己的表写） | ✅ | ✅ |
| `hardware.cmaTotal` | `/proc/meminfo` CmaTotal（内核文本） | 内核文本 | 启动参数即可改 | ✅ | ✅ |
| `build.overlaySoc` | overlay 构建产物代号 | 构建产物 | 要重建产物 | ✅ | ✅ |
| `gpu.family` | GL 渲染器家族 | 驱动层 | 要换 vendor blob | ✅ | ✅ |
| `kernel.provenance` | 内核伪文件身份 | 内核 | 与上三条会分裂，单列才有意义 | ✅ | ✅ |
| `kernel.selinuxPolicy` | SELinux 策略厂商指纹 | 构建产物 | 要重建策略 | ✅ | ✅ |
| DMI / virtio / hypervisor | `/sys/class/dmi`、`/sys/module`、cpuinfo flags | 固件/驱动 | DMI 双向、virtio 单向（只能定罪） | ✅（迭代三 G5） | ✅ |
| 传感器 vendor 多重集 | `SensorManager.getSensorList` | ROM/器件 | 改机层只改声明层，**器件名抹不掉**（实测 37 项与 shell 逐项一致） | ✅（迭代一 G1） | ✅ |
| ROM 产物哈希 | `system.romArtifactSha256` | 构建产物 | 客户端已装配（`RomArtifact.kt`） | ❌ 声明数 0（G6） | ✅ 台账侧 |
| 时序旁证 | uptime × buildTime × patch × 分区日期 | 多源交叉 | 要同时改四个自洽 | ✅（迭代二 G9） | ❌ |

读法：S 板缺的三条（固件、传感器、时序）正是「红方做完 R-001 之后还站得住」的剩余硬证据——
ADVERSARY-LOOP §8 说内核三条会一起失守、只剩 MIDR 与 TEE；这份地图在它后面又加了三层
（固件、器件、时序），每一层红方都要再付一次伪造代价。

### 2.2 对手 → SigMark：伪造一份报告能动的每一处

| 向量 | 现在的防线 | 还开着吗 |
| --- | --- | --- |
| 字段集超前 / 落后 | `field_set_ahead` 400 + 服务端先升纪律 | 闭合 |
| schema 白名单外字段 | 协议层白名单 + 投影清单三处同改纪律 | 闭合 |
| 投影截断冒充（半截 DER） | `LanFieldLimitTest` 双侧上限 | 闭合 |
| 搬别人的证明链 | 挑战值绑定；Unbound → no-reference 不误判 | 闭合 |
| 删证据升档 | R10 窄形态 + F14/F15 守卫 | 闭合 |
| 洗白身份 | one-sided identity（score/3） | 闭合 |
| 声明表外芯片关核集通道 | 正面命中登记芯片照判冲突 | 闭合 |
| 同资产多身份演出 | S 板按资产列「身份数」列 | 半开：看得见、**没告警**（G10） |
| 时间轴回溯（旧补丁配新构建日期） | 通道十补丁窗 180 天向量（双窗 ±45/180 天） | 闭合（迭代二） |
| 器件层声明改写 | 通道九 digest+alias 双轴 | 闭合（迭代一） |
| 固件层伪装（DMI 清空冒充真机） | DMI 双向 + virtio 单向 + hypervisor 护栏，进 S 板分母 | 闭合（迭代三 G5） |

---

## 3. 指纹安全与功能完善清单

每条四段：现状 → 补法 → 验收 → 结掉的残余。G1 是本轮最大的一条，先写它。

### G1 传感器指纹通道（`sensors.fingerprint`）

- **现状**：采集侧已齐——`SensorsCollector.kt:24-30` 逐条写 `vendor · stringType (type) · 版本 · 量程 · 分辨率 · 功耗 · 最小延迟`；
  评估文档证明这 37 项在改机层下**逐项与 shell 一致**，Pixel 6 报 STMicro/MEMSIC/AMS/InvenSense 而声明 mt6985，冲突现成。
  开口子在三处传输：`LanDetails.kt:19,53,72` 的 `sensors` 组只送 `count` / `typeWakeupSummary` / 三条观测，
  逐条描述只活在本地快照；判定层零消费。
- **补法**（照 AGENTS 8/11 的三处同改纪律）：
  1. 客户端装配一个聚合字段 `sensors.fingerprint`：按 `type` 排序的 `type|vendor|version|range|resolution|power|minDelay` 行，
     换行拼接；37 行约 2.2 KB，上限给 4096 并补 `LanFieldLimitTest`（AGENTS 11 双侧一起改）。
     聚合而不是 37 个键：白名单一次升级，且判定层要的是多重集不是单条。
  2. 协议白名单 + Go 投影清单加同名字段；字段集 31→32；**服务端先升**（field_set_ahead 纪律）。
  3. 判定：登记表 `model → 期望 vendor 集合`（oriole 已有实测：STMicro/MEMSIC/AMS/InvenSense/Google）；
     观测多重集与声明机型的期望集合**零交集即冲突**，非空交集只记一致不记背书；
     同资产跨报告 digest 不等记「器件层漂移」。只做冲突检测——评估文档的降级结论原文照抄进代码注释。
  4. 消费方：S 板第 9 通道 + 指纹安全对话框「组件与采集器」组加一行 + 画像加一个布尔标签（进标签序尾，wire contract 只追加）。
- **验收**：Pixel 6 声明 mt6985 的 41 份回归样本里该通道判冲突（红方样本现成）；MI 8 盲测两份不漂移；
  雷电 emulator 记 no-reference 不进分母；黄金文件变动逐字节解释。
- **结掉**：闭合矩阵 #10、§2.1 传感器行、§2.2 器件层行。

### G2 通道可信度降级（B-002 蓝方应对①）

- **现状**：ADVERSARY-LOOP §8 写明「还没做」：R-001 之后 coreSet/capacity/cmaTotal 三条由红方内核生成，
  S 板仍把它们当独立证据直接采信。
- **补法**：当一份报告的 `cpu.cpuParts` 与 TEE 链同源可疑（链 Absent 且核集与声明同族、或链 Unbound 且声明机型≠登记机型），
  三条内核通道从 `agree` 降级为 `no-reference` 并在 detail 写明降级原因；降级规则进 `survivability_channels.go` 与打分侧各一份口径。
- **验收**：fixture 三份（链 Verified 不降级 / Unbound+异族声明降级 / Absent+同族不降级）；S 板 detail 可读。
- **结掉**：§8「蓝方两条应对」第一条。

### G3 MIDR/observer 诚实化（B-002 蓝方应对②）

- **现状**：字典里 `cpu.cpuParts` 的 observer 仍写「内核读数」；红方内核改写后它是「内核文本」，观察者标签在说谎。
- **补法**：字段词典 observer 分两档（`kernel-register` / `kernel-text`），当前无 MIDR 读取路径时全标 `kernel-text`，
  并在 S 板 detail 与文档 §2.1 表里同步改口径；将来真读 MIDR 再升档。
- **验收**：词典测试锁住取值；文档表与代码同源（F11 的行号漂移教训：引用写符号名不写行号）。
- **结掉**：§8 第二条。

### G4 容量阶梯登记表补空

- **现状**：`mt6985 / sm8550 / sm8450 / sm8250` 四颗容量与 CmaTotal 空 → 这四颗声明的机器 cpuCapacity/cmaTotal 永远 no-reference。
- **补法**：真机或同 SoC 公开设备各采一份补表；补不了的在表里写 `known-empty` 留名（F18 的教训：静默跳过不算数）。
- **验收**：`adversary_survivability_test.go` 新增一颗登记 SoC 的断言从 no-reference 翻成 agree/conflict。
- **结掉**：数据卫生残余。

### G5 固件通道上 S 板

- **现状**：DMI/virtio/hypervisor 只进打分（`firmwareVirtualDeductions`），S 板八条通道里没有它。
- **补法**：S 板加第 10 通道 `firmware.identity`：DMI 三节点双向（none=真机 / 命中=模拟器）进分母；
  virtio 单向（EACCES=真机 RESTRICTED 不进分母，命中即冲突）；hypervisor flag 带护栏进冲突侧。
  口径照 `score.go` 注释与 `TestFirmwareChannelsTreatRestrictedAsAGap` 搬，不另写一套。
- **验收**：雷电 fixture 冲突、Pixel 6 fixture unread+缺口；S 板缺口清单多一行「这次没带 DMI 读数」而不是消失。
- **结掉**：§2.1 固件行、§2.2 固件行。

### G6 ROM 产物声明率

- **现状**：客户端装配已就位（`RomArtifact.kt` + `SystemCollector.kt:169`），服务端 `rom_artifact.go` 有 verdict，
  但活跃报告里声明数为 0——装配路径在真机条件下没触发。
- **补法**：查装配条件（真机读不到产物哈希时该记什么）；真机跑一次确认字段进报告；
  把「产物」纳进台账战绩表（ADVERSARY-LOOP §6 第 3 条）。
- **验收**：真机报告里 `system.romArtifactSha256` 非空或带明确 reason；台账能按产物聚合。
- **结掉**：§6 第 3 条。

### G7 rro 判定双样本

- **现状**：rro verdict 在部分 ROM 上不稳定，单样本结论会翻。
- **补法**：同资产两样本规则——rro 相关判定只在同资产 ≥2 份报告时出结论，单样本记「待复测」；
  复测基线对比页（security-compare）天然就是这个形状的 UI。
- **验收**：单样本 fixture 记待复测；双样本翻档时有对比行。
- **结掉**：rro 残余。

### G8 真机门禁（W5）

- **现状**：MI 8 盲测对照组已登记但只「用来看分数」；新规则上线没有硬件门禁。
- **补法**：规则/登记表变更的发布纪律：改动触及判定层时，必须附 MI 8（盲测）+ Pixel 6（实验台）各一份复算 diff；
  写进 AGENTS 或交接文档，与「服务端先升」同级。
- **验收**：一次真实规则改动的 diff 记录进总账。
- **结掉**：W5 残余。

### G9 时序一致性通道（`time.consistency`）

- **现状**：§2.2 唯一全开着的向量：旧补丁配新构建日期、分区日期晚于构建日期，现在没人看。
- **补法**：交叉检查三条——分区构建日期 ≤ 构建日期 + 滑窗；安全补丁月 ≤ 构建月；uptime 与 bootCount 量级 sanity。
  违反即冲突，进 S 板第 11 通道。字段全是已采集的（`system.buildTime` / `system.partitionBuildDates` / `system.patch` / `system.uptime` / `environment.bootCount`），零字段集升级。
- **验收**：红方只改属性层的历史样本里至少一条时序矛盾被翻出来（41 份样本现成）。
- **结掉**：§2.2 时间轴行。

### G10 同资产身份分裂告警

- **现状**：S 板按资产显示「身份 41」，但没有任何一行说这意味着什么。
- **补法**：资产行加判词：同资产身份数 > 1 且核集 digest 唯一 → 「多身份同器件」告警行，
  链接到台账 `R-001` 形状；判词是渲染层的事，不动通道口径。
- **验收**：Pixel 6 实验台资产行出告警；MI 8 不出。
- **结掉**：§2.2 多身份行。

### G11 文档与工具漂移（卫生档）

- **现状**：三条实测过期——ADVERSARY-LOOP §6 第 2 条「Unbound 不算 conflict」代码已落地
  （`adversary_survivability_channels.go:391-395` 返回 no-reference）但文档没划掉；
  `qa_device_profile.py` 画像列表过期；窄屏截图只拍三页、亮主题没逐页走过。
- **补法**：文档划掉并写明「推翻它的是代码走读，不是实测」；脚本对齐当前画像序；窄屏补拍 + 亮主题走一遍进总账。
- **验收**：总账新节记录三条漂移的结项。
- **结掉**：文档漂移 + UX 残余。

---

## 4. 排期

| 档 | 条目 | 理由 |
| --- | --- | --- |
| **P0** | G1 传感器通道 · G4 容量表补空 · G11 漂移档 | G1 数据已在报告里、只缺消费方与一次字段集升级，是「最便宜的一条新硬通道」；G4/G11 是纯表与文档 |
| **P1** | G2 可信度降级 · G3 observer 诚实化 · G5 固件上 S 板 · G9 时序通道 | **迭代二/三清完**：降级与诚实化保住现有通道可信度，固件与时序补两条新证据；S 板十二通道齐 |
| **P2** | G6 产物声明率 · G7 rro 双样本 · G8 真机门禁 · G10 分裂告警 | 纪律与告警层，依赖 P0/P1 的口径先稳定 |

发布顺序不变：动判定层的条目一律服务端先升、App 后发；G1 带字段集升级，走 G8 定下的双机 diff 纪律。

---

## 5. 已验证 vs 推断

**已验证**：八条通道与 Unbound 口径（`adversary_survivability_channels.go` 走读）；
传感器逐条采集含 vendor（`SensorsCollector.kt:24-30`）；LAN 白名单 sensors 组只送三条（`LanDetails.kt:19,53,72`）；
传感器 37 项改机层下与 shell 一致、相机被 ym provider 接管（评估文档真机实测）；
ROM 产物客户端装配存在（`RomArtifact.kt` + `SystemCollector.kt:169`）；字段集 29→31 与黄金文件（SECURITY-SCORE 头部）。

**推断，未验证**：
- `sensors.fingerprint` 聚合后约 2.2 KB 是按 37 行 × 60 字符估的，没真拼过；
- MI 8 与其余登记机型的传感器 vendor 集合没有实测——登记表第一版只有 oriole 一行有据；
- 挑战覆盖率 11/16 是 2026-12-05 的库统计，现在未必是这个数；
- G9 的滑窗宽度（分区日期允许晚于构建日期多少）没有实测分布，先拍 30 天等真机样本再定；
- G7 的「双样本」阈值 2 是拍的，rro 不稳定的复现率没测过。

五条都写在条目里，动手时先补实测再写代码——F16 的教训：非空 ≠ 对，自洽 ≠ 干净，有数字 ≠ 有口径。

---

## 6. 迭代一闭合记录（2026-12-16 晚）

### 真机闭环

| 步骤 | 证据 |
| --- | --- |
| 服务端先升 | `readyz` fieldSet=35 dictionary=sigmark-lan-fields/26 |
| 发布 | `downloads/current` = 1.43.7 / 101 / sha `7bfd7936…84c`，与 `Get-FileHash` 本地包逐字节相同 |
| 真机采集 | NE2213 / lemonadep，1.43.7(101) 整体获取 + 上传报告 → 报告 `f650cd7f`：fs=35，`sensors.fingerprint` AVAILABLE，1427 字符 37 行 |
| S 板通道 | 看板出现第 9 通道 `sensor.fingerprint`（layer `device-hal`） |
| 双分支活体证明 | 两份合成 fs35 报告（独立资产键，验证后进回收站）：声明 NE2213 → **agree**「器件指纹登记在 lemonadep 名下，声明也落在同族」；声明 mt6985/corot → **conflict**「器件指纹登记在 lemonadep 名下，而声明是 mt6985（不在任何登记签名里）」 |
| 清理 | 四份合成报告（两份被投影降级 INVALID_VALUE 的 + 两份活体证明）全部 `POST /api/admin/reports/{id}/trash`，资产回到 3 个 |

### 判据被真机改形状的那一次

草稿判据（§3 G1 原文）：「观测 vendor 多重集与声明机型的期望集合零交集即冲突」。
真机报告 f650cd7f 把它打回：NE2213 的 vendor 集合 {STMicro, MEMSIC, AMS, InvenSense, Google}
与 oriole 的签名**逐字相同**——这几家是商品化传感器厂商，跨 OEM 共用，vendor 集合没有区分度。
按草稿判据，一台完全真机的 NE2213 会对任何非 oriole 声明判冲突。

改成双轴登记（`sensor_fingerprint.go`）：

- **digest 轴**：sha256(整串指纹) → 家族。同一台机器的器件描述是它的器件级身份，改声明层改不到它；
- **别名轴**：声明串（device/model/socModel）→ 家族。

四条分支：两轴同族 agree；两轴异族 conflict；digest 有而别名空（或落在别族）conflict——
红方壳的形状（器件描述没动、声明层改了）；digest 没登记一律 no-reference，
vendor 签名单独**永远不定罪**。lemonadep 行的 digest 来自 f650cd7f，由
`TestSensorFingerprintDigestMatchesRegistry` 钉住；oriole 行只有别名轴，digest 轴等第一份真 oriole 报告。

### 顺带

- G4：11 颗「登记了核集但阶梯空着」的芯片全部**命名沉默**（`capacitySilenceReasons`），
  通道 detail 从一句「没有登记 capacities」变成点名三种沉默里的哪一种；
  `TestCapacitySilenceIsNamed` 双向钉住。

### 迭代二（2026-12-16 深夜）：通道十与资产键洞

- **G9 时序通道落地**（`time_consistency.go`，零字段集抬升）：四条交叉——分区窗 30 天、
  补丁窗 ±45/180 天双窗、启动窗（构建 ≤ 最后启动 + 1h）、bootCount 量级。
  `surviveOf` 加可选变长参数 `capturedAtMs`（只有启动窗需要采集时刻）。
- **补丁窗的第一版被真机看板打回**：月份粒度「补丁月 ≤ 构建月」第一次响就打在 Pixel 6
  实验台上——补丁 2024-09、构建 2024-08，**误报**。Google 内部补丁级比公布早两到四周，
  八月底构建带九月补丁级是合法形状。改日粒度双窗：超 45 天 = 回溯，超 180 天 = 旧补丁
  配新构建日期（§2.2 那条向量）。改完 Pixel 6 在看板上回 agree。
  **G9 的验收口径随之修正**：41 份红方样本只改属性层、时间字段全是真的，所以那条向量
  在未来红方改构建日期之前不会响；第一响是误报，误报被双窗吃掉——验收记「向量已上膛、
  误报已修」，不记「翻出矛盾」。
- **资产键洞**（迭代一残余）：「全部上传」路径 `attempt.associate` 跟着草稿的勾选框走，
  勾选框默认 `AssetIdentity.optedIn` = false → 报告不带 `X-SigMark-Asset-Key` →
  assetId=null → S 板看不见它。回执那句「独立报告」只在上完之后才出现，太迟。
  修法是**后果前置**：勾选框下面加一句「不带安装标记：报告进报告库，但 S 板设备聚合
  看不见它」（勾选时换另一句）。默认仍是不关联——隐私优先，不翻默认值。
  真机 1.43.8 勾上勾选框上传 → 报告 `8e0555f8` 带资产键进 S 板，回执「已关联设备档案」。
- **web 层名补齐**：`layerNames` 加 `device-hal`=器件层、`time`=时序层（迭代一漏的）。
- **活体证明**：四份合成报告打补丁窗双方向 + 启动窗 + agree，证明完进回收站；
  真机资产 `6bbfb1ed` 上 S 板十条通道齐全：sensor.fingerprint agree + time.consistency agree，S=1 5/5。

### 迭代三（2026-12-16 夜）：G2 降级 · G3 诚实化 · G5 固件上板

P1 剩下的三条一次清完，全是服务端，零字段集抬升、零 App 改动。

- **G2 可信度降级**（`kernelTrustDemotion`）：链 Absent 且核集与声明同族 → 内核三条
  （coreSet/capacity/cmaTotal）agree 降 no-reference；链 Unbound 且核集≠声明 → 降
  capacity/cmaTotal，核集 conflict 保留（它是对声明的指控，不是自洽性主张，降掉它等于
  红方用搬链缴械蓝方）。打分侧同源口径 `kernelTrustMirrorNote` 把同一句话挂进档位注记。
  **第一版打到自己人**：诚实采集不带链是真机的常态，于是 Pixel 6 实验台（无链）核集被降、
  测试三处翻红——这正是 G2 要的意思（无链的内核读数不再当独立证据），测试改判据不判回退。
  看板上立刻可见分裂：带链的 NE2213 两条资产内核三条照旧 agree，无链的 Pixel 6 实验台
  核集 no-reference，SM-S911B 实验台 conflict 不受降级影响。
- **G3 observer 诚实化**：词典 `cpu.cpuParts` observer = `KERNEL_TEXT`（两档词表
  kernel-register/kernel-text，无 MIDR 读取路径时一律文本档）；核集通道三条用到读数的
  分支 detail 带同一句；词表锁测试保证升档是看得见的改动。蓝图原文说「observer 仍写
  内核读数」——实际词典里那条 observer 是**空**，比写错更安静，这次一并命名。
- **G5 固件通道**（`firmware.identity`，第十二条）：DMI 双向（none=真机正面回答、命中=
  模拟器）、virtio 单向（只能定罪）、hypervisor flag 带护栏只进冲突侧（pKVM 宿主不出
  这个 flag）。口径照 `firmwareVirtualDeductions` 搬。真机 NE2213：DMI=none + virtio
  RESTRICTED → agree 带注；SM-S911B 实验台报告没带这两个字段 → unread 进缺口清单。
- **活体证明**：合成雷电报告（DMI guest + virtio + hypervisor）判 conflict、真机形状判
  agree，证明完进回收站（途中两个合成报告坑：DMI/virtio 的 source 必须写登记节点路径，
  sysfs 通道闸会拒 `fixture`；coverage 行数要按分组对）。
- **测试**：Go 全量绿（G2 八形状 + 落通道 + 镜像注记、G3 词表锁、G5 六状态）；
  web 287/287 + 层名加固件层；golden 只动 mi8 一行（档位注记多了 G2 那句，逐字解释）。
- G11：ADVERSARY-LOOP §6 的 Unbound 条目划掉（代码走读推翻，注明与第一条教训方向相反）；
  §6 第 4 条标注传感器半闭合；`qa_device_profile.py` 加 fs35 正例 + fs34 反例探针。
- 投影上限：`sensors.fingerprint` 双侧 4096（`LanFieldLimitTest` + `limit_pairs_test.go` 成对钉住）。
  它比 fileIntegrity 那次更隐蔽：截断后形状仍然合法，判定层会拿半份器件清单去对声明。

## 7. 迭代四闭合记录（2026-12-17）

### G6 ROM 产物声明率

- **结掉**：声明路径活证。注入构建 1.43.10/104（`-PSIGMARK_ROM_ARTIFACT_SHA256` 64 位小写
  十六进制，配置期校验）上实验台采集上传，报告 `cea5384c` 的 `system.romArtifactSha256`
  AVAILABLE + 哈希、reason 空——声明通道第一份带值报告进库。
- **声明数为 0 的真相**：不是装配没触发（`RomArtifact.kt` + `SystemCollector.kt` 一直在），
  是从没有构建注入过；UNAVAILABLE+reason 路径早就进报告（fieldSet 31 的真机报告就是
  OPTIONAL_UNSET 带 reason 的形状）。
- **矛盾对缺陷**：第一份注入构建被 400 invalid_report 拒收，firstInvalid 正是这一行
  （status=AVAILABLE, reason=OPTIONAL_UNSET）——collector 的 `else -> OPTIONAL_UNSET`
  罩住了 nil 分支。历史上从没触发是因为声明数为零时 AVAILABLE 支不存在。
  修：reason/detail 收进 `RomArtifact.reportReason` / `reportDetail`，有值 ⇒ reason null；
  `RomArtifactTest` 加两枚（reason 表 + detail 表）。
- **判定钉桩**：`rom_artifact_test.go` 钉五种 verdict 形状（consistent / partial /
  build-silent / build-conflict / unbound）+ incremental 分身份 + 聚合排序与资产去重。
- **记名残余**：端点 `/api/admin/rom-artifacts` 只聚合 origin='real'，实验台 NX789S 判
  forge → withArtifact 仍 0；下一份 real 源声明上传（NE2213 / Pixel 6 实验台复连）抬升。
- **G8 门**：本轮动的是采集层与声明通道，不是判定层；G8 双机复算 diff 的第一份留给 G7。

### G10 同资产身份分裂告警

- **结掉**：判词一份 `backend/web/src/multi-identity-alert.mjs`（身份数 > 1 且核集数 === 1），
  三处共用：屏幕表徽章「⚠ 多身份同器件」、一页纸告警行、markdown 导出表「⚠」后缀。
  判词是渲染层的事，后端照旧给 identities / coreSets 两个数组。
- **活证**：合成对（同资产键两份报告、model 不同、cpuParts 相同）打到实验台资产 →
  端点出 `id=2 / core=1` → 渲染层踩中；部署核对走 chunk 字符串（adversary-*.js 含判词）
  而不是 curl 首页（懒加载 chunk 不在 index.html 里）。证毕两份合成报告 trash 清掉，
  资产行回到 4 行全 id=1（告警沉默 = MI 8 形状）。
- **钉桩**：`test/multi-identity-alert.test.mjs` 五枚（两条轴各不单独成立、退化形状、
  tsx 三处引用走模块不抄判词）。web 292/292；tsc 加 `allowJs`（.mjs 模块导入在
  Bundler 解析下要显式声明，否则 TS7016）。
- **语料注记**：当前四行资产全 id=1——蓝图写「身份 41」的那代语料（Pixel 6 实验台
  41 份伪装报告）已不在活跃资产行里；活证因此走合成对，不指望现成语料。

### G7 rro 判定双样本

- **结掉**：汇总层双样本改写——桶里数 `build.overlaySoc` 出过结论（agree/conflict）
  的样本数，不足两份时行层把该通道降 `pending-retest`：状态降档 + 判词写「样本 N/2」+
  分母重算（S / evaluated / agree / conflicts）+ 缺口单列一行。没出过结论的样本
  （unread / no-reference）不垫高阈值：没投过票的报告不算样本。
- **活体 diff（也是 G8 的第一份门禁 diff）**：1 样本资产行（SM-S911B 实验台）
  conflict → pending-retest、S 0.5 → 0.667、eval 4 → 3、缺口多一行；
  Pixel 6 实验台两样本 → 规则沉默（行不变）；NE2213 十一样本 → 沉默；
  1 样本但 overlay unread 的行 → 不动。测试三枚钉形状（`overlay_pending_retest_test.go`）。
- **钉桩**：web stateNames 加「待复测」；tone 走默认中性色（不是 conflict 也不是 agree）。

### G8 真机门禁（W5）

- **结掉**：纪律进 AGENTS 第 14 条——判定层变更附双机复算 diff（MI 8 盲测 + Pixel 6
  实验台），before/after 落盘逐行 diff 进总账。第一份真实门禁 diff 就是上面 G7 那份。
- **MI 8 侧**：盲测行在（`adversary_blind_set` kind='model'，2026-12-01 登记），
  活跃报告 0 份 → 「行在、样本无」记名残余；score 层黄金文件同轮不变（go 全量绿）。
- **记名残余**：MI 8 复算 diff 要等盲测机回场采一份 fs35 报告才齐左半。

### 注册轮：oriole digest 轴与 MI 8 盲测

- **oriole digest 轴**：vendor 集合与 lemonadep 实测相同（弱证据轴）；digest 轴等
  第一份真 oriole 的 fs35 报告——语料探针：活跃 Pixel 6 报告全在 fs34，
  `sensors.fingerprint` 计数 0。`sensor_registry_axis_test.go` 钉空串：
  谁先填 digest 谁必须同时给源报告 id 与改钉测试，三步同一提交。
- **MI 8 盲测登记**：表行在、样本无（同上）；登记状态进路线残余表，不再只说「已登记」。

## 8. 波0/2/3 闭合记录（2026-12-17，自审轮）

自审七条发现后的三波：波0 口径补丁、波2 运维产品、波3 红队边界轮。
决议出处：爸爸定「0、2 随意推进；1 完善后跑 MI 8 回归；3 做好文档，
软件能推的推，要系统建设的做建设」。

### 波0：口径补丁（七条发现逐条结）

- **① 趋势列替规则撒谎**：`adversary_snapshots` 加 `rule_version` 列（与 blindset_status
  同族的 ALTER 进 schema.sql）；`survivabilityRuleVersion = "g7-20261217"` 进
  surviveFleet（`ruleVersion` json）→ 快照行 → `/history` 点；相邻两天规则版本不同
  不互比（空串自成一版）。前端 trendComparison 第三种「不可比」：
  「判定规则换版（旧版 → g7-20261217），不可比」。活体：12-17 行 rv=g7-20261217、
  direction 空串，12-15/16 legacy 行照比 up。
- **② 双口径（latest 改写后 / values 采集时刻）**：定案**保留双口径**——历史不追溯改写，
  新规则不替旧样本说话。`TestOverlayDualCaliberDivergenceIsPinned` 钉住：
  latest.S=1（改写后）与 worst/mean=0.5（采集时刻）同行并排是形状不是 bug。
- **③ weakestChannelOf 读改写后状态**：pending 退出最弱通道计数。
  `TestWeakestChannelSeesRewrittenState` 钉住。
- **④ overlaySocChannelKey 常量 0/5 引用**：channels 文件五处字面量换常量。
- **⑤ Channels/Gaps 切片别名**：overlayPendingRetest 先拷切片再写——
  今天一个桶只出一行碰巧无害，「碰巧」不是结构。
- **⑥ sensor pin 只钉「改测试」**：接受为纪律（RUNBOOKS §3 写明三步：digest、源报告 id、
  改钉，同一提交）。
- **⑦ G8 门只有活体一半**：补聚合黄金 `survive_golden_test.go`——固定 captures 喂
  surviveAggregate，逐字节比行与舰队；`-update-survive-golden` 重写旗标与 score 黄金同纪律。
  容器没起来的日子判定层也有门禁。

### 波2：运维产品

- **备份**：`backend/scripts/backup_db.ps1`——容器内 pg_dump -Fc → pg_restore -l 验目录
  （空 dump 与活 dump 在 cp 之后长得一样）→ docker cp → 保留窗口 14。
  活证：2.1 MB / 110 entries。AGENTS 9「JSON 下载 ≠ 备份」落到脚本。
- **MI 8 回归 kit**：`backend/scripts/qa_mi8_regression.py`（四件事：盲测行在且
  blindSet=true / 行不进舰队计数 / overlay 通道形状可读 / S 在界内）+
  `docs/RUNBOOKS.md` 三节（备份恢复 / 令牌轮换 / MI 8 kit）。
  基线：行不存在时 FAIL「资产行里没有 MI 8」——那是基线不是 bug。
- **rom-artifacts real/forge 分显**：`originSplit` 按簇来源数声明数（一份报告簇跨来源
  两边都计）。活体：forge=1（实验台注入构建）——闸门外排队的声明自己说话。
  记名：端点仍无 web 消费者，分显给管理员与 QA 脚本读。

### 波3：红队边界轮（ADVERSARY-LOOP §八）

- **G10 盲区**：`noCoreEvidenceNote`——身份>1 且核集===0 时一页纸出「无核集证据」：
  沉默不等于没嫌疑，等于没有证据。挡不住核集轴全瞎（要等核集通道变硬）。
- **G7 双样本洗白**：桶存代号集合（代号搭在判词里，`overlayTokenFromVerdictChannel`），
  双样本满足后集合>1 行层注记分歧（`overlayTokenSpreadNote`）；聚合黄金 golden-spread
  资产钉住形状。挡不住同代号地翻（要物理分区哈希）。
- **G6 真哈希伪声明**：软件侧 originSplit 分显（上）；真挡 = 服务端产物登记处
  （真哈希白名单）——白名单维护成本大于攻击面，**记成边界**进残余表，等攻击面真实出现再建。
- 共同教训：三手全是「阈值/轴/闸」形状——闭合一条轴，顺手问「这条轴瞎的时候看板长什么样」，
  三个答案都是让盲区自己说话，不是替盲区下结论。