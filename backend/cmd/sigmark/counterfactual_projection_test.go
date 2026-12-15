package main

// 反事实探针对「值根本没进判定」的说法。
//
// ## 这一组要钉的是什么
//
// counterfactual 的默认说明是「这条字段没有判据在用它」。它是一句**结论**，不是一句占位话：
// 读者会照着它去补一条判据。所以只有「两侧都判不出来」才配用这句话。
//
// 内核伪文件被投影时，打分入口在读值之前就把整行降级成未读（suppressProjectedKernelChannels）。
// 此时改这一行永远不会有反应，但真相是**判据在用它、拿不到可信的值**——与「没有判据」
// 指向相反的修法。H11 在 rom-review 上是「拿投影值去比基线」，这里是同一件事的另一张脸：
// 值被丢弃之后，探针把丢弃读成了不存在。

import (
	"sort"
	"strings"
	"testing"
)

// projectedProbeDoc 是一份内核通道被投影的诚实 Pixel 6 采集（其余字段都正常）。
//
// 用诚实样本而不是可疑样本，是因为这里要问的问题与「这台机可不可疑」无关：
// 探针只要一看到 cpu.cpuParts 属于被丢弃的那一类，就必须改口。
func projectedProbeDoc() Report {
	values := honestPixel6Evidence()
	// 身份类投影（fd 与 stat 一致、同属外来）：打分入口会压档，这份文档的基线分数
	// 才带着 DECISIVE_KERNEL_PROJECTION——伴随改动的残差断言依赖这个基线。
	// open 侧缓存类（NE2213 形状）不压档，见 kernel_provenance_test 的缓存类用例。
	values[kernelProvenanceParameter] = adversarialProjectedProvenance
	return Report{
		SchemaVersion:   4,
		FieldSetVersion: 34,
		RequestID:       "00000000-0000-4000-8000-0000000000bb",
		Parameters:      scoreFixture(values, nil),
	}
}

// primeProbeDoc 是同一份样本但不带内核身份证据：它走的是旧路径（没有任何降级）。
func primeProbeDoc() Report {
	return Report{
		SchemaVersion:   4,
		FieldSetVersion: 34,
		RequestID:       "00000000-0000-4000-8000-0000000000cc",
		Parameters:      scoreFixture(honestPixel6Evidence(), nil),
	}
}

// 旧行为（红）：这份报告上把 cpu.cpuParts 换成同档次的下一代核心，说明照样写
// 「这条字段没有判据在用它，或两侧都判不出来」。而 fact 是：核集判据一直在用它。
//
// 这条只用旧契约里的字段（Note），所以它能在修复前的代码上独立跑红。
func TestCounterfactualNoteDoesNotCallDiscardedFieldsUnused(t *testing.T) {
	trial, ok := blindspotTrialValue("cpu.cpuParts", surviveTensorParts)
	if !ok {
		t.Fatal("cpu.cpuParts 给不出同族试算值，这条测试的前提没了")
	}
	result := counterfactualOf(projectedProbeDoc(), []counterfactualOverride{{Key: "cpu.cpuParts", Value: trial}})
	if len(result.Applied) != 1 {
		t.Fatalf("override 没生效：applied=%v ignored=%v", result.Applied, result.Ignored)
	}
	// 说明必须**否定**「没有判据」这个结论，而不只是提到这几个字。
	// 旧行为的原话是「这条字段没有判据在用它，或两侧都判不出来」——那句才是要消灭的形状。
	if strings.Contains(result.Note, "或两侧都判不出来") {
		t.Fatalf("说明仍把没反应归因为「没有判据」：%q\n判据在用这个字段，被丢弃的是值", result.Note)
	}
	for _, want := range []string{"被丢弃", "内核", "/proc/cpuinfo", "不等于"} {
		if !strings.Contains(result.Note, want) {
			t.Fatalf("说明缺少 %q：%q", want, result.Note)
		}
	}
}

// 改进去的行必须被点名：读 JSON 的脚本不该只能从散文里猜是哪一行没进判定。
func TestCounterfactualReportsDiscardedKeys(t *testing.T) {
	trial, ok := blindspotTrialValue("cpu.cpuParts", surviveTensorParts)
	if !ok {
		t.Fatal("cpu.cpuParts 给不出同族试算值，这条测试的前提没了")
	}
	result := counterfactualOf(projectedProbeDoc(), []counterfactualOverride{{Key: "cpu.cpuParts", Value: trial}})
	if len(result.Downgraded) != 1 || result.Downgraded[0] != "cpu.cpuParts" {
		t.Fatalf("downgraded = %v，应为 [cpu.cpuParts]", result.Downgraded)
	}
	// 与 applied 分开列：一个是「试过」，一个是「试了但值没进判定」。
	if len(result.Applied) != 1 || result.Applied[0] != "cpu.cpuParts" {
		t.Fatalf("applied = %v，应为 [cpu.cpuParts]", result.Applied)
	}
}

// 没有降级时，Downgraded 必须是空数组（不是 nil），且旧说明照旧——
// 不能因为这一修把所有「没反应」都说成丢弃，那会把真盲区藏起来。
func TestCounterfactualWithoutProjectionKeepsPlainWording(t *testing.T) {
	result := counterfactualOf(primeProbeDoc(), []counterfactualOverride{
		{Key: "cpu.cpuParts", Value: "0x41:0xd46×4 / 0x41:0xd47×2 / 0x41:0xd48×2"},
	})
	if result.Downgraded == nil {
		t.Fatal("Downgraded 是 nil：契约要求是数组（JSON 里是 [] 而不是 null）")
	}
	if len(result.Downgraded) != 0 {
		t.Fatalf("没有投影却报了丢弃：%v（说明 %q）", result.Downgraded, result.Note)
	}
	if len(result.Applied) == 1 && !blindspotDetected(result) && !strings.Contains(result.Note, "没有判据在用它") {
		t.Fatalf("真的没有判据时反而不敢说了：%q", result.Note)
	}
}

// 混合情形：一次改两处，一处被丢弃、一处真的动了判据——两件事都要说，不许互相顶掉。
func TestCounterfactualMentionsBothDiscardAndRealChange(t *testing.T) {
	result := counterfactualOf(projectedProbeDoc(), []counterfactualOverride{
		{Key: "cpu.cpuParts", Value: "0x41:0xd46×4 / 0x41:0xd47×2 / 0x41:0xd48×2"},
		{Key: "system.device", Value: "raven"},
	})
	if len(result.Downgraded) != 1 || result.Downgraded[0] != "cpu.cpuParts" {
		t.Fatalf("downgraded = %v", result.Downgraded)
	}
	if !strings.Contains(result.Note, "被丢弃") {
		t.Fatalf("混合情形没提丢弃：%q", result.Note)
	}
	if result.Note == counterfactualDowngradeNote(result) {
		t.Fatalf("混合情形把真实变化整段吞掉了：%q", result.Note)
	}
}

// projectedDowngrades 的键集合必须与 suppressProjectedKernelChannels 的实际降级逐一对上。
//
// 这条是防漂：键集合若开始自己推（例如抄一份 kernelProvenanceDependents），两处口径会
// 各自演化，而这里漂了的后果是「说出一个其实没被降级的字段」——比不说更糟。
func TestProjectedDowngradesMatchSuppression(t *testing.T) {
	for _, tc := range []struct {
		name     string
		doc      Report
		wantKeys []string
	}{
		{"投影", projectedProbeDoc(), []string{
			"cpu.cpuCapacity", "cpu.cpuParts", "memory.cmaTotal", "memory.kernelMemTotal",
		}},
		{"诚实", primeProbeDoc(), nil},
	} {
		downgrades := projectedDowngrades(tc.doc.Parameters)

		// 事实来源：suppressProjectedKernelChannels 真的改过状态的行。
		suppressed, _ := suppressProjectedKernelChannels(tc.doc.Parameters)
		actual := []string{}
		for i := range tc.doc.Parameters {
			if tc.doc.Parameters[i].Status != suppressed[i].Status {
				actual = append(actual, tc.doc.Parameters[i].Group+"."+tc.doc.Parameters[i].Key)
			}
		}
		sort.Strings(actual)
		reported := make([]string, 0, len(downgrades))
		for key := range downgrades {
			reported = append(reported, key)
		}
		sort.Strings(reported)
		if strings.Join(actual, ",") != strings.Join(reported, ",") {
			t.Fatalf("%s：报告的键 %v 与实际降级的键 %v 不一致", tc.name, reported, actual)
		}
		sort.Strings(tc.wantKeys)
		if strings.Join(tc.wantKeys, ",") != strings.Join(reported, ",") {
			t.Fatalf("%s：键 = %v，想要 %v", tc.name, reported, tc.wantKeys)
		}
		// 每个键的原因都要具体到伪文件，不许落回兜底话术。
		for key, reason := range downgrades {
			if !strings.Contains(reason, "内核伪文件 /") || !strings.Contains(reason, "fd_stat_disagree") {
				t.Fatalf("%s 的原因没有点名伪文件与 basis：%q", key, reason)
			}
		}
	}
}
