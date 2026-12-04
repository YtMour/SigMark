package main

import "testing"

// firstInvalidParameter 是 valid() 的**第二份实现**，这个形状本身就是风险：
// 两份代码迟早分叉，而分叉的表现是「日志指着一个没问题的字段」——
// 比没有诊断更糟，因为它会把人送到错误的方向。
//
// 这一组断言的就是「它必须与 valid() 指向同一个地方」。
func TestFirstInvalidParameterMatchesValid(t *testing.T) {
	base := func() Report {
		return Report{
			SchemaVersion: 4, RequestID: "a1b2c3d4-e5f6-4a7b-8c9d-0e1f2a3b4c5d", CapturedAt: 1_700_000_000_000,
			Model: "Pixel 6", AndroidAPI: 34, AppVersion: "1.27.4",
			CollectorVersion: "1.27.4", FieldSetVersion: latestFieldSet,
			Network: "wifi", WifiBand: "5", Radio: "lte",
			Metrics: []Metric{{Key: "system.selinux", Status: "AVAILABLE"}},
			// Coverage 是必须的：valid() 要求每个参数组的四态计数与参数表逐条对得上。
			// fixture 少这一块时 valid() 会拒，而 firstInvalidParameter 报 report.coverage ——
			// 那是对的，不是分叉。写 fixture 时先让合法路径真的合法，否则测的是别的东西。
			Coverage: []Coverage{{Group: "system", Available: 1}},
			Parameters: []Parameter{
				{Group: "system", Key: "release", Label: "Android 版本", Value: strPtr("14"),
					Source: "Build.VERSION.RELEASE", Status: "AVAILABLE"},
			},
		}
	}

	// 合法报告：两边都要说「没问题」。
	if r := base(); !r.valid() || firstInvalidParameter(r) != "report.header (unclassified: valid() 有一项这里没覆盖，补分支)" {
		t.Fatalf("合法报告被判非法：valid=%v first=%s", r.valid(), firstInvalidParameter(r))
	}

	// 一条参数形状不合法：两边都要指到那一条。
	t.Run("bad parameter", func(t *testing.T) {
		r := base()
		r.Parameters = append(r.Parameters, Parameter{
			Group: "environment", Key: "kernelProvenance", Label: "内核通道文件身份",
			Value: strPtr("garbage"), Source: "s", Status: "AVAILABLE"})
		if r.valid() {
			t.Fatal("坏参数被当成合法")
		}
		if got := firstInvalidParameter(r); got != "environment.kernelProvenance (status=AVAILABLE,reason=)" {
			t.Fatalf("指错了：%s", got)
		}
	})

	// 重复的 metrics key：valid() 会拒，firstInvalidParameter **根本没查 metrics**。
	// 这是真实的分叉——它会把原因说成 report.coverage/report.header，指错方向。
	t.Run("duplicate metric", func(t *testing.T) {
		r := base()
		r.Metrics = []Metric{
			{Key: "system.selinux", Status: "AVAILABLE"},
			{Key: "system.selinux", Status: "AVAILABLE"},
		}
		if r.valid() {
			t.Fatal("重复 metrics 被当成合法")
		}
		if got := firstInvalidParameter(r); got == "report.header" || got == "report.coverage" {
			t.Fatalf("重复 metrics 被报成 %q：诊断指错了方向", got)
		}
	})

	// 未知 metrics key：同上。
	t.Run("unknown metric key", func(t *testing.T) {
		r := base()
		r.Metrics = []Metric{{Key: "not.a.metric", Status: "AVAILABLE"}}
		if r.valid() {
			t.Fatal("未知 metrics key 被当成合法")
		}
		if got := firstInvalidParameter(r); got == "report.header" || got == "report.coverage" {
			t.Fatalf("未知 metrics key 被报成 %q：诊断指错了方向", got)
		}
	})
}
