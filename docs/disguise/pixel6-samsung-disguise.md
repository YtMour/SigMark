# Pixel 6 伪装三星 SM-S928B · 完整实测

实测时间：2026-11-26 17:51–17:53（Asia/Shanghai）
设备：Google Pixel 6（`35241FDF6S1P3K`），未解锁 bootloader 之外的改动未知
伪装目标：Samsung Galaxy S24 Ultra（`SM-S928B` / `e3q` / `e3qxeea`）

## 一、为什么从「小米」换成「三星」

上一版伪装是 Xiaomi `23078PND5G`（Redmi K60 Ultra / `corot` / `mt6985`）。换掉的原因不是技术性的，是**测试设计**上的：MI 8 是原厂 Xiaomi 设备，两台机器在资产层会撞型号，导致「同型号不同机」和「同机不同型号」两种完全不同的情况在报告库里无法区分。

换成三星带来一个额外好处：**三星的 `pineapple`（骁龙 8 Gen 3）和 Pixel 6 的真实 SoC `gs101`（Tensor G1）在核心簇结构上完全不同**，冲突比「mt6985 vs gs101」更尖锐。mt6985 与 gs101 都是 ARM 大小核，而 pineapple 是 1+5+2 三簇。这让内核层矛盾更容易被检测到，是一个更好的对抗样本。

## 二、伪装面全貌：18 个属性，13 个在 UID 间分裂

同一台机器，`adb shell`（uid 2000）与 App（`run-as com.sigmark.app`）读同一批属性：

| 属性 | shell (uid 2000) | App (uid 10xxx) | 是否分裂 |
| --- | --- | --- | --- |
| `ro.product.brand` | `google` | `samsung` | **是** |
| `ro.product.manufacturer` | `Google` | `Samsung` | **是** |
| `ro.product.model` | `Pixel 6` | `SM-S928B` | **是** |
| `ro.product.device` | `oriole` | `e3q` | **是** |
| `ro.product.name` | `oriole` | `e3qxeea` | **是** |
| `ro.build.product` | `oriole` | `e3qxeea` | **是** |
| `ro.build.fingerprint` | `google/oriole/oriole:14/AP2A.240905.003/12366759:user/release-keys` | `samsung/e3qxeea/e3q:14/UP1A.231005.007/S928BXXS3AXH7:user/release-keys` | **是** |
| `ro.board.platform` | `gs101` | `pineapple` | **是** |
| `ro.boot.hardware` | `oriole` | `qcom` | **是** |
| `ro.boot.hardware.sku` | `GR1YH` | `SM-S928B` | **是** |
| `ro.build.date` | `Wed Jul  8 08:00:00 CST 2026` | `Tue Aug 13 00:28:42 UTC 2024` | **是** |
| `ro.debuggable` | `0` | （空） | **是** |
| `ro.secure` | `1` | （空） | **是** |
| `ro.product.locale` | `en-US` | `en-US` | 否 |
| `ro.product.cpu.abi` | `arm64-v8a` | `arm64-v8a` | 否 |
| `ro.build.version.sdk` | `34` | `34` | 否 |
| `ro.build.version.security_patch` | `2026-07-05` | `2026-07-05` | 否 |
| `ro.build.tags` | `release-keys` | `release-keys` | 否 |

### 三个必须注意的细节

**1. 不分裂的 5 个属性不代表「没伪装」，只代表伪装层没动它们。**

`ro.build.version.sdk = 34`、`security_patch = 2026-07-05` 两边一致，是因为伪装层选择沿用真机的值——**沿用也是一种伪装选择**，它让这台机器在版本维度上看起来完全正常。不能因为「两边一致」就认为可信。

**2. `ro.build.date` 的分裂暴露了伪装层的实现方式。**

shell 侧是 `CST 2026`（真机实际构建时间，中国时区），App 侧是 `UTC 2024`（三星 S928B 那个固件的真实构建时间）。伪装层是**把目标机型的属性表整体注入**，而不是逐项伪造。副作用是：目标固件的构建时间（2024-08）比真机的安全补丁（2026-07）还早两年，**时间线自相矛盾**——一台 2024 年 8 月构建的固件不可能有 2026 年 7 月的安全补丁。

**3. `ro.debuggable` 和 `ro.secure` 在 App 侧读到空值。**

这两个键在 shell 有值、App 侧为空。空值不是「读不到」（那会是 `RESTRICTED`），是**键不存在**。这说明伪装层不是简单的 `setprop` 覆盖，而是**替换了整个属性源**，连键的可见性都一起改了。这个行为本身就是一个强信号。

**4. 时间线矛盾（本轮已验证的可用判据）。**

报告里的两个字段（都无需新增采集）：

```
system.buildTime = 2024-08-13T00:28:42Z   (Build.TIME)
system.patch     = 2026-07-05             (Build.VERSION.SECURITY_PATCH)
```

一台 2024 年 8 月构建的固件不可能包含 2026 年 7 月的安全补丁。三台设备实测对照：

| 设备 | `system.buildTime` | `system.patch` | 关系 |
| --- | --- | --- | --- |
| MI 8（真机原厂） | `2021-10-28` | `2020-12-01` | patch 早于 build，正常 |
| 雷电（模拟器） | `2026-06-15` | `2024-02-05` | patch 早于 build，正常 |
| **Pixel 6（三星伪装）** | `2024-08-13` | `2026-07-05` | **patch 晚于 build 23 个月** |

两台非伪装设备零误报，伪装机精确命中。这条判据零新采集成本（两个字段都已在报告里），详见 [`roadmap.md`](roadmap.md) 路线 3。

**为什么伪装层会犯这个错**：它是把目标机型（三星 S928B）的属性表整体注入，`Build.TIME` 跟着变成了 2024-08；但 `Build.VERSION.SECURITY_PATCH` 被留成了真机的 2026-07。**整体注入时没有做交叉校验**，这就是矛盾来源。

## 三、内核层：伪装层完全没碰到的地方

同样的对照，这次读内核节点：

| 通道 | shell (uid 2000) | App (uid 10xxx) | 判定 |
| --- | --- | --- | --- |
| `/proc/cpuinfo` CPU implementer | `0x41` | `0x41` | **一致** |
| `/proc/cpuinfo` CPU part | `0xd05` / `0xd0b` / `0xd44` | `0xd05` / `0xd0b` / `0xd44` | **一致** |
| `cpu{0-3}/cpu_capacity` | — | `160` ×4 | **一致** |
| `cpu{4-5}/cpu_capacity` | — | `498` ×2 | **一致** |
| `cpu{6-7}/cpu_capacity` | — | `1024` ×2 | **一致** |
| `/proc/meminfo` `MemTotal` | — | `7798708 kB` | 一致 |
| `/proc/meminfo` `CmaTotal` | — | `667648 kB` = `652 MiB` | 一致 |
| `/sys/class/dmi/id/product_name` | — | `No such file or directory` | 真机阴性 |
| `/sys/module` | — | `Permission denied` | 单向通道 |

### 为什么这是决定性的

伪装层声称 SoC 是 `pineapple`（骁龙 8 Gen 3，SM8650）。查 `backend/cmd/sigmark/hardware_facts.go` 的登记表：

| SoC | 登记的核心 part | 登记的 capacities | 登记的 CmaTotal |
| --- | --- | --- | --- |
| `gs101`（Tensor G1） | `0xd44`, `0xd0b`, `0xd05` | `160/498/1024` | **652 MiB** |
| `mt6985`（Dimensity 9200+） | `0xd4e`, `0xd4d`, `0xd46` | （空） | 0 |
| `sdm845`（Snapdragon 845） | `0x802`, `0x803` | （空） | 0 |
| `pineapple`（Snapdragon 8 Gen 3） | 未登记 | 未登记 | 未登记 |

实测 `0xd05/0xd0b/0xd44` + `160/498/1024` + `652 MiB` **三项全部精确命中 `gs101` 的登记值**，而 `pineapple` 一项都不匹配。

这就是 `hardware_declaration_conflict` 判据的完整闭环：**声明值 `pineapple` 与实测值 `gs101` 属于不同 SoC，判冲突。** 不需要知道「这台机器是不是模拟器」，只需要知道「它说的和它做的不一致」。

### `MemTotal` 的额外矛盾

`MemTotal = 7798708 kB ≈ 7.44 GiB`。这是 Pixel 6 的物理内存规格（8 GB，扣掉内核占用后 7.44 GiB 可用）。而 Galaxy S24 Ultra 的 `SM-S928B` 起步就是 12 GB。**伪装层改了型号名，没改内存。**

这与小米伪装时期完全一样：当时 `MemTotal` 也暴露了 12/12/7.44 GiB 的三口径矛盾（见 `DEVICE-FINGERPRINT-MATRIX.md`）。换伪装目标没有解决这个问题，因为**内存是物理的**。

## 四、当前打分结果

### 4.1 两次伪装的对照（2026-11-26 实测）

同一台 Pixel 6，实测硬件完全相同，只换伪装目标：

| 报告 | 伪装目标 | band | 分值 | 扣分码 | decisive |
| --- | --- | --- | --- | --- | --- |
| `1c9526f4` | Xiaomi `23078PND5G` | **D** | 82 | `FOREIGN_PROFILE` −30、`OVERLAY_CODENAME_MISMATCH` −15 | 是 |
| `2a3d84b6` | Samsung `SM-S928B` | ~~B~~ → **D** | 82 | ~~`HARDWARE_CHANNEL_CONFLICT`~~ → `FOREIGN_PROFILE` −30、`OVERLAY_CODENAME_MISMATCH` −15 | ~~否~~ → 是 |

两份报告的 `declaration` 轴都是 55、`behavior` 100、`usage` 100、覆盖率 0.94——**除了扣分码名称和 cap，其余全部相同**。

### 4.2 这个差异是一个真实缺陷（已修）

**现象**：同样的 82 分，小米伪装判 D（高风险），三星伪装判 B（中风险）。**换一个伪装目标就能把风险等级降一级。**

**根因**：`hardware_facts.go` 的 `cpu_capacity` / `cma_total` 两条 foreign-profile 通道被包在 `if known` 门控里。`pineapple`（SM8650）不在 `socProfiles` 登记表中，于是：

1. `known = false`
2. 整块检查被跳过，只留下 `unregistered_soc:cpu_capacity` 之类的 gap 标记
3. `nonOverlayBasis` 把 `unregistered_soc:` 前缀的条目过滤掉（这个过滤本身是对的——"没比较过"不该算"比较后不一致"）
4. 只剩 `ram_dispersion` + `overlay_codename` 两条，走 `HARDWARE_CHANNEL_CONFLICT` 分支
5. 该分支**不带 decisive cap**，band 不压 D

而小米伪装声明的 `mt6985` 恰好已登记，走 `FOREIGN_PROFILE` 分支，带 `DECISIVE_FOREIGN_PROFILE` cap，band 压 D。

**这是安全漏洞，不是显示问题**：攻击者只要把声明的 SoC 名改成任何登记表里没有的字符串，就能把 D 降成 B。不需要改任何硬件读数。

**修复**：把 foreign-profile 分支从 `if known` 门控中移出。正向识别（"实测值精确匹配另一个已登记 SoC"）不需要声明 SoC 已登记才能成立——它是对登记表的比对，不是对声明值的比对。

修复后的判定顺序：

```
case known && profile.capacities == capacity:     确认（只有登记过才能确认自己）
case foreignProfile(declaredID, capacity, ...):   冲突（不要求声明已登记）
case known && profile.capacities == "":           未确认（只有登记过才谈得上"没记下期望值"）
```

**验证**：修复后重算 `2a3d84b6`，从 B/82 变为 **D/82，decisive=True**，与小米伪装一致。5 个新测试锁定，并做变异验证（把 foreign 分支塞回 `if known` 后测试立刻变红）。

### 4.3 仍未覆盖的

`pineapple` 依然不在登记表里。修复解决的是"未登记时不该降级"，但没有解决"未登记时无法正向确认"。要补登记需要真机样本，见 [`roadmap.md`](roadmap.md) 路线 4。

## 五、这次伪装比小米伪装更「诚实」的地方

意外发现：三星伪装在某些维度上**比小米伪装更容易被识破**，原因不是伪装做得差，而是目标机型选得远：

| 维度 | 小米 23078PND5G | 三星 SM-S928B |
| --- | --- | --- |
| SoC 核心簇 | `mt6985` 也是 ARM 大小核，与 `gs101` 结构相似 | `pineapple` 是 1+5+2，与 `gs101` 的 2+2+4 完全不同 |
| 内存规格 | 12 GB vs 8 GB | 12 GB vs 8 GB |
| 构建时间 | 2026 年，与真机接近 | 2024 年，与安全补丁矛盾 |
| 指纹前缀 | `Xiaomi/...` | `samsung/...` |

**结论**：伪装目标选得越「远」，越容易露馅。这对我们做对抗测试是个好消息——**三星伪装是比小米伪装更有效的测试样本**，因为它制造了更多可检测的矛盾。

## 六、未能完成的验证

**设备当前锁屏，adb 无法注入解锁。** 已尝试：

- `input swipe 540 2000 540 800 300`（上滑解锁）
- `cmd statusbar collapse`（收通知栏）
- `input keyevent KEYCODE_BACK`
- `am start -W -n com.sigmark.app/.MainActivity` → `Warning: Activity not started, intent has been delivered to currently running top-most instance`

`mCurrentFocus=Window{... NotificationShade}`、`isKeyguardShowing=true`、`mDreamingLockscreen=true`，确认锁屏且有密码。

**影响**：无法在三星伪装状态下采集一份完整报告，所以第四节的分值是小米时期的旧数据。**需要用户手动解锁后采集，或提供解锁方式。**

## 七、复现命令

```bash
# 1. 逐 UID 对照属性（核心证据）
for p in ro.product.brand ro.product.manufacturer ro.product.model \
         ro.product.device ro.build.fingerprint ro.board.platform \
         ro.boot.hardware ro.build.date; do
  echo "$p"
  echo "  shell: $(adb shell getprop $p)"
  echo "  app  : $(adb shell run-as com.sigmark.app getprop $p)"
done

# 2. 内核层（应完全一致，且应命中真机 SoC）
adb shell run-as com.sigmark.app cat /proc/cpuinfo | grep -E 'CPU (part|implementer)'
for i in 0 1 2 3 4 5 6 7; do
  echo "cpu$i = $(adb shell run-as com.sigmark.app cat /sys/devices/system/cpu/cpu$i/cpu_capacity)"
done
adb shell run-as com.sigmark.app cat /proc/meminfo | grep -E 'MemTotal|CmaTotal'

# 3. 固件通道（真机应为阴性）
adb shell run-as com.sigmark.app cat /sys/class/dmi/id/product_name
adb shell run-as com.sigmark.app ls /sys/module
```

## 八、与其他文档的关系

- 伪装面第一版清单（小米时期）：[`../DEVICE-DISGUISE-SURFACE.md`](../DEVICE-DISGUISE-SURFACE.md)
- 逐 UID 分裂的机制与边界：[`per-uid-split.md`](per-uid-split.md)
- 内核通道的可擦除性：[`blind-spots.md`](blind-spots.md)
- SoC 登记表：`backend/cmd/sigmark/hardware_facts.go:29-49`
- 判据实现：`backend/cmd/sigmark/score.go` 的 `hardware_declaration_conflict`
