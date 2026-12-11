package com.sigmark.app

// 主屏幕的唯一状态持有者：把三个 StateFlow 与四类动作对象接到一起。
// 拆出来的理由：原来 285 行的类体把状态、加载、上传、刷新、事件分发全放在一起，
// 改一处上传逻辑要在同一个类里跨 200 行。现在这里只做三件事：
// 持有状态、装配协作对象、把公开 API 转调出去——逻辑一行没改，只是各归其位。

import android.app.Application
import androidx.lifecycle.AndroidViewModel
import androidx.lifecycle.viewModelScope
import com.sigmark.app.collector.CapturePlan
import com.sigmark.app.collector.DeviceRepository
import com.sigmark.app.collector.GnssCheck
import com.sigmark.app.collector.RouteCheck
import com.sigmark.app.collector.UsbCheck
import com.sigmark.app.lan.ReportShelf
import com.sigmark.app.lan.SampleUpload
import com.sigmark.app.lan.SavedSample
import com.sigmark.app.lan.lanEndpoint
import com.sigmark.app.lan.lanOriginLabel
import com.sigmark.app.model.DeviceSnapshot
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.asStateFlow

class MainViewModel(application: Application) : AndroidViewModel(application), ViewModelHost {
    private val mutableState = MutableStateFlow(MainUiState())

    // 两个可写的状态面由协作对象共享；下面再把它们投影成只读的 StateFlow。
    private val uploads = DraftSubscriptions<SampleUpload?>(null)
    private val samples = DraftSubscriptions<List<SavedSample>>(emptyList())
    // 「全部上传」的进度：对话框关掉后重新打开还要读得到，所以它和上报队列一样挂在 ViewModel 上。
    private val batches = DraftSubscriptions<UploadBatchProgress>(UploadBatchProgress.Idle)

    // 公开订阅面：MainActivity 与 ui/ 只读这三个，不能写。
    val state = mutableState.asStateFlow()
    internal val upload = uploads.state
    internal val saved = samples.state
    internal val batch = batches.state

    private val repository = DeviceRepository(application.applicationContext)
    private val endpoint = lanEndpoint(BuildConfig.LAN_ORIGIN)
    // 上传失败文案里的服务器地址：从构建参数算出来，与真正发请求用的 origin 同源，
    // 所以 -PSIGMARK_LAN_URL 换成哪台机器，屏幕上点名的就是哪台。
    private val lanOrigin = lanOriginLabel(BuildConfig.LAN_ORIGIN)
    private val shelf = endpoint?.let { ReportShelf(application, it.toString()) }
    private val shelfIO = Dispatchers.IO.limitedParallelism(1)

    private val reports = ReportLoader(this, endpoint, shelf, shelfIO, samples)
    private val loader = SnapshotLoader(this, repository, reports)
    private val tools = ToolActions(this, reports, loader)
    private val uploader = UploadCoordinator(this, endpoint, lanOrigin, shelf, shelfIO, uploads, samples, batches, reports)

    // ── ViewModelHost：协作对象只能通过这三样碰状态 ────────────────────────────
    override val app: Application get() = getApplication()
    override val scope: CoroutineScope get() = viewModelScope

    override fun busy(): Boolean =
        mutableState.value.let { it.refreshing || it.testingKey || it.saving } ||
            uploads.current?.sending == true || batches.current.running

    override fun commit(state: MainUiState) { mutableState.value = state }

    override fun edit(next: (MainUiState) -> MainUiState) { mutableState.value = next(mutableState.value) }

    override fun stateForTest(): MainUiState = mutableState.value

    init { tools.bootstrap() }

    // ── 对外 API：签名与行为都保持原样，实现转给对应的协作对象 ──────────────────
    fun refreshForAccessChange() = tools.refreshForAccessChange()

    fun refresh(refreshRadio: Boolean = false, decorate: (DeviceSnapshot) -> DeviceSnapshot = { it }) =
        loader.refresh(refreshRadio, decorate)

    fun testKey(decorate: (DeviceSnapshot) -> DeviceSnapshot) = tools.testKey(decorate)

    internal fun collectAll(decorate: (DeviceSnapshot) -> DeviceSnapshot, plan: CapturePlan = CapturePlan.FULL, route: RouteCheck? = null, usb: UsbCheck? = null, gnss: GnssCheck? = null) =
        loader.collectAll(decorate, plan, route, usb, gnss)

    internal fun selectReport(id: String?, snapshot: DeviceSnapshot?) = uploader.selectReport(id, snapshot)

    internal fun removeReport(id: String) = uploader.removeReport(id)

    internal fun setFeedback(text: String) = uploader.setFeedback(text)

    internal fun setAssociation(link: Boolean) = uploader.setAssociation(link)

    internal fun submitUpload() = uploader.submitUpload()

    /** 全部上传：报告库里的待上传队列，按列表顺序一份一份发。 */
    internal fun uploadAll() = uploader.submitAll()
}
