package main

import (
	"strings"
	"testing"
	"time"
)

// 陈旧判据本身要能被单独验证：它的价值是「该不该提醒」，不是「重算跑没跑」。
func TestClusterStalenessSentence(t *testing.T) {
	if got := clusterStalenessSentence(0); got != "" {
		t.Fatalf("不陈旧时不该有提示，得到 %q", got)
	}
	if got := clusterStalenessSentence(-3); got != "" {
		t.Fatalf("负数是脏数据，不该变成提示，得到 %q", got)
	}
	got := clusterStalenessSentence(2)
	if !strings.Contains(got, "簇表比库里的报告旧") {
		t.Fatalf("提示必须点明是哪张表旧了，得到 %q", got)
	}
	// 只说「旧了」不够：读者需要知道计数缺了东西，否则会把缺当零。
	if !strings.Contains(got, "暂不包含") {
		t.Fatalf("提示必须说明计数暂不包含新报告，得到 %q", got)
	}
}

// 计数逻辑必须真在库上验：received_at 与 captured_at 的区别、回收站里的报告算不算，
// 这两条只有 SQL 能回答。用例复用 cluster_gaps_db_test.go 的隔离 schema——
// 那份夹具已经会拒绝指向生产库的 DSN，这里不重复一遍防呆。
func TestStaleClusterReportsAgainstPostgres(t *testing.T) {
	f := newClusterGapsFixture(t)
	ctx := f.ctx
	s := f.srv

	// 空库：没有簇表，陈旧数为 0——不是「全都旧」，是「还没算过」。
	// 这两件事的处置不同：没算过要人去点第一次，旧了该自动跟上。
	if stale, err := s.staleClusterReports(ctx); err != nil {
		t.Fatalf("空库计数失败: %v", err)
	} else if stale != 0 {
		t.Fatalf("空库应该算 0（从未重算），得到 %d", stale)
	}

	base := time.Now().UTC().Add(-2 * time.Hour).Truncate(time.Second)
	insert := func(id string, received time.Time, trashed bool) {
		t.Helper()
		trashedAt := "NULL"
		if trashed {
			trashedAt = "now()"
		}
		if _, err := f.pool.Exec(ctx, `INSERT INTO reports (id, batch, request_id, body, received_at, trashed_at)
		  VALUES ($1,'t',$2,$3::jsonb,$4::timestamptz,`+trashedAt+`)`,
			id, id, `{"fieldSetVersion":29}`, received); err != nil {
			t.Fatalf("插报告 %s 失败: %v", id, err)
		}
	}

	insert("11111111-1111-1111-1111-111111111111", base, false)
	if _, err := s.rebuildClusters(ctx); err != nil {
		t.Fatalf("首次重算失败: %v", err)
	}
	if stale, err := s.staleClusterReports(ctx); err != nil {
		t.Fatalf("计数失败: %v", err)
	} else if stale != 0 {
		t.Fatalf("刚重算完不该有陈旧报告，得到 %d", stale)
	}

	// 把重算时间往前挪：模拟「簇表是两小时前算的」，此时旧报告不该算陈旧。
	if _, err := f.pool.Exec(ctx, `UPDATE device_clusters SET rebuilt_at=$1::timestamptz`,
		base.Add(time.Minute)); err != nil {
		t.Fatalf("回填 rebuilt_at 失败: %v", err)
	}
	if stale, err := s.staleClusterReports(ctx); err != nil {
		t.Fatalf("计数失败: %v", err)
	} else if stale != 0 {
		t.Fatalf("比簇表更早入库的报告不算陈旧，得到 %d", stale)
	}

	// 新到一份 + 回收站里一份：只有前者算陈旧。
	insert("22222222-2222-2222-2222-222222222222", base.Add(90*time.Minute), false)
	insert("33333333-3333-3333-3333-333333333333", base.Add(95*time.Minute), true)
	if stale, err := s.staleClusterReports(ctx); err != nil {
		t.Fatalf("计数失败: %v", err)
	} else if stale != 1 {
		t.Fatalf("只有新到那 1 份算陈旧（回收站里的不算），得到 %d", stale)
	}

	// 重算之后必须自己归零——否则「陈旧」就成了永远挂着的标语。
	if _, err := s.rebuildClusters(ctx); err != nil {
		t.Fatalf("再次重算失败: %v", err)
	}
	if stale, err := s.staleClusterReports(ctx); err != nil {
		t.Fatalf("计数失败: %v", err)
	} else if stale != 0 {
		t.Fatalf("重算之后不该再有陈旧报告，得到 %d", stale)
	}

	// ② 上传路径的支路：nudgeClusters 是异步的，所以这里等它，而不是假设它已经做完。
	// 把簇表再弄旧一次，然后只调 nudge——不经过任何 HTTP 上传，测的正是「写完报告后
	// 那句调用有没有真的把派生数据拉回最新」。
	if _, err := f.pool.Exec(ctx, `UPDATE device_clusters SET rebuilt_at=$1::timestamptz`,
		base.Add(time.Minute)); err != nil {
		t.Fatalf("回填 rebuilt_at 失败: %v", err)
	}
	if stale, err := s.staleClusterReports(ctx); err != nil || stale == 0 {
		t.Fatalf("准备条件失败：应先有陈旧报告，得到 %d / %v", stale, err)
	}
	// server 是值类型，nudgeClusters 用它的 db 池；这里直接调同一个实例的方法。
	s.nudgeClusters("test")
	deadline := time.Now().Add(10 * time.Second)
	for {
		stale, err := s.staleClusterReports(ctx)
		if err != nil {
			t.Fatalf("计数失败: %v", err)
		}
		if stale == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("nudgeClusters 10 秒内没有把簇表拉回最新，陈旧仍有 %d 份", stale)
		}
		time.Sleep(100 * time.Millisecond)
	}
}
