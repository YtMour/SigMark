package main

import (
	"context"
	"os"
	"strings"
	"testing"
)

// 基准表的数据路径测试：**只有这一条能抓到「查了不存在的列」这类错误**。
//
// ## 为什么必须单测这条
//
// `loadBaselineVerdicts` 的第一版写了 `select r.score_band, r.score_value`。
// 那两列在 `reports` 表里**根本不存在**——判定是每次实时算的，不落库。
//
// 这个错误的三个特征让它极难被发现：
//  1. **编译能过**（SQL 是字符串）；
//  2. **纯函数单测全绿**（测的是 baselineAccuracy，不碰数据库）；
//  3. **空库上端点也正常**（没有 asset_id 时提前 return，SQL 根本没执行）。
//
// 也就是说不接真库、不塞数据，这条缺陷会一路活到生产，然后在有人真的
// 录入第一台诚实设备时返回 503。
func TestBaselineAccuracyReadsRealSchema(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("SIGMARK_TEST_DATABASE_URL"))
	if dsn == "" {
		t.Skip("没有 SIGMARK_TEST_DATABASE_URL，跳过数据库部分")
	}
	ctx := context.Background()
	s, cleanup, err := newTestServer(ctx, t, dsn)
	if err != nil {
		t.Skipf("测试库不可用：%v", err)
	}
	defer cleanup()

	// 造一个资产 + 一份报告。报告的 body 要能过 buildDeviceScoreForFieldSet，
	// 所以直接用测试里已有的最小参数集。
	var assetID string
	if err := s.db.QueryRow(ctx,
		`insert into device_assets (label) values ('baseline-fixture') returning id::text`).
		Scan(&assetID); err != nil {
		t.Fatalf("建设备资产：%v", err)
	}

	parameters := []Parameter{
		{Group: "system", Key: "model", Label: "型号", Status: "AVAILABLE", Value: strPtr("Pixel 6")},
		{Group: "system", Key: "device", Label: "设备", Status: "AVAILABLE", Value: strPtr("oriole")},
		{Group: "system", Key: "socModel", Label: "SoC", Status: "AVAILABLE", Value: strPtr("gs101")},
		{Group: "system", Key: "socManufacturer", Label: "SoC 厂商", Status: "AVAILABLE", Value: strPtr("Google")},
		{Group: "cpu", Key: "cpuParts", Label: "核 part", Status: "AVAILABLE", Value: strPtr("0xd05;0xd0b;0xd44")},
	}
	doc := Report{
		RequestID:       "11111111-1111-4111-8111-111111111111",
		Parameters:      parameters,
		FieldSetVersion: 34,
	}
	if _, err := s.db.Exec(ctx,
		`insert into reports (id, request_id, body, asset_id, batch)
		 values (gen_random_uuid(), $1, $2, $3, 'baseline-test')`,
		doc.RequestID, doc, assetID); err != nil {
		t.Fatalf("插报告：%v", err)
	}

	if _, err := s.db.Exec(ctx,
		`insert into baseline_devices (asset_id, device_model, soc, rom_kind, expected_band)
		 values ($1, 'Pixel 6', 'gs101', 'stock', 'A')`, assetID); err != nil {
		t.Fatalf("插基准设备：%v", err)
	}

	devices, err := s.loadBaselineDevices(ctx)
	if err != nil {
		t.Fatalf("读基准表：%v", err)
	}
	if len(devices) != 1 || devices[0].AssetID != assetID {
		t.Fatalf("基准设备读取不对：%+v", devices)
	}

	// 这一行就是抓「查不存在的列」的地方。
	verdicts, err := s.loadBaselineVerdicts(ctx, []string{assetID})
	if err != nil {
		t.Fatalf("读基准判定（SQL 有问题会在这里暴露）：%v", err)
	}
	verdict, ok := verdicts[assetID]
	if !ok {
		t.Fatal("这份报告没有被关联到基准设备上")
	}
	if verdict.Band == "" {
		t.Fatal("判定 band 是空的：报告被读到了但没被判分")
	}

	report := baselineAccuracy(devices, verdicts)
	if report.N != 1 {
		t.Fatalf("N=%d，应为 1", report.N)
	}
	// 诚实设备被判成 C/D 才是误报；这份 fixture 的期望是诚实，
	// 所以如果它是 C/D，我们需要知道——但不能断言它一定是 A/B，
	// 那要看 scoreGate 对这份最小参数集怎么判。
	t.Logf("fixture 判定 band=%s value=%v 误报=%v",
		verdict.Band, verdict.Value, report.FalsePositives > 0)
}

// 空库时 SQL 不该执行，也不该报错。
//
// 这条与上一条互补：上一条保证「有数据时 SQL 对」，这一条保证
// 「没数据时不因为 SQL 而 503」——两条一起才能覆盖首尾。
func TestBaselineAccuracyEmptyIsClean(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("SIGMARK_TEST_DATABASE_URL"))
	if dsn == "" {
		t.Skip("没有 SIGMARK_TEST_DATABASE_URL，跳过数据库部分")
	}
	ctx := context.Background()
	s, cleanup, err := newTestServer(ctx, t, dsn)
	if err != nil {
		t.Skipf("测试库不可用：%v", err)
	}
	defer cleanup()

	devices, err := s.loadBaselineDevices(ctx)
	if err != nil {
		t.Fatalf("空库读基准表不该出错：%v", err)
	}
	if len(devices) != 0 {
		t.Fatalf("新 schema 里不该有基准设备，读到 %d 条", len(devices))
	}
	verdicts, err := s.loadBaselineVerdicts(ctx, nil)
	if err != nil {
		t.Fatalf("空 assetID 列表不该出错：%v", err)
	}
	if len(verdicts) != 0 {
		t.Fatalf("空输入应返回空 map，得到 %d 条", len(verdicts))
	}
}
