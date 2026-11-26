package com.sigmark.app.collector

import android.os.Build
import android.os.SystemClock
import android.system.ErrnoException
import android.system.Os
import android.system.OsConstants
import android.system.StructPollfd
import com.sigmark.app.model.DeviceInfoItem
import com.sigmark.app.model.ReadReason
import com.sigmark.app.model.ValueStatus
import com.sigmark.app.model.normalizeValue
import java.io.ByteArrayOutputStream
import java.io.File
import java.util.concurrent.ArrayBlockingQueue
import java.util.concurrent.Callable
import java.util.concurrent.ExecutionException
import java.util.concurrent.FutureTask
import java.util.concurrent.RejectedExecutionException
import java.util.concurrent.ThreadPoolExecutor
import java.util.concurrent.TimeUnit
import java.util.concurrent.TimeoutException
import kotlinx.coroutines.CancellationException

internal data class ReadResult<T>(
    val value: T?, val status: ValueStatus, val source: String,
    val detail: String? = null, val reason: ReadReason? = null, val errno: Int? = null,
) {
    fun <R> map(transform: (T) -> R?): ReadResult<R> =
        if (value == null) ReadResult(null, status, source, detail, reason, errno)
        else SafeReader.read(source, detail) { transform(value) }
}

internal fun ReadResult<String>.item(key: String, label: String) =
    DeviceInfoItem(key, label, value, source, status, detail, reason, errno)

internal fun <T> ReadResult<T>.explainMissing(reason: ReadReason, note: String): ReadResult<T> =
    if (this.reason == ReadReason.NOT_REPORTED) copy(reason = reason, detail = note) else this

// Append an explanation without touching the status, reason or errno.
internal fun <T> ReadResult<T>.withNote(note: String): ReadResult<T> =
    copy(detail = listOfNotNull(detail, note).joinToString(" "))

// Decode a readable value; leave an unset property as NOT_REPORTED and only a
// readable but unexpected value as INVALID_VALUE.
internal fun ReadResult<String>.decodeProperty(decode: (String) -> String?, invalidNote: String): ReadResult<String> {
    val raw = value ?: return this
    val decoded = decode(raw) ?: return SafeReader.missing(source, ReadReason.INVALID_VALUE, invalidNote)
    return copy(value = decoded)
}

internal object SafeReader {
    private const val fileTimeoutMs = 400L
    private const val propertyTimeoutMs = 350L
    internal const val propertySnapshotMaxBytes = 96 * 1024
    private const val propertySnapshotTimeoutMs = 800L
    // Fixed prefix plus a bounded core index; never taken from a caller-supplied path.
    private const val cpuCapacityBase = "/sys/devices/system/cpu"

    // The OPP ladder lives under the same fixed prefix. Only cluster leaders are read, and the
    // index list is a constant, so no caller can steer the path.
    private const val cpuFreqBase = "/sys/devices/system/cpu"
    private val cpuFreqClusters = listOf(0, 4, 7)
    private const val freqTableMaxBytes = 512
    private const val freqTableSource =
        "$cpuFreqBase/cpu{N}/cpufreq/scaling_available_frequencies"

    // Fixed roots only. DMI lives under /sys/class/dmi on x86 guests and does not exist at
    // all on ARM handsets; /sys/module is present on both, so only its *listing* is evidence.
    private const val dmiBase = "/sys/class/dmi"
    private const val sysModuleBase = "/sys/module"

    // Paravirtualised driver families. Matched by prefix, case-insensitively, against the
    // loaded module list. Kept as prefixes because the kernel appends suffixes
    // (virtio_pci_modern_dev, goldfish_pipe, vboxguest) that must still match.
    private val virtualModulePrefixes = listOf("virtio", "goldfish", "ranchu", "qemu", "vbox")
    private val workers = ThreadPoolExecutor(2, 2, 20, TimeUnit.SECONDS, ArrayBlockingQueue(2)) { work ->
        Thread(work, "sigmark-reader").apply { isDaemon = true }
    }.apply { allowCoreThreadTimeOut(true) }

    // Fixed paths only. In particular, policy is checked by open/close, never read.
    enum class Node(val path: String, val maxBytes: Int = 0) {
        CPU_INFO("/proc/cpuinfo", 96 * 1024),
        MEM_INFO("/proc/meminfo", 16 * 1024),
        CPU0_MAX("/sys/devices/system/cpu/cpu0/cpufreq/cpuinfo_max_freq", 64),
        CPU_POLICY0_MAX("/sys/devices/system/cpu/cpufreq/policy0/cpuinfo_max_freq", 64),
        CPU_POSSIBLE("/sys/devices/system/cpu/possible", 128),
        CPU_ONLINE("/sys/devices/system/cpu/online", 128),
        BATTERY_TEMP("/sys/class/power_supply/battery/temp", 32),
        BATTERY_TEMP_BMS("/sys/class/power_supply/bms/temp", 32),
        SELINUX_ENFORCE("/sys/fs/selinux/enforce", 16),
        SELINUX_POLICY("/sys/fs/selinux/policy"),
        SELF_CONTEXT("/proc/self/attr/current", 256),
        PROCESS_MAPS("/proc/self/maps", 512 * 1024),
        PROCESS_STATUS("/proc/self/status", 16 * 1024),
        PROCESS_MOUNTINFO("/proc/self/mountinfo", 96 * 1024),
        DMI_PRODUCT_NAME("/sys/class/dmi/id/product_name", 64),
        DMI_SYS_VENDOR("/sys/class/dmi/id/sys_vendor", 64),
        DMI_BOARD_NAME("/sys/class/dmi/id/board_name", 64),
    }

    enum class Property(val key: String) {
        SELINUX_BOOT("ro.boot.selinux"), SELINUX_BUILD("ro.build.selinux"),
        FIRST_API_LEVEL("ro.product.first_api_level"),
        PRODUCT_MODEL("ro.product.model"), PRODUCT_DEVICE("ro.product.device"),
        VENDOR_PATCH("ro.vendor.build.security_patch"),
        HYPEROS("ro.mi.os.version.name"), MIUI("ro.miui.ui.version.name"),
        COLOR_OS("ro.build.version.opporom"), ONE_UI("ro.build.version.oneui"),
        COLOR_OS_ALT("ro.oplus.version.opporom"), VERIFIED_BOOT("ro.boot.verifiedbootstate"),
        VBMETA_STATE("ro.boot.vbmeta.device_state"), FLASH_LOCKED("ro.boot.flash.locked"),
        BOOTLOADER("ro.bootloader"), BASE_OS("ro.build.version.base_os"),
        VERITY_MODE("ro.boot.veritymode"), DEBUGGABLE("ro.debuggable"), CRYPTO_STATE("ro.crypto.state"),
    }

    // Lazy suppliers let a successful candidate skip the remaining reads.
    fun <T> firstAvailable(vararg candidates: () -> ReadResult<T>): ReadResult<T> {
        require(candidates.isNotEmpty())
        val failures = mutableListOf<ReadResult<T>>()
        for (candidate in candidates) {
            val result = candidate()
            if (result.value != null && result.status == ValueStatus.AVAILABLE) return result
            failures += result
        }
        val primary = failures.firstOrNull { it.status == ValueStatus.RESTRICTED }
            ?: failures.firstOrNull { it.status == ValueStatus.ERROR }
            ?: failures.firstOrNull { it.errno != null }
            ?: failures.first()
        if (failures.size == 1) return primary
        val others = failures.filter { it !== primary }.joinToString("；") {
            "${it.source}: ${it.reason?.name ?: it.status.name}${it.errno?.let { code -> " errno=$code" }.orEmpty()}"
        }
        return primary.copy(detail = listOfNotNull(primary.detail, "其他候选：$others").joinToString(" "))
    }

    fun <T> read(source: String, detail: String? = null, block: () -> T?): ReadResult<T> = try {
        val raw = block()
        val available = raw != null && (raw !is String || normalizeValue(raw) != null)
        if (available) ReadResult(raw, ValueStatus.AVAILABLE, source, detail)
        else missing(source, ReadReason.NOT_REPORTED, detail ?: "系统没有提供可用数据。")
    } catch (e: CancellationException) {
        throw e
    } catch (e: ErrnoException) {
        errnoResult(source, e.errno, OsConstants.EACCES, OsConstants.EPERM, OsConstants.ENOENT, OsConstants.ENODEV)
    } catch (_: SecurityException) {
        ReadResult(null, ValueStatus.RESTRICTED, source, "Android 拒绝普通应用读取。", ReadReason.ACCESS_DENIED)
    } catch (_: UnsupportedOperationException) {
        missing(source, ReadReason.NOT_REPORTED, "设备未实现该读取接口。")
    } catch (e: Exception) {
        if (e is InterruptedException) Thread.currentThread().interrupt()
        failed(source, "读取异常：${e.javaClass.simpleName}。")
    }

    fun <T> missing(source: String, reason: ReadReason, detail: String) =
        ReadResult<T>(null, ValueStatus.UNAVAILABLE, source, detail, reason)

    internal fun <T> errnoResult(source: String, errno: Int, denied: Int, forbidden: Int, missing: Int, noDevice: Int): ReadResult<T> {
        val symbol = when (errno) {
            denied -> "EACCES"; forbidden -> "EPERM"; missing -> "ENOENT"; noDevice -> "ENODEV"; else -> "系统调用错误"
        }
        val prefix = "$symbol / errno=$errno"
        return when (errno) {
            denied, forbidden -> ReadResult(null, ValueStatus.RESTRICTED, source,
                "$prefix · Android 文件权限或系统策略拒绝普通应用访问。", ReadReason.ACCESS_DENIED, errno)
            missing, noDevice -> ReadResult(null, ValueStatus.UNAVAILABLE, source,
                "$prefix · 当前设备未暴露该节点或节点所需设备不可用。", ReadReason.NODE_MISSING, errno)
            else -> ReadResult(null, ValueStatus.ERROR, source,
                "$prefix · 读取未完成。", ReadReason.READ_FAILED, errno)
        }
    }

    private fun <T> failed(source: String, detail: String) =
        ReadResult<T>(null, ValueStatus.ERROR, source, detail, ReadReason.READ_FAILED)

    private fun <T> bounded(source: String, timeoutMs: Long, read: () -> ReadResult<T>): ReadResult<T> {
        val task = FutureTask(Callable(read))
        try { workers.execute(task) }
        catch (_: RejectedExecutionException) { return failed(source, "底层读取暂忙，已跳过此项。") }
        return try { task.get(timeoutMs, TimeUnit.MILLISECONDS) }
        catch (_: TimeoutException) { failed(source, "读取超过 ${timeoutMs} ms，已停止等待。") }
        catch (e: ExecutionException) {
            val cause = e.cause
            if (cause is CancellationException) throw cause
            if (cause is Error) throw cause
            failed(source, "读取任务异常：${cause?.javaClass?.simpleName ?: "unknown"}。")
        }
        catch (_: InterruptedException) {
            Thread.currentThread().interrupt()
            failed(source, "读取被中断。")
        } finally {
            if (!task.isDone) task.cancel(true)
            workers.remove(task)
        }
    }

    fun node(node: Node): ReadResult<String> = bounded(node.path, fileTimeoutMs) {
        read(node.path) {
            val deadline = SystemClock.elapsedRealtime() + fileTimeoutMs
            val base = OsConstants.O_RDONLY or OsConstants.O_NONBLOCK
            val flags = if (Build.VERSION.SDK_INT >= 27) base or OsConstants.O_CLOEXEC else base
            val fd = Os.open(node.path, flags, 0)
            try {
                if (node.maxBytes == 0) "可打开（未读取内容）"
                else {
                    val pollFd = StructPollfd().apply { this.fd = fd; events = OsConstants.POLLIN.toShort() }
                    val buffer = ByteArray(4096)
                    val out = ByteArrayOutputStream()
                    while (out.size() < node.maxBytes) {
                        val remaining = deadline - SystemClock.elapsedRealtime()
                        if (remaining <= 0 || Thread.currentThread().isInterrupted ||
                            Os.poll(arrayOf(pollFd), remaining.toInt()) == 0) throw TimeoutException()
                        val n = Os.read(fd, buffer, 0, minOf(buffer.size, node.maxBytes - out.size()))
                        if (n <= 0) break
                        out.write(buffer, 0, n)
                    }
                    out.toString(Charsets.UTF_8.name())
                }
            } finally { Os.close(fd) }
        }
    }

    // cpu_capacity is one file per core, so it cannot be a single fixed Node path. The
    // loop is bounded to the first eight cores, which covers every shipping big.LITTLE
    // layout. A core that does not exist (ENOENT) is skipped; a core that exists but is
    // denied fails the whole signature, because a partial profile would look like a
    // different SoC instead of a visible gap.
    fun cpuCapacitySignature(maxCores: Int = 8): ReadResult<String> = bounded(
        "$cpuCapacityBase/cpu{N}/cpu_capacity", fileTimeoutMs) {
        read("$cpuCapacityBase/cpu{N}/cpu_capacity",
            "逐个读取 cpu0–cpu${maxCores - 1} 的 cpu_capacity，按首次出现顺序去重；缺少任一存在的核心即整项记受限。") {
            val seen = LinkedHashSet<Int>()
            for (index in 0 until maxCores) {
                val path = "$cpuCapacityBase/cpu$index/cpu_capacity"
                val fd = try { Os.open(path, openFlags(), 0) }
                catch (e: ErrnoException) {
                    if (e.errno == OsConstants.ENOENT) continue
                    throw e
                }
                val capacity = try {
                    val buffer = ByteArray(32)
                    val n = Os.read(fd, buffer, 0, buffer.size)
                    if (n <= 0) null else String(buffer, 0, n, Charsets.UTF_8).trim().toIntOrNull()
                } finally { Os.close(fd) }
                if (capacity != null && capacity > 0) seen += capacity
            }
            if (seen.isEmpty()) null else seen.joinToString("/")
        }
    }

    // The OPP ladder is the kernel's own frequency table, written from the device tree at
    // boot. Unlike ro.board.platform it cannot be rewritten with setprop: forging it means
    // editing the DTB or intercepting the read. The nodes are -r--r--r-- on every shipping
    // handset, which is what makes a denial here a signal rather than a nuisance.
    //
    // Only cluster leaders are read (cpu0, cpu4, cpu7) because every core in a cluster shares
    // one policy and therefore one table. Each block keeps the four lowest frequencies plus
    // the peak: the low end is fixed by the DTB's OPP nodes and differs sharply between SoCs,
    // while the peak alone is a round number several chips share.
    //
    // Three outcomes, and they must not be collapsed:
    //   - no cluster answers at all with ENOENT -> UNAVAILABLE (this kernel exposes no table)
    //   - some clusters answer -> AVAILABLE, with the refusal named in detail
    //   - nothing answers and at least one was denied -> RESTRICTED, never "nothing there"
    fun cpuFreqTable(): ReadResult<String> = bounded(freqTableSource, fileTimeoutMs) {
        val blocks = mutableListOf<String>()
        val denials = mutableListOf<ReadResult<String>>()
        for (index in cpuFreqClusters) {
            val path = "$cpuFreqBase/cpu$index/cpufreq/scaling_available_frequencies"
            val fd = try {
                Os.open(path, openFlags(), 0)
            } catch (e: ErrnoException) {
                // A missing cluster is ordinary: a 4-core device has no cpu4 or cpu7. Only a
                // refusal to open an existing node is evidence, so ENOENT/ENODEV stay silent.
                if (e.errno != OsConstants.ENOENT && e.errno != OsConstants.ENODEV) {
                    denials += errnoResult(path, e.errno, OsConstants.EACCES,
                        OsConstants.EPERM, OsConstants.ENOENT, OsConstants.ENODEV)
                }
                continue
            }
            val raw = try {
                val buffer = ByteArray(freqTableMaxBytes)
                val n = Os.read(fd, buffer, 0, buffer.size)
                if (n <= 0) "" else String(buffer, 0, n, Charsets.UTF_8)
            } finally { Os.close(fd) }
            compressFreqBlock(raw)?.let { blocks += it }
        }
        when {
            // A partial ladder is still a ladder, but the refusal has to be visible in the
            // detail: silently reporting two clusters out of three would look like a
            // different SoC rather than like a device that hid one cluster.
            blocks.isNotEmpty() -> read(freqTableSource, detail = buildString {
                append("读取 cpu0/cpu4/cpu7 三簇的 scaling_available_frequencies，")
                append("每簇保留前 4 个最小频率与最大值；由内核按设备树 OPP 节点生成，setprop 改不动。")
                if (denials.isNotEmpty()) {
                    append("其中 ")
                    append(denials.joinToString("；") {
                        "${it.source}: ${it.reason?.name ?: it.status.name}" +
                            (it.errno?.let { code -> " errno=$code" }.orEmpty())
                    })
                    append("，未计入。")
                }
            }) { blocks.joinToString(";") }
            // Nothing readable and something refused: this is a denial, not an absent node.
            // Reporting UNAVAILABLE here would turn "the device would not say" into "the
            // kernel has no table", which are opposite statements.
            denials.isNotEmpty() -> denials.first()
            else -> missing(freqTableSource, ReadReason.NODE_MISSING,
                "本机内核未暴露 scaling_available_frequencies，可能内核未启用 cpufreq。")
        }
    }

    // A directory listing needs the same time bound as a file read: a stuck FUSE mount
    // or an oversized overlay directory must not stall the whole capture. Entries are
    // sorted so a report is reproducible, then truncated to a fixed ceiling.
    // java.io.File.list() answers null for both "missing" and "denied" without raising
    // an errno, so the stat call runs first. A directory that stats fine but lists null
    // is denied, not absent: reporting it as "nothing there" would be a false clean
    // result, which is exactly the mistake a disguise check must not make.
    fun listNames(path: String, maxEntries: Int = 64): ReadResult<List<String>> =
        bounded(path, fileTimeoutMs) {
            val stat = try {
                Os.stat(path)
            } catch (e: ErrnoException) {
                return@bounded errnoResult<List<String>>(path, e.errno, OsConstants.EACCES,
                    OsConstants.EPERM, OsConstants.ENOENT, OsConstants.ENOTDIR)
            }
            if (!OsConstants.S_ISDIR(stat.st_mode)) {
                return@bounded missing(path, ReadReason.NODE_MISSING, "该路径存在但不是目录。")
            }
            val names = File(path).list()
                ?: return@bounded ReadResult(null, ValueStatus.RESTRICTED, path,
                    "目录存在（stat 可见）但列出条目被拒绝，不能据此断言其中没有文件。",
                    ReadReason.ACCESS_DENIED, OsConstants.EACCES)
            read(path, "只列出目录条目名，不读取文件内容；按名称排序后截断到 $maxEntries 项。") {
                names.sorted().take(maxEntries)
            }
        }

    // DMI is a desktop/VM firmware interface. ARM handsets do not register the DMI class at
    // all, so on a real phone every one of these three nodes is ENOENT — the evidence is the
    // *absence of the node*, not a differing value, which is why the false-positive surface
    // is close to zero. A virtual machine, by contrast, is built to answer: VirtualBox
    // reports "VirtualBox"/"innotek GmbH", QEMU reports "QEMU"/"Standard PC".
    //
    // The three are read as one item because they are one fact: a device either has a DMI
    // table or it does not. Reporting them separately would triple the same finding.
    // ENOENT on all three is a real answer ("no DMI"), so it is returned as a value rather
    // than a gap — but a partial read (one node denied, another present) is NOT collapsed
    // into "no DMI": that would turn a restricted read into a clean bill of health.
    fun dmiIdentity(read: (Node) -> ReadResult<String> = ::node): ReadResult<String> {
        // Representative failure for the gap case. read() wraps a null answer into
        // NOT_REPORTED and drops the status, reason and errno that made it a gap, so the
        // reading is carried out of the inner block and re-applied below. A denied read
        // wins over a read error because "we were blocked" says more than "it threw".
        var gap: ReadResult<String>? = null
        val result = bounded("$dmiBase/id/{product_name,sys_vendor,board_name}", fileTimeoutMs) {
            read("$dmiBase/id/{product_name,sys_vendor,board_name}",
                "读取 product_name / sys_vendor / board_name 三个固定节点，按 product,vendor,board 顺序拼接；三个都不存在时返回 none（真机常态）。") {
                val parts = mutableListOf<String>()
                var present = 0
                var denied = 0
                var failed = 0
                for (target in listOf(Node.DMI_PRODUCT_NAME, Node.DMI_SYS_VENDOR, Node.DMI_BOARD_NAME)) {
                    val reading = read(target)
                    when {
                        reading.value != null -> { present++; parts += reading.value.trim() }
                        reading.status == ValueStatus.RESTRICTED -> {
                            denied++; parts += "?"
                            if (gap?.status != ValueStatus.RESTRICTED) gap = reading
                        }
                        // ENOENT means the node genuinely does not exist, which is the handset
                        // answer. Anything else (a read error, a stub that threw) is a gap and
                        // must not be folded into "no DMI" — see the note above.
                        reading.reason == ReadReason.NODE_MISSING -> parts += ""
                        else -> { failed++; parts += ""; if (gap == null) gap = reading }
                    }
                }
                when {
                    present == 0 && denied == 0 && failed == 0 -> "none"
                    present == 0 -> null // nothing readable: a gap, not an answer
                    else -> parts.joinToString(",")
                }
            }
        }
        if (result.value != null) return result
        val failure = gap ?: return result
        // The note must describe the gap, not the handset answer: the inner block's wording
        // ("三个都不存在时返回 none") would be a misleading explanation of a null value.
        val note = if (failure.status == ValueStatus.RESTRICTED)
            "至少一个 DMI 节点被拒绝读取，其余节点也没有读出值，不能据此断言本机没有 DMI 表。"
        else "至少一个 DMI 节点读取失败，其余节点也没有读出值，不能据此断言本机没有 DMI 表。"
        return result.copy(status = failure.status, reason = failure.reason, errno = failure.errno,
            detail = listOfNotNull(failure.detail, note).joinToString(" "))
    }

    // Virtio is the paravirtualised device family: a guest OS under QEMU/KVM/VirtualBox
    // loads virtio_blk, virtio_gpu, virtio_net and friends, while a retail ARM handset
    // loads none of them because it has no hypervisor to talk to.
    //
    // Unlike DMI this is a *listing*, and a denied listing is a gap, not "clean": the
    // directory exists on both a phone and an emulator, so EACCES says nothing about what
    // is inside it. Only a successful listing that contains no match is evidence of a
    // handset, and that is why none and unknown must stay distinguishable.
    fun virtualDeviceModules(list: (String, Int) -> ReadResult<List<String>> = ::listNames): ReadResult<String> = list(sysModuleBase, 512).map { names ->
        val hits = names.filter { name ->
            virtualModulePrefixes.any { prefix -> name.startsWith(prefix, ignoreCase = true) }
        }
        if (hits.isEmpty()) "none" else hits.joinToString(",")
    }.let { reading ->
        // map() preserves a null value, so a denied listing stays RESTRICTED with its
        // reason intact; only the wording of the note is added here.
        val count = if (reading.value == null) 0 else 1
        reading.copy(detail = listOfNotNull(reading.detail,
            if (count == 0) "目录列举被拒绝，无法据此断言没有虚拟化驱动。"
            else "命中项为已加载的虚拟化驱动模块；none 表示列举成功且无命中。").joinToString(" "))
    }

    fun suFileHint(): ReadResult<String> = firstAvailable(        { statSu("/system/bin/su") }, { statSu("/system/xbin/su") }, { statSu("/sbin/su") },
    ).let { reading ->
        reading.copy(detail = listOfNotNull(reading.detail,
            "只检查固定路径的元数据。可见条目和路径缺失都只作环境线索。").joinToString(" "))
    }

    private fun statSu(path: String): ReadResult<String> = bounded(path, fileTimeoutMs) {
        read(path) {
            Os.stat(path)
            "应用可见此路径"
        }
    }

    fun property(property: Property): ReadResult<String> = property(property.key)

    // Exact key entry point for keys outside the enum (for example partition build dates).
    fun property(key: String): ReadResult<String> {
        val source = "getprop $key"
        PropertySnapshot.record(key)?.let { cached -> return readPropertyValue(source) { cached } }
        // A complete dump already listed every property this app can read; retrying
        // the key one by one would spawn a process only to get the same empty answer.
        if (PropertySnapshot.authoritative()) return missing(source, ReadReason.NOT_REPORTED,
            "属性未设置或对当前应用不可见。")
        return bounded(source, propertyTimeoutMs + 50) {
            readPropertyValue(source) { singleProperty(key) }
        }
    }

    private fun singleProperty(key: String): String {
        val p = ProcessBuilder("/system/bin/getprop", key).redirectErrorStream(true).start()
        try {
            if (!p.waitFor(propertyTimeoutMs, TimeUnit.MILLISECONDS)) throw TimeoutException()
            check(p.exitValue() == 0)
            return p.inputStream.use {
                // Reject an oversized read rather than compare a truncated prefix,
                // including multi-byte model names when the snapshot path failed.
                val bytes = ByteArray(1025)
                var count = 0
                while (count < bytes.size) {
                    val read = it.read(bytes, count, bytes.size - count)
                    if (read <= 0) break
                    count += read
                }
                check(count < bytes.size)
                String(bytes, 0, count, Charsets.UTF_8).trim()
            }
        } finally { p.destroyForcibly() }
    }

    // One getprop call for the whole collection. Fixed byte and wait limits;
    // a failed snapshot only disables the shortcut.
    fun propertySnapshot(): ReadResult<String> {
        val source = "/system/bin/getprop"
        return bounded(source, propertySnapshotTimeoutMs) {
            read(source) {
                val p = ProcessBuilder("/system/bin/getprop").redirectErrorStream(true).start()
                try {
                    val out = ByteArrayOutputStream()
                    val buffer = ByteArray(8192)
                    val stream = p.inputStream
                    while (out.size() < propertySnapshotMaxBytes) {
                        val count = stream.read(buffer, 0, minOf(buffer.size, propertySnapshotMaxBytes - out.size()))
                        if (count <= 0) break
                        out.write(buffer, 0, count)
                    }
                    if (!p.waitFor(propertySnapshotTimeoutMs, TimeUnit.MILLISECONDS)) throw TimeoutException()
                    check(p.exitValue() == 0)
                    out.toString(Charsets.UTF_8.name())
                } finally { p.destroyForcibly() }
            }
        }
    }

    // stat only, without opening the node. Used to separate DAC from MAC denial.
    fun statMode(path: String): ReadResult<Int> = bounded(path, fileTimeoutMs) {
        read(path) { Os.stat(path).st_mode }
    }

    // O_CLOEXEC only exists from API 27; asking for it earlier fails the open itself.
    private fun openFlags(): Int {
        val base = OsConstants.O_RDONLY or OsConstants.O_NONBLOCK
        return if (Build.VERSION.SDK_INT >= 27) base or OsConstants.O_CLOEXEC else base
    }

    // compressFreqBlock turns one cluster's raw ladder into "<4 lowest>..<peak>".
    //
    // The raw file is a space-separated list of kHz values, ascending. It can run to twenty
    // entries, most of which carry no information beyond "this is a smooth ladder". The four
    // lowest values are set by the device tree's OPP nodes and are the part that differs
    // between SoCs even when the peaks coincide, so they stay verbatim; the peak is the
    // ceiling a forged table usually gets wrong. Everything between is a step in a curve.
    //
    // Returns null when the node is empty or does not parse as ascending positive kHz, so a
    // half-understood ladder becomes a visible gap rather than a confident fingerprint.
    internal fun compressFreqBlock(raw: String): String? {
        val values = raw.trim().split(' ', '\n', '\t').filter { it.isNotEmpty() }
        // Five is the floor, not two, and the reason is the wire contract rather than taste:
        // every block must read "<four lows>..<peak>", which is the only shape the server's
        // parser accepts. Emitting a four-entry ladder as "a/b/c/d" would be a value the server
        // cannot parse, and an unparsable value is reported to the operator as an
        // incomparable reading — a gap invented by the collector.
        if (values.size < 5 || values.size > 64) return null
        val numbers = values.map { it.toIntOrNull() ?: return null }
        if (numbers.any { it <= 0 || it > 9_999_999 }) return null
        if (numbers.zipWithNext().any { (low, high) -> high <= low }) return null
        return numbers.take(4).joinToString("/") + ".." + numbers.last()
    }

    internal fun readPropertyValue(source: String, block: () -> String): ReadResult<String> =
        read(source, block = block).explainMissing(ReadReason.NOT_REPORTED, "属性未设置或对当前应用不可见。")
}
