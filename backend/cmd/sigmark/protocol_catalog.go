package main

// 上报协议：**白名单**——哪些 group/key 存在，每个键认哪些值。这是「协议里允许
// 什么」的唯一出处，也是每次加采集字段时唯一要动的地方（另一处是 Android 投影层）；
// 单独成文件是因为变化节奏不同：校验规则几乎不动，白名单每周都动，而挪白名单时
// 必须一眼看出「哪个键属于哪一组、从哪个字段集开始出现」。
// 三张键表：parameterKeys（schema >= 1）、diagnosticKeys（schema >= 3 的诊断键）、
// versionedParameters（按字段集引入，带 since）；后者不能并进前两张表，因为字段集
// 只增不改，since 决定旧 App 的上报能不能过校验。

import (
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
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

// 值白名单：键合法之后值还得落在这个键认得的词表里。validAcceptanceValue 是入口，
// 下面这些正则与枚举是它的零件——它们回答「这个键允许哪些值」，不是「形状对不对」。

var decoderName = regexp.MustCompile(`^[a-zA-Z0-9._+\-]{1,128}$`)
var decodeDuration = regexp.MustCompile(`^[0-9]{1,9} ms$`)
var kernelMachine = regexp.MustCompile(`^[a-z0-9_+-]{1,32}$`)
var glesVersion = regexp.MustCompile(`^[1-9]\.[0-9]$`)
var compactInt = regexp.MustCompile(`^(0|[1-9][0-9]{0,6})$`)
var verityMode = regexp.MustCompile(`^[a-z0-9_.-]{1,32}$`)

func orderedObservation(value string, codes ...string) bool {
	if value == "none" {
		return true
	}
	for _, item := range strings.Split(value, " / ") {
		index := -1
		for i, code := range codes {
			if item == code {
				index = i
				break
			}
		}
		if index < 0 {
			return false
		}
		codes = codes[index+1:]
	}
	return true
}

// Fixed partition order for system.partitionBuildDates. Partitions whose property
// is missing may be skipped, but the surviving names keep this relative order.
var partitionDateOrder = []string{"system", "vendor", "product", "odm", "system_ext", "bootimage"}

var partitionDateSegment = regexp.MustCompile(`^([a-z_]+) ([0-9]{4}-[0-9]{2}-[0-9]{2})$`)

func partitionDatesText(value string) bool {
	rows := strings.Split(value, " · ")
	if len(rows) > len(partitionDateOrder) {
		return false
	}
	seen := -1
	for _, row := range rows {
		parts := partitionDateSegment.FindStringSubmatch(row)
		if parts == nil {
			return false
		}
		index := -1
		for i, name := range partitionDateOrder {
			if name == parts[1] {
				index = i
				break
			}
		}
		// Strictly increasing: fixed order and no repeated partition.
		if index <= seen {
			return false
		}
		seen = index
		if _, err := time.Parse("2006-01-02", parts[2]); err != nil {
			return false
		}
	}
	return true
}

// Field set 25: `channel:value` segments in a fixed order, conflict rows last.
var overlayEvidencePayload = regexp.MustCompile(`^[a-z0-9_,]+$`)

var overlayEvidenceConflict = regexp.MustCompile(
	`^conflict:(rro|idmap|vendor_dir|product_dir|system_ext_dir|odm_dir|sku|soc):[a-z0-9_,]+!=(rro|idmap|vendor_dir|product_dir|system_ext_dir|odm_dir|sku|soc):[a-z0-9_,]+$`)

// Channel order is fixed by the collector, so a reordered string is a contract break.
var overlayEvidenceChannels = []string{"rro", "idmap", "vendor_dir", "product_dir", "system_ext_dir", "odm_dir", "sku", "soc"}

func overlayEvidenceText(value string) bool {
	if utf8.RuneCountInString(value) > overlayEvidenceMaxLen {
		return false
	}
	seen, conflict := -1, false
	for _, row := range strings.Split(value, " / ") {
		if overlayEvidenceConflict.MatchString(row) {
			conflict = true
			continue
		}
		if conflict {
			return false
		}
		channel, payload, ok := strings.Cut(row, ":")
		if !ok || !overlayEvidencePayload.MatchString(payload) {
			return false
		}
		index := -1
		for i, name := range overlayEvidenceChannels {
			if name == channel {
				index = i
				break
			}
		}
		if index <= seen {
			return false
		}
		seen = index
	}
	return seen >= 0 || conflict
}

func validAcceptanceValue(group, key, value string) bool {
	switch group + "." + key {
	case "battery.present":
		return oneOf(value, "yes", "no")
	case "battery.cycleCount":
		n, err := strconv.Atoi(value)
		return err == nil && n >= 0 && n <= 99999 && strconv.Itoa(n) == value
	case "cellular.dataSubscriptionService":
		return oneOf(value, "有服务", "无服务", "仅紧急呼叫", "无线电关闭")
	case "cpu.sysCpuPossible", "cpu.sysCpuOnline":
		return validCPUList(value)
	case "battery.sysBatteryTemp":
		n, err := strconv.Atoi(value)
		return err == nil && n >= -500 && n <= 1200 && strconv.Itoa(n) == value
	case "environment.hookSignals":
		return orderedObservation(value, "frida", "gadget", "xposed", "substrate", "riru", "zygisk", "lspatch", "memfd_exec")
	case "environment.tracerPid":
		return compactIntRange(value, 0, 4_194_304)
	case "environment.rootMountHints":
		return orderedObservation(value, "overlay_system", "overlay_vendor", "overlay_product", "tmpfs_sbin", "magisk_path",
			"bind_proc_cpuinfo", "bind_sys_module", "bind_sys_dmi")
	case "environment.rootManagerVisible":
		return orderedObservation(value, "magisk", "kernelsu", "supersu", "superuser", "kingroot")
	case "environment.userProfile":
		return oneOf(value, "owner", "secondary", "managed")
	case "environment.drmSecurityLevel":
		return oneOf(value, "L1", "L2", "L3")
	case "environment.verityMode":
		return verityMode.MatchString(value)
	case "environment.buildDebuggable":
		return oneOf(value, "开启", "关闭")
	case "environment.overlayEvidence":
		return overlayEvidenceText(value)
	case "system.initialSdk":
		return compactIntRange(value, 1, 99)
	case "system.bootCount":
		return compactIntRange(value, 0, 1_000_000)
	case "system.mediaPerformanceClass":
		return compactIntRange(value, 0, 99)
	case "system.partitionBuildDates":
		return partitionDatesText(value)
	case "system.selinuxEvidence":
		return oneOf(value, "exact", "inferred_mac", "inferred_disabled")
	case "cpu.coresConfigured":
		return compactIntRange(value, 1, 1024)
	case "environment.capturePlan":
		return oneOf(value, "full", "standard", "rom", "network", "usb", "gnss")
	case "environment.capturePhoneAccess":
		return oneOf(value, "granted", "not_granted")
	case "environment.captureLocationAccess":
		return oneOf(value, "precise", "approximate", "not_granted")
	case "environment.captureLocationSwitch":
		return oneOf(value, "enabled", "disabled")
	case "media.avcFixture":
		return value == "sigmark-avc/1"
	case "media.avcFirstFrame":
		return oneOf(value, "pass", "fail")
	case "media.avcStage":
		return oneOf(value, "source", "configure", "decode", "done")
	case "media.avcDecoder":
		return decoderName.MatchString(value)
	case "media.avcElapsed":
		return decodeDuration.MatchString(value)
	case "network.checkStartTransport", "network.checkEndTransport":
		return oneOf(value, "wifi", "cellular", "ethernet", "vpn", "none", "other")
	case "network.checkStartValidated", "network.checkEndValidated":
		return oneOf(value, "yes", "no")
	case "network.checkElapsed":
		if !decodeDuration.MatchString(value) {
			return false
		}
		n, err := strconv.Atoi(strings.TrimSuffix(value, " ms"))
		return err == nil && n <= 600_000
	case "cpu.processBitness":
		return oneOf(value, "32", "64")
	case "cpu.kernelMachine":
		return kernelMachine.MatchString(value) && value != "unknown" && value != "null"
	case "system.interfaceCapabilities":
		return orderedObservation(value, "nfc", "gnss", "usb_host", "usb_accessory")
	case "runtime.externalInputTypes":
		return orderedObservation(value, "keyboard", "pointer", "gamepad")
	case "system.gnssHardwareYear":
		return compactIntRange(value, 1980, 2100)
	case "system.gnssCapabilities":
		return orderedObservation(value, "measurements", "navigation_message", "antenna_info")
	case "system.gnssProvider", "system.gnssAntennaSupport":
		return oneOf(value, "yes", "no")
	case "system.gnssModelReported":
		return value == "yes"
	case "system.gnssCheckStatus", "system.gnssCheckMeasurements":
		return oneOf(value, "observed", "not_seen")
	case "system.gnssCheckPrerequisite":
		return oneOf(value, "ready", "permission_required", "location_disabled", "location_unknown", "provider_missing")
	case "system.gnssCheckElapsed":
		return decodeDuration.MatchString(value)
	case "runtime.declaredInput":
		return orderedObservation(value, "touchscreen", "multitouch", "multitouch_distinct", "jazzhand", "gamepad")
	case "sensors.reportingModes":
		parts := strings.Split(value, "/")
		if len(parts) != 5 {
			return false
		}
		for _, v := range parts {
			if !compactIntRange(v, 0, 9999) {
				return false
			}
		}
		return true
	case "sensors.fifoCount":
		return compactIntRange(value, 0, 9999)
	case "sensors.directChannelTypes":
		return orderedObservation(value, "memory_file", "hardware_buffer")
	case "media.cameraModes":
		return orderedObservation(value, "raw", "depth", "logical_multi_camera", "high_speed_video")
	case "runtime.glesProbeResult":
		return oneOf(value, "pass", "fail", "not_completed")
	case "runtime.glesProbeStage":
		return oneOf(value, "done", "display", "config", "context", "surface", "readback", "timeout", "busy", "interrupted", "driver_error")
	case "runtime.glesProbeVersion":
		return glesVersion.MatchString(value)
	case "network.checkStartAt", "network.checkEndAt", "media.avcStartAt", "media.avcEndAt", "runtime.glesStartAt", "runtime.glesEndAt", "runtime.usbStartAt", "runtime.usbEndAt", "system.gnssCheckStartAt", "system.gnssCheckEndAt":
		n, err := strconv.ParseInt(value, 10, 64)
		return err == nil && strconv.FormatInt(n, 10) == value && n >= 946684800000 && n < 4102444800000
	case "runtime.usbStartCount", "runtime.usbEndCount":
		return compactIntRange(value, 0, 1024)
	case "runtime.usbOutcome":
		return oneOf(value, "increase", "decrease", "no_change", "incomplete")
	case "runtime.usbElapsed":
		if !decodeDuration.MatchString(value) {
			return false
		}
		n, err := strconv.Atoi(strings.TrimSuffix(value, " ms"))
		return err == nil && n <= 120000
	case "system.boardPlatform", "system.bootHardware":
		return platformCode.MatchString(value)
	case "system.hardwareSku":
		return skuCode.MatchString(value)
	case "system.propertyModel":
		return productModelCode.MatchString(value) && usableIdentity(value) != ""
	case "system.propertyDevice":
		return productDeviceCode.MatchString(value) && usableIdentity(value) != ""
	}
	return true
}
