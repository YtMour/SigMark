# 内核通道的文件身份（字段集 32）

> **一句话**：内容可以编，文件的身份编不了——除非红方连 `fstat`、`stat` 一起拦，并让两者自洽。

本文写蓝方（SigMark）对「libc 投影」这条红方新路径的回应。红方那边的能力描述见
[`已勘误结论清单.md`](已勘误结论清单.md) §1、§2 与 [`red-team-roadmap.md`](red-team-roadmap.md) §二。

---

## 一、为什么原来的三条通道全部失效

2026-12-03 之前，蓝方把下面三条当成「红方碰不到的内核层」：

| 通道 | 载体 | 当时的判断 |
| --- | --- | --- |
| `cpu.cpuParts` | `/proc/cpuinfo` 的 `CPU part` | 内核生成，`setprop` 改不了 |
| `cpu.cpuCapacity` | `/sys/devices/system/cpu/cpu{N}/cpu_capacity` | 内核按拓扑写，用户空间碰不到 |
| `memory.cmaTotal` | `/proc/meminfo` 的 `CmaTotal` | 设备树决定，启动时预留 |

自定义 ROM 在 bionic 的 `open()` 里按 uid 拦截，就把这三条一起打掉了：
应用进程（uid ≥ 10000）读到编造的内容，`adb shell`（uid 2000）照样读到真值。
蓝方原有的比对全部是**内容比对**——内容被编圆了，比对就全绿。

## 二、但拦截只编了内容

一次读文件不止产出字节，还产出这个字节属于哪个内核对象。这一层红方没碰，因为
`open()` 的 hook 不改变下面任何一个值：

| 证据 | 真实 procfs / sysfs | memfd 冒充 |
| --- | --- | --- |
| `fstat(fd).st_dev` | procfs 是 13、sysfs 是 14（同一文件系统内一致） | tmpfs 的 dev |
| `fstat(fd).st_ino` vs `stat(path).st_ino` | 同一个数 | 两个不同的数 |
| `fstat(fd).st_size` | procfs **恒为 0**（动态生成） | 内容长度，非零 |
| `fstat(fd).st_blocks` | 0 | 非零（占页） |

字段集 32 的 `environment.kernelProvenance` 记的就是这四个数，外加同文件系统参照目录的 dev。

## 三、真机抓到的那一条

不是构造样本，是 2026-12-03 在 OnePlus NE2213（装了 libc 投影的 ROM）上抓到的：

```
/proc/cpuinfo|1|8b9|768|8|13|f00000a1|13
/sys/devices/system/cpu/cpu0/cpu_capacity|1|8ba|4|8|14|7c85|14
/sys/devices/system/cpu/cpu4/cpu_capacity|1|8bb|4|8|14|7c89|14
/sys/devices/system/cpu/cpu7/cpu_capacity|1|8bc|5|8|14|7c8c|14
/proc/meminfo|1|8bd|50a|8|13|f00000a5|13
```

逐列读（`path|fddev|fdino|size|blocks|statdev|statino|fsdev`）：

- `fddev=1`：fd 落在 tmpfs 上，而 `statdev=13/14` 仍是 procfs/sysfs；
- `size=768/50a`：procfs 有内容长度，而真机是 0；
- `blocks=8`：占了数据块，真机是 0；
- `fdino=8b9…8bd`：五条**连续**的 inode —— 真实 procfs 的 inode 是 4026532001 这种量级，不会连号。

同一份报告里 `cpu.cpuParts` 报 `0d46×4 / 0xd47×3 / 0xd48×1`、`cpuCapacity` 报 `256/640/1024`，
与它声明的 SoC **完全自洽**；而 `adb shell cat /proc/cpuinfo` 给的是 `0xd05`。
内容编得很到位，身份一处没编。

同一条报告上的判定结果：

| 项 | 值 |
| --- | --- |
| `fieldSetVersion` | 32 |
| `band` | **D**（高度可疑） |
| cap | **`DECISIVE_KERNEL_PROJECTION`** |
| 扣分 | `HARDWARE_CHANNEL_CONFLICT` 30 分，明细里点名 `kernel_projection` |

在字段集 31 时，同一台机器的同一份采集是 **B**：30 分照扣，但压不到 D，
因为当时只有 `ram_dispersion` 在喊，而「RAM 口径不一致」有正常的解释（框架 vs 内核）。
现在多了一条只有一种解释的证据。

## 四、判定规则

服务端 `kernel_provenance.go` 对每组探针依次判五条，任一条不过即判投影：

| 判定 | 条件 | 为什么这条不可辩 |
| --- | --- | --- |
| `fd_stat_disagree` | `fdstat.dev/ino ≠ stat(path).dev/ino` | 同一个路径打开出来的 fd，和路径本身必须是同一个对象 |
| `foreign_filesystem` | `fddev ≠ 同文件系统参照目录的 dev` | 参照目录是 `/proc/self` 或 `/sys/devices/system/cpu`，红方要绕过就得连它们一起编 |
| `allocated_blocks` | `fdblocks ≠ 0` | procfs 与 sysfs 都不占数据块 |
| `proc_size` | procfs 且 `size ≠ 0` | procfs 是动态生成的，内核口径的 size 恒为 0 |
| `fd_link` *(未实现)* | `readlink(/proc/self/fd/N) ≠ path` | 见第六节：拿不到 fd 编号 |

**dev 不写死数字**：判定只说「与同文件系统的参照目录一致」，不预设 procfs 必须是 13。
写死数字有两个坏处——内核改了编号就把诚实设备判红，而红方只要跟着换数字就能过。

### 被投影之后，那三条通道怎么处理

不是判成「矛盾」，是**降级成未读**。

理由：内容不可信 ≠ 内容与声明矛盾。这台机器到底是不是它声明的 SoC，蓝方**已经不知道了**，
因为唯一能回答的文件被换掉了。诚实的说法是「这条通道读不到」；说成「读到一个不一样的值」
会把「红方藏住了」讲成「红方露馅了」，方向正好相反。

真正的露馅由 `kernel_projection` 那条通道单独承担：它证明的不是「设备不对」，
而是「采集时内核没有回答，回答的是别的东西」。

## 五、线上格式

字段：`environment.kernelProvenance`，字段集 32 起进白名单，上限 1024 字符。

```
path|fddev|fdino|size|blocks|statdev|statino|fsdev
```

- 组之间用 `;`，最多 8 组；数字是小写十六进制、无前缀；
- 协议层用 `kernelProvenanceWire` 正则钉死形状，**不合法直接 400**。

为什么在协议层就把形状钉死：这条值的用途是「证明这不是内核给的」。形状松一点，
一份写坏的证据就能进库，然后在判定阶段被当成「解析不了」——于是「红方投影」和
「我们自己序列化坏了」在库里永远分不开。

### 四种状态必须能分开

| 情况 | `Present` / `Parsed` | 判定 |
| --- | --- | --- |
| 旧报告没这个字段 | false / false | 不追加任何通道（不替历史编一次检测） |
| 字段在但没拿到值 | true / false | `unparseable:` 缺口，绝不能算通过 |
| 拿到但不合法 | true / false | 同上 |
| 拿到且有探针不一致 | true / true | `kernel_projection` 冲突 + 决定性压档 |

## 六、还没做的

1. **`readlink("/proc/self/fd/N")`**。这条是最直观的证据（`/memfd:xxx (deleted)`），
   但拿 fd 的整数编号要 `FileDescriptor.getInt$()`，它在 Android 9+ 的隐藏接口名单里，
   反射大概率直接抛。为一个更好看的证据去依赖隐藏接口，等于让这条通道在下次系统升级时
   静默失效——而静默失效的检测比没有检测更糟，它有「核对过了」的样子。
2. **raw syscall 探针**。现在这条通道仍然经过 libc：红方要掩盖它，需要在 `open()` 之外
   再拦 `fstat` 和 `stat`，并让两者自洽。这不是不可能，只是成本从 1 个 hook 抬到 3 个。
   彻底绕开要靠直接发系统调用（`syscall(SYS_openat)`），需要 NDK 加一个 native 探针——
   NDK 已装（28.2），本轮没做。
3. **诚实设备的样本**。目前这条通道只在**一台装了投影的机器**上抓到过真东西；
   诚实设备一侧只有单元测试（`TestScoreHonestProvenanceAddsNoCap` 钉住「通过时不改变分数与档位」）。
   需要在未改装的真机上采一份，确认五个探针全部 `ok`。

## 七、这条通道不回答什么

- 它不证明「设备是它声称的那台」。投影被抓到，只说明**这次采集的内核读数不可信**；
  设备真实身份仍然只能靠 TEE 与别的一致性证据。
- 它不替代 TEE。两者正交：TEE 回答「芯片签了什么」，这条回答「读数是谁给的」。
- 它不追究动机。厂商测试机、内测固件也可能出现身份不一致的读法；
  判定只说事实，结论留给读报告的人。

### 一个可能的误报来源

如果有 OEM 把 `/proc/cpuinfo` 之类的伪文件用 **bind mount 挂成真实普通文件**
（而不是内核动态生成），那台机器也会被判成投影——因为 `size` 非零、`blocks` 非零。
这不是我们的判据错，是那台机器确实没让应用读到内核口径的值；
但如果它出现在批量库存设备上，要先确认是不是某个 OEM 的系统行为，
再决定要不要为它放宽判据。**放宽的唯一可接受形式是新增一条具名通道，
而不是把 `proc_size` / `allocated_blocks` 这两条整体删掉。**
