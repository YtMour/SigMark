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
 * 数值与 `backend/web/src/design-tokens.css` 对齐：那份 CSS 是唯一权威，这里只做镜像。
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

    /**
     * 提示色：网页令牌里的 `--amber`（#F5CA96）。
     * 「待确认 / 读取异常」共用这一支——设计规矩是不许有第二个强调色，
     * 所以原先界面上那两个相近但不同的橙（#F4C589、#FFC58A）统一收成这一个值。
     */
    val Amber = Color(0xFFF5CA96)

    // ── 圆角：对齐 CSS 的 --mc-web-radius-*（桌面尺度 12 / 14 / 10 / 8）──
    // CSS 里还有一套原文档的 28/32/24/12（手机基准），那是留给文档对照的；
    // App 与网站在同一套 12/14/10/8 上，换端看才像同一个产品。
    /** 卡片：列表卡片、可折叠面板。 */
    val RadiusCard = 12.dp
    /** 大卡片：概览那种一眼占满宽度的块。 */
    val RadiusPanel = 14.dp
    /** 小件：输入框、按钮、标签。 */
    val RadiusSmall = 10.dp
    /** 细边：指示条、内嵌小标签这类只有一两像素级的圆角。 */
    val RadiusHair = 8.dp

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
    // detail-title：详情页首行，网页是 700 38/1.05
    displaySmall = TextStyle(
        fontFamily = MintClover.Serif, fontWeight = FontWeight.Bold,
        fontSize = 38.sp, lineHeight = 40.sp, letterSpacing = (-0.4).sp,
    ),
    // hero / page-title：34/1.08
    headlineLarge = TextStyle(
        fontFamily = MintClover.Serif, fontWeight = FontWeight.SemiBold,
        fontSize = 34.sp, lineHeight = 37.sp, letterSpacing = (-0.4).sp,
    ),
    // card-title：26/1.15（原先是 28，按 CSS 收到 26）
    headlineMedium = TextStyle(
        fontFamily = MintClover.Serif, fontWeight = FontWeight.SemiBold,
        fontSize = 26.sp, lineHeight = 30.sp,
    ),
    // section-head：22/1.2
    headlineSmall = TextStyle(
        fontFamily = MintClover.Serif, fontWeight = FontWeight.SemiBold,
        fontSize = 22.sp, lineHeight = 26.sp,
    ),
    // question：20/1.25，无衬线
    titleLarge = TextStyle(
        fontFamily = MintClover.Sans, fontWeight = FontWeight.Normal,
        fontSize = 20.sp, lineHeight = 25.sp,
    ),
    // row-title：17/1.25 半粗
    titleMedium = TextStyle(
        fontFamily = MintClover.Sans, fontWeight = FontWeight.SemiBold,
        fontSize = 17.sp, lineHeight = 21.sp,
    ),
    // body：15/1.4
    bodyLarge = TextStyle(
        fontFamily = MintClover.Sans, fontWeight = FontWeight.Normal,
        fontSize = 15.sp, lineHeight = 21.sp,
    ),
    bodyMedium = TextStyle(
        fontFamily = MintClover.Sans, fontWeight = FontWeight.Normal,
        fontSize = 14.sp, lineHeight = 20.sp,
    ),
    // 来源／备注这类更小的一行，网页没有单列一档，沿用 CSS 的 meta 13 再降一级
    bodySmall = TextStyle(
        fontFamily = MintClover.Sans, fontWeight = FontWeight.Normal,
        fontSize = 12.sp, lineHeight = 16.sp,
    ),
    /**
     * chip：16/1.0。
     * 行高这里取 20 而不是 16：Compose 的行盒会按字体上下伸部裁切，
     * 照抄 1.0 会把汉字和带降部的字母啃掉一截（药丸高度由 ChipHeight 固定，不会被撑开）。
     */
    labelLarge = TextStyle(
        fontFamily = MintClover.Sans, fontWeight = FontWeight.Normal,
        fontSize = 16.sp, lineHeight = 20.sp,
    ),
    // meta：13/1.3，表格与副标题
    labelMedium = TextStyle(
        fontFamily = MintClover.Sans, fontWeight = FontWeight.Normal,
        fontSize = 13.sp, lineHeight = 17.sp,
    ),
    // caps：13/500 + 1.4 字距，只给「DEVICE INSPECTOR」这类全大写标条
    labelSmall = TextStyle(
        fontFamily = MintClover.Sans, fontWeight = FontWeight.Medium,
        fontSize = 13.sp, lineHeight = 17.sp, letterSpacing = 1.4.sp,
    ),
)
