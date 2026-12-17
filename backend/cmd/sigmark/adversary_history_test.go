package main

import (
	"math"
	"testing"
	"time"
)

// 趋势摘要的测试。
//
// 这里要钉住的不是算术，而是**几句话说错了更糟的地方**：
//   - 没有上一轮时，不能写成 flat（那等于声称「这一轮和上一轮一样」）；
//   - 中间有一天算不出 S，后一天不能跨过它去跟更早的值比（会把三天前说成上一轮）；
//   - real 列回读带来的 float32 尾巴不能被当成「上升 0.0000001」的那种进步。
//
// 全部用例只喂结构体，不连库：纯函数一旦要数据库才能测，它就再也不会被测了。

func snapshotDay(t *testing.T, text string) time.Time {
	t.Helper()
	day, err := time.Parse(adversaryDayLayout, text)
	if err != nil {
		t.Fatalf("测试日期写错了 %q：%v", text, err)
	}
	return day
}

func snapshotS(value float64) *float64 { return &value }

func closeEnough(t *testing.T, got *float64, want float64) {
	t.Helper()
	if got == nil {
		t.Fatalf("delta = nil，应为 %.3f", want)
	}
	if math.Abs(*got-want) > 1e-9 {
		t.Fatalf("delta = %.9f，应为 %.3f", *got, want)
	}
}

func TestAdversaryTrendSummaryOfNoHistoryIsEmpty(t *testing.T) {
	for _, rows := range [][]adversarySnapshot{nil, {}} {
		points := adversaryTrendSummary(rows)
		if points == nil {
			t.Fatal("空历史应返回空切片而不是 nil：JSON 要输出 [] 而不是 null")
		}
		if len(points) != 0 {
			t.Fatalf("空历史应得到 0 行，实得 %d 行：%+v", len(points), points)
		}
	}
}

// 波0 ①：规则换版那天趋势列不能替规则撒谎。legacy（空串）与盖章行不互比，
// 盖章与盖章照比，legacy 与 legacy 照比——空串自成一版。
func TestTrendSummaryRuleVersionChangeSuppressesDirection(t *testing.T) {
	rows := []adversarySnapshot{
		{Day: snapshotDay(t, "2026-12-14"), AverageS: snapshotS(0.5), RuleVersion: ""},
		{Day: snapshotDay(t, "2026-12-15"), AverageS: snapshotS(0.6), RuleVersion: ""},
		{Day: snapshotDay(t, "2026-12-16"), AverageS: snapshotS(0.55), RuleVersion: survivabilityRuleVersion},
		{Day: snapshotDay(t, "2026-12-17"), AverageS: snapshotS(0.7), RuleVersion: survivabilityRuleVersion},
	}
	points := adversaryTrendSummary(rows)
	if len(points) != 4 {
		t.Fatalf("points: got %d want 4", len(points))
	}
	if points[1].Direction != adversaryTrendUp {
		t.Fatalf("legacy→legacy 应照比 up，实得 %q", points[1].Direction)
	}
	if points[2].Direction != "" || points[2].Delta != nil {
		t.Fatalf("legacy→盖章应不互比，实得 %q delta=%v", points[2].Direction, points[2].Delta)
	}
	if points[2].RuleVersion != survivabilityRuleVersion {
		t.Fatalf("ruleVersion 没随行走：%q", points[2].RuleVersion)
	}
	if points[3].Direction != adversaryTrendUp {
		t.Fatalf("盖章→盖章应照比 up，实得 %q", points[3].Direction)
	}
}

func TestAdversaryTrendSummaryOfASinglePointHasNoDirection(t *testing.T) {
	points := adversaryTrendSummary([]adversarySnapshot{{
		Day: snapshotDay(t, "2026-11-28"), Reports: 12, Assets: 3, Disguised: 7,
		Consistent: 4, Insufficient: 1, AverageS: snapshotS(0.62), WeakestChannel: " gpu.family ",
	}})
	if len(points) != 1 {
		t.Fatalf("应得到 1 行，实得 %d 行", len(points))
	}
	point := points[0]
	if point.Day != "2026-11-28" {
		t.Fatalf("day = %q，应为 2026-11-28", point.Day)
	}
	if point.Reports != 12 || point.Disguised != 7 {
		t.Fatalf("reports/disguised = %d/%d，应为 12/7", point.Reports, point.Disguised)
	}
	if point.WeakestChannel != "gpu.family" {
		t.Fatalf("weakestChannel = %q，应去掉首尾空白", point.WeakestChannel)
	}
	// 单点没有上一轮：direction 必须是空串（不是 flat），delta 必须是 nil（不是 0）。
	if point.Direction != "" {
		t.Fatalf("单点 direction = %q，应为空：还没有上一轮可比", point.Direction)
	}
	if point.Delta != nil {
		t.Fatalf("单点 delta = %v，应为 nil", *point.Delta)
	}
}

func TestAdversaryTrendSummaryRisingSurvivabilityIsUp(t *testing.T) {
	points := adversaryTrendSummary([]adversarySnapshot{
		{Day: snapshotDay(t, "2026-11-26"), AverageS: snapshotS(0.4)},
		{Day: snapshotDay(t, "2026-11-27"), AverageS: snapshotS(0.75)},
	})
	if points[1].Direction != adversaryTrendUp {
		t.Fatalf("direction = %q，应为 up", points[1].Direction)
	}
	closeEnough(t, points[1].Delta, 0.35)
	// 首行本身不该被动过。
	if points[0].Direction != "" || points[0].Delta != nil {
		t.Fatalf("首行不该有方向：%+v", points[0])
	}
}

func TestAdversaryTrendSummaryFallingSurvivabilityIsDown(t *testing.T) {
	points := adversaryTrendSummary([]adversarySnapshot{
		{Day: snapshotDay(t, "2026-11-26"), AverageS: snapshotS(0.8)},
		{Day: snapshotDay(t, "2026-11-27"), AverageS: snapshotS(0.5)},
	})
	if points[1].Direction != adversaryTrendDown {
		t.Fatalf("direction = %q，应为 down", points[1].Direction)
	}
	closeEnough(t, points[1].Delta, -0.3)
}

func TestAdversaryTrendSummarySameValueIsFlat(t *testing.T) {
	points := adversaryTrendSummary([]adversarySnapshot{
		{Day: snapshotDay(t, "2026-11-26"), AverageS: snapshotS(2.0 / 3.0)},
		{Day: snapshotDay(t, "2026-11-27"), AverageS: snapshotS(2.0 / 3.0)},
	})
	if points[1].Direction != adversaryTrendFlat {
		t.Fatalf("direction = %q，应为 flat", points[1].Direction)
	}
	closeEnough(t, points[1].Delta, 0)
}

// real 列（float32）回读同一份 S 会给出带尾巴的值：0.667 存进去回来可能是 0.6669999957。
// 这种日子不该被算成一次「变化」——否则看板每天都有结论，而实际上什么都没发生。
func TestAdversaryTrendSummaryIgnoresFloat32RoundTripNoise(t *testing.T) {
	stored := float64(float32(2.0 / 3.0)) // 0.6666666865348816
	points := adversaryTrendSummary([]adversarySnapshot{
		{Day: snapshotDay(t, "2026-11-26"), AverageS: snapshotS(2.0 / 3.0)},
		{Day: snapshotDay(t, "2026-11-27"), AverageS: snapshotS(stored)},
	})
	if points[1].Direction != adversaryTrendFlat {
		t.Fatalf("direction = %q，应为 flat：float32 尾巴不是进步", points[1].Direction)
	}
	closeEnough(t, points[1].Delta, 0)
	if *points[1].AverageSurvivability != 0.667 {
		t.Fatalf("归一化后的 S = %v，应为 0.667", *points[1].AverageSurvivability)
	}
}

// 中间一天算不出 S（没有可判定通道）时，不能把更早的那天当成「上一轮」：
// 那会把「三天前」说成上一轮，而这句话会被当成本轮改动的效果读走。
func TestAdversaryTrendSummaryGapBreaksTheComparison(t *testing.T) {
	points := adversaryTrendSummary([]adversarySnapshot{
		{Day: snapshotDay(t, "2026-11-24"), AverageS: snapshotS(0.2)},
		{Day: snapshotDay(t, "2026-11-25")}, // 中间这天算不出 S
		{Day: snapshotDay(t, "2026-11-26"), AverageS: snapshotS(0.9)},
	})
	if points[1].AverageSurvivability != nil {
		t.Fatalf("缺值行不该被补上 S：%v", *points[1].AverageSurvivability)
	}
	if points[1].Direction != "" || points[1].Delta != nil {
		t.Fatalf("缺值行不该有方向：%+v", points[1])
	}
	if points[2].Direction != "" || points[2].Delta != nil {
		t.Fatalf("空档之后的第一行不该跨过去比：%+v", points[2])
	}
	// 但 S 本身要照常输出：哪天多少仍然是有用的读数。
	if points[2].AverageSurvivability == nil || *points[2].AverageSurvivability != 0.9 {
		t.Fatalf("S = %v，应为 0.9", points[2].AverageSurvivability)
	}
}

func TestAdversaryTrendSummarySortsByDayAscending(t *testing.T) {
	points := adversaryTrendSummary([]adversarySnapshot{
		{Day: snapshotDay(t, "2026-11-28"), AverageS: snapshotS(0.5)},
		{Day: snapshotDay(t, "2026-11-26"), AverageS: snapshotS(0.2)},
		{Day: snapshotDay(t, "2026-11-27"), AverageS: snapshotS(0.4)},
	})
	want := []string{"2026-11-26", "2026-11-27", "2026-11-28"}
	for i, day := range want {
		if points[i].Day != day {
			t.Fatalf("第 %d 行 = %s，应为 %s（趋势必须按 day 升序）", i, points[i].Day, day)
		}
	}
	// 升序之后方向才有意义：0.2 → 0.4 是上升。
	if points[1].Direction != adversaryTrendUp || points[2].Direction != adversaryTrendUp {
		t.Fatalf("排序后的方向不对：%q / %q", points[1].Direction, points[2].Direction)
	}
}

func TestAdversaryTrendSummaryCollapsesDuplicateDay(t *testing.T) {
	points := adversaryTrendSummary([]adversarySnapshot{
		{Day: snapshotDay(t, "2026-11-27"), Reports: 3, AverageS: snapshotS(0.25)},
		{Day: snapshotDay(t, "2026-11-27"), Reports: 9, AverageS: snapshotS(0.75)},
	})
	if len(points) != 1 {
		t.Fatalf("同一天应折成一行，实得 %d 行：%+v", len(points), points)
	}
	if points[0].Reports != 9 || *points[0].AverageSurvivability != 0.75 {
		t.Fatalf("应保留后写入的那一行：%+v", points[0])
	}
	if points[0].Direction != "" {
		t.Fatalf("自己跟自己不该比出方向：%q", points[0].Direction)
	}
}

func TestAdversaryHistoryDaysClampsTheWindow(t *testing.T) {
	cases := map[string]int{
		"":        adversaryHistoryDefaultDays,
		"   ":     adversaryHistoryDefaultDays,
		"abc":     adversaryHistoryDefaultDays,
		"0":       adversaryHistoryDefaultDays,
		"-5":      adversaryHistoryDefaultDays,
		"7":       7,
		" 30 ":    30,
		"9999999": adversaryHistoryMaxDays,
	}
	for raw, want := range cases {
		if got := adversaryHistoryDays(raw); got != want {
			t.Fatalf("days=%q 解析成 %d，应为 %d", raw, got, want)
		}
	}
}

// §1738：盲测集状态随快照行走，换总体的两天不互比。
//
// 清单没读到的那一天，平均 S 把保留样本也算了进去——数字换一个总体。没有这一列时
// 趋势图照常画出 delta，「这一轮比上一轮好还是差」就在这一天悄悄换了题。
func TestAdversaryTrendSummaryBlindSetStatus(t *testing.T) {
	row := func(day, status string, s float64) adversarySnapshot {
		return adversarySnapshot{Day: snapshotDay(t, day), AverageS: snapshotS(s), BlindSetStatus: status}
	}
	points := adversaryTrendSummary([]adversarySnapshot{
		row("2026-12-13", surviveBlindSetExcluded, 0.60),
		row("2026-12-14", surviveBlindSetUnavailable, 0.75),
		row("2026-12-15", surviveBlindSetExcluded, 0.62),
	})
	if len(points) != 3 {
		t.Fatalf("应得到 3 行，实得 %d", len(points))
	}
	// 状态随行走：excluded 的行印出来（前端要知道总体），unavailable 更要印。
	if points[0].BlindSetStatus != surviveBlindSetExcluded || points[1].BlindSetStatus != surviveBlindSetUnavailable {
		t.Fatalf("状态没随行走：%q / %q", points[0].BlindSetStatus, points[1].BlindSetStatus)
	}
	// excluded → unavailable：换总体，不给 delta、不给方向。
	if points[1].Delta != nil || points[1].Direction != "" {
		t.Fatalf("换总体的那一天拿到了 delta=%v direction=%q", points[1].Delta, points[1].Direction)
	}
	// unavailable → excluded：同样不互比（上一天的总体是换过的）。
	if points[2].Delta != nil || points[2].Direction != "" {
		t.Fatalf("跨过换总体那一天的第一行拿到了 delta=%v direction=%q", points[2].Delta, points[2].Direction)
	}
	// 空串（这一列存在之前的行）归一成 excluded：legacy → excluded 不算换总体。
	legacy := adversaryTrendSummary([]adversarySnapshot{
		row("2026-12-13", "", 0.60),
		row("2026-12-14", surviveBlindSetExcluded, 0.62),
	})
	if legacy[1].Delta == nil {
		t.Fatal("legacy（空串）→ excluded 被当成换总体：空串应归一成 excluded")
	}
	if legacy[0].BlindSetStatus != surviveBlindSetExcluded {
		t.Fatalf("空串没归一：%q", legacy[0].BlindSetStatus)
	}
	// 同总体照常比。
	same := adversaryTrendSummary([]adversarySnapshot{
		row("2026-12-13", surviveBlindSetExcluded, 0.60),
		row("2026-12-14", surviveBlindSetExcluded, 0.62),
	})
	if same[1].Direction != adversaryTrendUp {
		t.Fatalf("同总体应比出 up，实得 %q", same[1].Direction)
	}
}
