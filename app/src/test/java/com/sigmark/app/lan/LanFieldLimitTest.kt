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
        // 字段集 32：与 Go 侧 kernelProvenanceMaxLen 对齐。
        assertEquals(1024, lanFieldLimit("kernelProvenance"))
        // 字段集 33：与 Go 侧 selinuxVendorMaxLen 对齐。它目前等于通用上限，
        // 但仍要显式写：哪天通用上限变动，这一条会静默跟着变。
        assertEquals(512, lanFieldLimit("selinuxVendorEvidence"))
        // 字段集 34：与 Go 侧 fileIntegrityMaxLen 对齐。
        //
        // 这条曾经写成 2048（比 Go 的 4096 小一半）。**Android 侧比 Go 侧小是危险方向**：
        // 它会把 Go 本来愿意接受的合法值截断，截断后形状不合法 → 整份报告 400。
        // 两侧数字必须相等或 Android 更大，绝不能更小。
        assertEquals(4096, lanFieldLimit("fileIntegrity"))
        // 字段集 35：与 Go 侧 sensorFingerprintMaxLen 对齐。
        assertEquals(4096, lanFieldLimit("fingerprint"))
    }

    @Test
    fun `sensor fingerprint survives its own ceiling`() {
        // 真机 37 行 × 约 55 字符 ≈ 2 KB。这里造一条 37 行的真形状载荷：
        // 要证明的是「通用 512 截不断它」，而不是「今天恰好装得下」——
        // 截断后的指纹形状仍然合法，判定层会拿半份器件清单去对声明，比空着更糟。
        val rows = List(37) { i -> "$i|Vendor$i|1|${100.0 + i}|${0.01 + i}|${1.0 + i}|${10000 + i}" }
        val value = rows.joinToString(" · ")
        assertTrue("用例本身要越过 512，否则测不到东西", value.length > 512)
        assertEquals(value.length, lanFieldValue(value, "fingerprint")?.length)
    }

    @Test
    fun `two segment field integrity survives its own ceiling`() {
        // 真机两段式实测约 550 字符。这里造一条更长的，确认 4096 那条上限真的生效，
        // 而不是「今天恰好装得下」。
        val probe = "/vendor/etc/media_codecs_performance_c2.xml|fe09|2b7|4326|4326|fe09"
        val sizes = "sizes=" + List(10) { probe }.joinToString(";")
        val domain = "#domain=13|fe09|" + List(10) {
            "/vendor/etc/media_codecs_performance_c2.xml:fe09"
        }.joinToString(",")
        val value = sizes + domain
        assertTrue("用例本身要接近上限，否则测不到东西", value.length > 512)
        assertEquals(value.length, lanFieldValue(value, "fileIntegrity")?.length)
    }

    @Test
    fun `kernel provenance is never truncated below the Go ceiling`() {
        // 真机 5 组探针实测 280–340 字符，离 512 还有余量——但余量不是保证。
        // 这里直接用一条 1000 字符的值去撞上限：要证明的是「这条字段的上限就是 Go 侧那个数」，
        // 而不是「今天恰好装得下」。装不下的后果不是少一点证据，是形状被截断 →
        // 整份报告上传 400 → 表现成「采集一直失败」，会被当成网络问题查很久。
        val probe = "/sys/devices/system/cpu/cpu0/cpu_capacity|e|ffffffffff|1000|0|e|ffffffffff|e"
        val value = List(12) { probe }.joinToString(";").take(1000)
        assertTrue("用例本身要能越过 512，否则测不到东西", value.length > 512)
        assertEquals(value.length, lanFieldValue(value, "kernelProvenance")?.length)
        // 而通用字段仍然在 512 收口，不能因为这一条就整体放宽。
        assertEquals(512, lanFieldValue(value, "selinuxPolicy")?.length)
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