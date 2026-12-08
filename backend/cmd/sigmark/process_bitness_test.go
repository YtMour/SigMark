package main

import "testing"

// 64 位进程必须跑在 64 位能力上。只判这个方向。
//
// 实测（库里 5 份报告）：全部 64 / aarch64 / arm64-v8a，满足。
func TestBitnessFlags32BitArchWith64BitProcess(t *testing.T) {
	gap := processBitnessFinding(scoreFixture(map[string]string{
		"cpu.processBitness": "64", "cpu.arch": "armv7l",
	}, nil))
	if gap == nil || gap.Reason != scoreReasonBitnessMismatch {
		t.Fatalf("64 位进程配 armv7l，没有报缺口：%+v", gap)
	}
}

func TestBitnessFlagsMissingSixtyFourBitAbi(t *testing.T) {
	gap := processBitnessFinding(scoreFixture(map[string]string{
		"cpu.processBitness": "64", "cpu.arch": "aarch64", "cpu.abi64": "armeabi-v7a",
	}, nil))
	if gap == nil || gap.Reason != scoreReasonBitnessMismatch {
		t.Fatalf("abi64 里没有 64 位 ABI，没有报缺口：%+v", gap)
	}
}

// 反向：库里真实组合沉默；32 位进程跑 64 位内核也沉默（那是正常的）。
func TestBitnessSilentOnRealAndPlausibleValues(t *testing.T) {
	for _, values := range []map[string]string{
		{"cpu.processBitness": "64", "cpu.arch": "aarch64", "cpu.abi64": "arm64-v8a"},
		{"cpu.processBitness": "32", "cpu.arch": "aarch64", "cpu.abi64": "arm64-v8a"},
		{"cpu.processBitness": "32", "cpu.arch": "armv7l"},
		{"cpu.arch": "armv7l"}, // 位宽读不到 → 沉默
	} {
		if gap := processBitnessFinding(scoreFixture(values, nil)); gap != nil {
			t.Fatalf("%v 不该报缺口：%+v", values, gap)
		}
	}
}
