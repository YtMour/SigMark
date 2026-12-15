package main

import (
	"strings"
	"testing"
)

// 残余扫描轮（2026-12-15，1.43.1/92）收的两条账本残留：
//
//   - B5：内核身份通道的第三种「没结论」——探针**没跑**（这个内核版本没有这条伪
//     文件）。采集端跳过它不编占位值，跳过记录以 `~path` 记在串尾；判定端记
//     PROBE_SKIPPED 缺口，与 probe_failed（重采可能有用）、unparseable（重采一定
//     没用）三分。
//   - bootQemu 的命名缺口：virtualModulesGap 推广成 namedRefusalGap，bootQemu
//     与 virtualModules 共用「带了才命名」的形状（64 份 UNAVAILABLE 此前一个字不出现）。

// skippedProvenance 在干净串尾追加一条跳过记录：cpu7 的 cpu_capacity 不在这个内核上。
func skippedProvenance(extra string) string {
	return strings.TrimSuffix(cleanProvenance, "") + ";" + extra
}

func TestKernelProbeSkippedIsNamedNotSilent(t *testing.T) {
	score := scoreEvidenceAt(map[string]string{
		"system.socModel":              "SM8450",
		"cpu.cpuParts":                 "0x41:0xd46×4 / 0x41:0xd47×3 / 0x41:0xd48×1",
		"environment.kernelProvenance": skippedProvenance("~/sys/devices/system/cpu/cpu7/cpu_capacity"),
	}, nil, 2026)
	skipped := false
	for _, gap := range score.Undetermined {
		if gap.Reason != scoreReasonProbeSkipped {
			continue
		}
		for _, key := range gap.Keys {
			if strings.Contains(key, "kernelProvenance") {
				skipped = true
			}
		}
	}
	if !skipped {
		reasons := []string{}
		for _, gap := range score.Undetermined {
			reasons = append(reasons, gap.Reason+"["+strings.Join(gap.Keys, ",")+"]")
		}
		t.Fatalf("跳过的探针没留下 PROBE_SKIPPED 缺口：沉默被读成了核对通过；undetermined=%v", reasons)
	}
	// 跳过不压档、不指控：四条核对过的探针照旧给 confirmed，没有 cap。
	for _, code := range capsByCode(score) {
		if strings.Contains(code, "PROJECTION") {
			t.Fatalf("一条跳过记录不该带出投影压档：%v", capsByCode(score))
		}
	}
	// 跳过记录不是坏行：混在串中间也认（采集端串尾集中放，但解析按 entry 认）。
	mid := scoreEvidenceAt(map[string]string{
		"system.socModel":              "SM8450",
		"cpu.cpuParts":                 "0x41:0xd46×4 / 0x41:0xd47×3 / 0x41:0xd48×1",
		"environment.kernelProvenance": skippedProvenance("~/sys/devices/system/cpu/cpu7/cpu_capacity") + ";/proc/meminfo|13|f00000a5|0|0|13|f00000a5|13",
	}, nil, 2026)
	parsed := true
	for _, gap := range mid.Undetermined {
		if gap.Reason == scoreReasonProbeSkipped {
			parsed = false
		}
	}
	if parsed {
		t.Fatal("跳过记录后面还有正常探针时 PROBE_SKIPPED 消失：`~` entry 被当成坏行废掉了整份证据")
	}
}

func TestKernelProbeSkippedCoexistsWithClasses(t *testing.T) {
	// 缓存类 + 跳过：probe_failed 与 probe_skipped 两条缺口同时在场，都不压档。
	flake := flakedProvenance(2, false) + ";~/sys/devices/system/cpu/cpu7/cpu_capacity"
	score := scoreEvidenceAt(map[string]string{
		"system.socModel":              "SM8450",
		"cpu.cpuParts":                 "0x41:0xd46×4 / 0x41:0xd47×3 / 0x41:0xd48×1",
		"environment.kernelProvenance": flake,
	}, nil, 2026)
	failed, skipped := false, false
	for _, gap := range score.Undetermined {
		if gap.Reason == scoreReasonProbeFailed {
			failed = true
		}
		if gap.Reason == scoreReasonProbeSkipped {
			skipped = true
		}
	}
	if !failed || !skipped {
		t.Fatalf("缓存类+跳过应同时留下 probe_failed 与 probe_skipped：failed=%v skipped=%v", failed, skipped)
	}
	// 身份类 + 跳过：冲突照旧，跳过缺口也在（压档归身份类，跳过记账归跳过）。
	adv := flakedProvenance(2, true) + ";~/sys/devices/system/cpu/cpu7/cpu_capacity"
	advScore := scoreEvidenceAt(map[string]string{
		"system.socModel":              "SM8450",
		"cpu.cpuParts":                 "0x41:0xd46×4 / 0x41:0xd47×3 / 0x41:0xd48×1",
		"environment.kernelProvenance": adv,
	}, nil, 2026)
	capped := false
	advSkipped := false
	for _, code := range capsByCode(advScore) {
		if code == "DECISIVE_KERNEL_PROJECTION" {
			capped = true
		}
	}
	for _, gap := range advScore.Undetermined {
		if gap.Reason == scoreReasonProbeSkipped {
			advSkipped = true
		}
	}
	if !capped || !advSkipped {
		t.Fatalf("身份类+跳过：压档=%v 跳过缺口=%v，应同时在场", capped, advSkipped)
	}
}

// B5 的解析层：`~path` 是跳过记录，空 `~` 是坏串，坏行与跳过记录不互相污染。
func TestParseKernelProvenanceSeparatesSkips(t *testing.T) {
	good := parseKernelProvenance(cleanProvenance)
	if !good.Parsed {
		t.Fatalf("干净串应解析成功：%+v", good)
	}
	if len(good.Skipped) != 0 {
		t.Fatalf("干净串不该有跳过记录：%v", good.Skipped)
	}
	mixed := parseKernelProvenance(cleanProvenance + ";~/sys/devices/system/cpu/cpu7/cpu_capacity")
	if len(mixed.Skipped) != 1 || mixed.Skipped[0] != "/sys/devices/system/cpu/cpu7/cpu_capacity" {
		t.Fatalf("跳过记录没认出来：%+v", mixed)
	}
	if len(mixed.Probes) != 5 {
		t.Fatalf("五条探针应保留：%d", len(mixed.Probes))
	}
	empty := parseKernelProvenance(cleanProvenance + ";~")
	if empty.Parsed {
		t.Fatalf("空 `~` 是坏串：整份证据被废，Parsed 应为 false：%+v", empty)
	}
	bad := parseKernelProvenance("/proc/cpuinfo|d|a")
	if bad.Parsed || len(bad.Skipped) != 0 {
		t.Fatalf("坏行不该被当成跳过记录：%+v", bad)
	}
}

// bootQemu 并入命名缺口：行在 + 非 AVAILABLE → 缺口；行不在 → 沉默；
// AVAILABLE 且有值 → 交给 boot flag 通道，不重复记。
func TestBootQemuNamedRefusalGap(t *testing.T) {
	cases := []struct {
		name     string
		statuses map[string]string
		values   map[string]string
		wantGap  bool
	}{
		{"unavailable", map[string]string{"system.bootQemu": "UNAVAILABLE"}, nil, true},
		{"restricted", map[string]string{"system.bootQemu": "RESTRICTED"}, nil, true},
		{"absent", nil, nil, false},
		{"available zero", map[string]string{"system.bootQemu": "AVAILABLE"}, map[string]string{"system.bootQemu": "0"}, false},
	}
	for _, tc := range cases {
		gaps := structuralChannelGaps(paramsFrom(tc.values, tc.statuses))
		named := false
		for _, gap := range gaps {
			for _, key := range gap.Keys {
				if key == "system.bootQemu" {
					named = true
				}
			}
		}
		if named != tc.wantGap {
			t.Errorf("%s：bootQemu 命名缺口 = %v，应为 %v（gaps=%+v）", tc.name, named, tc.wantGap, gaps)
		}
	}
}

// paramsFrom 把 values/statuses 两张表拼成参数行（测试夹具，不碰生产路径）。
func paramsFrom(values, statuses map[string]string) []Parameter {
	out := []Parameter{}
	for _, key := range sortedStringKeys(values) {
		v := values[key]
		parts := strings.SplitN(key, ".", 2)
		out = append(out, Parameter{Group: parts[0], Key: parts[1], Status: "AVAILABLE", Value: &v})
	}
	for _, key := range sortedStringKeys(statuses) {
		if _, has := values[key]; has {
			continue
		}
		parts := strings.SplitN(key, ".", 2)
		out = append(out, Parameter{Group: parts[0], Key: parts[1], Status: statuses[key]})
	}
	return out
}

func sortedStringKeys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j] < out[j-1]; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}