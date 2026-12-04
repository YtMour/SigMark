package main

import (
	"strings"
	"testing"
)

// 覆盖矩阵的「参与判定」标签必须覆盖所有真正进判定的证据行。
//
// ## 这条守卫防的是什么
//
// `coverageEvidenceChannels` 是**手写清单**。字段集 32–34 加了三条例证行
// （内核身份 / 策略指纹 / 文件长度），它们都进 `hardware_declaration_conflict`，
// 都能压到 band D —— 但清单里没有它们。
//
// 于是覆盖矩阵把这三条标成「不参与判定」，verdict 也永远算 unarchived。
// **没有任何测试会因此变红**，运维看矩阵只会以为「这三条不重要」。
// 这是「加字段时最容易漏登记」的一类，只能靠这条守卫钉住。
//
// 反方向的错同样要防：往清单里塞一条根本不存在于任何证据行里的 key，
// 会让矩阵显示一个永远不会被采集的通道。
func TestCoverageJudgedCoversEvidenceRows(t *testing.T) {
	judged := coverageJudgedKeys()

	// 每一条真正会进判定的证据行，都必须在 judged 里。
	//
	// 用「硬编码的期望清单」而不是「从 hardwareKeys 反推」：
	// 反推会变成同义反复——hardwareKeys 漏了，这条测试也跟着漏。
	want := []string{
		// 字段集 32–34 新增的三条。它们各自能压到 band D。
		"environment.kernelProvenance",
		"environment.selinuxVendorEvidence",
		"environment.fileIntegrity",
		// 原有的硬件证据行，顺手一起钉住。
		"cpu.cpuParts", "cpu.cpuCapacity", "memory.cmaTotal",
		"memory.totalRam", "system.socModel", "runtime.glesRenderer",
		"system.device", "environment.overlayDeviceCodename",
	}
	for _, key := range want {
		weight, ok := judged[key]
		if !ok {
			t.Errorf("%s 会进判定，但覆盖矩阵不认它（运维会读成「不参与判定」）", key)
			continue
		}
		if weight == coverageWeightUnused || strings.TrimSpace(weight) == "" {
			t.Errorf("%s 的分量是 %q，等于没说", key, weight)
		}
	}
}

// 清单里不许有拼错的 key。
//
// 「拼错的 key」和「漏登的 key」表现不同：漏登会让一条真通道显示成不参与判定，
// 拼错会让一条**根本不存在的通道**出现在矩阵里，而且永远 unarchived。
// 后者更误导——看起来像「这个字段从来没采到」，其实是名字写错了。
func TestCoverageJudgedKeysAreReal(t *testing.T) {
	// 收集所有真实存在的字段 key：参数白名单 + 版本化白名单 + 字典。
	real := map[string]bool{}
	for group, keys := range parameterKeys {
		for _, key := range keys {
			real[group+"."+key] = true
		}
	}
	for _, item := range versionedParameters {
		real[item.group+"."+item.key] = true
	}
	for _, entry := range dictionary() {
		real[entry.Key] = true
	}

	for key := range coverageJudgedKeys() {
		if !real[key] {
			t.Errorf("判定清单里有 %q，但它不是任何真实字段（拼错了？）", key)
		}
	}
}
