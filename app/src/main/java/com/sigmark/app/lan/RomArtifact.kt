package com.sigmark.app.lan

import com.sigmark.app.BuildConfig

/**
 * ROM 产物哈希：把「这一版的结论」绑到「这一份产物」。
 *
 * 三点必须说清，因为它们决定这条通道能被怎样解读：
 *
 * 1. **App 读不到 ROM 包**。ROM 是刷进设备的镜像，zip 不在手机上，App 也没有权限去读一个
 *    根本没被安装的东西。所以这个值是**声明**，来自构建时注入
 *    （`-PSIGMARK_ROM_ARTIFACT_SHA256=...`），不是某条路径的读取结果。
 * 2. **构建期注入而不是运行期手填**。它描述的是「这版 APK 被拿去测的是哪一份 ROM」，
 *    属于构建上下文；运行期让人手填，得到的是一个无法追溯来源的字符串。
 * 3. **没注入就如实说没有**。绝不猜、绝不用 buildId 或增量号冒充哈希——那会让
 *    「绑定了产物」这句话变成假话，而假话比空白危险得多。
 */
internal object RomArtifact {

    /** 与后端 `system.romArtifactSha256` 的白名单完全一致：只认 64 位小写十六进制。 */
    private val pattern = Regex("[0-9a-f]{64}")

    internal data class Declaration(val status: String, val reason: String?, val value: String?)

    /**
     * 把构建期注入的字符串折成一份「可以上报的声明」。
     *
     * 三种结果刻意分开：
     *  - 空 → UNAVAILABLE/OPTIONAL_UNSET（没声明，不是错误）
     *  - 合法 64 位小写十六进制 → AVAILABLE + 值
     *  - 有值但不合法 → UNAVAILABLE/INVALID_VALUE（注入了但写错了，必须能被看见）
     *
     * 第三种如果并进第一种，一个拼错的哈希就会静默消失，而「静默消失」正是取证系统
     * 最不能有的失败方式：它让人以为这条通道没启用。
     */
    internal fun declare(injected: String?): Declaration {
        val text = injected.orEmpty().trim()
        if (text.isEmpty()) {
            return Declaration("UNAVAILABLE", "OPTIONAL_UNSET", null)
        }
        if (!pattern.matches(text)) {
            return Declaration("UNAVAILABLE", "INVALID_VALUE", null)
        }
        return Declaration("AVAILABLE", null, text)
    }

    /** 当前构建注入的值。生产代码只走这一条路径。 */
    internal fun injection(): String? = runCatching { BuildConfig.ROM_ARTIFACT_SHA256 }.getOrNull()

    /**
     * 上报 reason：有值就是 null。
     *
     * 2026-12-17 的现场：`else -> OPTIONAL_UNSET` 把 AVAILABLE 也罩了进去，于是第一份
     * 注入构建报出 status=AVAILABLE + reason=OPTIONAL_UNSET 的自相矛盾对，后台契约
     * 当场 400（firstInvalid=system.romArtifactSha256）。声明通道上线前没人触发过它——
     * 声明数为零的历史里，AVAILABLE 这一支根本不存在。
     */
    internal fun reportReason(decl: Declaration): com.sigmark.app.model.ReadReason? = when {
        decl.value != null -> null
        decl.reason == "INVALID_VALUE" -> com.sigmark.app.model.ReadReason.INVALID_VALUE
        else -> com.sigmark.app.model.ReadReason.OPTIONAL_UNSET
    }

    /** 上报 detail：跟 reason 同一张表，免得「有值」配着「未注入」的说明文字。 */
    internal fun reportDetail(decl: Declaration): String = when {
        decl.value != null -> "构建期注入的产物哈希；声明绑结论，不是读取值。"
        decl.reason == "INVALID_VALUE" ->
            "构建期注入的 SIGMARK_ROM_ARTIFACT_SHA256 不是 64 位小写十六进制，已按无效值上报。"
        else -> "构建时未注入 SIGMARK_ROM_ARTIFACT_SHA256；App 不读取 ROM 包本身，所以这里没有可报的值。"
    }
}
