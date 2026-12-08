package com.sigmark.app

// 工具与权限相关的入口：权限变化后的重采、密钥自测、初始化时的首轮加载。
// 拆出来的理由：这三件事都是「先等手上没有别的活，再做一次采集/自测」，
// 共用同一个 busy 判定与同一个 viewModelScope；它们在 MainViewModel 里
// 和上传、报告库的流程混在一起，看不出彼此其实是同一类动作。

import com.sigmark.app.model.DeviceSnapshot
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

internal class ToolActions(
    private val host: ViewModelHost,
    private val reports: ReportLoader,
    private val loader: SnapshotLoader,
) {
    private var accessRefresh: Job? = null

    /**
     * 权限/设置变更后重采一次。
     *
     * 设置页可能在上一次采集还没收尾时返回，所以这里先等 busy 落下去再采：
     * 不等的话，`refresh()` 会直接 return，用户会以为「我授权了但它没变」。
     */
    fun refreshForAccessChange() {
        accessRefresh?.cancel()
        accessRefresh = host.scope.launch {
            // Settings may return while an earlier capture is still completing.
            while (host.busy()) delay(100)
            loader.refresh()
        }
    }

    /** 首轮加载：先采一次，再把本机报告库的列表读出来。 */
    fun bootstrap() {
        host.scope.launch {
            loader.refresh()
            try { reports.reloadShelf() } catch (e: Exception) {
                if (e is CancellationException) throw e
                host.edit { it.copy(error = "本机报告暂时打不开，请重新打开应用。") }
            }
        }
    }

    /**
     * 安全自测：给当前快照补上密钥证据，存一份，并且**不改动**正在显示的其它字段。
     *
     * 注意错误分支用的是采集那一刻的快照 `state`（`state.copy(...)`），
     * 这是原实现保留的行为：自测期间的进度文案不属于这一次可回滚的修改。
     */
    fun testKey(decorate: (DeviceSnapshot) -> DeviceSnapshot) {
        val state = host.stateForTest()
        val captured = state.snapshot ?: return
        if (host.busy()) return
        host.commit(state.copy(testingKey = true))
        host.scope.launch {
            try {
                val next = decorate(reports.withKey(captured))
                reports.saveSample(next)
                host.commit(state.copy(snapshot = next, error = null))
            } catch (e: CancellationException) { throw e }
            catch (e: Exception) { host.commit(state.copy(error = "本次安全自测未保存，请重试。")) }
            finally { host.edit { it.copy(testingKey = false) } }
        }
    }
}
