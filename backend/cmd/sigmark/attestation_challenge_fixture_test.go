package main

import (
	"context"
	"fmt"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// 独立 schema 的测试服务器：每个用例一个 schema，跑真的 schema.sql（与进程启动同一份 embed），
// 结束时 DROP SCHEMA CASCADE。这样并行不撞、重复跑不留脏数据、真实报告库一行不碰。
//
// 与 cluster_gaps_db_test.go 的做法一致，但那个 fixture 绑着簇的业务字段，
// 这里只需要「一个能跑 schema.sql 的 server」，所以单独写一份最小的。
var challengeSchemaSeq atomic.Uint64

func newTestServer(ctx context.Context, t *testing.T, dsn string) (*server, func(), error) {
	t.Helper()
	schema := fmt.Sprintf("challenge_test_%d_%d", time.Now().UnixNano(), challengeSchemaSeq.Add(1))

	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return nil, nil, err
	}
	if _, err := admin.Exec(ctx, `CREATE SCHEMA `+schema); err != nil {
		admin.Close()
		return nil, nil, err
	}

	// search_path 只指这个 schema，绝不能留 public：schema.sql 用 CREATE TABLE IF NOT EXISTS，
	// 一旦 search_path 里还有 public，同名表会让建表静默跳过，插入就写进真库了。
	pool, err := pgxpool.New(ctx, dsn+"&search_path="+schema)
	if err != nil {
		_, _ = admin.Exec(ctx, `DROP SCHEMA `+schema+` CASCADE`)
		admin.Close()
		return nil, nil, err
	}
	if _, err := pool.Exec(ctx, `SET search_path = `+schema); err != nil {
		pool.Close()
		admin.Close()
		return nil, nil, err
	}

	ddl, err := os.ReadFile("schema.sql")
	if err != nil {
		pool.Close()
		admin.Close()
		return nil, nil, err
	}
	if _, err := pool.Exec(ctx, string(ddl)); err != nil {
		pool.Close()
		admin.Close()
		return nil, nil, err
	}

	cleanup := func() {
		pool.Close()
		_, _ = admin.Exec(context.Background(), `DROP SCHEMA `+schema+` CASCADE`)
		admin.Close()
	}
	return &server{db: pool}, cleanup, nil
}
