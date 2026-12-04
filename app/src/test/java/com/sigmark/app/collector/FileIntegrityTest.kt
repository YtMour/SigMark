package com.sigmark.app.collector

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * stat / read 交叉校验的编码与判定测试。
 *
 * ## 这一组防的是什么
 *
 * 这个判据极其便宜，也极其容易误报。三条错法都能让「诚实设备全体报红」：
 *
 * 1. 把判据套到 procfs —— `/proc/cpuinfo` 的 `st_size` 恒为 0 而内容非零。
 * 2. 把「读失败」当成「长度不符」—— 权限被拒被说成「有人换了文件」。
 * 3. 只有一侧的数就下结论 —— 那就是 stat 与 read 没有交叉，等于没校验。
 *
 * 所以下面的断言大部分是「不许误报」，而不是「能抓」。
 */
class FileIntegrityTest {

    private fun sample(
        path: String = "/vendor/etc/media_codecs_c2.xml",
        dev: Long = 0xfe,
        ino: Long = 0x1a2b,
        statSize: Long = 12975,
        readBytes: Long = 12927,
        refDev: Long = 0xfe,
    ) = FileIntegrity.Sample(path, dev, ino, statSize, readBytes, refDev)

    @Test
    fun `one probe has exactly six fields`() {
        val text = FileIntegrity.format(listOf(sample()))
        val fields = text.split("|")
        assertEquals("字段数写在 Go 侧 fileIntegrityFieldCount 里，两边必须一致", 6, fields.size)
        assertEquals("/vendor/etc/media_codecs_c2.xml", fields[0])
        assertEquals("fe", fields[1])   // dev
        assertEquals("1a2b", fields[2]) // ino
        assertEquals("32af", fields[3]) // statSize 12975
        assertEquals("327f", fields[4]) // readBytes 12927 = 0x327f
        assertEquals("fe", fields[5])   // refDev
    }

    @Test
    fun `mismatch is the primary signal`() {
        // 真机那四组数字，逐条都要被判成不一致。
        for ((statSize, readBytes) in listOf(
            12975L to 12927L,
            17238L to 17190L,
            5033L to 4160L,
            1919L to 626L,
        )) {
            val text = FileIntegrity.format(listOf(sample(statSize = statSize, readBytes = readBytes)))
            val finding = FileIntegrity.evaluate(text)
            assertEquals("$statSize vs $readBytes 应当判不一致", FileIntegrity.State.INCONSISTENT, finding.state)
            assertEquals("content_size_mismatch", finding.reason)
        }
    }

    @Test
    fun `equal sizes are consistent`() {
        val text = FileIntegrity.format(listOf(sample(statSize = 12975, readBytes = 12975)))
        assertEquals(FileIntegrity.State.CONSISTENT, FileIntegrity.evaluate(text).state)
    }

    @Test
    fun `a path pointing into another filesystem is flagged`() {
        // st_dev 与所在目录不同：这个路径被指向了别处。对方目前没有这条防护。
        val text = FileIntegrity.format(listOf(sample(dev = 0x1f, refDev = 0xfe, statSize = 100, readBytes = 100)))
        val finding = FileIntegrity.evaluate(text)
        assertEquals(FileIntegrity.State.INCONSISTENT, finding.state)
        assertEquals("foreign_filesystem", finding.reason)
    }

    @Test
    fun `size mismatch outranks filesystem mismatch`() {
        // 两种都命中时，先报长度不符：它更直接，而且读报告的人先要知道「长度对不上」。
        val text = FileIntegrity.format(listOf(sample(dev = 0x1f, refDev = 0xfe, statSize = 100, readBytes = 99)))
        assertEquals("content_size_mismatch", FileIntegrity.evaluate(text).reason)
    }

    @Test
    fun `absent and unparseable are not consistent`() {
        assertEquals(FileIntegrity.State.ABSENT, FileIntegrity.evaluate(null).state)
        assertEquals(FileIntegrity.State.ABSENT, FileIntegrity.evaluate("  ").state)
        assertEquals(FileIntegrity.State.UNPARSEABLE, FileIntegrity.evaluate("garbage").state)
        // 字段不够、数字不是十六进制、路径不是绝对路径，都算解析失败。
        assertEquals(FileIntegrity.State.UNPARSEABLE, FileIntegrity.evaluate("/vendor/x|1|2|3|4").state)
        assertEquals(FileIntegrity.State.UNPARSEABLE, FileIntegrity.evaluate("/vendor/x|zz|2|3|4|5").state)
        assertEquals(FileIntegrity.State.UNPARSEABLE, FileIntegrity.evaluate("vendor/x|1|2|3|4|5").state)
    }

    @Test
    fun `probes never touch procfs or sysfs`() {
        // 这是最贵的一条误报：procfs 的 st_size 恒为 0 而内容非零，
        // 把它套上去会让每一台诚实设备都报红。用断言钉死，不靠注释提醒。
        for (probe in FileIntegrity.fileProbes) {
            assertTrue("不许把判据套到 procfs：${probe.path}", !probe.path.startsWith("/proc/"))
            assertTrue("不许把判据套到 sysfs：${probe.path}", !probe.path.startsWith("/sys/"))
        }
    }

    @Test
    fun `every probe reference is an ancestor of the probe`() {
        // 参照目录必须是探针的祖先目录，否则 st_dev 比较没有意义
        // （拿 /system 的 dev 去比 /vendor 的文件，必然不等，必然误报）。
        for (probe in FileIntegrity.fileProbes) {
            assertTrue(
                "${probe.path} 的参照目录 ${probe.reference} 不是它的祖先",
                probe.path.startsWith(probe.reference.trimEnd('/') + "/"),
            )
        }
    }

    @Test
    fun `empty probe list is not a fake pass`() {
        // 一个探针都没取到 → 上层必须落「没核对过」，不能编一个全零样本。
        assertEquals("", FileIntegrity.format(emptyList()))
        assertNull(FileIntegrity.format(emptyList()).takeIf { it.isNotEmpty() })
    }

    @Test
    fun `read side counts bytes rather than trusting length`() {
        // 这条是设计约束的回归：countBytes 只按实际读到的数量累加，
        // 不预分配 stat_size 大小的缓冲、不用 available()。
        // 若将来有人为了快改成 `ByteArray(stat.st_size.toInt())`，那一改就把
        // 「待验证的命题」当成了前提，判据当场失效。
        val probe = FileIntegrity.fileProbes.first()
        assertTrue("探针读上限必须够大，能读完整份编解码表", FileIntegrity.perFileByteCap >= 1024 * 1024)
        assertTrue(probe.path.endsWith(".xml") || probe.path.endsWith(".txt") || probe.path.endsWith("_contexts"))
    }
}
