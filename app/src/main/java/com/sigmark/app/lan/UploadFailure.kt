package com.sigmark.app.lan

// 上传失败的三类原因与三种文案。
//
// 存在的理由（2026-12-11 真机实测）：用户连上 WiFi 上传报告，屏幕上只有一句「上传失败」。
// 真相是 Docker Desktop 重启后容器停在 Exited(255)，服务端整晚 30 小时没收到一条 submit 日志——
// 请求根本没到服务器。而同一句文案既可能表示「服务端没开」，也可能表示「服务端收到了但拒收」，
// 两者的下一步动作完全相反：前者去看服务器，后者去看后台日志。用户只能自己猜，最后以为是手机的问题。
//
// 修法：把「原因」拆成一个封闭类型，文案由纯函数从原因算出来。分类与措辞都不在协程里，
// 所以单测能每次提交都跑一遍；地址与错误码只从真实配置（BuildConfig.LAN_ORIGIN）与真实响应里取，
// 绝不在文案里写死——写死的话换个端口或换个 origin，文案就开始骗人。

import java.io.IOException
import org.json.JSONObject

/**
 * 后台明确回了状态码的失败：除了给人看的 message，还必须把**状态码与契约错误码**带走。
 *
 * 原来只有 message：文案里那句「HTTP 400」是拼进字符串的，调用方拿不到结构化信息，
 * 于是既没法分类，也没法在测试里断言错误码来自真实响应而不是写死的常量。
 */
internal class LanFailure(
    message: String,
    val status: Int? = null,
    val error: String? = null,
) : Exception(message)

/**
 * 单份上传为什么失败：这是界面上唯一能看到的分类依据。
 *
 * `Unreachable` 与 `Rejected` 必须严格互斥：能拿到状态码就说明服务器在跑，此时再说「检查服务是否在跑」
 * 就是把用户往错方向推——那正是这条缺陷原本的形状。
 */
internal sealed class UploadFailure {
    /** 请求没到服务器：连接被拒（服务没起）、超时、路由/DNS 失败。要人去看服务器与 Wi-Fi。 */
    data class Unreachable(val origin: String) : UploadFailure()

    /**
     * 服务器收到了并拒收：`status` 是真实 HTTP 状态，`error` 是响应体里的契约错误码。
     *
     * `error` 可空是有意的：403/413/409 的响应体未必带 `error`，这时文案只说状态码，
     * 不编造一个不存在的错误码。
     */
    data class Rejected(val status: Int, val error: String?, val detail: String = "") : UploadFailure()

    /** 其它：保留原文案，不新增说法。 */
    data class Other(val detail: String = UploadFailureGeneric) : UploadFailure()
}

/** 原来那一句「上传失败」的兜底文案，逐字保留：它至少告诉用户报告没丢。 */
internal const val UploadFailureGeneric = "报告已保存在手机。请连接后台所在的 Wi-Fi，再上传这份报告。"

/**
 * 把失败原因翻成用户可执行的一句话。纯函数，无 Android 依赖。
 *
 * 三类的措辞必须能**互相对不上**：都写着「失败」，但一个点名地址、一个点名状态码与错误码、
 * 一个是原文案。合并回任何两句，就等于让用户接着猜。
 */
internal fun uploadFailureText(cause: UploadFailure): String = when (cause) {
    is UploadFailure.Unreachable ->
        "连不上服务器 ${cause.origin}：检查服务是否在跑、手机是否在同一个 WiFi。"
    is UploadFailure.Rejected -> buildString {
        append("服务器拒收（HTTP ${cause.status}")
        cause.error?.trim()?.takeIf { it.isNotEmpty() }?.let { append(" $it") }
        append("）：")
        append(cause.detail.trim().ifEmpty { "请到管理台日志确认这次提交为什么被拒。" })
    }
    is UploadFailure.Other -> cause.detail.trim().ifEmpty { UploadFailureGeneric }
}

/**
 * 异常 → 原因分类。纯函数：同一份异常与地址永远得到同一个分类。
 *
 * 顺序有讲究：`LanFailure` 先判。它虽然是 Exception，但它代表「服务器明确回了状态码」，
 * 若被当成网络异常处理，用户会去拔网线重启服务器，而真正要改的是报告本身。
 */
internal fun uploadFailureOf(error: Throwable, origin: String): UploadFailure = when {
    error is LanFailure && error.status != null ->
        UploadFailure.Rejected(error.status, error.error, error.message.orEmpty())
    // IOException 覆盖 SocketTimeoutException / ConnectException / UnknownHostException /
    // NoRouteToHostException：它们的共同点是 socket 层就断了，一个字节都没送到服务端。
    error is IOException -> UploadFailure.Unreachable(origin)
    else -> UploadFailure.Other(UploadFailureGeneric)
}

/**
 * 从配置的 origin 里取出可以写进文案的「主机:端口」，解析不了就把原文原样交回。
 *
 * 不写死地址：地址跟着构建参数走，`-PSIGMARK_LAN_URL` 换成别的内网机器时，
 * 这句提示必须跟着变，否则用户会照着旧地址去排查一个不存在的服务器。
 */
internal fun lanOriginLabel(raw: String): String {
    val endpoint = lanEndpoint(raw) ?: return raw.trim()
    return "${endpoint.host}:${endpoint.port}"
}

/**
 * 失败原因 → 可落库的一行 JSON。
 *
 * 为什么需要它（2026-12-15 观察 A）：原因表 `failures` 挂在 ViewModel 上，是内存态——
 * 关掉 App 再打开，失败行退回「上次未送达」，用户又得猜。报告库那一行是「为什么没传上去」
 * 的入口，入口不能只活在内存里。序列化跟着原因类型走，三类各写各的键，读不回来就退回
 * 无原因，**不编**一条假原因顶替。
 */
internal fun failureToJson(failure: UploadFailure): String {
    val json = JSONObject().put("kind", when (failure) {
        is UploadFailure.Unreachable -> "unreachable"
        is UploadFailure.Rejected -> "rejected"
        is UploadFailure.Other -> "other"
    })
    when (failure) {
        is UploadFailure.Unreachable -> json.put("origin", failure.origin)
        is UploadFailure.Rejected -> json.put("status", failure.status).put("error", failure.error).put("detail", failure.detail)
        is UploadFailure.Other -> json.put("detail", failure.detail)
    }
    return json.toString()
}

/**
 * 一行 JSON → 失败原因；读不出来（null、空、坏 JSON、未知 kind、rejected 缺 status）
 * 一律返回 null，调用方退回无原因文案。
 *
 * `status <= 0` 也算读不出来：`Rejected` 的存在意义就是「服务器明确回了状态码」，
 * 一个没有状态码的 rejected 是编出来的形状，不该复活成一句红字。
 */
internal fun failureFromJson(raw: String?): UploadFailure? = runCatching {
    val text = raw?.trim().orEmpty()
    val json = if (text.isEmpty()) null else JSONObject(text)
    when (json?.optString("kind")) {
        "unreachable" -> UploadFailure.Unreachable(json.optString("origin"))
        "rejected" -> json.optInt("status", 0).takeIf { it > 0 }?.let {
            UploadFailure.Rejected(it, json.optString("error").ifBlank { null }, json.optString("detail"))
        }
        "other" -> UploadFailure.Other(json.optString("detail").ifBlank { UploadFailureGeneric })
        else -> null
    }
}.getOrNull()
