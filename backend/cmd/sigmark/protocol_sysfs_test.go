package main

import (
	"fmt"
	"sort"
	"strings"
	"testing"
)

// The field-set ↔ sysfs lockstep guardrail.
//
// Why this file exists. Field set 27 added `system.dmiIdentity` and `system.virtualModules`.
// Five places were moved together (latestFieldSet, dictionaryVersion, maxFields,
// versionedParameters, LanFieldSetVersion) but `sysfsFields` was missed. A real Pixel 6
// reports `system.virtualModules` as RESTRICTED + errno 13 — /sys/module exists, listing it
// is refused — and protocol.go:154 says a row carrying an errno must be a registered sysfs
// field. So the whole report was judged malformed, the App got a 400, and the upload was
// lost. Nothing failed in CI, because nothing tied the two tables together.
//
// The invariant this file pins: every `system.*` field that a client may report must either
// be a registered sysfs field, or be listed below with the channel it really comes from.
// The list is not an allowlist to silence the test — it is the inventory of where each field
// is read, so "this one needs no sysfs path" is a claim with a reason attached, reviewable
// by whoever adds the next field.

// sysfsExemptChannel names the *kind* of read behind a system field. Recording it separately
// from the prose reason keeps the exemptions sortable and makes a copy-paste mistake visible:
// a `Build.*` claim on a field whose sibling is a node read stands out.
type sysfsExemptChannel string

const (
	// channelBuild is a value the framework returns as a field of Build.*, never a node.
	channelBuild sysfsExemptChannel = "Build.*"
	// channelProperty is a read-only system property, i.e. a getprop string.
	channelProperty sysfsExemptChannel = "getprop"
	// channelSettings is a value read through Settings/ContentResolver.
	channelSettings sysfsExemptChannel = "Settings"
	// channelFramework is a framework API call (LocationManager, PackageManager, ...).
	channelFramework sysfsExemptChannel = "framework API"
	// channelDeclaration is a value the operator declares at build time. It is the only channel
	// that is not a read at all: nothing on the device can observe it, and calling it a read
	// would be the cheapest kind of lie in an evidence pipeline.
	channelDeclaration sysfsExemptChannel = "operator declaration"
	// channelProbe is a value derived by the collector itself from a probe it already ran.
	channelProbe sysfsExemptChannel = "derived probe"
	// channelErrnoAllow is a field protocol.go:154 already permits to carry an errno by
	// name, so it does not need to be a sysfs registration.
	channelErrnoAllow sysfsExemptChannel = "protocol.go errno whitelist"
)

// sysfsExemption is one system field that deliberately has no sysfsFields entry.
type sysfsExemption struct {
	channel sysfsExemptChannel
	why     string
}

// sysfsExemptSystemFields lists every `system.*` key in versionedParameters that is not a
// sysfs registration, with the channel it actually comes from.
//
// Adding a field to versionedParameters without touching this map or sysfsFields fails
// TestSysfsEverySystemVersionedFieldIsRegistered. That failure is the point: decide, in the
// same commit, whether the new field is a node read or not.
var sysfsExemptSystemFields = map[string]sysfsExemption{
	"system.romArtifactSha256": {channelDeclaration,
		"构建期注入的声明值（-PSIGMARK_ROM_ARTIFACT_SHA256），不是节点读取：App 读不到 ROM 包。" +
			"写成 sysfs 会向字典发布一条 APP_SYSFS 的假通道。"},
	"system.partitionCount": {channelFramework,
		"Build.getFingerprintedPartitions()（API 29+），低版本回退只读属性；计数由框架或 getprop " +
			"给出，两条通道都没有可被拒绝的节点。"},

	"system.webViewProvider": {channelFramework,
		"WebView 包管理器（WebViewUpdateManager 的 provider 列表），不是文件读取。"},
	"system.webViewVersion": {channelFramework,
		"同上，取自 provider 的 versionName。"},
	"system.webViewCode": {channelFramework,
		"同上，取自 provider 的版本码。"},

	"system.systemSpl": {channelFramework,
		"SecurityStateManager.getGlobalSecurityState（API 35+），框架返回的补丁级别字符串。"},
	"system.vendorSpl": {channelFramework,
		"优先 SecurityStateManager 同一份状态，回退 getprop ro.vendor.build.security_patch；两条通道都不带 errno。"},

	"system.interfaceCapabilities": {channelFramework,
		"PackageManager.hasSystemFeature，能力声明查询。"},

	"system.gnssHardwareYear": {channelFramework,
		"LocationManager.getGnssYearOfHardware（API 28+），框架返回值。"},
	"system.gnssProvider": {channelFramework,
		"LocationManager.getAllProviders，只检查名称列表里有没有 gps。"},
	"system.gnssModelReported": {channelFramework,
		"LocationManager.getGnssHardwareModelName 是否存在；型号字符串本身不上传。"},
	"system.gnssAntennaSupport": {channelFramework,
		"GnssCapabilities.hasAntennaInfo，能力声明查询。"},
	"system.gnssCapabilities": {channelFramework,
		"GnssCapabilities 的三个布尔能力位。"},
	"system.gnssCheckPrerequisite": {channelFramework,
		"GNSS 实测的起点条件，由采集器在注册回调前判定，不是节点读数。"},
	"system.gnssCheckStatus": {channelFramework,
		"LocationManager.registerGnssStatusCallback 的结果；GnssCheck 显式把 errno 置空后再上报。"},
	"system.gnssCheckMeasurements": {channelFramework,
		"LocationManager.registerGnssMeasurementsCallback 的结果；同样显式置空 errno。"},
	"system.gnssCheckStartAt": {channelFramework,
		"实测开始时刻，来自时钟读数而不是文件。"},
	"system.gnssCheckEndAt": {channelFramework,
		"实测结束时刻，同上。"},
	"system.gnssCheckElapsed": {channelFramework,
		"SystemClock.elapsedRealtime 的差值。"},

	"system.initialSdk": {channelProperty,
		"getprop ro.product.first_api_level；第三方应用读不到 Build.VERSION.DEVICE_INITIAL_SDK_INT。"},
	"system.bootCount": {channelSettings,
		"Settings.Global.BOOT_COUNT，经 ContentResolver 读取。"},
	"system.mediaPerformanceClass": {channelBuild,
		"Build.VERSION.MEDIA_PERFORMANCE_CLASS（API 31+），0 表示 ROM 未声明。"},
	"system.boardPlatform": {channelProperty,
		"getprop ro.board.platform，只读平台声明。"},
	"system.bootHardware": {channelProperty,
		"getprop ro.boot.hardware，只读启动硬件声明。"},
	"system.hardwareSku": {channelProperty,
		"getprop ro.boot.hardware.sku，只读启动 SKU。"},
	"system.bootQemu": {channelProperty,
		"getprop ro.boot.qemu；空值只表示未报告，不表示不是模拟器。"},
	"system.partitionBuildDates": {channelProperty,
		"getprop ro.<partition>.build.date.utc 的固定顺序聚合；source 字段记录的是 getprop 形态而不是路径。"},

	// These two are permitted to carry an errno by name at protocol.go:154, which is a
	// different mechanism from a sysfs registration: the row is allowed without a path,
	// but then nothing constrains its source either.
	"system.propertyModel": {channelErrnoAllow,
		"protocol.go:144 的 appProperty 分支把 source 钉死为 getprop ro.product.model；" +
			"errno 由 154 行的 appProperty 项放行，不需要 sysfs 登记。"},
	"system.propertyDevice": {channelErrnoAllow,
		"同上，source 钉死为 getprop ro.product.device。"},

	"system.selinuxEvidence": {channelProbe,
		"SelinuxProbe 自己的判定依据码（exact / inferred_mac / ...），由探针结果派生，没有独立节点。"},
}

// sysfsRegisteredSystemField reports whether a `group.key` is a sysfs registration.
func sysfsRegisteredSystemField(key string) bool {
	_, ok := sysfsFields[key]
	return ok
}

// systemVersionedFields returns every `system.*` key in versionedParameters, de-duplicated
// and sorted. The table is append-only in practice but not literally unique, and a duplicate
// would otherwise silently double-report in the failure output.
func systemVersionedFields() []string {
	seen := map[string]bool{}
	keys := []string{}
	for _, item := range versionedParameters {
		if item.group != "system" {
			continue
		}
		key := item.group + "." + item.key
		if seen[key] {
			continue
		}
		seen[key] = true
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// TestSysfsEverySystemVersionedFieldIsRegistered is the guardrail itself: a new
// `system.*` field must be classified as a node read or as something else, in the same
// commit that introduces it.
func TestSysfsEverySystemVersionedFieldIsRegistered(t *testing.T) {
	fields := systemVersionedFields()
	if len(fields) == 0 {
		t.Fatal("no system fields found in versionedParameters; this guardrail would be vacuous")
	}
	for _, key := range fields {
		if sysfsRegisteredSystemField(key) {
			continue
		}
		if exemption, ok := sysfsExemptSystemFields[key]; ok {
			if strings.TrimSpace(string(exemption.channel)) == "" ||
				strings.TrimSpace(exemption.why) == "" {
				t.Errorf("%s is exempted without a channel or a reason; every exemption must "+
					"say where the value really comes from", key)
			}
			continue
		}
		// The whole message is the fix: field set 27 shipped with exactly this gap and the
		// only symptom was a 400 on a real handset.
		t.Error(sysfsMissingFieldHint(key))
	}
}

// TestSysfsExemptionsAreLiveAndJustified keeps the exemption table from rotting in either
// direction: a stale entry hides a real registration, and a dead entry is a claim nobody
// reads. Both are cheap to check and expensive to notice by hand.
func TestSysfsExemptionsAreLiveAndJustified(t *testing.T) {
	reportable := map[string]bool{}
	for _, key := range systemVersionedFields() {
		reportable[key] = true
	}
	for key, exemption := range sysfsExemptSystemFields {
		if !strings.HasPrefix(key, "system.") {
			t.Errorf("exemption %q is not a system field; this table only classifies "+
				"versionedParameters entries in the system group", key)
		}
		if !reportable[key] {
			t.Errorf("exemption %q matches no system field in versionedParameters. Either the "+
				"field was removed (delete the exemption) or the key is misspelled (the real "+
				"field stays unguarded while this entry shields nothing)", key)
		}
		if sysfsRegisteredSystemField(key) {
			t.Errorf("%q is both registered in sysfsFields and exempted. The exemption is a "+
				"stale claim: delete it, because the field is a node read after all", key)
		}
		if strings.TrimSpace(string(exemption.channel)) == "" {
			t.Errorf("exemption %q has no channel", key)
		}
		if strings.TrimSpace(exemption.why) == "" {
			t.Errorf("exemption %q has no reason; an unexplained exemption is "+
				"indistinguishable from a typo", key)
		}
	}
}

// TestSysfsRegistrationsResolveToAReportableKey is the reverse direction: a sysfsFields entry
// for a key no client can send is dead weight, and it hides the case that matters — a
// registration left behind after the field was renamed, which reads as "covered" while the
// live field is unguarded.
func TestSysfsRegistrationsResolveToAReportableKey(t *testing.T) {
	versioned := map[string]bool{}
	for _, item := range versionedParameters {
		versioned[item.group+"."+item.key] = true
	}
	for key := range sysfsFields {
		group, name, ok := strings.Cut(key, ".")
		if !ok || group == "" || name == "" {
			t.Errorf("sysfsFields key %q is not a group.key pair", key)
			continue
		}
		// valid() accepts a key through any of three doors, so all three count as reportable.
		if versioned[key] ||
			oneOf(name, parameterKeys[group]...) ||
			oneOf(name, diagnosticKeys[group]...) {
			continue
		}
		t.Errorf("sysfsFields registers %q, but no client can report it: it is in neither "+
			"versionedParameters nor parameterKeys/diagnosticKeys. Remove the registration, or "+
			"restore the field in protocol.go if it was renamed.", key)
	}
}

// TestSysfsFieldSpecsAreConsistent checks the shape of the map itself. `path()` returns
// paths[0] and the field dictionary publishes that node, so an empty slice panics at request
// time rather than failing a build.
func TestSysfsFieldSpecsAreConsistent(t *testing.T) {
	primary := map[string]string{}
	for key, spec := range sysfsFields {
		if len(spec.paths) == 0 {
			t.Errorf("%q has no paths; sysfsFieldSpec.path() would panic", key)
			continue
		}
		if strings.TrimSpace(spec.unit) == "" {
			t.Errorf("%q has no unit; the field dictionary publishes it verbatim", key)
		}
		for i, path := range spec.paths {
			if strings.TrimSpace(path) == "" {
				t.Errorf("%q has an empty path at index %d", key, i)
			}
			if !strings.HasPrefix(path, "/") {
				t.Errorf("%q path[%d] = %q is not absolute; a sysfs observation must name a "+
					"node, not a mechanism", key, i, path)
			}
		}
		if spec.path() != spec.paths[0] {
			t.Errorf("%q: path() = %q, want paths[0] = %q", key, spec.path(), spec.paths[0])
		}
		if owner, taken := primary[spec.path()]; taken {
			t.Errorf("%q and %q both claim %q as their primary node; the dictionary shows one "+
				"path per field, so one of them is wrong", key, owner, spec.path())
			continue
		}
		primary[spec.path()] = key
	}
}

// sysfsFixtureRow builds the row a collector would send for a field, in the exact shape that
// broke: RESTRICTED, a reason the state machine accepts, and a positive errno.
func sysfsFixtureRow(group, key, source string) Parameter {
	errno := 13
	return Parameter{
		Group: group, Key: key, Label: "fixture", Source: source,
		Status: "RESTRICTED", Reason: "ACCESS_DENIED", Errno: &errno,
	}
}

// TestSysfsErrnoRowOnARegisteredFieldIsAccepted replays the field set 27 incident.
//
// `/sys/module` exists on a Pixel 6 but enumerating it is refused with EACCES, so the row is
// RESTRICTED + errno 13. Before the registration was added, protocol.go:154 rejected that
// row and the whole report with it. This test fails if the registration is ever dropped, and
// it is the reason the guardrail above is worth having: the symptom of a missing entry is not
// a wrong number, it is a lost capture.
func TestSysfsErrnoRowOnARegisteredFieldIsAccepted(t *testing.T) {
	cases := []struct{ key, source string }{
		{"system.virtualModules", "/sys/module"},
		{"system.dmiIdentity", "/sys/class/dmi/id/{product_name,sys_vendor,board_name}"},
	}
	for _, c := range cases {
		spec, ok := sysfsFields[c.key]
		if !ok {
			t.Fatalf("%q is not registered in sysfsFields; the RESTRICTED+errno row below "+
				"would be rejected by protocol.go:154 and the report would 400", c.key)
		}
		if !spec.allows(c.source) {
			t.Fatalf("%q does not allow source %q; its paths are %v",
				c.key, c.source, spec.paths)
		}
		row := sysfsFixtureRow("system", strings.TrimPrefix(c.key, "system."), c.source)
		if !row.valid(4, latestFieldSet) {
			t.Errorf("%q was rejected at field set %d. This is the field set 27 incident: a "+
				"node that answers RESTRICTED with errno 13 must still be a legal row",
				c.key, latestFieldSet)
		}
		// And the field-set boundary must still hold: the key did not exist before its
		// `since`, so a report claiming an earlier field set cannot carry it.
		if row.valid(4, 0) {
			t.Errorf("%q was accepted at field set 0, before it existed", c.key)
		}
	}
}

// TestSysfsErrnoRowOnAnUnregisteredFieldIsRejected is the negative control: without it the
// guardrail could be satisfied by a protocol change that accepts errno rows indiscriminately,
// and the 400 would come back for a different reason (nothing left to catch a malformed row).
func TestSysfsErrnoRowOnAnUnregisteredFieldIsRejected(t *testing.T) {
	// A real versioned system field that is genuinely not a node read.
	const key = "system.bootCount"
	if _, ok := sysfsFields[key]; ok {
		t.Fatalf("%q is registered in sysfsFields, so it cannot serve as the negative control", key)
	}
	row := sysfsFixtureRow("system", "bootCount", "Settings.Global.BOOT_COUNT")
	if row.valid(4, latestFieldSet) {
		t.Errorf("%q was accepted with errno 13. It is not a sysfs field and not on the "+
			"protocol.go:154 whitelist, so an errno on it means the collector is reporting a "+
			"node read under a property key — that must stay illegal", key)
	}
}

// sysfsMissingFieldHint is the message the guardrail emits, kept in one place so it can be
// asserted. A lockstep test that only says "mismatch" costs more than it saves: the reader is
// whoever just added a field and has never heard of sysfsFields, so the message has to name
// the field, both tables, and the consequence.
func sysfsMissingFieldHint(key string) string {
	return fmt.Sprintf("system field %q is in versionedParameters but in neither sysfsFields "+
		"nor sysfsExemptSystemFields.\n"+
		"  If the App reads it from a kernel node: add an entry to sysfsFields in "+
		"backend/cmd/sigmark/configuration_evidence.go — paths (primary node first), unit — "+
		"otherwise the row is rejected by protocol.go:154 the moment the node answers "+
		"RESTRICTED with an errno, and the entire report is refused with a 400.\n"+
		"  If it is NOT a node read (Build.*, getprop, Settings, framework API): add it to "+
		"sysfsExemptSystemFields in this file with its channel and a one-line reason.", key)
}

// TestSysfsMissingFieldHintIsActionable guards the usefulness of the guardrail rather than
// the guardrail itself: it asserts the message names the field, both destinations, and the
// failure mode, so the next person to hit it does not have to rediscover why.
func TestSysfsMissingFieldHintIsActionable(t *testing.T) {
	const invented = "system.thisFieldDoesNotExist"
	hint := sysfsMissingFieldHint(invented)
	for _, want := range []string{
		invented,
		"sysfsFields",
		"configuration_evidence.go",
		"sysfsExemptSystemFields",
		"protocol.go:154",
		"400",
	} {
		if !strings.Contains(hint, want) {
			t.Errorf("guardrail message does not mention %q; it is what the next reader has "+
				"to act on", want)
		}
	}
}

// TestSysfsLegacySystemFieldsNeverCarryErrno is the invariant form of the same rule for the
// two frozen tables.
//
// `parameterKeys` and `diagnosticKeys` predate schema 4 and are closed: every field added
// since goes into `versionedParameters` with a `since` value. So there is no future in which
// a node read *needs* to enter them — which is why this is asserted as a property rather
// than enumerated as ~25 individual exemptions. A property survives an edit; a list of
// reasons has to be re-justified by whoever touches the table next.
//
// The property: no key in either legacy table may carry an errno, except the two protocol.go
// already names at line 154 (`selinux`, `selinuxPolicy`), which is a *different* mechanism —
// those rows are allowed to carry one by name, without being node registrations.
//
// Why this is the right shape. `Parameter.valid` rejects `Errno != nil` unless the field is a
// sysfs registration, an appProperty, one of the named exceptions, or a status that is not
// AVAILABLE. An errno only ever comes from `SafeReader.errnoResult` (SafeReader.kt:148), and
// that is only reached from the file-system read paths (`read` / `listNames` / `stat`). So
// "carries an errno" and "is a node read" are the same statement on the wire, and a legacy
// key that can carry one would be a node read hiding in a frozen table.
//
// Every case is paired with a no-errno control row that must be accepted. Without that
// control the test would pass vacuously for a misspelled key: an unknown key is rejected for
// being unknown, not for carrying an errno, and the two failures look identical.
func TestSysfsLegacySystemFieldsNeverCarryErrno(t *testing.T) {
	// The named exceptions at protocol.go:154, quoted rather than inferred: if that line
	// changes, this list must change with it.
	errnoNamed := map[string]bool{"selinux": true, "selinuxPolicy": true}
	if !oneOf("selinux", "selinux", "selinuxPolicy") {
		t.Fatal("oneOf is not behaving; this test's exception check would be meaningless")
	}

	keys := []string{}
	seen := map[string]bool{}
	for _, table := range []map[string][]string{parameterKeys, diagnosticKeys} {
		for _, key := range table["system"] {
			if seen[key] {
				continue
			}
			seen[key] = true
			keys = append(keys, key)
		}
	}
	if len(keys) < 20 {
		t.Fatalf("found only %d legacy system keys; the frozen tables should hold about 27, "+
			"so this test is probably looking at the wrong tables: %v", len(keys), keys)
	}
	sort.Strings(keys)

	for _, key := range keys {
		// The source has to be legal for the row itself, otherwise the control fails for the
		// wrong reason and the diagnostic blames a typo. A key that IS registered gets its
		// registered node; anything else gets a plain marker, because no other key constrains
		// its source.
		source := "fixture"
		if spec, ok := sysfsFields["system."+key]; ok {
			source = spec.path()
		}
		// The control: the same row without an errno is a legal report. This is what makes
		// the rejection below attributable to the errno alone.
		control := Parameter{Group: "system", Key: key, Label: "fixture", Source: source,
			Status: "RESTRICTED", Reason: "ACCESS_DENIED"}
		if !control.valid(4, latestFieldSet) {
			t.Errorf("system.%s: the no-errno control row was rejected, so this test cannot "+
				"say anything about errno on this key. Either the key is misspelled in the "+
				"legacy table or it needs a field set above %d", key, latestFieldSet)
			continue
		}

		row := sysfsFixtureRow("system", key, source)
		got := row.valid(4, latestFieldSet)
		if errnoNamed[key] {
			if !got {
				t.Errorf("system.%s is named at protocol.go:154 as allowed to carry an errno, "+
					"but the row was rejected. Either that whitelist entry was removed or this "+
					"test's exception list is out of date with it", key)
			}
			continue
		}
		if got {
			t.Errorf("system.%s is in a frozen legacy table yet a RESTRICTED+errno13 row is "+
				"accepted. An errno is only ever produced by a file-system read "+
				"(SafeReader.kt:148), so this key is really a node read — and a node read does "+
				"not belong in parameterKeys/diagnosticKeys:\n"+
				"  move it to versionedParameters in protocol.go with the field set that "+
				"introduced it, and register it in sysfsFields in "+
				"backend/cmd/sigmark/configuration_evidence.go. Leaving it here means the "+
				"node's path is unconstrained (any source string is accepted) and the field-set "+
				"boundary cannot be enforced.", key)
		}
	}
}
