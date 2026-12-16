package main

// G2 可信度降级 + G3 observer 诚实化的回归。
//
// G2 的形状来自 ADVERSARY-LOOP §8：R-001 之后红方内核生成 coreSet/capacity/cmaTotal
// 三条读数，S 板却仍把它们当独立证据。降级规则只在两种形状上响：链 Absent 且核集与
// 声明同族（自洽是红方自己写出来的自洽），或链 Unbound 且核集≠声明（链绑不上本次
// 采集，内核侧阶梯与预留池不再可信，但核集 conflict 是对声明的指控、保留）。
//
// G3 是同一件事的词典侧：cpuParts 的观察者写 KERNEL_TEXT——/proc/cpuinfo 是内核写的
// 文本，不是寄存器；KERNEL_REGISTER 那一档要等真的读 MIDR 的路径存在才配得上。
// 词表锁保证将来升档是一次**看得见的改动**。
import (
	"strings"
	"testing"
)

// 真机 part 串：lemonadep（sm8450）与 oriole（gs101）各一份，取自登记表。
const (
	kernelTrustSm8450Parts = "0x41:0xd46×4 / 0x41:0xd47×3 / 0x41:0xd48×1"
	kernelTrustGs101Parts  = "0x41:0xd05×4 / 0x41:0xd0b×2 / 0x41:0xd44×2"
)

func channelByKey(report surviveReport, key string) surviveChannel {
	for _, channel := range report.Channels {
		if channel.Key == key {
			return channel
		}
	}
	return surviveChannel{}
}

func TestKernelTrustDemotionShapes(t *testing.T) {
	cases := []struct {
		state     string
		coreState string
		wantKeys  []string
	}{
		{AttestationStateAbsent, surviveAgree, []string{"hardware.coreSet", "hardware.cpuCapacity", "hardware.cmaTotal"}},
		{AttestationStateAbsent, surviveConflict, nil},
		{AttestationStateAbsent, surviveNoReference, nil},
		{AttestationStateAbsent, surviveUnread, nil},
		{AttestationStateUnbound, surviveConflict, []string{"hardware.cpuCapacity", "hardware.cmaTotal"}},
		{AttestationStateUnbound, surviveAgree, nil},
		{AttestationStateVerified, surviveAgree, nil},
		{AttestationStateRejected, surviveAgree, nil},
	}
	for _, c := range cases {
		demoted, reason := kernelTrustDemotion(c.state, c.coreState)
		if len(demoted) != len(c.wantKeys) {
			t.Errorf("%s + %s：降了 %d 条，想要 %d（%v）", c.state, c.coreState, len(demoted), len(c.wantKeys), demoted)
			continue
		}
		for _, key := range c.wantKeys {
			if demoted[key] != reason || reason == "" {
				t.Errorf("%s + %s：%s 的原因 = %q，想要 %q", c.state, c.coreState, key, demoted[key], reason)
			}
		}
	}
}

// 降级在 surviveOf 里真的落到通道上：NE2213 声明 + sm8450 核集 = 核集 agree；
// 没有链（Absent）→ 核集从 agree 降成 no-reference，detail 带降级原因。
func TestKernelTrustDemotionLandsOnChannel(t *testing.T) {
	report := surviveOf(surviveFixture(map[string]string{
		"system.socModel": "sm8450",
		"system.device":   "lemonadep",
		"cpu.cpuParts":    kernelTrustSm8450Parts,
	}), "NE2213")
	core := channelByKey(report, "hardware.coreSet")
	// 同一份参数在降级前的形状由 TestKernelTrustDemotionShapes 钉住（Absent + agree
	// → 三条全降）；这里钉的是它落到通道上的样子。
	if core.State != surviveNoReference {
		t.Fatalf("Absent + 同族：核集应降成 no-reference，got %q（detail=%s）", core.State, core.Detail)
	}
	if !strings.Contains(core.Detail, "可信度降级") || !strings.Contains(core.Detail, "链 Absent 且核集与声明同族") {
		t.Fatalf("detail 没带降级原因：%q", core.Detail)
	}
}

// 打分侧同源口径：链 Absent 且核集与声明同族 → 档位注记带同一句话；
// 链 Verified → 不带。
func TestKernelTrustMirrorNote(t *testing.T) {
	params := surviveFixture(map[string]string{
		"system.socModel": "sm8450",
		"system.device":   "lemonadep",
		"cpu.cpuParts":    kernelTrustSm8450Parts,
	})
	note := kernelTrustMirrorNote(AttestationEvidence{State: AttestationStateAbsent}, params)
	if !strings.Contains(note, "S 板把内核三条降为 no-reference") {
		t.Fatalf("Absent + 同族应带镜像注记，got %q", note)
	}
	note = kernelTrustMirrorNote(AttestationEvidence{State: AttestationStateVerified}, params)
	if note != "" {
		t.Fatalf("链 Verified 不该带镜像注记，got %q", note)
	}
	note = kernelTrustMirrorNote(AttestationEvidence{State: AttestationStateAbsent},
		surviveFixture(map[string]string{"system.socModel": "sm8450", "system.device": "lemonadep", "cpu.cpuParts": kernelTrustGs101Parts}))
	if note != "" {
		t.Fatalf("同族才降：gs101 核集配 lemonadep 声明是 conflict 形状，Absent 分支不该响，got %q", note)
	}
}

// G3：词典里 cpu.cpuParts 的 observer 是 KERNEL_TEXT，且整本词典里 KERNEL_ 开头的
// 观察者只落在词表 {KERNEL_REGISTER, KERNEL_TEXT} 内、当前只用到文本档。
func TestKernelObserverVocabulary(t *testing.T) {
	allowed := map[string]bool{"KERNEL_REGISTER": true, "KERNEL_TEXT": true}
	seenRegister := false
	parts := false
	for _, entry := range dictionary() {
		if !strings.HasPrefix(entry.Observer, "KERNEL_") {
			continue
		}
		if !allowed[entry.Observer] {
			t.Errorf("%s 的 observer = %q，不在词表里", entry.Key, entry.Observer)
		}
		if entry.Observer == "KERNEL_REGISTER" {
			seenRegister = true
		}
		if entry.Key == "cpu.cpuParts" {
			parts = true
			if entry.Observer != "KERNEL_TEXT" {
				t.Errorf("cpu.cpuParts observer = %q，想要 KERNEL_TEXT", entry.Observer)
			}
		}
	}
	if !parts {
		t.Error("词典里没有 cpu.cpuParts 条目")
	}
	if seenRegister {
		t.Error("KERNEL_REGISTER 出现了：MIDR 读取路径该存在了的话，把这条锁改成点名它")
	}
	// 通道 detail 也带同一句：读者不必翻词典。
	report := surviveOf(surviveFixture(map[string]string{
		"system.socModel": "sm8450",
		"system.device":   "lemonadep",
		"cpu.cpuParts":    kernelTrustSm8450Parts,
	}), "NE2213")
	core := channelByKey(report, "hardware.coreSet")
	if !strings.Contains(core.Detail, "observer=KERNEL_TEXT") {
		t.Fatalf("核集通道 detail 没带观察者口径：%q", core.Detail)
	}
}
