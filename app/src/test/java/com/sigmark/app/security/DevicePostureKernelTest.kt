package com.sigmark.app.security

import com.sigmark.app.model.DeviceInfoItem
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * 字段集 32/33 两行在安全面板上的表现。
 *
 * ## 为什么必须写这一组
 *
 * 这两行的判定在真机上是有效的，但真机面板上**看不到它们**——
 * 面板只显示 PRIORITY / REVIEW 状态的项，而 `kernalProvenance` 被判成
 * PROJECTED 时应该落 PRIORITY，`selinuxVendorEvidence` 落 OBSERVED。
 * 靠点击真机去确认「到底渲染了没有」既慢又不可靠，所以这里直接对
 * `devicePosture` 断言：给它一条真实的投影载荷，它必须产出状态正确的那一行。
 *
 * 更要紧的是那三种「没有数据」的形状：缺字段、读不懂、读了但没命中。
 * 它们必须各自落到 UNKNOWN，**绝不能落到 OBSERVED**——
 * 面板上「已观察」看起来像「检查过了，没问题」，而那正是仓库反复修过的缺陷。
 */
class DevicePostureKernelTest {

    private val epoch = 1_700_000_000_000L

    private fun posture(vararg kv: Pair<String, String>): Map<String, PostureRow> =
        devicePosture(kv.associate { (k, v) -> k to DeviceInfoItem(k, k, v, "test") }, epoch)
            .associateBy { it.id }

    // 2026-12-03 在 OnePlus NE2213 上抓到的真载荷：fd 落在 tmpfs、size 非零、blocks 非零。
    private val projected =
        "/proc/cpuinfo|1|8b9|768|8|13|f00000a1|13;" +
            "/sys/devices/system/cpu/cpu0/cpu_capacity|1|8ba|4|8|14|7c85|14"

    // 诚实设备：procfs 的 size 恒为 0、dev 与参照目录一致。
    private val honest =
        "/proc/cpuinfo|d|f00000a1|0|0|d|f00000a1|d"

    @Test
    fun `kernel provenance projected is a priority row`() {
        val rows = posture("environment.kernelProvenance" to projected)
        val row = rows["environment.kernelProvenance"] ?: error("缺内核读数出处那一行")
        assertEquals("投影必须落到优先处理", Finding.PRIORITY, row.state)
        // 页面上要说清「哪种不对劲」，而不只是「有问题」。
        assertTrue("应当点名原因码：${row.message}", row.message.contains("fd_stat_disagree"))
    }

    @Test
    fun `kernel provenance honest is observed`() {
        val rows = posture("environment.kernelProvenance" to honest)
        assertEquals(Finding.OBSERVED, rows["environment.kernelProvenance"]?.state)
    }

    @Test
    fun `kernel provenance absent and unreadable are unknown not observed`() {
        // 缺字段：旧报告没有这一项。
        assertEquals(Finding.UNKNOWN, posture().getValue("environment.kernelProvenance").state)
        // 读不懂：带了但形状不对。这两种都不能显示成「已观察」。
        assertEquals(Finding.UNKNOWN, posture("environment.kernelProvenance" to "garbage").getValue("environment.kernelProvenance").state)
    }

    @Test
    fun `selinux policy row appears with hits`() {
        val rows = posture(
            "environment.selinuxVendorEvidence" to
                "tier=t1;files=3;bytes=16959;exynos=9;slsi=11;gs101=4;tensor=0;qti=0;adreno=0;msm=0;kalama=0;mtk=0;mt6=0;kirin=0;mali=2"
        )
        val row = rows["environment.selinuxVendorEvidence"] ?: error("缺策略厂商那一行")
        // 这一行只陈述「出现了什么」，不判外来——判定属服务端。
        assertEquals(Finding.OBSERVED, row.state)
        assertTrue("应当列出命中项：${row.message}", row.message.contains("slsi"))
        assertTrue("零命中的词不该出现在页面上：${row.message}", !row.message.contains("qti=0"))
    }

    @Test
    fun `selinux policy absent or unreadable is unknown`() {
        assertEquals(Finding.UNKNOWN, posture().getValue("environment.selinuxVendorEvidence").state)
        // files=0：一个文件都没读到，不是「策略干净」。
        assertEquals(Finding.UNKNOWN,
            posture("environment.selinuxVendorEvidence" to "tier=t1;files=0;bytes=0;exynos=0").getValue("environment.selinuxVendorEvidence").state)
        assertEquals(Finding.UNKNOWN,
            posture("environment.selinuxVendorEvidence" to "garbage").getValue("environment.selinuxVendorEvidence").state)
    }

    @Test
    fun `a clean policy is unknown rather than observed`() {
        // 读了三个文件、状态正常、但一个厂商词都没有：这是信息缺失，不是清白。
        // 显示成「已观察」会让读者以为「策略提供了厂商证据且相符」。
        val rows = posture("environment.selinuxVendorEvidence" to "tier=t1;files=3;bytes=100;exynos=0")
        assertEquals(Finding.UNKNOWN, rows["environment.selinuxVendorEvidence"]?.state)
    }
}