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
