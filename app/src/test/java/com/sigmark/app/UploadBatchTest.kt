package com.sigmark.app

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * 「全部上传」记账与进度文案的守卫。
 *
 * 1.33.0 的批量上传只在真机上验过「成功 7 失败 4」「成功 2 失败 2」——那是当次的运行证据，
 * 不是每次提交都会跑的证据。这里把 `recordBatchOutcome` 钉成纯函数后，用单测覆盖三条不变量：
 *
 * 1. 成功/失败的账必须分开数，且 `done` 把两者都算上；
 * 2. **失败不中断**：中间一份失败后，后面的一份必须继续被处理（done 继续涨）；
 * 3. `failedIds` 是集合：同一份连续失败两次，失败次数是 2，但 id 只出现一次。
 *
 * 另外守 `batchProgressText` 的 1-based 与不越界（别把 13/12 显示给用户）。
 */
class UploadBatchTest {

    @Test
    fun allSuccessCountsThreeDoneAndThreeSucceeded() {
        var progress = UploadBatchProgress(total = 3, running = true)
        listOf("r1", "r2", "r3").forEach { progress = recordBatchOutcome(progress, it, ok = true) }

        assertEquals(3, progress.done)
        assertEquals(3, progress.succeeded)
        assertEquals(0, progress.failed)
        assertTrue(progress.failedIds.isEmpty())
    }

    @Test
    fun failureInTheMiddleDoesNotStopTheFollowingOne() {
        // 第二份失败后，第三份仍必须被处理：done=3 就是「循环没有在第 2 份提前退出」的证据。
        var progress = UploadBatchProgress(total = 3, running = true)
        progress = recordBatchOutcome(progress, "r1", ok = true)
        progress = recordBatchOutcome(progress, "r2", ok = false)
        progress = recordBatchOutcome(progress, "r3", ok = true)

        assertEquals(3, progress.done)
        assertEquals(2, progress.succeeded)
        assertEquals(1, progress.failed)
        assertEquals(setOf("r2"), progress.failedIds)
    }

    @Test
    fun sameIdFailingTwiceCountsTwiceButAppearsOnceInFailedIds() {
        var progress = UploadBatchProgress(total = 2, running = true)
        progress = recordBatchOutcome(progress, "same", ok = false)
        progress = recordBatchOutcome(progress, "same", ok = false)

        assertEquals(2, progress.done)
        assertEquals(0, progress.succeeded)
        assertEquals(2, progress.failed)
        assertEquals(setOf("same"), progress.failedIds)
        assertEquals(1, progress.failedIds.size)
    }

    @Test
    fun successfulIdNeverEntersFailedIds() {
        var progress = UploadBatchProgress(total = 2, running = true)
        progress = recordBatchOutcome(progress, "bad", ok = false)
        progress = recordBatchOutcome(progress, "good", ok = true)

        assertEquals(setOf("bad"), progress.failedIds)
    }

    @Test
    fun recordingDoesNotMutateTheInputProgress() {
        // data class 本来就不可变；这条钉的是「别把函数改成在内部 var 上改再返回同一个引用」。
        val before = UploadBatchProgress(total = 3, done = 1, succeeded = 1, current = "r2", running = true)
        val after = recordBatchOutcome(before, "r2", ok = false)

        assertEquals(1, before.done)
        assertEquals(1, before.succeeded)
        assertEquals(0, before.failed)
        assertTrue(before.failedIds.isEmpty())
        assertEquals("r2", before.current)
        assertTrue(before.running)
        assertFalse(before.finished)
        // 新状态是新对象，不是把入参改掉。
        assertFalse(before === after)
    }

    @Test
    fun batchBoundaryFieldsAreCarriedThroughUntouched() {
        val before = UploadBatchProgress(total = 7, done = 2, succeeded = 2, current = "r3", running = true, finished = false)
        val after = recordBatchOutcome(before, "r3", ok = true)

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
    fun idleBatchHasNoText() {
        assertNull(batchProgressText(UploadBatchProgress.Idle))
    }
}
