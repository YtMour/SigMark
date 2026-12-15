package main

import "testing"

// 歧义词命中和「次数不够」必须分开报。
//
// ## 为什么要分开
//
// 两者现在的表现是一样的（都是 unset、都不指控），但**修法相反**：
//
//   - below_attribution_floor：命中了可指认的厂商词（exynos=2），只是没到 5。
//     补采或降阈值就能定案——**再读一次有意义**。
//   - ambiguous：命中的全是 mali / tensor，这两个词不属于任何一家。
//     再读一万次也还是同一个答案——**补采没用**。
//
// 压成一个名字的结果是：有人看到 gap 就去调阈值，而调阈值永远解决不了
// 「这个词不属于任何一家」。这是「两个不同的缺口被压成一个名字」。
func TestSelinuxAmbiguousVersusBelowFloor(t *testing.T) {
	// 只有 mali：歧义词，不能指认，也不该说「次数不够」。
	onlyAmbiguous := parseSelinuxVendor("tier=t1;files=3;bytes=16959" +
		";exynos=0;slsi=0;gs101=0;tensor=0;qti=0;adreno=0;msm=0;kalama=0;mtk=0;mt6=0;kirin=0;mali=3")
	if !onlyAmbiguous.onlyAmbiguousPresent() {
		t.Fatalf("只有 mali 时应判为「只有歧义词」：%+v", onlyAmbiguous.Counts)
	}
	if onlyAmbiguous.anyTokenPresent() != true {
		t.Fatal("mali 也是 token，anyTokenPresent 应为真")
	}

	// exynos=2：可指认但次数不够。不是「只有歧义」。
	belowFloor := parseSelinuxVendor("tier=t1;files=3;bytes=16959" +
		";exynos=2;slsi=0;gs101=0;tensor=0;qti=0;adreno=0;msm=0;kalama=0;mtk=0;mt6=0;kirin=0;mali=0")
	if belowFloor.onlyAmbiguousPresent() {
		t.Fatal("exynos 是可指认的词，不该被判成「只有歧义」")
	}

	// 两者都有：有一个非歧义词出现，就不是「只有歧义」。
	mixed := parseSelinuxVendor("tier=t1;files=3;bytes=16959" +
		";exynos=2;slsi=0;gs101=0;tensor=0;qti=0;adreno=0;msm=0;kalama=0;mtk=0;mt6=0;kirin=0;mali=9")
	if mixed.onlyAmbiguousPresent() {
		t.Fatal("有 exynos 时不该判成「只有歧义」")
	}

	// 一个词都没有：不是「只有歧义」。
	none := parseSelinuxVendor("tier=t1;files=3;bytes=16959" +
		";exynos=0;slsi=0;gs101=0;tensor=0;qti=0;adreno=0;msm=0;kalama=0;mtk=0;mt6=0;kirin=0;mali=0")
	if none.onlyAmbiguousPresent() {
		t.Fatal("一个词都没有时，不该判成「只有歧义」")
	}
	if none.anyTokenPresent() {
		t.Fatal("一个词都没有时，anyTokenPresent 应为假")
	}
}

// 真机载荷（声明 qualcomm，策略是三星词 + 够数的联发科词）里 mali=2、tensor=0：
// 该走 foreign_policy，而不是任何 unset 分支。samsung 词自 2026-12-15 起只确认不指控
// （AOSP 模板残留），所以外来家族由联发科词指认——这条测试钉的是分支形状，不是家族名。
func TestSelinuxRealDeviceTakesForeignBranch(t *testing.T) {
	reading := parseSelinuxVendor("tier=t1;files=3;bytes=16959" +
		";exynos=9;slsi=11;gs101=4;tensor=0;qti=0;adreno=0;msm=0;kalama=0;mtk=6;mt6=6;kirin=0;mali=2")
	if reading.onlyAmbiguousPresent() {
		t.Fatal("有 exynos/slsi 时不该判成「只有歧义」")
	}
	foreign := reading.foreignFamilies("qualcomm")
	if len(foreign) == 0 {
		t.Fatalf("应判出外来家族：%+v", reading.Counts)
	}
	if family := sortedFamilyNames(foreign)[0]; family != "mediatek" {
		t.Fatalf("外来家族 = %q，应为 mediatek（samsung 只确认不指控）", family)
	}
	if _, ok := foreign["samsung"]; ok {
		t.Fatal("samsung 族还在指控：AOSP 模板残留没有分辨力")
	}
	// 而且本家族不能「确认」——声明的是 qualcomm，策略里没有 qualcomm 的词。
	if hits := reading.confirmedFamily("qualcomm"); len(hits) > 0 {
		t.Fatalf("声明 qualcomm 却被确认：%v", hits)
	}
}
