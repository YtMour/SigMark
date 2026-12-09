package main

// 硬件簇的落库与读取（批次 B 第一段）。
//
// ## 这个文件现在负责什么
//
// 它只剩两件事：把 reports 表里的报告重算成簇并**写库**，以及把簇与缺口读出来。
// 分簇、指纹、机型期望值、缺口判据在 cluster_store_build.go——那一半是纯函数，没有库也能
// 自证；这一半碰 `s.db`，它的正确性只能靠「SQL 逐字不变」来保证，所以这里**一行 SQL 的
// 文本、参数顺序都没动**，只是把它们从 177 行的函数体里搬到各自命名的阶段函数里。
//
// ## 事务边界（重构前后完全一致，改这里要特别小心）
//
//  1. 读报告在事务**外**：一次 SELECT 就够，不该占着写事务去做长扫描；
//  2. `Begin` 之后一直到 `Commit`，所有写操作都在**同一个事务**里：簇、关系、期望值、缺口
//     四张表必须同生同死——半提交的样子是「簇计数已经更新、缺口还是上一轮的」，
//     那种状态没有任何接口能读得懂；
//  3. 任何一步出错就 `return nil, err`，交给 `defer tx.Rollback(ctx)` 全撤；
//  4. 消失的簇在**写循环之后、Commit 之前**删（看 pruneVanishedClusters 的注释）。
//
// ## 为什么簇 id 要稳定
//
// 三张表都是派生数据，重算可以随时全量覆盖——但簇 id 不能换，因为报告与簇的关系、
// 缺口队列都挂在它上面，每次重算换一批 uuid 会让「这个缺口是什么时候开的」失去意义。
// 所以重算走 upsert（按 cluster_key 命中），只有真正消失的簇才删除。

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
)

// clusterRebuildLimit 是一次重算最多处理的报告数。报告库默认长期保留，未来会有几万份，
// 一次事务里全部算完会长时间锁表。上限触发时接口如实报出「只处理了最近 N 份」，
// 而不是悄悄截断成「全部完成」。
const clusterRebuildLimit = 20000

const clusterClassifiedBy = "rule/1"

// clusterGroup 是一个簇键下累计到的样本。samples 至少一条——它只在第一条样本 append 时
// 被创建，所以后面 summarizeClusterGroup 可以直接取 samples[0]。
type clusterGroup struct {
	kind    clusterKind
	samples []clusterSample
}

// clusterRead 是「读取」这一阶段的全部产物：按簇键分好组的样本，以及成功解析的报告数
// （scanned 是「读进来了几份」，它不等于数据库里的报告总数，limit 截断时靠它报 truncated）。
type clusterRead struct {
	groups  map[string]*clusterGroup
	scanned int
}

// readClusterGroups 是阶段一（读取）：把最近 clusterRebuildLimit 份未回收报告读出来，
// 每条走纯函数 clusterSampleOf 变成样本并按簇键归组。
//
// 它故意不接收事务：这段在 Begin 之前跑完，事务持有时间因此只覆盖写，不覆盖扫描。
// 报告形状坏掉（json.Unmarshal 失败）时只跳过那一份——一份坏报告不该让整次重算失败，
// 但它也不能静默消失，所以 scanned 只数成功的那些，接口因此能看出「读到的比预期少」。
func (s server) readClusterGroups(ctx context.Context) (clusterRead, error) {
	out := clusterRead{groups: map[string]*clusterGroup{}}
	rows, err := s.db.Query(ctx, `SELECT id,coalesce(asset_id::text,''),received_at,body
	  FROM reports WHERE trashed_at IS NULL ORDER BY received_at DESC,id DESC LIMIT $1`, clusterRebuildLimit)
	if err != nil {
		return clusterRead{}, err
	}
	defer rows.Close()

	for rows.Next() {
		var id, asset string
		var receivedAt time.Time
		var body []byte
		if err := rows.Scan(&id, &asset, &receivedAt, &body); err != nil {
			return clusterRead{}, err
		}
		sample, ok := clusterSampleOf(id, asset, receivedAt, body)
		if !ok {
			continue
		}
		out.scanned++
		group, exists := out.groups[sample.Kind.Key]
		if !exists {
			group = &clusterGroup{kind: sample.Kind}
			out.groups[sample.Kind.Key] = group
		}
		group.samples = append(group.samples, sample)
	}
	if err := rows.Err(); err != nil {
		return clusterRead{}, err
	}
	return out, nil
}

// rebuildClusters 全量重算。调用方保证只在前台或显式接口里跑。
//
// 这个函数现在只当**编排**：读（事务外）→ 写（一个事务）→ 收尾。每一段各在自己的函数里，
// 顺序与拆分前逐行一致，所以失败时的回滚范围和提交时机也没有变。
func (s server) rebuildClusters(ctx context.Context) (map[string]any, error) {
	read, err := s.readClusterGroups(ctx)
	if err != nil {
		return nil, err
	}

	tx, err := s.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	kept := make([]string, 0, len(read.groups))
	gapsOpened, gapsClosed, totalExpectations := 0, 0, 0
	for key, group := range read.groups {
		kept = append(kept, key)
		opened, closed, expectations, err := writeClusterGroup(ctx, tx, key, group)
		if err != nil {
			return nil, err
		}
		gapsOpened += opened
		gapsClosed += closed
		totalExpectations += expectations
	}

	// 消失的簇（报告被删除或 trash）连同关系与缺口一起删掉。放在写循环之后：
	// kept 必须已经装齐本轮所有簇键，否则会把刚写完的簇也删掉。
	if err := pruneVanishedClusters(ctx, tx, kept); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return rebuildResult(read.scanned, len(kept), gapsOpened, gapsClosed, totalExpectations), nil
}

// rebuildResult 是重算的回执。抽出来只为让 rebuildClusters 停在 70 行以内——
// 这个 map 的键是对外契约，散落在长函数尾部时最容易在拆分中被漏掉一个。
func rebuildResult(scanned, clusters, gapsOpened, gapsClosed, expectations int) map[string]any {
	return map[string]any{
		"scannedReports": scanned,
		"clusters":       clusters,
		"gapsOpened":     gapsOpened,
		"gapsClosed":     gapsClosed,
		"expectations":   expectations,
		"limit":          clusterRebuildLimit,
		"truncated":      scanned >= clusterRebuildLimit,
		"classifiedBy":   clusterClassifiedBy,
	}
}

// writeClusterGroup 是阶段四（落库）的单元：把一个簇的四张表更新到与本轮样本一致。
// 它在调用方的事务里跑，不自己 Begin/Commit——这是「一个事务做完全部」这条语义的落点，
// 拆成小函数时唯一要守住的就是**没有人在中间偷偷提交**。
//
// 返回 (新开的缺口, 关掉的缺口, 该簇的期望值条数)，由编排函数累加。
func writeClusterGroup(ctx context.Context, tx pgx.Tx, key string, group *clusterGroup) (int, int, int, error) {
	stats := summarizeClusterGroup(group.samples)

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
	  RETURNING id`, key, group.kind.SocKey, group.kind.SocLabel, group.kind.CoreSet, len(group.samples),
		stats.Real, stats.Forge, stats.Unknown, stats.Variants, stats.First, stats.Last,
		clusterClassifiedBy).Scan(&clusterID); err != nil {
		return 0, 0, 0, err
	}

	if err := replaceClusterReports(ctx, tx, clusterID, group.samples); err != nil {
		return 0, 0, 0, err
	}

	// 机型级期望值：只吃 real 样本，按 model|device 归并。
	models := buildModelExpectations(group.samples)
	if err := writeModelExpectations(ctx, tx, clusterID, models); err != nil {
		return 0, 0, 0, err
	}

	opened, closed, err := syncClusterGaps(ctx, tx, clusterID, models, stats.Real, capacityReadable(models))
	if err != nil {
		return 0, 0, 0, err
	}
	// 期望值条数取写库后的实数而不是 len(models)：两者本该相等，但读回来的是「库里真的有几条」，
	// 那才是回执该报的东西。数不出来不算错（拆分前就是这个处理），所以错误被忽略。
	expectations, _ := expectationCount(ctx, tx, clusterID)
	return opened, closed, expectations, nil
}

// replaceClusterReports 关系表按「本次算出来的」重建。报告被删/被 trash 后再重算，
// 旧关系自然消失——这比逐条 diff 简单，也不会留下一份需要人工比对的关系表。
func replaceClusterReports(ctx context.Context, tx pgx.Tx, clusterID string, samples []clusterSample) error {
	if _, err := tx.Exec(ctx, `DELETE FROM device_cluster_reports WHERE cluster_id=$1`, clusterID); err != nil {
		return err
	}
	for _, sample := range samples {
		if _, err := tx.Exec(ctx, `INSERT INTO device_cluster_reports (cluster_id,report_id,origin,gpu_family)
		    VALUES ($1,$2,$3,$4) ON CONFLICT DO NOTHING`, clusterID, sample.ReportID, sample.Origin, sample.Gpu); err != nil {
			return err
		}
	}
	return nil
}

// pruneVanishedClusters 是阶段五（收尾）：删掉本轮没出现的簇。
// 用 `NOT (cluster_key = ANY($1))` 而不是「先删全部再插」——后者会换掉簇 id，
// 缺口队列上的 opened_at 就全废了。
func pruneVanishedClusters(ctx context.Context, tx pgx.Tx, kept []string) error {
	_, err := tx.Exec(ctx, `DELETE FROM device_clusters WHERE NOT (cluster_key = ANY($1))`, kept)
	return err
}

// syncClusterGaps 让缺口队列与当前状态一致：已经补上的关掉（保留行，记下关闭时间），
// 新出现的打开，仍在缺的保持原样——`opened_at` 不动，否则「缺了多久」会被每次重算清零。
func syncClusterGaps(ctx context.Context, tx pgx.Tx, clusterID string, models []modelExpectation, realSamples int, capacityReadable bool) (int, int, error) {
	want := desiredGaps(models, realSamples, capacityReadable)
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
		    reason=EXCLUDED.reason, closed_at=NULL,
		    -- opened_at 只在「从关到开」时重置。还缺着的时候只换了 reason（例如某条样本被
		    -- trash 让缺口从「需要硬件」变成「单次采样」）不该把 opened_at 清零：
		    -- 那会把「这条缺口已经挂了三个月」改写成「今天才发现」。
		    opened_at=CASE WHEN cluster_gaps.closed_at IS NOT NULL THEN now()
		                   ELSE cluster_gaps.opened_at END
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

// writeModelExpectations 落库机型级期望值。按 cluster_id + model_key upsert：
// 「这台机器量出来多少」一旦成立就长期成立，重算不该刷新它的 measured_at，
// 否则「这条期望值是什么时候量的」会跟着重算时间漂移。
func writeModelExpectations(ctx context.Context, tx pgx.Tx, clusterID string, models []modelExpectation) error {
	keys := make([]string, 0, len(models))
	for _, model := range models {
		keys = append(keys, model.Key)
		// nil 切片会被驱动当成 NULL，而这一列是 NOT NULL。空的意思是「没有矛盾」，
		// 必须写成空数组——两者在数据库里不是同一件事。
		if model.Conflicts == nil {
			model.Conflicts = []string{}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO device_expectations
		    (cluster_id,model_key,model,device,soc_key,core_set,gpu_family,capacities,cma_mib,samples,conflicts)
		  VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)
		  ON CONFLICT (cluster_id,model_key) DO UPDATE SET
		    model=EXCLUDED.model, device=EXCLUDED.device, soc_key=EXCLUDED.soc_key,
		    core_set=EXCLUDED.core_set, gpu_family=EXCLUDED.gpu_family,
		    capacities=EXCLUDED.capacities, cma_mib=EXCLUDED.cma_mib,
		    samples=EXCLUDED.samples, conflicts=EXCLUDED.conflicts`,
			clusterID, model.Key, model.Model, model.Device, model.SocKey, model.CoreSet,
			model.Gpu, model.Capacities, model.CmaMiB, model.Samples, model.Conflicts); err != nil {
			return err
		}
	}
	// 被删掉/被 trash 的报告让某个机型消失时，它的期望值也要跟着消失。
	if _, err := tx.Exec(ctx, `DELETE FROM device_expectations
	    WHERE cluster_id=$1 AND NOT (model_key = ANY($2))`, clusterID, keys); err != nil {
		return err
	}
	return nil
}

func expectationCount(ctx context.Context, tx pgx.Tx, clusterID string) (int, error) {
	var n int
	err := tx.QueryRow(ctx, `SELECT count(*) FROM device_expectations WHERE cluster_id=$1`, clusterID).Scan(&n)
	return n, err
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
	                 '[]'::json) AS gaps,
	               coalesce((SELECT json_agg(json_build_object(
	                   'model',e.model,'device',e.device,'socKey',e.soc_key,
	                   'coreSet',e.core_set,'capacities',e.capacities,'cmaMiB',e.cma_mib,
	                   'samples',e.samples,'conflicts',e.conflicts,'measuredAt',e.measured_at)
	                   ORDER BY e.model_key)
	                 FROM device_expectations e WHERE e.cluster_id=c.id),
	                 '[]'::json) AS expectations
	        FROM device_clusters c
	      ) t), '[]'::json) AS clusters,
	    (SELECT max(rebuilt_at) FROM device_clusters) AS rebuilt_at`).Scan(&payload, &rebuiltAt)
	if err != nil {
		fail(w, 503, "storage_unavailable")
		return
	}
	// 「这张表比库里旧多少」和簇内容一起返回，读者就不用自己去比 rebuiltAt 与最新收到的报告。
	// 数不出来不算错：陈旧提示是附加信息，为它让整个接口 503 是本末倒置。
	// 但「数不出来」必须留下痕迹：stalenessChecked=false + staleReports=null + 一句「未知」，
	// 否则它和「真的不旧」（0 + 空 hint）长得一模一样。
	stale, staleErr := s.staleClusterReports(ctx)
	if staleErr != nil {
		log.Printf("cluster staleness check failed (list): %v", staleErr)
	}
	send(w, 200, clusterListBody(payload, rebuiltAt, clusterStalenessOf(stale, staleErr)))
}

// clusterListBody 组装只读接口的响应。
//
// 抽成函数是为了让「stalenessChecked / staleReports=null / staleHint」真的在响应里——
// 只在测试里手拼一份 map，等于只测了那份手拼的 map。
func clusterListBody(payload json.RawMessage, rebuiltAt *time.Time, staleness clusterStaleness) map[string]any {
	return map[string]any{
		"clusters":         payload,
		"rebuiltAt":        rebuiltAt,
		"staleReports":     staleness.Reports,
		"staleHint":        staleness.Hint,
		"stalenessChecked": staleness.Checked,
		"classifiedBy":     clusterClassifiedBy,
		"isDerivedData":    true,
	}
}

// rebuildDeviceClusters 是全量重算入口。它写库，所以挂在 admin 组下而不是 read 组下。
func (s server) rebuildDeviceClusters(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 120*time.Second)
	defer cancel()
	result, err := s.rebuildClusters(ctx)
	if err != nil {
		// 一次重算失败必须留痕。以前这里只回 503，日志里什么都没有，
		// 排查时只能靠猜——「接口说存储不可用」和「我们的 SQL 写错了」看起来一样。
		log.Printf("cluster rebuild failed: %v", err)
		fail(w, 503, "storage_unavailable")
		return
	}
	send(w, 200, result)
}
