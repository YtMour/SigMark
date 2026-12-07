# 版本记录 · Release notes

本页是 [README](../README.md) 的历史版本条目存档。README 只保留当前能力与版本状态，逐版变更留在这里。

- 当前版本状态以 [交接页](HANDOFF.md) 与 `app/build.gradle.kts` 为准；本页较新的条目
  （1.21.x）写在字段集 25 时代，其中「字段集 25 / 235 键 / 259 上限」等数字已被后续字段集取代，
  现行数字见 [README 的版本状态表](../README.md#版本状态)。
- 条目按时间倒序，原文照抄，未做改写。

## 版本条目

**1.21.2** · 收口上一轮三项遗留，并修掉一个真实缺陷。① **仪器测试**：新增 `SafeReaderInstrumentedTest.kt`，22 条断言全 PASS。② **浏览器 QA**：接入 Playwright（用系统 Chrome，不下载自带 Chromium），`npm run qa` 对着真实部署跑通两个脚本。③ **SKU per-UID 跨机型**：用未改装的 MI 8 反证——`ro.boot.hardware.sku` 在这台机器上根本不存在（两个 UID 都读空），`model`／`device` 两 UID 一致，说明 per-UID 改写是**改机层行为而非 Android 行为**。④ **真实缺陷**：`SafeReader.listNames` 原来把「无权限」和「不存在」都报成 `UNAVAILABLE/NOT_REPORTED`，等于把「读不到」当成「没有」；改为先 `Os.stat` 再列举，被拒目录现在正确报 `RESTRICTED/ACCESS_DENIED errno=13`。⑤ **新增 SoC 登记 `sdm845`**（Snapdragon 845），画像规则升到 `sigmark-profile/8`；其 capacities 与 cmaMiB 故意留空（内核 4.9 不暴露 `cpu_capacity`，`CmaTotal` 是设备树值不是 SoC 常量）。APK 12 006 913 字节，SHA-256 `85ec158f…`。[设备验证记录](DEVICE-VALIDATION.md) · [overlay 多路径抽取](OVERLAY-ROBUSTNESS.md)

**1.21.0** · 新增 `environment.overlayEvidence`：把 overlay 设备代号的**多路径抽取结果**收进单条字段，形如 `rro:oriole / vendor_dir:oriole / product_dir:oriole / sku:g9s9b,gb7n6,gr1yh / soc:gs101`。抽取按「本进程实际加载的 maps → idmap 转义名 → 四个分区 overlay 目录」三级冗余，多级冲突时以 maps 为准并写 `conflict:` 段。实测还推翻了一个假设：`ro.boot.hardware.sku` 在改装机上与 `device`／`model` 一样被按 UID 改写（shell 读 `GR1YH`，App 进程内读 `23078PND5G`），所以 `sku:` 只作旁证、不参与代号判定，与候选都不匹配时退回并列形态。字段集 25，词典 `sigmark-lan-fields/16`（235 键），`maxFields` 分档 `>=25 → 259`。Pixel 6 真机上传报告 `7c786f17…`，归档 207 项。[overlay 多路径抽取](OVERLAY-ROBUSTNESS.md) · [字段集 24](FRAMEWORK-DIAGNOSTICS.md#字段集-24内核算力权重与预留连续内存)

**1.20.0** · 新增两个「内核口径」通道：`cpu.cpuCapacity`（`/sys/devices/system/cpu/cpu{N}/cpu_capacity`，内核按实际核心类型写入的算力权重，按核心顺序去重，形如 `160/498/1024`）与 `memory.cmaTotal`（`/proc/meminfo` 的 `CmaTotal`，内核启动时预留的连续内存池，`652 MiB`）。判定改用「登记表反查」：实测值命中**另一个已登记 SoC** 的 profile 判冲突，命中声明 SoC 自己的登记值判一致，声明 SoC 未登记或实测值不在表内判未确认、不猜。后台资产画像升到 `sigmark-profile/7`，`hardware_declaration_conflict` 证据行 8 → 10 条。字段集 24，词典 `sigmark-lan-fields/15`（234 键）。Pixel 6 实测两条通道均与声明 `mt6985` 冲突，真机上传报告 `c0f517f1…`。[字段集 24](FRAMEWORK-DIAGNOSTICS.md#字段集-24内核算力权重与预留连续内存) · 伪装面与盲区（本地文档，不进版本库）

**1.19.0** · 新增第四条不依赖声明链的通道：`/proc/self/maps` 里 framework RRO overlay 文件名携带的镜像产品代号。改机层改写属性和 `Build`，但不会重建构建时生成的 overlay 文件，因此同一台 Pixel 6 上属性报 `corot`、overlay 报 `oriole`。本机判断新增「镜像 overlay 代号核对」行，后台 `sigmark-profile/6` 把 `system.device` 与 `environment.overlayDeviceCodename` 作为第四条独立通道并入 `hardware_declaration_conflict`，8 条证据全部为真实归档读数。字段集 23，词典 `sigmark-lan-fields/14`（232 键）。伪装面与盲区（本地文档，不进版本库） · [字段集 22](FRAMEWORK-DIAGNOSTICS.md#字段集-22第二观察通道实测硬件)

**1.18.0** · 新增第二观察通道：`/proc/cpuinfo` 全分块 CPU 微架构签名、`/proc/meminfo` 与 `sysconf` 的内存口径、EGL 报告的 GPU 驱动字符串。同义核对全一致时仍可能不一致的是这些通道；Pixel 6 改写机上实测暴露内存与 CPU 两处冲突，GPU 一致。字段集 22，SoC 不在登记表内记未确认，不判定真伪。[字段集 22](FRAMEWORK-DIAGNOSTICS.md#字段集-22第二观察通道实测硬件)

**1.17.0** · App 内逐对比较型号、设备代号和适用的硬件 SKU 的同义读数，共两至三对。主板与平台、硬件与启动硬件是不同声明，不再计为身份冲突。后台直接从归档复算，新字段集 21 保留来源与状态。[检查口径](SECURITY-EVIDENCE.md#app-身份声明核对)

**1.16.0** · 上传确认页精简为采样、目的地、传输提示和设备关联。备注和实际发送的参数可按需展开。密钥自测增加本机加解密检验。

**1.15.0** · 后台新增保存跨来源身份对照的功能。手机首页保留采集、上传和安全结论，验收实验和原始读数移入工具菜单及诊断详情。

**1.14.0** · 点击「整体获取」后，首页自动显示本次安全检查结果和检查依据。后台打开已上传的 App 报告即执行检查，ADB 与 JSON 导入位于「辅助对照」。

**1.13.0** · 手机「指纹安全」展示并保存六项 App 身份声明。后台「指纹安全 → 本地身份对照」可以直接打开 App 和 ADB 的 JSON，确认同机后显示差异数。文件仅用于当前浏览器页面。[操作与验证](SECURITY-EVIDENCE.md#本地身份对照)

**1.12.0** · 「整体获取」同时执行密钥保护、AVC 首帧和 GLES 离屏回读。实验结果随采样保存，可在后台验收工作台展开查看。网络切换、USB 插拔和 GNSS 保留单独入口。[操作与验证](ACCEPTANCE-1.0.md)

**1.11.0** · 字段集 20 采集系统冷启动次数（`Settings.Global.BOOT_COUNT`）与媒体性能等级（API 31+），两者都只作世代/生命周期对照。外部观察新增 opt-in 的 `sigmark-adb-evidence/5`（`observer=ROOT`）：在 v4 字段之外给出 SELinux 策略摘要，需已 root 的测试机；面板把 App、ADB shell、root 三个来源分列，互不填充。浏览器 QA 新增身份分布页用例，报告详情对身份声明不一致的样本置顶提示。详见 [字段集 20](FRAMEWORK-DIAGNOSTICS.md#字段集-20开机次数与媒体性能等级)、[syscall 边界](SYSCALL-BOUNDARIES.md) 与 [设备验证记录](DEVICE-VALIDATION.md)。

**1.10.0** · 字段集 19 新增三条身份声明（`ro.board.platform`、`ro.boot.hardware`、`ro.boot.hardware.sku`），与 `Build.BOARD / HARDWARE / SKU` 做同一观察者内部的三对一致性检查；安全规则升到 `rom-evidence/4`，设备风险画像升到 `sigmark-profile/3`（第 9 个标签 `identity_conflict`），ADB 观察文件升到 v4 并并列比较这三项；设备风险画像新增同资产「历史身份声明」；报告详情对身份声明不一致的样本置顶提示；后台新增「身份分布」页，汇总多身份资产、跨资产同一声明与内部冲突报告。真机实测：小米序列上 App 读到 `mt6985 / mtk / 23078PND5G`，ADB shell 读到 `gs101 / oriole / GR1YH`，三对全部冲突；另一台 MI 8 两侧一致。详见 [字段集 19](FRAMEWORK-DIAGNOSTICS.md#字段集-19身份字段与内部一致性)、[设备验证记录](DEVICE-VALIDATION.md) 与 [安全证据](SECURITY-EVIDENCE.md)。

**1.9.0** · 机器码升级为三个独立分量（商品 `P2-`、硬件 `H2-`、ROM `R2-`），字段集 18 新增设备初始 API 级别；Android 8/9 的分区构建指纹改由只读属性补齐。真机实测发现同一属性在不同上下文可读到不同值：同一台设备上 App 读到小米 `23078PND5G / corot / mt6985`，ADB shell 读到 `Pixel 6 / oriole / gs101`，初始 API 级别也分别是 33 与 31。因此机器码只编码 App 归档视角，跨来源对照保留两套值。字段集 17 的 SELinux 推断、进程内安全线索与安全比对 `rom-evidence/3` 继续有效。详见 [机器码与节点](CONFIGURATION-EVIDENCE.md)、[字段集 17](FRAMEWORK-DIAGNOSTICS.md#字段集-17进程内安全线索与读取回退)、[字段集 18](FRAMEWORK-DIAGNOSTICS.md#字段集-18设备世代与分区分支) 与 [设备验证记录](DEVICE-VALIDATION.md)。

**1.8.0** · 字段集 17 新增进程内安全线索，并给固定受限项补上可推断或可回退的读取路径。SELinux 实时模式在节点被策略拒绝时给出带依据的「推断」值（`system.selinuxEvidence` 标注依据），不再只有「系统拒绝访问」；属性改为每份快照一次 `getprop`，`Build` 为空的 Bootloader、基础系统版本与存储加密状态回退只读属性，电池温度节点增加 `bms/temp` 候选。新增 Hook/注入映射线索、内核 TracerPid、系统分区挂载线索、可见的 Root 管理应用、运行用户环境、DRM 保护级别、dm-verity 与可调试声明、分区构建日期。安全比对升到 `rom-evidence/3`：按启动／ROM／运行时／保护／身份分组，区分「受限」「未归档」「变化」，不再把 SELinux 的推断值当成变化。设备风险画像升到 `sigmark-profile/2`，新增五类标签并统计历史受限份数。已在 Pixel 6 / Android 14 与 MI 8 / Android 10 的隔离包上实测：两台都得到「推断为强制模式」，首轮 `memfd_exec` 误报（ART JIT）已排除，受限项只剩 SELinux 策略节点与电池驱动温度。详见 [设备验证记录](DEVICE-VALIDATION.md)、[字段集 17](FRAMEWORK-DIAGNOSTICS.md#字段集-17进程内安全线索与读取回退) 与 [安全证据](SECURITY-EVIDENCE.md)。

**1.7.0** · 通用 Android APK 扩充电池与蜂窝采集。字段集 16 新增电池存在状态、电池循环次数和默认数据卡服务状态。Android 13 及以上读取默认数据卡服务状态仅需电话状态权限。

**1.6.0**：新增「机器码与节点证据」。商品与 ROM 分量分别计算，设备档案展示输入、缺项和同机变化；字段集 15 增加三个固定 `/sys` 读数。见 [机器码与系统节点](CONFIGURATION-EVIDENCE.md)。

**1.5.0**：手机新增「GNSS 读数核对」，报告保留 Android 原始型号年与前台回调证据；在资产档案可直接找回最近一次 GNSS 核对。字段集 14、手动上传方式不变。见 [GNSS 读数质量与复测](GNSS-QUALITY.md)。

**1.4.1**：更新页以系统安装信息核对版本，并区分「可更新／当前最新／本机更新」。验收工作台展示可比的 ROM 实验回退与恢复，保留两侧原始证据；字段集 13 不变。

**1.4.0**：设备档案支持合并影响预览和有保护的撤销；手机新增主动 USB 插拔观察，并在网络、AVC 和 GLES 实验中记录起止墙钟。验收工作台保留单调时钟间隔、同资产重复次数和导出依据。离线校准按设备统计，尚不等同于独立设备证明。

**1.3.0**：App「查看扩展采集」和报告详情「扩展采集」直接显示已记录、有值及各字段集覆盖。标准采样新增 GNSS、输入、传感器和 Camera2 七项，ROM 验收另加三项离屏图形实测证据。历史快照保持原样。见 [采集字段说明](FRAMEWORK-DIAGNOSTICS.md#字段集-12扩展硬件采集与图形实测)。
