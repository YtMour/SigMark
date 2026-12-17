package com.sigmark.app

import com.sigmark.app.lan.RomArtifact
import com.sigmark.app.model.ReadReason
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * ROM 产物哈希声明的四条路径。
 *
 * 为什么这四条值得单独测：这一行会被读成「我们绑定了产物」，而绑定的可信度完全取决于
 * 「没值的时候是不是真的说了没值」。把 INVALID_VALUE 并进 OPTIONAL_UNSET 是最容易犯、
 * 也最难发现的错——注入拼错一个字符，通道就静默变成「未启用」。
 */
class RomArtifactTest {

    private val sha = "a1b2c3d4e5f60718293a4b5c6d7e8f901a2b3c4d5e6f708192a3b4c5d6e7f809"

    @Test
    fun `valid hash is declared as available`() {
        val declaration = RomArtifact.declare(sha)
        assertEquals("AVAILABLE", declaration.status)
        assertNull(declaration.reason)
        assertEquals(sha, declaration.value)
    }

    @Test
    fun `absent hash is optional unset not an error`() {
        for (injected in listOf(null, "", "   ")) {
            val declaration = RomArtifact.declare(injected)
            assertEquals("UNAVAILABLE", declaration.status)
            assertEquals("OPTIONAL_UNSET", declaration.reason)
            assertNull(declaration.value)
        }
    }

    @Test
    fun `malformed hash is invalid value not silently missing`() {
        val malformed = listOf(
            sha.uppercase(),            // 大写：后端会拒，且这是最常见的粘贴结果
            sha.dropLast(1),            // 63 位
            sha + "a",                  // 65 位
            "sha256:$sha",              // 带前缀
            "not-a-hash",
        )
        for (injected in malformed) {
            val declaration = RomArtifact.declare(injected)
            assertEquals("UNAVAILABLE", declaration.status)
            assertEquals("INVALID_VALUE", declaration.reason)
            assertNull(declaration.value)
        }
    }

    @Test
    fun `report reason is null when a value is present`() {
        // 2026-12-17 的 400 现场：AVAILABLE 配 OPTIONAL_UNSET 的自相矛盾对被后台契约拒收。
        // 这张表是 collector 唯一允许的 reason 来源，AVAILABLE 那一支必须 null。
        val available = RomArtifact.declare(sha)
        assertEquals(null, RomArtifact.reportReason(available))
        assertEquals("AVAILABLE", available.status)
        val unset = RomArtifact.declare(null)
        assertEquals(ReadReason.OPTIONAL_UNSET, RomArtifact.reportReason(unset))
        val invalid = RomArtifact.declare(sha.uppercase())
        assertEquals(ReadReason.INVALID_VALUE, RomArtifact.reportReason(invalid))
    }

    @Test
    fun `report detail follows the same table as reason`() {
        assertTrue(RomArtifact.reportDetail(RomArtifact.declare(sha)).contains("构建期注入"))
        assertTrue(RomArtifact.reportDetail(RomArtifact.declare(null)).contains("未注入"))
        assertTrue(RomArtifact.reportDetail(RomArtifact.declare(sha.uppercase())).contains("无效值"))
    }

    @Test
    fun `declaration never invents a value`() {
        // 无论输入什么，只要不是合法 64 位小写十六进制，value 必须是 null。
        // 这是「绝不用 buildId 或增量号冒充哈希」这条承诺的可执行版本。
        for (injected in listOf(null, "", "abc", sha.uppercase())) {
            assertNull(RomArtifact.declare(injected).value)
        }
    }
}
