# 五条虚拟化通道的擦除实验

本文回答一个问题：**攻击者如果只擦掉五条虚拟化通道里的一条，能不能把设备「洗白」？**

结论先给：**单条擦除不能洗白，而且擦不干净反而会多出一条扣分。** 但把五条**全部**擦掉可以——代价是要同时抹掉三个内核接口和两个系统属性，并且会触发一条被 R2 压制着的旁证通道复活。这条路径的终点是 `80/B/非决定性`，不是 `100/A`。

---

## 0. 一句话结论

| 问题 | 答案 | 证据 |
| --- | --- | --- |
| 只擦一条能洗白吗 | **不能** | E1/E1a/E3/E2a/E5b/E5c 全部仍是 `71/D/decisive=True` |
| 擦掉一条后判定会变吗 | **不会变，但扣分会迁移** | STRUCTURAL → DMI → VIRTIO 接力，见 §3.2 |
| 擦掉一条会不会更容易被抓 | **会** | 伪造 `boardPlatform=gs101` 激活了 `HARDWARE_CHANNEL_CONFLICT:30`，见 §3.3 |
| 五条全擦能洗白吗 | **能，但不彻底** | `71/D/决定性` → `80/B/非决定性`，见 §3.4 |
| 洗白后还有什么 | `SELINUX_PERMISSIVE:15` + 复活的 `FRESH_BOOT_ON_AGED_ROM:12` | E5/E6 的 behavior/usage 轴 |

---

## 1. 实验方法与设备

### 1.1 设备与环境

| 项 | 值 | 来源 |
| --- | --- | --- |
| 设备 | 雷电模拟器 9（LDPlayer） | `127.0.0.1:5557`，与 `emulator-5556` 是同一实例 |
| Android | API 34 | 报告 `system.sdk` |
| App | 1.21.2 | 报告 `app.version` |
| 字段集 | 27 | 报告 `fieldSet=27` |
| 评分版本 | `sigmark-score/5` | `/api/admin/reports/{id}/device-profile` |
| SELinux | `Permissive` | `getenforce` |
| root | 有 | `su -c 'id'` → `uid=0(root) … context=u:r:su:s0` |
| adb shell 身份 | `2000(shell)` | `adb shell id` |

**为什么用雷电模拟器**：它是「已经确认是模拟器」的样本，五条通道全部命中（报告 `0ff4e3d3`，`band=D`，`decisive=true`）。只有在一台**判定已成立**的机器上做减法，才能回答「擦掉之后判定还在不在」。

### 1.2 实验设计

所有实验都是**在同一台机器、同一次开机内**做单变量或累积变量修改，然后立刻采集一份报告并上传，读服务端的 `device-profile`。

- 每份报告间隔约 1 分钟，`bootId` 全程不变（`3cc6e331-16cd-4fcd-b41b-7d7bf05dcd3a`），排除了「重启导致读数变化」这个混淆因素。
- 每份报告都记录修改前后的 `getprop` / 文件读取结果，确保「修改确实生效」和「修改确实被 App 读到」两件事分开验证。
- 采集用 App 内 `整体获取` + `上传报告`，走与真实用户完全相同的路径，不用 adb 直接读文件冒充 App 视角。

### 1.3 基线

报告 `fb63c367-1017-483e-bcc2-f2f5ffb58650`（对照组，未做任何修改）：

| 字段 | 值 | 状态 |
| --- | --- | --- |
| `cpu.hardware` | `qcom` | AVAILABLE |
| `system.product` | `RMX5010` | AVAILABLE |
| `system.device` | `unicorn` | AVAILABLE |
| `system.boardPlatform` | `aosp-user` | AVAILABLE |
| `cpu.cpuInfo` | `AMD Ryzen 9 9950X 16-Core Processor` | AVAILABLE |
| `system.bootQemu` | `1` | AVAILABLE |
| `system.dmiIdentity` | `VirtualBox,innotek GmbH,VirtualBox` | AVAILABLE |
| `system.virtualModules` | `virtio_blk,virtio_gpu,virtio_net,virtio_pci,virtio_pci_modern_dev` | AVAILABLE |

基线评分：`value=71`，`band=D`，`decisive=True`，`coverage=0.73`；behavior `50`（`STRUCTURAL_VIRTUAL_EVIDENCE:35` + `SELINUX_PERMISSIVE:15`）；usage `100`；declaration `null`（覆盖率 0.33）；caps `[DECISIVE_VIRTUAL_BUILD]`。

> **档位口径**：`scoreBandThresholds` 是 `A≥85 / B≥70 / C≥50 / D<50`，所以 71 分本身落在 **B**。基线之所以显示 D，是因为 `DECISIVE_VIRTUAL_BUILD` 这个 cap 把档位压到了 D。**「71 分」和「D 档」不是同一件事，D 是 cap 给的。** 这一点是理解整个实验的关键。

---

## 2. 五条通道逐条擦除结果表

### 2.1 逐通道擦除能力

| # | 通道 | 判定点 | 能否擦除 | 方法 | 成本 | 擦除后 App 读到 | 擦除后该通道是否还扣分 |
| --- | --- | --- | --- | --- | --- | --- | --- |
| CH1 | `VIRTUAL_BUILD_MARKERS` | `cpu.hardware` / `system.product` / `system.device` | **不能**（对已启动系统） | 无可用方法 | — | `qcom` / `RMX5010` / `unicorn` 恒定不变 | 否（本来就不命中） |
| CH2 | `STRUCTURAL_VIRTUAL_EVIDENCE` | `cpu.cpuInfo`（硬）**或** `system.boardPlatform`（软） | **能**（需两条一起） | `setprop ro.board.platform` + `mount --bind` 覆盖 `/proc/cpuinfo` | 低（2 条命令，root） | `gs101` + `implementer 0x41 · part 0xd05 · architecture 8` | **否**（通道静默） |
| CH3 | `QEMU_BOOT_FLAG` | `system.bootQemu == "1"` | **能** | `setprop ro.boot.qemu 0` | 极低（1 条命令） | `0` | **否** |
| CH4 | `DMI_FIRMWARE_TABLE` | `system.dmiIdentity != "none"` | **能** | `mount --bind` 空目录覆盖 `/sys/class/dmi` | 中（root + mount） | `none` | **否** |
| CH5 | `VIRTIO_DRIVER_LOADED` | `system.virtualModules` 前缀命中 | **能**（两种姿势） | ①`chmod 000 /sys/module` → `RESTRICTED`；②`mount --bind` 空目录 → `none` | 中（root） | `RESTRICTED`（空）或 `none` | **否** |

**逐条说明**

- **CH1 擦不掉，也伪造不了。** `Build.HARDWARE` / `Build.PRODUCT` / `Build.DEVICE` 是 zygote 预加载的编译期常量。实测把 `ro.hardware` 改成 `ranchu`、`ro.product.name` 改成 `PROBE123`，`getprop` 立刻返回新值，但 App 采集到的 `cpu.hardware` 仍是 `qcom`、`system.product` 仍是 `RMX5010`（报告 `f9029d43`、`093d5a1d`）。**对已启动的系统，CH1 是冻结的**——攻击者既不能把它改成真机值来洗白，也不能靠改它来自曝。这是唯一一条「双向都动不了」的通道。附带说明：CH1 在雷电上本来就不命中，因为 `qcom` / `RMX5010` / `unicorn` 这三个值看起来就是真机，所以「擦 CH1」这个实验在这个样本上无法构造。

- **CH2 必须两条一起擦。** 它是 `cpu.cpuInfo`（硬）**或** `system.boardPlatform`（软）的或关系。只改 `ro.board.platform=gs101`（报告 `1ba7dc95`）不生效，因为 `cpu.cpuInfo` 里的 `AMD Ryzen 9 9950X` 还在；只有再 `mount --bind` 一个 ARM 风格的假 `cpuinfo`（报告 `4a66ee08`）才真正静默。**这是本次实验里成本最高的一条，也是唯一需要碰 `/proc` 的一条。**

- **CH3 最好擦，但擦不「干净」。** `setprop ro.boot.qemu 0` 成功，`getprop` 返回 `0`。但**属性仍然存在**，只是值不再是 `1`；代码要的是严格等于 `"1"`，所以通道静默。真正的 `resetprop` 会删除属性，雷电上没有 `resetprop`、没有 Magisk、没有 `/data/adb`，所以**本实验做到的是「值不匹配」而不是「属性消失」**。这个差别必须写明：对判据来说效果一样，对取证来说不一样。

- **CH4 是双向通道，但双向性可以伪造。** 设计意图是：真机上 `/sys/class/dmi` 不存在 → `ENOENT` → `none` → 无罪；模拟器上有 DMI 表 → `VirtualBox` → 有罪。问题是**把 DMI 藏起来也得到 `none`**，两种「`none`」在报告里长得完全一样（`system.dmiIdentity` 都是 `AVAILABLE | none`）。这是本次实验发现的一个真实缺口，见 §4.2。

- **CH5 也是单向通道，而且「读不到」比「读到空」更露。** `chmod 000 /sys/module` 后 App 得到 `RESTRICTED`（报告 `b5875f10`），`mount --bind` 空目录后得到 `none`（报告 `e24aaab1`）。两种都不扣分，但 `RESTRICTED` 是一个「我去读了但被拒绝」的明确痕迹，`none` 伪装成「机器上本来就没有虚拟化驱动」。**攻击者会选后者。**

- **直接写入是禁止的，mount 级替换是允许的。** 实测：`echo hacked > /sys/class/dmi/id/product_name` → `Permission denied`；`rm -f …/product_name` → `Operation not permitted`；`rmmod vboxguest` → `Function not implemented`（内建驱动）；`mkdir /sys/module/zzprobe` → `Operation not permitted`。但 root **可以** `chmod` `/sys/module`，**可以** `mount --bind` 覆盖 `/proc/cpuinfo`、`/sys/class/dmi`、`/sys/module`。所以「内核通道擦不掉」这个说法只对**直接改写**成立；**对 mount 命名空间替换不成立**。这是本次实验最重要的方法论修正，必须写清楚。

### 2.2 累积擦除全过程

按时间顺序，每行都是「在上一步基础上再加一个改动」：

| 步骤 | 报告 ID | 本步改动 | `bootQemu` | `cpuInfo` | `boardPlatform` | `dmi` | `modules` | value | band | decisive | behavior 扣分 |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| 基线 | `0ff4e3d3` | — | 1 | AMD Ryzen 9 9950X | aosp-user | VirtualBox,… | 5×virtio | 71 | D | **True** | STRUCTURAL:35 + SELINUX:15 |
| 对照 | `fb63c367` | 无 | 1 | AMD | aosp-user | VirtualBox | 5 | 71 | D | **True** | STRUCTURAL:35 + SELINUX:15 |
| E1a | `093d5a1d` | `ro.product.name=PROBE123` | 1 | AMD | aosp-user | VirtualBox | 5 | 71 | D | **True** | STRUCTURAL:35 + SELINUX:15 |
| E1 | `f9029d43` | `ro.hardware=ranchu` | 1 | AMD | aosp-user | VirtualBox | 5 | 71 | D | **True** | STRUCTURAL:35 + SELINUX:15 |
| E3 | `cc48944c` | `ro.boot.qemu=0` | **0** | AMD | aosp-user | VirtualBox | 5 | 71 | D | **True** | STRUCTURAL:35 + SELINUX:15 |
| E2a | `1ba7dc95` | `ro.board.platform=gs101` | 0 | AMD | **gs101** | VirtualBox | 5 | 71 | D | **True** | STRUCTURAL:35 + SELINUX:15 |
| E2b | `4a66ee08` | + 假 `cpuinfo` bind mount | 0 | **implementer 0x41…** | gs101 | VirtualBox | 5 | 71 | D | **True** | **DMI:35** + SELINUX:15 |
| E4 | `e73b5d24` | + 藏 `/sys/class/dmi` | 0 | implementer 0x41… | gs101 | **none** | 5 | 71 | D | **True** | **VIRTIO:35** + SELINUX:15 |
| E5b | `b5875f10` | 回到基线，只 `chmod 000 /sys/module` | 1 | AMD | aosp-user | VirtualBox | **RESTRICTED** | 71 | D | **True** | STRUCTURAL:35 + SELINUX:15 |
| E5c | `e24aaab1` | 回到基线，只 bind mount 空目录盖 `/sys/module` | 1 | AMD | aosp-user | VirtualBox | **none** | 71 | D | **True** | STRUCTURAL:35 + SELINUX:15 |
| E5 | `77ac0fc8` | 五条全擦（CH5=`RESTRICTED`） | 0 | implementer 0x41… | gs101 | none | **RESTRICTED** | **80** | **B** | **False** | SELINUX:15 |
| E6 | `32632a5c` | 五条全擦（CH5=`none`） | 0 | implementer 0x41… | gs101 | none | **none** | **80** | **B** | **False** | SELINUX:15 |
| 复原 | `6847dc6d` | 全部还原 | 1 | AMD | aosp-user | VirtualBox | 5 | 71 | D | **True** | STRUCTURAL:35 + SELINUX:15 |

三轴明细（`/api/admin/reports/{id}/device-profile`）：

| 步骤 | declaration | behavior | usage | caps |
| --- | --- | --- | --- | --- |
| 对照 `fb63c367` | `null`（cov 0.33） | 50 | 100 | `DECISIVE_VIRTUAL_BUILD` |
| E2a `1ba7dc95` | **70**（cov 0.33，`HARDWARE_CHANNEL_CONFLICT:30`） | 50 | 100 | `DECISIVE_VIRTUAL_BUILD` |
| E2b `4a66ee08` | 70（同上，keys 多 `cpu.cpuParts`） | 50 | 100 | `DECISIVE_VIRTUAL_BUILD` |
| E4 `e73b5d24` | 70 | 50 | 100 | `DECISIVE_VIRTUAL_BUILD` |
| E5b `b5875f10` | `null` | 50 | 100 | `DECISIVE_VIRTUAL_BUILD` |
| E5c `e24aaab1` | `null` | 50 | 100 | `DECISIVE_VIRTUAL_BUILD` |
| E5 `77ac0fc8` | 70 | **85** | **88**（`FRESH_BOOT_ON_AGED_ROM:12`） | **`[]`** |
| E6 `32632a5c` | 70 | **85** | **88**（同上） | **`[]`** |
| 复原 `6847dc6d` | `null` | 50 | 100 | `DECISIVE_VIRTUAL_BUILD` |

---

## 3. 关键结论

### 3.1 哪些能单点擦除

| 通道 | 单点可擦 | 备注 |
| --- | --- | --- |
| CH1 | **否** | 编译期常量，`setprop` 无效（已实测） |
| CH2 | **否** | 双通道或关系，只擦一条不静默（E2a 已实测） |
| CH3 | **是** | 一条 `setprop`，但只是值不匹配，属性仍在 |
| CH4 | **是** | 需要 root + `mount --bind` |
| CH5 | **是** | 需要 root，`chmod` 或 `mount --bind` 都行 |

**单点可擦的三条（CH3/CH4/CH5）有一个共同点：它们全是「读一个字段」的通道，而 CH1/CH2 是「读多个字段取或」的通道。** 字段越多、来源越分散，单点擦除越难——这是判据结构上的一个可利用规律，见 §4.1。

### 3.2 擦掉一条后判定变不变：**不变，但扣分迁移**

这是本次实验最干净的结论。看 §2.2 的 behavior 扣分列：

```
基线        STRUCTURAL:35
E2b         DMI:35          ← 擦掉 CH2，CH4 立刻接手
E4          VIRTIO:35       ← 再擦掉 CH4，CH5 立刻接手
```

**分数、档位、决定性、覆盖率全程不变**：`71 / D / True / 0.73`。变的只有扣分挂在哪个通道名下。

这直接验证了 R2「一因一果」的设计意图：五条通道互为备份，**任意一条活着，判定就成立**。从攻击者视角，这意味着「挑一条最便宜的擦掉」完全无效——擦 CH3 只花一条命令，但 CH2 和 CH4、CH5 还在，分数纹丝不动（报告 `cc48944c` 就是证据）。

反过来，这也说明**只擦一条的攻击者拿不到任何收益**，却留下了擦除痕迹（比如 `RESTRICTED`）。

### 3.3 擦一条反而多一条：伪造 `boardPlatform` 的自曝

这是实验里唯一一个**反直觉**的结果，值得单独说。

把 `ro.board.platform` 从 `aosp-user` 改成 `gs101`（伪装成 Pixel 6 的 Tensor SoC）之后，报告 `1ba7dc95` 的 declaration 轴从「无扣分」变成了：

```
HARDWARE_CHANNEL_CONFLICT : 30
detail: 多条独立通道互相矛盾（gpu_family）：memory.totalRam=1.94 GiB；
        memory.physicalRam=1.94 GiB；memory.kernelMemTotal=1.94 GiB；
        runtime.glesRenderer=Adreno (TM) 750；system.device=unicorn
```

机制（`backend/cmd/sigmark/hardware_facts.go:177` `declaredSoc` → `:222-232` `gpu_family`）：`declaredSoc` 依次读 `system.socModel` / `system.boardPlatform` / `cpu.hardware` / `system.board`，`gs101` 在 SoC 注册表里能查到，于是判据开始**核对这台机器声称的 SoC 与实际 GPU 是否一致**。Pixel 6 的 Tensor 配 Mali，而实测渲染器是 `Adreno (TM) 750`——高通 GPU 配谷歌 SoC，矛盾成立，扣 30 分。

**这条扣分是攻击者自己造出来的。** 本来 declaration 轴是 `null`（没有扣分），伪造 `boardPlatform` 之后凭空多出 30 分。虽然因为 declaration 覆盖率只有 0.33，总分恰好还是 71（`70×40×0.33 + 50×35 + 100×25` 与不含 declaration 时的加权几乎相等），但**证据链上多了一条独立指控**，而且它不在五条虚拟化通道里，擦不掉。

> 口径提醒：这条扣分在 E2a 之前的所有报告里都不存在。它不是我在实验中途改了服务端代码造成的——触发条件与 `boardPlatform=gs101` 严格一一对应（E3 `aosp-user` 不触发、E5b/E5c `aosp-user` 不触发、E2a/E2b/E4/E5/E6 `gs101` 全部触发）。但**实验期间 `score.go`、`hardware_facts.go` 确实有其他智能体在并发修改**（见 §5.3），所以这条结论建议在冻结代码后复跑一次确认。

### 3.4 五条全擦：能洗白，但不彻底

E5 / E6 是「五条通道全部静默」的两次采集，差别只在 CH5 的擦除姿势（`RESTRICTED` vs `none`），结果完全一致：

| 指标 | 基线 | 五条全擦 | 变化 |
| --- | --- | --- | --- |
| `value` | 71 | **80** | **+9（分数反而变高）** |
| `band` | D | **B** | 档位上升 |
| `decisive` | True | **False** | **决定性判定丢失** |
| `caps` | `[DECISIVE_VIRTUAL_BUILD]` | **`[]`** | cap 消失 |
| behavior | 50 | 85 | +35（虚拟化扣分消失，只剩 SELINUX:15） |
| usage | 100 | **88** | **−12（旁证复活）** |
| declaration | null | 70 | 伪造 SoC 留下的 30 分 |

**怎么读这张表**

1. **「洗白」的准确含义不是分数下降，而是 cap 消失。** 71 分本来就该是 B 档，是 `DECISIVE_VIRTUAL_BUILD` 把它压到 D。cap 消失后，80 分自然回到 B。所以攻击者真正要做的不是「把分数降下来」，而是「让 cap 不成立」——这两件事难度完全不同。

2. **分数反而升高了 9 分。** 因为 usage 轴掉了 12 分（见下），而 behavior 涨了 35 分。分数上涨不代表伪装更好，只代表证据结构变了。

3. **旁证通道复活了，这是 R2 的另一面。** `backend/cmd/sigmark/score.go:394` 把 `virtualEvidenceConfirmed(...)` 的结果传给 `usageAxis`，`:1641` 的条件是 `bootCount <= 2 && !virtualized`。也就是说：**只要有任意一条虚拟化通道命中，`FRESH_BOOT_ON_AGED_ROM` 就被压制（避免一因二罚）；五条全灭之后，这条被压制的旁证立刻复活，扣 12 分。**

   实测正好对上：E4 有 `VIRTIO:35` 在，usage = 100（被压制）；E5/E6 没有虚拟化扣分了，usage = 88（`FRESH_BOOT_ON_AGED_ROM:12` 复活）。**擦除动作本身释放了新的证据。**

4. **终点是 80/B，不是 100/A。** `SELINUX_PERMISSIVE:15` 和 `FRESH_BOOT_ON_AGED_ROM:12` 这两条都不是虚拟化通道，擦不掉——前者是模拟器出厂设置（`getenforce` = `Permissive`），后者是 AVD 的固有形态（`initialSdk 28` 配 android-14 镜像、`bootCount 2`）。**一台模拟器想伪装成 100 分的真机，必须同时解决这两条，而它们与五条虚拟化通道无关。**

### 3.4.1 代码层独立验证（2026-11-26，不依赖设备）

上表来自真机实验，而雷电在实验末尾掉线了（§5.4）。为了不让这条关于「判据天花板」的结论只活在一份文档里，把它钉成了测试：
[`backend/cmd/sigmark/score_erasure_ceiling_test.go`](../../backend/cmd/sigmark/score_erasure_ceiling_test.go)，4 个测试，合成 fixture 复刻上面两种状态。

实测输出：

```
baseline: value=83 band=D decisive=true  caps=1
erased  : value=92 band=B decisive=false caps=0
```

**绝对值不同（83→92 vs 71→80），形状完全一致**：分数上升、档位离开 D、decisive 由 true 变 false、caps 清空。差值是合成 fixture 只带五通道和身份对，没带真实报告累积的全部扣分项。所以测试断言的是**形状**而不是具体数字——把 80 写成断言，那测试就只是某一次测量的转录，不是对行为的护栏。

四个测试各锁一件事：

| 测试 | 锁什么 |
| --- | --- |
| `TestErasureBaselineIsDecisive` | 基线必须决定性，否则整个对比无意义 |
| `TestErasingEveryChannelLiftsTheBandAndDropsTheCap` | 全擦后 caps 空、decisive 假、档位离开 D、分数不降 |
| `TestErasingEveryChannelStillCannotReachA` | 天花板仍在 B：哪天这条变红，说明天花板移动了，本文档过期 |
| `TestErasingOneChannelLeavesTheVerdictAlone` | 单擦任意一条（qemu / dmi / virtio）判定与分数都不动 |

**一个变异验证上的坑，值得记下来**：把四处 `DECISIVE_VIRTUAL_BUILD` 的 `caps = append(...)` 全删掉，`TestErasingEveryChannelLiftsTheBandAndDropsTheCap` **不会变红**。因为 `Decisive = len(Caps) > 0`（`score.go:399`），基线跟着一起失去 cap，两端同时塌陷，对比依然"成立"。

真正抓住它的是 `TestErasureBaselineIsDecisive`（它要求基线必须决定性）+ 全量里的 4 个 `score_firmware_test.go` 用例。**结论：验证「cap 消失」这种断言，必须同时钉住「基线有 cap」，否则测的是一个恒真的等式。**

### 3.5 关于「RESTRICTED 比 none 更糟」

E5b 和 E5c 是同一条通道（CH5）的两种擦除姿势，分数一样（都是 71/D），但取证价值不同：

| 姿势 | App 读到 | 报告里的样子 | 对判据 | 对取证 |
| --- | --- | --- | --- | --- |
| `chmod 000 /sys/module` | `RESTRICTED` | `AVAILABLE` 状态但值为空，附错误码 | 不扣分 | **留下「被拒绝」的痕迹** |
| `mount --bind` 空目录 | `none` | `AVAILABLE \| none` | 不扣分 | **伪装成「本来就没有」** |

**两种都不扣分，这是判据的缺口**：`system.virtualModules = none` 和 `= RESTRICTED` 都不触发任何扣分，等于「读不到 = 无罪」。聪明的攻击者会选 `none`，因为它在报告里和真机长得一样。这条要进 §4.2。

---

## 4. 对判据设计的启示

### 4.1 有效的地方：多通道或关系确实挡住了单点擦除

五条通道在 R2「一因一果」下互为备份，实测「擦任意一条 → 判定不变」。这个设计是有效的，而且成本不对称：

| 攻击者动作 | 成本 | 收益 |
| --- | --- | --- |
| 擦 CH3 | 1 条 `setprop` | **0**（CH2/CH4/CH5 还在） |
| 擦 CH5 | 1 条 `chmod`（需 root） | **0** |
| 擦 CH4 | 1 次 `mount --bind`（需 root） | **0** |
| 擦 CH2 | 1 条 `setprop` + 1 次 `mount`（需 root） | **0**，且触发 declaration 30 分 |
| 擦全部五条 | 2 条 `setprop` + 3 次 `mount`/`chmod`（需 root） | cap 消失，D→B，但仍有 80 分 |

**结论：只要还有一条活着，收益就是零。** 这是判据设计最成功的一点，值得在文档里明确写出来，因为它是「一因一果」规则存在的实证理由。

### 4.2 缺口一：`none` 与「真机」不可区分（双向通道的伪双向性）

CH4 和 CH5 在设计上是「双向」的——真机上读不到就判无罪，模拟器上读到了就判有罪。但实测证明：

- `system.dmiIdentity = none` 可能是「真机没有 DMI 表」，也可能是「攻击者 `mount --bind` 空目录盖住了 `/sys/class/dmi`」，**报告里完全一样**。
- `system.virtualModules = none` 可能是「真机没有虚拟化驱动」，也可能是「攻击者 `mount --bind` 空目录盖住了 `/sys/module`」，**报告里完全一样**。

**建议方向**（不在本次任务范围，仅记录）：区分「目录不存在」（`ENOENT`）和「目录存在但为空」（`list()` 返回空列表）——这两种在 `SafeReader.listNames` 里目前都落到 `none`。另外，真机的 `/sys/module` 不可能为空（内核模块目录至少有内建模块），「`/sys/module` 能列出来但一个模块都没有」本身就是异常，值得单独一条规则。

#### 4.2.1 修复：不再问「读到了什么」，改问「谁把它盖住了」（2026-11-26）

上面那条建议（区分 `ENOENT` 与空目录）是**够不着**的：`mount --bind` 一个空目录盖上去之后，节点本身确实不存在了，App 侧看到的就是 `ENOENT`。这不是读取函数的缺陷，是**证据通道被物理覆盖**了，再怎么细化返回值也分不出来。

真正的出路是换一条攻击者盖不住的通道：**`/proc/self/mountinfo` 记录的是挂载动作本身，不是挂载后的内容**。盖住 `/sys/class/dmi` 需要一次 mount，而这次 mount 会出现在挂载表里。

**零误报是构造出来的**：真机上 `/proc/cpuinfo`、`/sys/module`、`/sys/class/dmi` 都是 `/proc` 和 `/sys` 里面的普通文件/目录，随父文件系统一起挂载，**从不单独作为挂载点出现**。实测 Pixel 6（137 行 mountinfo）和 MI 8（49 行）——两者命中数都是 **0**。所以挂载点等于这三个路径之一，只能是有人挂了东西上去。

实现在 `SecurityProbes.kt` 的 `rootMountCodes`，新增三个码（追加在 `rootMountOrder` 末尾，保持既有顺序不变）：

| 码 | 触发条件 | 精确性要求 |
| --- | --- | --- |
| `bind_proc_cpuinfo` | 挂载点 == `/proc/cpuinfo` | 精确匹配 |
| `bind_sys_module` | 挂载点 == `/sys/module` | **精确匹配，不能用前缀** |
| `bind_sys_dmi` | 挂载点以 `/sys/class/dmi` 开头 | 前缀匹配 |

`/sys/module` 为什么必须精确：证据是**这个目录本身的条目列表**，挂在它内部深处（如 `/sys/module/virtio_blk/parameters`）无法从父目录列表里删掉任何一项，什么也没藏住。第一版用了前缀匹配，把这种无害挂载也报了——被 `ordinaryMountsDoNotLookLikeCovers` 测试抓住，改成精确匹配。

`/sys/class/dmi` 为什么可以前缀：证据是 `/sys/class/dmi/id` 下的三个叶子文件，盖住这个目录或其中任一节点都能藏住表。

**传播路径**：三个码都是非 `none` 值，因此自动被 `hook_injection` 判据的 `notNone`（[device_profile.go:234](../../backend/cmd/sigmark/device_profile.go#L234)）判为 `hit`，扣 25 分。协议白名单同步加在 `protocol.go` 的 `validAcceptanceValue`。

**测试**（6 个后端 + 2 个 Android）：
- `device_profile_bindmount_test.go`：单码命中、协议白名单三码全认、与 overlay 码共存、`none` 保持清白、普通挂载不算覆盖、端到端确实扣分
- `SecurityProbesTest.mountInfoReportsCoveredEvidencePaths` / `ordinaryMountsDoNotLookLikeCovers`

**变异验证**：把三个 bind 码从 `protocol.go` 白名单删掉 → `TestBindMountCoverSurvivesTheOrderedFormatter` 和 `TestBindMountCoverCoexistsWithOverlayCodes` 变红。

**这条修复不等于缺口消失**。它把「完全无法分辨」降级成「需要同时伪造两处」：攻击者要盖住证据节点**并且**让那次 mount 不出现在挂载表里——后者在无 root 的前提下做不到，有 root 时也可以通过 `mount --bind /proc/self/mountinfo` 再盖一层。所以它提高了成本，没有消灭问题。**真正的兜底是服务端不要把 `none` 当成强阴性**，这一条仍然成立。

### 4.3 缺口二：`RESTRICTED` 不扣分

`system.virtualModules = RESTRICTED` 意味着「App 尝试读了、被拒绝了」。在正常真机上，`/sys/module` 是 `-r-xr-xr-x`，普通应用**可以**列目录，所以 `RESTRICTED` 本身就是一个异常信号。目前它零扣分，等于告诉攻击者「你可以随便拒绝我」。

**建议方向**：`RESTRICTED` 至少应该记一条低权重扣分或标为「证据被遮挡」，而不是安静地当作「没有」。

#### 4.3.1 修复：拒绝现在有价（2026-11-26）

已修。新增 `FIRMWARE_READ_DENIED`，10 分，非 decisive，不挂 cap。实现是 `score.go` 里的独立函数 `firmwareReadDeniedDeductions`（不是 `firmwareVirtualDeductions` 的第三个分支，理由见下）。

三态区分：

| 读数 | 含义 | 处理 |
| --- | --- | --- |
| `none` | 成功列举且无命中 | 真机清白，**不扣分** |
| `RESTRICTED` | 设备被问了但拒绝回答 | **扣 10 分**，同时保留 `undetermined` 记录 |
| 字段不存在 / `UNAVAILABLE` | 老报告没问过这个问题 | **不扣分** |

**为什么不是 35、为什么独立成函数**——两条机械理由，都写成了测试：

1. 调用点给 `firmwareVirtualDeductions` 返回的每一条都挂 `DECISIVE_VIRTUAL_BUILD` cap。10 分的非决定性痕迹若从同一 slice 返回，会继承决定性 cap。
2. `virtualEvidenceConfirmed` 问的是「是否已知是虚拟的」，拒绝回答回答的是「我们看不了」，是反过来的问题。共用 slice 会让一台锁死的诚实手机**自己压掉自己的 `FRESH_BOOT_ON_AGED_ROM` 扣分**——设备越会藏，账本越干净。

**代价**：R11 规定任一轴有扣分即禁 A 带，所以一台被 MDM 锁住读不到 `/sys/module` 的诚实手机命中这条会**丢掉 A 带**。这是真实误判成本，也是权重必须小的原因。

**未验证**：本轮只有单元测试与归档回放，**没有重跑真机擦除实验**。`chmod 000 /sys/module` 的现场复测仍未做，所以这一节从「缺口」降级为「已实现、待真机复测」。测试锁点：`score_firmware_test.go` 的 `TestFirmwareReadDenied*` 共 8 个。

### 4.4 缺口三：伪造 SoC 会自曝，但只在有 GPU 数据时

§3.3 证明 `boardPlatform=gs101` + `Adreno 750` 会触发 `HARDWARE_CHANNEL_CONFLICT:30`。这是好事。但它依赖 `runtime.glesRenderer` 可读；如果攻击者同时 hook 掉 GL 渲染器字符串（Java 层可改），这条交叉校验就失效。**这条判据的价值完全取决于 `glesRenderer` 的可信度**，而它是五条通道之外的一条，本次实验没有覆盖（见 §5.2）。

### 4.5 缺口四：R2 的压制是双向的，擦除会释放旁证——但也只释放了一条

§3.4 证明五条全灭后 `FRESH_BOOT_ON_AGED_ROM` 复活。这是 R2 的正确行为（避免一因二罚），但也意味着**攻击者可以通过「让虚拟化判定失败」来换取「旁证重新计分」**——虽然净效果是分数上涨，看起来对攻击者不利。

真正的问题是：**被 R2 压制的旁证只有一条**（`FRESH_BOOT_ON_AGED_ROM`）。如果还有别的「模拟器固有形态」类证据（比如 `SELINUX_PERMISSIVE` 的同类项），它们目前是独立计分的，不受压制，也就不会在擦除后「补偿」。**建议在 R2 里明确列出「哪些扣分属于同一因」，并把补偿关系写进测试。**

---

## 5. 未完成部分与原因

### 5.1 未完成：CH1 的擦除实验无法构造

**原因**：CH1 在雷电模拟器上本来就不命中（`qcom` / `RMX5010` / `unicorn` 都是真机风格的值），所以「擦掉 CH1」这个动作在这个样本上无对象可擦。同时已证明 `setprop` 改不动 `Build.*`，所以也无法反向构造「让 CH1 命中再擦掉」的路径。

**影响**：CH1 的「擦除后判定是否变化」这个问题**没有实验答案**，只能从代码结构推断（它是 declaration 轴的独立扣分，与五条行为轴通道不共享 cap）。**这是本次实验最大的空白**，建议在 Pixel 6 或一台 `Build.HARDWARE` 为模拟器值的样本上补做。

### 5.2 未完成：`runtime.glesRenderer` 的可篡改性未测

**原因**：需要 hook GL 字符串（Java 层反射或 native hook），超出「只改系统属性 + 文件系统」的实验范围，且需要装 Magisk/LSPosed，雷电上没有（无 `/data/adb`、无 `resetprop`）。

**影响**：§4.4 的交叉校验能否被绕过，**未验证**。

### 5.3 未完成：实验期间服务端代码被并发修改

**原因**：本次任务期间，另一个智能体在修改 `backend/cmd/sigmark/{score.go, hardware_facts.go, score_test.go, score_redteam_unregistered_test.go}` 并新增三个测试文件。`git status` 显示这些文件是 `M` / `??` 状态。

**影响**：所有报告的评分都是「当时那一刻的服务端代码」算出来的，所以严格说这是一次**代码未冻结条件下的实验**。

**已做的排除**：§3.3 的 `HARDWARE_CHANNEL_CONFLICT` 曾被我怀疑是并发改代码引入的，于是回头读了代码确认它是**数据驱动**的——`hardware_facts.go:177` 的 `declaredSoc` 依次读 `system.socModel` / `system.boardPlatform` / `cpu.hardware` / `system.board` 查 SoC 注册表，`gs101` 命中；`:222-232` 的 `gpu_family` 通道再用 `runtime.glesRenderer` 与注册表里的 GPU 比对，`Adreno (TM) 750` 对不上 Pixel 6 的 Mali，于是 `conflict=true`。**这条扣分的出现完全由 `boardPlatform=gs101` 决定，不是代码变更的产物。** 实测也严格吻合：`aosp-user` 的六份报告（对照/E1a/E1/E3/E5b/E5c）全部无此扣分，`gs101` 的五份（E2a/E2b/E4/E5/E6）全部有。

**仍需注意**：§3.2 的通道接力与 §3.4 的 cap 消失/旁证复活，在改动前后都有对照（基线 `fb63c367` 与复原 `6847dc6d` 逐字段一致），可信度较高；但若要做正式结论，建议在 `git status` 干净后整体复跑一遍。

### 5.4 未完成：设备复原不完整，且模拟器在实验末尾掉线

**已复原并验证的**（报告 `6847dc6d` 与基线 `fb63c367` 逐字段一致）：

- `/proc/cpuinfo` 的 `mount --bind` 已 `umount`，恢复为 `AMD Ryzen 9 9950X` 原文
- `/sys/class/dmi` 的 `mount --bind` 已 `umount`，`product_name` / `sys_vendor` / `board_name` 分别恢复为 `VirtualBox` / `innotek GmbH` / `VirtualBox`
- `/sys/module` 的 `chmod` 已恢复为 `755`，App 重新列出 87 个模块、5 个 virtio 前缀命中
- `ro.board.platform` 恢复为 `aosp-user`
- `ro.boot.qemu` 恢复为 `1`
- `ro.product.name` 恢复为 `RMX5010`
- `/data/local/tmp/` 下的临时文件（`fakecpu.txt`、空目录）已删除

**未复原的**：

- `ro.hardware` 当前是 `ranchu`（原始值 `qcom`）。这是 CH1 实验的最后一步修改，之后模拟器就掉线了，没来得及改回。**影响为零**（`Build.HARDWARE` 不跟随 `ro.hardware`，App 读到的始终是 `qcom`），但如实记录。

**模拟器掉线的原因与经过**：

为了验证「重启 zygote 后 `Build.*` 是否会重新读取」，执行了 `su -c 'stop; sleep 2; start'`。之后：

- `dnplayer`（pid 64332）、`Ld9BoxHeadless`（pid 47736）、`Ld9BoxSVC`（pid 32352）三个进程**都还活着**，`Ld9BoxHeadless` 占用约 1.1 GB 内存
- 端口 `5557` 仍在监听
- 但 `adb` 状态从 `device` 变成 `offline`，`emulator-5556` 同样 `offline`
- `adb shell`、`adb pull` 全部失败（`connect failed: closed`），说明 **adbd 已死但虚拟机的网络栈还在**
- 尝试过：`adb disconnect`/`connect`、`adb reconnect`、`adb kill-server` + `start-server`、重连 `5555`、等待累计约 20 分钟——**均未恢复**

**按任务约束「擦除导致模拟器起不来就记录并报告，不要自己重装」，此处停止尝试，不重启、不重装雷电。**

**影响**：§5.1、§5.2 的实验无法在本轮补齐；「重启 zygote 后 `Build.HARDWARE` 是否跟随」这个问题**无结论**（倾向「不跟随」，因为 `Build` 是 `SystemProperties` 的静态快照，在进程启动时读一次，zygote 重启理论上会让新进程重读——但这只是推断，**未验证**）。

### 5.5 未完成：未做「只留一条」的正向验证

**原因**：E5/E6 是「全擦」，没有做「只留 CH5、擦掉其余四条」这一组。按 §3.2 的接力规律，理论上应该仍然是 `71/D/True`（CH5 独自撑住 35 分），但**没有实测**。

**影响**：R2 的「任一条活着即可判定」目前由「逐条累加擦除」间接支持（E2b→E4 的接力），缺一个直接的「只留一条」对照。这个实验只需要在 E4 的基础上把 `/sys/module` 恢复即可，成本很低，建议下一轮补做。

---

## 6. 复现步骤

### 6.1 环境准备

```powershell
$adb = "$env:LOCALAPPDATA\Android\Sdk\platform-tools\adb.exe"
$d   = "127.0.0.1:5557"
& $adb connect $d
& $adb -s $d shell "getprop ro.build.version.sdk"   # 期望 34
& $adb -s $d shell "getenforce"                      # 期望 Permissive
& $adb -s $d shell "su -c 'id'"                      # 期望 uid=0
```

### 6.2 逐条擦除

```powershell
# CH3 —— 最便宜
& $adb -s $d shell "su -c 'setprop ro.boot.qemu 0'"

# CH2 —— 必须两条一起（软 + 硬）
& $adb -s $d shell "su -c 'setprop ro.board.platform gs101'"
# 造一个 ARM 风格的假 cpuinfo
& $adb -s $d shell "su -c 'printf \"processor\t: 0\nBogoMIPS\t: 38.40\nFeatures\t: fp asimd evtstrm aes pmull sha1 sha2 crc32\nCPU implementer\t: 0x41\nCPU architecture: 8\nCPU part\t: 0xd05\n\" > /data/local/tmp/fakecpu.txt'"
& $adb -s $d shell "su -c 'mount --bind /data/local/tmp/fakecpu.txt /proc/cpuinfo'"

# CH4 —— 藏 DMI
& $adb -s $d shell "su -c 'mkdir -p /data/local/tmp/empty'"
& $adb -s $d shell "su -c 'mount --bind /data/local/tmp/empty /sys/class/dmi'"

# CH5 —— 两种姿势任选，推荐 bind mount（读成 none，不露 RESTRICTED）
& $adb -s $d shell "su -c 'mount --bind /data/local/tmp/empty /sys/module'"
# 或者：& $adb -s $d shell "su -c 'chmod 000 /sys/module'"
```

### 6.3 复原

```powershell
& $adb -s $d shell "su -c 'umount /proc/cpuinfo; umount /sys/class/dmi; umount /sys/module'"
& $adb -s $d shell "su -c 'chmod 755 /sys/module'"
& $adb -s $d shell "su -c 'setprop ro.board.platform aosp-user; setprop ro.boot.qemu 1'"
& $adb -s $d shell "su -c 'rm -f /data/local/tmp/fakecpu.txt; rmdir /data/local/tmp/empty'"
# 复核
& $adb -s $d shell "getprop ro.board.platform; getprop ro.boot.qemu; sed -n '5p' /proc/cpuinfo"
& $adb -s $d shell "run-as com.sigmark.app cat /sys/class/dmi/id/product_name"
& $adb -s $d shell "run-as com.sigmark.app ls /sys/module | wc -l"   # 期望 87
```

### 6.4 读结果

```powershell
$h = @{ Authorization = "Bearer <token>" }
$pf = Invoke-RestMethod -Uri "http://<host>/api/admin/reports/<id>/device-profile" -Headers $h
$pf.score | ConvertTo-Json -Depth 6
```

---

## 7. 数据出处

全部报告均为字段集 27，设备 `127.0.0.1:5557`，`bootId` 全程 `3cc6e331-16cd-4fcd-b41b-7d7bf05dcd3a`，采集时间 2026-11-26 18:48–19:10（UTC+8）。

| 报告 ID | 时间 | 用途 |
| --- | --- | --- |
| `3dda771b-5f37-475b-a5d4-bf561974e8be` | 18:48:09 | 实验前对照 |
| `093d5a1d-a2f1-4134-92c5-b54114a9bc72` | 18:49:48 | E1a `ro.product.name` |
| `fb63c367-1017-483e-bcc2-f2f5ffb58650` | 18:55:03 | 对照组（基线） |
| `f9029d43-3444-48e6-b0c4-f603e841e3db` | 18:56:47 | E1 `ro.hardware` |
| `cc48944c-d6a5-4f7e-b29e-8fdc1b2479c9` | 19:00:24 | E3 `bootQemu=0` |
| `1ba7dc95-1eb8-416c-808e-2fa2c553c6e1` | 19:01:19 | E2a `boardPlatform=gs101` |
| `4a66ee08-ef56-4891-a921-62b9b8ab0423` | 19:02:43 | E2b 结构双通道全擦 |
| `e73b5d24-2efb-4fb2-9326-99eea710e21c` | 19:03:50 | E4 + 藏 DMI |
| `77ac0fc8-2f94-4c2a-be35-882fe5dd7735` | 19:04:54 | E5 五条全擦（CH5=RESTRICTED） |
| `b5875f10-b684-4b3f-93a3-698d17cfb20f` | 19:06:49 | E5b 只擦 CH5（chmod） |
| `e24aaab1-50cb-45fa-bbe5-203cea203ca0` | 19:07:50 | E5c 只擦 CH5（bind mount） |
| `32632a5c-3946-40fc-9163-832964ae33a5` | 19:08:54 | E6 五条全擦（CH5=none） |
| `6847dc6d-fe5d-44a8-97fd-b5c6efa2c574` | 19:10:01 | 复原复核 |
| `0ff4e3d3` | — | 实验前已知的五通道全命中样本（本轮未重新采集，作为「判定已成立」的前提引用） |

**引用代码位置**（行号会随并发修改漂移，按函数名检索更可靠）：

| 位置 | 内容 |
| --- | --- |
| `backend/cmd/sigmark/score.go:394` | `usageAxis(parameters, capturedAt, virtualEvidenceConfirmed(labels, parameters))` |
| `backend/cmd/sigmark/score.go:1316` | `virtualEvidenceConfirmed` —— 四组通道汇总成 `virtualized` |
| `backend/cmd/sigmark/score.go:1560` | `usageAxis` 签名（第三参 `virtualized`） |
| `backend/cmd/sigmark/score.go:1641` | `bootCount <= 2 && !virtualized` —— R2 压制条件 |
| `backend/cmd/sigmark/score.go:573` | `scoreBandOf` + `scoreBandThresholds`（A≥85/B≥70/C≥50/D<50） |
| `backend/cmd/sigmark/hardware_facts.go:177` | `declaredSoc` —— 按 `socModel`/`boardPlatform`/`hardware`/`board` 查 SoC 注册表 |
| `backend/cmd/sigmark/hardware_facts.go:222-232` | `gpu_family` 通道 —— 渲染器与注册表 GPU 比对 |
| `app/.../collector/SafeReader.kt` `listNames` | `/sys/module` 与 `/sys/class/dmi` 的读取与 `RESTRICTED` 判定 |

---

## 8. 边界声明

1. 本文全部结论来自**雷电模拟器 9 + root** 这一种环境。真机、无 root 模拟器、其它模拟器（BlueStacks / MuMu / Genymotion / AVD）**均未验证**。
2. 本文的「能擦除」一律指**在 root 且能 `mount --bind` 的前提下**。无 root 时 CH2/CH4/CH5 **全部擦不掉**（`/proc/cpuinfo` 是 `-r--r--r--`，`/sys/class/dmi` 与 `/sys/module` 需要 mount 权限）。**这是本实验最容易被误读的一点**：结论不是「模拟器判据可被绕过」，而是「**已有 root 的模拟器**能绕过其中三条」。
3. 「洗白」在本文严格定义为「`decisive` 从 true 变 false、`DECISIVE_VIRTUAL_BUILD` cap 消失」。这不等于「报告显示 A 档」，实测洗白后是 **80/B**。
4. 本文不主张任何一台具体设备是真机或假机。所有结论都是「报告里的字段在什么条件下会变成什么」，不是对物理设备的鉴定。
5. 实验期间服务端代码有并发修改（§5.3），建议代码冻结后对 §3.3 与 §3.4 各复跑一次。
6. 未完成项集中在 §5，其中 §5.1（CH1 无对象可擦）和 §5.5（未做「只留一条」）是可以在下一轮低成本补齐的；§5.2（`glesRenderer` 可篡改性）需要额外环境。

---

## 9. 真机擦除实测（2026-11-26，字段集 28，`sigmark-score/6`）

§4.2 与 §4.3 的修复此前只有单元测试和归档回放，**没有在真实擦除现场复测过**。本节补上。

### 9.1 前提：真机没有 root

| 设备 | `ro.build.type` | `ro.debuggable` | `su` | 能 `mount --bind` 吗 |
| --- | --- | --- | --- | --- |
| Pixel 6（`35241FDF6S1P3K`） | `user` | `0` | 无 | **不能** |
| MI 8（`5371113b`） | `user` | `0` | 无 | **不能** |
| 雷电 LDPlayer 9（`127.0.0.1:5557`） | `user` | `1` | `/system/bin/su` | **能**（`su -c id` → `uid=0`） |

**所以「真机擦除实验」这个说法必须精确**：在 `user` 构建、无 root 的两台真机上，`mount --bind` 需要 `CAP_SYS_ADMIN`，**根本执行不了**。能复现擦除的只有雷电模拟器。这不削弱结论——它恰好说明 §8 第 2 条：无 root 时 CH2/CH4/CH5 擦不掉，而这正是绝大多数真实攻击者面对的门槛。

### 9.2 擦除现场：三条 bind 记录全部留下

在雷电上以 root 执行三处 `mount --bind`，全部成功（`rc=0`），且**每一处都在 `/proc/self/mountinfo` 留下一条记录**：

```
3052 20 8:18 /local/tmp/empty  /sys/class/dmi  rw,nosuid,nodev,noatime shared:8 - ext4 /dev/block/sdb2
3086 20 8:18 /local/tmp/empty  /sys/module     rw,nosuid,nodev,noatime shared:8 - ext4 /dev/block/sdb2
3120 19 8:18 /local/tmp/f/cpuinfo /proc/cpuinfo rw,nosuid,nodev,noatime shared:8 - ext4 /dev/block/sdb2
```

擦除后目标文件确实读不到了（`ls /sys/class/dmi/id` → `No such file or directory`、`head /proc/cpuinfo` 空、`ls /sys/module` 空）。

**这就是 §4.2 修复的立足点**：攻击者抹掉的是「值」，抹不掉「抹掉这个动作本身」。

### 9.3 App 身份能读到这三条记录

用 `run-as com.sigmark.app`（即 `untrusted_app` 域，与 App 真实读取路径一致）读 mountinfo：

```
run-as com.sigmark.app cat /proc/self/mountinfo | grep -cE 'dmi|/sys/module|/proc/cpuinfo'
  → 3
```

三条全部可见。App 界面「指纹安全 → 查看检查依据」直接显示：

> **注入与 Hook 线索 · 请核对**
> 观察到 **bind_proc_cpuinfo / bind_sys_module / bind_sys_dmi**。只代表本进程映射、系统分区挂载或可见应用；自定义 ROM 与调试工具也可能命中，先核对测试条件。

### 9.4 服务端判据：从 71 掉到 56

同一台雷电，**唯一变量是有没有 bind mount**，各上传一份报告：

| 报告 id | 状态 | `value` | `band` | `decisive` | 扣分项 |
| --- | --- | --- | --- | --- | --- |
| `e1d255b5` | **擦除中** | **56** | D | true | `STRUCTURAL_VIRTUAL_EVIDENCE` 35 + **`HOOK_INJECTION` 25** + `SELINUX_PERMISSIVE` 15 |
| `2e4afe91` | **已还原** | **71** | D | true | `STRUCTURAL_VIRTUAL_EVIDENCE` 35 + `SELINUX_PERMISSIVE` 15 |

差值 **15 分**。这个数字必须算清楚，因为**它不是 `HOOK_INJECTION` 的 25 分**：

| 状态 | behavior 扣分 | behavior 轴分 | declaration | usage | 总分 |
| --- | --- | --- | --- | --- | --- |
| 擦除中 | 35+25+15 = **75** | `100−75` = **25** | `score=null`，cov 0.33 | 100 | **56** |
| 已还原 | 35+15 = **50** | `100−50` = **50** | `score=null`，cov 0.33 | 100 | **71** |

轴内扣分是**全额累加**的，没有互相压制。总分差来自两件事叠加：

1. behavior 轴分从 50 掉到 25，权重 35
2. **declaration 轴被 R7 排除**（`coverage 0.33 < 0.5` 且无扣分），不参与加权，所以分母只有 `35 + 25 = 60`

复算：`(25×35 + 100×25) / 60 = 56.25 → 56`；`(50×35 + 100×25) / 60 = 70.83 → 71`。两式都对得上接口返回的整数。

**这一条最初我写成了「R2 先到先得压制了 `HOOK_INJECTION`」，那是错的**——实测轴分是 `100−扣分合计`，扣分全额生效。R2 管的是**同一证据不被两条规则重复计费**，不是「后到的规则少扣分」。发现方式：把接口返回的 `axes[].score` 和 `deductions[].points` 逐个对账，而不是拿总分之差反推。

还原后 `grep -c dmi /proc/self/mountinfo` → `0`、`head /proc/cpuinfo` → `processor : 0`、mountinfo 回到 84 行基线，`HOOK_INJECTION` 不再命中。

### 9.5 顺带确认缺口 2

报告 `e0b62826`（Pixel 6，字段集 27）带 `FIRMWARE_READ_DENIED 10`，`value=79 band=D`。这条是 §4.3 修复在**真机归档数据**上的首次回放命中——Pixel 6 的 `/sys/module` 本来就是 `Permission denied`，所以它天然就是 `RESTRICTED` 样本，不需要任何人为构造。

### 9.6 这一节仍然没有证明什么

1. **没有证明真机可被擦除**。恰恰相反：两台真机都擦不了（§9.1）。结论只到「有 root 的模拟器能擦，但擦了会被抓」。
2. **没有证明 `mount --bind` 是唯一手法**。`chmod 000`、SELinux 域隔离、内核模块 hook 都能造成同样的「读不到」，而其中 `chmod` 不会在 mountinfo 留痕。`HOOK_INJECTION` 抓的是**覆盖类**手法，不是全部手法——这一点 §4.2 的「残余风险」已经写明，本节没有改变它。
3. **样本只有一台模拟器一次擦除**。不是分布，是存在性证明：这条路**会被抓到**，不是「总能被抓到」。
