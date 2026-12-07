package main

import (
	"context"
	"log"
	"net/http"
	"sort"
	"strconv"
	"time"
)

// 诚实基准：把「误报率」从一句无法验证的形容词变成一个带分母的数字。
//
// ## 为什么需要它
//
// 截至 2026-12-05，库里的全部报告都来自改装设备。这意味着：
//
//   - 「把诚实机器判成可疑」的概率**无法估计**，也就无法发现回归；
//   - band A/B 的语义没有外部锚点——依据是内部阈值表，不是实测；
//   - 对抗验证的胜负无法判定：红方伪装与蓝方误判在数据上长得一样。
//
// 一张只有分子没有分母的记分板不是记分板。这张表补的就是分母。
//
// ## 一条纪律
//
// **判定链不许读这张表。** 诚实与否是采集者的声明，不是报告的属性。
// 它存在 `baseline_devices`，判定路径只读 `reports`，两边没有 join。
// `TestJudgmentPathNeverReadsGroundTruth` 扫源码把这条钉死。

// baselineDevice 是一台**声明为诚实**的设备的基准记录。
type baselineDevice struct {
	AssetID      string `json:"assetId"`
	DeviceModel  string `json:"deviceModel"`
	Soc          string `json:"soc"`
	RomKind      string `json:"romKind"`
	ExpectedBand string `json:"expectedBand"`
	Note         string `json:"note"`
	CollectedAt  string `json:"collectedAt"`
}

// baselineJudgement 是一台基准设备在**最新一份报告**上的实测判定。
type baselineJudgement struct {
	baselineDevice
	ReportID string `json:"reportId"`
	Band     string `json:"band"`
	Value    *int   `json:"value"`
	// FalsePositive 是这张表存在的唯一理由：诚实设备被判成 C/D。
	FalsePositive bool `json:"falsePositive"`
	// Missing 表示这台设备还没有任何可判定的报告。它既不是通过也不是误报。
	Missing bool `json:"missing"`
}

// baselineAccuracyReport 是端点的返回体。
type baselineAccuracyReport struct {
	Schema         string              `json:"schema"`
	N              int                 `json:"n"`
	Bands          map[string]int      `json:"bands"`
	FalsePositives int                 `json:"falsePositives"`
	Missing        int                 `json:"missing"`
	Items          []baselineJudgement `json:"items"`
	Note           string              `json:"note"`
}

// baselineAccuracy 计算诚实基准的实测分布。
//
// 参数：
//   - devices：声明为诚实的设备（来自 baseline_devices）
//   - latest：asset_id → 最新一份可判定报告的 band/value
//
// 返回中的 N 是**声明数**，不是通过数。这一点决定了 note 怎么写：
// 分母必须是「我们声称诚实的那批设备」，不是「判对了的那批」。
func baselineAccuracy(devices []baselineDevice, latest map[string]baselineVerdict) baselineAccuracyReport {
	report := baselineAccuracyReport{
		Schema: "sigmark-baseline-accuracy/1",
		N:      len(devices),
		Bands:  map[string]int{},
		Items:  make([]baselineJudgement, 0, len(devices)),
	}
	for _, device := range devices {
		item := baselineJudgement{baselineDevice: device}
		verdict, ok := latest[device.AssetID]
		if !ok || verdict.Band == "" {
			// 没有可判定的报告：既不算通过也不算误报，单独计一个 missing。
			// 把它并进「通过」是这张表最容易犯的错——那等于用缺席当合格。
			item.Missing = true
			report.Missing++
			report.Items = append(report.Items, item)
			continue
		}
		item.ReportID = verdict.ReportID
		item.Band = verdict.Band
		item.Value = verdict.Value
		item.FalsePositive = verdict.Band == "C" || verdict.Band == "D"
		report.Bands[verdict.Band]++
		if item.FalsePositive {
			report.FalsePositives++
		}
		report.Items = append(report.Items, item)
	}
	sort.Slice(report.Items, func(i, j int) bool {
		return report.Items[i].AssetID < report.Items[j].AssetID
	})
	report.Note = baselineAccuracyNote(report)
	return report
}

// baselineAccuracyNote 把「这个数字能说明什么」写进响应，而不是留给读者猜。
//
// 三档，因为这三档的结论强度完全不同：
//   - n=0：测不了，不是「零误报」
//   - n<3：只证明流程跑通，不构成误报率
//   - n>=3：可以报「已测样本内误报 k 起」，仍然不是总体误报率
func baselineAccuracyNote(report baselineAccuracyReport) string {
	if report.N == 0 {
		return "还没有任何诚实基准设备。误报率无法估计——这不是「零误报」，是「没测」。"
	}
	base := "已测 " + strconv.Itoa(report.N) + " 台声明为诚实的设备"
	if report.Missing > 0 {
		base += "，其中 " + strconv.Itoa(report.Missing) + " 台尚无可用报告（既未通过也未误报，不计入分母）"
	}
	if report.N < 3 {
		return base + "。样本少于 3 台，只能证明流程跑通，不构成误报率。"
	}
	return base + "。这是**已测样本内**的误报数，不是总体误报率：基准设备是挑出来的，不是随机抽的。"
}

// baselineVerdict 是某资产最新一份报告的判定摘要。
type baselineVerdict struct {
	ReportID string
	Band     string
	Value    *int
}

// loadBaselineDevices 读基准表。
func (s server) loadBaselineDevices(ctx context.Context) ([]baselineDevice, error) {
	rows, err := s.db.Query(ctx, `
		select asset_id::text, device_model, soc, rom_kind, expected_band, note,
		       to_char(collected_at at time zone 'utc', 'YYYY-MM-DD"T"HH24:MI:SS"Z"')
		from baseline_devices
		order by collected_at, asset_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	devices := make([]baselineDevice, 0, 8)
	for rows.Next() {
		var device baselineDevice
		if err := rows.Scan(&device.AssetID, &device.DeviceModel, &device.Soc,
			&device.RomKind, &device.ExpectedBand, &device.Note, &device.CollectedAt); err != nil {
			return nil, err
		}
		devices = append(devices, device)
	}
	return devices, rows.Err()
}

// loadBaselineVerdicts 取每台基准设备**最新**一份报告的判定。
//
// 用 asset_id 关联，不按机型名关联：机型名是设备自述的，可伪造；
// asset 归属走采集端 key，是这条链里唯一不是自述的锚点。
//
// 判定**不是存在表里的**：`reports` 只有 `body`，band 与 value 每次实时算。
// 所以这里必须把 body 读出来再过一遍 `buildDeviceScoreForFieldSet`——
// 直接 `select score_band` 会查到一列不存在的字段（本函数第一版就是这么写的，
// 编译能过、运行时 503）。
func (s server) loadBaselineVerdicts(ctx context.Context, assetIDs []string) (map[string]baselineVerdict, error) {
	out := map[string]baselineVerdict{}
	if len(assetIDs) == 0 {
		return out, nil
	}
	rows, err := s.db.Query(ctx, `
		select distinct on (r.asset_id)
		       r.asset_id::text, r.id::text, r.body
		from reports r
		where r.asset_id = any($1::uuid[])
		  and r.trashed_at is null
		order by r.asset_id, r.received_at desc`, assetIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var assetID string
		var verdict baselineVerdict
		var doc Report
		if err := rows.Scan(&assetID, &verdict.ReportID, &doc); err != nil {
			return nil, err
		}
		labels := profileSignals(doc.Parameters)
		score := buildDeviceScoreForFieldSet(doc.Parameters, labels, doc.CapturedAt, doc.FieldSetVersion)
		verdict.Band = score.Band
		verdict.Value = score.Value
		out[assetID] = verdict
	}
	return out, rows.Err()
}

// baselineAccuracyHandler 只读，永不写。基准表的写入走单独的录入路径。
func (s server) baselineAccuracyHandler(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	devices, err := s.loadBaselineDevices(ctx)
	if err != nil {
		log.Printf("baseline devices query failed: %v", err)
		fail(w, 503, "storage_unavailable")
		return
	}
	assetIDs := make([]string, 0, len(devices))
	for _, device := range devices {
		assetIDs = append(assetIDs, device.AssetID)
	}
	verdicts, err := s.loadBaselineVerdicts(ctx, assetIDs)
	if err != nil {
		log.Printf("baseline verdicts query failed: %v", err)
		fail(w, 503, "storage_unavailable")
		return
	}
	send(w, 200, baselineAccuracy(devices, verdicts))
}
