package main

import (
	"strings"
	"testing"
)

// 通道覆盖矩阵的单元测试。重点不是「算得对不对」，而是三条会被人读错的边界：
//   - blocked 与 unarchived 的分界（一个是权限，一个是字段集）；
//   - 判定权重清单必须与字段字典一致（镜像漂移会让「这条不要紧」变成谎话）；
//   - 缺失数不能为负（同一 key 在一份报告里出现两次时会出现 seen>报告数）。

func TestCoverageVerdictBoundaries(t *testing.T) {
	cases := []struct {
		name                     string
		available, seen, sampled int
		want                     string
	}{
		{"全部可用", 100, 100, 100, coverageHealthy},
		{"刚好 80%", 80, 100, 100, coverageHealthy},
		{"79.9% 掉到 degraded", 79, 100, 100, coverageDegraded},
		{"刚好 20%", 20, 100, 100, coverageDegraded},
		{"19.9% 掉到 blocked", 19, 100, 100, coverageBlocked},
		{"一条都没有", 0, 100, 100, coverageBlocked},
		// 只有 10% 的报告里有这一行 → 是字段集问题，不是权限问题。
		{"绝大多数报告没有这一行", 10, 10, 100, coverageUnarchived},
		{"刚好 20% 报告里有这一行：按权限问题算", 0, 20, 100, coverageBlocked},
		{"没有样本", 0, 0, 0, coverageUnarchived},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := coverageVerdict(tc.available, tc.seen, tc.sampled); got != tc.want {
				t.Fatalf("available=%d seen=%d sampled=%d → %q，想要 %q",
					tc.available, tc.seen, tc.sampled, got, tc.want)
			}
		})
	}
}

func TestCoverageAvailabilityRateRounds(t *testing.T) {
	cases := []struct {
		available, sampled int
		want               float64
	}{
		{51, 51, 1}, {0, 51, 0}, {1, 3, 0.333}, {2, 3, 0.667}, {0, 0, 0},
	}
	for _, tc := range cases {
		if got := availabilityRate(tc.available, tc.sampled); got != tc.want {
			t.Fatalf("%d/%d → %v，想要 %v", tc.available, tc.sampled, got, tc.want)
		}
	}
}

// 这条是镜像的护栏：coverageJudgedKeys 说「这些通道参与判定」，那么它们就必须都是
// 字段字典里真实存在的 key。否则界面会指着一个不存在的通道说「它很要紧」。
func TestCoverageJudgedKeysExistInDictionary(t *testing.T) {
	// 字典的权威来源是 dictionary()：它合并了上传白名单、诊断键与版本化字段。
	// parameterKeys 只是上传白名单，缺 cpu.cpuParts / cpu.cpuCapacity 这类归档键，
	// 拿它当字典会把一半真实通道判成「不存在」。
	known := make(map[string]bool)
	for _, field := range dictionary() {
		known[field.Key] = true
	}
	judged := coverageJudgedKeys()
	if len(judged) == 0 {
		t.Fatal("判定权重清单是空的")
	}
	// environment.attestationChain 是 score.go 直接读取的通道，但它不是参数行：
	// 它跟着 attestation 提交单独进来，永远不会有 status，因此不可能出现在字段字典里。
	// 把它当「不在字典」的失败，会逼着仓库去字典里编一条永远不会被采集的通道。
	notParameterRows := map[string]bool{"environment.attestationChain": true}
	missing := make([]string, 0, 4)
	for key := range judged {
		if notParameterRows[key] {
			continue
		}
		if !known[key] {
			missing = append(missing, key)
		}
	}
	if len(missing) > 0 {
		t.Fatalf("这些 key 不在字段字典里（要么拼错，要么字段被删了）：%s", strings.Join(missing, "、"))
	}
	for _, key := range scoreDirectChannels {
		if judged[key] != coverageWeightDirect {
			t.Fatalf("%s 是 score.go 直接读取的通道，权重必须标成「直接读取」，实得 %q", key, judged[key])
		}
	}
	for key := range judged {
		if strings.HasPrefix(key, "display.") {
			t.Fatalf("display.* 目前不参与判定，不该出现在判定清单里：%s", key)
		}
	}
}

func TestCoverageSampleSQLBindsParametersInOrder(t *testing.T) {
	sql, args := coverageSampleSQL(coverageFilter{Model: "mi 8", Soc: "sdm845", Limit: 100})
	if !strings.Contains(sql, "trashed_at IS NULL") {
		t.Fatalf("必须排除已进回收站的报告：%s", sql)
	}
	if len(args) != 3 {
		t.Fatalf("参数个数 %d，想要 3（model、soc、limit）", len(args))
	}
	if args[0] != "mi 8" || args[1] != "sdm845" || args[2] != 100 {
		t.Fatalf("参数顺序错位：%v", args)
	}
	if !strings.HasSuffix(sql, "LIMIT $3") {
		t.Fatalf("limit 必须是最后一个占位符：%s", sql)
	}
	// 空过滤条件不能生成 $1 却不说它是谁：那会让所有报告都被筛掉。
	empty, emptyArgs := coverageSampleSQL(coverageFilter{Limit: 50})
	if strings.Contains(empty, "$1") && len(emptyArgs) != 1 {
		t.Fatalf("空过滤条件下只该有 limit 一个参数：%v", emptyArgs)
	}
	if !strings.Contains(empty, "LIMIT $1") {
		t.Fatalf("空过滤条件下 limit 是 $1：%s", empty)
	}
}

func TestCoverageFilterRejectsOverlongQuery(t *testing.T) {
	if _, ok := coverageFilterFromQuery(strings.Repeat("机", 200), "", 50); ok {
		t.Fatal("超长 model 必须被拒（80 字符上限）")
	}
	if _, ok := coverageFilterFromQuery("", strings.Repeat("s", 64), 50); ok {
		t.Fatal("超长 soc 必须被拒（40 字符上限）")
	}
	if filter, ok := coverageFilterFromQuery("  mi 8  ", " sdm845 ", 50); !ok ||
		filter.Model != "mi 8" || filter.Soc != "sdm845" {
		t.Fatalf("必须去首尾空白：%+v ok=%v", filter, ok)
	}
}

func TestCoverageRankPutsBlockedFirst(t *testing.T) {
	// 列表第一栏就是「该修哪个」，所以 blocked 必须排最前；healthy 排最后，
	// 免得一片绿把真正要动手的那几行挤到第二屏。
	if coverageRank(coverageBlocked) >= coverageRank(coverageDegraded) {
		t.Fatal("blocked 必须排在 degraded 之前")
	}
	if coverageRank(coverageDegraded) >= coverageRank(coverageUnarchived) {
		t.Fatal("degraded 必须排在 unarchived 之前")
	}
	if coverageRank(coverageUnarchived) >= coverageRank(coverageHealthy) {
		t.Fatal("healthy 必须排在最后")
	}
}

// 缺失数夹紧：这是这一层唯一一条没有断言的算术。删掉实现里的 if，这条会红。
//
// 真实形状：同一 key 在一份报告里出现两次（重复参数行），seen 就大于报告数；
// 不夹紧的话矩阵会印出「尚无报告 -2」——一个自相矛盾的格子，读者只会以为统计坏了。
func TestCoverageMissingCountIsClampedAtZero(t *testing.T) {
	if got := clampMissing(1, 3); got != 0 {
		t.Fatalf("seen 大于报告数时缺失数 = %d，想要 0（不许是负数）", got)
	}
	if got := clampMissing(3, 1); got != 2 {
		t.Fatalf("正常情形缺失数 = %d，想要 2", got)
	}
	if got := clampMissing(2, 2); got != 0 {
		t.Fatalf("全看到时缺失数 = %d，想要 0", got)
	}
}