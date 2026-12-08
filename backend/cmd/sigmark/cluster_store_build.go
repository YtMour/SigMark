package main

// 硬件簇的**纯函数层**：一份报告 → 一个样本，一组样本 → 机型期望值 / 缺口判据。
//
// ## 为什么这一半要单独成文件
//
// 拆分前 `rebuildClusters` 一个函数 177 行，同时干五件事：读库、分簇、算机型期望值、写四张表、
// 失败回滚。五件事里只有「读」和「写」需要数据库；中间三段是**纯函数**，同样的参数永远给
// 同样的结果，连 `s` 都不碰。
//
// 混在一个文件里的代价不是好看与否，是**验证能力**：CI 与本地都没有 Postgres，
// cluster_gaps_db_test.go 一律 skip，于是「分簇口径有没有被改坏」这件事只能靠肉眼读 diff。
// 抽出来之后，这三段可以直接用合成输入跑 A/B（本次重构就是这么验的，见回话里的比对结果），
// 不需要库、不需要服务、不需要网络。
//
// ## 它的边界
//
// 这一层**不产生新判断**：分簇判据在 cluster.go 的 classifyCluster，这里只是把它按样本
// 累起来；期望值与缺口的判据是原 cluster_store.go 里的那几段，搬过来时逐字未改。
// 所以读这个文件的人不必怀疑「重构顺手改了算法」——算法在别处，且没有第二个副本。

import (
	"encoding/json"
	"sort"
	"strings"
	"time"
)

// 缺口队列认的通道名。三条缺口的可执行性完全不同，名字就必须能区分开——
// 混在一张清单里会让运维以为都需要去买机器。
const (
	// gapChannelModelRepeat：这个机型只采过一次。**现在就能关**：同一台机器隔天或重启后
	// 再采一次即可，它证明的是「这台机器稳定这样」。
	gapChannelModelRepeat = "model_repeat"
	// gapChannelSocCrossModel：这个 SoC 只有一个机型。**要新硬件才能关**：需要另一台同 SoC
	// 的机器，用来验证「跨机型是否一致」。它不代表数据有问题。
	gapChannelSocCrossModel = "soc_cross_model"
	// gapChannelCapacityUnreadable：这台 ROM 不暴露 cpu_capacity。**换 ROM 才能关**：
	// 小米 8、vivo X21A、MI 9 SE 三台真机就是这种——不是没采，是内核没给。
	gapChannelCapacityUnreadable = "capacity_unreadable"
)

// clusterSample 是一份报告对簇的贡献。它是「分簇」这一阶段的输出，
// 也是下面所有纯函数的输入——把必要的字段一次抠出来，后续判据只吃结构体不吃原始 JSON，
// 于是 A/B 只需要造样本，不需要造一份格式完整的报告。
type clusterSample struct {
	ReportID string
	Origin   string
	Gpu      string
	Kind     clusterKind
	Captured time.Time
	Asset    string
	// 机型级身份与容量读数。型号为空（老报告没有 system.model）时，这一条样本只进簇计数，
	// 不参与机型期望值——用空型号当键会把所有老报告并成一个假机型。
	Model      string
	Device     string
	Capacities string
	CmaMiB     int
}

// modelExpectation 是一台**真机**量出来的机型级期望值。
//
// 这是这一版最重要的改动：期望值的粒度从「SoC」降到「机型」。理由是实测的——线上 8 台真机
// 的 (cpu_capacity, CmaTotal) 是 8 组互不相同的值（160/498/1024+652、325/828/1024+360、
// 277/832/1024+488、478/1024+244、356/1024+336，另外三台干脆读不到 capacity 但 CMA 分别是
// 200/172/196 MiB）。`cpu_capacity` 来自内核 OPP 表、`CmaTotal` 来自设备树，两者都是**机型
// 级**而不是 SoC 级常量。所以「同 SoC 的第二个机型」永远证明不了 SoC 级不变量——那不是一个
// 还缺数据的结论，而是一个不存在的结论。一台机器量一次，就够立它的机型期望值。
type modelExpectation struct {
	Key        string // model|device，小写归一
	Model      string
	Device     string
	SocKey     string
	CoreSet    string
	Gpu        string
	Capacities string
	CmaMiB     int
	Samples    int
	// Conflicts 记录同一型号内互相矛盾的通道。为空表示这台机器的读数一致。
	// 不一致不下结论、不取平均：取平均等于把两次矛盾抹成一次「差不多」。
	Conflicts []string
}

// availableValue 取一个 AVAILABLE 的读数。第二个返回值区分「读到空值」与「没这个字段」，
// 因为前者是设备的回答、后者是我们的覆盖缺口，两者的处理不同。
func availableValue(parameters []Parameter, key string) (string, bool) {
	for i := range parameters {
		if parameters[i].Group+"."+parameters[i].Key != key {
			continue
		}
		if parameters[i].Status != "AVAILABLE" || parameters[i].Value == nil {
			return "", false
		}
		return *parameters[i].Value, true
	}
	return "", false
}

func paramText(parameters []Parameter, key string) string {
	value, ok := availableValue(parameters, key)
	if !ok {
		return ""
	}
	return strings.TrimSpace(value)
}

// clusterSampleOf 把一份归档报告的 body 变成一条簇样本。**这里是「读取」与「分簇」的分界**：
// 读库那一侧只负责 SELECT 出 id/asset/received_at/body，判定与取数全在这个纯函数里。
// 于是「同一份 body 得到同一个样本」可以脱离数据库验证——拆分前这段逻辑埋在一个需要
// Postgres 的函数体中间，任何环境都测不到它。
//
// 第二个返回值是「这份 body 还能不能用」：坏报告不该让整次重算失败，但它也不能静默消失，
// 所以调用方拿到 false 时只跳过这一份、不中断。
//
// 注意 Captured 取的是**入库时间**（received_at），不是报告自报的 capturedAt：
// 自报时间可以被改机工具随便写，而「这份样本什么时候进的库」才是我们自己的观察。
func clusterSampleOf(id, asset string, receivedAt time.Time, body []byte) (clusterSample, bool) {
	var report Report
	if err := json.Unmarshal(body, &report); err != nil {
		return clusterSample{}, false
	}
	kind := classifyCluster(report.Parameters, report.CapturedAt)
	// 机型级期望值需要「哪个型号、量出来多少」，所以这里顺手把两项容量读数取出来。
	// 取不到就是空串/0，不是 0 分——`cpu_capacity` 在部分内核上根本不暴露（小米 8、
	// vivo X21A、MI 9 SE 三台真机都没有），那是通道不可用，不是读数等于零。
	capacities, _ := availableValue(report.Parameters, "cpu.cpuCapacity")
	cmaMiB := 0
	if raw, ok := availableValue(report.Parameters, "memory.cmaTotal"); ok {
		if parsed, ok := cmaValue(raw); ok {
			cmaMiB = parsed
		}
	}
	return clusterSample{
		ReportID: id, Origin: kind.Origin, Gpu: kind.Gpu, Kind: kind, Captured: receivedAt,
		Asset:      asset,
		Model:      strings.TrimSpace(report.Model),
		Device:     paramText(report.Parameters, "system.device"),
		Capacities: strings.TrimSpace(capacities), CmaMiB: cmaMiB,
	}, true
}

// clusterGroupStats 是「一组样本 → 簇上那几个计数」的纯结果。
//
// 以前这段是 `rebuildClusters` 循环体里的十几行局部变量；抽成结构体不是为了整齐，是为了
// 让「数出来几个 real / 有几种 GPU / 首末时间」能在没有库的环境里对拍——否则它只能连着
// INSERT 一起验，而那需要 Postgres。
type clusterGroupStats struct {
	Real    int
	Forge   int
	Unknown int
	// Variants 是排好序的 GPU 家族列表。排序放在这里而不是 SQL 里：
	// 同一批样本必须永远得到同一个数组，否则 upsert 的 gpu_variants 会每跑一次就抖一次。
	Variants []string
	First    time.Time
	Last     time.Time
}

// summarizeClusterGroup 数一个簇的样本。samples 必须非空——簇只会在第一条样本到达时创建
// （见 cluster_store.go 的 readClusterGroups），这里不做空判，免得「空簇」这种不存在的状态
// 被当成一种需要处理的情况。
func summarizeClusterGroup(samples []clusterSample) clusterGroupStats {
	stats := clusterGroupStats{First: samples[0].Captured, Last: samples[0].Captured}
	variantSet := map[string]bool{}
	for _, sample := range samples {
		switch sample.Origin {
		case clusterReal:
			stats.Real++
		case clusterForge:
			stats.Forge++
		default:
			stats.Unknown++
		}
		if sample.Gpu != "" {
			variantSet[sample.Gpu] = true
		}
		if sample.Captured.Before(stats.First) {
			stats.First = sample.Captured
		}
		if sample.Captured.After(stats.Last) {
			stats.Last = sample.Captured
		}
	}
	stats.Variants = make([]string, 0, len(variantSet))
	for variant := range variantSet {
		stats.Variants = append(stats.Variants, variant)
	}
	sort.Strings(stats.Variants)
	return stats
}

// buildModelExpectations 从**真机样本**推出机型级期望值。伪装样本一律不参与：它们的容量读数
// 是整套复制来的（39 份伪装报告的 `cpu_capacity` 全是 `160/498/1024`、`CmaTotal` 全是
// `652 MiB`，正是那台 Pixel 6 的值），拿它当期望值等于把模板当基准。
func buildModelExpectations(samples []clusterSample) []modelExpectation {
	byKey := map[string]*modelExpectation{}
	unreadable := map[string]bool{}
	for _, sample := range samples {
		if sample.Origin != clusterReal || sample.Model == "" {
			continue
		}
		key := strings.ToLower(sample.Model) + "|" + strings.ToLower(sample.Device)
		row, ok := byKey[key]
		if !ok {
			byKey[key] = &modelExpectation{Key: key, Model: sample.Model, Device: sample.Device,
				SocKey: sample.Kind.SocKey, CoreSet: sample.Kind.CoreSet, Gpu: sample.Gpu,
				Capacities: sample.Capacities, CmaMiB: sample.CmaMiB, Samples: 1}
			unreadable[key] = sample.Capacities == ""
			continue
		}
		row.Samples++
		if sample.Capacities != "" && row.Capacities == "" {
			row.Capacities = sample.Capacities
			unreadable[key] = false
		}
		if sample.CmaMiB != 0 && row.CmaMiB == 0 {
			row.CmaMiB = sample.CmaMiB
		}
		if !unreadable[key] && sample.Capacities != "" && sample.Capacities != row.Capacities &&
			!containsChannel(row.Conflicts, "cpu_capacity") {
			row.Conflicts = append(row.Conflicts, "cpu_capacity")
		}
		if sample.CmaMiB != 0 && row.CmaMiB != 0 && sample.CmaMiB != row.CmaMiB &&
			!containsChannel(row.Conflicts, "cma_total") {
			row.Conflicts = append(row.Conflicts, "cma_total")
		}
	}
	out := make([]modelExpectation, 0, len(byKey))
	for _, row := range byKey {
		out = append(out, *row)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out
}

func containsChannel(list []string, want string) bool {
	for _, item := range list {
		if item == want {
			return true
		}
	}
	return false
}

// capacityReadable 回答「这一簇里到底有没有机器读到了 cpu_capacity」。
// 它决定报不报 capacity_unreadable 那条缺口：只在「有真机样本但全都读不到」时才报。
func capacityReadable(models []modelExpectation) bool {
	for _, model := range models {
		if model.Capacities != "" {
			return true
		}
	}
	return false
}

// desiredGaps 按簇的当前状态算出「还缺什么」。
//
// 这一版把「还缺什么」拆成三类，因为它们的可执行性完全不同——混在一张清单里会让运维以为
// 都需要去买机器：
//
//  1. `model_repeat`（单一机型只采过一次）：**现在就能关**，把同一台机器隔天或重启后再采
//     一次即可。它证明的是「这台机器稳定这样」，不是「这颗芯片都这样」。
//  2. `soc_cross_model`（同 SoC 只有 1 个机型）：**要新硬件才能关**。线上 8 个 SoC 各只有
//     一台机器，所以这条对全部 8 个簇都会挂着。它不代表数据有问题，只代表我们没有第二个
//     机型来验证「跨机型是否一致」。
//  3. `capacity_unreadable`（这台 ROM 不暴露 cpu_capacity）：**换 ROM 才能关**。小米 8、
//     vivo X21A、MI 9 SE 三台真机就是这种——不是没采，是内核没给。
//
// 以前这里报的是 SoC 级的 `cpu_capacity`/`cma_total`（「never_measured」）。那条判据是错的：
// 实测 8 台真机给出 8 组互不相同的容量值（见 modelExpectation 的注释），说明这两个量是
// **机型级**的，SoC 级的期望值不存在，等再久也等不到。
func desiredGaps(models []modelExpectation, realSamples int, capacityReadable bool) map[string]string {
	out := map[string]string{}
	repeated := false
	for _, model := range models {
		if model.Samples >= 2 {
			repeated = true
			break
		}
	}
	if !repeated {
		out[gapChannelModelRepeat] = "single_capture"
	}
	if len(models) < 2 {
		out[gapChannelSocCrossModel] = "needs_hardware"
	}
	if realSamples > 0 && !capacityReadable {
		out[gapChannelCapacityUnreadable] = "kernel_or_rom"
	}
	return out
}
