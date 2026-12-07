package main

import (
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"strconv"
	"strings"
	"time"

	"unicode"
	"unicode/utf8"
)

type Metric struct {
	Key    string `json:"key"`
	Status string `json:"status"`
	Reason string `json:"reason,omitempty"`
}

type Parameter struct {
	Group  string  `json:"group"`
	Key    string  `json:"key"`
	Label  string  `json:"label"`
	Value  *string `json:"value"`
	Source string  `json:"source"`
	Status string  `json:"status"`
	Reason string  `json:"reason,omitempty"`
	Errno  *int    `json:"errno,omitempty"`
	Note   string  `json:"note,omitempty"`
}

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

func textValid(s string, max int) bool {
	return utf8.RuneCountInString(s) <= max && strings.IndexFunc(s, unicode.IsControl) < 0
}

func stateValid(status, reason string) bool {
	return oneOf(status, "AVAILABLE", "UNAVAILABLE", "RESTRICTED", "ERROR") && (reason == "" ||
		(status == "RESTRICTED" && oneOf(reason, "PERMISSION_REQUIRED", "LOCATION_DISABLED", "ACCESS_DENIED")) ||
		(status == "UNAVAILABLE" && oneOf(reason, "NOT_REPORTED", "NODE_MISSING", "INVALID_VALUE", "OPTIONAL_UNSET",
			"INTERFACE_UNSUPPORTED", "MODEM_NOT_REPORTED", "NO_REGISTERED_LTE")) ||
		(status == "ERROR" && reason == "READ_FAILED"))
}

func (p Parameter) valid(schema, fieldSet int) bool {
	allowed := oneOf(p.Key, parameterKeys[p.Group]...) || (schema >= 3 && oneOf(p.Key, diagnosticKeys[p.Group]...))
	if !allowed && schema >= 4 {
		allowed = fieldSet >= 7 && p.Group == "system" && partitionField.MatchString(p.Key)
		for _, item := range versionedParameters {
			if p.Group == item.group && p.Key == item.key && fieldSet >= item.since {
				allowed = true
				break
			}
		}
	}
	if !allowed || !stateValid(p.Status, p.Reason) ||
		strings.TrimSpace(p.Label) == "" || !textValid(p.Label, 64) ||
		strings.TrimSpace(p.Source) == "" || !textValid(p.Source, 160) || !textValid(p.Note, 280) {
		return false
	}
	sys, sysField := sysfsFields[p.Group+"."+p.Key]
	if sysField && !sys.allows(p.Source) {
		return false
	}
	appProperty := p.Group == "system" && oneOf(p.Key, "propertyModel", "propertyDevice")
	if appProperty {
		expected := "getprop ro.product.model"
		if p.Key == "propertyDevice" {
			expected = "getprop ro.product.device"
		}
		if p.Source != expected {
			return false
		}
	}
	if p.Errno != nil && (!(sysField || appProperty || (p.Group == "system" && oneOf(p.Key, "selinux", "selinuxPolicy")) ||
		(p.Group == "cpu" && oneOf(p.Key, "cpuInfo", "features", "cpu0MaxFrequency", "kernelFull", "kernelMachine", "pageSize")) ||
		(p.Group == "memory" && p.Key == "swap") || (schema >= 3 && p.Group == "environment" && p.Key == "selinuxDomain") ||
		// capBnd is a /proc read, so it is deliberately NOT a sysfsFields registration: naming
		// /proc/self/status a sysfs node would publish APP_SYSFS in the field dictionary and be
		// a lie about the channel. But a /proc read is still a file read, and SafeReader's
		// errnoResult is the only producer of an errno — so without this clause a denied
		// /proc/self/status would make the whole report malformed and lose the capture. That is
		// the field set 27 incident in a new place, so the permission is granted by name here
		// and the row is allowed to say "asked and refused" instead of silently going absent.
		(fieldSet >= 29 && p.Group == "environment" && p.Key == "capBnd")) ||
		p.Status == "AVAILABLE" || *p.Errno < 1 || *p.Errno > 4095) {
		return false
	}
	if p.Status == "AVAILABLE" {
		// AVAILABLE 必须带值。这一条必须在下面所有按 key 判长度/形状的分支**之前**：
		// 那些分支直接解引用 p.Value，而「status 说读到了、value 却是 null」是完全合法
		// 的 JSON（`{"status":"AVAILABLE","value":null}`）。少了这一句，一份这样的参数
		// 会让服务端 panic、整次提交变成 500——不是判错，是判不了。
		//
		// 形状不合法就该被 400 拒掉，并且要在**协议层**拒：让它在 valid() 里返回 false，
		// 日志会写明是哪一条（firstInvalid），而不是留下一个 500 和一堆栈。
		if p.Value == nil {
			return false
		}
		if p.Value != nil && p.Group == "environment" && p.Key == "capturePlan" && *p.Value == "usb" && fieldSet < 13 {
			return false
		}
		if p.Value != nil && p.Group == "environment" && p.Key == "capturePlan" && *p.Value == "gnss" && fieldSet < 14 {
			return false
		}
		if p.Group == "environment" && p.Key == "capturePlan" && p.Value != nil && *p.Value == "full" && fieldSet < 20 {
			return false
		}
		if p.Group == "environment" && p.Key == "attestationChain" {
			// 严格 base64（标准字母表、无空白）。不接受十六进制、不接受 URL-safe：
			// 两种编码同时允许，等于让「同一份链」在库里有两种写法，比对时永远对不上。
			if len(*p.Value) > attestationChainMaxLen {
				return false
			}
			return attestationChainB64.MatchString(*p.Value)
		}
		if p.Group == "environment" && p.Key == "attestationChallenge" {
			// 挑战值是几十字节的随机数，用它自己的长度上限，不要跟着链放宽。
			return len(*p.Value) <= attestationChallengeMaxLen && attestationChainB64.MatchString(*p.Value)
		}
		if p.Group == "environment" && p.Key == "kernelProvenance" {
			// 结构校验，不是长度校验。这条值的形状是 "一组探针用 ; 连接"，
			// 每一组 9 个字段用 | 连接。允许任意字符串等于让「一个写坏的数字」
			// 在库里变成一条看似通过的证据——而半份身份证据比没有更糟。
			return len(*p.Value) <= kernelProvenanceMaxLen && kernelProvenanceWire.MatchString(*p.Value)
		}
		if p.Group == "environment" && p.Key == "fileIntegrity" {
			// 形状：path|dev|ino|statsize|readbytes|refdev，六段十六进制。
			return len(*p.Value) <= fileIntegrityMaxLen && fileIntegrityWire.MatchString(*p.Value)
		}
		if p.Group == "environment" && p.Key == "selinuxVendorEvidence" {
			// 形状：tier=t1;files=N;bytes=N;token=N;...  只认固定词表的 token。
			// 允许任意 key 等于让客户端上传任意文本，而这条值的全部意义就是
			// 「客户端只报计数」——不钉死，它就成了第二个备注字段。
			return len(*p.Value) <= selinuxVendorMaxLen && selinuxVendorWireValid(*p.Value)
		}
		if p.Group == "system" && p.Key == "romArtifactSha256" {
			// 只认 64 位小写十六进制。大小写混用会让「同一份产物」在两份报告里是两种写法，
			// 绑定的意义就没了；而放任任意字符串等于允许把一句备注当哈希。
			return romArtifactPattern.MatchString(*p.Value)
		}
		if p.Value != nil && p.Group == "system" && p.Key == "gnssHardwareYear" && fieldSet >= 14 {
			// A signed SDK int, including zero and semantically unusual values, remains raw evidence.
			n, err := strconv.ParseInt(*p.Value, 10, 32)
			return err == nil && strconv.FormatInt(n, 10) == *p.Value
		}
		return p.Value != nil && strings.TrimSpace(*p.Value) != "" && textValid(*p.Value, 512) &&
			validAcceptanceValue(p.Group, p.Key, *p.Value)
	}
	return p.Value == nil
}

const (
	// 一条 3 证书链 base64 后约 6 KB；留一倍余量给 OEM 的更长的链。
	attestationChainMaxLen = 12288
	// 挑战值是 16–64 字节随机数的 base64，上限给到 512 足够。
	attestationChallengeMaxLen = 512
)

// 标准 base64，允许尾部 = 补齐。不接受换行/空白：报告里出现换行会让下游解码器行为分化。
var attestationChainB64 = regexp.MustCompile(`^[A-Za-z0-9+/]+={0,2}$`)

// 内核通道文件身份：1–8 组探针，每组 path + 7 个十六进制数。
//
// 为什么在协议层就把形状钉死：这条值的用途是「证明这不是内核给的」，
// 形状松一点，一份写坏的证据就能进库，然后在判定阶段被当成「解析不了」——
// 于是「红方投影」和「我们自己的序列化 bug」在库里永远分不开。
var kernelProvenanceWire = regexp.MustCompile(
	`^[^|;\x00-\x1f]{1,64}(\|[0-9a-f]{1,16}){7}` +
		`(;[^|;\x00-\x1f]{1,64}(\|[0-9a-f]{1,16}){7}){0,7}$`)

// SELinux 策略厂商指纹：tier=t1;files=N;bytes=N;token=N;...
//
// 为什么把 token 名字钉成白名单：这条值的意义是「客户端只报计数」。
// 形状松一点，它就退化成第二个备注字段——而备注字段是不能当证据用的。
var selinuxVendorWire = regexp.MustCompile(
	`^tier=[a-z0-9]{1,8};files=[0-9]{1,4};bytes=[0-9]{1,9}` +
		`(;(exynos|slsi|gs101|tensor|qti|adreno|msm|kalama|mtk|mt6|kirin|mali)=[0-9]{1,6}){0,12}$`)

// 文件长度交叉校验：1–8 组探针，每组 path + 5 个十六进制数。
//
// 上限 96 而不是 64：`/vendor/etc/selinux/vendor_hwservice_contexts` 就有 46 字符，
// 而某些 OEM 的路径更长；卡太紧会让合法的探针进不来，那比放开一点贵得多。
//
// 路径必须以 `/` 开头：相对路径意味着「相对于进程 cwd」，
// 而 cwd 在两次采集之间可以不同——那样的证据无法在库里比对。
//
// 两段式：`sizes=...` 是长度交叉校验，`#domain=...` 是 inode 域校验。
// `#` 不与两段内部的 `|` / `;` 冲突，也不会出现在绝对路径里。
// 老格式（只有裸探针串）仍然接受——今晚已经采到的几份报告就是那个形状，
// 判据升级不该让它们变成 unparseable。
var fileIntegrityWire = regexp.MustCompile(
	`^(sizes=)?/[^|;#\x00-\x1f]{0,95}(\|[0-9a-f]{1,16}){5}` +
		`(;/[^|;#\x00-\x1f]{0,95}(\|[0-9a-f]{1,16}){5}){0,7}` +
		`(#domain=[0-9a-f]{1,16}\|[0-9a-f]{1,16}\|` +
		`(/[^|;,#\x00-\x1f]{0,95}:[0-9a-f]{1,16})?` +
		`(,/[^|;,#\x00-\x1f]{0,95}:[0-9a-f]{1,16}){0,7})?$`)

var decoderName = regexp.MustCompile(`^[a-zA-Z0-9._+\-]{1,128}$`)
var decodeDuration = regexp.MustCompile(`^[0-9]{1,9} ms$`)
var kernelMachine = regexp.MustCompile(`^[a-z0-9_+-]{1,32}$`)
var glesVersion = regexp.MustCompile(`^[1-9]\.[0-9]$`)
var compactInt = regexp.MustCompile(`^(0|[1-9][0-9]{0,6})$`)
var verityMode = regexp.MustCompile(`^[a-z0-9_.-]{1,32}$`)

func compactIntRange(value string, min, max int) bool {
	if !compactInt.MatchString(value) {
		return false
	}
	n, err := strconv.Atoi(value)
	return err == nil && n >= min && n <= max
}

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

// overlayEvidenceMaxLen 是这条证据串的**两侧共同**上限。
//
// App 侧 `SecurityProbes.kt` 的 `overlayEvidenceMaxChars` 也在 200 处截断，两侧必须相等
// （docs/LIMIT-PAIRS.md）。它在这里不只是校验：判定链靠它判断「这串是不是被截断了」——
// 证据串按固定顺序拼、`conflict:` 行在最后，一旦超过上限，**最先被截掉的正是冲突行**。
// 那意味着「镜像内部路径互相矛盾」这条证据会无声消失，而报告看上去一切正常。
//
// 所以这个数字一旦被改动，`overlayEvidenceTruncated` 的判定阈值要跟着动，否则会给
// 一条完整的 240 字符串错发「可能被截断」的缺口。钉住它的是
// TestOverlayEvidenceLimitMatchesTheTruncationCheck。
const overlayEvidenceMaxLen = 200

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

type Coverage struct {
	Group       string `json:"group"`
	Available   int    `json:"available"`
	Restricted  int    `json:"restricted"`
	Unavailable int    `json:"unavailable"`
	Errors      int    `json:"errors"`
}

func (row Coverage) counts() [4]int {
	return [4]int{row.Available, row.Restricted, row.Unavailable, row.Errors}
}

func validCoverage(rows []Coverage, fields []Parameter) bool {
	if len(rows) == 0 || len(rows) > 12 {
		return false
	}
	available := make(map[string][4]int, len(rows))
	total := 0
	for _, row := range rows {
		if _, exists := available[row.Group]; exists || (parameterKeys[row.Group] == nil && diagnosticKeys[row.Group] == nil) {
			return false
		}
		sum := 0
		for _, count := range row.counts() {
			if count < 0 || count > 1024 {
				return false
			}
			sum += count
		}
		if sum == 0 {
			return false
		}
		total += sum
		available[row.Group] = row.counts()
	}
	if total > 2048 {
		return false
	}
	statusIndex := map[string]int{"AVAILABLE": 0, "RESTRICTED": 1, "UNAVAILABLE": 2, "ERROR": 3}
	for _, field := range fields {
		status, exists := statusIndex[field.Status]
		counts := available[field.Group]
		if !exists || counts[status] == 0 {
			return false
		}
		counts[status]--
		available[field.Group] = counts
	}
	return true
}

type Report struct {
	SchemaVersion    int         `json:"schemaVersion"`
	RequestID        string      `json:"requestId"`
	CapturedAt       int64       `json:"capturedAtEpochMs"`
	Model            string      `json:"model"`
	AndroidAPI       int         `json:"androidApi"`
	AppVersion       string      `json:"appVersion"`
	CollectorVersion string      `json:"collectorVersion,omitempty"`
	FieldSetVersion  int         `json:"fieldSetVersion,omitempty"`
	Network          string      `json:"network"`
	WifiBand         string      `json:"wifiBand"`
	Radio            string      `json:"radio"`
	Metrics          []Metric    `json:"metrics"`
	Feedback         string      `json:"feedback,omitempty"`
	Parameters       []Parameter `json:"parameters,omitempty"`
	// ChallengeBinding 记录证明链里那个挑战值的来源，服务端在 submit 时写入，客户端不上传。
	// server-issued = 链里的 challenge 是服务端这次下发的，能证明「链和这次采集绑在一起」；
	// self-issued   = 链里的 challenge 是 App 自己生成的，只能证明「链里有这么一段数」，绑不住本次采集。
	// 两种情况下 evidenceTier 都可能是 ATTESTED，不写出来读者就会把后者误读成前者。
	ChallengeBinding string     `json:"challengeBinding,omitempty"`
	Coverage         []Coverage `json:"coverage,omitempty"`
}

var (
	batchPattern      = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)
	requestPattern    = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	modelPattern      = regexp.MustCompile(`^[\p{L}\p{N} ._+()-]{1,40}$`)
	versionPattern    = regexp.MustCompile(`^[0-9]{1,3}\.[0-9]{1,3}\.[0-9]{1,3}$`)
	platformCode      = regexp.MustCompile(`^[a-z0-9_.-]{1,32}$`)
	skuCode           = regexp.MustCompile(`^[A-Za-z0-9._-]{1,32}$`)
	productModelCode  = regexp.MustCompile(`^[\p{L}\p{N} ._+()-]{1,91}$`)
	productDeviceCode = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)
)

func oneOf(s string, options ...string) bool {
	for _, o := range options {
		if s == o {
			return true
		}
	}
	return false
}

func decodeStrict(r io.Reader, dst any) error {
	d := json.NewDecoder(r)
	d.DisallowUnknownFields()
	if err := d.Decode(dst); err != nil {
		return err
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return errors.New("trailing data")
	}
	return nil
}

// maxFieldsFor is the wire field ceiling for one field set: the fixed allowlist for that set
// plus up to 24 dynamic partition rows.
//
// It lives in its own function, rather than inline in valid(), so a test can read the number
// the server will actually enforce. The ceiling is a hand-maintained constant and the fixed
// key count is derived from three tables; the only thing that ever keeps the two in step is an
// assertion that compares them, and such an assertion needs a way to ask. That is this.
func maxFieldsFor(fieldSet int) int {
	if fieldSet >= 34 {
		return 270 // 246 fixed keys and up to 24 dynamic partition rows.
	}
	if fieldSet >= 33 {
		return 269 // 245 fixed keys and up to 24 dynamic partition rows.
	}
	if fieldSet >= 32 {
		return 268 // 244 fixed keys and up to 24 dynamic partition rows.
	}
	if fieldSet >= 31 {
		return 267 // 243 fixed keys and up to 24 dynamic partition rows.
	}
	if fieldSet >= 30 {
		return 265 // 241 fixed keys and up to 24 dynamic partition rows.
	}
	if fieldSet >= 29 {
		return 264 // 240 fixed keys and up to 24 dynamic partition rows.
	}
	if fieldSet >= 28 {
		return 263 // 239 fixed keys and up to 24 dynamic partition rows.
	}
	if fieldSet >= 27 {
		return 262 // 238 fixed keys and up to 24 dynamic partition rows.
	}
	if fieldSet >= 26 {
		return 260 // 236 fixed keys and up to 24 dynamic partition rows.
	}
	if fieldSet >= 25 {
		return 259 // 235 fixed keys and up to 24 dynamic partition rows.
	}
	if fieldSet >= 24 {
		return 258 // 234 fixed keys and up to 24 dynamic partition rows.
	}
	if fieldSet >= 23 {
		return 256 // 232 fixed keys and up to 24 dynamic partition rows.
	}
	if fieldSet >= 22 {
		return 255 // 231 fixed keys and up to 24 dynamic partition rows.
	}
	if fieldSet >= 21 {
		return 250 // 226 fixed keys and up to 24 dynamic partition rows.
	}
	if fieldSet >= 20 {
		return 248 // 224 fixed keys and up to 24 dynamic partition rows.
	}
	if fieldSet >= 19 {
		return 246 // 222 fixed keys and up to 24 dynamic partition rows.
	}
	if fieldSet >= 18 {
		return 243 // 219 fixed keys and up to 24 dynamic partition rows.
	}
	if fieldSet >= 17 {
		return 242 // 218 fixed keys and up to 24 dynamic partition rows.
	}
	if fieldSet >= 16 {
		return 231
	}
	if fieldSet >= 15 {
		return 228 // 204 fixed keys and up to 24 dynamic partition rows.
	}
	if fieldSet >= 13 {
		return 224
	}
	if fieldSet >= 12 {
		return 208 // Covers the static allowlist plus up to 24 partition rows.
	}
	return 192
}

// partitionFieldCeiling is how many dynamic partition rows the ceiling reserves room for.
const partitionFieldCeiling = 24

func (p Report) valid() bool {
	maxFields := maxFieldsFor(p.FieldSetVersion)
	if (p.SchemaVersion < 1 || p.SchemaVersion > 4) || !requestPattern.MatchString(p.RequestID) || p.AndroidAPI < 0 || p.AndroidAPI > 999 ||
		!modelPattern.MatchString(p.Model) || !versionPattern.MatchString(p.AppVersion) ||
		p.CapturedAt < 946684800000 || p.CapturedAt >= 4102444800000 ||
		!oneOf(p.Network, "wifi", "cellular", "ethernet", "vpn", "none", "other", "unknown") ||
		!oneOf(p.WifiBand, "2.4", "4.9", "5", "6", "60", "unknown") ||
		!oneOf(p.Radio, "lte", "nr", "iwlan", "other", "unknown") ||
		!textValid(p.Feedback, 300) || len(p.Metrics) == 0 || len(p.Metrics) > 6 ||
		(p.SchemaVersion == 1 && len(p.Parameters) != 0) ||
		(p.SchemaVersion == 2 && (len(p.Parameters) == 0 || len(p.Parameters) > 96)) ||
		(p.SchemaVersion >= 3 && (len(p.Parameters) == 0 || len(p.Parameters) > maxFields || (p.FieldSetVersion < 7 && len(p.Parameters) > 160))) ||
		(p.SchemaVersion < 3 && p.Coverage != nil) ||
		(p.SchemaVersion < 4 && (p.CollectorVersion != "" || p.FieldSetVersion != 0)) ||
		(p.SchemaVersion == 4 && (!versionPattern.MatchString(p.CollectorVersion) || p.FieldSetVersion < 2 || p.FieldSetVersion > latestFieldSet)) {
		return false
	}
	seen := map[string]bool{}
	for _, m := range p.Metrics {
		if seen[m.Key] || !oneOf(m.Key, "system.selinux", "cpu.kernelFull", "network.wifiFrequency", "network.internetValidation", "cellular.dataRat", "cellular.cellDiagnostics") {
			return false
		}
		seen[m.Key] = true
		if !stateValid(m.Status, m.Reason) {
			return false
		}
	}
	partitions := 0
	for _, field := range p.Parameters {
		if field.Group == "system" && partitionField.MatchString(field.Key) {
			partitions++
			if partitions > 24 {
				return false
			}
		}
		key := field.Group + "/" + field.Key
		if seen[key] || !field.valid(p.SchemaVersion, p.FieldSetVersion) {
			return false
		}
		seen[key] = true
	}
	return (p.FieldSetVersion < 13 || validTimedExperiment(p.Parameters)) && (p.SchemaVersion < 3 || validCoverage(p.Coverage, p.Parameters))
}

func matchesExperimentPlan(actual, required string) bool {
	return actual == required || (actual == "full" && required == "rom")
}

func validTimedExperiment(fields []Parameter) bool {
	archive := map[string]Parameter{}
	for _, f := range fields {
		archive[f.Group+"."+f.Key] = f
	}
	val := func(k string) string {
		p := archive[k]
		if p.Status == "AVAILABLE" && p.Value != nil {
			return *p.Value
		}
		return ""
	}
	plan := val("environment.capturePlan")
	for _, key := range []string{"gnssCheckPrerequisite", "gnssCheckStatus", "gnssCheckMeasurements", "gnssCheckStartAt", "gnssCheckEndAt", "gnssCheckElapsed"} {
		if _, found := archive["system."+key]; found != (plan == "gnss") {
			return false
		}
	}
	if plan == "gnss" {
		pre := val("system.gnssCheckPrerequisite")
		if pre == "" || (pre != "ready" && (val("system.gnssCheckStatus") != "" || val("system.gnssCheckMeasurements") != "")) ||
			val("system.gnssCheckElapsed") == "" {
			return false
		}
	}
	for _, v := range []struct{ key, plan string }{
		{"network.checkStartAt", "network"}, {"network.checkEndAt", "network"}, {"media.avcStartAt", "rom"}, {"media.avcEndAt", "rom"},
		{"runtime.glesStartAt", "rom"}, {"runtime.glesEndAt", "rom"},
	} {
		if _, found := archive[v.key]; found && !matchesExperimentPlan(plan, v.plan) {
			return false
		}
	}
	for _, key := range []string{"usbStartAt", "usbEndAt", "usbStartCount", "usbEndCount", "usbOutcome", "usbElapsed"} {
		if _, found := archive["runtime."+key]; found != (plan == "usb") {
			return false
		}
	}
	if plan != "usb" {
		return true
	}
	want := "incomplete"
	left, right := val("runtime.usbStartCount"), val("runtime.usbEndCount")
	if left != "" && right != "" && val("runtime.usbElapsed") != "" {
		a, _ := strconv.Atoi(left)
		b, _ := strconv.Atoi(right)
		switch {
		case b > a:
			want = "increase"
		case b < a:
			want = "decrease"
		default:
			want = "no_change"
		}
	}
	return val("runtime.usbOutcome") == want
}
