package main

// 回归测试：POST 入口的信封必须被剥开。
//
// 事故形状：GET /api/admin/reports/{id}/rom-review 返回扁平结论，
// 而 POST /api/admin/rom-review 返回 {inputShape, review:{...}}。
// trimReviewPayload 只按扁平结构取键，于是 report_json 这条路把 verdict、
// target、checks 全丢在 review 里，调用方拿到一个「成功但没有答案」的结果。
//
// 这条测试同时钉住第二件事：target 里必须带 authenticity，否则
// band 为什么是 D 无从解释——模型只能看到一个分数，看不到是哪一对判据冲突。

import (
	"testing"
)

func TestMCPReviewEnvelopeIsUnwrappedForPostPath(t *testing.T) {
	envelope := map[string]any{
		"inputShape": "report",
		"review": map[string]any{
			"schema":      "rom-review/1",
			"verdict":     "plausible",
			"verdictText": "ROM 不该改变的通道与真机基线一致。",
			"target": map[string]any{
				"model":       "SM-S911B",
				"declaredSoc": "sm8550",
				"band":        "B",
				"authenticity": map[string]any{
					"state": "consistent",
				},
			},
			"checks": []any{
				map[string]any{"channel": "system.buildId", "severity": "low", "status": "differs-from-baseline"},
				map[string]any{"channel": "memory.cmaTotal", "severity": "info", "status": "same-as-baseline"},
			},
		},
	}

	got := trimReviewPayload(envelope, false)

	if got["verdict"] != "plausible" {
		t.Fatalf("verdict 丢了：%v（report_json 这条路会变成「成功但没有答案」）", got["verdict"])
	}
	if got["inputShape"] != "report" {
		t.Fatalf("信封头的 inputShape 没保留：%v", got["inputShape"])
	}
	target, ok := got["target"].(map[string]any)
	if !ok {
		t.Fatalf("target 丢了：%v", got["target"])
	}
	if target["band"] != "B" {
		t.Fatalf("target.band 丢了：%v", target["band"])
	}
	if _, ok := target["authenticity"]; !ok {
		t.Fatalf("target.authenticity 丢了：band 为什么是 B 就无法解释")
	}
	checks, ok := got["checks"].([]any)
	if !ok || len(checks) != 1 {
		t.Fatalf("裁剪规则不对：info 应被压成计数，留 1 条 high/low，实际 %v", got["checks"])
	}
	if counts, ok := got["severityCounts"].(map[string]any); ok {
		if counts["info"] != 1 {
			t.Fatalf("被压掉的通道必须留计数，否则模型会以为没检查：%v", counts)
		}
	} else {
		t.Fatalf("severityCounts 丢了：%v", got["severityCounts"])
	}
}

func TestMCPReviewFlatPathStillWorks(t *testing.T) {
	// GET 入口是扁平的，剥信封的逻辑不能把这条路径弄坏。
	flat := map[string]any{
		"schema":  "rom-review/1",
		"verdict": "insufficient-baseline",
		"target":  map[string]any{"model": "NE2213", "band": "C"},
	}
	got := trimReviewPayload(flat, false)
	if got["verdict"] != "insufficient-baseline" {
		t.Fatalf("扁平入口被改坏了：%v", got["verdict"])
	}
	if target, ok := got["target"].(map[string]any); !ok || target["band"] != "C" {
		t.Fatalf("扁平入口的 target 丢了：%v", got["target"])
	}
}
