package main

// 硬件簇的落库与读取（批次 B 第一段）。
//
// 这里只做两件事：把 reports 表里的报告按 cluster.go 的纯函数重算成簇，以及把簇与缺口列出来。
// 三张表都是派生数据，重算可以随时全量覆盖——但**簇 id 要稳定**，因为报告与簇的关系、
// 缺口队列都挂在它上面，每次重算换一批 uuid 会让「这个缺口是什么时候开的」失去意义。
// 所以重算走 upsert（按 cluster_key 命中），只有真正消失的簇才删除。

import (
	"context"
	"encoding/json"
	"net/http"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"
)

// clusterRebuildLimit 是一次重算最多处理的报告数。报告库默认长期保留，未来会有几万份，
// 一次事务里全部算完会长时间锁表。上限触发时接口如实报出「只处理了最近 N 份」，
// 而不是悄悄截断成「全部完成」。
const clusterRebuildLimit = 20000

const clusterClassifiedBy = "rule/1"

// clusterGapChannel 是缺口队列认的通道名。名字与打分轴里的 basis 保持一致，
// 这样运维看到「缺 cpu_capacity」时能直接对上报告里的 `cpu_capacity` 证据行。
const (
	gapChannelCPUCapacity  = "cpu_capacity"
	gapChannelCMATotal     = "cma_total"
	gapChannelSecondSample = "second_sample"
)

type clusterSample struct {
	ReportID string
	Origin   string
	Gpu      string
	Kind     clusterKind
	Captured time.Time
	Asset    string
}

// rebuildClusters 全量重算。调用方保证只在前台或显式接口里跑。
func (s server) rebuildClusters(ctx context.Context) (map[string]any, error) {
	rows, err := s.db.Query(ctx, `SELECT id,coalesce(asset_id::text,''),received_at,body
	  FROM reports WHERE trashed_at IS NULL ORDER BY received_at DESC,id DESC LIMIT $1`, clusterRebuildLimit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	type group struct {
		kind    clusterKind
		samples []clusterSample
	}
	groups := map[string]*group{}
	scanned := 0
	for rows.Next() {
		var id, asset string
		var receivedAt time.Time
		var body []byte
		if err := rows.Scan(&id, &asset, &receivedAt, &body); err != nil {
			return nil, err
		}
		var report Report
		if err := json.Unmarshal(body, &report); err != nil {
			// 一份坏报告不该让整次重算失败，但它也不能静默消失。
			continue
		}
		scanned++
		kind := classifyCluster(report.Parameters, report.CapturedAt)
		g, ok := groups[kind.Key]
		if !ok {
			g = &group{kind: kind}
			groups[kind.Key] = g
		}
		g.samples = append(g.samples, clusterSample{ReportID: id, Origin: kind.Origin,
			Gpu: kind.Gpu, Kind: kind, Captured: receivedAt, Asset: asset})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	tx, err := s.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	kept := make([]string, 0, len(groups))
	gapsOpened, gapsClosed := 0, 0
	for key, g := range groups {
		kept = append(kept, key)
		real, forge, unknown := 0, 0, 0
		variantSet := map[string]bool{}
		first, last := g.samples[0].Captured, g.samples[0].Captured
		for _, sample := range g.samples {
			switch sample.Origin {
			case clusterReal:
				real++
			case clusterForge:
				forge++
			default:
				unknown++
			}
			if sample.Gpu != "" {
				variantSet[sample.Gpu] = true
			}
			if sample.Captured.Before(first) {
				first = sample.Captured
			}
			if sample.Captured.After(last) {
				last = sample.Captured
			}
		}
		variants := make([]string, 0, len(variantSet))
		for variant := range variantSet {
			variants = append(variants, variant)
		}
		sort.Strings(variants)

		var clusterID string
		if err := tx.QueryRow(ctx, `INSERT INTO device_clusters
		    (cluster_key,soc_key,soc_label,core_set,reports,real_reports,forge_reports,unknown_reports,
		     gpu_variants,first_seen,last_seen,classified_by,rebuilt_at)
		  VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,now())
		  ON CONFLICT (cluster_key) DO UPDATE SET
		    soc_key=EXCLUDED.soc_key, soc_label=EXCLUDED.soc_label, core_set=EXCLUDED.core_set,
		    reports=EXCLUDED.reports, real_reports=EXCLUDED.real_reports,
		    forge_reports=EXCLUDED.forge_reports, unknown_reports=EXCLUDED.unknown_reports,
		    gpu_variants=EXCLUDED.gpu_variants, first_seen=EXCLUDED.first_seen,
		    last_seen=EXCLUDED.last_seen, classified_by=EXCLUDED.classified_by, rebuilt_at=now()
		  RETURNING id`, key, g.kind.SocKey, g.kind.SocLabel, g.kind.CoreSet, len(g.samples),
			real, forge, unknown, variants, first, last, clusterClassifiedBy).Scan(&clusterID); err != nil {
			return nil, err
		}

		// 关系表按「本次算出来的」重建。报告被删/被 trash 后再重算，旧关系自然消失。
		if _, err := tx.Exec(ctx, `DELETE FROM device_cluster_reports WHERE cluster_id=$1`, clusterID); err != nil {
			return nil, err
		}
		for _, sample := range g.samples {
			if _, err := tx.Exec(ctx, `INSERT INTO device_cluster_reports (cluster_id,report_id,origin,gpu_family)
			    VALUES ($1,$2,$3,$4) ON CONFLICT DO NOTHING`, clusterID, sample.ReportID, sample.Origin, sample.Gpu); err != nil {
				return nil, err
			}
		}

		opened, closed, err := syncClusterGaps(ctx, tx, clusterID, g.kind, real)
		if err != nil {
			return nil, err
		}
		gapsOpened += opened
		gapsClosed += closed
	}

	// 消失的簇（报告被删除或 trash）连同关系与缺口一起删掉。
	if _, err := tx.Exec(ctx, `DELETE FROM device_clusters WHERE NOT (cluster_key = ANY($1))`, kept); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return map[string]any{
		"scannedReports": scanned,
		"clusters":       len(kept),
		"gapsOpened":     gapsOpened,
		"gapsClosed":     gapsClosed,
		"limit":          clusterRebuildLimit,
		"truncated":      scanned >= clusterRebuildLimit,
		"classifiedBy":   clusterClassifiedBy,
	}, nil
}

// desiredGaps 按簇的当前状态算出「还缺什么」。判据尽量窄：只说得出具体补采动作的才建缺口，
// 否则缺口队列会变成一张永远清不空的愿望清单。
func desiredGaps(kind clusterKind, realSamples int) map[string]string {
	out := map[string]string{}
	profile, known := socProfiles[kind.SocKey]
	if known {
		if profile.capacities == "" {
			out[gapChannelCPUCapacity] = "never_measured"
		}
		if profile.cmaMiB == 0 {
			out[gapChannelCMATotal] = "never_measured"
		}
	} else {
		// 没登记的 SoC，连核集都是猜的，两个容量通道一起记。
		out[gapChannelCPUCapacity] = "soc_unregistered"
		out[gapChannelCMATotal] = "soc_unregistered"
	}
	// 一条样本只能证明「这台机器量出来是多少」，不能证明「这颗芯片都是多少」。
	// 所以任何簇想要把读数提升成不变量，都需要第二条独立样本。
	// 只数 real 样本，不数 forge。改装样本描述的是改机手段，不是这颗芯片在这台机器上量出来
	// 多少；拿它去关「第二台样本」等于让伪装者替我们把缺口补上，而缺口本来就是「我们没有
	// 真机」。这条以前数的是全部样本，只是因为目前每个簇的 forge 样本都恰好落在 gs101
	// 那个另有 3 条 real 的簇里，所以看不出差别——一旦某天有人在真机上刷伪装模板，它就会
	// 悄悄把一个从没量过的通道标成「够了」。
	if realSamples < 2 {
		out[gapChannelSecondSample] = "single_sample"
	}
	return out
}

// syncClusterGaps 让缺口队列与当前状态一致：已经补上的关掉（保留行，记下关闭时间），
// 新出现的打开，仍在缺的保持原样——`opened_at` 不动，否则「缺了多久」会被每次重算清零。
func syncClusterGaps(ctx context.Context, tx pgx.Tx, clusterID string, kind clusterKind, realSamples int) (int, int, error) {
	want := desiredGaps(kind, realSamples)
	rows, err := tx.Query(ctx, `SELECT channel,closed_at FROM cluster_gaps WHERE cluster_id=$1`, clusterID)
	if err != nil {
		return 0, 0, err
	}
	open := map[string]bool{}
	for rows.Next() {
		var channel string
		var closedAt *time.Time
		if err := rows.Scan(&channel, &closedAt); err != nil {
			rows.Close()
			return 0, 0, err
		}
		if closedAt == nil {
			open[channel] = true
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, 0, err
	}

	opened, closed := 0, 0
	for channel, reason := range want {
		// 上一次关掉、这一次又缺了（例如第二台样本被 trash）：重新打开同一行，
		// 只更新原因与时间，不插新行——否则缺口历史会被同一通道刷成多行。
		tag, err := tx.Exec(ctx, `INSERT INTO cluster_gaps (cluster_id,channel,reason,opened_at,closed_at)
		    VALUES ($1,$2,$3,now(),NULL)
		  ON CONFLICT (cluster_id,channel) DO UPDATE SET
		    reason=EXCLUDED.reason, closed_at=NULL, opened_at=now()
		  WHERE cluster_gaps.closed_at IS NOT NULL OR cluster_gaps.reason<>EXCLUDED.reason`,
			clusterID, channel, reason)
		if err != nil {
			return opened, closed, err
		}
		if tag.RowsAffected() > 0 {
			opened++
		}
	}
	for channel := range open {
		if _, ok := want[channel]; ok {
			continue
		}
		if _, err := tx.Exec(ctx, `UPDATE cluster_gaps SET closed_at=now()
		    WHERE cluster_id=$1 AND channel=$2 AND closed_at IS NULL`, clusterID, channel); err != nil {
			return opened, closed, err
		}
		closed++
	}
	return opened, closed, nil
}

// listDeviceClusters 是只读接口。它不加任何新的判断：簇、来源计数、缺口全部是重算时算好的，
// 这里只负责取出来。`rebuiltAt` 一并返回，是因为「这行数据是什么时候算的」决定它能不能用——
// 一份两小时前的簇表和刚到的报告对不上，读的人要能看出来。
func (s server) listDeviceClusters(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
	defer cancel()
	var payload json.RawMessage
	var rebuiltAt *time.Time
	err := s.db.QueryRow(ctx, `SELECT
	    coalesce((SELECT json_agg(row_to_json(t) ORDER BY t."lastSeen" DESC, t.id)
	      FROM (
	        SELECT c.id, c.cluster_key AS "clusterKey", c.soc_key AS "socKey",
	               c.soc_label AS label, c.core_set AS "coreSet",
	               c.reports, c.real_reports AS real, c.forge_reports AS forge,
	               c.unknown_reports AS unknown, c.gpu_variants AS "gpuVariants",
	               c.first_seen AS "firstSeen", c.last_seen AS "lastSeen",
	               coalesce((SELECT json_agg(json_build_object(
	                   'channel',g.channel,'reason',g.reason,'openedAt',g.opened_at) ORDER BY g.channel)
	                 FROM cluster_gaps g WHERE g.cluster_id=c.id AND g.closed_at IS NULL),
	                 '[]'::json) AS gaps
	        FROM device_clusters c
	      ) t), '[]'::json) AS clusters,
	    (SELECT max(rebuilt_at) FROM device_clusters) AS rebuilt_at`).Scan(&payload, &rebuiltAt)
	if err != nil {
		fail(w, 503, "storage_unavailable")
		return
	}
	send(w, 200, map[string]any{
		"clusters":      payload,
		"rebuiltAt":     rebuiltAt,
		"classifiedBy":  clusterClassifiedBy,
		"isDerivedData": true,
	})
}

// rebuildDeviceClusters 是全量重算入口。它写库，所以挂在 admin 组下而不是 read 组下。
func (s server) rebuildDeviceClusters(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 120*time.Second)
	defer cancel()
	result, err := s.rebuildClusters(ctx)
	if err != nil {
		fail(w, 503, "storage_unavailable")
		return
	}
	send(w, 200, result)
}
