package com.sigmark.app.collector

import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * inode 域判据（`#domain=` 段）的测试。
 *
 * ## 这一组防的是一个已经踩过的坑
 *
 * 真机第一次采集时，domain 段里的 dev 被写成了**十进制** `65033`，
 * 而 Go 侧按十六进制解析成 `0x65033 != 0xfe09`，于是五组全部被判成
 * 「落在别的文件系统上」——一次全体误报。
 *
 * 判据本身没错，是我的格式实现错了。所以这里既测判定，也测编码。
 */
class FileIntegrityDomainTest {

    @Test
    fun `domain segment writes hex not decimal`() {
        val sample = FileIntegrity.DomainSample(
            procDev = 0x13,
            vendorDev = 0xfe09,
            vendorInoDomains = listOf(
                "/vendor/etc/media_codecs_c2.xml" to 0xfe09,
                "/vendor/etc/vintf/manifest.xml" to 0xfe09,
            ),
        )
        val text = FileIntegrity.formatDomain(sample)
        assertTrue("procdev 必须是十六进制：$text", text.startsWith("13|fe09|"))
        assertTrue("探针 dev 必须是十六进制：$text", text.contains(":fe09"))
        assertTrue("出现了十进制：$text", !text.contains("65033"))
        // 自检：十进制 65033 的十六进制是 fe09，两者不能混。
        assertEquals("fe09", FileIntegrity.hex(65033))
    }

    @Test
    fun `domain problems name the path and whether it landed in procfs`() {
        // 诚实：全在 vendor 域。
        assertEquals(emptyList<String>(),
            FileIntegrity.domainProblems("13|fe09|/vendor/etc/a.xml:fe09,/vendor/etc/b.xml:fe09"))
        // 指向 procfs：能指名道姓，因为 /proc 与 /vendor 的 dev 在诚实设备上必然不同。
        assertEquals(listOf("/vendor/etc/a.xml (procfs)"),
            FileIntegrity.domainProblems("13|fe09|/vendor/etc/a.xml:13"))
        // 指向第三个文件系统（tmpfs 上的 memfd 最常见）：只报路径，不谎称是 procfs。
        assertEquals(listOf("/vendor/etc/a.xml"),
            FileIntegrity.domainProblems("13|fe09|/vendor/etc/a.xml:1f"))
        // 没有域段：不判。
        assertEquals(emptyList<String>(), FileIntegrity.domainProblems(null))
        assertEquals(emptyList<String>(), FileIntegrity.domainProblems(""))
    }

    @Test
    fun `malformed domain segment yields no verdict rather than a pass`() {
        // 形状不合法时返回空列表——注意这**不等于「干净」**：
        // 上层看的是「有没有域段」（raw 非空）与「有没有问题」，两者分开。
        // 真正的判定在服务端：解析不了落 unparseable 缺口。
        for (bad in listOf("13|fe09", "zz|fe09|/a:1", "13|fe09|/a", "|,,")) {
            assertEquals(emptyList<String>(), FileIntegrity.domainProblems(bad))
        }
    }

    @Test
    fun `domain reference anchors are real and on different filesystems`() {
        // 两个参照点必须真实存在：/proc/self（procfs）与 /vendor/etc（vendor 分区）。
        // 写死 dev 数字是不行的——内核或分区布局一变就把诚实设备判红。
        assertEquals("/proc/self", FileIntegrity.domainRef.procPath)
        assertEquals("/vendor/etc", FileIntegrity.domainRef.vendorPath)
        // 而且参照点与探针清单里的路径必须同源（探针都在 /vendor 下）。
        for (probe in FileIntegrity.fileProbes) {
            assertTrue("探针 ${probe.path} 不在 /vendor 下，域判据的参照就不成立",
                probe.path.startsWith("/vendor/"))
        }
    }
}
