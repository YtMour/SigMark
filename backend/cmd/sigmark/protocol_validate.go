package main

// 上报协议：**校验规则**——状态、长度、形状、跨键一致性。
//
// 类型与上限在 protocol.go，白名单在 protocol_catalog.go，这里是唯一的判定实现。
// 拆出来的理由很具体：原 valid() 一个函数 161 行，五个独立问题挤在一条 if 链里，
// 想改「errno 能不能带」必须把整条链从头读到尾，因为每一段都靠上一段放过它。
//
// 拆法的规矩只有一条：**按问题拆，不按行数拆**。每个阶段函数对应一个校验维度，
// 而 valid() 只剩一条 && 链——链上顺序就是原 if 链的顺序。顺序即语义：submit 的
// 400 里带 firstInvalid，谁先被判出来直接决定用户看到哪条报错，重排等于改行为。

import (
	"regexp"
	"strconv"
	"strings"
)

// 下面四个正则钉的是**二进制证据**的形状，不是文本字段的长度。在协议层就钉死，
// 是因为这些值越松，库里越容易留下「解析不了的证据」，而解析不了的证据和
// 「红方投影」在库里分不开——真正的伪造与自己的序列化 bug 从此永远纠缠在一起。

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

// valid 是协议层唯一入口：五次判断，一条 && 链。
//
// 维度与顺序（顺序即语义，见文件头）：键在不在册 → 状态与文本 → 通道来源 →
// errno 资格 → 值本身。原链里每个 `if 条件 { return false }` 现在都是某个阶段
// 函数里的一个 return false，判定顺序一个字没动。
func (p Parameter) valid(schema, fieldSet int) bool {
	return p.keyAllowed(schema, fieldSet) &&
		p.stateTextAllowed() &&
		p.channelAllowed() &&
		p.errnoAllowed(schema, fieldSet) &&
		p.valueAllowed(fieldSet)
}

// keyAllowed 回答「这个 group/key 在这一版协议里存在吗」。
//
// 分组是否合法没有单独一条检查，也不该有：parameterKeys[p.Group] 查不到就是 nil，
// nil 里一个 key 都匹配不上，非法分组自然掉进「键不合法」。单独维护「合法分组」
// 清单，等于给「分组合法但键不存在」留一条后门。
func (p Parameter) keyAllowed(schema, fieldSet int) bool {
	allowed := oneOf(p.Key, parameterKeys[p.Group]...) || (schema >= 3 && oneOf(p.Key, diagnosticKeys[p.Group]...))
	if !allowed && schema >= 4 {
		// 分区行与按字段集引入的键只在 schema >= 4 上放开：更老的上报里
		// fieldSetVersion 恒为 0，任何 since 比较都会无条件成立。
		allowed = fieldSet >= 7 && p.Group == "system" && partitionField.MatchString(p.Key)
		for _, item := range versionedParameters {
			if p.Group == item.group && p.Key == item.key && fieldSet >= item.since {
				allowed = true
				break
			}
		}
	}
	return allowed
}

// stateTextAllowed 判状态枚举与三个自由文本字段（label / source / note），
// 顺序与原条件一致。label/source 不许只剩空白：空标签在页面上是一行没有
// 名字的参数，空 source 让「这个值从哪来」彻底丢失，报告就不可审计了。
func (p Parameter) stateTextAllowed() bool {
	return stateValid(p.Status, p.Reason) &&
		strings.TrimSpace(p.Label) != "" && textValid(p.Label, 64) &&
		strings.TrimSpace(p.Source) != "" && textValid(p.Source, 160) && textValid(p.Note, 280)
}

// channelAllowed 判「这个键的值只能从哪条通道来」，对应两种造假路径：登记过的
// sysfs 键必须用该字段允许的 source（否则一句 "getprop" 就能把 /proc 读数
// 冒充成系统属性读数）；propertyModel / propertyDevice 参与身份一致性判定，
// source 被钉死成那两条 getprop 命令。
func (p Parameter) channelAllowed() bool {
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
	return true
}

// errnoAllowed 判「这条键有没有资格携带 errno」。只有真正读文件的通道才会产生
// errno（SafeReader 的 errnoResult 是唯一生产者），所以只有登记过的 sysfs 字段、
// 两条 getprop、SELinux 相关与几个 /proc 读数可以带：判定链会把 errno 当成
// 「读被拒」的证据，一份伪造的权限证据比没有证据更糟。
func (p Parameter) errnoAllowed(schema, fieldSet int) bool {
	if p.Errno == nil {
		return true
	}
	_, sysField := sysfsFields[p.Group+"."+p.Key]
	appProperty := p.Group == "system" && oneOf(p.Key, "propertyModel", "propertyDevice")
	exempt := sysField || appProperty || (p.Group == "system" && oneOf(p.Key, "selinux", "selinuxPolicy")) ||
		(p.Group == "cpu" && oneOf(p.Key, "cpuInfo", "features", "cpu0MaxFrequency", "kernelFull", "kernelMachine", "pageSize")) ||
		(p.Group == "memory" && p.Key == "swap") || (schema >= 3 && p.Group == "environment" && p.Key == "selinuxDomain") ||
		// capBnd is a /proc read, so it is deliberately NOT a sysfsFields registration: naming
		// /proc/self/status a sysfs node would publish APP_SYSFS in the field dictionary and be
		// a lie about the channel. But a /proc read is still a file read, and SafeReader's
		// errnoResult is the only producer of an errno — so without this clause a denied
		// /proc/self/status would make the whole report malformed and lose the capture. That is
		// the field set 27 incident in a new place, so the permission is granted by name here
		// and the row is allowed to say "asked and refused" instead of silently going absent.
		(fieldSet >= 29 && p.Group == "environment" && p.Key == "capBnd")
	// AVAILABLE 不许带 errno：读到值还说读失败，是客户端自相矛盾。
	return exempt && p.Status != "AVAILABLE" && *p.Errno >= 1 && *p.Errno <= 4095
}

// valueAllowed 判值本身：长度、形状、与字段集的搭配。
//
// 非 AVAILABLE 与 AVAILABLE 是两条路：前者只要求「不许带值」，后者要过形状。
// 在函数第一行就分叉是为了让之后每个分支都能放心解引用 p.Value。
func (p Parameter) valueAllowed(fieldSet int) bool {
	if p.Status != "AVAILABLE" {
		// 非 AVAILABLE 必须不带值：既说没读到、又贴一个值，等于让判定链
		// 在同一行上同时看到「空」和「有」，怎么解释都能自圆其说。
		return p.Value == nil
	}
	// AVAILABLE 必须带值。这一条必须在下面所有按 key 判长度/形状的分支**之前**：
	// 那些分支直接解引用 p.Value，而「status 说读到了、value 却是 null」是完全合法
	// 的 JSON（`{"status":"AVAILABLE","value":null}`）。少了这一句，一份这样的参数
	// 会让服务端 panic、整次提交变成 500——不是判错，是判不了。
	//
	// 形状不合法就该被 400 拒掉，并且要在**协议层**拒：让它在 valid() 里返回 false，
	// 日志会写明是哪一条（firstInvalid），而不是留下一个 500 和一堆积栈。
	if p.Value == nil {
		return false
	}
	if !p.experimentWindowAllowed(fieldSet) {
		return false
	}
	if allowed, decided := p.structuredValueAllowed(fieldSet); decided {
		return allowed
	}
	return p.genericValueAllowed()
}

// experimentWindowAllowed 判 capturePlan 里的计划名与该字段集是否搭配。
// 它只回答「能不能继续」，不是终局结论——判完还要走下面的值词表。
func (p Parameter) experimentWindowAllowed(fieldSet int) bool {
	if p.Group != "environment" || p.Key != "capturePlan" || p.Value == nil {
		return true
	}
	if *p.Value == "usb" && fieldSet < 13 {
		return false
	}
	if *p.Value == "gnss" && fieldSet < 14 {
		return false
	}
	if *p.Value == "full" && fieldSet < 20 {
		return false
	}
	return true
}

// structuredValueAllowed 判那几个**自带线格式**的键；第二个返回值表示「这已经是
// 终局结论，不必再走通用词表」。
//
// 它们单独成段而不是塞进值词表，是因为值不是词表里的记号，而是一段有内部结构的
// 证据串（base64 链、探针串、计数串、哈希）：通用路径只能看长度与「非空」，
// 而这几条的价值恰恰在形状——半份身份证据会被判定链当成「解析不了」。
func (p Parameter) structuredValueAllowed(fieldSet int) (bool, bool) {
	if p.Group == "environment" && p.Key == "attestationChain" {
		// 严格 base64（标准字母表、无空白）。不接受十六进制、不接受 URL-safe：
		// 两种编码同时允许，等于让「同一份链」在库里有两种写法，比对时永远对不上。
		return len(*p.Value) <= attestationChainMaxLen && attestationChainB64.MatchString(*p.Value), true
	}
	if p.Group == "environment" && p.Key == "attestationChallenge" {
		// 挑战值是几十字节的随机数，用它自己的长度上限，不要跟着链放宽。
		return len(*p.Value) <= attestationChallengeMaxLen && attestationChainB64.MatchString(*p.Value), true
	}
	if p.Group == "environment" && p.Key == "kernelProvenance" {
		// 结构校验，不是长度校验。这条值的形状是 "一组探针用 ; 连接"，
		// 每一组 9 个字段用 | 连接。允许任意字符串等于让「一个写坏的数字」
		// 在库里变成一条看似通过的证据——而半份身份证据比没有更糟。
		return len(*p.Value) <= kernelProvenanceMaxLen && kernelProvenanceWire.MatchString(*p.Value), true
	}
	if p.Group == "environment" && p.Key == "fileIntegrity" {
		// 形状：path|dev|ino|statsize|readbytes|refdev，六段十六进制。
		return len(*p.Value) <= fileIntegrityMaxLen && fileIntegrityWire.MatchString(*p.Value), true
	}
	if p.Group == "environment" && p.Key == "selinuxVendorEvidence" {
		// 形状：tier=t1;files=N;bytes=N;token=N;...  只认固定词表的 token。
		// 允许任意 key 等于让客户端上传任意文本，而这条值的全部意义就是
		// 「客户端只报计数」——不钉死，它就成了第二个备注字段。
		return len(*p.Value) <= selinuxVendorMaxLen && selinuxVendorWireValid(*p.Value), true
	}
	if p.Group == "sensors" && p.Key == "fingerprint" {
		// 形状：≤64 行，每行七段（type 为整数，其余六段非空且不含 | 与 ·）。
		// 只钉长度不钉形状的话，任何 4096 以内的字符串都合法——包括一句备注，
		// 而这条值的全部意义就是「客户端只报器件描述」，不钉死它就成了第二个备注字段。
		return len(*p.Value) <= sensorFingerprintMaxLen && sensorFingerprintText(*p.Value), true
	}
	if p.Group == "system" && p.Key == "romArtifactSha256" {
		// 只认 64 位小写十六进制。大小写混用会让「同一份产物」在两份报告里是两种写法，
		// 绑定的意义就没了；而放任任意字符串等于允许把一句备注当哈希。
		return romArtifactPattern.MatchString(*p.Value), true
	}
	if p.Group == "system" && p.Key == "gnssHardwareYear" && fieldSet >= 14 {
		// A signed SDK int, including zero and semantically unusual values, remains raw evidence.
		n, err := strconv.ParseInt(*p.Value, 10, 32)
		return err == nil && strconv.FormatInt(n, 10) == *p.Value, true
	}
	return false, false
}

// genericValueAllowed 是绝大多数键走的那条路：非空、不超长、值在词表里。
// 512 是通用值的字符上限：要加长某个字段必须同时改 Android 投影层的截断阈值
// （docs/LIMIT-PAIRS.md），这边放宽、那边仍截断，上游会拿到半截值，比空着更糟。
func (p Parameter) genericValueAllowed() bool {
	return p.Value != nil && strings.TrimSpace(*p.Value) != "" && textValid(*p.Value, 512) &&
		validAcceptanceValue(p.Group, p.Key, *p.Value)
}

// validCoverage 判覆盖率区块与参数行是否自洽。它的错误形态很隐蔽：数字对不上
// 参数行时，报告里会出现「可用 3 条、实到 5 条」这种自相矛盾，而判定链会拿
// 覆盖率当分母去算缺口——所以逐条把参数行从对应分组的桶里扣掉，扣不到即不可信。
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
