package main

// 分页口径的行为锁。
//
// 背景（2026-11-27 → 28）：报告列表接口曾经把每页写死成 30 份、没有 page size 参数，
// 后台只能看到最新的 30 份，其余报告「存在但翻不到」。第一批真机采集把库推到 49 份，
// 这件事才暴露出来。修法是把 limit 变成参数，并把「第 X–Y / 共 N」交给服务端算：
// 客户端用页码 × 每页条数自己乘出来的位置，会在一份新报告到达后整体偏一格。

import (
	"net/http/httptest"
	"strconv"
	"testing"
)

func TestPageLimitDefaultsToFifty(t *testing.T) {
	req := httptest.NewRequest("GET", "/api/admin/reports", nil)
	limit, ok := pageLimit(httptest.NewRecorder(), req)
	if !ok || limit != 50 {
		t.Fatalf("limit = %d,%v, want 50,true: the old constant of 30 was the defect", limit, ok)
	}
}

func TestPageLimitAcceptsTheOfferedSizes(t *testing.T) {
	for _, want := range []int{30, 50, 100, 200} {
		req := httptest.NewRequest("GET", "/api/admin/reports?limit="+strconv.Itoa(want), nil)
		got, ok := pageLimit(httptest.NewRecorder(), req)
		if !ok || got != want {
			t.Fatalf("limit=%d → %d,%v", want, got, ok)
		}
	}
}

// 中间值也要接受：20 是排版决定，不是错误。把排版选择变成一个 400 会逼客户端去猜白名单。
func TestPageLimitAcceptsASizeBetweenTheOfferedOnes(t *testing.T) {
	req := httptest.NewRequest("GET", "/api/admin/reports?limit=20", nil)
	got, ok := pageLimit(httptest.NewRecorder(), req)
	if !ok || got != 20 {
		t.Fatalf("limit=20 → %d,%v, want 20,true", got, ok)
	}
}

// 超过上限必须拒绝，而不是悄悄截断：截断会让「共 N 份」和实际返回条数说法不一。
func TestPageLimitRejectsOutOfRange(t *testing.T) {
	for _, raw := range []string{"0", "-1", "201", "500", "abc", "1.5"} {
		req := httptest.NewRequest("GET", "/api/admin/reports?limit="+raw, nil)
		rec := httptest.NewRecorder()
		if limit, ok := pageLimit(rec, req); ok {
			t.Fatalf("limit=%q accepted as %d, want 400", raw, limit)
		}
		if rec.Code != 400 {
			t.Fatalf("limit=%q status = %d, want 400", raw, rec.Code)
		}
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	digits := ""
	for n > 0 {
		digits = string(rune('0'+n%10)) + digits
		n /= 10
	}
	return digits
}
