package com.sigmark.app

// 上传动作：把本机报告库里的草稿冻结成字节并发出，以及草稿的备注与关联选择。
// 拆出来的理由：这一组动作全部围绕 `SampleUpload` 这一个状态机（未发送 → 已尝试 → 已收件），
// 而 MainViewModel 只该提供按钮入口；把状态机留在 ViewModel 里会把「谁在改它」藏起来。

import com.sigmark.app.lan.AssetIdentity
import com.sigmark.app.lan.ReportShelf
import com.sigmark.app.lan.SampleUpload
import com.sigmark.app.lan.SavedSample
import com.sigmark.app.lan.UploadFailure
import com.sigmark.app.lan.sendLanReport
import com.sigmark.app.lan.uploadFailureOf
import com.sigmark.app.lan.uploadFailureText
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import java.net.URI

internal class UploadCoordinator(
    private val host: ViewModelHost,
    private val endpoint: URI?,
    /** 写进失败文案的「主机:端口」，取自 BuildConfig.LAN_ORIGIN，不是写死的常量。 */
    private val origin: String,
    private val shelf: ReportShelf?,
    private val shelfIO: kotlinx.coroutines.CoroutineDispatcher,
    private val upload: DraftSubscriptions<SampleUpload?>,
    private val saved: DraftSubscriptions<List<SavedSample>>,
    private val batch: DraftSubscriptions<UploadBatchProgress>,
    private val reports: ReportLoader,
) {
    /** 备注：只改草稿里的文字，不改发送状态。 */
    internal fun setFeedback(text: String) { upload.current?.edit(feedback = text)?.let(::editDraft) }

    /** 关联选择：先记进草稿，再记进本地偏好——两处必须一致，否则下次打开草稿会跳回默认。 */
    internal fun setAssociation(link: Boolean) {
        val target = endpoint ?: return
        val draft = upload.current ?: return
        if (draft.attempted) return
        editDraft(draft.edit(linked = link))
        AssetIdentity.saveChoice(host.app, target, link)
    }

    /**
     * 提交：先把精确的待发字节、请求号与是否关联冻结进库，再开 socket。
     *
     * 顺序不能反：先发再冻结的话，进程在发送途中被杀，库里就没留下「已经尝试过」的痕迹，
     * 下次会重复发送同一份报告。
     */
    internal fun submitUpload() {
        val target = endpoint ?: return
        val store = shelf ?: return
        val current = upload.current ?: return
        // 守卫：批量在跑时它正逐份发同一批行。不挡的话批量那侧 sendOne 看到这一份
        // attempted=1 且无回执会记一笔失败，而单份这侧可能还会成功——同一行两份说法。
        submitBlockedByBatch(batch.current.running)?.let { blocked ->
            upload.set(current.copy(error = blocked))
            return
        }
        val attempt = current.begin() ?: return
        upload.set(attempt)
        android.util.Log.i("SigMarkUpload", "submit single start origin=" + origin)
        host.scope.launch {
            try {
                val bytes = withContext(shelfIO) { store.freeze(attempt) }
                val receipt = withContext(Dispatchers.IO) {
                    val received = sendLanReport(target, bytes, if (attempt.associate) AssetIdentity.key(host.app, target) else null)
                    store.finish(attempt.report.requestId, received)
                    received
                }
                upload.set(attempt.copy(sending = false, receipt = receipt))
                saved.update { rows -> rows.map { if (it.id == attempt.report.requestId) it.copy(sent = true, failure = null) else it } }
            } catch (e: CancellationException) { throw e }
            // 三类失败给三句不同的话：连不上（去看服务器）、服务器拒收（去看日志与错误码）、其它（原文案）。
            // 分类与措辞各是一个纯函数，所以「这两类会不会又合并回一句话」由单测守着，不靠人眼。
            catch (e: Exception) {
                // 原文进 logcat：分类是给人看的三句话，真凶（栈）只在这里。L4 雷电台架
                // 上两次「连不上」真凶完全不同——cleartext 过滤器与内核 socket() EPERM——
                // 界面那三句话一模一样，只有栈分得开。
                android.util.Log.w("SigMarkUpload", "submit failed: " + e.javaClass.name, e)
                val failure = uploadFailureOf(e, origin)
                upload.set(attempt.copy(sending = false, error = uploadFailureText(failure)))
                // 原因再落一次库：内存态重启就忘，而这一行是「为什么没传上去」的入口。
                // 尽力而为——落库失败时内存那句还在，不因为存原因失败多报一次失败。
                runCatching { withContext(shelfIO) { store.setFailure(attempt.report.requestId, failure) } }
            }
        }
    }

    /**
     * 全部上传：按报告库列表**显示顺序**逐份发送，一份发完再接下一份，绝不并发。
     *
     * 为什么串行：服务端按 `received_at` 落库，并发发出 12 个请求会让「先采的报告后到」，
     * 报告库的时间顺序与真实采集顺序脱钩；同时并发也让「成功 N、失败 M」说不清是哪几份。
     * 队列在开始那一刻就从列表里冻结，所以中途有成功项从待上传列表消失也不会错位。
     *
     * 单份失败只记一次账，绝不中断整批：整批因为第 3 份断网就停掉，剩下 9 份又回到
     * 「等人一份份点」的老路上，那正是这次要修的东西。
     */
    internal fun submitAll() {
        val target = endpoint ?: return
        val store = shelf ?: return
        if (batch.current.running || host.busy()) return
        val queue = saved.current.filterNot { it.sent }
        if (queue.isEmpty()) return
        batch.set(UploadBatchProgress(total = queue.size, running = true))
        host.scope.launch {
            try {
                for (row in queue) {
                    batch.update { it.copy(current = row.id) }
                    // 失败原因跟着这一份走：异常在 catch 里当场分类成 连不上/服务器拒收/其它，
                    // 记账函数只负责存。sendOne 返回 false 的那条边路（草稿 begin 不出尝试、
                    // 又没有回执）没有异常可分类，归「其它」，保留原文案，不编一个类别。
                    val failure: UploadFailure? = try {
                        if (sendOne(target, store, row.id)) null else UploadFailure.Other()
                    }
                    catch (e: CancellationException) { throw e }
                    catch (e: Exception) {
                        android.util.Log.w("SigMarkUpload", "batch failed: " + e.javaClass.name, e)
                        uploadFailureOf(e, origin)
                    }
                    if (failure == null) {
                        saved.update { rows -> rows.map { if (it.id == row.id) it.copy(sent = true, failure = null) else it } }
                    } else {
                        saved.update { rows -> rows.map { if (it.id == row.id) it.copy(failure = failure) else it } }
                    }
                    // 原因落库（成功传 null 顺带清掉上一次失败留下的那句）：内存表重启就忘。
                    runCatching { withContext(shelfIO) { store.setFailure(row.id, failure) } }
                    // 记账只走纯函数：一份失败只记一次，循环继续，下一份照发。
                    batch.update { recordBatchOutcome(it, row.id, failure) }
                }
            } finally {
                // 无论是跑完还是被取消（用户退出应用），running 都必须落回 false，
                // 否则 next 次进对话框会看到一条永远「上传中」的假状态。
                batch.update { it.copy(running = false, finished = true, current = null) }
            }
        }
    }

    /**
     * 发送一份：冻结 → 开 socket → 记回执，顺序与单份上传完全一致，
     * 所以批量里的一份和用户手点的一份在库里留下的痕迹相同（attempted / receipt / linked）。
     *
     * 返回 false 只代表这一份没送到；调用方计数后继续下一份。
     */
    private suspend fun sendOne(target: URI, store: ReportShelf, id: String): Boolean {
        val draft = withContext(shelfIO) { store.get(id) }
        // 已经拿到回执的（例如刚才被单份上传发掉了）不算失败，也不重复发。
        val attempt = draft.begin() ?: return draft.receipt != null
        val bytes = withContext(shelfIO) { store.freeze(attempt) }
        withContext(Dispatchers.IO) {
            val received = sendLanReport(target, bytes, if (attempt.associate) AssetIdentity.key(host.app, target) else null)
            store.finish(attempt.report.requestId, received)
        }
        return true
    }

    /**
     * 草稿写入：已经尝试过的草稿不再覆盖（它在库里已被冻结）；
     * 与当前值相等时也不重复写，避免刚输入一个字符就落一次盘。
     */
    private fun editDraft(draft: SampleUpload) {
        if (draft.attempted || draft == upload.current) return
        upload.set(draft)
        host.scope.launch {
            try { withContext(shelfIO) { shelf?.edit(draft) } }
            catch (e: CancellationException) { throw e }
            catch (e: Exception) { host.edit { it.copy(error = "本次备注或关联选择未保存，请重试。") } }
        }
    }

    /** 选中/补选一份报告：没有当前报告时把传入的快照先存成一份。 */
    internal fun selectReport(id: String?, snapshot: com.sigmark.app.model.DeviceSnapshot?) {
        if (host.busy()) return
        upload.set(null)
        host.edit { it.copy(saving = true, error = null) }
        host.scope.launch {
            try {
                val selected = id ?: reports.currentId ?: snapshot?.let { reports.saveSample(it) } ?: return@launch
                upload.set(withContext(shelfIO) { shelf?.get(selected) })
            } catch (e: CancellationException) { throw e }
            catch (e: Exception) { host.edit { it.copy(error = "读取本机报告失败，请重试。") } }
            finally { host.edit { it.copy(saving = false) } }
        }
    }

    /** 删除一份报告：同时清掉「它既是当前报告、又是当前草稿」的两处引用。 */
    internal fun removeReport(id: String) {
        if (host.busy()) return
        host.edit { it.copy(saving = true) }
        host.scope.launch {
            try {
                withContext(shelfIO) { shelf?.remove(id) }
                if (id == reports.currentId) reports.clearCurrent()
                if (id == upload.current?.report?.requestId) upload.set(null)
                reports.reloadShelf()
            } catch (e: CancellationException) { throw e }
            catch (e: Exception) { host.edit { it.copy(error = "删除本机报告失败，请重试。") } }
            finally { host.edit { it.copy(saving = false) } }
        }
    }
}
