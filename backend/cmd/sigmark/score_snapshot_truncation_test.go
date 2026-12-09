package main

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
)

// 快照的截断方向：`{"all":true}` 是 `received_at ASC` + `LIMIT 1000`，
// 撞上上限时被砍掉的是**最新**的报告。
//
// ## 为什么这条比「多条测试」重要
//
// 这个端点的用途是做**判决口径改动的 A/B**：同一份代码跑两次，比对输出。撞上上限时
// 旧响应只给一个 `n`，运维读到的是「全量复算过了」，实际算的是一批旧数据——
// 于是「新口径没让任何一份改变」这句话，是在**最不可能变的那一批**上得出的。
// 台账 N 类：验证方法自身在骗人。
//
// ## 这里钉的三件事
//
//  1. 上限多取一行（`limit+1`），否则「正好这么多」与「被截断」分不开；
//  2. 排序方向仍是 ASC（**不许**被顺手改成 DESC：那会换掉复算口径里的「同一批」），
//     但方向必须写进响应与 note，让读者知道丢的是最新的一端；
//  3. 没截断时 note 为空——恒存在的好消息会被读成装饰。

// 探测查询必须多取一行，并且上限与方向都要能被逐字核对。
func TestScoreSnapshotProbeTakesOneExtraRow(t *testing.T) {
	allQuery, allArgs := scoreSnapshotProbe(nil)
	idsQuery, idsArgs := scoreSnapshotProbe([]string{"11111111-1111-4111-8111-111111111111"})

	if len(allArgs) != 1 || len(idsArgs) != 2 {
		t.Fatalf("参数个数不对：all=%v ids=%v", allArgs, idsArgs)
	}
	// 上限是**参数**，不是 SQL 文本里的字面量：写死的那一天，改常量而忘改文本，
	// 截断判定会永远为假，而没有任何东西会报错。
	probe := scoreSnapshotMaxReports + 1
	if got, ok := allArgs[0].(int); !ok || got != probe {
		t.Fatalf("all 的上限参数 = %v，想要 %d（必须多取一行）", allArgs[0], probe)
	}
	if got, ok := idsArgs[1].(int); !ok || got != probe {
		t.Fatalf("ids 的上限参数 = %v，想要 %d（必须多取一行）", idsArgs[1], probe)
	}
	if strings.Contains(allQuery, strconv.Itoa(scoreSnapshotMaxReports)) ||
		strings.Contains(idsQuery, strconv.Itoa(scoreSnapshotMaxReports)) {
		t.Fatalf("SQL 里出现了字面量上限 %d：截断将永远不可判定（all=%q ids=%q）",
			scoreSnapshotMaxReports, allQuery, idsQuery)
	}

	// 方向：仍然是 ASC，且两个形状一致。改成 DESC 等于换掉「同一批报告」。
	for name, query := range map[string]string{"all": allQuery, "ids": idsQuery} {
		if !strings.Contains(query, "order by received_at, id") {
			t.Fatalf("%s 的排序不再是 received_at, id（ASC）——那会换掉两次快照可比的前提：%q", name, query)
		}
		for _, forbidden := range []string{"desc", "DESC"} {
			if strings.Contains(query, forbidden) {
				t.Fatalf("%s 的排序被改成了 DESC：方向属于既有复算口径，不是修 bug 能顺手改的东西：%q",
					name, query)
			}
		}
	}
}

// 撞上上限：必须说出「这是最早的 N 份，最新的没算」，而不是安静地少给报告。
func TestScoreSnapshotTruncationNamesTheNewestAsMissing(t *testing.T) {
	scan := scoreSnapshotScanOf(false, scoreSnapshotMaxReports+1, scoreSnapshotMaxReports)
	if !scan.Truncated {
		t.Fatal("取回 1001 行却没判成截断：被砍掉的第 1001 份会静默消失")
	}
	if scan.ScanLimit != scoreSnapshotMaxReports {
		t.Fatalf("scanLimit = %d，想要 %d", scan.ScanLimit, scoreSnapshotMaxReports)
	}
	if !strings.Contains(scan.OrderedBy, "asc") {
		t.Fatalf("orderedBy = %q，没有把方向写出来——读者无从判断丢的是哪一端", scan.OrderedBy)
	}
	for _, needle := range []string{
		"最早",                                  // 窗口里是哪一批
		"最新",                                  // 丢的是哪一端
		"没有算",                                 // 不能只说「截断」，要说清后果
		strconv.Itoa(scoreSnapshotMaxReports), // 上限是多少
	} {
		if !strings.Contains(scan.Note, needle) {
			t.Fatalf("note 里缺少 %q：%q", needle, scan.Note)
		}
	}
	// 反向：这句话不许被读成「全量」。
	if strings.Contains(scan.Note, "全量") && !strings.Contains(scan.Note, "不是") {
		t.Fatalf("note 把截断说成了全量：%q", scan.Note)
	}
}

// 没撞上上限：不给「截断」噪音。正好等于上限时**不是**截断——
// 只有多取到的那一行才能证明「还有更多」。
func TestScoreSnapshotExactLimitIsNotTruncation(t *testing.T) {
	for _, fetched := range []int{0, 1, scoreSnapshotMaxReports} {
		scan := scoreSnapshotScanOf(false, fetched, scoreSnapshotMaxReports)
		if scan.Truncated {
			t.Fatalf("取回 %d 行被判成截断：标记会变成噪音，读者学会忽略它", fetched)
		}
		if scan.Note != "" {
			t.Fatalf("没截断却附了一句话：%q（恒存在的好消息会被读成装饰）", scan.Note)
		}
	}
}

// ids 形状撞上限：丢失的是「请求里的某些 id 没有结果」，不是「库里没有这些报告」。
func TestScoreSnapshotIDTruncationSaysNoResult(t *testing.T) {
	scan := scoreSnapshotScanOf(true, scoreSnapshotMaxReports+1, scoreSnapshotMaxReports)
	if !scan.Truncated {
		t.Fatal("ids 形状没有判成截断")
	}
	if !strings.Contains(scan.Note, "没有结果") || !strings.Contains(scan.Note, "不是") {
		t.Fatalf("ids 截断没有说清「没算」与「库里没有」的区别：%q", scan.Note)
	}
	if scan.Note == scoreSnapshotScanOf(false, scoreSnapshotMaxReports+1, scoreSnapshotMaxReports).Note {
		t.Fatal("两种请求形状用了同一句截断说明：读者分不清自己丢的是什么")
	}
}

// 响应体（handler 真正发出去的那张 map）必须带上这几个字段。
// 只测纯函数的话，handler 忘了把 scan 写进响应，全部守卫照样绿——
// 所以这里调的是 handler 自己用的那个组装函数，不是测试里手抄的一份。
func TestScoreSnapshotResponseCarriesTheScanEnvelope(t *testing.T) {
	scan := scoreSnapshotScanOf(false, scoreSnapshotMaxReports+1, scoreSnapshotMaxReports)
	raw, err := json.Marshal(scoreSnapshotBody([]scoreSnapshotRow{}, scan))
	if err != nil {
		t.Fatalf("序列化失败：%v", err)
	}
	for _, want := range []string{
		`"truncated":true`, `"scanLimit":1000`, `"orderedBy":"received_at asc, id asc"`, `"note":`,
		`"reports":[]`, // 空结果必须是空数组，不是 null/缺字段
	} {
		if !strings.Contains(string(raw), want) {
			t.Fatalf("响应缺少 %s：%s", want, raw)
		}
	}
	// 反向：没截断时 note 不许被填成一句话。
	plain, err := json.Marshal(scoreSnapshotBody([]scoreSnapshotRow{}, scoreSnapshotScanOf(false, 3, scoreSnapshotMaxReports)))
	if err != nil {
		t.Fatalf("序列化失败：%v", err)
	}
	if !strings.Contains(string(plain), `"truncated":false`) || !strings.Contains(string(plain), `"note":""`) {
		t.Fatalf("没截断的响应形状不对：%s", plain)
	}
}
