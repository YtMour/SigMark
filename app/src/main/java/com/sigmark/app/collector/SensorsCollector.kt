package com.sigmark.app.collector

// 传感器采集器：按 Android 公开类型列一遍，再逐条描述量程、分辨率与上报模式。
// 拆出来的理由：它只依赖 SensorManager 与 HardwareObservations 里的两个扩展函数，
// 和同文件的电池 / 显示没有任何共享状态；混在一起时「传感器数量」这一行
// 会被淹没在电池读数中间。

import android.content.Context
import android.hardware.Sensor
import android.hardware.SensorManager

internal object SensorsCollector : DeviceCollector {
    override val key = "sensors"
    override val title = "传感器"
    override fun collect(context: Context) = section(key, title) {
        val list = SafeReader.read("SensorManager.getSensorList") { context.getSystemService(SensorManager::class.java)?.getSensorList(Sensor.TYPE_ALL) }
        val sensors = list.value
        observation("count", "传感器数量", list.map { it.size.toString() })
        sensorObservations(list)
        value("typeWakeupSummary", "传感器类型与唤醒能力", "SensorManager.getSensorList / Sensor.isWakeUpSensor",
            "格式为 Android 类型编号:公开条目数/可唤醒条目数，最多列出 24 类。") {
            sensors?.map { it.type to it.isWakeUpSensor }?.let(::sensorTypeWakeupSummary)
        }
        sensors?.forEachIndexed { index, sensor ->
            value("sensor_$index", sensor.name, "SensorManager.getSensorList(TYPE_ALL)",
                "最小延迟为采样能力；0 µs 可能表示按变化触发。量程和分辨率单位依传感器类型。") {
                "${sensor.vendor} · ${sensor.stringType} (${sensor.type}) · 版本 ${sensor.version}\n" +
                    "量程 ${sensor.maximumRange} · 分辨率 ${sensor.resolution} · 功耗 ${sensor.power} mA · 最小延迟 ${sensor.minDelay} µs"
            }
        }
    }
}