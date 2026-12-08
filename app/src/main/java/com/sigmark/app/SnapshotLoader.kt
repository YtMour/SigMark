package com.sigmark.app

// 快照加载与采集执行：refresh() 与 collectAll() 两条入口的全部流程。
// 拆出来的理由：这两条流程共 110 行，且共享同一套「刷状态 → IO 采集 → 保存 → 收尾」骨架；
// 留在 MainViewModel 里时，状态持有与流程控制相互穿插，改一行进度文案要读完整段。
// 公开签名（refresh / collectAll）原样搬到 MainViewModel 上，这里只被它转调。

import com.sigmark.app.collector.CapturePlan
import com.sigmark.app.collector.DeviceRepository
import com.sigmark.app.collector.GnssCheck
import com.sigmark.app.collector.RouteCheck
import com.sigmark.app.collector.UsbCheck
import com.sigmark.app.collector.captureLocalExperiments
import com.sigmark.app.collector.gnssEvidence
import com.sigmark.app.collector.probeGraphics
import com.sigmark.app.collector.probeMediaDecode
import com.sigmark.app.collector.routeEvidence
import com.sigmark.app.collector.usbEvidence
import com.sigmark.app.model.DeviceSnapshot
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

internal class SnapshotLoader(
    private val host: ViewModelHost,
    private val repository: DeviceRepository,
    private val reports: ReportLoader,
) {
    /**
     * 主动刷新：只采集，不做密钥自测与本地实验。
     *
     * `refreshRadio=true` 时会把这次快照落进本机报告库并记成当前报告；
     * 否则把「当前报告」清空——因为新采出来的快照还没有对应的库记录。
     */
    fun refresh(refreshRadio: Boolean = false, decorate: (DeviceSnapshot) -> DeviceSnapshot = { it }) {
        if (host.busy()) return
        host.scope.launch {
            host.edit { it.copy(refreshing = true, error = null) }
            try {
                val snapshot = withContext(Dispatchers.IO) { repository.collect(refreshRadio) }
                val complete = decorate(snapshot)
                if (refreshRadio) reports.saveSample(complete) else reports.clearCurrent()
                host.commit(MainUiState(snapshot = complete))
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                host.edit {
                    it.copy(refreshing = false,
                        error = "采集失败：${e.javaClass.simpleName}")
                }
            }
        }
    }

    /**
     * 整体获取：采集 → 可选密钥自测 → 本地实验 → 证据落段 → 保存报告，五个阶段依次推进。
     *
     * 阶段号直接写进 `MainUiState.fullStage`，界面靠它显示「正在做什么」；
     * 每个阶段前都先 commit 一次进度，而不是等结果回来再一起刷——
     * 用户要看到的是「在动」，不是最后那一下。
     */
    internal fun collectAll(decorate: (DeviceSnapshot) -> DeviceSnapshot, plan: CapturePlan = CapturePlan.FULL, route: RouteCheck? = null, usb: UsbCheck? = null, gnss: GnssCheck? = null) {
        if (plan == CapturePlan.GNSS && gnss == null) return
        if (host.busy()) return
        val startedAt = System.currentTimeMillis()
        host.edit {
            it.copy(
                refreshing = true, fullStage = 1, error = null,
                progress = "准备中", captureStartedAt = startedAt,
            )
        }
        host.scope.launch {
            try {
                val fresh = withContext(Dispatchers.IO) {
                    repository.collect(refreshRadio = true) { done, total, title ->
                        // 从 IO 线程写 StateFlow 是安全的（它是线程安全的）。
                        // 这里只更新文案，不碰其它字段：采集中途改 snapshot 会让界面闪。
                        host.edit {
                            it.copy(
                                fullStage = 1,
                                progress = captureProgressText(done, total, title),
                            )
                        }
                    }
                }
                val tested = if (plan.runsKeyCheck) {
                    host.edit { it.copy(fullStage = 2, progress = "正在自测签名密钥") }
                    reports.withKey(fresh)
                } else fresh
                val result = captureLocalExperiments(tested, plan,
                    decode = {
                        host.edit { it.copy(fullStage = 3, progress = "正在测视频解码") }
                        withContext(Dispatchers.IO) { probeMediaDecode(host.app) }
                    },
                    graphics = {
                        host.edit { it.copy(fullStage = 4, progress = "正在测图形栈") }
                        withContext(Dispatchers.IO) { probeGraphics() }
                    })
                val complete = decorate(when {
                    gnss != null -> gnssEvidence(result,gnss)
                    usb != null -> usbEvidence(result,usb)
                    route != null -> routeEvidence(result,route)
                    else -> result
                })
                host.edit { it.copy(fullStage = 5, progress = "正在保存报告") }
                val saveError = try {
                    reports.saveSample(complete)
                    null
                } catch (e: CancellationException) {
                    throw e
                } catch (e: Exception) {
                    if (plan != CapturePlan.FULL) throw e
                    reports.clearCurrent()
                    "安全检查已完成，本机报告保存失败。可在首页导出当前采样。"
                }
                host.commit(MainUiState(snapshot = complete, error = saveError,
                    captureSecurityReady = plan == CapturePlan.FULL))
            } catch (e: CancellationException) { throw e }
            catch (e: Exception) {
                host.edit {
                    it.copy(refreshing = false, fullStage = 0,
                        error = "本次整体获取未完成，未上传：" + e.javaClass.simpleName)
                }
            }
        }
    }
}
