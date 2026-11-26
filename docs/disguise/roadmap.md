# 伪装检测的后续路线

以**当前已实现的功能**为起点，规划还能往哪走。每条都标了「凭什么现在能做」，不做没有依据的设想。

## 已完成的能力盘点（起点）

| 能力 | 状态 | 位置 |
| --- | --- | --- |
| 属性层采集（238 固定键） | 已上线 | `DeviceCollectors.kt` |
| 逐 UID 分裂观测 | 已实测，**未接入判据** | 本文 §1 |
| `/proc/cpuinfo` MIDR | 已接入 | `cpu.cpuParts` |
| `cpu_capacity` 簇结构 | 已接入 | `cpu.cpuCapacity` |
| `CmaTotal` | 已接入 | `memory.cmaTotal` |
| `MemTotal` 三口径 | 已接入 | `memory.*` |
| DMI 固件表 | 已接入（字段集 27） | `system.dmiIdentity` |
| virtio 模块列表 | 已接入（字段集 27） | `system.virtualModules` |
| QEMU 启动标志 | 已接入（字段集 26） | `system.bootQemu` |
| SoC 登记表反查 | 已上线 | `hardware_facts.go` |
| 五通道互斥判据 | 已上线 | `score.go` |
| 打分与 band | 已上线（`sigmark-score/6`） | `score.go` |
| Key Attestation 探针 | 已上线（字段集 28，实测三机型） | `AttestationProbe.kt` |
| 证据分层 `evidenceTier` | 已上线（纯增量，不动分数） | `score.go` · `score-view.ts` |
| 多品牌认证兼容判定 | 已实测三机型，规则已定 | 本文 §多品牌 |

**结论：判据侧已经比较完整，缺的是「证据前移」和「样本校准」。**

## 路线 1 · 传感器指纹（性价比最高）

### 为什么现在能做

`SensorService` 的枚举接口从 API 21 起就公开，`SensorManager.getSensorList(Sensor.TYPE_ALL)` 返回每个传感器的 `name` / `vendor` / `version` / `type` / `maxRange` / `resolution`。这些值来自 HAL 的静态配置，**改机层一般不碰**（改了会让应用层传感器行为异常）。

### 关键判断

- **改机层的 hook 目标是 `Build`、`getprop`、`libc`**，传感器枚举走的是 `SensorService` 的 binder 调用，不在同一条路径上。
- 但**不能保证**：改机层如果 hook 了 `SensorManager` 的 Java 方法，一样能改。所以这条通道的性质是「**中等硬度**」——比属性硬，比内核软。

### 判定方式

不做白名单（传感器组合因机型而异，且同机型不同批次也会变）。做**自洽性**：

- 声明 SoC 是 `gs101`，但传感器组合与 Tensor 机型的登记指纹不匹配 → 冲突
- 声明机型是 `SM-S928B`，但传感器数量/类型与三星旗舰的典型配置差异过大 → 可疑

### 成本与风险

- 成本：低（一个 API 调用，无需权限）
- 风险：**误报**。不同批次的同型号机器传感器可能不同。所以第一版只能做「强冲突才报」，不能做「不匹配就报」。
- 前置：需要至少 3 台同型号真机样本才能确认「同型号传感器是否稳定」。**目前没有。**

### 建议

**先做观测，不做判据。** 采集传感器指纹进报告（新字段），积累样本后再决定是否接入打分。这是唯一能避免误报的顺序。

## 路线 2 · 逐 UID 分裂的间接检测

### 为什么现在能做

已经实测确认分裂存在（18 个属性 13 个分裂）。但 App **看不到 shell 视角**，所以无法直接比对。

### 可行的间接路径

**利用 `run-as` 之外的多进程视角**：App 可以启动一个 `isolatedProcess`（`android:isolatedProcess="true"` 的 Service），它运行在独立的 UID 下，**不受主进程的 hook 影响**（如果 hook 是按包名注入的）。

- 如果 isolated process 读到的属性与主进程不同 → **证明有按进程的改写**
- 如果相同 → 不能证明没改写（可能 hook 覆盖了所有该包的进程）

### 关键限制

这依赖「hook 只注入主进程」这个假设。如果改机层注入所有同包进程，这条路就失效。**需要先验证**：在三星伪装的 Pixel 6 上，isolated process 读到的 brand 是 `google` 还是 `samsung`。

**这是一个可以直接做的实验，成本极低。** 建议优先级排在路线 1 之后、路线 3 之前。

### 产品风险

`isolatedProcess` 会让 App 多一个进程，增加内存和电量开销，且部分 ROM 对 isolated process 有限制。需要评估是否值得为一条「可能失效」的通道付出这个代价。

## 路线 3 · 时间线自洽性（本轮已验证，建议立即实现）

### 为什么现在能做

三星伪装暴露了一个新矛盾：

```
ro.build.date (app)             = Tue Aug 13 00:28:42 UTC 2024
ro.build.version.security_patch = 2026-07-05
```

**一台 2024 年 8 月构建的固件，不可能包含 2026 年 7 月的安全补丁。** 这个矛盾不需要任何新采集——两个值都已在报告里。

### 实测验证（2026-11-26，三台设备）

真实字段名是 **`system.buildTime`**（`Build.TIME`，UTC ISO 8601）与 **`system.patch`**（`Build.VERSION.SECURITY_PATCH`），两者都已在报告里，无需新增采集。

| 设备 | `system.buildTime` | `system.patch` | 关系 | 判定 |
| --- | --- | --- | --- | --- |
| MI 8（真机原厂） | `2021-10-28` | `2020-12-01` | patch **早于** build 11 个月 | 正常 |
| 雷电（模拟器） | `2026-06-15` | `2024-02-05` | patch **早于** build 28 个月 | 正常 |
| Pixel 6（三星伪装） | `2024-08-13` | `2026-07-05` | patch **晚于** build 23 个月 | **矛盾** |

**两台非伪装设备零误报，伪装机精确命中。** 这是本轮唯一一条「零新采集、已验证、可直接实现」的判据。

### 判定方式

```
if system.patch > date(system.buildTime):
    判「构建时间与安全补丁矛盾」
```

不需要「合理窗口」参数——补丁是构建时合入的，所以合法 ROM 恒满足 `patch <= build`。允许 1 天误差处理时区。

实现位置建议：`backend/cmd/sigmark/score.go` 的 `declarationAxis`，作为独立扣分项，不占用五条虚拟化通道的名额。

### 为什么这条特别有价值

1. **零采集成本**：两个字段都已在报告里
2. **零误报（已实测 2 台非伪装设备）**：合法 ROM 的补丁日期永远不晚于构建日期
3. **直击伪装层的实现缺陷**：伪装层是「整体注入目标机型属性表」，目标固件的构建时间与真机的补丁日期必然来自不同源，注入时不会做交叉校验

### 仍然存在的风险（必须写进实现）

**OTA 场景**：如果设备通过 OTA 只更新了安全补丁而没重建 `ro.build.date`，那么 `patch > build` 是合法的。

- 理论上 AOSP 的 OTA 会更新整个 build（包括 `Build.TIME`），所以正常 OTA 不应触发
- 但**厂商定制 ROM 可能不遵守**，尤其是只推补丁的「小版本更新」
- 当前 2 台非伪装样本不足以下结论

**建议的实现方式**：不要直接定罪，而是作为**辅助扣分项**（低权重，比如 −5 到 −10），并在 `undetermined` 里标注「时间线矛盾，需人工确认」。等样本积累到 ≥10 台真机无一次触发后，再考虑升级为 decisive。

### 补充：`system.partitionBuildDates` 是更强的同类证据

`system.partitionBuildDates` 记录各分区镜像的构建日期（`system` / `vendor` / `product` / `odm` / `system_ext` / `bootimage`），格式如：

```
system 2026-06-15 · vendor 2026-06-15 · odm 2026-06-15 · system_ext 2026-06-15 · bootimage 2026-06-15
```

它比 `system.buildTime` 更强，因为**每个分区独立取值**——伪装层要伪造就必须同时改六个分区的属性，漏一个就暴露。当前实现里 `score.go:1349` 的 `oldestPartitionYear` 已经在用它做「新启动跑在老镜像」的判定，但没有做「分区日期 vs 安全补丁」的交叉校验。这是同一类判据的延伸。

### 与其他通道的关系

这条与五条虚拟化通道**不重叠**（它检测的是时间线，不是虚拟化），所以可以独立叠加，不受「一因一果」互斥限制。

## 路线 4 · SoC 登记表扩充（阻塞项）

### 现状

登记表（`backend/cmd/sigmark/hardware_facts.go:29-42`）已登记 7 个 SoC：

| SoC | 核心 part | capacities | cmaMiB |
| --- | --- | --- | --- |
| `gs101`（Tensor G1） | `0xd44`, `0xd0b`, `0xd05` | `160/498/1024` | `652` |
| `mt6985`（Dimensity 9200+） | `0xd4e`, `0xd4d`, `0xd46` | 空 | 空 |
| `sm8550`（Snapdragon 8 Gen 2） | `0xd4e`, `0xd4d`, `0xd46` | 空 | 空 |
| `sm8450`（Snapdragon 8 Gen 1） | `0xd48`, `0xd47`, `0xd46` | 空 | 空 |
| `sm8250`（Snapdragon 865） | `0xd0d`, `0xd05` | 空 | 空 |
| `sdm845`（Snapdragon 845） | `0x802`, `0x803` | 故意留空 | 故意留空 |
| `pineapple` | **未登记** | — | — |

### 问题

三星伪装声称 `pineapple`（Snapdragon 8 Gen 3），而 `pineapple` **根本不在登记表里**。

当前判据仍然有效，因为它靠的是「实测命中 `gs101` 登记值 → 冲突」这条正向路径。但如果一台机器声称 `pineapple` 且实测也像 `pineapple`，我们无法确认（因为没登记），只能记「未确认」。

### 另一个值得注意的点（已核实，不是缺陷）

`mt6985` 与 `sm8550` 登记了**完全相同**的核心 part 集合（`0xd4e`, `0xd4d`, `0xd46`）。单看 MIDR 无法区分联发科与高通。

**但这不构成漏洞**，因为 `hardware_facts.go:209-215` 已经有一条独立的 `gpu_family` 通道：拿 `runtime.glesRenderer` 去匹配登记表的 `gpus` 列表（`mt6985` 是 `mali-g715`/`immortalis-g715`，`sm8550` 是 `adreno`）。两条通道一起才能区分这两个 SoC。

**教训**：登记表里出现「核心 part 相同」的条目时，必须确认有第二条通道兜底，否则会退化成「无法区分」。这次是设计时就考虑到了，但下次新增 SoC 时容易忘。

### 需要补的

- `pineapple`（Snapdragon 8 Gen 3 / SM8650）：核心 part、capacities、cmaMiB
- 更多真机 SoC

### 阻塞原因

**没有真机样本。** 补登记必须基于实测，不能从网上抄——抄来的数字如果错了，会让判据产生系统性误判，比不登记更糟。

### 建议

这是**长期任务**，随样本积累逐步补。优先级低于路线 1/3。

## 路线 5 · 明确不做

| 方向 | 为什么不做 |
| --- | --- |
| 相机指纹 | HAL provider 已被改机层接管，读到的是伪装值（详见 `DEVICE-DISGUISE-SURFACE.md` 第三节第 6 小节） |
| 地区/时区白名单 | 真人跨国、换 SIM、旅行都会不一致。必须做自洽性检测，不做地区符合性 |
| 序列号/IMEI 比对 | 涉及隐私，且改机层可改 |
| 网络层指纹（运营商、基站） | 与设备伪装正交，且噪音大 |
| 屏幕参数 | 改机层可改，且分辨率与机型不是一对一关系 |

## 优先级建议

| 顺序 | 路线 | 理由 |
| --- | --- | --- |
| 1 | **路线 3 · 时间线自洽性** | 零成本、零新采集，只需验证 OTA 前提。可能一天内完成 |
| 2 | **路线 2 · isolated process 实验** | 一次实验就能确定可行性，成本极低 |
| 3 | **路线 1 · 传感器指纹** | 先采集不判据，积累样本 |
| 4 | **路线 4 · 登记表扩充** | 长期任务，依赖样本 |

## 与整体路线的关系

本目录的路线是 [`../ROADMAP.md`](../ROADMAP.md) 中 **L4（对抗验证）** 的细化。L4 的目标是「证明判据有效」，而这里的五条路线都是「找到更多判据」或「验证已有判据」。

两者不冲突：L4 做擦除实验证明现有五通道抗擦除，本目录做新通道探索。**建议先做 L4**，因为如果现有通道已经够用，新增通道的边际价值就低了。

## 与其他文档的关系

- 整体路线：[`../ROADMAP.md`](../ROADMAP.md)
- 主案例：[`pixel6-samsung-disguise.md`](pixel6-samsung-disguise.md)
- 盲区清单：[`blind-spots.md`](blind-spots.md)
- 逐 UID 分裂：[`per-uid-split.md`](per-uid-split.md)
- 打分体系：[`../SECURITY-SCORE.md`](../SECURITY-SCORE.md)
