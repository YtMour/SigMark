package main

// 静默截断审计（编解码器族端点）：`limit 200` 而没有 total/truncated。
//
// ## 为什么这比「少给几条记录」严重
//
// 这个端点存在的唯一理由是抓一种判据：**同一台机器不该出现两种互斥的编解码器族**。
// 它靠「多份报告放在一起」才成立，而读取有上限。窗口外的报告看不见时，结论会退回
// `single-family`——响应里没有任何一个字说「我只看了 200 份」。也就是说：
// **一个少给了数据的窗口，输出的是「干净」。**
//
// 三条断言缺一不可：
//  1. 正好 N 条时不许报截断（否则标记变成噪音，读者学会忽略它）；
//  2. N+1 条时必须报截断，且说清「只看了最近 N 份、更早的没比较」；
//  3. 窗口内本身有冲突时，截断不许把那条冲突压掉（标记不是免罪符）。

import (
	"strconv"
	"strings"
	"testing"
)

// codecFamilyScanDocs 按「新 → 旧」顺序造报告（与查询的 received_at DESC 一致）。
// 前 newest 份用 qti，其余用 exynos。
func codecFamilyScanDocs(newest int, family string, older int, olderFamily string) []Report {
	docs := make([]Report, 0, newest+older)
	for i := 0; i < newest; i++ {
		docs = append(docs, Report{Parameters: scoreFixture(map[string]string{
			"media.avcDecoder": family, "system.model": "NE2213"}, nil)})
	}
	for i := 0; i < older; i++ {
		docs = append(docs, Report{Parameters: scoreFixture(map[string]string{
			"media.avcDecoder": olderFamily, "system.model": "Pixel 6"}, nil)})
	}
	return docs
}

func TestCodecFamilyScanIsSilentExactlyAtTheLimit(t *testing.T) {
	docs := codecFamilyScanDocs(codecFamilyScanLimit, "c2.qti.avc.decoder", 0, "")
	result := codecFamilyScan("asset-limit", docs)
	if result.Truncated {
		t.Fatalf("正好 %d 条就报截断：标记会变成噪音，读者学会忽略它 → %+v", codecFamilyScanLimit, result)
	}
	if result.Note != "" {
		t.Fatalf("没有截断却写了截断说明：%q", result.Note)
	}
	if result.Scanned != codecFamilyScanLimit || result.ScanLimit != codecFamilyScanLimit {
		t.Fatalf("scanned=%d scanLimit=%d，想要两个都是 %d", result.Scanned, result.ScanLimit, codecFamilyScanLimit)
	}
}

// 这一条是整个文件的存在理由：201 份，最新 200 份是 qti，最早那份是 exynos。
// 修之前：verdict = single-family，响应里没有一个字说明少读了。
// 修之后：仍然 single-family（窗口内确实只有一族），但 truncated=true 且 note 点名了窗口。
func TestCodecFamilyScanMarksTheTwoHundredAndFirstReport(t *testing.T) {
	docs := codecFamilyScanDocs(codecFamilyScanLimit, "c2.qti.avc.decoder", 1, "c2.exynos.h264.decoder")
	if len(docs) != codecFamilyScanLimit+1 {
		t.Fatalf("夹具造了 %d 份，想要 %d", len(docs), codecFamilyScanLimit+1)
	}
	result := codecFamilyScan("asset-more", docs)
	if !result.Truncated {
		t.Fatalf("第 %d 份没被报出来：调用方会把这台机器读成「只有一族」 → %+v",
			codecFamilyScanLimit+1, result)
	}
	if result.Verdict != "single-family" || result.Conflicting {
		t.Fatalf("窗口内确实只有一族，verdict 不该变（那不是这次修的东西）→ %+v", result)
	}
	if result.Scanned != codecFamilyScanLimit {
		t.Fatalf("scanned=%d，想要 %d（被比较的份数，不是被取回的份数）", result.Scanned, codecFamilyScanLimit)
	}
	for _, fragment := range []string{
		strconv.Itoa(codecFamilyScanLimit), // 上限本身
		"更早",                               // 哪一段没读到
		"看不见",                              // 这个缺口的后果
	} {
		if !strings.Contains(result.Note, fragment) {
			t.Fatalf("截断说明缺 %q：%q", fragment, result.Note)
		}
	}
}

// 反向护栏：截断不许把窗口内已经存在的冲突压掉。
// 「报了截断」不是「结论可以不成立」的许可证。
func TestCodecFamilyScanStillReportsAConflictInsideTheWindow(t *testing.T) {
	docs := codecFamilyScanDocs(1, "c2.exynos.h264.decoder", codecFamilyScanLimit, "c2.qti.avc.decoder")
	result := codecFamilyScan("asset-both", docs)
	if !result.Truncated {
		t.Fatal("201 份没有被判成截断")
	}
	if !result.Conflicting || result.Verdict != "conflicting-families" {
		t.Fatalf("窗口内就有两种族，却被截断标记盖住了 → %+v", result)
	}
}

// 上限必须是查询参数。把 200 写回 SQL 的那天，「还有第 201 份」就永远不可判定
// （取回条数恒等于上限），truncated 会变成一个永远为 false 的字段——比没有这个字段更糟：
// 它看起来守卫着这件事。
func TestCodecFamilySQLTakesTheScanLimitAsAParameter(t *testing.T) {
	sql := strings.ToLower(codecFamilySQL)
	if !strings.HasSuffix(strings.TrimSpace(sql), "limit $2") {
		t.Fatalf("LIMIT 必须是 $2（参数），实际结尾：%q", strings.TrimSpace(sql))
	}
	if strings.Contains(sql, strconv.Itoa(codecFamilyScanLimit)) {
		t.Fatalf("SQL 里又出现了字面量 %d：截断将永远不可判定 → %q", codecFamilyScanLimit, sql)
	}
	if !strings.Contains(sql, "order by received_at desc, id desc") {
		t.Fatalf("缺少确定性次序：被砍掉的是哪一份必须固定 → %q", sql)
	}
}
