package main

import (
	"strings"
	"testing"
	"time"
)

// ROM 产物哈希绑定的测试。
//
// 这里要钉住三件事：
//  1. 同一份产物报出两种 build 身份必须判成矛盾（这是这个功能唯一的判定）。
//  2. 「没报 buildId」不能和不报混为一谈，也不能被并进有值的那一类。
//  3. 多种产物各自一致是正常的——刷了很多版不是异常，判成冲突会让这个端点失去意义。

func artifactCapture(reportID, assetID, model, sha, buildID, incremental string, when time.Time) romArtifactCapture {
	return romArtifactCapture{
		ReportID: reportID, AssetID: assetID, Model: model,
		Sha256: sha, BuildID: buildID, Incremental: incremental, Release: "14", CapturedAt: when,
	}
}

const artifactSha = "a1b2c3d4e5f60718293a4b5c6d7e8f901a2b3c4d5e6f708192a3b4c5d6e7f809"

func TestRomArtifactSameShaSameBuildIsConsistent(t *testing.T) {
	at := time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)
	groups := romArtifactGroups([]romArtifactCapture{
		artifactCapture("r1", "asset-1", "SM-S911B", artifactSha, "UP1A.231005.007", "A", at),
		artifactCapture("r2", "asset-2", "SM-S911B", artifactSha, "UP1A.231005.007", "A", at.Add(time.Hour)),
	})
	if len(groups) != 1 {
		t.Fatalf("同一份产物应折成一组，实际 %d 组", len(groups))
	}
	group := groups[0]
	if group.Verdict != romArtifactVerdictConsistent {
		t.Fatalf("verdict=%s，应为 %s：%s", group.Verdict, romArtifactVerdictConsistent, group.VerdictText)
	}
	if group.Reports != 2 || group.Assets != 2 {
		t.Fatalf("计数不对：reports=%d assets=%d", group.Reports, group.Assets)
	}
	if len(group.Builds) != 1 || group.Builds[0].Reports != 2 {
		t.Fatalf("build 应折成一条：%+v", group.Builds)
	}
}

func TestRomArtifactSameShaDifferentBuildIsConflict(t *testing.T) {
	at := time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)
	groups := romArtifactGroups([]romArtifactCapture{
		artifactCapture("r1", "asset-1", "SM-S911B", artifactSha, "UP1A.231005.007", "A", at),
		artifactCapture("r2", "asset-2", "SM-S911B", artifactSha, "UP1A.231005.009", "B", at),
	})
	if groups[0].Verdict != romArtifactVerdictConflict {
		t.Fatalf("同一份产物两种 build 身份必须判 %s，实际 %s", romArtifactVerdictConflict, groups[0].Verdict)
	}
	if !strings.Contains(groups[0].VerdictText, "2 种") {
		t.Fatalf("说明里要点出有几种：%s", groups[0].VerdictText)
	}
}

func TestRomArtifactIncrementalAloneSplitsBuildIdentity(t *testing.T) {
	// 只改 incremental、buildId 不变：仍算两种身份。否则「产物没变而镜像变了」会被漏掉。
	at := time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)
	groups := romArtifactGroups([]romArtifactCapture{
		artifactCapture("r1", "asset-1", "M", artifactSha, "UP1A.231005.007", "A", at),
		artifactCapture("r2", "asset-1", "M", artifactSha, "UP1A.231005.007", "B", at),
	})
	if groups[0].Verdict != romArtifactVerdictConflict {
		t.Fatalf("incremental 不同也算两种 build 身份，实际 %s", groups[0].Verdict)
	}
}

// 2026-12-08 改判据：没声明 build 身份 ≠ 另一种身份，也 ≠ 一致。
//
// 旧实现把它算成第二种身份 → 判 build-conflict，文案指控「至少有一份不是在它声称的产物上
// 采集的」。那是**把没声明当成造假**。现在判 build-partial，并把「有几份没声明」写进说明。
func TestRomArtifactEmptyBuildIdIsNotAConflict(t *testing.T) {
	at := time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)
	groups := romArtifactGroups([]romArtifactCapture{
		artifactCapture("r1", "asset-1", "M", artifactSha, "UP1A.231005.007", "A", at),
		artifactCapture("r2", "asset-1", "M", artifactSha, "", "", at),
	})
	if groups[0].Verdict != romArtifactVerdictPartial {
		t.Fatalf("一份声明、一份没声明应判 %s，实际 %s：%s",
			romArtifactVerdictPartial, groups[0].Verdict, groups[0].VerdictText)
	}
	if !strings.Contains(groups[0].VerdictText, "没有声明") {
		t.Fatalf("说明里必须点出「没声明」这件事，而不是指控：%s", groups[0].VerdictText)
	}
}

// 全都没声明 build 身份：一条身份都没有，**不许输出「一致」**。
//
// 旧实现这里只有一条空身份 → len==1 → consistent +「产物与镜像是一致的」，
// 这是最糟的一种 B 类：一条 build 读数都没有，报告却给了正向结论。
func TestRomArtifactAllSilentBuildIdentityIsNotConsistent(t *testing.T) {
	at := time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)
	groups := romArtifactGroups([]romArtifactCapture{
		artifactCapture("r1", "asset-1", "M", artifactSha, "", "", at),
		artifactCapture("r2", "asset-1", "M", artifactSha, "", "", at),
	})
	if groups[0].Verdict == romArtifactVerdictConsistent {
		t.Fatalf("没有任何 build 身份时不许判「一致」：%s", groups[0].VerdictText)
	}
	if groups[0].Verdict != romArtifactVerdictBuildSilent {
		t.Fatalf("应判 %s，实际 %s", romArtifactVerdictBuildSilent, groups[0].Verdict)
	}
	if !strings.Contains(groups[0].VerdictText, "没比过") {
		t.Fatalf("说明里必须说清「没比过」：%s", groups[0].VerdictText)
	}
}

func TestRomArtifactMultipleArtifactsEachConsistent(t *testing.T) {
	at := time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)
	other := "b" + artifactSha[1:]
	groups := romArtifactGroups([]romArtifactCapture{
		artifactCapture("r1", "asset-1", "M", artifactSha, "UP1A.231005.007", "A", at),
		artifactCapture("r2", "asset-1", "M", other, "UP1A.231005.009", "B", at),
	})
	if len(groups) != 2 {
		t.Fatalf("两种产物应两组，实际 %d", len(groups))
	}
	for _, group := range groups {
		if group.Verdict != romArtifactVerdictConsistent {
			t.Fatalf("多版 ROM 各自一致是正常的，不该判矛盾：%s -> %s", group.Sha256[:8], group.Verdict)
		}
	}
}

func TestRomArtifactReportsWithoutShaAreIgnored(t *testing.T) {
	at := time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)
	groups := romArtifactGroups([]romArtifactCapture{
		artifactCapture("r1", "asset-1", "M", "", "UP1A.231005.007", "A", at),
		artifactCapture("r2", "asset-1", "M", "", "UP1A.231005.009", "B", at),
	})
	if len(groups) != 0 {
		t.Fatalf("没声明产物的报告不该造出空分组，实际 %d 组", len(groups))
	}
}

func TestRomArtifactGroupOrderingPutsBusiestFirst(t *testing.T) {
	at := time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)
	other := "c" + artifactSha[1:]
	groups := romArtifactGroups([]romArtifactCapture{
		artifactCapture("r1", "asset-1", "M", other, "B1", "A", at),
		artifactCapture("r2", "asset-2", "M", artifactSha, "B2", "A", at),
		artifactCapture("r3", "asset-2", "M", artifactSha, "B2", "A", at),
	})
	if len(groups) != 2 || groups[0].Sha256 != artifactSha {
		t.Fatalf("报告多的产物应排在前面：%+v", groups)
	}
	if groups[0].FirstSeen == "" || groups[0].LastSeen == "" {
		t.Fatal("时间区间应被填上")
	}
}

func TestRomArtifactPatternOnlyAcceptsLowercaseHex64(t *testing.T) {
	good := strings.Repeat("a", 64)
	if !romArtifactPattern.MatchString(good) {
		t.Fatal("64 位小写十六进制应被接受")
	}
	for _, bad := range []string{
		strings.Repeat("A", 64), // 大写：同一份产物会变成两种写法
		strings.Repeat("a", 63), // 太短
		strings.Repeat("a", 65), // 太长
		"sha256:" + good,        // 带前缀
		good[:63] + "z",         // 非十六进制字符
		"",                      // 空
	} {
		if romArtifactPattern.MatchString(bad) {
			t.Fatalf("不该接受的写法被接受了：%q", bad)
		}
	}
}

// 字段集 30 的那一行必须真的能过协议校验：白名单、字段集闸门、取值格式三关都要过。
// 这个测试就是 field set 27 那次事故的复刻版守卫——每一关单独看都对，缺一关整份报告就 400。
func TestRomArtifactFieldIsAcceptedAtFieldSet30(t *testing.T) {
	value := strings.Repeat("a", 64)
	row := Parameter{
		Group: "system", Key: "romArtifactSha256", Label: "ROM 产物 SHA-256",
		Value: &value, Status: "AVAILABLE", Source: "declared:build-pipeline",
	}
	if !row.valid(4, 30) {
		t.Fatal("字段集 30 的报告带着 romArtifactSha256 必须能通过校验")
	}
	// 字段集 29 的报告不该能带它：那是它在声称一个自己版本里不存在的字段。
	if row.valid(4, 29) {
		t.Fatal("字段集 29 的报告不该被允许携带 field set 30 才有的字段")
	}
	// 大小写混写必须被拒。
	upper := strings.Repeat("A", 64)
	bad := row
	bad.Value = &upper
	if bad.valid(4, 30) {
		t.Fatal("大写十六进制应被拒绝，否则同一份产物会有两种写法")
	}
	// UNAVAILABLE 时不许带值。
	missing := row
	missing.Status = "UNAVAILABLE"
	missing.Reason = "OPTIONAL_UNSET"
	missing.Value = nil
	if !missing.valid(4, 30) {
		t.Fatal("未声明时应允许 UNAVAILABLE + OPTIONAL_UNSET 且不带值")
	}
	missing.Value = &value
	if missing.valid(4, 30) {
		t.Fatal("UNAVAILABLE 却带值应被拒绝")
	}
}
