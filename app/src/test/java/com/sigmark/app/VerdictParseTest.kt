package com.sigmark.app

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

// 本机判定面板的解析层单测（ROADMAP L1）。
//
// 喂的是 wasm 入口 verdictResult 的 wire 形状（verdict_wasm.go 的那几个 json tag），
// 不是手编的友好 JSON：解析层钉的契约是「桥回来的字符串」，夹具就该长桥的样子——
// 包括 value 为 null 的 score、缺省的 detail、空的 basis 这些边角。
class VerdictParseTest {

    @Test
    fun `full verdict parses every field the panel shows`() {
        val raw = """
            {
              "profileVersion": "sigmark-profile/10",
              "scoreVersion": "sigmark-score/10",
              "reportId": "dc9df3e3-4c7c-4feb-b268-3a816571c886",
              "capturedAtEpochMs": 1765778219000,
              "labels": [
                {"code": "virtual_build_markers", "state": "hit",
                 "basis": ["cpu.hardware"],
                 "evidence": [{"key": "cpu.hardware", "status": "AVAILABLE", "value": "ranchu"}]},
                {"code": "identity_conflict", "state": "not_observed"}
              ],
              "score": {
                "version": "sigmark-score/10",
                "value": 62,
                "band": "C",
                "bandLabel": "可疑",
                "coverage": 0.73,
                "coverageLabel": "部分可判",
                "decisive": true,
                "evidenceTier": "BASIC",
                "evidenceTierLabel": "自报",
                "evidenceTierNote": "设备自述，未提交证明。",
                "attestationState": "NOT_SUBMITTED",
                "authenticity": {"state": "consistent", "evidence": [], "note": "无矛盾。"},
                "axes": [
                  {"code": "declaration", "label": "声明一致性", "weight": 40, "score": 70,
                   "coverage": 0.8,
                   "deductions": [{"code": "MODEL_CODENAME_CONFLICT", "label": "代号冲突",
                                    "axis": "declaration", "points": 30,
                                    "keys": ["system.model"], "detail": "两读不一致。"}]},
                  {"code": "usage", "label": "使用真实性", "weight": 25, "score": null,
                   "coverage": 0.2, "deductions": []}
                ],
                "caps": [{"code": "VIRTUAL_BUILD_MARKERS", "band": "D", "reason": "模拟器构建标记。"}],
                "undetermined": [{"axis": "usage", "keys": ["system.partitionBuildDates"],
                                   "reason": "NOT_ARCHIVED"}],
                "undecidedReasons": []
              }
            }
        """.trimIndent()
        val parsed = parseVerdict(raw)!!
        assertEquals("sigmark-profile/10", parsed.profileVersion)
        assertEquals("dc9df3e3-4c7c-4feb-b268-3a816571c886", parsed.reportId)
        assertEquals(1765778219000L, parsed.capturedAt)
        assertNull(parsed.error)
        assertEquals(2, parsed.labels.size)
        assertEquals(listOf("cpu.hardware"), parsed.labels[0].basis)
        assertEquals(emptyList<String>(), parsed.labels[1].basis)
        val score = parsed.score!!
        assertEquals(62, score.value)
        assertEquals("C", score.band)
        assertEquals("部分可判", score.coverageLabel)
        assertTrue(score.decisive)
        assertEquals("consistent", score.authenticityState)
        assertEquals(2, score.axes.size)
        assertEquals(70, score.axes[0].score)
        assertNull(score.axes[1].score)
        assertEquals("MODEL_CODENAME_CONFLICT", score.axes[0].deductions[0].code)
        assertEquals(30, score.axes[0].deductions[0].points)
        assertEquals(listOf("system.model"), score.axes[0].deductions[0].keys)
        assertEquals("VIRTUAL_BUILD_MARKERS", score.caps[0].code)
        assertEquals("NOT_ARCHIVED", score.undetermined[0].reason)
        assertEquals(emptyList<String>(), score.undecidedReasons)
    }

    @Test
    fun `withheld verdict keeps null value and empty score fields`() {
        val raw = """
            {
              "profileVersion": "sigmark-profile/10",
              "scoreVersion": "sigmark-score/10",
              "labels": [],
              "score": {
                "version": "sigmark-score/10", "value": null, "band": "?", "bandLabel": "未知",
                "coverage": 0.0, "coverageLabel": "证据不足", "decisive": false,
                "evidenceTier": "", "evidenceTierLabel": "", "evidenceTierNote": "",
                "authenticity": {"state": "unknown", "evidence": [], "note": ""},
                "axes": [], "caps": [], "undetermined": [],
                "undecidedReasons": ["field_set_too_old"]
              }
            }
        """.trimIndent()
        val score = parseVerdict(raw)!!.score!!
        assertNull(score.value)
        assertEquals("?", score.band)
        assertEquals(listOf("field_set_too_old"), score.undecidedReasons)
    }

    @Test
    fun `engine error surfaces as error not as a verdict`() {
        val raw = """
            {"profileVersion": "sigmark-profile/10", "scoreVersion": "sigmark-score/10",
             "error": "report body: unexpected token", "labels": null, "score": null}
        """.trimIndent()
        val parsed = parseVerdict(raw)!!
        assertEquals("report body: unexpected token", parsed.error)
        assertNull(parsed.score)
        assertEquals(emptyList<Any?>(), parsed.labels)
    }

    @Test
    fun `missing score block parses to null score`() {
        val parsed = parseVerdict("""{"profileVersion": "p", "scoreVersion": "s"}""")!!
        assertNull(parsed.score)
    }

    @Test
    fun `unquote strips the javascript callback shell`() {
        assertEquals("{\"a\":1}", unquoteJsString("\"{\\\"a\\\":1}\""))
        assertNull(unquoteJsString("null"))
        assertNull(unquoteJsString(null))
    }
}