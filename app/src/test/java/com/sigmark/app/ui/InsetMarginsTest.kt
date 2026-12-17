package com.sigmark.app.ui

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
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

    // MI 8 闪退现场（2026-12-17）：WindowInsets.Type.systemBars() 是 API 30 方法，
    // 裸 Int 传参在**调用点**求值——函数体里的 SDK_INT 守卫拦不住参数求值，
    // API 29 的机器上 NoSuchMethodError，MainActivity.onCreate 之后整页白屏闪退。
    // 修法：参数求值搬进守卫（惰性 lambda）。这枚钉桩防止任何人改回裸 Int 形态：
    // 源码扫描，形态错了测试红，不必等下一台 API 29 机器用闪退来教。
    @Test
    fun insetTypeConstantsAreEvaluatedLazily() {
        val source = java.io.File("src/main/java/com/sigmark/app/ui/Common.kt").readText()
        assertFalse(
            "platformMargins 又收了裸 Int——WindowInsets.Type.* 会在调用点求值，" +
                "API 29 机器上守卫还没执行就 NoSuchMethodError",
            source.contains("platformMargins(ViewWindowInsets.Type.")
        )
        assertTrue(
            "调用点必须是惰性形态 platformMargins { ... }",
            source.contains("platformMargins { ViewWindowInsets.Type.systemBars() }") &&
                source.contains("platformMargins { ViewWindowInsets.Type.displayCutout() }")
        )
    }
}