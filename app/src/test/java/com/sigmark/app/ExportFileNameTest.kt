package com.sigmark.app

import org.junit.Assert.assertEquals
import org.junit.Test

// 导出报告体的文件名：语料工具按名字认报告，不带 id 或采集时刻的命名会把
// 同一台机器的十次采集压成一个文件。
class ExportFileNameTest {
    @Test
    fun `带报告 id 与采集时刻`() {
        assertEquals(
            "sigmark-report-dc9df3e3-4c7c-4feb-b268-3a816571c886-1765778219000.json",
            exportFileName("dc9df3e3-4c7c-4feb-b268-3a816571c886", 1765778219000),
        )
    }

    @Test
    fun `引擎没就绪时报告 id 为空`() {
        assertEquals("sigmark-report-unknown.json", exportFileName("", 0))
    }

    @Test
    fun `采集时刻缺失只省时间戳`() {
        assertEquals("sigmark-report-abc.json", exportFileName("abc", -1))
    }
}