package com.sigmark.app.lan

import com.sigmark.app.model.DeviceSnapshot
import com.sigmark.app.model.ValueStatus
import com.sigmark.app.collector.partitionField

internal data class LanParameter(
    val group: String, val key: String, val label: String, val value: String?, val source: String,
    val status: String, val reason: String?, val errno: Int?, val note: String?,
)

// Only the named fields are serialized, never raw DeviceSnapshot JSON.
private val legacyFields = mapOf(
    "system" to setOf("release","api","patch","type","manufacturer","brand","model","buildId","romHint","uptime","selinux","selinuxPolicy","selinuxBootHint","selinuxBuildHint","socModel","socManufacturer","declaredCapabilities","bootQemu","romArtifactSha256"),
    "cpu" to setOf("kernel","kernelFull","abis","hardware","cores","pageSize","cpuInfo","features","cpu0MaxFrequency"),
    "memory" to setOf("totalRam","availableRam","lowMemory","lowMemoryThreshold","swap","internalTotal","internalAvailable","sharedState"),
    "display" to setOf("resolution","densityDpi","density","fontScale","refresh","modes","hdr","sizeEstimate"),
    "battery" to setOf("level","status","plugged","temperature","voltage","health","current","powerSaver","thermalStatus"),
    "sensors" to setOf("count"),
    "network" to setOf("transport","internetValidation","metered","captivePortal","bandwidthEstimate","wifiDetails","wifiFrequency","wifiBandChannel","wifiRssi","wifiLinkSpeed","wifiStandard","wifiSecurity","linkDetails","defaultRouteFamilies","privateDnsActive","linkMtu"),
    "cellular" to setOf("support","subscription","dataState","mobileDataToggle","roaming","dataRat","modemSignalLevel","cellDiagnostics",
        "cellLTEBands","cellLTEBandRange","cellLTEBandwidth","cellLTESignal","cellNRBands","cellNRSignal"),
)

private val diagnosticFields = mapOf(
    "cellular" to setOf("carrierBandwidths", "simState", "defaultDataSlot", "slotService"),
    "network" to setOf("visibleTransports", "wifiRouteRole"),
    "system" to setOf("display", "incremental", "buildTime", "board", "sku", "baseOs", "tags", "device", "product", "bootloader",
        "partitionCount","webViewProvider","webViewVersion","webViewCode","systemSpl","vendorSpl","initialSdk",
        "boardPlatform","bootHardware","hardwareSku","bootCount","mediaPerformanceClass","propertyModel","propertyDevice","bootQemu","dmiIdentity","virtualModules"),
    "cpu" to setOf("arch", "abi32", "abi64", "cpuParts", "cpuCapacity"),
    "memory" to setOf("ramUseEstimate", "volumeSummary", "systemSpace", "appCacheSpace", "physicalRam", "kernelMemTotal",
        "cmaTotal"),
    "display" to setOf("wideGamut", "visibleDisplays", "windowSize", "systemBarInsets", "cutoutInsets"),
    "battery" to setOf("capacityPercent", "chargeCounter", "energyCounter", "currentAverage"),
    "runtime" to setOf("featureCount", "openGlEs", "virtualMachine", "heapMax", "heapAllocated", "heapFree", "standbyBucket", "backgroundRestricted", "glesRenderer", "glesVendor"),
    "media" to setOf("cameraCount", "bluetoothCapabilities", "audioCapabilities", "audioSampleRate", "audioBuffer", "codecs"),
    "environment" to setOf("selinuxDomain", "buildSignals", "systemDebuggable", "verifiedBoot", "vbmetaState", "flashLock",
        "keyguardSecure", "storageEncryption", "keyProtection",
        // 字段集 31：证明链与挑战值。它们是唯一能验的东西，不是摘要。
        "attestationChain", "attestationChallenge",
        // 字段集 32：内核伪文件的身份。
        // 字段集 33：SELinux 策略里的厂商指纹（词表计数，不含策略本体）。
        "kernelProvenance", "selinuxVendorEvidence",
        // 字段集 34：stat 长度 vs 实际读出字节数。
        "fileIntegrity"),
    // 字段集 35：传感器器件指纹。聚合一行一条器件，见 SensorsCollector 的格式注释；
    // 上限按 key 单独放宽（lanSensorFingerprintLimit），与 Go 侧 sensorFingerprintMaxLen 对齐。
    "sensors" to setOf("fingerprint"),
    "app" to setOf("version", "appDebuggable", "debuggerConnected","package","certSha256","channel"),
)

private val capabilityFields = mapOf(
    "runtime" to setOf("vulkanVersion"),
    "media" to setOf("cameraCapabilitySummary"),
    "sensors" to setOf("typeWakeupSummary"),
)

private val acceptanceFields = mapOf(
    "network" to setOf("checkStartTransport","checkEndTransport","checkStartValidated","checkEndValidated","checkElapsed"),
    "environment" to setOf("capturePlan","capturePhoneAccess","captureLocationAccess","captureLocationSwitch"),
    "media" to setOf("avcFixture","avcFirstFrame","avcStage","avcDecoder","avcElapsed"),
)

private val observationFields = mapOf(
    // Field set 28 adds cpufreqTable: a kernel OPP reading, so it projects like the other
    // observations rather than through the SysfsField enum, which assumes one fixed node.
    "cpu" to setOf("processBitness","kernelMachine","cpufreqTable"),
    "system" to setOf("interfaceCapabilities"),
    "runtime" to setOf("externalInputTypes"),
)
private val extendedHardwareFields = mapOf(
    "system" to setOf("gnssHardwareYear", "gnssCapabilities"),
    "runtime" to setOf("declaredInput", "glesProbeResult", "glesProbeVersion", "glesProbeStage"),
    "sensors" to setOf("reportingModes", "fifoCount", "directChannelTypes"),
    "media" to setOf("cameraModes"),
)
private val timedExperimentFields = mapOf(
    "network" to setOf("checkStartAt","checkEndAt"),
    "media" to setOf("avcStartAt","avcEndAt"),
    "runtime" to setOf("glesStartAt","glesEndAt","usbStartAt","usbEndAt","usbStartCount","usbEndCount","usbOutcome","usbElapsed"),
)
// Field set 17: this process's own hook, trace, root, profile, DRM and ROM evidence.
// Field set 25 adds the multi-path overlay evidence behind overlayDeviceCodename.
// environment.androidIdSha256 stays local and is never projected.
private val processEvidenceFields = mapOf(
    // Field set 29 adds capBnd: the same /proc/self/status read as tracerPid, so it projects
    // with the process-evidence group rather than through the SysfsField enum.
    "environment" to setOf("hookSignals","tracerPid","capBnd","rootMountHints","rootManagerVisible","userProfile",
        "overlayDeviceCodename","overlayEvidence",
        "drmSecurityLevel","verityMode","buildDebuggable"),
    "system" to setOf("partitionBuildDates","selinuxEvidence"),
    "cpu" to setOf("coresConfigured"),
)

private val projectionFields = listOf(legacyFields, diagnosticFields, capabilityFields, acceptanceFields,
    observationFields, extendedHardwareFields, timedExperimentFields, processEvidenceFields,
    mapOf("system" to (setOf("gnssProvider","gnssAntennaSupport","gnssModelReported") + com.sigmark.app.collector.gnssCheckKeys)),
    com.sigmark.app.collector.SysfsField.entries.groupBy({ it.group }, { it.key }).mapValues { it.value.toSet() },
    mapOf("battery" to setOf("present","cycleCount"), "cellular" to setOf("dataSubscriptionService")))
    .flatMap { it.entries }.groupBy({ it.key }, { it.value }).mapValues { (_, values) -> values.flatten().toSet() }

internal val lanProjectionKeys: Set<String>
    get() = projectionFields.flatMap { (group, fields) -> fields.map { "$group.$it" } }.toSet()

internal data class LanCoverage(
    val group: String,
    val available: Int,
    val restricted: Int,
    val unavailable: Int,
    val errors: Int,
) {
    val total: Int get() = available + restricted + unavailable + errors
}

internal fun lanCoverage(snapshot: DeviceSnapshot): List<LanCoverage> =
    snapshot.sections.groupBy { it.key }.map { (group, sections) ->
        val counts = sections.flatMap { it.items }.distinctBy { it.key }.groupingBy { it.status }.eachCount()
        LanCoverage(group, counts[ValueStatus.AVAILABLE] ?: 0, counts[ValueStatus.RESTRICTED] ?: 0,
            counts[ValueStatus.UNAVAILABLE] ?: 0, counts[ValueStatus.ERROR] ?: 0)
    }.filter { it.total > 0 }

internal fun lanParameters(snapshot: DeviceSnapshot): List<LanParameter> =
    snapshot.sections.flatMap { section ->
        val fields = projectionFields[section.key].orEmpty()
        section.items.filter { it.key in fields || (section.key == "system" && partitionField(it.key)) }.mapNotNull { item ->
            // 只算一次：按 key 取上限后，判空与取值必须用同一个结果，
            // 否则「投影后为空」的判断和实际发出去的值可能来自两套上限。
            val value = lanFieldValue(item.value, item.key)
            if (item.status == ValueStatus.AVAILABLE && value == null) return@mapNotNull null
            LanParameter(section.key, item.key, clean(item.label, 64) ?: item.key,
                value.takeIf { item.status == ValueStatus.AVAILABLE },
                clean(item.source, 160) ?: "Android", item.status.name, item.reason?.name,
                item.errno, clean(item.note, 280))
        }
    }.distinctBy { it.group to it.key }

/**
 * 字段值投影的统一入口。
 *
 * 默认 512 —— 和 Go 侧通用字段上限一致。但**不是所有字段都该用同一个上限**：
 * 证明链是一条 4–6 KB 的 base64 字符串，用 512 卡它会把链截断成半截 DER，
 * 服务端解出来的是一段废字节，然后被判成「证书链验签失败」——
 * 一条真实的硬件证据，被投影层自己掐成了「看起来像伪造」。
 *
 * 这个 bug 是在真机上发现的：报告里 attestationChain 的 len 正好 512，
 * 而探针日志显示链有 5 张证书。所以按 key 给上限，而不是全局一个数。
 */
internal fun lanFieldValue(value: String?, key: String = ""): String? =
    clean(value, lanFieldLimit(key))

/** 与 Go 侧 `attestationChainMaxLen` 对齐；其余字段仍是 512。 */
internal const val lanAttestationChainLimit = 12288

/**
 * 与 Go 侧 `kernelProvenanceMaxLen` 对齐。
 *
 * 5 组探针实测约 280–340 字符，看起来离 512 还有余量——但余量不是保证：
 * 路径长度、inode 位数、探针条数任何一项变大，值就会被截断在 512。
 * 截断的后果不是「少一点证据」，是**整份报告上传被 400 拒掉**（形状不合法），
 * 而那表现成「采集一直失败」，会被当成网络问题排查很久。
 * 所以这里按 Go 侧上限给足，不靠估算。
 */
internal const val lanKernelProvenanceLimit = 1024

/**
 * 与 Go 侧 fileIntegrityMaxLen 对齐。
 *
 * **这一条是被真机打回来的**：字段集 34 第一次上传时，值正好被截在 512 个字符，
 * 后半截路径断在中间，服务端判形状不合法 → invalid_report，日志写着
 * firstInvalid=environment.fileIntegrity。
 *
 * 这正是 AGENTS.md 第 11 条记的那次事故的翻版：Go 侧放宽了上限，Android 的
 * lanFieldValue 仍按统一 512 截断。加了字段忘了加上限，报告就在真机上变成
 * 一份形状不合法的东西——而本地测试、编译、单测全都绿。
 *
 * 两段式（sizes + domain）实测 512 个字符**装不下**：五个探针的路径加起来就超过 300，
 * 再加 domain 段必然溢出。所以给 2048，是 Go 侧上限的一半，留足余量。
 */
internal const val lanFileIntegrityLimit = 4096

/**
 * 与 Go 侧 sensorFingerprintMaxLen 对齐。
 *
 * 实测 37 行 × 约 55 字符 ≈ 2 KB，通用 512 会把它截在第五、六行之间——而截断后的
 * 指纹仍然「形状合法」（行数变少不破坏行格式），判定层会拿半份器件清单去和声明对。
 * fileIntegrity 那次是 400 拒收，这次更隐蔽：能入库、能判定、结论是错的。
 */
internal const val lanSensorFingerprintLimit = 4096

internal fun lanFieldLimit(key: String): Int = when (key) {
    "attestationChain" -> lanAttestationChainLimit
    "kernelProvenance" -> lanKernelProvenanceLimit
    "fileIntegrity" -> lanFileIntegrityLimit
    "fingerprint" -> lanSensorFingerprintLimit
    else -> 512
}

private fun clean(value: String?, max: Int): String? = value?.replace(Regex("[\\p{Cc}]+"), " ")
    ?.trim()?.takeIf { it.isNotEmpty() }?.let { it.substring(0, it.offsetByCodePoints(0, minOf(max, it.codePointCount(0,it.length)))) }
