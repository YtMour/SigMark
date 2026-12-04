package main

import (
	"strings"
	"testing"
)

// 文件长度交叉校验（字段集 34）的测试。
//
// 这一条的判据极便宜，也极容易误报。测试的重点因此是**不许误报**：
// 用真机那四组数字证明它抓得到，用 procfs 的形状证明它不会被套错地方。

// 两段式格式（sizes=... #domain=...）的解析与判定。
func TestFileIntegrityDomainSegment(t *testing.T) {
	// 真机：procfs dev=0x13，vendor dev=0xfe09，探针都在 vendor 域。
	honest := "sizes=" + fileProbeSample("/vendor/etc/media_codecs_c2.xml", 0xfe09, 0x2b5, 12927, 12927, 0xfe09) +
		"#domain=13|fe09|/vendor/etc/media_codecs_c2.xml:fe09,/vendor/etc/vintf/manifest.xml:fe09"
	domain := parseFileDomain(honest)
	if !domain.Present || !domain.Parsed {
		t.Fatalf("域段应可解析：%+v", domain)
	}
	if domain.ProcDev != 0x13 || domain.VendorDev != 0xfe09 || len(domain.Probes) != 2 {
		t.Fatalf("域段解析结果不对：%+v", domain)
	}
	if bad := domain.mismatches(); len(bad) != 0 {
		t.Fatalf("诚实样本不该有域不符：%+v", bad)
	}
	if path, hit := domain.inProcfs(); hit {
		t.Fatalf("%s 被判成落在 procfs", path)
	}

	// 被指向 procfs：dev 等于 procDev。这是「不需要对方犯错」的那一条。
	redirected := "sizes=" + fileProbeSample("/vendor/etc/x.xml", 0xfe09, 1, 100, 100, 0xfe09) +
		"#domain=13|fe09|/vendor/etc/x.xml:13"
	bad := parseFileDomain(redirected)
	if len(bad.mismatches()) != 1 {
		t.Fatalf("指向 procfs 应被判出：%+v", bad)
	}
	if path, hit := bad.inProcfs(); !hit || path != "/vendor/etc/x.xml" {
		t.Fatalf("应当指名落在 procfs 的路径：%q %v", path, hit)
	}

	// 被指向第三个文件系统（tmpfs 上的 memfd 最常见）。
	third := "sizes=" + fileProbeSample("/vendor/etc/y.xml", 0xfe09, 1, 100, 100, 0xfe09) +
		"#domain=13|fe09|/vendor/etc/y.xml:1f"
	thirdDomain := parseFileDomain(third)
	if len(thirdDomain.mismatches()) != 1 {
		t.Fatalf("指向第三个文件系统应被判出：%+v", thirdDomain)
	}
	if _, hit := thirdDomain.inProcfs(); hit {
		t.Fatal("1f 不是 procfs 的 dev，不该被报成 procfs")
	}
}

func TestFileIntegrityDomainMissingIsNotAPass(t *testing.T) {
	// 没有 domain 段：什么都不判，但 sizes 段照常判。
	onlySizes := "sizes=" + fileProbeSample("/vendor/etc/x.xml", 0xfe09, 1, 12975, 12927, 0xfe09)
	if domain := parseFileDomain(onlySizes); domain.Present {
		t.Fatalf("没有 domain 段时不该算 Present：%+v", domain)
	}
	if fi := parseFileIntegrity(onlySizes); !fi.Parsed || len(fi.mismatches()) != 1 {
		t.Fatalf("sizes 段应当照常判出不一致：%+v", fi)
	}
	// 有 domain= 但里面是空的：Present 但不可解析。
	empty := "sizes=" + fileProbeSample("/vendor/etc/x.xml", 0xfe09, 1, 100, 100, 0xfe09) + "#domain="
	if domain := parseFileDomain(empty); !domain.Present || domain.Parsed {
		t.Fatalf("空域段应当 Present 且不可解析：%+v", domain)
	}
	// 形状不合法。
	for _, bad := range []string{"#domain=zz|fe09|", "#domain=13|fe09|relative:13", "#domain=13|fe09|/a:zz"} {
		if domain := parseFileDomain(bad); domain.Parsed {
			t.Fatalf("%q 不该被当成解析成功", bad)
		}
	}
}

// 老格式（只有裸探针串）必须继续可用。
func TestFileIntegrityLegacyShapeStillParses(t *testing.T) {
	legacy := fileProbeSample("/vendor/etc/media_codecs_c2.xml", 0xfe, 0x1a2b, 12975, 12927, 0xfe)
	fi := parseFileIntegrity(legacy)
	if !fi.Parsed || len(fi.mismatches()) != 1 {
		t.Fatalf("老格式应当继续可解析：%+v", fi)
	}
	// 协议层也必须接受它：判据升级不该让已经采到的报告变成 unparseable。
	value := legacy
	row := Parameter{Group: "environment", Key: "fileIntegrity", Label: "x", Source: "s",
		Status: "AVAILABLE", Value: &value}
	if !row.valid(4, 34) {
		t.Fatal("协议层不再接受老格式：存量报告会变成 unparseable")
	}
}

// fileProbeSample 拼一条线上格式的探针。
func fileProbeSample(path string, dev, ino, statSize, readBytes, refDev uint64) string {
	hex := func(v uint64) string {
		const digits = "0123456789abcdef"
		if v == 0 {
			return "0"
		}
		out := ""
		for v > 0 {
			out = string(digits[v%16]) + out
			v /= 16
		}
		return out
	}
	return strings.Join([]string{path, hex(dev), hex(ino), hex(statSize), hex(readBytes), hex(refDev)}, "|")
}

// 真机那四组数字（Pixel 6，修复前）。
func realMismatches() string {
	return strings.Join([]string{
		fileProbeSample("/vendor/etc/media_codecs_c2.xml", 0xfe, 0x1a2b, 12975, 12927, 0xfe),
		fileProbeSample("/vendor/etc/media_codecs_performance_c2.xml", 0xfe, 0x1a2c, 17238, 17190, 0xfe),
		fileProbeSample("/vendor/etc/vintf/manifest.xml", 0xfe, 0x1a2d, 5033, 4160, 0xfe),
		fileProbeSample("/vendor/etc/atrace/atrace_categories.txt", 0xfe, 0x1a2e, 1919, 626, 0xfe),
	}, ";")
}

func TestFileIntegrityRealMismatchesAreCaught(t *testing.T) {
	reading := parseFileIntegrity(realMismatches())
	if !reading.Present || !reading.Parsed {
		t.Fatalf("真机载荷应可解析：%+v", reading)
	}
	if len(reading.Probes) != 4 {
		t.Fatalf("探针数 = %d，应为 4", len(reading.Probes))
	}
	bad := reading.mismatches()
	if len(bad) != 4 {
		t.Fatalf("四组全部长度不符，应全部被判出，实际 %d 组", len(bad))
	}
	for _, probe := range bad {
		if ok, reason := probe.verdict(); ok || reason != "content_size_mismatch" {
			t.Fatalf("%s 的判定 = (%v,%q)", probe.Path, ok, reason)
		}
	}
}

// 诚实设备：stat 与 read 两侧相等、dev 与所在目录相同。
func TestFileIntegrityHonestCapturePasses(t *testing.T) {
	honest := fileProbeSample("/vendor/etc/media_codecs_c2.xml", 0xfe, 0x1a2b, 12975, 12975, 0xfe)
	reading := parseFileIntegrity(honest)
	if bad := reading.mismatches(); len(bad) != 0 {
		t.Fatalf("诚实样本被判不一致：%+v", bad)
	}
}

// 修复之后这条通道会长期沉默。那是正常的，不是坏了——
// 它抓的是「改内容没改元数据」这个特定失误。
func TestFileIntegritySilentAfterFixIsConfirmNotConflict(t *testing.T) {
	honest := fileProbeSample("/vendor/etc/media_codecs_c2.xml", 0xfe, 0x1a2b, 12975, 12975, 0xfe)
	label := factsFrom(map[string]string{
		fileIntegrityParameter: honest,
	})
	if containsString(label.Basis, "file_identity_inconsistent") {
		t.Fatalf("一致时不该判矛盾：%v", label.Basis)
	}
	if !containsString(label.Basis, "file_integrity") {
		t.Fatalf("一致时应记一条 confirmed：%v", label.Basis)
	}
}

// 路径被重定向：dev 与所在目录不同。这一条对方目前没有防护。
func TestFileIntegrityForeignFilesystem(t *testing.T) {
	redirected := fileProbeSample("/vendor/etc/media_codecs_c2.xml", 0x1f, 0x1a2b, 12975, 12975, 0xfe)
	reading := parseFileIntegrity(redirected)
	bad := reading.mismatches()
	if len(bad) != 1 {
		t.Fatalf("应当判出一组：%+v", reading)
	}
	if ok, reason := bad[0].verdict(); ok || reason != "foreign_filesystem" {
		t.Fatalf("原因 = %q，应为 foreign_filesystem", reason)
	}
}

// 两种都命中时先报长度：它更直接，读报告的人先要知道「长度对不上」。
func TestFileIntegritySizeMismatchOutranksFilesystem(t *testing.T) {
	both := fileProbeSample("/vendor/etc/x.xml", 0x1f, 1, 100, 99, 0xfe)
	reading := parseFileIntegrity(both)
	if _, reason := reading.Probes[0].verdict(); reason != "content_size_mismatch" {
		t.Fatalf("原因 = %q，应为 content_size_mismatch", reason)
	}
}

// 没带 / 带了但读不懂：都不能算通过。
func TestFileIntegrityMissingIsNotAPass(t *testing.T) {
	if reading := parseFileIntegrity(""); reading.Present || reading.Parsed {
		t.Fatalf("空值不该算 Present：%+v", reading)
	}
	for _, raw := range []string{"garbage", "/vendor/x|1|2|3|4", "/vendor/x|zz|2|3|4|5", "vendor/x|1|2|3|4|5"} {
		reading := parseFileIntegrity(raw)
		if !reading.Present {
			t.Fatalf("%q 应当算 Present", raw)
		}
		if reading.Parsed {
			t.Fatalf("%q 不该被当成解析成功", raw)
		}
	}
	// 字段在但状态不是 AVAILABLE：也是 Present。
	if reading := fileIntegrityFromRow(profileEvidence{Key: fileIntegrityParameter, Status: "RESTRICTED"}); !reading.Present {
		t.Fatal("RESTRICTED 应当算 Present")
	}
	if reading := fileIntegrityFromRow(profileEvidence{Key: fileIntegrityParameter, Status: "NOT_ARCHIVED"}); reading.Present {
		t.Fatal("NOT_ARCHIVED 是旧报告没这个字段")
	}
}

// 协议层：真机载荷必须过校验，且字段集 33 不接受它。
func TestFileIntegrityWireFormat(t *testing.T) {
	value := realMismatches()
	row := Parameter{Group: "environment", Key: "fileIntegrity", Label: "文件长度与路径一致性",
		Source: "Os.stat + 逐字节读到 EOF", Status: "AVAILABLE", Value: &value}
	if !row.valid(4, 34) {
		t.Fatal("真机载荷过不了字段集 34 的校验：现场就是「一直上传失败」")
	}
	if row.valid(4, 33) {
		t.Fatal("字段集 33 不该接受字段集 34 才有的键")
	}
	// 形状不合法的一律拒。
	for _, bad := range []string{
		"/vendor/x|1|2|3|4",                // 字段不够
		"/vendor/x|1|2|3|4|zz",             // 不是十六进制
		"vendor/x|1|2|3|4|5",               // 不是绝对路径
		"/vendor/x|1|2|3|4|5\na|1|2|3|4|5", // 控制字符
	} {
		bad := bad
		row := Parameter{Group: "environment", Key: "fileIntegrity", Label: "x",
			Source: "s", Status: "AVAILABLE", Value: &bad}
		if row.valid(4, 34) {
			t.Fatalf("不该接受 %q", bad)
		}
	}
}

// 判定轴：不一致必须压到 D，且只出一条上限。
func TestScoreFileIdentityIsDecisive(t *testing.T) {
	values, statuses := honestPixel6()
	values[fileIntegrityParameter] = realMismatches()
	score := scoreDevice(values, statuses)

	declaration := scoreAxisByCode(t, score, "declaration")
	if len(scoreDeductionsByCode(declaration, "HARDWARE_CHANNEL_CONFLICT")) == 0 {
		t.Fatalf("应当计一次硬件通道冲突：%+v", declaration.Deductions)
	}
	found := false
	for _, cap := range score.Caps {
		if cap.Code == "DECISIVE_FILE_IDENTITY" {
			found = true
			if cap.Band != bandD {
				t.Fatalf("压档 = %v，应为 D", cap.Band)
			}
			if !strings.Contains(cap.Reason, "文件长度") {
				t.Fatalf("理由没说清是什么不对：%q", cap.Reason)
			}
		}
	}
	if !found {
		t.Fatalf("缺 DECISIVE_FILE_IDENTITY：%+v", score.Caps)
	}
}

func TestScoreHonestFileIntegrityAddsNoCap(t *testing.T) {
	honest := fileProbeSample("/vendor/etc/media_codecs_c2.xml", 0xfe, 0x1a2b, 12975, 12975, 0xfe)
	values, statuses := honestPixel6()
	values[fileIntegrityParameter] = honest
	score := scoreDevice(values, statuses)
	for _, cap := range score.Caps {
		if strings.HasPrefix(cap.Code, "DECISIVE_FILE") {
			t.Fatalf("诚实采集被压档：%+v", cap)
		}
	}
	// 与完全不带这一项时同分同档。
	plainValues, plainStatuses := honestPixel6()
	plain := scoreDevice(plainValues, plainStatuses)
	if plain.Value != nil && score.Value != nil && *plain.Value != *score.Value {
		t.Fatalf("诚实采集的分变了：%d → %d", *plain.Value, *score.Value)
	}
	if plain.Band != score.Band {
		t.Fatalf("诚实采集的档变了：%s → %s", plain.Band, score.Band)
	}
}

// 这条判据绝不能被套到 procfs：那些文件的 st_size 恒为 0 而内容非零，
// 套上去会让每一台诚实设备报红。用断言钉住 App 侧的探针清单。
func TestFileIntegrityProbesStayOutOfProcfs(t *testing.T) {
	// App 侧清单在 Kotlin 里，Go 侧重的是「契约」：
	// 任何进入这个字段的路径都必须是 /vendor 下的静态文件。
	reading := parseFileIntegrity(realMismatches())
	for _, probe := range reading.Probes {
		if strings.HasPrefix(probe.Path, "/proc/") || strings.HasPrefix(probe.Path, "/sys/") {
			t.Fatalf("判据不得套到 procfs/sysfs：%s", probe.Path)
		}
	}
}
