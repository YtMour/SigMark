package main

// 静默截断审计（资产漂移端点 `/api/admin/assets/{id}/drift`）：`LIMIT 200` 而没有 truncated。
//
// ## 截断的方向正好对着「稳定的假象」
//
// 查询是 `ORDER BY received_at DESC LIMIT 200`：撞上限时被砍掉的是**最早**的那些采集。
// 而「这台机器以前是另一套核集」只可能藏在最早的几份里——换句话说，截断恰好保留了
// 「一直没变」那一半证据，丢掉了「变过」那一半。输出是一句
//
//   全部 200 次可比较采集的实测核集与 SoC 声明都一致（…）
//
// 这句话在截断后**是假的**。它不只显示在漂移页：它会被复制进证据包的签名段
// （assetEvidence → VerdictText / Captures），也会被复盘复核接口拿去做「这把键下
// 是一台还是几台」的判据。所以修法不能只是加一个布尔字段，必须让那句话自己改口。

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"testing"
)

// driftScanCaptures 按「新 → 旧」顺序造采集（与查询的 received_at DESC 一致）。
func driftScanCaptures(count int) []driftCapture {
	out := make([]driftCapture, 0, count)
	for i := 0; i < count; i++ {
		out = append(out, driftCapture{
			ReportID:   fmt.Sprintf("r%04d", i),
			CapturedAt: int64(1_700_000_000_000 - i),
			Soc:        "gs101",
			CoreSet:    "0xd05+0xd0b+0xd44",
		})
	}
	return out
}

func TestDriftScanCapKeepsTheNewestAndSaysSo(t *testing.T) {
	captures := driftScanCaptures(driftScanLimit + 1)
	kept, truncated := driftScanCap(captures)
	if !truncated {
		t.Fatalf("%d 份没有被判成截断：第 %d 份会被静默丢掉", driftScanLimit+1, driftScanLimit+1)
	}
	if len(kept) != driftScanLimit {
		t.Fatalf("保留 %d 份，想要 %d", len(kept), driftScanLimit)
	}
	for i := 0; i < driftScanLimit; i++ {
		if kept[i].ReportID != captures[i].ReportID {
			t.Fatalf("第 %d 份被换掉了：%s ≠ %s（必须保留最新的那些）", i, kept[i].ReportID, captures[i].ReportID)
		}
	}
	dropped := captures[driftScanLimit].ReportID
	for _, capture := range kept {
		if capture.ReportID == dropped {
			t.Fatalf("最早的那份 %s 既被丢掉又出现在 kept 里", dropped)
		}
	}
}

// 反向：正好 N 条时不许报截断。标记变成噪音，读者就会忽略它。
func TestDriftScanCapIsSilentExactlyAtTheLimit(t *testing.T) {
	kept, truncated := driftScanCap(driftScanCaptures(driftScanLimit))
	if truncated {
		t.Fatal("正好撞满上限就报截断：这个标记会失去意义")
	}
	if len(kept) != driftScanLimit {
		t.Fatalf("保留 %d 份，想要 %d", len(kept), driftScanLimit)
	}
	if kept2, truncated2 := driftScanCap(driftScanCaptures(driftScanLimit - 1)); truncated2 || len(kept2) != driftScanLimit-1 {
		t.Fatalf("低于上限时既不该截断也不该补齐：%d %v", len(kept2), truncated2)
	}
}

// 这一条是主断言：截断后「全部 N 次都一致」这句话必须自己改口，
// 而不是让读者去注意一个容易忽略的布尔字段。
func TestTruncatedDriftVerdictStopsClaimingItSawEverything(t *testing.T) {
	report := driftBuild("asset-t", driftScanCaptures(driftScanLimit))
	if report.Verdict != driftStable {
		t.Fatalf("夹具应当是「稳定」，实得 %q", report.Verdict)
	}
	if !strings.Contains(report.VerdictText, "全部") {
		t.Fatalf("夹具没有命中要修的那句话：%q", report.VerdictText)
	}
	baselineNote := report.Note

	report.ScanLimit = driftScanLimit
	report = driftMarkTruncated(report)

	if !report.Truncated {
		t.Fatal("标记没有置位")
	}
	if report.Note == baselineNote || !strings.Contains(report.Note, strconv.Itoa(driftScanLimit)) {
		t.Fatalf("note 没有说清窗口：%q", report.Note)
	}
	for _, fragment := range []string{"只覆盖最近", strconv.Itoa(driftScanLimit), "窗口"} {
		if !strings.Contains(report.VerdictText, fragment) {
			t.Fatalf("verdictText 缺 %q：%q", fragment, report.VerdictText)
		}
	}

	// 反向：不截断的报告里不许出现这段说明，否则它就是一段恒在的废话，
	// 而「有这句话 = 截断了」这条读法立刻失效。
	plain := driftBuild("asset-p", driftScanCaptures(3))
	if strings.Contains(plain.Note, "只按接收时间读了最近") || strings.Contains(plain.VerdictText, "只覆盖最近") {
		t.Fatalf("未截断的报告里出现了截断说明：note=%q text=%q", plain.Note, plain.VerdictText)
	}
	if plain.Truncated || plain.ScanLimit != 0 {
		t.Fatalf("未截断的报告带了截断状态：%+v", plain)
	}
}

// 证据包的资产段是**被签名字节**的一部分。截断时 captures 这个数字只是窗口内的份数，
// 不带标记就会被第三方读成「这份资产一共这么多份采集」。
func TestSignedAssetSegmentCarriesTheTruncationFlag(t *testing.T) {
	drift := assetDriftReport{
		AssetID: "asset-signed", Verdict: driftStable, VerdictText: "一致。",
		Captures: make([]driftCapture, driftScanLimit), ScanLimit: driftScanLimit, Truncated: true,
	}
	signed := assetEvidence("asset-signed", drift)
	if !signed.CapturesTruncated {
		t.Fatal("签名段丢了截断标记：被签过的 captures 会被读成全集")
	}
	if signed.Captures != driftScanLimit {
		t.Fatalf("captures=%d，想要 %d（窗口内份数照旧给出）", signed.Captures, driftScanLimit)
	}

	// 反向：未截断时这个键根本不出现。签名是对 canonical JSON 算的，
	// 多一个恒在的键会改掉所有既有包的 digest——那是另一种「静默改口」。
	plain := assetEvidence("asset-plain", assetDriftReport{Captures: make([]driftCapture, 3)})
	raw, err := json.Marshal(plain)
	if err != nil {
		t.Fatalf("序列化失败：%v", err)
	}
	if strings.Contains(string(raw), "capturesTruncated") {
		t.Fatalf("未截断的包也带了这个键：%s", raw)
	}
}
