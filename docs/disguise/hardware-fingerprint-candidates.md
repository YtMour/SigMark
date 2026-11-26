# 扩展采集点：硬件层指纹

本篇记录的是**已在本机实测过可读性**、但尚未进字段集的采集点。每条都标注了实测数据，所以结论不是推断。

选点的统一标准：**伪装层改不动，或者改它要付出的代价远高于改属性**。`ro.board.platform` 一条 `setprop` 就能改，所以它只值 30 分的交叉校验；而下面这些由内核设备树、驱动或硬件寄存器决定。

## 一、`cpu.cpufreqTable`：原生 OPP 频率表（**已落地，字段集 28**）

采集源：`/sys/devices/system/cpu/cpuN/cpufreq/scaling_available_frequencies`

**状态：已上线**。字段集 27 → 28，`dictionaryVersion` → `sigmark-lan-fields/19`，`maxFields` 262 → 263，扣分码 `SOC_FREQ_TABLE_MISMATCH`（12 分，declaration 轴，非 decisive）。实现细节见 [SECURITY-SCORE.md §2.3](../SECURITY-SCORE.md)。

**已用 App 身份实测**（`run-as com.sigmark.app`，Pixel 6）：
```
300000 574000 738000 930000 1098000 1197000 1328000 1401000 1598000 1704000 1803...
```

**可读性实测**（Pixel 6 / MI 8 都是 `-r--r--r--`，全局可读，App 能读）：

| 设备 | 簇 | 频率表（kHz，节选） |
| --- | --- | --- |
| Pixel 6（gs101） | cpu0–3 | `300000 574000 738000 930000 1098000 1197000 1328000 1401000 1598000 1704000 1803000` |
| Pixel 6（gs101） | cpu4–5 | `400000 553000 696000 799000 910000 1024000 1197000 1328000 1491000 1663000 1836000 1999000 2130000 2253000` |
| MI 8（sdm845） | cpu0–3 | `300000 403200 480000 576000 652800 748800 825600 902400 979200 1056000 1132800 1228800 1324800 1420800…` |
| MI 8（sdm845） | cpu4–7 | `825600 902400 979200 1056000 1209600 1286400 1363200 1459200 1536000 1612800 1689600 1766400 1843200…` |

**为什么值钱**：这是内核 DTB 里的 OPP 表，不是属性。要伪造它得改内核设备树或劫持 sysfs 读取。而且**两台设备的起始频率和步长模式完全不同**（gs101 是 300→574，sdm845 是 300→403.2），这些数字不是随便能凑的——凑错了就和 MIDR 的簇划分对不上。

**压缩格式**（避免报告膨胀）：每簇取前 4 个最小频率 + 最大频率，`/` 分隔，如 `300/574/738/930..1803000`。

## 二、`cpu.midrEl1`：硬件寄存器直读（**最高价值，建议下一批**）

采集源：`/sys/devices/system/cpu/cpuN/regs/identification/midr_el1`

**可读性实测**：Pixel 6 和 MI 8 都是 `-r--r--r--`，App 能读。

**实测数据与解码**：

| 设备 | cpu0 | cpu7 | 解码 |
| --- | --- | --- | --- |
| Pixel 6 | `0x00000000412fd050` | `0x00000000411fd440` | part `0xd05`(A55) / `0xd44`(X1) |
| MI 8 | `0x00000000517f803c` | `0x00000000516f802d` | implementer `0x51`(Qualcomm) / part `0x803c`、`0x802d` |

（MIDR 格式：bit31-24 implementer、bit15-4 partnum。`0x412fd050` → implementer `0x41` = ARM，part `0xd05` = Cortex-A55。）

**为什么它是目前找到的最强一条**：

1. **完全绕过 `/proc/cpuinfo`**。这是 `erasure-experiment.md` §4.2 那个缺口的正面答案——攻击者可以 `mount --bind` 盖住 `/proc/cpuinfo`，但 `midr_el1` 是 sysfs 下另一个节点，走的是 `sysfs` 而不是 `proc`，同一个覆盖动作盖不住两处。
2. **与 cpuinfo 的 `part` 是同一事实的两次读取**。实测 Pixel 6：`midr_el1` 解出 `0xd05`，`/proc/cpuinfo` 的 `part : 0xd05`，完全一致。所以两者对不上时，**必然有一处被动过**——这是「一因一果」之外的另一种用法：不是扣分，是**自相矛盾检测**。
3. 数值是只读寄存器，`setprop` / `resetprop` 完全够不着。

**注意**：MI 8 的 implementer 是 `0x51`（Qualcomm 自定义核），不是 `0x41`。解析逻辑必须接受非 ARM 的 implementer，否则会把一半的真机判成异常。

**判据设计建议**：
- 与 `cpu.cpuParts`（已有，来自 `/proc/cpuinfo`）交叉比对：两处对不上 → 高权重扣分（这是篡改的直接证据，不是概率推断）
- 与 `hardware_facts.go` 的 SoC 登记表比对：gs101 的 part 集合是 `{0xd44, 0xd0b, 0xd05}`，sdm845 是 `{0x802, 0x803}`
- 单独可读但 cpuinfo 被盖住（`RESTRICTED`/`none`）→ 这是**比读到内容更有价值的发现**，说明有人盖了 cpuinfo

## 三、`battery.chargeFull` / `chargeFullDesign`：电池设计容量

采集源：`/sys/class/power_supply/battery/charge_full` 与 `charge_full_design`

**实测**：Pixel 6 是 `4806000` / `4524000`（µAh，即 4806/4524 mAh，Pixel 6 标称 4614 mAh，两个值一个是当前满电容量一个是设计容量）。MI 8 **两个节点都不存在**。

**局限**：可读性因厂商而异（Pixel 可读、MI 8 不可读），所以它只能作为**加分项**而不是必备项。且电池是可更换部件，换过电池的真机会让两个值偏离——不能用它判真假，只能做同型号聚类。

## 四、`runtime.glesRenderer` 的可篡改性（**已知风险，未测**）

`downgrade-attack-surface.md` §4.4 指出：`boardPlatform=gs101` + `Adreno 750` 的不符会触发 `HARDWARE_CHANNEL_CONFLICT:30`，但这条**完全依赖 `glesRenderer` 可信**。而它是 Java 层字符串，hook 掉就能改。

**所以它的价值是「抓不用心的伪装」，不是「抓有能力的伪装」**。要补这个洞，需要一条**不经过 Java 层**的 GPU 身份读取——候选是 `/sys/class/kgsl/kgsl-3d0/*`（Qualcomm）或 `/proc/gpuinfo`，但都需要 root 才能读，普通 App 够不着。

**这一条在当前权限模型下无解**，记录在案。

## 五、没有采纳的候选及原因

| 候选 | 实测结果 | 不采纳的原因 |
| --- | --- | --- |
| `/sys/devices/soc0/{machine,family,soc_id}` | Pixel 6 上 `Permission denied`（SELinux `sysfs` 标签，shell 也被拒） | App 更读不到。而且它和 `cpu.cpuParts` 信息重复 |
| `/sys/class/thermal/thermal_zone0/type` | Pixel 6 上 `Permission denied` | 同上 |
| `/proc/device-tree/model`、`/sys/firmware/devicetree/base/model` | 两者都 `Permission denied` | 设备树节点被 SELinux 挡住，普通 App 不可读 |
| `/proc/version` | 可读：`Linux version 5.10.198-android13-4-ga2085c97912a` | 内核版本号已经能从 `system.kernelVersion` 类字段拿到，且它跟 ROM 绑定不跟 SoC 绑定，伪装成别的机型时改内核版本是最容易的一步 |
| `/sys/class/backlight` | 是目录，需再进一层 | 亮度调节是 UI 层能力，不构成硬件指纹 |

## 六、意外发现：`cpu.cpuInfo` 会把宿主机 CPU 名字带出来

2026-11-26 擦除实验的对照报告（雷电模拟器，`2e4afe91`）里，`STRUCTURAL_VIRTUAL_EVIDENCE` 的 detail 是：

```
设备自相矛盾：desktop_cpu_info、generic_board_platform
（cpu.cpuInfo=AMD Ryzen 9 9950X 16-Core Processor）（system.boardPlatform=aosp-user）
```

**`AMD Ryzen 9 9950X 16-Core Processor` 是我这台 Windows 主机的 CPU**，不是模拟器里 Android 的。`/proc/cpuinfo` 在 x86 模拟器上直接透出宿主机的型号串。

这条已经在判据里生效（`desktop_cpu_info` 是 `STRUCTURAL_VIRTUAL_EVIDENCE` 的触发词之一），所以不是漏洞。但值得记两点：

1. **这条判据的本质是「x86 特征」而不是「虚拟化特征」**。一台跑在 x86 上的**真** Android 设备（极罕见，但有 x86 平板）也会命中。当前实现把它归进 35 分的 decisive 通道，等于对这类设备零容忍。这在消费级 ARM 手机语境下没问题，但**如果以后要支持 x86 设备，这是第一个要拆开的地方**。
2. **它是目前唯一一条会「说出宿主名字」的通道**。其他通道（`ro.boot.qemu`、DMI、virtio）只证明「这是个虚拟机」，这一条能证明「这是台跑 Windows 的机器」。信息量更高，也就更难伪装——伪造 `/proc/cpuinfo` 需要 bind mount，而 bind mount 会被 §4.2 的修复抓住。

## 七、方法论：为什么先测可读性再排期
上面五条被否掉的候选里，有三条是**权限拒绝**（`Permission denied`），不是「没有这个文件」。这两个在报告里长得完全一样，但含义相反：前者说明「这个值存在但 App 够不着」，后者说明「这台设备没有这个特性」。

如果先写采集代码再上机，就会把 `Permission denied` 当成 `UNAVAILABLE` 写进报告——而这正是 `downgrade-audit.md` 里反复出现的那个形状：**「不知道」被渲染成「清白」**。

所以本批的流程固定为：先用 adb 以接近普通 App 的视角试读 → 记下权限位 → 只把 `-r--r--r--` 的排期 → `Permission denied` 的写进第五节并标注原因。

**注意这个流程的局限**：adb shell 是 `shell` 用户（uid 2000），普通 App 是 `u0_aXXX`，SELinux 域也不同（`shell` vs `untrusted_app`）。所以 `adb shell` 能读**不代表** App 能读，反之亦然。

**本文第一、二条（`cpufreqTable` / `midrEl1`）已经补做了 App 身份实测**（2026-11-26，Pixel 6，`run-as com.sigmark.app`）：

```
run-as com.sigmark.app cat /sys/devices/system/cpu/cpu0/regs/identification/midr_el1
  → 0x00000000412fd050
run-as com.sigmark.app cat /sys/devices/system/cpu/cpu0/cpufreq/scaling_available_frequencies
  → 300000 574000 738000 930000 1098000 1197000 1328000 1401000 1598000 1704000 1803...
```

两条都在 `untrusted_app` 域下读取成功，所以它们不只是「shell 能读」。**第三、四节及第五节的表格仍未做这一层实测**，仍按必要条件看待。
