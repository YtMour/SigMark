package main

import (
	"fmt"
	"strings"
	"testing"
)

// overlay 单元的第二条通道：镜像内两条**都可读**的路径指向不同的设备。
//
// 这组测试守的不是「扣 15 分」这个数字，而是四条边界。每一条都对应过去踩过的一个坑：
//
//  1. **一致就不扣**（63 份带该字段的归档报告里 62 份是这个形状）——否则整批历史报告的
//     判定全会动；
//  2. **读不到不扣**（`unknown` / `denied` / 非 AVAILABLE）——P1 的错误形状：把读不到当可疑；
//  3. **不新增计量单位**——分母一动，覆盖率、契约测试、全部 golden 一起动；
//  4. **不单独压档**——只在一个 OEM 上验证过的通道，不能独自把设备推进「有疑点」。
//
// 底稿不是编的：下面这份值逐条抄自归档报告 5a03dfbc（原版 Pixel 6，2026-12-07 实测
// 100/A 的那一份），包括它自己的 overlay 证据串。用它当干净锚点，`-15 → 85` 这个边界
// 才有意义——否则「85 还是 A」只是算术，不是对一台真实诚实设备的结论。

// honestPixel6Evidence 是原版 Pixel 6 的归档读数（报告 5a03dfbc）。
//
// 与 score_test.go 的 pixel6Evidence 不是同一份东西：那一份是**伪装**测试机
// （corot 镜像套 oriole overlay，却声明 Dimensity 9200+），它本身就带着 30+15 的扣分，
// 拿来当「干净设备」会把这个测试要证明的东西污染掉。
func honestPixel6Evidence() map[string]string {
	return map[string]string{
		"app.debuggerConnected":             "否",
		"cpu.cpuCapacity":                   "160/498/1024",
		"cpu.cpufreqTable":                  "300000/574000/738000/930000..1803000;400000/553000/696000/799000..2253000;500000/851000/984000/1106000..2802000",
		"cpu.cpuParts":                      "0x41:0xd05×4 / 0x41:0xd0b×2 / 0x41:0xd44×2",
		"cpu.hardware":                      "oriole",
		"environment.drmSecurityLevel":      "L3",
		"environment.hookSignals":           "none",
		"environment.overlayDeviceCodename": "oriole",
		"environment.overlayEvidence":       "rro:oriole / vendor_dir:oriole / product_dir:oriole / sku:gb7n6",
		"environment.rootManagerVisible":    "none",
		"environment.rootMountHints":        "none",
		"environment.selinuxDomain":         "untrusted_app",
		"environment.tracerPid":             "0",
		"environment.userProfile":           "owner",
		"environment.verityMode":            "enforcing",
		"memory.cmaTotal":                   "652 MiB",
		"memory.kernelMemTotal":             "7.44 GiB",
		"memory.physicalRam":                "7.44 GiB",
		"memory.totalRam":                   "7.44 GiB",
		"runtime.glesRenderer":              "Mali-G78",
		"system.api":                        "34",
		"system.board":                      "oriole",
		"system.boardPlatform":              "gs101",
		"system.bootCount":                  "5",
		"system.buildTime":                  "2024-08-15T20:56:17Z",
		"system.device":                     "oriole",
		"system.hardwareSku":                "GB7N6",
		"system.initialSdk":                 "31",
		"system.model":                      "Pixel 6",
		"system.partitionBuildDates":        "system 2024-08-15 · vendor 2024-08-15 · product 2024-08-15 · odm 2024-08-15 · system_ext 2024-08-15",
		"system.patch":                      "2024-09-05",
		"system.product":                    "oriole",
		"system.propertyDevice":             "oriole",
		"system.propertyModel":              "Pixel 6",
		"system.sku":                        "GB7N6",
		"system.socModel":                   "Tensor",
		"system.selinux":                    "Enforcing（强制模式）",
	}
}

func pathConflictDeductions(score deviceScore) []scoreDeduction {
	out := []scoreDeduction{}
	for _, axis := range score.Axes {
		for _, deduction := range axis.Deductions {
			if deduction.Code == "OVERLAY_PATH_CONFLICT" {
				out = append(out, deduction)
			}
		}
	}
	return out
}

// 干净锚点自己先说清楚：它就是 100/A。这一条失败时，后面所有「-15 之后还是不是 A」
// 的断言都不再有意义，所以先把它钉住。
func TestHonestPixel6AnchorIsClean(t *testing.T) {
	score := scoreEvidenceAt(honestPixel6Evidence(), nil, 2026)
	if derefScore(score.Value) != 100 || score.Band != bandA {
		t.Fatalf("干净锚点 = %v/%s，想要 100/A（归档报告 5a03dfbc 的实测判定）",
			derefScore(score.Value), score.Band)
	}
}

// 一致就不扣：三条路径同名时，这条通道一个字都不许加进账本，判定也不许动。
func TestOverlayPathConflictIsFreeOnAConsistentImage(t *testing.T) {
	values := honestPixel6Evidence()
	with := scoreEvidenceAt(values, nil, 2026)

	if got := pathConflictDeductions(with); len(got) != 0 {
		t.Fatalf("一致的三条路径被扣了分：%+v", got)
	}

	// 把证据串整个删掉，判定必须一模一样：这条通道没有让同一份报告变成另一种结论。
	without := honestPixel6Evidence()
	delete(without, "environment.overlayEvidence")
	baseline := scoreEvidenceAt(without, nil, 2026)
	if derefScore(baseline.Value) != derefScore(with.Value) || baseline.Band != with.Band {
		t.Fatalf("带上一致证据后判定变了：%v/%s → %v/%s",
			derefScore(with.Value), with.Band, derefScore(baseline.Value), baseline.Band)
	}
}

// 读不到不扣：`unknown` 是「目录里没有 AOSP 命名的文件」，`denied` 是「列举被拒」。
// 两者都不是「与另一条路径矛盾」。把它们当矛盾就是 P1（把 RESTRICTED 当可疑）的翻版。
func TestOverlayPathConflictDoesNotPriceUnreadablePaths(t *testing.T) {
	cases := map[string]string{
		"目录可读但没有匹配文件": "rro:lemonadep / vendor_dir:unknown / product_dir:unknown",
		"目录列举被拒":      "rro:lemonadep / vendor_dir:denied / product_dir:unknown",
		"最后一条路径被拒":    "rro:lemonadep / vendor_dir:lemonadep / product_dir:denied",
		"只有一条可读路径":    "rro:lemonadep / vendor_dir:unknown",
		"证据串被截断成半截":   "rro:lemonadep / vendor_dir:lemo",
		"空值":          "",
	}
	for name, evidence := range cases {
		values := honestPixel6Evidence()
		values["environment.overlayEvidence"] = evidence
		score := scoreEvidenceAt(values, nil, 2026)
		if got := pathConflictDeductions(score); len(got) != 0 {
			t.Errorf("%s（%q）被扣了分：%+v —— 读不到不是可疑", name, evidence, got)
		}
	}
}

// 两个可读路径真的不一致时才扣，且扣 15 分、账本指得回字段。
func TestOverlayPathConflictPricesReadableDisagreement(t *testing.T) {
	values := honestPixel6Evidence()
	// 真实报告 f99d9b6c（NE2213 伪装机）的形状：三个声明都说 lemonadep，
	// 只有 /product/overlay 说 ym。
	values["system.device"] = "lemonadep"
	values["system.propertyDevice"] = "lemonadep"
	values["environment.overlayDeviceCodename"] = "lemonadep"
	values["environment.overlayEvidence"] =
		"rro:lemonadep / vendor_dir:unknown / product_dir:ym / conflict:rro:lemonadep!=product_dir:ym"

	score := scoreEvidenceAt(values, nil, 2026)
	got := pathConflictDeductions(score)
	if len(got) != 1 {
		t.Fatalf("想要恰好一条 OVERLAY_PATH_CONFLICT，实际 %+v", got)
	}
	deduction := got[0]
	if deduction.Points != overlayPathConflictPoints {
		t.Fatalf("points = %d，账本用的是 %d", deduction.Points, overlayPathConflictPoints)
	}
	// 契约数字单独钉一次：常量被改小会让边界悄悄变宽松，而这条规则的定价理由正是
	// 「15 分刚好不能单独把干净设备挪出 A」（见 overlayPathConflictPoints 的注释）。
	if overlayPathConflictPoints != 15 {
		t.Fatalf("overlayPathConflictPoints = %d，契约是 15", overlayPathConflictPoints)
	}
	if deduction.Label != "hardware_declaration_conflict" {
		t.Fatalf("label = %q：本通道不是第十一个标签，而是那条标签的第二条通道", deduction.Label)
	}
	if deduction.Axis != axisDeclaration {
		t.Fatalf("axis = %q，应该在声明轴", deduction.Axis)
	}
	if !strings.Contains(deduction.Detail, "rro=lemonadep") || !strings.Contains(deduction.Detail, "product_dir=ym") {
		t.Fatalf("明细没有点出是哪两条路径吵架：%q", deduction.Detail)
	}
	// keys 必须是**字段名**。`product_dir` 是通道名，参数表里没有这个键，
	// 写进去等于让运维去查一个不存在的字段。
	for _, key := range deduction.Keys {
		if err := knownParameterKey(key); err != nil {
			t.Errorf("keys 里出现非字段名 %q：%v", key, err)
		}
	}
	if !containsString(deduction.Keys, "environment.overlayEvidence") {
		t.Fatalf("keys 必须包含 environment.overlayEvidence：%v", deduction.Keys)
	}
	if !containsString(deduction.Keys, "environment.overlayDeviceCodename") {
		t.Fatalf("rro 一侧的证据字段必须指出来：%v", deduction.Keys)
	}
}

// knownParameterKey 检查一个字符串是不是字段字典里真的存在的键。
//
// 直接查 dictionary() 而不是硬编码两个键：账本上的 keys 会被渲染成 <code>，
// 运维点进去是按字段名去查参数的。写一个不存在的名字（例如把通道名 `product_dir`
// 当字段）会让人去查一个永远查不到的东西，然后怀疑自己看错了。
func knownParameterKey(key string) error {
	for _, field := range dictionary() {
		if field.Key == key {
			return nil
		}
	}
	return fmt.Errorf("字段字典里没有这个键")
}

// 不新增计量单位：带着冲突行的那台设备声明轴覆盖率仍然是 1.0。
//
// 这是「分母还是 3」的另一种证法。加第四个单元会让它掉到 0.75，而 0.75 不是
// 「这台设备答了三个问题、还有一个没答」的诚实说法——它答完了。
func TestOverlayPathConflictKeepsTheDeclarationDenominator(t *testing.T) {
	values := honestPixel6Evidence()
	values["environment.overlayEvidence"] =
		"rro:oriole / product_dir:ym / conflict:rro:oriole!=product_dir:ym"
	score := scoreEvidenceAt(values, nil, 2026)
	declaration := scoreAxisByCode(t, score, axisDeclaration)
	if declaration.Coverage != 1 {
		t.Fatalf("声明轴覆盖率 = %v，想要 1：路径冲突没有新增计量单位", declaration.Coverage)
	}
}

// 代号对读不到、路径冲突命中：这一格算**有结论**，不再报「这一格没判」。
//
// 否则会出现「同一件事既扣了 15 分、又被列进本次判断不覆盖的通道」——读者只能得出
// 「这个扣分是猜的」。不可比的那一侧要写进扣分明细，而不是写成缺口。
//
// 注意这里只删 overlayDeviceCodename、保留 system.device：删掉 system.device 会同时让
// **hardware 标签**自己也读不出身份通道（它的证据表里有这个键），那条单元退回未判是
// 诚实的，与本单元无关——本测试要证的是「overlay 这一格没有因为代号对不可比而退回未判」。
func TestOverlayPathConflictDecidedWhenCodenamePairIsUnreadable(t *testing.T) {
	values := honestPixel6Evidence()
	delete(values, "environment.overlayDeviceCodename")
	values["environment.overlayEvidence"] =
		"rro:lemonadep / product_dir:ym / conflict:rro:lemonadep!=product_dir:ym"
	score := scoreEvidenceAt(values, nil, 2026)

	got := pathConflictDeductions(score)
	if len(got) != 1 {
		t.Fatalf("想要一条扣分，实际 %+v", got)
	}
	if !strings.Contains(got[0].Detail, "不可比") {
		t.Fatalf("明细必须说明代号对不可比：%q", got[0].Detail)
	}
	declaration := scoreAxisByCode(t, score, axisDeclaration)
	if declaration.Coverage != 1 {
		t.Fatalf("覆盖率 = %v，想要 1：路径冲突是一个结论，不该让这一格退回未判",
			declaration.Coverage)
	}
}

// 不压档：一台本来 100/A 的诚实设备带上这条冲突，落到 94 —— **B**，不是 C/D。
//
// 计价是声明轴上的 15 分，声明轴权重 40，所以总分只掉 6 分（100 → 94）。**落 B 不是
// 副作用**：R11 规定任何一条扣分都不许戴 A「一致」，而这条通道抓的正是镜像自己跟自己
// 矛盾。这条测试真正钉住的是**上界**：它单独绝不可能把设备推进 C/D——那是误报率的分母
// （baseline_devices.expected_band 只允许 A/B），一条只在一个 OEM 上验证过的通道不该
// 有能力制造误报。
func TestOverlayPathConflictCannotAloneReachCD(t *testing.T) {
	values := honestPixel6Evidence()
	values["environment.overlayEvidence"] =
		"rro:oriole / product_dir:ym / conflict:rro:oriole!=product_dir:ym"
	score := scoreEvidenceAt(values, nil, 2026)

	declaration := scoreAxisByCode(t, score, axisDeclaration)
	if derefScore(declaration.Score) != 85 {
		t.Fatalf("声明轴 = %v，想要 85（100 − 15）", derefScore(declaration.Score))
	}
	if derefScore(score.Value) != 94 {
		t.Fatalf("总分 = %v，想要 94（40%% × 85 + 35 + 25）", derefScore(score.Value))
	}
	if score.Band != bandB {
		t.Fatalf("干净设备 + 一条路径冲突 = %v/%s，想要 94/B：R11 一有扣分就不许戴 A",
			derefScore(score.Value), score.Band)
	}
	if score.Band == bandC || score.Band == bandD {
		t.Fatalf("一条路径冲突把设备推进了 %s：那会变成误报，本通道不许独自到 C/D", score.Band)
	}
	if score.Decisive || len(score.Caps) != 0 {
		t.Fatalf("路径冲突不许产生决定性上限：decisive=%v caps=%+v", score.Decisive, score.Caps)
	}
}

// 形状读不懂时既不猜也不扣：协议层本该挡住非法串，走到这里说明有人绕过了校验，
// 那是**采集缺陷**，不是设备的罪证。
func TestOverlayPathConflictIgnoresRowsItCannotParse(t *testing.T) {
	cases := []string{
		"conflict:garbage",
		"conflict:rro:oriole!=oriole",
		"conflict:rro!=product_dir",
		"conflict:rro:oriole=product_dir:ym",
		"conflict:",
		"conflict:rro:oriole / product_dir:ym",
	}
	for _, evidence := range cases {
		values := honestPixel6Evidence()
		values["environment.overlayEvidence"] = evidence
		score := scoreEvidenceAt(values, nil, 2026)
		if got := pathConflictDeductions(score); len(got) != 0 {
			t.Errorf("读不懂的 %q 被当成了罪证：%+v", evidence, got)
		}
	}
}

// 非 AVAILABLE 状态一律不算：RESTRICTED 是「被拒」，UNAVAILABLE 是「没有」，
// 两者都不是「有证据说两条路径不一致」。
func TestOverlayPathConflictNeedsAnAvailableReading(t *testing.T) {
	for _, status := range []string{"RESTRICTED", "UNAVAILABLE", "ERROR"} {
		values := honestPixel6Evidence()
		// 状态行单独给，不给值：真实报告里同一键只有一行。
		delete(values, "environment.overlayEvidence")
		score := scoreEvidenceAt(values, map[string]string{
			"environment.overlayEvidence": status,
		}, 2026)
		if got := pathConflictDeductions(score); len(got) != 0 {
			t.Errorf("status=%s 时仍然扣分：%+v", status, got)
		}
	}
}
