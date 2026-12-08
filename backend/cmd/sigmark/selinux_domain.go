package main

import "strings"

// 采集器的 SELinux 域必须是普通应用域。
//
// ## 为什么这条成立
//
// 我们的采集器是**普通第三方应用**，它读 `/proc/self/attr/current` 得到的域必然是
// `untrusted_app` 系列（Android 按 targetSdk 加后缀：`untrusted_app`、`untrusted_app_27`、
// `untrusted_app_32`……）。
//
// 如果报出来的域是 `su` / `magisk` / `shell` / `system_app` / `platform_app`，
// 说明**这份报告不是由一个普通应用上下文读出来的**——它要么跑在 root 进程里，
// 要么被提升过权限。这种报告里的所有读数都要打折扣：权限更高的上下文能读到普通应用读不到的东西
// （这正是仓库纪律里「不以特权上下文读数冒充 App 可获得的值」那一条）。
//
// 实测（库里 5 份报告）：全部 `untrusted_app` ✓。
//
// ## 口径：只记缺口，不扣分
//
// 它证明「这份报告不是普通应用视角」，不证明「设备是假的」；而且域后缀随 targetSdk 变，
// 所以只做**前缀**判断，不做枚举。
func selinuxDomainFinding(parameters []Parameter) *scoreUndetermined {
	domain := identityComparableForm(parameterValue(parameters, "environment.selinuxDomain"))
	if domain == "" {
		return nil
	}
	// 允许 `untrusted_app` 与 `untrusted_app_NN`。
	if domain == "untrusted_app" || strings.HasPrefix(domain, "untrusted_app_") {
		return nil
	}
	return &scoreUndetermined{
		Axis: axisDeclaration, Keys: []string{"environment.selinuxDomain"},
		Reason: scoreReasonPrivilegedSelinuxDomain,
	}
}
