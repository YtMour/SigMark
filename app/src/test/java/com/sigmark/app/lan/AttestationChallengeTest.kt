package com.sigmark.app.lan

import java.io.Closeable
import java.net.InetAddress
import java.net.ServerSocket
import java.net.URI
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Test

/**
 * 领挑战值这条链的单元测试。
 *
 * ## 为什么值得单独测
 *
 * 这个函数失败的方式是**静默降级**：拿不到就返回 null，调用方退回本地随机数，采集照常成功。
 * 也就是说，它坏掉的时候整条流水线全绿，只有真机日志里那句 `self-issued` 会暴露它。
 * 没有测试盯着，「端点写错」「响应字段名写错」这类错能一直活到线上。
 *
 * 覆盖四件事：
 *  1. 200 + 正常 JSON → 拿到挑战值（字段名对不对）。
 *  2. 非 200 → null（不抛异常，也不伪装成成功）。
 *  3. 挑战值为空 → null。
 *  4. 端口关着 → null（网络失败不许让整次采集炸掉）。
 *
 * 用裸 `ServerSocket` 而不是 `com.sun.net.httpserver`：后者不在 android.jar 里，
 * 单元测试编译期就解析不到。手写一行 HTTP 响应反而更稳，也顺手把「服务端回的到底是什么」
 * 显式写出来，比依赖一个库的行为更好读。
 */
class AttestationChallengeTest {

    private class TinyHttp(private val status: Int, private val body: String) : Closeable {
        private val socket = ServerSocket(0, 1, InetAddress.getByName("127.0.0.1"))
        val port: Int get() = socket.localPort
        private val worker = Thread {
            try {
                socket.accept().use { conn ->
                    val reader = conn.getInputStream().bufferedReader(Charsets.UTF_8)
                    // 读到空行为止（请求行 + 头）。不读会堵住连接。
                    while (true) {
                        val line = reader.readLine() ?: break
                        if (line.isEmpty()) break
                    }
                    val bytes = body.toByteArray(Charsets.UTF_8)
                    val head = "HTTP/1.1 $status X\r\n" +
                        "Content-Type: application/json\r\n" +
                        "Content-Length: ${bytes.size}\r\n" +
                        "Connection: close\r\n\r\n"
                    val out = conn.getOutputStream()
                    out.write(head.toByteArray(Charsets.US_ASCII))
                    out.write(bytes)
                    out.flush()
                }
            } catch (_: Exception) {
                // 测试里连接被提前关掉是正常路径（见 issueReturnsNullWhenPortClosed）。
            }
        }

        init {
            worker.isDaemon = true
            worker.start()
        }

        fun endpoint(): URI = URI("http://127.0.0.1:$port/api/v1/reports")

        override fun close() {
            runCatching { socket.close() }
        }
    }

    @Test
    fun issueReturnsChallengeOn200() {
        TinyHttp(200, """{"challenge":"B00gkSkY8Qx2rO/sb0bGXwaCmqkFy5xEoQp3uOtM1+0=","expiresAt":"2026-12-02T10:40:43Z"}""").use { server ->
            val issued = AttestationChallenge.issue(server.endpoint(), timeoutMillis = 3_000)
            assertNotNull("200 且字段齐全时必须拿到挑战值", issued)
            assertEquals("B00gkSkY8Qx2rO/sb0bGXwaCmqkFy5xEoQp3uOtM1+0=", issued!!.challengeBase64)
            assertEquals("2026-12-02T10:40:43Z", issued.expiresAt)
        }
    }

    @Test
    fun issueReturnsNullOnNon200() {
        // 401/404/503 都算「这次没有服务端挑战值」，一律 null。
        // 尤其不能返回空字符串——那会被 decode 成 0 字节，塞进 KeyMint 等于没绑。
        TinyHttp(503, """{"error":"storage_unavailable"}""").use { server ->
            assertNull(AttestationChallenge.issue(server.endpoint(), timeoutMillis = 3_000))
        }
    }

    @Test
    fun issueReturnsNullWhenChallengeBlank() {
        TinyHttp(200, """{"challenge":""}""").use { server ->
            assertNull(
                "空挑战值必须降级，不能当成有效的服务端下发",
                AttestationChallenge.issue(server.endpoint(), timeoutMillis = 3_000),
            )
        }
    }

    @Test
    fun issueReturnsNullWhenPortClosed() {
        val server = TinyHttp(200, """{"challenge":"x"}""")
        val endpoint = server.endpoint()
        server.close()
        assertNull("连不上服务端时不许抛异常，采集要能继续", AttestationChallenge.issue(endpoint, timeoutMillis = 500))
    }

    @Test
    fun decodeRejectsGarbage() {
        assertNull(AttestationChallenge.decode("不是 base64"))
        assertEquals(32, AttestationChallenge.decode("B00gkSkY8Qx2rO/sb0bGXwaCmqkFy5xEoQp3uOtM1+0=")!!.size)
    }
}
