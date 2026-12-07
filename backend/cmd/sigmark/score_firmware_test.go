package main

import "testing"

// The firmware channels are the strongest evidence in the system, because they are not
// properties: setprop and resetprop cannot create or remove a DMI table, and cannot load or
// unload a driver. Both directions therefore need pinning:
//
//   - when the firmware answers, the device is a guest, and that must be decisive;
//   - when the firmware says "none", the device is an ordinary handset, and that must be
//     completely silent — every ARM phone in the fleet reports none, so a channel that
//     fired on it would convict all of them.
//
// The third direction is the one that is easiest to get wrong and hardest to notice: a
// RESTRICTED read must stay a gap. Collapsing "denied" into "none" would turn an unreadable
// probe into a clean bill of health, which is the exact failure mode a disguise check must
// never have.

// firmwareReport builds a minimal handset-shaped report whose only virtualisation evidence
// is the two firmware channels.
func firmwareReport(dmi, modules string) []Parameter {
	params := []Parameter{
		{Group: "system", Key: "model", Label: "型号", Status: "AVAILABLE", Value: strPtr("Pixel 6")},
		{Group: "system", Key: "manufacturer", Label: "厂商", Status: "AVAILABLE", Value: strPtr("Google")},
		{Group: "system", Key: "device", Label: "设备代号", Status: "AVAILABLE", Value: strPtr("oriole")},
		{Group: "system", Key: "hardware", Label: "硬件", Status: "AVAILABLE", Value: strPtr("oriole")},
		{Group: "system", Key: "boardPlatform", Label: "板级平台", Status: "AVAILABLE", Value: strPtr("gs101")},
		{Group: "cpu", Key: "cpuInfo", Label: "CPU 信息", Status: "AVAILABLE",
			Value: strPtr("ARMv8 Processor rev 1 (v8l)")},
	}
	if dmi != "" {
		params = append(params, Parameter{Group: "system", Key: "dmiIdentity", Label: "DMI 固件标识",
			Status: "AVAILABLE", Value: strPtr(dmi)})
	} else {
		params = append(params, Parameter{Group: "system", Key: "dmiIdentity", Label: "DMI 固件标识",
			Status: "UNAVAILABLE", Value: nil})
	}
	if modules != "" {
		params = append(params, Parameter{Group: "system", Key: "virtualModules", Label: "虚拟化驱动模块",
			Status: "AVAILABLE", Value: strPtr(modules)})
	} else {
		params = append(params, Parameter{Group: "system", Key: "virtualModules", Label: "虚拟化驱动模块",
			Status: "UNAVAILABLE", Value: nil})
	}
	return params
}

// The real VirtualBox reading, verbatim from the LDPlayer capture.
func TestDmiIdentityAloneIsDecisive(t *testing.T) {
	axis, caps, _ := behaviorAxis(nil, firmwareReport("VirtualBox,innotek GmbH,VirtualBox", ""))

	if len(caps) != 1 {
		t.Fatalf("caps = %d, want 1; a DMI table on a handset is decisive", len(caps))
	}
	if caps[0].Band != bandD {
		t.Errorf("cap band = %q, want D", caps[0].Band)
	}
	var found bool
	for _, d := range axis.Deductions {
		if d.Code == "DMI_FIRMWARE_TABLE" {
			found = true
			if d.Points != firmwareVirtualPoints {
				t.Errorf("points = %d, want %d", d.Points, firmwareVirtualPoints)
			}
			if len(d.Keys) != 1 || d.Keys[0] != "system.dmiIdentity" {
				t.Errorf("keys = %v", d.Keys)
			}
		}
	}
	if !found {
		t.Fatalf("no DMI_FIRMWARE_TABLE deduction; got %v", deductionCodes(axis))
	}
	if axis.Score == nil || *axis.Score != 65 {
		t.Errorf("behaviour score = %v, want 65", axis.Score)
	}
}

// The real LDPlayer module listing.
func TestVirtioModulesAloneIsDecisive(t *testing.T) {
	axis, caps, _ := behaviorAxis(nil, firmwareReport("", "virtio_blk,virtio_gpu,virtio_net,virtio_pci,virtio_pci_modern_dev"))

	if len(caps) != 1 {
		t.Fatalf("caps = %d, want 1", len(caps))
	}
	var found bool
	for _, d := range axis.Deductions {
		if d.Code == "VIRTIO_DRIVER_LOADED" {
			found = true
		}
	}
	if !found {
		t.Fatalf("no VIRTIO_DRIVER_LOADED deduction; got %v", deductionCodes(axis))
	}
	if axis.Score == nil || *axis.Score != 65 {
		t.Errorf("behaviour score = %v, want 65", axis.Score)
	}
}

// The handset case, which is the common case and must stay silent. Every ARM phone reports
// dmiIdentity=none and virtualModules=none.
func TestFirmwareChannelsAreSilentOnAHandset(t *testing.T) {
	axis, caps, _ := behaviorAxis(nil, firmwareReport("none", "none"))
	if len(caps) != 0 {
		t.Errorf("caps = %d, want 0; none means no DMI and no virtio, which is a phone", len(caps))
	}
	for _, d := range axis.Deductions {
		if d.Code == "DMI_FIRMWARE_TABLE" || d.Code == "VIRTIO_DRIVER_LOADED" {
			t.Errorf("%s fired on a handset reading", d.Code)
		}
	}
}

// A denied listing is a gap, not a clean result. The reader returns UNAVAILABLE for that,
// and the scorer must not treat it as "none".
func TestFirmwareChannelsTreatRestrictedAsAGap(t *testing.T) {
	params := firmwareReport("none", "none")
	for i := range params {
		if params[i].Key == "virtualModules" {
			params[i].Status = "RESTRICTED"
			params[i].Reason = "ACCESS_DENIED"
			params[i].Value = nil
		}
	}
	axis, caps, _ := behaviorAxis(nil, params)
	if len(caps) != 0 {
		t.Errorf("caps = %d; a denied listing must not convict, and must not excuse either", len(caps))
	}
	for _, d := range axis.Deductions {
		if d.Code == "VIRTIO_DRIVER_LOADED" {
			t.Errorf("VIRTIO_DRIVER_LOADED fired on a RESTRICTED row")
		}
	}
}

// R2 across all five channels: one device is one cause.
func TestFirmwareChannelsYieldToEveryOtherChannel(t *testing.T) {
	// Both firmware channels report a guest.
	params := firmwareReport("VirtualBox,innotek GmbH,VirtualBox", "virtio_blk,virtio_gpu")

	axis, caps, _ := behaviorAxis(nil, params)
	var dmi, virtio int
	for _, d := range axis.Deductions {
		switch d.Code {
		case "DMI_FIRMWARE_TABLE":
			dmi++
		case "VIRTIO_DRIVER_LOADED":
			virtio++
		}
	}
	if dmi+virtio != 1 {
		t.Fatalf("dmi=%d virtio=%d, want exactly one; two channels reporting one emulator is one cause", dmi, virtio)
	}
	if len(caps) != 1 {
		t.Errorf("caps = %d, want 1", len(caps))
	}
	if axis.Score == nil || *axis.Score != 65 {
		t.Errorf("behaviour score = %v, want 65", axis.Score)
	}
}

// And they yield to the property channels that come before them.
func TestFirmwareChannelsYieldToTheBootFlag(t *testing.T) {
	params := firmwareReport("VirtualBox,innotek GmbH,VirtualBox", "virtio_blk")
	params = append(params, Parameter{Group: "system", Key: "bootQemu", Label: "QEMU 启动标记",
		Status: "AVAILABLE", Value: strPtr("1")})

	axis, caps, _ := behaviorAxis(nil, params)
	for _, d := range axis.Deductions {
		if d.Code == "DMI_FIRMWARE_TABLE" || d.Code == "VIRTIO_DRIVER_LOADED" {
			t.Errorf("%s fired even though bootQemu already spoke", d.Code)
		}
	}
	if len(caps) != 1 {
		t.Errorf("caps = %d, want 1", len(caps))
	}
	if axis.Score == nil || *axis.Score != 65 {
		t.Errorf("behaviour score = %v, want 65", axis.Score)
	}
}

// The scrub scenario that gives these channels their point: an adversary who knows about
// every property channel wipes them, and the firmware still answers.
func TestFirmwareChannelsSurviveAPropertyScrub(t *testing.T) {
	values, statuses := ldPlayerCapture()
	// Wipe every property-based virtualisation signal.
	values["system.bootQemu"] = ""
	statuses["system.bootQemu"] = "UNAVAILABLE"
	values["cpu.cpuInfo"] = ""
	statuses["cpu.cpuInfo"] = "RESTRICTED"
	values["system.boardPlatform"] = "gs101"
	statuses["system.boardPlatform"] = "AVAILABLE"
	// The firmware channels were not in the field-set-25 fixture, so add the real readings.
	values["system.dmiIdentity"] = "VirtualBox,innotek GmbH,VirtualBox"
	statuses["system.dmiIdentity"] = "AVAILABLE"
	values["system.virtualModules"] = "virtio_blk,virtio_gpu,virtio_net,virtio_pci"
	statuses["system.virtualModules"] = "AVAILABLE"

	scrubbed := scoreFixtureAt(values, statuses, ldPlayerCapturedAt)
	codes := behaviorDeductionCodes(scrubbed)
	if containsString(codes, "STRUCTURAL_VIRTUAL_EVIDENCE") || containsString(codes, "QEMU_BOOT_FLAG") {
		t.Fatalf("a property channel survived the scrub; the scenario is wrong: %v", codes)
	}
	if !containsString(codes, "DMI_FIRMWARE_TABLE") && !containsString(codes, "VIRTIO_DRIVER_LOADED") {
		t.Fatalf("no firmware channel convicted after every property channel was wiped; got %v", codes)
	}
	if scrubbed.Band != bandD {
		t.Errorf("band = %q, want D", scrubbed.Band)
	}
	if !scrubbed.Decisive {
		t.Errorf("decisive = false")
	}
	if scrubbed.Value == nil || *scrubbed.Value != 71 {
		t.Errorf("value = %v, want 71 (same 35-point deduction, unerasable channel)", scrubbed.Value)
	}
}

// The firmware channels must also suppress the usage-axis fresh-boot charge, or one cause
// is billed twice.
func TestFirmwareChannelsConfirmVirtualisationForTheUsageAxis(t *testing.T) {
	params := firmwareReport("VirtualBox,innotek GmbH,VirtualBox", "")
	if !virtualEvidenceConfirmed(nil, params) {
		t.Fatalf("a DMI table did not confirm virtualisation; the usage axis will charge 12 points it should not")
	}
	if virtualEvidenceConfirmed(nil, firmwareReport("none", "none")) {
		t.Errorf("a handset reading confirmed virtualisation")
	}
}

// ---------------------------------------------------------------------------
// The third state: a refusal to answer.
//
// These two reads succeed on every honest handset — /sys/module is -r-xr-xr-x and
// /sys/class/dmi is absent rather than denied — so RESTRICTED is anomalous and must leave a
// trace. Before this rule it left none, which made closing the door cheaper than answering.
// Measured in docs/disguise/erasure-experiment.md §4.3: chmod 000 /sys/module on LDPlayer 9
// produced RESTRICTED and the verdict did not move.
//
// The tests below pin all three states of both channels, the weight ceiling, and the two
// places where a careless implementation would do real damage: attaching the decisive cap,
// and letting a denial count as proof of virtualisation.
// ---------------------------------------------------------------------------

// firmwareRow rewrites one firmware row's status and drops its value, which is what the
// collectors actually produce for a denied read (null value, reason ACCESS_DENIED).
func firmwareRow(params []Parameter, key, status string) []Parameter {
	out := make([]Parameter, 0, len(params))
	for _, p := range params {
		if p.Group+"."+p.Key == key {
			p.Status = status
			p.Reason = "ACCESS_DENIED"
			p.Value = nil
		}
		out = append(out, p)
	}
	return out
}

// firmwareDeniedDeductions returns the read-denied traces on the behaviour axis.
func firmwareDeniedDeductions(axis scoreAxis) []scoreDeduction {
	return scoreDeductionsByCode(axis, "FIRMWARE_READ_DENIED")
}

// "none" is a successful listing that found nothing. It is the reading every ARM handset
// gives and it must stay completely silent — a channel that fired here would convict the
// whole fleet.
func TestFirmwareReadDeniedIsSilentOnACleanHandsetReading(t *testing.T) {
	for _, c := range []struct{ name, dmi, modules string }{
		{"dmi none", "none", "none"},
		{"dmi none, modules empty", "none", ""},
	} {
		axis, caps, _ := behaviorAxis(nil, firmwareReport(c.dmi, c.modules))
		if got := firmwareDeniedDeductions(axis); len(got) != 0 {
			t.Errorf("%s: a clean reading was priced as a denial: %+v", c.name, got)
		}
		if len(caps) != 0 {
			t.Errorf("%s: caps = %d, want 0", c.name, len(caps))
		}
	}
}

// 2026-12-07：这条规则现在只剩一个门。
//
// `system.virtualModules` 被删除——原版 Pixel 6 上 /sys/module 对 untrusted_app
// 就是 Permission denied（DAC 644 但被 SELinux 拒绝），所以 RESTRICTED 在诚实设备上
// 必然出现，那个门对诚实设备是 -10 分的误报。删掉之后只有 dmiIdentity 这一个门：
// 「有 DMI 表但拒绝读」仍然可疑，「没有 DMI 表」是原厂机的正常状态（App 记 AVAILABLE）。
func TestFirmwareReadDeniedOnEitherChannelLeavesATrace(t *testing.T) {
	for _, c := range []struct{ name, key string }{
		{"dmiIdentity", "system.dmiIdentity"},
	} {
		params := firmwareRow(firmwareReport("none", "none"), c.key, "RESTRICTED")
		axis, caps, _ := behaviorAxis(nil, params)

		got := firmwareDeniedDeductions(axis)
		if len(got) != 1 {
			t.Fatalf("%s RESTRICTED: traces = %+v, want exactly one; a denial must never be "+
				"silent, or the cheapest attack is to refuse the read", c.name, got)
		}
		trace := got[0]
		if trace.Points != firmwareReadDeniedPoints {
			t.Errorf("%s: points = %d, want %d", c.name, trace.Points, firmwareReadDeniedPoints)
		}
		if trace.Points == firmwareVirtualPoints {
			t.Errorf("%s: a denial was priced like a confirmed emulator (%d); a locked-down "+
				"MDM handset would be convicted", c.name, firmwareVirtualPoints)
		}
		if !containsString(trace.Keys, c.key) {
			t.Errorf("%s: trace keys = %v, want %q named", c.name, trace.Keys, c.key)
		}
		if trace.Label == "" || trace.Detail == "" || trace.Axis != axisBehavior {
			t.Errorf("%s: R1 provenance incomplete: %+v", c.name, trace)
		}
		// Not decisive, and not band-moving on its own: this is the whole point of pricing it
		// at a third of the real proof.
		if len(caps) != 0 {
			t.Errorf("%s: caps = %+v, want none; a denial is a suspicion, not a conviction",
				c.name, caps)
		}
		if axis.Score == nil || *axis.Score != 100-firmwareReadDeniedPoints {
			t.Errorf("%s: behaviour score = %v, want %d", c.name, axis.Score,
				100-firmwareReadDeniedPoints)
		}
	}
}

// Both doors shut is still one machine refusing. One cause, one line in the ledger — the same
// rule the genuine channels already follow.
func TestFirmwareReadDeniedChargesOnceForBothChannels(t *testing.T) {
	params := firmwareReport("none", "none")
	params = firmwareRow(params, "system.dmiIdentity", "RESTRICTED")
	params = firmwareRow(params, "system.virtualModules", "RESTRICTED")

	axis, _, _ := behaviorAxis(nil, params)
	if got := firmwareDeniedDeductions(axis); len(got) != 1 {
		t.Fatalf("traces = %d, want 1: two denied reads on one machine is one cause, and the "+
			"ledger must stay one line", len(got))
	}
	if axis.Score == nil || *axis.Score != 100-firmwareReadDeniedPoints {
		t.Errorf("behaviour score = %v, want %d (charged once, not twice)", axis.Score,
			100-firmwareReadDeniedPoints)
	}
}

// R2: when a genuine channel has already convicted the device, the denial is the same machine
// refusing the same read — not a second finding.
func TestFirmwareReadDeniedYieldsToAConfirmedEmulator(t *testing.T) {
	for _, c := range []struct{ name, dmi, modules, denied string }{
		{"DMI table present, modules denied", "VirtualBox,innotek GmbH,VirtualBox", "none", "system.virtualModules"},
		{"virtio loaded, DMI denied", "none", "virtio_blk,virtio_gpu", "system.dmiIdentity"},
	} {
		params := firmwareRow(firmwareReport(c.dmi, c.modules), c.denied, "RESTRICTED")
		axis, caps, _ := behaviorAxis(nil, params)

		if got := firmwareDeniedDeductions(axis); len(got) != 0 {
			t.Errorf("%s: the denial was charged on top of a real finding: %+v. One cause is "+
				"one deduction", c.name, got)
		}
		// The genuine 35 must still be there and still be decisive.
		var genuine bool
		for _, d := range axis.Deductions {
			if d.Code == "DMI_FIRMWARE_TABLE" || d.Code == "VIRTIO_DRIVER_LOADED" {
				genuine = true
				if d.Points != firmwareVirtualPoints {
					t.Errorf("%s: genuine points = %d, want %d", c.name, d.Points, firmwareVirtualPoints)
				}
			}
		}
		if !genuine {
			t.Fatalf("%s: the real finding disappeared; got %v", c.name, deductionCodes(axis))
		}
		if len(caps) != 1 || caps[0].Band != bandD {
			t.Errorf("%s: caps = %+v, want one D cap", c.name, caps)
		}
	}
}

// And it yields to the property channels too, which are all checked before it.
func TestFirmwareReadDeniedYieldsToThePropertyChannels(t *testing.T) {
	params := firmwareRow(firmwareReport("none", "none"), "system.virtualModules", "RESTRICTED")
	params = append(params, Parameter{Group: "system", Key: "bootQemu", Label: "QEMU 启动标记",
		Status: "AVAILABLE", Value: strPtr("1")})

	axis, caps, _ := behaviorAxis(nil, params)
	if got := firmwareDeniedDeductions(axis); len(got) != 0 {
		t.Errorf("a denial was charged although bootQemu already convicted the device: %+v", got)
	}
	if len(caps) != 1 || caps[0].Band != bandD {
		t.Errorf("caps = %+v, want one D cap from the boot flag", caps)
	}
}

// A report from a field set that predates these rows never asked the question, so it has
// nothing to answer for. Both "absent" and "UNAVAILABLE" must stay free; only RESTRICTED is
// a finding.
func TestFirmwareReadDeniedIsSilentOnOldReports(t *testing.T) {
	// UNAVAILABLE, as firmwareReport already builds it.
	if got := firmwareDeniedDeductions(func() scoreAxis {
		axis, _, _ := behaviorAxis(nil, firmwareReport("", ""))
		return axis
	}()); len(got) != 0 {
		t.Errorf("UNAVAILABLE rows were priced: %+v", got)
	}

	// Absent entirely: no row at all, which is what a field-set-26 archive looks like.
	params := []Parameter{
		{Group: "system", Key: "model", Label: "型号", Status: "AVAILABLE", Value: strPtr("Pixel 6")},
		{Group: "system", Key: "boardPlatform", Label: "板级平台", Status: "AVAILABLE", Value: strPtr("gs101")},
	}
	axis, caps, _ := behaviorAxis(nil, params)
	if got := firmwareDeniedDeductions(axis); len(got) != 0 {
		t.Errorf("absent rows were priced as denials: %+v. A report that never carried the "+
			"field cannot have refused it", got)
	}
	if len(caps) != 0 {
		t.Errorf("caps = %+v, want none", caps)
	}
}

// The trap this rule must not fall into: a denial is not proof of virtualisation.
//
// `virtualEvidenceConfirmed` asks "is this machine already known to be virtual?" so the usage
// axis can suppress FRESH_BOOT_ON_AGED_ROM (R2). If a RESTRICTED read counted as confirmation,
// a locked-down but perfectly honest handset would suppress its own fresh-boot charge — one
// wrong answer silently cancelling another, and the ledger would look cleaner the more the
// device hid.
func TestFirmwareReadDeniedDoesNotCountAsVirtualEvidence(t *testing.T) {
	for _, key := range []string{"system.dmiIdentity", "system.virtualModules"} {
		params := firmwareRow(firmwareReport("none", "none"), key, "RESTRICTED")
		if virtualEvidenceConfirmed(nil, params) {
			t.Errorf("%s RESTRICTED confirmed virtualisation; a device that refused to answer "+
				"is not a device proven to be an emulator", key)
		}
	}
	// The genuine readings must still confirm, or the suppression this exists for breaks.
	if !virtualEvidenceConfirmed(nil, firmwareReport("VirtualBox,innotek GmbH,VirtualBox", "none")) {
		t.Errorf("a real DMI table stopped confirming virtualisation")
	}
}

// End to end on a real archived handset: the trace must move the band off A without ever
// reaching D, and the published number must stay recomputable from the printed axes.
func TestFirmwareReadDeniedEndToEndOnARealHandset(t *testing.T) {
	values, statuses := mi8Evidence()
	clean := scoreDevice(values, statuses)
	if clean.Value == nil || *clean.Value != 100 || clean.Band != bandA {
		t.Fatalf("the MI 8 anchor is no longer 100/A (got %v/%q); this test needs a clean "+
			"baseline to measure against", clean.Value, clean.Band)
	}

	// The erasure experiment, on a handset: the firmware door shut.
	// 2026-12-07：只有 dmiIdentity 这一个门了，virtualModules 已删除（见规则处的注释）。
	values["system.dmiIdentity"] = ""
	statuses["system.dmiIdentity"] = "RESTRICTED"
	denied := scoreDevice(values, statuses)

	codes := behaviorDeductionCodes(denied)
	if !containsString(codes, "FIRMWARE_READ_DENIED") {
		t.Fatalf("no trace on a real handset whose firmware reads were denied; got %v", codes)
	}
	if denied.Decisive {
		t.Errorf("a denied read made the report decisive; it must never cap")
	}
	if denied.Band == bandD {
		t.Errorf("band = D; a suspicion must not reach the emulator band on its own")
	}
	if denied.Band != bandB {
		t.Errorf("band = %q, want B: R11 drops A on any deduction, and that is the whole "+
			"consequence of this rule", denied.Band)
	}
	// The number must still be the weighted combination of the printed axes — the failure
	// mode this project already hit once (axis printed 85 while its ledger said 50).
	if denied.Value == nil {
		t.Fatal("value = nil; a non-decisive trace must not withhold the number")
	}
	if got := recomputeValue(t, denied); got != *denied.Value {
		t.Errorf("value = %d but the printed axes recompute to %d", *denied.Value, got)
	}
	if *denied.Value >= 100 {
		t.Errorf("value = %d; the trace cost nothing", *denied.Value)
	}
}
