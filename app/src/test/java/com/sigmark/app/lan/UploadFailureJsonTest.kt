package com.sigmark.app.lan

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * 失败原因的落库往返（2026-12-15 观察 A 的收口）。
 *
 * 原因表 `failures` 是内存态，重启就忘；报告库 v2 的 `failure` 列把它落盘。
 * 序列化是纯函数，所以「三类各写各的键、读不回来不编」这条链每次提交都被钉一遍——
 * 落库格式一旦和读取形状分叉，表现是「重启后原因变成一句别的红字」，比没有原因更糟。
 */
class UploadFailureJsonTest {

    @Test
    fun `the three kinds survive a round trip as the same user-facing text`() {
        for (failure in listOf(
            UploadFailure.Unreachable("127.0.0.1:48273"),
            UploadFailure.Rejected(400, "attestation_challenge_invalid", "挑战值被另一个报告用过了。"),
            UploadFailure.Rejected(409, null, "请求号撞了。"),
            UploadFailure.Other("冻结字节的磁盘 I/O 错误。"),
            UploadFailure.Other(),
        )) {
            val back = requireNotNull(failureFromJson(failureToJson(failure)))
            assertEquals("failure=$failure", failure, back)
            assertEquals(uploadFailureText(failure), uploadFailureText(back))
        }
    }

    @Test
    fun `a rejected without an error code keeps not having one`() {
        // 403/413/409 的响应体未必带 error；落库再读回来不能编出一个空串错误码，
        // 否则文案里会多出一个「HTTP 400 」后面跟着空格的假形状。
        val back = requireNotNull(failureFromJson(failureToJson(UploadFailure.Rejected(409, null, "d"))))
        assertEquals(UploadFailure.Rejected(409, null, "d"), back)
        assertTrue(uploadFailureText(back).startsWith("服务器拒收（HTTP 409）："))
    }

    @Test
    fun `the unreachable origin is what the sentence points at`() {
        val back = requireNotNull(failureFromJson(failureToJson(UploadFailure.Unreachable("127.0.0.1:48273"))))
        assertTrue(uploadFailureText(back), uploadFailureText(back).contains("127.0.0.1:48273"))
    }

    @Test
    fun `unreadable shapes return null instead of inventing a reason`() {
        for (raw in listOf(null, "", "   ", "not json", "<html>400</html>", "{}",
                             """{"kind":"weird"}""", """{"kind":"rejected"}""",
                             """{"kind":"rejected","status":0}""", """{"kind":"rejected","status":-1}""")) {
            assertNull("raw=$raw", failureFromJson(raw))
        }
    }

    @Test
    fun `an empty other detail falls back to the generic sentence`() {
        // Other 的 detail 空串在内存里走 uploadFailureText 的兜底；落库读回来也必须是同一句。
        assertEquals(UploadFailure.Other(), failureFromJson(failureToJson(UploadFailure.Other("  "))))
    }
}