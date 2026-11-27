package com.sigmark.app.lan

import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * 400 的两种原因必须给出相反的处置建议。
 *
 * 实测背景（2026-11-27）：手机装的是字段集 29 的 v1.23.0，部署的后台还是字段集 28。
 * 旧文案只说「请更新应用后重新采集」，于是重采一次、传一次，照样 400。真正要做的是重建
 * 后台容器。响应体里其实已经带了可以分辨的信息，只是没人读它。
 */
class UploadRejectionTest {

    @Test
    fun `field set ahead tells the operator to upgrade the server, not the phone`() {
        val body = """{"error":"field_set_ahead","serverFieldSet":28,"reportFieldSet":29}"""
        val message = uploadRejectionMessage(body)
        assertTrue(message, message.contains("后台版本较旧"))
        assertTrue(message, message.contains("28"))
        assertTrue(message, message.contains("29"))
        // 最关键的一句：别让用户白跑一遍采集。
        assertTrue(message, message.contains("重新采集也不会有用"))
        assertTrue("不该叫用户升级应用", !message.contains("更新应用"))
    }

    @Test
    fun `field set ahead works even when the numbers are missing`() {
        val message = uploadRejectionMessage("""{"error":"field_set_ahead"}""")
        assertTrue(message, message.contains("后台版本较旧"))
        assertTrue("没有数字就不该编造数字", !message.contains("（报告"))
    }

    @Test
    fun `invalid report points at both sides instead of only the app`() {
        val message = uploadRejectionMessage("""{"error":"invalid_report"}""")
        assertTrue(message, message.contains("不符合后台契约"))
        // 两个方向都要提到：只怪应用就是原来那条误导文案的错误。
        assertTrue(message, message.contains("两者都可能是较旧的一方"))
    }

    @Test
    fun `null and empty bodies still produce an actionable message`() {
        for (body in listOf(null, "", "not json", "<html>502</html>")) {
            val message = uploadRejectionMessage(body)
            assertTrue("body=$body", message.contains("不符合后台契约"))
        }
    }

    @Test
    fun `the real parser is what fills in the numbers`() {
        // 直接测提示文本，而不是复制一份正则另测一遍——复制品通了不代表生产代码通。
        val actual = uploadRejectionMessage("""{"error":"field_set_ahead","serverFieldSet":28,"reportFieldSet":29}""")
        assertTrue("实际文案：$actual", actual.contains("（报告 29，后台 28）"))
        // 四位数和字符串都不是字段集，宁可不说数字，也不能显示出错的数字。
        for (bad in listOf("""{"error":"field_set_ahead","serverFieldSet":1234,"reportFieldSet":29}""",
                           """{"error":"field_set_ahead","serverFieldSet":"28","reportFieldSet":29}""",
                           """{"error":"field_set_ahead","serverFieldSet":28}""",
                           """{"error":"field_set_ahead"}""")) {
            val message = uploadRejectionMessage(bad)
            assertTrue("body=$bad", !message.contains("（报告"))
        }
    }

    @Test
    fun `the message never claims the report was stored`() {
        // 400 一定是没存下来。文案里出现"已上传/已保存"会直接跟模态框的"报告已上传"互相打脸。
        for (error in listOf("field_set_ahead", "invalid_report", "anything")) {
            val message = uploadRejectionMessage("""{"error":"$error"}""")
            assertTrue(message, !message.contains("已上传"))
            assertTrue(message, !message.contains("已保存"))
        }
    }
}


