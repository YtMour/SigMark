package com.sigmark.app.collector

import android.system.Os
import android.system.OsConstants

/**
 * 内核伪文件的「身份」：内容之外的第二层证据。
 *
 * ## 为什么需要它
 *
 * 蓝方原来把 `/proc/cpuinfo`、`cpu_capacity`、`/proc/meminfo` 当成「红方碰不到的内核层」。
 * 2026-12-03 这个判断被推翻了：自定义 ROM 在 bionic 的 `open()` 处按 uid 拦截，
 * 应用进程就会读到编造的内容，而 `adb shell`（uid 2000）照样读到真值。
 *
 * 也就是说，**内容是可以编的**。继续比内容，红方只需要编得更像。
 *
 * ## 但拦截只编了内容
 *
 * 一次读文件不止产出字节，还产出这个字节属于哪个内核对象。这一项记四个数：
 *
 *   - `fstat(fd)` 的 dev / ino / size / blocks —— 真正被打开的那个对象
 *   - `stat(path)` 的 dev / ino —— 路径侧对同一对象的另一份陈述
 *   - 同文件系统参照目录的 dev —— 这个对象是否真在它声称的文件系统上
 *
 * 用 memfd 冒充 `/proc/cpuinfo`，内容可以一模一样，但上面三组立刻对不上：
 * memfd 的 dev 是 tmpfs、size 是内容长度（procfs 恒为 0）、blocks 非零，
 * 而 `stat("/proc/cpuinfo")` 仍然返回 procfs 的 ino。
 *
 * ## 为什么没有 readlink("/proc/self/fd/N")
 *
 * 因为拿不到 fd 的整数编号：`FileDescriptor.getInt$()` 在 Android 9+ 的隐藏接口名单里，
 * 反射大概率直接抛。为了一个「更好看的证据」去依赖隐藏接口，等于让这条通道在下次
 * 系统升级时静默失效——而静默失效的检测比没有检测更糟，它有「核对过了」的样子。
 *
 * 于是只用公开 API。代价是少了最直观的那条字符串证据，换来的是：这条路在每台机器、
 * 每个系统版本上都会真的跑起来。
 *
 * ## 边界（必须写在代码旁边）
 *
 * 这仍然是**经过 libc** 的检查。红方要掩盖它，必须在 `open()` 之外再拦 `fstat` 和 `stat`，
 * 并让两者互相对得上、且都落在参照目录的 dev 上——成本从 1 个 hook 抬到 3 个自洽的 hook，
 * 任何一处漏了都会留下硬证据。彻底绕开这一层要靠直接发系统调用，那需要 NDK 加一个
 * native 探针，本轮没做（见 docs/KERNEL-PROVENANCE.md）。
 */
internal object KernelProvenance {

    /**
     * 一个探针 = 一个要被核对身份的文件，加上它所在文件系统的参照目录。
     *
     * 参照目录是判定的锚：只说「这个 fd 与同一文件系统的某个真实目录共享 dev」，
     * 不预设 procfs 必须是 13。预设具体数字会在内核换了编号时把诚实设备判红，
     * 而红方只要跟着改数字就能过。
     */
    internal data class Probe(val path: String, val reference: String)

    /** 线上顺序即证据顺序：报告可复现，两次采集不会因为顺序不同而看起来不一致。 */
    internal val probes = listOf(
        Probe("/proc/cpuinfo", "/proc/self"),
        Probe("/sys/devices/system/cpu/cpu0/cpu_capacity", "/sys/devices/system/cpu"),
        Probe("/sys/devices/system/cpu/cpu4/cpu_capacity", "/sys/devices/system/cpu"),
        Probe("/sys/devices/system/cpu/cpu7/cpu_capacity", "/sys/devices/system/cpu"),
        Probe("/proc/meminfo", "/proc/self"),
    )

    internal data class Sample(
        val path: String,
        val fdDev: Long, val fdIno: Long, val size: Long, val blocks: Long,
        val statDev: Long, val statIno: Long, val fsDev: Long,
    )

    /**
     * 编成线上格式：`path|fddev|fdino|size|blocks|statdev|statino|fsdev`，组间用 `;`。
     *
     * 纯函数、不碰 Android API，所以 JVM 单测能直接钉住它的形状——
     * 这条值一旦和 Go 侧的正则对不上，整份报告会在上传时被 400 拒掉，
     * 而那种错只会在真机上出现一次。
     */
    internal fun format(samples: List<Sample>): String = samples.joinToString(";") { sample ->
        listOf(
            sample.path, hex(sample.fdDev), hex(sample.fdIno), hex(sample.size), hex(sample.blocks),
            hex(sample.statDev), hex(sample.statIno), hex(sample.fsDev),
        ).joinToString("|")
    }

    /** 十六进制、无前缀、小写：与 Go 侧 `strconv.ParseUint(cell, 16, 64)` 对齐。 */
    internal fun hex(value: Long): String = java.lang.Long.toHexString(value)

    /**
     * 逐个探针取身份。返回 null 表示一个都没取到——那是「探针坏了」，不是「设备干净」。
     *
     * 单个探针失败就跳过它，不编占位值：占位值会让「文件不存在」和「身份对不上」
     * 在读报告时变成同一个形状。被跳过的探针，对应的读数在别的采集里也会跟着缺，
     * 所以不会留下「看起来核对过」的假象。
     */
    internal fun probeAll(): String? {
        val referenceDevs = HashMap<String, Long>()
        val samples = ArrayList<Sample>(probes.size)
        for (probe in probes) {
            val sample = runCatching {
                val fsDev = referenceDevs.getOrPut(probe.reference) { Os.stat(probe.reference).st_dev }
                var descriptor: java.io.FileDescriptor? = null
                try {
                    descriptor = Os.open(probe.path, OsConstants.O_RDONLY, 0)
                    val fd = Os.fstat(descriptor)
                    val path = Os.stat(probe.path)
                    Sample(probe.path, fd.st_dev, fd.st_ino, fd.st_size, fd.st_blocks,
                        path.st_dev, path.st_ino, fsDev)
                } finally {
                    descriptor?.let { runCatching { Os.close(it) } }
                }
            }.getOrNull()
            if (sample != null) samples.add(sample)
        }
        return if (samples.isEmpty()) null else format(samples)
    }
}
