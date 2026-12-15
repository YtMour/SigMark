package com.sigmark.app.ui

// 屏幕骨架：Scaffold + 顶部品牌区 + 三个列表层（概览 / 搜索 / 筛选）+ 内容列表 + 弹窗宿主。
// 拆出来的理由：这 19 个屏幕级开关（rememberSaveable）只由骨架和概览区读写，
// 13 个面板又只由这些开关控制；把它们和 MainActivity 的权限、导出管线分开，
// Activity 才不会又长回 300 行，弹窗也不用拆成一个几十个参数的函数。

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import com.sigmark.app.AccessAction
import com.sigmark.app.BuildConfig
import com.sigmark.app.CollectionAccess
import com.sigmark.app.ConfigurationEvidencePanel
import com.sigmark.app.GnssCheckPanel
import com.sigmark.app.MainUiState
import com.sigmark.app.MediaProbePanel
import com.sigmark.app.NetworkTimeline
import com.sigmark.app.PrivacyPanel
import com.sigmark.app.RecheckPanel
import com.sigmark.app.RouteExperimentPanel
import com.sigmark.app.SecurityPanel
import com.sigmark.app.SelfCheckPanel
import com.sigmark.app.VerdictPanel
import com.sigmark.app.SensorMonitor
import com.sigmark.app.UploadBatchProgress
import com.sigmark.app.UsbExperimentPanel
import com.sigmark.app.VisibleApps
import com.sigmark.app.collector.CapturePlan
import com.sigmark.app.collector.RouteCheck
import com.sigmark.app.lan.AppUpdate
import com.sigmark.app.lan.LanReportDialog
import com.sigmark.app.lan.SampleUpload
import com.sigmark.app.lan.SavedReportsDialog
import com.sigmark.app.lan.SavedSample
import com.sigmark.app.model.DeviceSnapshot

@Composable
internal fun SigMarkScreen(
    state: MainUiState, upload: SampleUpload?, saved: List<SavedSample>, batch: UploadBatchProgress,
    onCollectAll: (CapturePlan) -> Unit,
    onOpenUpload: (String?, DeviceSnapshot?) -> Unit, onRemove: (String) -> Unit,
    onAssociate: (Boolean) -> Unit, onFeedback: (String) -> Unit, onSubmit: () -> Unit,
    onUploadAll: () -> Unit,
    onTestKey: () -> Unit,
    onRefresh: () -> Unit,
    onRoute: (RouteCheck) -> Unit,
    onUsb: (com.sigmark.app.collector.UsbCheck) -> Unit,
    onGnss: (com.sigmark.app.collector.GnssCheck) -> Unit,
    access: CollectionAccess,
    permissionFeedback: String?,
    onCellPermission: () -> Unit,
    onAppSettings: () -> Unit,
    onLocationSettings: () -> Unit,
    onPhonePermission: () -> Unit,
    onTimelineExport: (String) -> Unit,
    onExport: (DeviceSnapshot) -> Unit,
    onIdentityExport: (DeviceSnapshot) -> Unit,
) {
    var query by rememberSaveable { mutableStateOf("") }
    var selected by rememberSaveable { mutableStateOf("all") }
    var issuesOnly by rememberSaveable { mutableStateOf(false) }
    var hardwareOnly by rememberSaveable { mutableStateOf(false) }
    var showExportConfirmation by rememberSaveable { mutableStateOf(false) }
    var showCellExplanation by rememberSaveable { mutableStateOf(false) }
    var showSensors by rememberSaveable { mutableStateOf(false) }
    var showVisibleApps by rememberSaveable { mutableStateOf(false) }
    var showUpdate by remember { mutableStateOf(false) }
    var showTimeline by remember { mutableStateOf(false) }
    var showMediaProbe by rememberSaveable { mutableStateOf(false) }
    var showPlans by rememberSaveable { mutableStateOf(false) }
    var showRouteExperiment by rememberSaveable { mutableStateOf(false) }
    var showUsbExperiment by rememberSaveable { mutableStateOf(false) }
    var showGnssCheck by rememberSaveable { mutableStateOf(false) }
    var showConfigurationEvidence by rememberSaveable { mutableStateOf(false) }
    var showSecurity by rememberSaveable { mutableStateOf(false) }
    var showRecheck by rememberSaveable { mutableStateOf(false) }
    var showSelfCheck by rememberSaveable { mutableStateOf(false) }
    var showPrivacy by rememberSaveable { mutableStateOf(false) }
    var showVerdict by rememberSaveable { mutableStateOf(false) }
    var showPhoneExplanation by rememberSaveable { mutableStateOf(false) }
    val context = LocalContext.current
    var showUpload by rememberSaveable { mutableStateOf(false) }
    var showShelf by rememberSaveable { mutableStateOf(false) }
    val snapshot = state.snapshot
    val busy = state.refreshing || state.testingKey || state.saving || upload?.sending == true || batch.running
    // The upload shelf is gated by whether a collector origin was compiled in, not by the build
    // type. A release build with no origin stays fully offline; a release build that was given an
    // origin is a real deployment and must be able to upload, or the shipped app can never report.
    val lanEnabled = BuildConfig.LAN_ORIGIN.isNotEmpty()
    val issueCount = issueCountOf(snapshot)
    val hardware = remember(snapshot) { hardwareItems(snapshot) }
    val sections = remember(snapshot, query, selected, issuesOnly, hardwareOnly) {
        visibleSections(snapshot, query, selected, issuesOnly, hardwareOnly)
    }
    val listState = rememberLazyListState()
    val accessActions = accessActionsOf(snapshot, access)
    val openAccessAction: (AccessAction) -> Unit = {
        when (it) {
            AccessAction.PHONE -> showPhoneExplanation = true
            AccessAction.FINE -> showCellExplanation = true
            AccessAction.LOCATION -> onLocationSettings()
            AccessAction.RECHECK -> showRecheck = true
        }
    }

    // ── 屏幕结构（自上而下，一层一个容器，绝不叠放）──────────────────────────
    //  ① 品牌区：Scaffold.topBar，固定不随列表滚动 —— 图标 + 标题 + 一句状态 + 刷新/导出
    //  ② 概览与操作：LazyColumn 的第 1 个 item
    //  ③ 搜索：第 2 个 item
    //  ④ 筛选：第 3 个 item —— 列表标题一行，其下一条可横向滚动的 chip 行；
    //     「待确认 · N」是筛选状态，作为 chip 落在这一行里，不再是压在标题上的横条
    //  ⑤ 内容列表：其后的 items，每个分类一张卡
    // 层与层之间只有 LazyColumn 的 verticalArrangement 留白；没有一处用 Box 叠放去压文字。
    Scaffold(
        containerColor = Ink,
        topBar = { BrandHeader(snapshot, busy, onRefresh, onExportRequest = { showExportConfirmation = true }) },
    ) { padding ->
        LazyColumn(
            state = listState,
            modifier = Modifier.fillMaxSize().padding(padding),
            contentPadding = PaddingValues(top = Space.Lg, bottom = Space.Xxl),
            verticalArrangement = Arrangement.spacedBy(Space.Md),
        ) {
            // ② 概览 + 采集操作：一个 Column 顺排，彼此靠 spacedBy 留白
            item(key = "overview") {
                DeviceOverview(
                    snapshot = snapshot, state = state, saved = saved, busy = busy, lanEnabled = lanEnabled,
                    hardware = hardware, hardwareOnly = hardwareOnly, accessActions = accessActions,
                    onCollectAll = onCollectAll, onShelf = { showShelf = true },
                    onSecurity = { showSecurity = true }, onRecheck = { showRecheck = true },
                    onPlans = { showPlans = true }, onRouteExperiment = { showRouteExperiment = true },
                    onTimeline = { showTimeline = true }, onUpdate = { showUpdate = true },
                    onSensors = { showSensors = true }, onVisibleApps = { showVisibleApps = true },
                    onMediaProbe = { showMediaProbe = true }, onUsbExperiment = { showUsbExperiment = true },
                    onGnssCheck = { showGnssCheck = true },
                    onConfigurationEvidence = { showConfigurationEvidence = true },
                    onSelfCheck = { showSelfCheck = true }, onPrivacy = { showPrivacy = true },
                    onVerdict = { showVerdict = true },
                    onQuery = { query = it }, onSelect = { selected = it },
                    onIssuesOnly = { issuesOnly = it }, onHardwareOnly = { hardwareOnly = it },
                )
            }
            // ③ 搜索：独立一层，左右各留屏幕边距
            item(key = "search") {
                SearchBox(query, onChange = { query = it }, modifier = Modifier.padding(horizontal = Space.Lg))
            }
            // ④ 筛选：先一行「采集记录」标题 + 计数，再一条 chip 行。
            //    「待确认 · N」不再是挂在标题右侧的悬浮横条，而是 chip 行里的一个筛选药丸——
            //    标题独占一行、chip 独占下一行，两者物理上不可能叠在一起。
            item(key = "filters") {
                FilterBar(
                    itemCount = sections.sumOf { it.items.size },
                    allSections = snapshot?.sections.orEmpty(),
                    selected = selected, issuesOnly = issuesOnly, issueCount = issueCount,
                    onSelect = { selected = it },
                    onToggleIssues = { issuesOnly = !issuesOnly; selected = "all" },
                )
            }
            state.error?.let { error ->
                item { ErrorNote(error) }
            }
            if (snapshot == null && state.refreshing) {
                item { LoadingState() }
            } else if (sections.isEmpty()) {
                item { EmptyState(onReset = { query = ""; issuesOnly = false; hardwareOnly = false; selected = "all" }) }
            } else {
                items(sections, key = { it.key }) { section ->
                    SectionCard(section, Modifier.padding(horizontal = Space.Lg),
                        showAll = query.isNotBlank() || selected != "all" || issuesOnly || hardwareOnly,
                        access = access, busy = busy, onAccessAction = openAccessAction,
                        onGnssCheck = { showGnssCheck = true })
                }
            }
            item { FooterNote() }
        }
    }
    if (showExportConfirmation && snapshot != null) {
        AlertDialog(
            onDismissRequest = { showExportConfirmation = false },
            title = { Text("导出设备报告") },
            text = { Text("本地 JSON 含构建指纹、设备配置摘要、时区与语言、应用安装和签名信息、运营商及可用无线参数。请检查后再分享。实时传感器读数不写入报告。") },
            confirmButton = {
                TextButton(onClick = {
                    showExportConfirmation = false
                    onExport(snapshot)
                }) { Text("选择保存位置") }
            },
            dismissButton = {
                TextButton(onClick = { showExportConfirmation = false }) { Text("取消") }
            },
        )
    }
    if (showCellExplanation) AlertDialog(
        onDismissRequest = { showCellExplanation = false },
        title = { Text("查看小区无线参数") },
        text = { Column {
            Text("Android 将小区频段、信道号和信号视为位置相关信息，因此需要精确位置权限。印迹只读取系统的无线缓存，不读坐标、小区 ID 或邻区列表；授权本身不会上传。选择「暂不授权」仍可查看运营商及 Wi-Fi。")
            TextButton(onClick = { showCellExplanation = false; showRecheck = true; onAppSettings() }) { Text("打开应用权限设置") }
        } },
        confirmButton = { TextButton(onClick = { showCellExplanation = false; showRecheck = true; onCellPermission() }) { Text("继续授权精确位置") } },
        dismissButton = { TextButton(onClick = { showCellExplanation = false }) { Text("暂不授权") } },
    )
    if (showShelf && (!showUpload || (upload == null && !state.saving))) SavedReportsDialog(saved,
        snapshot != null && saved.none { it.time == snapshot.collectedAt }, busy, state.error, batch,
        { id -> onOpenUpload(id, snapshot); showUpload = true }, onRemove, onUploadAll) { showShelf = false; showUpload = false }
    if (showShelf && showUpload && upload != null) LanReportDialog(upload, onAssociate, onFeedback, onSubmit) { showUpload = false }
    if (showSensors) SensorMonitor { showSensors = false }
    if (showTimeline) NetworkTimeline(onTimelineExport) { showTimeline = false }
    if (showRecheck && !showCellExplanation && !showPhoneExplanation && snapshot != null)
        RecheckPanel(snapshot, access, permissionFeedback, state.refreshing, onRefresh,
        close = { showRecheck = false },
        requestCell = { showCellExplanation = true }, requestPhone = { showPhoneExplanation = true },
        appSettings = onAppSettings, locationSettings = onLocationSettings)
    if (showSecurity && snapshot != null) SecurityPanel(snapshot, state.testingKey, state.refreshing, onTestKey, onIdentityExport) { showSecurity = false }
    if (showPhoneExplanation) AlertDialog(
        onDismissRequest = { showPhoneExplanation = false },
        title = { Text("授权电话状态") },
        text = { Column {
            Text("用于读取该 Android 版本可提供的蜂窝数据制式、逻辑卡槽和服务状态。不读取号码或 SIM 标识。小区频段的精确位置权限可单独选择。授权不会上传报告。")
            TextButton(onClick = { showPhoneExplanation = false; showRecheck = true; onAppSettings() }) { Text("打开应用权限设置") }
        } },
        confirmButton = { TextButton(onClick = { showPhoneExplanation = false; showRecheck = true; onPhonePermission() }) { Text("继续授权电话状态") } },
        dismissButton = { TextButton(onClick = { showPhoneExplanation = false }) { Text("暂不授权") } },
    )
    if (showVisibleApps) VisibleApps { showVisibleApps = false }
    if (showMediaProbe) MediaProbePanel { showMediaProbe = false }
    if (showRouteExperiment) RouteExperimentPanel(busy = busy, onSave = { showRouteExperiment = false; onRoute(it) },
        onClose = { showRouteExperiment = false })
    if (showUsbExperiment) UsbExperimentPanel(busy, onSave={showUsbExperiment=false;onUsb(it)},onClose={showUsbExperiment=false})
    if (showGnssCheck) GnssCheckPanel(snapshot?.sections?.firstOrNull { it.key == "system" }?.items.orEmpty(),
        access, busy, lanEnabled, onCellPermission, onLocationSettings,
        onSave={showGnssCheck=false;onGnss(it)},onClose={showGnssCheck=false})
    if (showConfigurationEvidence) ConfigurationEvidencePanel(snapshot,busy,state.error,lanEnabled,onRefresh) { showConfigurationEvidence=false }
    if (showSelfCheck) SelfCheckPanel(snapshot) { showSelfCheck = false }
    if (showPrivacy) PrivacyPanel { showPrivacy = false }
    if (showVerdict) VerdictPanel(snapshot) { showVerdict = false }
    if (showPlans) AlertDialog(
        onDismissRequest = { showPlans = false },
        title = { Text("选择验收方案") },
        text = { Column(Modifier.verticalScroll(rememberScrollState())) {
            Text("每次运行保存独立采样。选「上传报告」并确认后才发送。")
            CapturePlan.entries.forEach { plan ->
                TextButton(enabled = !busy, onClick = {
                    showPlans=false
                    when(plan) {
                        CapturePlan.USB -> showUsbExperiment=true
                        CapturePlan.GNSS -> showGnssCheck=true
                        CapturePlan.NETWORK -> showRouteExperiment=true
                        else -> onCollectAll(plan)
                    }
                }) { Text(plan.title) }
                Text(plan.description, style = MaterialTheme.typography.bodySmall)
            }
        } },
        confirmButton = { TextButton(onClick = { showPlans = false }) { Text("关闭") } },
    )
    if (showUpdate) AppUpdate(context) { showUpdate = false }
}
