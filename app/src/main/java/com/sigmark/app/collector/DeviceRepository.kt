package com.sigmark.app.collector

// 采集调度：把 12 个采集域按固定顺序跑一遍，并逐组回报进度。
// 拆出来的理由：DeviceCollectors.kt 原来只有两件事——声明契约（已按域拆走）和这个循环。
// 剩下的这个循环才是「谁在采、采到第几组、某一组炸了怎么办」的全部现场，
// 单独放一个文件，改动采集顺序时不用再穿过 500 行接口声明。

import android.content.Context
import com.sigmark.app.model.DeviceInfoItem
import com.sigmark.app.model.DeviceSection
import com.sigmark.app.model.DeviceSnapshot
import com.sigmark.app.model.ValueStatus

class DeviceRepository(private val context: Context) {
    private val collectors: List<DeviceCollector> = listOf(
        SystemCollector, CpuCollector, MemoryCollector, DisplayCollector,
        BatteryCollector, SensorsCollector, NetworkCollector, CellularCollector,
        RuntimeCollector, MediaCollector, EnvironmentCollector, AppCollector,
    )

    // onProgress 在**每个采集组开始之前**回调一次：(已完成数, 总数, 该组标题)。
    //
    // 为什么需要它：整次采集里最慢的就是这个循环（12 个组、275 项），而调用方原来只有
    // 「阶段 1」这一个粗粒度状态，全程不动。用户看到的是界面停在「正在采集」半分钟，
    // 无法区分「在干活」和「卡死了」——这是真实的可用性缺陷，不是美观问题。
    //
    // 回调放在 try 外面、循环体内第一句：某个采集器抛异常时，进度也要继续往下走，
    // 否则界面会停在那个组上，反而更像卡死。
    suspend fun collect(
        refreshRadio: Boolean = false,
        onProgress: ((done: Int, total: Int, title: String) -> Unit)? = null,
    ): DeviceSnapshot {
        // One getprop call per collection; individual reads fall back to their key.
        PropertySnapshot.refresh()
        val capturedAt = System.currentTimeMillis()
        val access = collectionContext(com.sigmark.app.CollectionAccess.read(context))
        val total = collectors.size
        var done = 0
        return DeviceSnapshot(capturedAt, collectors.map { collector ->
        onProgress?.invoke(done, total, collector.title)
        done += 1
        try {
            if (collector === CellularCollector && refreshRadio)
                CellularCollector.collect(context, CellularCollector.requestUpdate(context))
            else collector.collect(context).let { section ->
                if (section.key == "environment") section.copy(items = section.items + access) else section
            }
        } catch (e: kotlinx.coroutines.CancellationException) {
            throw e
        } catch (e: Exception) {
            DeviceSection(collector.key, collector.title, listOf(DeviceInfoItem(
                "collectorError", "采集器状态", null, collector.javaClass.simpleName,
                if (e is SecurityException) ValueStatus.RESTRICTED else ValueStatus.ERROR,
                e.javaClass.simpleName,
            )))
        }
        })
    }
}
