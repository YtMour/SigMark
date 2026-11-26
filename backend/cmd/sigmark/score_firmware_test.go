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
