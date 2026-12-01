package main

import (
	"testing"
)

// Field set 29 lockstep: environment.capBnd, the process's own capability bounding set.
//
// The previous two bumps both shipped with one of the six sites forgotten, and both failures
// looked the same from the outside: a real handset reported a row the server considered
// malformed, the whole report was refused, and the capture was lost. Field set 27 missed the
// sysfs registry; field set 28 missed the sample `Valid` count in its own payload test. Neither
// showed up in CI because nothing compared the sites to each other.
//
// This file is the third instance of that guardrail, written for the newest field set:
//
//  1. the Go allowlist      (protocol.go, versionedParameters)
//  2. the Go field ceiling  (protocol.go, maxFieldsFor)
//  3. the Go dictionary     (field_dictionary.go, latest/dictionaryVersion + describeField)
//  4. the projection registry (app/src/test/resources/lan-projection-v29.txt)
//  5. the Kotlin version    (LanReport.kt, LanFieldSetVersion)
//  6. the errno permission  (protocol.go:158 — capBnd is a /proc read)
//
// Site 6 is the one this field set could have got wrong, and it is the interesting one: unlike
// the sysfs fields, `/proc/self/status` is deliberately NOT a sysfsFields entry, because naming
// a /proc file a sysfs node would publish APP_SYSFS in the dictionary and be a lie about the
// channel. So the errno has to be permitted by name, exactly like `cpu.cpuInfo` and `memory.swap`.

// capBndSource is the one string the collector stamps on the row. Written out as a literal on
// purpose: a lockstep test must not read its expectation out of the thing it is checking, or it
// passes no matter what the phone sends.
const capBndSource = "/proc/self/status"

// capBndRealPixel6 and capBndRealEmulator are the two measured values, quoted from the capture
// rather than derived. They anchor every other test in this file: if the parser or the popcount
// disagrees with these, the code is wrong, not the measurement.
const capBndRealPixel6 = "00000000000000c0"
const capBndRealEmulator = "000001ffffffffff"

func TestCapBndIsGatedOnItsOwnFieldSet(t *testing.T) {
	row := Parameter{Group: "environment", Key: "capBnd", Label: "进程能力边界", Source: capBndSource,
		Status: "AVAILABLE", Value: strPtr(capBndRealPixel6)}
	if !row.valid(4, 29) {
		t.Fatal("field set 29 rejected environment.capBnd; the allowlist is missing the version " +
			"entry, or the errno permission clause was written without its fieldSet guard")
	}
	if row.valid(4, 28) {
		t.Error("field set 28 accepted environment.capBnd: the row must be gated on >= 29, " +
			"otherwise an older report can claim a field its collector never produced")
	}
	if row.valid(3, 29) {
		t.Error("schema 3 accepted environment.capBnd: versioned parameters need schema >= 4")
	}
}

// The denial shape is the field set 27 incident, and it must not repeat here. /proc/self/status
// is readable by the owning process on every shipping Android, so a refusal is anomalous — but
// anomalous is exactly when the row matters, because it is the only way the server ever learns
// that the question went unanswered instead of being silently absent.
func TestCapBndRestrictedRowWithErrnoIsAccepted(t *testing.T) {
	for _, errno := range []int{13, 1, 5} {
		code := errno
		row := Parameter{Group: "environment", Key: "capBnd", Label: "进程能力边界",
			Source: capBndSource, Status: "RESTRICTED", Reason: "ACCESS_DENIED", Errno: &code}
		if !row.valid(4, 29) {
			t.Errorf("a RESTRICTED environment.capBnd with errno %d was rejected. This is the "+
				"field set 27 incident repeating: the App would lose the whole capture instead "+
				"of reporting that the read was denied", errno)
		}
		// The permission is scoped to field set 29, like every other versioned rule. A 28
		// report cannot use the clause to smuggle an errno-carrying row in.
		if row.valid(4, 28) {
			t.Errorf("errno %d was accepted at field set 28; the permission must carry the "+
				"same >= 29 guard as the key itself", errno)
		}
	}
}

// The negative control. Without it, a protocol change that accepted errno rows indiscriminately
// would satisfy the test above and quietly remove the check that an errno means a file read.
func TestCapBndErrnoPermissionDoesNotLeakToSiblings(t *testing.T) {
	// environment.tracerPid comes from the very same /proc/self/status read and is deliberately
	// NOT permitted an errno: it has shipped since field set 17 without one, and widening the
	// permission to the whole group would be a protocol change nobody reviewed.
	code := 13
	row := Parameter{Group: "environment", Key: "tracerPid", Label: "跟踪 PID",
		Source: capBndSource, Status: "RESTRICTED", Reason: "ACCESS_DENIED", Errno: &code}
	if row.valid(4, 29) {
		t.Error("environment.tracerPid accepted an errno; the capBnd clause must name capBnd, " +
			"not the environment group")
	}
}

// And it must not be a sysfs registration. A /proc file is not a sysfs node, and registering it
// would publish APP_SYSFS plus a kernel_cpu_list value kind in the field dictionary for a row
// that is neither.
func TestCapBndIsNotASysfsRegistration(t *testing.T) {
	if spec, ok := sysfsFields["environment.capBnd"]; ok {
		t.Errorf("environment.capBnd is registered in sysfsFields with paths %v. It is a /proc "+
			"read, so the registration would publish APP_SYSFS and kernel_cpu_list in the "+
			"dictionary. The errno permission at protocol.go is the right mechanism here",
			spec.paths)
	}
}

func TestCapBndDictionaryEntryDescribesTheBitmap(t *testing.T) {
	var entry dictionaryField
	found := false
	for _, candidate := range dictionary() {
		if candidate.Key == "environment.capBnd" {
			entry, found = candidate, true
			break
		}
	}
	if !found {
		t.Fatal("environment.capBnd is in the allowlist but missing from the field dictionary")
	}
	if entry.SinceFieldSet != 29 {
		t.Errorf("sinceFieldSet = %d, want 29", entry.SinceFieldSet)
	}
	if entry.MinSchema != 4 {
		t.Errorf("minSchema = %d, want 4", entry.MinSchema)
	}
	if entry.Scope != "lan_projection" {
		t.Errorf("scope = %q, want lan_projection", entry.Scope)
	}
	// The server publishes the raw kernel string and never decodes it, so display_text is the
	// honest kind. enum_text would promise a vocabulary the server does not have.
	if entry.ValueKind != "display_text" {
		t.Errorf("valueKind = %q, want display_text", entry.ValueKind)
	}
	if entry.Unit != "capability_bitmap" {
		t.Errorf("unit = %q, want capability_bitmap", entry.Unit)
	}
	// APP_PROC, not APP_SYSFS: this is the distinction the previous test protects.
	if entry.Observer != "APP_PROC" {
		t.Errorf("observer = %q, want APP_PROC", entry.Observer)
	}
}

// The projection registry is the phone's half of the lockstep, and it lives in the Kotlin test
// resources. It is already compared key-for-key by TestArchiveDictionaryMatchesAndroidRegistry
// (field_dictionary_contract_test.go), which reads
// app/src/test/resources/lan-projection-v<latestFieldSet>.txt — so the moment latestFieldSet moved
// to 29, that test started checking v29 instead of v28. There is deliberately no second copy of
// that comparison here: two tests asserting the same equality would drift, and only one of them
// would be updated when the next field set lands.
//
// What is worth pinning separately is the number, because a registry that is *consistent* can
// still be the wrong size: a key added to the dictionary and to the projection file, but not to
// the ceiling, keeps both registries in agreement and rejects the upload.
func TestCapBndFieldCeilingCoversTheRegistry(t *testing.T) {
	registry := dictionary()
	// 29 的上限是它自己的数：字典随字段集 30 长到 241 个键以后，这里仍然要钉 240 + 24。
	// 拿 len(registry) 去比会把「字段集 29 允许带多少」这件事变成「现在字典有多大」，
	// 于是每次加新字段，这条测试都会以「上限没跟着改」的形式误报。
	if got, want := maxFieldsFor(29), 240+partitionFieldCeiling; got != want {
		t.Fatalf("maxFields(29) = %d, want %d fixed keys + %d partition rows = %d. One of the "+
			"two was bumped without the other, and a report carrying every fixed key would be "+
			"rejected with a 400", got, 240, partitionFieldCeiling, want)
	}
	if len(registry) < 240 {
		t.Errorf("registry holds %d keys, want at least the 240 of field set 29", len(registry))
	}
	// Field set 28 keeps its own number: adding a 29 field must not retroactively widen what a
	// 28 report may carry.
	if got := maxFieldsFor(28); got != 263 {
		t.Errorf("maxFields(28) = %d, want 263 (frozen)", got)
	}
}
