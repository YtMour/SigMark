package com.sigmark.app.ui

import androidx.compose.material3.Typography
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp

/**
 * Mint Clover 设计令牌 —— App 侧唯一一份。
 *
 * 参数来自项目根目录 DESIGN.md（https://stringers.io/styles/cards/mint-clover.md），
 * 参考图 assets/mint-clover-ref.jpg。换风格只改这里，不要去改各页的色值。
 *
 * 三条硬规矩（照抄原文档）：
 *  1. 舞台近黑、卡片炭灰、药丸炭灰——只有三层中性色，没有边框、没有阴影；
 *  2. 薄荷渐变只给进度、徽记、图表和「已选」状态；主按钮永远纯白胶囊 + 黑字；
 *  3. 标题与问句用衬线（New York 一类），其余用系统无衬线。
 *
 * 名字沿用原设计文档的英文词，边界注释写中文：这样对照 DESIGN.md 时不用二次翻译。
 */
object MintClover {
    // ── 品牌色：薄荷只用于强调 ─────────────────────────────
    val Primary = Color(0xFF4CE09D)
    val PrimaryHigh = Color(0xFF8EEDB4)
    val PrimaryLow = Color(0xFF2EB878)
    val PrimaryDeep = Color(0xFF0F2A1E)
    val Cta = Color(0xFFFFFFFF)
    val CtaInk = Color(0xFF000000)

    // ── 暗色三层：舞台 → 卡片 → 药丸 ────────────────────────
    val Stage = Color(0xFF070809)
    val Card = Color(0xFF151719)
    val Chip = Color(0xFF1D2024)
    val Raised = Color(0xFF26292E)
    val Hairline = Color(0xFF2A2D31)
    val Ink = Color(0xFFF4F1EA)
    val Text = Color(0xFFD9D6CF)
    val Secondary = Color(0xFF8D9196)
    val Tertiary = Color(0xFF5C6065)

    // ── 圆角 ────────────────────────────────────────────
    val RadiusTag = 12.dp
    val RadiusRow = 24.dp
    val RadiusCard = 28.dp
    val RadiusPanel = 32.dp

    // ── 间距 ────────────────────────────────────────────
    val ScreenMargin = 20.dp
    val PanelMargin = 14.dp
    val CardPadding = 20.dp
    val ChipHeight = 40.dp
    val ChipGap = 8.dp
    val CtaHeight = 58.dp
    val SectionGap = 26.dp

    /**
     * 衬线：Compose 只有通用的 Serif 族，系统会挑到 iOS/Android 各自的编辑体
     * （iOS 上是 New York，Android 上通常是 Noto Serif）。不内嵌字体文件是刻意的：
     * 内嵌会让 APK 多出几百 KB，而这份衬线只是「标题有编辑感」，不必像素级一致。
     */
    val Serif = FontFamily.Serif
    val Sans = FontFamily.SansSerif
}

/**
 * 排印：标题走衬线、正文走无衬线。
 *
 * 这里只覆盖 Material 的 headline/title 档；各页里显式写了 fontSize 的 Text 不受影响——
 * 那些是逐处调过的排版，本轮不动它们（换肤不该顺手改信息层级）。
 */
val mintCloverTypography = Typography(
    headlineLarge = TextStyle(
        fontFamily = MintClover.Serif, fontWeight = FontWeight.SemiBold,
        fontSize = 34.sp, lineHeight = 37.sp, letterSpacing = (-0.4).sp,
    ),
    headlineMedium = TextStyle(
        fontFamily = MintClover.Serif, fontWeight = FontWeight.SemiBold,
        fontSize = 28.sp, lineHeight = 32.sp,
    ),
    headlineSmall = TextStyle(
        fontFamily = MintClover.Serif, fontWeight = FontWeight.SemiBold,
        fontSize = 22.sp, lineHeight = 26.sp,
    ),
    titleLarge = TextStyle(
        fontFamily = MintClover.Serif, fontWeight = FontWeight.SemiBold,
        fontSize = 20.sp, lineHeight = 24.sp,
    ),
    titleMedium = TextStyle(
        fontFamily = MintClover.Sans, fontWeight = FontWeight.SemiBold,
        fontSize = 17.sp, lineHeight = 21.sp,
    ),
    bodyLarge = TextStyle(
        fontFamily = MintClover.Sans, fontWeight = FontWeight.Normal,
        fontSize = 15.sp, lineHeight = 21.sp,
    ),
    bodyMedium = TextStyle(
        fontFamily = MintClover.Sans, fontWeight = FontWeight.Normal,
        fontSize = 14.sp, lineHeight = 20.sp,
    ),
    labelLarge = TextStyle(
        fontFamily = MintClover.Sans, fontWeight = FontWeight.SemiBold,
        fontSize = 16.sp, lineHeight = 16.sp,
    ),
    labelSmall = TextStyle(
        fontFamily = MintClover.Sans, fontWeight = FontWeight.Medium,
        fontSize = 13.sp, lineHeight = 17.sp, letterSpacing = 1.4.sp,
    ),
)
