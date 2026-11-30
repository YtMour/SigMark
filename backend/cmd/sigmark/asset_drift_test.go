package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// 资产漂移检测的测试。五个 verdict 的边界，以及三条「不能把缺口当证据」的规则。
//
// 最重要的一条断言在 TestDriftSocConflictIsNotHardwareChange：核集一致、声明过多个 SoC
// 时结论必须是 soc-conflict 而**不是** changed——「同一台机器换了 6 台硬件」是个错误结论，
// 真话是「硬件没动、说法在变」。

func driftCaptureFor(id string, at int64, soc, cores string) driftCapture {
	return driftCapture{ReportID: id, CapturedAt: at, Soc: soc, CoreSet: cores}
}

func TestDriftVerdictClasses(t *testing.T) {
	t.Run("一次都没有核集", func(t *testing.T) {
		report := driftBuild("asset", []driftCapture{
			{ReportID: "a", CapturedAt: 1000, Soc: "gs101"},
			{ReportID: "b", CapturedAt: 2000},
		})
		if report.Verdict != driftUnknown {
			t.Fatalf("verdict=%q，想要 %q", report.Verdict, driftUnknown)
		}
		// 「一份都读不到」不能写成「稳定」：那是给对手发了一张安全证书。
		if !strings.Contains(report.VerdictText, "无意义") {
			t.Fatalf("没有核集时必须说清「稳定」无意义：%s", report.VerdictText)
		}
	})

	t.Run("只有一次", func(t *testing.T) {
		report := driftBuild("asset", []driftCapture{
			driftCaptureFor("a", 1000, "gs101", "0xd05+0xd0b+0xd44"),
			{ReportID: "b", CapturedAt: 2000},
		})
		if report.Verdict != driftSingle {
			t.Fatalf("verdict=%q，想要 %q", report.Verdict, driftSingle)
		}
		if !strings.Contains(report.VerdictText, "既不能证明稳定") {
			t.Fatalf("单次采集要把两件事都说清：%s", report.VerdictText)
		}
	})

	t.Run("多次一致", func(t *testing.T) {
		report := driftBuild("asset", []driftCapture{
			driftCaptureFor("a", 1000, "gs101", "0xd05+0xd0b+0xd44"),
			driftCaptureFor("b", 2000, "gs101", "0xd0b,0xd05,0xd44"),
		})
		if report.Verdict != driftStable {
			t.Fatalf("verdict=%q，想要 %q（核集顺序不同不算变化）", report.Verdict, driftStable)
		}
		if len(report.Transitions) != 0 {
			t.Fatalf("不该有迁移：%+v", report.Transitions)
		}
		// 稳定只说明硬件与声明没变，不能说成「每次都如实报告」。
		if !strings.Contains(report.VerdictText, "不说明每次采集都如实报告") {
			t.Fatalf("稳定结论必须带边界：%s", report.VerdictText)
		}
	})

	t.Run("核集真的变了", func(t *testing.T) {
		report := driftBuild("asset", []driftCapture{
			driftCaptureFor("a", 1000, "sdm845", "0x51:0x802×4 / 0x51:0x803×4"),
			driftCaptureFor("b", 2000, "gs101", "0xd05+0xd0b+0xd44"),
		})
		if report.Verdict != driftChanged {
			t.Fatalf("verdict=%q，想要 %q", report.Verdict, driftChanged)
		}
		if len(report.Transitions) != 1 {
			t.Fatalf("该有 1 次迁移，实得 %d", len(report.Transitions))
		}
		transition := report.Transitions[0]
		if transition.FromReport != "a" || transition.ToReport != "b" ||
			!strings.Contains(transition.From, "0x802") || !strings.Contains(transition.To, "0xd05") {
			t.Fatalf("迁移方向或端点错了：%+v", transition)
		}
		// 结论必须给出两种解释，而不是直接定罪。
		// 三种解释都要写出来，其中「installation key 被复用」是线上真实见过的成因。
		for _, fragment := range []string{"换过主板", "伪造", "installation key"} {
			if !strings.Contains(report.VerdictText, fragment) {
				t.Fatalf("结论缺 %q：%s", fragment, report.VerdictText)
			}
		}
	})
}

// 这条是这份文件的存在理由：线上那 41 份伪装报告就是这种形状——
// 核集一致、SoC 声明换了六次。结论必须是 soc-conflict，而不是「换了 6 台硬件」。
func TestDriftSocConflictIsNotHardwareChange(t *testing.T) {
	report := driftBuild("asset", []driftCapture{
		driftCaptureFor("a", 1000, "gs101", "0xd05+0xd0b+0xd44"),
		driftCaptureFor("b", 2000, "sm8550", "0xd05+0xd0b+0xd44"),
		driftCaptureFor("c", 3000, "sm8450", "0xd05+0xd0b+0xd44"),
		driftCaptureFor("d", 4000, "", "0xd05+0xd0b+0xd44"),
	})
	if report.Verdict != driftSocConflict {
		t.Fatalf("verdict=%q，想要 %q（核集没变，只有声明在变）", report.Verdict, driftSocConflict)
	}
	if len(report.Transitions) != 0 {
		t.Fatalf("核集没变就不该产生硬件迁移：%+v", report.Transitions)
	}
	if len(report.DeclaredSocs) != 3 {
		t.Fatalf("声明过的 SoC 去重后应为 3 个，实得 %v", report.DeclaredSocs)
	}
	if report.SocMissing != 1 {
		t.Fatalf("没声明 SoC 的那份应计入 socMissing=1，实得 %d", report.SocMissing)
	}
	if !strings.Contains(report.VerdictText, "硬件没动、说法在变") {
		t.Fatalf("结论必须点明是说法在变：%s", report.VerdictText)
	}
	if !strings.Contains(report.VerdictText, "不是「换过硬件」") {
		t.Fatalf("必须排除「换过硬件」这个误读：%s", report.VerdictText)
	}
	// 空声明的采集也必须留在时间线上。
	if len(report.Captures) != 4 {
		t.Fatalf("时间线应保留全部 4 份采集，实得 %d", len(report.Captures))
	}
}

// 读不到核集的那一份不能算一次迁移：把采集缺口写成「变了」，是老实的反面。
func TestDriftSkipsUnreadableCapture(t *testing.T) {
	report := driftBuild("asset", []driftCapture{
		driftCaptureFor("a", 1000, "gs101", "0xd05+0xd0b+0xd44"),
		{ReportID: "gap", CapturedAt: 1500, Soc: "gs101"},
		driftCaptureFor("b", 2000, "gs101", "0xd05+0xd0b+0xd44"),
	})
	if report.Verdict != driftStable {
		t.Fatalf("中途一次读不到不该造成迁移，verdict=%q", report.Verdict)
	}
	found := false
	for _, capture := range report.Captures {
		if capture.ReportID == "gap" {
			found = true
			if capture.Fingerprint != "" {
				t.Fatalf("读不到核集的那份不该有 fingerprint：%q", capture.Fingerprint)
			}
		}
	}
	if !found {
		t.Fatal("读不到核集的采集被从时间线上删掉了")
	}
}

func TestDriftSortsByCaptureTimeNotInsertOrder(t *testing.T) {
	report := driftBuild("asset", []driftCapture{
		driftCaptureFor("new", 2000, "gs101", "0xd05"),
		driftCaptureFor("old", 1000, "sdm845", "0x802"),
	})
	if report.Captures[0].ReportID != "old" || report.Captures[1].ReportID != "new" {
		t.Fatalf("时间线必须按采样时间：%s, %s", report.Captures[0].ReportID, report.Captures[1].ReportID)
	}
	if len(report.Transitions) != 1 || report.Transitions[0].FromReport != "old" {
		t.Fatalf("迁移方向必须按时间：%+v", report.Transitions)
	}
}

// 同一时间戳的两份采集要有确定次序，否则同一个资产刷新两次给出两种结论。
func TestDriftTieBreaksOnReportID(t *testing.T) {
	first := driftBuild("asset", []driftCapture{
		driftCaptureFor("b", 1000, "gs101", "0xd05"),
		driftCaptureFor("a", 1000, "sdm845", "0x802"),
	})
	second := driftBuild("asset", []driftCapture{
		driftCaptureFor("a", 1000, "sdm845", "0x802"),
		driftCaptureFor("b", 1000, "gs101", "0xd05"),
	})
	if len(first.Transitions) != 1 || len(second.Transitions) != 1 {
		t.Fatalf("时间戳并列时仍应稳定地产生一次迁移：%d / %d", len(first.Transitions), len(second.Transitions))
	}
	if first.Transitions[0].From != second.Transitions[0].From {
		t.Fatalf("并列时结果必须与输入顺序无关：%q vs %q",
			first.Transitions[0].From, second.Transitions[0].From)
	}
}

func TestDriftFingerprintNormalizes(t *testing.T) {
	cases := []struct{ cores, want string }{
		{"0xd05+0xd0b+0xd44", "0xd05+0xd0b+0xd44"},
		{"0xd0b,0xd05,0xd44", "0xd05+0xd0b+0xd44"},
		{" 0xd44 0xd05 0xd0b ", "0xd05+0xd0b+0xd44"},
		{"0x51:0x802×4 / 0x51:0x803×4", "0x802+0x803"},
		{"", ""},
		// 声明侧不进指纹：同一套核集换了 SoC 声明，指纹必须不变。
		{"0xd05", "0xd05"},
	}
	for _, tc := range cases {
		if got := driftFingerprint(tc.cores); got != tc.want {
			t.Fatalf("driftFingerprint(%q)=%q，想要 %q", tc.cores, got, tc.want)
		}
	}
	if driftFingerprint("0xd05") == "" {
		t.Fatal("只有核集时指纹不能为空：那会把每次采集都算成「读不到」")
	}
}

func TestAssetDriftRejectsBadID(t *testing.T) {
	router := (server{token: "test-token"}).routes()
	for _, path := range []string{
		"/api/admin/assets/not-a-uuid/drift",
		"/api/admin/assets/1234/drift",
	} {
		req := httptest.NewRequest("GET", path, nil)
		req.Header.Set("Authorization", "Bearer test-token")
		req.Header.Set("X-SigMark-Admin", "1")
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, req)
		if recorder.Code != 400 {
			t.Fatalf("%s：状态码 %d，想要 400", path, recorder.Code)
		}
	}
	// 没有令牌时先被鉴权挡住，不能被参数校验「顺便」放行。
	req := httptest.NewRequest("GET", "/api/admin/assets/3f2a1b4c-5d6e-4f70-8123-9abcdef01234/drift", nil)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, req)
	if recorder.Code != http.StatusUnauthorized {
		t.Fatalf("无令牌状态码 %d，想要 401", recorder.Code)
	}
}
