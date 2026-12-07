package com.sigmark.app

import android.app.Application
import androidx.lifecycle.AndroidViewModel
import androidx.lifecycle.viewModelScope
import com.sigmark.app.collector.DeviceRepository
import com.sigmark.app.collector.AttestationProbe
import com.sigmark.app.collector.SecurityObservations
import com.sigmark.app.collector.CapturePlan
import com.sigmark.app.collector.captureLocalExperiments
import com.sigmark.app.collector.probeGraphics
import com.sigmark.app.collector.probeMediaDecode
import com.sigmark.app.collector.RouteCheck
import com.sigmark.app.collector.routeEvidence
import com.sigmark.app.collector.UsbCheck
import com.sigmark.app.collector.GnssCheck
import com.sigmark.app.collector.gnssEvidence
import com.sigmark.app.collector.usbEvidence
import com.sigmark.app.model.DeviceSnapshot
import com.sigmark.app.model.DeviceInfoItem
import com.sigmark.app.model.ValueStatus
import com.sigmark.app.model.ReadReason
import com.sigmark.app.lan.*
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

/**
 * captureProgressText 把「第几个采集组」折成给人看的一句话。
 *
 * **1-based**：`done` 是已完成数，界面要说「第 1/12 组」而不是「第 0/12 组」。
 * 这个 off-by-one 很容易写错，而错了之后界面会一直显示「第 0/12 组」——
 * 看起来像还没开始，正好与这次修复要解决的「以为卡死」同一个方向。
 *
 * `coerceAtMost(total)`：若将来采集组数变化而回调顺序有偏差，
 * 宁可显示 12/12，也不要显示 13/12。
 */
internal fun captureProgressText(done: Int, total: Int, title: String): String {
    val current = (done + 1).coerceAtMost(total)
    return "第 $current/$total 组：$title"
}

data class MainUiState(
    val snapshot: DeviceSnapshot? = null,
    val refreshing: Boolean = false,
    val testingKey: Boolean = false,
    val error: String? = null,
    val fullStage: Int = 0,
    // progress 是**采集组级**的进度文案（「第 8/12 组：环境」），只在 fullStage=1 时有值。
    //
    // 加它的理由：fullStage 只有 5 档，而整次采集里最慢的是 12 个采集组的循环
    // （275 项、约半分钟），全程停在「阶段 1」不动。用户无法区分「在干活」和「卡死」。
    // 阶段粒度与耗时分布不匹配，进度条就成了摆设。
    val progress: String? = null,
    // captureStartedAt 让界面能显示「已用 N 秒」——时间在走，是「没卡死」最直接的证据。
    // 用墙钟而不是单调钟：这里只用来显示给人看，不做时间差判断。
    val captureStartedAt: Long = 0,
    val saving: Boolean = false,
    val captureSecurityReady: Boolean = false,
)

class MainViewModel(application: Application) : AndroidViewModel(application) {
    private val repository = DeviceRepository(application.applicationContext)
    private val mutableState = MutableStateFlow(MainUiState())
    val state = mutableState.asStateFlow()
    private val endpoint = lanEndpoint(BuildConfig.LAN_ORIGIN)
    private val mutableUpload = MutableStateFlow<SampleUpload?>(null)
    internal val upload = mutableUpload.asStateFlow()
    private val shelf = endpoint?.let { ReportShelf(application, it.toString()) }
    private val mutableSaved = MutableStateFlow<List<SavedSample>>(emptyList())
    internal val saved = mutableSaved.asStateFlow()
    private var currentId: String? = null
    private val shelfIO = Dispatchers.IO.limitedParallelism(1)
    private var accessRefresh: kotlinx.coroutines.Job? = null

    private fun busy() = mutableState.value.let { it.refreshing || it.testingKey || it.saving } || mutableUpload.value?.sending == true

    fun refreshForAccessChange() {
        accessRefresh?.cancel()
        accessRefresh = viewModelScope.launch {
            // Settings may return while an earlier capture is still completing.
            while (busy()) kotlinx.coroutines.delay(100)
            refresh()
        }
    }

    init {
        viewModelScope.launch {
            refresh()
            try { reloadShelf() } catch (e: Exception) {
                if (e is CancellationException) throw e
                mutableState.value = mutableState.value.copy(error = "本机报告暂时打不开，请重新打开应用。")
            }
        }
    }

    private suspend fun reloadShelf() {
        mutableSaved.value = withContext(shelfIO) { shelf?.list().orEmpty() }
    }

    private suspend fun saveSample(snapshot: DeviceSnapshot): String? {
        val store = shelf ?: return null
        val id = withContext(Dispatchers.IO) {
            val report = lanReport(snapshot, BuildConfig.VERSION_NAME, "")
            store.add(SampleUpload(report, AssetIdentity.optedIn(getApplication(), requireNotNull(endpoint))))
            report.requestId
        }
        currentId = id
        reloadShelf()
        return id
    }

    fun refresh(refreshRadio: Boolean = false, decorate: (DeviceSnapshot) -> DeviceSnapshot = { it }) {
        if (busy()) return
        viewModelScope.launch {
            mutableState.value = mutableState.value.copy(refreshing = true, error = null)
            try {
                val snapshot = withContext(Dispatchers.IO) { repository.collect(refreshRadio) }
                val complete = decorate(snapshot)
                if (refreshRadio) saveSample(complete) else currentId = null
                mutableState.value = MainUiState(snapshot = complete)
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                mutableState.value = mutableState.value.copy(refreshing = false,
                    error = "采集失败：${e.javaClass.simpleName}")
            }
        }
    }

    fun testKey(decorate: (DeviceSnapshot) -> DeviceSnapshot) {
        val state = mutableState.value
        val captured = state.snapshot ?: return
        if (busy()) return
        mutableState.value = state.copy(testingKey = true)
        viewModelScope.launch {
            try {
                val next = decorate(withKey(captured))
                saveSample(next)
                mutableState.value = state.copy(snapshot = next, error = null)
            } catch (e: CancellationException) { throw e }
            catch (e: Exception) { mutableState.value = state.copy(error = "本次安全自测未保存，请重试。") }
            finally { mutableState.value = mutableState.value.copy(testingKey = false) }
        }
    }

    private suspend fun withKey(snapshot: DeviceSnapshot): DeviceSnapshot {
        val item = withContext(Dispatchers.IO) {
            try { SecurityObservations.probeKey(getApplication()) }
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
        mutableState.value = mutableState.value.copy(progress = "正在向服务端领取挑战值")
        val attestation = withContext(Dispatchers.IO) {
            val issued = endpoint?.let { AttestationChallenge.issue(it) }
            val challenge = issued?.let { AttestationChallenge.decode(it.challengeBase64) }
            // TEE 自测单独报一次进度：它在部分设备上要十几秒（实测伪装机 14 秒），
            // 而它内部是一次不可分割的 KeyMint 调用，没法再细分。
            // 能做的是**把话说清楚**，让用户知道该等多久，而不是以为死了。
            //
            // 这里不加 NonCancellable：写一行进度文案是瞬时操作，
            // 而把探测本身包成不可取消会让用户退出时白等十几秒。
            mutableState.value = mutableState.value.copy(
                progress = "正在做 TEE 密钥自测（部分设备要十几秒）",
            )
            runCatching {
                if (challenge != null) AttestationProbe.probe(challenge) else AttestationProbe.probe()
            }.getOrNull()
        }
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

    internal fun collectAll(decorate: (DeviceSnapshot) -> DeviceSnapshot, plan: CapturePlan = CapturePlan.FULL, route: RouteCheck? = null, usb: UsbCheck? = null, gnss: GnssCheck? = null) {
        if (plan == CapturePlan.GNSS && gnss == null) return
        if (busy()) return
        val startedAt = System.currentTimeMillis()
        mutableState.value = mutableState.value.copy(
            refreshing = true, fullStage = 1, error = null,
            progress = "准备中", captureStartedAt = startedAt,
        )
        viewModelScope.launch {
            try {
                val fresh = withContext(Dispatchers.IO) {
                    repository.collect(refreshRadio = true) { done, total, title ->
                        // 从 IO 线程写 StateFlow 是安全的（它是线程安全的）。
                        // 这里只更新文案，不碰其它字段：采集中途改 snapshot 会让界面闪。
                        mutableState.value = mutableState.value.copy(
                            fullStage = 1,
                            progress = captureProgressText(done, total, title),
                        )
                    }
                }
                val tested = if (plan.runsKeyCheck) {
                    mutableState.value = mutableState.value.copy(fullStage = 2, progress = "正在自测签名密钥")
                    withKey(fresh)
                } else fresh
                val result = captureLocalExperiments(tested, plan,
                    decode = {
                        mutableState.value = mutableState.value.copy(fullStage = 3, progress = "正在测视频解码")
                        withContext(Dispatchers.IO) { probeMediaDecode(getApplication()) }
                    },
                    graphics = {
                        mutableState.value = mutableState.value.copy(fullStage = 4, progress = "正在测图形栈")
                        withContext(Dispatchers.IO) { probeGraphics() }
                    })
                val complete = decorate(when {
                    gnss != null -> gnssEvidence(result,gnss)
                    usb != null -> usbEvidence(result,usb)
                    route != null -> routeEvidence(result,route)
                    else -> result
                })
                mutableState.value = mutableState.value.copy(fullStage = 5, progress = "正在保存报告")
                val saveError = try {
                    saveSample(complete)
                    null
                } catch (e: CancellationException) {
                    throw e
                } catch (e: Exception) {
                    if (plan != CapturePlan.FULL) throw e
                    currentId = null
                    "安全检查已完成，本机报告保存失败。可在首页导出当前采样。"
                }
                mutableState.value = MainUiState(snapshot = complete, error = saveError,
                    captureSecurityReady = plan == CapturePlan.FULL)
            } catch (e: CancellationException) { throw e }
            catch (e: Exception) { mutableState.value = mutableState.value.copy(refreshing = false, fullStage = 0,
                error = "本次整体获取未完成，未上传：" + e.javaClass.simpleName) }
        }
    }

    // A passive launch/permission refresh updates the inspector only. The first manual
    // upload may adopt that snapshot when the shelf is empty.
    internal fun selectReport(id: String?, snapshot: DeviceSnapshot?) {
        if (busy()) return
        mutableUpload.value = null
        mutableState.value = mutableState.value.copy(saving = true, error = null)
        viewModelScope.launch {
            try {
                val selected = id ?: currentId ?: snapshot?.let { saveSample(it) } ?: return@launch
                mutableUpload.value = withContext(shelfIO) { shelf?.get(selected) }
            } catch (e: CancellationException) { throw e }
            catch (e: Exception) { mutableState.value = mutableState.value.copy(error = "读取本机报告失败，请重试。") }
            finally { mutableState.value = mutableState.value.copy(saving = false) }
        }
    }

    internal fun removeReport(id: String) {
        if (busy()) return
        mutableState.value = mutableState.value.copy(saving = true)
        viewModelScope.launch {
            try {
                withContext(shelfIO) { shelf?.remove(id) }
                if (id == currentId) currentId = null
                if (id == mutableUpload.value?.report?.requestId) mutableUpload.value = null
                reloadShelf()
            } catch (e: CancellationException) { throw e }
            catch (e: Exception) { mutableState.value = mutableState.value.copy(error = "删除本机报告失败，请重试。") }
            finally { mutableState.value = mutableState.value.copy(saving = false) }
        }
    }

    internal fun setFeedback(text: String) { mutableUpload.value?.edit(feedback = text)?.let(::editDraft) }
    private fun editDraft(draft: SampleUpload) {
        if (draft.attempted || draft == mutableUpload.value) return
        mutableUpload.value = draft
        viewModelScope.launch {
            try { withContext(shelfIO) { shelf?.edit(draft) } }
            catch (e: CancellationException) { throw e }
            catch (e: Exception) { mutableState.value = mutableState.value.copy(error = "本次备注或关联选择未保存，请重试。") }
        }
    }
    internal fun setAssociation(link: Boolean) {
        val target = endpoint ?: return
        val draft = mutableUpload.value ?: return
        if (draft.attempted) return
        editDraft(draft.edit(linked = link))
        AssetIdentity.saveChoice(getApplication(),target,link)
    }
    internal fun submitUpload() {
        val target = endpoint ?: return
        val store = shelf ?: return
        val attempt = mutableUpload.value?.begin() ?: return
        mutableUpload.value = attempt
        viewModelScope.launch {
            try {
                val bytes = withContext(shelfIO) { store.freeze(attempt) }
                val receipt = withContext(Dispatchers.IO) {
                    val received = sendLanReport(target, bytes, if (attempt.associate) AssetIdentity.key(getApplication(),target) else null)
                    store.finish(attempt.report.requestId, received)
                    received
                }
                mutableUpload.value = attempt.copy(sending = false, receipt = receipt)
                mutableSaved.value = mutableSaved.value.map { if (it.id == attempt.report.requestId) it.copy(sent = true) else it }
            } catch (e: CancellationException) { throw e }
            catch (e: Exception) { mutableUpload.value = attempt.copy(sending = false, error =
                if (e is LanFailure) e.message.orEmpty() else "报告已保存在手机。请连接后台所在的 Wi-Fi，再上传这份报告。") }
        }
    }
}
