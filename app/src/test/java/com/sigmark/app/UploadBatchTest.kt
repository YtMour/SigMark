package com.sigmark.app

import com.sigmark.app.lan.LanFailure
import com.sigmark.app.lan.UploadFailure
import com.sigmark.app.lan.uploadFailureOf
import com.sigmark.app.lan.uploadFailureText
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.io.IOException
import java.net.ConnectException

/**
 * 「全部上传」记账、进度文案与失败原因的守卫。
 *
 * 1.33.0 的批量上传只在真机上验过「成功 7 失败 4」「成功 2 失败 2」——那是当次的运行证据，
 * 不是每次提交都会跑的证据。这里把 `recordBatchOutcome` 钉成纯函数后，用单测覆盖三条不变量：
 *
 * 1. 成功/失败的账必须分开数，且 `done` 把两者都算上；
 * 2. **失败不中断**：中间一份失败后，后面的一份必须继续被处理（done 继续涨）；
 * 3. `failedIds` 是集合：同一份连续失败两次，失败次数是 2，但 id 只出现一次。
 *
 * 另外守 `batchProgressText` 的 1-based 与不越界（别把 13/12 显示给用户）。
 *
 * 第二波（2026-12-14，1.36.0）：批量路径接上单份上传的三分类。1.35.0 修的是单份入口
 * （`UploadFailureTextTest`），批量入口仍只显示「成功 0、失败 12」——同一个缺陷的另一个入口。
 * 这一波补的守卫：
 *
 * 4. 每份失败的原因按 id 存进 `failures`，`failedIds` 从它派生（两处不会再各记各的）；
 * 5. 完成文案在**有原因可说**时追加类别计数，类别顺序固定、零类别不出现、
 *    原因表为空时退回原文案（不编「未知」）；
 * 6. 分类走的是单份上传同一个 `uploadFailureOf`：批量路径不许自己发明第二套分类。
 */
class UploadBatchTest {

    /** 与 `-PSIGMARK_LAN_URL=http://127.0.0.1:48272` 同源，经生产解析入口得出 `主机:端口`。 */
    private val origin = "127.0.0.1:48272"

    private val unreachable = UploadFailure.Unreachable(origin)
    private val rejected = UploadFailure.Rejected(400, "invalid_report", "报告未通过后台校验")
    private val other = UploadFailure.Other()

    @Test
    fun allSuccessCountsThreeDoneAndThreeSucceeded() {
        var progress = UploadBatchProgress(total = 3, running = true)
        listOf("r1", "r2", "r3").forEach { progress = recordBatchOutcome(progress, it, failure = null) }

        assertEquals(3, progress.done)
        assertEquals(3, progress.succeeded)
        assertEquals(0, progress.failed)
        assertTrue(progress.failedIds.isEmpty())
        assertTrue(progress.failures.isEmpty())
    }

    @Test
    fun failureInTheMiddleDoesNotStopTheFollowingOne() {
        // 第二份失败后，第三份仍必须被处理：done=3 就是「循环没有在第 2 份提前退出」的证据。
        var progress = UploadBatchProgress(total = 3, running = true)
        progress = recordBatchOutcome(progress, "r1", failure = null)
        progress = recordBatchOutcome(progress, "r2", failure = unreachable)
        progress = recordBatchOutcome(progress, "r3", failure = null)

        assertEquals(3, progress.done)
        assertEquals(2, progress.succeeded)
        assertEquals(1, progress.failed)
        assertEquals(setOf("r2"), progress.failedIds)
    }

    @Test
    fun sameIdFailingTwiceCountsTwiceButKeepsOnlyTheLatestReason() {
        // 计数是「尝试了几次」，原因表是「现在为什么失败」：第二次的原因覆盖第一次的。
        val first = UploadFailure.Rejected(400, "invalid_report", "第一次被拒")
        val second = UploadFailure.Unreachable(origin)
        var progress = UploadBatchProgress(total = 2, running = true)
        progress = recordBatchOutcome(progress, "same", failure = first)
        progress = recordBatchOutcome(progress, "same", failure = second)

        assertEquals(2, progress.done)
        assertEquals(0, progress.succeeded)
        assertEquals(2, progress.failed)
        assertEquals(setOf("same"), progress.failedIds)
        assertEquals(1, progress.failures.size)
        assertEquals(second, progress.failures["same"])
    }

    @Test
    fun successfulIdNeverEntersFailedIds() {
        var progress = UploadBatchProgress(total = 2, running = true)
        progress = recordBatchOutcome(progress, "bad", failure = unreachable)
        progress = recordBatchOutcome(progress, "good", failure = null)

        assertEquals(setOf("bad"), progress.failedIds)
        assertEquals(setOf("bad"), progress.failures.keys)
    }

    @Test
    fun failedIdsAreDerivedFromTheReasonMap() {
        // 防漂移守卫：failedIds 不再是第二份手工状态。把失败原因换一种分类，
        // 集合必须跟着变——两处各记各的正是「批量路径不告诉用户原因」能活下来的形状。
        var progress = UploadBatchProgress(total = 3, running = true)
        progress = recordBatchOutcome(progress, "r1", failure = unreachable)
        progress = recordBatchOutcome(progress, "r2", failure = rejected)
        progress = recordBatchOutcome(progress, "r3", failure = other)

        assertEquals(progress.failures.keys, progress.failedIds)
        // 成功一份也不把已有原因抹掉。
        progress = recordBatchOutcome(progress, "r3", failure = null)
        assertEquals(progress.failures.keys, progress.failedIds)
        assertEquals(setOf("r1", "r2", "r3"), progress.failedIds)
    }

    @Test
    fun recordingDoesNotMutateTheInputProgress() {
        // data class 本来就不可变；这条钉的是「别把函数改成在内部 var 上改再返回同一个引用」。
        val before = UploadBatchProgress(total = 3, done = 1, succeeded = 1, current = "r2", running = true)
        val after = recordBatchOutcome(before, "r2", failure = unreachable)

        assertEquals(1, before.done)
        assertEquals(1, before.succeeded)
        assertEquals(0, before.failed)
        assertTrue(before.failedIds.isEmpty())
        assertTrue(before.failures.isEmpty())
        assertEquals("r2", before.current)
        assertTrue(before.running)
        assertFalse(before.finished)
        // 新状态是新对象，不是把入参改掉。
        assertFalse(before === after)
    }

    @Test
    fun batchBoundaryFieldsAreCarriedThroughUntouched() {
        val before = UploadBatchProgress(total = 7, done = 2, succeeded = 2, current = "r3", running = true, finished = false)
        val after = recordBatchOutcome(before, "r3", failure = null)

        assertEquals(7, after.total)
        assertEquals("r3", after.current)
        assertTrue(after.running)
        assertFalse(after.finished)
    }

    @Test
    fun runningBatchAtStartSaysOneOverTotal() {
        // done=0 时界面必须说「上传中 1/12」：0/12 看起来像还没开始，
        // 而这次批量上传要解决的正是「用户不知道还在跑」。
        assertEquals("上传中 1/12", batchProgressText(UploadBatchProgress(total = 12, done = 0, running = true)))
    }

    @Test
    fun runningBatchNeverShowsIndexBeyondTotal() {
        // done=total 时不能再 +1 成 13/12。
        val text = batchProgressText(UploadBatchProgress(total = 12, done = 12, running = true))
        assertEquals("上传中 12/12", text)
        assertFalse(text!!.contains("13/12"))
    }

    @Test
    fun finishedBatchReportsSucceededAndFailedCounts() {
        assertEquals(
            "批量上传完成 · 成功 2、失败 1",
            batchProgressText(UploadBatchProgress(total = 3, done = 3, succeeded = 2, failed = 1, finished = true)),
        )
    }

    @Test
    fun finishedTextCountsFailuresByCategory() {
        // 服务整晚没在跑的真实形状：12 份全部连不上，完成文案必须点名「连不上」。
        val failures = (1..12).associate { "r$it" to unreachable }
        val text = batchProgressText(
            UploadBatchProgress(total = 12, done = 12, failed = 12, failures = failures, finished = true),
        )
        assertEquals("批量上传完成 · 成功 0、失败 12（连不上 12）", text)
    }

    @Test
    fun mixedCategoriesAppearInFixedOrder() {
        // 顺序钉死：连不上、服务器拒收、其它。反序是另一种读法，必须逐字一致。
        val failures = mapOf(
            "r1" to rejected,
            "r2" to unreachable,
            "r3" to other,
            "r4" to unreachable,
        )
        val text = batchProgressText(
            UploadBatchProgress(total = 4, done = 4, succeeded = 0, failed = 4, failures = failures, finished = true),
        )
        assertEquals("批量上传完成 · 成功 0、失败 4（连不上 2、服务器拒收 1、其它 1）", text)
    }

    @Test
    fun zeroCategoriesNeverAppear() {
        // 只有一种原因时，另外两种不许以「0」的形态出现。
        val failures = mapOf("r1" to rejected, "r2" to rejected)
        val text = batchProgressText(
            UploadBatchProgress(total = 2, done = 2, failed = 2, failures = failures, finished = true),
        )
        assertEquals("批量上传完成 · 成功 0、失败 2（服务器拒收 2）", text)
        assertFalse(text!!, text.contains("连不上"))
        assertFalse(text, text.contains("其它"))
    }

    @Test
    fun categoryCountsSumToTheReasonMap() {
        // 计数来自原因表：各类别之和必须等于原因表大小，不许凭空多一个类别。
        val failures = mapOf(
            "r1" to unreachable,
            "r2" to rejected,
            "r3" to other,
        )
        val text = requireNotNull(batchProgressText(
            UploadBatchProgress(total = 3, done = 3, failed = 3, failures = failures, finished = true),
        ))
        val counts = Regex("[连不上服务器拒收其它]+ (\\d+)").findAll(text).map { it.groupValues[1].toInt() }.toList()
        assertEquals(failures.size, counts.sum())
    }

    @Test
    fun finishedTextWithoutReasonsKeepsTheOldWording() {
        // 原因表为空（历史批次）时退回原文案：失败计数是「尝试了几次」，
        // 不编一个「未知 1」把它冒充成一种分类。
        val text = batchProgressText(
            UploadBatchProgress(total = 1, done = 1, failed = 1, finished = true),
        )
        assertEquals("批量上传完成 · 成功 0、失败 1", text)
        assertFalse(text!!, text.contains("（"))
    }

    @Test
    fun idleBatchHasNoText() {
        assertNull(batchProgressText(UploadBatchProgress.Idle))
    }

    // ── 第二波：批量路径的失败必须走单份上传同一个分类入口 ─────────────────────

    @Test
    fun batchFailuresUseTheSameClassifierAsSingleUpload() {
        // 服务没起 → ConnectException；服务器拒收 → LanFailure(400)。
        // 批量路径若自己发明第二套分类，这两条断言先红。
        val connect = uploadFailureOf(ConnectException("Connection refused"), origin)
        val reject = uploadFailureOf(LanFailure("报告未通过后台校验", 400, "invalid_report"), origin)

        assertEquals(unreachable, connect)
        assertEquals(rejected, reject)
    }

    @Test
    fun recordedReasonsRenderThroughTheSingleUploadText() {
        // 行级文案与完成文案共用 uploadFailureText：批量失败行必须说出
        // 「连不上服务器 127.0.0.1:48272」或「服务器拒收（HTTP 400 invalid_report）」。
        var progress = UploadBatchProgress(total = 2, running = true)
        progress = recordBatchOutcome(progress, "r1", failure = uploadFailureOf(ConnectException("refused"), origin))
        progress = recordBatchOutcome(progress, "r2", failure = uploadFailureOf(LanFailure("报告未通过后台校验", 400, "invalid_report"), origin))

        val r1 = uploadFailureText(requireNotNull(progress.failures["r1"]))
        val r2 = uploadFailureText(requireNotNull(progress.failures["r2"]))
        assertTrue(r1, r1.contains("连不上服务器 127.0.0.1:48272"))
        assertTrue(r2, r2.contains("服务器拒收（HTTP 400 invalid_report）"))
        // 两类两两不相等：批量路径不许把两种原因合并回一句话。
        assertFalse(r1 == r2)
    }

    @Test
    fun socketFailureRecordedAsBatchFailureStillNamesTheOrigin() {
        // IOException 家族（超时/DNS/无路由）在批量路径同样归「连不上」，
        // 且文案里的地址跟着配置走，不是写死的常量。
        val timeout = uploadFailureOf(IOException("timeout"), origin)
        assertEquals(UploadFailure.Unreachable(origin), timeout)
        assertTrue(uploadFailureText(timeout).contains("127.0.0.1:48272"))
    }
}
