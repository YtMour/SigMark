package com.sigmark.app.lan

import android.content.ContentValues
import android.content.Context
import android.database.sqlite.SQLiteDatabase
import android.database.sqlite.SQLiteOpenHelper
import org.json.JSONObject

internal data class SavedSample(val id: String, val time: Long, val network: String, val sent: Boolean,
    /** 这一份上次失败的原因（v2 起持久化）；null = 没记过或已成功。内存原因表优先于它。 */
    val failure: UploadFailure? = null)

internal fun networkLabel(value: String) = when (value) {
    "wifi" -> "Wi-Fi"
    "cellular" -> "移动网络"
    "ethernet" -> "有线网络"
    "vpn" -> "VPN"
    "none" -> "无默认网络"
    else -> "网络未确认"
}

// Keep only the projected LAN payload. Each destination owns a separate set of drafts.
//
// ## 版本
//
// v1：初版，十个列。`onUpgrade` 直接抛——因为当时没有任何东西需要迁移。
// v2：加 `failure` 列（上传失败原因，JSON）。2026-12-15 观察 A：原因表挂在 ViewModel 上
// 是内存态，重启就忘；这一行是「为什么没传上去」的入口，入口要落库。v1 的行升上来
// `failure` 是 NULL——「没记过原因」，不回填、不编。
internal class ReportShelf(context: Context, private val origin: String, databaseName: String = "lan-samples.db") :
    SQLiteOpenHelper(context, databaseName, null, 2) {
    override fun onCreate(db: SQLiteDatabase) {
        db.execSQL("""CREATE TABLE samples (
            id TEXT PRIMARY KEY, origin TEXT NOT NULL, captured INTEGER NOT NULL, network TEXT NOT NULL,
            body TEXT NOT NULL, associated INTEGER NOT NULL, attempted INTEGER NOT NULL DEFAULT 0,
            receipt TEXT, linked INTEGER, draft_note TEXT, failure TEXT)""")
        db.execSQL("CREATE INDEX by_destination ON samples(origin,captured DESC)")
    }

    override fun onUpgrade(db: SQLiteDatabase, oldVersion: Int, newVersion: Int) {
        when (oldVersion) {
            // v1 → v2：加失败原因列。ALTER 对已有行填 NULL，正是「没记过」的意思。
            1 -> db.execSQL("ALTER TABLE samples ADD COLUMN failure TEXT")
            // 再往上的版本没有迁移脚本时宁可抛也不能装睡：装睡的表现是「查询报
            // no such column」，而用户看到的是整个报告库打不开。
            else -> error("Unknown shelf version $oldVersion")
        }
    }

    fun list(): List<SavedSample> = readableDatabase.rawQuery(
        "SELECT id,captured,network,receipt,failure FROM samples WHERE origin=? ORDER BY captured DESC,rowid DESC",
        arrayOf(origin)
    ).use { rows -> buildList {
        while (rows.moveToNext()) add(SavedSample(rows.getString(0),rows.getLong(1),rows.getString(2),!rows.isNull(3),
            if (rows.isNull(4)) null else failureFromJson(rows.getString(4))))
    } }

    fun add(draft: SampleUpload) {
        val report = draft.report
        writableDatabase.insertOrThrow("samples", null, ContentValues().apply {
            put("id",report.requestId); put("origin",origin); put("captured",report.capturedAt)
            put("network",report.network); put("body",report.json().toString(Charsets.UTF_8))
            put("associated",draft.associate)
        })
    }

    fun get(id: String): SampleUpload = readableDatabase.rawQuery(
        "SELECT body,associated,attempted,receipt,linked,draft_note FROM samples WHERE id=? AND origin=?", arrayOf(id,origin)
    ).use { row ->
        require(row.moveToFirst())
        val value = JSONObject(row.getString(0))
        val report = restoreReport(value)
        SampleUpload(if (!row.isNull(5) && row.getInt(2)==0) report.copy(feedback=row.getString(5)) else report, row.getInt(1)!=0, attempted=row.getInt(2)!=0,
            receipt=if (row.isNull(3)) null else UploadReceipt(row.getString(3), if (row.isNull(4)) null else row.getInt(4)!=0))
    }

    fun edit(draft: SampleUpload) {
        writableDatabase.update("samples", ContentValues().apply {
            put("draft_note", draft.report.feedback); put("associated", draft.associate)
        }, "id=? AND origin=? AND attempted=0", arrayOf(draft.report.requestId,origin))
    }

    // Freeze exact wire bytes, request ID and consent durably before opening the socket.
    fun freeze(attempt: SampleUpload): ByteArray {
        val id = attempt.report.requestId
        val db = writableDatabase
        db.beginTransaction()
        try {
            val bytes = db.rawQuery("SELECT body,attempted,receipt FROM samples WHERE id=? AND origin=?", arrayOf(id,origin)).use { row ->
                check(row.moveToFirst() && row.isNull(2))
                if (row.getInt(1)!=0) row.getString(0).toByteArray(Charsets.UTF_8) else {
                    val body = JSONObject(row.getString(0)).apply {
                        if (attempt.report.feedback.isEmpty()) remove("feedback") else put("feedback",attempt.report.feedback)
                    }.toString()
                    check(db.update("samples",ContentValues().apply {
                        put("body",body); put("associated",attempt.associate); put("attempted",1); putNull("draft_note")
                    },"id=? AND origin=?",arrayOf(id,origin))==1)
                    body.toByteArray(Charsets.UTF_8)
                }
            }
            db.setTransactionSuccessful()
            return bytes
        } finally { db.endTransaction() }
    }

    fun finish(id: String, receipt: UploadReceipt) {
        check(writableDatabase.update("samples",ContentValues().apply {
            put("receipt",receipt.id); put("linked",receipt.assetLinked); putNull("failure")
        },"id=? AND origin=?",arrayOf(id,origin))==1)
    }

    /**
     * 写/清这一份的失败原因。成功路径走 [finish] 顺带清空（回执与原因不该同时活着）；
     * 这里是失败路径用的显式入口：内存原因表重启就忘，库里的这份不会。
     */
    fun setFailure(id: String, failure: UploadFailure?) {
        check(writableDatabase.update("samples",ContentValues().apply {
            if (failure == null) putNull("failure") else put("failure", failureToJson(failure))
        },"id=? AND origin=?",arrayOf(id,origin))==1)
    }

    fun remove(id: String) {
        writableDatabase.delete("samples","id=? AND origin=?",arrayOf(id,origin))
    }
}

private fun restoreReport(data: JSONObject): LanReport {
    require(data.getInt("schemaVersion")==4)
    fun JSONObject.optional(key: String): String? = if(isNull(key)) null else getString(key)
    fun <T> rows(key: String, decode: (JSONObject)->T): List<T> {
        val array=data.getJSONArray(key)
        return List(array.length()) { decode(array.getJSONObject(it)) }
    }
    return LanReport(data.getString("model"), data.getInt("androidApi"), data.getString("network"),
        data.getString("wifiBand"), data.getString("radio"), data.getLong("capturedAtEpochMs"), data.getString("appVersion"),
        rows("metrics") { LanMetric(it.getString("key"),it.getString("status"),it.optional("reason")) }, data.optString("feedback"),
        rows("parameters") { LanParameter(it.getString("group"),it.getString("key"),it.getString("label"),it.optional("value"),
            it.getString("source"),it.getString("status"),it.optional("reason"),if(it.isNull("errno")) null else it.getInt("errno"),it.optional("note")) },
        rows("coverage") { LanCoverage(it.getString("group"),it.getInt("available"),it.getInt("restricted"),it.getInt("unavailable"),it.getInt("errors")) },
        data.getString("requestId"), data.getInt("fieldSetVersion"))
}
