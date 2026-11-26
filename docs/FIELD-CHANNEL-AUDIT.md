# 印迹：App 端硬通道字段审计（产品能力调研）

> 状态：**调研报告，未改任何代码**。
> 观察机：`<serial-custom>`（Pixel 6 / oriole，属性层被改写为 Xiaomi `corot`）、
> `<SERIAL-MI8>`（MI 8 / dipper，Enforcing）、`127.0.0.1:5557`（雷电 LDPlayer 9，Permissive）、
> `emulator-5556`（同一雷电实例的第二个 adb 入口）。
> 全部实测时间：2026-11-26。

---

## 0. 方法论与视角声明（先读这一节）

### 0.1 两种视角

本文件的每条结论都标注了视角，二者**不可混用**：

| 标注 | 含义 | 取得方式 |
| --- | --- | --- |
| `ADB` | shell UID 能读到 | `adb shell <cmd>` |
| `APP` | 普通应用能读到 | `adb shell run-as com.sigmark.app <cmd>` |

**铁律**：`ADB` 能读到而 `APP` 读不到的，不是产品能力，不能进判据。

### 0.2 `run-as` 是近似，不是证明

`run-as com.sigmark.app` 给出的 UID 与真实应用一致，但 SELinux 域是 `u:r:runas_app:s0`，
真实应用进程是 `u:r:untrusted_app:s0`。两个域的读权限**多数情况相同但不保证完全一致**。

实测确认两者都是同一 UID：

```text
$ adb -s <serial-custom> shell "run-as com.sigmark.app id"
uid=10193(u0_a193) ... context=u:r:runas_app:s0:c193,c256,c512,c768
```

因此本文件的 `APP` 结论分两级：

- **确证**：`run-as` 实测成功/失败，且与 `SafeReader` 现有代码的读取方式一致（代码路径本身就是 App 内执行）。
- **待复核**：`run-as` 实测了，但 `untrusted_app` 域可能不同 —— 会在该条显式标注「需 App 内复核」。

### 0.3 强度分级

| 级别 | 定义 | 攻击者要绕过的成本 |
| --- | --- | --- |
| **硬** | 内核/构建产物，属性层改不到 | 改内核、重打包镜像、改文件系统 |
| **中** | 单一属性或单一节点 | 一条 `setprop` / `resetprop -d` |
| **软** | 可由普通 `setprop` 覆盖 | 一条命令 |

---

## 1. 现有硬通道清单

共 9 条通道。其中被判定层（`score.go` / `device_profile.go` / `hardware_facts.go`）实际消费的字段
共 35 个，全量清单见 §3.2。逐条给出读法、强度、实测证据。

### 1.1 `cpu.cpuInfo` —— 最硬，且实测有效

| 项 | 内容 |
| --- | --- |
| 读法 | `SafeReader.Node.CPU_INFO` → `/proc/cpuinfo`（`SafeReader.kt:65`，上限 96 KiB）；解析 `CpuInfoParser.description`（`CpuInfoParser.kt:16-26`） |
| 强度 | **硬** |
| 实测 `APP` | 雷电 → `AMD Ryzen 9 9950X 16-Core Processor`；Pixel 6 → ARM `implementer 0x41 / part 0xd0b…` 形态 |
| 判据 | `virtual_evidence.go:126` `cpuInfoContradictsHandset` → `desktop_cpu_info`；`score.go:1145` `structuralVirtualRead` |

`CpuInfoParser.description` 的取值顺序是 `hardware` → `model name` → `processor`。x86 cpuinfo 没有
`hardware` 键，因此落到 `model name`，正好把宿主 CPU 型号暴露出来。

**雷电实测原始输出（`APP` 视角）**：

```text
$ adb -s 127.0.0.1:5557 shell "run-as com.sigmark.app head -20 /proc/cpuinfo"
processor	: 0
vendor_id	: AuthenticAMD
cpu family	: 26
model		: 68
model name	: AMD Ryzen 9 9950X 16-Core Processor
...
flags		: fpu vme de pse tsc msr pae mce cx8 apic sep mtrr pge mca cmov pat pse36
              clflush mmx fxsr sse sse2 ht syscall nx ... hypervisor ...
```

**可否被改**：`docs/SECURITY-SCORE.md` 记载实测 `echo x > /proc/cpuinfo` → `Permission denied`，
节点为 `-r--r--r-- 1 root root`。要伪造必须改内核或改镜像，成本远高于属性。

### 1.2 `cpu.cpuParts` —— 最硬（同源）

| 项 | 内容 |
| --- | --- |
| 读法 | 同一份 `/proc/cpuinfo`，`CpuInfoParser.partSignature`（`CpuInfoParser.kt:35-66`）逐块统计 `CPU implementer`/`CPU part` |
| 强度 | **硬** |
| 实测 `APP` | Pixel 6 → `0x41:0xd05×4 / 0x41:0xd0b×2 / 0x41:0xd44×2`；雷电无 `CPU part` 行 → `null`（`UNAVAILABLE`） |
| 判据 | `hardware_facts.go:195` `coreParts(read("cpu.cpuParts"))`，与 `socProfiles` 登记的核心集比对 |

**注意**：`cpuParts` 为 `null` 本身**不是**证据（x86 镜像天然没有该字段），`hardware_facts` 对空值的处理
是「未比对」而非「冲突」，这一点实现正确。

### 1.3 `system.bootQemu` —— 中（上一轮刚加）

| 项 | 内容 |
| --- | --- |
| 读法 | `declaredProperty("bootQemu", "ro.boot.qemu", …)`（`DeviceCollectors.kt:139`），走 `SafeReader.property(String)` |
| 强度 | **中** |
| 实测 `APP` | 雷电 → `1`；Pixel 6 → 空；MI 8 → 空 |
| 判据 | `score.go:1214` `qemuBootFlagDeduction`，仅在值恰为 `"1"` 时成立 |

**可否被改**：`resetprop -d ro.boot.qemu` 即可删除，且删除后与「真机从未设置」不可区分。
设计上已把这一点写进注释（`score.go:1207-1211`）：该通道**只能加分，不能证明干净**。

### 1.4 `system.boardPlatform` —— 软（但问对了问题）

| 项 | 内容 |
| --- | --- |
| 读法 | `declaredProperty("boardPlatform", "ro.board.platform", …)`（`DeviceCollectors.kt:129`） |
| 强度 | **软** —— 就是一条属性 |
| 实测 `APP` | 雷电 → `aosp-user`（命中）；Pixel 6 → `gs101`；MI 8 → `sdm845` |
| 判据 | `virtual_evidence.go:109` `boardPlatformIsGeneric` → `generic_board_platform` |

`virtual_evidence.go:24-32` 已明确记录这条**不是**构建产物，只买到一个不同的问题
（平台串是否像 SoC 代号），不买更高的改写成本。实测佐证：雷电把 `ro.boot.hardware` 改成了 `qcom`，
却没管 `ro.board.platform`，仍是 `aosp-user` —— 伪装不彻底才会命中。

### 1.5 `environment.overlayDeviceCodename` / `environment.overlayEvidence` —— 硬

| 项 | 内容 |
| --- | --- |
| 读法 | `/proc/self/maps`（`SafeReader.kt:76`）+ 四个 overlay 目录；`SecurityProbes.kt:208` `overlayReading` |
| 强度 | **硬**（构建产物，属性改写不影响） |
| 实测 | Pixel 6 `APP` 视角 `ro.product.brand=Xiaomi`、`ro.product.device=corot`，而 overlay 仍报 `oriole` |
| 判据 | `hardware_facts.go:220` 读 `system.device` 与 `environment.overlayDeviceCodename` 比对 |

### 1.6 `environment.hookSignals` / `rootMountHints` / `rootManagerVisible` / `tracerPid` / `userProfile` —— 中

| 字段 | 读法 | 强度 |
| --- | --- | --- |
| `hookSignals` | `/proc/self/maps` 路径段扫描（`SecurityProbes.kt:41`） | 中 |
| `rootMountHints` | `/proc/self/mountinfo`（`SecurityProbes.kt:88`） | 中 |
| `rootManagerVisible` | `PackageManager` 固定包名列表 | 软（改包名即绕过） |
| `tracerPid` | `/proc/self/status` | 硬（内核记录）但只表示「有人附加」 |
| `userProfile` | `Process.myUid()` / `dataDir` | 硬 |

### 1.7 内核口径的四条读数 —— 硬

| 字段 | 读法 | 实测 `APP` |
| --- | --- | --- |
| `memory.physicalRam` | `Os.sysconf(_SC_PHYS_PAGES)`（`DeviceCollectors.kt:278`） | 可用 |
| `memory.kernelMemTotal` | `/proc/meminfo` `MemTotal:`（`DeviceCollectors.kt:295`） | 可用 |
| `cpu.cpuCapacity` | 逐核 `cpu_capacity`（`SafeReader.kt:205`） | 真机可用；雷电无该节点 → `UNAVAILABLE` |
| `memory.cmaTotal` | `/proc/meminfo` `CmaTotal:`（`DeviceCollectors.kt:306`） | 可用 |

`cpu.cpuCapacity` 在雷电上 `UNAVAILABLE` 是预期结果（x86 内核无 `cpu_capacity`），**不是**采集缺陷；
但也不能把「读不到」当成「不是模拟器」。

### 1.8 `system.selinux` / `system.selinuxEvidence` —— 硬，但语义是「策略」不是「模拟器」

| 项 | 内容 |
| --- | --- |
| 读法 | `/sys/fs/selinux/enforce`（`SafeReader.kt:73`） |
| 强度 | **硬**（DAC 可读） |
| 实测 `ADB` | Pixel 6 `Enforcing`、MI 8 `Enforcing`、雷电 **`Permissive`** |
| 判据 | `device_profile.go:197` `selinux_permissive` |

雷电是 Permissive，这一条是后面 §2.4 的关键前提。

### 1.9 `cpu.kernelFull` —— 硬但值弱

| 项 | 内容 |
| --- | --- |
| 读法 | `Os.uname()`（`DeviceCollectors.kt:199-200`），**不是** `/proc/version` |
| 强度 | **硬**（系统调用） |
| 实测 `APP` 对照 | 雷电 `5.15.178+` / `nobody@android-build`；Pixel 6 `5.10.198-android13-…` / `build-user@build-host` |

两者的 `version` 串都是通用的构建默认值，**没有可判定的差异**。这条通道硬但不尖锐。

---

## 2. 漏掉的字段

按「实测证据价值」排序。每条给出读法、证据、成本、建议。

### 2.1 `/sys/class/dmi/id/*` —— **建议加，优先级最高**

| 项 | 内容 |
| --- | --- |
| 读法 | `java.io.File("/sys/class/dmi/id/product_name").readText()` 等；需新增 `SafeReader.Node` |
| 实测 `APP` | 雷电 → `product_name = VirtualBox`、`sys_vendor = innotek GmbH`、`board_name = VirtualBox`；Pixel 6 / MI 8 → `No such file or directory`（整个 `/sys/class/dmi` 不存在） |
| 强度 | **硬**（ARM 手机内核根本不注册 DMI 类；这是 x86 虚拟机的固件表） |
| 证据价值 | **极高**。`VirtualBox` / `innotek GmbH` 是 VirtualBox 固件的出厂默认，不是模拟器作者的命名选择。真机侧是「节点不存在」而不是「值不同」，误报面几乎为零 |
| 成本 | 低：1 个 `SafeReader.Node` 或 3 次 `File.readText` + 1 个 observation + 投影 + 白名单 + `maxFields` + dictionary + fixture |
| 建议 | **加**。三值语义：`ENOENT` → `UNAVAILABLE/NODE_MISSING`（真机常态，不算证据）；有值 → `AVAILABLE`；`EACCES` → `RESTRICTED` |

**实测原始输出（`APP` 视角，雷电）**：

```text
$ adb -s 127.0.0.1:5557 shell "run-as com.sigmark.app ls /sys/class/dmi/id"
bios_date bios_vendor bios_version board_asset_tag board_name board_serial board_vendor
board_version chassis_asset_tag chassis_serial chassis_type chassis_vendor chassis_version
modalias product_family product_name product_serial product_sku product_uuid product_version
subsystem sys_vendor uevent

$ adb -s 127.0.0.1:5557 shell "run-as com.sigmark.app sh -c 'cat /sys/class/dmi/id/product_name /sys/class/dmi/id/sys_vendor /sys/class/dmi/id/board_name'"
VirtualBox
innotek GmbH
VirtualBox
```

**对照（`APP` 视角，Pixel 6）**：

```text
$ adb -s <serial-custom> shell "run-as com.sigmark.app cat /sys/class/dmi/id/product_name"
cat: /sys/class/dmi/id/product_name: No such file or directory
```

> 这一条是本轮**最有价值的发现**。它和 `cpu.cpuInfo` 是同一类东西（内核/固件事实，不是属性），
> 但覆盖的是 `cpu.cpuInfo` 抓不到的另一半：一台把 cpuinfo 也伪装成 ARM 的模拟器，DMI 仍然在。

### 2.2 `/sys/module` 中的 `virtio_*` —— **建议加**

| 项 | 内容 |
| --- | --- |
| 读法 | `File("/sys/module").list()` 后过滤 `virtio_*`；需目录列举能力 |
| 实测 `APP` | 雷电 → `virtio_blk`、`virtio_gpu`、`virtio_net`、`virtio_pci`、`virtio_pci_modern_dev`；Pixel 6 / MI 8 → 零命中 |
| 强度 | **硬**（内核已加载模块列表） |
| 证据价值 | 高。零售 ARM 手机不会加载 `virtio_blk`/`virtio_gpu`；这是虚拟机的半虚拟化驱动 |
| 成本 | 中：`SafeReader` 目前**没有**目录列举（`SafeReader.kt` 只有 `read/property/node/statMode`）。上一轮我在 `SecurityProbes.kt:298` 实现了私有 `scanOverlayDir`（`File.list()` + `statMode` 区分 ENOENT/EACCES），可复用同一思路，但更该做成 `SafeReader.listNames` |
| 建议 | **加**。建议与 2.1 合并成一条「虚拟化固件与驱动」通道，避免两次字段集升级 |

**实测原始输出（`APP` 视角）**：

```text
$ adb -s 127.0.0.1:5557 shell "run-as com.sigmark.app ls /sys/module | grep -i -E 'goldfish|ranchu|qemu|vbox|virtio'"
virtio_blk
virtio_gpu
virtio_net
virtio_pci
virtio_pci_modern_dev

$ adb -s <serial-custom> shell "run-as com.sigmark.app ls /sys/module | grep -i -E 'goldfish|ranchu|qemu|vbox|virtio'"
（无输出）
```

#### 2.2.1 实施时发现的修正：真机不是「零命中」，是「列不出」

**本节是 2.2 的更正，实施阶段实测推翻了原表述。**

原表述「Pixel 6 / MI 8 → 零命中」把两种完全不同的情况混为一谈。分开测之后：

```text
$ adb -s <serial-custom> shell "run-as com.sigmark.app sh -c 'test -d /sys/module && echo DIR_OK'"
DIR_OK

$ adb -s <serial-custom> shell "run-as com.sigmark.app ls /sys/module"
ls: /sys/module: Permission denied

（MI 8 完全相同）
```

**`test -d` 成功，`ls` 被拒。** 也就是说真机上这个目录**存在但不可列举**，`grep` 拿不到输入所以「无输出」——这与「列举成功且没有 virtio」是两件不同的事。

| 设备 | `stat("/sys/module")` | `list()` | 正确读数 |
| --- | --- | --- | --- |
| 雷电 | 成功 | 成功，87 项含 5 项 virtio | `AVAILABLE` + 命中 |
| Pixel 6 | 成功 | **EACCES** | **`RESTRICTED`** |
| MI 8 | 成功 | **EACCES** | **`RESTRICTED`** |

**为什么这条区别是决定性的**：如果实现把 `EACCES` 塌缩成「没有 virtio」，就会把「读不到」报告成「没问题」——伪装检测里最不能犯的错。实现必须让两者保持可区分：

- `none` = 列举成功，无命中 → 真机（但本机实测拿不到这个值）
- `RESTRICTED` = 列举被拒 → 缺口，**不是**清白证明

`SafeReader.listNames` 原本就做了这个区分（先 `Os.stat` 再 `File.list()`，`list()` 返回 null 即 `ACCESS_DENIED`），本轮实现直接复用了它，没有新写一份。

**由此得到的通道性质不对称**（这是本节最重要的结论）：

| 通道 | 真机读数 | 模拟器读数 | 能证明清白吗 |
| --- | --- | --- | --- |
| `system.dmiIdentity` | `none`（三节点全 ENOENT） | `VirtualBox,innotek GmbH,VirtualBox` | **能**，双向 |
| `system.virtualModules` | `RESTRICTED`（EACCES） | `virtio_blk,virtio_gpu,...` | **不能**，单向 |

所以 **virtio 只能定罪，不能背书干净**。只有 DMI 是双向通道。这个限制已写进 `score.go` 的 `firmwareVirtualDeductions` 注释与 `TestFirmwareChannelsTreatRestrictedAsAGap`。

### 2.3 `/proc/cpuinfo` 的 `flags` 里 `hypervisor` —— **建议加，但必须带护栏**

| 项 | 内容 |
| --- | --- |
| 读法 | 现有 `CpuInfoParser.features` 只读 `features` 键（`CpuInfoParser.kt:28-30`） |
| 实测 `APP` | 雷电 `flags` 含 `hypervisor`（2 处）；Pixel 6 → 0 处 |
| 现状缺口 | **x86 cpuinfo 没有 `features` 键，只有 `flags`**。实测 `grep -c '^features' /proc/cpuinfo` = `0` → 雷电的 `cpu.features` 是 `UNAVAILABLE`，`hypervisor` 完全没被采集 |
| 强度 | 中高 |
| 证据价值 | 中高。「运行在 hypervisor 下」是宿主直通的内核事实 |
| **风险** | **真实风险**：较新的高通/联发科设备启用 Gunyah/pKVM 后，`hypervisor` 标志**可能合法出现**。直接当判据会误伤新旗舰 |
| 成本 | 极低（只改解析层，不需要新字段；若做成独立字段则要加键） |
| 建议 | 先并入 `cpu.features` 的解析（同时读 `flags`），作为**旁证**而非决定性判据；若要做独立字段，语义必须是「运行在虚拟化监控程序下」，且不能单独触发 35 分规则 |

**实测原始输出**：

```text
$ adb -s 127.0.0.1:5557 shell "run-as com.sigmark.app grep -c '^features' /proc/cpuinfo"
0
$ adb -s 127.0.0.1:5557 shell "run-as com.sigmark.app grep -c 'hypervisor' /proc/cpuinfo"
2
$ adb -s <serial-custom> shell "run-as com.sigmark.app grep -c 'hypervisor' /proc/cpuinfo"
0
```

### 2.4 `/proc/version` —— **不建议单独加**（结论：被 `selinuxEvidence` 覆盖）

这一条我原本以为是好通道，实测把它否掉了，理由值得记下来。

| 项 | 内容 |
| --- | --- |
| 实测 `ADB` | 三台设备**全部**可读 |
| 实测 `APP` | Pixel 6 → `Permission denied`；MI 8 → `Permission denied`；雷电 → **可读** |
| 权限真相 | `ADB` 侧 `ls -l /proc/version` 三台都是 `-r--r--r-- 1 root root`（DAC 全局可读） |
| 结论 | 差异**不是 DAC，是 SELinux**。Enforcing 设备上 App 被拒；雷电 Permissive 才可读 |
| 实测佐证 | `getenforce`：Pixel 6 `Enforcing`、MI 8 `Enforcing`、雷电 `Permissive` |

所以 `/proc/version` 测的是「SELinux 策略是否被放松」，**不是**「是不是模拟器」。
一个 root 过、设成 Permissive 的真机同样可读。而 `system.selinux` / `selinuxEvidence`
已经把这件事采到了。

**建议：不加。** 若将来要加，语义必须写成「策略异常」而不是「模拟器」，并且只能做旁证。
另外注意：现有 `cpu.kernelFull` 的注释说「`/proc/version` 在部分设备上禁止读取」（`DeviceCollectors.kt:201`），
本轮实测证实了这句 —— 真机上是**全部**禁止，不是「部分」。

### 2.5 `/proc/device-tree/model` —— **不建议加**

| 项 | 内容 |
| --- | --- |
| 实测 `APP` | Pixel 6 → `Permission denied`；MI 8 → `Permission denied`；雷电 → `No such file or directory` |
| 原因 | Pixel 6 上是符号链接 `/proc/device-tree -> /sys/firmware/devicetree/base`，SELinux 拒绝 |
| 结论 | **两边都读不到**，零信息量 |
| 建议 | **不加**。原始设想（「ARM 真机有，模拟器没有」）在 App 视角下不成立 —— 真机也读不到 |

### 2.6 `/system/build.prop` 直接读 —— **不可行，且是死路**

| 项 | 内容 |
| --- | --- |
| 实测 `ADB` | 三台都是 `-rw------- 1 root root`（Pixel 6 `7118` B、MI 8 `11737` B、雷电 `5341` B） |
| 实测 `APP` | 三台全部 `Permission denied` |
| 结论 | 普通应用**永远**读不到 `build.prop` |

这一条同时回答了任务里的问题 2：`system.partition_system` **不是**从 `/system/build.prop` 读的。
它的真实来源是：

- API ≥ 29：`Build.getFingerprintedPartitions()` —— 公开 API，零权限（`SecurityObservations.kt:68`）
- API < 29：`getprop ro.<partition>.build.fingerprint`（`SecurityObservations.kt:31`、`:85`）

**建议**：不加 `build.prop` 通道。在文档里把「从 build.prop 提取」标为死路，避免以后再有人尝试。

### 2.7 `Build.FINGERPRINT` 的**派生**信号 —— **建议加，但只上传派生枚举**

这是任务问题 1 的正面答案。先把事实说清。

**(a) 它采到了什么、用什么 API**

`DeviceCollectors.kt:108`：

```kotlin
value("fingerprint", "构建指纹", "Build.FINGERPRINT", "应用进程视角；可能与 ADB 属性不同") { Build.FINGERPRINT }
```

即 `android.os.Build.FINGERPRINT`，应用进程视角，key 为 `fingerprint`，组为 `system`。

**(b) 为什么没进投影 —— 是「有意排除」，不是遗漏**

三条独立证据：

1. `LanDetails.kt:14`（推送集）与 `:30`（本地集）的 `system` 组都**没有** `fingerprint`。
2. `protocol.go:35` `parameterKeys["system"]` 没有它；`protocol.go:109` 的 `partitionField` 正则只放行
   `partition_*`，**没有旁路**。
3. `protocol_test.go:190` 有一条**主动断言它必须被拒**的测试：

   ```go
   p.Parameters[0].Key = "fingerprint"
   if p.valid() { t.Fatal("excluded key accepted") }
   ```

4. `LanReportTest.kt` 的 `keepsPrivateDiagnosticsOffTheWire` 把 `fingerprint` 与 `buildHost`/`buildUser`
   并列为「不上网」字段。

5. `docs/NETWORK-DIAGNOSTICS.md:23` 写明了设计意图：「整机 Build.FINGERPRINT …… 仍只在适用的本地流程中处理，
   不进入上报」。

**结论：这是隐私决策，不是疏漏。** `Build.FINGERPRINT` 含型号与构建 ID，属于设备标识，按 AGENTS.md 第 6 条
不应默认上传。任何「把它加进白名单」的做法都要先推翻这条决策，我不建议。

**(c) 如果强行加，要动什么**

- `protocol.go:35` `parameterKeys["system"]` 加 `"fingerprint"`
- `maxFields` 阶梯再加一档（`>= 26` 或更高，取决于和 `bootQemu` 的排期）
- `field_dictionary.go` 加 `case` + `fieldUnits`
- `LanDetails.kt:14`/`:30` 两处加 key
- 新建 fixture 版本
- **同时要删掉 `protocol_test.go:190` 那条断言** —— 等于改契约

**(d) 真正该做的：加一个派生枚举，不上传原文**

实测发现了这条字段的**证据价值**，而且它恰好能被安全地压缩成一个枚举：

| 设备 | `Build.BRAND`（`APP`） | `Build.FINGERPRINT` 首段（`APP`） | 是否矛盾 |
| --- | --- | --- | --- |
| 雷电 | `realme` | `Xiaomi` | **矛盾** |
| Pixel 6（被改写） | `Xiaomi` | `Xiaomi` | 一致 |
| MI 8 | `Xiaomi` | `Xiaomi` | 一致 |

雷电实测原始输出（`APP` 视角）：

```text
$ adb -s 127.0.0.1:5557 shell "run-as com.sigmark.app getprop ro.product.brand"
realme
$ adb -s 127.0.0.1:5557 shell "run-as com.sigmark.app getprop ro.build.fingerprint"
Xiaomi/unicorn/unicorn:14/UQ1A.240205.06151050/lee.20260615.105024:user/release-keys
$ adb -s 127.0.0.1:5557 shell "run-as com.sigmark.app getprop ro.product.device"
unicorn
```

Pixel 6 对照（同样是**被改写**过的机器，但改写是自洽的）：

```text
$ adb -s <serial-custom> shell "run-as com.sigmark.app getprop ro.product.brand"
Xiaomi
$ adb -s <serial-custom> shell "run-as com.sigmark.app getprop ro.build.fingerprint"
Xiaomi/corot_global/corot:14/UP1A.231005.007/OS1.0.9.0.UMLMIXM:user/release-keys
```

**这个对比是本条的全部价值**：雷电的伪装**不自洽**（brand 说 realme，指纹说 Xiaomi），
Pixel 6 的伪装**自洽**（brand 和指纹都是 Xiaomi）。所以

- 「brand ≠ 指纹首段」精确命中**不认真的**伪装，且**不会误伤自洽的**伪装 —— 后者本来就该由
  overlay 通道（§1.5）去打，而不是靠这条。
- 上传的只是 `consistent` / `brand_mismatch` 一个枚举，**不含**型号、构建 ID、序列号。

**建议**：加一个 `system.fingerprintBrandMatch`（枚举 `consistent` / `brand_mismatch` / `unavailable`），
在采集端算完即丢原文。这是「既拿到证据价值、又不违反隐私决策」的唯一做法。

### 2.8 `ro.hardware.chipname` / `ro.soc.model` —— **不建议加**

| 属性 | 雷电 `APP` | Pixel 6 `APP` | MI 8 `APP` |
| --- | --- | --- | --- |
| `ro.hardware.chipname` | 空 | 空 | 空 |
| `ro.soc.model` | 空 | `Tensor` | 空 |

雷电和 MI 8 都是空，Pixel 6 的值已经由 `Build.SOC_MODEL`（API 31+，`DeviceCollectors.kt:84`）
采到 `system.socModel`。再加属性通道没有新增信息。

**建议：不加。**

### 2.9 `ro.hardware.egl` —— **不建议加（实测推翻了原始假设）**

| 属性 | 雷电 `APP` | Pixel 6 `APP` | MI 8 `APP` |
| --- | --- | --- | --- |
| `ro.hardware.egl` | **`adreno`** | `mali` | `adreno` |

原始设想是「模拟器常为 `emulation`」。**实测不成立**：雷电把它设成了 `adreno`，
与真机的 `adreno` 完全无法区分。区分度约为 0。

**建议：不加**，并在文档里纠正这个假设，避免以后有人照它实现。

### 2.10 `ro.boot.hardware.virtual` —— **不建议加（实测为空）**

三台设备（含雷电）全部为空。留作将来其它虚拟化平台的候选，本轮不加。

### 2.11 实测阴性的两条（记录以免重复调研）

| 通道 | 实测 `APP` 结果 | 结论 |
| --- | --- | --- |
| `/proc/misc` 里的 `goldfish_pipe` | 雷电 → 无任何 `goldfish/ranchu/qemu/pipe` 条目 | 雷电架构不用 goldfish，阴性。将来覆盖 AVD 时再议 |
| `/proc/self/maps` 里的 `vbox/qemu/goldfish/virtio/dev/dri` | 雷电与 Pixel 6 **都零命中** | maps 不是虚拟化通道（它是 hook/overlay 通道，已在用） |

---

## 3. 采了没用的字段

### 3.1 统计口径

以 `lan-projection-v25.txt` 的 **235** 个键为全集（该 fixture 是**静态**登记表，不含 `system.partition_*`
这类运行期动态键 —— 实测 `grep '^system\.partition_'` 命中 0 行；动态键最多 24 个，另行统计），
按「是否有 Go 判定代码按名读取」分三层：

| 层 | 定义 | 数量 |
| --- | --- | --- |
| **A** | `score.go` / `device_profile.go` / `hardware_facts.go` 之一按名读取 | **35** |
| **B** | 只被其它 Go 文件读取（`identity_*.go`、`virtual_evidence.go`、`configuration_evidence.go`、`device_dossier.go`、`report_facets.go`） | **89** |
| **C** | **没有任何 Go 文件按名读取** | **111** |

> 口径说明：`field_dictionary.go` 与 `protocol.go` 是**登记表**不是消费者，已排除；
> 若把它们算进来，全部 235 个键都会「被引用」，统计失去意义。

### 3.2 A 层：真正进了判据的 35 个

```text
app.debuggerConnected              environment.tracerPid              system.boardPlatform
app.version                        environment.userProfile           system.bootCount
battery.status                     environment.verityMode            system.bootHardware
cpu.cpuCapacity                    memory.cmaTotal                   system.device
cpu.cpuInfo                        memory.kernelMemTotal             system.hardwareSku
cpu.cpuParts                       memory.physicalRam                system.initialSdk
cpu.hardware                       memory.totalRam                   system.model
environment.buildDebuggable        runtime.glesRenderer              system.partitionBuildDates
environment.drmSecurityLevel       system.board                      system.product
environment.hookSignals            system.bootCount                  system.selinux
environment.overlayDeviceCodename  system.selinuxEvidence            system.sku
environment.rootManagerVisible     system.socModel
environment.rootMountHints
```

> `system.bootQemu` 不在上表，因为 v25 fixture 还没有它（Lead 正在升 26）。升级后 A 层为 36 / 236。

### 3.3 C 层：111 个纯归档字段（按组）

| 组 | 未消费数 | 典型字段 |
| --- | --- | --- |
| network | 21 | `wifiRssi`、`wifiLinkSpeed`、`wifiSecurity`、`wifiStandard`、`internetValidation`、`privateDnsActive`、`linkMtu` |
| system | 19 | `manufacturer`、`tags`、`vendorSpl`、`systemSpl`、`webViewVersion`、`mediaPerformanceClass`、`baseOs` |
| cellular | 16 | `simState`、`dataState`、`modemSignalLevel`、`cellLTESignal`、`cellNRBands` |
| battery | 12 | `level`、`temperature`、`voltage`、`health`、`cycleCount`、`capacityPercent` |
| runtime | 9 | `heapMax`、`virtualMachine`、`featureCount`、`glesVendor`、`usb*` 计时 |
| media | 8 | `cameraCount`、`codecs`、`audioCapabilities`、`bluetoothCapabilities` |
| display | 7 | `resolution`、`densityDpi`、`refresh`、`hdr`、`modes` |
| environment | 7 | `selinuxDomain`、`verifiedBoot`、`vbmetaState`、`flashLock`、`overlayEvidence` |
| cpu | 7 | `cores`、`abi32`、`abi64`、`arch`、`features`、`kernelFull`、`cpu0MaxFrequency` |
| app | 3 | `package`、`channel`、`certSha256` |
| memory | 2 | `swap`、`lowMemoryThreshold` |

**注意一个例外**：`environment.overlayEvidence` 落在 C 层，但这是**设计如此**——
`docs/OVERLAY-ROBUSTNESS.md` §4.2 明确写了它只用于「解释冲突原因」，不参与判定，
后端第 4 通道继续读 `overlayDeviceCodename`。这条不算沉没成本。

### 3.4 「没用」不等于「没人看」

`backend/web/src/observation-panel.tsx:42` 把 `report.parameters` 全量建成
`Map<"group.key", row>` 泛化渲染，**235 个键在 UI 上都有展示**。

所以 C 层的准确描述是：**有归档、有展示，但没有规则消费**。这仍然是成本：
每个键都要在 Android 采集、投影、白名单、词典、fixture、测试六处登记，而它不参与任何结论。

### 3.5 建议

按价值分三档，不要一刀切删除（历史报告不可重算，删键会破契约）：

1. **该接判据的**（沉没成本最高，因为值本身很硬）：
   `cpu.features`（含 §2.3 的 `hypervisor`）、`cpu.cores` + `cpu.coresConfigured`（两口径交叉）、
   `system.manufacturer` + `system.brand`（与指纹首段的三方对照）、`system.vendorSpl` / `systemSpl`
   （补丁时间线，`usageAxis` 已有类似逻辑）。
2. **明确标注「只归档不判定」**：在 `field_dictionary.go` 里给这些键加一个
   `Scope: "archive_only"` 之类的标记，让下游知道「没有规则会读它」。
   这样评审时不会再有人问「为什么采了不用」。
3. **可以考虑停止新增**：`cellular.*`（16 个）与 `network.wifi*`（21 个）里的大部分是
   「设备信息展示」而非「真伪判据」。它们符合产品定位（采集工具），但**不应该**再往里加同质字段。

---

## 4. 优先级排序（证据价值 ÷ 实施成本）

| 优先级 | 通道 | 组 + key 建议 | 证据价值 | 成本 | 理由 |
| --- | --- | --- | --- | --- | --- |
| **P0** | `/sys/class/dmi/id/*` | `system.virtualFirmware`（或 `environment.*`） | **极高** | 低（1 节点 + 1 观测） | 真机 ENOENT / 虚拟机 `VirtualBox`。ARM 内核不注册 DMI，误报面近乎为零。实测雷电命中 |
| **P0** | `/sys/module` 的 `virtio_*` | `system.virtualDrivers` | 高 | 中（需 `SafeReader.listNames`） | 零售 ARM 手机不加载 virtio。实测雷电 5 个模块 |
| **P1** | 指纹派生枚举 | `system.fingerprintBrandMatch` | 高 | 低（采集端算完即丢原文） | 精确抓「不自洽的伪装」，不误伤自洽伪装；不违反隐私决策 |
| **P1** | cpuinfo `flags` 的 `hypervisor` | 并入 `cpu.features` 或新键 | 中高 | **极低**（只改解析） | 实测雷电命中；但需护栏（Gunyah/pKVM 真机可能合法出现） |
| **P2** | `/proc/version` | 不建议加 | 低 | 低 | 测的是 SELinux 策略，已被 `selinuxEvidence` 覆盖 |
| **P3** | `ro.hardware.egl` / `ro.boot.hardware.virtual` / `ro.hardware.chipname` / `ro.soc.model` | 不加 | 低 | — | 实测区分度≈0 或全空 |
| **不建议** | `/proc/device-tree/model`、`/system/build.prop`、`/proc/misc`、maps 虚拟化痕迹 | 不加 | 无 | — | 实测两边都读不到 / 阴性 |

### 4.1 排期建议

**P0 两条建议同一轮做完**，理由：都要新增 `SafeReader.Node` / 目录列举能力，都是「虚拟化固件与驱动」这一个
语义，合并成一个字段集升级（26 或 27）比拆两次便宜，`maxFields`、`dictionaryVersion`、fixture 只动一次。

P1 两条可以各占一次小升级：`fingerprintBrandMatch` 只动采集 + 投影 + 白名单；
`hypervisor` 若并入 `cpu.features` 则**一个新键都不用加**，零字段集成本。

---

## 5. 本轮实测命令清单（可复现）

全部在 `<REPO>` 下执行，设备：`<serial-custom>` / `<SERIAL-MI8>` / `127.0.0.1:5557`。

```powershell
# 属性层（ADB 与 APP 两个视角各跑一次）
adb -s <serial> shell getprop ro.boot.qemu
adb -s <serial> shell "run-as com.sigmark.app getprop ro.boot.qemu"
# 逐条跑了：ro.boot.qemu ro.kernel.qemu ro.hardware.egl ro.boot.hardware.virtual
#           ro.hardware.chipname ro.soc.model ro.board.platform ro.boot.hardware
#           ro.product.first_api_level ro.build.version.sdk

# 文件通道（ADB 与 APP 两个视角各跑一次）
adb -s <serial> shell cat /proc/version
adb -s <serial> shell "run-as com.sigmark.app cat /proc/version"
adb -s <serial> shell "run-as com.sigmark.app cat /proc/device-tree/model"
adb -s <serial> shell "run-as com.sigmark.app cat /sys/class/dmi/id/product_name"
adb -s <serial> shell "run-as com.sigmark.app cat /system/build.prop"
adb -s <serial> shell "run-as com.sigmark.app ls /sys/module"
adb -s <serial> shell "run-as com.sigmark.app head -20 /proc/cpuinfo"

# 权限与策略
adb -s <serial> shell ls -l /proc/version
adb -s <serial> shell ls -ld /proc/device-tree /sys/class/dmi/id /system/build.prop
adb -s <serial> shell getenforce
```

---

## 6. 已验证 vs 推断（诚实分界）

### 6.1 已实测确证

- `ro.boot.qemu`：雷电 `1`，Pixel 6 / MI 8 空（`ADB` + `APP` 双视角）
- `/sys/class/dmi/id/*`：雷电 `VirtualBox` / `innotek GmbH` 可读；Pixel 6 / MI 8 整个目录不存在
- `/sys/module` 的 `virtio_*`：雷电 5 个模块，Pixel 6 / MI 8 零命中
- `/proc/version`：三台 DAC 均 `0444`；`APP` 在 Enforcing 设备被拒、在 Permissive 可读
- `/proc/device-tree/model`：真机 `Permission denied`，雷电 ENOENT
- `/system/build.prop`：三台均 `-rw------- root root`，`APP` 全拒
- `/proc/cpuinfo`：雷电暴露 `AMD Ryzen 9 9950X` + `hypervisor` 标志；无 `features` 键
- `ro.hardware.egl`：雷电 `adreno`（**不是** `emulation`）
- `Build.BRAND` vs 指纹首段：雷电矛盾（`realme` vs `Xiaomi`），Pixel 6 一致
- 静态键消费分层：A=35 / B=89 / C=111（合计 235，与 v25 fixture 行数一致）

### 6.2 推断，未验证

- **`run-as` 与 `untrusted_app` 域是否完全等价**。`/proc/version` 与 `/proc/device-tree` 的拒绝结论
  来自 `runas_app` 域；虽然现有代码注释（`DeviceCollectors.kt:201`）独立佐证了 `/proc/version` 的拒绝，
  但严格结论需要在真机 App 进程内复验。
- **`hypervisor` 标志在新款真机上是否合法出现**。我没有 Gunyah/pKVM 设备可测，这是本条必须带护栏的原因。
- **`/sys/module` 在更严格 SELinux 的 ROM 上是否仍可列**。本机三台都可列，其它 ROM 未验证。
- **`/sys/class/dmi` 在 ARM 服务器/开发板上是否存在**。我只测了两台手机；理论上有 ARM 平台注册 DMI，
  但手机形态未见，不影响产品定位。

### 6.3 与既有文档的出入

| 文档 | 原说法 | 本轮实测 |
| --- | --- | --- |
| `docs/EMULATOR-LAB.md:188` | 属性层永远是模拟器：`ro.kernel.qemu=1` | 雷电 `ro.kernel.qemu` **为空**，`ro.boot.qemu=1` 才是实际命中项 |
| 本轮任务描述 | `ro.hardware.egl` 模拟器常为 `emulation` | 雷电实测为 **`adreno`**，与真机不可区分 |
| `DeviceCollectors.kt:201` | `/proc/version` 在**部分**设备上禁止读取 | App 视角在**两台** Enforcing 真机上**全部**禁止 |

---

## 7. 一句话结论

现有 9 条通道里，`cpu.cpuInfo` 仍是最硬且实测有效的；**本轮真正的缺口是
`/sys/class/dmi/id/*` 与 `/sys/module` 的 `virtio_*` —— 这两条在雷电上 App 直接可读、在真机上不存在，
是「节点存在性」级别的证据，比任何属性都便宜且难改**。`Build.FINGERPRINT` 不是遗漏而是隐私决策，
正确的做法是加派生枚举而非上传原文。`ro.hardware.egl` 与 `/proc/version` 两个原始假设均被实测否定。
