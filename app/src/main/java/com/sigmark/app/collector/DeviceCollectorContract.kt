package com.sigmark.app.collector

// 采集通道契约：一个采集域一个接口，DeviceCollector 只做组合。
// 拆出来的理由：原来 522 行的 interface 把所有采集通道的契约塞在一起，
// 想看一眼「网络采集器要实现什么」得先滚过 11 个别的域。
// 组合之后外部用法不变（DeviceRepository 仍然只认 DeviceCollector），
// 每个域的实现类也只需要实现自己那一张契约。

import android.content.Context
import com.sigmark.app.model.DeviceSection

/**
 * 采集通道的统一契约。
 *
 * 这里只组合，不声明成员：所有人的调用点（`List<DeviceCollector>`、`collector.key/title/collect()`）
 * 都不该因为拆文件而变。真正的成员在下面按采集域分开的那几个接口里。
 */
interface DeviceCollector :
    SystemCollectorContract,
    CpuCollectorContract,
    MemoryCollectorContract,
    DisplayCollectorContract,
    BatteryCollectorContract,
    SensorsCollectorContract,
    NetworkCollectorContract,
    CellularCollectorContract,
    RuntimeCollectorContract,
    MediaCollectorContract,
    EnvironmentCollectorContract,
    AppCollectorContract

// 以下每个接口就是原来的三个成员（key / title / collect），一个字没改。
// 之所以复制 12 份而不是抽一个公共父接口：抽象成员写在父接口里，
// 实现类就只能在父接口里写默认值，「哪个域给它什么标题」又会回到一个集中位置。

/** 系统与固件（Build.*、系统特性声明、SELinux、ROM 线索）。 */
interface SystemCollectorContract {
    val key: String
    val title: String
    fun collect(context: Context): DeviceSection
}

/** 内核与 CPU（uname、ABI、/proc/cpuinfo、cpufreq）。 */
interface CpuCollectorContract {
    val key: String
    val title: String
    fun collect(context: Context): DeviceSection
}

/** 内存与存储（ActivityManager、/proc/meminfo、StatFs、存储卷）。 */
interface MemoryCollectorContract {
    val key: String
    val title: String
    fun collect(context: Context): DeviceSection
}

/** 屏幕与显示（分辨率、密度、刷新率、HDR）。 */
interface DisplayCollectorContract {
    val key: String
    val title: String
    fun collect(context: Context): DeviceSection
}

/** 电池（广播、BatteryManager 属性、sysfs 温度）。 */
interface BatteryCollectorContract {
    val key: String
    val title: String
    fun collect(context: Context): DeviceSection
}

/** 传感器（getSensorList 与逐条描述）。 */
interface SensorsCollectorContract {
    val key: String
    val title: String
    fun collect(context: Context): DeviceSection
}

/** 网络（传输方式、Wi-Fi、链路与路由）。 */
interface NetworkCollectorContract {
    val key: String
    val title: String
    fun collect(context: Context): DeviceSection
}

/** 蜂窝（制式、小区无线参数；需要位置/电话权限）。 */
interface CellularCollectorContract {
    val key: String
    val title: String
    fun collect(context: Context): DeviceSection
}

/** 运行时（VM、计时、输入能力、图形栈探针）。 */
interface RuntimeCollectorContract {
    val key: String
    val title: String
    fun collect(context: Context): DeviceSection
}

/** 媒体（编解码、摄像头能力）。 */
interface MediaCollectorContract {
    val key: String
    val title: String
    fun collect(context: Context): DeviceSection
}

/** 环境与安全（时区、安全配置、受管配置）。 */
interface EnvironmentCollectorContract {
    val key: String
    val title: String
    fun collect(context: Context): DeviceSection
}

/** App 自身（版本、安装来源、签名、权限声明）。 */
interface AppCollectorContract {
    val key: String
    val title: String
    fun collect(context: Context): DeviceSection
}
