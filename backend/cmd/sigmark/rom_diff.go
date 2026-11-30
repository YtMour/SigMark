package main

// rom_diff.go implements `sigmark romdiff`: compare two report JSON files on a bench with
// no backend and no database.
//
// The whole point is that it is the *same* comparison the console shows. If the CLI had
// its own diff, the two would eventually disagree about which side a channel was missing
// from, and the ROM team would have two answers to one question. So this file adds only:
// two-file reading, the two wire shapes, and a human rendering. The diff, the
// comparability notes and the verdict all come from report_compare.go.
//
// The two-shape decoding is not re-implemented either: decodeROMCheckInput already reads
// both the upload contract and the `{"report": {...}}` detail envelope, and
// TestROMCheckParsesBothInputShapes pins it. What that function does not return is the
// envelope's `id` / `assetId`, which is exactly what a comparison needs to decide whether
// two local files even come from the same machine — so romDiffEnvelope reads those two
// keys out of the wrapper and nothing else.

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
)

const romDiffUsageText = `用法：
  sigmark romdiff <旧报告.json> <新报告.json>
  sigmark romdiff <旧报告.json> <新报告.json> --json
  sigmark romdiff - <新报告.json>                 # 旧报告从标准输入读

输入支持两种形状（与 romcheck 一致）：
  · 上传契约本体：顶层就是 fieldSetVersion / parameters / ...
  · 后台详情接口：外面包一层 {"report": { ... }}；带 assetId 时用来判断是不是同一台机器

只读本地文件；不发网络请求、不连数据库。
退出码：0 正常、2 用法错误、3 输入不是报告。
`

func runROMDiff(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("romdiff", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() { fmt.Fprint(stderr, romDiffUsageText) }
	asJSON := flags.Bool("json", false, "输出结构化 JSON")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return romCheckExitOK
		}
		return romCheckExitUsage
	}
	if flags.NArg() != 2 {
		fmt.Fprintf(stderr, "romdiff: 需要两份报告（旧、新），收到 %d 个参数\n%s", flags.NArg(), romDiffUsageText)
		return romCheckExitUsage
	}
	left, err := readROMDiffInput(flags.Arg(0), stdin)
	if err != nil {
		fmt.Fprintf(stderr, "romdiff: %v\n", err)
		return romCheckExitInput
	}
	right, err := readROMDiffInput(flags.Arg(1), stdin)
	if err != nil {
		fmt.Fprintf(stderr, "romdiff: %v\n", err)
		return romCheckExitInput
	}
	document := buildReportCompare(left, right)
	if *asJSON {
		encoder := json.NewEncoder(stdout)
		encoder.SetIndent("", "  ")
		encoder.SetEscapeHTML(false)
		if err := encoder.Encode(document); err != nil {
			fmt.Fprintf(stderr, "romdiff: 输出失败：%v\n", err)
			return romCheckExitInput
		}
		return romCheckExitOK
	}
	renderROMDiffHuman(stdout, document)
	return romCheckExitOK
}

// readROMDiffInput reads one side. `-` reads stdin, which is why the entry point takes a
// reader at all: piping the older capture in keeps the newer one on disk, and that is the
// shape a shell history is easiest to re-run.
func readROMDiffInput(path string, stdin io.Reader) (compareInput, error) {
	var (
		data   []byte
		source = path
		err    error
	)
	if path == "-" {
		source = "stdin"
		data, err = io.ReadAll(io.LimitReader(stdin, romCheckInputLimit))
	} else {
		data, err = os.ReadFile(path)
	}
	if err != nil {
		return compareInput{}, fmt.Errorf("读不到 %s：%w", source, err)
	}
	if len(data) > romCheckInputLimit {
		return compareInput{}, fmt.Errorf("%s 超过 %d 字节，拒绝读取", source, romCheckInputLimit)
	}
	report, shape, err := decodeROMCheckInput(data)
	if err != nil {
		return compareInput{}, fmt.Errorf("%s 不是可识别的报告 JSON：%w", source, err)
	}
	// decodeROMCheckInput 只拒绝「不是 JSON 对象」和「App 本机快照」，对任意对象都会
	// 解出一份零值 Report。对 romcheck 那只是「0 通道」；对对比来说却是灾难：
	// 两份零值报告的 diff 是空的，而空 diff 配上「判定输入没有变化」这句话，
	// 会被读成「我改了 ROM，什么都没变」——实际上这个文件根本不是报告。
	if !looksLikeReport(report) {
		return compareInput{}, fmt.Errorf("%s 不包含任何报告字段（fieldSetVersion / schemaVersion / model / parameters 一个都没有）", source)
	}
	side := compareInput{Report: report, Source: source, Shape: shape}
	if id, asset := romDiffEnvelope(data); id != "" || asset != "" {
		side.ID = id
		if asset != "" {
			side.AssetID = &asset
		}
	}
	return side, nil
}

// looksLikeReport 的判据刻意宽松：老报告可以没有参数明细（schemaVersion 4 只有
// metrics），也可以没有字段集版本，但只要它还带着 model / schemaVersion / parameters
// 里的任何一项，它就是一份报告。这里只挡「一个字段都不像报告」的文件。
func looksLikeReport(report Report) bool {
	return report.FieldSetVersion > 0 || report.SchemaVersion > 0 ||
		report.Model != "" || len(report.Parameters) > 0
}

// romDiffEnvelope reads the optional identity a detail-shaped file carries outside the
// report object. An upload-contract file has neither key, and that is not an error: a
// local export legitimately has no archive id and no asset, and the comparison says so in
// its notes rather than refusing to run.
func romDiffEnvelope(data []byte) (id, asset string) {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	var top struct {
		ID      string          `json:"id"`
		AssetID *string         `json:"assetId"`
		Report  json.RawMessage `json:"report"`
	}
	if json.Unmarshal(data, &top) != nil || len(top.Report) == 0 {
		return "", ""
	}
	if top.AssetID != nil {
		asset = strings.TrimSpace(*top.AssetID)
	}
	return strings.TrimSpace(top.ID), asset
}

// ---------------------------------------------------------------------------
// Human rendering
// ---------------------------------------------------------------------------

func renderROMDiffHuman(out io.Writer, document reportCompare) {
	fmt.Fprintf(out, "SigMark 报告对比  %s\n", document.Version)
	fmt.Fprintln(out, "只读本地文件：不发网络请求、不连数据库。")
	renderROMDiffSide(out, "A（旧）", document.Reports.A)
	renderROMDiffSide(out, "B（新）", document.Reports.B)
	romRule(out)

	state := "可比"
	if !document.Comparable {
		state = "不可比"
	}
	fmt.Fprintf(out, "能不能比  %s\n", state)
	for _, note := range document.ComparabilityNotes {
		fmt.Fprintf(out, "  · %s\n", note)
	}
	romRule(out)

	// The verdict is one line and it comes before any table: a reader who stops after the
	// first screen must already have the conclusion, not fifty rows to interpret.
	fmt.Fprintf(out, "结论      %s\n", document.Verdict)
	romRule(out)

	fmt.Fprintf(out, "分数      A %s   B %s   %s\n", romDiffScoreText(document.Score.A),
		romDiffScoreText(document.Score.B), romDiffDeltaText(document.Score))
	romRule(out)

	var changed int
	for _, group := range document.ChannelDiff {
		rows := make([]compareEntry, 0, len(group.Entries))
		for _, entry := range group.Entries {
			if entry.Kind == compareKindSame {
				continue
			}
			rows = append(rows, entry)
		}
		if len(rows) == 0 {
			continue
		}
		changed += len(rows)
		fmt.Fprintf(out, "\n[%s]  %d 条变化\n", group.Group, len(rows))
		for _, entry := range rows {
			fmt.Fprintf(out, "  %s  %-44s %s → %s\n", romDiffKindLabel(entry.Kind), entry.Key,
				compareChannelText(entry.A), compareChannelText(entry.B))
		}
	}
	if changed == 0 {
		fmt.Fprintln(out, "\n通道        两份报告逐通道完全一致（没有数值变化、没有状态翻转、没有单侧缺项）。")
	}

	fmt.Fprintln(out, "\n参与判定的变化")
	if len(document.ScoringRelevant) == 0 {
		fmt.Fprintln(out, "  （无）判定输入没有任何一条发生变化——改了多少条别的通道都不影响结论。")
	} else {
		judged := make(map[string]bool, len(document.ScoringRelevant))
		for _, key := range document.ScoringRelevant {
			judged[key] = true
		}
		for _, entry := range compareFlatEntries(document.ChannelDiff) {
			if !judged[entry.Key] {
				continue
			}
			fmt.Fprintf(out, "  %s: %s → %s\n", entry.Key, compareChannelText(entry.A), compareChannelText(entry.B))
		}
	}

	romRule(out)
	totals := document.Totals
	fmt.Fprintf(out, "统计      相同 %d · 变化 %d · 只在 A %d · 只在 B %d · 状态翻转 %d（共 %d 条通道）\n",
		totals.Same, totals.Changed, totals.OnlyA, totals.OnlyB, totals.StatusChanged, totals.Total)
	fmt.Fprintln(out, "提示：脚本请用 --json（字段名稳定、值不截断）。")
}

func renderROMDiffSide(out io.Writer, label string, side compareSide) {
	where := side.Source
	if where == "" {
		where = side.ReportID
	}
	fmt.Fprintf(out, "%s %s", label, romOrDash(where))
	if side.Shape != "" {
		fmt.Fprintf(out, "（%s）", romShapeLabel(side.Shape))
	}
	fmt.Fprintln(out)

	fieldSet := "字段集未携带"
	if side.FieldSetVersion > 0 {
		fieldSet = fmt.Sprintf("字段集 v%d", side.FieldSetVersion)
	}
	build := "构建号未知"
	if side.BuildID != "" {
		build = "构建 " + side.BuildID
	}
	fmt.Fprintf(out, "    %s · %s · %s · 采样 %s\n", fieldSet, build, romOrDash(side.Model),
		romCapturedAt(side.CapturedAt))
}

func romDiffScoreText(score compareScore) string {
	value := "未给分"
	if score.Value != nil {
		value = fmt.Sprintf("%d", *score.Value)
	}
	return fmt.Sprintf("%s / %s（覆盖 %.2f）", romOrDash(score.Band), value, score.Coverage)
}

func romDiffDeltaText(scores compareScores) string {
	band := "band 未变"
	if !scores.SameBand {
		band = "band 变了"
	}
	if scores.DeltaValue == nil {
		return "Δ 不可算（有一侧没有分数）· " + band
	}
	sign := ""
	if *scores.DeltaValue > 0 {
		sign = "+"
	}
	return fmt.Sprintf("Δ %s%d（B−A）· %s", sign, *scores.DeltaValue, band)
}

// romDiffKindLabel pads to eight display columns so the key column lines up next to
// Chinese labels (every label here is four wide runes).
func romDiffKindLabel(kind string) string {
	switch kind {
	case compareKindChanged:
		return "变化    "
	case compareKindOnlyA:
		return "只在 A  "
	case compareKindOnlyB:
		return "只在 B  "
	case compareKindStatusChanged:
		return "状态翻转"
	}
	return kind
}
