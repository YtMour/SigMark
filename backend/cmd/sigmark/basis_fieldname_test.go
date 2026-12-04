package main

import "testing"

// 前缀类 basis 的后半段必须是**像字段名的东西**，不能是任意字符串。
//
// ## 这条防什么
//
// `foreign_profile:` / `foreign_policy:` 后面跟的是字段名或家族名。
// 如果只判「前缀匹配且非空」，那么 `foreign_profile:any garbage` 也会被当成
// 真冲突 —— 等于把「拼错一个字段名」变成一条对设备的指控。
//
// 白名单的默认值是「不指控」，所以这个漏洞的方向是**误指控**，
// 与 A5 修掉的那个方向相反，但同样属于「沉默/噪音被读成话」。
func TestPrefixedBasisNeedsALooksLikeFieldNameTail(t *testing.T) {
	// 合法：真字段名（含驼峰）与真家族名。
	for _, ok := range []string{
		"foreign_profile:cpu.cpuParts",
		"foreign_profile:cpu.cpuCapacity",
		"foreign_profile:memory.cmaTotal",
		"foreign_profile:runtime.glesRenderer",
		"foreign_policy:samsung",
		"foreign_policy:qualcomm",
		"foreign_policy:mediatek",
	} {
		conflicts, unclassified := conflictBasisOf([]string{ok})
		if len(conflicts) != 1 {
			t.Errorf("%q 应当被认成真冲突：conflicts=%v unclassified=%v", ok, conflicts, unclassified)
		}
	}

	// 非法：空尾巴、含空格、非 ASCII、超长。它们该落进「未归类」（可现形但不指控）。
	for _, bad := range []string{
		"foreign_policy:",
		"foreign_profile:",
		"foreign_policy:Some Garbage",
		"foreign_profile:随便写的字段",
		"foreign_profile:cpu.cpuParts;rm -rf /",
	} {
		conflicts, unclassified := conflictBasisOf([]string{bad})
		if len(conflicts) != 0 {
			t.Errorf("%q 不该被当成真冲突：%v", bad, conflicts)
		}
		if len(unclassified) != 1 {
			t.Errorf("%q 必须被交出来（否则漏判无人可见）：%v", bad, unclassified)
		}
	}
}

// looksLikeFieldName 自身的边界。
func TestLooksLikeFieldNameBoundaries(t *testing.T) {
	yes := []string{"cpu.cpuParts", "memory.cmaTotal", "samsung", "a", "x_y-z.9"}
	no := []string{"", " ", "a b", "中文", "a:b", "a/b", "a\tb"}

	for _, s := range yes {
		if !looksLikeFieldName(s) {
			t.Errorf("%q 应当通过", s)
		}
	}
	for _, s := range no {
		if looksLikeFieldName(s) {
			t.Errorf("%q 不该通过", s)
		}
	}
	// 超长（>96）拒绝：防止一条畸形 basis 把整个缺口撑爆。
	long := ""
	for i := 0; i < 100; i++ {
		long += "a"
	}
	if looksLikeFieldName(long) {
		t.Error("超过 96 字符的名字不该通过")
	}
}

// 未归类缺口的 Keys 必须带 `basis:` 前缀。
//
// ## 为什么这条约定重要
//
// 缺口的 Keys 字段，全仓库的约定是**字段名**（`cpu.cpuParts` 这种带 group 前缀的键）。
// 前端把它原样渲染成 <code>，运维据此去库里查那条通道。
//
// 未归类的名字是 basis 名（`mystery_channel`），不是字段名。直接塞进去，
// 面板会把它显示成一个字段——而库里没有这个字段，查不到，还以为自己看错了。
func TestUnclassifiedGapKeysAreMarkedAsBasis(t *testing.T) {
	// 造一个带陌生 basis 的硬件标签，走一遍缺口生成。
	label := profileLabel{
		Code:  "hardware_declaration_conflict",
		State: "hit",
		Basis: []string{"ram_dispersion", "mystery_channel"},
		Evidence: []profileEvidence{
			{Key: "memory.totalRam", Status: "AVAILABLE", Value: "8.00 GiB"},
		},
	}
	_, caps, _ := declarationAxis([]profileLabel{label}, nil)
	_ = caps // 只是确认这条路径不 panic

	gaps := policyUndecidedGaps(axisDeclaration, label)
	for _, gap := range gaps {
		if gap.Reason != scoreReasonUnclassifiedBasis {
			continue
		}
		for _, key := range gap.Keys {
			if len(key) < 6 || key[:6] != "basis:" {
				t.Fatalf("未归类缺口的 Key %q 没带 basis: 前缀：前端会把它当成字段名", key)
			}
			if key == "basis:" {
				t.Fatal("basis: 后面是空的")
			}
		}
	}
}
