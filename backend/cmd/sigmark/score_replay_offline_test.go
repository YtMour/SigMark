package main

// 离线重放：把归档报告的 body 喂给判定链，输出 id → 判定，用来做**判定口径改动的 A/B 对照**。
//
// ## 为什么不能用 HTTP 采集做 A/B
//
// 2026-12-07 试过一次：重建镜像、`docker compose up -d`、启动 4 秒后逐份取
// `/device-profile`，与改动前的快照对比。结果 5 份报告从 77/D 变成「100/A、覆盖率 0.81」，
// 而同一份代码再取两次又完全稳定。原因不是代码，是**采集本身**：容器重建的窗口里旧进程
// 还在应答，读到的是上一个版本的结论。更早那次快照里同一形状（100/A + 0.81）出现在 12 份
// 报告上，同样解释得通。
//
// 这类错误最坏的后果不是浪费时间，而是**把假读数当证据**：如果当时正好没有第二次采集，
// 结论就会写成「新规则让 5 台设备变干净了」。所以这里换一条路：不碰服务、不碰网络、
// 同一份输入跑两遍必然同结果。
//
// ## 怎么用
//
//	# 1) 导出一份输入（报告 body 的快照）
//	docker exec sigmark-lan-db-1 psql -U sigmark -d sigmark -A -t -c \
//	  "select json_agg(json_build_object('id', id, 'body', body) order by id) \
//	   from reports where trashed_at is null;" > backend/var/report-bodies.json
//	#    注意：PowerShell 的 `>` 会写成 UTF-16，必须用
//	#    [IO.File]::WriteAllText(path, text, [Text.UTF8Encoding]::new($false))
//
//	# 2) 改动前跑一次、改动后跑一次（同一份输入）
//	SIGMARK_REPLAY_IN=... SIGMARK_REPLAY_OUT=before.json go test ./cmd/sigmark -run TestScoreReplayOffline
//	# 3) 逐字段对比两份输出，用它当结论
//
// 没有设置环境变量时它会跳过，所以全量 `go test` 不受影响。
//
// ## 它不证明什么
//
// 重放证明的是「同一份归档输入下，判定口径改成什么样」，**不是**「真实设备会被判成什么样」。
// 采集端变了、字段集变了、登记表变了，都不在它的视野里。

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"testing"
)

type replayRow struct {
	ID   string          `json:"id"`
	Body json.RawMessage `json:"body"`
}

type replayVerdict struct {
	Value      *int     `json:"value"`
	Band       string   `json:"band"`
	Coverage   float64  `json:"coverage"`
	Deductions []string `json:"deductions"`
	// 缺口也要记：它不进分数，所以「分数没变」不足以说明判定文档没变。
	Gaps []string `json:"gaps"`
}

func TestScoreReplayOffline(t *testing.T) {
	in := os.Getenv("SIGMARK_REPLAY_IN")
	out := os.Getenv("SIGMARK_REPLAY_OUT")
	if in == "" || out == "" {
		t.Skip("需要 SIGMARK_REPLAY_IN / SIGMARK_REPLAY_OUT：这是一次测量的工具，不是常驻守卫")
	}
	raw, err := os.ReadFile(in)
	if err != nil {
		t.Fatalf("读输入：%v（那份导出是 UTF-8 吗？PowerShell 的 `>` 会写成 UTF-16）", err)
	}
	var rows []replayRow
	if err := json.Unmarshal(raw, &rows); err != nil {
		t.Fatalf("解析输入：%v", err)
	}
	if len(rows) == 0 {
		t.Fatal("输入里没有任何报告：空输入不能当作「零变化」")
	}
	result := map[string]replayVerdict{}
	for _, row := range rows {
		var doc Report
		if err := json.Unmarshal(row.Body, &doc); err != nil {
			t.Fatalf("%s: 解析报告：%v", row.ID, err)
		}
		// 与 device-profile / accuracy 端点同一条入口，不另写一份判定。
		score := buildDeviceScoreForFieldSet(doc.Parameters, profileSignals(doc.Parameters), doc.CapturedAt, doc.FieldSetVersion)
		deductions := []string{}
		for _, axis := range score.Axes {
			for _, deduction := range axis.Deductions {
				deductions = append(deductions, fmt.Sprintf("%s:%d", deduction.Code, deduction.Points))
			}
		}
		sort.Strings(deductions)
		gaps := []string{}
		for _, gap := range score.Undetermined {
			gaps = append(gaps, gap.Axis+":"+gap.Reason+":"+strings.Join(gap.Keys, ","))
		}
		sort.Strings(gaps)
		result[row.ID] = replayVerdict{Value: score.Value, Band: score.Band,
			Coverage: score.Coverage, Deductions: deductions, Gaps: gaps}
	}
	encoded, err := json.MarshalIndent(result, "", " ")
	if err != nil {
		t.Fatalf("编码：%v", err)
	}
	if err := os.WriteFile(out, encoded, 0o644); err != nil {
		t.Fatalf("写输出：%v", err)
	}
	t.Logf("replayed %d reports -> %s", len(result), out)
}

