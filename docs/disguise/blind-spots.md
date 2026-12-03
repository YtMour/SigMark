# 伪装层覆盖不到的地方

> **2026-12-03 修订：本文的核心结论对「只改属性层」成立，对「自定义 ROM 改 libc」不成立。**
>
> 本文写于雷电模拟器 + `setprop` 的实验条件下，因此得出
> 「`/proc/cpuinfo` 改不动，需要改内核」的结论。这个结论**没有错，但不完整**：
> 它漏了一种不需要内核改动的手段——**在 bionic `open()` 处拦截，按 uid 返回生成内容**。
>
> 实测（Pixel 6，2026-12-03）：同一个 `/proc/cpuinfo`，
> app（uid 10199）读到 `CPU part: 0xd46`，shell（uid 2000）读到 `0xd05`。
> `cpu_capacity`、`CmaTotal`、`kernel_max` 同理。
>
> **给后期优化 SigMark 的人**：如果你打算写「`/proc/cpuinfo` 是硬证据，红方改不了」
> 这类结论——它在**模拟器 + setprop** 场景下对，在**自定义 ROM** 场景下错。
> 引用前请先说明是哪种场景，否则会得出一个方向性错误的判断。
> 完整实测见 `D:\pixel6AOSP\02-项目文档\20261203-内核通道覆盖现状与R-001失效.md`。

本文回答一个问题：**改机层能改什么、改不动什么，以及「改不动」的机制是什么。**

## 一、三层结构

伪装层的生效范围由「它 hook 在哪一层」决定：

```
┌─────────────────────────────────────────┐
│ Java 层：Build.*、Settings、PackageManager│  ← 最容易改（反射替换）
├─────────────────────────────────────────┤
│ 进程层：getprop、libc、sysconf、文件读取   │  ← 可改（hook libc 符号）
├─────────────────────────────────────────┤
│ 内核层：/proc 的硬件寄存器、sysfs 调度值   │  ← 需要改内核（但进程层能拦 open）
└─────────────────────────────────────────┘
```

改机层的成本分布极不均匀：Java 层改一个字段是一行代码；
内核层要改 `/proc/cpuinfo` 的**真实内容**，等于**重新编译内核**或**在内核里插桩**，
代价高几个数量级。

**但进程层还有一条路**：不改 kernel，而是让 libc 的 `open()` 对特定路径
返回一份生成的 memfd。这条路的代价介于两者之间（一个 libc 补丁 + 重编 libc），
对应用进程的效果与改内核等价，对 shell/系统进程无效——而判定通道全在应用进程里。

这不是理论推断，是实测结论——见第三节的擦除实验。

## 二、可擦除性实测（雷电模拟器，有 root）

> **注**：这一节的结论都是**在模拟器上用 `setprop` 逐项改写**得到的，
> 因此「不能」的含义是「`setprop` 改不了」，**不是**「任何手段都改不了」。

在雷电模拟器上用 `setprop` 逐项改写，看哪些能改、哪些不能：

| 通道 | `setprop` 能否改写 | 实测结果 |
| --- | --- | --- |
| `ro.product.brand` / `model` / `device` | **能** | `setprop` 直接生效 |
| `ro.build.fingerprint` | **能** | 同上 |
| `ro.board.platform` | **能** | 同上 |
| `ro.boot.qemu` | **能** | 可写（但这是模拟器自曝项，见下） |
| `ro.kernel.qemu` | **能** | 已被清空（伪装层主动抹掉） |
| `/proc/cpuinfo` | **不能** | `Permission denied`，文件权限 `-r--r--r--` |
| `/sys/module` 列表 | **不能** | 驱动内建，`rmmod` 报 `Function not implemented` |

### 关键发现：`/proc/cpuinfo` 的权限

```
-r--r--r--  1 root root 0 ... /proc/cpuinfo
```

只读，`setprop` 改不了内容（内容由内核在读取时动态生成）。
**这就是为什么 `setprop` 这条路上它是硬证据。**

但 2026-12-03 在 Pixel 6 上实测确认：**libc 拦截 `open("/proc/cpuinfo")` 可以返回任意内容**，
对 uid ≥ 10000 的进程生效，shell 不受影响。所以
「`/proc/cpuinfo` 是硬证据」这个判断**依赖于采集方读的是哪个 uid 视角**——
如果蓝方的采集通道跑在应用进程里，它读到的就是被拦截后的内容。

### 关键发现：`rmmod` 报的是 `Function not implemented`，不是「没权限」

这个错误码说明了真实机制：这些 virtio 驱动是**编译进内核的（built-in）**，不是模块。所以 `/sys/module/<name>/refcnt` 节点根本不存在，`rmmod` 找不到可卸载的目标。

含义：**想在运行时把 virtio 模块藏起来，改属性做不到，必须重新编译内核。** 这条通道的擦除成本远高于属性通道。

## 三、五条虚拟化通道的擦除成本

按「换数据来源才算换通道」的判据，五条通道的对抗成本：

| 通道 | 数据来源 | 擦除成本 | 备注 |
| --- | --- | --- | --- |
| `VIRTUAL_BUILD_MARKERS` | `Build.*` 字符串 | **极低** | 改属性即可 |
| `STRUCTURAL_VIRTUAL_EVIDENCE` | `cpuInfo` + `boardPlatform` 自相矛盾 | **中** | 要么改 `/proc/cpuinfo`（改内核），要么改属性让它自洽（但会和其它通道冲突） |
| `QEMU_BOOT_FLAG` | `ro.boot.qemu` | **极低** | `setprop` 可改，雷电已验证 |
| `DMI_FIRMWARE_TABLE` | `/sys/class/dmi/id/*` | **极高** | 真机该目录不存在；模拟器要藏需改内核或卸载 ACPI 表 |
| `VIRTIO_DRIVER_LOADED` | `/sys/module` 列表 | **极高** | 驱动内建，`rmmod` 无效 |

**结论：五条通道里只有两条真正抗擦除**（DMI、virtio），另外三条属性类通道对手都能低成本绕过。

但这不是设计缺陷，因为判据是**先到先得（R2 一因一果）**：只要有一条命中就定罪，对手必须**同时**擦掉全部五条才能洗白。而擦掉 DMI 和 virtio 需要改内核，成本已经高到不划算。

## 四、真机上的不对称：DMI 双向，virtio 单向

这是本轮最重要的发现，也是最容易搞错的地方：

| 通道 | 真机读数 | 语义 | 能否用于「证明干净」 |
| --- | --- | --- | --- |
| `DMI_FIRMWARE_TABLE` | `/sys/class/dmi/id/product_name` → **`No such file or directory`** | 节点**不存在** | **能**（`none` 是答案） |
| `VIRTIO_DRIVER_LOADED` | `ls /sys/module` → **`Permission denied`** | 目录存在但**列不出** | **不能**（只能定罪） |

### 为什么这个区别是致命的

- DMI：真机上是「文件不存在」，App 能确定读到 ENOENT，所以 `none` 是**可靠的阴性答案**。
- virtio：真机上是「目录存在但被 SELinux 挡住」，App 读到 `RESTRICTED`。**`RESTRICTED` 不等于「没有 virtio 模块」**——它只等于「我们看不到」。

如果把两者混为一谈（比如都归为「零命中」），就等于给攻击者留了一条洗白路径：**让 App 列不出 `/sys/module`，这条通道就永远静默，报告上看起来和干净真机一模一样。**

正确做法：
- `DMI` 阴性必须是 `AVAILABLE` + 值 `"none"`
- `virtio` 阴性必须是 `RESTRICTED` + errno，**绝不能**是 `AVAILABLE` + `"none"`

这条已经写进代码（`SafeReader.dmiIdentity` / `virtualDeviceModules`）并由单测锁定（`SafeReaderFirmwareTest.kt`）。

## 五、`/proc/cpuinfo` 为什么是硬证据

伪装层能改 `ro.board.platform`（属性），但改不了 `/proc/cpuinfo` 的 MIDR（内核在每次 `read()` 时从 CPU 寄存器 `MIDR_EL1` 动态生成）。

实测（三星伪装，两个 UID 一致）：

```
CPU implementer : 0x41   (ARM)
CPU part        : 0xd05 / 0xd0b / 0xd44
```

这三个 part 是 `gs101`（Tensor G1）的登记值。伪装层声称 `pineapple`（骁龙 8 Gen 3），但内核说的是 Tensor。

**这是「声明 vs 实测」矛盾，不是「值不在白名单」。** 区别在于：白名单可以绕过（改成白名单里的值即可），矛盾不能绕过（改一边会让另一边更矛盾）。

## 六、还有什么改不动

| 通道 | 状态 | 说明 |
| --- | --- | --- |
| `cpu_capacity` | 已接入 | 内核调度器按实际核心类型写入，实测 `160/498/1024` 精确匹配 `gs101` 登记 |
| `CmaTotal` | 已接入 | 内核启动时预留的连续内存池，`652 MiB`，设备树值 |
| `MemTotal` | 已接入 | 物理内存，三星 S928B 应为 12 GB，实测 7.44 GiB |
| `cpuinfo` MIDR | 已接入 | 见上 |
| `/sys/class/dmi/id/*` | 已接入 | 见第四节 |
| `/sys/module` | 已接入 | 见第四节 |
| `/proc/version` | **不可用** | 普通应用被拒 |
| `/proc/uptime` | **不可用** | 同上 |
| `/proc/stat` | **不可用** | 同上 |
| `/sys/.../cpufreq` 频率表 | 部分可读，**未接入** | 需评估噪音 |
| SensorService 枚举 | 可做指纹，**未接入** | 见路线图 |
| CameraService 枚举 | **明确不做** | HAL provider 已被改机层接管，见 `DEVICE-DISGUISE-SURFACE.md` |

## 七、复现命令

```bash
DEVICE=35241FDF6S1P3K

# 内核层（两个 UID 应完全一致）
adb -s $DEVICE shell run-as com.sigmark.app cat /proc/cpuinfo | grep -E 'CPU (part|implementer)'
for i in 0 1 2 3 4 5 6 7; do
  echo "cpu$i=$(adb -s $DEVICE shell run-as com.sigmark.app cat /sys/devices/system/cpu/cpu$i/cpu_capacity)"
done
adb -s $DEVICE shell run-as com.sigmark.app cat /proc/meminfo | grep -E 'MemTotal|CmaTotal'

# 固件通道（真机：前者 ENOENT，后者 EACCES）
adb -s $DEVICE shell run-as com.sigmark.app cat /sys/class/dmi/id/product_name
adb -s $DEVICE shell run-as com.sigmark.app ls /sys/module

# 权限确认
adb -s $DEVICE shell ls -l /proc/cpuinfo
```

## 八、与其他文档的关系

- 主案例：[`pixel6-samsung-disguise.md`](pixel6-samsung-disguise.md)
- 逐 UID 分裂：[`per-uid-split.md`](per-uid-split.md)
- 固件通道技术细节：[`../FIRMWARE-CHANNELS.md`](../FIRMWARE-CHANNELS.md)
- 五通道矩阵：[`../VIRTUALIZATION-MATRIX.md`](../VIRTUALIZATION-MATRIX.md)
- 第一版盲区清单：[`../DEVICE-DISGUISE-SURFACE.md`](../DEVICE-DISGUISE-SURFACE.md) 第三节
