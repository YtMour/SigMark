# 内核文件身份（kernel provenance）

`environment.kernelProvenance` 这条证据的单一出处：它验什么、线上格式、两端的判定规则、
降级语义，以及「还没做的」一节。双端代码注释都指到这里——
[KernelProvenance.kt](../app/src/main/java/com/sigmark/app/collector/KernelProvenance.kt)（采集与本机判定）
与 [kernel_provenance.go](../backend/cmd/sigmark/kernel_provenance.go)（解析、降级、冲突轴）。

> 这份文档 2026-12-15 才落盘：两端代码从 2026-12-03 起就写着「见 docs/KERNEL-PROVENANCE.md」，
> 但文件一直没提交（`git log --all` 查无此路径）。文档欠着的时候，「还没做的理由」
> 只存在于代码注释里，注释又被当作「文档会讲的」——欠账滚了两轮。补在这里。

## 一句话

**内容可以编，身份不好编。** 红方在 bionic 的 `open()` 处按 uid 拦截，应用进程读到的
`/proc/cpuinfo`、`cpu_capacity`、`/proc/meminfo` 可以是编造的，而 `adb shell`（uid 2000）
照样读真值——2026-12-03 被实测推翻。拦截只编了**内容**，没编「这个字节属于哪个内核对象」：
一次读文件还产出 `fstat(fd)` 与 `stat(path)` 的元数据，memfd 冒充 procfs 时它们立刻对不上。

## 探针与线上格式

5 个探针，顺序即证据顺序（报告可复现）：

| 探针 | 参照目录 |
| --- | --- |
| `/proc/cpuinfo` | `/proc/self` |
| `/sys/devices/system/cpu/cpu0/cpu_capacity` | `/sys/devices/system/cpu` |
| `/sys/devices/system/cpu/cpu4/cpu_capacity` | 同上 |
| `/sys/devices/system/cpu/cpu7/cpu_capacity` | 同上 |
| `/proc/meminfo` | `/proc/self` |

每组 8 个字段，`;` 分隔、`|` 分组、十六进制无前缀小写，总长上限 1024：

```
path|fddev|fdino|size|blocks|statdev|statino|fsdev
```

- `fd*` / `size` / `blocks` 来自 `fstat(fd)`——真正被打开的那个对象；
- `stat*` 来自 `stat(path)`——路径侧对同一对象的另一份陈述；
- `fsdev` 来自参照目录的 `st_dev`——锚，「这个对象是否真在它声称的文件系统上」。
  锚参照目录而不是写死 procfs=13：写死数字会在内核换编号时把诚实设备判红，
  而红方只要跟着改数字就能过。

单个探针失败就跳过、不编占位值；一个都没取到才整体为 null（那是「探针坏了」，
不是「设备干净」）。半份身份证据比没有更糟：任何一组写坏，整体判 UNPARSEABLE——
红方写坏一组就不能让剩下的被当成核对过。

## 判定规则（两端同一套，顺序也一样）

1. `fd_stat_disagree`——fd 侧与路径侧不是同一个对象。只拦 `open()` 的投影在这里必死：
   `stat(path)` 仍报 procfs 的 ino，`fstat(fd)` 报 memfd 的。
2. `foreign_filesystem`——`fddev != fsdev`。memfd 落在 tmpfs 上，dev 与 procfs/sysfs 都不同。
3. `allocated_blocks`——`blocks != 0`。procfs/sysfs 不占数据块，memfd 占。
4. `proc_size`——**只对 `/proc/` 生效**，`size != 0`。procfs 动态生成、内核口径 `st_size`
   恒为 0；sysfs 不是（通常 4096），套到 sysfs 上会把每台诚实设备都判红。

basis 是**给排查用的具体原因**，不是分类标签：读报告的人需要知道是「fd 指向别处」
还是「size 不对」，两者指向红方不同的遗漏点。

对应关系：Kotlin `KernelProvenance.problem()` ↔ Go `kernelProbe.verdict()`，
逐条同序；线上格式由 JVM 单测钉住（`format`/`parse` 纯函数），格式与 Go 正则对不上
会在真机上传时 400 一次——那种错只出现一次，所以提前钉住。

## 降级语义：未读，不是矛盾

`kernelProvenanceDependents` 决定哪些参数跟着被投影的伪文件一起降级：

| 伪文件 | 依赖参数 |
| --- | --- |
| `/proc/cpuinfo` | `cpu.cpuInfo`、`cpu.cpuParts` |
| `/proc/meminfo` | `memory.kernelMemTotal`、`memory.cmaTotal` |
| `…/cpuN/cpu_capacity` | `cpu.cpuCapacity` |

**为什么是降级而不是判矛盾**：内容不可信 ≠ 内容与声明矛盾。这台机器到底是不是它声明的
SoC，此时**已经不知道了**——能回答的文件被换掉了。诚实的说法是「这条通道读不到」
（`UNAVAILABLE` / `INVALID_VALUE`，note 写明是哪个 basis），而不是「读到了一个不一样的值」——
后者会凭空造出一条不一致，把「红方藏住了」说成「红方露馅了」，方向正好相反。
真正的露馅由 `kernel_projection` 通道单独承担。

`Present` 与 `Parsed` 分开：旧报告 `Present=false`（不问也不算缺口）；
带了垃圾 `Present=true/Parsed=false`（记 unparseable，不能当成通过）。
字段在但没值也算 Present——否则「探针坏了」会被读成「旧报告」。

## 本机判定

采集当场也判一遍（`evaluate`：ABSENT / UNPARSEABLE / VERIFIED / PROJECTED，
`firstProblem` 给原因码）：服务端结论要等上传之后才有，而**采集当场**就该知道这次读数
可不可信。安全面板写着「实测硬件与声明未发现冲突」而读数其实是被投影的，那种误读
发生在用户摘机之前。两端规则不一致会出现「本机说没问题、服务端说有问题」——
最难解释的分歧。

## 为什么没有 readlink("/proc/self/fd/N")

拿不到 fd 的整数编号：`FileDescriptor.getInt$()` 在 Android 9+ 的隐藏接口名单里，
反射大概率直接抛。为了「更好看的证据」去依赖隐藏接口，等于让这条通道在下次系统升级时
**静默失效**——而静默失效的检测比没有检测更糟，它有「核对过了」的样子。
代价是少了最直观的那条字符串证据，换来的是它在每台机器、每个系统版本上都会真的跑起来。

## 边界

这仍然是**经过 libc** 的检查。红方要掩盖它，必须在 `open()` 之外再拦 `fstat` 与 `stat`
（Go 侧注释里还列了 readlink——那是「如果做了会露什么」的清单，不是当前实现），
并让两者互相对得上、都落在参照目录的 dev 上：成本从 1 个 hook 抬到 3 个自洽的 hook，
任何一处漏了都是硬证据。`stat` 是 Android 全局最热的符号之一，全局拦截的副作用
远比拦三个 `/proc` 路径大。

## 还没做的

**NDK native 探针：直接发系统调用，不经过 libc。** 这是唯一能把上面那层边界也抹掉的
做法——红方装进 libc 的东西就管不到它。没做的理由，按重要性排：

1. **收益要等对手先到。** libc 层已经把掩盖成本抬到 3 个自洽的 hook；实测库里还没有
   一次「fstat 级 hook」的真实对抗。在 L4 擦除实验或红蓝攻坚拿出第一个这种 hook 之前，
   native 探针防的是一台还不存在的机器。
2. **工具链与 ABI 面。** 要加 NDK/CMake 构建、一个 `.cpp` 探针、它自己的格式化与
   错误路径；`syscall()` 直接调用还分架构（arm64 / x86_64 模拟器），每条都是一个
   可静默失效的新面。
3. **静默失效必须有检测。** native 探针失败要报成缺口（和 `probeAll` 的 null 同语义），
   不能报成「核对过了」。这本身是一层新契约，要跟着双端测试一起钉。

**做的触发条件**（满足任一条再动手）：L4 擦除实验做出 fstat/stat 级 hook；
或双向攻坚循环里出现第一个 libc 级掩盖战例；或 native 探针的架构面被模拟器实验室
（[EMULATOR-LAB](EMULATOR-LAB.md)）的常规矩阵覆盖掉。
