package com.sigmark.app.collector

import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * 页面侧的解析测试。
 *
 * 这一层**不做「是不是外来策略」的判断**——那需要声明 SoC 与家族对照表，属服务端职责。
 * 在客户端再实现一遍，立刻会出现「本机说没问题、服务端说有问题」这类最难解释的分歧。
 *
 * 所以这里只钉两件事：解析对，以及**没法解析时不许装成「干净」**。
 */
class SelinuxVendorSummaryTest {

    @Test
    fun `absent and unreadable are distinct from parsed`() {
        assertEquals(SelinuxVendorEvidence.State.ABSENT, SelinuxVendorEvidence.evaluate(null).state)
        assertEquals(SelinuxVendorEvidence.State.ABSENT, SelinuxVendorEvidence.evaluate("  ").state)
        // files=0 是「一个文件都没读到」，不能画成「策略干净」。
        assertEquals(SelinuxVendorEvidence.State.UNREADABLE,
            SelinuxVendorEvidence.evaluate("tier=t1;files=0;bytes=0;exynos=0").state)
        assertEquals(SelinuxVendorEvidence.State.UNREADABLE, SelinuxVendorEvidence.evaluate("garbage").state)
        assertEquals(SelinuxVendorEvidence.State.UNREADABLE,
            SelinuxVendorEvidence.evaluate("tier=t1;files=x;bytes=1").state)
    }

    @Test
    fun `hits are sorted by count and zero counts are dropped`() {
        val summary = SelinuxVendorEvidence.evaluate(
            "tier=t1;files=3;bytes=16959;exynos=9;slsi=11;gs101=4;tensor=0;qti=0;adreno=0;msm=0;" +
                "kalama=0;mtk=0;mt6=0;kirin=0;mali=2"
        )
        assertEquals(SelinuxVendorEvidence.State.PARSED, summary.state)
        assertEquals(3, summary.files)
        assertEquals(16959, summary.bytes)
        // 计数降序：slsi 11 → exynos 9 → gs101 4 → mali 2。
        assertEquals(listOf("slsi" to 11, "exynos" to 9, "gs101" to 4, "mali" to 2), summary.tokens)
        // 零命中的词不展示：页面上列一堆 0 没有信息量。
        assertTrue(summary.tokens.none { it.second == 0 })
    }

    @Test
    fun `a clean policy with no vendor tokens still parses`() {
        // 读了文件、状态正常、但一个厂商词都没有。这是合法的读数，
        // 页面要说「没有出现可指认的厂商词」，而不是「读取失败」。
        val summary = SelinuxVendorEvidence.evaluate("tier=t1;files=3;bytes=100;exynos=0;qti=0")
        assertEquals(SelinuxVendorEvidence.State.PARSED, summary.state)
        assertTrue(summary.tokens.isEmpty())
    }

    @Test
    fun `the page does not decide foreignness`() {
        // 这条测试是防回退的：evaluate 的返回类型里没有「外来」这个状态，
        // 也没有声明的家族。如果将来有人往这里加判定，这个断言会提醒他
        // 「你正在把服务端的职责搬到客户端」。
        val summary = SelinuxVendorEvidence.evaluate(
            "tier=t1;files=3;bytes=16959;exynos=9;slsi=11;gs101=4"
        )
        assertEquals(
            "页面侧只该有三种状态：缺失 / 读不懂 / 读到了",
            setOf("ABSENT", "UNREADABLE", "PARSED"),
            SelinuxVendorEvidence.State.entries.map { it.name }.toSet(),
        )
        assertTrue(summary.state in SelinuxVendorEvidence.State.entries)
    }
}
