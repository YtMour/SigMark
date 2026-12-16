package main

// 上报协议：**白名单**——哪些 group/key 存在，每个键认哪些值。这是「协议里允许
// 什么」的唯一出处，也是每次加采集字段时唯一要动的地方（另一处是 Android 投影层）；
// 单独成文件是因为变化节奏不同：校验规则几乎不动，白名单每周都动，而挪白名单时
// 必须一眼看出「哪个键属于哪一组、从哪个字段集开始出现」。
// 三张键表：parameterKeys（schema >= 1）、diagnosticKeys（schema >= 3 的诊断键）、
// versionedParameters（按字段集引入，带 since）；后者不能并进前两张表，因为字段集
// 只增不改，since 决定旧 App 的上报能不能过校验。
//
// ## 为什么拆成两个文件
//
// 原来一个函数（validAcceptanceValue）就占 145 行，里面同时装着两件事：「这个键认
// 哪些字面值」（一张表能说完）和「这个值长什么样才算合法」（有序、区间、时长、日期
// 顺序这些过程）。两者的风险等级完全不同：加一个枚举值是每周的常规维护，挪一条区间
// 边界等于改协议语义；写在同一个 switch 里时它们看起来一样重，于是「加一个词条」也得
// 读懂 145 行才能确定自己没碰坏规则。
// 所以按数据/规则切：本文件放三张键表 + **值词表**（枚举、有序码、数字区间、时长上限、
// 形状正则），protocol_catalog_values.go 放判定实现（入口分发 + 复合校验器）。
// 切的时候**一个字符串都没改**：词表里的每个字面值都原样搬过来，因为改一个值就等于
// 悄悄放宽或收紧协议，而编译、vet、既有单测一条都不会红。证明方式是 A/B 对拍
// （旧实现抄成 legacy，全键 × 全词表值逐组比对），不靠肉眼。

import (
	"regexp"
)

var parameterKeys = map[string][]string{
	"system":  {"release", "api", "patch", "type", "manufacturer", "brand", "model", "buildId", "romHint", "uptime", "selinux", "selinuxPolicy", "selinuxBootHint", "selinuxBuildHint", "socModel", "socManufacturer", "declaredCapabilities"},
	"cpu":     {"kernel", "kernelFull", "abis", "hardware", "cores", "pageSize", "cpuInfo", "features", "cpu0MaxFrequency"},
	"memory":  {"totalRam", "availableRam", "lowMemory", "lowMemoryThreshold", "swap", "internalTotal", "internalAvailable", "sharedState"},
	"display": {"resolution", "densityDpi", "density", "fontScale", "refresh", "modes", "hdr", "sizeEstimate"},
	"battery": {"level", "status", "plugged", "temperature", "voltage", "health", "current", "powerSaver", "thermalStatus"},
	"sensors": {"count"},
	"network": {"transport", "internetValidation", "metered", "captivePortal", "bandwidthEstimate", "wifiDetails", "wifiFrequency", "wifiBandChannel", "wifiRssi", "wifiLinkSpeed", "wifiStandard", "wifiSecurity", "linkDetails", "defaultRouteFamilies", "privateDnsActive", "linkMtu"},
	"cellular": {"support", "subscription", "dataState", "mobileDataToggle", "roaming", "dataRat", "modemSignalLevel", "cellDiagnostics",
		"cellLTEBands", "cellLTEBandRange", "cellLTEBandwidth", "cellLTESignal", "cellNRBands", "cellNRSignal"},
}

var diagnosticKeys = map[string][]string{
	"system":      {"display", "incremental", "buildTime", "board", "sku", "baseOs", "tags", "device", "product", "bootloader"},
	"cpu":         {"arch", "abi32", "abi64"},
	"memory":      {"ramUseEstimate", "volumeSummary", "systemSpace", "appCacheSpace"},
	"display":     {"wideGamut", "visibleDisplays", "windowSize", "systemBarInsets", "cutoutInsets"},
	"battery":     {"capacityPercent", "chargeCounter", "energyCounter", "currentAverage"},
	"runtime":     {"featureCount", "openGlEs", "virtualMachine", "heapMax", "heapAllocated", "heapFree", "standbyBucket", "backgroundRestricted"},
	"media":       {"cameraCount", "bluetoothCapabilities", "audioCapabilities", "audioSampleRate", "audioBuffer", "codecs"},
	"environment": {"selinuxDomain", "buildSignals", "systemDebuggable", "verifiedBoot", "vbmetaState", "flashLock"},
	"app":         {"version", "appDebuggable", "debuggerConnected"},
}

type versionedParameter struct {
	group string
	key   string
	since int
}

var versionedParameters = []versionedParameter{
	{"cellular", "carrierBandwidths", 3},
	{"cellular", "simState", 4},
	{"network", "visibleTransports", 4}, {"network", "wifiRouteRole", 4},
	{"cellular", "defaultDataSlot", 5}, {"cellular", "slotService", 5},
	{"environment", "keyguardSecure", 6}, {"environment", "storageEncryption", 6},
	{"system", "partitionCount", 7}, {"system", "webViewProvider", 7}, {"system", "webViewVersion", 7}, {"system", "webViewCode", 7},
	{"system", "systemSpl", 7}, {"system", "vendorSpl", 7}, {"environment", "keyProtection", 7},
	{"app", "package", 7}, {"app", "channel", 7}, {"app", "certSha256", 7},
	{"runtime", "vulkanVersion", 8}, {"media", "cameraCapabilitySummary", 8}, {"sensors", "typeWakeupSummary", 8},
	{"environment", "capturePlan", 9}, {"environment", "capturePhoneAccess", 9},
	{"environment", "captureLocationAccess", 9}, {"environment", "captureLocationSwitch", 9},
	{"media", "avcFixture", 9}, {"media", "avcFirstFrame", 9}, {"media", "avcStage", 9},
	{"media", "avcDecoder", 9}, {"media", "avcElapsed", 9},
	{"network", "checkStartTransport", 10}, {"network", "checkEndTransport", 10},
	{"network", "checkStartValidated", 10}, {"network", "checkEndValidated", 10}, {"network", "checkElapsed", 10},
	{"cpu", "processBitness", 11}, {"cpu", "kernelMachine", 11},
	{"system", "interfaceCapabilities", 11}, {"runtime", "externalInputTypes", 11},
	{"system", "gnssHardwareYear", 12}, {"system", "gnssCapabilities", 12}, {"runtime", "declaredInput", 12},
	{"system", "gnssProvider", 14}, {"system", "gnssModelReported", 14}, {"system", "gnssAntennaSupport", 14},
	{"system", "gnssCheckPrerequisite", 14}, {"system", "gnssCheckStatus", 14}, {"system", "gnssCheckMeasurements", 14},
	{"system", "gnssCheckStartAt", 14}, {"system", "gnssCheckEndAt", 14}, {"system", "gnssCheckElapsed", 14},
	{"cpu", "sysCpuPossible", 15}, {"cpu", "sysCpuOnline", 15}, {"battery", "sysBatteryTemp", 15},
	{"battery", "present", 16}, {"battery", "cycleCount", 16}, {"cellular", "dataSubscriptionService", 16},
	{"system", "initialSdk", 18}, {"system", "bootCount", 20}, {"system", "mediaPerformanceClass", 20},
	{"system", "boardPlatform", 19}, {"system", "bootHardware", 19}, {"system", "hardwareSku", 19},
	{"system", "propertyModel", 21}, {"system", "propertyDevice", 21},
	{"cpu", "cpuParts", 22}, {"memory", "physicalRam", 22}, {"memory", "kernelMemTotal", 22},
	{"runtime", "glesRenderer", 22}, {"runtime", "glesVendor", 22},
	{"environment", "overlayDeviceCodename", 23},
	{"cpu", "cpuCapacity", 24}, {"memory", "cmaTotal", 24},
	{"environment", "overlayEvidence", 25},
	{"system", "bootQemu", 26},
	{"system", "dmiIdentity", 27}, {"system", "virtualModules", 27},
	// Field set 28: the kernel's own OPP table, one block per cluster. Not a property, so
	// a setprop-level disguise cannot reach it — forging it means editing the kernel device
	// tree or intercepting sysfs. Compared against socProfiles, never decisive.
	{"cpu", "cpufreqTable", 28},
	// Field set 29: the capability bounding set this process was given, read out of
	// /proc/self/status. Collected and archived as a recorded fact, never scored: an app
	// process is forked by zygote with its bounding set cleared, so the value is
	// 0000000000000000 on a Pixel 6 and on LDPlayer alike, and a threshold over a constant
	// can only report "normal". See the comment at the end of behaviorAxis in score.go.
	{"environment", "capBnd", 29},
	// Field set 30: the SHA-256 of the ROM artifact under test, declared by whoever built it.
	// The app cannot read a ROM zip, so this row is never an observation: source must name the
	// declarer, and a value here is a *claim* that a conclusion can be bound to — not proof.
	{"system", "romArtifactSha256", 30},
	// Field set 31：把硬件证明链搬上传输层。这是 TEE 从「设备自述」变成「可验证据」的唯一路径。
	//
	// 为什么是两条而不是一条：只传链时，验证器没有挑战值可比对，结论最好也只是
	// 「链是真的，但不知道属不属于这次采集」（Unbound）——那正是「从别的机器抄一条链」
	// 的形状。所以链与挑战值必须成对出现，缺一条就只能记未绑定，不能记已验。
	//
	// 为什么链要单独放宽长度上限：一条 3 证书链 base64 后约 4–6 KB，而通用字段上限是
	// 512 个字符。这不是「为了塞大字段」的妥协：链本来就是这段协议里唯一一段**二进制证据**，
	// 用 512 卡它只会让这条通道永远通不了。
	{"environment", "attestationChain", 31},
	{"environment", "attestationChallenge", 31},
	// 字段集 32：内核伪文件的**身份**，而不只是内容。
	//
	// 为什么必须单独一条：字段集 31 之前，蓝方把 /proc/cpuinfo、cpu_capacity、/proc/meminfo
	// 当成「红方碰不到的内核层」。这个判断在 2026-12-03 被推翻——自定义 ROM 在 bionic
	// 的 open() 处按 uid 拦截，就能让应用进程读到编造的内容，而 adb shell 读到真值。
	// 内容从此可编，只有「这个文件到底是谁」还留在 libc 之外的 lstat/fstat 语义里。
	//
	// 因此这条值记的不是读数，是读数背后那几个文件的对象身份：dev、ino、size、blocks、
	// 以及 /proc/self/fd 指向哪里。一条探针对不上，就说明内容不是内核给的。
	{"environment", "kernelProvenance", 32},
	// 字段集 33：SELinux 策略里的厂商指纹。
	//
	// 与内核身份那条互补而不是重复：内核那条问「读数是不是内核给的」，
	// 这条问「这个镜像属于哪个厂商」。它值得做的理由是**防护成本在对方那边**——
	// 策略文件里的类型名同时存在于 precompiled_sepolicy 与内核的 selinuxfs 里，
	// 改一处就加载失败、init 起不来；改 context 文本则破坏「路径 → 类型」映射。
	//
	// 只传命中的 token 计数与实读字节数，不传策略本体：600 KB 的 .cil 会让报告爆掉，
	// 而且整份策略既无法审计也没人读。
	{"environment", "selinuxVendorEvidence", 33},
	// 字段集 34：文件长度与路径一致性。
	//
	// 判据极便宜：一次 stat + 一次读。它抓的是「libc 换了 open() 返回的字节、
	// 忘了改 stat 报的 st_size」这个特定失误——实测在对方修复前 100% 命中、修复后归零。
	// 所以它不是永久判据，而是那个失误的探测器；这句话要留在协议层，
	// 否则将来有人看到它长期沉默会以为坏了。
	{"environment", "fileIntegrity", 34},
	// 字段集 35：传感器**器件**指纹，而不只是数量。
	//
	// 为什么这条能成立而相机那条不能：评估文档（docs/SENSOR-CAMERA-FINGERPRINT.md）
	// 实测改机层把 App 侧相机通道整路接管（ym/42、ym/43），而传感器清单逐条与 shell
	// 一致、器件 vendor（STMicro/MEMSIC/AMS/InvenSense）原样保留——防护成本在对方那边：
	// 要抹掉它得伪造整个 SensorService 的器件描述，等于重写 HAL。
	//
	// 一行一个器件：type|vendor|version|range|resolution|power|minDelay，
	// 按 type 升序、" · " 分隔。聚合而不是 37 个键：白名单一次升级，
	// 判定层要的是 vendor 多重集，不是单条。
	{"sensors", "fingerprint", 35},
	{"environment", "hookSignals", 17}, {"environment", "tracerPid", 17}, {"environment", "rootMountHints", 17},
	{"environment", "rootManagerVisible", 17}, {"environment", "userProfile", 17}, {"environment", "drmSecurityLevel", 17},
	{"environment", "verityMode", 17}, {"environment", "buildDebuggable", 17},
	{"system", "partitionBuildDates", 17}, {"system", "selinuxEvidence", 17}, {"cpu", "coresConfigured", 17},
	{"sensors", "reportingModes", 12}, {"sensors", "fifoCount", 12}, {"sensors", "directChannelTypes", 12},
	{"media", "cameraModes", 12}, {"runtime", "glesProbeResult", 12}, {"runtime", "glesProbeStage", 12}, {"runtime", "glesProbeVersion", 12},
	{"network", "checkStartAt", 13}, {"network", "checkEndAt", 13}, {"media", "avcStartAt", 13}, {"media", "avcEndAt", 13},
	{"runtime", "glesStartAt", 13}, {"runtime", "glesEndAt", 13},
	{"runtime", "usbStartAt", 13}, {"runtime", "usbEndAt", 13}, {"runtime", "usbStartCount", 13}, {"runtime", "usbEndCount", 13},
	{"runtime", "usbOutcome", 13}, {"runtime", "usbElapsed", 13},
}

var partitionField = regexp.MustCompile(`^partition_[a-z0-9_]{1,32}$`)

// ---------------------------------------------------------------------------
// 值词表：这个键认哪些字面值。这一半回答「集合/区间是什么」，答案就是一张表——
// 加一个词条是加一行、删一个词条是删一行，diff 里一眼看得见；而「这个值长什么样」
// （有序、规范数字、时长、日期顺序、结构）留在 protocol_catalog_values.go 的规则里。
// 表的键一律写**完整** `group.key`：分发本来就是按完整键做的，换成短键会逼每个
// 调用点自己拼 group，拼错的那一次就是静默放宽——这类错没有编译期信号。
// ---------------------------------------------------------------------------

// acceptedValues：封闭枚举。**元素顺序没有意义，集合本身才有**。
var acceptedValues = map[string][]string{
	"battery.present": {"yes", "no"}, "cellular.dataSubscriptionService": {"有服务", "无服务", "仅紧急呼叫", "无线电关闭"},
	"environment.userProfile": {"owner", "secondary", "managed"}, "environment.drmSecurityLevel": {"L1", "L2", "L3"},
	"environment.buildDebuggable": {"开启", "关闭"}, "environment.capturePlan": {"full", "standard", "rom", "network", "usb", "gnss"},
	"environment.capturePhoneAccess": {"granted", "not_granted"}, "environment.captureLocationAccess": {"precise", "approximate", "not_granted"},
	"environment.captureLocationSwitch": {"enabled", "disabled"}, "media.avcFixture": {"sigmark-avc/1"},
	"media.avcFirstFrame": {"pass", "fail"}, "media.avcStage": {"source", "configure", "decode", "done"},
	"network.checkStartTransport": {"wifi", "cellular", "ethernet", "vpn", "none", "other"},
	"network.checkEndTransport":   {"wifi", "cellular", "ethernet", "vpn", "none", "other"},
	"network.checkStartValidated": {"yes", "no"}, "network.checkEndValidated": {"yes", "no"},
	"cpu.processBitness": {"32", "64"}, "system.selinuxEvidence": {"exact", "inferred_mac", "inferred_disabled"},
	"system.gnssProvider": {"yes", "no"}, "system.gnssAntennaSupport": {"yes", "no"}, "system.gnssModelReported": {"yes"},
	"system.gnssCheckStatus": {"observed", "not_seen"}, "system.gnssCheckMeasurements": {"observed", "not_seen"},
	"system.gnssCheckPrerequisite": {"ready", "permission_required", "location_disabled", "location_unknown", "provider_missing"},
	"runtime.glesProbeResult":      {"pass", "fail", "not_completed"},
	"runtime.glesProbeStage":       {"done", "display", "config", "context", "surface", "readback", "timeout", "busy", "interrupted", "driver_error"},
	"runtime.usbOutcome":           {"increase", "decrease", "no_change", "incomplete"},
}

// orderedCodes：**有序证据**的代码序列。值可以是 "none"、单个码，或按这个顺序用
// " / " 连起来的子序列；顺序由采集端固定，重排一个就是契约破坏。
var orderedCodes = map[string][]string{
	"environment.hookSignals":        {"frida", "gadget", "xposed", "substrate", "riru", "zygisk", "lspatch", "memfd_exec"},
	"environment.rootMountHints":     {"overlay_system", "overlay_vendor", "overlay_product", "tmpfs_sbin", "magisk_path", "bind_proc_cpuinfo", "bind_sys_module", "bind_sys_dmi"},
	"environment.rootManagerVisible": {"magisk", "kernelsu", "supersu", "superuser", "kingroot"},
	"system.interfaceCapabilities":   {"nfc", "gnss", "usb_host", "usb_accessory"},
	"system.gnssCapabilities":        {"measurements", "navigation_message", "antenna_info"},
	"runtime.externalInputTypes":     {"keyboard", "pointer", "gamepad"},
	"runtime.declaredInput":          {"touchscreen", "multitouch", "multitouch_distinct", "jazzhand", "gamepad"},
	"sensors.directChannelTypes":     {"memory_file", "hardware_buffer"},
	"media.cameraModes":              {"raw", "depth", "logical_multi_camera", "high_speed_video"},
}

// intBounds：紧凑无符号整数（不许前导零、正负号、小数点），上下界都是闭区间。
// 词表编码 compactInt 已经决定「0 开头就是非法」，所以这里只写区间。
var intBounds = map[string][2]int{
	"environment.tracerPid": {0, 4_194_304}, "system.initialSdk": {1, 99},
	"system.bootCount": {0, 1_000_000}, "system.mediaPerformanceClass": {0, 99},
	"system.gnssHardwareYear": {1980, 2100}, "cpu.coresConfigured": {1, 1024},
	"battery.cycleCount": {0, 99_999}, "sensors.fifoCount": {0, 9999},
	"runtime.usbStartCount": {0, 1024}, "runtime.usbEndCount": {0, 1024},
}

// canonicalBounds：允许负号的有符号整数，但必须是**规范写法**（解析再格式化要逐字节
// 相等，于是 "+5"、"007"、"-0" 全非法）。时间戳那一组共用同一窗口：2000-01-01 起、
// 2100-01-01 止（上界按闭区间写成 4102444800000-1）。
var canonicalBounds = map[string][2]int64{
	"battery.sysBatteryTemp": {-500, 1200},
	"network.checkStartAt":   {946684800000, 4102444799999}, "network.checkEndAt": {946684800000, 4102444799999},
	"media.avcStartAt": {946684800000, 4102444799999}, "media.avcEndAt": {946684800000, 4102444799999},
	"runtime.glesStartAt": {946684800000, 4102444799999}, "runtime.glesEndAt": {946684800000, 4102444799999},
	"runtime.usbStartAt": {946684800000, 4102444799999}, "runtime.usbEndAt": {946684800000, 4102444799999},
	"system.gnssCheckStartAt": {946684800000, 4102444799999}, "system.gnssCheckEndAt": {946684800000, 4102444799999},
}

// durationNoCap：只校验「数字 + 空格 + ms」的形状，不设时长上限（探针可能长时间等
// 不到回调，但那个数字仍然只是它自己的读数）。
const durationNoCap = -1

// durationBounds：耗时上限（毫秒）。上限不是审美：它对应采集端自己的超时，比超时还
// 大的读数说明这一行不是这次探测写出来的。
var durationBounds = map[string]int{
	"media.avcElapsed": durationNoCap, "system.gnssCheckElapsed": durationNoCap,
	"network.checkElapsed": 600_000, "runtime.usbElapsed": 120_000,
}

// patternValues：形状正则本身就是全部判据的键。
var patternValues = map[string]*regexp.Regexp{
	"environment.verityMode": verityMode, "media.avcDecoder": decoderName,
	"runtime.glesProbeVersion": glesVersion, "system.hardwareSku": skuCode,
	"system.boardPlatform": platformCode, "system.bootHardware": platformCode,
}

// 下面这些正则是值词表的零件：只被本文件或 protocol_catalog_values.go 引用，
// 改一条就等于改一条判定，所以紧贴词表放，而不是散在各处。
var decoderName = regexp.MustCompile(`^[a-zA-Z0-9._+\-]{1,128}$`)
var decodeDuration = regexp.MustCompile(`^[0-9]{1,9} ms$`)
var kernelMachine = regexp.MustCompile(`^[a-z0-9_+-]{1,32}$`)
var glesVersion = regexp.MustCompile(`^[1-9]\.[0-9]$`)
var compactInt = regexp.MustCompile(`^(0|[1-9][0-9]{0,6})$`)
var verityMode = regexp.MustCompile(`^[a-z0-9_.-]{1,32}$`)
