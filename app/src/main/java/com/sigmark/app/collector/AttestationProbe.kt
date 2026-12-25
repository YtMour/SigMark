package com.sigmark.app.collector

import android.os.Build
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import java.security.KeyPairGenerator
import java.security.KeyStore
import java.security.cert.X509Certificate
import java.util.UUID

/**
 * 硬件密钥认证（Key Attestation）的探针。
 *
 * 与 [SecurityObservations.probeKey] 的区别：
 * - probeKey 生成对称密钥，只查 securityLevel，拿不到证书链
 * - 这里生成非对称密钥并设置 attestationChallenge，因此 KeyStore 会返回一条
 *   由 TEE 签名的证书链，其中包含 verifiedBootState / deviceLocked / osVersion 等字段
 *
 * 这些字段的价值：它们是**硬件签名的声明**，不是可被 setprop 改写的属性。
 *
 * 字段名与标签编号已核对官方定义（AOSP attestation 文档 + google/android-key-attestation
 * 的 `Constants.java`）。注意 **没有 `patchLevel` 这个字段**，正确的是 `osPatchLevel`
 * （tag 706），编码为 `year * 100 + month`（如 202401）。
 *
 * 多品牌兼容性（实测 2026-11-26）：
 * - Pixel 6（`ro.hardware.keystore=trusty`）→ 5 张链，根是 Google 硬件认证根
 * - MI 8（`ro.hardware.keystore` 为空）→ 生成阶段就抛 `ProviderException`
 * - 雷电模拟器 → 3 张链，根是**软件**认证根
 * 因此本探针的结论**不能当通用判据**：拿不到时必须落 gap，不能判红。
 */
internal object AttestationProbe {

    /** attestation 扩展的 OID（Android Key Attestation 标准位置） */
    private const val ATTESTATION_OID = "1.3.6.1.4.1.11129.2.1.17"

    // AuthorizationList 的 context tag 编号（官方 Constants.java 已核对）
    private const val TAG_ROOT_OF_TRUST = 704
    private const val TAG_OS_VERSION = 705
    private const val TAG_OS_PATCH_LEVEL = 706
    private const val TAG_VENDOR_PATCH_LEVEL = 718
    private const val TAG_BOOT_PATCH_LEVEL = 719

    /**
     * 证书链信任根的分类。这是多品牌兼容性的核心判据。
     *
     * 只有 [GOOGLE_HARDWARE] 才可能判"可信"；[OTHER] 必须落 gap，
     * 因为国产 ROM / 无 GMS 设备常自签根，把它判红会把大量正常机误伤。
     */
    enum class RootKind {
        /** 根是 Google 硬件认证根（Titan M / TEE 签名）—— 唯一可判"可信"的情况 */
        GOOGLE_HARDWARE,

        /** 根是软件认证根（无 TEE）—— 模拟器或纯软件实现 */
        SOFTWARE,

        /** 其它根（国产 ROM 自定义、自签）—— 必须落 gap，不能判红 */
        OTHER,

        /** 拿不到证书链 */
        UNAVAILABLE,
    }

    data class Result(
        val available: Boolean,
        val securityLevel: String?,
        val chainLength: Int,
        val hasAttestationExtension: Boolean,
        /** 从证书里解出的 verifiedBootState，null 表示解不出 */
        val verifiedBootState: String?,
        val deviceLocked: Boolean?,
        /** tag 705，API 级别 */
        val osVersion: Int?,
        /** tag 706，编码为 year*100+month（如 202401） */
        val osPatchLevel: Int?,
        /** tag 718，厂商补丁级别，编码同 osPatchLevel */
        val vendorPatchLevel: Int?,
        /** tag 719，boot 补丁级别，编码同 osPatchLevel */
        val bootPatchLevel: Int?,
        /** 证书链最顶端证书的签发者，用来判断是不是 Google 根 */
        val rootIssuer: String?,
        val rootKind: RootKind,
        /** `ro.hardware.keystore` 的实现名，为空基本等于 attestation 不可用 */
        val keystoreImpl: String?,
        /** 失败原因，null 表示成功 */
        val failure: String?,
        /**
         * 证书链的 DER 拼接后 base64。**这是要上传的二进制证据**，不是给人看的摘要。
         *
         * 为什么是 DER 拼接而不是 PEM：PEM 含换行，而协议字段值不允许控制字符，
         * 一条 3 证书链 PEM 化之后每一行都要转义，反而更容易在某一层被改坏。
         * DER 拼接后 base64 是单行，服务端 `x509.ParseCertificates` 直接能吃。
         */
        val chainBase64: String? = null,
        /**
         * 生成这把钥匙时用的挑战值（base64）。与链成对上传。
         *
         * 没有它，服务端只能验出"链是真的"，验不出"链是这次采集的"——
         * 那正是「从别的机器抄一条链」的形状。
         */
        val challengeBase64: String? = null,
    ) {
        /** osPatchLevel 的 year*100+month 解码成 "YYYY-MM" */
        val osPatchLevelText: String?
            get() = osPatchLevel?.let { if (it <= 0) null else "%04d-%02d".format(it / 100, it % 100) }
    }

    /**
     * 红队注入点 0：chain 替换开关。
     *
     * 非 null 时 [probe] 上传的 `chainBase64` 用这个 provider 的返回值替代 TEE 真链，
     * `challengeBase64` 保持本次下发的不变——服务端 [attestationCheckChallenge] 比对
     * 链内挑战值与下发值，不等就判 CHALLENGE_MISMATCH。provider 由 ReportLoader 在
     * 采集前装上（读 app 专属外置存储的 spoof-chain.b64），没有文件时保持 null，
     * 正常采集逐字节不变。
     *
     * 只换上传的链串，不换 [Result] 的 chainLength / ext 等真链字段：那些是采集视角
     * 的记录，服务端验的是上传串本身。
     */
    var spoofChainProvider: (() -> String?)? = null

    fun probe(challenge: ByteArray = UUID.randomUUID().toString().toByteArray()): Result {
        // 挑战值原样上传：服务端要比对它和证书里 challenge 字段是否一致。
        // 用 java.util.Base64 而不是 android.util.Base64：后者在 JVM 单测里是抛异常的桩，
        // 一行编码就能让「probe 不该抛异常」这条既有断言失效。minSdk 26 起 java.util.Base64 可用。
        val challengeB64 = runCatching {
            java.util.Base64.getEncoder().encodeToString(challenge)
        }.getOrNull()
        val keystoreImpl = readKeystoreImpl()
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.N) {
            return Result(false, null, 0, false, null, null, null, null, null, null, null,
                RootKind.UNAVAILABLE, keystoreImpl, "API < 24，无 Key Attestation")
        }
        val alias = "sigmark-attest-" + UUID.randomUUID()
        val store = try {
            KeyStore.getInstance("AndroidKeyStore").apply { load(null) }
        } catch (e: Exception) {
            return Result(false, null, 0, false, null, null, null, null, null, null, null,
                RootKind.UNAVAILABLE, keystoreImpl, "KeyStore 不可用: ${e.javaClass.simpleName}")
        }
        return try {
            val spec = KeyGenParameterSpec.Builder(alias, KeyProperties.PURPOSE_SIGN)
                .setDigests(KeyProperties.DIGEST_SHA256)
                .setAlgorithmParameterSpec(java.security.spec.ECGenParameterSpec("secp256r1"))
                .setAttestationChallenge(challenge)
                .build()
            val gen = KeyPairGenerator.getInstance(KeyProperties.KEY_ALGORITHM_EC, "AndroidKeyStore")
            gen.initialize(spec)
            gen.generateKeyPair()

            val chain = store.getCertificateChain(alias)?.filterIsInstance<X509Certificate>().orEmpty()
            if (chain.isEmpty()) {
                return Result(false, null, 0, false, null, null, null, null, null, null, null,
                    RootKind.UNAVAILABLE, keystoreImpl, "证书链为空")
            }

            // 找带 attestation 扩展的那张证书（通常是叶子证书）
            var ext: ByteArray? = null
            for (c in chain) {
                val e = c.getExtensionValue(ATTESTATION_OID)
                if (e != null) { ext = e; break }
            }

            val parsed = ext?.let { runCatching { parseKeyDescription(it) }.getOrNull() }
            val issuer = chain.lastOrNull()?.issuerDN?.name
            val rootKind = classifyRoot(issuer)

            Result(
                available = true,
                securityLevel = null, // 需要 KeyInfo，此处不查，避免与 probeKey 重复
                chainLength = chain.size,
                hasAttestationExtension = ext != null,
                verifiedBootState = parsed?.verifiedBootState,
                deviceLocked = parsed?.deviceLocked,
                osVersion = parsed?.osVersion,
                osPatchLevel = parsed?.osPatchLevel,
                vendorPatchLevel = parsed?.vendorPatchLevel,
                bootPatchLevel = parsed?.bootPatchLevel,
                rootIssuer = issuer,
                rootKind = rootKind,
                keystoreImpl = keystoreImpl,
                failure = if (ext == null) "证书链存在但没有 attestation 扩展" else null,
                // 只有带 attestation 扩展的链才值得上传：没有扩展的链验不出任何东西，
                // 传上去只会让服务端多一条"看起来提交了证据"的无效记录。
                chainBase64 = if (ext == null) null else (spoofChainProvider?.invoke() ?: encodeChain(chain)),
                challengeBase64 = if (ext == null) null else challengeB64,
            ).also {
                android.util.Log.i(
                    "SigMarkAttest",
                    "ok chain=${it.chainLength} ext=${it.hasAttestationExtension} vbs=${it.verifiedBootState} " +
                        "locked=${it.deviceLocked} os=${it.osVersion} patch=${it.osPatchLevelText} " +
                        "rootKind=${it.rootKind} keystore=${it.keystoreImpl} root=${it.rootIssuer}"
                )
            }
        } catch (e: Exception) {
            android.util.Log.w("SigMarkAttest", "probe failed keystore=$keystoreImpl", e)
            Result(false, null, 0, false, null, null, null, null, null, null, null,
                RootKind.UNAVAILABLE, keystoreImpl,
                "${e.javaClass.simpleName}: ${e.message?.take(120)}")
        } finally {
            runCatching { store.deleteEntry(alias) }
        }
    }

    /**
     * 把证书链拼成"逐张 DER 首尾相接"的单段字节，再 base64。
     *
     * 不用 PEM：协议字段值禁止控制字符，PEM 的换行会在某一层被吞掉或转义，
     * 而 DER 拼接是标准做法（`x509.ParseCertificates` 就按这个格式解析）。
     */
    private fun encodeChain(chain: List<X509Certificate>): String? = runCatching {
        val out = java.io.ByteArrayOutputStream()
        for (cert in chain) out.write(cert.encoded)
        java.util.Base64.getEncoder().encodeToString(out.toByteArray())
    }.getOrNull()

    /** 按签发者判断信任根类型。顺序重要：先判软件根，再判硬件根。 */
    private fun classifyRoot(issuer: String?): RootKind {
        val s = issuer ?: return RootKind.UNAVAILABLE
        return when {
            s.contains("Software Attestation", ignoreCase = true) -> RootKind.SOFTWARE
            s.contains("Key Attestation CA", ignoreCase = true) -> RootKind.GOOGLE_HARDWARE
            else -> RootKind.OTHER
        }
    }

    /** 读 `ro.hardware.keystore`。为空基本等于 attestation 不可用（MI 8 实测）。 */
    private fun readKeystoreImpl(): String? = runCatching {
        val c = Class.forName("android.os.SystemProperties")
        val m = c.getMethod("get", String::class.java)
        (m.invoke(null, "ro.hardware.keystore") as? String)?.takeIf { it.isNotBlank() }
    }.getOrNull()

    internal data class KeyDescription(
        val verifiedBootState: String?,
        val deviceLocked: Boolean?,
        val osVersion: Int?,
        val osPatchLevel: Int?,
        val vendorPatchLevel: Int?,
        val bootPatchLevel: Int?,
    )

    /**
     * 解析 attestation 扩展的 DER，取 RootOfTrust 与 AuthorizationList 里的关键字段。
     *
     * 结构（官方定义）：
     * ```
     * KeyDescription ::= SEQUENCE {
     *   attestationVersion INTEGER, attestationSecurityLevel SecurityLevel,
     *   keyMintVersion INTEGER, keyMintSecurityLevel SecurityLevel,
     *   attestationChallenge OCTET_STRING, uniqueId OCTET_STRING,
     *   softwareEnforced AuthorizationList, hardwareEnforced AuthorizationList }
     * RootOfTrust ::= SEQUENCE {
     *   verifiedBootKey OCTET_STRING, deviceLocked BOOLEAN,
     *   verifiedBootState VerifiedBootState, verifiedBootHash OCTET_STRING }
     * ```
     *
     * 解析失败返回 null，调用方必须落 gap，不能当正常。
     */
    private fun parseKeyDescription(extensionValue: ByteArray): KeyDescription? {
        // getExtensionValue 返回的是 OCTET STRING 包裹的 OCTET STRING，先剥两层
        val inner = unwrapOctetStrings(extensionValue) ?: return null
        val top = readTlv(inner, 0) ?: return null
        if (!top.constructed) return null

        val topChildren = children(inner, top.valueStart, top.valueEnd).toList()
        // 索引 6 = softwareEnforced，7 = hardwareEnforced。两个列表都要看：
        // 字段出现在哪个列表里，决定它是"软件声明"还是"TEE 声明"。
        var vbs: String? = null
        var locked: Boolean? = null
        var osVer: Int? = null
        var osPatch: Int? = null
        var vendor: Int? = null
        var boot: Int? = null

        for (idx in listOf(6, 7)) {
            val list = topChildren.getOrNull(idx) ?: continue
            if (!list.constructed) continue
            for (entry in children(inner, list.valueStart, list.valueEnd)) {
                // AuthorizationList 里的字段是 [n] EXPLICIT，即值本身又是一个完整 TLV。
                // 必须再剥一层，否则会把内部 TLV 的 tag/len 字节当成数值读进来
                // （实测症状：osVersion=34 被读成 0x020102=131362）。
                val v = readTlv(inner, entry.valueStart) ?: continue
                when (entry.tagNumber) {
                    TAG_ROOT_OF_TRUST -> {
                        // [704] EXPLICIT RootOfTrust —— 值里是 SEQUENCE
                        if (!v.constructed) continue
                        val rc = children(inner, v.valueStart, v.valueEnd).toList()
                        if (locked == null) locked = rc.getOrNull(1)?.let { readBoolean(inner, it) }
                        if (vbs == null) vbs = rc.getOrNull(2)?.let { readEnumerated(inner, it) }
                    }
                    TAG_OS_VERSION -> if (osVer == null) osVer = readInteger(inner, v)
                    TAG_OS_PATCH_LEVEL -> if (osPatch == null) osPatch = readInteger(inner, v)
                    TAG_VENDOR_PATCH_LEVEL -> if (vendor == null) vendor = readInteger(inner, v)
                    TAG_BOOT_PATCH_LEVEL -> if (boot == null) boot = readInteger(inner, v)
                }
            }
        }

        return KeyDescription(vbs, locked, osVer, osPatch, vendor, boot)
    }

    /** 剥掉最多两层 OCTET STRING 包裹。 */
    private fun unwrapOctetStrings(raw: ByteArray): ByteArray? {
        var cur = raw
        var depth = 0
        while (depth < 2 && cur.isNotEmpty() && (cur[0].toInt() and 0xFF) == 0x04) {
            val t = readTlv(cur, 0) ?: return null
            cur = cur.copyOfRange(t.valueStart, t.valueEnd)
            depth++
        }
        return cur
    }

    /** 一个 DER TLV 的位置信息。 */
    private class Tlv(
        val tagNumber: Int,
        val constructed: Boolean,
        val valueStart: Int,
        val valueEnd: Int,
        val next: Int,
    )

    private fun readTlv(buf: ByteArray, offset: Int): Tlv? {
        if (offset < 0 || offset + 2 > buf.size) return null
        var p = offset
        val first = buf[p].toInt() and 0xFF
        val constructed = (first and 0x20) != 0
        var tagNumber = first and 0x1F
        p++
        if (tagNumber == 0x1F) {
            // 高标签号：后续字节 base-128，最高位为 1 表示还有下一字节
            tagNumber = 0
            var guard = 0
            while (p < buf.size && guard < 4) {
                val b = buf[p].toInt() and 0xFF
                tagNumber = (tagNumber shl 7) or (b and 0x7F)
                p++
                guard++
                if ((b and 0x80) == 0) break
            }
        }
        if (p >= buf.size) return null
        val lenFirst = buf[p].toInt() and 0xFF
        p++
        val len: Int
        if (lenFirst < 0x80) {
            len = lenFirst
        } else {
            val n = lenFirst and 0x7F
            if (n == 0 || n > 4 || p + n > buf.size) return null
            var v = 0
            for (k in 0 until n) v = (v shl 8) or (buf[p + k].toInt() and 0xFF)
            len = v
            p += n
        }
        if (len < 0 || p + len > buf.size) return null
        return Tlv(tagNumber, constructed, p, p + len, p + len)
    }

    private fun children(buf: ByteArray, start: Int, end: Int): Sequence<Tlv> = sequence {
        var p = start
        while (p < end) {
            val t = readTlv(buf, p) ?: break
            yield(t)
            if (t.next <= p) break
            p = t.next
        }
    }

    private fun readInteger(buf: ByteArray, t: Tlv): Int? {
        val n = t.valueEnd - t.valueStart
        if (n <= 0 || n > 4) return null
        var v = 0
        for (k in 0 until n) v = (v shl 8) or (buf[t.valueStart + k].toInt() and 0xFF)
        return v
    }

    private fun readBoolean(buf: ByteArray, t: Tlv): Boolean? {
        if (t.valueEnd - t.valueStart != 1) return null
        return when (buf[t.valueStart].toInt() and 0xFF) {
            0x00 -> false
            0xFF -> true
            else -> null
        }
    }

    private fun readEnumerated(buf: ByteArray, t: Tlv): String? {
        if (t.valueEnd - t.valueStart != 1) return null
        return when (buf[t.valueStart].toInt()) {
            0 -> "Verified"
            1 -> "SelfSigned"
            2 -> "Unverified"
            3 -> "Failed"
            else -> null
        }
    }

    /** 读 DER 长度字段，返回 (长度值, 长度字段占用的字节数) */
    private fun derLength(buf: ByteArray, offset: Int): Pair<Int, Int> {
        val first = buf[offset].toInt() and 0xFF
        if (first < 0x80) return first to 1
        val n = first and 0x7F
        var len = 0
        for (k in 1..n) len = (len shl 8) or (buf[offset + k].toInt() and 0xFF)
        return len to (1 + n)
    }
}
