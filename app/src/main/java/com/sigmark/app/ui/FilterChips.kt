package com.sigmark.app.ui

// 筛选层：一行「采集记录 + 计数」标题，其下一条可横向滚动的 chip 行（含「待确认 · N」）。
// 拆出来的理由：标题与 chip 必须是两层、物理上不许叠在一起，
// 这套排版只由「有哪些分类 + 当前选中」决定，独立成文件才能一眼看住叠放问题。

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import com.sigmark.app.model.DeviceSection

@Composable
internal fun FilterChip(title: String, selected: Boolean, accent: Boolean = false, onClick: () -> Unit) {
    // 筛选药丸：形态对齐 design-tokens.css 的 `.chip`——胶囊形、Chip 灰底、16sp 字。
    // 高度用 minHeight(ChipHeight) 兜底、由上下 padding 自然撑开，不写死 height()：
    // 这样 16sp 的字在系统字体放大时也不会顶到边或被裁。
    val fill = when {
        selected && accent -> Amber          // 「待确认」选中：仍用唯一的提示色 Amber
        selected -> Teal                     // 普通筛选选中：实心薄荷 + 舞台色字
        else -> MintClover.Chip              // 未选：药丸炭灰
    }
    Surface(
        onClick = onClick,
        shape = RoundedCornerShape(50),
        color = fill,
        border = if (accent && !selected) BorderStroke(1.dp, Amber.copy(alpha = 0.55f)) else null,
    ) {
        Box(
            Modifier.defaultMinSize(minHeight = ChipHeight)
                .padding(horizontal = Space.Md, vertical = Space.Xs),
            contentAlignment = Alignment.Center,
        ) {
            Text(title, color = if (selected) Ink else MintClover.Text,
                style = MaterialTheme.typography.labelLarge,
                fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Normal)
        }
    }
}

@Composable
internal fun FilterBar(
    itemCount: Int,
    allSections: List<DeviceSection>,
    selected: String,
    issuesOnly: Boolean,
    issueCount: Int,
    onSelect: (String) -> Unit,
    onToggleIssues: () -> Unit,
) {
    Column {
        Row(
            Modifier.fillMaxWidth().padding(horizontal = Space.Lg),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            // 标题只给字号与行高（headlineSmall 22/26），不写 height()，字形上下伸部完整
            Text("采集记录", color = InkText,
                style = MaterialTheme.typography.headlineSmall,
                modifier = Modifier.weight(1f))
            Text("$itemCount 项", color = Muted,
                style = MaterialTheme.typography.labelMedium)
        }
        Spacer(Modifier.height(Space.Sm))
        androidx.compose.foundation.lazy.LazyRow(
            contentPadding = PaddingValues(horizontal = Space.Lg),
            horizontalArrangement = Arrangement.spacedBy(Space.Sm),
        ) {
            item { FilterChip("全部", selected == "all") { onSelect("all") } }
            if (issueCount > 0) item {
                FilterChip(
                    title = if (issuesOnly) "仅看待确认 · $issueCount" else "待确认 · $issueCount",
                    selected = issuesOnly,
                    accent = true,
                    onClick = onToggleIssues,
                )
            }
            allSections.sortedBy {
                when (it.key) { "network" -> 0; "cellular" -> 1; else -> 2 }
            }.forEach { section ->
                item { FilterChip(section.title, selected == section.key) { onSelect(section.key) } }
            }
        }
    }
}
