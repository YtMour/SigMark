package main

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

// rom-review 的资产上下文：漂移（loadAssetDrift）与上一版（previousSubmission）读失败时，
// 响应必须出现「未知」，而不是少了几个字段。
//
// ## 为什么这比「少一个字段」严重
//
// `Signals.DriftVerdict` / `Previous` 都是 omitempty。旧代码在失败时什么都不写，于是
// 「这台机器历次采集一直一致」与「我们没读到漂移」在 wire 上**逐字节相同**；
// `previousSubmission` 缺席则同时意味着「没有上一版」与「没读到上一版」。
// 复核方拿到这份 review 会照着它写结论，而它正在替一次查询失败作证。
//
// ## 三态
//
// reported（读到了）/ absent（本来就没有）/ unavailable（读了但失败）。
// 这里逐条把三个状态分开钉住：任意两态合并都会让上表那句话重新变成歧义。

func TestReviewDriftSignalSeparatesTheThreeStates(t *testing.T) {
	unavailable := reviewDriftSignal(assetDriftReport{}, errors.New("connection reset by peer"))
	if unavailable.DriftStatus != reviewContextUnavailable {
		t.Fatalf("读失败的状态 = %q，想要 %q", unavailable.DriftStatus, reviewContextUnavailable)
	}
	if !unavailable.DriftUnavailable {
		t.Fatal("读失败却没有 driftUnavailable：只做真值判断的调用方会把这一项当「没有漂移」")
	}
	if !strings.Contains(unavailable.DriftText, "未知") {
		t.Fatalf("driftText 没有说「未知」：%q（只读这条文字的界面会把它读成结论）", unavailable.DriftText)
	}
	if !strings.Contains(unavailable.DriftNote, "未知") {
		t.Fatalf("driftNote 没有说「未知」：%q", unavailable.DriftNote)
	}

	reported := reviewDriftSignal(assetDriftReport{Verdict: driftStable, VerdictText: "核集一致", DeclaredSocs: []string{"gs101"}}, nil)
	if reported.DriftStatus != reviewContextReported {
		t.Fatalf("读到了的状态 = %q，想要 %q", reported.DriftStatus, reviewContextReported)
	}
	if reported.DriftUnavailable {
		t.Fatal("读到了却标成不可用：真实结论会被 caveat 冲掉")
	}
	if reported.DriftVerdict != driftStable || reported.DriftText != "核集一致" || len(reported.DeclaredSocs) != 1 {
		t.Fatalf("读到的那一路没有把结论抄进来：%+v", reported)
	}

	// 三态的字面值必须互不相同，否则「分开」只发生在注释里。
	// （absent 由 buildROMReview 的「没关联资产」分支产出，见下面那条测试。）
	if reviewContextAbsent == reviewContextUnavailable || reviewContextAbsent == reviewContextReported ||
		reviewContextReported == reviewContextUnavailable {
		t.Fatalf("三态的字面值有重复：%q / %q / %q",
			reviewContextReported, reviewContextAbsent, reviewContextUnavailable)
	}
}

// 上一版：读失败 ≠ 没有上一版。这条是 nextSteps 里那句断言的根据。
func TestReviewPreviousSignalSeparatesUnavailableFromAbsent(t *testing.T) {
	target := factsOf("Pixel 6", 29, 1_700_000_200_000, pixelConstants())

	previous, status := reviewPreviousSignal(nil, target, errors.New("i/o timeout"))
	if previous != nil {
		t.Fatalf("读失败却给了一份 previous：%+v", previous)
	}
	if status != reviewContextUnavailable {
		t.Fatalf("读失败的状态 = %q，想要 %q", status, reviewContextUnavailable)
	}

	previous, status = reviewPreviousSignal(nil, target, nil)
	if previous != nil || status != reviewContextAbsent {
		t.Fatalf("真的没有上一版时给的是 (%v, %q)，想要 (nil, %q)", previous, status, reviewContextAbsent)
	}

	earlier := factsOf("Pixel 6", 29, 1_700_000_000_000, pixelConstants())
	earlier.ReportID, earlier.AssetID = "earlier", "asset-1"
	previous, status = reviewPreviousSignal(&earlier, target, nil)
	if previous == nil || status != reviewContextReported {
		t.Fatalf("读到上一版时给的是 (%v, %q)，想要 (非 nil, %q)", previous, status, reviewContextReported)
	}
	if previous.ReportID != "earlier" {
		t.Fatalf("上一版的 id 抄错了：%q", previous.ReportID)
	}
}

// 报了资产、但 handler 没读到库：默认值必须是「未知」，不是「没有」。
func TestReviewAssetLinkedTargetDefaultsToUnknown(t *testing.T) {
	library := []reviewFacts{
		factsOf("Pixel 6", 29, 1_700_000_000_000, pixelConstants()),
		factsOf("Pixel 6", 29, 1_700_000_100_000, pixelConstants()),
	}
	target := factsOf("Pixel 6", 29, 1_700_000_200_000, pixelConstants())
	target.AssetID = "asset-1"

	review := buildROMReview(target, library, "auto")
	if review.Signals.DriftStatus != reviewContextUnavailable || !review.Signals.DriftUnavailable {
		t.Fatalf("有资产可看却没标成未知：%+v", review.Signals)
	}
	if review.PreviousStatus != reviewContextUnavailable || !review.PreviousUnavailable {
		t.Fatalf("有资产可看却没标成未知：previousStatus=%q", review.PreviousStatus)
	}
	if review.Previous != nil {
		t.Fatalf("没有读到却给了一份 previous：%+v", review.Previous)
	}

	// 上一版的状态必须能落进 caveats 与 summary 这两处「会被读」的地方。
	review.Caveats = append(review.Caveats, reviewContextCaveats(review)...)
	review.NextSteps = reviewNextSteps(review)
	review.Summary = reviewSummary(review)
	if !anyContains(review.Caveats, "未知") {
		t.Fatalf("caveats 里没有「未知」：%v", review.Caveats)
	}
	if !strings.Contains(review.Summary, "未知") {
		t.Fatalf("summary 没有改口：%q", review.Summary)
	}
	// 反向：不许再出现「没有上一版」这种断言——那正是这次要消灭的形状。
	for _, step := range review.NextSteps {
		if strings.Contains(step, "这份没有 previousSubmission") {
			t.Fatalf("读失败被写成了「没有上一版」：%q", step)
		}
	}

	// JSON 里必须能分辨：previousStatus/unavailable 与 driftUnavailable 都在。
	raw, err := json.Marshal(review)
	if err != nil {
		t.Fatalf("序列化失败：%v", err)
	}
	for _, want := range []string{
		`"driftStatus":"unavailable"`, `"driftUnavailable":true`,
		`"previousStatus":"unavailable"`, `"previousUnavailable":true`,
	} {
		if !strings.Contains(string(raw), want) {
			t.Fatalf("JSON 缺少 %s：%s", want, raw)
		}
	}
	if strings.Contains(string(raw), `"previousSubmission"`) {
		t.Fatalf("读失败时不该有 previousSubmission 段：%s", raw)
	}
}

// 没关联资产、也没有读到任何东西的报告：不许被写成「未知」——
// absent 是一个事实（本来就没有时间线），把它说成未知同样是在制造噪音。
func TestReviewWithoutAssetIsAbsentNotUnknown(t *testing.T) {
	library := []reviewFacts{
		factsOf("Pixel 6", 29, 1_700_000_000_000, pixelConstants()),
		factsOf("Pixel 6", 29, 1_700_000_100_000, pixelConstants()),
	}
	target := factsOf("Pixel 6", 29, 1_700_000_200_000, pixelConstants())
	review := buildROMReview(target, library, "auto")
	if review.Signals.DriftStatus != reviewContextAbsent || review.PreviousStatus != reviewContextAbsent {
		t.Fatalf("没有资产时状态 = (%q, %q)，想要两个 %q",
			review.Signals.DriftStatus, review.PreviousStatus, reviewContextAbsent)
	}
	if caveats := reviewContextCaveats(review); len(caveats) != 0 {
		t.Fatalf("没有读失败却往 caveats 里塞了话：%v", caveats)
	}
	// 这一态仍然要给出状态字面量（不带 omitempty），否则「没资产」又变回缺字段。
	raw, err := json.Marshal(review.Signals)
	if err != nil {
		t.Fatalf("序列化失败：%v", err)
	}
	if !strings.Contains(string(raw), `"driftStatus":"absent"`) || !strings.Contains(string(raw), `"driftUnavailable":false`) {
		t.Fatalf("absent 态在 JSON 里不可见：%s", raw)
	}
}

// 状态与布尔是同一个事实的两种写法：一个函数推导、一处落盘，永远不许互相矛盾。
func TestReviewDriftUnavailableMatchesStatus(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{"读失败", errors.New("boom"), true},
		{"读到了", nil, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			signals := reviewDriftSignal(assetDriftReport{Verdict: driftStable}, c.err)
			if signals.DriftUnavailable != (signals.DriftStatus == reviewContextUnavailable) {
				t.Fatalf("driftUnavailable=%v 与 driftStatus=%q 矛盾", signals.DriftUnavailable, signals.DriftStatus)
			}
		})
	}
}

func anyContains(items []string, needle string) bool {
	for _, item := range items {
		if strings.Contains(item, needle) {
			return true
		}
	}
	return false
}

// 真正的接线：libraryReview 用真 reviewDB 接口跑一次「两次资产查询都失败」，
// 断言它把状态改成 unavailable 并把「未知」写进 caveats。
//
// 只测 reviewDriftSignal 的话，handler 忘了调用它、或调用后又被别的赋值覆盖，
// 上面所有测试照样绿。这条走的是 GET handler 实际调用的那个函数。
func TestLibraryReviewMarksBothAssetReadsUnavailable(t *testing.T) {
	library := []reviewFacts{
		factsOf("Pixel 6", 29, 1_700_000_000_000, pixelConstants()),
		factsOf("Pixel 6", 29, 1_700_000_100_000, pixelConstants()),
	}
	target := factsOf("Pixel 6", 29, 1_700_000_200_000, pixelConstants())
	target.AssetID = "asset-1"
	target.ReportID = "11111111-1111-4111-8111-111111111111"

	review := libraryReview(context.Background(), failingReviewDB{}, target, library, "auto")

	if review.Target.Source != "library" || review.Target.AssetID != "asset-1" {
		t.Fatalf("目标元数据丢了：%+v", review.Target)
	}
	if review.Signals.DriftStatus != reviewContextUnavailable || !review.Signals.DriftUnavailable {
		t.Fatalf("漂移读失败没有被落成未知：%+v", review.Signals)
	}
	if review.PreviousStatus != reviewContextUnavailable || !review.PreviousUnavailable {
		t.Fatalf("上一版读失败没有被落成未知：%q / %v", review.PreviousStatus, review.PreviousUnavailable)
	}
	if review.Previous != nil {
		t.Fatalf("读失败却给了一份 previous：%+v", review.Previous)
	}
	if !anyContains(review.Caveats, "未知") {
		t.Fatalf("caveats 里没有「未知」：%v", review.Caveats)
	}
	if !strings.Contains(review.Summary, "未知") {
		t.Fatalf("summary 没有改口：%q", review.Summary)
	}
	raw, err := json.Marshal(review)
	if err != nil {
		t.Fatalf("序列化失败：%v", err)
	}
	if !strings.Contains(string(raw), `"driftStatus":"unavailable"`) ||
		!strings.Contains(string(raw), `"previousStatus":"unavailable"`) {
		t.Fatalf("线上形状没有标出不可用：%s", raw)
	}
}

// failingReviewDB：两次查询都失败。Scan 也失败，防止「Query 失败但 QueryRow 静默成功」的假绿。
type failingReviewDB struct{}

func (failingReviewDB) Query(context.Context, string, ...any) (pgx.Rows, error) {
	return nil, errors.New("db down")
}
func (failingReviewDB) QueryRow(context.Context, string, ...any) pgx.Row { return failingReviewRow{} }

type failingReviewRow struct{}

func (failingReviewRow) Scan(...any) error { return errors.New("db down") }
