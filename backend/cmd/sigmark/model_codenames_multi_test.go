package main

import "testing"

// 多代号支持（2026-12-08 为「地区版/运营商版」先立的能力，再谈扩表）。
//
// 一个型号对应多个代号是真实存在的；表结构是 `codenames []string`，但此前没有一条目用到过，
// 也就没有守卫。这里钉住两件事：
//  1. 允许集合里的**任意一个**代号都算一致（不误伤地区版）；
//  2. 允许集合之外、但属于**另一台**已登记型号的代号，仍然判矛盾（不放过伪装）。
func TestMultiCodenameFamiliesAreHonoured(t *testing.T) {
	const model = "pixel 6 regional" // 只在本测试里存在，不动生产表
	modelCodenameExpectations[model] = codenameFamily{
		codenames: []string{"oriole", "oriole-b"},
		evidence:  "verified",
	}
	defer delete(modelCodenameExpectations, model)

	agrees := func(device string) bool {
		values := map[string]string{"system.model": model, "system.device": device}
		return modelCodenameConflict(scoreFixture(values, nil)) == nil
	}
	if !agrees("oriole") || !agrees("oriole-b") {
		t.Fatal("允许集合里的代号被判成了矛盾")
	}
	// 另一个已登记型号的代号：仍然要判矛盾。
	foreign := map[string]string{"system.model": model, "system.device": "lemonadep"}
	deduction := modelCodenameConflict(scoreFixture(foreign, nil))
	if deduction == nil {
		t.Fatal("属于另一台已登记型号的代号却没有判矛盾")
	}
	if deduction.Points != scoreModelCodenameConflictPoints {
		t.Fatalf("分值 = %d，想要 %d", deduction.Points, scoreModelCodenameConflictPoints)
	}
	// 表里认不出的代号：只报缺口，不判矛盾（表不全不是罪名）。
	stranger := map[string]string{"system.model": model, "system.device": "unknown-codename"}
	if modelCodenameConflict(scoreFixture(stranger, nil)) != nil {
		t.Fatal("认不出的代号被判成了矛盾——表不全不等于设备有问题")
	}
	if gap := modelCodenameMismatch(scoreFixture(stranger, nil)); gap == nil {
		t.Fatal("认不出的代号连缺口都没有报")
	}
}
