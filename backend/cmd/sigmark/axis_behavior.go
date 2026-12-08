// 行为轴：虚拟化/模拟器痕迹，以及「拒绝读」本身的定价。
//
// 从 score.go 拆出。这一轴是误插事故的高发区：qemu 启动标志、结构型虚拟证据、
// 固件读取被拒三类判据共用同一张「已定价」表（alreadyPriced），插错分支会让某条
// 判据只在别人的分支里执行——代码在、永不运行。独立成文件后这类改动一眼可见。
package main

import "strings"

// Axis-internal weight tables. A label may appear in exactly one table; the
// virtual_build_markers exception is handled explicitly in declarationAxis().
// behaviorScoreTable is the priced part of the behavior axis: six labels, each with a
// nominal point value on the axis's own 0–100 scale.
//
// Two of the ten profile labels are deliberately NOT here — see
// behaviorDisplayOnlyLabels. They stay in the profile (the console shows them) but they
// are not priced and they do not enter this axis's coverage denominator, because a
// coverage number that counts channels nobody scores is measuring the wrong thing.
var behaviorScoreTable = []struct {
	Label    string
	Code     string
	Points   int
	Decisive bool
	Detail   string
}{
	{"hook_injection", "HOOK_INJECTION", 25, false, "hook 或非原生挂载痕迹不是 none"},
	{"debugger_attached", "DEBUGGER_ATTACHED", 20, false, "调试器已连接（直连标志或 TracerPid）"},
	{"selinux_permissive", "SELINUX_PERMISSIVE", 15, false, "SELinux 处于宽容模式"},
	{"root_manager_visible", "ROOT_MANAGER_VISIBLE", 12, false, "可见 root 管理器包"},
	{"multi_open", "MULTI_OPEN", 8, false, "运行在分身／工作资料中"},
	{"virtual_build_markers", "VIRTUAL_BUILD_MARKERS", 35, true, "构建标记指向模拟器或虚拟设备"},
}

// structuralVirtualPoints prices a *self-contradiction*, not a name match.
//
// It exists because VIRTUAL_BUILD_MARKERS is answered by the device itself: it reads
// cpu.hardware / system.product / system.device, three strings an emulator chooses. LDPlayer
// 9 reports qcom / RMX5010 / unicorn and the 35-point decisive rule never fires — measured,
// report ce1bdc7f-f128-4e8b-a225-bbeb2bee7c35, verdict `?`.
//
// The channels behind this constant are different in kind: cpu.cpuInfo is a /proc read the
// emulator passes through from its host, and system.boardPlatform asks whether the platform
// string is a plausible SoC codename at all. Only the first is expensive to fake.
//
// CORRECTION, measured on LDPlayer 9 over adb: system.boardPlatform is read from the
// property ro.board.platform, so it costs one `setprop` — the same price as the three keys
// the blocklist already reads. An earlier version of this comment called it a build
// artifact and implied both channels had to be rewritten by different mechanisms. That was
// wrong. What actually holds is:
//
//	channel 1 (cpuInfo):        /proc/cpuinfo, -r--r--r--, shell writes are denied
//	channel 2 (boardPlatform):  ro.board.platform, one setprop clears it
//
// So the rule's real strength is one hard channel plus one soft one, not two hard ones. Set
// ro.board.platform to a real codename and channel 2 goes blind; the 35 points then rest
// entirely on channel 1. TestRedteamFakingPlatformAloneIsCheap and
// TestRedteamCpuInfoSurvivesPlatformRewrite pin that boundary.
//
// Same 35 points and decisive as the blocklist rule, and the two are mutually exclusive in
// scoring: see structuralVirtualDeduction, which stays silent when the marker rule already
// hit, so one device is never charged twice for one cause (R2).
const structuralVirtualPoints = 35

// qemuBootFlagPoints prices the third virtualisation channel: system.bootQemu == "1".
//
// Same 35 as the other two because it is the same fact observed a third way, and the three
// are mutually exclusive in scoring (see qemuBootFlagDeduction and structuralVirtualDeduction).
// Charging 35 per channel would let one emulator collect 105 points for one cause.
//
// It is the weakest of the three, not the strongest, despite coming from the bootloader:
// a property can be deleted, and a deleted property is indistinguishable from one that was
// never set. So it can only add evidence — its absence proves nothing.
const qemuBootFlagPoints = 35

// firmwareVirtualPoints prices the two channels that are not properties: DMI presence and
// loaded virtio drivers. Same 35 as the rest because it is the same fact again, and all
// five channels are mutually exclusive in scoring (see firmwareVirtualDeductions).
const firmwareVirtualPoints = 35

// behaviorDisplayOnlyLabels are the profile labels this axis reports but does not price.
// Naming them is the whole point: an omission that is written down can be reviewed, and
// TestScoreBehaviorAccountsForEveryLabel fails if a new label is added to the profile and
// silently dropped here — which is exactly what happened to these two.
//
// Why not price them:
//   - software_drm: a Widevine L3 tier is a playback capability, not a disguise signal.
//     The clean MI 8 anchor reports L3; pricing it would turn a stock device into a
//     "有疑点" one, i.e. a false positive on the negative control.
//   - rom_verification: verity off / debuggable is a real state, but on its own it says
//     the bootloader is unlocked, which is a normal choice rather than evidence of a
//     misdescribed device. Worth showing, not worth a band.
//
// The cost of this choice is documented in docs/SECURITY-SCORE.md §2.3 and §5.2: the
// behavior axis has six priced labels, not eight, and its coverage is 6-based.
var behaviorDisplayOnlyLabels = []string{"rom_verification", "software_drm"}

// behaviorAxis prices what the device *does*: the ten profile labels the behaviour table
// owns, plus the three virtualization channels that read raw parameters (structural,
// qemu boot flag, firmware). gates 是可选闸门（见 scoreGateOf）。
func behaviorAxis(labels []profileLabel, parameters []Parameter, gates ...scoreGate) (scoreAxis, []scoreCap, []scoreUndetermined) {
	gate := scoreGateOf(gates)
	axis := newScoreAxis(axisBehavior)
	caps := []scoreCap{}
	undetermined := []scoreUndetermined{}
	decided, total := 0, 0
	markerHit := false
	for _, rule := range behaviorScoreTable {
		label, _ := scoreLabelByCode(labels, rule.Label)
		total++
		switch label.State {
		case "hit":
			decided++
			keys := scoreAvailableKeys(label)
			detail := rule.Detail + "：" + scoreEvidenceSummary(label, keys)
			axis.Deductions = append(axis.Deductions, scoreDeduction{Code: rule.Code, Label: rule.Label,
				Axis: axis.Code, Points: rule.Points, Keys: keys, Detail: detail})
			// §5.1: a hit still has to name the rows it could not read. Otherwise the
			// administrator sees "hook detected" and never learns that the mount-hint row
			// was RESTRICTED, which is the difference between one channel and two.
			if gaps, reason := scoreUnreadableKeys(label); len(gaps) > 0 {
				undetermined = append(undetermined, scoreUndetermined{Axis: axis.Code,
					Keys: gaps, Reason: reason})
			}
			if rule.Decisive {
				caps = append(caps, scoreCap{Code: "DECISIVE_VIRTUAL_BUILD", Band: bandD, Reason: detail})
				markerHit = true
			}
		case "not_observed":
			decided++
		default:
			undetermined = append(undetermined, scoreUndeterminedFor(axis.Code, label))
		}
	}
	// One cause, one deduction: the structural channel only speaks when the blocklist
	// stayed silent. It adds itself after the table so the deduction order stays stable.
	//
	// It must still be *finalized*, which is why the axis is finalized after this point
	// rather than before it: appending a 35-point deduction to an axis whose score was
	// already computed printed a document that contradicted itself — deductions summing to
	// 50 next to an axis score of 85 (= 100 − 15), and a weighted total that could not be
	// recomputed from either. Measured on LDPlayer 9, where the structural channel is the
	// one that fires: the axis claimed 85 while its own ledger said 50.
	if deduction, ok := structuralVirtualDeduction(parameters, markerHit); ok {
		axis.Deductions = append(axis.Deductions, deduction)
		caps = append(caps, scoreCap{Code: "DECISIVE_VIRTUAL_BUILD", Band: bandD, Reason: deduction.Detail})
		markerHit = true // one cause, one deduction: the qemu flag must not charge again.
	}
	// The QEMU boot flag is the third channel, and the last one to speak. It is the
	// device's own bootloader telling the kernel it is under QEMU, which is why it is
	// priced at the same 35 as the other two: it is the same fact, observed differently.
	//
	// It only speaks when neither of the other two did (R2), so a device that reports all
	// three does not collect 105 points for one cause.
	//
	// 环境闸门：字段集 <26 的报告里 system.bootQemu 这条通道根本不存在（since=26）。
	// 「不存在」不能被读成「读到了干净的 0」——真机和缺字段的老报告在文档上会变得
	// 一模一样，而这恰恰是这一整轮要消灭的那类误读。所以这里不判它：既不扣分，也不
	// 让它的缺席冒充阴性，改由下面的环境缺口把它记成 unknown。
	if !gate.environmentUnknown() {
		if deduction, ok := qemuBootFlagDeduction(parameters, markerHit); ok {
			axis.Deductions = append(axis.Deductions, deduction)
			caps = append(caps, scoreCap{Code: "DECISIVE_VIRTUAL_BUILD", Band: bandD, Reason: deduction.Detail})
			markerHit = true
		}
	}
	// The firmware and driver channels are stronger than any property, because they are not
	// properties: DMI is a table the kernel registers or does not, and /sys/module is the set
	// of drivers the running kernel actually loaded. setprop and resetprop cannot touch
	// either one. They are still priced the same 35 and still yield to the channels above
	// (R2), so a device that trips several of them is charged once.
	for _, deduction := range firmwareVirtualDeductions(parameters, markerHit) {
		axis.Deductions = append(axis.Deductions, deduction)
		caps = append(caps, scoreCap{Code: "DECISIVE_VIRTUAL_BUILD", Band: bandD, Reason: deduction.Detail})
		markerHit = true
	}
	// A refusal to answer is not a conviction, so it is appended after every decisive channel
	// has had its chance (R2) and it never adds a cap. It is the last thing the axis says
	// because it is the weakest thing the axis can say: something was asked and not answered.
	axis.Deductions = append(axis.Deductions, firmwareReadDeniedDeductions(parameters, markerHit)...)
	// The refusal channels are named, not priced. A RESTRICTED cpuInfo is not evidence of
	// anything except that the question went unanswered, and pricing it would mean charging
	// a device for its own lockdown — the same reason FIRMWARE_READ_DENIED sits at 10 and
	// never carries a cap. Before this line the two structural keys were invisible to the
	// ledger: the channel said nothing and the axis printed the same document it prints for
	// a handset that was read and agreed.
	undetermined = append(undetermined, structuralChannelGaps(parameters)...)
	// 环境闸门：字段集 24/25 的报告没有 environment.overlayEvidence（since=25）与
	// system.bootQemu（since=26）——这两条就是这份报告里「环境维度」的全部通道。
	// 一条都不存在时，环境既不能判成虚拟，也不能判成干净，只能记成 unknown 并说明
	// 原因是字段集，不是权限，也不是设备拒绝回答（那是 RESTRICTED 的语义）。
	// 记成一条缺口而不是两条：修法是同一个（换字段集重采），拆成两条会让运维以为
	// 有两处独立问题要处理。
	if gate.environmentUnknown() {
		undetermined = append(undetermined, scoreUndetermined{Axis: axisBehavior,
			Keys:   environmentGateKeys(gate),
			Reason: scoreUndecidedFieldSetNoEnvironment})
	} else {
		undetermined = append(undetermined, qemuBootFlagGaps(parameters)...)
	}
	// environment.capBnd is deliberately NOT priced here. It is collected, projected and
	// archived, and the archived value is always 0000000000000000 for this process — measured
	// on a Pixel 6 and on LDPlayer 14, and true of every app-uid process on both (only init,
	// zygote and system daemons hold 0x1ffffffffff). An app process is forked by zygote with
	// its bounding set cleared, so a threshold over this field can only ever return "normal":
	// a rule that cannot fire is indistinguishable from a rule that never ran, which is the
	// same failure this repository keeps paying for. See field_dictionary.go for what the
	// field is for now — a recorded fact, not a judgement.
	finalizeScoreAxis(&axis, decided, total)
	return axis, caps, undetermined
}

// virtualEvidenceConfirmed reports whether this capture has already been identified as a
// virtual device, by either of the two channels the behaviour axis prices.
//
// It exists so the usage axis can ask "is this machine already known to be an emulator?"
// without re-deriving the verdict: the marker label is read from the labels that were
// already computed, and the structural channel from the same two parameters the deduction
// reads. No third opinion is formed here.
//
// gates 是可选闸门（见 scoreGateOf）。环境闸门触发时这里也必须跳过 qemu 通道：一条
// 「本轮不判」的通道若还能改变使用轴的 U2 抑制，它就是被一个别的轴的规则偷偷用了，
// 而「不判」这两个字在报告上就成了一句空话。
func virtualEvidenceConfirmed(labels []profileLabel, parameters []Parameter, gates ...scoreGate) bool {
	gate := scoreGateOf(gates)
	if marker, ok := scoreLabelByCode(labels, "virtual_build_markers"); ok && marker.State == "hit" {
		return true
	}
	if len(structuralVirtualEvidence(structuralVirtualRead(parameters))) > 0 {
		return true
	}
	// The boot flag is the third channel, and it must count here too. If it only priced
	// the behaviour axis but did not confirm virtualisation, a device whose sole evidence
	// is ro.boot.qemu=1 would be charged 35 points and then *also* charged 12 for a fresh
	// boot on an aged image — the same cause billed twice, which is what R2 forbids.
	if !gate.environmentUnknown() {
		if _, ok := qemuBootFlagDeduction(parameters, false); ok {
			return true
		}
	}
	// And the firmware channels, for the same reason: a device convicted by its DMI table
	// must not also be charged for a fresh boot on an aged image.
	if len(firmwareVirtualDeductions(parameters, false)) > 0 {
		return true
	}
	return false
}

// structuralVirtualRead collects the two structural channel readings from the archive.
// Shared by the deduction and by the usage-axis suppression so both ask the same question
// from the same evidence; a second reader would be a second definition.
func structuralVirtualRead(parameters []Parameter) map[string]string {
	values := make(map[string]string, 2)
	for _, key := range []string{"cpu.cpuInfo", "system.boardPlatform"} {
		for _, p := range parameters {
			if p.Group+"."+p.Key != key || p.Status != "AVAILABLE" || p.Value == nil {
				continue
			}
			values[key] = *p.Value
			break
		}
	}
	return values
}

// structuralVirtualDeduction is the escape hatch for an emulator that defeats the blocklist.
//
// It is silent when the marker rule already hit: one cause, one deduction (R2). It is also
// silent when neither structural channel has anything to say, which is the normal case for
// a real handset and must stay that way — a channel that reports "unrecognised" as evidence
// would fire on every ARM part we have not seen yet.
func structuralVirtualDeduction(parameters []Parameter, markerHit bool) (scoreDeduction, bool) {
	if markerHit {
		return scoreDeduction{}, false
	}
	values := structuralVirtualRead(parameters)
	keys := make([]string, 0, 2)
	for _, key := range []string{"cpu.cpuInfo", "system.boardPlatform"} {
		if strings.TrimSpace(values[key]) != "" {
			keys = append(keys, key)
		}
	}
	basis := structuralVirtualEvidence(values)
	if len(basis) == 0 {
		return scoreDeduction{}, false
	}
	// The detail names the measurement, not a verdict. "This is an emulator" is a
	// conclusion; "cpuInfo reports a desktop part while the device declares a handset" is
	// what was observed, and the reader can disagree with it.
	detail := "设备自相矛盾：" + strings.Join(basis, "、")
	if cpuInfoContradictsHandset(values["cpu.cpuInfo"]) {
		detail += "（cpu.cpuInfo=" + strings.TrimSpace(values["cpu.cpuInfo"]) + "）"
	}
	if boardPlatformIsGeneric(values["system.boardPlatform"]) {
		detail += "（system.boardPlatform=" + strings.TrimSpace(values["system.boardPlatform"]) + "）"
	}
	return scoreDeduction{
		Code:   "STRUCTURAL_VIRTUAL_EVIDENCE",
		Label:  "structural_virtual_evidence",
		Axis:   axisBehavior,
		Points: structuralVirtualPoints,
		Keys:   keys,
		Detail: detail,
	}, true
}

// structuralChannelGaps names the two structural channels that could not be read.
//
// structuralVirtualRead walks `parameters` directly and skips every row that is not
// AVAILABLE, which means a RESTRICTED or UNAVAILABLE cpuInfo left no trace anywhere: the
// channel silently said nothing, and the axis reported exactly what it reports on a handset
// that was read and agreed. R4 already requires the opposite for the table labels — every
// row that could not answer becomes a named gap — and these two keys are the only ones the
// behaviour axis reads without going through a label.
//
// Measured 2026-11-27 across 61 archived reports: cpu.cpuInfo is AVAILABLE in 60 and
// UNAVAILABLE in 1; system.boardPlatform is AVAILABLE in 58 and absent in 3. On a handset
// both are ordinary readable sources, so "could not read" is itself the signal worth naming.
//
// A key the report never carried is deliberately NOT named: that is "this capture predates
// the field", not "we asked and were refused". Same line hardware_facts.go draws for
// `unregistered_soc`, and the reason `parameterStatus` returns "" for an absent row.
func structuralChannelGaps(parameters []Parameter) []scoreUndetermined {
	gaps := []scoreUndetermined{}
	for _, key := range []string{"cpu.cpuInfo", "system.boardPlatform"} {
		switch status := parameterStatus(parameters, key); status {
		case "RESTRICTED", "UNAVAILABLE":
			gaps = append(gaps, scoreUndetermined{Axis: axisBehavior,
				Keys: []string{key}, Reason: status})
		}
	}
	return gaps
}

// scoreReasonBootFlagZero names a boot flag that exists and denies QEMU.
//
// It is a gap rather than a pass. ro.boot.qemu is absent on every handset in the library —
// all 14 real-device reports read UNAVAILABLE — and every capture that carries a value at
// all came from an emulator session (15 × "1", 6 × "0", measured 2026-11-27). A property
// that is present is already a deviation from the handset shape, so "0" is recorded rather
// than filed as a clean read. It is not priced because the emulator sessions that carry it
// are already convicted by other channels; all this needs to do is leave a trace.
const scoreReasonBootFlagZero = "QEMU_FLAG_ZERO"

// scoreReasonUnrecognisedBootFlag names a boot flag whose spelling the rule does not know.
// AOSP writes "1"; anything else is a captured fact nobody can interpret, and an
// unrecognised spelling must never look like a clean read.
const scoreReasonUnrecognisedBootFlag = "UNRECOGNISED_BOOT_FLAG"

// qemuBootFlagGaps records a boot flag the deduction could not act on.
//
// The deduction above prices exactly one spelling, "1". Every other value falls through
// silently, and "silent" is the same output an honest handset produces. This function is
// the trace for the other two shapes, and it is a gap in both cases on purpose: an
// unrecognised spelling is not evidence of QEMU, it is evidence that this channel was not
// comparable — the same distinction UNPARSEABLE_PARTITION_DATES draws in the usage axis.
//
// Note that the shipped collector cannot produce the "unrecognised" state:
// DeviceCollectors.kt whitelists ro.boot.qemu against `[01]` and coerces anything else to a
// null reading, which surfaces as UNAVAILABLE. So a gap here means the report did not come
// from the shipped APK, and the server must make that judgement itself rather than trust the
// client's filter. UNAVAILABLE stays silent because it is indistinguishable from a handset
// that never had the property, and 14 of 14 real reports read exactly that.
func qemuBootFlagGaps(parameters []Parameter) []scoreUndetermined {
	for _, p := range parameters {
		if p.Group+"."+p.Key != "system.bootQemu" || p.Status != "AVAILABLE" || p.Value == nil {
			continue
		}
		switch strings.TrimSpace(*p.Value) {
		case "1":
			return nil // priced by qemuBootFlagDeduction above
		case "0":
			return []scoreUndetermined{{Axis: axisBehavior,
				Keys: []string{"system.bootQemu"}, Reason: scoreReasonBootFlagZero}}
		default:
			return []scoreUndetermined{{Axis: axisBehavior,
				Keys: []string{"system.bootQemu"}, Reason: scoreReasonUnrecognisedBootFlag}}
		}
	}
	return nil
}

// qemuBootFlagDeduction prices system.bootQemu == "1".
//
// This is the device's own bootloader telling the kernel it is running under QEMU. It is
// the same fact as the other two channels, so it is worth the same 35 points, and it stays
// silent when either of them already spoke (R2, one cause one deduction). A device that
// reports all three must not collect 105 points for one cause.
//
// It is deliberately the *last* channel to speak, because it is the easiest to silence:
// ro.boot.qemu is a property, and `resetprop` can delete it. But deletion is
// indistinguishable from never having been set — a real handset and an emulator that wiped
// the flag both read UNAVAILABLE. That asymmetry is why this channel can only add
// evidence, never vouch for cleanliness: a missing flag is not a clean bill of health.
//
// The detail names the measurement rather than the verdict, so a reader can disagree.
func qemuBootFlagDeduction(parameters []Parameter, alreadyPriced bool) (scoreDeduction, bool) {
	if alreadyPriced {
		return scoreDeduction{}, false
	}
	for _, p := range parameters {
		if p.Group+"."+p.Key != "system.bootQemu" || p.Status != "AVAILABLE" || p.Value == nil {
			continue
		}
		if strings.TrimSpace(*p.Value) != "1" {
			// "0" is a real answer and means the bootloader did not claim QEMU. Anything
			// else is a value we do not recognise, and an unrecognised value is not
			// evidence — a channel that fires on surprises would fire on every new format.
			return scoreDeduction{}, false
		}
		return scoreDeduction{
			Code:   "QEMU_BOOT_FLAG",
			Label:  "qemu_boot_flag",
			Axis:   axisBehavior,
			Points: qemuBootFlagPoints,
			Keys:   []string{"system.bootQemu"},
			Detail: "bootloader 自报 QEMU 启动（system.bootQemu=1）",
		}, true
	}
	return scoreDeduction{}, false
}

// firmwareVirtualDeductions prices the two channels that are not properties at all.
//
// A property can be rewritten or deleted with setprop/resetprop. A DMI table cannot: the
// kernel either registers the DMI class or it does not, and on every ARM handset it does
// not. The loaded module list cannot be edited either without unloading a driver. So these
// two are the strongest evidence we have — stronger than ro.boot.qemu, which is just a
// string somebody could delete.
//
// They still yield to the channels above (R2, one cause one deduction), and they yield to
// each other: a device reporting both a DMI table and virtio drivers is one emulator, not
// two findings. Only the first is charged, so the ledger stays one-cause-one-line.
//
// "none" is a real answer and must stay silent: every ARM handset reports dmiIdentity=none
// and virtualModules=none, and a channel that fired on those would convict every phone in
// the fleet. A RESTRICTED reading is a gap, never a clean result — which is why the readers
// return null rather than "none" when the directory listing is denied.
func firmwareVirtualDeductions(parameters []Parameter, alreadyPriced bool) []scoreDeduction {
	if alreadyPriced {
		return nil
	}
	deductions := make([]scoreDeduction, 0, 2)
	for _, channel := range []struct {
		key, code, label, detail string
		hits                     func(string) bool
	}{
		{
			key: "system.dmiIdentity", code: "DMI_FIRMWARE_TABLE", label: "dmi_firmware_table",
			detail: "固件暴露 DMI 标识（ARM 手机不注册 DMI 类）",
			hits:   dmiIdentityIsGuest,
		},
		{
			key: "system.virtualModules", code: "VIRTIO_DRIVER_LOADED", label: "virtio_driver_loaded",
			detail: "内核加载了虚拟化驱动模块",
			hits:   virtualModulesAreLoaded,
		},
	} {
		value, ok := availableParameter(parameters, channel.key)
		if !ok || !channel.hits(value) {
			continue
		}
		deductions = append(deductions, scoreDeduction{
			Code:   channel.code,
			Label:  channel.label,
			Axis:   axisBehavior,
			Points: firmwareVirtualPoints,
			Keys:   []string{channel.key},
			Detail: channel.detail + "（" + channel.key + "=" + value + "）",
		})
		// One cause, one deduction: stop after the first channel that fires.
		break
	}
	return deductions
}

// firmwareReadDeniedPoints prices a *refusal to answer* on the two firmware channels.
//
// Why it exists at all. A denial used to be free. `availableParameter` returns false for a
// RESTRICTED row, so `firmwareVirtualDeductions` skipped it and the ledger showed nothing —
// which told an attacker that closing the door is cheaper than answering. Measured in the
// erasure experiment (本地专题文档 erasure-experiment.md（不进版本库） §4.3): `chmod 000 /sys/module` on
// LDPlayer 9 produced RESTRICTED and the verdict did not move.
//
// Why 10 and not 35, and why not decisive. These two reads are *supposed* to succeed on an
// honest handset — `/sys/module` is `-r-xr-xr-x` on every real device, and `/sys/class/dmi`
// is absent (ENOENT) rather than denied — so a denial is anomalous. But "anomalous" is not
// "convicted": a hardened custom ROM, an enterprise MDM profile, or a vendor SELinux policy
// can deny a plain app the same listing without the device being virtual at all. Charging the
// full 35 would turn a locked-down fleet phone into a confirmed emulator. Ten points is under
// a third of the real proof, so the ledger ranks it as a suspicion, and it is never decisive.
//
// Ten and not eight or twelve: eight and ten are indistinguishable in effect, while ten reads
// as a deliberate fraction of the 35 rather than a tuned constant; twelve is what
// FRESH_BOOT_ON_AGED_ROM already costs, and that is a *measured* fact, whereas this is the
// absence of a measurement — pricing an absence like a measurement would flatten the
// difference the whole score is built on.
//
// What ten points still does: R11 forbids band A as soon as any axis carries a deduction, so
// on an MDM phone this costs the top band. That is a real false-positive cost and it is
// deliberate — "nothing disagreed" cannot be claimed about a device that refused to be read —
// but it is the reason the points stay small: the band is already the whole consequence.
const firmwareReadDeniedPoints = 10

// firmwareReadDeniedDeductions is the third state of the firmware channels, and it is
// deliberately a *separate* function from firmwareVirtualDeductions rather than a third branch
// inside it. Two reasons, both mechanical:
//
//   - The caller attaches DECISIVE_VIRTUAL_BUILD to everything firmwareVirtualDeductions
//     returns. A 10-point non-decisive trace returned from the same slice would inherit a
//     decisive cap, which is exactly what this rule must never have.
//   - `virtualEvidenceConfirmed` asks firmwareVirtualDeductions "is this machine known to be
//     virtual?". A denial answers "we could not look", which is the opposite question. If it
//     shared the slice, a locked-down handset would suppress its own
//     FRESH_BOOT_ON_AGED_ROM deduction — one wrong answer silently fixing another.
//
// `alreadyPriced` carries R2: when a genuine channel has already convicted this device, the
// denial is the same machine refusing the same read, not a second finding.
func firmwareReadDeniedDeductions(parameters []Parameter, alreadyPriced bool) []scoreDeduction {
	if alreadyPriced {
		return nil
	}
	for _, channel := range []struct {
		key, code, label, detail string
	}{
		{
			key: "system.dmiIdentity", code: "FIRMWARE_READ_DENIED", label: "firmware_read_denied",
			detail: "固件通道被拒绝读取（真机 /sys/class/dmi 不存在，返回 ENOENT 而非 EACCES）",
		},
		// `system.virtualModules` 曾经也在这张表里，2026-12-07 **删除**，理由是一次实测：
		//
		// 原版 Pixel 6（oriole，AP2A.240905.003.F1，真 Google 签名）上：
		//   ls -ldZ /sys/module → drwxr-xr-x root root u:object_r:sysfs:s0   （DAC 人人可读）
		//   adb shell run-as com.sigmark.app ls /sys/module → Permission denied（SELinux 拒绝）
		//
		// 也就是说旧注释那句「真机 /sys/module 为 -r-xr-x，普通 App 可列」是**错的**：
		// Android 14 原厂系统上 untrusted_app 就列不了。于是 RESTRICTED 在诚实设备上
		// 必然出现，这条扣分对诚实设备是**-10 分的误报**——诚实基准第一次跑就抓到了它。
		//
		// 一条在诚实设备上必然失败、在伪装设备上未必通过的通道，不携带任何信息。
		// 保留它只会让每台原厂机掉一档。区分「DAC 拒绝」与「SELinux 拒绝」需要 statMode
		// 那条路（HAS_READ 但无列目录权），那是另一个通道的事，不该混在这里。
	} {
		if parameterStatus(parameters, channel.key) != "RESTRICTED" {
			continue
		}
		return []scoreDeduction{{
			Code:   channel.code,
			Label:  channel.label,
			Axis:   axisBehavior,
			Points: firmwareReadDeniedPoints,
			Keys:   []string{channel.key},
			Detail: channel.detail + "：" + channel.key + "=RESTRICTED",
		}}
	}
	return nil
}
