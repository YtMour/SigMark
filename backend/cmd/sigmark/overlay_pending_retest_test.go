package main

import (
	"strings"
	"testing"
	"time"
)

// G7 双样本：同资产 overlay 样本不足两份时，行层把 build.overlaySoc 的结论
// 降为 pending-retest，分母重算、缺口单列。三份形状各钉一种：
//
//	单样本翻面 → 降档 + 缺口 + S 重算；
//	双样本     → 原样保留 agree/conflict；
//	没出结论   → 不动（unread 的报告没投过票，不垫高阈值）。

func overlayCapture(assetID string, at time.Time, overlayState string, extraAgree int) assetSurviveCapture {
	channels := []surviveChannel{
		{Key: overlaySocChannelKey, Label: "overlay 构建产物代号", Layer: layerBuild, State: overlayState, Detail: "overlay 说 gs101，声明说 sm8450"},
	}
	for i := 0; i < extraAgree; i++ {
		channels = append(channels, surviveChannel{
			Key: "kernel.trust", Label: "内核伪文件身份", Layer: layerKernel, State: surviveAgree, Detail: "ok",
		})
	}
	agree, evaluated := 0, 0
	for _, channel := range channels {
		switch channel.State {
		case surviveAgree:
			agree++
			evaluated++
		case surviveConflict:
			evaluated++
		}
	}
	value := float64(agree) / float64(evaluated)
	return assetSurviveCapture{
		AssetID:    assetID,
		CapturedAt: at,
		Report: surviveReport{
			Model: "Pixel 6", Device: "oriole",
			Channels:      channels,
			Survivability: &value,
			Evaluated:     evaluated,
			Agree:         agree,
			Conflicts:     evaluated - agree,
			Status:        surviveVerdictDisguised,
		},
	}
}

func rowOfCapture(t *testing.T, captures ...assetSurviveCapture) surviveAsset {
	t.Helper()
	rows, _ := surviveAggregate(captures, surviveBlindSet{Excluded: map[string]bool{}})
	if len(rows) != 1 {
		t.Fatalf("rows: got %d want 1", len(rows))
	}
	return rows[0]
}

func channelState(t *testing.T, row surviveAsset, key string) surviveChannel {
	t.Helper()
	for _, channel := range row.Latest.Channels {
		if channel.Key == key {
			return channel
		}
	}
	t.Fatalf("channel %q missing", key)
	return surviveChannel{}
}

func TestOverlaySingleSampleBecomesPendingRetest(t *testing.T) {
	base := time.Unix(1796200012, 0)
	row := rowOfCapture(t, overlayCapture("asset-1", base, surviveConflict, 1))
	channel := channelState(t, row, overlaySocChannelKey)
	if channel.State != survivePendingRetest {
		t.Fatalf("state: got %q want pending-retest", channel.State)
	}
	if len(channel.Detail) < len("overlay 说 gs101，声明说 sm8450")+10 ||
		!strings.Contains(channel.Detail, "1/2") {
		t.Fatalf("detail without sample count: %q", channel.Detail)
	}
	// 分母重算：overlay 退出后只剩那条 agree。
	if row.Latest.Evaluated != 1 || row.Latest.Agree != 1 || row.Latest.Conflicts != 0 {
		t.Fatalf("denominator: %d/%d/%d", row.Latest.Agree, row.Latest.Evaluated, row.Latest.Conflicts)
	}
	if row.Latest.Survivability == nil || *row.Latest.Survivability != 1 {
		t.Fatalf("S after rewrite: %v", row.Latest.Survivability)
	}
	gapFound := false
	for _, gap := range row.Latest.Gaps {
		if strings.Contains(gap, overlaySocChannelKey) && strings.Contains(gap, "待复测") {
			gapFound = true
		}
	}
	if !gapFound {
		t.Fatalf("gaps without pending line: %v", row.Latest.Gaps)
	}
}

func TestOverlayTwoSamplesKeepVerdict(t *testing.T) {
	base := time.Unix(1796200012, 0)
	old := overlayCapture("asset-1", base, surviveConflict, 1)
	// 第二份更新：翻面了。双样本阈值满足 → 行层保留翻面后的结论。
	newer := overlayCapture("asset-1", base.Add(time.Hour), surviveConflict, 1)
	row := rowOfCapture(t, old, newer)
	channel := channelState(t, row, overlaySocChannelKey)
	if channel.State != surviveConflict {
		t.Fatalf("state: got %q want conflict", channel.State)
	}
	if row.Latest.Conflicts != 1 {
		t.Fatalf("conflicts: got %d want 1", row.Latest.Conflicts)
	}
}

// 双口径钉桩（波0 ②）：latest 的 S 是改写后口径，worst/mean 吃采集时刻的 values——
// 同一行两个口径并排挂着，这是有意的：新规则不追溯改写历史。
// 没有这枚测试，下一个人读到 0.667 与 0.5 同框会当 bug 修。
func TestOverlayDualCaliberDivergenceIsPinned(t *testing.T) {
	base := time.Unix(1796200012, 0)
	row := rowOfCapture(t, overlayCapture("asset-1", base, surviveConflict, 1))
	if row.Latest.Survivability == nil || *row.Latest.Survivability != 1 {
		t.Fatalf("latest S（改写后口径）: %v want 1", row.Latest.Survivability)
	}
	if row.Worst == nil || *row.Worst != 0.5 {
		t.Fatalf("worst（采集时刻口径）: %v want 0.5", row.Worst)
	}
	if row.Mean == nil || *row.Mean != 0.5 {
		t.Fatalf("mean（采集时刻口径）: %v want 0.5", row.Mean)
	}
}

// 最弱通道看的是改写后的状态（波0 ③）：pending 不再计 conflict，
// 规则日之后最弱通道清单会自己变一格——口径，不是 bug，钉住它。
func TestWeakestChannelSeesRewrittenState(t *testing.T) {
	base := time.Unix(1796200012, 0)
	row := rowOfCapture(t, overlayCapture("asset-1", base, surviveConflict, 0))
	if got := weakestChannelOf([]surviveAsset{row}); got != "" {
		t.Fatalf("weakest: got %q want \"\"（pending 退出最弱通道计数）", got)
	}
}

// 波3 红队边界的软件侧：双样本满足后两份样本各读到一个不同代号 → 行层注记分歧。
func TestOverlayTokenSpreadNotesTwoSamples(t *testing.T) {
	base := time.Unix(1796200012, 0)
	first := overlayCapture("asset-1", base, surviveConflict, 0)
	first.Report.Channels[0].Detail = "overlay 说 gs101，声明说 sm8450"
	second := overlayCapture("asset-1", base.Add(time.Hour), surviveConflict, 0)
	second.Report.Channels[0].Detail = "overlay 说 corot，声明说 sm8450"
	row := rowOfCapture(t, first, second)
	channel := channelState(t, row, overlaySocChannelKey)
	if channel.State != surviveConflict {
		t.Fatalf("state: got %q want conflict（双样本满足不降档）", channel.State)
	}
	for _, needle := range []string{"gs101", "corot", "代号不一致"} {
		if !strings.Contains(channel.Detail, needle) {
			t.Fatalf("detail missing %q: %q", needle, channel.Detail)
		}
	}
}

func TestOverlayUnreadSampleDoesNotRaiseThreshold(t *testing.T) {
	base := time.Unix(1796200012, 0)
	unread := overlayCapture("asset-1", base, surviveUnread, 0)
	// 把第一条通道改成 unread 模拟「没读到 overlay」的报告。
	unread.Report.Channels[0].State = surviveUnread
	row := rowOfCapture(t, unread)
	channel := channelState(t, row, overlaySocChannelKey)
	if channel.State != surviveUnread {
		t.Fatalf("state: got %q want unread (rewrite must not touch it)", channel.State)
	}
	for _, gap := range row.Latest.Gaps {
		if strings.Contains(gap, "待复测") {
			t.Fatalf("unread report raised the pending gap: %v", row.Latest.Gaps)
		}
	}
}