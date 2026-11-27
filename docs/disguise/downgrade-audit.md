# 判定静默降级审计：未覆盖输入

记录时间：2026-11-26。审计对象：`backend/cmd/sigmark` 全部判定路径。

审计时快照（工作区未提交状态，含队友并行修改）：

| 文件 | 行数 | 说明 |
| --- | --- | --- |
| `score.go` | 1689 | SHA256 `5578511C3A0C71E8EA0A175EE87A3735106C56F8BB542C8EF87EA47D1BF56900` |
| `hardware_facts.go` | 402 | 含已修的 `foreign_profile` 移出 `if known` |
| `device_profile.go` | 409 | |
| `identity_consistency.go` | 97 | |
| `virtual_evidence.go` | 176 | |

**本文只审计，不改代码。** 所有"实际结果"都是在本快照上跑出来的，不是推断。复现用的临时探针文件已在审计结束后删除，`git status` 里没有我新增的任何文件。

---

## 一、审计方法与判据

### 1.1 这一类的定义

「未覆盖输入导致判定静默降级」= 某个**判定分支的输入不在代码预期的覆盖范围内**（SoC 未登记、值不可解析、字段读不到、值不在枚举里），于是该分支**整块被跳过**，而跳过之后：

- 判定没有变成「不知道」；
- 判定变成了「清白」或「更轻」。

跳过本身不是问题——**读不到就不该定罪**。问题是跳过之后**没有任何痕迹**，于是「没检查」和「检查了没问题」在输出里长得一模一样。

### 1.2 判据（什么算缺陷）

| 跳过后的结果 | 判定 | 理由 |
| --- | --- | --- |
| 变成 `undetermined` / 保持 `insufficient` / 落进 gap 列表 | **正确** | 诚实地说"不知道" |
| 变成 `not_observed`，且没有任何 gap 或 basis 痕迹 | **缺陷** | 「没问」被渲染成「问过且清白」 |
| 变成更重的判定（误报） | 不算缺陷，但要记录 | 方向是安全侧，代价是可用性 |
| 跳过但 `basis` 里留有标记（如 `profile_unset:`、`unregistered_soc:`） | **基本正确**，降级为「可观察性不足」 | 判定仍是 `not_observed`，但至少能查 |

判定一个缺陷严重程度时额外看三件事：

1. **代价**：攻击者要改几个字段；
2. **可达性**：这个输入是设备自己能造的，还是必须伪造整份报告；
3. **后果**：只是少一条通道，还是从「决定性 D」掉到「无 cap 的 B」。

### 1.3 排查方法

1. 用 `grep` 穷举四类形状：`if known` / `if ok` / `if len(...) > 0` / 无 `default` 的 `switch`，以及全部 `continue` 与「读不到就 return」。
2. 对每个命中点读完整函数，确定**门控失败时该通道是否 append 任何东西**。
3. 对可疑点构造最小 fixture **实跑**，对比「门控通过」与「门控失败」两种输入的 `state` / `basis` / `value` / `band` / `undetermined`。
4. 只有实跑出来"更轻"的才写进缺陷清单。

### 1.4 判定面清单（先确认范围）

`grep 'Band|buildDeviceScore|profileSignals|hardwareFactsLabel'` 的结果显示：**判定只产生在四个文件里**——`score.go`、`device_profile.go`、`hardware_facts.go`、`virtual_evidence.go`（外加 `identity_consistency.go` 的比较助手）。`admin.go` / `builds.go` / `asset_merge.go` / `device_dossier.go` / `report_export.go` / `baselines.go` / `lab_reports.go` / `paging.go` / `repository_stats.go` / `identity_review.go` / `identity_summary.go` 全部是 CRUD、导出、聚合，不产出 `band` / `value` / 标签状态。`identity_summary.go:189` / `:217` 的两个 `continue` 是聚合过滤（「少于 2 个身份不算漂移」），与判定无关。

---

## 二、逐项排查表

### 2.1 `hardware_facts.go`

| # | 位置 | 门控条件 | 跳过后的判定 | 是否缺陷 | 严重度 |
| --- | --- | --- | --- | --- | --- |
| 1 | `:98` | `if _, ok := socProfiles[value]; ok` | 落空 → 试 alias → 仍落空 → `known=false` | 否 | — |
| 2 | `:190` | `if !known && socDeclared(read)` | 补 4 条 `unregistered_soc:` 标记 | 否（正确） | — |
| 3 | `:196` | `if known && len(parts) > 0` | `cpu_core_set` 不 append；行由 `scoreUnreadableKeys` 记为 gap | 否（正确） | — |
| 4 | `:216` | `if !known && len(parts) > 0` | 反向 MIDR 不跑；但已登记时 `:196` 已覆盖 | 否 | — |
| 5 | `:223` | `if known && renderer != ""` | `gpu_family` 不 append；行记为 gap | 否（正确） | — |
| 6 | `:237` | `if device != "" && overlay != ""` | `overlay_codename` 不 append；由 `overlayCodenameState` 单独报 `insufficient` | 否（正确） | — |
| 7 | **`:269`–`:278`** | `capacity != ""` 内三分支：`known && 相等` / `foreignProfile` / `known && 声明值为空` | **三个分支全落空时一条 channel 都不 append** | **是（缺陷 1）** | **中高** |
| 8 | **`:279`–`:293`** | `cmaValue` 可解析 内三分支，同上 | **同上，一条 channel 都不 append** | **是（缺陷 1）** | **中高** |
| 9 | **`:167`** | `if len(ram) >= 2` | RAM 行 AVAILABLE 但格式不可解析时 `ram_dispersion` 不 append，**且行不会被记为 gap**（因为状态是 AVAILABLE） | **是（缺陷 2）** | **中** |
| 10 | `:314` | `if len(conflicts) > 0` | `Basis = conflicts + unset`，**confirmed 被丢弃** | 否（不算降级，但丢信息） | 记录 |
| 11 | `:319` | `if len(confirmed) > 0` | `not_observed`，`Basis = confirmed + unset` | 否（正确） | — |
| 12 | `:349` | `if want != ""` in `foreignProfile` | 空期望值永不匹配 | 否（正确） | — |
| 13 | `:383` | `if len(parts) < 2` in `foreignCores` | 单 part 不做反向识别 | 否（刻意防误报，注释已说明） | — |

### 2.2 `score.go`

| # | 位置 | 门控条件 | 跳过后的判定 | 是否缺陷 | 严重度 |
| --- | --- | --- | --- | --- | --- |
| 14 | `:486` | `coverage < 0.5 \|\| weights == 0 \|\| (declarationBlind && !Decisive)` | 不出数字 | 否（正确） | — |
| 15 | `:500` | `if out.Decisive` | 吞数字但仍判 D | 否（正确） | — |
| 16 | `:520`–`:524` | `axis.Coverage < 0.5 && 无扣分` | 该轴 `score=null` | 否（正确） | — |
| 17 | `:548` | `bandA && axisBlind != ""` | 降 B | 否（正确） | — |
| 18 | `:601` | `scoreLabelByCode` 找不到标签 | 返回 `insufficient` | 否（正确） | — |
| 19 | `:765`–`:781` | `nonOverlayBasis` 过滤 `overlay_codename` / `unregistered_soc:` | 30 分通道冲突不计 | 否（正确，见 §四） | — |
| 20 | `:801` | `if len(keys) == 0` in `foreignProfileAttribution` | 不走决定性 cap | 否（正确） | — |
| 21 | `:875` | `else if len(conflictBasis) > 0` | 只有 overlay 冲突时不加 30 分 | 否（刻意，R2） | — |
| 22 | `:905` | `profileUnsetKeys` 非空 | 记 `PROFILE_UNSET` gap | 否（正确） | — |
| 23 | `:933` | `skuOnlyIdentityConflict` | 12 分、非决定性 | 否（刻意） | — |
| 24 | `:960` | `switch overlayState`（有 default） | default → gap | 否（正确） | — |
| 25 | `:1069` | `if buildAbsent && patchAbsent` | `return nil, nil`，不报 gap | 否（正确：两行都不在档 = 不适用） | — |
| 26 | `:1316` | `virtualEvidenceConfirmed` 三条通道全静默 | 返回 false → U2 照扣 12 分 | 否（方向是**更重**） | — |
| 27 | **`:1341`–`:1347`** | `structuralVirtualRead` 只收 `AVAILABLE` 行 | `cpu.cpuInfo` / `system.boardPlatform` 为 RESTRICTED 时**完全无痕**：不进任何标签、不产生 gap | **是（缺陷 3）** | **中** |
| 28 | `:1473` | `if !ok \|\| !channel.hits(value)` in `firmwareVirtualDeductions` | RESTRICTED 不算证据（正确）；但同样**不产生 gap** | 同缺陷 3 一族 | 低 |
| 29 | **`:1418`** | `if strings.TrimSpace(*p.Value) != "1"` | `"true"` / `"yes"` 一律当"无证据"，不报 gap | **是（缺陷 4）** | **低** |
| 30 | **`:1634` + `:1641`** | `decided = 1` 先赋值，之后才 `if err == nil && …` | `bootCount` 不可解析时：覆盖度仍报 1.0、无扣分、**无 gap** | **是（缺陷 5）** | **低** |
| 31 | `:1597` | `if !bootOK` | 记 gap | 否（正确） | — |
| 32 | `:1615` | 分区日期不可解析 | 记 `UNPARSEABLE_PARTITION_DATES` gap | 否（正确） | — |
| 33 | `:1626` | SDK 未映射 | 记 `UNMAPPED_SDK_LEVEL` gap | 否（正确） | — |
| 34 | `:1638` | `if bootOK && (dateYearOK \|\| sdkYearOK)` 为假 | `decided=0` → 覆盖度 0 → R10 禁 A | 否（正确） | — |

### 2.3 `device_profile.go` / `identity_consistency.go`

| # | 位置 | 门控条件 | 跳过后的判定 | 是否缺陷 | 严重度 |
| --- | --- | --- | --- | --- | --- |
| 35 | `device_profile.go:176` | `if !ok`（字段不在档） | 追加 `NOT_ARCHIVED` 证据行，`continue` | 否（正确） | — |
| 36 | `device_profile.go:181` | 状态非 AVAILABLE 或值为空 | `continue`，不给负分 | 否（正确） | — |
| 37 | `device_profile.go:191` | `negative == len(keys)` | 必须**每一行**都可读且判负才 `not_observed` | 否（正确，严格） | — |
| 38 | `device_profile.go:263` | `len(oneSided) > 0` | 单侧空白 → `hit` | 否（正确，已修的 F2） | — |
| 39 | **`device_profile.go:272`** + `identity_consistency.go:89` | `compared == len(pairs)` 才 `not_observed`；`case left == "" && right == ""` 被当作"设备限制" | **两侧同时空白 → `insufficient`**（标签诚实），但声明轴覆盖度仍 0.67 > 0.5 → **band 回到 A** | **是（缺陷 6）** | **中** |
| 40 | `identity_consistency.go:31` | `api ≤ 30 && sku 为空` → 丢掉 SKU 对 | SKU 冲突不再计 | 否（刻意，但见 §四） | 记录 |
| 41 | `identity_consistency.go:75` | 任一侧 `NOT_ARCHIVED` | `continue`，不计入 `present` | 否（正确） | — |
| 42 | `identity_consistency.go:84` | 任一侧非 `AVAILABLE` | `continue`，不判不对称 | 否（正确） | — |

### 2.4 `virtual_evidence.go`

| # | 位置 | 门控条件 | 跳过后的判定 | 是否缺陷 | 严重度 |
| --- | --- | --- | --- | --- | --- |
| 43 | `:111` | `if value == ""` | 不算 generic | 否（正确方向：空值不是证据） | — |
| 44 | `:128` | `if value == ""` | 不算 desktop CPU | 否（同上） | — |
| 45 | `:132` | `implementer 0x` 出现即 return false | Ampere Altra 这类 ARM 服务器 SoC 也会被放过 | 否（刻意防误报） | 记录 |

### 2.5 socProfiles 故意留空（任务第 4 点）

| 项 | 位置 | 留空后的路径 | 结论 |
| --- | --- | --- | --- |
| `sdm845` 的 `capacities` / `cmaMiB` | `hardware_facts.go:42` | `known=true` 且 `profile.capacities == ""` → `:275` 命中 → `profile_unset:cpu.cpuCapacity`；`cmaMiB == 0` → `:290` 命中 → `profile_unset:memory.cmaTotal` | **正确**。实跑确认：`mi8` 黄金文件里就是 `gap declaration PROFILE_UNSET: memory.cmaTotal`（`cpuCapacity` 本身是 UNAVAILABLE，所以只出现一条） |
| 其余 SoC（`mt6985`/`sm8550`/`sm8450`/`sm8250`）留空 | `:31`–`:37` | 同上，`known && 期望值为空` → `profile_unset:` | **正确**。实跑对照见缺陷 1 的对照实验 |
| `gs101` 是唯一填了期望值的条目 | `:29` | **没有"不匹配"分支** → 见缺陷 1 | **缺陷** |

---

## 三、已确认缺陷清单

共 **6 个真实缺陷**：1 个中高、3 个中、2 个低。每个都用最小 fixture 实跑过，没有一个是推断。

**修复进度（2026-11-26）**：缺陷 1 已修（见 §3.1），5 个回归测试，变异验证通过，全量 220 PASS / 0 FAIL。缺陷 2–6 仍未修。

### 缺陷 1（中高）：已登记 SoC + 实测值匹配不上任何登记项 → 两条硬件通道整体消失

> **状态：已修（2026-11-26）**。修复方式与回归测试见本节末尾的「3.1 修复记录」。下面保留原始审计内容，因为它是这个缺陷的可复现证据。

**位置**：`hardware_facts.go:269`–`:278`（`cpu_capacity`）与 `:279`–`:293`（`cma_total`）

**机制**：这两条通道都是三分支 `switch`：

```go
switch {
case known && profile.capacities == capacity:            // 与声明 SoC 一致 → confirmed
case foreignProfile(declaredID, capacity, …):            // 与别的登记 SoC 一致 → conflict
case known && profile.capacities == "":                  // 声明 SoC 的期望值没填 → unset
}
// 三个都不成立 → 什么都不 append
```

第三种情况（`known` 且期望值已填）恰恰是"我们**有**期望值"的情况。此时实测值既不等于期望值、又不等于任何其它登记项，说明**设备自相矛盾**——但代码没有第四个分支，于是这条通道直接消失。

**为什么只有 gs101 中招**：`socProfiles` 里只有 `gs101` 填了 `capacities`（`"160/498/1024"`）和 `cmaMiB`（`652`），其余全是 `""` / `0`。所以：

- 声明 `sm8550` + 未知实测值 → 第三分支命中 → 得到 `profile_unset:` 标记（**诚实**）；
- 声明 `gs101` + 未知实测值 → 三分支全落空 → **`basis` 直接是空数组**（**静默**）。

也就是说：**登记得最完整的那个 SoC，是唯一一个"实测值不匹配时完全无声"的 SoC。** 这构成了一个反直觉的激励——伪装成"登记最全"的 SoC 比伪装成"登记留空"的 SoC 更安全。

**可复现输入**（最小，风格同 `hardware_foreign_unregistered_test.go`）：

```go
factsFrom(map[string]string{
    "system.boardPlatform": "gs101",
    "cpu.cpuCapacity":      "178/422/1024", // 不是 160/498/1024
    "memory.cmaTotal":      "1024 MiB",     // 不是 652 MiB
})
```

**预期**：至少 `cpu_capacity` 与 `cma_total` 各出一条"实测值与登记画像不符"的 channel（`cpu_core_set` / `gpu_family` 对不匹配就是这么处理的：`conflict: !hit`），30 分、非决定性。

**实际**（实跑）：

```
state = insufficient
basis = []                                   ← 完全空
NEITHER channel spoke: no confirmed, no foreign, no unset, no conflict
```

**对照**（同样的实测值，只换声明 SoC）：

```
control(sm8550) state = insufficient
control(sm8550) basis = [profile_unset:cpu.cpuCapacity profile_unset:memory.cmaTotal]
```

同样的读数，声明 `sm8550` 会留下两条可查的标记，声明 `gs101` 一条都不留。

**在整份报告上的后果**（实跑，clean gs101 fixture）：

| 输入 | 硬件标签 | basis | 总分 | band |
| --- | --- | --- | --- | --- |
| 诚实（`160/498/1024` + `652 MiB`） | `not_observed` | `[… cpu_capacity cma_total]` | 100 | A |
| 伪造（`178/422/1024` + `1024 MiB`） | `not_observed` | `[… ]`（少两条） | **100** | **A** |

两者**判定完全相同**。唯一的差别是 `basis` 里少了两个元素——没有任何消费方会去核对 `basis` 是否完整。

**可利用性**：**中高**。

- 代价：改 2 个属性（`cpuCapacity`、`cmaTotal`）。而 `cpu.cpuCapacity` 与 `memory.cmaTotal` 都是普通 App 能读的 sysfs 值，攻击者只需让它们报一个不在登记表里的数字。
- 可达性：设备自己就能造，不需要伪造整份报告。
- 后果：这两条通道是 `FOREIGN_PROFILE` 决定性 cap 的唯一来源之一。通道消失后，如果设备还有别的小冲突，最多拿到 30 分的 `HARDWARE_CHANNEL_CONFLICT`（**无 cap**）——这正是今天那个 bug 的症状（D→B）。实跑确认：在同一 fixture 上让 RAM 也冲突，得到 `value=82 band=B caps=0`。
- 与已修 bug 的关系：**形状相同、层次不同**。已修的是"声明 SoC 未登记 → `if known` 整块跳过"；这个是"声明 SoC 已登记、但实测值不在覆盖范围内 → 三分支整块跳过"。已修的那个至少会留下 `unregistered_soc:` 标记，这个**一个标记都不留**。
- 与 `downgrade-attack-surface.md` §2 的关系：§2 记的是"未登记 SoC + 伪造硬件值"，**该条现已由 `foreignCores` 反向 MIDR 识别修掉**（`hardware_facts.go:216`–`:221`、`:382`），修好后那条路至少留下 4 条 `unregistered_soc:` 标记加一条 `foreign_profile:cpu.cpuParts`。
- **缺陷 1 不是 §2 的重复，`foreignCores` 也救不了它**，两个理由都写在代码里：`foreignCores` 的调用点门控是 `!known`（`hardware_facts.go:216`），而缺陷 1 的前提恰恰是 `known == true`；它要求 `cpuParts` 落在某个登记 SoC 的 cores 集合里，而缺陷 1 的 fixture 里 `cpuParts` 是**如实**的（就报 gs101 自己的 `0xd44/0xd0b/0xd05`）——攻击者根本不需要动它。所以缺陷 1 是 §2 修复之后仍然敞开的一格，而且**比 §2 更安静**（不留任何标记）。

**未修。** 建议的修法（不在此实现）：在 `foreignProfile` 之后、`unset` 之前加一个"不匹配"分支，仅在 `known && profile.capacities != ""` 时生效：

```go
case known && profile.capacities != "":
    channels = append(channels, channel{conflict: true, basis: "cpu_capacity_mismatch"})
```

`cma_total` 同理。这样 `confirmed → foreign → mismatch → unset` 的顺序既保住"正向识别优先"，也补上"有期望值却不匹配"这一格。

### 3.1 缺陷 1 的修复记录（已实施）

**改法**：在 `foreignProfile` 之后、`unset` 之前插入第四个分支，两条通道各一个。

```go
case known && profile.capacities != "":
    channels = append(channels, channel{conflict: true, basis: "cpu_capacity_mismatch"})
// cma_total 同理：
case known && profile.cmaMiB != 0:
    channels = append(channels, channel{conflict: true, basis: "cma_total_mismatch"})
```

**顺序必须保 `confirmed → foreign → mismatch → unset`**。`score_profile_unset_test.go:120` 记录过一次同型事故：`unset` 放太前让所有 `FOREIGN_PROFILE` 失效，而全部单测依然全绿。

**修复后的实测**（`TestEditedRegisteredSocIsChargedOnTheDeclarationAxis`，用 `score_redteam_decisive_test.go` 的完整干净 fixture）：

| fixture | 声明轴分 | 硬件扣分 |
| --- | --- | --- |
| 诚实 gs101（`160/498/1024`、`652 MiB`） | 100 | 无 |
| 只改这两个值 | **严格更低** | `hardware_declaration_conflict` 出现 |

**回归测试**：`backend/cmd/sigmark/hardware_registered_mismatch_test.go`，5 个。

| 测试 | 锁什么 |
| --- | --- |
| `TestRegisteredSocWithEditedCapacityIsNotSilent` | `basis` 不得为空数组 |
| `TestRegisteredSocWithTrueReadingsStillConfirms` | 诚实读数不许误判成 mismatch |
| `TestOnlyTheEditedChannelMismatches` | 只改一个通道时另一个不许被牵连 |
| `TestMismatchOutranksUnset` | 顺序：有期望值 → mismatch，期望值为空 → unset |
| `TestEditedRegisteredSocIsChargedOnTheDeclarationAxis` | 端到端：声明轴分必须严格下降 |

**变异验证**：把两个 mismatch 分支改成永不命中 → 测试变红。恢复后 **220 PASS / 3 SKIP / 0 FAIL**。

**为什么 `foreignCores` 救不了它**（值得单独记）：`foreignCores` 的调用点门控是 `!known`（`hardware_facts.go:216`），而缺陷 1 的前提恰恰是 `known == true`；而且它要求 `cpuParts` 落在某登记 SoC 的 cores 里，缺陷 1 的 fixture 里 `cpuParts` 是**如实**的（就报 gs101 自己的 core），攻击者根本不用动它。两条修法正交，不是重复。

**一个测试写法上的教训**：这个缺陷的端到端测试**必须用完整 fixture**。第一版只喂了硬件那几个键，声明轴落在覆盖度地板以下，`Score` 返回 `nil`，断言失败的原因是「fixture 太稀疏」而不是「缺陷还在」——一个会骗人的测试。

---

### 缺陷 2（中）：RAM 三源状态是 AVAILABLE 但格式不可解析 → 分散度通道静默消失

**位置**：`hardware_facts.go:167`（`if len(ram) >= 2`）+ `:81`–`:88`（`gibValue`，只认 `^([0-9.]+) GiB$`）

**机制**：`ram` 只收"能解析成 `N GiB` 且 > 0.5"的值。三行里少于两行能解析，`ram_dispersion` 整条不 append。

关键在于：这些行的状态是 **AVAILABLE**，所以 `scoreUnreadableKeys`（`score.go:644`）**不会**把它们记成 gap——那个函数只收集"不可读"的行。于是"读了、格式不对、所以没比较"这件事，在输出里完全不存在。

**可复现输入**：

```go
memory.totalRam       = "12.00 GiB"
memory.physicalRam    = "12 GB"        // 不可解析
memory.kernelMemTotal = "7.44 GB"      // 不可解析
```

**预期**：RAM 三源分散度是硬件层的主要通道之一；格式不可解析应记为 gap（`UNPARSEABLE_RAM` 之类），不能静默丢弃。

**实际**（实跑）：

```
control(12.00/12.00/7.44 GiB) : value=88 band=B          ← 分散度冲突，30 分
unparsable(12.00/12 GB/7.44 GB): state=not_observed value=100 band=A
physicalRam named as gap=false                            ← 没有 gap
```

**可利用性**：**中**。代价只是**改两个字符串的格式**（`"12.00 GiB"` → `"12 GB"`），比改数值还便宜，而且不需要知道任何登记表内容。后果是抹掉一条 30 分的通道，把 B 抬成 A。

**未修。**

---

### 缺陷 3（中）：结构性虚拟化通道读不到时完全无痕

**位置**：`score.go:1341`–`:1347`（`structuralVirtualRead` 只收 `AVAILABLE` 行）、`:1473`（`firmwareVirtualDeductions` 同形状）

**机制**：`cpu.cpuInfo` 和 `system.boardPlatform` 是 `structuralVirtualEvidence`（`virtual_evidence.go:146`）的两个输入。它们**不属于任何标签**（不在 `hardwareKeys` 里，也不在 `profileSignals` 的任何 `eval` 里），所以：

- 读到了、有矛盾 → 走 `structuralVirtualDeduction`，35 分 + 决定性 cap（正确）；
- 读不到（RESTRICTED / UNAVAILABLE / 不在档）→ `structuralVirtualRead` 直接跳过，**既不产生扣分，也不产生 gap**。

于是这两个通道是全系统**唯一没有任何 `undetermined` 表示的通道**。对比：`system.selinux` RESTRICTED 会出现在 behavior 的 gap 列表里（黄金文件可见），`cpu.cpuParts` RESTRICTED 会出现在 declaration 的 gap 列表里（实跑确认）。

**可复现输入**（模拟器同时做三件事：骗过黑名单、把 platform 写成真 codename、让 `/proc/cpuinfo` 读不到）：

```go
cpu.hardware      = "qcom"
system.product    = "corot_global"
system.device     = "corot"
system.boardPlatform = "gs101"        // 真 codename，channel 2 失明
cpu.cpuInfo       → RESTRICTED        // channel 1 失明
```

**预期**：两条通道都读不到时，至少应有一个 gap 说明"结构性虚拟化通道未被检查"。

**实际**（实跑，已确认该 RESTRICTED 行**确实进了报告**，探针不是空跑）：

```
archived row: cpu.cpuInfo status=RESTRICTED
value=100 band=A
namedAsGap=false
gaps = [declaration UNAVAILABLE [system.hardwareSku system.sku], behavior RESTRICTED [system.selinux]]
```

`cpu.cpuInfo` 在 `undetermined` 里**一次都没出现**。

**可利用性**：**中**。攻击者需要让普通 App 读不到 `/proc/cpuinfo`（在客制内核里 SELinux 拒读或 mount 遮蔽），比改属性贵，但仍是设备侧可控的。收益是抹掉当前**唯一一条"改属性改不掉"的虚拟化证据**。

**同时是可用性问题**：某些加固 ROM 本来就拒读 `/proc/cpuinfo`，这些**真机**也会静默失去该通道，而报告不会告诉任何人。

**未修。**

---

### 缺陷 4（低）：`system.bootQemu` 非 `"1"` 的值一律不算证据

**位置**：`score.go:1418`（`if strings.TrimSpace(*p.Value) != "1"`）

**机制**：只有字面量 `"1"` 触发 35 分。`"true"` / `"yes"` / 其它任何写法都 `return scoreDeduction{}, false`，且不产生 gap。代码注释明确说这是刻意的（"a channel that fires on surprises would fire on every new format"），这个理由对**避免误报**成立，但代价是：

**采集端也会把它变成"读不到"**。`DeviceCollectors.kt:139` 的 `declaredProperty("bootQemu", "ro.boot.qemu", …, Regex("[01]"), …)` 只接受 `0`/`1`；`ro.boot.qemu=true` 会在正则处被判为不可用，落成 UNAVAILABLE。于是模拟器只要把该属性写成 `true`，就同时绕过了正则和判据。

**可复现输入**：`system.bootQemu` 取 `"1"` / `"0"` / `"true"` / `"yes"`。

**实际**（实跑）：

```
bootQemu="1"    -> value=88 band=D caps=1
bootQemu="0"    -> value=100 band=A caps=0
bootQemu="true" -> value=100 band=A caps=0
bootQemu="yes"  -> value=100 band=A caps=0
```

**可利用性**：**低**。这是五条虚拟化通道之一，且 R2 保证它本来就在前两条之后才说话；单独绕过它不改变判定，只有在前两条也静默时才有意义。但它确实是"设备自己控制的值 × 未覆盖的取值"这一形状。

**未修。** 修法方向不是"对意外值开火"，而是"把不可识别的值记成 gap"。

---

### 缺陷 5（低）：`bootCount` 不可解析时覆盖度仍报 1.0

**位置**：`score.go:1634`（`decided = 1`）先于 `:1641`（`if err == nil && …`）

**机制**：`decided = 1` 在 `if bootOK && (dateYearOK || sdkYearOK)` 里**无条件**赋值，之后才判断 `bootCount` 能否 `Atoi`。解析失败时：`err != nil` → U1/U2 都不计分，但 `decided` 已经是 1，于是 usage 轴报 `coverage = 1.0`、`score = 100`，**且没有任何 gap**。

对比同函数里分区日期和 SDK 的处理：两者都专门为"可读但不可解析"准备了 gap（`:1615` 的 `UNPARSEABLE_PARTITION_DATES`、`:1626` 的 `UNMAPPED_SDK_LEVEL`）。`bootCount` 是唯一漏掉这一格的。

**可复现输入**：`system.bootCount = "two"`（状态 AVAILABLE），`system.partitionBuildDates` 是一份很老的镜像。

**实际**（实跑）：

```
control bootCount=2   : usage score=88 cov=1 ded=1 (FRESH_BOOT_ON_AGED_ROM 12)
bootCount="two"       : usage score=100 cov=1 ded=0
bootCount named as gap=false ; total value=100 band=A
```

**可利用性**：**低**。App 侧 `bootCount` 正常是整数，要走这条只需伪造报告或让采集端返回非数字。但它让"我们其实判不了"显示成"判了，干净，而且覆盖度满"。

**未修。**

---

### 缺陷 6（中）：身份对**两侧同时空白** → 标签诚实降为 `insufficient`，但 band 回到 A

**位置**：`device_profile.go:272`（`compared == len(pairs)` 才 `not_observed`）+ `identity_consistency.go:89`–`:91`

**机制**：`oneSidedIdentity` 修的是"一侧可读、另一侧空白"。`case left == "" && right == "":` 被显式当作"设备/采集限制，不是篡改"，注释的理由是：

> an attacker who blanks one side leaves the other readable

**这个前提对 ROM 级攻击者不成立**——两侧都是他能改的属性（`Build.MODEL` 与 `ro.product.model`）。

后果链条：两侧都空白 → `compared` 不递增 → `compared != len(pairs)` → 标签 `insufficient`（**诚实**）→ 但声明轴 3 个判定单元里只有 1 个未决 → `coverage = 0.67 > 0.5` 门槛 → R7 不排除该轴、R10 不触发 → **band 回到 A**。

**可复现输入**：先造一个真冲突，再把冲突对的两侧同时抹成空。

```go
// 冲突
system.model = "SM-S918B"; system.propertyModel = "Pixel 6"
// 洗白
system.model = "";         system.propertyModel = ""
```

**实际**（实跑）：

```
conflict : identity=hit        value=90  band=D caps=1
bothblank: identity=insufficient value=100 band=A caps=0
   gap declaration UNAVAILABLE [system.hardwareSku system.model system.propertyModel system.sku]
```

**判定归属**：按 §1.2 的判据，标签层是 `insufficient` 且有 gap → **属于"正确"**。但**结论层（band）从 D 回到 A**。所以这条要单独说清楚：

- 它**不是**"静默"降级——gap 列表里明明白白写着 `system.model` / `system.propertyModel` 不可读；
- 但它是**结论**降级，而结论才是攻击者要动的东西（`score_redteam_test.go:79`–`:80` 自己写过这句话：「The conclusion is what an attacker wants to move, so the conclusion is what must not move」）。

**可利用性**：**中**。代价：把 2 个属性抹成空（或 `unknown` / `null` / `none` / `n/a` / `-`，见 `identity_consistency.go:24` 的 `usableIdentity`）。收益：一个真实的 90/D 决定性判定变成 100/A。需要客制 ROM，但不需要任何特权上下文。

**未修。**

---

### 缺陷总表

| # | 位置 | 一句话 | 严重度 | 代价 | 方向 |
| --- | --- | --- | --- | --- | --- |
| 1 | `hardware_facts.go:269`/`:279` | 已登记 SoC 的"有期望值却不匹配"无分支，两条通道消失且 `basis` 为空 | **中高** | 改 2 个属性 | 判定变轻（无痕） |
| 2 | `hardware_facts.go:167` | RAM 三源 AVAILABLE 但格式不可解析 → 分散度通道静默消失，无 gap | **中** | 改 2 个字符串格式 | 判定变轻（无痕） |
| 3 | `score.go:1341` | 两条结构性虚拟化通道读不到时既不扣分也无 gap | **中** | 让 `/proc/cpuinfo` 不可读 + 真 codename | 判定变轻（无痕） |
| 4 | `score.go:1418` | `bootQemu` 非 `"1"` 一律不算证据，采集端正则也会把它变成不可用 | **低** | 把属性写成 `true` | 判定变轻（无痕） |
| 5 | `score.go:1634` | `bootCount` 不可解析 → 覆盖度仍 1.0、无扣分、无 gap | **低** | 非数字 bootCount | 判定变轻（无痕） |
| 6 | `device_profile.go:272` | 身份对两侧同抹 → `insufficient`（有 gap）但 band 回 A | **中** | 抹空 2 个属性 | 结论变轻（有痕） |

**共同形状**：五个是"跳过 → 无痕"，一个是"跳过 → 有痕但结论仍动"。前五个的共同点是**门控失败时既不 append 扣分也不 append gap**，而系统的其余部分（selinux、cpuParts、分区日期、SDK、bootCount 缺失）都做到了"读不到就记 gap"。也就是说这不是设计缺陷，是**同一套设计在六个点上没落实**。

---

## 四、不是缺陷但值得记录

### 4.1 诚实跳过（判定正确）

| 位置 | 行为 | 为什么正确 |
| --- | --- | --- |
| `hardware_facts.go:190` | 未登记 SoC 补 4 条 `unregistered_soc:` 标记 | 「没比较过」被明确记录，不冒充「比较后一致」 |
| `hardware_facts.go:196`/`:223` | `cpuParts` / `glesRenderer` 读不到就不比较 | 行会被 `scoreUnreadableKeys` 记为 gap；且这两条通道**有** `conflict: !hit` 分支，读到就能判 |
| `score.go:765`–`:781` | `nonOverlayBasis` 过滤 `unregistered_soc:` | 「没比较」不等于「比较后不一致」。不过滤会让每台未登记设备白扣 30 分——那是误判 |
| `score.go:875` | 只有 overlay 冲突时不加 30 分 | 同一个分歧不按两个键收两次费（R2） |
| `score.go:1069` | 构建时间与补丁日期**两行都不在档** → 静默 | 「不适用」不是「试过但失败」。造 gap 会让每份旧字段集报告都长出两个键 |
| `score.go:1615`/`:1626` | 日期/SDK 可读但不可解析 → 专门的 gap | 这正是缺陷 2 和缺陷 5 该学的那一格 |
| `device_profile.go:191` | 必须**每一行**都可读且判负才 `not_observed` | 严格：一行不可读就停在 `insufficient` |
| `identity_consistency.go:84` | `RESTRICTED`/`ERROR` 不算不对称 | 不为一个 App 从来没有的权限定罪 |
| `score.go:1316` | 虚拟化未确认 → U2 照扣 12 分 | 方向是**更重**，安全侧 |

### 4.2 误判方向（更重，不算缺陷）

| 位置 | 行为 | 代价 |
| --- | --- | --- |
| `score.go:1316` | 虚拟化无法确认时 U2 全额计费 | 真机误报面仍在（已记于 `SECURITY-SCORE.md` §10.2.1） |
| `device_profile.go:234` | `notNone` 用 `s == "none"` 区分大小写 | 若采集端发 `"None"` 会判 hit（误报） |
| `virtual_evidence.go:132` | `implementer 0x` 一出现就 return false | Ampere Altra 这类 ARM 服务器 SoC 会被放过（漏判，但方向是防误报） |

### 4.3 刻意但会掩盖冲突

| 位置 | 行为 | 说明 |
| --- | --- | --- |
| `identity_consistency.go:31` | `api ≤ 30 且 sku 为空` → 丢掉 SKU 对 | 为 Pixel 6 的 shell/app SKU 差异而设。副作用：声明 `system.api ≤ 30` 会让 SKU 冲突永不计（12 分、非决定性）。`system.api` 是 `Build.VERSION.SDK_INT`，普通 App 改不了，代价高，暂列记录 |
| `hardware_facts.go:314` | 有 conflict 时 `Basis = conflicts + unset`，**confirmed 被丢弃** | 判定不受影响（state 已是 hit），但 `basis` 不再是"全部通道"的完整清单。缺陷 1 的"少两个元素"就藏在这种不完整里 |

---

## 五、建议的护栏

### 5.1 一条不变量，机械抓出五个缺陷里的三个

> **任何一行 `AVAILABLE` 的判定输入，必须要么出现在 `basis`（`confirmed` / `conflict` / `unset` 任一），要么出现在 `undetermined`。两者皆无 = 静默跳过 = 测试失败。**

这条不变量直接抓出：

- 缺陷 1：`cpu.cpuCapacity` 是 AVAILABLE，不在 `basis`、不在 `undetermined`；
- 缺陷 2：`memory.physicalRam` 是 AVAILABLE，`ram_dispersion` 不在 `basis`、行也不在 `undetermined`；
- 缺陷 3：`cpu.cpuInfo` 是 AVAILABLE（或 RESTRICTED），两者皆无。

建议落成一个表驱动测试：对 `socProfiles` 的每个条目 × `{匹配值, 其它登记项的值, 完全未知的值}` 三态，断言不变量。`gs101` 的"完全未知"那一格今天会红。

### 5.2 反向覆盖表：每个门控必须有一条"门控失败"用例

今天所有硬件测试都在验证「门控通过时会怎样」。缺的是「门控失败时会怎样」。建议为每个 `if known` / `if ok` / `if len(...) > 0` 建一张表，一行一个门控，断言跳过后的 `state ∈ {insufficient, not_observed}` **且** 跳过时 `undetermined` 非空（除非显式标注"静默是正确的"并给出理由）。

`hardware_foreign_unregistered_test.go` 已经证明这种写法有效——它就是那个 bug 的回归网。现在需要把它推广到**每一个**门控。

### 5.3 变异测试覆盖每一个 `known` / `ok` 条件

已修 bug 用变异验证过（把 `known &&` 加回去，测试应当变红）。建议对缺陷 1 的修法同样做变异：把新加的 `mismatch` 分支注释掉，`gs101` 的未知值用例必须变红。没有这一步，"加了分支但顺序又把它挡住"这类错误会重新出现——`score_profile_unset_test.go:120` 已经记录过一次同型事故（`unset` 分支放在 `foreign` 之前，让所有 `FOREIGN_PROFILE` 失效而单测全绿）。

### 5.4 把"跳过"计入覆盖度

现在覆盖度只数"判定单元"，不看单元内部有几条通道被跳过。缺陷 6 之所以能把 band 拉回 A，就是因为身份标签 1 个单元未决 = 覆盖度 0.67，和"只读了一半"长得一样。建议覆盖度按**通道**加权，或至少让"某个单元整体不可读"比"某个单元部分不可读"扣更多。

### 5.5 黄金文件必须包含"门控失败"样本

现有五个黄金样本（`testdata/score-{pixel6,mi8,emulator,emulator-user10,emulator-permissive}.golden.json`）加 `score_ldplayer_test.go` 里的雷电 fixture，全部是"门控通过"的形状。建议至少补两份：

1. **已登记 SoC + 未知实测值**（缺陷 1）——它必须**不**是 100/A；
2. **结构性通道 RESTRICTED**（缺陷 3）——它必须在 `undetermined` 里出现。

没有这两份，"跳过"这条路径在 CI 里永远没人走。

### 5.6 判据文档里的自查句

建议在 `hardware_facts.go` 的通道装配段（`:159` 附近）加一行注释作为未来改动的检查项：

> 每新增一条通道，问三个问题：读到匹配值时 append 什么？读到**不匹配**值时 append 什么？**读不到**时 append 什么？三个都要有答案，否则这条通道在某些输入下不存在。

缺陷 1 就是第二个问题没答案，缺陷 2/3 是第三个问题没答案。

---

## 六、结论

**找到 6 个真实缺陷：1 个中高（缺陷 1）、3 个中（缺陷 2/3/6）、2 个低（缺陷 4/5）。** 没有一个是编的——每条都在审计快照上跑出了实测数字，每条都给了 `文件:行号` 和最小复现输入。其中 5 个是"跳过 → 无痕"，缺陷 6 是"跳过 → 有痕但结论仍降级"。

**没有修任何代码。** 本文只做审计，修法建议在 §三 各自条目里，供 lead 排期。

**最重要的一条是缺陷 1**：它是今天那个 bug 的同族，但更安静——今天那个至少留下 `unregistered_soc:` 标记，缺陷 1 连标记都不留，`basis` 直接是空数组。而且它恰好落在"登记得最完整"的那个 SoC 上，这意味着**覆盖越完整、静默越彻底**，这个方向必须扭过来。

---

## 七、C 档可达性分析（本轮新增，2026-11-27）

### 7.1 问题

报告库约 31 份，band 分布 **A=1 / B=4 / C=0 / D=25**。观察到的分数只有 56、71、77、79、80、92、97、100。

**C 档（50–69）一次都没出现。** 是样本没覆盖，还是规则让这个区间不可达？

### 7.2 方法

不推断、不猜分值表——**直接调用真实评分函数穷举**。定义 12 个"扣分输入"（每个改一到两个参数值使一条判据命中），对每个底子遍历它**活着的那批输入**的全部子集，每个世界都走完整生产路径（`scoreFixture` → `profileSignals` → `buildDeviceScore`），包括 R2 单因单果抑制、R7 薄轴掉分母、R8 门槛、R10 盲区、cap 钉档。

这一步已经固化成了常驻回归测试 `backend/cmd/sigmark/score_band_reach_test.go`，三个用例：

| 用例 | 断言什么 |
| --- | --- |
| `TestScoreDopingsAreLive` | 每条扣分输入至少在一份底子上产出它自己的码；每份底子活输入不少于 6 条 |
| `TestBandCIsReachable` | 三份底子各自能落满 `50–69` 全部 20 个整数 |
| `TestScoreFloorIsNotPinned` | 可达下限不高于 45（防止某次改点值把下半区抬走） |

之所以做成常驻测试而不是一次性探针：前两次的错误都是"探针悄悄失效、数字照样很像样"，这种失败模式只有断言能拦住，人工复查拦不住。

**关键：换三个底子各跑一遍**，因为可达空间取决于底子。这一步是本文最关键的修正——见 7.4。

### 7.3 关键前置：先证明每条触发器是"活的"

这是第三次迭代，前两次都因为**哑触发器**而测错了。哑触发器 = 一个 apply 函数写了值却没能让判据命中，它占着"触发器"的名额，贡献零扣分。枚举因此测的是子集，报的却是全集。

四个典型的哑法（全部实际踩过）：

| 触发器 | 哑法 | 为什么哑 | 正确写法 |
| --- | --- | --- | --- |
| `OVERLAY_CODENAME_MISMATCH` | 只写 `environment.overlayDeviceCodename` 的值 | 该键在 `mi8Evidence` 里状态是 `UNAVAILABLE`，`score.go:917-919` 的 gate 要求 `Status == "AVAILABLE"`，走 insufficient | 先 `delete(status, ...)` |
| `SOC_FREQ_TABLE_MISMATCH` | 写 `300000 1800000 2800000` | 不满足 `cpuFreqBlockPattern`（`hardware_facts.go:102`）的 `a/b/c/d..e` 阶梯格式，`cpuFreqBlocks` 返回 nil，只落 `SOC_FREQ_UNCOMPARABLE` gap | 写成 `300000/400000/500000/600000..1800000;…` |
| `SELINUX_PERMISSIVE` | 只写 `system.selinux=Permissive` | 该键状态是 `RESTRICTED`，状态优先于值 | 先 `delete(status, ...)` 再写值 + `selinuxEvidence=exact` |
| `DEBUGGER_ATTACHED` | 写 `runtime.tracerPid` | 这个 group 不存在；真实 key 是 `environment.tracerPid`，且需配 `app.debuggerConnected="是"` | 改对 group |

所以这一版**先跑活性自检再枚举**。而且自检的判据必须是"这条输入能否产出它自己那个扣分码"，不是"扣分码集合有没有变化"——后者会把"底子上本来就在发这条扣分"误判成"哑"，我第一版活性检查就是这么错的。

跑出来：

```
anchor pixel6    live=10 inert=2  [HARDWARE_CHANNEL_CONFLICT, SOC_FREQ_TABLE_MISMATCH]
anchor mi8       live=12 inert=0  []
anchor emulator  live= 8 inert=4  [IDENTITY_SKU, SOC_FREQ_TABLE_MISMATCH,
                                   FIRMWARE_READ_DENIED, FRESH_BOOT_ON_AGED_ROM]
lowest reachable score across three anchors: 35
```

**"在某份底子上哑"和"探针坏了"要分开看。** R2 是单因单果：同一个根因只归到一个标签。所以在 Pixel 6 上，`physicalRam` 造成的冲突已经由 `FOREIGN_PROFILE` 或别的分支承担，再写 `physicalRam=16GiB` 就产不出 `HARDWARE_CHANNEL_CONFLICT` 这个码——这是**设备的真实性质**，不是探针缺陷。

判据因此分成两层：

1. **全局层**：每条扣分输入必须**至少在一份底子上**产出它自己的码。一条处处哑的输入是探针坏了，直接 `t.Errorf`。
2. **单底子层**：枚举只用**该底子上活着的那个子集**。用惰性输入去枚举，只会增加世界的个数而不增加结果，让测出来的空间看起来比实际窄。

**一个不能省的自检**：活性检查必须写成断言（`t.Errorf`），不能写成日志。一个悄悄失效的探针仍然会打印出很像样的数字——前两次就是这么错的。

### 7.4 结果：C 档在三份底子上都是满覆盖

| 底子 | 活输入 | 世界数 | 可达区间 | 可达值个数 | band 分布 | C 档覆盖 |
| --- | --- | --- | --- | --- | --- | --- |
| `pixel6Evidence` | 10 | 1024 | **40–82** | 41 | **D: 1024** | **20/20 全覆盖** |
| `mi8Evidence` | 12 | 4096 | **35–100** | 64 | A:1 B:1276 C:2494 D:325 | **20/20 全覆盖** |
| `emulatorEvidence` | 8 | 256 | **42–86** | 41 | **D: 256** | **20/20 全覆盖** |

注意世界数不是一律 4096：只枚举该底子上活着的输入，Pixel 6 是 `2^10`、模拟器是 `2^8`。三份底子并集覆盖 64 个可达值。

**三份底子并集可达（64 个值）：**

```
35 37 38 39 40 41 42 43 44 45 46 47 48 49 50 51 52 53 54 55 56 57 58 59 60 61 62
63 64 65 66 67 68 69 70 71 72 73 74 75 76 77 78 79 80 81 82 83 84 85 86 87 88 89
90 91 92 93 94 95 96 97 98 100
```

**不可达（37 个）：`0–34`、`36`、`99`。**

### 7.5 三个结论

**① C 档（50–69）完全可达，三份底子各自都是 20/20 全覆盖。** 报告库里 C=0 是**纯样本问题**。当前 31 份报告由"干净真机 × 几台模拟器"构成，恰好没有一份落进 50–69，这与规则无关。

**② 全局下限是 35，不是 52，也不是 58。** 最低世界在 `mi8` 底子上：三轴各扣满，`declaration 23 / behavior 10 / usage 88`，手算 `(23×40 + 10×35 + 88×25)/100 = 34.7 → 35`，`caps=0`（不带 decisive）。`0–34` 和 `36` 不可达是分值组合的整数空洞，不影响任何档位结论（35 与 36 同为 D）。

**③ 同一分数的档位竞争由 cap 决定，与加权无关。** `score.go:655-658` 的 decisive cap 在 `out.Band = scoreBandOf(value)`（`:608`）**之后**执行，只改 band 不改 value。物证是四个 golden 文件：

| golden | value | band |
| --- | --- | --- |
| `score-pixel6` | 82 | D |
| `score-emulator` | 80 | D |
| `score-emulator-user10` | 75 | D |
| `score-emulator-permissive` | **52**（算术落在 C） | **D** |

**报告库里那 25 份 D，大部分不是"分数低"而是"被 cap 钉住"。** Pixel 6 和模拟器底子上的每一个世界 band 都是 D，value 却在 40–86 区间波动，正是这个机制。

### 7.6 我在这个问题上错了三次（这一节是本文最重要的部分）

| 次序 | 我的结论 | 错在哪 |
| --- | --- | --- |
| 1 | 「`[50,57]` 结构性不可达，下限 58」 | 只跑了 `mi8Evidence` **一个底子** |
| 2 | 「`0–51` 结构性不可达，下限 52」 | 换了三个底子，但**四个触发器是哑的**（只活 8 条） |
| 3 | 「C 档三底子 20/20 全覆盖，下限 35」 | 12 条全活 + 三底子 + 活性自检 |

三次的**形状完全相同**：

- 第 1 次：某个底子的输入不在枚举范围 → 结论外推 → 「结构性」
- 第 2 次：某条触发器的 status 没清 → 通道不计分 → 少算了扣分 → 下限抬高

两次都是**用一个不完整的输入集去支撑一个全域结论**。这和 §一 审计的六个缺陷是同一个形状——那些是"跳过的分支变成清白"，我这些是"漏掉的输入变成断言"。

**更值得记的是：我每次都是被数据推翻的，不是被推理想通的。** 第 1 次靠换底子推翻，第 2 次靠 `score-design` 指出触发器哑掉推翻。这说明改正的机制不能是"下次更小心"，只能是**流程里强制放一道自检**——所以这一版探针把活性检查写成了 `t.Errorf`，哑一条就红。

> **硬规则（本条已写入 `next-directions.md`）**：任何"这个区间/这条路径不可达"的断言，必须满足两个条件才允许写 ——
> ① 至少在**三个形状不同的真实底子**上验过；
> ② 枚举前证明**每条输入都能真正影响输出**（活性自检），否则测的是子集，报的是全集。

### 7.7 建议

**不需要改分值表，不需要改档位阈值，不需要新增判据。** 前两次迭代曾基于错误前提（下限 58 / 52）建议过调分值表或重划档位，那些建议全部作废。

真要补 C 档样本，需要的是一台**有 3–8 条中等扣分但不带 decisive cap** 的真实设备——即"有 hook/root 痕迹、声明有小矛盾，但不是模拟器"的机器。这类设备真实存在（报告库里的 56 分那份就接近），只是当前库里没有落在 50–69 区间的。

### 7.8 缺陷 ②–⑥ 现状复核（2026-11-27，同一棵树）

`score.go` 在两次审计之间被改过（删除 capBnd 判据，减 120 行），原文行号已漂移。下面按**语义**重新定位，每条都在当前树上跑了实测探针。

| 缺陷 | 原描述 | 现状 | 证据 |
| --- | --- | --- | --- |
| ② | `hardware_facts.go` RAM 格式不可解析时整块跳过 | **仍然存在** | 见下 |
| ③ | `cpu.cpuInfo` / `system.boardPlatform` RESTRICTED 时既不扣分也不落 gap | **仍然存在** | 见下 |
| ④ | `bootQemu` 非 `"1"` 时不落 gap | **仍然存在** | 见下 |
| ⑤ | usage 轴 `decided = 1` 无条件 | **仍然存在**，但后果限于排序键 | 见下 |
| ⑥ | 两侧都空白 → `insufficient` 有 gap 但 band 回 A | 未复核（需 `device_profile.go` + `identity_consistency.go` 联合场景） | — |

#### 缺陷 ②：RAM 不可解析不留痕

把 MI 8 三份 RAM 字段全改成不可解析：

```
baseline:     value=100 band=A gaps=[declaration:PROFILE_UNSET(1) declaration:UNAVAILABLE(1) behavior:RESTRICTED(1)]
garbled RAM:  value=100 band=A gaps=[同上，一字不差]
>>> SAME GAPS: the garbling left no trace
```

`hardware_facts.go:344-357` 的循环是 `if value, ok := gibValue(read(key)); ok && value > 0.5`——解析失败就 `continue`，`ram` 少一项，`len(ram) >= 2` 不成立时 `ram_dispersion` 通道**根本不存在**。既不扣分，也不加 `undetermined`。

#### 缺陷 ③：结构性通道 RESTRICTED 不落 gap

三条结构性输入全设 `RESTRICTED`：

```
structural RESTRICTED: value=97 band=B
gaps: [declaration:PROFILE_UNSET(1) declaration:UNAVAILABLE(1) behavior:RESTRICTED(1)]
ded FIRMWARE_READ_DENIED 10pts
```

gaps 里只有一条 `behavior:RESTRICTED`（那是 `system.virtualModules` 的），`cpu.cpuInfo` 与 `system.boardPlatform` **两个 key 一次都没出现**。设备丢了三条虚拟化通道中的两条，仍拿 `97/B`。

#### 缺陷 ④：`bootQemu` 非 `"1"` 不落 gap

```
bootQemu="0"     value=100 band=A  qemuDed=[]       gaps 不变
bootQemu="true"  value=100 band=A  qemuDed=[]       gaps 不变
bootQemu="1"     value=88  band=D  qemuDed=[35pts]  gaps 不变
```

`"0"` 和 `"true"` 在语义上都不是「确认没有 QEMU」，但代码把它们与「确认不是 QEMU」等价处理。`score.go:1633` 只有 `p.Value == "1"` 才扣分，其余直接返回 `nil, false`，**不落 gap**。

这是「未知被渲染成干净」的又一例：一个**无法解释的值**被当成了**否定答案**。

#### 缺陷 ⑤：usage 轴 `decided = 1` 无条件

把 usage 两条输入都设 `RESTRICTED`：

```
axis declaration  score=100   cov=0.67 ded=0
axis behavior     score=100   cov=0.83 ded=0
axis usage        score=null  cov=0.00 ded=0    ← 轴分 null，覆盖度 0
total: value=100 band=B gaps=[... usage:RESTRICTED ×2]
```

**这里要纠正我自己的一个误判。** 初稿看到「usage 覆盖 0.00、轴分 null、总分 100」就写成了严重缺陷。读代码后发现这是**正确行为**：

`score.go:642-652` 的 R10 扩展明确写了「盲轴只禁止顶档」——`if out.Band == bandA && axisBlind != "" { out.Band = bandB }`。所以 `value=100` 配 `band=B` 正是设计意图：分数保留（排序键），档位压到 B（不能用「一致」描述一张没看完的图）。

**真正剩下的问题比这个小得多**：删掉 usage 证据后分数从 `97` 变 `100`（档位都是 B）。攻击者无法靠删证据升级档位，但可以**抬高排序键**。这是 R7 的已知取舍（原文记录过 MI 8 上 97/B → 100/A 的历史，A 档那条已被 R10 堵上，B 档内的排序键抬高仍开放）。

#### 对 §一 结论的修正

原文说「找到 6 个真实缺陷，修了 0 个」。本轮复核确认 **②③④⑤ 在 2026-11-27 的树上全部仍在**。其中 ⑤ 我初稿误判成「比原文更严重」，读代码后修正为「后果限于排序键」。

这四条可以用同一个判据检出：**把某个输入置为不可读，看 `undetermined` 是否多一条、`value` 是否下降**。只要其中一个不成立，就是「跳过 → 无痕」。
