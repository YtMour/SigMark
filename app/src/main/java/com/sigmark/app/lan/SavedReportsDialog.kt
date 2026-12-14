package com.sigmark.app.lan

import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import com.sigmark.app.UploadBatchProgress
import com.sigmark.app.batchProgressText
import java.text.DateFormat
import java.util.Date

@Composable
internal fun SavedReportsDialog(rows: List<SavedSample>, canUseCurrent: Boolean, busy: Boolean, error: String?,
    batch: UploadBatchProgress, select: (String?)->Unit, remove: (String)->Unit, uploadAll: ()->Unit, close: ()->Unit) {
    var removing by remember { mutableStateOf<SavedSample?>(null) }
    var history by remember { mutableStateOf(false) }
    val pending = rows.filterNot { it.sent }
    val sent = rows.filter { it.sent }
    fun title(row: SavedSample) = networkLabel(row.network) + " · " + DateFormat.getDateTimeInstance(DateFormat.SHORT, DateFormat.MEDIUM).format(Date(row.time))
    if (removing != null) {
        val row = requireNotNull(removing)
        AlertDialog(onDismissRequest = { removing = null }, title = { Text("删除本机副本？") },
            text = { Text(title(row) + if (row.sent) "。后台已收到的报告会保留。" else "。这份报告还未确认上传，删除后无法从手机恢复。") },
            confirmButton = { TextButton(onClick = { removing = null; remove(row.id) }) { Text("删除本机副本") } },
            dismissButton = { TextButton(onClick = { removing = null }) { Text("保留") } })
        return
    }
    AlertDialog(onDismissRequest = close, title = { Text("上传报告") }, text = {
        LazyColumn(Modifier.heightIn(max = 470.dp),verticalArrangement = Arrangement.spacedBy(8.dp)) {
            error?.let { item { Text(it, color=MaterialTheme.colorScheme.error) } }
            // 批量上传的进度必须落在对话框里而不是只在按钮上：一份报告要几秒，
            // 12 份就是半分钟以上，期间如果没有任何变化，用户会以为卡死或者干脆点关闭。
            batchProgressText(batch)?.let { text ->
                item {
                    Text(text, style = MaterialTheme.typography.titleSmall,
                        color = if (batch.running) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurface)
                }
            }
            if (pending.isNotEmpty()) item {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Text("待上传（" + pending.size + "）", style = MaterialTheme.typography.titleMedium,
                        modifier = Modifier.weight(1f))
                    // 「全部上传」：一次把待上传队列按列表顺序发完。
                    // 原来只能一份份点「选择这份报告」，实测 12 份积压时根本没人点。
                    TextButton(enabled = !busy, onClick = uploadAll) { Text("全部上传") }
                }
            }
            if (pending.isEmpty() && !canUseCurrent) item { Text("没有待上传的报告") }
            items(pending,key={it.id}) { row ->
                SavedRow(title(row), false, busy, { select(row.id) }, { removing = row },
                    status = when {
                        batch.running && batch.current == row.id -> "上传中…"
                        // 有原因就说原因：这一行是用户修「为什么没传上去」的入口，
                        // 只写「上次未送达」等于把 1.35.0 修掉的缺陷在批量路径里又养了一遍。
                        // 原因表里没有（历史批次）才退回原文案。
                        row.id in batch.failedIds -> batch.failures[row.id]?.let { uploadFailureText(it) }
                            ?: "上次未送达，仍在待上传"
                        else -> null
                    },
                    statusError = !batch.running && row.id in batch.failedIds)
            }
            if (canUseCurrent) item { OutlinedButton(onClick={ select(null) },enabled=!busy) { Text("使用首页这次结果") } }
            if (sent.isNotEmpty()) item { TextButton(onClick={ history = !history }) { Text((if(history) "收起已上传" else "查看已上传")+"（"+sent.size+"）") } }
            if (history) items(sent,key={it.id}) { row -> SavedRow(title(row),true,busy,{select(row.id)},{removing=row}) }
        }
    },confirmButton={ TextButton(onClick=close) { Text("关闭") } })
}

@Composable
private fun SavedRow(title: String, sent: Boolean, busy: Boolean, open: ()->Unit, remove: ()->Unit,
    status: String? = null, statusError: Boolean = false) {
    Column { HorizontalDivider(); Text(title,modifier=Modifier.padding(top=8.dp))
        if (status != null) Text(status, style = MaterialTheme.typography.labelMedium,
            color = if (statusError) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.primary)
        Row {
        TextButton(enabled=!busy,onClick=open) { Text(if(sent) "查看上传结果" else "选择这份报告") }
        TextButton(enabled=!busy,onClick=remove) { Text("删除副本") }
    } }
}
