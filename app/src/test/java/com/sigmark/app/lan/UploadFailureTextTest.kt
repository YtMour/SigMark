package com.sigmark.app.lan

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.io.IOException
import java.net.ConnectException
import java.net.SocketTimeoutException
import java.net.UnknownHostException

/**
 * 上传失败的三种原因必须说三句不同的话。
 *
 * 实测背景（2026-12-11 23:45）：Docker Desktop 重启后容器停在 Exited(255)，服务端整晚没收到一条
 * submit 日志——请求根本没到服务器。但屏幕上只有一句「上传失败」，和「服务器收到并拒收」长得一模一样。
 * 用户花时间以为是自己手机的问题，因为文案没告诉他该去看哪一头。
 *
 * 这里钉两件事：
 *
 * 1. 每一类文案都必须带一个**只属于它**的可执行线索：连不上→服务器地址；拒收→HTTP 状态与 error 码；
 * 其它→原文案。
 * 2. 三类文案**两两不相等**。这条是防回归的：将来谁又一次把分类合并成一句话，这条先红。
 *
 * 地址与错误码一律从构造入参取，测试里也走同一个解析入口（lanOriginLabel），不手写第二份——
 * 否则「文案里的地址来自真实配置」这件事就没人守了。
 */
class UploadFailureTextTest {

    /** 与 `-PSIGMARK_LAN_URL=http://192.168.1.114:48272` 同源，经生产解析入口得出 `主机:端口`。 */
    private val origin = lanOriginLabel("http://192.168.1.114:48272")

    private fun unreachableText() = uploadFailureText(UploadFailure.Unreachable(origin))

    private fun rejectedText() = uploadFailureText(
        UploadFailure.Rejected(400, "invalid_report", uploadRejectionMessage("""{"error":"invalid_report"}""")),
    )

    private fun otherText() = uploadFailureText(UploadFailure.Other())

    @Test
    fun `unreachable names the real origin so the user can go check the server`() {
        val text = unreachableText()
        assertEquals("连不上服务器 192.168.1.114:48272：检查服务是否在跑、手机是否在同一个 WiFi。", text)
        // 地址必须是配置里那一台，不是任何写死的常量。
        assertTrue(text, text.contains("192.168.1.114:48272"))
        // 两个可执行动作：服务在不在跑、是不是同一个 Wi-Fi。
        assertTrue(text, text.contains("服务是否在跑"))
        assertTrue(text, text.contains("WiFi"))
        // 一个字都没送到服务器，就不可能知道 HTTP 状态；出现状态码说明分类错了。
        assertFalse(text, text.contains("HTTP"))
    }

    @Test
    fun `rejected carries the http status and the error code from the response`() {
        val text = rejectedText()
        assertTrue(text, text.startsWith("服务器拒收（HTTP 400 invalid_report）："))
        assertTrue(text, text.contains("400"))
        assertTrue(text, text.contains("invalid_report"))
        // 400 的处置建议仍原样保留：现场就是这么分辨「后台旧」与「报告不合契约」的。
        assertTrue(text, text.contains("不符合后台契约"))
    }

    @Test
    fun `unknown causes keep the original wording instead of inventing a new excuse`() {
        // 「其它」不许改口径：这句话至少告诉了用户报告没丢。
        assertEquals(UploadFailureGeneric, otherText())
        assertEquals("报告已保存在手机。请连接后台所在的 Wi-Fi，再上传这份报告。", otherText())
    }

    @Test
    fun `the three texts are pairwise different`() {
        // 防回归守卫：写死成同一句话、或把三类压成一类，这里立刻红。
        val texts = listOf(unreachableText(), rejectedText(), otherText())
        assertEquals("三类文案不能有重复：$texts", texts.size, texts.toSet().size)
        assertNotEquals(unreachableText(), rejectedText())
    }

    @Test
    fun `socket level failures classify as unreachable`() {
        // 服务没起 → ConnectException；手机没网/路由器不转发 → SocketTimeoutException / UnknownHostException。
        for (error in listOf(IOException("connect failed"), ConnectException("Connection refused"),
                SocketTimeoutException("timeout"), UnknownHostException("192.168.1.114"))) {
            assertEquals("error=$error", UploadFailure.Unreachable(origin), uploadFailureOf(error, origin))
        }
    }

    @Test
    fun `a lan rejection keeps its status and error code instead of looking like a network failure`() {
        val rejected = uploadFailureOf(LanFailure("报告未通过后台校验", 400, "invalid_report"), origin)
        assertEquals(UploadFailure.Rejected(400, "invalid_report", "报告未通过后台校验"), rejected)
        // 分类错了就会出现「检查服务是否在跑」——而服务器明明刚刚回了 400。
        assertFalse(uploadFailureText(rejected), uploadFailureText(rejected).contains("检查服务是否在跑"))
    }

    @Test
    fun `the error code comes from the response body and is never invented`() {
        // 真实响应体 → 真实错误码。
        assertEquals("invalid_report", responseErrorCode("""{"error":"invalid_report"}"""))
        assertEquals("field_set_ahead", responseErrorCode("""{"error":"field_set_ahead","serverFieldSet":28}"""))
        // 读不到就不许编：nginx 的 HTML 错误页、空体、别的 JSON 都必须返回 null。
        for (body in listOf(null, "", "not json", "<html>502 Bad Gateway</html>", """{"message":"nope"}""")) {
            assertNull("body=$body", responseErrorCode(body))
        }
        // 没有错误码时文案只说状态码，绝不出现 "null"。
        val text = uploadFailureText(UploadFailure.Rejected(503, null))
        assertEquals("服务器拒收（HTTP 503）：请到管理台日志确认这次提交为什么被拒。", text)
        assertFalse(text, text.contains("null"))
    }

    @Test
    fun `the origin label follows the configured address instead of a hardcoded one`() {
        // 换一台内网机器，文案必须跟着换——否则用户会照着旧地址排查不存在的服务器。
        assertEquals("10.0.0.7:5199", lanOriginLabel("http://10.0.0.7:5199"))
        assertTrue(uploadFailureText(UploadFailure.Unreachable(lanOriginLabel("http://10.0.0.7:5199")))
            .contains("10.0.0.7:5199"))
        // 解析不了（空串=没配内网地址）时原样交回，绝不猜一个地址出来。
        assertEquals("", lanOriginLabel(""))
        assertEquals("http://not a url", lanOriginLabel("  http://not a url  "))
    }
}
