package com.sigmark.app

// 「全部上传」的进度状态：一次批量上传在界面上的全部可见信息。
//
// 单独一个状态类型而不是塞进 MainUiState：MainUiState 描述的是「这一屏这一次采集」，
// 批量上传是报告库队列上的动作，生命周期不同 —— 对话框关掉之后进度还要能被重新读到。
//
// 存在的理由（2026-12-10 真机实测）：设备上积压 12 份待上传，服务端 30 分钟收不到任何
// submit 请求，因为原来只能一份一份点「选择这份报告」。没有批量入口，积压就是静默的。
//
// 第二波（2026-12-14）：批量路径接上单份上传的三分类。1.35.0 把单份的「上传失败」拆成
// 连不上 / 服务器拒收 / 其它三句话，但「全部上传」的对话框仍只显示「成功 0、失败 12」——
// 同一个缺陷的另一个入口：服务整晚不可达时，批量路径照样不告诉用户「是你服务器没开」。
// 这一波把每份失败的原因（分类 + 真实地址 / 状态码 / error 码）记进 `failures`，
// 完成文案按类别给计数，列表行显示该份的完整原因。

import com.sigmark.app.lan.UploadFailure
import com.sigmark.app.lan.uploadFailureText

internal data class UploadBatchProgress(
    /** 这一批的总份数；队列在开始时冻结，成功后列表会变短，但分母不变。 */
    val total: Int = 0,
    /** 已处理（成功 + 失败）份数。 */
    val done: Int = 0,
    val succeeded: Int = 0,
    val failed: Int = 0,
    /** 正在发的那一份的报告 id，用来在列表行上标「上传中…」。 */
    val current: String? = null,
    /**
     * 这一批里失败的 id → 失败原因。
     *
     * `failedIds` 从它派生（见下），两者不会再各记各的：上一版 `failedIds` 与失败计数
     * 是两处手工维护的状态，谁先谁后没有守卫，正是「同一个缺陷的另一个入口」能活下来的形状。
     */
    val failures: Map<String, UploadFailure> = emptyMap(),
    val running: Boolean = false,
    val finished: Boolean = false,
) {
    /** 这一批里失败的 id：它们仍留在待上传列表，要能看到是哪几份。从原因表派生，不单独维护。 */
    val failedIds: Set<String> get() = failures.keys

    companion object { val Idle = UploadBatchProgress() }
}

/**
 * 记一次批量上传结果，返回**新**进度：纯函数，无 Android 依赖，也不改入参。
 *
 * 抽出来的理由：上一版（1.33.0）在 `submitAll()` 里直接改四个局部计数器再拼一份
 * `UploadBatchProgress`，账算得对不对只有真机跑一遍才知道。真机证据是「当时那一次」的，
 * 不是「每次提交」的；把「一份成功/失败该怎么记」收进这个函数，单测才能每次提交都跑。
 *
 * 语义：
 * - `done` 永远 +1（成功和失败都算处理过一份）；
 * - `failure == null` → `succeeded` +1；否则 `failed` +1 且把 `id → failure` 记进 `failures`；
 * - 其它字段（total/current/running/finished）原样保留——调用方还在用 `current` 标「上传中…」，
 *   `running/finished` 由批次边界单独翻转，记账不该顺手动它们。
 * - `failures` 按 id 覆盖：同一份连续失败两次，计数是 2（尝试了几次），原因表里只有一条
 *   （最后一次的原因）——用户要修的是「现在为什么失败」，不是「第一次为什么失败」。
 */
internal fun recordBatchOutcome(
    progress: UploadBatchProgress,
    id: String,
    failure: UploadFailure?,
): UploadBatchProgress = if (failure == null) {
    progress.copy(done = progress.done + 1, succeeded = progress.succeeded + 1)
} else {
    progress.copy(
        done = progress.done + 1,
        failed = progress.failed + 1,
        failures = progress.failures + (id to failure),
    )
}

/** 三类的短标签，只用于完成文案里的计数。顺序固定：连不上、服务器拒收、其它。 */
private fun UploadFailure.categoryLabel(): String = when (this) {
    is UploadFailure.Unreachable -> "连不上"
    is UploadFailure.Rejected -> "服务器拒收"
    is UploadFailure.Other -> "其它"
}

/**
 * 报告库一行该说的红字：内存原因 → 库里的原因 → 历史批次兜底 → 什么都不说。
 *
 * 内存优先于库：同一份这一批刚失败过，用户要看的是「现在为什么失败」；
 * 库里那份是上一次（可能重启前）的。两者都没有、但 [inFailedIds] 说它失败过
 * （历史批次，原因表还没建起来的那几版），才退回原文案。
 *
 * 抽成纯函数的理由与 [batchProgressText] 相同：优先级链写在 Composable 里，
 * 单测就得跑 UI；写在这里，「内存压库、库压兜底」这条链每次提交都被钉一遍。
 */
internal fun rowFailureText(inMemory: UploadFailure?, persisted: UploadFailure?, inFailedIds: Boolean): String? {
    val reason = inMemory ?: persisted
    if (reason != null) return uploadFailureText(reason)
    return if (inFailedIds) "上次未送达，仍在待上传" else null
}

/**
 * 单份上传撞上在跑的批量的守卫文案；批量没在跑返回 null。
 *
 * 缝在哪：报告库的行在批量期间被 busy 挡住点不动，但「预览已经开着、批量才起跑」
 * 这条缝挡不住——`LanReportDialog` 的确认按钮只门 sending。不挡的后果：批量那侧
 * `sendOne` 看到这一份 attempted=1 且无回执，记一笔「其它」失败，而单份那侧可能
 * 还会成功；同一行两份说法，一份是假的。
 */
internal const val BatchGuardText = "批量上传进行中，等它跑完再单独传这一份。"

internal fun submitBlockedByBatch(running: Boolean): String? = if (running) BatchGuardText else null

/**
 * 批量上传的进度文案。
 *
 * **1-based**：done=0 时要说「上传中 1/12」，而不是「上传中 0/12」——
 * 0/12 看起来像还没开始，而这次修复要解决的正是「用户不知道还在跑」。
 * `coerceAtMost` 保证不会出现 13/12。
 *
 * 完成文案在**有原因可说**时追加类别计数：「批量上传完成 · 成功 0、失败 12（连不上 12）」。
 * 计数来自原因表而不是失败计数器：失败计数是「尝试了几次」，原因表是「知道了几种原因」；
 * 原因表为空（历史批次、或没有守卫的调用方）时退回原文案，**不编**一个「未知」。
 * 类别按固定顺序列出、零类别跳过——「连不上 10、服务器拒收 2」与反序是两种读法，顺序必须钉死。
 */
internal fun batchProgressText(progress: UploadBatchProgress): String? = when {
    progress.running -> {
        val current = (progress.done + 1).coerceAtMost(progress.total.coerceAtLeast(1))
        "上传中 $current/${progress.total}"
    }
    progress.finished -> buildString {
        append("批量上传完成 · 成功 ${progress.succeeded}、失败 ${progress.failed}")
        val counts = progress.failures.values.groupingBy { it.categoryLabel() }.eachCount()
        if (counts.isNotEmpty()) {
            append("（")
            append(
                listOf("连不上", "服务器拒收", "其它")
                    .filter { counts.containsKey(it) }
                    .joinToString("、") { "$it ${counts[it]}" },
            )
            append("）")
        }
    }
    else -> null
}
