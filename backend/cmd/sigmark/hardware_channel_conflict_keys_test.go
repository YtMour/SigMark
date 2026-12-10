// H9：HARDWARE_CHANNEL_CONFLICT 的 Keys 只列真正参与矛盾的那几条通道。
//
// 旧实现用 scoreAvailableKeys(hardware)，把十条 AVAILABLE 证据行全挂上去，于是
// 17/75 份报告与 MODEL_CODENAME_CONFLICT 共享 system.device，看起来像在说同一件事。
// 这里构造一台「只有 gpu_family 与 cpu_capacity 两条通道矛盾、其余通道都正常」的机器，
// 断言 Keys 恰好只出现这两条通道的字段。
package main

import (
	"strings"
	"testing"
)

func TestHardwareChannelConflictKeysNameOnlyTheContradictingChannels(t *testing.T) {
	score := scoreDevice(map[string]string{
		// 三条内存读数一致：ram_dispersion 不开口。
		"memory.totalRam":       "7.44 GiB",
		"memory.physicalRam":    "7.44 GiB",
		"memory.kernelMemTotal": "7.44 GiB",
		// 声明一颗已登记的 SoC，且核集、CMA、代号都对得上。
		"system.socModel":                   "Tensor",
		"cpu.cpuParts":                      "0x41:0xd05×4 / 0x41:0xd0b×2 / 0x41:0xd44×2",
		"memory.cmaTotal":                   "652 MiB",
		"system.device":                     "oriole",
		"environment.overlayDeviceCodename": "oriole",
		// 只有这两条通道矛盾：GPU 族不在声明 SoC 的登记族里，算力权重也不是它的。
		"runtime.glesRenderer": "Adreno (TM) 730",
		"cpu.cpuCapacity":      "111/222/333",
	}, nil)

	declaration := scoreAxisByCode(t, score, axisDeclaration)
	conflicts := scoreDeductionsByCode(declaration, "HARDWARE_CHANNEL_CONFLICT")
	if len(conflicts) != 1 {
		t.Fatalf("HARDWARE_CHANNEL_CONFLICT = %+v，want 一条", conflicts)
	}
	deduction := conflicts[0]
	if deduction.Points != 30 {
		t.Fatalf("points = %d，H9 只改 Keys，不许动分数", deduction.Points)
	}

	want := []string{"runtime.glesRenderer", "cpu.cpuCapacity"}
	if !sameStrings(deduction.Keys, want) {
		t.Fatalf("keys = %v，want %v：只有这两条通道参与了矛盾", deduction.Keys, want)
	}
	// 这就是 17/75 的误读来源：system.device 只是恰好读到了，不在矛盾里。
	for _, unrelated := range []string{"system.device", "system.socModel", "cpu.cpuParts",
		"memory.totalRam", "memory.physicalRam", "memory.kernelMemTotal", "memory.cmaTotal"} {
		if containsString(deduction.Keys, unrelated) {
			t.Errorf("keys = %v 混入了未参与矛盾的字段 %q", deduction.Keys, unrelated)
		}
	}
	for _, basis := range []string{"gpu_family", "cpu_capacity_mismatch"} {
		if !strings.Contains(deduction.Detail, basis) {
			t.Errorf("detail = %q，没有点名真正矛盾的通道 %q", deduction.Detail, basis)
		}
	}
}

// 只有 ram_dispersion 一条通道说话时，Keys 只能是那三条内存读数；
// 旧实现会把整张证据表（含 system.device / 两个 overlay 字段 / 声明字段）全挂上来。
func TestHardwareChannelConflictKeysForRAMDispersionDoNotCiteUnrelatedRows(t *testing.T) {
	score := scoreDevice(map[string]string{
		"memory.totalRam":                   "12.00 GiB",
		"memory.physicalRam":                "7.44 GiB",
		"memory.kernelMemTotal":             "7.44 GiB",
		"system.socModel":                   "Tensor",
		"cpu.cpuParts":                      "0x41:0xd05×4 / 0x41:0xd0b×2 / 0x41:0xd44×2",
		"runtime.glesRenderer":              "Mali-G78",
		"system.device":                     "oriole",
		"environment.overlayDeviceCodename": "oriole",
		"cpu.cpuCapacity":                   "160/498/1024",
		"memory.cmaTotal":                   "652 MiB",
	}, nil)

	declaration := scoreAxisByCode(t, score, axisDeclaration)
	conflicts := scoreDeductionsByCode(declaration, "HARDWARE_CHANNEL_CONFLICT")
	if len(conflicts) != 1 {
		t.Fatalf("HARDWARE_CHANNEL_CONFLICT = %+v，want 一条", conflicts)
	}
	want := []string{"memory.totalRam", "memory.physicalRam", "memory.kernelMemTotal"}
	if !sameStrings(conflicts[0].Keys, want) {
		t.Fatalf("keys = %v，want %v", conflicts[0].Keys, want)
	}
	for _, unrelated := range []string{"system.device", "environment.overlayDeviceCodename",
		"system.socModel", "cpu.cpuCapacity", "memory.cmaTotal", "runtime.glesRenderer"} {
		if containsString(conflicts[0].Keys, unrelated) {
			t.Errorf("keys = %v 混入了未参与矛盾的字段 %q", conflicts[0].Keys, unrelated)
		}
	}
}
