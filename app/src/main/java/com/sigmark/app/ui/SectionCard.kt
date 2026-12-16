package com.sigmark.app.ui

// 分类卡片与字段行：卡头（标题 + 项数）、逐行字段、展开/收起、权限按钮、GNSS 核对入口。
// 拆出来的理由：这是列表里唯一被重复渲染几百次的一段，
// 单独一个文件才能看清「一行字段」和「一张卡片」各自负责什么，改密度也只改这里。

import android.content.ClipData
import android.content.ClipboardManager
import android.os.Build
import android.widget.Toast
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.sigmark.app.AccessAction
import com.sigmark.app.CollectionAccess
import com.sigmark.app.collectionAction
import com.sigmark.app.model.DeviceInfoItem
import com.sigmark.app.model.DeviceSection
import com.sigmark.app.model.ReadReason
import com.sigmark.app.model.ValueStatus
import com.sigmark.app.model.unavailableLabel
import com.sigmark.app.restrictionLabel

@Composable
internal fun SectionCard(section: DeviceSection, modifier: Modifier = Modifier, showAll: Boolean,
    access: CollectionAccess, busy: Boolean, onAccessAction: (AccessAction) -> Unit, onGnssCheck: () -> Unit) {
    var expanded by rememberSaveable(section.key) { mutableStateOf(false) }
    val visibleItems = if (showAll || expanded || section.items.size <= 5) section.items else
        (section.items.take(5) + section.items.filter { it.status != ValueStatus.AVAILABLE })
            .distinctBy { it.key }
    Card(modifier = modifier.fillMaxWidth(), shape = RoundedCornerShape(RadiusCard),
        colors = CardDefaults.cardColors(containerColor = CardColor), border = BorderStroke(1.dp, Stroke)) {
        Column {
            Row(Modifier.fillMaxWidth().background(PanelRaised).padding(horizontal = Space.Md, vertical = Space.Md),
                verticalAlignment = Alignment.CenterVertically) {
                Box(Modifier.size(width = 3.dp, height = 18.dp)
                    .background(Teal, RoundedCornerShape(RadiusHair)))
                Spacer(Modifier.width(Space.Sm))
                Text(section.title, style = MaterialTheme.typography.titleMedium,
                    modifier = Modifier.weight(1f))
                Text("${section.items.size} 项", color = Muted, style = MaterialTheme.typography.labelMedium)
            }
            visibleItems.forEachIndexed { index, item ->
                if (index > 0) HorizontalDivider(color = Stroke,
                    modifier = Modifier.padding(horizontal = Space.Md))
                InfoRow(item, onGnssCheck.takeIf { section.key == "system" && item.key == "gnssHardwareYear" && !busy })
                collectionAction(Build.VERSION.SDK_INT, section.key, item, access)?.let { action ->
                    TextButton(enabled = !busy, onClick = { onAccessAction(action) },
                        modifier = Modifier.padding(horizontal = Space.Xs)) { Text(action.title) }
                }
            }
            if (!showAll && (section.items.size > visibleItems.size || expanded)) {
                HorizontalDivider(color = Stroke, modifier = Modifier.padding(horizontal = Space.Md))
                TextButton(onClick = { expanded = !expanded },
                    modifier = Modifier.fillMaxWidth()) {
                    Text(if (expanded) "收起" else "展开其余 ${section.items.size - visibleItems.size} 项",
                        color = Teal, style = MaterialTheme.typography.labelMedium)
                }
            }
        }
    }
}

@OptIn(ExperimentalFoundationApi::class)
@Composable
internal fun InfoRow(item: DeviceInfoItem, onReview: (() -> Unit)? = null) {
    var expanded by rememberSaveable(item.key) { mutableStateOf(false) }
    val context = LocalContext.current
    val clipboard = context.getSystemService(ClipboardManager::class.java)
    Column(Modifier.fillMaxWidth().combinedClickable(
        onClick = { expanded = !expanded },
        onLongClick = {
            item.value?.let {
                clipboard?.setPrimaryClip(ClipData.newPlainText(item.label, it))
                Toast.makeText(context, "已复制 ${item.label}", Toast.LENGTH_SHORT).show()
            }
        },
    ).padding(horizontal = Space.Md, vertical = Space.Sm)) {
        Row(verticalAlignment = Alignment.Top) {
            Text(item.label, color = Muted, style = MaterialTheme.typography.labelMedium,
                modifier = Modifier.weight(0.42f))
            Spacer(Modifier.width(Space.Md))
            val value = when (item.status) {
                ValueStatus.AVAILABLE -> item.value.orEmpty()
                ValueStatus.UNAVAILABLE -> unavailableLabel(item.reason)
                ValueStatus.RESTRICTED -> restrictionLabel(item)
                ValueStatus.ERROR -> "读取异常"
            }
            Text(value, color = when (item.status) {
                ValueStatus.AVAILABLE -> InkText
                ValueStatus.ERROR -> Amber
                else -> Muted
            },
                style = MaterialTheme.typography.labelMedium, fontWeight = FontWeight.Medium,
                maxLines = if (expanded) Int.MAX_VALUE else 2, overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(0.58f))
            // 折叠箭头：整行可点展开「来源与说明」，没有箭头时这条隐形交互没人发现。
            Text(if (expanded) "▴" else "▾", color = Muted,
                style = MaterialTheme.typography.labelSmall,
                modifier = Modifier.padding(start = Space.Sm))
        }
        // 来源说明收进展开态：275 行每行常驻 2–4 行小字，列表就是一堵说明墙；
        // 想知道「为什么是系统拒绝」的人点一下行就在。
        if (expanded) {
            Text(buildString {
                append("来源：${item.source}")
                if (item.note != null) append(" · ${item.note}")
                if (item.reason == ReadReason.ACCESS_DENIED) append(" · 此项没有可在印迹内授予的权限。")
            }, color = Muted,
                style = MaterialTheme.typography.bodySmall,
                modifier = Modifier.padding(top = Space.Xs))
        }
        if (expanded && onReview != null) TextButton(onClick = onReview) { Text("核对 GNSS 读数") }
    }
}
