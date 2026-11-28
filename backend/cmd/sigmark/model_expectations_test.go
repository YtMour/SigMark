package main

import (
	"context"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// 机型参考指纹接口的验收分两层：
//   1. 纯函数（条件解析、占位符构造、usableReason 判定）用表驱动测试，不需要数据库；
//   2. SQL 路径用 SIGMARK_TEST_DATABASE_URL 连 PostgreSQL，在临时表上跑
//      **处理器实际使用的**语句（modelExpectationsQuery / modelExpectationCountQuery），
//      而不是照着它抄一份。抄出来的副本只能证明副本。

func TestParseModelExpectationFilter(t *testing.T) {
	cases := []struct {
		name      string
		q, soc    string
		want      modelExpectationFilter
		wantValid bool
		why       string
	}{
		{"空参数", "", "", modelExpectationFilter{}, true, "无参数等于「不过滤」，不是「匹配空值」"},
		{"去空白", "  MI 8  ", " gs101 ", modelExpectationFilter{Q: "MI 8", Soc: "gs101"}, true,
			"用户复制粘贴常带空格；空格若进 SQL，包含匹配会变成精确匹配"},
		{"q 上限内", strings.Repeat("机", modelExpectationQueryChars), "", modelExpectationFilter{Q: strings.Repeat("机", modelExpectationQueryChars)}, true,
			"80 个字符是报告搜索一直用的上限"},
		{"q 超长", strings.Repeat("机", modelExpectationQueryChars+1), "", modelExpectationFilter{}, false,
			"超长查询必须 400，而不是拿去扫全表"},
		{"q 含控制字符", "MI\x00 8", "", modelExpectationFilter{}, false, "控制字符会污染日志与界面"},
		{"soc 上限内", "", "mt6833", modelExpectationFilter{Soc: "mt6833"}, true, "正常 SoC id"},
		{"soc 超长", "", strings.Repeat("s", modelExpectationSocChars+1), modelExpectationFilter{}, false,
			"SoC id 是登记表键，超长只可能是拼错或攻击"},
		{"soc 含控制字符", "", "gs\n101", modelExpectationFilter{}, false, "同 q"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, ok := parseModelExpectationFilter(c.q, c.soc)
			if ok != c.wantValid {
				t.Fatalf("valid = %v, want %v（%s）", ok, c.wantValid, c.why)
			}
			if ok && got != c.want {
				t.Fatalf("filter = %+v, want %+v（%s）", got, c.want, c.why)
			}
		})
	}
}

func TestModelExpectationPredicateBindsArgumentsInOrder(t *testing.T) {
	cases := []struct {
		name     string
		filter   modelExpectationFilter
		wantSQL  string
		wantArgs []any
		why      string
	}{
		{"无过滤", modelExpectationFilter{}, "true", []any{},
			"空条件必须是恒真，不能拼出 WHERE  AND 这种语法错误"},
		{"只按 SoC", modelExpectationFilter{Soc: "gs101"}, "e.soc_key=$1", []any{"gs101"},
			"SoC 是精确过滤：gs101 不该匹配 gs101x"},
		{"只按机型", modelExpectationFilter{Q: "MI 8"},
			"(strpos(lower(e.model),$1)>0 OR strpos(lower(e.device),$1)>0)", []any{"mi 8"},
			"q 在 Go 侧先转小写，SQL 才能对两种大小写共用同一个参数"},
		{"两者都有", modelExpectationFilter{Q: "Pixel", Soc: "gs101"},
			"e.soc_key=$1 AND (strpos(lower(e.model),$2)>0 OR strpos(lower(e.device),$2)>0)",
			[]any{"gs101", "pixel"},
			"参数顺序必须与占位符一致；错位时空结果看起来和「没有这个机型」一模一样"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			sql, args := modelExpectationPredicate(c.filter)
			if sql != c.wantSQL {
				t.Fatalf("SQL = %q, want %q（%s）", sql, c.wantSQL, c.why)
			}
			if !reflect.DeepEqual(args, c.wantArgs) {
				t.Fatalf("args = %#v, want %#v（%s）", args, c.wantArgs, c.why)
			}
		})
	}
}

func TestModelExpectationQueriesKeepLimitOutOfTheFilter(t *testing.T) {
	// 有过滤时 LIMIT 的占位符必须接在过滤参数之后；否则 limit 会被当成 q 去匹配，
	// 返回空列表而没有任何错误。
	sql, args := modelExpectationsQuery(modelExpectationFilter{Q: "pixel"}, 1)
	if !strings.HasSuffix(sql, "LIMIT $2") {
		t.Fatalf("list SQL 结尾 = %q, want LIMIT $2", sql[len(sql)-16:])
	}
	if len(args) != 2 || args[0] != "pixel" || args[1] != 1 {
		t.Fatalf("list args = %#v, want [pixel 1]", args)
	}
	// 计数语句绝不能带 LIMIT：total 是「过滤后的条数」，不是「这一页的条数」。
	countSQL, countArgs := modelExpectationCountQuery(modelExpectationFilter{Q: "pixel"})
	if strings.Contains(countSQL, "LIMIT") {
		t.Fatalf("count SQL 带了 LIMIT：%q", countSQL)
	}
	if len(countArgs) != 1 || countArgs[0] != "pixel" {
		t.Fatalf("count args = %#v, want [pixel]", countArgs)
	}
}

func TestExpectationUsability(t *testing.T) {
	cases := []struct {
		name       string
		samples    int
		capacities string
		conflicts  []string
		wantUsable bool
		wantParts  []string
		why        string
	}{
		{"两次采样读数一致", 2, "160/498/1024", nil, true,
			[]string{usableReasonAgreeing}, "一致且重复采样是唯一可以直接当基准的形态"},
		{"单次采样", 1, "325/828/1024", nil, true,
			[]string{usableReasonSingle}, "一台真机量一次就够立它自己的期望值，但不能外推到同型号"},
		{"单次且容量不可读", 1, "  ", nil, true,
			[]string{usableReasonSingle, usableReasonCapacityMissing},
			"读不到不是没采：内核没暴露通道，必须和「还没采」区分开"},
		{"有冲突", 3, "160/498/1024", []string{"cpu_capacity"}, false,
			[]string{"同一型号的两次读数互相矛盾（cpu_capacity），不取平均"},
			"冲突不下结论：两次矛盾读数取平均等于把矛盾抹平"},
		{"冲突且容量不可读", 2, "", []string{"cpu_capacity", "cma_total"}, false,
			[]string{"（cpu_capacity、cma_total）", usableReasonCapacityMissing},
			"两个理由同时成立时要都写出来，读者才知道既矛盾又缺通道"},
		{"两次采样但容量不可读", 2, "", nil, true,
			[]string{usableReasonAgreeing, usableReasonCapacityMissing},
			"重复采样只解决稳定性，解决不了内核不给字段"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			usable, reason := expectationUsability(c.samples, c.capacities, c.conflicts)
			if usable != c.wantUsable {
				t.Fatalf("usable = %v, want %v（%s）", usable, c.wantUsable, c.why)
			}
			for _, part := range c.wantParts {
				if !strings.Contains(reason, part) {
					t.Fatalf("reason = %q, want 包含 %q（%s）", reason, part, c.why)
				}
			}
			// 有冲突时绝不能出现「一致」字样：那会把无结论说成结论。
			if len(c.conflicts) > 0 && strings.Contains(reason, "一致") {
				t.Fatalf("冲突行理由里出现了「一致」：%q", reason)
			}
		})
	}
}

// 线上表单是 9 条期望值、8 个簇；这里用其中 4 条覆盖三种 usable 形态与三个簇的计数。
// 全部通过临时表构造，测试不读也不写真实报告库——与 report_audit_test.go 同一纪律。
func TestModelExpectationsPostgres(t *testing.T) {
	dsn := os.Getenv("SIGMARK_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set SIGMARK_TEST_DATABASE_URL for PostgreSQL integration")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(context.Background())

	if _, err := conn.Exec(ctx, `CREATE TEMP TABLE device_clusters (
		id uuid PRIMARY KEY, cluster_key text NOT NULL, soc_label text NOT NULL,
		real_reports int NOT NULL, forge_reports int NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, `CREATE TEMP TABLE device_expectations (
		cluster_id uuid NOT NULL, model_key text NOT NULL, model text NOT NULL,
		device text NOT NULL DEFAULT '', soc_key text NOT NULL, core_set text NOT NULL,
		gpu_family text NOT NULL, capacities text NOT NULL DEFAULT '', cma_mib int NOT NULL,
		samples int NOT NULL, conflicts text[] NOT NULL DEFAULT '{}',
		measured_at timestamptz NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	const gs101 = "00000000-0000-4000-8000-000000000101"
	const sdm845 = "00000000-0000-4000-8000-000000000102"
	const mt6833 = "00000000-0000-4000-8000-000000000103"
	if _, err := conn.Exec(ctx, `INSERT INTO device_clusters (id,cluster_key,soc_label,real_reports,forge_reports) VALUES
		($1,'gs101|0xd05+0xd0b+0xd44','Tensor G1',3,39),
		($2,'sdm845|0x802+0x803','Snapdragon 845',2,0),
		($3,'mt6833|0xd05+0xd0b','Dimensity 6080 / 700',1,0)`, gs101, sdm845, mt6833); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, `INSERT INTO device_expectations
		(cluster_id,model_key,model,device,soc_key,core_set,gpu_family,capacities,cma_mib,samples,conflicts,measured_at) VALUES
		($1,'pixel 6|oriole','Pixel 6','oriole','gs101','0xd05+0xd0b+0xd44','mali-g78','160/498/1024',652,2,'{}',now()),
		($1,'pixel 6 pro|raven','Pixel 6 Pro','raven','gs101','0xd05+0xd0b+0xd44','mali-g78','160/498/1024',652,1,'{}',now()),
		($2,'mi 8|dipper','MI 8','dipper','sdm845','0x802+0x803','adreno','',200,1,'{}',now()),
		($3,'qa conflict|gold','QA Conflict','gold','mt6833','0xd05+0xd0b','mali-g57','356/1024',336,3,
			'{cpu_capacity,cma_total}',now())`, gs101, sdm845, mt6833); err != nil {
		t.Fatal(err)
	}

	load := func(filter modelExpectationFilter, limit int) ([]modelExpectationItem, int64) {
		t.Helper()
		items, total, err := loadModelExpectations(ctx, conn, filter, limit)
		if err != nil {
			t.Fatal(err)
		}
		return items, total
	}

	// 无参数：全部返回，total 是过滤后的条数；每一条都必须是 origin=real——这是 v1 第 4 条
	// 的验收本身，不能靠「表里恰好只有 real」来解释。
	all, total := load(modelExpectationFilter{}, 50)
	if total != 4 || len(all) != 4 {
		t.Fatalf("全部 = %d 条 / total %d, want 4/4", len(all), total)
	}
	for _, item := range all {
		if item.Origin != clusterReal {
			t.Fatalf("%s 的 origin = %q, want %q", item.Model, item.Origin, clusterReal)
		}
		if item.Conflicts == nil {
			t.Fatalf("%s 的 conflicts 是 nil，JSON 会变成 null 而不是 []", item.Model)
		}
	}
	// 排序稳定：机型、设备代号。重算前后同一份数据不能跳位置。
	if all[0].Model != "MI 8" || all[1].Model != "Pixel 6" || all[2].Model != "Pixel 6 Pro" {
		t.Fatalf("排序 = %q,%q,%q", all[0].Model, all[1].Model, all[2].Model)
	}

	// q 不区分大小写，model 与 device 都算命中；「pixel」命中两台同簇机型。
	if items, n := load(modelExpectationFilter{Q: "PIXEL"}, 50); n != 2 || len(items) != 2 {
		t.Fatalf("q=PIXEL = %d 条 / total %d, want 2/2", len(items), n)
	}
	// 设备代号命中（dipper），而不是只认机型名。
	if items, n := load(modelExpectationFilter{Q: "dipper"}, 50); n != 1 || items[0].Model != "MI 8" {
		t.Fatalf("q=dipper = %#v / total %d, want MI 8", items, n)
	}
	// soc 精确过滤：gs101 两台机型，sdm845 一台。
	if items, n := load(modelExpectationFilter{Soc: "gs101"}, 50); n != 2 || len(items) != 2 {
		t.Fatalf("soc=gs101 = %d 条 / total %d, want 2/2", len(items), n)
	}
	if items, n := load(modelExpectationFilter{Q: "pixel", Soc: "sdm845"}, 50); n != 0 || len(items) != 0 {
		t.Fatalf("q=pixel&soc=sdm845 = %d 条 / total %d, want 0/0", len(items), n)
	}
	// limit 只截断 items，不改 total：读者能看出「还有多少条没显示」。
	limited, n := load(modelExpectationFilter{}, 1)
	if n != 4 || len(limited) != 1 {
		t.Fatalf("limit=1 = %d 条 / total %d, want 1/4", len(limited), n)
	}

	// 三种 usable 形态从同一份 SQL 读出来，证明可用性判定接在真实扫描结果上。
	mi8, _ := load(modelExpectationFilter{Q: "dipper"}, 50)
	if !mi8[0].Usable || !strings.Contains(mi8[0].UsableReason, usableReasonSingle) ||
		!strings.Contains(mi8[0].UsableReason, usableReasonCapacityMissing) {
		t.Fatalf("MI 8 usable/reason = %v / %q", mi8[0].Usable, mi8[0].UsableReason)
	}
	if mi8[0].CmaMiB != 200 || mi8[0].Capacities != "" || mi8[0].ClusterKey != "sdm845|0x802+0x803" ||
		mi8[0].ClusterLabel != "Snapdragon 845" || mi8[0].RealReports != 2 || mi8[0].ForgeReports != 0 {
		t.Fatalf("MI 8 行 = %+v", mi8[0])
	}
	pixel6, _ := load(modelExpectationFilter{Q: "pixel 6"}, 50)
	var oriole modelExpectationItem
	for _, item := range pixel6 {
		if item.Device == "oriole" {
			oriole = item
		}
	}
	if !oriole.Usable || !strings.Contains(oriole.UsableReason, usableReasonAgreeing) ||
		oriole.Samples != 2 || oriole.CmaMiB != 652 {
		t.Fatalf("Pixel 6 行 = %+v", oriole)
	}
	conflict, _ := load(modelExpectationFilter{Q: "conflict"}, 50)
	if conflict[0].Usable || !strings.Contains(conflict[0].UsableReason, "不取平均") ||
		!strings.Contains(conflict[0].UsableReason, "cpu_capacity、cma_total") {
		t.Fatalf("冲突行 usable/reason = %v / %q", conflict[0].Usable, conflict[0].UsableReason)
	}
	if conflict[0].ForgeReports != 0 || conflict[0].RealReports != 1 {
		t.Fatalf("冲突行的簇计数 = %+v", conflict[0])
	}
}
