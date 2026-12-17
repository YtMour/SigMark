package main

// ROM 产物哈希绑定：让「这一版的结论」能指向「这一份产物」。
//
// 先说清能力边界，因为这个功能的诚实度全在边界上：
//
//   - App **读不到** ROM 包。ROM 是刷进设备的镜像，zip 不在手机上，App 也没有权限去读
//     一个根本没被安装的东西。所以 `system.romArtifactSha256` 永远是**声明**，不是观察。
//     字典里它的 observer 写成 DECLARED，源必须写清「谁声明的」，不允许伪装成某条路径的读取。
//   - 声明值绑不上任何密码学保证：我们能证明的是「这个人声称做实验用的是这份产物」，
//     不是「他确实用了」。真正的担保要落到构建流水线的签名，那是下一步。
//   - 但**它能抓自相矛盾**：同一份产物哈希，两份报告报出不同的 buildId / incremental，
//     至少有一份不是在它声称的那份产物上采的。这一类矛盾不需要信任任何第三方就能判。
//
// 所以这个端点交付的是「按产物聚合 + 一致性判定」，而不是「验证产物」。

import (
	"context"
	"errors"
	"log"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
)

// romArtifactFieldKey 是唯一的字段名。写成常量：这个 key 会出现在协议白名单、字典、
// 投影清单与 App 投影表四处，任何一处拼错都表现为「字段被静默丢弃」，而不是报错。
const romArtifactFieldKey = "system.romArtifactSha256"

// romArtifactPattern 只认 64 位小写十六进制。
// 接受大写会让同一份产物出现两种写法，聚合时就成了两条不同的产物。
var romArtifactPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

const (
	romArtifactVerdictConsistent = "consistent"     // 一份产物，一种 build 身份
	romArtifactVerdictConflict   = "build-conflict" // 一份产物，多种 build 身份
	romArtifactVerdictUnbound    = "no-artifact"    // 报告没声明产物哈希
	// 2026-12-08：把「没声明 build 身份」从「另一种身份」里拆出来。
	//
	// 旧实现把空的 buildId+incremental 当成**第二种身份**，于是：
	//   - 同一份产物的报告全都没报 buildId → 只有一条空身份 → 判 `consistent`，
	//     文案还是「产物与镜像是一致的」——**一条 build 读数都没有，却输出了正向结论**；
	//   - 一半报了、一半没报 → 两条身份 → 判 `build-conflict`，文案指控
	//     「至少有一份不是在它声称的那份产物上采集的」——**没声明不等于造假**。
	// 现在分开：没声明 → 不参与身份比较，但也不许冒充「一致」。
	romArtifactVerdictBuildSilent = "build-silent"  // 一份产物下没有任何 build 身份可对照
	romArtifactVerdictPartial     = "build-partial" // 一部分报告有身份且一致，另一部分没声明
)

// romArtifactBuild 是一份产物下出现过的 build 身份。
type romArtifactBuild struct {
	BuildID     string `json:"buildId"`
	Incremental string `json:"incremental,omitempty"`
	Release     string `json:"release,omitempty"`
	Reports     int    `json:"reports"`
}

// romArtifactGroup 是一份被声明过的 ROM 产物。
type romArtifactGroup struct {
	Sha256      string             `json:"sha256"`
	Reports     int                `json:"reports"`
	Assets      int                `json:"assets"`
	Models      []string           `json:"models,omitempty"`
	Builds      []romArtifactBuild `json:"builds"`
	Verdict     string             `json:"verdict"`
	VerdictText string             `json:"verdictText"`
	FirstSeen   string             `json:"firstSeen,omitempty"`
	LastSeen    string             `json:"lastSeen,omitempty"`
}

// romArtifactCapture 是从一份报告里抽出来的、判定所需的全部信息。
type romArtifactCapture struct {
	ReportID    string
	AssetID     string
	Model       string
	Sha256      string
	BuildID     string
	Incremental string
	Release     string
	CapturedAt  time.Time
}

// romArtifactGroups 把报告折成「按产物分组」的形状。纯函数：不碰库，测试直接喂数据。
//
// 排序是刻意的：报告多的产物在前，其次按哈希。人看这个页面时第一个问题是
// 「哪一份产物用得最多」，而不是「哪一份字母序靠前」。
func romArtifactGroups(captures []romArtifactCapture) []romArtifactGroup {
	type bucket struct {
		reports map[string]bool
		assets  map[string]bool
		models  map[string]bool
		builds  map[string]*romArtifactBuild
		first   time.Time
		last    time.Time
	}
	buckets := map[string]*bucket{}
	for _, capture := range captures {
		if capture.Sha256 == "" {
			continue
		}
		item, ok := buckets[capture.Sha256]
		if !ok {
			item = &bucket{
				reports: map[string]bool{}, assets: map[string]bool{},
				models: map[string]bool{}, builds: map[string]*romArtifactBuild{},
			}
			buckets[capture.Sha256] = item
		}
		if capture.ReportID != "" {
			item.reports[capture.ReportID] = true
		}
		if capture.AssetID != "" {
			item.assets[capture.AssetID] = true
		}
		if capture.Model != "" {
			item.models[capture.Model] = true
		}
		// build 身份用 buildId + incremental 一起做键：有些 ROM 只改 incremental，
		// 只按 buildId 折会把它当成同一版，从而漏掉「产物没变而镜像变了」这种情况。
		buildKey := capture.BuildID + "\x00" + capture.Incremental
		build, ok := item.builds[buildKey]
		if !ok {
			build = &romArtifactBuild{BuildID: capture.BuildID, Incremental: capture.Incremental, Release: capture.Release}
			item.builds[buildKey] = build
		}
		build.Reports++
		if item.first.IsZero() || (!capture.CapturedAt.IsZero() && capture.CapturedAt.Before(item.first)) {
			item.first = capture.CapturedAt
		}
		if item.last.IsZero() || capture.CapturedAt.After(item.last) {
			item.last = capture.CapturedAt
		}
	}

	out := make([]romArtifactGroup, 0, len(buckets))
	for sha, item := range buckets {
		group := romArtifactGroup{
			Sha256:  sha,
			Reports: len(item.reports),
			Assets:  len(item.assets),
			Models:  sortedKeys(item.models),
			Builds:  make([]romArtifactBuild, 0, len(item.builds)),
		}
		for _, build := range item.builds {
			group.Builds = append(group.Builds, *build)
		}
		// build 身份按报告数降序，其次按 buildId：先看用得最多的那个，才能判断
		// 「多数派是正常版本」还是「每一份都只出现过一次」。
		sort.Slice(group.Builds, func(i, j int) bool {
			if group.Builds[i].Reports != group.Builds[j].Reports {
				return group.Builds[i].Reports > group.Builds[j].Reports
			}
			if group.Builds[i].BuildID != group.Builds[j].BuildID {
				return group.Builds[i].BuildID < group.Builds[j].BuildID
			}
			return group.Builds[i].Incremental < group.Builds[j].Incremental
		})
		group.Verdict, group.VerdictText = romArtifactVerdictOf(group.Builds)
		if !item.first.IsZero() {
			group.FirstSeen = item.first.UTC().Format(time.RFC3339)
		}
		if !item.last.IsZero() {
			group.LastSeen = item.last.UTC().Format(time.RFC3339)
		}
		out = append(out, group)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Reports != out[j].Reports {
			return out[i].Reports > out[j].Reports
		}
		return out[i].Sha256 < out[j].Sha256
	})
	return out
}

// romArtifactVerdictOf 判「同一份产物下出现了几种 build 身份」。
//
// 判定标准只有一条：**多于一种（且都是真的声明过身份）就是矛盾**。这里不做「差得不多就算同一版」的宽容——
// 产物哈希相同意味着字节相同，字节相同却报出两种 buildId，只能说明采集不在这份产物上。
// 反过来，多种产物各自只有一种 build 身份是完全正常的：那是刷了很多版。
//
// 「没声明」与「声明了另一种」必须分开（2026-12-08 修正）：
//   - 全都没声明 → `build-silent`：这里不是「一致」，是「没比过」；
//   - 一部分有身份且一致、一部分没声明 → `build-partial`：说清有多少份没声明；
//   - 有两种以上**声明过的**身份 → `build-conflict`：这才是矛盾。
func romArtifactVerdictOf(builds []romArtifactBuild) (string, string) {
	if len(builds) == 0 {
		return romArtifactVerdictUnbound, "这份产物下还没有可用作对照的 build 身份。"
	}
	declared := make([]romArtifactBuild, 0, len(builds))
	silent := 0
	for _, build := range builds {
		if strings.TrimSpace(build.BuildID) == "" && strings.TrimSpace(build.Incremental) == "" {
			silent += build.Reports
			continue
		}
		declared = append(declared, build)
	}
	switch {
	case len(declared) == 0:
		return romArtifactVerdictBuildSilent,
			"这份产物下的报告都没有声明 build 身份，因此没有任何东西可作对照——" +
				"这里不是「一致」，是「没比过」。"
	case len(declared) == 1 && silent == 0:
		return romArtifactVerdictConsistent,
			"所有报告都指向同一个 build 身份，产物与镜像是一致的。"
	case len(declared) == 1:
		return romArtifactVerdictPartial,
			"声明了 build 身份的报告都指向同一份（" + declared[0].BuildID + "），" +
				"但另有 " + strconv.Itoa(silent) + " 份报告没有声明 build 身份。" +
				"没声明的那几份既不算一致，也不构成矛盾——它们什么都没说。"
	default:
		return romArtifactVerdictConflict,
			"同一份产物哈希下出现了 " + strconv.Itoa(len(declared)) +
				" 种 build 身份。字节相同的产物不该报出不同的 buildId / incremental，" +
				"至少有一份报告不是在它声称的那份产物上采集的。"
	}
}

func sortedKeys(set map[string]bool) []string {
	out := make([]string, 0, len(set))
	for key := range set {
		if strings.TrimSpace(key) != "" {
			out = append(out, key)
		}
	}
	sort.Strings(out)
	return out
}

// loadRomArtifactCaptures 从库里取「真机、未删除」报告里声明的产物哈希与 build 身份。
//
// 只取真机（origin='real'）：伪造来源的报告不该参与「同一份产物是否自相矛盾」的判断，
// 否则一个人灌十份假报告就能把 verdict 推成 conflict，把真结论淹掉。
func (s server) loadRomArtifactCaptures(ctx context.Context) ([]romArtifactCapture, []string, error) {
	rows, err := s.db.Query(ctx, `
		WITH src AS MATERIALIZED (
			-- 数组先物化：jsonb_array_elements 在 FROM 里是 ValuePerCall SRF，每输出一个元素
			-- 就重新求值实参，同一份 TOAST body 会被 detoast 约 200 次/报告。
			SELECT r.id::text AS id, coalesce(r.asset_id::text,'') AS asset_id,
			       coalesce(r.body->>'model','') AS model,
			       coalesce(r.body->'parameters','[]'::jsonb) AS docs,
			       r.received_at
			  FROM reports r
			 WHERE r.trashed_at IS NULL
			   AND EXISTS (SELECT 1 FROM device_cluster_reports dcr
			                WHERE dcr.report_id = r.id AND dcr.origin = 'real')
		)
		SELECT id, asset_id, model,
		       coalesce(max(CASE WHEN p->>'group'='system' AND p->>'key'=$1 AND coalesce(p->>'status','')='AVAILABLE'
		                         THEN coalesce(p->>'value','') END),'') AS artifact,
		       coalesce(max(CASE WHEN p->>'group'='system' AND p->>'key'='buildId' THEN p->>'value' END),''),
		       coalesce(max(CASE WHEN p->>'group'='system' AND p->>'key'='incremental' THEN p->>'value' END),''),
		       coalesce(max(CASE WHEN p->>'group'='system' AND p->>'key'='release' THEN p->>'value' END),''),
		       received_at
		  FROM src
		 CROSS JOIN LATERAL jsonb_array_elements(src.docs) p
		 WHERE jsonb_typeof(p) = 'object'
		 GROUP BY id, asset_id, model, received_at
		 ORDER BY received_at DESC`, strings.TrimPrefix(romArtifactFieldKey, "system."))
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	out := make([]romArtifactCapture, 0, 128)
	for rows.Next() {
		var capture romArtifactCapture
		if err := rows.Scan(&capture.ReportID, &capture.AssetID, &capture.Model, &capture.Sha256,
			&capture.BuildID, &capture.Incremental, &capture.Release, &capture.CapturedAt); err != nil {
			return nil, nil, err
		}
		out = append(out, capture)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}

	// 未声明产物的报告单独计数：它们的数量决定这条功能现在「有没有东西可看」。
	unbound := make([]string, 0, 8)
	for _, capture := range out {
		if strings.TrimSpace(capture.Sha256) == "" {
			unbound = append(unbound, capture.ReportID)
		}
	}
	return out, unbound, nil
}

// romArtifacts 是这一层的 HTTP 入口。
func (s server) romArtifacts(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	captures, unbound, err := s.loadRomArtifactCaptures(ctx)
	if err != nil {
		// 记到 stderr：这个端点只有一条查询，失败原因不写出来就只能靠猜。
		log.Printf("rom-artifacts query failed: %v", err)
		fail(w, 503, "storage_unavailable")
		return
	}
	groups := romArtifactGroups(captures)

	// 顶层计数是给人第一眼看「这条通道有没有在用」的：
	// 全是 0 说明还没人声明产物哈希，而不是「一切正常」。
	bound := 0
	for _, capture := range captures {
		if strings.TrimSpace(capture.Sha256) != "" {
			bound++
		}
	}
	conflicts := 0
	for _, group := range groups {
		if group.Verdict == romArtifactVerdictConflict {
			conflicts++
		}
	}
	// 波2：real/forge 分显。上面的 reportsTotal 只数 origin='real' 的声明（G6 记名残余：
	// 实验台的 forge 声明不抬计数）——不分显的话，「withArtifact=0」读起来像没人用过，
	// 实际可能是一堆 forge 声明在闸门外排队。分显让残余自己说话。
	originSplit, splitErr := s.romArtifactOriginSplit(ctx)
	if splitErr != nil {
		log.Printf("rom-artifacts origin split failed: %v", splitErr)
		originSplit = map[string]int{"error": 1}
	}
	send(w, 200, map[string]any{
		"schema":              "sigmark-rom-artifacts/1",
		"field":               romArtifactFieldKey,
		"reportsTotal":        len(captures),
		"reportsWithArtifact": bound,
		"reportsWithout":      len(unbound),
		"artifacts":           len(groups),
		"conflicts":           conflicts,
		"originSplit":         originSplit,
		"items":               groups,
		"note": "romArtifactSha256 是声明值，不是 App 读到的。" +
			"它能绑住「结论属于哪份产物」，也能抓「同一份产物报出不同 buildId」这种自相矛盾，" +
			"但它证明不了采集者真的用了那份产物。" +
			"originSplit 按报告簇来源分显声明数（一份报告簇跨来源时两边都计）：" +
			"real 进上面的计数与 verdict，其余在闸门外。",
	})
}

// romArtifactOriginSplit 数「声明过产物哈希」的报告按簇来源的分布。
// 与主查询同一口径（未删除、AVAILABLE、值非空），只是不挂 origin='real' 闸。
func (s server) romArtifactOriginSplit(ctx context.Context) (map[string]int, error) {
	rows, err := s.db.Query(ctx, `
		WITH src AS MATERIALIZED (
			SELECT r.id AS rid,
			       coalesce(r.body->'parameters','[]'::jsonb) AS docs
			  FROM reports r
			 WHERE r.trashed_at IS NULL
		)
		SELECT coalesce(nullif(dcr.origin,''),'unknown') AS origin, count(DISTINCT src.rid)
		  FROM src
		 CROSS JOIN LATERAL jsonb_array_elements(src.docs) p
		 LEFT JOIN device_cluster_reports dcr ON dcr.report_id = src.rid
		 WHERE jsonb_typeof(p) = 'object'
		   AND p->>'group' = 'system' AND p->>'key' = $1
		   AND coalesce(p->>'status','') = 'AVAILABLE'
		   AND coalesce(p->>'value','') <> ''
		 GROUP BY 1`, strings.TrimPrefix(romArtifactFieldKey, "system."))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var origin string
		var count int
		if err := rows.Scan(&origin, &count); err != nil {
			return nil, err
		}
		out[origin] = count
	}
	return out, rows.Err()
}

func (s server) mountRomArtifactRoutes(r chi.Router) {
	r.Get("/rom-artifacts", s.romArtifacts)
}

var errRomArtifactUnavailable = errors.New("rom artifact binding unavailable")
