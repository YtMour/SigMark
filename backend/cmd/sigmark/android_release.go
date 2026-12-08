package main

import "strings"

// Android 版本名与 API 级别必须成对。
//
// ## 为什么这条成立
//
// Android 的「版本名 ↔ API 级别」是**平台规定的一一对应**，不是厂商自由发挥：
//
//	9 → 28、10 → 29、11 → 30、12 → 31、12L → 32、13 → 33、14 → 34、15 → 35、16 → 36
//
// `Build.VERSION.RELEASE` 与 `Build.VERSION.SDK_INT` 读的是同一份系统属性，
// 所以两者必然落在同一对映射上。改其中一个（例如把 release 改成 15 骗「新系统」）
// 而另一个不动，就是本判据要抓的形状。
//
// ## 只在 release 出现在映射表里时判
//
// 表外的版本名（未来的 17、厂商自造的 "14.0.1"）一律**沉默**——认不出就不判，
// 这是本批所有判据的同一条纪律。表本身是**标准**，不是设备登记表，所以扩它的风险很低：
// 新版本发布时补一行即可，且不补也不会误报（只会沉默）。
//
// 实测（库里 5 份报告）：`14 / 34`，全部匹配。
//
// ## 口径：只记缺口，不扣分
func releaseApiFinding(parameters []Parameter) *scoreUndetermined {
	release := identityComparableForm(parameterValue(parameters, "system.release"))
	api, okApi := parseInteger(parameterValue(parameters, "system.api"))
	if release == "" || !okApi {
		return nil
	}
	expected, known := androidApiOfRelease(release)
	if !known {
		return nil
	}
	if api == expected {
		return nil
	}
	return &scoreUndetermined{
		Axis: axisDeclaration, Keys: []string{"system.release", "system.api"},
		Reason: scoreReasonReleaseApiMismatch,
	}
}

// androidApiOfRelease 是「版本名 → API 级别」的标准映射。
//
// 只收**已发布**的版本。`12L` 是官方的 12L 大屏版（API 32），单独列出。
func androidApiOfRelease(release string) (int, bool) {
	switch strings.TrimSpace(release) {
	case "8.0", "8":
		return 26, true
	case "8.1":
		return 27, true
	case "9":
		return 28, true
	case "10":
		return 29, true
	case "11":
		return 30, true
	case "12":
		return 31, true
	case "12l":
		return 32, true
	case "13":
		return 33, true
	case "14":
		return 34, true
	case "15":
		return 35, true
	case "16":
		return 36, true
	}
	return 0, false
}
