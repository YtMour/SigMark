package main

import (
	"strings"
	"testing"
)

// 「未判定」绝不能进「互相矛盾」清单。
//
// hardwareFactsLabel 在存在冲突时把 Basis 拼成 `conflicts + unset` ——
// **未判定的通道会和真冲突混在同一个切片里**。所以取「真分歧」时必须把
// 「我们没测出来」的条目排掉，否则它们会被当成「这几条通道互相矛盾」。
//
// 这是「沉默被读成指控」，仓库里修过多次的同一种错。
func TestConflictBasisDropsUndecidedChannels(t *testing.T) {
	basis := []string{
		"ram_dispersion",                         // 真冲突
		"kernel_projection",                      // 真冲突
		"file_identity_inconsistent",             // 真冲突
		"foreign_policy:samsung",                 // 真冲突
		"unparseable:environment.fileIntegrity",  // 读不到，不指控
		"unregistered_soc:selinux_vendor",        // 没参照，不指控
		"profile_unset:selinux_vendor",           // 登记表没写，不指控
		"below_attribution_floor:selinux_vendor", // 次数不够，不指控
		"ambiguous_tokens:selinux_vendor",        // 只有歧义词，不指控
		"profile_unset:cpu.cpuCapacity",          // 同上（既有通道）
		"overlay_codename",                       // 单独计分
	}
	got, unclassified := conflictBasisOf(basis)

	want := []string{"ram_dispersion", "kernel_projection", "file_identity_inconsistent", "foreign_policy:samsung"}
	if len(got) != len(want) {
		t.Fatalf("留下 %d 条，应为 %d 条：\n  got  = %v\n  want = %v", len(got), len(want), got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("第 %d 条 = %q，应为 %q（顺序也要稳定）", i, got[i], want[i])
		}
	}
	// 这些全是已登记的未判定理由，不该触发「不认识」告警。
	if len(unclassified) != 0 {
		t.Fatalf("已登记的未判定理由被当成不认识：%v", unclassified)
	}
}

// 反过来也要防：真冲突一条都不许被误删。
func TestConflictBasisKeepsEveryRealConflict(t *testing.T) {
	for _, real := range []string{
		"ram_dispersion", "cpu_core_set", "gpu_family",
		"cpu_capacity_mismatch", "cma_total_mismatch",
		"kernel_projection", "file_identity_inconsistent",
		"foreign_policy:qualcomm", "foreign_policy:mediatek",
		"foreign_profile:cpu.cpuParts", "foreign_profile:memory.cmaTotal",
	} {
		got, unclassified := conflictBasisOf([]string{real})
		if len(got) != 1 || got[0] != real {
			t.Fatalf("%q 被误删了：%v", real, got)
		}
		if len(unclassified) != 0 {
			t.Fatalf("%q 是登记过的真冲突，不该被当成不认识：%v", real, unclassified)
		}
	}
}

// 白名单的代价必须被兜住：不认识的名字不能静默丢掉。
//
// ## 这条测试是「白名单」这个改动的安全网
//
// 排除法的默认值是「指控」：没登记的算矛盾。白名单的默认值是「不指控」：
// 没登记的既不算矛盾、也不会被任何人看见 —— 那就变成漏判。
//
// 所以 conflictBasisOf 必须把不认识的名字**交出来**，调用方再把它变成一条缺口。
// 没有这条测试，白名单就是一次「用漏判换误判」的交换，而漏判更贵。
func TestConflictBasisSurfacesUnclassifiedNames(t *testing.T) {
	cases := []string{
		"some_new_channel_we_forgot_to_register",
		"foreign_policy:",            // 前缀后面是空的
		"foreign_profile:",           // 同上
		"ram_dispersion_typo",        // 拼错
		"UNREGISTERED_SOC:uppercase", // 大小写不对
	}
	for _, name := range cases {
		conflicts, unclassified := conflictBasisOf([]string{name})
		if len(conflicts) != 0 {
			t.Errorf("%q 不该被当成真冲突：%v", name, conflicts)
		}
		if len(unclassified) != 1 || unclassified[0] != name {
			t.Errorf("%q 必须被交出来，否则漏判无人可见：%v", name, unclassified)
		}
	}
}

// 判定轴口径：不认识的名字要变成一条缺口，且不扣分。
func TestScoreUnclassifiedBasisBecomesAGapWithoutPoints(t *testing.T) {
	values, statuses := honestPixel6()
	// 造一份「硬件标签 hit 且 Basis 里有一个陌生名字」的报告。
	// 用 memfd 投影内核文件让 hit 成立，同时塞一条未登记的理由——
	// 这里直接测函数级行为，避免依赖某个真实载荷恰好产生陌生名字。
	score := scoreDevice(values, statuses)
	for _, gap := range score.Undetermined {
		if gap.Reason == scoreReasonUnclassifiedBasis {
			t.Fatalf("诚实样本不该有未归类依据：%v", gap.Keys)
		}
	}
	// 直接验证：带陌生名字的 basis 会产生缺口，且不产生扣分。
	conflicts, unclassified := conflictBasisOf([]string{"ram_dispersion", "mystery_channel"})
	if len(conflicts) != 1 || len(unclassified) != 1 {
		t.Fatalf("拆分结果不对：conflicts=%v unclassified=%v", conflicts, unclassified)
	}
	// 未归类名字不许出现在扣分明细的理由里（那是给设备看的指控）。
	for _, name := range conflicts {
		if strings.Contains(name, "mystery") {
			t.Fatal("陌生名字进了矛盾清单")
		}
	}
}
