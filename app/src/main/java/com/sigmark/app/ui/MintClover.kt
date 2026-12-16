package com.sigmark.app.ui

import androidx.compose.material3.Typography
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp

/**
 * 设计令牌 —— App 侧唯一一份。2026-12-16 起参照 EVO DESIGN 规范换骨。
 *
 * 上一代是 Mint Clover（DESIGN.md 薄荷系）；这一代取 EVO Tracker 的
 * 「三平面扁平 + 0.571 斜切」：obsidian #0A0B0D / paper #FFFFFF / cobalt #0F47C4，
 * 0px 圆角、零投影、蓝只给「要你点的」与「要你记住的」。
 * 数值与 `backend/web/src/design-tokens.css` 的 dark 块逐值镜像：那份 CSS 是唯一权威。
 *
 * 三条硬规矩（照抄规范）：
 *  1. 舞台 / 平面 / 次平面三层中性色，分层靠平面差与发丝线，没有阴影；
 *  2. 蓝只给主操作、选中态、焦点与核心指标；warn / bad / ok 是语义色不是强调色；
 *  3. 标题加粗无衬线（拉丁本应是 Chakra Petch，App 不内嵌字体，用系统无衬线镜像），
 *     数字与英文靠 tabular-nums 对列。
 *
 * 名字沿用原设计文档的英文词，边界注释写中文：这样对照规范时不用二次翻译。
 */
object MintClover {
    // ── EVO 暗面（2026-12-16 换骨）：obsidian / paper / cobalt + 暗底高亮蓝 ──
    // 蓝只给「要你点的」与「要你记住的」；主按钮 cobalt 实底白字。
    // 与 backend/web/src/design-tokens.css 的 dark 块逐值镜像。
    val Primary = Color(0xFF6B98F2)
    val PrimaryHigh = Color(0xFF8EB4F7)
    val PrimaryLow = Color(0xFF4A7BE0)
    val PrimaryDeep = Color(0xFF0C2A66)
    val Cta = Color(0xFF0F47C4)
    val CtaInk = Color(0xFFFFFFFF)

    // 语义三色：ok 给「这一维没有矛盾」，bad 给矛盾，warn 给提示。
    val Ok = Color(0xFF5CE0A6)
    val Bad = Color(0xFFFF7878)
    val Warn = Color(0xFFF4C464)

    // ── 暗面三层：舞台 → 卡片 → 次平面（规范 dark：#0A0B0D / #16181D / #1E222B）──
    val Stage = Color(0xFF0A0B0D)
    val Card = Color(0xFF16181D)
    val Chip = Color(0xFF1E222B)
    val Raised = Color(0xFF1E222B)
    // 发丝线 rgba(255,255,255,.18)：Compose 里直接带 alpha，省得猜混色后的 hex。
    val Hairline = Color(0x2EFFFFFF)
    val Ink = Color(0xFFFFFFFF)
    val Text = Color(0xFFFFFFFF)
    val Secondary = Color(0xFFA8B3C4)
    val Tertiary = Color(0xFF8D99AC)

    /**
     * 提示色：网页令牌里的 `--mc-warn`（暗面 #F4C464 / 亮面 #8A4E00）。
     * 「待确认 / 读取异常」共用这一支——设计规矩是不许有第二个强调色，
     * 所以原先界面上那两个相近但不同的橙（#F4C589、#FFC58A）统一收成这一个值。
     */
    val Amber = Color(0xFFF4C464)

    // ── 圆角：EVO 零装饰原则，桌面与 App 一律 0px ──────────────
    // 上一代是 12/14/10/8（Mint Clover 桌面缩放）；规范明禁圆角与投影，
    // 分层全靠平面差与发丝线。四个名字留着：各页引用的是名字不是值。
    /** 卡片：列表卡片、可折叠面板。 */
    val RadiusCard = 0.dp
    /** 大卡片：概览那种一眼占满宽度的块。 */
    val RadiusPanel = 0.dp
    /** 小件：输入框、按钮、标签。 */
    val RadiusSmall = 0.dp
    /** 细边：指示条、内嵌小标签这类只有一两像素级的圆角。 */
    val RadiusHair = 0.dp

    /** 药丸高度：网页 `.chip` 就是 32px 高，筛选项与标签共用这一个值。 */
    val ChipHeight = 32.dp

    /**
     * 间距：只有这六档。
     *
     * 网页那边同样收敛成 4/8/12/16/20/24；App 里原先散落的 5/6/7/9/10/13/18 都并到最近一档，
     * 目的是让「两个东西隔多远」只在六个数里选，而不是每处临时决定。
     */
    object Spacing {
        val Xs = 4.dp
        val Sm = 8.dp
        val Md = 12.dp
        val Lg = 16.dp
        val Xl = 20.dp
        val Xxl = 24.dp
    }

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
 * 字号／行高逐条对应 `design-tokens.css` 的 `--mc-type-*`：
 *   hero/page-title 34、detail-title 38、card-title 26、section 22、
 *   question 20、row-title 17、chip 16、body 15、meta 13、caps 13 + 1.4 字距。
 *
 * 界面里**不要再写 `fontSize = ...`**——每一档都在这里，写死字号就会绕开换肤。
 * 唯一的例外是纯装饰字形（搜索框那个 ⌕），它不是文字层级。
 */
val mintCloverTypography = Typography(
    // EVO 字阶：标题不再走衬线——规范里拉丁标题是 Chakra Petch、中文是 YaHei 加粗，
    // App 侧不内嵌字体，用系统无衬线加粗镜像同一层骨架。
    // detail-title：详情页首行，网页是 700 34/1.18
    displaySmall = TextStyle(
        fontFamily = MintClover.Sans, fontWeight = FontWeight.Bold,
        fontSize = 34.sp, lineHeight = 40.sp, letterSpacing = (-0.4).sp,
    ),
    // hero / page-title：24/30
    headlineLarge = TextStyle(
        fontFamily = MintClover.Sans, fontWeight = FontWeight.Bold,
        fontSize = 24.sp, lineHeight = 30.sp, letterSpacing = (-0.3).sp,
    ),
    // card-title：20/26
    headlineMedium = TextStyle(
        fontFamily = MintClover.Sans, fontWeight = FontWeight.Bold,
        fontSize = 20.sp, lineHeight = 26.sp,
    ),
    // section-head：17/22
    headlineSmall = TextStyle(
        fontFamily = MintClover.Sans, fontWeight = FontWeight.Bold,
        fontSize = 17.sp, lineHeight = 22.sp,
    ),
    // question：15/22
    titleLarge = TextStyle(
        fontFamily = MintClover.Sans, fontWeight = FontWeight.Normal,
        fontSize = 15.sp, lineHeight = 22.sp,
    ),
    // row-title：14/20 半粗
    titleMedium = TextStyle(
        fontFamily = MintClover.Sans, fontWeight = FontWeight.SemiBold,
        fontSize = 14.sp, lineHeight = 20.sp,
    ),
    // body：14/21（后台字阶 13.5 取整到 14）
    bodyLarge = TextStyle(
        fontFamily = MintClover.Sans, fontWeight = FontWeight.Normal,
        fontSize = 14.sp, lineHeight = 21.sp,
    ),
    bodyMedium = TextStyle(
        fontFamily = MintClover.Sans, fontWeight = FontWeight.Normal,
        fontSize = 13.sp, lineHeight = 20.sp,
    ),
    // 来源／备注这类更小的一行
    bodySmall = TextStyle(
        fontFamily = MintClover.Sans, fontWeight = FontWeight.Normal,
        fontSize = 12.sp, lineHeight = 16.sp,
    ),
    /**
     * chip：13/20。
     * 行高这里取 20 而不是 16：Compose 的行盒会按字体上下伸部裁切，
     * 照抄 1.0 会把汉字和带降部的字母啃掉一截（药丸高度由 ChipHeight 固定，不会被撑开）。
     */
    labelLarge = TextStyle(
        fontFamily = MintClover.Sans, fontWeight = FontWeight.Normal,
        fontSize = 13.sp, lineHeight = 20.sp,
    ),
    // meta：12.5/17，表格与副标题
    labelMedium = TextStyle(
        fontFamily = MintClover.Sans, fontWeight = FontWeight.Normal,
        fontSize = 12.5.sp, lineHeight = 17.sp,
    ),
    // caps：12/700 + 1.0 字距，只给「DEVICE INSPECTOR」这类全大写标条
    labelSmall = TextStyle(
        fontFamily = MintClover.Sans, fontWeight = FontWeight.SemiBold,
        fontSize = 12.sp, lineHeight = 16.sp, letterSpacing = 1.0.sp,
    ),
)
