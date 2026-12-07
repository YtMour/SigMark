package com.sigmark.app.collector

import java.io.File
import java.io.FileInputStream

/**
 * SELinux 策略里的厂商指纹。
 *
 * ## 为什么这条通道值得做
 *
 * 内核那三条通道（`/proc/cpuinfo`、`cpu_capacity`、`/proc/meminfo`）已经被证明可以在
 * libc 层按 uid 投影掉。SELinux 策略不一样：它是**编译进 vendor 分区的策略产物**，
 * 里面的类型名同时存在于 `precompiled_sepolicy` 和内核的 `selinuxfs` 里，
 * 改一处就加载失败、`init` 直接起不来。也就是说，这条通道的防护成本在对方那边。
 *
 * 实测（Pixel 6，伪装 OnePlus 10 Pro）：`/vendor/etc/selinux/vendor_hwservice_contexts`
 * 只有 2.2 KB，却有 5 处 `samsung_slsi` / `Exynos` 标识。
 *
 * ## 只做 T1
 *
 * 三个小文本文件，合计约 17 KB：
 *
 * - `vendor_hwservice_contexts`（2.2 KB）
 * - `vndservice_contexts`（2.0 KB）
 * - `vendor_property_contexts`（12.8 KB）
 *
 * 更大的 `vendor_file_contexts`(60 KB) / `vendor_sepolicy.cil`(600 KB) /
 * `precompiled_sepolicy`(982 KB) 留作 T1 沉默时的补充，本轮不做——
 * 一上来读 1.6 MB 会给低内存设备制造一个我们自己的故障。
 *
 * ## 词典里的那条硬约束
 *
 * **`mali` 不能用来指认 Exynos。** Mali 是 ARM 的 GPU，三星 Exynos 和 MediaTek 都在用。
 * 拿它指认，会让所有 MediaTek 设备被误判成三星——这和仓库里 `sm8550` 误用 `mt6985`
 * 三件套那次是同一类错，只是换了一层。所以 `mali` 照常上报计数，但**不参与指认**，
 * 判定层把它当歧义项。
 */
internal object SelinuxVendorEvidence {

    /**
     * T1 五个文件。顺序即读取顺序，也即证据顺序。
     *
     * ## 为什么是五个而不是三个（2026-12-07 实测补上后两个）
     *
     * `/vendor/etc/selinux/` 在真机上有 15 个文件，SELinux 标签**全都是
     * `vendor_configs_file`**。SELinux 按标签判访问，所以标签相同的文件
     * 可达性也相同——既然原来那三个读得到，这一批就读得到。
     * 已用 `adb shell run-as com.sigmark.app cat <path>`（应用域，不是 root）
     * 逐个复核过，不是从权限位推的。
     *
     * 加进来的是**同一命名空间里更靠上游**的两个：
     *  - `vendor_file_contexts`：路径 → 类型的映射，厂商类型名最完整的来源；
     *  - `vendor_seapp_contexts`：seapp 的 seinfo 与类型名。
     *
     * ### 实测的收益与代价（OnePlus NE2213，Android 14）
     *
     * | 文件集 | 读入字节 | token 命中 |
     * | --- | --- | --- |
     * | 原有 3 个 | 16,956 | 26 |
     * | 加这 2 个 | 80,604 | 50 |
     *
     * 命中翻倍，字节 4.75 倍。**密度在降**（1.53 → 0.63 命中/KB），
     * 但绝对值才是归属下限要用的量，所以值得。
     *
     * ### `vendor_sepolicy.cil` 为什么不在这批里
     *
     * 它命中最多（105），但 **599 KB**，是单文件上限（64 KB）的 9 倍多。
     * 为它把上限抬到 600 KB，等于让一次采集读 600 KB ——原设计里那句
     * 「一上来读 1.6 MB 会给低内存设备制造一个我们自己的故障」同样适用于它。
     * **命中密度只有 0.21/KB**，是这五分之一。等有真机证明需要再看。
     */
    internal val tierOneFiles = listOf(
        "/vendor/etc/selinux/vendor_hwservice_contexts",
        "/vendor/etc/selinux/vndservice_contexts",
        "/vendor/etc/selinux/vendor_property_contexts",
        "/vendor/etc/selinux/vendor_file_contexts",
        "/vendor/etc/selinux/vendor_seapp_contexts",
    )

    /**
     * 固定词表，顺序即线上顺序。
     *
     * 顺序写死不是洁癖：两次采集如果词序不同，报告里的字符串就不等，
     * 比对时会被读成「这次变了」。所有计数都上报（含 0），
     * 因为「扫过且没有」与「没扫」必须能分开——后者由上层的 status 承担。
     *
     * `slsi` 是 `samsung_slsi` 的子串，两个词都会命中，这是刻意的：
     * 只报 `slsi` 会丢掉 `samsung_slsi` 这个更完整的证据形态。
     */
    internal val tokens = listOf(
        "exynos", "slsi", "gs101", "tensor",   // 三星 / Google（Tensor 由三星代工，策略里留的是三星类型名）
        "qti", "adreno", "msm", "kalama",      // 高通
        "mtk", "mt6",                          // 联发科
        "kirin",                               // 华为
        "mali",                                // 歧义：ARM GPU，三星与联发科都用 —— 只上报，不指认
    )

    /** 单文件读取上限。T1 全量约 17 KB，64 KB 是给「OEM 把三个文件合并成一个大文件」留的余量。 */
    internal const val perFileByteCap = 64 * 1024

    /**
     * 整条通道的时间预算：1.5 秒（设计文档 §7 给的数）。
     *
     * ## 为什么必须有截止时间
     *
     * 这几个文件都在 vendor 分区，正常是 120–140 ms 量级。但「正常」不是保证：
     * 挂载点在慢介质上、文件被换成 FIFO、或某个 OEM 把它做成了需要解压的入口，
     * 都足以让一次 `read()` 长时间不返回。
     *
     * 而没有截止时间的后果**不是这条通道失效**，是**整次采集卡住**——
     * 用户看到的是「一直转圈然后什么都没采到」，我们丢掉的是全部分类。
     * 一条可选增强不该有这种失败模式。
     *
     * 预算按**通道**而不是按文件算：三个文件各 500 ms 和总共 500 ms 是两种语义，
     * 前者在最坏情况下会花三倍时间。这里取总量。
     */
    internal const val channelBudgetMillis = 1_500L

    /** 单文件软上限：用完就放弃这一个，继续下一个。比整条预算更细，避免一个坏文件吃掉全部额度。 */
    internal const val perFileBudgetMillis = 500L

    internal data class Reading(val files: Int, val bytes: Int, val counts: Map<String, Int>)

    /**
     * 编成线上格式：`tier=t1;files=3;bytes=16959;exynos=12;slsi=11;...`
     *
     * 纯函数，不碰文件系统，所以单测能直接钉住形状——这条值一旦和 Go 侧正则对不上，
     * 整份报告会在上传时被 400 拒掉，而那种错只在真机出现一次。
     */
    internal fun format(reading: Reading): String = buildString {
        append("tier=t1")
        append(";files=").append(reading.files)
        append(";bytes=").append(reading.bytes)
        for (token in tokens) {
            append(';').append(token).append('=').append(reading.counts[token] ?: 0)
        }
    }

    /**
     * 大小写不敏感的计数。
     *
     * 不用 `\b`：`vendor.sys.exynos.slog.` 里 `.` 不是词边界，用正则容易漏。
     * 也不用正则：17 KB 上逐 token `indexOf` 的朴素扫描，比编译十几个 pattern 更省。
     */
    internal fun count(haystack: String, token: String): Int {
        var index = haystack.indexOf(token, 0, ignoreCase = true)
        var count = 0
        while (index >= 0) {
            count++
            index = haystack.indexOf(token, index + 1, ignoreCase = true)
        }
        return count
    }

    /**
     * 读 T1 并计数。一个文件都读不到时返回 null——那是「这条通道没有数据」，
     * 不是「策略干净」。把它当成干净，就是仓库里反复修过的那个缺陷形状：
     * **沉默 ≠ 通过**。
     */
    internal fun read(): String? {
        // 整条通道的截止时间。过了它就停止读后续文件，用已经拿到的部分出结论——
        // 「两个文件的证据」比「一次卡死的采集」有用得多。
        val deadline = android.os.SystemClock.elapsedRealtime() + channelBudgetMillis
        var files = 0
        var bytes = 0
        val counts = LinkedHashMap<String, Int>()
        var problem: String? = null
        for (path in tierOneFiles) {
            if (android.os.SystemClock.elapsedRealtime() >= deadline) {
                if (problem == null) problem = "budget_exceeded"
                break
            }
            val text = runCatching { readBounded(File(path), deadline) }.getOrElse { error ->
                // 记下第一个失败原因，不中断：另外两个文件可能读得到，
                // 而「三个里读到两个」比「什么都不报」有用得多。
                if (problem == null) problem = error.javaClass.simpleName
                null
            } ?: continue
            files++
            bytes += text.length
            for (token in tokens) {
                val hit = count(text, token)
                if (hit > 0) counts[token] = (counts[token] ?: 0) + hit
            }
        }
        if (files == 0) return null
        // 读到的字节数上报，是为了让「读了三个文件但都没命中」与「一个都没读到」
        // 在报告里长成两个样子。少了它，沉默和缺失分不开。
        return format(Reading(files, bytes, counts))
    }

    /**
     * 有上限的读法：一次读进 64 KB 以内的字符串。
     *
     * 不用 `readText()` 无上限地读——那几个大文件动辄几百 KB 到 1 MB，
     * 低内存设备上会 OOM，而且 OOM 的表现是整次采集失败，
     * 比一条通道读不到严重得多。
     */
    private fun readBounded(file: File, channelDeadline: Long): String {
        val deadline = minOf(channelDeadline, android.os.SystemClock.elapsedRealtime() + perFileBudgetMillis)
        FileInputStream(file).use { stream ->
            val buffer = ByteArray(perFileByteCap)
            var filled = 0
            while (filled < buffer.size) {
                // 每个文件自己的 500 ms 上限，再与整条预算取更早的那个。
                // 两个都要：只按文件算会让三个慢文件花掉 1.5 秒各一份；
                // 只按通道算会让第一个坏文件吃掉全部额度。
                if (android.os.SystemClock.elapsedRealtime() >= deadline) break
                val read = stream.read(buffer, filled, buffer.size - filled)
                if (read <= 0) break
                filled += read
            }
            // 这些文件是 ASCII（UTF-8 子集），按 ISO-8859-1 解码不会抛异常，
            // 也能让「字节数」与「字符数」一对一，避免多字节字符把 bytes 算歪。
            return String(buffer, 0, filled, Charsets.ISO_8859_1)
        }
    }

    internal enum class State { ABSENT, UNREADABLE, PARSED }

    /** 本机读到的形状：只为页面展示服务，判定归服务端。 */
    internal data class Summary(
        val state: State,
        val files: Int = 0,
        val bytes: Int = 0,
        /** 按计数降序、只保留命中项（计数为 0 的词不展示：页面上列一堆 0 没有信息量）。 */
        val tokens: List<Pair<String, Int>> = emptyList(),
    )

    /**
     * 解析本机那条值给页面用。
     *
     * **这里不做「是不是外来策略」的判断。** 判断需要声明 SoC 与家族对照表，
     * 那是服务端的职责；在客户端再实现一遍会立刻出现「本机说没问题、服务端说有问题」
     * 这类最难解释的分歧。页面只回答「读了什么、出现了哪些词」，结论留给服务端。
     */
    internal fun evaluate(raw: String?): Summary {
        if (raw.isNullOrBlank()) return Summary(State.ABSENT)
        var files = 0
        var bytes = 0
        val counts = LinkedHashMap<String, Int>()
        for (cell in raw.split(';')) {
            val trimmed = cell.trim()
            if (trimmed.isEmpty()) continue
            val key = trimmed.substringBefore('=')
            val value = trimmed.substringAfter('=', "")
            when (key) {
                "tier" -> if (value.isEmpty()) return Summary(State.UNREADABLE)
                "files" -> files = value.toIntOrNull()?.takeIf { it >= 0 } ?: return Summary(State.UNREADABLE)
                "bytes" -> bytes = value.toIntOrNull()?.takeIf { it >= 0 } ?: return Summary(State.UNREADABLE)
                else -> {
                    val n = value.toIntOrNull()?.takeIf { it >= 0 } ?: return Summary(State.UNREADABLE)
                    counts[key] = (counts[key] ?: 0) + n
                }
            }
        }
        // files=0 表示一个文件都没读到：这是「没核对过」，不能画成「策略干净」。
        if (files == 0) return Summary(State.UNREADABLE)
        val hits = tokens.mapNotNull { token -> counts[token]?.takeIf { it > 0 }?.let { token to it } }
            .sortedWith(compareByDescending<Pair<String, Int>> { it.second }.thenBy { it.first })
        return Summary(State.PARSED, files, bytes, hits)
    }
}
