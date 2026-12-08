package com.sigmark.app.ui

// 品牌区：Scaffold.topBar 那一行——图标、标题、一句状态、刷新与导出。
// 拆出来的理由：它是固定不滚动的一层，只依赖快照计数和两个回调，
// 和列表内容没有任何关系，单独成文件后改品牌区不用碰列表骨架。

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.Image
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Button
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.sigmark.app.R
import com.sigmark.app.model.DeviceSnapshot
import com.sigmark.app.model.ValueStatus

@Composable
internal fun BrandHeader(snapshot: DeviceSnapshot?, busy: Boolean, onRefresh: () -> Unit,
    onExportRequest: () -> Unit) {
    // ① 品牌区：固定的 Scaffold.topBar。这里只放「标题 + 一句状态」和两个动作，
    //    不承载任何列表内容——它因此不会和下面的列表争空间，也不可能压住任何标题。
    val statusLine = when {
        snapshot == null -> "尚未采集 · 点按「刷新」开始本机采集"
        else -> {
            val total = snapshot.sections.sumOf { it.items.size }
            val available = snapshot.sections.sumOf { s -> s.items.count { it.status == ValueStatus.AVAILABLE } }
            "${snapshot.sections.size} 分类 · $total 项 · $available 已获取"
        }
    }
    Surface(color = Ink) {
        Row(Modifier.fillMaxWidth().padding(horizontal = Space.Lg, vertical = Space.Sm),
            verticalAlignment = Alignment.CenterVertically) {
            Image(painter = painterResource(R.mipmap.ic_launcher), contentDescription = "SigMark 图标",
                modifier = Modifier.size(40.dp))
            Spacer(Modifier.width(Space.Md))
            Column(Modifier.weight(1f)) {
                // 品牌标题只给字阶、不写 height()：行高由 typography 提供，汉字上下伸部不会被裁
                Text("印迹  SigMark", color = InkText, style = MaterialTheme.typography.titleMedium)
                Spacer(Modifier.height(Space.Xs))
                // 一句状态：这是品牌区的第二行，不是悬浮条
                Text(statusLine, color = Muted, style = MaterialTheme.typography.labelMedium,
                    maxLines = 1, overflow = TextOverflow.Ellipsis)
            }
            Spacer(Modifier.width(Space.Sm))
            OutlinedButton(onClick = onRefresh, enabled = !busy,
                contentPadding = PaddingValues(horizontal = Space.Md),
                shape = RoundedCornerShape(RadiusSmall), border = BorderStroke(1.dp, Stroke)) {
                Text(if (busy) "采集中" else "刷新", style = MaterialTheme.typography.labelMedium)
            }
            Spacer(Modifier.width(Space.Sm))
            Button(onClick = onExportRequest, enabled = snapshot != null,
                contentPadding = PaddingValues(horizontal = Space.Md),
                shape = RoundedCornerShape(RadiusSmall)) { Text("导出", style = MaterialTheme.typography.labelMedium) }
        }
    }
}
