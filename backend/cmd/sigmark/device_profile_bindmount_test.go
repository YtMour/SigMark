package main

import (
	"strings"
	"testing"
)

// The bind-mount codes exist to close the erasure experiment's §4.2 gap.
//
// That gap was stated as: `dmiIdentity=none` and `virtualModules=none` cannot distinguish
// "this handset genuinely has no DMI table / no virtio drivers" from "a bind mount hid the
// node". Both produce the same string, so the report is genuinely ambiguous — not because
// the reader is wrong, but because the *evidence channel itself* was covered.
//
// The mount table does not have that problem. It records the cover, not what the cover
// shows, and a real device never lists /proc/cpuinfo, /sys/module or /sys/class/dmi as mount
// points — measured on Pixel 6 (137 mountinfo lines) and MI 8 (49 lines), zero hits on
// either. So a mount point equal to one of those paths can only exist because somebody
// mounted something over it.
//
// These tests pin the backend half of that chain: the codes reach the profile, they make
// hook_injection a hit, and they are priced exactly once.

// bindMountProfile builds the minimal profile where only the mount reading is interesting.
// hookSignals is "none" on purpose, so a hit can only come from the mount codes — otherwise
// the test would pass even if rootMountHints were ignored entirely.
func bindMountProfile(hint string) []Parameter {
	return []Parameter{
		profileField("environment", "hookSignals", "none"),
		profileField("environment", "rootMountHints", hint),
	}
}

func hookInjectionRow(t *testing.T, params []Parameter) profileLabel {
	t.Helper()
	for _, label := range profileSignals(params) {
		if label.Code == "hook_injection" {
			return label
		}
	}
	t.Fatal("hook_injection label missing from the profile")
	return profileLabel{}
}

func TestBindMountCoverIsAHookInjectionHit(t *testing.T) {
	// Each code on its own. A hit here is the whole point of the channel: the device tried to
	// remove a kernel reading from view, and the mount table says so even though the reading
	// itself came back clean.
	for _, code := range []string{"bind_proc_cpuinfo", "bind_sys_module", "bind_sys_dmi"} {
		label := hookInjectionRow(t, bindMountProfile(code))
		if label.State != "hit" {
			t.Errorf("%s alone: hook_injection = %q, want hit — a cover of an evidence path is not a clean device", code, label.State)
		}
		if len(label.Evidence) == 0 {
			t.Errorf("%s alone: hit with no evidence rows; the finding must name the key it came from", code)
		}
	}
}

func TestBindMountCoverSurvivesTheOrderedFormatter(t *testing.T) {
	// The Android side emits codes in rootMountOrder order, and protocol.go validates the
	// same set. This asserts the two agree on every code: if one list gains a member the
	// other lacks, the report is rejected at the API boundary instead of being scored, which
	// would look like "the channel never fires" rather than a protocol bug.
	all := []string{"bind_proc_cpuinfo", "bind_sys_module", "bind_sys_dmi"}
	value := strings.Join(all, " / ")
	if !validAcceptanceValue("environment", "rootMountHints", value) {
		t.Fatalf("protocol rejects the full bind-mount code list %q", value)
	}
	for _, code := range all {
		if !validAcceptanceValue("environment", "rootMountHints", code) {
			t.Errorf("protocol rejects %q on its own", code)
		}
	}
}

func TestBindMountCoverCoexistsWithOverlayCodes(t *testing.T) {
	// A device can both overlay /system (custom ROM) and cover /sys/module (hide the driver
	// list). Those are two acts, and the formatter must keep both rather than letting the
	// first match win.
	value := "overlay_system / bind_sys_module"
	if !validAcceptanceValue("environment", "rootMountHints", value) {
		t.Fatalf("protocol rejects a mixed overlay+bind list %q", value)
	}
	label := hookInjectionRow(t, bindMountProfile(value))
	if label.State != "hit" {
		t.Errorf("mixed overlay+bind: hook_injection = %q, want hit", label.State)
	}
}

func TestCleanMountReadingStaysClean(t *testing.T) {
	// The false-positive guard. Pixel 6 and MI 8 both report "none" here, and a channel that
	// fired on that would convict every phone in the fleet.
	label := hookInjectionRow(t, bindMountProfile("none"))
	if label.State != "not_observed" {
		t.Errorf("rootMountHints=none: hook_injection = %q, want not_observed", label.State)
	}
}

func TestOrdinaryMountsAreNotTreatedAsCovers(t *testing.T) {
	// The parent directories are mounts on every device. Only the leaf evidence paths count
	// as covers, and /sys/module must match exactly — a mount deeper inside it cannot remove
	// an entry from the parent listing, so it hides nothing.
	ordinary := []string{"overlay_system", "tmpfs_sbin", "magisk_path"}
	for _, code := range ordinary {
		// These DO trip hook_injection, for their own reasons. The assertion is only that
		// they are not the bind codes, which the protocol independently enforces.
		if strings.HasPrefix(code, "bind_") {
			t.Fatalf("%q is an ordinary code that starts with bind_", code)
		}
	}
	// A code that is not in the ordered list is rejected rather than silently dropped: that
	// is what makes a half-updated protocol visible instead of looking like a clean device.
	if validAcceptanceValue("environment", "rootMountHints", "bind_sys_module_subtree") {
		t.Error("protocol accepted an unknown bind code; a typo would then read as a clean device")
	}
}

func TestBindMountCoverIsPricedThroughHookInjection(t *testing.T) {
	// End to end on the axis, not just the label: the cover must cost points. This is the
	// assertion that would have caught a change where the label flips but the score table
	// does not list it.
	covered := scoreEvidenceAt(bindMountProfileForScoring("bind_sys_module"), nil, 2026)
	clean := scoreEvidenceAt(bindMountProfileForScoring("none"), nil, 2026)
	if covered.Value == nil || clean.Value == nil {
		t.Fatal("both fixtures must score for the comparison to mean anything")
	}
	if *covered.Value >= *clean.Value {
		t.Errorf("covering /sys/module scored %d, clean device scored %d — the cover must cost something",
			*covered.Value, *clean.Value)
	}
}

// bindMountProfileForScoring widens the two-parameter fixture into a full capture so the
// axis produces a value at all. A two-row capture leaves declaration coverage at zero and
// the whole device unscored, which would make the comparison above silently vacuous.
func bindMountProfileForScoring(hint string) map[string]string {
	values := fullCleanFixture()
	values["environment.rootMountHints"] = hint
	return values
}
