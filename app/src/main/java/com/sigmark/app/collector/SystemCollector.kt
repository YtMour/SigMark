package com.sigmark.app.collector

// 系统采集器：Android 版本、构建字段、系统特性声明、SELinux 与 ROM 线索。
// 拆出来的理由：这是原来 DeviceCollectors.kt 里最大的一块（134 行），
// 而它和「内核 / 内存 / 显示」没有共享任何状态，只是共用了 SectionBuilder。
// 段与段之间只是收进函数，语句顺序与原实现逐行一致。

import android.content.Context
import android.content.pm.PackageManager
import android.os.Build
import android.os.SystemClock
import com.sigmark.app.lan.RomArtifact
import com.sigmark.app.model.ReadReason
import com.sigmark.app.model.ValueStatus
import com.sigmark.app.model.normalizeValue
import java.util.Locale

internal object SystemCollector : DeviceCollector {
    override val key = "system"
    override val title = "系统与固件"
    override fun collect(context: Context) = section(key, title) {
        versionFields(context)
        buildFields()
        declarationFields()
        identityFields()
        bootFields()
        romLayers()
    }
}

// 版本与系统声明：第 1 段，含 GNSS 能力声明。
private fun SectionBuilder.versionFields(context: Context) {
    value("release", "Android 版本", "Build.VERSION.RELEASE") { Build.VERSION.RELEASE }
    value("api", "API 级别", "Build.VERSION.SDK_INT") { Build.VERSION.SDK_INT.toString() }
    value("patch", "安全补丁", "Build.VERSION.SECURITY_PATCH") { Build.VERSION.SECURITY_PATCH }
    add(SecurityObservations.system(context))
    if (Build.VERSION.SDK_INT >= 31) {
        value("socModel", "SoC 型号", "Build.SOC_MODEL") { Build.SOC_MODEL }
        value("socManufacturer", "SoC 厂商", "Build.SOC_MANUFACTURER") { Build.SOC_MANUFACTURER }
    }
    value("declaredCapabilities", "系统声明能力", "PackageManager.hasSystemFeature", "ROM 声明，实际功能仍需真机验证。") {
        val pm = context.packageManager
        listOf(
            PackageManager.FEATURE_NFC to "NFC",
            PackageManager.FEATURE_BLUETOOTH_LE to "BLE",
            PackageManager.FEATURE_WIFI_RTT to "Wi-Fi RTT",
            PackageManager.FEATURE_SENSOR_GYROSCOPE to "陀螺仪",
            PackageManager.FEATURE_USB_HOST to "USB Host",
        ).joinToString(" / ") { (feature, name) -> "$name ${if (pm.hasSystemFeature(feature)) "已声明" else "未声明"}" }
    }
    value("interfaceCapabilities", "设备接口声明", "PackageManager.hasSystemFeature",
        "NFC、GNSS（GPS）、USB 主机及配件模式的声明；none 表示这四项均未声明。未探测设备标识或接口是否可用。") {
        val pm = context.packageManager
        listOf(
            PackageManager.FEATURE_NFC to "nfc",
            PackageManager.FEATURE_LOCATION_GPS to "gnss",
            PackageManager.FEATURE_USB_HOST to "usb_host",
            PackageManager.FEATURE_USB_ACCESSORY to "usb_accessory",
        ).filter { (feature, _) -> pm.hasSystemFeature(feature) }.joinToString(" / ") { it.second }.ifEmpty { "none" }
    }
    gnssObservations(context)
}

// 构建字段：第 2 段。这一组全部来自 Build.* ，取值即声明值。
private fun SectionBuilder.buildFields() {
    value("fingerprint", "构建指纹", "Build.FINGERPRINT", "应用进程视角；可能与 ADB 属性不同") { Build.FINGERPRINT }
    value("buildId", "构建 ID", "Build.ID") { Build.ID }
    value("display", "构建显示名", "Build.DISPLAY") { Build.DISPLAY }
    value("incremental", "增量构建号", "Build.VERSION.INCREMENTAL") { Build.VERSION.INCREMENTAL }
    value("buildTime", "构建时间", "Build.TIME", "UTC；应用进程视角。") {
        Build.TIME.takeIf { it > 0 }?.let { java.time.Instant.ofEpochMilli(it).toString() }
    }
    value("buildUser", "构建用户", "Build.USER") { Build.USER }
    value("buildHost", "构建主机", "Build.HOST") { Build.HOST }
    value("board", "主板代号", "Build.BOARD") { Build.BOARD }
}

// 只读属性声明：第 3 段。
private fun SectionBuilder.declarationFields() {
    // These are declarations under the ordinary app identity. BOARD is not a
    // platform identifier and HARDWARE is not a boot hardware identifier.
    fun declaredProperty(itemKey: String, property: String, label: String, pattern: Regex, lowercase: Boolean, note: String) {
        observation(itemKey, label, SafeReader.property(property).map { raw ->
            val text = raw.trim()
            val normalized = if (lowercase) text.lowercase(Locale.ROOT) else text
            normalized.takeIf { pattern.matches(it) }
        }.let { reading ->
            reading.copy(detail = listOfNotNull(reading.detail, note).joinToString(" "))
        })
    }
    declaredProperty("boardPlatform", "ro.board.platform", "平台代号声明", Regex("[a-z0-9_.-]{1,32}"), true,
        "只读平台声明，与 Build.BOARD 的含义不同，保留原值，不据此判断冲突。")
    declaredProperty("bootHardware", "ro.boot.hardware", "启动硬件声明", Regex("[a-z0-9_.-]{1,32}"), true,
        "只读启动硬件声明，与 Build.HARDWARE 的含义不同，保留原值。")
    declaredProperty("hardwareSku", "ro.boot.hardware.sku", "启动硬件 SKU", Regex("[A-Za-z0-9._-]{1,32}"), false,
        "与 Build.SKU（API 31+）核对同一声明，可能共享底层数据。")
    // A bootloader-supplied flag, read with the app's own identity. Emulators often
    // leave it set while clearing the more famous ro.kernel.qemu, so it is worth
    // reading even though it is a single property an adversary can also delete:
    // "1" is direct evidence, an empty value is only "not reported", never "clean".
    declaredProperty("bootQemu", "ro.boot.qemu", "QEMU 启动标记", Regex("[01]"), false,
        "模拟器常自曝此属性；真机为空。单个属性可被 resetprop 删除，读到空值只表示未报告，不表示不是模拟器。")
    // DMI and virtio are not properties, so an adversary cannot edit them with setprop
    // or resetprop: one is a firmware table the kernel either registers or does not, the
    // other is the set of drivers the running kernel actually loaded. That is why they
    // sit above the property channel in strength, even though they are cheaper to read.
    observation("dmiIdentity", "DMI 固件标识", SafeReader.dmiIdentity())
    observation("virtualModules", "虚拟化驱动模块", SafeReader.virtualDeviceModules())
    if (Build.VERSION.SDK_INT >= 31) value("sku", "硬件 SKU", "Build.SKU") { Build.SKU }
    observation("baseOs", "基础系统版本", SafeReader.firstAvailable(
        { SafeReader.read("Build.VERSION.BASE_OS", "OEM 可选字段。") { normalizeValue(Build.VERSION.BASE_OS) } },
        { SafeReader.property(SafeReader.Property.BASE_OS) },
    ).let { reading ->
        val source = "Build.VERSION.BASE_OS / getprop ro.build.version.base_os"
        val qualified = reading.copy(source = source).explainMissing(ReadReason.OPTIONAL_UNSET,
            "OEM 可选字段，当前 ROM 未提供。Android 版本见上方独立字段。")
        if (reading.value != null) qualified.copy(detail = "优先 Build.VERSION.BASE_OS，为空时回退 getprop ro.build.version.base_os。")
        else qualified
    })
}

// 设备身份字段：第 4 段。
private fun SectionBuilder.identityFields() {
    value("type", "构建类型", "Build.TYPE") { Build.TYPE }
    value("tags", "构建标签", "Build.TAGS") { Build.TAGS }
    value("manufacturer", "制造商", "Build.MANUFACTURER") { Build.MANUFACTURER }
    value("brand", "品牌", "Build.BRAND") { Build.BRAND }
    value("model", "型号", "Build.MODEL", "应用进程视角") { Build.MODEL }
    value("device", "设备代号", "Build.DEVICE", "应用进程视角") { Build.DEVICE }
    val identityNote = "当前 App 读取的只读属性；与 Build 核对同一声明，不是独立身份证据。"
    observation("propertyModel", "型号属性",
        SafeReader.property(SafeReader.Property.PRODUCT_MODEL)
            .decodeProperty({ decodeProductIdentity(it, productModelPattern) }, "型号属性格式无效。").withNote(identityNote))
    observation("propertyDevice", "设备代号属性",
        SafeReader.property(SafeReader.Property.PRODUCT_DEVICE)
            .decodeProperty({ decodeProductIdentity(it, productDevicePattern) }, "设备代号属性格式无效。").withNote(identityNote))
    value("product", "产品代号", "Build.PRODUCT") { Build.PRODUCT }
}

// Bootloader 与开机时长：第 5 段。
private fun SectionBuilder.bootFields() {
    observation("bootloader", "Bootloader", SafeReader.firstAvailable(
        { SafeReader.read("Build.BOOTLOADER") { normalizeValue(Build.BOOTLOADER) } },
        { SafeReader.property(SafeReader.Property.BOOTLOADER) },
    ).let { reading ->
        val source = "Build.BOOTLOADER / getprop ro.bootloader"
        val qualified = reading.copy(source = source).explainMissing(ReadReason.OPTIONAL_UNSET,
            "当前 ROM 未向应用提供 Bootloader 版本。")
        if (reading.value != null) qualified.copy(detail = "优先 Build.BOOTLOADER，为空时回退 getprop ro.bootloader。")
        else qualified
    })
    value("uptime", "开机时长", "SystemClock.elapsedRealtime") {
        val minutes = SystemClock.elapsedRealtime() / 60_000
        "${minutes / 1440} 天 ${minutes % 1440 / 60} 小时 ${minutes % 60} 分钟"
    }
}

// SELinux、ROM 线索与 ROM 产物声明：第 6 段。
private fun SectionBuilder.romLayers() {
    add(SelinuxProbe.collect())
    val hint = SafeReader.firstAvailable(*listOf(SafeReader.Property.HYPEROS, SafeReader.Property.MIUI,
        SafeReader.Property.COLOR_OS, SafeReader.Property.COLOR_OS_ALT, SafeReader.Property.ONE_UI)
        .map { property -> { SafeReader.property(property) } }.toTypedArray())
    observation("romHint", "ROM 版本线索", if (hint.value != null)
        hint.copy(detail = "厂商属性，仅反映当前应用读取结果。") else hint)
    // ROM 产物哈希：声明值，不是读取值。source 里直接写「declared」，因为这一行最容易
    // 被后来的人误读成「App 读到了 ROM 包的哈希」——那在 Android 上根本不可能。
    val artifact = RomArtifact.declare(RomArtifact.injection())
    observation("romArtifactSha256", "ROM 产物 SHA-256", ReadResult(
        artifact.value,
        if (artifact.value != null) ValueStatus.AVAILABLE else ValueStatus.UNAVAILABLE,
        "declared:build-pipeline",
        detail = when (artifact.reason) {
            "INVALID_VALUE" -> "构建期注入的 SIGMARK_ROM_ARTIFACT_SHA256 不是 64 位小写十六进制，已按无效值上报。"
            else -> "构建时未注入 SIGMARK_ROM_ARTIFACT_SHA256；App 不读取 ROM 包本身，所以这里没有可报的值。"
        },
        reason = when (artifact.reason) {
            "INVALID_VALUE" -> ReadReason.INVALID_VALUE
            else -> ReadReason.OPTIONAL_UNSET
        },
    ))
}

private val productModelPattern = Regex("""[\p{L}\p{N} ._+()\-]{1,91}""")
private val productDevicePattern = Regex("""[A-Za-z0-9_.-]{1,64}""")
internal fun decodeProductIdentity(raw: String, pattern: Regex): String? =
    com.sigmark.app.security.usableIdentity(raw)?.takeIf(pattern::matches)
