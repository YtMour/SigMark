package main

import (
	"net/http"
	"strings"
)

const latestFieldSet = 34
const dictionaryVersion = "sigmark-lan-fields/25"

type dictionaryField struct {
	Key           string   `json:"key"`
	MinSchema     int      `json:"minSchemaVersion"`
	SinceFieldSet int      `json:"sinceFieldSet,omitempty"`
	Unit          string   `json:"unit,omitempty"`
	WireType      string   `json:"wireType,omitempty"`
	ValueKind     string   `json:"valueKind,omitempty"`
	Temporal      string   `json:"temporal,omitempty"`
	Scope         string   `json:"scope,omitempty"`
	Sensitivity   string   `json:"sensitivity,omitempty"`
	MinAPI        int      `json:"minApi,omitempty"`
	Plan          string   `json:"plan,omitempty"`
	AlsoPlans     []string `json:"alsoPlans,omitempty"`
	Requires      []string `json:"requires,omitempty"`
	Observer      string   `json:"observer,omitempty"`
	Path          string   `json:"path,omitempty"`
}

// describeField 是字段字典的说明生成器，只做三步：
//
//  1. 铺默认值（线上类型、值种类、观察范围、时态、敏感度）；
//  2. 把「这个字段自己怎么说自己」交给 field_dictionary_describe.go 里的族函数；
//  3. 收尾推导跨族不变式（有 plan 即实验字段、epoch_ms 即整数、运营上下文敏感度）。
//
// ## 为什么这么拆（2026-12-09）
//
// 拆之前这个函数 149 行，其中 85 行是 `key → 单位/值种类/观察者` 的纯查表，
// 真正的计算只有上面三步。两种改动混在一起时，「加了个字段但忘了写观察者」
// 这种错没有任何地方能被看见——它既不是编译错，也不会让任何断言变红。
// 查表搬成数据后：加字段只改表，改规则才动函数，两者在 diff 里长得不一样。
func describeField(f *dictionaryField, requirements map[string]dossierRule) {
	group, key, _ := strings.Cut(f.Key, ".")
	f.WireType, f.ValueKind, f.Scope = "string_or_null", "display_text", "lan_projection"
	f.Temporal, f.Sensitivity = dossierFieldKind(group, key), "technical"
	// sysfs 读数：单位与路径来自节点规格表，是这个节点自己的属性，不是字段的。
	if sys, ok := sysfsFields[f.Key]; ok {
		f.Unit, f.MinAPI, f.Observer, f.Path = sys.unit, 26, "APP_SYSFS", sys.path()
		f.ValueKind = "kernel_cpu_list"
		if group == "battery" {
			f.ValueKind = "integer_text"
		}
	}
	// 清单规则先铺一遍，族函数里的逐字段表在后面覆盖它：
	// 书写顺序就是优先级——具体字段 > 清单规则 > 默认值。
	if rule, ok := requirements[f.Key]; ok {
		f.MinAPI, f.Plan = rule.minAPI, rule.plan
		if rule.fine {
			f.Requires = []string{"android.permission.ACCESS_FINE_LOCATION", "system_location_enabled"}
		}
	}
	describeFamily(f, group, key)
	// 「有 plan 就是实验字段」跨所有族成立，所以放在族函数之后统一推导：
	// 族函数只回答「这个字段属于哪个 plan」，不回答「实验字段长什么样」。
	if f.Plan != "" {
		f.Temporal = "experiment"
	}
	if f.Plan == "rom" {
		f.AlsoPlans = []string{"full"}
	}
	// epoch_ms 是单位决定的，不是字段决定的：表里写了 unit 就够了，不再加一遍值种类。
	if f.Unit == "epoch_ms" {
		f.ValueKind = "integer_text"
	}
	if oneOf(group, "network", "cellular", "environment", "app") || f.Key == "runtime.externalInputTypes" {
		f.Sensitivity = "operational_context"
	}
}

// describeFamily 按 group 分发到族函数。分组依据是「这个字段从哪读、属于哪个探针」，
// 不是 key 的字母序：同族共享 plan 与值种类，跨族几乎没有共同点。
// 分发只做选择，不写任何说明——所以它没有分支表可搬，长度天然稳定。
func describeFamily(f *dictionaryField, group, key string) {
	switch group {
	case "network", "cellular":
		describeNetworkFields(f, group, key)
	case "media", "runtime":
		describeRuntimeFields(f, group, key)
	case "system":
		describeSystemFields(f, key)
	case "battery", "cpu", "memory", "sensors":
		describeHardwareFields(f, key)
	case "environment":
		// environment 一族里混着两类东西：这次采集看到的画像，和读数的取证证据。
		// 后者要解释「谁给的、哪个通道」，说明方式完全不同，所以拆成两张表。
		describeEnvironmentFields(f, key)
		describeEvidenceFields(f, key)
	}
}

var fieldUnits = map[string]string{
	"battery.cycleCount": "cycles", "cellular.carrierBandwidths": "kHz",
	"system.patch": "YYYY-MM-DD", "system.vendorSpl": "YYYY-MM-DD", "system.systemSpl": "YYYY-MM-DD",
	"runtime.vulkanVersion": "version", "media.avcElapsed": "ms", "media.avcFixture": "fixture_id",
	"media.avcFirstFrame": "outcome_code", "media.avcStage": "stage_code",
	"environment.capturePlan": "plan_code", "environment.capturePhoneAccess": "authorization_code",
	"environment.captureLocationAccess": "authorization_code", "environment.captureLocationSwitch": "switch_code",
	"network.wifiFrequency": "MHz", "cellular.cellLTEBandwidth": "kHz",
	"network.checkElapsed": "ms", "network.checkStartTransport": "transport_code", "network.checkEndTransport": "transport_code",
	"cpu.processBitness": "bit", "system.interfaceCapabilities": "feature_codes", "runtime.externalInputTypes": "input_type_codes",
	"system.gnssCheckStartAt": "epoch_ms", "system.gnssCheckEndAt": "epoch_ms", "system.gnssCheckElapsed": "ms",
	"system.gnssHardwareYear": "year", "system.initialSdk": "api_level", "system.bootCount": "boot_count",
	"system.mediaPerformanceClass": "media_performance_class", "sensors.reportingModes": "counts", "sensors.fifoCount": "sensor_count",
	"runtime.glesProbeVersion": "version",
	"network.checkStartAt":     "epoch_ms", "network.checkEndAt": "epoch_ms", "media.avcStartAt": "epoch_ms", "media.avcEndAt": "epoch_ms",
	"runtime.glesStartAt": "epoch_ms", "runtime.glesEndAt": "epoch_ms", "runtime.usbStartAt": "epoch_ms", "runtime.usbEndAt": "epoch_ms",
	"runtime.usbElapsed": "ms", "runtime.usbStartCount": "device_count", "runtime.usbEndCount": "device_count", "runtime.usbOutcome": "outcome_code",
	"cpu.cpuParts": "core_part_counts", "memory.physicalRam": "GiB", "memory.kernelMemTotal": "GiB",
	"environment.overlayDeviceCodename": "device_codename",
	"environment.overlayEvidence":       "overlay_evidence",
	"cpu.cpuCapacity":                   "capacity_profile", "memory.cmaTotal": "MiB",
}

func dictionary() []dictionaryField {
	legacy, diagnostic, versioned := map[string]bool{}, map[string]bool{}, map[string]int{}
	for g, keys := range parameterKeys {
		for _, k := range keys {
			legacy[g+"."+k] = true
		}
	}
	for g, keys := range diagnosticKeys {
		for _, k := range keys {
			diagnostic[g+"."+k] = true
		}
	}
	for _, p := range versionedParameters {
		versioned[p.group+"."+p.key] = p.since
	}
	keys := coverageFieldKeys()
	requirements := map[string]dossierRule{}
	for _, rule := range dossierChecklist {
		requirements[rule.key] = rule
	}
	items := make([]dictionaryField, 0, len(keys))
	for _, key := range keys {
		// Static parameters started with schema 2; schema 1 metrics are status-only.
		row := dictionaryField{Key: key, Unit: fieldUnits[key]}
		switch {
		case legacy[key]:
			row.MinSchema = 2
		case diagnostic[key]:
			row.MinSchema = 3
		default:
			row.MinSchema, row.SinceFieldSet = 4, versioned[key]
		}
		describeField(&row, requirements)
		items = append(items, row)
	}
	return items
}

func (_ server) fieldDictionary(w http.ResponseWriter, _ *http.Request) {
	send(w, http.StatusOK, map[string]any{
		"schemaVersion": 1, "dictionaryVersion": dictionaryVersion, "latestFieldSet": latestFieldSet, "items": dictionary(),
		"readingStates": []string{"AVAILABLE", "RESTRICTED", "UNAVAILABLE", "ERROR"},
		"dynamic":       map[string]any{"pattern": "^system\\.partition_[a-z0-9_]{1,32}$", "minSchemaVersion": 4, "sinceFieldSet": 7, "maxPerReport": 24},
	})
}
