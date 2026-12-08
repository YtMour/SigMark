package com.sigmark.app

// 上传动作：把本机报告库里的草稿冻结成字节并发出，以及草稿的备注与关联选择。
// 拆出来的理由：这一组动作全部围绕 `SampleUpload` 这一个状态机（未发送 → 已尝试 → 已收件），
// 而 MainViewModel 只该提供按钮入口；把状态机留在 ViewModel 里会把「谁在改它」藏起来。

import com.sigmark.app.lan.AssetIdentity
import com.sigmark.app.lan.LanFailure
import com.sigmark.app.lan.ReportShelf
import com.sigmark.app.lan.SampleUpload
import com.sigmark.app.lan.SavedSample
import com.sigmark.app.lan.sendLanReport
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import java.net.URI

internal class UploadCoordinator(
    private val host: ViewModelHost,
    private val endpoint: URI?,
    private val shelf: ReportShelf?,
    private val shelfIO: kotlinx.coroutines.CoroutineDispatcher,
    private val upload: DraftSubscriptions<SampleUpload?>,
    private val saved: DraftSubscriptions<List<SavedSample>>,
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
        val attempt = upload.current?.begin() ?: return
        upload.set(attempt)
        host.scope.launch {
            try {
                val bytes = withContext(shelfIO) { store.freeze(attempt) }
                val receipt = withContext(Dispatchers.IO) {
                    val received = sendLanReport(target, bytes, if (attempt.associate) AssetIdentity.key(host.app, target) else null)
                    store.finish(attempt.report.requestId, received)
                    received
                }
                upload.set(attempt.copy(sending = false, receipt = receipt))
                saved.update { rows -> rows.map { if (it.id == attempt.report.requestId) it.copy(sent = true) else it } }
            } catch (e: CancellationException) { throw e }
            catch (e: Exception) { upload.set(attempt.copy(sending = false, error =
                if (e is LanFailure) e.message.orEmpty() else "报告已保存在手机。请连接后台所在的 Wi-Fi，再上传这份报告。")) }
        }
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
