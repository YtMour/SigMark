package com.sigmark.app.collector

// 屏幕与显示采集器：分辨率、密度、刷新率、显示模式、HDR、可见显示器与估算尺寸。
// 拆出来的理由：显示域只依赖 DisplayManager 与资源度量，
// 与电池 / 传感器域没有交叉，独立成文件后每个域的读数一目了然。

import android.content.Context
import android.hardware.display.DisplayManager
import java.util.Locale

internal object DisplayCollector : DeviceCollector {
    override val key = "display"
    override val title = "屏幕与显示"
    override fun collect(context: Context) = section(key, title) {
        val metrics = context.resources.displayMetrics
        val config = context.resources.configuration
        val display = context.getSystemService(DisplayManager::class.java)?.getDisplay(0)
        value("resolution", "当前显示模式分辨率", "Display.mode") {
            display?.mode?.let { "${it.physicalWidth} × ${it.physicalHeight}" }
        }
        value("densityDpi", "应用显示密度", "DisplayMetrics.densityDpi") { "${metrics.densityDpi} dpi" }
        value("density", "密度缩放", "DisplayMetrics.density") { "${metrics.density}×" }
        value("fontScale", "字体缩放", "Configuration.fontScale") { "${config.fontScale}×" }
        value("refresh", "当前刷新率", "Display.refreshRate") {
            display?.refreshRate?.let { String.format(Locale.US, "%.1f Hz", it) }
        }
        value("modes", "支持的显示模式", "Display.supportedModes") {
            display?.supportedModes?.map {
                String.format(Locale.US, "%d×%d @ %.1f Hz", it.physicalWidth, it.physicalHeight, it.refreshRate)
            }?.distinct()?.joinToString("；")
        }
        value("hdr", "HDR 能力", "Display.hdrCapabilities", "显示器公开的 HDR 类型，不等于当前内容正在以 HDR 播放。") {
            display?.hdrCapabilities?.supportedHdrTypes?.map {
                when (it) { 1 -> "Dolby Vision"; 2 -> "HDR10"; 3 -> "HLG"; 4 -> "HDR10+"; else -> "类型 $it" }
            }?.let { if (it.isEmpty()) "未声明支持" else it.distinct().joinToString(" / ") }
        }
        value("wideGamut", "广色域", "Display.isWideColorGamut") { display?.isWideColorGamut?.let { yesNo(it) } }
        value("visibleDisplays", "可见显示器", "DisplayManager.getDisplays", "仅应用可见的显示，不等于物理屏幕数量。") {
            context.getSystemService(DisplayManager::class.java)?.displays?.let { displays ->
                if (displays.isEmpty()) "无可见显示" else displays.joinToString("\n") {
                    val mode = it.mode
                    "${if (it.displayId == 0) "默认显示" else "附加显示"} · ${mode.physicalWidth}×${mode.physicalHeight} · ${mode.refreshRate} Hz"
                }
            }
        }
        value("sizeEstimate", "屏幕尺寸（估算）", "Display.mode / DisplayMetrics.xdpi,ydpi", "由系统 DPI 标定推算，不是实测尺寸。") {
            val mode = display?.mode ?: return@value null
            val x = metrics.xdpi.takeIf { it.isFinite() && it in 30f..1500f } ?: return@value null
            val y = metrics.ydpi.takeIf { it.isFinite() && it in 30f..1500f } ?: return@value null
            String.format(Locale.ROOT, "%.1f 英寸", kotlin.math.hypot(mode.physicalWidth / x.toDouble(), mode.physicalHeight / y.toDouble()))
        }
    }
}