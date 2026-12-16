package main

// 三个探针入口的「同族退化」守卫：H10 / H11 的其余脸。
//
// ## 这一组要钉的是什么
//
// H10（结论取决于声明名是否登记）与 H11（读参数绕过投影降级）都先出现在 rom-review 上。
// 同一种错误只要在别处还有第二份实现，就会在那里退化成另一张脸：判据不再错，但**说明**
// 开始说反话——「被降级」被印成「没读到」，「声明了一个表外名字」被印成「声明（空）」，
// 「判据在用它但拿不到值」被印成「没有判据在用它」。
//
// 判据与说明是两件事，但对读者是同一件事：他只有这几句 detail 可看。所以这里的断言
// 全部落在 detail 上，而不是落在 state 上——state 一直是绿的，绿着说错话才是最坏的那种。
//
// 三条不变量：
//  1. 被投影降级的内核通道必须说「被降级」，不许说「设备没回答」（修法与结论完全不同）；
//  2. 核集通道的正面定名不许看声明名是否登记（判据），且说明里必须写全声明（说明）；
//  3. 判决（state / S / conflicts）不受以上任何文案改动影响。

import (
	"strings"
	"testing"
)

// surviveChannelOf 按键取一条通道。
func surviveChannelOf(t *testing.T, report surviveReport, key string) surviveChannel {
	t.Helper()
	for _, channel := range report.Channels {
		if channel.Key == key {
			return channel
		}
	}
	t.Fatalf("缺通道 %s：%+v", key, report.Channels)
	return surviveChannel{}
}

// 不变量 1：被投影降级的三条内核通道，detail 必须点名「投影」，不许冒充「没读到」。
//
// 旧行为：三条都写成「cpu.cpuParts 没读到」。那时 detail 与「设备没回答」逐字相同，
// 于是「有人换了内核的答案」在读者眼里变成「采集漏了」——两件事的修法差着一整条取证链。
func TestSurviveKernelChannelsNameProjectionInsteadOfSilence(t *testing.T) {
	report := surviveOf(surviveFixture(map[string]string{
		"system.socModel":         "gs101",
		"cpu.cpuParts":            surviveTensorParts,
		"cpu.cpuCapacity":         surviveTensorCaps,
		"memory.cmaTotal":         surviveTensorCma,
		kernelProvenanceParameter: adversarialProjectedProvenance,
	}), "Pixel 6")

	for _, key := range []string{"hardware.coreSet", "hardware.cpuCapacity", "hardware.cmaTotal"} {
		channel := surviveChannelOf(t, report, key)
		if channel.State != surviveUnread {
			t.Fatalf("%s 的 state = %s：降级必须记 unread（不进分母），修文案不许改状态", key, channel.State)
		}
		if strings.Contains(channel.Detail, "没读到") {
			t.Fatalf("%s 把「被投影降级」说成了「没读到」：%q\n"+
				"这两句的修法相反：一句要去查采集，一句要去查内核为什么换了答案", key, channel.Detail)
		}
		if !strings.Contains(channel.Detail, "内核伪文件") || !strings.Contains(channel.Detail, "投影") {
			t.Fatalf("%s 的说明没有点名投影与具体伪文件：%q", key, channel.Detail)
		}
	}

	// 降级不等于放行：身份通道必须自己开口，整份报告的结论仍是 disguised。
	if channel := surviveChannelOf(t, report, "kernel.provenance"); channel.State != surviveConflict {
		t.Fatalf("投影必须让文件身份通道判冲突：%+v", channel)
	}
	if report.Status != surviveVerdictDisguised {
		t.Fatalf("投影机器被放过了：status=%s", report.Status)
	}
}

// 诚实采集里那三条通道仍照旧，不被上一修的文案波及（否则就是把所有机器都说成投影）。
func TestSurviveKernelChannelsKeepHonestWording(t *testing.T) {
	report := surviveOf(surviveFixture(map[string]string{
		"system.socModel":         "gs101",
		"cpu.cpuParts":            surviveTensorParts,
		"cpu.cpuCapacity":         surviveTensorCaps,
		"memory.cmaTotal":         surviveTensorCma,
		kernelProvenanceParameter: honestProvenance(),
	}), "Pixel 6")
	for _, key := range []string{"hardware.coreSet", "hardware.cpuCapacity", "hardware.cmaTotal"} {
		channel := surviveChannelOf(t, report, key)
		// G2：诚实采集但没带链 → 链 Absent + 核集与声明同族 → 三条降成
		// no-reference（红方内核写得出来的东西不再当独立证据）。文案不变量照旧：
		// 降级文案不许是投影文案。
		if channel.State != surviveNoReference {
			t.Fatalf("%s 在诚实采集上 = %s，应为 no-reference（G2 降级）：%+v", key, channel.State, channel)
		}
		if !strings.Contains(channel.Detail, "可信度降级") {
			t.Fatalf("%s 的降级没带原因：%q", key, channel.Detail)
		}
		if strings.Contains(channel.Detail, "投影") {
			t.Fatalf("%s 把诚实采集说成了投影：%q", key, channel.Detail)
		}
	}
}

// 不变量 2（判据侧）：声明名未登记时，实测核集仍必须正面定名另一颗登记芯片。
//
// 这一条是 H10 的判据面：旧 rom-review 要求「声明名已登记」才肯走 foreign 分支，
// 于是写一个表外名字就能把「实测是他机」的证据绕开。surviveChannelCoreSet 现在的
// foreignCores("", parts) 与声明是否登记无关——这条断言把它钉住，免得哪天有人
// 「顺手」把 declaredID 传进去。
func TestSurviveCoreSetNamesForeignChipForUnregisteredDeclaration(t *testing.T) {
	report := surviveOf(surviveFixture(map[string]string{
		"system.socModel": "exynos9999",
		"cpu.cpuParts":    surviveTensorParts,
	}), "Mystery")
	channel := surviveChannelOf(t, report, "hardware.coreSet")
	if channel.State != surviveConflict {
		t.Fatalf("未登记声明 + 实测命中登记芯片，应判 conflict：%+v", channel)
	}
	if !strings.Contains(channel.Detail, "gs101") {
		t.Fatalf("说明没有点名实测命中的芯片 gs101：%q", channel.Detail)
	}
	// 说明侧：声明必须写出来。旧文案照着解析结果拼句子，而这一支的 declaredID 恒为空，
	// 于是印成「而声明  不是它」——红方最省事的伪装（写一个表外名字）在报告上变成空白。
	if !strings.Contains(channel.Detail, "exynos9999") {
		t.Fatalf("说明把未登记的声明名擦掉了（旧形状是「而声明  不是它」）：%q", channel.Detail)
	}
	if strings.Contains(channel.Detail, "而声明 ") {
		t.Fatalf("说明仍在用空白声明拼句子：%q", channel.Detail)
	}
}

// 「没声明」与「声明了但我们不认识」必须分开说：两件事的处置不同
// （前者要补采集，后者要补登记表或查明伪装）。
func TestSurviveCoreSetWithoutDeclarationSaysSo(t *testing.T) {
	report := surviveOf(surviveFixture(map[string]string{"cpu.cpuParts": surviveTensorParts}), "Mystery")
	channel := surviveChannelOf(t, report, "hardware.coreSet")
	if channel.State != surviveConflict {
		t.Fatalf("没有声明但核集精确等于登记芯片，应判 conflict：%+v", channel)
	}
	if !strings.Contains(channel.Detail, "没有声明任何 SoC") {
		t.Fatalf("报告没声明 SoC，说明却没说清楚（旧文案是「而声明  不是它」）：%q", channel.Detail)
	}
	if !strings.Contains(channel.Detail, "gs101") {
		t.Fatalf("说明没有点名实测命中的芯片：%q", channel.Detail)
	}
}

// 判据侧的第二道闸：登记过的声明 + 实测他机核集，仍然要冲突（不能被 foreign 分支的改动带偏）。
func TestSurviveCoreSetKeepsRegisteredDeclarationConflict(t *testing.T) {
	report := surviveOf(surviveFixture(map[string]string{
		"system.socModel": "sm8550",
		"cpu.cpuParts":    surviveTensorParts,
	}), "SM-S911B")
	channel := surviveChannelOf(t, report, "hardware.coreSet")
	if channel.State != surviveConflict {
		t.Fatalf("声明 sm8550、实测 Tensor 核集，应判 conflict：%+v", channel)
	}
	// 这一支的说明仍应比较「实测 vs 声明的登记值」，不该跑去 foreign 定名。
	if !strings.Contains(channel.Detail, "sm8550") {
		t.Fatalf("说明没有提到声明的 sm8550：%q", channel.Detail)
	}
}

// 同一处「声明被擦成空白」在另外两条 foreign 支上也存在（CmaTotal 与 GPU）。
//
// 它们各自的 foreign 判据都传空串声明（与核集同理，不依赖声明名是否登记），
// 但说明一律照着 declaredID 拼句子，而这一支的 declaredID 恒为空。
// 语料里这两种形状分别有 24 份和 19 份——三个支要一起修，不然就是「同类错误只修了一个实例」。
func TestSurviveCmaTotalNamesOwnerAndDeclaration(t *testing.T) {
	report := surviveOf(surviveFixture(map[string]string{
		"system.socModel": "exynos9999",
		"memory.cmaTotal": surviveTensorCma,
	}), "Mystery")
	channel := surviveChannelOf(t, report, "hardware.cmaTotal")
	if channel.State != surviveConflict {
		t.Fatalf("未登记声明 + 命中别家预留池，应判 conflict：%+v", channel)
	}
	if !strings.Contains(channel.Detail, "exynos9999") {
		t.Fatalf("说明把未登记的声明名擦掉了：%q", channel.Detail)
	}
	if strings.Contains(channel.Detail, "声明  不是它") {
		t.Fatalf("说明仍在用空白声明拼句子：%q", channel.Detail)
	}
	// 正面定名要给出是谁：只说「另一颗登记芯片」等于让读者自己去猜。
	if !strings.Contains(channel.Detail, "登记芯片 ") {
		t.Fatalf("说明没有点名命中的登记芯片：%q", channel.Detail)
	}
}

func TestSurviveGPUFamilyNamesOwnerAndDeclaration(t *testing.T) {
	report := surviveOf(surviveFixture(map[string]string{
		"system.socModel":      "exynos9999",
		"runtime.glesRenderer": surviveTensorGpu,
	}), "Mystery")
	channel := surviveChannelOf(t, report, "gpu.family")
	if channel.State != surviveConflict {
		t.Fatalf("未登记声明 + 命中别家 GPU 家族，应判 conflict：%+v", channel)
	}
	if !strings.Contains(channel.Detail, "exynos9999") {
		t.Fatalf("说明把未登记的声明名擦掉了：%q", channel.Detail)
	}
	if strings.Contains(channel.Detail, "声明  不是它") {
		t.Fatalf("说明仍在用空白声明拼句子：%q", channel.Detail)
	}
	// 族名粗，说明必须自己声明这一点，免得读者把它当成「已经定案」。
	if !strings.Contains(channel.Detail, "线索") {
		t.Fatalf("说明没交代这条通道只是线索：%q", channel.Detail)
	}
}
