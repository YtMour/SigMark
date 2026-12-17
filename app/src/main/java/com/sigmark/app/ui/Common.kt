package com.sigmark.app.ui

// 共用底座：调色板与间距别名、窗口尺寸注入、列表筛选派生、三种列表状态。
// 拆出来的理由：这几样被骨架、概览、筛选、卡片同时引用，
// 无论塞进哪一块，那一块都会变成所有文件都得依赖的中心。

import android.graphics.Insets as InsetsPx
import android.os.Build
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.displayCutout
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.systemBars
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalLayoutDirection
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.platform.LocalWindowInfo
import android.view.WindowInsets as ViewWindowInsets
import android.view.WindowManager
import com.sigmark.app.CollectionAccess
import com.sigmark.app.AccessAction
import com.sigmark.app.collectionAction
import com.sigmark.app.collector.expandedHardwareKeys
import com.sigmark.app.model.DeviceInfoItem
import com.sigmark.app.model.DeviceSection
import com.sigmark.app.model.DeviceSnapshot
import com.sigmark.app.model.ValueStatus

// 调色板、圆角、间距、字号全部来自 ui/MintClover.kt（唯一一份令牌）。
// 这里保留旧名字，是为了让已有的几十处调用点一行都不用改——换肤改的是取值，不是用法。
internal val Ink = MintClover.Stage
internal val CardColor = MintClover.Card
internal val PanelRaised = MintClover.Raised
internal val Teal = MintClover.Primary
internal val Muted = MintClover.Secondary
internal val Stroke = MintClover.Hairline
// 设计里的 Ink 是「浅色文字」，而本地沿用的 Ink 指的是舞台底色，两个名字撞了。
// 文字统一用 InkText，避免以后有人把正文色接到舞台色上（已选药丸的字才是舞台色）。
internal val InkText = MintClover.Ink
internal val Amber = MintClover.Amber

// 圆角 / 药丸高度 / 间距同样只从 MintClover 取，下面不再出现尺寸字面量。
internal val RadiusCard = MintClover.RadiusCard
internal val RadiusPanel = MintClover.RadiusPanel
internal val RadiusSmall = MintClover.RadiusSmall
internal val RadiusHair = MintClover.RadiusHair
internal val ChipHeight = MintClover.ChipHeight
internal val Space = MintClover.Spacing

// BL26（V3-W4）：边距文本的纯格式化。真机上系统栏占 254 px，报告却 75 份全 0——
// 旧读法拿 Compose 的 insets holder 直接取值，holder 没被窗口派发时就是全零。
// 现在平台路径（currentWindowMetrics）优先，这条格式化两边共用，单测钉形状。
internal fun insetMarginsText(left: Int, top: Int, right: Int, bottom: Int): String =
    "左 $left · 上 $top · 右 $right · 下 $bottom px"

// 来源标签必须指着真正读过的那个 API：平台路径读的是窗口度量，不是 Compose holder。
internal const val insetSourceWindowMetrics = "WindowManager.currentWindowMetrics.windowInsets"

@Composable
internal fun windowDecorator(): (DeviceSnapshot) -> DeviceSnapshot {
    val size = LocalWindowInfo.current.containerSize
    val density = LocalDensity.current
    val direction = LocalLayoutDirection.current
    val view = LocalView.current
    fun margins(insets: WindowInsets): String =
        "左 ${insets.getLeft(density, direction)} · 上 ${insets.getTop(density)} · " +
            "右 ${insets.getRight(density, direction)} · 下 ${insets.getBottom(density)} px"
    // 平台路径：currentWindowMetrics.windowInsets 挂在真实窗口上，取值是 px。
    // API 30 以下或窗口度量读不到时落回 Compose holder——有总比全零强。
    //
    // type 必须**惰性求值**（传 lambda 不传 Int）：WindowInsets.Type.systemBars() 与
    // displayCutout() 都是 API 30 方法。直接传 Int 的话 Kotlin 在**调用点**先求值再进
    // 函数体——API 29 的机器上函数体里那句 SDK_INT 守卫永远轮不到执行，实机炸的是
    // NoSuchMethodError（MI 8 / Android 10 现场：Common.kt:91 参数求值即崩，
    // MainActivity.onCreate 后整页闪退，logcat 里先一行 hidden-API denied 再 FATAL）。
    // 守卫拦得住「进不进函数」，拦不住「求不求值参数」——参数求值要一起搬进守卫后面。
    fun platformMargins(typeProvider: () -> Int): String? {
        if (Build.VERSION.SDK_INT < 30) return null
        val type = runCatching { typeProvider() }.getOrNull() ?: return null
        val windowInsets = runCatching {
            view.context.getSystemService(WindowManager::class.java)?.currentWindowMetrics?.windowInsets
        }.getOrNull() ?: return null
        val px: InsetsPx = runCatching { windowInsets.getInsetsIgnoringVisibility(type) }.getOrNull()
            ?: return null
        return insetMarginsText(px.left, px.top, px.right, px.bottom)
    }
    val bars = platformMargins { ViewWindowInsets.Type.systemBars() } ?: margins(WindowInsets.systemBars)
    val cutout = platformMargins { ViewWindowInsets.Type.displayCutout() } ?: margins(WindowInsets.displayCutout)
    return remember(size, bars, cutout) { { snapshot: DeviceSnapshot ->
        snapshot.copy(sections = snapshot.sections.map { section ->
            if (section.key != "display" || size.width <= 0 || size.height <= 0) section else section.copy(items =
                section.items.filterNot { it.key in setOf("windowSize", "systemBarInsets", "cutoutInsets") } + listOf(
                    DeviceInfoItem("windowSize", "当前应用窗口尺寸", "${size.width} × ${size.height} px",
                        "Compose LocalWindowInfo.containerSize", note = "由当前页面布局提供。物理分辨率见显示模式字段。"),
                    DeviceInfoItem("systemBarInsets", "系统栏边距", bars, insetSourceWindowMetrics),
                    DeviceInfoItem("cutoutInsets", "刘海 / 挖孔安全边距", cutout, insetSourceWindowMetrics,
                        note = "0 表示窗口当前未收到该方向的边距，不代表硬件一定没有挖孔。"),
                ))
        })
    } }
}

// ── 列表派生：屏幕只负责 remember 包装，计算本身在这里，和渲染分开 ──────────

internal fun issueCountOf(snapshot: DeviceSnapshot?): Int = snapshot?.sections?.sumOf { section ->
    section.items.count { it.status != ValueStatus.AVAILABLE }
} ?: 0

internal fun hardwareItems(snapshot: DeviceSnapshot?): List<DeviceInfoItem> =
    snapshot?.sections.orEmpty().flatMap { section ->
        section.items.filter { "${section.key}.${it.key}" in expandedHardwareKeys }
    }

internal fun visibleSections(snapshot: DeviceSnapshot?, query: String, selected: String,
    issuesOnly: Boolean, hardwareOnly: Boolean): List<DeviceSection> =
    snapshot?.sections?.filter { selected == "all" || it.key == selected }
        ?.mapNotNull { section ->
            val matches = section.items.filter { item ->
                (!hardwareOnly || "${section.key}.${item.key}" in expandedHardwareKeys) &&
                    (!issuesOnly || item.status != ValueStatus.AVAILABLE) &&
                    (query.isBlank() || listOf(section.title, item.label, item.value.orEmpty(),
                        item.source, item.note.orEmpty(), item.status.name, item.key)
                        .any { it.contains(query.trim(), ignoreCase = true) })
            }
            if (matches.isEmpty()) null else section.copy(items = matches)
        }.orEmpty()

internal fun accessActionsOf(snapshot: DeviceSnapshot?, access: CollectionAccess): Set<AccessAction> =
    snapshot?.sections.orEmpty().flatMap { section ->
        section.items.mapNotNull { collectionAction(Build.VERSION.SDK_INT, section.key, it, access) }
    }.toSet()

// ── 三种列表状态 + 页脚：骨架里只留一句调用，不在这里重复文案 ────────────────

@Composable
internal fun ErrorNote(error: String) {
    Text(error, color = Amber, modifier = Modifier.padding(horizontal = Space.Lg))
}

@Composable
internal fun LoadingState() {
    Box(Modifier.fillMaxWidth().padding(Space.Xxl), contentAlignment = Alignment.Center) {
        CircularProgressIndicator(color = Teal)
    }
}

@Composable
internal fun EmptyState(onReset: () -> Unit) {
    Column(Modifier.padding(horizontal = Space.Xl, vertical = Space.Xxl)) {
        Text("没有匹配的采集项", color = InkText, style = MaterialTheme.typography.bodyLarge)
        Spacer(Modifier.height(Space.Xs))
        Text("可清除搜索、关闭待确认筛选或切换分类", color = Muted,
            style = MaterialTheme.typography.labelMedium)
        TextButton(onClick = onReset) { Text("重置筛选", color = Teal) }
    }
}

@Composable
internal fun FooterNote() {
    Text("仅本机采集  /  点按字段查看来源，长按复制数值  /  无后台上传",
        color = Muted, style = MaterialTheme.typography.labelMedium,
        modifier = Modifier.padding(horizontal = Space.Lg, vertical = Space.Sm))
}
