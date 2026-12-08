package main

import (
	"encoding/json"
	"os"
	"testing"
)

// 判定路径的基准：一份真实报告打多少次分、每次多久。
//
// 为什么要有它：优化前必须先有数字。这个仓库上一次「性能优化」是 dev-loop 那 12.5x，
// 而判定本身从来没量过——只量过端点（75 份 0.18s，约 2.4ms/份），
// 但没量过「这份时间花在哪」。
//
// 用真实快照做输入，不用合成 fixture：合成数据的参数条数往往比真实报告少一半，
// 会让「线性扫参数」这类开销在基准里消失。

func loadBenchmarkReports(b *testing.B) []Report {
	b.Helper()
	raw, err := os.ReadFile("../../var/report-bodies.json")
	if err != nil {
		b.Skip("没有快照文件，跳过")
	}
	var payload []struct {
		ID   string `json:"id"`
		Body Report `json:"body"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		b.Fatalf("快照解析失败：%v", err)
	}
	docs := make([]Report, 0, len(payload))
	for _, item := range payload {
		docs = append(docs, item.Body)
	}
	return docs
}

// BenchmarkScoreReportDocument 量「一份报告 → 一份判定」的完整成本。
func BenchmarkScoreReportDocument(b *testing.B) {
	docs := loadBenchmarkReports(b)
	if len(docs) == 0 {
		b.Skip("没有样本")
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = scoreReportDocument(docs[i%len(docs)])
	}
}

// BenchmarkParameterLookup 单独量「按 key 找参数」这一件事。
//
// 判定链里每份报告要按 key 找参数几十次（每加一条判据就多几次），
// 而当前实现是**线性扫描**全部参数行。这个基准就是为了看它值不值得优化。
func BenchmarkParameterLookup(b *testing.B) {
	docs := loadBenchmarkReports(b)
	if len(docs) == 0 {
		b.Skip("没有样本")
	}
	doc := docs[0]
	keys := []string{
		"system.buildId", "system.device", "system.model", "system.product",
		"cpu.hardware", "runtime.glesVendor", "runtime.glesRenderer",
		"runtime.openGlEs", "runtime.glesProbeVersion",
		"display.resolution", "display.refresh", "display.visibleDisplays",
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		for _, key := range keys {
			_ = parameterValue(doc.Parameters, key)
		}
	}
}