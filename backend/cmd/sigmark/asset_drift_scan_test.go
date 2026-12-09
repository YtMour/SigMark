package main

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// 漂移读取的扫描失败必须变成 error，不能变成一份「成功」的空报告。
//
// ## 为什么这条属于「读失败 = 正常没有」那一类
//
// `loadAssetDrift` 的循环里原本写着：
//
//	if rows.Scan(&id, &report) != nil {
//	    return assetDriftReport{}, err   // ← 此刻 err 是 nil
//	}
//
// 于是列类型对不上（例如驱动那边 body 形状变了）时，函数**成功返回**一份
// Verdict 为空的报告。rom-review 的 driftStatus 因此会写 "reported"，而
// driftVerdict 是空串——读者看到的是「漂移这一项没有结论」，与「没有漂移」无从区分。
// 这比 500 更难查：没有任何一处报错。
func TestLoadAssetDriftScanFailureBecomesAnError(t *testing.T) {
	report, err := loadAssetDrift(context.Background(), failingScanDB{}, "11111111-1111-4111-8111-111111111111")
	if err == nil {
		t.Fatalf("扫描失败却返回了成功：%+v —— 空报告会被上游读成「没有漂移」", report)
	}
	if !strings.Contains(err.Error(), "scan failed") {
		t.Fatalf("错误被换掉了：%v（要透传扫描错误，才能查到是列类型的问题）", err)
	}
	if report.Verdict != "" {
		t.Fatalf("失败时不该产出判定：%+v", report)
	}
}

// failingScanDB 让 Query 成功、第一行 Scan 失败——这正是「驱动/列类型变了」的形状。
type failingScanDB struct{}

func (failingScanDB) Query(context.Context, string, ...any) (pgx.Rows, error) {
	return &failingScanRows{}, nil
}

type failingScanRows struct{ stepped bool }

func (r *failingScanRows) Close()                                       {}
func (r *failingScanRows) Err() error                                   { return nil }
func (r *failingScanRows) CommandTag() pgconn.CommandTag                { return pgconn.CommandTag{} }
func (r *failingScanRows) FieldDescriptions() []pgconn.FieldDescription { return nil }
func (r *failingScanRows) Values() ([]any, error)                       { return nil, nil }
func (r *failingScanRows) RawValues() [][]byte                          { return nil }
func (r *failingScanRows) Conn() *pgx.Conn                              { return nil }
func (r *failingScanRows) Next() bool {
	if r.stepped {
		return false
	}
	r.stepped = true
	return true
}
func (r *failingScanRows) Scan(...any) error {
	return errors.New("scan failed: cannot scan text into Report")
}
