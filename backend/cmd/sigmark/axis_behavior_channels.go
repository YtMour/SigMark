// 行为轴的各条通道：结构自相矛盾、QEMU 启动标志、固件 DMI/virtio、以及「拒绝读」的定价。
//
// 与 axis_behavior.go 的分工：那边是编排（顺序、短路、汇总），这边是**通道本体**
// （读参数、判命中、造 deduction）。价格常量留在编排文件，理由写在那边——三条虚拟化
// 通道必须同价并列摆着，才看得出「一个事实只收一次」。
//
// 搬运纪律：函数体与注释逐字保留。每条通道都带着自己「为什么这样定价」的实测记录
// （LDPlayer 9 上 /proc/cpuinfo 是 -r--r--r--、Pixel 6 上 untrusted_app 列不了
// /sys/module），那些记录是这条规则唯一的防线，删掉就等于把这轮重构的钱白花了。
// 文件内的先后照搬调用顺序：从上往下读一遍，就是读一遍执行顺序。
package main

import "strings"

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

// structuralChannelGaps names the raw channels the behaviour axis reads without a label
// and could not answer.
//
// structuralVirtualRead walks `parameters` directly and skips every row that is not
// AVAILABLE, which means a RESTRICTED or UNAVAILABLE cpuInfo left no trace anywhere: the
// channel silently said nothing, and the axis reported exactly what it reports on a handset
// that was read and agreed. R4 already requires the opposite for the table labels — every
// row that could not answer becomes a named gap — and the behaviour axis reads this raw
// pair without going through a label.
//
// Measured 2026-11-27 across 61 archived reports: cpu.cpuInfo is AVAILABLE in 60 and
// UNAVAILABLE in 1; system.boardPlatform is AVAILABLE in 58 and absent in 3. On a handset
// both are ordinary readable sources, so "could not read" is itself the signal worth naming.
//
// A key the report never carried is deliberately NOT named: that is "this capture predates
// the field", not "we asked and were refused". Same line hardware_facts.go draws for
// `unregistered_soc`, and the reason `parameterStatus` returns "" for an absent row.
//
// The firmware module listing joins this pass because it has the same shape and the same
// single hook: it is a raw parameter the behaviour axis reads without a label, so stage 5 is
// the only place that can name it. (The function name predates that third channel; the
// contract is "gap for every raw channel that could not answer", not "structural only".)
func structuralChannelGaps(parameters []Parameter) []scoreUndetermined {
	gaps := []scoreUndetermined{}
	for _, key := range []string{"cpu.cpuInfo", "system.boardPlatform"} {
		switch status := parameterStatus(parameters, key); status {
		case "RESTRICTED", "UNAVAILABLE":
			gaps = append(gaps, scoreUndetermined{Axis: axisBehavior,
				Keys: []string{key}, Reason: status})
		}
	}
	// bootQemu 自字段集 26 起才有这条行，「带了才命名」天然就是它的 since 闸：
	// 25 及以前的报告没有这一行，保持沉默。B5 那轮（2026-12-15）把它并进同一个
	// 形状：64 份 UNAVAILABLE 的 bootQemu 在此之前一个字都不出现，而「问了、被拒」
	// 与「这台机器不是模拟器」在屏幕上同形。
	// 两次 append 而不是 append(gaps, a..., b...)：一次 append 只许一个展开在末尾。
	gaps = append(gaps, namedRefusalGap(parameters, "system.virtualModules")...)
	return append(gaps, namedRefusalGap(parameters, "system.bootQemu")...)
}

// namedRefusalGap names a raw channel key when the report carried the row but it did not
// answer readably.
//
// The VIRTIO channel reads this key through availableParameter, which accepts an AVAILABLE
// row and nothing else. Every other shape — RESTRICTED, UNAVAILABLE, ERROR — fell through
// with no trace, so the axis printed exactly what it prints for a handset that was read and
// found nothing. That is the rule this file already states in firmwareVirtualDeductions
// ("A RESTRICTED reading is a gap, never a clean result") and did not honour for this key.
// Measured 2026-12-11 on the 75-report corpus: 64 reports carry the row, all 64 are
// RESTRICTED, and before this function the judgement document named virtualModules zero
// times.
//
// It is a gap, never a deduction. `system.virtualModules` was removed from
// firmwareReadDeniedDeductions on 2026-12-07 on purpose: on an original Pixel 6, SELinux
// denies untrusted_app the /sys/module listing, so RESTRICTED is the honest handset reading
// and pricing it fined every stock phone ten points. Naming the refusal costs nothing;
// re-pricing it is a separate decision and must not ride along with a visibility fix.
//
// Absent is not a denial. A report from a field set before 27 never carried the row, and
// "this capture predates the field" must stay silent — the same line parameterStatus draws
// for the structural keys. An AVAILABLE row with a usable value is left entirely to the
// VIRTIO channel, so the old judgement is unchanged. An AVAILABLE row with an empty value is
// the third shape: the device answered, and the answer is unreadable, which is neither
// "none" nor a refusal.
func namedRefusalGap(parameters []Parameter, key string) []scoreUndetermined {
	present := false
	for _, p := range parameters {
		if p.Group+"."+p.Key == key {
			present = true
			break
		}
	}
	if !present {
		return nil
	}
	switch status := parameterStatus(parameters, key); status {
	case "AVAILABLE":
		if value, ok := availableParameter(parameters, key); !ok || value == "" {
			// "AVAILABLE and empty" used to be as silent as "none", but the two say
			// opposite things. File it as our parser's problem, not as a clean reading.
			return []scoreUndetermined{{Axis: axisBehavior, Keys: []string{key},
				Reason: scoreReasonUnparseableValue}}
		}
		return nil
	case "":
		// A present row with no status is malformed, not "never collected". Silence here
		// would make a broken capture look like a report that predates the field.
		return []scoreUndetermined{{Axis: axisBehavior, Keys: []string{key},
			Reason: "UNAVAILABLE"}}
	default:
		// RESTRICTED / UNAVAILABLE / ERROR carry the archived status as the reason, the
		// same vocabulary every other gap uses. The device was asked; it did not answer.
		return []scoreUndetermined{{Axis: axisBehavior, Keys: []string{key},
			Reason: status}}
	}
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
