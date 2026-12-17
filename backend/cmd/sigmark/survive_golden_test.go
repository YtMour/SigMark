package main

import (
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// 聚合层黄金：G8 门禁的无设备一半。
//
// 活体复算 diff（AGENTS 14）依赖跑着的容器与真实语料——它能抓「这次发布改坏了什么」，
// 但抓不住「纯函数自己悄悄变了」：容器没起来的那天，判定层改动就没有门禁。
// 这里把固定 captures 喂进 surviveAggregate，逐字节比行与舰队：规则改动想落地，
// 要么黄金跟着改（diff 摆在眼前），要么测试变红。
//
// 与 score 黄金同一套旗标纪律：-update-survive-golden 重写，重写后必须人读 diff。
var surviveGoldenUpdate = flag.Bool("update-survive-golden", false, "rewrite survive golden files")

func goldenSurviveCaptures() []assetSurviveCapture {
	base := time.Unix(1796200012, 0)
	// 资产一：单样本 overlay conflict——行层降 pending-retest、分母重算、缺口单列。
	single := overlayCapture("golden-single", base, surviveConflict, 1)
	// 资产二：双样本同代号 conflict——阈值满足，结论保留。
	two := overlayCapture("golden-two", base, surviveConflict, 0)
	two.Report.Channels[0].Detail = "overlay 说 gs101，声明说 sm8450"
	twoLater := overlayCapture("golden-two", base.Add(time.Hour), surviveConflict, 0)
	twoLater.Report.Channels[0].Detail = "overlay 说 gs101，声明说 sm8450"
	// 资产三：双样本不同代号——结论保留但行层注记代号分歧（波3 边界）。
	spread := overlayCapture("golden-spread", base, surviveConflict, 0)
	spread.Report.Channels[0].Detail = "overlay 说 gs101，声明说 sm8450"
	spreadLater := overlayCapture("golden-spread", base.Add(time.Hour), surviveConflict, 0)
	spreadLater.Report.Channels[0].Detail = "overlay 说 corot，声明说 sm8450"
	return []assetSurviveCapture{single, two, twoLater, spread, spreadLater}
}

func TestSurviveAggregateGolden(t *testing.T) {
	rows, fleet := surviveAggregate(goldenSurviveCaptures(), surviveBlindSet{Excluded: map[string]bool{}})
	payload, err := json.MarshalIndent(map[string]any{"rows": rows, "fleet": fleet}, "", "  ")
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	path := filepath.Join("testdata", "golden_survivability", "aggregate.golden.json")
	if *surviveGoldenUpdate {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		if err := os.WriteFile(path, append(payload, '\n'), 0o644); err != nil {
			t.Fatalf("write golden: %v", err)
		}
		t.Logf("golden written: %s", path)
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read golden: %v (run with -update-survive-golden to create it)", err)
	}
	if string(want) != string(payload)+"\n" {
		t.Fatalf("aggregate golden drift—— intended change? diff it, then re-run "+
			"-update-survive-golden and review:\n--- want ---\n%s\n--- got ---\n%s\n",
			want, append(payload, '\n'))
	}
}