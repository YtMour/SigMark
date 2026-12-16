package main

import "strings"

// 本文件只回答一件事：**每个字段自己怎么说自己**。
//
// 拆之前这些说明挤在 describeField 的 85 行 switch 里，和真正的计算（sysfs 覆盖、
// 清单规则、收尾推导）缠在一起；加一个字段要顺着那条长龙找 case，改坏了也没人喊。
// 现在每族一张 map[string]fieldDescription，零值表示「不改」：表只负责覆盖，默认值
// 永远由 describeField 铺。于是「表里漏了这个 key」与「表里写了空值」行为一致，
// 不会出现某行空数据把默认值悄悄抹掉。表按族分开而不是合成一张大表，是因为同族
// 共享 plan 与值种类、跨族几乎没有共同点——混成一张就只剩字母序可读了。

// fieldDescription 是纯数据：命中哪个 key 就覆盖哪几个字段，零值一律不动。
type fieldDescription struct {
	Unit      string
	ValueKind string
	Observer  string
	MinAPI    int
	Requires  []string
}

// applyDescription 把表里命中的那一行覆盖到字段上。只认命中、只写非零。
func applyDescription(f *dictionaryField, table map[string]fieldDescription, key string) {
	d, ok := table[key]
	if !ok {
		return
	}
	if d.Unit != "" {
		f.Unit = d.Unit
	}
	if d.ValueKind != "" {
		f.ValueKind = d.ValueKind
	}
	if d.Observer != "" {
		f.Observer = d.Observer
	}
	if d.MinAPI != 0 {
		f.MinAPI = d.MinAPI
	}
	if d.Requires != nil {
		f.Requires = d.Requires
	}
}

// describeNetworkFields：network 的 check* 是一组联网探测，plan 单独叫 network。
// cellular 的两个字段 API 28 起才有，且 28..32 段还要定位权限——
// 权限是「版本区间内才需要」的，所以前缀写进 require 名里而不是拆成两个字段。
func describeNetworkFields(f *dictionaryField, group, key string) {
	if group == "network" && strings.HasPrefix(key, "check") {
		f.Plan = "network"
	}
	applyDescription(f, networkFieldDescriptions, f.Key)
}

// 两个 cellular 字段的权限要求完全相同，共用一份：分开写迟早会有一份被改漏。
var cellularPhoneRequires = []string{"android.permission.READ_PHONE_STATE",
	"api_28_to_32:android.permission.ACCESS_FINE_LOCATION", "api_28_to_32:system_location_enabled"}

var networkFieldDescriptions = map[string]fieldDescription{
	"cellular.dataSubscriptionService": {MinAPI: 28, Requires: cellularPhoneRequires},
	"cellular.carrierBandwidths":       {MinAPI: 28, Requires: cellularPhoneRequires},
}

// describeRuntimeFields：媒体编解码与图形/USB 探测都是「跑一次看结果」的探针，
// 所以落在 rom / usb 两个 plan；它们的输出是阶段码与版本串，不是读数。
func describeRuntimeFields(f *dictionaryField, group, key string) {
	switch {
	case group == "media" && strings.HasPrefix(key, "avc"), group == "runtime" && strings.HasPrefix(key, "gles"):
		f.Plan = "rom"
	case group == "runtime" && strings.HasPrefix(key, "usb"):
		f.Plan = "usb"
	}
	applyDescription(f, runtimeFieldDescriptions, f.Key)
}

var runtimeFieldDescriptions = map[string]fieldDescription{
	"runtime.glesProbeVersion": {ValueKind: "version_text"},
	"runtime.vulkanVersion":    {ValueKind: "version_text"},
	"runtime.glesProbeResult":  {ValueKind: "enum_text"},
	"runtime.glesProbeStage":   {ValueKind: "enum_text"},
	"media.avcFirstFrame":      {ValueKind: "enum_text"},
	"media.avcStage":           {ValueKind: "enum_text"},
	"runtime.usbStartCount":    {ValueKind: "integer_text"},
	"runtime.usbEndCount":      {ValueKind: "integer_text"},
}

// describeSystemFields：构建身份、分区日期、SELinux 与 GNSS 探针。
// gnssCheck* 是「打开定位实测一次」，所以有独立 plan；其余是声明串或日期串。
func describeSystemFields(f *dictionaryField, key string) {
	if strings.HasPrefix(key, "gnssCheck") {
		f.Plan = "gnss"
	}
	applyDescription(f, systemFieldDescriptions, f.Key)
}

var systemFieldDescriptions = map[string]fieldDescription{
	"system.gnssHardwareYear":      {ValueKind: "integer_text"},
	"system.initialSdk":            {ValueKind: "integer_text"},
	"system.bootCount":             {ValueKind: "integer_text"},
	"system.mediaPerformanceClass": {ValueKind: "integer_text"},
	"system.patch":                 {ValueKind: "date_text"},
	"system.vendorSpl":             {ValueKind: "date_text"},
	"system.systemSpl":             {ValueKind: "date_text"},
	"system.gnssProvider":          {ValueKind: "enum_text"},
	"system.gnssAntennaSupport":    {ValueKind: "enum_text"},
	"system.gnssModelReported":     {ValueKind: "enum_text"},
	"system.gnssCheckStatus":       {ValueKind: "enum_text"},
	"system.gnssCheckMeasurements": {ValueKind: "enum_text"},
	"system.gnssCheckPrerequisite": {ValueKind: "enum_text"},
	"system.partitionBuildDates":   {Unit: "partition_date_list"},
	"system.boardPlatform":         {ValueKind: "enum_text", Unit: "platform_code"},
	"system.bootHardware":          {ValueKind: "enum_text", Unit: "platform_code"},
	"system.hardwareSku":           {ValueKind: "enum_text", Unit: "sku_code"},
	"system.propertyModel":         {ValueKind: "declaration_text", Observer: "APP_GETPROP"},
	"system.propertyDevice":        {ValueKind: "declaration_text", Observer: "APP_GETPROP"},
	"system.selinuxEvidence":       {ValueKind: "enum_text"},
	// 声明字段：值来自构建流水线，App 只是承载。观察者写成 DECLARED 而不是某个路径，
	// 是因为这一行永远不来自读取——把声明写成观察就是整套取证叙事里最便宜的一种谎。
	"system.romArtifactSha256": {ValueKind: "hex_sha256", Observer: "DECLARED"},
}

// describeHardwareFields：电池、CPU、内存、传感器。这一族没有 plan（都是本机直读），
// 差异只在值种类与单位——所以表里全是 Unit / ValueKind 两列。
func describeHardwareFields(f *dictionaryField, key string) {
	applyDescription(f, hardwareFieldDescriptions, f.Key)
}

var hardwareFieldDescriptions = map[string]fieldDescription{
	"battery.present":     {ValueKind: "enum_text"},
	"battery.cycleCount":  {ValueKind: "integer_text", MinAPI: 34},
	"cpu.processBitness":  {ValueKind: "integer_text"},
	"cpu.coresConfigured": {ValueKind: "integer_text", Unit: "count"},
	// cpuParts 的观察者写 KERNEL_TEXT 而不是某个通道名：G3 的两档词表
	// （kernel-register / kernel-text）。/proc/cpuinfo 是内核**写出来的文本**，
	// R-001 之后红方内核可以整篇改写它；「寄存器」那一档要等真的读 MIDR 的路径
	// 存在才配得上。无 MIDR 路径时一律文本档，通道 detail 里也带同一句。
	"cpu.cpuParts":    {Observer: "KERNEL_TEXT"},
	"cpu.cpuCapacity": {ValueKind: "enum_text", Unit: "capacity_profile", Observer: "APP_SYSFS"},
	// The OPP table is a sysfs read like the two CPU lists above, but it is not a CPU list:
	// each block is a cluster's frequency ladder, so it gets its own kind rather than
	// inheriting kernel_cpu_list from the sysfsFields branch.
	"cpu.cpufreqTable":  {ValueKind: "enum_text", Unit: "khz_cluster_table", Observer: "APP_SYSFS"},
	"memory.cmaTotal":   {ValueKind: "display_text", Unit: "MiB", Observer: "APP_PROC"},
	"sensors.fifoCount": {ValueKind: "integer_text"},
	// 器件指纹的观察者写 SensorManager 而不是某个文件路径：它是 HAL 器件描述的透传，
	// 不是读数——这一族里只有它与 cpuCapacity 一样「内容来自内核之下」。
	"sensors.fingerprint": {ValueKind: "sensor_fingerprint_lines", Unit: "device_lines", Observer: "APP_SENSOR_MANAGER"},
}

// describeEnvironmentFields：环境画像与捕获状态——「这次采集看到了什么」。
func describeEnvironmentFields(f *dictionaryField, key string) {
	applyDescription(f, environmentFieldDescriptions, f.Key)
}

var environmentFieldDescriptions = map[string]fieldDescription{
	"environment.capturePlan":           {ValueKind: "enum_text"},
	"environment.capturePhoneAccess":    {ValueKind: "enum_text"},
	"environment.captureLocationAccess": {ValueKind: "enum_text"},
	"environment.captureLocationSwitch": {ValueKind: "enum_text"},
	"environment.tracerPid":             {ValueKind: "integer_text", Unit: "pid"},
	"environment.hookSignals":           {ValueKind: "enum_text", Unit: "code_list"},
	"environment.rootMountHints":        {ValueKind: "enum_text", Unit: "code_list"},
	"environment.rootManagerVisible":    {ValueKind: "enum_text", Unit: "code_list"},
	"environment.userProfile":           {ValueKind: "enum_text"},
	"environment.drmSecurityLevel":      {ValueKind: "enum_text"},
	"environment.verityMode":            {ValueKind: "enum_text"},
	"environment.buildDebuggable":       {ValueKind: "enum_text"},
	"environment.overlayDeviceCodename": {ValueKind: "enum_text", Unit: "device_codename", Observer: "APP_PROC_MAPS"},
	"environment.overlayEvidence":       {ValueKind: "enum_text", Unit: "overlay_evidence", Observer: "APP_PROC_MAPS+APP_DIR_LIST"},
}

// describeEvidenceFields：取证证据——「读数背后是谁给的」。
// 这一类字段的共同点是观察者不是文件路径而是通道名，所以观察者必须写准：
// 写错就把「读了什么」讲成了谎，而这一族存在的全部理由就是不让人撒这个谎。
func describeEvidenceFields(f *dictionaryField, key string) {
	applyDescription(f, evidenceFieldDescriptions, f.Key)
}

var evidenceFieldDescriptions = map[string]fieldDescription{
	// The capability bounding set is published as the raw kernel hex string, not as a decoded
	// capability list. A reader that wants to see "NET_RAW" must not depend on the server
	// having agreed with the client about names, and the raw string is what the kernel said.
	// display_text is the honest kind for that, and APP_PROC names the channel correctly —
	// it is /proc/self/status, not a sysfs node, which is why it is not in sysfsFields.
	//
	// What the field is for: it records a fact and nothing prices it. Measured on a Pixel 6
	// and on LDPlayer 14, the archived value is 0000000000000000 for every app process,
	// because zygote forks app processes with the bounding set cleared. The field exists so a
	// reviewer can see what the process was actually given — including the difference between
	// "given 0" and "could not be read", which the row's status carries.
	"environment.capBnd": {ValueKind: "display_text", Unit: "capability_bitmap", Observer: "APP_PROC"},
	// 二进制证据：base64 的 DER 证书链。观察者写成 APP_KEYMINT 而不是某个路径。
	"environment.attestationChain": {ValueKind: "base64_der_chain", Unit: "attestation_chain", Observer: "APP_KEYMINT"},
	// 与链成对：只有挑战值可比对，验签结果才能绑到这一次采集。
	"environment.attestationChallenge": {ValueKind: "base64_bytes", Unit: "attestation_challenge", Observer: "APP_KEYMINT"},
	// 这不是读数，是「读数背后那个文件是谁」。观察者写成 APP_PROC 里的 fstat/lstat 语义，
	// 单位写成文件对象身份：把它当普通文本字段，读者会以为这是内容的一部分。
	"environment.kernelProvenance": {ValueKind: "kernel_file_identity", Unit: "file_identity", Observer: "APP_PROC"},
	// 这是 stat 与 read 两侧的对照表，不是文件内容。观察者写 APP_STAT_READ：
	// 只写 APP_FILE 会让人以为「读了某个文件」，而这一项的核心恰恰是**两个来源**。
	"environment.fileIntegrity": {ValueKind: "file_size_crosscheck", Unit: "byte_counts", Observer: "APP_STAT_READ"},
	// 这是**词表计数**，不是策略文本。观察者写成 APP_FILE，路径写不出来（读了三个文件），
	// 所以只标来源类型：把它当成「读了某个文件」会让维护者去找一个并不存在的单一路径。
	"environment.selinuxVendorEvidence": {ValueKind: "vendor_token_counts", Unit: "token_counts", Observer: "APP_FILE"},
}
