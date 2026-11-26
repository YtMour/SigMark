# 固件级虚拟化通道：DMI 表与内核模块清单

本文讲 `sigmark-score/5` 里**最晚加的两条虚拟化判据**，以及它们与前面三条的强度差异。

只写实测。每条都标明设备、视角（`APP` / `ADB`）、命令与原始输出。没有实测支撑的推断一律标注「未验证」。

最后更新：2026-11-26。

> **视角铁律**（见 [SECURITY-SCORE.md](SECURITY-SCORE.md) 文首与 [VIRTUALIZATION-MATRIX.md](VIRTUALIZATION-MATRIX.md) §〇）：
> SigMark 是 App，产品形态是普通应用在普通用户手机上采集。
> `adb` / shell 读数只是开发期的辅助观察，**不是产品能力**。
> 本文凡标 `ADB` 的都只用来解释机制，不作为产品口径的证据。

---

## 0. 一句话结论

前三条虚拟化通道读的都是**属性**——`setprop` / `resetprop` 一行就能改。这两条读的是**内核注册出来的东西**：

| 通道 | 读什么 | 谁能改它 |
| --- | --- | --- |
| `DMI_FIRMWARE_TABLE` | `/sys/class/dmi/id/{product_name,sys_vendor,board_name}` | 内核启动时注册 DMI 类。**ARM 手机上这个类根本不存在** |
| `VIRTIO_DRIVER_LOADED` | `/sys/module` 里的驱动名 | 内核加载了哪些驱动。**改它要卸载驱动** |

**在雷电上实测：root 也删不掉、写不进、卸载不了。** 这是它们比属性强的全部理由，也是唯一的理由——不是「更难猜」，是「改不动」。

---

## 1. 五条通道的全貌

`sigmark-score/5` 的 behavior 轴现在有五条虚拟化通道，**全部 35 分、全部决定性、互相排斥**。

| # | 规则码 | 数据来源 | 轴 | 分值 | 可擦除性 | 首次可用 |
| --- | --- | --- | --- | --- | --- | --- |
| 1 | `VIRTUAL_BUILD_MARKERS` | 属性黑名单标签（`cpu.hardware` / `system.product` / `system.device`） | behavior | 35 | 改属性即可 | `/1` 起 |
| 2 | `STRUCTURAL_VIRTUAL_EVIDENCE` | `cpu.cpuInfo` + `system.boardPlatform` 自相矛盾 | behavior | 35 | 擦 `/proc/cpuinfo` 读权限（贵） | `/4` |
| 3 | `QEMU_BOOT_FLAG` | `system.bootQemu == "1"` | behavior | 35 | `resetprop` 删除 | 字段集 26 |
| 4 | **`DMI_FIRMWARE_TABLE`** | `system.dmiIdentity != "none"` | behavior | 35 | **改不了** | 字段集 27 |
| 5 | **`VIRTIO_DRIVER_LOADED`** | `system.virtualModules` 命中 `virtio` / `goldfish` / `ranchu` / `qemu` / `vbox` 前缀 | behavior | 35 | **改不了** | 字段集 27 |

**「互相排斥」的确切含义**：一台设备同时命中五条，也只扣 **35 分**，不是 175 分。代码里的实现是 `markerHit` 逐级传递（[score.go:1104](../backend/cmd/sigmark/score.go#L1104) / [:1115](../backend/cmd/sigmark/score.go#L1115) / [:1125](../backend/cmd/sigmark/score.go#L1125)），一旦有一条命中，后面的全部静默。

**这不是省分，是 R2「一因一果」**：五条通道回答的是同一个问题——「这是不是虚拟化环境」，只是问的地方不同。同一个事实收五次费，账本就不可读了。

**顺序是有讲究的**：越便宜、越容易伪造的通道排越前。属性通道先说话；属性通道被擦干净了，才轮到内核级的两条。所以**越往后命中，对手的成本越高**。

---

## 2. `DMI_FIRMWARE_TABLE`：内核注册的固件表

### 2.1 为什么 ARM 手机没有它

DMI（Desktop Management Interface）是 PC 固件接口。x86 机器上由 BIOS/UEFI 填一张表，内核把它注册成 `/sys/class/dmi` 类，用户态读 `product_name` / `sys_vendor` / `board_name` 三个节点就知道「这台机器是谁造的」。

**ARM 手机的启动链上没有这一段。** 手机没有 UEFI SMBIOS 表，内核也不注册这个类，所以整个 `/sys/class/dmi` 路径**不存在**——不是「存在但读不到」，是 `ENOENT`。

因此这条判据的形状非常干净：

> **节点不存在 = 真机常态；节点存在且有值 = 这台机器有 DMI 表 = 它不是手机。**

它是**「存在即异常」**，不是「值与基线不一致」。前者只需要一个正例就能定罪，**不需要为每台手机建基线**——这也是它假阳性面接近零的原因。

### 2.2 三台设备实测

| 设备 | 视角 | `system.dmiIdentity` | 状态 | 节点状态 |
| --- | --- | --- | --- | --- |
| 雷电 LDPlayer 9 | `APP` | `VirtualBox,innotek GmbH,VirtualBox` | `AVAILABLE` | 三节点都存在 |
| Pixel 6（oriole） | `APP` | `none` | `AVAILABLE` | 三节点全 `ENOENT` |
| MI 8（dipper） | `ADB` | —（未归档） | — | 三节点全 `ENOENT` |

**雷电（`APP`，报告 `94d2f360`）**：

```
system.dmiIdentity = VirtualBox,innotek GmbH,VirtualBox     [AVAILABLE]
source             = /sys/class/dmi/id/{product_name,sys_vendor,board_name}
```

同一台机器用 `ADB` 单独读三个节点，顺序与采集器一致（product, vendor, board）：

```
$ adb -s 127.0.0.1:5557 shell "cat /sys/class/dmi/id/product_name"
VirtualBox
$ adb -s 127.0.0.1:5557 shell "cat /sys/class/dmi/id/sys_vendor"
innotek GmbH
$ adb -s 127.0.0.1:5557 shell "cat /sys/class/dmi/id/board_name"
VirtualBox
```

**拼接规则**：`product_name,sys_vendor,board_name`，缺失补空、拒绝补 `?`、三个全 `ENOENT` 才返回 `none`（[SafeReader.kt:279](../app/src/main/java/com/sigmark/app/collector/SafeReader.kt#L279)）。

**Pixel 6（`APP`，报告 `1c9526f4`）**：

```
system.dmiIdentity = none     [AVAILABLE]
```

注意它是 **`AVAILABLE` 而不是 `UNAVAILABLE`**。这个区别是判据成立的前提：`none` 是一个**真实答案**（「本机没有 DMI 表」），不是「没采到」。如果把它标成 `UNAVAILABLE`，`dmiIdentityIsGuest` 就会把它当 gap 跳过，这条通道在真机上永远不会有阴性样本——**「我们查过并且没有」和「我们没查」必须分开记**。`TestDmiIdentityNoneIsAnAvailableReading` 锁住这一点。

**MI 8（`ADB`，run-as app uid）**：

```
$ adb -s <SERIAL-MI8> shell "run-as com.sigmark.app ls -d /sys/class/dmi"
ls: /sys/class/dmi: No such file or directory
$ adb -s <SERIAL-MI8> shell "run-as com.sigmark.app ls /sys/class/dmi/id/product_name"
ls: /sys/class/dmi/id/product_name: No such file or directory
```

**说清这条数据的身份**：库里**没有 MI 8 的字段集 27 报告**（它最新一份是字段集 26 的 `dd334a08`，其中没有这两个字段）。所以 MI 8 这一行是 `ADB` 的 run-as 观测，**不是归档的 App 结论**。它的价值是「机制成立」，不是「产品已验证」。

### 2.3 可擦除性实测：root 也改不了

雷电是 adb root 环境，`su` 可用（先证明 su 本身有效，否则「改不动」可能是「没权限执行命令」而不是「对象不可写」）：

```
$ adb -s 127.0.0.1:5557 shell "su -c 'id'"
uid=0(root) gid=0(root) groups=0(root) context=u:r:su:s0

# su 确实能写普通位置
$ adb -s 127.0.0.1:5557 shell "su -c 'echo ok > /data/local/tmp/probe.txt; cat /data/local/tmp/probe.txt'"
ok

# su 确实能改属性
$ adb -s 127.0.0.1:5557 shell "su -c 'setprop ro.board.platform pineapple; getprop ro.board.platform'"
pineapple
```

**同一个 root，动 DMI 节点：**

```
$ adb -s 127.0.0.1:5557 shell "su -c 'echo hacked > /sys/class/dmi/id/product_name'"
sh: can't create /sys/class/dmi/id/product_name: Permission denied

$ adb -s 127.0.0.1:5557 shell "su -c 'rm -f /sys/class/dmi/id/product_name'"
rm: /sys/class/dmi/id/product_name: Operation not permitted

$ adb -s 127.0.0.1:5557 shell "su -c 'cat /sys/class/dmi/id/product_name'"
VirtualBox
```

**写不进、删不掉、值没变。** 原因不是权限没给够，而是这些节点由内核的 DMI 子系统在启动时创建，**sysfs 属性没有 write 回调**——内核不提供写路径，root 也走不进去。

**收尾（如实记录实验动作）**：`ro.board.platform` 已用同一条 `setprop` 改回原值 `aosp-user`，并复核：

```
$ adb -s 127.0.0.1:5557 shell "getprop ro.board.platform"
aosp-user
```

---

## 3. `VIRTIO_DRIVER_LOADED`：已加载驱动的清单

### 3.1 判据形状

`/sys/module` 下每个目录是一个已加载的内核模块。虚拟化客户机（guest）为了和 hypervisor 通信，必然加载 paravirtual 驱动：

```
virtio_blk   virtio_gpu   virtio_net   virtio_pci   virtio_pci_modern_dev
```

零售 ARM 手机**没有任何 hypervisor 可对话**，所以这些模块一个都不会出现。

判据是**前缀匹配**：`virtio` / `goldfish` / `ranchu` / `qemu` / `vbox`（[SafeReader.kt:68](../app/src/main/java/com/sigmark/app/collector/SafeReader.kt#L68)）。

| 前缀 | 典型来源 |
| --- | --- |
| `virtio` | QEMU / KVM / VirtualBox 的 paravirtual 设备族 |
| `goldfish` | Android 官方模拟器（QEMU2）的外设 |
| `ranchu` | 官方模拟器的板级驱动 |
| `qemu` | QEMU 专用模块 |
| `vbox` | VirtualBox Guest Additions（`vboxguest` / `vboxsf`） |

### 3.2 三台设备实测

| 设备 | 视角 | `system.virtualModules` | 状态 | 列举到的模块总数 | 命中数 |
| --- | --- | --- | --- | --- | --- |
| 雷电 LDPlayer 9 | `APP` | `virtio_blk,virtio_gpu,virtio_net,virtio_pci,virtio_pci_modern_dev` | `AVAILABLE` | **87** | **5** |
| Pixel 6 | `APP` | —（空） | `RESTRICTED` / `ACCESS_DENIED` / `errno 13` | 拒绝 | — |
| MI 8 | `ADB` | —（未归档） | — | 拒绝（app uid） | — |

**雷电（`APP`，报告 `94d2f360`）**：

```
system.virtualModules = virtio_blk,virtio_gpu,virtio_net,virtio_pci,virtio_pci_modern_dev   [AVAILABLE]
source                = /sys/module
```

**87 个模块、5 个命中**——这两个数都是从 **App uid** 数出来的，不是 shell uid：

```
$ adb -s 127.0.0.1:5557 shell "run-as com.sigmark.app ls /sys/module | wc -l"
87
$ adb -s 127.0.0.1:5557 shell "run-as com.sigmark.app ls /sys/module | grep -cE '^(virtio|goldfish|ranchu|qemu|vbox)'"
5
```

**Pixel 6（`APP`，报告 `1c9526f4`）**：

```
system.virtualModules = （空）   [RESTRICTED]  reason=ACCESS_DENIED  errno=13
```

**这是本轮最重要的实测细节之一：真机的 `/sys/module` 不是「不存在」，是「存在但列不出来」。** 目录能 `stat`，`list()` 被 SELinux 拒。

**MI 8（`ADB`）**：

```
$ adb -s <SERIAL-MI8> shell "run-as com.sigmark.app ls /sys/module"
ls: /sys/module: Permission denied
```

### 3.3 一个容易漏掉的观测差：`vbox*` 只在 shell 侧可见

同一台雷电，两个 uid 看到的模块清单**不一样**：

```
$ adb -s 127.0.0.1:5557 shell "ls /sys/module | wc -l"
89

$ adb -s 127.0.0.1:5557 shell "ls /sys/module | sort > /data/local/tmp/s.txt; \
  run-as com.sigmark.app ls /sys/module | sort > /data/local/tmp/a.txt; \
  comm -23 /data/local/tmp/s.txt /data/local/tmp/a.txt"
vboxguest
vboxsf
```

**shell uid 比 app uid 多看到 `vboxguest` 和 `vboxsf` 两项。** 也就是说：

- 如果判据在 **shell** 视角写，一台只有 `vboxguest` 的机器会被抓；
- 产品是 **App** 视角，它**看不到这两项**，抓不到。

这一条直接对应铁律第 1 条：**同一个字段，`adb` 与 App 可能读到不同的值**。用 shell 的 89 去核 App 的 87，会得出「采集器漏了两项」的错误结论——它没漏，是它读不到。

**这也是本文件不把「shell 侧命中 7 项」写进结论的原因**：产品只认 5 项。

### 3.4 可擦除性实测：rmmod 也没用

```
$ adb -s 127.0.0.1:5557 shell "su -c 'which insmod rmmod modprobe'"
/system/bin/insmod
/system/bin/rmmod
/system/bin/modprobe

$ adb -s 127.0.0.1:5557 shell "su -c 'rmmod vboxguest'"
rmmod: failed to unload vboxguest: Function not implemented

$ adb -s 127.0.0.1:5557 shell "su -c 'rmmod virtio_net'"
rmmod: failed to unload virtio_net: Function not implemented

$ adb -s 127.0.0.1:5557 shell "su -c 'rmmod virtio_pci_modern_dev'"
rmmod: failed to unload virtio_pci_modern_dev: Function not implemented
```

**卸载工具在、权限在、还是卸不掉。** `Function not implemented` 说明这些驱动是**内建（built-in）**的，不是可卸载模块——`/sys/module/<name>/` 只是它们的内核视图，`refcnt` 节点都不存在：

```
$ adb -s 127.0.0.1:5557 shell "cat /sys/module/virtio_blk/refcnt"
cat: /sys/module/virtio_blk/refcnt: No such file or directory
```

（有 `refcnt` 的才是动态加载、可卸载的模块。）

顺手也试了往目录里塞东西：

```
$ adb -s 127.0.0.1:5557 shell "su -c 'mkdir /sys/module/zzprobe'"
mkdir: '/sys/module/zzprobe': Operation not permitted
```

**所以「擦掉这条证据」在雷电上的代价不是 setprop 一行，是重编内核。** 这是它被归到「改不了」的依据。

---

## 4. 核心：两条通道的不对称

这是本轮最重要的结论，也是判据设计必须遵守的约束。

### 4.1 不对称表

| 项 | `DMI_FIRMWARE_TABLE` | `VIRTIO_DRIVER_LOADED` |
| --- | --- | --- |
| 真机的读数 | `none`（`AVAILABLE`） | 空（`RESTRICTED` / errno 13） |
| 真机的底层形态 | **节点不存在**（`ENOENT`） | **目录存在、列举被拒**（`EACCES`） |
| 读到命中值 | 确定为虚拟化 | 确定为虚拟化 |
| 读到「干净」值 | **`none` = 本机真的没有 DMI 表** | **`RESTRICTED` = 什么都不知道** |
| 能否为设备背书 | ✅ **能**（`none` 是有效阴性） | ❌ **不能**（拒绝 ≠ 干净） |
| 方向 | **双向** | **单向** |

### 4.2 为什么会有这个差别

**DMI 的答案是「有 / 没有」，而「没有」可以被证明。** 三个节点全部 `ENOENT` 就是「这台机器没有 DMI 类」——这是一个**完整的否定**。手机没有 DMI 是**结构性的**（ARM 启动链没有 SMBIOS），不是「这台机器碰巧没装」。所以读到 `none`，可以消掉**这一类**伪装。

**模块清单的答案是「我看不到 / 我看到了这些」，而「看不到」什么都不能证明。** `/sys/module` 在真机和模拟器上都**存在**（都是 Linux 内核），区别只在里面的内容。目录存在但 `list()` 被拒，只能得出「我们被挡住了」——被挡住的原因可能是 SELinux 的普通收紧，也可能是对手 `chmod`/`chcon` 掉权限。**两者在报告里长得一模一样。**

这就是关键：**把 `RESTRICTED` 当 `none` 读，等于给攻击者开了一条一行的洗白路径**——只要让 App 列不出目录，这条通道就永远静音，而且报告上看起来和一台干净真机没有区别。

### 4.3 由此产生的三条判据约束

**约束 1：只认 `AVAILABLE`，`RESTRICTED` 一律记 gap，永不记干净。**

代码里的实现是 `availableParameter`（[score.go:1337](../backend/cmd/sigmark/score.go#L1337)）——不是 `AVAILABLE` 就直接跳过，不产生扣分，**也不产生任何「干净」的结论**。它在 `undetermined` 里留名，读者能看到「这条没查到」，而不是被误导成「查过没问题」。

`TestFirmwareChannelsTreatRestrictedAsAGap` 锁住这一条。

**约束 2：DMI 的 `none` 要当有效答案，不能当 gap。**

与约束 1 方向相反，两条必须同时成立：`dmiIdentity = none` 是 `AVAILABLE` 的阴性读数，必须让它参与判定（结论是「这条不扣分，且这一类伪装被排除」）；如果把它当 gap，真机就永远没有阴性样本，规则等于没被验证过。

**约束 3：两条互斥，一台设备只扣 35。**

一台虚拟机同时有 DMI 表和 virtio 驱动，是**一个事实**，不是两个。所以 `firmwareVirtualDeductions` 命中第一条就 `break`（[score.go:1310](../backend/cmd/sigmark/score.go#L1310)），并且它们还整体让位于前面三条通道（`alreadyPriced`）。

**约束 4（推论）：报告必须能区分「干净」与「没查到」。**

这是 §7.1「没采到不能等于安全」在这一对通道上的具体形态。`none` / `RESTRICTED` / `UNAVAILABLE` 三种状态**在报告里长得不一样**，前端不能把它们渲染成同一个「—」。

---

## 5. 归档里的实际表现：两条新 code 至今零命中

**这是必须记下来的诚实事实**：库里 30 份报告，`DMI_FIRMWARE_TABLE` 与 `VIRTIO_DRIVER_LOADED` **一次都没有出现过**。

原因不是规则没生效，是**排在前面的通道先说话了**：

| 报告 | 设备 | 实际扣分 | 为什么 DMI/virtio 没出手 |
| --- | --- | --- | --- |
| `94d2f360` | 雷电（字段集 27） | `STRUCTURAL_VIRTUAL_EVIDENCE:35` + `SELINUX_PERMISSIVE:15` | 结构通道先命中，R2 互斥 |
| `1c9526f4` | Pixel 6（字段集 27） | `FOREIGN_PROFILE:30` + `OVERLAY_CODENAME_MISMATCH:15` | 真机，DMI=`none`、模块=`RESTRICTED` |

雷电这一行**正是设计要的行为**：它同时满足五条通道里的至少三条（结构通道、`ro.boot.qemu=1`、DMI 表、virtio 模块），如果每条都收 35 分，它会被扣 140 分、`value` 变成负数——账本会从「可读」退化成「荒谬」。

**但这留下一个真实缺口**：

> **这两条通道在真实数据上只有「静默」的样本，没有「命中」的样本。**
> 它们的定罪路径目前**只由单元测试锁住**，没有被任何一份归档报告验证过。

要把这个缺口补上，需要一台「属性全擦干净、只留内核证据」的模拟器——也就是 `TestFirmwareChannelsSurviveAPropertyScrub` 构造的那个场景，但要在真机上跑一遍。**这一项未做。**

---

## 6. 测试锁住的边界

`score_firmware_test.go`（227 行）：

| 测试 | 锁的是什么 |
| --- | --- |
| `TestDmiIdentityAloneIsDecisive` | DMI 单独就能定 D，且 `Keys` 只指向 `system.dmiIdentity` |
| `TestVirtioModulesAloneIsDecisive` | virtio 单独就能定 D |
| `TestFirmwareChannelsAreSilentOnAHandset` | `none` / `none` 一声不响——**阴性对照** |
| `TestFirmwareChannelsTreatRestrictedAsAGap` | `RESTRICTED` 不产生扣分（约束 1） |
| `TestFirmwareChannelsYieldToEveryOtherChannel` | 前面三条任一命中时整体静默（约束 3） |
| `TestFirmwareChannelsYieldToTheBootFlag` | 同上，专测 `QEMU_BOOT_FLAG` 那一条 |
| `TestFirmwareChannelsSurviveAPropertyScrub` | **属性全擦后仍能定罪**——这两条通道存在的全部意义 |
| `TestFirmwareChannelsConfirmVirtualisationForTheUsageAxis` | 命中后要抑制 usage 轴的 12 分重复计费（R2） |

`TestFirmwareChannelsSurviveAPropertyScrub` 最值得看：它把 `bootQemu` 置空、`cpuInfo` 置 `RESTRICTED`、`boardPlatform` 改成真实代号 `gs101`，只留 DMI 与 virtio 两个内核读数，断言 `band == D`、`decisive == true`、`value == 71`。

**注意 `value == 71` 这个断言**：它说明「擦掉全部属性证据」并不能让设备掉回 A 或 B——**分数还是 71**，只是扣分理由从「结构矛盾」换成了「固件表」。

另外 `protocol_payload27_test.go`（84 行）锁的是**契约侧**，不是判据侧：

| 测试 | 锁的是什么 |
| --- | --- |
| `TestPixelPayloadWithDeniedModuleListingIsAccepted` | Pixel 6 的真实上传包必须被接受（它曾被 400 拒收，且 App 误报成「设备时钟不对」） |
| `TestDeniedModuleListingNeedsItsErrnoPathRegistered` | `RESTRICTED + errno 13` 的行必须登记到 `sysfsFields`，否则整包被拒 |
| `TestDmiIdentityNoneIsAnAvailableReading` | `none` 必须是 `AVAILABLE` 带值，不能是 gap |

**这三个测试记录的是一个真实的部署故障**：字段集 27 刚上线时，Pixel 6 的上传被 `Report.valid` 拒掉——因为 `virtualModules` 是 `RESTRICTED` 且带 `errno`，而 `errno` 只允许出现在已登记的 sysfs 字段上，`sysfsFields` 里还没有它（[configuration_evidence.go:147](../backend/cmd/sigmark/configuration_evidence.go#L147)）。修完之后这两个字段都有了登记项。**教训：新增字段不只是加采集 + 加白名单，还要加 sysfs 路径登记，否则真机的「正常拒绝」会把整包打回来。**

---

## 7. 未完成 / 未验证清单

| 项 | 状态 |
| --- | --- |
| 雷电上这两条通道的实际命中样本 | ❌ **没有**（结构通道抢先，见 §5） |
| MI 8 的字段集 27 报告 | ❌ **没有**（最新是字段集 26 的 `dd334a08`） |
| 「属性全擦、只留内核证据」的现场实测 | ❌ 未做，只有单元测试构造的场景 |
| 真机侧 `/sys/module` 被拒的**确切原因**（SELinux 策略条目 / 内核配置） | ❌ 只知道结果是 `EACCES errno 13`，没定位到具体策略规则 |
| 云手机 / redroid 上的 DMI 与模块形态 | ❌ 未测（redroid 环境阻塞，见 [VIRTUALIZATION-MATRIX.md](VIRTUALIZATION-MATRIX.md) §6.3） |
| DMI 的其他子节点（`product_uuid` / `board_serial`）是否更稳 | ❌ 未测；目前只读三个节点，理由是「一个问题只报一次」 |

---

## 8. 复现步骤

```powershell
$adb = "$env:LOCALAPPDATA\Android\Sdk\platform-tools\adb.exe"
$ld  = "127.0.0.1:5557"

# 1. DMI 三节点（App uid）
& $adb -s $ld shell "run-as com.sigmark.app cat /sys/class/dmi/id/product_name"
& $adb -s $ld shell "run-as com.sigmark.app cat /sys/class/dmi/id/sys_vendor"
& $adb -s $ld shell "run-as com.sigmark.app cat /sys/class/dmi/id/board_name"

# 2. 模块清单（App uid，必须是 app uid 才有产品口径）
& $adb -s $ld shell "run-as com.sigmark.app ls /sys/module | wc -l"
& $adb -s $ld shell "run-as com.sigmark.app ls /sys/module | grep -E '^(virtio|goldfish|ranchu|qemu|vbox)'"

# 3. shell uid 与 app uid 的差集（会看到 vboxguest / vboxsf 只在 shell 侧）
& $adb -s $ld shell "ls /sys/module | sort > /data/local/tmp/s.txt; run-as com.sigmark.app ls /sys/module | sort > /data/local/tmp/a.txt; comm -23 /data/local/tmp/s.txt /data/local/tmp/a.txt; rm -f /data/local/tmp/s.txt /data/local/tmp/a.txt"

# 4. 可擦除性（需要 root；写不进 / 删不掉 / 卸不掉）
& $adb -s $ld shell "su -c 'echo hacked > /sys/class/dmi/id/product_name'"
& $adb -s $ld shell "su -c 'rm -f /sys/class/dmi/id/product_name'"
& $adb -s $ld shell "su -c 'rmmod virtio_net'"
& $adb -s $ld shell "su -c 'mkdir /sys/module/zzprobe'"

# 5. 真机侧（App uid：DMI 不存在，模块列举被拒）
& $adb -s <serial-custom> shell "run-as com.sigmark.app ls -d /sys/class/dmi"
& $adb -s <serial-custom> shell "run-as com.sigmark.app ls /sys/module"
```

取归档值与打分：

```powershell
$h = @{ Authorization = "Bearer YM" }
$base = "http://127.0.0.1:48272"

# 雷电字段集 27
$d = Invoke-RestMethod -Uri "$base/api/admin/reports/94d2f360-bca5-4227-8d00-ed2d49492578" -Headers $h
$d.report.parameters | Where-Object { $_.key -in 'dmiIdentity','virtualModules' }

# Pixel 6 字段集 27
$d2 = Invoke-RestMethod -Uri "$base/api/admin/reports/1c9526f4-de31-4bd0-979e-f135dbb06985" -Headers $h
$d2.report.parameters | Where-Object { $_.key -in 'dmiIdentity','virtualModules','bootQemu' }

# 打分（看 behavior 轴实际扣了哪一条）
Invoke-RestMethod -Uri "$base/api/admin/reports/94d2f360-bca5-4227-8d00-ed2d49492578/device-profile" -Headers $h |
  Select-Object -ExpandProperty score |
  Select-Object -ExpandProperty axes |
  Where-Object { $_.code -eq 'behavior' } |
  Select-Object -ExpandProperty deductions
```

连续请求之间建议 `Start-Sleep -Milliseconds 350`。

---

## 9. 这份文件的边界

- **不证明设备真伪。** 它只说明「这台机器有没有内核级的虚拟化痕迹」。一台有 DMI 表或 virtio 驱动的机器**几乎肯定不是零售手机**，但反过来不成立：没有这些痕迹，只说明**这一类**伪装被排除。
- **`ADB` 数据不是产品结论。** MI 8 那两行是 run-as 代理观测，库里没有对应的归档报告。`run-as` 也不是 App 自己的 SELinux 域，它是「App uid 视角」的近似。Pixel 6 上 run-as 的结论与归档报告一致（都是 `RESTRICTED`），这是这个代理唯一被验证过的一次。
- **可擦除性结论只针对雷电。** 「root 也删不掉 DMI / rmmod 失败」是在一台 LDPlayer 9（Android 34）上测的。换一台模拟器、换一个内核配置，`refcnt` 也许就存在、驱动也许就可卸载。**没有在其他模拟器上测过。**
- **两个字段都是新增的。** 字段集 27 之前的所有报告里根本没有它们，跨字段集比对会得到 `[NOFIELD]`，那是「没采」不是「值为空」。