package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// 字段集闸门与可判定性原因码的验收。
//
// 这一个文件只做两件事：
//
//  1. 钉住三条闸门的边界（结论闸门 24、环境闸门 26、覆盖率下限沿用既有 0.5），
//     以及「同一份参数在 fs>=26 时，带闸门与不带闸门必须逐字节相同」——闸门不能
//     悄悄改判现行字段集的任何一份报告。
//  2. 用归档语料做加闸门前后的一次分布对比，把「改了几份、改成什么」打出来，
//     而不是靠人记。语料是真实客户数据，不在仓库里，所以这一段和
//     score_corpus_replay_test.go 一样是 opt-in：
//
//	SIGMARK_CORPUS_DIR=<dir of report JSON files> go test -run TestCorpusFieldSetGate ./cmd/sigmark
//
// 为什么闸门要有自己的一个测试文件：闸门的全部作用都是「让某个结论不出现」，而
// 不出现的结论在单条规则的测试里永远是对的——没有断言会红。唯一能发现它做错的
// 办法，是逐报告对比加闸门前后的 (band, value, coverage, reasons)。

// fieldSetScore 是一次完整的判定，字段集由调用方给。capturedAt=0 与既有各单测
// 一致，好让同一份 fixture 在不同测试里算出同一个数。
func fieldSetScore(values, statuses map[string]string, fieldSetVersion int) deviceScore {
	parameters := scoreFixture(values, statuses)
	return buildDeviceScoreForFieldSet(parameters, profileSignals(parameters), 0, fieldSetVersion)
}

// gateHasReason 报告原因码是否出现。原因码列表很短，线性扫即可。
func gateHasReason(reasons []string, want string) bool {
	for _, reason := range reasons {
		if reason == want {
			return true
		}
	}
	return false
}

func gateReasonText(reasons []string) string {
	if len(reasons) == 0 {
		return "（无）"
	}
	return strings.Join(reasons, ",")
}

// 边界表就是闸门本身：23/24 与 25/26 各是一条线，-1 是「调用方没有字段集」。
// 这三件事在代码里只此一处定义，所以这里也只需要一张表。
func TestFieldSetGateBoundaries(t *testing.T) {
	cases := []struct {
		fieldSet    int
		withhold    bool
		environment bool
	}{
		{-1, false, false}, // 未提供字段集：闸门必须 no-op，否则内部调用会悄悄改判
		{0, true, false},   // schemaVersion<4 的远古报告：比任何 fs=29 都老，必须拦
		{16, true, false},  // 实测存在的 MI 8 老报告
		{20, true, false},  // 实测存在的雷电老报告
		{23, true, false},  // 结论闸门的最后一份
		{24, false, true},  // 第一条落进环境闸门的字段集
		{25, false, true},  // 环境闸门的最后一份
		{26, false, false}, // system.bootQemu 起于此，环境可判
		{28, false, false},
		{29, false, false}, // 现行字段集
		{30, false, false}, // 比仓库里的 latestFieldSet 更新也必须照常判
	}
	for _, c := range cases {
		gate := gateForFieldSet(c.fieldSet)
		if got := gate.verdictWithheld(); got != c.withhold {
			t.Errorf("fs=%d: verdictWithheld = %v, want %v", c.fieldSet, got, c.withhold)
		}
		// 结论闸门触发时环境闸门不再单列原因码：一个更老的闸门已经解释了全部，
		// 叠两条会让读者以为要修两处。
		if got := gate.environmentUnknown(); got != c.environment {
			t.Errorf("fs=%d: environmentUnknown = %v, want %v", c.fieldSet, got, c.environment)
		}
	}
	// 负值只表示「没有字段集」，任何真实报告都不该走到这里：报告里的原值最小是 0。
	if gateForFieldSet(-1).enabled {
		t.Fatal("-1 必须被当成「未提供字段集」，否则闸门会漏掉 fs=0 的远古报告")
	}
}

// 结论闸门：字段集 <24 的报告不给数值分数、不给 A/B/C/D，只说「判定不足」。
// 这里用真机 MI 8 的归档值——它本身是 100/A，所以任何变化只可能来自闸门。
func TestFieldSetGateWithholdsTheVerdictBelow24(t *testing.T) {
	values, statuses := mi8Evidence()
	ungated := buildDeviceScore(scoreFixture(values, statuses), profileSignals(scoreFixture(values, statuses)), 0)
	if ungated.Band != bandA {
		t.Fatalf("前置断言失败：MI 8 在无闸门下 band = %q，本测试要证的是它被闸门拦下", ungated.Band)
	}
	for _, fieldSet := range []int{0, 10, 16, 20, 23} {
		score := fieldSetScore(values, statuses, fieldSet)
		if score.Band != bandUnknown {
			t.Errorf("fs=%d: band = %q, want %q（字段集太老，不能出 A/B/C/D）",
				fieldSet, score.Band, bandUnknown)
		}
		if score.Value != nil {
			t.Errorf("fs=%d: value = %d, want nil（老字段集不给数值分数）", fieldSet, *score.Value)
		}
		// 三条轴也不许冒数字：任何界面都不能拿一个没出版的数去上色。
		for _, axis := range score.Axes {
			if axis.Score != nil {
				t.Errorf("fs=%d: axis %s score = %d, want nil", fieldSet, axis.Code, *axis.Score)
			}
			// coverage 必须照旧：它正是「为什么没结论」的证据，抹掉它就成了空盒子。
			if axis.Coverage <= 0 {
				t.Errorf("fs=%d: axis %s coverage = %v, want >0（覆盖面不能被闸门抹掉）",
					fieldSet, axis.Code, axis.Coverage)
			}
		}
		if score.Coverage <= 0 {
			t.Errorf("fs=%d: 总体 coverage = %v, want >0", fieldSet, score.Coverage)
		}
		if !gateHasReason(score.UndecidedReasons, scoreUndecidedFieldSetTooOld) {
			t.Errorf("fs=%d: 原因码 = %s，缺 %s", fieldSet,
				gateReasonText(score.UndecidedReasons), scoreUndecidedFieldSetTooOld)
		}
		if gateHasReason(score.UndecidedReasons, scoreUndecidedFieldSetNoEnvironment) {
			t.Errorf("fs=%d: 原因码 = %s，结论闸门已解释全部，不该再叠环境闸门",
				fieldSet, gateReasonText(score.UndecidedReasons))
		}
	}
	// 上界的反面：24 是放行线，同一份参数在 24 上必须重新给出结论。
	if gateReportBand := fieldSetScore(values, statuses, 24).Band; gateReportBand == bandUnknown {
		t.Errorf("fs=24 被拦下了：24 是结论闸门的放行线（字段集 24 才带上 cpuCapacity/cmaTotal）")
	}
}

// 结论闸门优先于 R5：一条决定性命中本来是「不需要覆盖率也能成立的结论」，但
// 「这份报告有没有决定 actor 的通道」比那更靠前。cap 不删——它是证据，只是不再
// 被当成结论。这条规则最容易被后来的改动悄悄改回去，所以单独钉。
func TestFieldSetGateOutranksADecisiveCap(t *testing.T) {
	values, statuses := mi8Evidence()
	// 伪造的 bootQemu=1 是决定性虚拟构建证据；这里只借它造出「有 cap」的形状。
	values["system.bootQemu"] = "1"
	ungated := buildDeviceScore(scoreFixture(values, statuses), profileSignals(scoreFixture(values, statuses)), 0)
	if !ungated.Decisive || ungated.Band != bandD {
		t.Fatalf("前置断言失败：ungated band=%q decisive=%v，本测试要证的是闸门压过它",
			ungated.Band, ungated.Decisive)
	}
	score := fieldSetScore(values, statuses, 20)
	if score.Band != bandUnknown {
		t.Errorf("band = %q, want %q：字段集 20 连 cap 都不该当结论", score.Band, bandUnknown)
	}
	if !score.Decisive || len(score.Caps) == 0 {
		t.Error("cap 被闸门删掉了：它是证据，只是不该被读成结论")
	}
	if score.Value != nil {
		t.Errorf("value = %d, want nil", *score.Value)
	}
	if !gateHasReason(score.UndecidedReasons, scoreUndecidedFieldSetTooOld) {
		t.Errorf("原因码 = %s, want %s", gateReasonText(score.UndecidedReasons),
			scoreUndecidedFieldSetTooOld)
	}
	// 24 起结论闸门放行，但环境闸门还在：同一份伪造值在 24/25 不成立结论，
	// 到 26（system.bootQemu 起于此）才恢复既有判定。两道闸门的先后在这里可见。
	if band := fieldSetScore(values, statuses, 24).Band; band == bandD {
		t.Errorf("fs=24: band = D，环境通道在 24 上还不可判，不能靠它定罪")
	}
	if band := fieldSetScore(values, statuses, 26).Band; band != bandD {
		t.Errorf("fs=26: band = %q, want D（环境闸门放行后既有规则必须恢复）", band)
	}
}

// 环境闸门：字段集 24/25 的报告里 environment.overlayEvidence（since=25）与
// system.bootQemu（since=26）都不存在。不存在只能记 unknown，两个方向都不许：
//   - 不许当阴性（那会让缺字段的老报告冒充「环境干净」）；
//   - 不许当阳性（一份声明自己字段集 25 却带着 bootQemu=1 的报告是自相矛盾的，
//     它不可能出自随包 APK；此时判 D 等于让伪造者挑一个旧字段集号就把证据变成结论）。
func TestFieldSetGateJudgesNeitherDirectionOfTheEnvironmentBelow26(t *testing.T) {
	values, statuses := mi8Evidence()
	base := fieldSetScore(values, statuses, 29)

	for _, fieldSet := range []int{24, 25} {
		score := fieldSetScore(values, statuses, fieldSet)
		// 数值分数照给：缺环境通道影响的是「是不是虚拟环境」，不影响已读到的事实。
		if score.Value == nil || score.Band != base.Band {
			t.Errorf("fs=%d: band=%q value=%v，want %q/%d（环境闸门不改已读到的结论）",
				fieldSet, score.Band, score.Value, base.Band, *base.Value)
		}
		if !gateHasReason(score.UndecidedReasons, scoreUndecidedFieldSetNoEnvironment) {
			t.Errorf("fs=%d: 原因码 = %s，缺 %s", fieldSet,
				gateReasonText(score.UndecidedReasons), scoreUndecidedFieldSetNoEnvironment)
		}
		// 环境维度要以一条缺口的形式出现在行为轴上，并指名两条通道。
		var gap *scoreUndetermined
		for i := range score.Undetermined {
			if score.Undetermined[i].Reason == scoreUndecidedFieldSetNoEnvironment {
				gap = &score.Undetermined[i]
			}
		}
		if gap == nil {
			t.Fatalf("fs=%d: undetermined 里没有 field_set_no_environment 缺口：%+v",
				fieldSet, score.Undetermined)
		}
		// 环境维度要以一条缺口的形式出现在行为轴上，并**只指名这个字段集里真的缺席的通道**。
		//
		// 2026-12-08 修正：这条断言原先无条件要求两个键都在。但 `environment.overlayEvidence`
		// 自字段集 25 起就存在——fs=25 的报告会因此同时收到两条互相矛盾的缺口：
		// 声明轴说「overlay 证据只有一条可读路径」（真的读了），行为轴说「这条通道不存在」。
		// 闸门该点出的是缺席者，不是复述一组写死的名字。
		wantKeys := []string{"system.bootQemu"}
		if fieldSet < 25 {
			wantKeys = append(wantKeys, "environment.overlayEvidence")
		}
		if gap.Axis != axisBehavior {
			t.Errorf("fs=%d: 环境缺口挂在 %q 轴上，want %q", fieldSet, gap.Axis, axisBehavior)
		}
		joined := strings.Join(gap.Keys, ",")
		for _, key := range wantKeys {
			if !strings.Contains(joined, key) {
				t.Errorf("fs=%d: 环境缺口没有指名 %s（keys=%v）", fieldSet, key, gap.Keys)
			}
		}
		if fieldSet >= 25 && strings.Contains(joined, "environment.overlayEvidence") {
			t.Errorf("fs=%d: 环境缺口指名了 environment.overlayEvidence，但这条通道自字段集 25 "+
				"起就存在，声明轴会另外给出它自己的结论——两句话不能互相矛盾（keys=%v）",
				fieldSet, gap.Keys)
		}
	}

	// 阳性方向：同样的伪造值在 fs=25 不许定罪，在 fs=26 必须照旧定罪。
	forged := map[string]string{}
	for key, value := range values {
		forged[key] = value
	}
	forged["system.bootQemu"] = "1"
	if gateReportBand := fieldSetScore(forged, statuses, 25).Band; gateReportBand == bandD {
		t.Error("fs=25 上伪造的 bootQemu=1 被判成了 D：环境闸门成了不肯定的阳性判据")
	}
	if band := fieldSetScore(forged, statuses, 26).Band; band != bandD {
		t.Errorf("fs=26: band = %q, want D（bootQemu 自 26 起才该被当证据）", band)
	}

	// 26 起不再有环境原因码。
	for _, fieldSet := range []int{26, 28, 29} {
		if reasons := fieldSetScore(values, statuses, fieldSet).UndecidedReasons; len(reasons) != 0 {
			t.Errorf("fs=%d: 原因码 = %s，want 空（环境可判）", fieldSet, gateReasonText(reasons))
		}
	}
}

// 现行字段集上的 no-op 证明：带闸门与不带闸门必须逐字节相同。这是「加闸门不会
// 改判现有报告」最直接的一条断言，比逐字段比 band 更严——后者会漏掉 coverage、
// undetermined 顺序之类的漂移。
func TestFieldSetGateIsAByteForByteNoOpAtTheCurrentFieldSet(t *testing.T) {
	pixelValues, pixelStatus := pixel6Evidence()
	miValues, miStatus := mi8Evidence()
	emuValues, emuStatus := emulatorEvidence()
	anchors := []struct {
		name     string
		values   map[string]string
		statuses map[string]string
	}{
		{"pixel6", pixelValues, pixelStatus},
		{"mi8", miValues, miStatus},
		{"emulator", emuValues, emuStatus},
	}
	for _, anchor := range anchors {
		parameters := scoreFixture(anchor.values, anchor.statuses)
		labels := profileSignals(parameters)
		before, err := json.Marshal(buildDeviceScore(parameters, labels, 0))
		if err != nil {
			t.Fatalf("%s: %v", anchor.name, err)
		}
		for _, fieldSet := range []int{26, 28, 29} {
			after, err := json.Marshal(buildDeviceScoreForFieldSet(parameters, labels, 0, fieldSet))
			if err != nil {
				t.Fatalf("%s: %v", anchor.name, err)
			}
			if string(after) != string(before) {
				t.Errorf("%s (fs=%d): 闸门改了现行字段集的文档\nbefore: %s\nafter:  %s",
					anchor.name, fieldSet, before, after)
			}
		}
	}
	// 没有字段集的入口（cluster 的簇划分走这条）同样必须保持旧行为。
	plainParameters := scoreFixture(miValues, miStatus)
	plainLabels := profileSignals(plainParameters)
	plain, _ := json.Marshal(buildDeviceScore(plainParameters, plainLabels, 0))
	noGate, _ := json.Marshal(buildDeviceScoreForFieldSet(plainParameters, plainLabels, 0, -1))
	if string(plain) != string(noGate) {
		t.Errorf("fieldSet=-1 应当等价于 buildDeviceScore\nplain: %s\n-1:    %s", plain, noGate)
	}
}

// 覆盖率下限只有一处定义，本轮不新增也不改值。
//
// docs/ROADMAP.md:242 写的是 coverage<0.30，代码里是 0.5；两边不一致这件事本身要
// 留档，但改值会改变现有 50 份报告的判定（其中多份 coverage 落在 0.30~0.5 之间），
// 所以本轮按「不改既有行为」处理：复用同一个常量，让原因码从这个既有判定点派生。
func TestFieldSetGateKeepsTheExistingCoverageFloor(t *testing.T) {
	if scoreCoverageFloor != 0.5 {
		t.Fatalf("scoreCoverageFloor = %v, want 0.5：本轮不动覆盖率下限（ROADMAP 的 0.30 与代码不一致，须由 Lead 决定）",
			scoreCoverageFloor)
	}
	// 一份几乎什么都读不到的报告：R8 触发，原因码必须来自同一处判定。
	thin := fieldSetScore(map[string]string{"system.api": "34"}, map[string]string{"system.model": "UNAVAILABLE"}, 29)
	if thin.Band != bandUnknown {
		t.Errorf("band = %q, want %q", thin.Band, bandUnknown)
	}
	if !gateHasReason(thin.UndecidedReasons, scoreUndecidedCoverageBelowFloor) {
		t.Errorf("原因码 = %s，缺 %s", gateReasonText(thin.UndecidedReasons),
			scoreUndecidedCoverageBelowFloor)
	}
	// 覆盖率高于下限、又能出版分数的报告，不该带 coverage_below_floor。
	miValues, miStatus := mi8Evidence()
	if covered := fieldSetScore(miValues, miStatus, 29); gateHasReason(covered.UndecidedReasons,
		scoreUndecidedCoverageBelowFloor) {
		t.Errorf("覆盖率 %v 高于下限却报了 coverage_below_floor", covered.Coverage)
	}
}

// corpusGateRow 是语料里一份报告的加闸门前后对照。
type corpusGateRow struct {
	id       string
	fieldSet int
	before   deviceScore
	after    deviceScore
}

// TestCorpusFieldSetGate 是这张表真正的验收：拿归档语料逐份跑加闸门前后两个入口，
// 把分布打出来，并按字段集分段断言「哪一段允许变、变成什么」。
//
// 它断言的不是某个具体数字（语料会变），而是三条口径：
//   - fs>=26：加闸门前后必须逐字节相同。这一条比「band 不变」更严，能抓住 coverage、
//     undetermined 顺序之类的漂移，而错误的闸门最容易从这些地方漏出来。
//   - 24<=fs<26：band 与 value 不变，原因码恰好只有 field_set_no_environment。
//   - fs<24：band 必须变成 ?、value 必须为 nil，原因码含 field_set_too_old。
//
// 语料不在仓库里（真实客户数据），所以和 TestCorpusReplay 一样 opt-in。
func TestCorpusFieldSetGate(t *testing.T) {
	dir := strings.TrimSpace(os.Getenv("SIGMARK_CORPUS_DIR"))
	if dir == "" {
		t.Skip("SIGMARK_CORPUS_DIR 未设置：跳过归档语料的加闸门前后对比")
	}
	files, err := filepath.Glob(filepath.Join(dir, "*.json"))
	if err != nil || len(files) == 0 {
		t.Fatalf("%s 下没有 report JSON（err=%v）", dir, err)
	}
	sort.Strings(files)

	rows := make([]corpusGateRow, 0, len(files))
	for _, file := range files {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatalf("%s: %v", file, err)
		}
		var envelope struct {
			ID     string `json:"id"`
			Report struct {
				FieldSetVersion int         `json:"fieldSetVersion"`
				Parameters      []Parameter `json:"parameters"`
			} `json:"report"`
		}
		if err := json.Unmarshal(raw, &envelope); err != nil {
			t.Fatalf("%s: %v", file, err)
		}
		labels := profileSignals(envelope.Report.Parameters)
		rows = append(rows, corpusGateRow{
			id:       envelope.ID,
			fieldSet: envelope.Report.FieldSetVersion,
			before:   buildDeviceScore(envelope.Report.Parameters, labels, 0),
			after:    buildDeviceScoreForFieldSet(envelope.Report.Parameters, labels, 0, envelope.Report.FieldSetVersion),
		})
	}

	beforeCounts := map[string]int{}
	afterCounts := map[string]int{}
	moved := []string{}
	for _, row := range rows {
		beforeCounts[row.before.Band]++
		afterCounts[row.after.Band]++
		if row.before.Band != row.after.Band || !sameScoreValue(row.before.Value, row.after.Value) {
			moved = append(moved, row.id)
		}
	}
	t.Logf("语料 %d 份，字段集分布：%s", len(rows), corpusFieldSetSummary(rows))
	t.Logf("加闸门前 band 分布：%s", corpusBandSummary(beforeCounts))
	t.Logf("加闸门后 band 分布：%s", corpusBandSummary(afterCounts))
	t.Logf("band 或 value 移动的报告：%d 份 %v", len(moved), moved)
	// 逐份列出结论不是 D 的报告：D 是绝大多数，把它们也打出来只会淹掉要看的几行。
	// 这几行就是「闸门影响到谁」的全部答案，汇报时直接抄，不靠人记。
	for _, row := range rows {
		if row.after.Band == bandD && row.before.Band == bandD {
			continue
		}
		value := "null"
		if row.after.Value != nil {
			value = strconv.Itoa(*row.after.Value)
		}
		t.Logf("  %s fs=%d %s/%s → %s/%s coverage=%.2f 原因=%s", row.id, row.fieldSet,
			row.before.Band, scoreValueText(row.before.Value), row.after.Band, value,
			row.after.Coverage, gateReasonText(row.after.UndecidedReasons))
	}

	for _, row := range rows {
		switch {
		case row.fieldSet < minFieldSetForVerdict:
			if row.after.Band != bandUnknown || row.after.Value != nil {
				t.Errorf("%s (fs=%d): 结论闸门没有生效：band=%q value=%v",
					row.id, row.fieldSet, row.after.Band, row.after.Value)
			}
			if !gateHasReason(row.after.UndecidedReasons, scoreUndecidedFieldSetTooOld) {
				t.Errorf("%s (fs=%d): 原因码 = %s，缺 field_set_too_old", row.id, row.fieldSet,
					gateReasonText(row.after.UndecidedReasons))
			}
		case row.fieldSet < minFieldSetForEnvironment:
			if row.after.Band != row.before.Band || !sameScoreValue(row.after.Value, row.before.Value) {
				t.Errorf("%s (fs=%d): 环境闸门改了结论：band %q→%q，value %v→%v（环境闸门只该记 unknown）",
					row.id, row.fieldSet, row.before.Band, row.after.Band, row.before.Value, row.after.Value)
			}
			// 只要求「含」环境原因码：一份 fs=25 的报告可能同时因为 R10（声明轴盲且
			// 没有决定性项兜底）没有结论，原因码本来就该把两个真实原因都列出来——
			// 少列才会误导，让运维以为补完环境维度就有结论了。
			if !gateHasReason(row.after.UndecidedReasons, scoreUndecidedFieldSetNoEnvironment) {
				t.Errorf("%s (fs=%d): 原因码 = %s，缺 field_set_no_environment",
					row.id, row.fieldSet, gateReasonText(row.after.UndecidedReasons))
			}
		default:
			before, err := json.Marshal(row.before)
			if err != nil {
				t.Fatalf("%s: %v", row.id, err)
			}
			after, err := json.Marshal(row.after)
			if err != nil {
				t.Fatalf("%s: %v", row.id, err)
			}
			if string(before) != string(after) {
				t.Errorf("%s (fs=%d): 现行字段集上闸门改了文档\nbefore: %s\nafter:  %s",
					row.id, row.fieldSet, before, after)
			}
		}
	}
}

func sameScoreValue(a, b *int) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func scoreValueText(value *int) string {
	if value == nil {
		return "null"
	}
	return strconv.Itoa(*value)
}

func corpusBandSummary(counts map[string]int) string {
	order := []string{bandA, bandB, bandC, bandD, bandUnknown}
	parts := make([]string, 0, len(order))
	for _, band := range order {
		parts = append(parts, band+"="+strconv.Itoa(counts[band]))
	}
	return strings.Join(parts, " ")
}

func corpusFieldSetSummary(rows []corpusGateRow) string {
	counts := map[int]int{}
	for _, row := range rows {
		counts[row.fieldSet]++
	}
	versions := make([]int, 0, len(counts))
	for version := range counts {
		versions = append(versions, version)
	}
	sort.Ints(versions)
	parts := make([]string, 0, len(versions))
	for _, version := range versions {
		parts = append(parts, "fs"+strconv.Itoa(version)+"="+strconv.Itoa(counts[version]))
	}
	return strings.Join(parts, " ")
}
