# 声明有登记画像、实测谁也不是：判定不该降到 B 的封口设计

> **状态**：**已实现**（`sigmark-score/8`，2026-11-27）。实际落地的是 §2.2 的方案 A′，触发集合按用户裁定**只含 `cpu_core_set` / `gpu_family`**，`cpu_capacity_mismatch` 因缺「同 SoC 异 OEM」实测样本而暂不纳入（§2.2 末段的可证伪检验保留）。T1–T8 全部落地，T7（登记表自证）与「登记条目两两可区分」两条护栏已加。**实测改动面是 6 份，不是本文初稿说的 2 份**——见 §九「实现回填」，那里记录了初稿为什么错（抽样口径是每页 30 份，不是全库 61 份）。
> **行号基准**：`backend/cmd/sigmark/score.go` **2496 行**（2026-11-27 17:49:52）、`hardware_facts.go` **838 行**（17:48:59）。这两个文件本轮正被另一位队友改动，**函数名是稳定锚点，行号只是当轮坐标**。凡是本文给出「行号 + 函数名」的地方，先认函数名。
> **数字来源约定**：标「实测」的都有可重跑的命令（§八）；标「推算」的没有，只在纸面上成立，实现后必须重新测。

---

## 一、问题陈述

### 1.1 一句话

**决定性规则只认「正面识别」，所以「改成一个谁也不是的值」比「老老实实留着 Pixel 6 的画像」判得更轻。** 一个愿意改设备树 `capacity-dmips-mhz` 和内核命令行 `cma=` 的对手，能把 D 换成 B。

### 1.2 这条缺口的位置比文档写的更宽

`本地专题文档 downgrade-attack-surface.md（不进版本库）` §二点五（`:130-146`）与 `本地专题文档 pixel6-score-roadmap.md（不进版本库）` §四（`:136-158`）都把它写成**一格**：声明的是已登记 SoC，实测画像既不是它、也不是别人。

本轮把两份真实报告原文分别重放（不构造新 fixture），发现它是**两格**，两格走的是**完全不同的两个分支**：

| 格 | 底子（哪份报告原文） | 声明 | 实测画像被改成 | 命中哪条通道 | 现判 |
| --- | --- | --- | --- | --- | --- |
| **(a)** | `c2bee523`（诚实 Pixel 6） | `Tensor`（`gs101`，**登记表写了 capacities/cmaMiB**） | `178/422/1024`、`1024 MiB` | `cpu_capacity_mismatch` + `cma_total_mismatch`（`hardware_facts.go:693`、`:725`） | **85 / B · 实测** |
| **(b)** | `be09b564`（伪装 SM-S911B），先把 overlay 改成 `dm1q` | `SM8550`（**已登记，但 capacities/cmaMiB 留空**） | `77/333/999`、`700 MiB` | `cpu_core_set` 冲突（`hardware_facts.go:609`）；两条画像读数进 `profile_unset:` | **80 / B · 实测** |

**两张表的底子不同，这一点必须写清**：格 (a) 只能用诚实报告当底子 —— 若改用伪装报告并把声明回写成 `Tensor`，`system.model=Pixel 6` 与 `system.propertyModel=SM-S911B` 会触发 `IDENTITY_APP_UID(25)` 并带来一个 `DECISIVE_IDENTITY_APP_UID` cap（实测 **75 / D**），测到的就不是「画像不匹配」这一件事。格 (b) 用伪装报告并先修掉 overlay，否则 `OVERLAY_CODENAME_MISMATCH(15)` 还在，同一个改画像动作得到的是 **74 / B** 而不是 80 / B —— 两个数字都对，差的是起点。

这两格的含义不一样，修法也不能一样：

- **(a)** 是「我们写下了这颗 SoC 该测出什么，它测出来不是」。触发条件需要 `socProfile.capacities` 非空 —— `socProfiles`（`hardware_facts.go:27`）里**只有 `gs101`**（`:30`）填了这两项，`sm8550`（`:34`）、`sdm845`（`:43`）等全部为空。
- **(b)** 是「我们连该测出什么都没写」，但 `cpu_core_set`（`hardware_facts.go:609`）仍然给出了一次**正向矛盾**：实测 MIDR 集与声明 SoC 的 `cores` 集合**交集为空**。

**所以任务描述里那句「declaredSoc 在 socProfiles 里且其 capacities/cmaMiB 非空 + 实测值与之不符」只覆盖 (a)，覆盖不到 (b)。而文档里记录的攻击案例（`be09b564` 那一格）恰好是 (b)。** 这是本文与任务描述最重要的分歧，理由是实测的 basis 字符串，不是推理。

### 1.3 完整阶梯（真实报告原文，实测）

基准：报告 `be09b564`（`GET /api/admin/reports/be09b564-…`，219 个 parameter，205 个 `AVAILABLE`）。每一行都是把原文的 `values/statuses` 喂给 `scoreEvidenceAt(values, statuses, 2026)` 得到的，**没有构造任何 fixture**。

| 场景 | 改了什么 | value | band | declaration 轴 | 扣分 | cap |
| --- | --- | --- | --- | --- | --- | --- |
| **T0** 原文 | — | 74 | **D** | 43 | `FOREIGN_PROFILE(30)` + `OVERLAY_CODENAME_MISMATCH(15)` + `SOC_FREQ_TABLE_MISMATCH(12)` + `FIRMWARE_READ_DENIED(10)` | `DECISIVE_FOREIGN_PROFILE` |
| **T1** | overlay 代号改成 `dm1q` | 80 | **D** | 58 | 30 + 12 + 10 | 同上 |
| **T2** | T1 + 修掉两个 `RESTRICTED` | 83 | **D** | 58 | 30 + 12 | 同上 |
| **T3** | T2 + 画像改成 `77/333/999`、`700 MiB` | **83** | **B** | 58 | `HARDWARE_CHANNEL_CONFLICT(30)` + `SOC_FREQ_TABLE_MISMATCH(12)` | **无** |
| **T3r** | T1 + 画像改成同上（不修 `RESTRICTED`） | **80** | **B** | 58 | 30 + 12 + 10 | **无** |
| **T4** | T3 + 声明改成 `Exynos 2400` / `e8500` | 88 | **D** | 70 | `FOREIGN_PROFILE(30)` | 由 `foreign_profile:cpu.cpuParts` 触发 |
| **T4r** | T3r + 同上 | **85** | **D** | 70 | 30 + 10 | 同上 |
| **T5** | T3 + `cpu.cpuParts` 也伪造成 `0xd4e/0xd4d/0xd46` | **95** | **B** | 88 | `SOC_FREQ_TABLE_MISMATCH(12)` | **无** |

T3r / T4r 与 `本地专题文档 pixel6-score-roadmap.md（不进版本库）` §四（`:140-141`）表里的 `80 / B`、`85 / D` **逐位一致**，说明文档那两个数字是对的，本文复现路径与它等价。

T3 与 T3r 差 3 分，差在 `FIRMWARE_READ_DENIED(10)`：T3 把 `system.selinux`、`system.virtualModules` 也修了。两个数字都对，只是起点不同，引用时要带起点。

### 1.4 那 30 分到底是谁

`T3` 的 hardware 标签原文：

```
state=hit
basis=[cpu_core_set  profile_unset:cpu.cpuCapacity  profile_unset:memory.cmaTotal]
```

- `cpu_core_set` 是**冲突**（`basis` 的前半段全是 conflict，见 `hardware_facts.go:734-750` 的三桶分流：`conflicts` 在前、`unset` 在后）。
- 两条 `profile_unset:` 是**缺口**，不是冲突 —— 因为 `sm8550` 的 `capacities`/`cmaMiB` 是空的（`hardware_facts.go:34`）。
- `gpu_family` 在这一格里**确认**（`runtime.glesRenderer = Adreno (TM) 740`，伪装层把 GL 字符串也改了；`sm8550` 的 `gpus` 是 `adreno`），所以它不进 basis。
- `overlay_codename` 已被 T1 修掉。

也就是说：**挡在 B 前面的只有 `cpu_core_set` 一条通道，而它只值 30 分、不压档**。`declarationAxis` 的 `else if len(conflictBasis) > 0` 分支（`score.go:1259-1265`）只 `append` 扣分，**没有 `caps = append(...)`**；相比之下同一 `switch` 里的 `if foreign` 分支（`score.go:1254-1258`）在 `append` 扣分的下一行就 `caps = append(scoreCap{Code: "DECISIVE_FOREIGN_PROFILE", …})`。两个分支相邻、扣分额度完全相同（都是 `declarationHardwarePoints = 30`，`score.go:253`），**唯一的结构差别就是有没有那一行 cap** —— 判定却差了一个档。

---

## 二、两个候选方案的精确语义

### 2.1 方案 A 原文，与它的覆盖面缺口

> A. `HARDWARE_CHANNEL_CONFLICT` 在「declaredSoc 在 socProfiles 里且其 capacities/cmaMiB 非空」+「实测值与之不符」时也产生 decisive cap。

**语义翻译**：把触发条件绑在 `socProfile.capacities` / `cmaMiB` 非空上。

**致命缺口**：这个条件只对 `gs101` 成立（`hardware_facts.go:30` 是唯一填了这两项的条目）。T3r（声明 `sm8550`）不满足它 —— 实测 T3r 的 basis 里根本没有 `cpu_capacity_mismatch`，只有 `cpu_core_set` 与 `profile_unset:`。**按字面实现方案 A，T3r 仍然是 80 / B（T3 是 83 / B），缺口一个没堵。**

**另一个方向的危险**：`cmaMiB` 是 device-tree 值，不是 SoC 常数。`hardware_facts.go:39-43` 给 `sdm845` 留空时的原话是「CmaTotal is a device-tree value rather than a SoC constant, so it is left unset instead of guessed」。把它当 cap 触发条件，等于宣布「Google 哪天 OTA 改了 `cma=`，全字段的诚实 Pixel 6 一起判 D」。这是本文**不建议**照抄方案 A 的第二个理由（第一个是覆盖不到）。

### 2.2 方案 A′（本文建议）：把 cap 绑在「身份级矛盾」上，不绑在「值不相等」上

**触发集合**：`hardware_declaration_conflict` 标签处于 `hit`，且发布出来的 `basis` 里至少有一条属于下列**身份级**通道：

| 通道（basis 字面量） | 出处 | 为什么算身份级 |
| --- | --- | --- |
| `cpu_core_set` | `hardware_facts.go:609` | 实测 MIDR part 与声明 SoC 的 `cores` 集合**交集为空**。MIDR 由内核从硬件寄存器读出，改机工具（改 `Build.*` / `SystemProperties`）碰不到 |
| `gpu_family` | `hardware_facts.go:636` | GLES renderer 字符串与声明 SoC 的 `gpus` 列表无交集 |
| `cpu_capacity_mismatch` | `hardware_facts.go:693` | 语义已经是三重排除：声明 SoC 的 `capacities` **写过**、实测值**不等于它**、且**不等于任何其它登记条目**（顺序 `confirmed → foreign → mismatch → unset`）。也就是说「谁也不是」这件事，这条通道已经精确算出来了 |

**必须排除的两条**（这是设计的主体，不是细节）：

| 通道 | 排除理由 | 实测支撑 |
| --- | --- | --- |
| `ram_dispersion` | 它是**设备自己的三份 RAM 读数互相矛盾**，不需要登记表就能判；诚实设备大量命中（`kernelMemTotal` 天然小于 `totalRam`）。仓库里就有一个诚实但 38% 离散的 Pixel 6 fixture | `score_redteam_clean_test.go:18` 的 `base` → **88 / B · 实测**，把它当 cap 会把这条 fixture 变成 88 / D |
| `overlay_codename` | 已被 `OVERLAY_CODENAME_MISMATCH(15)` 单独计价，且它读的是两个**属性**，正是伪装层最容易改的一对。再给它 cap 会让「改一个属性」直接等于决定性 | `nonOverlayBasis`（`score.go:1142`）已经在 30 分那一侧把它摘掉了，口径已有先例 |

**为什么 `cpu_capacity_mismatch` 进、`cma_total_mismatch` 不进**：两者都来自 device tree，但性质不同。

- `capacity-dmips-mhz` 写在**SoC 公共 dtsi** 里，是核心之间的相对算力权重；换一家 OEM 用同一颗 SoC，这组比例不变。`socProfile` 的字段注释也是这么定义的：「the distinct cpu_capacity profile in core order」（`hardware_facts.go:21-23`）。
- `cma=` 写在**机型 dtsi 与内核命令行**里，是这块板子给连续内存留多大，随机型、内存容量、内核版本变。`hardware_facts.go:41-43` 给 `sdm845` 留空时已明确记过这一点。

所以 `cpu_capacity_mismatch` 可以当身份证据，`cma_total_mismatch` 不能。**建议 `cma_total_mismatch` 永远不进触发集合**，哪怕将来登记表把它补全。这条判断有一个可证伪的检验：如果哪天实测到「同一 SoC 的两个 OEM 机型 `cpuCapacity` 不同」，`cpu_capacity_mismatch` 也必须从触发集合拿掉，改由 `cpu_core_set` 承担 —— 测试 T7 与 §3.2 第 2 条就是为这个检验准备的。

**实现位置**：`score.go:1259` 那个 `else if len(conflictBasis) > 0` 分支，在 `append` 扣分之后追加一次 cap：

```go
} else if len(conflictBasis) > 0 {
    axis.Deductions = append(axis.Deductions, scoreDeduction{Code: "HARDWARE_CHANNEL_CONFLICT", …})
    if keys := identityMismatchKeys(hardware); len(keys) > 0 {
        caps = append(caps, scoreCap{Code: "DECISIVE_PROFILE_UNMATCHED", Band: bandD,
            Reason: …})
    }
}
```

`identityMismatchKeys` 从标签**已经发布的 basis** 里挑 `cpu_core_set` / `gpu_family` / `cpu_capacity_mismatch` 三个**精确字面量**，**不重新推导硬件判断**。必须用精确等值而非前缀匹配：`unregistered_soc:cpu_core_set` 是完全不同的语义（声明 SoC 未登记，判据无从谈起），实测 T4 的 basis 就是 `[foreign_profile:cpu.cpuParts unregistered_soc:cpu_core_set …]`，等值匹配天然把它排除 —— 与 `foreignProfileAttribution`（`score.go:1174`）同一条纪律：分数层只读标签的结论，不做第二份实现。

**「一次判定只出一个 cap」**：cap 必须落在 `else if` 里，而不是 `switch` 外的无条件判断。否则 `pixel6Evidence`（同时有 `foreign_profile:` 与 `cpu_core_set` 冲突，实测 basis 见 §三）会一次性拿到 `DECISIVE_FOREIGN_PROFILE` **和** `DECISIVE_PROFILE_UNMATCHED` 两个 cap，`score-pixel6.golden.json` 当场破裂，且违反「同一个事实不重复计价」的 R2 精神。

### 2.3 方案 B（盲判）：机制上不成立，建议放弃

> B. 让 `PROFILE_UNSET` 走 `declarationBlind` 式盲判，band 变 `?` 而不是 B。

`declarationBlind` 的实现是 `score.go:809-833`：声明轴 `Coverage < scoreCoverageFloor`（0.5，`score.go:316`）**且**零扣分 → band `"?"`（`bandUnknown`）。

**它不可能生效在 T3 上。** T3 的声明轴 `coverage = 1.00`（实测），远超 0.5；`declarationBlind` 这个开关根本不会亮。要让 `PROFILE_UNSET` 单独把 band 打成 `?`，只能改成「只要有 `profile_unset:` 缺口就盲判」，而那条规则会立刻打到 **MI 8**：

| 设备 | 现在（实测） | 方案 B 生效后（推算） | 依据 |
| --- | --- | --- | --- |
| MI 8（`sdm845`，金标 `100 / A`） | `value=100 band=A`，声明轴 `100 / cov 0.67`，缺口 `memory.cmaTotal = PROFILE_UNSET` | `band = ?`（或按窄形态降 `B`） | 实测 mi8 的 `undetermined` 里有 `keys=[memory.cmaTotal] reason=PROFILE_UNSET` |

**`PROFILE_UNSET` 说的是「我们没写期望值」，不是「设备有问题」。** 它是我们的覆盖债，不是设备属性。把覆盖债折算成设备结论，正是 `docs/SECURITY-SCORE.md:357` 明确否掉的事（「它不改判定、不降 coverage、不升版」）。方案 B 与那条已落地的口径直接冲突。

**结论：不建议方案 B。** 如果一定要保留「我们不知道」这个信息，正确做法是让它出现在 `undetermined` 里（已经如此），而不是改 band。

### 2.4 两方案对照

| | 方案 A（字面） | 方案 A′（建议） | 方案 B |
| --- | --- | --- | --- |
| 堵住 (a) 格 | 是 | **是** | 否 |
| 堵住 (b) 格，即文档里那一格 | **否** | **是** | 否（T3 覆盖率 1.00，开关不亮） |
| 误伤诚实 Pixel 6 | 低 | 无（实测不触发） | 高（MI 8 从 A 掉 `?`） |
| 误伤厂商改配 `cma=` / OTA 改 DT | **高** | 无（不含 cma） | 无 |
| 改动面 | 1 个分支 | 1 个分支 + 1 个约 10 行辅助函数 | 判定闸门 + 契约表 |
| 是否升版 | 是 | 是 | 是 |

---

## 三、误伤面：逐 fixture 论证

### 3.1 现有 fixture 的实测态

| fixture / 真实报告 | value | band | hardware 标签 state | basis（实测） | A′ 是否触发 |
| --- | --- | --- | --- | --- | --- |
| `pixel6Evidence()`（`score_test.go:120`） | 82 | D | `hit` | `[ram_dispersion cpu_core_set overlay_codename foreign_profile:cpu.cpuCapacity foreign_profile:memory.cmaTotal]` | **是，但走不到** —— 该标签带 `foreign_profile:`，落在 `if foreign` 分支，`else if` 不执行；金标 cap 仍只有 1 个 |
| `mi8Evidence()`（`score_test.go:166`） | 100 | A | `not_observed` | `[ram_dispersion cpu_core_set gpu_family profile_unset:memory.cmaTotal]`（全是 confirmed/unset） | 否（`state != hit`） |
| `emulatorEvidence()`（`score_test.go:217`） | 80 | D | `not_observed` | `[ram_dispersion unregistered_soc:cpu_core_set unregistered_soc:gpu_family unregistered_soc:cpu_capacity unregistered_soc:cma_total]` | 否（`unregistered_soc:` 前缀被排除，且 `state != hit`） |
| `score-emulator-user10` | 75 | D | — | — | 否 |
| `score-emulator-permissive` | 52 | D | — | — | 否 |
| 真实报告 `c2bee523`（未伪装 Pixel 6） | 97 | B | `not_observed` | `[ram_dispersion cpu_core_set gpu_family overlay_codename cpu_capacity cma_total]`（全 confirmed） | 否 |
| 真实报告 `be09b564`（伪装 SM-S911B） | 74 | D | `hit` | `[cpu_core_set overlay_codename foreign_profile:×2]` | 是，但已由 `FOREIGN_PROFILE` 决定，cap 不增 |
| `score_redteam_clean_test.go:18` 的 `base`（诚实但 RAM 离散 38%） | 88 | B | `hit` | `[ram_dispersion]` | **否** —— ram_dispersion 被排除，这是设计里最要紧的一条 |
| `fullCleanFixture()`（`hardware_registered_mismatch_test.go:180`） | 100 | A | `not_observed` | `[ram_dispersion gpu_family overlay_codename cpu_capacity cma_total]` | 否 |

**五份黄金文件的 `value` / `band` / `caps` / `axes` / `undetermined` 在 A′ 下必须逐字节不变。** 这一条不是「大概不会变」，而是由上表的 `state` 与 `basis` 决定的：唯一 `hit` 的三份里，一份走 `foreign` 分支（`else if` 不执行），一份只因 `ram_dispersion` 命中（被排除）。**实现后要用 `git diff backend/cmd/sigmark/testdata/` 验证为空。**

### 3.2 边界情况（按风险从高到低）

1. **厂商改配 `cma=`（最高风险，A′ 已规避）**
   方案 A 字面版的致命伤：`cmaMiB` 是 device-tree 值，`hardware_facts.go:41-43` 给 `sdm845` 留空时的原话就是「CmaTotal is a device-tree value rather than a SoC constant, so it is left unset instead of guessed」。**A′ 的触发集合不含 `cma_total_mismatch`**，所以厂商改 `cma=` 只会拿到那 30 分，不会被压档。代价是「只改了 `cma=` 而 `cpuCapacity` 仍旧」这一格敞着 —— 有意识的取舍：宁可漏一格，不可误伤一整批 OTA 设备。

2. **厂商改配 `capacity-dmips-mhz`（中风险，A′ 保留，但缺实测依据）**
   A′ 把 `cpu_capacity_mismatch` 纳入触发集合（理由见 §2.2）。风险是「同 SoC 不同 OEM 是否可能给出不同的 `cpuCapacity`」这件事**我没有实测样本**。`hardware_facts.go:21-23` 的字段定义说它是「the distinct cpu_capacity profile in core order」（SoC 层），据此判断它应当稳定 —— 但这是**文档依据，不是实测依据**。落地前必须先拿两台不同 OEM 的同 SoC 机型对比；若发现不同，`cpu_capacity_mismatch` 必须从触发集合拿掉，格 (a) 重新敞开。

3. **真机升级 SoC 版本 / 换料（中风险，这是正确结论而不是误伤）**
   同一型号后期换 SoC（如某机型从 `sm8450` 换 `sm8550`）会让声明与 MIDR 不符 → `cpu_core_set` 冲突 → **A′ 会判 D**。这**不是误伤**，是正确结论（声明与硬件确实不符），但会刺激用户质疑，需要在 UI 文案里把「声明与实测核集不符」写清楚。若确实存在「同型号双 SoC」的合规机型，则应把它登记成两个 SoC 条目 + 允许一份报告匹配任一，**不是放宽 cap**。

4. **工程机 / 开发板（中风险，无法规避）**
   工程机的 `runtime.glesRenderer` 常为空或报 `SwiftShader`/`llvmpipe`。空则通道整条跳过（`hardware_facts.go:636` 的 `renderer != ""` 前置），不触发；报 `SwiftShader` 则 `gpu_family` 冲突 → 判 D。**结论正确**（工程机确实不是零售机），但要在文案里区分。

5. **`p6` / `mi8` 之外的机型（当前无风险，随登记表扩张而上升）**
   A′ 的触发依赖 `socProfiles` 里该 SoC 有 `cores` / `gpus`。今天六个条目（`hardware_facts.go:27-44`）全部有这两项，所以**任何新登记的 SoC 自动获得 cap 能力**。这不是免费的：`cores` 写错一个 part，诚实设备就会被判 D。**必须配套的护栏见 §五 的 T7。**

6. **登记表自身写错（结构性风险，A′ 引入的第一条新失败模式）**
   现有的三个 cap 中，`FOREIGN_PROFILE` 要求「恰好等于另一条的画像」，登记表写错顶多是漏判；`DECISIVE_PROFILE_UNMATCHED` 要求「与已登记核集交集为空」，登记表少写一个 part 就会**误判诚实设备**。这是 A′ 用确定性换来的代价，必须用测试把它钉住（§五 T7）。

### 3.3 「误伤」与「漏判」的方向性

A′ 把这一类缺口从「漏判」推向「可能误判」。给出方向的明确判断：

- 漏判的后果是**一台伪装机能拿到 B**（`docs/SECURITY-SCORE.md:701` 已经承认过「没被判 D ≠ 排除伪装」）。
- 误判的后果是**一台诚实机被标成 D**，且这个结论是**可复核的**（basis 里点名了哪条通道、哪个 MIDR 不在集合里）。
- 本轮判断：在有 §五 T7 护栏的前提下，前者的发生概率明显高于后者，因此接受这个交换。

### 3.4 全库 30 份重放（实测）

把 `GET /api/admin/reports?limit=200` 返回的 30 份报告逐份取详情、按 §八 的方法拆成 `values/statuses` 重放，并算出「按 A′ 会不会新压档」。**30 = 8 + 6 + 10 + 2 + 4**，逐份对得上：

| 结论 | 份数 | 报告 |
| --- | --- | --- |
| 空报告（`parameters` 为空，无任何证据） | 8 | `093d5a1d`、`0ff4e3d3`、`2a3d84b6`、`3dda771b`、`7d4c8400`、`cc48944c`、`f9029d43`、`fb63c367` |
| 已由 `DECISIVE_FOREIGN_PROFILE` 压到 D（A′ 不改变结论，`else if` 不执行） | 6 | `321eb19e`(74) `6b4cc259`(79) `aa829e52`(77) `be09b564`(74) `e0b62826`(79) 五份 `mismatch=[cpu_core_set]`；`479bbb6d`(77) `mismatch=[]` |
| 已由 `DECISIVE_VIRTUAL_BUILD` 压到 D | 10 | `1ba7dc95` `2e4afe91` `4a66ee08` `6847dc6d` `b5875f10` `d3c7086b` `e1d255b5` `e24aaab1` `e73b5d24` `f066c1ba`（其中 **3** 份 `mismatch=[gpu_family]`，但已 D，cap 不增） |
| **A′ 会新压档（B → D）** | **2** | **`32632a5c`（80/B）、`77ac0fc8`（76/B），两份都是 `mismatch=[gpu_family]`** |
| 不受影响（无 cap 也无 mismatch） | 4 | `c2bee523`(97/B)、`4adac1b1`(97/B)、`8e6d0d39`(97/B)、`748b904d`(97/B) |

**这 2 份必须先人工判读再落地。** 它们都是 `RMX5010`（realme，`manufacturer=realme` / `brand=realme`），但声明字段互相矛盾：

```
system.boardPlatform = gs101      ← 说自己是 Tensor G1
cpu.hardware         = qcom
system.bootHardware  = qcom
cpu.cpuParts         = 0x41:0xd05×1
runtime.glesRenderer = Adreno (TM) 750
system.partition_*   = Xiaomi/unicorn/unicorn:14/…  ← 分区指纹说小米
system.bootQemu      = 0
system.dmiIdentity   = none
system.virtualModules= none
```

这**不是**诚实设备的形态，而是「一台高通 8 Elite 真机 + 全套改机工具」：`boardPlatform` 被改成 `gs101`，分区指纹还是小米的，而 GPU 没被改（`Adreno 750` 是 8 Elite，不是 `gs101` 的 `mali-g78`）。\n\n按 A′ 的精确触发集合，这两份命中的是 **`gpu_family` 一条**（实测 `mismatch=[gpu_family]`）：`cpuParts` 只报了 `0x41:0xd05×1` 一个 part，而 `0xd05` 恰好**在** `gs101` 的 `cores` 集合里（`hardware_facts.go:30`），所以 `cpu_core_set` 是**确认**而非冲突 —— `cpu_core_set` 的判定是「任一 part 命中即确认」（`hardware_facts.go:609`），这是它为了避免误伤而刻意放宽的方向。**这条边界值得记下：单个 part 不足以让 `cpu_core_set` 报警，`gpu_family` 才是这两份的判据。**

**结论：A′ 在全库上的改判是 2 份，且两份都是伪装样本（T4 型），不是诚实设备。** 这个数字必须在实现 PR 里作为验收项复测。

---

## 四、是否需要升 `scoreVersion`

### 4.1 判据

`docs/SECURITY-SCORE.md` §8.7（`:1002-1043`）的表格第 1 行写死：

> 标称分、轴权重、band 阈值、**决定性清单**、coverage 公式、轴归属 → **升 `sigmark-score`**

并且 `:1041`：**「升版的门槛是『契约变了』，不是『结论变了』。」** 同节 `:1034-1037` 已有两个「零命中照样升版」的先例。

### 4.2 结论：**是，`/7` → `/8`**

新增一条 cap 就是决定性清单变化，命中数为 0 也不例外。当前 `scoreVersion = "sigmark-score/7"`（`score.go:105`）。

补充：本轮把全库 30 份报告逐份重放（§3.4 与 §八），**A′ 会新压档的报告是 2 份**（`32632a5c`、`77ac0fc8`，见 §3.4），所以这次连「零命中」都算不上，`/8` 是硬要求。

### 4.3 字段集与判据版本是两条独立轴，不锁步

A′ **不新增任何采集字段**：它只读 `cpu.cpuParts`、`runtime.glesRenderer`、`cpu.cpuCapacity`（第三条只用于 `cpu_capacity_mismatch`），这三个键在字段集 28 之前就在（`hardwareKeys`，`hardware_facts.go:497-499`）。因此：

- `fieldSetVersion` 不动（保持 **29**）。
- `sigmark-lan-fields` 字典不动。
- `sigmark-profile` **也不动**：`profileSignals` 的 10 个标签、三态定义、证据行形状一个字都不改，只是 score 层对 `hardware_declaration_conflict` 的 `hit` **多了一个用法**。这与 `/4` 处理「绕开标签表、直接读 `parameters` 的扣分通道」时「升 score 但不必升 `sigmark-profile`」是同一判断（`docs/SECURITY-SCORE.md:1029` 那一行，逐条说明在 `:1089`）。

> **反例提醒**：如果实现时顺手在 `hardwareFactsLabel` 里新增了通道或改了 `state` 判定，那 `sigmark-profile` 就必须一起升。**升哪一层由哪一层变了决定**（`:1039`）。

### 4.4 必须同步的两处

`docs/SECURITY-SCORE.md:1028`：后端常量与前端常量必须同一次改。

- 后端：`score.go:105` 的 `scoreVersion`
- 前端：`backend/web/src/score-view.ts:142` 的 `scoreVersion`（**当前是 `/7`，与后端一致**，本轮已核对）

漏一边 = 每份新报告都走「未知版本」路径（不上色 + `versionWarning` 置顶），而 Web 测试可能仍然全绿，因为两边引用同一个常量。

> 顺带记录一处**不属于本任务**的漂移：`docs/SECURITY-SCORE.md:1`、`:19`、`:25` 仍写 `sigmark-score/6`，而代码已是 `/7`。§8.7 的表格也还没有 `/7` 那一行。这条留给契约文档的维护者。

---

## 五、需要的测试

「诚实设备分数一字不变」**必须是显式断言**，不能靠「规则没触发所以没变」隐含 —— 后者在规则改坏时仍然会绿。

### 5.1 测试清单

| # | 测试名 | fixture / 输入 | 断言什么 |
| --- | --- | --- | --- |
| T1 | `TestHonestRealCaptureIsUnchangedByTheNewCap` | 真实报告 `c2bee523` 的 205 个 `values` + 14 个 `statuses`，作为**常量**写进测试文件 | `value==97`、`band==B`、`coverage==0.94`、`caps` 为空、三条轴的扣分集合恰为「declaration 空 / behavior `{FIRMWARE_READ_DENIED:10}`（basis `system.virtualModules`）/ usage 空」，且 declaration 轴 `score==100`、`cov==1.00`。**逐字段 `reflect.DeepEqual` 对比实现前的 `deviceScore` 快照**，而不是只比三个数 |
| T2 | `TestMi8KeepsItsHundred` | `mi8Evidence()` | `value==100`、`band==A`、`caps` 为空、`undetermined` 里 `memory.cmaTotal/PROFILE_UNSET` **仍然存在**（防止有人用「删掉这个 gap」的方式让 T3 通过） |
| T3 | `TestPixel6GoldenCapsStaySingular` | `pixel6Evidence()` | `value==82`、`band==D`、`len(caps)==1` 且 `caps[0].Code=="DECISIVE_FOREIGN_PROFILE"`、`caps` 里**没有** `DECISIVE_PROFILE_UNMATCHED`（这条锁 R2） |
| T4 | `TestRegisteredSocWithUnmatchedProfileIsDecisive` | `be09b564` 的 `values` 常量 + `cpu.cpuCapacity=77/333/999`、`memory.cmaTotal="700 MiB"`（T3 形态） | `band==D`、`caps` 含 `DECISIVE_PROFILE_UNMATCHED`、`value` 与实现前**相同**（cap 不改分数）、`basis` 含 `cpu_core_set` |
| T5 | `TestCoreSetMismatchIsTheTriggerNotTheGaps` | 同 T4 但把 `cpu.cpuParts` 也改成 `sm8550` 的核集 | `band!=D`、`caps` 为空、`basis` 里只剩 `profile_unset:` —— 显式记录「伪造 cpuinfo 需要另立方案」，防止读者以为 A′ 关掉了 T5 |
| T6 | `TestRamDispersionAloneIsNeverDecisive` | `score_redteam_clean_test.go:18` 的 `base`（诚实 + 38% RAM 离散） | `value==88`、`band==B`、`caps` 为空。这是**反向护栏**：如果有人为了堵 T3 把 `ram_dispersion` 也加进触发集合，这条必须红 |
| T7 | `TestEveryRegisteredSocConfirmsItsOwnProfile` | 对 `socProfiles` 的每个 id 构造一份「诚实读数」：`cores` 全在、`gpus` 命中、`capacities`/`cmaMiB` 若登记则相等 | 每个条目都必须 `state==not_observed` 且 `caps` 为空。**登记表写错一个 part，这条立刻红** —— 这是 §3.2 第 6 条那个新失败模式的唯一护栏 |
| T8 | `TestDecisiveListMatchesTheDocumentedContract` | 扩 `score_test.go:280-314` 的 `want` 表 | 加 `"DECISIVE_PROFILE_UNMATCHED"` 一行，且断言「实现产出的每个 cap code 都必须在表里」的反向分支仍然成立 |

### 5.2 「一字不变」的写法

不要写：

```go
if got.Band != bandB { t.Fatalf(...) }   // 只挡三个字段，规则坏在别处仍然绿
```

要写：

```go
want := deviceScore{ /* 实现前从 c2bee523 采集到的整份快照，逐字段字面量 */ }
got := scoreEvidenceAt(honestPixel6Values, honestPixel6Statuses, 2026)
if !reflect.DeepEqual(got, want) {
    t.Fatalf("honest capture changed.\n got = %+v\nwant = %+v", got, want)
}
```

`reflect.DeepEqual` 覆盖 `Axes[].Score/Coverage/Deductions`、`Undetermined`、`Caps`、`Decisive`、`BandLabel`、`CoverageLabel` —— 任何一处漂移都红。仓库里已有同样写法的先例：`docs/SECURITY-SCORE.md:174` 记的 `TestCapBndRealPixel6CaptureIsInvisible` 就是「整个 `deviceScore` 必须 `reflect.DeepEqual` 逐字段不变」。

### 5.3 变异验证（必做）

实现完成后，逐条做「拆掉规则，测试必须红」：

| 拆掉什么 | 必须变红的测试 |
| --- | --- |
| 删掉新增的 `caps = append(…DECISIVE_PROFILE_UNMATCHED…)` | T4 |
| 把 cap 提到 `switch` 外（无条件判断） | T3（pixel6 会拿到两个 cap） |
| 把 `ram_dispersion` 加进触发集合 | T6 |
| 把 `profile_unset:` 也加进触发集合 | T5 与 T2（mi8 的 gap 会被当成触发） |
| 从 `socProfiles` 删掉 `gs101` 的任意一个 core part | ~~T7~~ **实测不会红**：`cpu_core_set` 判的是交集为空，少一个 part 仍命中。见 §11.4(1) 与 `TestProfileGuardCatchesAWrittenWrongExpectation` |

---

## 六、为什么当年不给它 cap

### 6.1 git blame 给出的答案是「没有理由」

`git log -S 'HARDWARE_CHANNEL_CONFLICT' -- backend/cmd/sigmark/score.go` 只命中一个 commit：

```
ab9f4a8  安全指纹检测添加   (2026-11-26 14:57:24 +0800)
```

`git blame` 对 `score.go:1259-1264`（`else if len(conflictBasis) > 0` 那三行）**逐行指向 `ab9f4a82`**，没有后续 commit 修订过它。而该 commit 的完整 message 只有一行标题 + 一行 `Co-Authored-By`，**没有写任何设计理由**。

**所以「为什么当年不给它 cap」在 git 里查不到答案。** 这是一次「先写实现、后补文档」的典型代价，本文如实记录，不替它编一个理由。

### 6.2 文档里只有两条事后表述，都不是决策记录

| 出处 | 原文 | 性质 |
| --- | --- | --- |
| `docs/SECURITY-SCORE.md:153` | 契约表：`HARDWARE_CHANNEL_CONFLICT \| 30 \| 否` | 描述现状，无理由 |
| `docs/SECURITY-SCORE.md:701` | 「反向（声明 gs101、实测像别的芯片）不会触发 foreign，只会走 `HARDWARE_CHANNEL_CONFLICT`（30 分、非决定性）… §13 F7 给出两条修法」 | **明确把它列为已知限制**，说明作者当时知道这是缺口 |
| `本地 SCORE-REDTEAM.md（不进版本库）:699` | 「`HARDWARE_CHANNEL_CONFLICT` 且含 `ram_dispersion` \| 无 \| **可以有** \| 三个独立 RAM 通道互相差 > 8%，意味着框架在 RAM 上撒谎——这不是『疑点』」 | **红队审计时已经提出「可以有 cap」**，且限定在 `ram_dispersion` 变体 |

也就是说：**「非决定性」从一开始就是一个被记录下来的、已知的保守选择，不是遗漏。** 但它保守在**错误的通道上** —— 事后回看，`ram_dispersion`（红队建议加 cap 的那条）恰恰是唯一**不能**加 cap 的通道，因为它在诚实设备上大量命中。

### 6.3 那 30 分在实库里是谁给的（实测，含一处自我反证）

把全库 30 份逐份重放、筛出所有携带 `HARDWARE_CHANNEL_CONFLICT` 的报告，结果**只有 5 份，且 5 份的 basis 全部是 `[gpu_family]`**：

| 报告 | 那 30 分的通道 | 是否已被别的 cap 判 D |
| --- | --- | --- |
| `1ba7dc95` / `4a66ee08` / `e73b5d24` | `gpu_family` | 是（`DECISIVE_VIRTUAL_BUILD`） |
| `32632a5c` / `77ac0fc8` | `gpu_family` | **否**（现判 80/B、76/B） |

**这条实测推翻了本文初稿的一个猜测。** 初稿写「那 30 分主要由 `ram_dispersion` 贡献」，实测是**全部由 `gpu_family` 贡献，`ram_dispersion` 一次都没有单独扛过这 30 分**。所以「当年为什么不敢 cap」不能从实库分布解释 —— 库里没有一台诚实设备因为这条分支吃过那 30 分。

**能站住的理由是另一条，而且更硬**：`ram_dispersion` 不需要登记表（`hardware_facts.go:565-573`，只要求至少两个 RAM 读数），在**任何**设备上都能触发；而三条 RAM 读数天然不相等（`kernelMemTotal` 永远小于 `totalRam`）。仓库里有实测：`score_redteam_clean_test.go:18` 的 `base` 是**诚实**设备，38% 离散，判 **88 / B**。如果当年给整条分支加 cap，第一个被判 D 的就是它。

**这对 A′ 是双重利好**：库里正在吃这 30 分的通道（`gpu_family`）**恰好落在 A′ 的触发集合里**，而 5 份没有一份是诚实设备（3 份已由虚拟机 cap 判 D，2 份是 RMX5010 改机）。所以 A′ 不是「引入新判据」，而是「给已经在收 30 分的那条通道补上它一直缺的那一行 cap」。

### 6.4 现在推翻它的理由

推翻的不是「这条分支不能决定性」，而是「**这条分支里至少有一条通道可以决定性，但它和 `ram_dispersion` 共用同一个扣分码、同一行契约、同一次是否压档的判断**」—— 一个 `if` 决定全部通道，所以只要有一条通道不能 cap，整条分支就都不能 cap。A′ 做的是把这一层拆开，而不是把整条分支提权。

三条理由：

1. **触发源已经分离。** `cpu_core_set`（`hardware_facts.go:609`）与 `gpu_family`（`:636`）是 2026-11-26 之后的批次加进来的**身份级**通道，当年写那三行 `else if` 时并不存在「一类需要区分轻重的冲突通道」。今天 basis 字符串已经把通道名逐条发布，分层不需要新的实现。
2. **缺口已经被实测证明可被利用。** `本地专题文档 pixel6-score-roadmap.md（不进版本库）:145` 的红队结论是「把画像改成『谁也不是』，比留着『明明是 Pixel 6』判得轻」，`:140-141` 是它的两行实测表。这不是理论风险，是 T0/T3 两次重放的 74/D → 80/B。
3. **代价可控且可验证。** A′ 只碰 `hit` 分支的 `else if`，五份黄金文件零 diff，全库 30 份里只有 2 份改判（§3.4 与 §八）。对照 `docs/SECURITY-SCORE.md:1450` 的总结——「三条都不是『提高分数门槛』，而是**改变『什么算证据』**」——A′ 属于同一类：它没有提高门槛，它把「谁在说话」这件事从 basis 里读了出来。


## 七、本轮不关闭的边界：T5

T3 那位对手只要再多做一步 —— 把 `/proc/cpuinfo` 的 MIDR 也改成 `sm8550` 的核集 —— 结果就是 **95 / B**（§1.3 T5，实测）：

```
hwState = not_observed
basis    = [ram_dispersion cpu_core_set gpu_family overlay_codename
            profile_unset:cpu.cpuCapacity  profile_unset:memory.cmaTotal]
扣分      = SOC_FREQ_TABLE_MISMATCH(12)   ← 只剩频率阶梯这一条
cap       = 无
```

**A′ 对这一格完全无效**：没有冲突、没有 cap、连那 30 分都不再收。这与 `本地专题文档 downgrade-attack-surface.md（不进版本库）` §二点七（`:150-162`）的「三条路同时伪造」是同一件事，只是把「三条」换成了「改内核」。

设计上必须写清楚它的位置：**A′ 把门槛从「改两个属性值」提高到「改两个属性值 + `/proc/cpuinfo` 的 MIDR」，不是提高到「做不到」。** 能读 `/proc` 的伪装工具做不到，能写内核的做得到。

要在这一格上有进展，方向是 `SOC_FREQ_TABLE_MISMATCH`（12 分）之外再找一条**内核层但非 cpuinfo** 的交叉证据 —— 那属于另一个任务，本文不展开。

---

## 八、复现方法

### 8.1 取真实报告

```powershell
$base='http://192.168.1.114:48272'   # docker ps 里 sigmark-lan-api-1 的宿主端口
curl.exe -s -H "Authorization: Bearer YM" "$base/api/admin/reports/be09b564-b188-44f4-9c13-1ac40f26692f" -o sam.json
curl.exe -s -H "Authorization: Bearer YM" "$base/api/admin/reports/c2bee523-d074-4f5c-8b71-b238a74a698a" -o p6.json
curl.exe -s -H "Authorization: Bearer YM" "$base/api/admin/reports?limit=200" -o list.json
```

### 8.2 拆成 `values` / `statuses`

规则（与 `docs/AGENTS` 的口径一致，按 `group.key` 定位）：

```
for p in report.parameters:
    key = p.group + "." + p.key
    if p.status == "AVAILABLE" and p.value 非空:  values[key] = p.value
    if p.status != "AVAILABLE":                   statuses[key] = p.status
```

实测：两份 29 字段集报告各有 219 条 parameter → 205 条 `values` + 14 条 `statuses`，**无重复 key**。

### 8.3 重放

`scoreEvidenceAt(values, statuses, 2026)` 是 `score_redteam_test.go:14` 的测试辅助函数，它内部走的是 `scoreFixture` → `buildDeviceScore`，与生产路径同一套实现。

本轮的重放脚本放在仓库**之外**（`%TEMP%\sigmark-replay\`，把 `backend/` 的 `go.mod` 与 `cmd/sigmark` 整包复制出去后追加一个 `zz_replay_test.go`），原因是任务约束禁止新增 `.go` 文件。**§五 列出的八条测试落地时，脚本内容应转正成仓库内的正式测试，而不是继续留在 temp。**

### 8.4 本文所有「实测」数字的对应命令

| 数字 | 命令 |
| --- | --- |
| T0 / T1 / T2 / T3 / T4 / T5 | `go test -run TestLaunderingLadder -v` |
| T3r / T4r（与 roadmap 对齐） | `go test -run TestRoadmapExact -v` |
| 诚实 Pixel 6 97/B、编辑后 85/B（格 a） | `go test -run TestEditedRealCapture -v`，或 `TestGridAB` 的 `a/p6` |
| 格 (b) 的 80/B 与「不修 overlay 就只剩 74/B」 | `TestGridAB` 的 `b/sam`；`TestRoadmapExact` 的 `T3r` |
| MI 8 100/A 与它的 `PROFILE_UNSET` | `go test -run TestMi8ProfileUnset -v` |
| 88/B（ram_dispersion 单因） | `go test -run TestRedteamRamOnly -v` |
| 全库 61 份 + A′ 落地后的改判份数（**实测 6 份，全部 B→D**） | `cd backend; $env:SIGMARK_CORPUS_DIR='<61份目录>'; go test -run TestCorpusReplay -v ./cmd/sigmark`（语料是真实客户数据，不进仓库，故为 opt-in） |

### 8.5 数字性质对照表

| 数字 | 性质 |
| --- | --- |
| T0 74/D、T1 80/D、T2 83/D、T3 83/B、T3r 80/B、T4 88/D、T4r 85/D、T5 95/B | **实测**（真实报告重放） |
| 诚实 `c2bee523` = 97 / B、总 `coverage` 0.94、声明轴 `100 / cov 1.00`、唯一扣分是 behavior 轴的 `FIRMWARE_READ_DENIED(10)`（basis `system.virtualModules = RESTRICTED`） | **实测** |
| 诚实 `c2bee523` 改两个画像值 = 85 / B（格 a） | **实测**（`TestGridAB`） |
| `gs101` 声明的 `cpu_capacity_mismatch` + `cma_total_mismatch` 组合 | **实测**（basis 字面量） |
| MI 8 = 100 / A、声明轴 cov 0.67、`memory.cmaTotal = PROFILE_UNSET` | **实测** |
| `ram_dispersion` 单因 = 88 / B；补齐 RAM 后 = 100 / A | **实测** |
| 五份黄金：`mi8` 100/A cov 0.81、`pixel6` 82/D cov 0.94、`emulator` 80/D cov 0.67、`emulator-user10` 75/D cov 0.67、`emulator-permissive` 52/D cov 0.73 | **实测**（`testdata/*.golden.json` 逐份读出） |
| 全库 30 份：A′ 精确触发集合下新压档 **2** 份（16 份已被别的 cap 压住、12 份不受影响、8 份空报告计入 unaffected） | **实测**（`TestLibraryTriggerSet`） |
| **A′ 落地后 T3 变 83/D、`32632a5c` 变 80/D** | **已实测**（/8 落地后重放）：`32632a5c` 80/D、`77ac0fc8` 76/D，`value` 与 `coverage` 升版前后逐字节相同 —— 推算成立：cap 只改 band 不改 value（R5） |
| **A′ 落地后方案 B 会把 MI 8 打成 `?`** | **推算**：依据 `declarationBlind`（`score.go:809-833`）只在 cov < 0.5 时生效，而 mi8 声明轴 cov = 0.67；要走通必须改判据措辞，改完必然命中 mi8 |

---

## 九、结论

1. **方案 A′ 已采纳并落地**：`HARDWARE_CHANNEL_CONFLICT` 在 basis 含 `cpu_core_set` / `gpu_family` 两条之一时追加 `DECISIVE_PROFILE_UNMATCHED` cap，且**只在 `foreign` 分支不成立时**追加（保 R2、保五份黄金零 diff）。`cma_total_mismatch` 明确排除；**`cpu_capacity_mismatch` 经用户裁定也暂不纳入**，等同一颗 SoC 的第二家 OEM 真机样本。
2. **不建议方案 B**：`PROFILE_UNSET` 是我们的覆盖债，不是设备属性；按字面实现要么对 T3 无效（覆盖率 1.00，开关不亮），要么把 MI 8 从 100/A 打成 `?`。
3. **不建议照抄任务里的方案 A 措辞**：它绑在 `capacities`/`cmaMiB` 非空上，而只有 `gs101` 填了这两项，所以盖不到文档记录的那个攻击案例；且 `cmaMiB` 是 DT 值，会给 OTA 改配留下误伤面。
4. **要升版**：`/7` → `/8`，后端 `score.go:105` 与前端 `score-view.ts:142` 同一次改；字段集与 `sigmark-profile` 都不动。
5. **实测代价（/8 落地后重跑全库 61 份）**：改判 **6 份，全部 B→D**——2 份 RMX5010 改机（`gpu_family`）与 4 份 `corot` 移植 ROM 的 Pixel 6 测试机（`cpu_core_set`）。后 4 份是本文初稿漏算的：初稿依据的是每页 30 份的抽样，不是全库。它们与 `pixel6Evidence` 是同一台机器，字段集 ≥24 的同类捕获早已因 `FOREIGN_PROFILE` 判 D，因此这 4 份改判消除的是「同一台设备随字段集不同而结论不同」这个更严重的缺陷。诚实零售机零改动（MI 8 100/A、官方 ROM Pixel 6 97/B）。五份黄金除 `version` 行外零 diff；T5（95/B）不关闭。

---

## 十、这份文档刻意没做的事（写作时，现在已过时——见 §十一）

- **没有改任何代码。** A′ 的触发条件、cap 码名、断言写法都停在纸面；`score.go` / `hardware_facts.go` / 测试文件本轮零改动。
- **没有构造伪造 fixture 来论证缺口。** §1.3、§3.4、§8.4 的每个数字都来自库里真实的 30 份报告或仓库里已有的 fixture。构造只用于反证方案 B 会误伤 MI 8（§2.3）与 `ram_dispersion` 单因会误伤诚实机（§3.2 第 1 条），两处都标了「推算」。
- **没有替方案 A′ 之外的通道做决定。** `cma_total_mismatch` 为什么不进、`SOC_FREQ_TABLE_MISMATCH` 要不要提权，本文只写判据与可证伪的检验方式（§2.2），不替它们取样本。
- **没有做时间预估。** 落地顺序只由依赖关系决定：T7 护栏 → 实现 → 变异验证 → 升版 → 重跑全库，每步的完成判据写在 §五。

---

## 十一、实现回填（`sigmark-score/8` 落地实测，2026-11-27）

本节记录实现与本文预测不一致的地方。**只写实测，不写推算**；每条都附可重跑的命令。

### 11.1 落地位置

| 内容 | 位置 |
| --- | --- |
| 触发集合与理由 | `identityMismatchKeys`（`score.go`，紧邻 `nonOverlayBasis`）：只认 `cpu_core_set` / `gpu_family` 两个**精确字面量**，绝不用前缀匹配（`unregistered_soc:cpu_core_set` 语义不同） |
| cap 追加点 | `declarationAxis` 的 `else if len(conflictBasis) > 0` 分支末尾，**在 `foreign` 分支之外**，保 R2 |
| 版本 | `scoreVersion = "sigmark-score/8"`（后端 `score.go`），前端 `backend/web/src/score-view.ts` 同一次改 |
| 契约文档 | `docs/SECURITY-SCORE.md` §2.3（`HARDWARE_CHANNEL_CONFLICT` 行标注）、§6.1（新增一行 + 两处排除的实测理由 + 全库改动面表）、§8 JSON 契约的 `caps[].code` 枚举 |

### 11.2 测试对照（设计稿 → 实际测试名）

| 稿 | 实测测试 | 结果 |
| --- | --- | --- |
| T1 | `TestScoreGoldenFreezesRealDevices`（黄金文件即实现前快照） | 五份黄金 `git diff` **只有 `version` 一行**，其余逐字节不变 |
| T2 | `TestMi8KeepsItsHundredAndItsGap` | PASS（100/A，`memory.cmaTotal/PROFILE_UNSET` 仍在） |
| T3 | `TestPixel6GoldenCapsStaySingular` | PASS（cap 恰为 1 条 `DECISIVE_FOREIGN_PROFILE`） |
| T4 | `TestRegisteredSocWithUnmatchedProfileIsDecisive` | PASS（D + cap，`value` 仍出版） |
| T5 | `TestForgedCpuInfoAndRendererEscapeTheCap` | PASS（连 `cpuinfo` 与渲染器一起伪造则 cap 不触发——T5 仍开放） |
| T6 | `TestRamDispersionAloneIsNeverDecisive` | PASS（38% 离散、零 cap、非 D） |
| T7 | `TestEveryRegisteredSocConfirmsItsOwnProfile` + `TestProfileGuardCatchesAWrittenWrongExpectation` | PASS（见 11.4：**初稿对 T7 的期望是错的**） |
| T8 | `TestDecisiveCapContract` | PASS（四条 cap 逐条可达 + 反向断言无未登记 cap） |
| 新增 | `TestRegisteredSocsAreDistinguishableFromEachOther` | PASS（每条登记画像至少与其它条目在一条身份通道上可区分；`mt6985`/`sm8550` 共享核集但 GPU 家族不同，被正确放过） |

`go test -count=1 ./...` 全绿；`go vet` 与 `gofmt -l` 干净；Web `133/133`；`tsc --noEmit` 与 `vite build` 均 exit 0。

### 11.3 变异矩阵（逐条拆规则，实测哪些测试变红）

| 拆掉/改坏什么 | 实测变红的测试 |
| --- | --- |
| 删掉 cap 追加（M1） | `TestRegisteredSocWithUnmatchedProfileIsDecisive`、`TestDecisiveCapContract` |
| 把 cap 提到 `else if` 之外（M2） | `TestRegisteredSocWithUnmatchedProfileIsDecisive`、`TestPixel6GoldenCapsStaySingular` |
| 把 `ram_dispersion` 加进触发集合（M3） | `TestRamDispersionAloneIsNeverDecisive`、`TestForgedCpuInfoAndRendererEscapeTheCap` |
| 把 `profile_unset:` 加进触发集合（M4） | `TestForgedCpuInfoAndRendererEscapeTheCap` |
| 把 `gs101` 的 capacities 写错（M5） | `TestEveryRegisteredSocConfirmsItsOwnProfile`、`TestProfileGuardCatchesAWrittenWrongExpectation` |
| 从 `socProfiles` 少写一个 core part（M6） | **无**——见 11.4 |

M4 只让 T5 变红、没让 T2（MI 8）变红，原因值得记：MI 8 的硬件标签是 `not_observed`，`else if` 那条分支根本不执行，所以「把 gap 当触发源」这个错误在 MI 8 上表现为**不触发**而不是误判。真正挡住它的是 T5 那条伪造 fixture。

### 11.4 初稿错在哪（两条，都是实测推翻纸面）

**(1) T7 抓不到「少写一个 part」。** 稿子 §5.3 写「从 `socProfiles` 删掉 `gs101` 的任意一个 core part → T7 红」。实测 M6 **没有任何测试变红**，因为 `cpu_core_set` 判冲突的条件是**交集为空**（`hardware_facts.go`：任一 part 命中即 confirmed）。少写一个 part，设备剩下的 part 仍然命中，冲突照旧不发生——这不登记表的漏洞，是这条通道的定义。

修正后的 T7 拆成两档，并把这个边界写成断言而不是留白：

- 有真机原子的 SoC（`gs101` 从 Pixel 6、`sdm845` 从 MI 8）用**写在测试里的常量**构造诚实读数，因此期望值写错（M5）必红。
- 没有真机样本的四个条目只能从登记表推导，只能证明「条目自洽」。**这条限制写在测试注释里，评测时不会被当成已验证。**
- `TestProfileGuardCatchesAWrittenWrongExpectation` 把三种情形钉死：写错 capacities → 标签 `hit`（但**不出 cap**，因为 `cpu_capacity_mismatch` 按裁定不在触发集合）；核集完全认不出 → `hit`；少写单个 part → 仍 `not_observed`。

**(2) 全库改动面是 6 份，不是 2 份。** 稿子依据的是每页 30 份的抽样（`limit=30`），不是全库。按 61 份重放：6 份 B→D，其中 2 份 RMX5010 改机（`gpu_family`）与 4 份 `corot` 移植 ROM 的 Pixel 6 测试机（`cpu_core_set`，字段集 22/23，缺 `cpuCapacity`/`cmaTotal` 因而当年识别不出 foreign）。后 4 份与 `pixel6Evidence` 是同一台机器，字段集 ≥24 的同类捕获早已判 D，**所以这次改判消除的是「同一台设备随字段集不同而结论不同」**，而不是新增了一个更严的判据。诚实零售机零改动。

### 11.5 复现命令

```powershell
cd backend
go test -count=1 ./...                                  # 全绿
$env:SIGMARK_CORPUS_DIR='<61 份语料目录>'
go test -count=1 -run TestCorpusReplay -v ./cmd/sigmark  # 逐份打印，6 份 D
cd web; npm.cmd test; npx.cmd tsc --noEmit; npm.cmd run build
```
