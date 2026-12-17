package main

// 值判定的实现：入口分发 + 需要真的解析内容才能判的规则。
//
// 为什么和 protocol_catalog.go 分开：那边是**词表**（哪些字面值被接受），加一行删
// 一行就是常规维护；这边每一条都是**规则**——有序证据的顺序、数字的规范写法、时长
// 上限、日期必须递增、overlay 冲突行必须垫底。改这里的任何一行都等于改协议语义，
// 值得比改词表多看两眼；混在原来那个 145 行的 switch 里时两者看起来一样重。
// 入口只有一个 validAcceptanceValue，它只做分发，不夹带任何判定。

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// orderedObservation 判「有序证据串」：值是 none、单个码，或按 codes 的固定顺序用
// " / " 连起来的子序列。它**不**检查缺项（缺项是探针没命中，正常），只检查顺序：
// 顺序是采集端排好的，重排一个就是契约破坏。
// 实现是「游标只前进」：每命中一个码就切掉候选前缀，于是同一码不会出现两次——这比
// 「排序后比较」严，后者会把 "gadget / frida" 判成合法。
func orderedObservation(value string, codes ...string) bool {
	if value == "none" {
		return true
	}
	for _, item := range strings.Split(value, " / ") {
		index := slices.Index(codes, item)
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

// partitionDatesText 判 system.partitionBuildDates：`名字 YYYY-MM-DD` 若干段，用
// " · " 分隔。名字必须落在固定顺序里且**严格递增**（同一分区不能出现两次），日期必须
// 是真日期——「2023-02-30」能过字符串比较，但不是日期。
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
		index := slices.Index(partitionDateOrder, parts[1])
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
// rroMulti（2026-12-16，V3-W2）紧跟 rro：maps 里同时 loaded 多个 framework RRO 代号时
// 采集端补的注记行，payload 是逗号并列的代号列表（与 sku / soc 的多值约定同形）。
var overlayEvidenceChannels = []string{"rro", "rroMulti", "idmap", "vendor_dir", "product_dir", "system_ext_dir", "odm_dir", "sku", "soc"}

// overlayEvidenceText 判 environment.overlayEvidence：渠道有序、payload 只用小写字母
// 数字下划线逗号、冲突行必须全排在最后（采集端先写完正常渠道才发现冲突）。长度上限
// 与 App 侧共用 overlayEvidenceMaxLen（docs/LIMIT-PAIRS.md）：这边放宽那边仍截断，
// 上游拿到的就是半截串，比空着更糟。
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
		index := slices.Index(overlayEvidenceChannels, channel)
		if index <= seen {
			return false
		}
		seen = index
	}
	return seen >= 0 || conflict
}

// canonicalIntRange 判「规范写法的有符号整数 + 闭区间」：解析再格式化必须逐字节相等，
// 于是 "+5"、"-0"、"007" 这些「解析得通但写法不唯一」的值全被挡住——同一个数有多个
// 写法时，下游一次字符串比对就会把两个相等的数判成不同。
func canonicalIntRange(value string, min, max int64) bool {
	n, err := strconv.ParseInt(value, 10, 64)
	return err == nil && strconv.FormatInt(n, 10) == value && n >= min && n <= max
}

// durationText 判耗时串：形状必须是「数字 + 空格 + ms」（decodeDuration），上限按
// durationBounds 给（durationNoCap = 只校验形状）。
func durationText(value string, maxMillis int) bool {
	if !decodeDuration.MatchString(value) {
		return false
	}
	if maxMillis == durationNoCap {
		return true
	}
	n, err := strconv.Atoi(strings.TrimSuffix(value, " ms"))
	return err == nil && n <= maxMillis
}

// reportingModesText 判 sensors.reportingModes：固定五段、"/" 分隔、每段紧凑整数。
// 段数写死是因为采集端按固定顺序服务五个 sensor type：段数变了说明采集端改了契约，
// 而不是「这一次少读了一个」。
func reportingModesText(value string) bool {
	parts := strings.Split(value, "/")
	if len(parts) != 5 {
		return false
	}
	for _, part := range parts {
		if !compactIntRange(part, 0, 9999) {
			return false
		}
	}
	return true
}

// tableValue 查值词表：handled 表示这个键由词表负责，accepted 是词表的判定。
// 两个返回值而不是一个布尔：调用点必须能区分「词表说不」与「词表不认识这个键」；
// 合成一个 false 会把所有没登记进词表的键静默改成拒收——那是收紧协议，不是重构。
func tableValue(id, value string) (accepted, handled bool) {
	// 一张表一张表地试：键在哪个表里就用那张表的判据，都不在就交给规则层。
	if options, ok := acceptedValues[id]; ok {
		return oneOf(value, options...), true
	}
	if codes, ok := orderedCodes[id]; ok {
		return orderedObservation(value, codes...), true
	}
	if bounds, ok := intBounds[id]; ok {
		return compactIntRange(value, bounds[0], bounds[1]), true
	}
	if bounds, ok := canonicalBounds[id]; ok {
		return canonicalIntRange(value, bounds[0], bounds[1]), true
	}
	if limit, ok := durationBounds[id]; ok {
		return durationText(value, limit), true
	}
	if pattern, ok := patternValues[id]; ok {
		return pattern.MatchString(value), true
	}
	return false, false
}

// validAcceptanceValue 是「这个值能不能收」的唯一入口，它只做分发：先查词表；词表
// 不认识的键再按字段族交给规则函数；两边都不认识就是新键，默认收。
//
// 为什么默认收：**键存在与否**由三张键表负责（protocol_validate 先判键），这里用默认
// 拒收表达「我没见过」会把两件事混在一起，还会让「新增键但忘了写值规则」从静默放行
// 变成静默拒收——后者更难查，因为报告被整份退回，原因码却指向值。
func validAcceptanceValue(group, key, value string) bool {
	id := group + "." + key
	if accepted, handled := tableValue(id, value); handled {
		return accepted
	}
	// 只有四个族需要规则函数：其余族的整个词表都已经在数据里，再给它们写一个空函数
	// 只是把「表能说完」重新包装一遍，读的人还得回来确认它是空的。
	switch group {
	case "environment":
		return environmentRules(key, value)
	case "system":
		return systemRules(key, value)
	case "cpu":
		return cpuRules(key, value)
	case "sensors":
		return sensorsRules(key, value)
	}
	return true
}

// environmentRules：环境证据里要靠跨行语义才能判的键（顺序、渠道、冲突行位置）。
func environmentRules(key, value string) bool {
	switch key {
	case "overlayEvidence":
		return overlayEvidenceText(value)
	}
	return true
}

// systemRules：系统组的剩余规则。
func systemRules(key, value string) bool {
	switch key {
	case "partitionBuildDates":
		return partitionDatesText(value)
	case "propertyModel":
		// 格式合法还不够：usableIdentity 返回空串说明这是 "unknown"/"null"/"-" 这类
		// 占位写法，收进来会让身份比对把两条占位值判成「一致」。
		return productModelCode.MatchString(value) && usableIdentity(value) != ""
	case "propertyDevice":
		// 设备代号比型号窄得多（只收 ASCII），所以用的是另一条正则。
		return productDeviceCode.MatchString(value) && usableIdentity(value) != ""
	}
	return true
}

// cpuRules：CPU 组的剩余规则。
func cpuRules(key, value string) bool {
	switch key {
	case "sysCpuPossible", "sysCpuOnline":
		return validCPUList(value)
	case "kernelMachine":
		// 形状合法还不够：uname -m 读不到时采集端会写 "unknown"/"null"，那两个词能过
		// 形状正则，却是「没读到」，不是机器类型。
		return kernelMachine.MatchString(value) && value != "unknown" && value != "null"
	}
	return true
}

// sensorsRules：传感器组的剩余规则。
func sensorsRules(key, value string) bool {
	if key != "reportingModes" {
		return true
	}
	return reportingModesText(value)
}

// sensorFingerprintRow 是器件指纹的一行：type 整数 + 六个非空段（vendor/version/
// range/resolution/power/minDelay）。段内不许再出现 | 与 · ——分隔符一旦能从内容里
// 长出来，行与行的边界就不是采集端排的那个顺序了。
// 七段 = type + 六个数据段：首段跟在 type 后面没有前导竖线，其余五段各带一个。
//
// type 是 1–10 位而不是 1–6 位（2026-12-17，MI 8 第一份 fs35 被打回来的形状）：
// Sensor.type 是 int，厂商私有类型走自己的号段，小米用着 33171027 这种 8 位值。
// 第一版写 {1,6} 时只见过的 Pixel 的 65538/131088——6 位封顶在那台机器上刚好成立，
// 在 MI 8 上把 10 行合法器件全判成非法，整条指纹被按「旧版采集器的写法」归档未读。
// 上限取 10 是 int 的位数，不再猜第二个「刚好」。
var sensorFingerprintRow = regexp.MustCompile(`^[0-9]{1,10}\|[^|·]{1,48}(\|[^|·]{1,48}){5}$`)

// sensorFingerprintText 判 sensors.fingerprint：≤64 行、每行过形状。
// 行数上限 64 来自实测 37 项加余量；超过它宁可被拒也不能截断——半份器件清单
// 去和声明比对，比没有清单更危险。
func sensorFingerprintText(value string) bool {
	if strings.IndexFunc(value, unicode.IsControl) >= 0 {
		// 行分隔符是 " · " 不是换行：值里混进控制字符说明拼接端换了格式，
		// 而 [^|·] 这段字符类本来会把 \n 当普通字符收进来。
		return false
	}
	rows := strings.Split(value, " · ")
	if len(rows) == 0 || len(rows) > 64 {
		return false
	}
	for _, row := range rows {
		if !sensorFingerprintRow.MatchString(row) {
			return false
		}
	}
	return true
}
