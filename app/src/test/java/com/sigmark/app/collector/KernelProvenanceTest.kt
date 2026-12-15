package com.sigmark.app.collector

import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * 内核通道文件身份的编码测试。
 *
 * ## 为什么值得单独钉
 *
 * 这条值要和 Go 侧的 `kernelProvenanceWire` 正则逐字对齐。对不上的后果不是「少一个字段」，
 * 而是**整份报告在上传时被 400 拒掉**——`invalid_report`，然后表现成「采集一直失败」。
 * 那类错在模拟器上不会出现，因为采集器本身在真机上才跑得起来；只能靠这一层钉住编码。
 *
 * 反过来，如果编码松到「什么都收」，一份写坏的证据就会进库，然后在判定阶段被当成
 * 「解析不了」。于是「红方投影」和「我们自己序列化坏了」在库里永远分不开。
 */
class KernelProvenanceTest {

    private fun sample(
        path: String,
        fdDev: Long, fdIno: Long, size: Long, blocks: Long,
        statDev: Long, statIno: Long, fsDev: Long,
    ) = KernelProvenance.Sample(path, fdDev, fdIno, size, blocks, statDev, statIno, fsDev)

    @Test
    fun `hex is lowercase without prefix`() {
        // Go 侧用 strconv.ParseUint(cell, 16, 64)，它接受大小写；
        // 但「同一份证据两种写法」会让两次采集的字符串不等，所以这里钉死小写。
        assertEquals("0", KernelProvenance.hex(0))
        assertEquals("d", KernelProvenance.hex(13))
        assertEquals("1f", KernelProvenance.hex(31))
        assertEquals("f0000001", KernelProvenance.hex(4026531841L))
        assertTrue(KernelProvenance.hex(255) == "ff")
    }

    @Test
    fun `one honest probe has exactly eight fields`() {
        val text = KernelProvenance.format(listOf(
            sample("/proc/cpuinfo", 13, 4026532001L, 0, 0, 13, 4026532001L, 13)
        ))
        val fields = text.split("|")
        assertEquals("字段数写在 Go 侧的 kernelProvenanceFieldCount 里，两边必须一致", 8, fields.size)
        assertEquals("/proc/cpuinfo", fields[0])
        assertEquals("d", fields[1])          // fddev
        assertEquals("f00000a1", fields[2])  // fdino：4026532001 = 0xF00000A1
        assertEquals("0", fields[3])          // size：procfs 恒为 0
        assertEquals("0", fields[4])          // blocks
        assertEquals("d", fields[5])          // statdev
        assertEquals("f00000a1", fields[6])  // statino
        assertEquals("d", fields[7])          // fsdev
    }

    @Test
    fun `probes are separated by semicolon and keep their order`() {
        val text = KernelProvenance.format(listOf(
            sample("/proc/cpuinfo", 13, 1, 0, 0, 13, 1, 13),
            sample("/proc/meminfo", 13, 5, 0, 0, 13, 5, 13),
        ))
        val groups = text.split(";")
        assertEquals(2, groups.size)
        // 顺序是证据的一部分：两次采集如果用不同顺序，读报告的人会以为结构变了。
        assertEquals("/proc/cpuinfo", groups[0].split("|")[0])
        assertEquals("/proc/meminfo", groups[1].split("|")[0])
    }

    @Test
    fun `a projected probe keeps its numbers so the server can name the reason`() {
        // memfd 冒名：fd 侧是 tmpfs 的 dev 与内容长度，路径侧仍是 procfs。
        // 编码阶段不做判断，只负责把两组数原样送出去——判定属于服务端。
        val text = KernelProvenance.format(listOf(
            sample("/proc/cpuinfo", 0x1f, 999, 2048, 4, 13, 4026532001L, 13)
        ))
        val fields = text.split("|")
        assertEquals("1f", fields[1])
        assertEquals("800", fields[3]) // 2048 → 内容长度非零：procfs 不该有长度
        assertEquals("4", fields[4])   // 占了数据块
        assertEquals("d", fields[5])   // 路径侧仍是 procfs 的 dev
    }

    @Test
    fun `empty sample list is not turned into a fake pass`() {
        // 一个探针都没取到时必须返回空串，让上层判成「没拿到」。
        // 编一个全零的样本比没有更糟：全零看起来像一次真实的核对。
        assertEquals("", KernelProvenance.format(emptyList()))
    }

    @Test
    fun `probe list covers both filesystems and both proc channels`() {
        val paths = KernelProvenance.probes.map { it.path }
        assertTrue("/proc/cpuinfo" in paths)
        assertTrue("/proc/meminfo" in paths)
        assertTrue(paths.any { it.endsWith("/cpu_capacity") })
        // 参照目录必须与探针同文件系统，否则判定会把每一台诚实设备都判成换了来源。
        for (probe in KernelProvenance.probes) {
            if (probe.path.startsWith("/proc/")) {
                assertTrue("${probe.path} 的参照目录该在 /proc 下", probe.reference.startsWith("/proc/"))
            } else {
                assertTrue("${probe.path} 的参照目录该是 sysfs", probe.reference.startsWith("/sys/"))
            }
        }
    }

    // 下面几条是本机判定。规则必须与服务端逐条对应——两边不一致会出现
    // 「本机说没问题、服务端说有问题」这种最难解释的分歧。

    private val honestProbe = "/proc/cpuinfo|d|f00000a1|0|0|d|f00000a1|d"

    @Test
    fun `absent and unparseable are not verified`() {
        // 「没有这一项」和「有但读不懂」都不能算通过。
        // 算成通过的话，一台装了投影又被截断的设备会显示「内核读数出处已核对」。
        assertEquals(KernelProvenance.State.ABSENT, KernelProvenance.evaluate(null))
        assertEquals(KernelProvenance.State.ABSENT, KernelProvenance.evaluate("  "))
        assertEquals(KernelProvenance.State.UNPARSEABLE, KernelProvenance.evaluate("garbage"))
        assertEquals(KernelProvenance.State.UNPARSEABLE, KernelProvenance.evaluate("/proc/cpuinfo|d|1|0|0|d|1"))
        assertEquals(KernelProvenance.State.UNPARSEABLE, KernelProvenance.evaluate("/proc/cpuinfo|zz|1|0|0|d|1|d"))
    }

    @Test
    fun `honest probe verifies`() {
        assertEquals(KernelProvenance.State.VERIFIED, KernelProvenance.evaluate(honestProbe))
        assertEquals("none", KernelProvenance.firstProblem(honestProbe))
    }

    @Test
    fun `each rule maps to the same code the server uses`() {
        // 与服务端 kernel_provenance.go 的 verdict() 一一对应。
        // 改任何一边都必须改另一边，否则现场会出现两种说法。
        val cases = mapOf(
            "/proc/cpuinfo|d|8b9|0|0|d|f00000a1|d" to "fd_stat_disagree",
            "/proc/cpuinfo|1f|f00000a1|0|0|1f|f00000a1|d" to "foreign_filesystem",
            "/proc/cpuinfo|d|f00000a1|0|8|d|f00000a1|d" to "allocated_blocks",
            "/proc/cpuinfo|d|f00000a1|768|0|d|f00000a1|d" to "proc_size",
        )
        for ((raw, expected) in cases) {
            assertEquals("$expected for $raw", KernelProvenance.State.PROJECTED, KernelProvenance.evaluate(raw))
            assertEquals(expected, KernelProvenance.firstProblem(raw))
        }
    }

    @Test
    fun `sysfs size is not treated as proc size`() {
        // sysfs 的 st_size 通常是 4096，套用 proc_size 会把每台诚实设备判红——
        // 这是最坏的一种误报：全体报红，等于这条通道没有可用性。
        val sysfs = "/sys/devices/system/cpu/cpu0/cpu_capacity|e|7c85|1000|0|e|7c85|e"
        assertEquals(KernelProvenance.State.VERIFIED, KernelProvenance.evaluate(sysfs))
    }

    @Test
    fun `real projected payload from the device is caught locally`() {
        // 2026-12-03 在 OnePlus NE2213 上抓到的真载荷。它与服务端样本逐字相同，
        // 两边都判 PROJECTED 才算这条通道真的接上了。
        val real = "/proc/cpuinfo|1|8b9|768|8|13|f00000a1|13;" +
            "/sys/devices/system/cpu/cpu0/cpu_capacity|1|8ba|4|8|14|7c85|14;" +
            "/sys/devices/system/cpu/cpu4/cpu_capacity|1|8bb|4|8|14|7c89|14;" +
            "/sys/devices/system/cpu/cpu7/cpu_capacity|1|8bc|5|8|14|7c8c|14;" +
            "/proc/meminfo|1|8bd|50a|8|13|f00000a5|13"
        assertEquals(KernelProvenance.State.PROJECTED, KernelProvenance.evaluate(real))
        // 每组都落在 tmpfs 上，所以原因按规则顺序取第一条：fd 与路径侧不是同一对象。
        assertEquals("fd_stat_disagree", KernelProvenance.firstProblem(real))
    }

    @Test
    fun `skip records survive the parse and do not poison the samples`() {
        // B5：串尾的 `~path` 是跳过记录，不是坏行。parse 只取探针部分，
        // evaluate 照旧给 VERIFIED / PROJECTED；坏行与跳过记录不互相污染。
        val head = "/proc/cpuinfo|d|1|0|0|d|1|d"
        val withSkip = head + ";~/sys/devices/system/cpu/cpu7/cpu_capacity"
        assertEquals(KernelProvenance.State.VERIFIED, KernelProvenance.evaluate(withSkip))
        assertEquals(1, KernelProvenance.parse(withSkip)!!.size)
        // 跳过记录后面还有正常探针：串中间也认（服务端按 entry 认，两端同形）。
        val mixed = head + ";~/sys/devices/system/cpu/cpu7/cpu_capacity;/proc/meminfo|d|2|0|0|d|2|d"
        assertEquals(KernelProvenance.State.VERIFIED, KernelProvenance.evaluate(mixed))
        assertEquals(2, KernelProvenance.parse(mixed)!!.size)
        // 空 `~` 是坏串：整份判 UNPARSEABLE，与 Go 侧 parseKernelProvenance 同规矩。
        assertEquals(KernelProvenance.State.UNPARSEABLE, KernelProvenance.evaluate(head + ";~"))
        // 坏行不是跳过记录。
        assertEquals(KernelProvenance.State.UNPARSEABLE, KernelProvenance.evaluate("/proc/cpuinfo|d|a"))
        // 全跳过 = probeAll 的 null 路径：一个探针都没取到时 probeAll 返回 null，
        // 不编占位值；format 对空表只该给空串。
        assertEquals("", KernelProvenance.format(emptyList()))
    }
}
