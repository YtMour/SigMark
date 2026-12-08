package main

import (
	"strings"
	"unicode"
)

// buildId 的自洽检查：构建号里写的代号，与设备自己声明的代号对不上。
//
// ## 为什么这条不需要基线
//
// BL2（改值没人发现）的正解是基线比对，但基线要有可信样本才成立——库里现在只有同一台机的
// 重复采集，造不出基线。这条换了个角度：**Android 的构建号里本来就带设备代号**。
//
//	AP2A.240905.003.F1  → 版本段 . 日期段 . 增量段（Pixel：不带代号）
//	UKQ1.230924.001     → 三星/一加：同样不带代号
//
// 实测（2026-12-08，库里 5 份报告）：`buildId` 的四种取值里都没有代号段——
// 所以**不能**用「构建号里必须出现代号」当判据，那会把所有诚实机判成可疑。
//
// 于是这条判据只做**反向**的一件事：构建号里**出现了某个已登记代号**、而那个代号不是本机
// 声明的代号时，报矛盾。没出现任何登记代号 → 一个字都不说。
//
// 这是「认得出的矛盾」而不是「认不出的猜测」，与型号↔代号那条同一口径。
func buildIdCodenameConflict(parameters []Parameter) *scoreDeduction {
	read := func(key string) string {
		for _, parameter := range parameters {
			if parameter.Group+"."+parameter.Key != key {
				continue
			}
			if parameter.Status == "AVAILABLE" && parameter.Value != nil {
				return strings.TrimSpace(*parameter.Value)
			}
			return ""
		}
		return ""
	}
	buildID := identityComparableForm(read("system.buildId"))
	device := identityComparableForm(read("system.device"))
	if buildID == "" || device == "" {
		return nil
	}
	// 构建号里出现的是**本机代号**：一致，不出声。
	if containsCodenameToken(buildID, device) {
		return nil
	}
	// 构建号里出现了**别的已登记代号**：这才是矛盾。
	for _, foreign := range registeredCodenames() {
		if foreign == device {
			continue
		}
		if containsCodenameToken(buildID, foreign) {
			return &scoreDeduction{
				Code: scoreCodeBuildIdCodenameConflict, Label: "build_id_codename_conflict",
				Axis: axisDeclaration, Points: scoreBuildIdCodenameConflictPoints,
				Keys: []string{"system.buildId", "system.device"},
				Detail: "构建号 " + read("system.buildId") + " 里带着代号 " + foreign +
					"，而设备声明自己是 " + read("system.device") +
					"。构建号是镜像里写死的，改属性不会跟着改——这一处只能是被改过的",
			}
		}
	}
	return nil
}

// containsCodenameToken 判断代号是否作为**独立词**出现在构建号里。
//
// 不用 strings.Contains：`raven` 是 `ravenna` 的前缀，`oriole` 也可能出现在别的单词中间。
// 独立词 = 前后都不是字母数字。这一条决定了误报率，比判据本身更值得写清。
func containsCodenameToken(haystack, codename string) bool {
	if codename == "" || len(codename) < 4 {
		// 太短的代号（例如两字符的 RRO tag）当词匹配会到处命中，直接不认。
		return false
	}
	for start := 0; start+len(codename) <= len(haystack); start++ {
		if haystack[start:start+len(codename)] != codename {
			continue
		}
		beforeOK := start == 0 || !isWordRune(rune(haystack[start-1]))
		afterOK := start+len(codename) == len(haystack) || !isWordRune(rune(haystack[start+len(codename)]))
		if beforeOK && afterOK {
			return true
		}
	}
	return false
}

func isWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r)
}

// registeredCodenames 汇总登记表里所有代号（去重、小写）。
//
// 只认「我们自己登记过的」代号：未登记的代号出现在构建号里，我们无从判断它是本机还是别的机器，
// 那时保持沉默比猜更诚实。
func registeredCodenames() []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(modelCodenameExpectations))
	for _, family := range modelCodenameExpectations {
		for _, codename := range family.codenames {
			key := identityComparableForm(codename)
			if key == "" || seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, key)
		}
	}
	return out
}
