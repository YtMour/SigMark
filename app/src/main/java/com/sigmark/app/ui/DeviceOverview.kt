package com.sigmark.app.ui

// 设备概览卡 + 它下面那排操作按钮（整体获取 / 上传报告 / 采集进度 / 指纹安全 / 更多工具菜单 / 处理权限）。
// 拆出来的理由：概览是列表第 1 个 item，是被点得最多的一块内容；
// 它虽然要透传很多面板开关，但自身不持有任何屏幕级状态，可以整块搬出去。

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Button
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.sigmark.app.AccessAction
import com.sigmark.app.CaptureSecuritySummary
import com.sigmark.app.MainUiState
import com.sigmark.app.collector.CapturePlan
import com.sigmark.app.lan.SavedSample
import com.sigmark.app.model.DeviceInfoItem
import com.sigmark.app.model.DeviceSnapshot
import com.sigmark.app.model.ValueStatus
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale

@Composable
internal fun OverviewCard(snapshot: DeviceSnapshot?) {
    val system = snapshot?.sections?.firstOrNull { it.key == "system" }
    val model = system?.items?.firstOrNull { it.key == "model" }?.value ?: "等待采集"
    val release = system?.items?.firstOrNull { it.key == "release" }?.value ?: "—"
    val total = snapshot?.sections?.sumOf { it.items.size } ?: 0
    val available = snapshot?.sections?.sumOf { section ->
        section.items.count { it.status == ValueStatus.AVAILABLE }
    } ?: 0
    val issues = total - available
    // 概览是整屏唯一的大块，按设计走「大卡片」档（14），其余列表卡片是 12
    Card(shape = RoundedCornerShape(RadiusPanel),
        colors = CardDefaults.cardColors(containerColor = CardColor),
        border = BorderStroke(1.dp, Stroke)) {
        Column(Modifier.fillMaxWidth().padding(Space.Lg)) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Text("当前设备 · 应用视角", color = Teal,
                    style = MaterialTheme.typography.labelMedium, fontWeight = FontWeight.SemiBold,
                    modifier = Modifier.weight(1f))
                Text("LOCAL SNAPSHOT", color = Muted,
                    style = MaterialTheme.typography.labelSmall.copy(fontFamily = FontFamily.Monospace))
            }
            Spacer(Modifier.height(Space.Sm))
            Text(model, color = InkText, style = MaterialTheme.typography.headlineMedium,
                maxLines = 1, overflow = TextOverflow.Ellipsis)
            Text("Android $release  ·  ${snapshot?.sections?.size ?: 0} 分类  ·  $total 项",
                color = Muted, style = MaterialTheme.typography.labelMedium)
            Spacer(Modifier.height(Space.Md))
            HorizontalDivider(color = Stroke)
            Spacer(Modifier.height(Space.Md))
            Row(verticalAlignment = Alignment.CenterVertically) {
                Box(Modifier.size(6.dp).background(Teal, CircleShape))
                Spacer(Modifier.width(Space.Sm))
                Text("$available 已获取", color = InkText, style = MaterialTheme.typography.labelMedium)
                Spacer(Modifier.width(Space.Lg))
                Box(Modifier.size(6.dp).background(Amber, CircleShape))
                Spacer(Modifier.width(Space.Sm))
                Text("$issues 待确认", color = Amber, style = MaterialTheme.typography.labelMedium)
                Spacer(Modifier.weight(1f))
                Text(snapshot?.let { SimpleDateFormat("HH:mm:ss", Locale.getDefault()).format(Date(it.collectedAt)) } ?: "—",
                    color = Muted,
                    style = MaterialTheme.typography.labelMedium.copy(fontFamily = FontFamily.Monospace))
            }
        }
    }
}

@Composable
internal fun DeviceOverview(
    snapshot: DeviceSnapshot?,
    state: MainUiState,
    saved: List<SavedSample>,
    busy: Boolean,
    lanEnabled: Boolean,
    hardware: List<DeviceInfoItem>,
    hardwareOnly: Boolean,
    accessActions: Set<AccessAction>,
    onCollectAll: (CapturePlan) -> Unit,
    onShelf: () -> Unit,
    onSecurity: () -> Unit,
    onRecheck: () -> Unit,
    onPlans: () -> Unit,
    onRouteExperiment: () -> Unit,
    onTimeline: () -> Unit,
    onUpdate: () -> Unit,
    onSensors: () -> Unit,
    onVisibleApps: () -> Unit,
    onMediaProbe: () -> Unit,
    onUsbExperiment: () -> Unit,
    onGnssCheck: () -> Unit,
    onConfigurationEvidence: () -> Unit,
    onSelfCheck: () -> Unit,
    onPrivacy: () -> Unit,
    onVerdict: () -> Unit,
    onQuery: (String) -> Unit,
    onSelect: (String) -> Unit,
    onIssuesOnly: (Boolean) -> Unit,
    onHardwareOnly: (Boolean) -> Unit,
) {
    var showTools by remember { mutableStateOf(false) }
    Column(
        modifier = Modifier.padding(horizontal = Space.Lg),
        verticalArrangement = Arrangement.spacedBy(Space.Md),
    ) {
        OverviewCard(snapshot)
        if (snapshot == null && saved.isNotEmpty()) OutlinedButton(onClick = onShelf,
            shape = RoundedCornerShape(RadiusSmall)) { Text("上传报告") }
        if (snapshot != null) {
            Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(Space.Sm)) {
                Button(enabled = !busy, onClick = { onCollectAll(CapturePlan.FULL) }, modifier = Modifier.weight(1f),
                    // M3 Button 的默认形状是整胶囊，主题 shapes 管不到它：显式压成直角。
                    shape = RoundedCornerShape(RadiusSmall)) { Text("整体获取") }
                if (lanEnabled) OutlinedButton(enabled = !busy, onClick = onShelf, modifier = Modifier.weight(1f),
                    shape = RoundedCornerShape(RadiusSmall)) {
                    Text("上传报告")
                }
            }
            // 采集中显示三样东西：在做什么、到第几组、已经用了多少秒。
            //
            // 为什么必须显示秒数：整次采集约 30 秒，而最慢的一段是 12 个采集组
            // 的循环。只显示「正在采集」时，用户看到的是半分钟不变的四个字，
            // 无法区分「在干活」和「卡死了」。秒数在跳，本身就是活着的证据。
            if (state.fullStage > 0) {
                val startedAt = state.captureStartedAt
                var elapsed by remember(startedAt) { mutableStateOf(0L) }
                LaunchedEffect(startedAt) {
                    if (startedAt <= 0L) return@LaunchedEffect
                    while (true) {
                        elapsed = (System.currentTimeMillis() - startedAt) / 1000
                        kotlinx.coroutines.delay(500)
                    }
                }
                val stageText = state.progress ?: when (state.fullStage) {
                    1 -> "正在采集"
                    5 -> "正在保存报告"
                    else -> "正在检查"
                }
                Text(
                    if (startedAt > 0L) "$stageText · 已用 $elapsed 秒" else stageText,
                    color = Muted, style = MaterialTheme.typography.labelMedium,
                )
            }
            if (state.captureSecurityReady && !busy) {
                CaptureSecuritySummary(snapshot, onDetails = onSecurity)
            }
            // 工具入口做成药丸：裸 TextButton 在深色舞台上看是两行浮字，
            // 没有可点的边界，观感像没排完版的链接。药丸给它们边界和高度。
            Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(Space.Sm)) {
                if (!state.captureSecurityReady) ToolChip("指纹安全", onSecurity)
                Box(Modifier.weight(1f), contentAlignment = Alignment.Center) {
                    ToolChip("更多工具", onClick = { showTools = true })
                    DropdownMenu(expanded = showTools, onDismissRequest = { showTools = false }) {
                        DropdownMenuItem(text = { Text("权限与复测") }, enabled = !busy,
                            onClick = { showTools = false; onRecheck() })
                        DropdownMenuItem(text = { Text("选择验收方案") }, enabled = !busy,
                            onClick = { showTools = false; onPlans() })
                        DropdownMenuItem(text = { Text("网络切换实验") }, enabled = !busy,
                            onClick = { showTools = false; onRouteExperiment() })
                        if (hardware.isNotEmpty()) DropdownMenuItem(
                            text = { Text(if (hardwareOnly) "返回全部采集项" else "查看扩展采集") },
                            onClick = { showTools = false; onHardwareOnly(!hardwareOnly); onQuery(""); onIssuesOnly(false); onSelect("all") })
                        DropdownMenuItem(text = { Text("链路记录") }, onClick = { showTools = false; onTimeline() })
                        if (lanEnabled) DropdownMenuItem(text = { Text("检查更新") }, onClick = { showTools = false; onUpdate() })
                        DropdownMenuItem(text = { Text("实时传感器") }, onClick = { showTools = false; onSensors() })
                        DropdownMenuItem(text = { Text("可见应用") }, onClick = { showTools = false; onVisibleApps() })
                        DropdownMenuItem(text = { Text("视频解码实测") }, onClick = { showTools = false; onMediaProbe() })
                        DropdownMenuItem(text = { Text("USB 插拔实验") }, onClick = { showTools = false; onUsbExperiment() })
                        DropdownMenuItem(text = { Text("GNSS 读数核对") }, onClick = { showTools = false; onGnssCheck() })
                        DropdownMenuItem(text = { Text("机器码与节点证据") }, onClick = { showTools = false; onConfigurationEvidence() })
                        // L2 的两件硬门槛：自检列「哪些没读到、为什么」，隐私说明列「采了什么、发到哪」。
                        DropdownMenuItem(text = { Text("采集自检") }, onClick = { showTools = false; onSelfCheck() })
                        DropdownMenuItem(text = { Text("隐私说明") }, onClick = { showTools = false; onPrivacy() })
                        // L1：端上判定——同一条判定链的 wasm 构建在 App 里跑，离线出档位。
                        DropdownMenuItem(text = { Text("本机判定") }, onClick = { showTools = false; onVerdict() })
                    }
                }
            }
        }
        if (accessActions.any { it != AccessAction.RECHECK }) {
            OutlinedButton(enabled = !busy, onClick = onRecheck, modifier = Modifier.fillMaxWidth(),
                shape = RoundedCornerShape(RadiusSmall)) {
                Text("处理采集所需权限")
            }
        }
    }
}

/** 工具药丸：与网页 `.chip` 同高同圆角。裸 TextButton 在深色舞台上没有边界，
 *  看起来像两行浮着的链接；药丸给它高度、底色的药丸层和一圈比卡片亮一级的描边。 */
@Composable
private fun ToolChip(label: String, onClick: () -> Unit) {
    Box(Modifier
        .height(ChipHeight)
        .clip(RoundedCornerShape(RadiusSmall))
        .background(MintClover.Chip)
        .border(1.dp, Stroke, RoundedCornerShape(RadiusSmall))
        .clickable(onClick = onClick), contentAlignment = Alignment.Center) {
        Text(label, color = Teal, style = MaterialTheme.typography.labelMedium,
            modifier = Modifier.padding(horizontal = Space.Lg))
    }
}
