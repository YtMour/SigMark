package com.sigmark.app

// 屏幕状态：MainUiState + 采集进度的文案折算 + 稿件订阅的引用类型。
// 拆出来的理由：状态定义是 MainViewModel 与 ui/ 之间唯一的契约，
// 把它和「谁来改状态」的实现放在一个文件里，会让改状态机的人不断穿过数据类。

import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import com.sigmark.app.model.DeviceSnapshot

/**
 * captureProgressText 把「第几个采集组」折成给人看的一句话。
 *
 * **1-based**：`done` 是已完成数，界面要说「第 1/12 组」而不是「第 0/12 组」。
 * 这个 off-by-one 很容易写错，而错了之后界面会一直显示「第 0/12 组」——
 * 看起来像还没开始，正好与这次修复要解决的「以为卡死」同一个方向。
 *
 * `coerceAtMost(total)`：若将来采集组数变化而回调顺序有偏差，
 * 宁可显示 12/12，也不要显示 13/12。
 */
internal fun captureProgressText(done: Int, total: Int, title: String): String {
    val current = (done + 1).coerceAtMost(total)
    return "第 $current/$total 组：$title"
}

data class MainUiState(
    val snapshot: DeviceSnapshot? = null,
    val refreshing: Boolean = false,
    val testingKey: Boolean = false,
    val error: String? = null,
    val fullStage: Int = 0,
    // progress 是**采集组级**的进度文案（「第 8/12 组：环境」），只在 fullStage=1 时有值。
    //
    // 加它的理由：fullStage 只有 5 档，而整次采集里最慢的是 12 个采集组的循环
    // （275 项、约半分钟），全程停在「阶段 1」不动。用户无法区分「在干活」和「卡死」。
    // 阶段粒度与耗时分布不匹配，进度条就成了摆设。
    val progress: String? = null,
    // captureStartedAt 让界面能显示「已用 N 秒」——时间在走，是「没卡死」最直接的证据。
    // 用墙钟而不是单调钟：这里只用来显示给人看，不做时间差判断。
    val captureStartedAt: Long = 0,
    val saving: Boolean = false,
    val captureSecurityReady: Boolean = false,
)

/**
 * 稿件与报告库的订阅面：一个可变状态流 + 它的只读视图。
 *
 * 加载器、上传器、报告库三种协作对象都要写这份状态，而 ViewModel 只该暴露只读的。
 * 用一个内部类型握住「谁可以写」，比把 `MutableStateFlow` 的可见性放宽到 internal 更清楚。
 */
internal class DraftSubscriptions<T>(initial: T) {
    private val mutable = MutableStateFlow(initial)
    val state: StateFlow<T> = mutable.asStateFlow()

    /** 当前值；上传器与加载器读到的是同一份，不另存快照。 */
    val current: T get() = mutable.value

    fun update(block: (T) -> T) { mutable.value = block(mutable.value) }
    fun set(value: T) { mutable.value = value }
}

/**
 * 协作对象要能做的事，只开放 ViewModel 本来就有的那几样。
 *
 * 拆成接口而不是直接把 `MainViewModel` 传进去：协作对象之间不该出现「A 拿 B 的整体再乱调」，
 * 也避免在 Kotlin 里出现「内部类引用外部类的重载解析」那种绕。
 */
internal interface ViewModelHost {
    val app: android.app.Application
    val scope: CoroutineScope

    /** 有任何一件事在跑（采集 / 自测 / 保存 / 上传），重入一律拒绝。 */
    fun busy(): Boolean

    /** 把新的界面状态整体换上，并返回它——给「先记一份 state 再往下走」的流程用。 */
    fun commit(state: MainUiState)

    fun edit(next: (MainUiState) -> MainUiState)

    /** 读一份当前状态（给「先拷贝快照再改」的自测流程用）。 */
    fun stateForTest(): MainUiState
}