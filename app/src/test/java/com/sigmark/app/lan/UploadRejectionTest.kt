package com.sigmark.app.lan

import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * 400 的分诊台：后台 submit 的 400 家族有四个错误码，每一码一句处置建议。
 *
 * 实测背景（2026-11-27）：手机装的是字段集 29 的 v1.23.0，部署的后台还是字段集 28。
 * 旧文案只说「请更新应用后重新采集」，于是重采一次、传一次，照样 400。真正要做的是重建
 * 后台容器。响应体里其实已经带了可以分辨的信息，只是没人读它。
 *
 * 第二波（2026-12-15）：分诊只认了 `field_set_ahead` 一个码，其余全落 invalid_report。
 * 后台的 400 家族还有 `attestation_challenge_invalid`（挑战值签过另一份报告）与
 * `invalid_asset_key`（安装键不合契约）——两者都不是字段取值问题，却都拿到
 * 「重新采集一次即可通过」这句带偏的建议。按错误码分支，四条文案两两不相等。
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
        for (error in listOf("field_set_ahead", "invalid_report", "attestation_challenge_invalid", "invalid_asset_key", "anything")) {
            val message = uploadRejectionMessage("""{"error":"$error"}""")
            assertTrue(message, !message.contains("已上传"))
            assertTrue(message, !message.contains("已保存"))
        }
    }

    @Test
    fun `challenge replay tells the operator to recapture a fresh challenge`() {
        // 后台的真实形状（main_submit.go 阶段 3）：重放 + 这份报告不在库 → 400，
        // reason 是 classify 的词表，next 是操作指引。提示必须点名「挑战值」，
        // 并且把服务端的 reason 原样带上——它是唯一能分辨「真重放」与「重试」的线索。
        val body = """{"error":"attestation_challenge_invalid","reason":"这个挑战值已经被用过（一次性，防重放）","next":"同一个挑战值只能签一份报告。"}"""
        val message = uploadRejectionMessage(body)
        assertTrue(message, message.contains("挑战值"))
        assertTrue(message, message.contains("这个挑战值已经被用过（一次性，防重放）"))
        assertTrue("别把它说成字段取值问题", !message.contains("不符合后台契约"))
        assertTrue("重试不受影响这句是给网络抖动用户的定心丸", message.contains("重试不受此影响"))
    }

    @Test
    fun `challenge replay without a reason fabricates nothing`() {
        val message = uploadRejectionMessage("""{"error":"attestation_challenge_invalid"}""")
        assertTrue(message, message.contains("挑战值"))
        assertTrue("没有 reason 就不该带括号", !message.contains("（）"))
        assertTrue(!message.contains("（："))
    }

    @Test
    fun `invalid asset key talks about the key, not the field values`() {
        val message = uploadRejectionMessage("""{"error":"invalid_asset_key"}""")
        assertTrue(message, message.contains("安装键"))
        assertTrue("安装键不是字段取值问题", !message.contains("不符合后台契约"))
    }

    @Test
    fun `the four rejection codes produce four distinct messages`() {
        // 分诊台的守卫：任何两码合并回同一句，就等于把其中一码的处置建议丢了。
        // 「anything」不在消息里当文案用，它代表未知码走 invalid_report 兜底——
        // 所以真正两两不等的是前四个。
        val messages = listOf(
            uploadRejectionMessage("""{"error":"field_set_ahead","serverFieldSet":28,"reportFieldSet":34}"""),
            uploadRejectionMessage("""{"error":"attestation_challenge_invalid","reason":"r"}"""),
            uploadRejectionMessage("""{"error":"invalid_asset_key"}"""),
            uploadRejectionMessage("""{"error":"invalid_report"}"""),
        )
        assertEquals("四条文案必须两两不相等", 4, messages.toSet().size)
        // 未知码落 invalid_report 兜底，不是编出第五句。
        assertEquals(messages[3], uploadRejectionMessage("""{"error":"who_knew"}"""))
        assertEquals(messages[3], uploadRejectionMessage(null))
    }
}


