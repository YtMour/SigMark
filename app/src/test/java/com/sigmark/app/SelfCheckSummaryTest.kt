package com.sigmark.app

import com.sigmark.app.model.DeviceInfoItem
import com.sigmark.app.model.DeviceSection
import com.sigmark.app.model.DeviceSnapshot
import com.sigmark.app.model.ReadReason
import com.sigmark.app.model.ValueStatus
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

/**
 * 采集自检的汇总（ROADMAP L2）。
 *
 * 这一页的纪律：只列没读到的项、带原因；「读不到」不进清白名单。
 * 排序、过滤、原因拼接全在纯函数里，所以「某一种状态漏计」或「原因文本吃掉 note」
 * 这类错每次提交都被钉一遍，不用真机翻 275 项去发现。
 */
class SelfCheckSummaryTest {

    private fun item(key: String, status: ValueStatus, reason: ReadReason? = null,
        note: String? = null, errno: Int? = null) = DeviceInfoItem(
        key = key, label = "标签 $key", value = null, source = "source:$key",
        status = status, reason = reason, note = note, errno = errno,
    )

    private val snapshot = DeviceSnapshot(collectedAt = 1L, sections = listOf(
        DeviceSection("system", "系统", listOf(
            item("model", ValueStatus.AVAILABLE),
            item("bootloader", ValueStatus.RESTRICTED),
            item("patch", ValueStatus.UNAVAILABLE, ReadReason.NOT_REPORTED),
        )),
        DeviceSection("memory", "内存", listOf(
            item("cma", ValueStatus.ERROR, note = "读失败", errno = 13),
            item("memtotal", ValueStatus.AVAILABLE),
        )),
    ))

    @Test
    fun `counts cover every status and rows carry only the unread ones`() {
        val summary = requireNotNull(selfCheckSummary(snapshot))
        assertEquals(5, summary.total)
        assertEquals(2, summary.available)
        assertEquals(1, summary.restricted)
        assertEquals(1, summary.unavailable)
        assertEquals(1, summary.error)
        assertEquals(listOf("system:标签 bootloader", "system:标签 patch", "memory:标签 cma"),
            summary.rows.map { "${it.group}:${it.label}" })
    }

    @Test
    fun `a restricted item without a reason says the system refused, not 'no data'`() {
        // RESTRICTED 的默认说法不能落进 unavailableLabel 的 else 分支「暂无数据」——
        // 被权限挡住和节点不存在是两句话，这一页就是要把它们分开。
        val row = requireNotNull(selfCheckSummary(snapshot)).rows.first()
        assertEquals("系统拒绝读取", row.reason)
        assertEquals("source:bootloader", row.source)
    }

    @Test
    fun `note and errno ride along when the collector left them`() {
        // ERROR 且 reason 为空：默认说法「读取出错」+ 采集器留下的 note 与 errno。
        val row = requireNotNull(selfCheckSummary(snapshot)).rows.last()
        assertEquals("读取出错 · 读失败 · errno=13", row.reason)
    }

    @Test
    fun `an unavailable item keeps its precise label`() {
        val row = requireNotNull(selfCheckSummary(snapshot)).rows[1]
        assertEquals("系统未上报", row.reason)
    }

    @Test
    fun `no snapshot means no summary, not an empty page`() {
        assertNull(selfCheckSummary(null))
    }

    @Test
    fun `an all-available snapshot has a zero-row list`() {
        val clean = DeviceSnapshot(2L, listOf(DeviceSection("s", "S", listOf(
            item("a", ValueStatus.AVAILABLE), item("b", ValueStatus.AVAILABLE)))))
        val summary = requireNotNull(selfCheckSummary(clean))
        assertEquals(2, summary.total)
        assertEquals(2, summary.available)
        assertEquals(emptyList<SelfCheckRow>(), summary.rows)
    }
}