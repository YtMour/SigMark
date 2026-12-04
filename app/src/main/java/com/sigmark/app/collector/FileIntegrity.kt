package com.sigmark.app.collector

import android.system.Os
import java.io.File
import java.io.FileInputStream

/**
 * stat 报的长度与实际能读到的字节数之交叉校验。
 *
 * ## 它抓的是什么
 *
 * libc 在 `open()` 处按 uid 换成投影内容时，很容易只换了**返回的字节**，
 * 忘了改 `stat()` 报的 `st_size`。于是同一个路径有两个长度：
 *
 * | 视角 | 长度 |
 * | --- | --- |
 * | `Os.stat(path).st_size` | 磁盘上那个真文件的长度 |
 * | 逐字节读出来 | 投影内容的长度 |
 *
 * 两者不等，就说明**读到的不是 stat 描述的那个对象**。这一次实测（Pixel 6）：
 *
 * ```
 * /vendor/etc/media_codecs_c2.xml                 12975 → 12927
 * /vendor/etc/media_codecs_performance_c2.xml     17238 → 17190
 * /vendor/etc/vintf/manifest.xml                   5033 → 4160
 * /vendor/etc/atrace/atrace_categories.txt         1919 →  626
 * ```
 *
 * 成本是一次 stat + 一次读，几乎为零。
 *
 * ## 三条必须写死的前提（套错一条就全体误报）
 *
 * 1. **绝不套到 procfs / sysfs**。`/proc/cpuinfo` 的 `st_size` 恒为 0
 *    而内容非零，那是**正确行为**，不是投影。把这条判据套上去，
 *    每一台诚实设备都会报红——最坏的一种误报。
 * 2. **读失败不等于长度不符**。权限被拒、文件不存在、读到一半 I/O 错误，
 *    都必须跳过并记成「没核对过」，不能算成 mismatch。否则「读不到」会被
 *    伪装成「有人动手」。
 * 3. **stat 侧必须走 libc 的 stat**。不用 `toybox stat`——它走 `statx`/`fstatat`，
 *    某些实现下拿不到投影后的值，会漏报。这里用 `Os.stat`，就是 libc 的 `stat64`。
 *
 * ## 第二条判据：路径有没有被重定向
 *
 * 除长度外还比 `st_dev`：探针所在目录与探针自身必须属于**同一个文件系统**。
 * 一个 `/vendor/etc` 下的文件如果 `st_dev` 与 `/vendor/etc` 不同，说明这个路径
 * 被指向了别处（overlay、bind mount、或 libc 重定向）。
 *
 * 这一条**对方目前没有防护**，而且是干净命中——不需要他们犯错才成立。
 */
internal object FileIntegrity {

    /**
     * 一个探针：要核对的静态文件，加上它所在目录（作为 st_dev 的参照锚）。
     *
     * 参照用**目录**而不是硬编码的 dev 数字：写死数字会在内核或分区布局变化时
     * 把诚实设备判红，而对方只要跟着换数字就能过。
     */
    internal data class Probe(val path: String, val reference: String)

    /**
     * 探针清单。刻意只取 `vendor` 分区里的**静态只读文本**：
     *
     * - 不用 `/proc`、`/sys`（理由见类注释第 1 条）；
     * - 不用会变的文件（日志、缓存、运行时状态）——它们本来就会在 stat 与 read 之间变化；
     * - 五个里有四个是实测命中过的那几条，第五个 `vendor_hwservice_contexts`
     *   与 SELinux 策略通道读的是同一个文件，两条通道可以互相对照。
     */
    internal val fileProbes = listOf(
        Probe("/vendor/etc/media_codecs_c2.xml", "/vendor/etc"),
        Probe("/vendor/etc/media_codecs_performance_c2.xml", "/vendor/etc"),
        Probe("/vendor/etc/vintf/manifest.xml", "/vendor/etc"),
        Probe("/vendor/etc/atrace/atrace_categories.txt", "/vendor/etc/atrace"),
        Probe("/vendor/etc/selinux/vendor_hwservice_contexts", "/vendor/etc/selinux"),
    )

    /**
     * inode 域参照：两个**必然属于不同文件系统**的真实路径。
     *
     * ## 为什么单列这一组
     *
     * 长度校验（判据 A）只有在对方「改了内容没改元数据」时才成立。一条更好的判据是：
     * `/vendor` 的文件，它的 `(dev, ino)` 必须落在 `/vendor` 这个文件系统的域里。
     * 如果某个 `/vendor` 路径的 `dev` 等于 `/proc` 的 `dev`，说明它被指向了 procfs
     * ——或者被换成了一个 memfd（tmpfs 的 dev）。
     *
     * 这条**不需要对方犯错**：只要路径被重定向过，dev 就一定不对。
     *
     * 两个参照点都是真实且长期存在的：`/proc/self`（procfs）与 `/vendor/etc`（vendor 分区）。
     */
    internal data class DomainRef(val procPath: String, val vendorPath: String)

    internal val domainRef = DomainRef("/proc/self", "/vendor/etc")

    internal data class DomainSample(
        val procDev: Long,
        val vendorDev: Long,
        val vendorInoDomains: List<Pair<String, Long>>,
    )

    /**
     * 取 inode 域快照。返回 null 表示两侧参照有一个取不到——那是「没核对过」，不是「干净」。
     *
     * 只上报「每个探针路径的 dev 是否等于 vendor 参照的 dev」，不把 ino 单独判定：
     * ino 的绝对值在不同文件系统之间没有可比性，有意义的是**域**（dev）。
     */
    internal fun probeDomains(): DomainSample? = runCatching {
        val procDev = Os.stat(domainRef.procPath).st_dev
        val vendorStat = Os.stat(domainRef.vendorPath)
        // 显式写 this@FileIntegrity.probes：runCatching 的 lambda 有自己的 receiver，
        // 直接写 probes 会被解析到 lambda 上（Unresolved reference）。
        val samples = fileProbes.mapNotNull { probe ->
            runCatching { probe.path to Os.stat(probe.path).st_dev }.getOrNull()
        }
        if (samples.isEmpty()) null
        else DomainSample(procDev, vendorStat.st_dev, samples)
    }.getOrNull()

    /** `procdev|vendordev|path:dev,path:dev,...` —— 与 Go 侧 domainWire 对齐。 */
    internal fun formatDomain(sample: DomainSample): String {
        // 每个 dev 都必须过 hex()：直接字符串插值会输出**十进制**（65033），
        // 而 Go 侧按十六进制解析（65033 → 0x65033 ≠ 0xfe09），于是每一组都被判成
        // 「落在别的文件系统上」——一次全体误报。真机第一次采集就踩到了。
        val hits = sample.vendorInoDomains.joinToString(",") { (path, dev) -> "$path:${hex(dev)}" }
        return "${hex(sample.procDev)}|${hex(sample.vendorDev)}|$hits"
    }

    /**
     * 本机判定。返回的是**落在 procfs 域或第三个域里的路径**。
     *
     * 三种都是问题，理由不同：
     *   - dev 等于 procDev：被指向了 procfs；
     *   - dev 等于 vendorDev：正常，这项通过；
     *   - 其他：被指向了第三个文件系统（tmpfs 上的 memfd 最常见）。
     */
    internal fun domainProblems(raw: String?): List<String> {
        if (raw.isNullOrBlank()) return emptyList()
        val parts = raw.split('|')
        if (parts.size != 3) return emptyList()
        val procDev = parts[0].toLongOrNull(16) ?: return emptyList()
        val vendorDev = parts[1].toLongOrNull(16) ?: return emptyList()
        if (parts[2].isBlank()) return emptyList()
        return parts[2].split(',').mapNotNull { entry ->
            val path = entry.substringBeforeLast(':', "")
            val dev = entry.substringAfterLast(':', "").toLongOrNull(16) ?: return@mapNotNull null
            if (path.isEmpty() || dev == vendorDev) null
            else if (dev == procDev) "$path (procfs)" else "$path"
        }
    }

    /** 单文件读取上限。这几个都是几十 KB 的文本，1 MB 是给异常巨大的编解码表留的余量。 */
    internal const val perFileByteCap = 1024 * 1024

    /**
     * 整条通道的时间预算。
     *
     * 这个判据要**读完整份文件**才能数字节，所以它比 SELinux 那条更怕慢介质：
     * 五个文件里最大的一个 60 KB 量级，正常是毫秒级；但如果挂载点在慢存储上、
     * 或文件被换成了 FIFO，一次 
ead() 可以长时间不返回。
     *
     * 与 SELinux 那条同一个理由：候选增强不该有「卡住整次采集」这种失败模式。
     */
    internal const val channelBudgetMillis = 2_000L

    /** 单文件软上限：用完就跳过这一个，继续下一个。 */
    internal const val perFileBudgetMillis = 800L

    internal data class Sample(
        val path: String,
        val dev: Long,
        val ino: Long,
        val statSize: Long,
        val readBytes: Long,
        val referenceDev: Long,
    )

    /**
     * 编成线上格式：`path|dev|ino|statsize|readbytes|refdev`，组间 `;`。
     *
     * 纯函数、不碰文件系统，所以 JVM 单测能直接钉住形状——这条值和 Go 侧正则
     * 一旦对不上，整份报告会在上传时被 400 拒掉，而那种错只在真机出现一次。
     */
    internal fun format(samples: List<Sample>): String = samples.joinToString(";") { sample ->
        listOf(
            sample.path,
            hex(sample.dev), hex(sample.ino), hex(sample.statSize),
            hex(sample.readBytes), hex(sample.referenceDev),
        ).joinToString("|")
    }

    internal fun hex(value: Long): String = java.lang.Long.toHexString(value)

    /**
     * 逐个探针取两边的数。返回 null 表示一个都没取到——那是「探针坏了」，不是「干净」。
     *
     * 单个探针失败就跳过：**读失败不是 mismatch**。把读不到算成长度不符，
     * 等于把「系统拒绝了我」说成「有人换了文件」，方向正好相反。
     */
    internal fun probeAll(): String? {
        val deadline = android.os.SystemClock.elapsedRealtime() + channelBudgetMillis
        val referenceDevs = HashMap<String, Long>()
        val samples = ArrayList<Sample>(fileProbes.size)
        for (probe in fileProbes) {
            if (android.os.SystemClock.elapsedRealtime() >= deadline) break
            val sample = runCatching {
                val file = File(probe.path)
                if (!file.exists()) return@runCatching null
                // stat 侧：libc 的 stat64，能拿到投影实现改过的那个值（如果它改了的话）。
                val stat = Os.stat(probe.path)
                val refDev = referenceDevs.getOrPut(probe.reference) { Os.stat(probe.reference).st_dev }
                // read 侧：逐字节读到 EOF，自己数，不信任 available() / length()。
                val read = countBytes(file, deadline)
                Sample(probe.path, stat.st_dev, stat.st_ino, stat.st_size, read, refDev)
            }.getOrNull()
            if (sample != null) samples.add(sample)
        }
        return if (samples.isEmpty()) null else format(samples)
    }

    /**
     * 读到 EOF，返回实际字节数。
     *
     * 不用 `File.length()`、不用 `available()`、不预先分配 `st_size` 大小的数组：
     * 这三个都会把「文件有多长」这个待验证的命题当成前提使用。
     * 数出来的才叫 read 侧的证据。
     */
    private fun countBytes(file: File, channelDeadline: Long): Long {
        val deadline = minOf(channelDeadline, android.os.SystemClock.elapsedRealtime() + perFileBudgetMillis)
        var total = 0L
        val buffer = ByteArray(8 * 1024)
        FileInputStream(file).use { stream ->
            while (total < perFileByteCap) {
                if (android.os.SystemClock.elapsedRealtime() >= deadline) break
                val read = stream.read(buffer)
                if (read <= 0) break
                total += read
            }
        }
        return total
    }

    /** 本机判定：只为页面展示服务，判定口径与 Go 侧 `fileProbe.verdict()` 逐条对应。 */
    internal enum class State { ABSENT, UNPARSEABLE, CONSISTENT, INCONSISTENT }

    internal data class Finding(val state: State, val reason: String? = null, val path: String? = null, val detail: String? = null)

    internal fun evaluate(raw: String?): Finding {
        if (raw.isNullOrBlank()) return Finding(State.ABSENT)
        val samples = parse(raw)
        if (samples.isEmpty()) return Finding(State.UNPARSEABLE)
        for (sample in samples) {
            val (bad, reason) = problem(sample)
            if (bad) {
                return Finding(
                    State.INCONSISTENT, reason, sample.path,
                    "stat 报 ${sample.statSize} 字节，实际读到 ${sample.readBytes} 字节" +
                        if (reason == "foreign_filesystem") "；st_dev=${hex(sample.dev)} 与所在目录 ${hex(sample.referenceDev)} 不同" else "",
                )
            }
        }
        return Finding(State.CONSISTENT)
    }

    /** 与 Go 侧同序同义。顺序固定，两次采集输出一致。 */
    internal fun problem(sample: Sample): Pair<Boolean, String> = when {
        // 读到的字节数与 stat 报的长度不一致：读的不是 stat 描述的那个对象。
        sample.statSize != sample.readBytes -> true to "content_size_mismatch"
        // 探针与它所在目录不在同一个文件系统：路径被指向了别处。
        sample.dev != sample.referenceDev -> true to "foreign_filesystem"
        else -> false to ""
    }

    /** 解析线上格式。任何一组字段不够或数字不是十六进制，整体判解析失败。 */
    internal fun parse(raw: String): List<Sample> {
        val out = ArrayList<Sample>()
        for (entry in raw.split(';')) {
            val group = entry.trim()
            if (group.isEmpty()) continue
            val parts = group.split('|')
            if (parts.size != 6) return emptyList()
            if (!parts[0].startsWith("/")) return emptyList()
            val numbers = parts.subList(1, 6).map { cell -> cell.toLongOrNull(16) ?: return emptyList() }
            out.add(Sample(parts[0], numbers[0], numbers[1], numbers[2], numbers[3], numbers[4]))
        }
        return out
    }
}
