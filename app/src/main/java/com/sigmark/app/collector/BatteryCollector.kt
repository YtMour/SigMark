package com.sigmark.app.collector

// 电池采集器：系统电量广播、BatteryManager 属性、sysfs 驱动温度与省电/热状态。
// 拆出来的理由：这里的每一条都要区分「广播没给」「接口不支持」「值越界」三种缺失原因，
// 降级链比别的域都长；和显示、传感器挤在一起时根本看不出这条链属于谁。
// 分段只是把语句收进函数，顺序与原实现逐行一致。

import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.os.BatteryManager
import android.os.Build
import android.os.PowerManager
import com.sigmark.app.model.ReadReason
import java.util.Locale

internal object BatteryCollector : DeviceCollector {
    override val key = "battery"
    override val title = "电池"
    override fun collect(context: Context) = section(key, title) {
        val intent = context.registerReceiver(null, IntentFilter(Intent.ACTION_BATTERY_CHANGED))
        fun extra(name: String) = intent?.getIntExtra(name, Int.MIN_VALUE)?.takeIf { it != Int.MIN_VALUE }
        presenceFields(intent, ::extra)
        levelFields(::extra)
        driverTemperatureFields(context, key, extra(BatteryManager.EXTRA_TEMPERATURE))
        voltageFields(::extra)
        energyFields(context, ::extra)
        currentFields(context, ::extra)
    }
}

// 存在状态与循环次数：第 1 段。字段缺失不代表无电池。
private fun SectionBuilder.presenceFields(intent: Intent?, extra: (String) -> Int?) {
    value("present", "电池存在状态", "BatteryManager.EXTRA_PRESENT", "仅使用广播明确返回的值，字段缺失不代表无电池。") {
        intent?.takeIf { it.hasExtra(BatteryManager.EXTRA_PRESENT) }
            ?.let { if (it.getBooleanExtra(BatteryManager.EXTRA_PRESENT, false)) "yes" else "no" }
    }
    val cycleSource = "BatteryManager.EXTRA_CYCLE_COUNT"
    val cycle = if (Build.VERSION.SDK_INT >= 34) SafeReader.read(cycleSource, "Android 上报的充放电循环次数，不是插拔或充电会话次数。") {
        val raw = extra(BatteryManager.EXTRA_CYCLE_COUNT)
        raw?.takeIf { it in 0..99_999 }?.toString()
    }.explainMissing(ReadReason.NOT_REPORTED, "广播未提供有效循环次数。")
    else SafeReader.missing(cycleSource, ReadReason.INTERFACE_UNSUPPORTED, "公开循环次数字段需要 API 34。")
    observation("cycleCount", "电池循环次数", cycle)
}

// 电量与供电状态：第 2 段。
private fun SectionBuilder.levelFields(extra: (String) -> Int?) {
    value("level", "电量", "ACTION_BATTERY_CHANGED") {
        val level = extra(BatteryManager.EXTRA_LEVEL)
        val scale = extra(BatteryManager.EXTRA_SCALE)
        if (level == null || scale == null || scale <= 0 || level !in 0..scale) null else "${level.toLong() * 100 / scale}%"
    }
    value("status", "充电状态", "BatteryManager.EXTRA_STATUS") {
        when (extra(BatteryManager.EXTRA_STATUS)) {
            BatteryManager.BATTERY_STATUS_CHARGING -> "充电中"
            BatteryManager.BATTERY_STATUS_DISCHARGING -> "放电中"
            BatteryManager.BATTERY_STATUS_FULL -> "已充满"
            BatteryManager.BATTERY_STATUS_NOT_CHARGING -> "未充电"
            else -> null
        }
    }
    value("plugged", "电源类型", "BatteryManager.EXTRA_PLUGGED") {
        when (extra(BatteryManager.EXTRA_PLUGGED)) {
            BatteryManager.BATTERY_PLUGGED_AC -> "交流电"
            BatteryManager.BATTERY_PLUGGED_USB -> "USB"
            BatteryManager.BATTERY_PLUGGED_WIRELESS -> "无线充电"
            0 -> "未接电源"
            else -> null
        }
    }
    value("temperature", "电池温度", "BatteryManager.EXTRA_TEMPERATURE") {
        extra(BatteryManager.EXTRA_TEMPERATURE)?.let { String.format(Locale.US, "%.1f °C", it / 10.0) }
    }
}

// 驱动温度（sysfs）：第 3 段。公开温度读到时作为对照写进备注。
private fun SectionBuilder.driverTemperatureFields(context: Context, group: String, publicTemperature: Int?) {
    SysfsField.entries.filter { it.group == group }.forEach { field ->
        val reading = readSysfs(field, Build.VERSION.SDK_INT)
        observation(field.key, field.label, if (reading.value == null && field == SysfsField.BATTERY_TEMP)
            reading.withNote("依次尝试 /sys/class/power_supply/battery/temp 与 /sys/class/power_supply/bms/temp，均未取得驱动温度。" +
                "公开温度 battery.temperature ${if (publicTemperature != null) "已取得，可作对照。" else "也未取得。"}")
        else reading)
    }
}

// 电压与健康：第 4 段。
private fun SectionBuilder.voltageFields(extra: (String) -> Int?) {
    value("voltage", "电池电压", "BatteryManager.EXTRA_VOLTAGE") {
        extra(BatteryManager.EXTRA_VOLTAGE)?.let { "$it mV" }
    }
    value("health", "电池健康状态", "BatteryManager.EXTRA_HEALTH") {
        when (extra(BatteryManager.EXTRA_HEALTH)) {
            BatteryManager.BATTERY_HEALTH_GOOD -> "良好"
            BatteryManager.BATTERY_HEALTH_OVERHEAT -> "过热"
            BatteryManager.BATTERY_HEALTH_DEAD -> "失效"
            BatteryManager.BATTERY_HEALTH_OVER_VOLTAGE -> "过压"
            else -> null
        }
    }
}

// 容量、电荷与能量：第 5 段。
private fun SectionBuilder.energyFields(context: Context, extra: (String) -> Int?) {
    val manager = context.getSystemService(BatteryManager::class.java)
    val capacity = SafeReader.firstAvailable(
        { SafeReader.read("BatteryManager.BATTERY_PROPERTY_CAPACITY") {
            manager?.getIntProperty(BatteryManager.BATTERY_PROPERTY_CAPACITY)?.takeIf { it in 0..100 }?.let { "$it%" }
        } },
        { SafeReader.read("ACTION_BATTERY_CHANGED.level / scale", "电量属性未提供时使用系统电量广播。") {
            val level = extra(BatteryManager.EXTRA_LEVEL)
            val scale = extra(BatteryManager.EXTRA_SCALE)
            if (scale != null && scale > 0 && level != null && level in 0..scale) "${level.toLong() * 100 / scale}%" else null
        } },
    )
    observation("capacityPercent", "系统电量百分比", capacity)
    val charge = SafeReader.read("BatteryManager.BATTERY_PROPERTY_CHARGE_COUNTER", "µAh 换算为 mAh；不是设计容量。") {
        manager?.getIntProperty(BatteryManager.BATTERY_PROPERTY_CHARGE_COUNTER)?.takeIf { it >= 0 }
    }
    observation("chargeCounter", "剩余电荷", charge.map { String.format(Locale.ROOT, "%.1f mAh", it / 1000.0) })
    val energy = "BatteryManager.BATTERY_PROPERTY_ENERGY_COUNTER"
    observation("energyCounter", "剩余能量", batteryReading(energy,
        SafeReader.read(energy, "nWh 换算为 Wh。") { manager?.getLongProperty(BatteryManager.BATTERY_PROPERTY_ENERGY_COUNTER) },
        Long.MIN_VALUE, 0L..Long.MAX_VALUE, "能量接口返回不支持哨兵值。剩余电荷 mAh 是独立参数，不是能量 Wh。"
    ) { String.format(Locale.ROOT, "%.2f Wh", it / 1e9) })
    estimateEnergyWh(charge.value, extra(BatteryManager.EXTRA_VOLTAGE))?.let { wh ->
        value("energyEstimate", "剩余能量粗估（本机）", "CHARGE_COUNTER × ACTION_BATTERY_CHANGED.voltage",
            "剩余电荷乘采样电压，仅供参考；电压会变化，结果不等同于能量计，也不上传。") {
            String.format(Locale.ROOT, "约 %.2f Wh", wh)
        }
    }
}

// 电流与系统电源策略：第 6 段。
private fun SectionBuilder.currentFields(context: Context, extra: (String) -> Int?) {
    val manager = context.getSystemService(BatteryManager::class.java)
    val average = "BatteryManager.BATTERY_PROPERTY_CURRENT_AVERAGE"
    observation("currentAverage", "平均充放电电流", batteryReading(average,
        SafeReader.read(average, "µA 换算为 mA，保留正负号。") { manager?.getIntProperty(BatteryManager.BATTERY_PROPERTY_CURRENT_AVERAGE)?.toLong() },
        Int.MIN_VALUE.toLong(), -30_000_000L..30_000_000L, "系统未提供平均电流属性；可查看独立的瞬时电流读数。"
    ) { String.format(Locale.ROOT, "%.1f mA", it / 1000.0) })
    value("current", "充放电电流", "BatteryManager.BATTERY_PROPERTY_CURRENT_NOW",
        "Android API 以 µA 返回，显示为 mA； |电流| 超过 30 A 的异常样本不展示，不改写正负号。") {
        manager?.getIntProperty(BatteryManager.BATTERY_PROPERTY_CURRENT_NOW)
            ?.takeIf { it in -30_000_000..30_000_000 }?.let {
                String.format(Locale.US, "%.1f mA", it / 1000.0)
            }
    }
    value("powerSaver", "省电模式", "PowerManager.isPowerSaveMode") {
        context.getSystemService(PowerManager::class.java)?.isPowerSaveMode?.let { if (it) "开启" else "关闭" }
    }
    if (Build.VERSION.SDK_INT >= 29) value("thermalStatus", "系统热状态", "PowerManager.currentThermalStatus",
        "系统热管理分级，不代表 CPU 温度。") {
        context.getSystemService(PowerManager::class.java)?.currentThermalStatus?.let { state ->
            listOf("正常", "轻度", "中度", "严重", "临界", "紧急", "关机保护").getOrNull(state)
        }
    }
}
