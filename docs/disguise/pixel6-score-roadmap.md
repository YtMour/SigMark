# Pixel 6 单机提分路线

> ## ⚠️ 2026-12-03 总修订：本文的「83/D 天花板」前提已失效
>
> 本文所有「B 线封顶 83/D」的推导，都建立在一个前提上：
>
> > 「`cpu_capacity` 和 `CmaTotal` 是 Tensor G1 的物理事实，任何伪装都改不动。」
>
> **这个前提只在「属性层伪装」下成立。** 换成自定义 ROM 改 libc 之后：
>
> | 通道 | app（uid ≥ 10000）实测 | shell（uid 2000）实测 | 本文的判断 |
> |---|---|---|---|
> | `/proc/cpuinfo` `CPU part` | `0xd46` | `0xd05` | 改不动 ❌ **已失效** |
> | `cpu_capacity` cpu0–3 | `256` | `160` | 改不动 ❌ **已失效** |
> | `cpu_capacity` cpu4–6 | `640` | `498` | 改不动 ❌ **已失效** |
> | `/proc/meminfo` `CmaTotal` | `458752` | `667648` | 改不动 ❌ **已失效** |
> | `kernel_max` | `7` | `31` | 未提及，已一并覆盖 |
>
> 机制：不是改内核，是在 bionic `open()` 处按 uid 返回生成的 memfd 内容。
> shell 仍读真值是正确行为（系统侧要用真实拓扑）。
>
> **所以本文的以下判断需要重新评估，不要直接引用：**
> - 「B 线不要设成 KPI，因为天花板是 D 而且那个 D 是唯一正确答案」→ 前提没了
> - 「`FOREIGN_PROFILE` + `DECISIVE_FOREIGN_PROFILE` cap −30 不能改」→ 具体数值已可改
> - 「全修可修的 = 83 / D，天花板由 `cpu_capacity` + `CmaTotal` 是物理事实决定」→ 同理
>
> 但**其中一条警告仍然有效且更重要了**：
> `FOREIGN_PROFILE` 的判定（`hardware_facts.go:858`）会遍历**其他**已登记 SoC 的
> `capacities`/`cmaMiB`，实测值撞上任何一个就判 30 分封顶 D，**且不要求声明的 SoC 在登记表里**。
> 所以「改得动」不等于「随便改」——人设的容量序列和 CMA 值不能撞任何已登记值。
> 该约束已由 AOSP 侧 `capacity_foreign_profile_test.py` 守着（含反向验证）。
>
> 完整实测：`D:\pixel6AOSP\02-项目文档\20261203-内核通道覆盖现状与R-001失效.md`
> 红方优先级修订：[`red-team-roadmap.md`](red-team-roadmap.md) §四
>
> **给后期优化 SigMark 的人**：本文的分数是**属性层伪装**的实测结果，不是
> 「任何伪装手段的上限」。引用时请把限定条件一起带上。

这份文档只回答一个问题：**手上这台 Pixel 6（`35241FDF6S1P3K`，oriole / gs101 / Tensor G1），要怎么做才能让指纹分数变高。**

它不重复讲判据原理（那在 [`docs/SECURITY-SCORE.md`](../SECURITY-SCORE.md)），也不重复讲伪装面清单（那在 [`pixel6-samsung-disguise.md`](pixel6-samsung-disguise.md)）。它是一份**动作清单加实测结果**。

---

## 一、先分开两条目标线，它们不能混谈

「提高指纹分数」在这台机器上有两个互斥的含义，混在一起会得出错误结论：

| 目标线 | 含义 | 实测天花板 | 能不能做 |
| --- | --- | --- | --- |
| **A 线：让这台机器被正确识别为「干净的真机」** | 分数高 = 我们的采集和判据确实认可它 | **100 / A** | 能，只需一个动作 |
| **B 线：让它伪装成三星后仍然高分** | 分数高 = 伪装做得足够自洽 | **83 / D**（封顶 D） | 修得动一部分，但**永远到不了 A/B** |

两条线的数值我都实测过，下面分别是证据。

**B 线不要设成 KPI。** 因为它的天花板是 D，而且那个 D 是**唯一正确的答案**——这台机器的 `cpu_capacity` 和 `CmaTotal` 是 Tensor G1 的物理事实，任何伪装都改不动（详见第四节）。把 B 线的 D 当成「还没优化好」，会让我们去追一个物理上不存在的目标。

---

## 二、实测基线（三份真实报告，都是库里的，不是我构造的）

| 报告 | 设备 | value | band | 声明轴 | 行为轴 | 使用轴 | coverage |
| --- | --- | --- | --- | --- | --- | --- | --- |
| `c2bee523` | Pixel 6 原机（未伪装） | **97** | B | 100 | 90 | 100 | 0.94 |
| `748b904d` | MI 8 原机 | **97** | B | 100 | 90 | 100 | 0.94 |
| `be09b564` | Pixel 6 伪装 Samsung SM-S911B | **74** | D | 43 | 90 | 100 | 0.94 |

两台诚实设备都是 **97/B**，复算 `(100×40 + 90×35 + 100×25) / 100 = 96.5 → 97`。

档位卡在 B 不是四舍五入的问题，是 **R11：只要有任一扣分，就不许 A**。而那唯一的扣分是：

```
FIRMWARE_READ_DENIED -10
keys = system.virtualModules
detail = 模块列表被拒绝读取（真机 /sys/module 为 -r-xr-xr-x，普通 App 可列）
```

---

## 三、A 线：一个动作到 100 / A

### 唯一必须做的事

**让普通 App 能列 `/sys/module`。**

实测对照（同一份报告原文，只把 `system.virtualModules` 从 `RESTRICTED` 改成可读）：

| 场景 | value | band | 声明轴 | 行为轴 | 使用轴 |
| --- | --- | --- | --- | --- | --- |
| S0 现状 | 97 | B | 100 | 90 | 100 |
| **S1 只修 virtualModules** | **100** | **A** | 100 | 100 | 100 |
| S2 只修 selinux | 97 | B | 100 | 90 | 100 |
| S3 两个都修 | 100 | A | 100 | 100 | 100 |

**结论：`system.selinux` 那条不必动。** 只修 `/sys/module` 就够，S1 已经到 100/A；S3 加修 selinux 不再加分。

### 为什么这不是「白拿分」

`/sys/module` 在原生 Android 上是**世界可读**的（`-r-xr-xr-x`），普通 App 本来就能列。这台机器读不到，说明它的 ROM 的 SELinux 策略把 `untrusted_app` 对 `sysfs` 的 `dir` 访问收紧了——这不是「系统更安全」，而是**这台设备的策略偏离了 AOSP 基线**。

判据扣分说的是这个偏离，不是「你不给我看」。反过来说：**修好它，判据就少了一个真实存在的不一致**，分数上升是诚实的结果。

### 动作 A1：把 `/sys/module` 恢复成 App 可读

- 位置：设备侧的 SELinux 策略（`sepolicy`），不是 App 侧。
- 判据：`c2bee523` 这份采集里 `system.virtualModules` 的状态从 `RESTRICTED` 变成 `AVAILABLE`（值可以是 `none`，关键是**能读**）。
- 完成判据：重新采集一份报告，`score.value = 100`、`band = A`、行为轴 `deductions` 为空。
- 注意：`RESTRICTED` 和 `absent` 在采集层是两件事，见 [`per-uid-split.md`](per-uid-split.md)。不要把「改策略后读到了空列表」当成同一种结果——那会把「能读但确实没有虚拟化模块」写成「读不到」。

### 顺手可做但不影响分数：A2

| 动作 | 影响分数吗 | 说明 |
| --- | --- | --- |
| 让 `system.selinux` 可读 | **不加分** | 实测 S2 仍是 97/B。它只把 gap 从 `RESTRICTED` 变成 `UNAVAILABLE`（还多带一个 `system.selinuxEvidence`），**半修反而让 gap 变多** |
| 让 `system.selinuxPolicy` 可读 | 不加分 | S4 与 S3 同为 100/A |
| 让 `environment.keyProtection` 更详细 | 不加分 | 它现在是 `AVAILABLE=TEE`，采集正常；缺的是证书链，不是这个字段 |

**A2 这一格值得单独记一句**：`selinux` 只修一半时，gap 从
`behavior: [system.selinux] → RESTRICTED`
变成
`behavior: [system.selinux, system.selinuxEvidence] → UNAVAILABLE`
——**看起来做了事，实际上把「被拒绝」换成了「没有」，让判据更难判断。** 要么全修，要么别动。

---

## 四、B 线：伪装成三星的天花板是 83 / D

### 现在的四笔扣分，逐条能不能修

| 扣分 | 分值 | keys | 能修吗 | 依据 |
| --- | --- | --- | --- | --- |
| `FOREIGN_PROFILE` + `DECISIVE_FOREIGN_PROFILE` cap | −30 | `cpu.cpuCapacity`、`memory.cmaTotal` | **不能** | 两个值都是 Tensor G1 的物理事实 |
| `OVERLAY_CODENAME_MISMATCH` | −15 | `system.device`、`environment.overlayDeviceCodename` | **能，且便宜** | 属性层改名 |
| `SOC_FREQ_TABLE_MISMATCH` | −12 | `cpu.cpufreqTable`、`cpu.cpuParts` | 只能靠改内核 OPP 表 | 见 [`ladder-channel-audit.md`](ladder-channel-audit.md) |
| `FIRMWARE_READ_DENIED` | −10 | `system.virtualModules` | 能 | 同 A1 |

### 实测：修能修的部分，看能到多少

| 场景 | value | band | 声明轴 | 行为轴 | 还扣什么 | cap |
| --- | --- | --- | --- | --- | --- | --- |
| T0 现状 | 74 | D | 43 | 90 | 30 + 15 + 12 | `DECISIVE_FOREIGN_PROFILE` |
| **T1 overlay 代号改成 dm1q** | 80 | D | 58 | 90 | 30 + 12 | 同上 |
| **T2 T1 + 两个 RESTRICTED 都修** | **83** | **D** | 58 | 100 | 30 + 12 | 同上 |

**T1 的 −15 是真实可拿的**：`be09b564` 的 `environment.overlayEvidence` 是

```
rro:oriole / vendor_dir:oriole / product_dir:oriole / sku:g9s9b,gb7n6,gr1yh / soc:gs101
```

三个通道都在说 `oriole`（Pixel 6 的代号），而 `system.device` 已经改成 `dm1q`。把 RRO、`/vendor/overlay`、`/product/overlay` 三处的产品名一起改成 `dm1q`，这笔扣分就消失。

但**T2 之后仍是 D**，因为 cap 只看 `FOREIGN_PROFILE`，而它清不掉。

### 为什么 `FOREIGN_PROFILE` 清不掉

它的实现是**正面识别**，不是「和声明比」：

```go
// 实测值等于「另一个已登记 SoC」的画像 → 命中
for id, candidate := range socProfiles {
    if id == declaredID { continue }
    if want := field(candidate); want != "" && want == measured { return true }
}
```

实测值 `cpu.cpuCapacity=160/498/1024`、`memory.cmaTotal=652 MiB` 正是登记表里 `gs101` 的画像。

- `cpu.cpuCapacity` 来自 `/sys/devices/system/cpu/cpu*/cpu_capacity`，由设备树的 `capacity-dmips-mhz` 决定——**它就是这颗 SoC 的算力权重，改不了，改了机器就变了**。
- `memory.cmaTotal` 来自内核命令行 `cma=`，理论上能改，但只改一个不够（见下）。

### 红队实测：改掉这两个值会怎样（这条是对**我们产品**的发现，不是设备路线）

| 场景 | value | band | 声明轴 | 还扣什么 | cap |
| --- | --- | --- | --- | --- | --- |
| T3 画像改成登记表里没有的值（`77/333/999`、`700 MiB`） | **80** | **B** | 58 | `HARDWARE_CHANNEL_CONFLICT -30` + `SOC_FREQ_TABLE_MISMATCH -12` | **没有 cap** |
| T4 T3 + 声明也不在登记表内（Exynos 2400） | **85** | **D** | 70 | `FOREIGN_PROFILE -30` | `DECISIVE_FOREIGN_PROFILE` |

T3 说明一件必须记下来的事：

> **把画像改成「谁也不是」，比留着「明明是 Pixel 6」判得轻。**
> 留着真画像：74 / **D**（决定性）。
> 改成假画像：80 / **B**（只有 30 分扣分，没有 cap）。

也就是说，一个愿意刷自定义内核、改 `capacity-dmips-mhz` 和 `cma=` 的对手，**能把 D 换成 B**。原因不是他更会藏，而是我们的决定性规则只认**正面识别**：认不出是谁，就不给 cap，只给 `HARDWARE_CHANNEL_CONFLICT -30` 和一条 `PROFILE_UNSET` 的 gap。

**这是产品缺口，不是设备路线。** T4 顺带证明了另一半：如果他连声明也改成不存在的 SoC，`foreignCores` 会靠 MIDR 核集把他指认回 gs101，cap 又回来了（85/D）。所以缺的只是 T3 这一格：**声明过的 SoC 有登记画像，而实测值既不是它、也不是别人**——这个状态现在只扣 30 分、不压档。

修法方向（未实现，只记在这里）：

- `HARDWARE_CHANNEL_CONFLICT` 在「声明 SoC 有登记画像 + 实测画像与它不符」时应当也是决定性的；
- 或者让 `PROFILE_UNSET` 这个 gap 参与 `declarationBlind` 式的盲判，把 band 压成 `?` 而不是 B。

两条都要先有 fixture 证明不会误伤诚实设备（诚实设备的实测画像与声明一致，两条都不会触发），才能动。

---

## 五、两条线并排看：为什么 B 线的分数不该被追

| | A 线（诚实） | B 线（伪装三星） |
| --- | --- | --- |
| 现在 | 97 / B | 74 / D |
| 一个动作后 | **100 / A** | 80 / D |
| 全修可修的 | 100 / A | **83 / D** |
| 天花板在哪 | A | **D** |
| 天花板由什么决定 | 无（只差一个策略项） | `cpu_capacity` + `CmaTotal` 是物理事实 |

一句话：**A 线差一步就到顶，B 线做满了也还在底。**

如果目的是「验证我们的判据够不够硬」，那 B 线的 74/D 就是**成功证据**，应该被当成回归基线钉住，而不是被优化掉。

---

## 六、从这轮实测倒推：产品该修的三件事

按性价比排序，全部有实测支撑：

1. ~~**让「画像谁也不是」不再轻判**（T3：80/B 应该是 D 或 `?`）。这是本轮唯一的**判定降级**发现，优先级最高。~~ → **已修（`sigmark-score/8`）**：新增决定性 cap `DECISIVE_PROFILE_UNMATCHED`，触发条件是声明 SoC 已登记且 `basis` 里身份级通道（`cpu_core_set` / `gpu_family`）判冲突。T3 形态现在判 **D**，全库 61 份里改判 6 份、全部 B→D、诚实零售机零改动。设计与实测见 [../score/conflict-decisive-design.md](../score/conflict-decisive-design.md)。**T5（连 `cpuinfo` 的 MIDR 一起伪造，95/B）仍未关闭**，它需要一条内核层但非 cpuinfo 的交叉证据。
2. **`SELF_REPORTED` 必须有 gap，且 gap 要指名真正缺的字段。** 本轮已修：gap 原本写 `environment.keyProtection → NOT_ARCHIVED`，而同一份报告里那行是 `AVAILABLE=TEE`——文档自证矛盾。现在指向 `environment.attestationChain`，由 `TestAttestationGapNamesTheFieldThatIsActuallyMissing` 钉住。
3. **列表接口要报「被隐藏了多少」**。报告库整批软删时接口返回空数组，调用方分不清「库空了」和「全被删了」，见 [`../report-library-trash-incident.md`](../report-library-trash-incident.md)。

---

## 七、动作清单（按依赖排序，不含时间预估）

| # | 动作 | 依赖 | 完成判据 |
| --- | --- | --- | --- |
| 1 | 设备侧放开 `untrusted_app` 对 `/sys/module` 的读 | 能改 sepolicy | 新采集报告 `system.virtualModules` 状态为 `AVAILABLE` |
| 2 | 重新采集并打分 | 动作 1 + 后台已重建 | `score.value=100`、`band=A`、行为轴无扣分、`scoreVersion` 为当前值 |
| 3 | 把 A 线的 100/A 固化成回归基线 | 动作 2 | 库里有至少一份 100/A 的真实报告，且能被对比页选为基线 |
| 4 | （可选）伪装 overlay 三通道改名 `dm1q` | 能改 ROM 内 overlay | `OVERLAY_CODENAME_MISMATCH` 消失，且总分从 74 变 80（不该变 D） |
| 5 | 修 T3 这个降级口 | 先有 fixture | 新增测试证明「声明有画像 + 实测谁也不是」不给 B；诚实设备分数不变 |

**动作 3 值得单独说**：100/A 如果不进库，它就只是一次性实验。进了库，它才是一条能拦住回归的基线。

---

## 八、怎么复现这一页的数字

本文所有分数都是用**报告原文**喂进 `scoreEvidenceAt` 得到的，不是手算，也不是凭印象：

1. 取报告全文：`GET /api/admin/reports/{id}`，把 `parameters` 按 `group.key` 摊成 `values`（`AVAILABLE` 且有值）与 `statuses`（非 `AVAILABLE`）两组。
2. 用当前 `scoreVersion` 的实现跑 `scoreEvidenceAt(values, statuses, 2026)`。
3. S0/T0 应与线上接口完全一致（97/B、74/D）；若不一致，说明这份文档的数字已经过期，**先修文档再谈路线**。

第 3 步是这套复现方法的自检：它同时验证「文档没漂」和「打分器可重放」。
