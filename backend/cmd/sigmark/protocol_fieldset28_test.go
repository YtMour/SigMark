package main

import (
	"strings"
	"testing"
)

// Field set 28 lockstep: the six places that must move together.
//
// Adding a LAN field is not one edit. The phone decides what to project, the projection registry
// under app/src/test/resources decides whether the Kotlin side agrees with itself, the Go
// allowlist decides whether the key is accepted at all, the Go dictionary decides what the field
// dictionary advertises, the sysfs registry decides which node a row may claim as its source, and
// the Go field ceiling decides how many rows a report of that field set may carry.
//
// Every one of those is a separate number or table, and forgetting one produced a real incident:
// field set 27 shipped `system.dmiIdentity` + `system.virtualModules` with all six sites updated
// except the sysfs registry, so a Pixel 6 reporting `virtualModules` as RESTRICTED + errno 13 was
// rejected wholesale and the app got a 400. This file makes that class of miss a test failure.
//
// The companion guardrail for the *previous* miss lives in protocol_sysfs_test.go
// (TestSysfsLegacySystemFieldsNeverCarryErrno). This one is the forward-looking half: does the
// newest field set actually resolve end to end?

// A field set 28 report carrying every fixed key plus a full dynamic partition set must be
// accepted. This is the exact shape a Pixel 6 uploads, and it is the shape that would fail if the
// ceiling, the allowlist and the dictionary ever drifted apart.
func TestFieldCeilingMatchesTheRegistryForTheCurrentFieldSet(t *testing.T) {
	registry := dictionary()
	if got, want := maxFieldsFor(latestFieldSet), len(registry)+partitionFieldCeiling; got != want {
		t.Fatalf("maxFields(%d) = %d, want %d fixed keys + %d partition rows = %d",
			latestFieldSet, got, len(registry), partitionFieldCeiling, want)
	}
	// The ceiling must be a ceiling, not an exact count: a report without the optional
	// partition rows has to stay acceptable, which is why the constant sits above the fixed
	// key count rather than on it.
	if maxFieldsFor(latestFieldSet) <= len(registry) {
		t.Fatalf("ceiling %d leaves no room above %d fixed keys",
			maxFieldsFor(latestFieldSet), len(registry))
	}
}

// Field set 27 must keep its own ceiling. Bumping the current set must not retroactively change
// what an older report is allowed to carry: the ladder row arrives at 28, so a 27 report claiming
// it is a report making a claim it cannot support.
func TestFieldCeilingLadderIsFrozenPerFieldSet(t *testing.T) {
	cases := []struct {
		fieldSet, want int
	}{
		{27, 262},
		{26, 260},
		{25, 259},
		{24, 258},
		{23, 256},
		{22, 255},
		{21, 250},
		{20, 248},
		{19, 246},
		{18, 243},
		{17, 242},
		{16, 231},
		{15, 228},
		{13, 224},
		{12, 208},
		{7, 192},
	}
	for _, c := range cases {
		if got := maxFieldsFor(c.fieldSet); got != c.want {
			t.Errorf("maxFieldsFor(%d) = %d, want %d", c.fieldSet, got, c.want)
		}
	}
}

// The new row must be gated on its own field set. A 27 report that carries `cpu.cpufreqTable` is
// declaring a shape its collector never produced, and accepting it would let a client backfill a
// field it never measured.
func TestCpufreqTableIsGatedOnItsOwnFieldSet(t *testing.T) {
	row := Parameter{Group: "cpu", Key: "cpufreqTable", Label: "频率表", Source: freqTableSource,
		Status: "AVAILABLE", Value: strPtr("300/574/738/930..1803000")}
	if !row.valid(4, 28) {
		t.Fatalf("field set 28 rejected cpu.cpufreqTable; the allowlist or the source registry is missing an entry")
	}
	if row.valid(4, 27) {
		t.Errorf("field set 27 accepted cpu.cpufreqTable: the row must be gated on >= 28")
	}
	if row.valid(3, 28) {
		t.Errorf("schema 3 accepted cpu.cpufreqTable: versioned parameters need schema >= 4")
	}
}

// The dictionary has to describe the row the way the collector emits it. A wrong ValueKind or a
// wrong unit is not cosmetic: it is the contract a client reads to decide how to format a value,
// and the dossier renders it verbatim.
func TestCpufreqTableDictionaryEntryDescribesTheLadder(t *testing.T) {
	var entry dictionaryField
	found := false
	for _, candidate := range dictionary() {
		if candidate.Key == "cpu.cpufreqTable" {
			entry, found = candidate, true
			break
		}
	}
	if !found {
		t.Fatal("cpu.cpufreqTable is in the allowlist but missing from the field dictionary")
	}
	if entry.SinceFieldSet != 28 {
		t.Errorf("sinceFieldSet = %d, want 28", entry.SinceFieldSet)
	}
	if entry.MinSchema != 4 {
		t.Errorf("minSchema = %d, want 4", entry.MinSchema)
	}
	if entry.Scope != "lan_projection" {
		t.Errorf("scope = %q, want lan_projection", entry.Scope)
	}
	// kernel_cpu_list would be wrong here: the row is a frequency ladder per cluster, not a CPU
	// index list, even though it comes from the same sysfs root as `cpu.possible`.
	if entry.ValueKind != "enum_text" {
		t.Errorf("valueKind = %q, want enum_text (not the kernel_cpu_list sysfs default)", entry.ValueKind)
	}
	if entry.Unit != "khz_cluster_table" {
		t.Errorf("unit = %q, want khz_cluster_table", entry.Unit)
	}
	if entry.Observer != "APP_SYSFS" {
		t.Errorf("observer = %q, want APP_SYSFS", entry.Observer)
	}
}

// freqTableSource is the one string the collector stamps on the row, written out as a literal on
// purpose: the whole point of a lockstep is that the phone's constant and the server's registry
// are two independent copies that must agree. Reading the expected value back out of the registry
// would compare the registry to itself and pass no matter what the collector sends.
const freqTableSource = "/sys/devices/system/cpu/cpu{N}/cpufreq/scaling_available_frequencies"

// A row whose source is a plausible-but-unregistered node must be refused. Without this the sysfs
// registry would be decorative: a client could claim any path it liked and the errno rule at
// protocol.go:154 would then whitelist its rows.
func TestCpufreqTableRejectsAnUnregisteredSource(t *testing.T) {
	for _, source := range []string{
		"/sys/devices/system/cpu/cpu0/cpufreq/cpuinfo_max_freq",
		"/sys/devices/system/cpu/possible",
		"/sys/devices/system/cpu/cpu2/cpufreq/scaling_available_frequencies",
		"",
	} {
		row := Parameter{Group: "cpu", Key: "cpufreqTable", Label: "频率表", Source: source,
			Status: "AVAILABLE", Value: strPtr("300/574/738/930..1803000")}
		if source == "" {
			// An empty source is already refused by the generic text check; assert it so the
			// error message points at the right rule when this test fails.
			if row.valid(4, 28) {
				t.Error("empty source accepted")
			}
			continue
		}
		if row.valid(4, 28) {
			t.Errorf("source %q accepted, but the registry only allows %q", source, freqTableSource)
		}
	}
}

// The three-state discipline must survive the wire. A RESTRICTED row carrying errno 13 is the
// shape that caused the field set 27 incident, and it must be accepted here too: the ladder nodes
// are world-readable, so a denial is anomalous evidence the score layer needs, not a malformed
// report.
func TestCpufreqTableRestrictedRowIsAccepted(t *testing.T) {
	errno := 13
	row := Parameter{Group: "cpu", Key: "cpufreqTable", Label: "频率表", Source: freqTableSource,
		Status: "RESTRICTED", Reason: "ACCESS_DENIED", Errno: &errno}
	if !row.valid(4, 28) {
		t.Fatal("a RESTRICTED cpu.cpufreqTable with errno 13 was rejected; that is exactly the " +
			"shape field set 27 shipped broken, and it must be accepted so the score layer can " +
			"charge for the denial instead of the whole report failing")
	}
}

// And the registry's own consistency rules apply to the new entry: an absolute primary path, a
// non-empty unit, and no collision with another field's primary node.
func TestCpufreqTableRegistryEntryIsConsistent(t *testing.T) {
	spec, ok := sysfsFields["cpu.cpufreqTable"]
	if !ok {
		t.Fatal("cpu.cpufreqTable is not registered in sysfsFields; a RESTRICTED row would then " +
			"be rejected at protocol.go:154 and the whole report would 400")
	}
	if len(spec.paths) == 0 {
		t.Fatal("cpu.cpufreqTable has no candidate paths")
	}
	if spec.unit == "" {
		t.Error("cpu.cpufreqTable has no unit; the dictionary renders it verbatim")
	}
	for _, path := range spec.paths {
		if len(path) == 0 || path[0] != '/' {
			t.Errorf("path %q is not absolute", path)
		}
	}
	// The brace-expanded form must appear in the path or a reader cannot tell what was read.
	if !strings.Contains(spec.path(), "{N}") {
		t.Errorf("primary path %q does not name the per-cluster index; the source string the "+
			"collector stamps is the brace-expanded form", spec.path())
	}
}
