package main

import "testing"

// 真机载荷（五组探针 + 两段）实测超过 512 个字符，必须能过协议层。
//
// 这是 AGENTS.md 第 11 条那次事故的翻版：Go 侧放宽了上限，Android 的
// `lanFieldValue` 仍按统一 512 截断，报告在真机上变成形状不合法的东西，
// 而编译、本地测试、单测全都是绿的——直到真机上传被 400 拒掉。
//
// 那条规则说「投影层与协议层的上限必须对齐」，这里是它的 Go 侧守卫：
// 一旦 `fileIntegrityMaxLen` 被改小到装不下真机载荷，这条会红。
func TestFileIntegrityRealPayloadFitsTheCeiling(t *testing.T) {
	value := "sizes=" +
		fileProbeSample("/vendor/etc/media_codecs_c2.xml", 0xfe09, 0x2b5, 12927, 12927, 0xfe09) + ";" +
		fileProbeSample("/vendor/etc/media_codecs_performance_c2.xml", 0xfe09, 0x2b7, 17190, 17190, 0xfe09) + ";" +
		fileProbeSample("/vendor/etc/vintf/manifest.xml", 0xfe09, 0x380, 4160, 4160, 0xfe09) + ";" +
		fileProbeSample("/vendor/etc/atrace/atrace_categories.txt", 0xfe09, 0x1a0, 626, 626, 0xfe09) + ";" +
		fileProbeSample("/vendor/etc/selinux/vendor_hwservice_contexts", 0xfe09, 0x335, 2216, 2216, 0xfe09) +
		"#domain=13|fe09|" +
		"/vendor/etc/media_codecs_c2.xml:fe09,/vendor/etc/media_codecs_performance_c2.xml:fe09," +
		"/vendor/etc/vintf/manifest.xml:fe09,/vendor/etc/atrace/atrace_categories.txt:fe09," +
		"/vendor/etc/selinux/vendor_hwservice_contexts:fe09"
	if len(value) <= 512 {
		t.Fatalf("样本只有 %d 字符，测不到「超过 512」这件事", len(value))
	}
	row := Parameter{Group: "environment", Key: "fileIntegrity", Label: "文件长度与路径一致性",
		Source: "Os.stat + 逐字节读到 EOF", Status: "AVAILABLE", Value: &value}
	if !row.valid(4, 34) {
		t.Fatalf("真机载荷（%d 字符）过不了协议层：现场就是 invalid_report", len(value))
	}
	if len(value) > fileIntegrityMaxLen {
		t.Fatalf("fileIntegrityMaxLen=%d 小于真机载荷 %d 字符", fileIntegrityMaxLen, len(value))
	}
	// 两段都能从这条真载荷里读出来。
	if fi := parseFileIntegrity(value); !fi.Parsed || len(fi.Probes) != 5 {
		t.Fatalf("长度段解析失败：%+v", fi)
	}
	if domain := parseFileDomain(value); !domain.Parsed || len(domain.Probes) != 5 {
		t.Fatalf("域段解析失败：%+v", domain)
	}
	if bad := parseFileDomain(value).mismatches(); len(bad) != 0 {
		t.Fatalf("真机五组探针都在 vendor 域，不该有 mismatch：%+v", bad)
	}
}
