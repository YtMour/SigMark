package main

import "testing"

// 两个词表是唯一的定义处（2026-12-08 从 attestationConflict 抽出来）。
// 守卫直接钉词表：映射一改，这里就红——不依赖能不能造出带证书链的 fixture。
func TestBootVocabulariesAreTheSingleDefinition(t *testing.T) {
	property := []struct {
		in     string
		locked bool
		open   bool
		known  bool
	}{
		{"green", true, false, true},
		{"Green", true, false, true},
		{" orange ", false, true, true},
		{"yellow", false, true, true},
		{"red", false, false, true},
		{"", false, false, false},
		{"garbage", false, false, false},
	}
	for _, c := range property {
		locked, open, known := propertyBootVocabulary(c.in)
		if locked != c.locked || open != c.open || known != c.known {
			t.Errorf("propertyBootVocabulary(%q) = (%v,%v,%v)，想要 (%v,%v,%v)",
				c.in, locked, open, known, c.locked, c.open, c.known)
		}
	}
	certificate := []struct {
		in     string
		locked bool
		open   bool
		known  bool
	}{
		{"VERIFIED", true, false, true},
		{"Verified", true, false, true},
		{"UNVERIFIED", false, true, true},
		{"SelfSigned", false, true, true},
		{"SELF_SIGNED", false, true, true},
		{"Failed", false, true, true},
		{"", false, false, false},
		{"GARBAGE", false, false, false}, // 词表外 → known=false，由缺口说出来
	}
	for _, c := range certificate {
		locked, open, known := certificateBootVocabulary(c.in)
		if locked != c.locked || open != c.open || known != c.known {
			t.Errorf("certificateBootVocabulary(%q) = (%v,%v,%v)，想要 (%v,%v,%v)",
				c.in, locked, open, known, c.locked, c.open, c.known)
		}
	}
}
