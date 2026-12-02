package com.sigmark.app.lan

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * 投影上限的回归测试。
 *
 * 事故形状（真机，2026-12-02）：探针日志显示拿到 5 张证书链，而报告里
 * `environment.attestationChain` 的长度正好是 **512** —— 投影层用统一上限把它截断了。
 * 后果比「字段空着」严重：半截 DER 会被上游解析器判成「链是假的」，
 * 一条真实的硬件证据被自己的投影层说成伪造。
 */
class LanFieldLimitTest {

    private val chain = "MIICoTCCAkegAwIBAgIBATAKBggqhkjOPQQDAjA5MQwwCgYDVQQKEwNURUUx".repeat(100)

    @Test
    fun `attestation chain keeps its full length`() {
        val projected = lanFieldValue(chain, "attestationChain")
        assertEquals(chain.length, projected?.length)
        assertTrue("链被截断了", (projected?.length ?: 0) > 512)
    }

    @Test
    fun `every other field still clamps at 512`() {
        val long = "a".repeat(600)
        assertEquals(512, lanFieldValue(long, "selinuxPolicy")?.length)
        assertEquals(512, lanFieldValue(long, "romHint")?.length)
        // 默认参数（老调用点）也必须是 512，不能因为加了按 key 上限就整体放宽。
        assertEquals(512, lanFieldValue(long)?.length)
    }

    @Test
    fun `limits match the Go allowlist`() {
        assertEquals(12288, lanFieldLimit("attestationChain"))
        assertEquals(512, lanFieldLimit("attestationChallenge"))
    }

    @Test
    fun `control characters are still cleaned out of the chain`() {
        // base64 本身不含控制字符；但若探针哪天拼接时混进换行，这里必须能挡住，
        // 因为协议字段值不允许控制字符，混进去会让整份报告被 400 拒收。
        val dirty = chain.take(50) + "\n" + chain.take(50)
        val projected = lanFieldValue(dirty, "attestationChain")
        assertNull(projected?.firstOrNull { it.isISOControl() })
    }
}