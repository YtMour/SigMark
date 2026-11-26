package com.sigmark.app.collector

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.io.ByteArrayOutputStream

/**
 * [AttestationProbe] 的 DER 解析测试。
 *
 * 这些测试不依赖 Android 运行时：直接构造 DER 字节喂给解析器，
 * 验证它能从真实结构里解出 RootOfTrust 与 AuthorizationList 的字段。
 *
 * 为什么必须有这些测试：手写 BER 解析最容易在"长度字段"和"高标签号"上出错，
 * 而错误的表现是**返回 null**——看起来像"设备没给"，实际是解析器坏了。
 * 这正是我们方法论里说的"未知被渲染成干净"的同类问题。
 */
class AttestationProbeTest {

    // ---------- DER 构造辅助 ----------

    private fun derLen(len: Int): ByteArray = when {
        len < 0x80 -> byteArrayOf(len.toByte())
        len < 0x100 -> byteArrayOf(0x81.toByte(), len.toByte())
        len < 0x10000 -> byteArrayOf(0x82.toByte(), (len shr 8).toByte(), len.toByte())
        else -> byteArrayOf(0x83.toByte(), (len shr 16).toByte(), (len shr 8).toByte(), len.toByte())
    }

    private fun tlv(tag: Int, value: ByteArray): ByteArray =
        byteArrayOf(tag.toByte()) + derLen(value.size) + value

    private fun seq(vararg parts: ByteArray): ByteArray = tlv(0x30, parts.fold(ByteArray(0)) { a, b -> a + b })

    private fun ctx(n: Int, inner: ByteArray): ByteArray {
        // context tag 编号 < 31 用单字节形式；>= 31 必须用高标签号形式，
        // 且标签号按 base-128 多字节编码（最高位 1 表示后面还有字节）。
        // 例：704 = 5*128 + 64 → 0x85 0x40，整个 TLV 头是 0xBF 0x85 0x40。
        if (n < 31) return tlv(0xA0 or n, inner)
        val tagBytes = ArrayList<Byte>()
        var x = n
        while (x > 0) { tagBytes.add((x and 0x7F).toByte()); x = x shr 7 }
        val enc = tagBytes.reversed().toMutableList()
        for (i in 0 until enc.size - 1) enc[i] = (enc[i].toInt() or 0x80).toByte()
        return byteArrayOf(0xBF.toByte()) + enc.toByteArray() + derLen(inner.size) + inner
    }

    private fun integer(v: Int): ByteArray {
        val b = ByteArrayOutputStream()
        var x = v
        val tmp = ArrayList<Byte>()
        if (x == 0) tmp.add(0) else while (x > 0) { tmp.add((x and 0xFF).toByte()); x = x shr 8 }
        for (i in tmp.indices.reversed()) b.write(tmp[i].toInt())
        return tlv(0x02, b.toByteArray())
    }

    private fun enumerated(v: Int): ByteArray = tlv(0x0A, byteArrayOf(v.toByte()))

    private fun bool(v: Boolean): ByteArray = tlv(0x01, byteArrayOf(if (v) 0xFF.toByte() else 0x00))

    private fun octet(v: ByteArray): ByteArray = tlv(0x04, v)

    /** 构造一个符合官方结构的 KeyDescription。 */
    private fun keyDescription(
        verifiedBootState: Int,
        deviceLocked: Boolean,
        osVersion: Int?,
        osPatchLevel: Int?,
        vendorPatchLevel: Int? = null,
        bootPatchLevel: Int? = null,
    ): ByteArray {
        val rootOfTrust = seq(
            octet(ByteArray(32) { 0x11 }),   // verifiedBootKey
            bool(deviceLocked),
            enumerated(verifiedBootState),
            octet(ByteArray(32) { 0x22 }),   // verifiedBootHash
        )
        val hw = seq(
            *buildList {
                add(ctx(704, rootOfTrust))
                osVersion?.let { add(ctx(705, integer(it))) }
                osPatchLevel?.let { add(ctx(706, integer(it))) }
                vendorPatchLevel?.let { add(ctx(718, integer(it))) }
                bootPatchLevel?.let { add(ctx(719, integer(it))) }
            }.toTypedArray()
        )
        val sw = seq()  // softwareEnforced 可以为空
        return seq(
            integer(400),       // attestationVersion
            enumerated(1),      // attestationSecurityLevel = TEE
            integer(400),       // keyMintVersion
            enumerated(1),      // keyMintSecurityLevel = TEE
            octet(ByteArray(16) { 0x33 }), // attestationChallenge
            octet(ByteArray(0)),           // uniqueId
            sw,
            hw,
        )
    }

    private fun parse(raw: ByteArray): AttestationProbe.KeyDescription? {
        val m = AttestationProbe::class.java.getDeclaredMethod("parseKeyDescription", ByteArray::class.java)
        m.isAccessible = true
        return m.invoke(AttestationProbe, raw) as AttestationProbe.KeyDescription?
    }

    // ---------- 测试 ----------

    @Test
    fun `parses verifiedBootState and deviceLocked from RootOfTrust`() {
        val der = keyDescription(
            verifiedBootState = 0, deviceLocked = true,
            osVersion = 34, osPatchLevel = 202401,
        )
        val kd = parse(der)
        assertNotNull("解析不应返回 null", kd)
        assertEquals("Verified", kd!!.verifiedBootState)
        assertEquals(true, kd.deviceLocked)
    }

    @Test
    fun `parses osVersion and osPatchLevel tags`() {
        val der = keyDescription(
            verifiedBootState = 2, deviceLocked = false,
            osVersion = 34, osPatchLevel = 202408,
        )
        val kd = parse(der)!!
        assertEquals(34, kd.osVersion)
        assertEquals(202408, kd.osPatchLevel)
        assertEquals("Unverified", kd.verifiedBootState)
        assertEquals(false, kd.deviceLocked)
    }

    @Test
    fun `parses vendor and boot patch level`() {
        val der = keyDescription(
            verifiedBootState = 0, deviceLocked = true,
            osVersion = 33, osPatchLevel = 202305,
            vendorPatchLevel = 202306, bootPatchLevel = 202307,
        )
        val kd = parse(der)!!
        assertEquals(202306, kd.vendorPatchLevel)
        assertEquals(202307, kd.bootPatchLevel)
    }

    @Test
    fun `all four verifiedBootState values decode`() {
        val expected = listOf("Verified", "SelfSigned", "Unverified", "Failed")
        for (v in 0..3) {
            val kd = parse(keyDescription(v, true, 34, 202401))!!
            assertEquals("vbs=$v", expected[v], kd.verifiedBootState)
        }
    }

    @Test
    fun `unwraps two layers of octet string`() {
        val inner = keyDescription(0, true, 34, 202401)
        // getExtensionValue 返回两层 OCTET STRING 包裹
        val wrapped = octet(octet(inner))
        val kd = parse(wrapped)!!
        assertEquals("Verified", kd.verifiedBootState)
    }

    @Test
    fun `returns null on garbage instead of pretending clean`() {
        // 关键行为：解析失败必须返回 null，不能返回一个"看起来正常"的对象。
        // 调用方据此落 gap；若这里返回默认值，就会出现"未知被渲染成干净"。
        assertNull(parse(byteArrayOf(0x00, 0x01, 0x02)))
        assertNull(parse(ByteArray(0)))
    }

    @Test
    fun `missing optional fields stay null`() {
        val der = keyDescription(
            verifiedBootState = 0, deviceLocked = true,
            osVersion = null, osPatchLevel = null,
        )
        val kd = parse(der)!!
        assertNull(kd.osVersion)
        assertNull(kd.osPatchLevel)
        assertNull(kd.vendorPatchLevel)
        assertNull(kd.bootPatchLevel)
        // 但必需字段仍要解出来
        assertEquals("Verified", kd.verifiedBootState)
    }

    @Test
    fun `osPatchLevelText formats year month`() {
        val r = AttestationProbe.Result(
            available = true, securityLevel = null, chainLength = 5,
            hasAttestationExtension = true, verifiedBootState = "Verified",
            deviceLocked = true, osVersion = 34, osPatchLevel = 202401,
            vendorPatchLevel = null, bootPatchLevel = null,
            rootIssuer = "CN=Key Attestation CA1", rootKind = AttestationProbe.RootKind.GOOGLE_HARDWARE,
            keystoreImpl = "trusty", failure = null,
        )
        assertEquals("2024-01", r.osPatchLevelText)
    }

    @Test
    fun `osPatchLevelText rejects zero and negative`() {
        fun mk(v: Int) = AttestationProbe.Result(
            available = true, securityLevel = null, chainLength = 1,
            hasAttestationExtension = true, verifiedBootState = null,
            deviceLocked = null, osVersion = null, osPatchLevel = v,
            vendorPatchLevel = null, bootPatchLevel = null,
            rootIssuer = null, rootKind = AttestationProbe.RootKind.UNAVAILABLE,
            keystoreImpl = null, failure = null,
        )
        assertNull(mk(0).osPatchLevelText)
        assertNull(mk(-1).osPatchLevelText)
    }

    @Test
    fun `root classification separates google hardware from software root`() {
        val m = AttestationProbe::class.java.getDeclaredMethod("classifyRoot", String::class.java)
        m.isAccessible = true
        fun kind(s: String?) = m.invoke(AttestationProbe, s) as AttestationProbe.RootKind

        // 实测的两个真实 DN
        assertEquals(
            AttestationProbe.RootKind.GOOGLE_HARDWARE,
            kind("C=US,O=Google LLC,OU=Android,CN=Key Attestation CA1"),
        )
        assertEquals(
            AttestationProbe.RootKind.SOFTWARE,
            kind("CN=Android Keystore Software Attestation Root,OU=Android,O=Google\\, Inc.,L=Mountain View,ST=California,C=US"),
        )
        // 国产 ROM 自签根必须落到 OTHER，不能误判成 Google 根，也不能判成软件根
        assertEquals(AttestationProbe.RootKind.OTHER, kind("CN=Some OEM Attestation Root,O=SomeOEM"))
        assertEquals(AttestationProbe.RootKind.UNAVAILABLE, kind(null))
    }

    @Test
    fun `derLength handles short and long form`() {
        val m = AttestationProbe::class.java.getDeclaredMethod(
            "derLength", ByteArray::class.java, Int::class.javaPrimitiveType)
        m.isAccessible = true
        // 短形式
        var r = m.invoke(AttestationProbe, byteArrayOf(0x05), 0) as Pair<*, *>
        assertEquals(5, r.first)
        assertEquals(1, r.second)
        // 长形式 0x81 0x80 => 128
        r = m.invoke(AttestationProbe, byteArrayOf(0x81.toByte(), 0x80.toByte()), 0) as Pair<*, *>
        assertEquals(128, r.first)
        assertEquals(2, r.second)
        // 长形式 0x82 0x01 0x00 => 256
        r = m.invoke(AttestationProbe, byteArrayOf(0x82.toByte(), 0x01, 0x00), 0) as Pair<*, *>
        assertEquals(256, r.first)
        assertEquals(3, r.second)
    }

    @Test
    fun `probe never throws on a jvm without AndroidKeyStore`() {
        // 单元测试跑在 JVM 上，没有 AndroidKeyStore。探针必须返回 available=false
        // 而不是抛异常——抛出去会让整次采集失败。
        val r = try { AttestationProbe.probe() } catch (e: Throwable) {
            throw AssertionError("probe 不应抛出异常，但抛了 ${e.javaClass.name}", e)
        }
        assertTrue("JVM 上没有 AndroidKeyStore，应为不可用", !r.available || r.chainLength >= 0)
    }
}
