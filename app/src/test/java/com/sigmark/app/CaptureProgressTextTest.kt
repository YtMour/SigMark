package com.sigmark.app

import org.junit.Assert.assertEquals
import org.junit.Test

/**
 * 采集进度文案的守卫。
 *
 * 这次修的是「点整体获取后界面半分钟不动，用户以为卡死」。
 * 根因不是没有进度条——是 5 个阶段的粒度和耗时分布不匹配：整次采集里最慢的是
 * 12 个采集组的循环（275 项），而它全程停在「阶段 1」不动。
 *
 * 所以进度必须细到采集组，并且必须显示**已用秒数**（时间在跳本身就是活着的证据）。
 * 这个文件守的是其中最容易被写错、且错了以后症状与原始 bug 同向的那一处：
 * 采集组编号必须是 1-based。
 */
class CaptureProgressTextTest {

    @Test
    fun firstGroupReadsAsOneNotZero() {
        // done 是「已完成数」。第一组开始时 done=0，界面必须显示「第 1/12 组」。
        // 写成 done/total 会让界面停在「第 0/12 组」——看起来像还没开始，
        // 那正好是这次要修的那个症状。
        assertEquals("第 1/12 组：系统", captureProgressText(0, 12, "系统"))
    }

    @Test
    fun lastGroupReadsAsTotalOverTotal() {
        assertEquals("第 12/12 组：应用", captureProgressText(11, 12, "应用"))
    }

    @Test
    fun indexNeverExceedsTotal() {
        // 采集组数将来变了、而回调顺序有偏差时，宁可显示 12/12，不要显示 13/12。
        assertEquals("第 12/12 组：越界", captureProgressText(12, 12, "越界"))
        assertEquals("第 12/12 组：越界", captureProgressText(99, 12, "越界"))
    }

    @Test
    fun titleIsCarriedThrough() {
        // 只显示「第 3/12 组」而不说在采什么，用户仍然不知道卡在哪一组。
        val text = captureProgressText(2, 12, "网络")
        assertEquals(true, text.contains("网络"))
    }
}
