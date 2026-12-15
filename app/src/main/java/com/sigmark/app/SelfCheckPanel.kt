package com.sigmark.app

// 采集自检（ROADMAP L2 的第二件）：列出「哪些字段没读到、为什么」。
//
// 数据全部来自当前快照——报告里本来就有 status/reason/note/errno，只是散在 12 张分类卡里，
// 用户要自己翻 275 项才能凑出答案。这一页把它们按状态收拢成一屏：读不到的是被系统拒绝、
// 还是节点不存在、还是可选字段没声明，逐条带原因和来源。
//
// 汇总函数是纯函数：排序、过滤、原因拼接收进 selfCheckSummary()，单测每次提交钉一遍；
// Composable 只负责把已经排好的行画出来。
//
// 口径纪律（与缺陷总账 BL1 同源）：「读不到」不等于「没问题」——这一页只列没读到的，
// 不给分、不给清白；已获取的项只进计数头，不进列表。

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.unit.dp
import com.sigmark.app.model.DeviceInfoItem
import com.sigmark.app.model.DeviceSnapshot
import com.sigmark.app.model.ValueStatus
import com.sigmark.app.model.unavailableLabel
import com.sigmark.app.ui.Amber
import com.sigmark.app.ui.Muted
import com.sigmark.app.ui.Space
import com.sigmark.app.ui.Stroke

internal data class SelfCheckRow(
    val group: String,
    val title: String,
    val label: String,
    val reason: String,
    val source: String,
)

internal data class SelfCheckSummary(
    val total: Int,
    val available: Int,
    val restricted: Int,
    val unavailable: Int,
    val error: Int,
    /** 只含没读到的项，按分类出现顺序、组内按条目顺序。 */
    val rows: List<SelfCheckRow>,
)

/**
 * 没读到的原因文本：状态决定默认说法，note 与 errno 是采集器留下的补充证据，
 * 有就拼上、没有就空着——不给「未知」编一个位置。
 */
internal fun selfCheckReasonText(item: DeviceInfoItem): String {
    val parts = mutableListOf<String>()
    when (item.status) {
        // RESTRICTED 的默认说法是「系统拒绝」：读得到节点但权限/可见性挡住。
        // reason 有值时用它更精确的说法（PERMISSION_REQUIRED 等已有中文标签）。
        ValueStatus.RESTRICTED -> parts += if (item.reason == null) "系统拒绝读取" else unavailableLabel(item.reason)
        // ERROR 是采集器自己读炸了（errno 或异常），不是「节点不存在」，默认说法分开。
        ValueStatus.ERROR -> parts += if (item.reason == null) "读取出错" else unavailableLabel(item.reason)
        else -> parts += unavailableLabel(item.reason)
    }
    item.note?.trim()?.takeIf { it.isNotEmpty() }?.let { parts += it }
    item.errno?.let { parts += "errno=$it" }
    return parts.joinToString(" · ")
}

internal fun selfCheckSummary(snapshot: DeviceSnapshot?): SelfCheckSummary? {
    snapshot ?: return null
    var available = 0
    var restricted = 0
    var unavailable = 0
    var error = 0
    val rows = mutableListOf<SelfCheckRow>()
    snapshot.sections.forEach { section ->
        section.items.forEach { item ->
            when (item.status) {
                ValueStatus.AVAILABLE -> available += 1
                ValueStatus.RESTRICTED -> { restricted += 1; rows += rowOf(section, item) }
                ValueStatus.UNAVAILABLE -> { unavailable += 1; rows += rowOf(section, item) }
                ValueStatus.ERROR -> { error += 1; rows += rowOf(section, item) }
            }
        }
    }
    return SelfCheckSummary(available + restricted + unavailable + error, available, restricted, unavailable, error, rows)
}

private fun rowOf(section: com.sigmark.app.model.DeviceSection, item: DeviceInfoItem) = SelfCheckRow(
    group = section.key, title = section.title, label = item.label,
    reason = selfCheckReasonText(item), source = item.source,
)

@Composable
internal fun SelfCheckPanel(snapshot: DeviceSnapshot?, close: () -> Unit) {
    val summary = selfCheckSummary(snapshot)
    AlertDialog(onDismissRequest = close, title = { Text("采集自检") }, text = {
        if (summary == null) {
            Text("还没有采集快照。先跑一次「整体获取」，这一页会列出没读到的字段与原因。")
        } else {
            LazyColumn(Modifier.heightIn(max = 470.dp)) {
                item {
                    Text("共 ${summary.total} 项 · 已获取 ${summary.available} · 受限 ${summary.restricted} · 无数据 ${summary.unavailable} · 错误 ${summary.error}",
                        style = MaterialTheme.typography.titleSmall)
                    Text("只列没读到的项；读不到不等于有问题，也不计入清白——它是缺口清单，不是判决书。",
                        style = MaterialTheme.typography.bodySmall, color = Muted)
                    Spacer(Modifier.height(Space.Sm))
                }
                items(summary.rows, key = { "${it.group}:${it.label}" }) { row ->
                    Column(Modifier.fillMaxWidth()) {
                        HorizontalDivider(color = Stroke)
                        Row(Modifier.padding(top = Space.Sm), verticalAlignment = Alignment.CenterVertically) {
                            Text(row.title, style = MaterialTheme.typography.labelSmall, color = Muted, modifier = Modifier.weight(1f))
                            Text(row.source, style = MaterialTheme.typography.labelSmall.copy(fontFamily = FontFamily.Monospace), color = Muted)
                        }
                        Text(row.label, style = MaterialTheme.typography.bodyMedium)
                        Text(row.reason, style = MaterialTheme.typography.labelMedium, color = Amber)
                    }
                }
            }
        }
    }, confirmButton = { TextButton(onClick = close) { Text("关闭") } })
}