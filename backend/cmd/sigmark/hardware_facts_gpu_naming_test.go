package main

// GPU 族名的定名规则（H12 未修 2 / 本轮）。
//
// ## 这一组测试守的是什么
//
// GPU 通道判的是「**声明那颗** SoC 的 GPU 族有没有出现在渲染器串里」。除 gs101 外，登记表
// 里每一家的 gpus 都是 `adreno` 这种一家通吃的词，所以 GPU 冲突只证明「不是声明那颗芯片的
// GPU 族」，证明不了「任何登记芯片都不是」。
//
// 2026-12-11 实测（75 份语料，report-bodies.json）：GPU 通道在**真冲突**（label.State=hit）
// 里出现 6 份——其中 1 份同时被 cpuCapacity/cmaTotal 指认成同一颗（gs101），另外 **5 份
// 只有 GPU 一条**能指认芯片，而它们的渲染器串都是 `Mali-G78`：登记表里只对应 gs101。
// 「adreno 一家通吃导致点不出名字」在语料里**一次都没发生**（GPU 冲突里 adreno 的 0 份）。
//
// 所以规则必须两边都钉住：
//   - 能唯一指认时 → 可以点名（5 份实测报告因此第一次说出了芯片名）；
//   - 不能唯一指认时 → **不许**单独定名，明说覆盖哪几颗 + 「无法唯一确定」；
//   - 有别的通道命中时 → 沿用那条通道的芯片名，GPU 只作旁证；
//   - 任何一档都**不许**降低检出：30 分与压档必须原样在。

import (
	"strings"
	"testing"
)

// TestGPUFamilyCoverageCountsRegistryOwners 钉住「一个渲染器串覆盖登记表里的哪几颗」。
//
// 两半都要：具体事实（mali-g78 只属于 gs101、adreno 覆盖多颗、xclipse 谁都不是）与
// 登记表自洽（每个 owner 都必须真的登记了某个出现在串里的族名，非 owner 必须不成立）。
// 只写死一份名单会过时——登记表加一颗 adreno 芯片，写死的期望值就开始骗人。
func TestGPUFamilyCoverageCountsRegistryOwners(t *testing.T) {
	cases := []struct {
		renderer string
		owners   []string
	}{
		// 唯一：Mali-G78 是 gs101 的登记族名，别的条目都没有。
		{"Mali-G78 MP20", []string{"gs101"}},
		{"mali-g78", []string{"gs101"}},
		// 精确族名也只落在一颗芯片上（immortalis-g715 只登记在 mt6985 名下）。
		{"Immortalis-G715", []string{"mt6985"}},
		// 一家通吃：adreno 覆盖多颗，答案必须承认「分不出」。
		{"Adreno (TM) 750", []string{"sdm660", "sdm710", "sdm845", "sm4450", "sm8250", "sm8350", "sm8450", "sm8475", "sm8550"}},
		// 谁都不是：登记表里没有 xclipse。
		{"Xclipse 940", []string{}},
		// 占位词与垃圾串不是 GPU 名字，不许被算成任何一颗的所有者。
		{"unknown", []string{}},
		{"12345 / ---", []string{}},
		{"", []string{}},
	}
	for _, c := range cases {
		coverage := gpuFamilyCoverageOf(c.renderer)
		if len(coverage.Owners) != len(c.owners) {
			t.Fatalf("%q：owners = %v，想要 %v", c.renderer, coverage.Owners, c.owners)
		}
		for i := range c.owners {
			if coverage.Owners[i] != c.owners[i] {
				t.Fatalf("%q：owners = %v，想要 %v", c.renderer, coverage.Owners, c.owners)
			}
		}
		for i := 1; i < len(coverage.Owners); i++ {
			if coverage.Owners[i-1] >= coverage.Owners[i] {
				t.Fatalf("%q：owners 没按字典序：%v", c.renderer, coverage.Owners)
			}
		}
		// 登记表自洽：owner 集合必须恰好等于「真的登记了某个出现在串里的族名」的那些芯片。
		// 这一半不写死名单，登记表怎么变它都成立。
		owners := map[string]bool{}
		for _, id := range coverage.Owners {
			owners[id] = true
		}
		lowered := strings.ToLower(c.renderer)
		for id, profile := range socProfiles {
			matches := false
			for _, gpu := range profile.gpus {
				if gpu != "" && strings.Contains(lowered, gpu) {
					matches = true
				}
			}
			if matches != owners[id] {
				t.Fatalf("%q：%s 在登记表里 matches=%v，但 coverage 里 =%v", c.renderer, id, matches, owners[id])
			}
		}
	}
}

// gpuNamingFixture 造一份只有「声明 SoC + 渲染器串」的最小报告：标签只可能被 GPU 通道打中。
func gpuNamingFixture(values map[string]string) deviceScore {
	return scoreDevice(values, nil)
}

// conflictDeduction 取声明轴上指定代码的扣分（找不到就 Fatal）。
func conflictDeduction(t *testing.T, score deviceScore, code string) scoreDeduction {
	t.Helper()
	for _, deduction := range scoreDeductionsByCode(scoreAxisByCode(t, score, axisDeclaration), code) {
		if deduction.Code == code {
			return deduction
		}
	}
	t.Fatalf("声明轴没有 %s：%+v", code, scoreAxisByCode(t, score, axisDeclaration).Deductions)
	return scoreDeduction{}
}

// 族名太粗时不许编一个名字，而且要说出「覆盖哪几颗、无法唯一确定」。
//
// 这是本轮要修的那句假话的正面：旧文案「实测身份通道指向任何已登记画像之外」在 GPU 上
// 说过头了——adreno 覆盖 9 颗登记芯片，冲突只能说明「不是声明那颗的族」。
//
// 同时钉住「不许降低检出」：这条报告仍然要拿 HARDWARE_CHANNEL_CONFLICT 的 30 分，
// 并且仍然要压到 D。修文案不许顺手把分数抹掉。
func TestGPUNamingRefusesToNameACoarseFamily(t *testing.T) {
	// 声明 gs101（GPU 族 mali-g78），实测却是 Adreno 730 → GPU 通道冲突。
	score := gpuNamingFixture(map[string]string{
		"system.socModel":      "gs101",
		"runtime.glesRenderer": "Adreno (TM) 730",
	})
	deduction := conflictDeduction(t, score, "HARDWARE_CHANNEL_CONFLICT")
	if deduction.Points != declarationHardwarePoints {
		t.Fatalf("%s 只扣了 %d 分，想要 %d：修文案不许降低检出",
			deduction.Code, deduction.Points, declarationHardwarePoints)
	}
	if !containsString(capCodes(score), "DECISIVE_PROFILE_UNMATCHED") {
		t.Fatalf("caps = %v，想要 DECISIVE_PROFILE_UNMATCHED：命中别机仍然要压档", capCodes(score))
	}
	if score.Band != bandD {
		t.Fatalf("band = %q，想要 D", score.Band)
	}
	for _, want := range []string{"GPU 族名指向", "颗登记芯片", "adreno", "无法唯一确定"} {
		if !strings.Contains(deduction.Detail, want) {
			t.Fatalf("扣分明细缺少 %q：%s", want, deduction.Detail)
		}
	}
	// 9 颗里挑一颗当结论就是掷硬币：这句明细里不许出现任何一颗 adreno 芯片的登记名。
	for _, id := range gpuFamilyCoverageOf("Adreno (TM) 730").Owners {
		if strings.Contains(deduction.Detail, socDisplayName(id)) {
			t.Fatalf("族名太粗却点名了 %s：%s", id, deduction.Detail)
		}
	}
	// 也不许说「不在登记表里」：adreno 明明在。
	if strings.Contains(deduction.Detail, "不在登记表里") {
		t.Fatalf("adreno 是登记过的族名，明细却说不存在：%s", deduction.Detail)
	}
	// 压档那句话同样不许再说「指向任何已登记画像之外」（adreno 就是已登记画像）。
	for _, cap := range score.Caps {
		if cap.Code == "DECISIVE_PROFILE_UNMATCHED" && strings.Contains(cap.Reason, "任何已登记画像之外") {
			t.Fatalf("压档理由还在说「任何已登记画像之外」：%s", cap.Reason)
		}
	}
}

// 唯一所有者时可以点名，而且点的是**登记表里的族名归属**。
//
// 语料里真实存在 5 份这个形状：声明 SM8450（adreno）、渲染器 Mali-G78。以前报告上
// 一个字都不说，读者只能自己猜「那它到底是哪颗」。
func TestGPUNamingNamesTheUniqueOwner(t *testing.T) {
	score := gpuNamingFixture(map[string]string{
		"system.socModel":      "sm8450",
		"runtime.glesRenderer": "Mali-G78 MP20",
	})
	deduction := conflictDeduction(t, score, "HARDWARE_CHANNEL_CONFLICT")
	if !strings.Contains(deduction.Detail, "只对应 "+socDisplayName("gs101")) {
		t.Fatalf("唯一所有者没被点名：%s", deduction.Detail)
	}
	if strings.Contains(deduction.Detail, "无法唯一确定") {
		t.Fatalf("mali-g78 只对应一颗登记芯片，却报了「无法唯一确定」：%s", deduction.Detail)
	}
	// 检出不能丢：仍然是 30 分 + 决定性压档。
	if deduction.Points != declarationHardwarePoints || !containsString(capCodes(score), "DECISIVE_PROFILE_UNMATCHED") {
		t.Fatalf("唯一所有者这一支降低了检出：%d 分 / caps=%v", deduction.Points, capCodes(score))
	}
}

// 别的通道已经指认了芯片时，芯片名沿用那条通道的，GPU 只作旁证。
//
// 这是语料里 f6c73a2d 的形状：声明 SM8450，实测 gs101 的算力画像与 CMA 池，
// 渲染器也落在 gs101 的族名上——三处证据指向同一颗，名字由画像通道给。
func TestGPUNamingReusesTheProfileChannelName(t *testing.T) {
	score := gpuNamingFixture(map[string]string{
		"system.socModel":      "sm8450",
		"runtime.glesRenderer": "Mali-G78 MP20",
		"cpu.cpuCapacity":      "160/498/1024",
		"memory.cmaTotal":      "652 MiB",
	})
	deduction := conflictDeduction(t, score, "FOREIGN_PROFILE")
	if !strings.Contains(deduction.Detail, "与已登记 SoC "+socDisplayName("gs101")+"的画像值一致") {
		t.Fatalf("画像通道没点名 gs101：%s", deduction.Detail)
	}
	if !strings.Contains(deduction.Detail, "GPU 族名") || !strings.Contains(deduction.Detail, "只对应") {
		t.Fatalf("没说清 GPU 族名的归属：%s", deduction.Detail)
	}
	// 两条证据指向同一颗时，不许加一句「两条证据不指向同一颗」。
	if strings.Contains(deduction.Detail, "不指向同一颗") {
		t.Fatalf("两条证据都指向 gs101，却报了不一致：%s", deduction.Detail)
	}
}

// 反证的一半：GPU 通道从不自己产生 foreign_profile 分支，也没有自己的扣分代码。
//
// 这条钉住的是**判据形态**：本轮的修改只是把「指得着谁」说清楚，没有把 GPU 变成一条
// 正面定名通道（那会动分数、要单独配 A/B）。谁哪天给 GPU 加了 foreign 支，这条会先红。
func TestGPUNamingDoesNotInventAForeignProfileBranch(t *testing.T) {
	declared := gpuNamingFixture(map[string]string{
		"system.socModel":      "gs101",
		"runtime.glesRenderer": "Adreno (TM) 730",
	})
	if len(scoreDeductionsByCode(scoreAxisByCode(t, declared, axisDeclaration), "FOREIGN_PROFILE")) != 0 {
		t.Fatal("GPU 冲突被判成了 FOREIGN_PROFILE：这不是本轮允许的改动（会动分数）")
	}
	if len(scoreDeductionsByCode(scoreAxisByCode(t, declared, axisDeclaration), "HARDWARE_CHANNEL_CONFLICT")) != 1 {
		t.Fatal("GPU 冲突没有走既有那条 30 分通道")
	}
}
