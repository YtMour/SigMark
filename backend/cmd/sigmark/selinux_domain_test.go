package main

import "testing"

// 采集器的 SELinux 域必须是普通应用域（untrusted_app 系列）。
//
// 实测（库里 5 份报告）：全部 untrusted_app ✓。
// 域是 su/shell/system_app 时，报告不是由普通应用上下文读出来的——其中读数不能当
// 「App 可获得的值」，这是仓库纪律里明写的一条。
func TestSelinuxDomainFlagsPrivilegedContexts(t *testing.T) {
	for _, domain := range []string{"su", "magisk", "shell", "system_app", "platform_app"} {
		gap := selinuxDomainFinding(scoreFixture(map[string]string{
			"environment.selinuxDomain": domain,
		}, nil))
		if gap == nil || gap.Reason != scoreReasonPrivilegedSelinuxDomain {
			t.Fatalf("%q 是特权域，没有报缺口：%+v", domain, gap)
		}
	}
}

// 反向：untrusted_app 与它的 targetSdk 后缀都必须沉默（Android 按 targetSdk 加后缀，这是真实形状）。
func TestSelinuxDomainSilentOnUntrustedAppVariants(t *testing.T) {
	for _, domain := range []string{"untrusted_app", "untrusted_app_27", "untrusted_app_32", "untrusted_app_34"} {
		values := map[string]string{"environment.selinuxDomain": domain}
		if gap := selinuxDomainFinding(scoreFixture(values, nil)); gap != nil {
			t.Fatalf("%q 是普通应用域，却被报了缺口：%+v", domain, gap)
		}
	}
}

// 读不到 → 沉默（那是 SELinux 通道自己的缺口，不是这一条）。
func TestSelinuxDomainSilentWhenMissing(t *testing.T) {
	if gap := selinuxDomainFinding(scoreFixture(map[string]string{}, nil)); gap != nil {
		t.Fatalf("没有读数却报了缺口：%+v", gap)
	}
}
