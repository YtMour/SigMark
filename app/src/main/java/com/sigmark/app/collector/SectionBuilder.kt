package com.sigmark.app.collector

// 采集区构建器：SectionBuilder、section() 入口，以及跨域共用的数值换算。
// 拆出来的理由：这几样是所有采集器都要用的工具，原来压在 DeviceCollectors.kt 顶部，
// 改任何一个采集域都得在同一个文件里跨 500 行回来找工具函数。

import com.sigmark.app.model.DeviceInfoItem
import com.sigmark.app.model.DeviceSection
import com.sigmark.app.model.ReadReason
import com.sigmark.app.model.normalizeValue
import java.util.Locale

internal class SectionBuilder(private val key: String, private val title: String) {
    private val items = mutableListOf<DeviceInfoItem>()

    fun value(key: String, label: String, source: String, note: String? = null, block: () -> String?) {
        items += SafeReader.read(source, note) { normalizeValue(block()) }.item(key, label)
    }

    fun observation(key: String, label: String, result: ReadResult<String>) {
        items += result.item(key, label)
    }

    fun add(items: List<DeviceInfoItem>) { this.items += items }

    fun build() = DeviceSection(key, title, items.toList())
}

internal fun section(key: String, title: String, block: SectionBuilder.() -> Unit): DeviceSection =
    SectionBuilder(key, title).apply(block).build()

internal fun bytes(value: Long): String = String.format(Locale.US, "%.2f GiB", value / 1073741824.0)

internal fun batteryReadingReason(value: Long, sentinel: Long, range: LongRange): ReadReason? = when {
    value == sentinel -> ReadReason.INTERFACE_UNSUPPORTED
    value !in range -> ReadReason.INVALID_VALUE
    else -> null
}

internal fun estimateEnergyWh(chargeMicroAh: Int?, voltageMv: Int?): Double? {
    if (chargeMicroAh == null || chargeMicroAh !in 1..30_000_000 || voltageMv == null || voltageMv !in 1000..15000) return null
    return chargeMicroAh / 1e6 * (voltageMv / 1000.0)
}

// 电池采集器的两处「系统属性 → 带单位的读数」共用这一条降级链：
// 哨兵值 → INTERFACE_UNSUPPORTED，越界 → INVALID_VALUE，否则按 format 格式化。
internal fun batteryReading(source: String, raw: ReadResult<Long>, sentinel: Long, range: LongRange,
    unsupported: String, format: (Long) -> String): ReadResult<String> {
    val reason = raw.value?.let { batteryReadingReason(it, sentinel, range) }
    return when (reason) {
        ReadReason.INTERFACE_UNSUPPORTED -> SafeReader.missing(source, reason, unsupported)
        ReadReason.INVALID_VALUE -> SafeReader.missing(source, reason, "接口返回的数值不在有效范围内。")
        else -> raw.map(format)
    }
}
