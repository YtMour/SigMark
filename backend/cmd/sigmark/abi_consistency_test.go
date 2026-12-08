package main

import "testing"

// CPU ABI 自洽：abi64 必须是 abis 的子集，且与 arch 位数一致。
//
// 实测（库里 5 份报告）：abi64=arm64-v8a、abi32=armeabi-v7a, armeabi、
// abis=arm64-v8a, armeabi-v7a, armeabi、arch=arrch64——完全自洽。
func TestAbiConsistencyFlagsAbi64OutsideAbis(t *testing.T) {
	gap := abiConsistencyFinding(scoreFixture(map[string]string{
		"cpu.abi64": "arm64-v8a",
		"cpu.abis":  "armeabi-v7a, armeabi",
	}, nil))
	if gap == nil || gap.Reason != scoreReasonAbiInconsistent {
		t.Fatalf("abi64 不在 abis 里，没有报缺口：%+v", gap)
	}
}

func TestAbiConsistencyFlags32BitArchWith64BitAbi(t *testing.T) {
	gap := abiConsistencyFinding(scoreFixture(map[string]string{
		"cpu.abi64": "arm64-v8a",
		"cpu.abis":  "arm64-v8a, armeabi-v7a",
		"cpu.arch":  "armv7l",
	}, nil))
	if gap == nil || gap.Reason != scoreReasonAbiInconsistent {
		t.Fatalf("64 位 ABI 配 32 位 arch，没有报缺口：%+v", gap)
	}
}

// 反向：库里真实组合必须沉默。
func TestAbiConsistencySilentOnRealValues(t *testing.T) {
	for _, values := range []map[string]string{
		{"cpu.abi64": "arm64-v8a", "cpu.abis": "arm64-v8a, armeabi-v7a, armeabi", "cpu.arch": "arrch64"},
		{"cpu.abi64": "arm64-v8a", "cpu.abis": "arm64-v8a", "cpu.arch": "aarch64"},
		{"cpu.abi64": "", "cpu.abis": "arm64-v8a", "cpu.arch": "aarch64"},
	} {
		if gap := abiConsistencyFinding(scoreFixture(values, nil)); gap != nil {
			t.Fatalf("%v 是真实组合，却被报了缺口：%+v", values, gap)
		}
	}
}

// x86_64 不能被误判成 32 位（前缀匹配的经典坑）。
func TestThirtyTwoBitDetectionExcludesX8664(t *testing.T) {
	if isThirtyTwoBitArch("x86_64") {
		t.Fatal("x86_64 被判成了 32 位")
	}
	if isThirtyTwoBitArch("arm64-v8a") {
		t.Fatal("arm64-v8a 被判成了 32 位")
	}
	if !isThirtyTwoBitArch("armv7l") || !isThirtyTwoBitArch("i686") {
		t.Fatal("明确的 32 位名没被认出来")
	}
}
