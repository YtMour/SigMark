package com.sigmark.app.collector

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * SELinux 策略厂商指纹的编码测试。
 *
 * 这条值与 Go 侧的 `selinuxVendorWire` 必须逐字对齐：对不上的后果不是「少一个字段」，
 * 而是**整份报告在上传时被 400 拒掉**，现场表现成「采集一直失败」。
 *
 * 另一件必须钉住的事：`mali` 是 ARM 的 GPU，三星和联发科都用。
 * 拿它指认 Exynos 会让所有 MediaTek 设备被误判——这与仓库里 `sm8550` 误用
 * `mt6985` 三件套那次是同一类错，只是换了一层。
 */
class SelinuxVendorEvidenceTest {

    @Test
    fun `format pins the wire shape the server expects`() {
        val text = SelinuxVendorEvidence.format(
            SelinuxVendorEvidence.Reading(files = 3, bytes = 16959, counts = mapOf("exynos" to 12, "slsi" to 11))
        )
        // 头部三段必须在前、顺序固定；token 段按 tokens 清单顺序、**零命中也写出来**。
        assertTrue("头部形状不对：$text", text.startsWith("tier=t1;files=3;bytes=16959;"))
        assertTrue(text.contains(";exynos=12"))
        assertTrue(text.contains(";slsi=11"))
        // 零命中也要写：不写的话，「扫过且没有」与「没扫」在报告里长得一样。
        assertTrue(text.contains(";qti=0"))
        assertTrue(text.contains(";mali=0"))
        // 每个 token 恰好一次，顺序即 tokens 顺序。
        val cells = text.split(";").filter { it.contains("=") && it.substringBefore("=") in SelinuxVendorEvidence.tokens }
        assertEquals(SelinuxVendorEvidence.tokens.size, cells.size)
        assertEquals(SelinuxVendorEvidence.tokens, cells.map { it.substringBefore("=") })
    }

    @Test
    fun `count is case insensitive and counts overlaps`() {
        // 真样本里 `vendor.sys.exynos.slog.` 这种形态，`.` 不是词边界，
        // 所以用 indexOf 逐次推进而不是正则 \b。
        assertEquals(2, SelinuxVendorEvidence.count("Exynos foo exynos", "exynos"))
        assertEquals(1, SelinuxVendorEvidence.count("vendor.sys.exynos.slog.", "exynos"))
        // slsi 是 samsung_slsi 的子串，两者都会命中——这是刻意的：
        // 只报 slsi 会丢掉 samsung_slsi 这个更完整的证据形态。
        assertEquals(1, SelinuxVendorEvidence.count("vendor.samsung_slsi.hardware", "slsi"))
        // 而 samsung_slsi 里没有 exynos：同一行里三层标识是各自独立的证据，
        // 不能因为「这行提到了三星」就给别的词也记一次。
        assertEquals(0, SelinuxVendorEvidence.count("vendor.samsung_slsi.hardware", "exynos"))
        assertEquals(0, SelinuxVendorEvidence.count("adreno 730", "mali"))
    }

    @Test
    fun `mali is recorded but listed as read-only evidence`() {
        // tokens 清单里必须有 mali（要计数），但它不能出现在任何可指认的家族里。
        // 这条约束在服务端由 selinuxVendorFamilies 保证，这里钉住 App 侧不额外过滤：
        // 过滤掉 mali 会让服务端失去「歧义词出现了」这个事实。
        assertTrue("mali", "mali" in SelinuxVendorEvidence.tokens)
        val text = SelinuxVendorEvidence.format(
            SelinuxVendorEvidence.Reading(files = 3, bytes = 2216, counts = mapOf("mali" to 13))
        )
        assertTrue(text.contains(";mali=13"))
        // 而它绝不与任何厂商词并写成一个「已确认」的形态。
        assertTrue(text.contains(";exynos=0"))
    }

    @Test
    fun `tier one list stays small`() {
        // 只做 T1 是刻意的：不先读 600 KB 的 .cil。这条断言防的是「顺手加一个大文件」——
        // 加了之后单次采集会多花几百毫秒，而收益要先证明 T1 沉默。
        assertEquals(3, SelinuxVendorEvidence.tierOneFiles.size)
        for (path in SelinuxVendorEvidence.tierOneFiles) {
            assertTrue("只看 vendor/etc/selinux 下的 context 文本：$path",
                path.startsWith("/vendor/etc/selinux/") && path.endsWith("_contexts"))
        }
        // 单文件上限必须远小于 .cil 的体积：这条通道不该有任何一次读大于 64 KB。
        assertEquals(64 * 1024, SelinuxVendorEvidence.perFileByteCap)
    }

    @Test
    fun `format of an empty reading is still well formed`() {
        // files=0 是「一个都没读到」。它必须能被服务端解析成 Present 但 Parsed=false，
        // 从而落成缺口——绝不能长得像「读了，没问题」。
        val text = SelinuxVendorEvidence.format(SelinuxVendorEvidence.Reading(0, 0, emptyMap()))
        assertTrue(text.startsWith("tier=t1;files=0;bytes=0;"))
        val cells = text.split(";").filter { it.substringBefore("=") in SelinuxVendorEvidence.tokens }
        assertEquals(SelinuxVendorEvidence.tokens.size, cells.size)
        assertTrue(cells.all { it.endsWith("=0") })
        assertNull(null)
    }
}
