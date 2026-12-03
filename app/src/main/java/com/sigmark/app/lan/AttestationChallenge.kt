package com.sigmark.app.lan

import java.net.HttpURLConnection
import java.net.Proxy
import java.net.URI
import org.json.JSONObject

/**
 * 向服务端领取一次性证明挑战值。
 *
 * ## 为什么需要它
 *
 * 字段集 31 起，报告会带上 TEE 签的证书链。但链里那个 `attestationChallenge` 一直是
 * **客户端自己生成的 UUID** —— 它能防「抄别人的链」（服务端比对挑战值），
 * 防不了「客户端自己编一个再自己核对」。后者意味着 `ATTESTED` 这个词打了折：
 * 它只证明「链里有这段数」，不证明「这段数是我们要的」。
 *
 * 领服务端下发的挑战值之后，这条链才真正绑定到「这一次采集」。
 *
 * ## 三条实现约束
 *
 * 1. **领不到就降级，不阻断采集**。服务端没开这个接口、或网络断了，就用本地随机数继续，
 *    报告照发。把「领不到挑战值」变成「采不了集」，是拿一个可选增强换掉主功能。
 * 2. **一次性**。服务端消费即失效，所以每次采集都要重新领，不能缓存复用。
 * 3. **原样交给 KeyMint**。挑战值是 base64 字符串，要**解码成原始字节**再交给
 *    `setAttestationChallenge` —— 服务端比对的是字节，不是字符串。传字符串会让
 *    「服务端说挑战值不匹配」看起来像「设备造假」。
 */
internal object AttestationChallenge {

    internal data class Issued(val challengeBase64: String, val expiresAt: String?)

    /**
     * 领取挑战值。返回 null 表示「这次没有服务端挑战值」，调用方应退回本地随机数。
     *
     * 这里刻意吞掉所有异常：挑战值是可选增强，它的失败不该让一次完整采集作废。
     * 但**不吞 HTTP 状态码**——非 200 时返回 null 并让调用方记录，而不是伪装成成功。
     */
    internal fun issue(endpoint: URI, timeoutMillis: Int = 4_000): Issued? {
        // 用块体而不是 `= try {...}`：表达式体里不能写 return，
        // 而这里的「非 200 就降级」「挑战值为空就降级」都是提前退出，硬写成表达式只会更绕。
        return try {
            check(lanEndpoint("http://${endpoint.host}:${endpoint.port}") == endpoint)
            // 端点由 lanEndpoint 的同源规则拼出来，不手写路径字面量：
            // 上报端点和领挑战端点必须同一个 host/port，否则「服务端下发的挑战值」可能来自另一台机器。
            val target = URI("${endpoint.scheme}://${endpoint.host}:${endpoint.port}/api/v1/attestation/challenge")
            val http = target.toURL().openConnection(Proxy.NO_PROXY) as HttpURLConnection
            try {
                http.connectTimeout = timeoutMillis
                http.readTimeout = timeoutMillis
                http.requestMethod = "GET"
                http.instanceFollowRedirects = false
                // 匿名可达：谁都能提交报告，所以谁都能领挑战值。挂管理端会让 App 永远拿到 401。
                http.setRequestProperty("Accept", "application/json")
                if (http.responseCode != 200) return null
                val body = http.inputStream.bufferedReader(Charsets.UTF_8).use { it.readText() }
                val json = JSONObject(body)
                val challenge = json.optString("challenge")
                if (challenge.isBlank()) return null
                Issued(challenge, json.optString("expiresAt").takeIf { it.isNotBlank() })
            } finally {
                http.disconnect()
            }
        } catch (e: Exception) {
            null
        }
    }

    /**
     * 把 base64 挑战值解成原始字节，交给 KeyMint。
     *
     * 解码失败返回 null —— 调用方应退回本地随机数，而不是把一个解不开的字符串
     * 塞进 KeyGenParameterSpec（那会抛 IllegalArgumentException，整次采集失败）。
     */
    internal fun decode(challengeBase64: String): ByteArray? = runCatching {
        java.util.Base64.getDecoder().decode(challengeBase64)
    }.getOrNull()
}
