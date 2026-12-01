package main

// 资产身份的第二维：安装键 + 实测核集指纹。
//
// 为什么需要第二维：安装键（UUID，存在 App 私有 prefs）是**可以被搬走的东西**。
// 把一份 /data 烘进 ROM 镜像、或者恢复一次整机备份，同一把键就出现在第二台机器上，
// 服务端按「键 → 资产」一对一映射，于是两台不同的机器被记成同一台。线上已经发生：
// 一个资产编号下混着 NE2213(SM8450)、SM-S911B(SM8550) 和更早的 Pixel 6 类采集。
//
// 这里刻意**不改变默认的资产归属**，只做三件事：把核集指纹作为证据记下来、把冲突算出来、
// 把「如果按指纹强拆会拆成几台」预演出来。理由是这样一条判据还不足以自动拆分：
// 换主板同样会让指纹变，而那正是漂移结论要报告的**同一台机器**的事件。
// 把「换主板」和「键被克隆」当成同一件事自动处理，等于用一个错误的自动化换掉一个正确的人工判断。
// 真拆分留给显式开关与人的决定，本文件只保证「证据不会消失」。

import (
	"context"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
)

const (
	// identityKeyPrefix：对外只回摘要前 8 位。完整摘要等于把键的指纹公开，
	// 而我们没有任何理由给调用方超过「能不能对上」所需的信息。
	identityKeyPrefix = 8

	identityVerdictSingle = "single"
	identityVerdictReused = "reused-across-hardware"
	identityVerdictSplit  = "already-split"
)

// identitySplitGroup 是一台「候选设备」：同一资产下指纹相同的一组采集。
type identitySplitGroup struct {
	Fingerprint string   `json:"fingerprint"`
	Reports     int      `json:"reports"`
	Models      []string `json:"models"`
	FirstSeen   string   `json:"firstSeen,omitempty"`
	LastSeen    string   `json:"lastSeen,omitempty"`
}

// identityKeyConflict 是「一把键下出现了几台机器」的结论。
type identityKeyConflict struct {
	KeyDigest   string               `json:"keyDigest"`
	AssetID     string               `json:"assetId"`
	Label       string               `json:"label,omitempty"`
	Reports     int                  `json:"reports"`
	Groups      []identitySplitGroup `json:"groups"`
	Verdict     string               `json:"verdict"`
	VerdictText string               `json:"verdictText"`
}

// identityStampText 把毫秒时间戳渲染成 RFC 3339；0 表示「没有采集时间」，返回空串而不是 1970。
func identityStampText(millis int64) string {
	if millis <= 0 {
		return ""
	}
	return time.UnixMilli(millis).UTC().Format(time.RFC3339)
}

func identityItoa(n int) string { return strconv.Itoa(n) }

// identityMaskDigest 只留前 8 位。
func identityMaskDigest(digest string) string {
	digest = strings.TrimSpace(digest)
	if len(digest) <= identityKeyPrefix {
		return digest
	}
	return digest[:identityKeyPrefix]
}

// identityGroupCaptures 把同一资产下的采集按实测核集指纹归组。
//
// 空指纹单独成组而不是丢掉：指纹为空说明这份采集根本没读到核集（字段集更旧、读取被拒），
// 把它并进任何一组都会凭空造出一个「同硬件」的假结论；单独成组才能让人看见「这几份没证据」。
func identityGroupCaptures(captures []driftCapture) []identitySplitGroup {
	type bucket struct {
		reports int
		models  map[string]bool
		firstAt int64
		lastAt  int64
	}
	buckets := make(map[string]*bucket, 2)
	for _, capture := range captures {
		key := capture.Fingerprint
		if key == "" {
			key = "(核集缺失)"
		}
		entry, ok := buckets[key]
		if !ok {
			entry = &bucket{models: map[string]bool{}}
			buckets[key] = entry
		}
		entry.reports++
		if model := strings.TrimSpace(capture.Model); model != "" {
			entry.models[model] = true
		}
		// 采集时间在报告里可能缺失（老字段集），缺失就不参与首末统计，
		// 而不是拿 0 当成「1970 年第一次采集」。
		if stamp := capture.CapturedAt; stamp > 0 {
			if entry.firstAt == 0 || stamp < entry.firstAt {
				entry.firstAt = stamp
			}
			if stamp > entry.lastAt {
				entry.lastAt = stamp
			}
		}
	}
	groups := make([]identitySplitGroup, 0, len(buckets))
	for fingerprint, entry := range buckets {
		models := make([]string, 0, len(entry.models))
		for model := range entry.models {
			models = append(models, model)
		}
		sort.Strings(models)
		groups = append(groups, identitySplitGroup{
			Fingerprint: fingerprint,
			Reports:     entry.reports,
			Models:      models,
			FirstSeen:   identityStampText(entry.firstAt),
			LastSeen:    identityStampText(entry.lastAt),
		})
	}
	// 稳定顺序：按采集数降序、指纹升序。让两次调用给出同一个顺序，
	// 否则「换个顺序就换个结论」的错觉会掩盖真正在变的东西。
	sort.SliceStable(groups, func(i, j int) bool {
		if groups[i].Reports != groups[j].Reports {
			return groups[i].Reports > groups[j].Reports
		}
		return groups[i].Fingerprint < groups[j].Fingerprint
	})
	return groups
}

// identityVerdictOf 是结论的唯一构造点。
func identityVerdictOf(groups []identitySplitGroup) (string, string) {
	hardware := 0
	for _, group := range groups {
		if group.Fingerprint != "(核集缺失)" {
			hardware++
		}
	}
	switch {
	case hardware >= 2:
		return identityVerdictReused, "同一把安装键下出现了 " + identityItoa(hardware) + " 套不同的实测核集：这不是同一台机器。键是从别的设备搬来的（镜像克隆、/data 烘焙或整机恢复），资产级漂移与复核结论会因此失真。"
	case hardware == 1:
		return identityVerdictSingle, "只有一套实测核集，键与硬件一致。"
	case len(groups) > 0:
		return identityVerdictSplit, "所有采集都没有核集：这一条无法判断，缺的是证据不是结论。"
	default:
		return identityVerdictSplit, "这把键下还没有活跃采集。"
	}
}

// identityConflicts 把「一把键 → 一个资产」的关系连同该资产的指纹分布一起读出来。
//
// 为什么逐资产调用 loadAssetDrift，而不是在 SQL 里另写一套 jsonb 提取：
// 冲突结论必须与漂移页、复核接口对同一份报告给出同一个核集。两套提取逻辑迟早会分叉，
// 而分叉的表现是「同一个资产在两个页面上是不同的机器数」，这种错没有人能一眼看出来。
// 资产数是个位到几十的量级，逐资产读是有界的。
func (s server) identityConflicts(ctx context.Context) ([]identityKeyConflict, error) {
	rows, err := s.db.Query(ctx, `
		SELECT coalesce(ai.digest,''), a.id, coalesce(a.label,'')
		FROM device_assets a LEFT JOIN asset_installations ai ON ai.asset_id=a.id
		ORDER BY a.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]identityKeyConflict, 0, 8)
	for rows.Next() {
		var digest, assetID, label string
		if err := rows.Scan(&digest, &assetID, &label); err != nil {
			return nil, err
		}
		drift, err := loadAssetDrift(ctx, s.db, assetID)
		if err != nil {
			return nil, err
		}
		groups := identityGroupCaptures(drift.Captures)
		verdict, text := identityVerdictOf(groups)
		if digest == "" {
			// 没有任何安装键却已有采集：这不是冲突，是「没有身份」，如实标注而不是塞个假的键摘要。
			digest = "(无安装键)"
		} else {
			digest = identityMaskDigest(digest)
		}
		out = append(out, identityKeyConflict{
			KeyDigest:   digest,
			AssetID:     assetID,
			Label:       label,
			Reports:     len(drift.Captures),
			Groups:      groups,
			Verdict:     verdict,
			VerdictText: text,
		})
	}
	return out, rows.Err()
}

// identitySplitPreview 预演「按指纹强拆会得到什么」，不改任何行。
func (s server) identitySplitPreview(ctx context.Context) (map[string]any, error) {
	conflicts, err := s.identityConflicts(ctx)
	if err != nil {
		return nil, err
	}
	assets := make([]map[string]any, 0, len(conflicts))
	var before, after int
	var affected []string
	for _, conflict := range conflicts {
		split := len(conflict.Groups)
		if split == 0 {
			split = 1
		}
		before++
		after += split
		if split > 1 {
			affected = append(affected, identityMaskDigest(conflict.AssetID))
		}
		assets = append(assets, map[string]any{
			"assetId":   conflict.AssetID,
			"keyDigest": conflict.KeyDigest,
			"reports":   conflict.Reports,
			"wouldBe":   split,
			"groups":    conflict.Groups,
		})
	}
	applied := false
	return map[string]any{
		"dryRun":       true,
		"applied":      applied,
		"assetsBefore": before,
		"assetsAfter":  after,
		"affected":     affected,
		"assets":       assets,
		"note":         "预演只读：默认归属不变。换主板同样会让核集指纹变化，那属于同一台机器的漂移，因此真拆分只在该资产被确认为键复用后由人决定。",
	}, nil
}

func (s server) assetIdentityConflicts(w http.ResponseWriter, r *http.Request) {
	conflicts, err := s.identityConflicts(r.Context())
	if err != nil {
		fail(w, 500, "asset_identity_unavailable")
		return
	}
	reused := make([]string, 0, 2)
	for _, conflict := range conflicts {
		if conflict.Verdict == identityVerdictReused {
			reused = append(reused, conflict.AssetID)
		}
	}
	send(w, 200, map[string]any{
		"keys":      conflicts,
		"reused":    reused,
		"scannedAt": time.Now().UTC().Format(time.RFC3339),
		"note":      "keyDigest 只回摘要前 8 位。verdict=reused-across-hardware 表示同一把安装键下出现了多套实测核集。",
	})
}

func (s server) assetIdentitySplitPreview(w http.ResponseWriter, r *http.Request) {
	preview, err := s.identitySplitPreview(r.Context())
	if err != nil {
		fail(w, 500, "asset_identity_unavailable")
		return
	}
	send(w, 200, preview)
}

func (s server) mountAssetIdentityRoutes(r chi.Router) {
	r.Get("/asset-identity/conflicts", s.assetIdentityConflicts)
	r.Get("/asset-identity/split-preview", s.assetIdentitySplitPreview)
}
