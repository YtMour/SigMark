package com.sigmark.app.collector

import android.content.Context
import android.content.Intent
import android.media.MediaDrm
import android.os.UserManager
import android.provider.Settings
import com.sigmark.app.model.ReadReason
import com.sigmark.app.model.ValueStatus
import java.util.Locale
import java.util.UUID

private val whitespace = Regex("\\s+")
private val verityModePattern = Regex("[a-z0-9_.-]{1,32}")
private val widevineUuid = UUID.fromString("edef8ba9-79d6-4ace-a3c8-27dcd51d21ed")
private const val userRange = 100_000
// MediaDrm's securityLevel property is a public plugin property, not an SDK constant.
private const val securityLevelProperty = "securityLevel"

internal val hookSignalOrder = listOf("frida", "gadget", "xposed", "substrate", "riru", "zygisk", "lspatch", "memfd_exec")
internal val rootMountOrder = listOf(
    "overlay_system", "overlay_vendor", "overlay_product", "tmpfs_sbin", "magisk_path",
    "bind_proc_cpuinfo", "bind_sys_module", "bind_sys_dmi",
)
internal val rootManagerOrder = listOf("magisk", "kernelsu", "supersu", "superuser", "kingroot")
internal val rootManagerPackages = mapOf(
    "magisk" to "com.topjohnwu.magisk",
    "kernelsu" to "me.weishu.kernelsu",
    "supersu" to "eu.chainfire.supersu",
    "superuser" to "com.koushikdutta.superuser",
    "kingroot" to "com.kingroot.kinguser",
)

internal val partitionBuildDateOrder = listOf("system", "vendor", "product", "odm", "system_ext", "bootimage")

internal fun orderedObservation(order: List<String>, hits: Set<String>): String =
    order.filter { it in hits }.joinToString(" / ").ifEmpty { "none" }

// ART and the graphics stack create executable memfd regions in every app
// (jit-cache, dalvik-jit-code-cache, gralloc buffers). Those names carry no
// injection meaning, so only unrecognized executable memfd names are reported.
private val runtimeMemfdName = Regex("jit|dalvik|vdex|oat|gralloc|hwui|ion|adf")

internal fun hookSignals(maps: String?): String? {
    if (maps == null) return null
    val hits = mutableSetOf<String>()
    for (line in maps.lineSequence()) {
        val fields = line.trim().split(whitespace, limit = 6)
        if (fields.size < 5) continue
        val permissions = fields[1]
        val path = fields.getOrNull(5)?.lowercase(Locale.ROOT) ?: continue
        if (path.isEmpty()) continue
        for (code in hookSignalOrder) {
            if (code == "memfd_exec") {
                val marker = path.indexOf("memfd:")
                if (!permissions.contains('x') || marker < 0) continue
                val name = path.substring(marker + 6).substringBefore(' ').removeSuffix("(deleted)").trim()
                if (name.isNotEmpty() && !runtimeMemfdName.containsMatchIn(name)) hits += code
            } else if (path.contains(code)) hits += code
        }
    }
    return orderedObservation(hookSignalOrder, hits)
}

internal fun rootMountCodes(mountInfo: String?): Set<String>? {
    if (mountInfo == null) return null
    val hits = mutableSetOf<String>()
    for (line in mountInfo.lineSequence()) {
        val fields = line.trim().split(whitespace)
        if (fields.size < 7) continue
        val mountPoint = fields[4].lowercase(Locale.ROOT)
        val separator = fields.indexOf("-")
        if (separator < 5 || separator + 2 >= fields.size) continue
        val fileSystem = fields[separator + 1]
        val source = fields[separator + 2].lowercase(Locale.ROOT)
        if (fileSystem == "overlay") {
            if (mountPoint == "/system" || mountPoint.startsWith("/system/")) hits += "overlay_system"
            if (mountPoint == "/vendor" || mountPoint.startsWith("/vendor/")) hits += "overlay_vendor"
            if (mountPoint == "/product" || mountPoint.startsWith("/product/")) hits += "overlay_product"
        }
        if (fileSystem == "tmpfs" && isSbinMount(mountPoint)) hits += "tmpfs_sbin"
        if (mountPoint.contains(".magisk") || source.contains(".magisk")) hits += "magisk_path"
        // Bind-mount covers. These are the three paths a disguise layer has to shadow to
        // hide what the kernel actually reports: cpuinfo carries the MIDR parts, /sys/module
        // carries the loaded virtio drivers, and /sys/class/dmi carries the firmware table.
        //
        // What makes this channel worth having is that it is zero-false-positive by
        // construction: measured on Pixel 6 (137 mountinfo lines) and MI 8, none of these
        // paths is ever a mount point on a real device — they are plain files inside /proc
        // and /sys, which are already mounted as a whole. So a line whose mount point *is*
        // one of them can only exist because somebody mounted something over it.
        //
        // This is also the answer to the erasure experiment's §4.2 gap: `dmiIdentity=none`
        // and `virtualModules=none` cannot distinguish "a handset genuinely has none" from
        // "a bind mount hid it", because the report looks identical. The mount table does
        // not have that problem — it records the cover itself, not what the cover shows.
        when {
            mountPoint == "/proc/cpuinfo" -> hits += "bind_proc_cpuinfo"
            // Exactly /sys/module, not a subtree. The evidence is the listing of that
            // directory, and a mount deeper inside it (say /sys/module/virtio_blk/parameters)
            // cannot remove an entry from the parent listing — so it hides nothing and must
            // not be reported. Prefix matching here would have convicted a device for a
            // mount that proves nothing; that is what the ordinaryMounts test caught.
            mountPoint == "/sys/module" -> hits += "bind_sys_module"
            // DMI is the opposite case: the evidence is three leaf files under
            // /sys/class/dmi/id, so a cover can sit at that directory or at any of the nodes.
            mountPoint.startsWith("/sys/class/dmi") -> hits += "bind_sys_dmi"
        }
    }
    return hits
}

private fun isSbinMount(mountPoint: String) =
    mountPoint == "/sbin" || mountPoint.startsWith("/sbin/") ||
        mountPoint == "/debug_ramdisk" || mountPoint.startsWith("/debug_ramdisk/")

internal fun rootMountHints(mountInfo: String?): String? =
    rootMountCodes(mountInfo)?.let { orderedObservation(rootMountOrder, it) }

internal fun tracerPid(status: String?): String? =
    status?.lineSequence()?.firstOrNull { it.startsWith("TracerPid:") }
        ?.substringAfter(':')?.trim()?.toIntOrNull()
        ?.takeIf { it in 0..4_194_304 }?.toString()

// CapBnd is the kernel's capability bounding set for this process: a 64-bit bitmap printed as
// zero-padded lowercase hex.
//
// What it reads out for us is `0000000000000000` on every device, and that is not a failed read.
// An app process is forked by zygote with its bounding set cleared, so zero is what confinement
// looks like from inside the app — measured on a Pixel 6 and on LDPlayer 14, and true of every
// app-uid process on both. Only init, zygote and the system daemons hold a wide set
// (`000001ffffffffff`), and a shell reading its own /proc/self/status shows that wide value too —
// which is exactly why a number taken through `adb shell` must never be recorded as an app value.
// The field is archived as a recorded fact; nothing scores it.
//
// Returned verbatim rather than decoded, because the number is the evidence. But it is
// validated first: the parser refuses anything that is not pure hex, and anything wider than a
// 64-bit word. The kernel's own width is the natural cap — 16 hex digits — so a stray `0x`, a
// negative sign, or a line from a different kernel structure cannot pass as a bitmap. Refusing
// is what makes the row land on INVALID_VALUE instead of publishing a fabricated bit count.
internal fun capBnd(status: String?): String? =
    status?.lineSequence()?.firstOrNull { it.startsWith("CapBnd:") }
        ?.substringAfter(':')?.trim()
        ?.takeIf { line -> line.isNotEmpty() && line.length <= 16 &&
            line.all { c -> c in '0'..'9' || c in 'a'..'f' || c in 'A'..'F' } }

internal fun rootManagerCodes(packages: Collection<String>): String {
    val visible = packages.toSet()
    val hits = rootManagerOrder.filter { code -> rootManagerPackages[code] in visible }.toSet()
    return orderedObservation(rootManagerOrder, hits)
}

internal fun userProfileCode(userId: Int, managedProfile: Boolean?): String = when {
    userId == 0 -> "owner"
    managedProfile == true -> "managed"
    else -> "secondary"
}

internal fun drmSecurityLevel(raw: String?): String? =
    raw?.trim()?.uppercase(Locale.ROOT)?.takeIf { it in setOf("L1", "L2", "L3") }

internal fun flagLabel(raw: String?): String? = when (raw?.trim()) {
    "1" -> "开启"
    "0" -> "关闭"
    else -> null
}

internal fun epochSecondsUtcDate(raw: String?): String? {
    val seconds = raw?.trim()?.toLongOrNull() ?: return null
    if (seconds <= 0 || seconds > 4_102_444_800L) return null
    return java.time.Instant.ofEpochSecond(seconds).atOffset(java.time.ZoneOffset.UTC).toLocalDate().toString()
}

internal fun partitionDatesText(dates: Map<String, String>): String? =
    partitionBuildDateOrder.mapNotNull { part -> dates[part]?.let { "$part $it" } }
        .joinToString(" · ").ifEmpty { null }

// AOSP names the framework runtime-resource-overlay after the product the image was
// built for: framework-res__<product>_user__auto_generated_rro_<partition>.apk. Its
// idmap stays mapped in every process that loads resources, so the product name of
// the installed image is visible in /proc/self/maps even when the property layer
// reports a different codename.
//
// Field set 25. One baked file name is a single build artifact; the same image also
// carries the per-target RROs it was built with, both as idmaps in `maps` and as
// files under the partition overlay directories. Reading several of them makes the
// channel survive a module that replaces only the framework overlay, and keeps the
// disagreement visible instead of silently picking one. None of these paths can name
// the SoC or the SKU: those only ever appear as side evidence.
// 2026-12-07 修正：`_user` 段在现代 AOSP 上**不存在**。
//
// 旧注释说 AOSP 的命名是 `<target>__<product>_user__auto_generated_rro_<partition>.apk`，
// 三条正则也都硬要求 `_user__`。原版 Pixel 6（Android 14）实测的真实文件名是：
//
//   DMService__oriole__auto_generated_rro_vendor.apk
//   AccessibilityMenu__oriole__auto_generated_rro_product.apk
//   CompanionDeviceManager__nosdcard__auto_generated_characteristics_rro.apk
//
// 也就是 `<target>__<codename>__auto_generated_rro_<partition>.apk` —— **双下划线、无 `_user`**。
// 结果：原版机上这条通道恒为 NOT_REPORTED，而伪装机靠 `maps` 里的 idmap 反而能报出来。
// 一条在诚实设备上永远沉默、在伪装设备上能说话的通道，方向是反的。
//
// 改法：`(?:_user)?` 让老命名仍然接受，codename 组改成**非贪婪** `{2,32}?`
// 才不会把 `_user` 一起吞进 codename。
private val frameworkRro = Regex(
    """framework-res__([A-Za-z0-9_]{2,32}?)(?:_user)?__auto_generated_rro(?:_[a-z0-9]{1,16})?\.apk"""
)
private val idmapPath = Regex("""/data/resource-cache/([^/\s]+)@idmap""")
// Group 1 is the target package, kept only for context; group 2 is the candidate.
private val perTargetRro = Regex(
    """^(?!framework-res__)([A-Za-z0-9_.]{1,64})__([A-Za-z0-9_]{2,32}?)(?:_user)?__auto_generated_rro(?:_[a-z0-9]{1,16})?\.apk$"""
)
private val dirRro = Regex(
    """^[A-Za-z0-9_.\-]{1,64}__([A-Za-z0-9_]{2,32}?)(?:_user)?__auto_generated_(?:rro|characteristics_rro)(?:_[a-z0-9]{1,16})?\.apk$"""
)
// YmRecentsGs101Overlay -> Gs101. The platform name, never a device codename.
private val socOverlay = Regex("""Ym[A-Za-z]{2,24}?([A-Z][a-z]?\d{3})Overlay""")
// SettingsOverlayGR1YH.apk -> GR1YH. A SKU, never a device codename.
private val skuOverlay = Regex("""^[A-Za-z]{3,24}Overlay([A-Z0-9]{4,10})\.apk$""")

// Structural words, placeholders, platform names and SKU-shaped words that a capture
// group could otherwise turn into a codename. `corot` and `oriole` are real codenames
// and must never be listed here.
private val overlayCodenameBlocklist = setOf(
    "framework", "common", "system", "product", "vendor", "odm", "system_ext", "main", "default", "base",
    "nosdcard", "generic", "unknown", "google", "android", "aosp", "user", "eng", "test", "debug",
    "overlay", "rro", "apk", "idmap", "resources", "device", "phone", "build",
    "mtk", "qcom", "gs101", "gs201", "exynos", "tensor", "kirin", "sm8450", "mt6985",
)

internal enum class OverlayDir(val path: String, val channel: String) {
    VENDOR("/vendor/overlay", "vendor_dir"),
    PRODUCT("/product/overlay", "product_dir"),
    SYSTEM_EXT("/system_ext/overlay", "system_ext_dir"),
    ODM("/odm/overlay", "odm_dir"),
}

// Three states, not two: "the directory is not on this image" and "the app may not
// list it" mean different things to the report and must not collapse into "no match".
internal sealed interface DirScan {
    data class Names(val names: List<String>) : DirScan
    data object Absent : DirScan
    data object Denied : DirScan
}

internal data class OverlayReading(
    val codename: String?,
    val evidence: String?,
    val conflicts: List<String>,
    val denied: List<String>,
    val available: Boolean,
)

private const val overlayEvidenceMaxChars = 200
private const val overlayDirMaxEntries = 64

// The capture groups are deliberately loose so one pattern covers every AOSP name
// shape, which lets a one-character product name absorb the separator and capture
// `a_` from `framework-res__a__user__...`. The length and character rules from the
// spec are therefore enforced here, once, rather than repeated in five patterns:
// 2-32 characters, alphanumeric at both ends.
private val overlayCodenameShape = Regex("^[a-z0-9][a-z0-9_]{0,30}[a-z0-9]$")

// Case-insensitive with `-` folded to `_` for the blocklist comparison only.
private fun overlayCodenameCandidate(raw: String?): String? {
    val value = raw?.trim()?.lowercase(Locale.ROOT) ?: return null
    if (!overlayCodenameShape.matches(value)) return null
    return value.takeIf { it.replace('-', '_') !in overlayCodenameBlocklist }
}

private fun firstOverlayCodename(candidates: Iterable<String?>): String? =
    candidates.mapNotNull(::overlayCodenameCandidate).firstOrNull()

internal fun overlayReading(
    maps: String?,
    directories: Map<OverlayDir, DirScan> = emptyMap(),
    declaredSku: String? = null,
    declaredSoc: String? = null,
): OverlayReading {
    val denied = mutableListOf<String>()
    val text = maps.orEmpty()
    // A null reading means the node could not be read at all, which is evidence of a
    // gap rather than evidence of absence.
    if (maps == null) denied += "maps"

    // A: the framework RRO, in both its direct and its @idmap escaped form.
    //
    // 2026-12-16：maps 里同时 loaded 多个 framework RRO 代号时（画像切换没跟回激活层
    // 的现场：oriole 与 lemonadep 并存），旧代码把全部候选折叠成第一个，第二个静默
    // 丢失——同通道多值连 conflict 行都不留（conflict 只记通道间差异）。现在裁决值
    // 仍取第一个（channels / conflicts 的语义不变），多于一个时补一条 rroMulti 行
    // 把全部代号记进证据串：报告自己会说「这个进程 loaded 了两个代号」。
    val rroAll = frameworkRro.findAll(text)
        .mapNotNull { overlayCodenameCandidate(it.groupValues[1]) }
        .distinct()
        .toList()
    val rro = rroAll.firstOrNull()
    // B: any other per-target RRO idmap that happens to be loaded in this process.
    val idmap = firstOverlayCodename(
        idmapPath.findAll(text).map { it.groupValues[1].substringAfterLast('@') }
            .mapNotNull { perTargetRro.find(it)?.groupValues?.get(2) }.toList(),
    )

    val dirValues = mutableMapOf<OverlayDir, String?>()
    for (dir in OverlayDir.entries) {
        when (val scan = directories[dir] ?: DirScan.Absent) {
            is DirScan.Names -> dirValues[dir] = firstOverlayCodename(
                scan.names.sorted().map { dirRro.find(it)?.groupValues?.get(1) },
            )
            DirScan.Denied -> denied += dir.channel
            DirScan.Absent -> Unit
        }
    }

    // Fixed channel order; the first hit is the verdict, a later disagreement is only
    // recorded. maps wins because it shows what this process actually loaded, while a
    // directory entry can be swapped on its own.
    val channels = listOf("rro" to rro, "idmap" to idmap) +
        OverlayDir.entries.map { it.channel to dirValues[it] }
    val codename = channels.firstOrNull { it.second != null }?.let { (channel, value) -> channel to value!! }

    val conflicts = if (codename == null) emptyList() else channels
        .filter { (channel, value) -> value != null && channel != codename.first && value != codename.second }
        .map { (channel, value) -> "conflict:${codename.first}:${codename.second}!=${channel}:$value" }

    // SoC and SKU names are read from every visible name, but only as side evidence.
    val names = (listOf(text) + dirValues.keys.mapNotNull { dir ->
        (directories[dir] as? DirScan.Names)?.names?.joinToString(" ")
    }).joinToString(" ").split(Regex("[\\s/]+")).filter { it.isNotEmpty() }
    val skuCandidates = names.mapNotNull { skuOverlay.find(it)?.groupValues?.get(1)?.lowercase(Locale.ROOT) }.distinct()
    val socCandidates = names.mapNotNull { socOverlay.find(it)?.groupValues?.get(1)?.lowercase(Locale.ROOT) }.distinct()
    val declared = declaredSku?.trim()?.lowercase(Locale.ROOT)?.takeIf { it.isNotEmpty() }
    // A device carries one SKU overlay per hardware variant it was built for, so a
    // single value needs a tie-break: the declared SKU when it is one of the measured
    // candidates, otherwise every candidate stays listed rather than one being picked.
    val sku = when {
        skuCandidates.isEmpty() -> null
        declared != null && declared in skuCandidates -> declared
        skuCandidates.size == 1 -> skuCandidates.single()
        else -> skuCandidates.sorted().joinToString(",")
    }
    // The soc: side segment is normally a build artifact (a Ym...Gs101Overlay platform
    // RRO name seen in maps). Devices whose overlays are codename-shaped (oriole, ym)
    // carry no such name, so the segment would be empty and the Go overlaySoc channel
    // would stay unread even though the device declared a SoC. Fall back to the declared
    // SoC so the channel still has something to compare — the artifact arm keeps priority
    // because it is the stronger signal.
    val soc = socCandidates.sorted().joinToString(",").ifEmpty {
        declaredSoc?.trim()?.lowercase(Locale.ROOT)?.takeIf { it.isNotEmpty() }
    }

    // 通道行与旁证行分开：**拼串时要能给冲突行腾位置**。
    //
    // 之前是 parts += ... 一路拼完再 take(200)：而 conflict 行排在最后、截断又从末尾切，
    // 所以撞上限时**最先被丢掉的正是冲突记录**——报告看上去「三条路径都一致」。
    // 现在先算必需部分（通道 + 冲突），放不下时先优掉 sku / soc 这两条旁证
    // （设计文档 §3.2 明确说它们「不进代号」），最后才允许硬截。
    val channelParts = mutableListOf<String>()
    if (rro != null) channelParts += "rro:$rro"
    // rroMulti 紧跟 rro 行：渠道序与 Go 侧 overlayEvidenceChannels 对齐。
    // 单代号时不出现——存量报告的证据串形状逐字节不变。
    if (rroAll.size > 1) channelParts += "rroMulti:" + rroAll.joinToString(",")
    if (idmap != null) channelParts += "idmap:$idmap"
    for (dir in OverlayDir.entries) {
        when {
            dirValues.containsKey(dir) -> channelParts += "${dir.channel}:${dirValues[dir] ?: "unknown"}"
            dir.channel in denied -> channelParts += "${dir.channel}:denied"
        }
    }
    // 顺序固定为 sku → soc：丢的时候从末尾丢，所以先丢 soc（更弱的那条旁证）。
    val sideParts = mutableListOf<String>()
    if (sku != null) sideParts += "sku:$sku"
    if (soc != null) sideParts += "soc:$soc"

    fun compose(sides: List<String>): String = (channelParts + sides + conflicts).joinToString(" / ")
    var evidence = compose(sideParts)
    while (evidence.length > overlayEvidenceMaxChars && sideParts.isNotEmpty()) {
        sideParts.removeAt(sideParts.lastIndex)
        evidence = compose(sideParts)
    }
    if (evidence.length > overlayEvidenceMaxChars) evidence = evidence.take(overlayEvidenceMaxChars)

    return OverlayReading(
        codename = codename?.second,
        evidence = evidence.ifEmpty { null },
        conflicts = conflicts,
        denied = denied,
        available = codename != null,
    )
}

// Kept for the callers that only have `maps`. It runs levels A and B, which is exactly
// the old single-pattern behaviour plus the blocklist; the capture path uses the full
// five-level reading below.
internal fun overlayDeviceCodename(maps: String?): String? =
    if (maps == null) null else overlayReading(maps).codename

// SafeReader.listNames stats the path first, so a denied directory comes back RESTRICTED
// while a missing one comes back UNAVAILABLE. Keeping the two apart matters: "cannot
// read" must not be reported as "nothing there".
private fun scanOverlayDir(dir: OverlayDir): DirScan {
    val listing = SafeReader.listNames(dir.path, overlayDirMaxEntries)
    if (listing.value != null) return DirScan.Names(listing.value)
    return if (listing.status == ValueStatus.RESTRICTED) DirScan.Denied else DirScan.Absent
}

private fun overlayDirScans(): Map<OverlayDir, DirScan> =
    OverlayDir.entries.associateWith(::scanOverlayDir)

private const val overlayEvidenceSource = "/proc/self/maps + /vendor|product|system_ext|odm/overlay"

private fun overlayCodenameReading(maps: ReadResult<String>, overlay: OverlayReading): ReadResult<String> = when {
    overlay.codename == null -> if (maps.value == null) maps else ReadResult(null, ValueStatus.UNAVAILABLE,
        maps.source, "maps 与四个 overlay 目录里都没有 AOSP 命名的 RRO 产品名。", ReadReason.NOT_REPORTED)
    maps.value == null -> ReadResult(overlay.codename, ValueStatus.AVAILABLE, overlayEvidenceSource)
    else -> maps.copy(value = overlay.codename)
}

private fun overlayEvidenceReading(overlay: OverlayReading): ReadResult<String> = when {
    overlay.available -> ReadResult(overlay.evidence, ValueStatus.AVAILABLE, overlayEvidenceSource)
    // "Could not read" is not "not there": an incomplete evidence trail must not be
    // reported as a clean image.
    overlay.denied.isNotEmpty() -> ReadResult(null, ValueStatus.RESTRICTED, overlayEvidenceSource,
        "部分通道被拒绝读取（${overlay.denied.joinToString("、")}），证据不完整，不能据此断言没有 overlay 记录。",
        ReadReason.ACCESS_DENIED)
    else -> ReadResult(null, ValueStatus.UNAVAILABLE, overlayEvidenceSource,
        "maps 与四个 overlay 目录都没有 AOSP 命名的 RRO 记录。", ReadReason.NOT_REPORTED)
}

// Field set 17 additions. Every item is an observation of this app process and
// carries its own status; one failed read never removes the others.
internal fun SectionBuilder.securityEnvironment(context: Context) {
    // One read of this process's maps serves both the injection scan and the overlay
    // product name; the node is large and must not be read twice per capture.
    val maps = SafeReader.node(SafeReader.Node.PROCESS_MAPS)
    observation("hookSignals", "Hook / 注入映射线索",
        maps.map(::hookSignals)
            .withNote("只扫描本应用进程 /proc/self/maps 的路径段，并排除 ART/JIT、图形栈等运行时创建的 memfd；" +
                "只代表本进程映射，不等于设备被注入。"))
    // Field set 23: the image's own build artifact, independent of every property.
    // Field set 25: the same reading also reports which of several redundant paths
    // answered. Both observations reuse this one maps read and this one directory
    // scan; the node is large and must never be read twice per capture.
    val overlay = overlayReading(maps.value, overlayDirScans(),
        SafeReader.property("ro.boot.hardware.sku").value,
        SafeReader.property("ro.product.soc.model").value ?: SafeReader.property("ro.board.platform").value)
    observation("overlayDeviceCodename", "系统 overlay 记录的产品代号",
        overlayCodenameReading(maps, overlay)
            .withNote("取自已映射的 framework RRO overlay 文件名（AOSP 按镜像构建的产品名生成），是构建产物而不是属性声明。" +
                "与 system.device 不一致时先核对改机工具、移植 ROM 或虚拟化环境；它同样不能单独证明硬件。"))
    // The directory scan is redundancy for the case where a module renames the
    // framework overlay only; it is not a new identity verdict.
    observation("overlayEvidence", "系统 overlay 多路径证据",
        overlayEvidenceReading(overlay)
            .withNote("依次尝试 maps 中的 framework RRO、其它 RRO idmap、vendor/product/system_ext/odm overlay 目录；" +
                "任一路径命中即给出代号，冲突时以 maps 为准。sku/soc 只作旁证，不参与代号。"))
    observation("tracerPid", "内核跟踪进程 PID",
        SafeReader.node(SafeReader.Node.PROCESS_STATUS).map(::tracerPid)
            .withNote("0 表示无跟踪方；非零表示内核记录了跟踪进程（调试器、Profiler 或注入框架都可能）。这是内核记录，不是攻击结论。"))
    // Field set 29. The same /proc/self/status read as tracerPid, but a separate observation:
    // they answer different questions, and one of them being unreadable must not take the
    // other with it (map() keeps the read failure, so a shared ReadResult would).
    //
    // The value goes out as the raw kernel hex string on purpose. Decoding it here would put
    // the capability names on the client, and the server would then be comparing two
    // vocabularies instead of one number.
    //
    // The note says "recorded, not judged" because that is what this row is. A user who reads
    // "capability boundary" and expects a verdict would otherwise take the near-universal
    // 0000000000000000 for a clean bill of health, when it is simply what zygote hands an app.
    observation("capBnd", "进程能力边界",
        SafeReader.node(SafeReader.Node.PROCESS_STATUS).map(::capBnd)
            .explainMissing(ReadReason.INVALID_VALUE,
                "/proc/self/status 可读，但其中的 CapBnd 行缺失或不是十六进制位图。")
            .withNote("内核给本进程的能力上限。应用进程由 zygote fork，能力边界被清空，" +
                "所以真机和模拟器上通常都是 0——0 表示受限，不是读取失败。" +
                "只有 init、zygote 和系统守护进程才持有很宽的能力集。" +
                "本项只记录内核事实，不参与判定。"))
    // Field set 32。内容之外的第二层：这几个文件到底是不是内核给的那个。
    //
    // 为什么单独一项而不是并进 cpuParts / cpuCapacity / cmaTotal：那三行是**读数**，
    // 这一行是「读数背后的文件对象」。混在一起会让下游没法回答「值对得上但文件不对」
    // 这种组合——而那恰好是 libc 投影唯一会留下的形状。
    observation("kernelProvenance", "内核通道文件身份",
        SafeReader.read("Os.open + Os.fstat + Os.stat（同源参照目录）",
            "5 组探针：/proc/cpuinfo、cpu0/4/7 的 cpu_capacity、/proc/meminfo；每组记 fstat 的 dev/ino/size/blocks、" +
                "stat(path) 的 dev/ino，以及同文件系统参照目录的 dev。") {
            KernelProvenance.probeAll()
        }.withNote("读数的出处，不是读数本身。用 memfd 冒充 /proc 时内容可以完全正确，" +
            "但 fstat 与 stat(path) 对不上。仍需经过 libc：只拦 open() 的投影挡得住，拦 fstat/stat 的要 native 探针。"))
    // 字段集 33。SELinux 策略里的厂商指纹。
    //
    // 为什么这条和内核通道并列而不是并进它们：那三条已经能被 libc 投影掉，
    // 而策略文件是编译进 vendor 分区的产物（类型名同时在 precompiled_sepolicy 与
    // selinuxfs 里，改一处 init 就起不来）。防护成本在对方那边，这才是它的价值。
    observation("selinuxVendorEvidence", "SELinux 策略厂商指纹",
        SafeReader.read("FileInputStream(/vendor/etc/selinux/*_contexts)",
            "T1 三个小文件：vendor_hwservice_contexts、vndservice_contexts、vendor_property_contexts，" +
                "合计约 17 KB。按固定词表统计厂商 token 次数，并上报实读文件数与字节数。") {
            com.sigmark.app.collector.SelinuxVendorEvidence.read()
        }.withNote("只读 context 文本，不上传策略本体。词表里 mali 是 ARM GPU（三星与联发科都用），" +
            "所以它只记数、不参与指认。文件读不到时是本项缺失，不代表策略干净。"))
    // 字段集 34。stat 报的长度与实际读到的字节数交叉校验。
    //
    // 它抓的是一个很具体的失误：libc 在 open() 处换了内容，忘了改 stat() 报的 st_size。
    // 成本是一次 stat + 一次读，实测在对方修复前 100% 命中、修复后归零——
    // 所以它不是永久判据，而是「改内容没改元数据」这个失误的探测器。
    //
    // 绝不套到 /proc 和 /sys：那些文件的 st_size 恒为 0 而内容非零，那是正确行为。
    observation("fileIntegrity", "文件长度与路径一致性",
        SafeReader.read("Os.stat + 逐字节读到 EOF",
            "5 个 vendor 静态文件的 stat 长度 vs 实际读出字节数；同时比 st_dev 是否与所在目录一致。") {
            val sizes = com.sigmark.app.collector.FileIntegrity.probeAll()
            val domains = com.sigmark.app.collector.FileIntegrity.probeDomains()
            // 两段拼成一条值：长度交叉校验 + inode 域校验。
            // 用 # 分隔而不是 ; 或 |：那两个已经是两段内部的字段分隔符。
            when {
                sizes == null && domains == null -> null
                else -> "sizes=" + (sizes ?: "") + "#domain=" + (domains?.let {
                    com.sigmark.app.collector.FileIntegrity.formatDomain(it)
                } ?: "")
            }
        }.withNote("两侧不一致说明读到的不是 stat 描述的那个对象。读失败记成未核对，不算不一致。" +
            "不含 /proc 与 /sys：那些文件长度恒为 0，套用会全体误报。"))
    observation("rootMountHints", "系统分区挂载线索",        SafeReader.node(SafeReader.Node.PROCESS_MOUNTINFO).map(::rootMountHints)
            .withNote("只识别 overlay 挂载到系统分区、/sbin 或 /debug_ramdisk 的 tmpfs、路径含 .magisk 的挂载；自定义 ROM 也可能出现 overlay。"))
    observation("rootManagerVisible", "可见的 Root 管理应用",
        SafeReader.read("PackageManager.queryIntentActivities(MAIN / LAUNCHER)",
            "只比对固定包名列表；受包可见性限制，none 不等于未安装。") {
            rootManagerCodes(context.packageManager.queryIntentActivities(
                Intent(Intent.ACTION_MAIN).addCategory(Intent.CATEGORY_LAUNCHER), 0)
                .mapNotNull { it.activityInfo?.packageName })
        })
    val uid = android.os.Process.myUid()
    // UserHandle.PER_USER_RANGE is not part of the public SDK; 100000 is its fixed AOSP value.
    val userId = uid / userRange
    val managed = runCatching {
        // isManagedProfile() is API 30+; older releases report the work profile as another user.
        if (userId == 0 || android.os.Build.VERSION.SDK_INT < 30) null
        else context.getSystemService(UserManager::class.java)?.isManagedProfile
    }.getOrNull()
    val dataDirPrefix = context.applicationInfo.dataDir.trimEnd('/').split('/').take(4).joinToString("/")
    observation("userProfile", "应用运行用户环境",
        SafeReader.read("Process.myUid / ApplicationInfo.dataDir",
            "uid=$uid · 数据目录前缀 $dataDirPrefix。owner = 用户 0；secondary = 双开、分身或多用户；managed = 工作资料。三者都不是恶意结论。") {
            userProfileCode(userId, managed)
        })
    var drmVendor: String? = null
    var drmVersion: String? = null
    val drm = SafeReader.read("MediaDrm(Widevine).getProperty(SECURITY_LEVEL)",
        "系统 DRM 声明，不是硬件证明。") {
        val mediaDrm = runCatching { MediaDrm(widevineUuid) }.getOrNull() ?: return@read null
        try {
            drmVendor = runCatching { mediaDrm.getPropertyString(MediaDrm.PROPERTY_VENDOR) }.getOrNull()
            drmVersion = runCatching { mediaDrm.getPropertyString(MediaDrm.PROPERTY_VERSION) }.getOrNull()
            drmSecurityLevel(runCatching { mediaDrm.getPropertyString(securityLevelProperty) }.getOrNull())
        } finally { runCatching { mediaDrm.release() } }
    }
    val vendorText = drmVendor?.takeIf { it.isNotBlank() }
    val versionText = drmVersion?.takeIf { it.isNotBlank() }
    val drmDetails = listOfNotNull(
        when {
            drm.value != null -> "Widevine vendor=${vendorText ?: "未报告"} · version=${versionText ?: "未报告"}。"
            vendorText != null -> "Widevine vendor=$vendorText · version=${versionText ?: "未报告"}；未取得 L1/L2/L3 等级。"
            else -> "未能打开 Widevine DRM 或系统未声明 L1/L2/L3。"
        },
        "系统 DRM 声明，不是硬件证明；L3 只表示软件级密钥保护，不等于模拟器。",
    )
    observation("drmSecurityLevel", "系统 DRM 密钥保护级别", drm.copy(detail = drmDetails.joinToString(" ")))
    observation("verityMode", "dm-verity 启动模式",
        SafeReader.property(SafeReader.Property.VERITY_MODE)
            .decodeProperty({ it.trim().lowercase(Locale.ROOT).takeIf { value -> verityModePattern.matches(value) } },
                "启动属性存在但不是合法的小写标记。")
            .withNote("来自一次属性快照；未设置时为系统未上报，不能写成已关闭。"))
    observation("buildDebuggable", "系统可调试构建声明",
        SafeReader.property(SafeReader.Property.DEBUGGABLE)
            .decodeProperty({ flagLabel(it) }, "属性值不是 0/1。")
            .withNote("来自 ro.debuggable 属性快照；与当前 APK 的可调试标志不是同一件事。"))
    value("androidIdSha256", "ANDROID_ID 摘要（仅本机）", "Settings.Secure.ANDROID_ID / SHA-256",
        "保存摘要而非原值；不上传；用于同机多次采样比对。") {
        Settings.Secure.getString(context.contentResolver, Settings.Secure.ANDROID_ID)
            ?.takeIf { it.isNotBlank() }?.toByteArray(Charsets.UTF_8)?.sha256Hex()?.let { "sha256:$it" }
    }
}
