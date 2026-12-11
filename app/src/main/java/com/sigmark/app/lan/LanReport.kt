package com.sigmark.app.lan

import com.sigmark.app.model.DeviceSnapshot
import com.sigmark.app.model.ValueStatus
import org.json.JSONArray
import org.json.JSONObject
import java.net.HttpURLConnection
import java.net.Proxy
import java.net.URI
import java.util.UUID

internal val reportFields = linkedMapOf(
    "system.selinux" to "SELinux 模式", "cpu.kernelFull" to "内核编译信息",
    "network.wifiFrequency" to "Wi-Fi 频率", "network.internetValidation" to "互联网验证",
    "cellular.dataRat" to "蜂窝制式", "cellular.cellDiagnostics" to "小区无线参数",
)

internal data class LanMetric(val key: String, val status: String, val reason: String?)
// Field set 29 adds environment.capBnd, this process's capability bounding set from
// /proc/self/status. The number moves with the projection registry in test/resources, the Go
// allowlist and the Go field ceiling — all four in one change, or the server rejects the whole
// report.
//
// Field set 30 adds system.romArtifactSha256: the SHA-256 of the ROM artifact under test,
// declared at build time (-PSIGMARK_ROM_ARTIFACT_SHA256=...). The app cannot read a ROM zip, so
// this row is a declaration, never an observation. The number moves with the projection
// registry, the Go allowlist, the Go dictionary and the Go field ceiling — all four in one change.
// Field set 31 adds environment.attestationChain and environment.attestationChallenge:
// the TEE-signed certificate chain and the challenge it was minted with. They are the only
// pair that lets the server turn "the device says so" into "the TEE signed it for this
// capture". The number moves with the projection registry, the Go allowlist, the Go
// dictionary and the Go field ceiling — all four in one change.
internal const val LanFieldSetVersion = 34

internal data class LanReport(
    val model: String, val androidApi: Int, val network: String, val wifiBand: String, val radio: String,
    val capturedAt: Long, val appVersion: String, val metrics: List<LanMetric>, val feedback: String,
    val parameters: List<LanParameter>,
    val coverage: List<LanCoverage>,
    val requestId: String = UUID.randomUUID().toString(),
    val fieldSetVersion: Int = LanFieldSetVersion,
) {
    fun json(): ByteArray = JSONObject().apply {
        put("schemaVersion", 4); put("requestId", requestId); put("capturedAtEpochMs", capturedAt)
        put("collectorVersion", appVersion); put("fieldSetVersion", fieldSetVersion)
        put("model", model); put("androidApi", androidApi); put("appVersion", appVersion)
        put("network", network); put("wifiBand", wifiBand); put("radio", radio)
        if (feedback.isNotEmpty()) put("feedback", feedback)
        put("metrics", JSONArray().apply {
            metrics.forEach { add -> put(JSONObject().apply {
                put("key", add.key); put("status", add.status)
                if (add.reason != null) put("reason", add.reason)
            }) }
        })
        put("parameters", JSONArray().apply {
            parameters.forEach { field -> put(JSONObject().apply {
                put("group", field.group); put("key", field.key); put("label", field.label)
                put("value", field.value ?: JSONObject.NULL); put("source", field.source); put("status", field.status)
                field.reason?.let { put("reason", it) }; field.errno?.let { put("errno", it) }
                field.note?.let { put("note", it) }
            }) }
        })
        put("coverage", JSONArray().apply {
            coverage.forEach { row -> put(JSONObject().apply {
                put("group", row.group); put("available", row.available); put("restricted", row.restricted)
                put("unavailable", row.unavailable); put("errors", row.errors)
            }) }
        })
    }.toString().toByteArray(Charsets.UTF_8)
}

internal fun lanReport(snapshot: DeviceSnapshot, appVersion: String, feedback: String): LanReport {
    val fields = snapshot.sections.flatMap { section -> section.items.map { "${section.key}.${it.key}" to it } }.toMap()
    fun get(key: String) = fields[key]?.takeIf { it.status == ValueStatus.AVAILABLE }?.value.orEmpty()
    val model = get("system.model").trim().takeIf { it.matches(Regex("[\\p{L}\\p{N} ._+()\\-]{1,40}")) } ?: "unknown"
    val transports = get("network.transport").split(" + ")
    val network = when {
        "VPN" in transports -> "vpn"
        "Wi-Fi" in transports -> "wifi"
        "蜂窝网络" in transports -> "cellular"
        "以太网" in transports -> "ethernet"
        "无默认网络" in transports -> "none"
        transports.all { it.isEmpty() } -> "unknown"
        else -> "other"
    }
    val band = get("network.wifiBandChannel").substringBefore(" GHz").takeIf { it in setOf("2.4", "4.9", "5", "6", "60") } ?: "unknown"
    val radio = when (get("cellular.dataRat").substringBefore(' ')) {
        "LTE" -> "lte"; "NR" -> "nr"; "IWLAN" -> "iwlan"; "" -> "unknown"; else -> "other"
    }
    val metrics = reportFields.keys.mapNotNull { key -> fields[key]?.let { LanMetric(key,it.status.name,it.reason?.name) } }
    // Variant output overrides can differ from the source build's default version.
    val installedVersion = Regex("""([0-9]{1,3}\.[0-9]{1,3}\.[0-9]{1,3}) \([1-9][0-9]*\)""")
        .matchEntire(get("app.version"))?.groupValues?.get(1) ?: appVersion
    return LanReport(model, get("system.api").toIntOrNull()?.takeIf { it in 1..999 } ?: 0,
        network, band, radio, snapshot.collectedAt, installedVersion, metrics, feedback, lanParameters(snapshot), lanCoverage(snapshot))
}

// Numeric IPv4 only: keeps test reports on the configured local endpoint.
internal fun lanEndpoint(raw: String): URI? {
    val input = raw.trim()
    if (input.length > 64) return null
    val uri = try { URI(input) } catch (_: Exception) { return null }
    if (uri.scheme != "http" || uri.userInfo != null || uri.rawQuery != null || uri.rawFragment != null ||
        uri.port !in 1..65535 || uri.rawPath !in setOf("", "/")) return null
    val host = uri.host ?: return null
    val octets = host.split('.').map { part -> part.toIntOrNull()?.takeIf { it in 0..255 && it.toString() == part } ?: return null }
    if (octets.size != 4) return null
    val local = host == "127.0.0.1" || octets[0] == 10 ||
        (octets[0] == 172 && octets[1] in 16..31) || (octets[0] == 192 && octets[1] == 168)
    if (!local) return null
    return URI("http", null, host, uri.port, "/api/v1/reports", null, null)
}

internal fun validFeedback(text: String): Boolean = text.codePointCount(0,text.length) <= 300 &&
    text.none { Character.isISOControl(it) }

/**
 * 400 有两种完全相反的原因，处理办法也相反，所以必须分开说。
 *
 * `field_set_ahead` 表示报告里的字段集比后台新——后台还是旧版本。这时候重新采集是白费的：
 * 同样的采集脚本、同样的字段集，重来一次仍然是同一个 400。真正要做的是升级管理台。
 *
 * `invalid_report` 才是报告本身不合契约。这时两边的字段集可能一致也可能不一致，所以提示要
 * 覆盖两个方向，不能只叫用户更新应用——实测中出问题恰恰是后台没升级的那一侧。
 */
internal fun uploadRejectionMessage(body: String?): String {
    val text = body.orEmpty()
    if (text.contains("field_set_ahead")) {
        val server = fieldSetNumber(text, "serverFieldSet")
        val report = fieldSetNumber(text, "reportFieldSet")
        val detail = if (server != null && report != null) "（报告 $report，后台 $server）" else ""
        return "后台版本较旧$detail：它还不认识这份报告用的字段集。" +
            "这是管理台需要升级，不是手机的问题，重新采集也不会有用。升级后台后直接重试即可。"
    }
    return "报告未通过后台校验：字段取值不符合后台契约。" +
        "请确认应用与管理台版本匹配（两者都可能是较旧的一方）后再试；" +
        "若后台刚升级，重新采集一次即可通过。"
}

/**
 * 从响应体里读一个整数字段，读不到就返回 null，绝不猜测。
 *
 * `(?!\d)` 不能省：`\d{1,3}` 单独用会把 `1234` 匹配成 `123` 并当成字段集显示出来，
 * 而显示一个错的版本号比不显示更糟——用户会照着错的数字去升错的那一边。
 */
private fun fieldSetNumber(body: String, key: String): Int? =
    Regex("\"$key\"\\s*:\\s*(\\d{1,3})(?!\\d)").find(body)?.groupValues?.get(1)?.toIntOrNull()

internal fun sendLanReport(endpoint: URI, payload: ByteArray, assetKey: String? = null): UploadReceipt {
    check(lanEndpoint("http://${endpoint.host}:${endpoint.port}") == endpoint)
    val http = endpoint.toURL().openConnection(Proxy.NO_PROXY) as HttpURLConnection
    return try {
        http.connectTimeout = 6_000; http.readTimeout = 8_000
        http.requestMethod = "POST"
        http.instanceFollowRedirects = false
        http.doOutput = true
        http.setRequestProperty("Content-Type", "application/json")
        http.setRequestProperty("X-SigMark-Client", "android-lan")
        assetKey?.let { http.setRequestProperty("X-SigMark-Asset-Key", it) }
        http.setFixedLengthStreamingMode(payload.size)
        http.outputStream.use { it.write(payload) }
        // 状态码只读一次：每个分支都带着它抛出，界面才能说清「服务器在跑，但它拒了这个包」。
        val status = http.responseCode
        when (status) {
            201 -> http.inputStream.use { input ->
                val bytes = ByteArray(1024)
                var count = 0
                while (count < bytes.size) {
                    val n = input.read(bytes, count, bytes.size - count)
                    if (n < 0) break
                    count += n
                }
                val reply = JSONObject(String(bytes, 0, count, Charsets.UTF_8))
                val id = reply.optString("reportId")
                require(runCatching { UUID.fromString(id).toString() == id }.getOrDefault(false))
                UploadReceipt(id, reply.opt("assetLinked") as? Boolean)
            }
            400 -> {
                val body = errorBody(http)
                // 400 的 error 码是界面上唯一能分辨「字段集比后台新」与「报告不合契约」的线索，
                // 所以它必须从响应体读出来，跟着异常一起走。
                throw LanFailure(uploadRejectionMessage(body), status, responseErrorCode(body))
            }
            403 -> throw LanFailure("后台未接受当前客户端，请确认手机和管理台版本匹配。", status)
            413 -> throw LanFailure("报告超过后台接收上限。", status)
            409 -> throw LanFailure("提交编号已对应另一份内容，未覆盖旧报告。如需产生新报告，请重新采样。", status)
            429 -> throw LanFailure("提交过快，请稍候再试。", status)
            503 -> {
                val message = errorBody(http)
                if (message?.contains("\"uploads_paused\"") == true) {
                    throw LanFailure("管理员已暂停接收报告。可先保存本地 JSON。", status, responseErrorCode(message))
                }
                throw LanFailure("后台暂时无法接收报告，请稍后重试。", status, responseErrorCode(message))
            }
            else -> throw LanFailure("服务端暂未接收报告（HTTP $status）。", status, responseErrorCode(errorBody(http)))
        }
    } finally { http.disconnect() }
}

/**
 * 从响应体里读契约错误码（`{"error":"invalid_report"}`），读不到返回 null。
 *
 * 字符集收窄到 `[A-Za-z0-9_]` 且限长 48：响应体可能是 nginx 的 HTML 错误页，
 * 把 `</html>` 之类的东西塞进「HTTP 400 xxx」里，比不显示错误码更糟。
 */
internal fun responseErrorCode(body: String?): String? =
    Regex("\"error\"\\s*:\\s*\"([A-Za-z0-9_]{1,48})\"").find(body.orEmpty())?.groupValues?.get(1)

/**
 * 把错误响应体的前 512 字符读出来，读不到返回 null。
 *
 * 单独抽出来的原因是它必须读**错误流**：`inputStream` 在 4xx/5xx 上会抛异常，
 * 而 400 的正确提示完全依赖这里读到的 `error` 取值。
 */
private fun errorBody(http: HttpURLConnection): String? = http.errorStream?.bufferedReader()?.use {
    val text = CharArray(512)
    val count = it.read(text)
    if (count > 0) String(text, 0, count) else null
}
