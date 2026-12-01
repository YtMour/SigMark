package main

import (
	"strings"
	"testing"
)

// 查询形状守卫：这几条 SQL 的慢不是「索引没建」，而是 jsonb_array_elements 在 FROM 里
// 属于 ValuePerCall SRF —— 每输出一个元素就重新求值实参表达式，同一份被压进 TOAST 的
// body 会被 detoast 约 200 次/报告。实测代价：core-families 851ms、repository-stats 2.2s、
// rom-artifacts 165ms。修法统一是「先把数组物化进 MATERIALIZED CTE」。
//
// 这条测试不测性能（性能靠实测），只防一种回归：有人整理 SQL 时把 MATERIALIZED 删掉
// —— 那不会报错，只会让页面重新慢回一两秒，而没人会立刻发现。
func TestJSONExpansionQueriesMaterialiseTheArrayFirst(t *testing.T) {
	cases := []struct {
		name string
		sql  string
		mark string
	}{
		{"core-families", coreFamilySQL, "MATERIALIZED"},
		{"repository-stats", repositoryStatsSQL, "params AS MATERIALIZED"},
	}
	for _, item := range cases {
		if !strings.Contains(item.sql, item.mark) {
			t.Errorf("%s 的 SQL 丢了 %q：数组会被逐元素重复求值，端点会慢一到两个数量级",
				item.name, item.mark)
		}
		// 反过来的形状：直接对 body->'parameters' 开 SRF，就是慢查询的原始形态。
		if strings.Contains(item.sql, "jsonb_array_elements(coalesce(r.body->'parameters'") {
			t.Errorf("%s 又直接在 body->'parameters' 上开 SRF 了，必须先物化", item.name)
		}
	}
}
