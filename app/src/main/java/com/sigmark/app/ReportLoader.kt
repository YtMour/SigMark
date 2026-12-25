package com.sigmark.app

// 本机报告库的读写协议：保存采样、重建列表、记录"当前报告"、以及 TEE 密钥自测。
// 拆出来的理由：保存采样、读取列表、密钥自测这三件事横跨「采集器」与「本机库」两层，
// 上传器和加载器都要用；放在 ViewModel 里会让两边各自拿到一堆内部字段。

import com.sigmark.app.BuildConfig
import com.sigmark.app.collector.AttestationProbe
import com.sigmark.app.collector.SecurityObservations
import com.sigmark.app.lan.AssetIdentity
import com.sigmark.app.lan.AttestationChallenge
import com.sigmark.app.lan.ReportShelf
import com.sigmark.app.lan.SampleUpload
import com.sigmark.app.lan.SavedSample
import com.sigmark.app.lan.lanReport
import com.sigmark.app.model.DeviceInfoItem
import com.sigmark.app.model.DeviceSnapshot
import com.sigmark.app.model.ReadReason
import com.sigmark.app.model.ValueStatus
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import java.net.URI

internal class ReportLoader(
    private val host: ViewModelHost,
    private val endpoint: URI?,
    private val shelf: ReportShelf?,
    private val shelfIO: kotlinx.coroutines.CoroutineDispatcher,
    private val saved: DraftSubscriptions<List<SavedSample>>,
) {
    /** 当前报告 id：刷新与「整体获取」都会改它，上传器读它来补选。 */
    var currentId: String? = null
        private set

    fun clearCurrent() { currentId = null }

    // 报告库列表在阅读栈上重建；空库就是空列表，不保留上一轮的结果。
    suspend fun reloadShelf() {
        saved.set(withContext(shelfIO) { shelf?.list().orEmpty() })
    }

    /**
     * 把一次采样冻结成报告库里的草稿，并把它记成「当前报告」。
     *
     * 没有配置 LAN 地址时（`shelf == null`）直接返回 null：报告照常显示在屏幕上，
     * 只是没有可保存的库记录——这不是错误，是构建时就没给出口。
     */
    suspend fun saveSample(snapshot: DeviceSnapshot): String? {
        val store = shelf ?: return null
        val id = withContext(Dispatchers.IO) {
            val report = lanReport(snapshot, BuildConfig.VERSION_NAME, "")
            store.add(SampleUpload(report, AssetIdentity.optedIn(host.app, requireNotNull(endpoint))))
            report.requestId
        }
        currentId = id
        reloadShelf()
        return id
    }

    /**
     * 在快照里补上密钥保护级别、硬件证明链与挑战值。
     *
     * 三者必须在同一次探测里产出（见下方注释），所以整段搬进这里而不是拆散。
     */
    suspend fun withKey(snapshot: DeviceSnapshot): DeviceSnapshot {
        val item = withContext(Dispatchers.IO) {
            try { SecurityObservations.probeKey(host.app) }
            catch (e: CancellationException) { throw e }
            catch (e: Exception) { DeviceInfoItem("keyProtection", "临时密钥保护级别", null, "AndroidKeyStore / KeyInfo",
                ValueStatus.ERROR, "自测未完成：" + e.javaClass.simpleName, ReadReason.READ_FAILED) }
        }
        // 证明链与挑战值：字段集 31 起随报告上传。这是 TEE 通道从「设备自述」变成
        // 「可验证据」的唯一路径，所以它必须和 keyProtection 同一次探测产出 ——
        // 分两次探测会拿到两把不同的钥匙，链与挑战值对不上，服务端只会判「未绑定」。
        //
        // 挑战值优先用**服务端下发**的那个：领到之后这条链才真正绑定到「这一次采集」。
        // 领不到（服务端没开、断网、解码失败）就退回本地随机数 —— 报告照发，
        // 只是服务端会把这条证据标成 self-issued。**可选增强不该阻断主功能。**
        // 2026-12-07：这一段实测是**整次采集里最慢的**，而且原来只显示一句
        // 「正在检查」，用户看不出在等什么。
        //
        // 两台真机实测（1.28.1，从点击到完成）：
        //   原版 Pixel 6：约 5 秒
        //   伪装 NE2213：约 18 秒，其中 14 秒卡在这一段
        //
        // 拆成两个可见子步骤，并如实说 TEE 可能慢。这不是「加个动画」——
        // 用户原来的原话是「以为卡死了」，而 14 秒不动的一句话和卡死没有区别。
        host.edit { it.copy(progress = "正在向服务端领取挑战值") }
        val attestation = withContext(Dispatchers.IO) {
            val issued = endpoint?.let { AttestationChallenge.issue(it) }
            val challenge = issued?.let { AttestationChallenge.decode(it.challengeBase64) }
            // 红队注入点 0：app 专属外置存储里放 spoof-chain.b64 就替换上传的证明链。
            // 挑战值保持本次下发的不变，服务端比对链内挑战值与下发值即判 CHALLENGE_MISMATCH。
            // 没有文件时 provider 返回 null，正常采集逐字节不变。
            AttestationProbe.spoofChainProvider = { readSpoofChain(host.app) }
            // TEE 自测单独报一次进度：它在部分设备上要十几秒（实测伪装机 14 秒），
            // 而它内部是一次不可分割的 KeyMint 调用，没法再细分。
            // 能做的是**把话说清楚**，让用户知道该等多久，而不是以为死了。
            //
            // 这里不加 NonCancellable：写一行进度文案是瞬时操作，
            // 而把探测本身包成不可取消会让用户退出时白等十几秒。
            host.edit {
                it.copy(
                    progress = "正在做 TEE 密钥自测（部分设备要十几秒）",
                )
            }
            runCatching {
                if (challenge != null) AttestationProbe.probe(challenge) else AttestationProbe.probe()
            }.getOrNull()
        }
        return attach(snapshot, item, attestation)
    }

    /**
     * 把一段可选的上传值折成参数行。
     *
     * 三种情况必须分开：有值 → AVAILABLE；没有值 → UNAVAILABLE/OPTIONAL_UNSET（没拿到，
     * 不是错误）；探针抛异常 → 同一个 UNAVAILABLE，但 note 写明原因。
     * 把它们并成一种，报告就看不出「这台机器没 TEE」和「我们的探针坏了」的区别。
     */
    private fun attestationItem(
        key: String, label: String, value: String?, note: String,
    ): DeviceInfoItem = DeviceInfoItem(
        key, label, value, "AndroidKeyStore / KeyGenParameterSpec.setAttestationChallenge",
        if (value != null) ValueStatus.AVAILABLE else ValueStatus.UNAVAILABLE,
        if (value != null) note else "本次采集未取到可上传的证明材料；$note",
        if (value != null) null else ReadReason.OPTIONAL_UNSET,
    )

    /** 把 keyProtection、证明链、挑战值三项替换进 environment 段。 */
    private fun attach(
        snapshot: DeviceSnapshot,
        item: DeviceInfoItem,
        attestation: AttestationProbe.Result?,
    ): DeviceSnapshot {
        val chainItem = attestationItem(
            "attestationChain", "硬件证明链（base64 DER）", attestation?.chainBase64,
            "KeyStore 生成的 TEE 签名证书链；不含换行的 DER 拼接后 base64。",
        )
        val challengeItem = attestationItem(
            "attestationChallenge", "证明链挑战值（base64）", attestation?.challengeBase64,
            "生成该链时用的挑战值。没有它，服务端只能验出链是真的，验不出链是这次采集的。",
        )
        val replacing = setOf(item.key, chainItem.key, challengeItem.key)
        return snapshot.copy(sections = snapshot.sections.map {
            if (it.key == "environment") {
                it.copy(items = it.items.filterNot { p -> p.key in replacing } + listOf(item, chainItem, challengeItem))
            } else it
        })
    }
}

/**
 * 红队注入点 0 的文件读取：app 专属外置存储的 spoof-chain.b64。
 *
 * 只读一次、只取第一行非空内容（base64 单行）。文件不存在 / 读失败 / 空 → null，
 * [AttestationProbe.spoofChainProvider] 回退到真链。读取放在采集线程（Dispatchers.IO），
 * 不阻塞主线程。
 */
private fun readSpoofChain(app: android.app.Application): String? = runCatching {
    // 外置优先（adb push 方便），内部 files 兜底（run-as cp 方便，Android 14
    // scoped storage 挡 /sdcard/Android/data 的 push 时用这条）。
    val candidates = listOfNotNull(
        app.getExternalFilesDir(null)?.let { java.io.File(it, "spoof-chain.b64") },
        java.io.File(app.filesDir, "spoof-chain.b64"),
    )
    candidates.firstOrNull { it.exists() }?.readText()?.trim()?.takeIf { it.isNotEmpty() }
}.getOrNull()
