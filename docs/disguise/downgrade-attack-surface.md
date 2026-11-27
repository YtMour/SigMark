# 判定降级攻击面

记录时间：2026-11-26。这份文档只记一件事：**什么样的输入会让判定变轻**。

它不是「已知缺陷列表」，而是攻击者视角的入口清单。每一条都给出可复现的输入。

## 一、已修：未登记 SoC 导致 D 降 B

### 输入

声明一个登记表里没有的 SoC 名，同时保持硬件读数不变。

### 实测证据

同一台 Pixel 6，实测硬件完全相同：

| 伪装 | 声明 SoC | 在登记表 | band | 扣分码 |
| --- | --- | --- | --- | --- |
| 小米 | `mt6985` | 是 | **D** | `FOREIGN_PROFILE` |
| 三星 | `pineapple`/`SM8650` | 否 | **B** | `HARDWARE_CHANNEL_CONFLICT` |

### 机制

`hardware_facts.go` 的 `cpu_capacity` / `cma_total` 两条 foreign 通道被包在 `if known { }` 里。`known=false` 时整块跳过 → 只剩 `unregistered_soc:` 标记 → `nonOverlayBasis` 过滤掉（过滤本身正确）→ 只剩 `ram_dispersion` + `overlay_codename` → 走 `HARDWARE_CHANNEL_CONFLICT`（**无 decisive cap**）→ band 不压 D。

### 修复

foreign 分支移出 `if known`。正向识别（「实测值匹配另一个已登记 SoC」）不需要声明的 SoC 已登记才能成立。

修复后重算 `2a3d84b6`：B/82 → **D/82, decisive=True**。

回归测试：`hardware_foreign_unregistered_test.go`（5 个），变异验证通过。

## 二、已修：未登记 SoC + 伪造非登记硬件值

### 这是修复一之后仍然存在的攻击面

修复一解决的是「实测值匹配另一个已登记 SoC 时不该降级」。但**如果攻击者同时伪造硬件值，让它不匹配任何登记项**，capacity/cma 两条 foreign 通道依然哑火。

### 可复现输入

```go
// 这是真实可构造的输入，来自 score_redteam_unregistered_test.go 的原 fixture
memory.totalRam       = "11.20 GiB"
memory.physicalRam    = "11.20 GiB"
memory.kernelMemTotal = "11.20 GiB"
system.socModel       = "Snapdragon 8 Gen 3"     // 登记表里没有
cpu.cpuParts          = "0x41:0xd4e×1 / 0x41:0xd4d×3 / 0x41:0xd46×4"
runtime.glesRenderer  = "Adreno (TM) 750"
cpu.cpuCapacity       = "178/422/1024"           // 不匹配 gs101 的 160/498/1024
memory.cmaTotal       = "1024 MiB"               // 不匹配 gs101 的 652 MiB
system.device         = "aurora"
environment.overlayDeviceCodename = "aurora"     // 两边一致
```

### 修复前的实际结果

`state = not_observed`（当时 `TestRedteamUnregisteredSocKeepsTheAggregateState` 就是这么断言的）。

### 为什么这是漏洞

攻击者付出的代价只有：**把 `cpuCapacity` 和 `cmaTotal` 伪造成任意非登记值**。

- `cpu_core_set` 和 `gpu_family` 门控在 `known &&`，未登记 → 哑火
- capacity / cma 的 foreign 检查不匹配任何登记项 → 哑火
- 四条硬件通道全部哑火
- 只剩 `ram_dispersion`（RAM 三源一致）和 `overlay_codename`（两边一致）→ 两条都清白
- 硬件层完全清白

### 修复：反向 MIDR 识别（`foreignCores`）

**关键洞察**：上面那个 fixture 里 `cpu.cpuParts = 0xd4e/0xd4d/0xd46` —— 这**正是 `sm8550` 登记的核心组合**。

所以不需要伪造 `cpuCapacity` 也能识别：只要实测的 MIDR 集合落在某个已登记 SoC 的 cores 集合里，就说明「声称未登记 SoC，但实测像已知 SoC」。

实现（`hardware_facts.go` 的 `foreignCores`）：

```go
if !known && len(parts) > 0 {
    if candidate, ok := foreignCores(declaredID, parts); ok {
        channels = append(channels, channel{conflict: true, basis: "foreign_profile:cpu.cpuParts"})
    }
}
```

**两道护栏，都是被测试打出来的**：

1. **必须是真子集**：实测的每个 part 都要出现在候选 SoC 的 `cores` 里。真实的更新 SoC 会报出候选没有的额外 part，因此不会被误认。
2. **单个 part 不算识别**（`len(parts) < 2` 直接返回 false）。这条是第一版没写、被测试抓出来的：`0xd46`（Cortex-A510）同时出现在 `mt6985`、`sm8550`、`sm8450` 里，所以只有一个小核 part 会把未登记的 `Exynos 2200` 同时认成三个不同的高通 SoC。**必须有至少两个不同的 part，组合才有辨识度。**

### 修复后

同一个 fixture：`state = hit`，`basis` 含 `foreign_profile:cpu.cpuParts`。

变异验证：
- 把 `len(parts) < 2` 改成 `< 0` → 测试变红（单核误判被抓）
- 把反向 MIDR 整块禁用 → 测试变红（漏洞回归被抓）

### 与修复一的关系

修复一处理 capacity/cma 两条通道；修复二处理 cpuParts 通道。**两条独立**，攻击者要同时躲过必须：
- 伪造 capacity 和 cma 到非登记值
- **并且**伪造 cpuParts 到一个不匹配任何已登记 SoC 的组合

第二条比第一条难得多，因为 `cpuParts` 来自 `/proc/cpuinfo` 的内核层读数，伪装层通常只改 `Build.*` 属性不动内核。

### 三星真实报告的 basis（实测）

```
ram_dispersion, overlay_codename,
foreign_profile:cpu.cpuCapacity, foreign_profile:memory.cmaTotal,
unregistered_soc:cpu_core_set, unregistered_soc:gpu_family,
unregistered_soc:cpu_capacity, unregistered_soc:cma_total
```

注意这里**没有** `foreign_profile:cpu.cpuParts` —— 因为 capacity 先命中，走了先到先得（R2）。反向 MIDR 是兜底，不是主路径。

## 二点五、已修（审计发现）：已登记 SoC 的实测值不匹配任何登记项

这一条是**审计发现的同族缺陷**，比上面两条都安静：它连 `unregistered_soc:` 那样的标记都不留。详见 [`downgrade-audit.md`](downgrade-audit.md) 缺陷 1。

**输入**：声明一个**已登记**的 SoC（`gs101`），但把 `cpuCapacity` / `cmaTotal` 改成既不等于该 SoC 的期望值、也不等于任何其它登记项的值。

**修复前**：三分支 `switch`（`known && 相等` / `foreignProfile` / `known && 期望值为空`）没有第四个分支，于是两条通道**一条都不 append**，`basis` 是空数组。实测：诚实 gs101 = 100/A，改掉这两个值 = **也是 100/A**，唯一差别是 basis 少两个元素。

**方向很反直觉**：`socProfiles` 里只有 `gs101` 填了 capacities/cmaMiB，所以**登记得最完整的那个 SoC，是唯一一个「实测值不匹配时完全无声」的 SoC**。覆盖越完整、静默越彻底。

**已修**：加 `cpu_capacity_mismatch` / `cma_total_mismatch` 两个分支，顺序 `confirmed → foreign → mismatch → unset`。5 个回归测试，变异验证通过。

### 修复之后仍然存在的一格：它让 D 变 B（2026-11-27 实测）

上面的修复消除了「完全无声」，但没有消除**降级**。拿真实报告原文（`be09b564`，Pixel 6 伪装 SM-S911B）重放实测：

| 场景 | 实测输入 | value | band | 声明轴 | cap |
| --- | --- | --- | --- | --- | --- |
| 留着真画像 | `cpuCapacity=160/498/1024`、`cmaTotal=652 MiB` | 74 | **D** | 43（30+15+12） | `DECISIVE_FOREIGN_PROFILE` |
| 画像改成谁也不是 | `77/333/999`、`700 MiB` | **80** | **B** | 58（30+12） | **无 cap** |
| 上一条 + 声明也不在登记表内 | 再加 `Exynos 2400` / `e8500` | 85 | D | 70 | `DECISIVE_FOREIGN_PROFILE`（由 `foreignCores` 按核集抓回） |

也就是说：**一个愿意改设备树 `capacity-dmips-mhz` 和内核命令行 `cma=` 的对手，能把 D 换成 B。**

原因不是他藏得更好，而是决定性规则只认**正面识别**：`foreignProfile` 命中才有 cap，`cpu_capacity_mismatch` / `cma_total_mismatch` 这两个分支只记 30 分、不压档。于是「我改成一个谁也不是的值」比「我老老实实留着 Pixel 6 的画像」判得更轻。

第三行同时说明了这个缺口的边界：如果声明也不在登记表内，`foreignCores` 会靠 `/proc/cpuinfo` 的核集把他指认回 `gs101`，cap 又回来了。**所以缺口只在「声明的是已登记 SoC」这一格。**

修法方向（未实现）：`HARDWARE_CHANNEL_CONFLICT` 在「声明 SoC 有登记画像 + 实测画像与它不符」时也应当决定性；或让 `PROFILE_UNSET` 参与盲判，把 band 压成 `?` 而不是 B。两条都要先有 fixture 证明不误伤诚实设备（诚实设备的实测画像与声明一致，两条都不会触发）。

设备侧的对应结论见 [`pixel6-score-roadmap.md`](pixel6-score-roadmap.md) 第四节。

## 二点七、仍未覆盖的：三条路同时伪造

如果攻击者**同时**做到：

1. 声明一个未登记 SoC
2. 把 `cpuCapacity` / `cmaTotal` 伪造成非登记值
3. 把 `cpuParts` 伪造成不匹配任何已登记组合的值

那么四条硬件通道全部哑火。

**但第 3 步的成本高得多**：`cpuParts` 来自 `/proc/cpuinfo`，是内核层输出。当前观察到的伪装层（改机工具）只改 `Build.*` 和 `SystemProperties`，不动内核。要做到第 3 步，必须 hook 或替换 `/proc/cpuinfo`，那是完全不同量级的工程量。

**结论**：修复二把「改三个属性」的门槛提高到了「必须动内核层」。这是实质性的提升，但**不是绝对防御**——一个能改内核的对手仍然能过。

## 三、已修：`dmiIdentity` 把读失败当「没有 DMI」

### 输入

让三个 DMI 节点读取全部失败（ERROR，不是 NODE_MISSING）。

### 机制

旧代码 `ERROR` 落进 `else` 分支，`present==0 && denied==0 && failed==0` 之外的路径没被正确区分，三节点全 ERROR → 返回 `"none"`（假清白）。

### 修复

用 `reason == ReadReason.NODE_MISSING` 区分。`"none"` 仅在 `present==0 && denied==0 && failed==0`。

测试：`SafeReaderFirmwareTest.kt` 的 `allDmiNodesFailingIsAGapNotTheHandsetAnswerNone`。

## 四、已修：gap 元数据丢失

### 输入

DMI 或 virtio 读取返回 RESTRICTED/ERROR。

### 机制

内层返回裸 `null` → 外层 `read()` 包成 `missing(NOT_REPORTED)`，原始 RESTRICTED/errno 丢失，detail 恒为「三个都不存在时返回 none」。

### 修复

`var gap` 捕获首个失败 + `copy(...)` 带出元数据，detail 场景化。

## 五、值得注意但不是缺陷

### `nonOverlayBasis` 过滤 `unregistered_soc:`

**这是正确的**。「没比较过」不该算「比较后不一致」。如果不过滤，每台未登记设备都会白扣 30 分——那是误判，不是漏判。

真正的缺陷在于「未登记时没有任何替代检查」，不在于「过滤了 gap 标记」。

### `sdm845` 的 capacities/cmaMiB 故意留空

留空后走 `profile_unset:` 而不是静默通过，这是正确的（诚实地说「没记下期望值」）。

### `mt6985` 与 `sm8550` 核心 part 相同

不构成漏洞，因为有独立的 `gpu_family` 通道（`hardware_facts.go:209-215`）兜底。

## 六、对抗检查清单（给 Pixel 6 自定义系统用）

等自定义系统完成后，按这个顺序测：

| # | 测试 | 期望 | 现状 |
| --- | --- | --- | --- |
| 1 | 声明未登记 SoC，实测保持真实 | 判 D（已修） | 已修 |
| 2 | 声明未登记 SoC + 伪造非登记硬件值 | **当前判清白** | **未修** |
| 3 | 只擦 DMI，保留 virtio | 仍判 D | 待实测 |
| 4 | 只擦 virtio，保留 DMI | 仍判 D | 待实测 |
| 5 | 擦掉全部五条通道 | 期望仍能被时间线判据抓到 | 待实现 |
| 6 | 修复时间线矛盾（patch ≤ build） | 时间线判据不再命中 | 待实现 |
| 7 | 同时修复时间线 + 擦除五通道 | **这是最难的情况，需要明确知道还能不能判** | 未知 |

**第 7 项是最重要的**：如果攻击者同时做了所有正确的事（时间线自洽 + 五通道全擦 + 硬件值伪造），我们还能不能判？

如果答案是「不能」，那说明当前判据体系的上限就是「抓住偷懒的伪装」，需要在文档里明确写出来，而不是假装能抓全部。

## 七、方法论

这轮暴露的多个缺陷是同一个形状：**「不知道」被渲染成「清白」**。

- 未登记 SoC → `not_observed`（看起来像"检查过没问题"）
- DMI 读失败 → `"none"`（看起来像"真机没 DMI"）
- gap 元数据丢失 → detail 说谎

**判据体系的核心要求不是"能抓到多少"，而是"不知道的时候必须说不知道"。** 一旦「不知道」和「清白」长得一样，攻击者就只需要制造「不知道」。
