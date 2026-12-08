package com.sigmark.app.collector

// 内存与存储采集器：三路独立的内存读数（框架 API / /proc/meminfo / sysconf）、
// 连续内存池、以及 StatFs 与存储卷。
// 拆出来的理由：这一域的每一条都在走「同一事实、多条独立通道」的写法，
// 和系统域混在一起时很难看清哪几条读数互为对照；分段顺序与原实现逐行一致。

import android.app.ActivityManager
import android.content.Context
import android.os.Environment
import android.os.StatFs
import android.system.Os
import android.system.OsConstants
import java.util.Locale

internal object MemoryCollector : DeviceCollector {
    override val key = "memory"
    override val title = "内存与存储"
    override fun collect(context: Context) = section(key, title) {
        memoryFields(context)
        kernelMemoryFields()
        storageFields(context)
    }
}

// 框架口径 + sysconf 口径：第 1 段。
private fun SectionBuilder.memoryFields(context: Context) {
    val memory = SafeReader.read("ActivityManager.MemoryInfo") {
        context.getSystemService(ActivityManager::class.java)?.let { ActivityManager.MemoryInfo().also(it::getMemoryInfo) }
    }
    observation("totalRam", "总运行内存", memory.map { bytes(it.totalMem) }.copy(source = "ActivityManager.MemoryInfo.totalMem"))
    // A second, independent channel for the same fact: the syscall answers from the
    // kernel, while MemoryInfo is filled by the framework. They normally agree within
    // a few percent; a large gap means at least one of them is not the real device.
    value("physicalRam", "物理内存（内核口径）", "Os.sysconf(_SC_PHYS_PAGES) × _SC_PAGESIZE",
        "直接按内核报告的内存页总数换算；与上面的框架读数互相独立。") {
        val pages = Os.sysconf(OsConstants._SC_PHYS_PAGES)
        val pageSize = Os.sysconf(OsConstants._SC_PAGESIZE)
        if (pages > 0 && pageSize > 0 && pages <= Long.MAX_VALUE / pageSize) bytes(pages * pageSize) else null
    }
    observation("availableRam", "可用运行内存", memory.map { bytes(it.availMem) }.copy(source = "ActivityManager.MemoryInfo.availMem"))
    observation("lowMemory", "低内存状态", memory.map { if (it.lowMemory) "是" else "否" }.copy(source = "ActivityManager.MemoryInfo.lowMemory"))
    observation("lowMemoryThreshold", "低内存阈值", memory.map { bytes(it.threshold) }.copy(source = "ActivityManager.MemoryInfo.threshold"))
    observation("ramUseEstimate", "内存占用率（估算）", memory.map { usagePercent(it.totalMem, it.availMem) }
        .let { it.copy(detail = it.detail ?: "(总量 − 可用量) / 总量；包含系统对可回收内存的估计。") })
}

// /proc/meminfo 口径：第 2 段。Swap / MemTotal / CmaTotal 都来自同一次节点读取。
private fun SectionBuilder.kernelMemoryFields() {
    observation("swap", "Swap 总量", SafeReader.node(SafeReader.Node.MEM_INFO).map { text ->
        text.lineSequence().firstOrNull { it.startsWith("SwapTotal:") }?.substringAfter(':')?.trim()
    })
    // Third channel for the same fact, read straight from the kernel node instead of
    // a framework API or a libc call. A rewritten device description often covers the
    // framework and the C library but not a direct /proc read.
    observation("kernelMemTotal", "内核内存总量", SafeReader.node(SafeReader.Node.MEM_INFO).map { text ->
        text.lineSequence().firstOrNull { it.startsWith("MemTotal:") }
            ?.substringAfter(':')?.trim()?.removeSuffix("kB")?.trim()?.toLongOrNull()
            ?.takeIf { it in 262_144L..268_435_456L }?.let { kb -> bytes(kb * 1024) }
    }.let { reading ->
        if (reading.value != null) reading.copy(detail = "/proc/meminfo 的 MemTotal，按 1 GiB = 1048576 KiB 换算。")
        else reading
    })
    // Field set 24. CmaTotal is the contiguous pool the kernel reserved at boot for
    // the display and camera pipelines; its size follows the SoC memory layout, not
    // any property, and it is already in the meminfo page read above.
    observation("cmaTotal", "连续内存池（内核预留）", SafeReader.node(SafeReader.Node.MEM_INFO).map { text ->
        text.lineSequence().firstOrNull { it.startsWith("CmaTotal:") }
            ?.substringAfter(':')?.trim()?.removeSuffix("kB")?.trim()?.toLongOrNull()
            ?.takeIf { it in 1_024L..16_777_216L }?.let { kb -> String.format(Locale.ROOT, "%.0f MiB", kb / 1024.0) }
    }.let { reading ->
        if (reading.value != null) reading.copy(detail =
            "/proc/meminfo 的 CmaTotal，按 1 MiB = 1024 KiB 换算；由内核在启动时按内存布局预留。")
        else reading
    })
}

// 存储容量与卷：第 3 段。每条都只说明该路径所见的文件系统。
private fun SectionBuilder.storageFields(context: Context) {
    value("internalTotal", "内部存储总量", "StatFs(dataDirectory)") {
        bytes(StatFs(Environment.getDataDirectory().path).totalBytes)
    }
    value("internalAvailable", "内部存储可用", "StatFs(dataDirectory)") {
        bytes(StatFs(Environment.getDataDirectory().path).availableBytes)
    }
    value("sharedState", "共享存储状态", "Environment.getExternalStorageState") {
        Environment.getExternalStorageState()
    }
    value("volumeSummary", "可见存储卷", "StorageManager.storageVolumes", "仅显示卷属性，不含 UUID、路径或标签。") {
        context.getSystemService(android.os.storage.StorageManager::class.java)?.storageVolumes?.let { volumes ->
            if (volumes.isEmpty()) "无可见卷" else volumes.joinToString("\n") { volume ->
                "${if (volume.isPrimary) "主卷" else "副卷"} · ${volume.state} · " +
                    "${if (volume.isEmulated) "模拟存储" else "非模拟"} · ${if (volume.isRemovable) "可移除" else "不可移除"}"
            }
        }
    }
    value("systemSpace", "系统路径空间", "StatFs(rootDirectory)", "仅表示该路径所见文件系统。") {
        StatFs(Environment.getRootDirectory().path).let { "${bytes(it.availableBytes)} 可用 / ${bytes(it.totalBytes)} 总量" }
    }
    value("appCacheSpace", "应用缓存路径空间", "StatFs(Context.cacheDir)", "是所在文件系统空间，不是 App 缓存配额；可能与数据区相同。") {
        StatFs(context.cacheDir.path).let { "${bytes(it.availableBytes)} 可用 / ${bytes(it.totalBytes)} 总量" }
    }
}
