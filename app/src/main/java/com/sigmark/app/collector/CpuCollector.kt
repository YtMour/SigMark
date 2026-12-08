package com.sigmark.app.collector

// 内核与 CPU 采集器：uname、ABI、/proc/cpuinfo 分块签名、cpufreq OPP 阶梯，
// 末尾接 sysfs 观测（内核看到的频率与算力来自同一批节点）。
// 拆出来的理由：CPU 域有自己的一组固定路径与解析器，语句分段只是为了每段读得完；
// 段与段之间的顺序与原实现逐行一致。

import android.content.Context
import android.os.Build
import android.system.Os
import android.system.OsConstants
import java.util.Locale

internal object CpuCollector : DeviceCollector {
    override val key = "cpu"
    override val title = "内核与 CPU"
    override fun collect(context: Context) = section(key, title) {
        kernelFields()
        abiFields()
        cpuInfoFields()
        frequencyFields()
        sysfsObservations(key, Build.VERSION.SDK_INT)
    }
}

// 内核标识：第 1 段。uname 是应用进程视角，不是物理芯片证明。
private fun SectionBuilder.kernelFields() {
    value("kernel", "内核版本", "System.getProperty(os.version)") { System.getProperty("os.version") }
    val uname = SafeReader.read("Os.uname()") { Os.uname() }
    observation("kernelFull", "内核编译信息", uname.map { "${it.sysname} ${it.release} ${it.version} ${it.machine}" }.let {
        if (it.value != null) it.copy(detail = "通过 uname 获取；/proc/version 在部分设备上禁止读取。") else it
    })
    observation("kernelMachine", "内核报告的架构", uname.map { kernelMachineName(it.machine) }.let {
        if (it.value != null) it.copy(detail = "应用进程看到的 uname 架构，不是物理芯片证明。") else it
    })
}

// ABI 与进程形态：第 2 段。
private fun SectionBuilder.abiFields() {
    value("abis", "支持的 ABI", "Build.SUPPORTED_ABIS") { Build.SUPPORTED_ABIS.joinToString(", ") }
    value("arch", "进程架构", "System.getProperty(os.arch)") { System.getProperty("os.arch") }
    value("processBitness", "印迹进程位宽", "android.os.Process.is64Bit()",
        "单位 bit。64 位系统运行 32 位进程属于正常兼容模式。") {
        if (android.os.Process.is64Bit()) "64" else "32"
    }
    value("abi32", "支持的 32 位 ABI", "Build.SUPPORTED_32_BIT_ABIS") {
        Build.SUPPORTED_32_BIT_ABIS.joinToString(", ").ifEmpty { "未声明" }
    }
    value("abi64", "支持的 64 位 ABI", "Build.SUPPORTED_64_BIT_ABIS") {
        Build.SUPPORTED_64_BIT_ABIS.joinToString(", ").ifEmpty { "未声明" }
    }
    value("hardware", "硬件代号", "Build.HARDWARE") { Build.HARDWARE }
    value("cores", "可用逻辑核心", "Runtime.availableProcessors") {
        Runtime.getRuntime().availableProcessors().toString()
    }
    value("coresConfigured", "内核配置的逻辑 CPU 数", "Os.sysconf(_SC_NPROCESSORS_CONF)",
        "内核配置的逻辑 CPU 数，可能大于当前在线数或本进程可用数。") {
        Os.sysconf(OsConstants._SC_NPROCESSORS_CONF).takeIf { it in 1L..1024L }?.toString()
    }
    value("pageSize", "内存页大小", "Os.sysconf(_SC_PAGESIZE)") {
        Os.sysconf(OsConstants._SC_PAGESIZE).takeIf { it > 0 }?.let { "$it B" }
    }
}

// /proc/cpuinfo 与微架构签名：第 3 段。
private fun SectionBuilder.cpuInfoFields() {
    val cpuInfo = SafeReader.node(SafeReader.Node.CPU_INFO)
    val cpuFields = cpuInfo.map(CpuInfoParser::fields)
    observation("cpuInfo", "CPU 描述", cpuFields.map(CpuInfoParser::description))
    observation("features", "CPU 指令特性", cpuFields.map(CpuInfoParser::features))
    // One row per distinct ARM core type, counted across all processor blocks. The
    // deduplicated `fields` map above keeps only the first block, which hides a
    // mixed big.LITTLE cluster and therefore the microarchitecture generation.
    observation("cpuParts", "CPU 分块微架构签名",
        cpuInfo.map(CpuInfoParser::partSignature).let { reading ->
            if (reading.value != null) reading.copy(detail =
                "按 /proc/cpuinfo 全部分块的 CPU implementer/part 计数；格式 implementer:part×核心数。" +
                    "这是内核报告的微架构标识，不是性能评分，也不单独判定 SoC 型号。")
            else reading
        })
}

// 频率与算力：第 4 段。
private fun SectionBuilder.frequencyFields() {
    fun maxFrequency(path: SafeReader.Node) = SafeReader.node(path).map {
        it.trim().toLongOrNull()?.takeIf { khz -> khz > 0 }?.let { khz ->
            String.format(Locale.US, "%.0f MHz", khz / 1000.0)
        }
    }
    val frequency = SafeReader.firstAvailable({ maxFrequency(SafeReader.Node.CPU0_MAX) },
        { maxFrequency(SafeReader.Node.CPU_POLICY0_MAX) })
    observation("cpu0MaxFrequency", "CPU 0 / policy0 最高频率",
        if (frequency.value != null) frequency.copy(detail = "CPU 0 或 policy0 的样本，不代表整颗处理器峰值。") else frequency)
    // Field set 24. cpu_capacity is written by the kernel from the actual core
    // types in the device tree, so it survives a property-level disguise that
    // rewrites sysconf's core count. The distinct values in core order form a
    // small, comparable profile such as 160/498/1024.
    observation("cpuCapacity", "CPU 算力权重（内核口径）",
        SafeReader.cpuCapacitySignature().let { reading ->
            if (reading.value != null) reading.copy(detail =
                "逐个读取 cpu_capacity 并按首次出现顺序去重；由内核按实际核心类型填入，" +
                    "不是性能跑分，也不单独判定 SoC 型号。")
            else reading
        })
    // Field set 28. The kernel's OPP ladder, per cluster. This is the one SoC fingerprint
    // a property-level disguise cannot reach: ro.board.platform is a setprop string, while
    // these nodes are generated from the device tree at boot. Reading both is what makes
    // them independent witnesses, so a forged platform string now has something to
    // contradict it.
    observation("cpufreqTable", "CPU 频率表（内核 OPP）", SafeReader.cpuFreqTable())
}
