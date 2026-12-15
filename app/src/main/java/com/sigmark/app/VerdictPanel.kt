package com.sigmark.app

// 本机判定（ROADMAP L1 证据前移）：端上跑判定链，把 /device-profile 的目标段搬进 App。
//
// ## 为什么面板里住着一个 WebView
//
// 判定链是 Go 写的（signals / hardware facts / 三条轴 / authenticity / 证据档位，约六千行），
// L1 的验收是「App 内离线跑同一套判据，结果与 /device-profile 逐字段一致」。手抄一份 Kotlin
// 当天就能一致，但 scoreVersion 已经走过十代——每一代都是两侧同改，抄的那份从抄完那天开始漂移。
// wasm 让两端跑同一段代码：「逐字段一致」是构造保证，不是夹具保证。代价是 8 MB 的 wasm
// 资产与一个 WebView 桥（bridge.html），这笔账记在缺陷总账的 L1 一节。
//
// ## 桥的分工
//
// WebView 只当计算器：bridge.html 起 wasm、暴露 verdictOf；Kotlin 把当前报告体 JSON 塞进去，
// 拿回 labels + score 的 JSON；**展示全部在 Compose 这层**——解析、排版、颜色都是 Kotlin 的。
// WebView 高度给 1dp 放在对话框顶部，用户看不见它，只看得见结论。
//
// 就绪位而不是 onPageFinished：instantiate 是异步的，页面加载完时 wasm 可能还没跑起来，
// 所以轮询 window.__VERDICT_READY__，最多二十秒。

import android.annotation.SuppressLint
import android.content.ContentValues
import android.provider.MediaStore
import android.webkit.ConsoleMessage
import android.webkit.WebChromeClient
import android.webkit.WebResourceRequest
import android.webkit.WebView
import android.webkit.WebViewClient
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.unit.dp
import androidx.compose.ui.viewinterop.AndroidView
import androidx.webkit.WebViewAssetLoader
import com.sigmark.app.lan.lanReport
import com.sigmark.app.model.DeviceSnapshot
import com.sigmark.app.ui.Muted
import com.sigmark.app.ui.Stroke
import org.json.JSONArray
import org.json.JSONObject

// ---------------------------------------------------------------------------
// 解析层：wasm 回来的 JSON → 面板模型。纯函数，JVM 单测直接喂字符串。
// ---------------------------------------------------------------------------

internal data class VerdictDeduction(
    val code: String,
    val label: String,
    val axis: String,
    val points: Int,
    val keys: List<String>,
    val detail: String,
)

internal data class VerdictAxis(
    val code: String,
    val label: String,
    val weight: Int,
    val score: Int?,
    val coverage: Double,
    val deductions: List<VerdictDeduction>,
)

internal data class VerdictCap(val code: String, val band: String, val reason: String)

internal data class VerdictUndetermined(val axis: String, val reason: String, val detail: String)

internal data class VerdictScore(
    val version: String,
    val value: Int?,
    val band: String,
    val bandLabel: String,
    val coverage: Double,
    val coverageLabel: String,
    val decisive: Boolean,
    val evidenceTierLabel: String,
    val evidenceTierNote: String,
    val attestationState: String,
    val authenticityState: String,
    val authenticityNote: String,
    val axes: List<VerdictAxis>,
    val caps: List<VerdictCap>,
    val undetermined: List<VerdictUndetermined>,
    val undecidedReasons: List<String>,
)

internal data class VerdictLabel(val code: String, val state: String, val basis: List<String>)

internal data class VerdictResult(
    val profileVersion: String,
    val scoreVersion: String,
    val reportId: String,
    val capturedAt: Long,
    val error: String?,
    val labels: List<VerdictLabel>,
    val score: VerdictScore?,
)

/**
 * evaluateJavascript 的回调把字符串返回值再包一层 JSON 引号（`"{...}"`）。
 * 拆掉这层外壳；`null` 表示桥没跑到（verdictOf 还没定义），不是空结论。
 */
internal fun unquoteJsString(raw: String?): String? {
    if (raw == null || raw == "null") return null
    return JSONArray("[$raw]").getString(0)
}

internal fun parseVerdict(raw: String): VerdictResult? {
    val root = JSONObject(raw)
    val error = root.optString("error").ifEmpty { null }
    val labels = root.optJSONArray("labels")?.let { array ->
        (0 until array.length()).map { i ->
            val row = array.getJSONObject(i)
            val basis = row.optJSONArray("basis")
            VerdictLabel(
                code = row.optString("code"),
                state = row.optString("state"),
                basis = if (basis == null) emptyList() else (0 until basis.length()).map { basis.getString(it) },
            )
        }
    }.orEmpty()
    val score = root.optJSONObject("score")?.let { obj ->
        val value = obj.opt("value")
        val authenticity = obj.optJSONObject("authenticity")
        val axes = obj.optJSONArray("axes")?.let { array ->
            (0 until array.length()).map { i ->
                val row = array.getJSONObject(i)
                val deductions = row.optJSONArray("deductions")?.let { list ->
                    (0 until list.length()).map { j ->
                        val item = list.getJSONObject(j)
                        val keys = item.optJSONArray("keys")
                        VerdictDeduction(
                            code = item.optString("code"),
                            label = item.optString("label"),
                            axis = item.optString("axis"),
                            points = item.optInt("points"),
                            keys = if (keys == null) emptyList() else (0 until keys.length()).map { keys.getString(it) },
                            detail = item.optString("detail"),
                        )
                    }
                }.orEmpty()
                VerdictAxis(
                    code = row.optString("code"),
                    label = row.optString("label"),
                    weight = row.optInt("weight"),
                    score = if (row.opt("score") is Number) row.optInt("score") else null,
                    coverage = row.optDouble("coverage"),
                    deductions = deductions,
                )
            }
        }.orEmpty()
        val caps = obj.optJSONArray("caps")?.let { array ->
            (0 until array.length()).map { i ->
                val row = array.getJSONObject(i)
                VerdictCap(row.optString("code"), row.optString("band"), row.optString("reason"))
            }
        }.orEmpty()
        val undetermined = obj.optJSONArray("undetermined")?.let { array ->
            (0 until array.length()).map { i ->
                val row = array.getJSONObject(i)
                VerdictUndetermined(row.optString("axis"), row.optString("reason"), row.optString("detail"))
            }
        }.orEmpty()
        val reasons = obj.optJSONArray("undecidedReasons")
        VerdictScore(
            version = obj.optString("version"),
            value = if (value is Number) value.toInt() else null,
            band = obj.optString("band"),
            bandLabel = obj.optString("bandLabel"),
            coverage = obj.optDouble("coverage"),
            coverageLabel = obj.optString("coverageLabel"),
            decisive = obj.optBoolean("decisive"),
            evidenceTierLabel = obj.optString("evidenceTierLabel"),
            evidenceTierNote = obj.optString("evidenceTierNote"),
            attestationState = obj.optString("attestationState"),
            authenticityState = authenticity?.optString("state").orEmpty(),
            authenticityNote = authenticity?.optString("note").orEmpty(),
            axes = axes,
            caps = caps,
            undetermined = undetermined,
            undecidedReasons = if (reasons == null) emptyList() else (0 until reasons.length()).map { reasons.getString(it) },
        )
    }
    return VerdictResult(
        profileVersion = root.optString("profileVersion"),
        scoreVersion = root.optString("scoreVersion"),
        reportId = root.optString("reportId"),
        capturedAt = root.optLong("capturedAtEpochMs"),
        error = error,
        labels = labels,
        score = score,
    )
}

// ---------------------------------------------------------------------------
// 面板层
// ---------------------------------------------------------------------------

private const val VerdictBridgeUrl = "https://appassets.androidplatform.net/verdict/bridge.html"
private const val VerdictReadyPolls = 80

// L3 语料的端上出口：报告体就是上传体，导出到系统下载目录，语料工具从任何设备收。
// 文件名带报告 id 和采集时刻——同一台机器采十次也是十份语料，不靠 mtime 猜。
internal fun exportFileName(reportId: String, capturedAt: Long): String {
    val id = reportId.ifEmpty { "unknown" }
    return if (capturedAt > 0) "sigmark-report-$id-$capturedAt.json" else "sigmark-report-$id.json"
}

@SuppressLint("SetJavaScriptEnabled")
@Composable
internal fun VerdictPanel(snapshot: DeviceSnapshot?, close: () -> Unit) {
    val reportJson = remember(snapshot) {
        // LanReport.json() 是上传体——ByteArray。别忘了折成字符串：
        // 直接 .toString() 会把 `[B@1d9426` 当报告体喂给判定链。
        snapshot?.let { String(lanReport(it, BuildConfig.VERSION_NAME, "").json(), Charsets.UTF_8) }
    }
    var web by remember { mutableStateOf<WebView?>(null) }
    var ready by remember { mutableStateOf(false) }
    var result by remember { mutableStateOf<VerdictResult?>(null) }
    var gaveUp by remember { mutableStateOf(false) }
    var rawJson by remember { mutableStateOf<String?>(null) }
    val clipboard = androidx.compose.ui.platform.LocalClipboardManager.current

    LaunchedEffect(web, reportJson) {
        val view = web ?: return@LaunchedEffect
        if (reportJson == null) return@LaunchedEffect
        val json = reportJson

        // 就绪位轮询 + 一次判定调用，全在 WebView 自己的回调链里：
        // postDelayed 走主线程 Handler，evaluateJavascript 的回调也在主线程，
        // 不需要协程桥——桥两端本来就是回调，套一层 suspendCancellableCoroutine
        // 只会把 resume 的名字解析到 kotlinx 内部的另一个重载上。
        fun poll(tries: Int) {
            view.postDelayed({
                view.evaluateJavascript("window.__VERDICT_READY__ === true") { value ->
                    if (value == "true") {
                        ready = true
                        view.evaluateJavascript("verdictOf(" + JSONObject.quote(json) + ")") { raw ->
                            result = unquoteJsString(raw)?.let { parseVerdict(it) }
                            rawJson = unquoteJsString(raw)
                        }
                    } else if (tries < VerdictReadyPolls) {
                        poll(tries + 1)
                    } else {
                        gaveUp = true
                    }
                }
            }, 250)
        }
        poll(0)
    }

    AlertDialog(
        onDismissRequest = close,
        title = { Text("本机判定") },
        text = {
            Column(Modifier.height(420.dp)) {
                // WebView 住在对话框里而不是对话框外：它是计算器，不是布局——
                // 1dp 高放在内容顶部，用户看不见，evaluateJavascript 的回调照旧回主线程。
                AndroidView(
                    modifier = Modifier
                        .fillMaxWidth()
                        .height(1.dp),
                    factory = { context ->
                        val loader = WebViewAssetLoader.Builder()
                            // 前缀是「剥掉多少 URL 路径」：桥页住在 assets/verdict/ 目录里，
                            // 所以前缀只能是 "/"——挂 "/verdict/" 会把目录名一起剥掉，
                            // AssetsPathHandler 去 assets 根上找 bridge.html， FileNotFoundException。
                            .addPathHandler("/", WebViewAssetLoader.AssetsPathHandler(context))
                            .build()
                        WebView(context).apply {
                            settings.javaScriptEnabled = true
                            webViewClient = object : WebViewClient() {
                                override fun shouldInterceptRequest(view: WebView, request: WebResourceRequest) =
                                    loader.shouldInterceptRequest(request.url)
                            }
                            // 桥页的 console 进 logcat：wasm 起不来时第一个线索就在这。
                            webChromeClient = object : WebChromeClient() {
                                override fun onConsoleMessage(message: ConsoleMessage): Boolean {
                                    android.util.Log.d("VerdictBridge",
                                        "${message.message()} @${message.sourceId()}:${message.lineNumber()}")
                                    return true
                                }
                            }
                            loadUrl(VerdictBridgeUrl)
                        }.also { web = it }
                    },
                )
                VerdictBody(ready, gaveUp, result, reportJson, Modifier.weight(1f))
            }
        },
        confirmButton = {
            // L4 两端对照的配对动作：面板 JSON 进剪贴板，拿去和服务端
            // /device-profile 的 labels+score 段逐字段 diff，不靠肉眼比截图。
            // 导出报告体是 L3 的端上出口：语料工具从任何设备收，不必 root 拉库。
            val context = androidx.compose.ui.platform.LocalContext.current
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                TextButton(enabled = rawJson != null, onClick = {
                    rawJson?.let { clipboard.setText(androidx.compose.ui.text.AnnotatedString(it)) }
                }) { Text("复制判定 JSON") }
                TextButton(enabled = reportJson != null, onClick = {
                    val json = reportJson ?: return@TextButton
                    val name = exportFileName(result?.reportId.orEmpty(), result?.capturedAt ?: 0L)
                    val values = android.content.ContentValues().apply {
                        put(MediaStore.Downloads.DISPLAY_NAME, name)
                        put(MediaStore.Downloads.MIME_TYPE, "application/json")
                    }
                    val uri = context.contentResolver.insert(MediaStore.Downloads.EXTERNAL_CONTENT_URI, values)
                    if (uri != null) {
                        context.contentResolver.openOutputStream(uri)?.use { it.write(json.toByteArray(Charsets.UTF_8)) }
                    }
                }) { Text("导出报告体") }
                TextButton(onClick = close) { Text("关闭") }
            }
        },
    )
}

@Composable
private fun VerdictBody(ready: Boolean, gaveUp: Boolean, result: VerdictResult?, reportJson: String?, modifier: Modifier) {
    LazyColumn(modifier, verticalArrangement = Arrangement.spacedBy(6.dp)) {
        when {
            reportJson == null -> item {
                VerdictText("当前屏幕上还没有采样快照，先「整体获取」一次。")
            }
            result == null && !ready && !gaveUp -> item {
                VerdictText("判定引擎加载中…（wasm 首次实例化约一两秒）")
            }
            result == null && !gaveUp -> item {
                VerdictText("引擎起了但没回结果：verdictOf 没被调到，或回调被截断。")
            }
            result == null -> item {
                VerdictText("判定引擎二十秒没就绪：资产里缺 bridge.html 或 verdict.wasm（debug 构建不编 wasm，属预期）。")
            }
            result.error != null -> item {
                VerdictText("判定引擎报错：${result.error}")
            }
            else -> {
                val score = result.score
                item {
                    VerdictText(
                        buildString {
                            append("规则 ")
                            append(result.profileVersion)
                            append(" · ")
                            append(result.scoreVersion)
                        },
                    )
                }
                if (score != null) {
                    item {
                        VerdictText(
                            buildString {
                                append("报告 ")
                                append(result.reportId.ifEmpty { "—" })
                                append(" · 采集 ")
                                append(if (result.capturedAt > 0) java.text.SimpleDateFormat("MM-dd HH:mm:ss", java.util.Locale.US)
                                    .format(java.util.Date(result.capturedAt)) else "—")
                            },
                        )
                    }
                    item {
                        VerdictText(
                            buildString {
                                append("档位 ")
                                append(score.band)
                                append("（")
                                append(score.bandLabel)
                                append("） · 分值 ")
                                append(score.value?.toString() ?: "—")
                                append(" · 覆盖 ")
                                append(String.format("%.2f", score.coverage))
                                append("（")
                                append(score.coverageLabel)
                                append("）")
                            },
                        )
                    }
                    item {
                        VerdictText(
                            "证据层级 ${score.evidenceTierLabel} · 真伪轴 ${score.authenticityState}" +
                                if (score.attestationState.isEmpty()) "" else " · 证明 ${score.attestationState}",
                        )
                    }
                    if (score.evidenceTierNote.isNotEmpty()) item { VerdictText(score.evidenceTierNote) }
                    if (score.undecidedReasons.isNotEmpty()) item {
                        VerdictText("结论闸门：${score.undecidedReasons.joinToString("、")}")
                    }
                    if (score.caps.isNotEmpty()) {
                        item { VerdictText("决定性项（${score.caps.size}）") }
                        score.caps.forEach { cap ->
                            item { VerdictText("· ${cap.code} → ${cap.band}：${cap.reason}") }
                        }
                    }
                    score.axes.forEach { axis ->
                        item { HorizontalDivider(color = Stroke) }
                        item {
                            VerdictText(
                                "${axis.label}（权重 ${axis.weight}）· 轴分 ${axis.score?.toString() ?: "未出版"} · 覆盖 " +
                                    String.format("%.2f", axis.coverage),
                            )
                        }
                        axis.deductions.forEach { deduction ->
                            item {
                                VerdictText("· −${deduction.points} ${deduction.code}${if (deduction.detail.isEmpty()) "" else "：${deduction.detail}"}")
                            }
                        }
                        if (axis.deductions.isEmpty()) item { VerdictText("· 无扣分") }
                    }
                }
                item { HorizontalDivider(color = Stroke) }
                item { VerdictText("标签（${result.labels.size}）") }
                result.labels.forEach { label ->
                    item {
                        VerdictText(
                            buildString {
                                append(label.code)
                                append(" · ")
                                append(label.state)
                                if (label.basis.isNotEmpty()) {
                                    append(" · ")
                                    append(label.basis.joinToString("、"))
                                }
                            },
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun VerdictText(text: String) {
    Text(text, style = MaterialTheme.typography.bodySmall, fontFamily = FontFamily.Monospace, color = Muted)
}