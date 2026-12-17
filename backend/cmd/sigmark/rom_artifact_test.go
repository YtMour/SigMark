package main

import (
	"testing"
	"time"
)

// G6 钉桩：产物聚合与判定的五种形状（2026-12-17 泄漏擦洗后的残余轮）。
//
// rom_artifact.go 的判定只有两条轴：这份产物下出现过几种**声明过**的 build 身份、
// 另有几份没声明。2026-12-08 那次修正把「没声明」从「另一种身份」里拆出来，
// 这份测试就是拆完之后的口径锁：build-silent / build-partial / build-conflict /
// consistent 四种 verdict 各钉一份，外加 unbound（没有产物可折）与聚合排序。

func capReport(id, sha, buildID, incremental string) romArtifactCapture {
	return romArtifactCapture{
		ReportID: id, AssetID: id + "-asset", Model: "NE2213",
		Sha256: sha, BuildID: buildID, Incremental: incremental,
		CapturedAt: time.Unix(1796200012, 0),
	}
}

func verdictOfBuilds(t *testing.T, builds ...romArtifactBuild) string {
	t.Helper()
	v, text := romArtifactVerdictOf(builds)
	if text == "" {
		t.Fatalf("verdict %q 没有判词", v)
	}
	return v
}

func TestRomArtifactVerdictShapes(t *testing.T) {
	const sha = "889829d62356e895032069d83675ee5d2cc9a33e62c576a8a45ad693a1ee20b9"

	// 一份产物、一种声明过的身份、没人沉默 → consistent。
	if v := verdictOfBuilds(t,
		romArtifactBuild{BuildID: "UKQ1.230924.001", Incremental: "NE2213_14.0.0.900(EX01)", Reports: 2},
	); v != romArtifactVerdictConsistent {
		t.Fatalf("single declared build: got %q", v)
	}

	// 一份产物、身份一致、另有沉默报告 → partial：沉默不算一致也不算矛盾。
	if v := verdictOfBuilds(t,
		romArtifactBuild{BuildID: "UKQ1.230924.001", Reports: 1},
		romArtifactBuild{Reports: 3},
	); v != romArtifactVerdictPartial {
		t.Fatalf("declared + silent: got %q", v)
	}

	// 一份产物、全部沉默 → build-silent：没比过，不是「一致」。
	if v := verdictOfBuilds(t,
		romArtifactBuild{Reports: 2},
	); v != romArtifactVerdictBuildSilent {
		t.Fatalf("all silent: got %q", v)
	}

	// 一份产物、两种声明过的身份 → conflict：字节相同不该报出两种 buildId。
	if v := verdictOfBuilds(t,
		romArtifactBuild{BuildID: "UKQ1.230924.001", Reports: 1},
		romArtifactBuild{BuildID: "UKQ1.230924.002", Reports: 1},
	); v != romArtifactVerdictConflict {
		t.Fatalf("two declared builds: got %q", v)
	}

	// incremental 单独不同也是身份不同：产物没变而镜像变了要看得见。
	if v := verdictOfBuilds(t,
		romArtifactBuild{BuildID: "UKQ1.230924.001", Incremental: "A", Reports: 1},
		romArtifactBuild{BuildID: "UKQ1.230924.001", Incremental: "B", Reports: 1},
	); v != romArtifactVerdictConflict {
		t.Fatalf("incremental split: got %q", v)
	}

	// 空产物组 → unbound。
	if v := verdictOfBuilds(t); v != romArtifactVerdictUnbound {
		t.Fatalf("empty builds: got %q", v)
	}
	_ = sha
}

func TestRomArtifactGroupsAggregatesAndSorts(t *testing.T) {
	const (
		shaA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		shaB = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	)
	captures := []romArtifactCapture{
		capReport("r1", shaA, "UKQ1.230924.001", "EX01"),
		capReport("r2", shaA, "UKQ1.230924.001", "EX01"),
		capReport("r3", shaA, "", ""),
		capReport("r4", shaB, "UKQ1.230924.002", "EX02"),
		// 没声明产物的报告不参与分组，但进 unbound 计数（端点层的事）。
		capReport("r5", "", "UKQ1.230924.003", "EX03"),
	}
	groups := romArtifactGroups(captures)
	if len(groups) != 2 {
		t.Fatalf("groups: got %d want 2", len(groups))
	}
	// 报告多的产物在前。
	if groups[0].Sha256 != shaA || groups[0].Reports != 3 {
		t.Fatalf("first group: %s/%d", groups[0].Sha256[:8], groups[0].Reports)
	}
	if groups[0].Verdict != romArtifactVerdictPartial {
		t.Fatalf("shaA verdict: got %q", groups[0].Verdict)
	}
	if groups[1].Verdict != romArtifactVerdictConsistent {
		t.Fatalf("shaB verdict: got %q", groups[1].Verdict)
	}
	// 资产去重：三份报告三个资产键。
	if groups[0].Assets != 3 {
		t.Fatalf("assets: got %d want 3", groups[0].Assets)
	}
}