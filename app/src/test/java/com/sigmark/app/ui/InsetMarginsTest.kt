package com.sigmark.app.ui

import org.junit.Assert.assertEquals
import org.junit.Test

// BL26（V3-W4）：边距文本的纯格式化与来源标签。
//
// 真机系统栏占 254 px，报告却 75 份全 0——旧读法拿 Compose 的 insets holder
// 直接取值，holder 没被窗口派发时就是全零。现在平台路径
// （currentWindowMetrics.windowInsets）优先，这条格式化是两条路径共用的，
// 单测钉形状与来源标签：来源必须指着真正读过的那个 API。
class InsetMarginsTest {
    @Test
    fun marginsReadLeftTopRightBottomInPx() {
        assertEquals("左 0 · 上 254 · 右 0 · 下 0 px", insetMarginsText(0, 254, 0, 0))
    }

    @Test
    fun negativeInsetsKeepTheirSign() {
        assertEquals("左 -1 · 上 0 · 右 0 · 下 0 px", insetMarginsText(-1, 0, 0, 0))
    }

    @Test
    fun sourceLabelPointsAtTheApiActuallyRead() {
        assertEquals("WindowManager.currentWindowMetrics.windowInsets", insetSourceWindowMetrics)
    }
}