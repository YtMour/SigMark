package main

// 资产级漂移检测（v2.0 第一项的第一个可交付切片）。
//
// 为什么它比「再加几个字段」更值钱：authenticity 轴只能证明「这一次采集里，声明与实测对不上」。
// 但如果同一台机器**昨天量出 sdm845、今天量出 gs101**，那已经不是措辞问题了——
// 一台物理设备的核集不会换。这是目前完全没检的信号。
//
// 三个刻意的取舍：
//
//  1. 指纹**只**用实测通道：归一化后的 CPU part 集合。声明侧（socModel/board 解析出的
//     SoC）单独统计、单独下结论——它是自述，伪装者第一件事改的就是它。把它混进指纹会让
//     「同一台机器换了 6 个 SoC 声明」看起来像「换了 6 台硬件」，而真相恰恰相反：
//     硬件没动，说法在变。
//  2. 只把「两次都读到了指纹」的相邻采集算成一次迁移。中途有一份读不到核集
//     （权限被拒、字段集太老），跳过它，不要把「读不到」写成「变了」。
//  3. single 与 unknown 分开：只有一次采集时「稳定」什么都不证明；一次都读不到更是如此。
//     把两者都说成 stable 会给人虚假的安心。
//
// 线上实测撞上了第 1 条的威力：伪装机那批（41 份、同一个资产）核集完全一致
// （0xd05+0xd0b+0xd44），但声明过 gs101 / sm8550 / sm8450 / sm8475 等多个 SoC。
// 用「核集+声明 SoC」当指纹会说「换了 6 次硬件」；用「核集当指纹、声明单独看」才说出
// 真话：硬件没变，是同一套核集被反复贴上不同芯片的标签。

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
)

const (
	driftVersion = "asset-drift/1"

	// driftScanLimit 是单份资产一次最多参与比较的采集数。
	//
	// 资产报告数是个位到几十的量级（线上最大 41 份），200 留了一个数量级余量——但它
	// **不是**「无限」。查询按 received_at DESC 取，所以撞上限时被砍掉的是**最早**的那些；
	// 而「这台机器昨天是另一套核集」恰恰只可能藏在最早的那几份里。也就是说：截断的方向
	// 正好对着「稳定的假象」。所以撞上它时必须说出来（Truncated + Note + VerdictText），
	// 而不是安静地少给数据。
	driftScanLimit = 200

	driftStable      = "stable"       // 核集一致，声明也一致
	driftChanged     = "changed"      // 核集真的变了（同一资产内出现多套核集）
	driftSocConflict = "soc-conflict" // 核集一致，但声明过多个不同 SoC
	driftSingle      = "single"       // 只有一次可比较的采集
	driftUnknown     = "unknown"      // 一次可比较的采集都没有
)

// driftCapture 是一次采集里与「这台机器是什么硬件」有关的那几行。
type driftCapture struct {
	ReportID    string `json:"reportId"`
	CapturedAt  int64  `json:"capturedAtEpochMs"`
	Band        string `json:"band,omitempty"`
	Value       *int   `json:"value,omitempty"`
	Model       string `json:"model,omitempty"`
	Soc         string `json:"soc,omitempty"`
	CoreSet     string `json:"coreSet,omitempty"`
	Fingerprint string `json:"fingerprint,omitempty"`
	// TransitionFrom 是上一份可比较采集的指纹；只在核集真的变了的时候才填。
	TransitionFrom string `json:"transitionFrom,omitempty"`
}

type driftTransition struct {
	FromReport string `json:"fromReportId"`
	ToReport   string `json:"toReportId"`
	From       string `json:"from"`
	To         string `json:"to"`
	AtCaptured int64  `json:"atCapturedEpochMs"`
	At         string `json:"at"`
}

type assetDriftReport struct {
	Version      string            `json:"version"`
	AssetID      string            `json:"assetId"`
	Verdict      string            `json:"verdict"`
	VerdictText  string            `json:"verdictText"`
	Captures     []driftCapture    `json:"captures"`
	Transitions  []driftTransition `json:"transitions"`
	DeclaredSocs []string          `json:"declaredSocs"`
	SocMissing   int               `json:"socMissing"`
	Note         string            `json:"note"`
	// ScanLimit 是「一次最多读多少份」，Truncated 是「这次真的撞上了」。
	//
	// 两个都必须出现在响应里。没有它们，一份 200 份窗口的结论会被读成这份资产的
	// 全部历史：verdictText 里「全部 N 次可比较采集都一致」这句话就变成一张只覆盖
	// 最近 200 份的证书，而它会被复制进证据包的签名段（assetEvidence），
	// 也会被复盘复核接口当成「这把键下一台机器」的判据。
	ScanLimit int  `json:"scanLimit"`
	Truncated bool `json:"truncated"`
}

// driftCoreTokens 把 cpu.cpuParts 的两种真实写法拆成同一组 part id：
//   - `0x51:0x802×4 / 0x51:0x803×4`（归档里的「核心:part×数量 / …」写法）
//   - `0xd05+0xd0b+0xd44`（同一批 part 的简写）
//
// 不直接用 coreParts：它只按 "/" 与 "×" 切，遇到 "+" 会把整串丢掉——那会让指纹恒为空，
// 而空指纹看起来像「读不到」，把一次真实漂移悄悄变成 unknown。这是测试抓出来的。
func driftCoreTokens(value string) map[string]bool {
	out := make(map[string]bool, 8)
	normalized := strings.NewReplacer("/", " ", "\\", " ", "+", " ", ",", " ", "、", " ").Replace(value)
	for _, token := range strings.Fields(normalized) {
		if cut := strings.Index(token, "×"); cut >= 0 {
			token = token[:cut]
		}
		if cut := strings.LastIndex(token, ":"); cut >= 0 {
			token = token[cut+1:]
		}
		token = strings.ToLower(strings.TrimSpace(token))
		if corePartToken.MatchString(token) && corePartToken.FindString(token) == token {
			out[token] = true
		}
	}
	return out
}

// driftFingerprint 是「这台机器是什么硬件」的最小可比较形式：归一化核集。
// 只放实测通道，声明侧一律不进指纹（见文件头第 1 条）。
func driftFingerprint(coreSet string) string {
	parts := make([]string, 0, 8)
	for part := range driftCoreTokens(coreSet) {
		parts = append(parts, part)
	}
	sort.Strings(parts)
	return strings.Join(parts, "+")
}

// driftBuild 是纯函数：输入按任意顺序的采集，输出按时间排序的时间线、迁移与结论。
func driftBuild(assetID string, captures []driftCapture) assetDriftReport {
	sorted := append([]driftCapture(nil), captures...)
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i].CapturedAt != sorted[j].CapturedAt {
			return sorted[i].CapturedAt < sorted[j].CapturedAt
		}
		return sorted[i].ReportID < sorted[j].ReportID
	})

	transitions := make([]driftTransition, 0, 2)
	socSeen := make(map[string]bool, 4)
	cores := make(map[string]bool, 2)
	previous, previousID := "", ""
	comparable, socMissing := 0, 0
	for i := range sorted {
		fingerprint := driftFingerprint(sorted[i].CoreSet)
		sorted[i].Fingerprint = fingerprint
		if soc := strings.TrimSpace(sorted[i].Soc); soc != "" {
			socSeen[strings.ToLower(soc)] = true
		} else {
			socMissing++
		}
		if fingerprint == "" {
			// 读不到核集的采集参与时间线与 SoC 统计，但不参与迁移判断。
			continue
		}
		comparable++
		cores[fingerprint] = true
		if previous != "" && fingerprint != previous {
			sorted[i].TransitionFrom = previous
			transitions = append(transitions, driftTransition{
				FromReport: previousID,
				ToReport:   sorted[i].ReportID,
				From:       previous,
				To:         fingerprint,
				AtCaptured: sorted[i].CapturedAt,
				At:         romCapturedAt(sorted[i].CapturedAt),
			})
		}
		previous, previousID = fingerprint, sorted[i].ReportID
	}

	declared := make([]string, 0, len(socSeen))
	for soc := range socSeen {
		declared = append(declared, soc)
	}
	sort.Strings(declared)

	report := assetDriftReport{
		Version:      driftVersion,
		AssetID:      assetID,
		Captures:     sorted,
		Transitions:  transitions,
		DeclaredSocs: declared,
		SocMissing:   socMissing,
		Note: "指纹只用实测通道（归一化 CPU part 集合），声明侧单独统计——声明是自述，" +
			"伪装者最先改的就是它。读不到核集的采集仍留在时间线上，但不算一次迁移。",
	}
	switch {
	case comparable == 0:
		report.Verdict = driftUnknown
		report.VerdictText = "这份资产没有任何一次采集读到核集：所以「稳定」这个词在这里是无意义的，先把「采集能读到 cpuParts」这件事解决。"
	case comparable == 1:
		report.Verdict = driftSingle
		report.VerdictText = "这份资产只有一次读到核集的采集：所以它既不能证明稳定，也不能证明变化。多采一次才谈得上「同不同」。"
	case len(cores) > 1:
		report.Verdict = driftChanged
		report.VerdictText = fmt.Sprintf(
			"同一份资产内出现过 %d 套不同的实测核集：%s。物理设备的核集不会换，所以只有三种解释：这台机器换过主板；某次采集的核集被改写或伪造；或者同一个 installation key 被多台不同设备复用了（同一份 key 会把不同机器并进同一个资产）。线上已经见过第三种：同一资产下先后出现 SM-S911B 与 NE2213。先按时间顺序核对两次采集之间做过什么，再核对这些机器的安装标识是不是同一个。",
			len(cores), driftTransitionList(transitions))
	case len(declared) > 1:
		report.Verdict = driftSocConflict
		report.VerdictText = fmt.Sprintf(
			"实测核集全程一致（%s，共 %d 次采集），但声明过 %d 个不同的 SoC：%s。这说明硬件没动、说法在变——要么这台机器被反复改过 SoC 声明（伪装或厂商改包），要么这些报告本就不该归到同一个资产编号下。它不是「换过硬件」。",
			previous, comparable, len(declared), strings.Join(declared, " / "))
	default:
		report.Verdict = driftStable
		report.VerdictText = fmt.Sprintf(
			"全部 %d 次可比较采集的实测核集与 SoC 声明都一致（%s / %s）：所以这台机器在各个时间点上是同一套硬件、同一套说法。注意这只说明「硬件与 SoC 声明没变」，不说明每次采集都如实报告了别的通道。",
			comparable, previous, declared[0])
	}
	return report
}

func driftTransitionList(transitions []driftTransition) string {
	if len(transitions) == 0 {
		return "无可定位的迁移"
	}
	parts := make([]string, 0, len(transitions))
	for _, transition := range transitions {
		parts = append(parts, fmt.Sprintf("%s → %s（%s）", transition.From, transition.To, transition.At))
	}
	return strings.Join(parts, "；")
}

// driftDeclaredSoc 复用判定链的解析器（declaredSoc，顺序是 socModel → boardPlatform →
// cpu.hardware → board），不另写一套。用同一个解析器，才能保证「对比页说的 SoC」与
// 「漂移时间线说的 SoC」不会是两个不同的东西。
func driftDeclaredSoc(parameters []Parameter) string {
	get := func(key string) string {
		value, ok := availableParameter(parameters, key)
		if !ok {
			return ""
		}
		return value
	}
	id, _, _ := declaredSoc(get)
	return id
}

// driftCaptureOf 从一份报告里抽出时间线需要的那几行。
func driftCaptureOf(reportID string, report Report, score deviceScore) driftCapture {
	return driftCapture{
		ReportID:   reportID,
		CapturedAt: report.CapturedAt,
		Band:       score.Band,
		Value:      score.Value,
		Model:      report.Model,
		Soc:        driftDeclaredSoc(report.Parameters),
		CoreSet:    romParamValue(report.Parameters, "cpu.cpuParts"),
	}
}

// assetDrift 读这份资产最近 driftScanLimit 份活跃报告。这里刻意把 body 读进 Go 再用与
// 判定链相同的提取器解析，而不是在 SQL 里拼第二套 jsonb 路径：漂移结论必须和判定页对
// 同一份报告给出同一个 SoC 与核集，两套提取逻辑迟早会分叉。
//
// 旧注释在这里写着「单份资产的报告数是有界的（个位数到几十）」，并把它当成「不用截断」的
// 理由——那句话把**观察到的分布**当成了**不变量**。它现在已经改成：**这是一次有上限的
// 读取，撞上上限就报 truncated**（见 driftScanLimit 与 driftMarkTruncated）。
// driftDB 让 HTTP 处理器与证据包共用同一段读取逻辑（证据包的资产上下文必须和
// 漂移页看到的是同一份结论，否则签名签的是另一个东西）。
type driftDB interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

// loadAssetDrift 是漂移结论的唯一构造点。
func loadAssetDrift(ctx context.Context, db driftDB, assetID string) (assetDriftReport, error) {
	// 多取一行（driftScanLimit+1）：200 份和「还有第 201 份」是两种不同的事实，
	// 只取整 200 是分不出来的——这正是原来那版「limit 200 而没有 truncated」的形状。
	// id DESC 是并列时的确定性次序：被砍掉的是哪一份必须固定，否则同一次查询两次
	// 可以对「最老的那份」给出不同答案。
	rows, err := db.Query(ctx,
		`SELECT id,body FROM reports WHERE asset_id=$1::uuid AND trashed_at IS NULL
		 ORDER BY received_at DESC, id DESC LIMIT $2`,
		assetID, driftScanLimit+1)
	if err != nil {
		return assetDriftReport{}, err
	}
	defer rows.Close()
	captures := make([]driftCapture, 0, 8)
	for rows.Next() {
		var id string
		var report Report
		if scanErr := rows.Scan(&id, &report); scanErr != nil {
			// 返回的是 scanErr，不是外层那个此刻仍为 nil 的 err。
			// 旧写法 `return assetDriftReport{}, err` 在扫描失败时返回**成功**，
			// 上游拿到的是一份 Verdict 为空壳的报告——那会被读成「这台机器没有漂移」。
			return assetDriftReport{}, scanErr
		}
		score := buildDeviceScoreForFieldSet(report.Parameters, profileSignals(report.Parameters), report.CapturedAt, report.FieldSetVersion)
		captures = append(captures, driftCaptureOf(id, report, score))
	}
	if rows.Err() != nil {
		return assetDriftReport{}, rows.Err()
	}
	captures, truncated := driftScanCap(captures)
	report := driftBuild(assetID, captures)
	report.ScanLimit = driftScanLimit
	if truncated {
		report = driftMarkTruncated(report)
	}
	return report, nil
}

// driftScanCap 把取回的采集裁到分析上限，并回答「是不是还有更早的没读进来」。
//
// 独立成纯函数：截断是这一层唯一会**悄悄少给数据**的地方，它必须能被直接测到
// （构造 201 条），而不是靠一个真库——真库里的资产一旦超过 200 份，测起来就是
// 「先污染线上语料」。
func driftScanCap(captures []driftCapture) ([]driftCapture, bool) {
	if len(captures) <= driftScanLimit {
		return captures, false
	}
	return captures[:driftScanLimit], true
}

// driftMarkTruncated 把「只看了最近 N 份」写进**结论本身**，而不只是加一个字段。
//
// 只加布尔值是不够的：verdictText 是唯一会被复制进证据包签名段、又会被人直接读的那句话，
// 它里面「全部 N 次可比较采集都一致」在截断后是假的。字段可以被人忽略，句子不会。
func driftMarkTruncated(report assetDriftReport) assetDriftReport {
	report.Truncated = true
	report.Note += fmt.Sprintf(" 另外：这份资产有超过 %d 份活跃报告，上面只按接收时间读了最近 %d 份。"+
		"更早的采集没有参与核集与 SoC 声明的比较，所以 verdict 描述的是这个窗口，不是这份资产的全部历史。",
		driftScanLimit, driftScanLimit)
	report.VerdictText += fmt.Sprintf(" 注意：以上结论只覆盖最近 %d 份采集；更早的采集没有被读到，"+
		"所以「全部一致」只在这个窗口内成立。", driftScanLimit)
	return report
}

func (s server) assetDrift(w http.ResponseWriter, r *http.Request) {
	assetID := strings.TrimSpace(chi.URLParam(r, "id"))
	if assetID == "" {
		assetID = strings.TrimSpace(r.URL.Query().Get("asset"))
	}
	if !requestPattern.MatchString(assetID) {
		fail(w, 400, "invalid_asset_id")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	report, err := loadAssetDrift(ctx, s.db, assetID)
	if err != nil {
		fail(w, 503, "storage_unavailable")
		return
	}
	send(w, 200, report)
}
