package main

// 扣分分类（V3-W3）：R11 的作用域。
//
// R11 的原语义是「任何扣分都不许戴 A」：任何轴上挂着扣分，A→B。这条规则的动机是
// 怀疑——有东西 disagreed，就不能说「一致」。但 2026-12-16 的真机盘点暴露出一种
// 「disagreement」是结构性的：OVERLAY_PATH_CONFLICT 的冲突对是「代号通道值 vs
// 目录通道值」，目录通道记的是**目录名**（ym），不是代号声明——任何跑定制 ROM 的
// 真机上这条冲突都必报，诚实的 8642a78a 就被这一条把 94/A 压成 94/B。
//
// 于是分类表只回答一个问题：这条扣分的「disagreement」是不是两个独立声明互相矛盾？
//
//   - disagreement：两侧都是声明或登记事实（型号↔代号登记表、硬件通道↔硬件通道、
//     system.device↔overlay 代号）——压 A 的资格保留；
//   - observation：有一侧不是同类声明（目录通道的值只是目录名）——不压 A，
//     分数与扣分明细照旧发布，档由加权分自己决定。
//
// 缺省是 disagreement：表外编码一律保留 R11 原语义（旧文档没有 class 字段，
// 零值不等于 observation，行为逐字节不变）。唯一需要逐实例判的是 OVERLAY_PATH_CONFLICT——
// 看冲突对：两个值都在登记表的代号栏里是两台设备声明的矛盾；有一侧只登记在
// productDirs 栏（ym 就是这种）或根本没登记，就是观察。
type deductionClass string

const (
	classDisagreement deductionClass = "disagreement"
	classObservation deductionClass = "observation"
)

// 代号栏查询复用 blindspot_scan.go 的 registeredCodename（语义正是这一条要的：
// 值在 modelCodenameExpectations 的代号栏里；productDirs 栏不算，ym 是目录名）。

// deductionClassesReviewed 是 V3-W4 分诊的复核表：每个会发扣分的编码逐条过了一遍，
// 13 条 disagreement（两侧都是声明或登记事实：型号↔代号、硬件通道↔硬件通道、
// 声明↔内核/登记表、attestation 链↔声明），1 条条件式。复核的守卫是
// TestDeductionClassReviewCoversEveryEmittingCode：源码里新长出一个扣分编码而
// 没进这张表，测试就红。
var deductionClassesReviewed = map[string]deductionClass{
	"ATTESTATION_CONFLICT":        classDisagreement, // attestation 链 vs 声明
	"STRUCTURAL_VIRTUAL_EVIDENCE": classDisagreement, // 结构证据 vs 真机声明
	"QEMU_BOOT_FLAG":              classDisagreement, // bootloader vs 真机声明
	"HARDWARE_CHANNEL_CONFLICT":   classDisagreement, // 硬件通道 ↔ 硬件通道
	"FOREIGN_PROFILE":             classDisagreement, // 画像 vs 硬件标签
	"OVERLAY_CODENAME_MISMATCH":   classDisagreement, // system.device vs overlay 代号
	"OVERLAY_PATH_CONFLICT":       "",                // 条件式：逐实例看冲突对（见 overlayPathConflictIn）
	"FRESH_BOOT_ON_AGED_ROM":      classDisagreement, // 使用史 ↔ ROM 年龄
	"DECLARATION_TIMELINE_INVERSION": classDisagreement, // 声明时间线倒挂
	"SOC_FREQ_TABLE_MISMATCH":        classDisagreement, // 频率表 vs 内核
	"BOOT_STATE_SELF_CONSISTENCY":    classDisagreement, // 启动状态自洽
	"APP_PROVENANCE":                 classDisagreement, // 应用来源自洽
	"PRIVILEGED_SELINUX_DOMAIN":      classDisagreement, // 域 vs 特权声明
	// 经注册表探针发出、构造点用常量 scoreCodeModelCodenameConflict 引用，
	// 源码扫描的模式 1 看不见它，所以它在这张表里以名字出现。
	"MODEL_CODENAME_CONFLICT": classDisagreement,
}