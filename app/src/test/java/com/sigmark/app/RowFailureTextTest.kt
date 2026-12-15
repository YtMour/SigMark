package com.sigmark.app

import com.sigmark.app.lan.UploadFailure
import com.sigmark.app.lan.uploadFailureText
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * 报告库一行的红字优先级链，与单份上传的批量守卫（2026-12-15 尾巴轮）。
 *
 * 优先级链：内存原因 → 库里的原因 → 历史批次兜底 → 什么都不说。
 * 写在 Composable 里的话单测就得跑 UI；抽成纯函数，链子每次提交都被钉一遍。
 */
class RowFailureTextTest {

    private val inMemory = UploadFailure.Unreachable("1.1.1.1:1")
    private val persisted = UploadFailure.Rejected(400, "invalid_report", "库里的旧原因。")

    @Test
    fun `in-memory reason wins because it is the reason for this attempt`() {
        assertEquals(uploadFailureText(inMemory), rowFailureText(inMemory, persisted, true))
        assertEquals(uploadFailureText(inMemory), rowFailureText(inMemory, null, false))
    }

    @Test
    fun `persisted reason is what survives a restart`() {
        assertEquals(uploadFailureText(persisted), rowFailureText(null, persisted, false))
    }

    @Test
    fun `historical failures without any reason keep the old wording`() {
        assertEquals("上次未送达，仍在待上传", rowFailureText(null, null, true))
    }

    @Test
    fun `a row that never failed says nothing`() {
        assertNull(rowFailureText(null, null, false))
    }

    @Test
    fun `the guard only fires while a batch is running`() {
        assertEquals(BatchGuardText, submitBlockedByBatch(true))
        assertTrue(BatchGuardText, BatchGuardText.isNotBlank())
        assertNull(submitBlockedByBatch(false))
    }
}