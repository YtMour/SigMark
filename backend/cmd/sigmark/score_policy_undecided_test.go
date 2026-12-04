package main

import "testing"

// 「读了策略但没能指认」必须在报告里留下痕迹。
//
// ## 这条测试防的是什么
//
// `below_attribution_floor:` / `ambiguous_tokens:` 这两种状态以前是**完全沉默**的：
//
//   - 不进矛盾清单（正确，它们不是冲突）；
//   - 不进缺口清单（错误！证据行状态是 AVAILABLE，scoreUndeterminedFor 只看
//     四态，AVATLABLE 的行走不进去）；
//   - 不是 profile_unset（登记表有值）。
//
// 结果是「我们读了、也看见了词、但不敢下结论」这件事在报告上一个字都没有。
// 读者看到一份没有缺口的报告，只会得出「这条通道查过了、没问题」。
//
// 那是仓库反复在修的形状：**沉默被读成干净**。以前是「读不到被算成没问题」，
// 这次是「读到但不敢判被算成没问题」。
func TestPolicyUndecidedEmitsGaps(t *testing.T) {
	base := func() map[string]string {
		values, _ := honestPixel6()
		return values
	}

	// 情形一：策略里只有 mali，无法归族 → AMBIGUOUS_POLICY_TOKENS
	t.Run("ambiguous only", func(t *testing.T) {
		values := base()
		values[selinuxVendorParameter] = "tier=t1;files=3;bytes=16959" +
			";exynos=0;slsi=0;gs101=0;tensor=0;qti=0;adreno=0;msm=0;kalama=0;mtk=0;mt6=0;kirin=0;mali=7"
		score := scoreDevice(values, nil)
		got := gapsWithReason(score, "AMBIGUOUS_POLICY_TOKENS")
		if len(got) == 0 {
			t.Fatalf("只有 mali 时没有任何缺口：报告会说「查过了没问题」")
		}
		if !containsString(got[0].Keys, selinuxVendorParameter) {
			t.Fatalf("缺口没指向策略字段：%v", got[0].Keys)
		}
		if len(gapsWithReason(score, "BELOW_ATTRIBUTION_FLOOR")) != 0 {
			t.Fatal("只有歧义词时不该报「次数不够」——那个建议是无效的")
		}
	})

	// 情形二：exynos=2，可指认但不够 → BELOW_ATTRIBUTION_FLOOR
	t.Run("below floor", func(t *testing.T) {
		values := base()
		// 声明 Samsung（gs101），策略里 exynos 只出现 2 次：不够指控，
		// 但也不该确认——这是「读了但不敢判」。
		values["system.socModel"] = "gs101"
		values[selinuxVendorParameter] = "tier=t1;files=3;bytes=16959" +
			";exynos=2;slsi=0;gs101=0;tensor=0;qti=0;adreno=0;msm=0;kalama=0;mtk=0;mt6=0;kirin=0;mali=0"
		score := scoreDevice(values, nil)
		// 声明 samsung 时 exynos=2 会先命中 confirmedFamily（阈值 1），
		// 所以这里改用一颗声明 qualcomm 的机器来看 below_attribution_floor。
		if len(gapsWithReason(score, "BELOW_ATTRIBUTION_FLOOR")) > 0 {
			return // 已覆盖，接受
		}
		// 声明 qualcomm 的情形
		values2 := base()
		values2["system.socModel"] = "sm8550" // kalama 不在 socFamily 表里，sm8550 才是
		// 关键：adreno 必须为 0。它属于 qualcomm 家族，阈值 1 —— 写个 1 就会
		// 先命中 confirmedFamily("qualcomm")，走不到「次数不够」那一支。
		// 要测 below_attribution_floor，就必须让**本家族一个词都没有**，
		// 而外家族有词但不到 5。
		values2[selinuxVendorParameter] = "tier=t1;files=3;bytes=16959" +
			";exynos=3;slsi=0;gs101=0;tensor=0;qti=0;adreno=0;msm=0;kalama=0;mtk=0;mt6=0;kirin=0;mali=0"
		score2 := scoreDevice(values2, nil)
		if len(gapsWithReason(score2, "BELOW_ATTRIBUTION_FLOOR")) == 0 {
			t.Fatalf("exynos=3 指控不动、又不够确认，必须留一条缺口")
		}
	})

	// 情形三：真机载荷（exynos=9/slsi=11）走 foreign_policy，不该有这两条缺口。
	t.Run("real device takes foreign branch", func(t *testing.T) {
		values := base()
		values[selinuxVendorParameter] = "tier=t1;files=3;bytes=16959" +
			";exynos=9;slsi=11;gs101=4;tensor=0;qti=0;adreno=0;msm=0;kalama=0;mtk=0;mt6=0;kirin=0;mali=2"
		score := scoreDevice(values, nil)
		if len(gapsWithReason(score, "BELOW_ATTRIBUTION_FLOOR")) > 0 {
			t.Fatal("真机已经能指控，不该再说「次数不够」")
		}
		if len(gapsWithReason(score, "AMBIGUOUS_POLICY_TOKENS")) > 0 {
			t.Fatal("真机命中了 exynos/slsi，不该说「只有歧义词」")
		}
	})
}

// gapsWithReason 取指定原因的缺口。
func gapsWithReason(score deviceScore, reason string) []scoreUndetermined {
	out := []scoreUndetermined{}
	for _, gap := range score.Undetermined {
		if gap.Reason == reason {
			out = append(out, gap)
		}
	}
	return out
}
