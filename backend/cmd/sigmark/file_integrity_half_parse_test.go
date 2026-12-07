package main

import (
	"strings"
	"testing"
)

// 文件长度交叉校验有**两半**证据：`sizes=`（stat 报的长度 vs 实际读出字节）与
// `#domain=`（stat 报的 dev vs 解析出的 dev）。它们回答同一个问题，但**各自独立解析**。
//
// 2026-12-08 审计发现：一半解析成功、另一半带了却读不懂时，旧实现只留一条
// `confirmed: true` —— 半份证据被当成了整条通道「核过且一致」，而读不懂的那一半
// 在报告上一个字都没有。
func TestFileIdentityHalfParseIsNotAFullConfirmation(t *testing.T) {
	// sizes 段合法、domain 段是垃圾：一半能读、一半读不懂。
	values := map[string]string{
		"system.socModel":            "Tensor",
		"system.device":              "oriole",
		"cpu.hardware":               "oriole",
		"system.board":               "oriole",
		environment_overlayForTest(): "rro:oriole / product_dir:oriole",
		fileIntegrityParameter:       "sizes=/vendor/etc/x.xml|fe09|2b5|327f|327f|fe09#domain=GARBAGE",
	}
	label := profileLabelByCode(t, profileSignals(scoreFixture(values, nil)), "hardware_declaration_conflict")
	joined := strings.Join(label.Basis, ",")
	if !strings.Contains(joined, "file_integrity") {
		t.Fatalf("已解析的那一半应当仍然 confirmed：%v", label.Basis)
	}
	if !strings.Contains(joined, unparseableBasisPrefix+fileIntegrityParameter) {
		t.Fatalf("读不懂的那一半必须单独现形（%s…），实际 basis=%v",
			unparseableBasisPrefix, label.Basis)
	}
}

// 反向：两半都能读懂且一致时，不许出现 unparseable —— 否则「读不懂」这条缺口会变成噪音。
func TestFileIdentityBothHalvesParsedStaysQuiet(t *testing.T) {
	values := map[string]string{
		"system.socModel":            "Tensor",
		"system.device":              "oriole",
		"cpu.hardware":               "oriole",
		"system.board":               "oriole",
		environment_overlayForTest(): "rro:oriole / product_dir:oriole",
		fileIntegrityParameter: "sizes=/vendor/etc/x.xml|fe09|2b5|327f|327f|fe09" +
			"#domain=13|fe09|/vendor/etc/x.xml:fe09",
	}
	label := profileLabelByCode(t, profileSignals(scoreFixture(values, nil)), "hardware_declaration_conflict")
	joined := strings.Join(label.Basis, ",")
	if strings.Contains(joined, unparseableBasisPrefix) {
		t.Fatalf("两半都解析成功却报了 unparseable：%v", label.Basis)
	}
	if !strings.Contains(joined, "file_integrity") {
		t.Fatalf("两半一致时应当 confirmed：%v", label.Basis)
	}
}

// environment_overlayForTest 只是给测试用的常量，避免在断言里重复字面量。
func environment_overlayForTest() string { return "environment.overlayEvidence" }
