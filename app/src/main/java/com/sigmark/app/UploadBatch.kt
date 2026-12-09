package com.sigmark.app

// 「全部上传」的进度状态：一次批量上传在界面上的全部可见信息。
//
// 单独一个状态类型而不是塞进 MainUiState：MainUiState 描述的是「这一屏这一次采集」，
// 批量上传是报告库队列上的动作，生命周期不同 —— 对话框关掉之后进度还要能被重新读到。
//
// 存在的理由（2026-12-10 真机实测）：设备上积压 12 份待上传，服务端 30 分钟收不到任何
// submit 请求，因为原来只能一份一份点「选择这份报告」。没有批量入口，积压就是静默的。

internal data class UploadBatchProgress(
    /** 这一批的总份数；队列在开始时冻结，成功后列表会变短，但分母不变。 */
    val total: Int = 0,
    /** 已处理（成功 + 失败）份数。 */
    val done: Int = 0,
    val succeeded: Int = 0,
    val failed: Int = 0,
    /** 正在发的那一份的报告 id，用来在列表行上标「上传中…」。 */
    val current: String? = null,
    /** 这一批里失败的 id：它们仍留在待上传列表，要能看到是哪几份。 */
    val failedIds: Set<String> = emptySet(),
    val running: Boolean = false,
    val finished: Boolean = false,
) {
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
 * - `ok` → `succeeded` +1；否则 `failed` +1 且把 `id` 收进 `failedIds`；
 * - 其它字段（total/current/running/finished）原样保留——调用方还在用 `current` 标「上传中…」，
 *   `running/finished` 由批次边界单独翻转，记账不该顺手动它们。
 * - `failedIds` 是 Set：同一份连续失败两次，计数是 2，但 id 只出现一次。
 */
internal fun recordBatchOutcome(
    progress: UploadBatchProgress,
    id: String,
    ok: Boolean,
): UploadBatchProgress = if (ok) {
    progress.copy(done = progress.done + 1, succeeded = progress.succeeded + 1)
} else {
    progress.copy(done = progress.done + 1, failed = progress.failed + 1, failedIds = progress.failedIds + id)
}

/**
 * 批量上传的进度文案。
 *
 * **1-based**：done=0 时要说「上传中 1/12」，而不是「上传中 0/12」——
 * 0/12 看起来像还没开始，而这次修复要解决的正是「用户不知道还在跑」。
 * `coerceAtMost` 保证不会出现 13/12。
 */
internal fun batchProgressText(progress: UploadBatchProgress): String? = when {
    progress.running -> {
        val current = (progress.done + 1).coerceAtMost(progress.total.coerceAtLeast(1))
        "上传中 $current/${progress.total}"
    }
    progress.finished -> "批量上传完成 · 成功 ${progress.succeeded}、失败 ${progress.failed}"
    else -> null
}
