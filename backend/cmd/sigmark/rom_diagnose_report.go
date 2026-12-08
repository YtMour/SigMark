package main

// rom_diagnose_report.go 是 romcheck 的**渲染侧**：人类可读的分段通道表、诊断三段、
// ROM 影响面、字段集闸门，加上几个排版小工具（列宽、截断、分组）。
//
// 为什么单独一份文件：这一侧唯一的消费者是人眼，改动动机是"读起来更清楚"，
// 与判据口径无关。混在判据文件里时，一次纯排版改动看起来像一次判定改动——
// review 的人得逐个确认"这行只是在算列宽吧"。分开以后，这个判断是一眼的事。
//
// 这里一个数字都不许改：displayWidth 的东亚宽字符表、romValueDisplayLimit=48 的截断、
// 影响面 A/B 两段的宽度常量（46 / 32 / 28 / 12），都在 TestROMCheckTruncatesHumanButKeepsJSON
// 与其他测试里钉着。渲染文案（"诊断结论"、"ROM 影响面"、"字段集闸门"、
// "这颗 ROM 暴露了 X/Y 个通道"）同样是测试断言的对象。

import (
	"fmt"
	"io"
	"sort"
	"strings"
	"time"
)

// ---------------------------------------------------------------------------
// Human rendering
// ---------------------------------------------------------------------------

func renderROMCheckHuman(out io.Writer, result romCheckResult) {
	fmt.Fprintf(out, "SigMark ROM 体检  %s\n", romCheckVersion)
	fmt.Fprintln(out, "只读本地报告：不发网络请求、不连数据库。")
	source := result.Input.Source
	if source == "" {
		source = "stdin"
	}
	fmt.Fprintf(out, "输入        %s（%s 形状）\n", source, romShapeLabel(result.Input.Shape))
	romRule(out)

	romHeaderLine(out, "机型", romOrDash(result.Report.Model))
	romHeaderLine(out, "设备代号", romOrDash(result.Report.Device))
	romHeaderLine(out, "Android API", fmt.Sprintf("%d", result.Report.AndroidAPI))
	romHeaderLine(out, "字段集", romFieldSetLabel(result.Report))
	romHeaderLine(out, "schema", fmt.Sprintf("%d", result.Report.SchemaVersion))
	romHeaderLine(out, "采集时间", romCapturedAt(result.Report.CapturedAtEpochMs))
	romHeaderLine(out, "App 版本", romOrDash(result.Report.AppVersion))
	romRule(out)

	totals := result.Totals
	fmt.Fprintf(out, "通道统计    报告内 %d 条：可用 %d / 被拒绝 %d / 不可用 %d / 异常 %d\n",
		totals.Archived, totals.Available, totals.Restricted, totals.Unavailable, totals.Error)
	fmt.Fprintf(out, "字段集定义  %d 条，本份报告未上报 %d 条\n", totals.Expected, totals.NotArchived)
	fmt.Fprintf(out, "结论        %s\n", result.Verdict.Sentence)
	romRule(out)

	fmt.Fprintln(out, "\n按 group 分段的通道表（VALUE 超过 48 字符截断，--json 保留完整值）")
	renderROMGroupTables(out, result.Channels)

	renderROMDiagnosis(out, result)
	renderROMImpact(out, result.Impact)
	renderROMGates(out, result.Gates)

	fmt.Fprintln(out, "\n提示：脚本请用 --json（字段名稳定、值不截断）；换 ROM 后的对比见 docs/ROM-TESTING.md。")
}

func romShapeLabel(shape string) string {
	if shape == "detail" {
		return `{"report":{…}}`
	}
	return "上传契约本体"
}

func romRule(out io.Writer) {
	fmt.Fprintln(out, strings.Repeat("-", 72))
}

func romHeaderLine(out io.Writer, label, value string) {
	pad := 10 - displayWidth(label)
	if pad < 1 {
		pad = 1
	}
	fmt.Fprintf(out, "%s%s%s\n", label, strings.Repeat(" ", pad), value)
}

func romOrDash(value string) string {
	if strings.TrimSpace(value) == "" {
		return "-"
	}
	return value
}

func romFieldSetLabel(report romCheckHeader) string {
	if !report.FieldSetCarried {
		return fmt.Sprintf("未携带（schemaVersion=%d，字段集概念从 schemaVersion 4 开始）", report.SchemaVersion)
	}
	if report.FieldSetVersion > latestFieldSet {
		return fmt.Sprintf("%d（比本二进制的 %d 新）", report.FieldSetVersion, latestFieldSet)
	}
	return fmt.Sprintf("%d / 本二进制 %d", report.FieldSetVersion, latestFieldSet)
}

func romCapturedAt(epochMs int64) string {
	if epochMs <= 0 {
		return "未携带"
	}
	return time.UnixMilli(epochMs).Local().Format("2006-01-02 15:04:05 -0700")
}

func renderROMGroupTables(out io.Writer, channels []romChannel) {
	order := make([]string, 0, len(dossierGroups)+2)
	known := make(map[string]bool, len(dossierGroups))
	for _, group := range dossierGroups {
		order = append(order, group)
		known[group] = true
	}
	extra := make([]string, 0, 2)
	for _, channel := range channels {
		if !known[channel.Group] {
			known[channel.Group] = true
			extra = append(extra, channel.Group)
		}
	}
	sort.Strings(extra)
	order = append(order, extra...)
	for _, group := range order {
		rows := make([]romChannel, 0, 16)
		for _, channel := range channels {
			if channel.Group == group {
				rows = append(rows, channel)
			}
		}
		if len(rows) == 0 {
			continue
		}
		fmt.Fprintf(out, "\n[%s] %d 条\n", group, len(rows))
		renderROMTable(out, rows)
	}
}

func renderROMTable(out io.Writer, rows []romChannel) {
	header := [4]string{"KEY", "STATUS", "VALUE", "来源"}
	widths := [4]int{}
	for i, cell := range header {
		widths[i] = displayWidth(cell)
	}
	table := make([][4]string, 0, len(rows))
	for _, channel := range rows {
		value := channel.DisplayValue
		if channel.Value == nil {
			value = "-"
		} else if value == "" {
			value = `""`
		}
		source := romOrDash(channel.Source)
		cell := [4]string{channel.Key, channel.Status, value, source}
		for i := range cell {
			if width := displayWidth(cell[i]); width > widths[i] {
				widths[i] = width
			}
		}
		table = append(table, cell)
	}
	write := func(cell [4]string) {
		var line strings.Builder
		for i, text := range cell {
			line.WriteString(text)
			if i < len(cell)-1 {
				pad := widths[i] - displayWidth(text) + 2
				if pad < 1 {
					pad = 1
				}
				line.WriteString(strings.Repeat(" ", pad))
			}
		}
		line.WriteString("\n")
		io.WriteString(out, line.String())
	}
	write(header)
	for _, cell := range table {
		write(cell)
	}
}

func renderROMDiagnosis(out io.Writer, result romCheckResult) {
	fmt.Fprintln(out, "\n诊断结论")
	romRule(out)

	restricted := filterROMStatus(result.Channels, "RESTRICTED")
	fmt.Fprintf(out, "1) RESTRICTED（系统拒绝读取）：%d 条\n", len(restricted))
	if len(restricted) == 0 {
		fmt.Fprintln(out, "   这份报告没有被系统拒绝的通道。")
	} else {
		fmt.Fprintln(out, "   "+restrictedAdviceText)
		for _, channel := range restricted {
			detail := ""
			if channel.Errno != nil {
				detail = fmt.Sprintf("errno=%d  ", *channel.Errno)
			}
			if channel.Source != "" {
				detail += "来源 " + channel.Source
			}
			if channel.Reason != "" {
				detail += "  原因 " + channel.Reason
			}
			fmt.Fprintf(out, "   %-40s %s\n", channel.Key, strings.TrimSpace(detail))
		}
	}

	missing := result.NotArchived
	fmt.Fprintf(out, "\n2) NOT_ARCHIVED（缺字段）：%d 条\n", len(missing))
	if len(missing) == 0 {
		fmt.Fprintln(out, "   本字段集定义的通道都在这份报告里。")
	} else {
		fmt.Fprintln(out, "   "+notArchivedAdviceText)
		if len(result.Impact.MissingROM) > 0 {
			fmt.Fprintln(out, "   其中改 ROM 会影响判定的通道缺了这些（照样只代表「没这个字段」）：")
			for _, line := range romKeysByGroup(result.Impact.MissingROM) {
				fmt.Fprintf(out, "     %s\n", line)
			}
		}
		other := len(missing) - len(result.Impact.MissingROM)
		if other > 0 {
			fmt.Fprintf(out, "   其余 %d 条是非判定/运行期通道，缺了不改变身份结论。\n", other)
		}
	}

	available := filterROMStatus(result.Channels, "AVAILABLE")
	fmt.Fprintf(out, "\n3) AVAILABLE（可用）：%d 条，下面写它们在判定里的作用\n", len(available))
	scored := make([]romChannel, 0, len(available))
	for _, channel := range available {
		if romChannelIsCurated(channel.Key) {
			scored = append(scored, channel)
		}
	}
	if len(scored) == 0 {
		fmt.Fprintln(out, "   这份报告里没有进入判定链的可用通道。")
	} else {
		width := 0
		for _, channel := range scored {
			if w := displayWidth(channel.Key); w > width {
				width = w
			}
		}
		if width > 52 {
			width = 52
		}
		for _, channel := range scored {
			pad := width - displayWidth(channel.Key)
			if pad < 1 {
				pad = 1
			}
			fmt.Fprintf(out, "   %s%s%s\n", channel.Key, strings.Repeat(" ", pad), channel.Role)
		}
	}
	if result.Diagnosis.UnscoredAvailable > 0 {
		fmt.Fprintf(out, "   其余 %d 条可用通道不进入判定链（上表已列出，改它们不影响分数）。\n",
			result.Diagnosis.UnscoredAvailable)
	}
}

func renderROMImpact(out io.Writer, impact romImpact) {
	fmt.Fprintln(out, "\nROM 影响面")
	romRule(out)
	fmt.Fprintf(out, "A. 改 ROM（镜像 / 内核 / 设备树 / SELinux 策略）能改的通道：%d 条\n", len(impact.ROM))
	if len(impact.ROM) == 0 {
		fmt.Fprintln(out, "   这份报告没有归档到任何改 ROM 能动的通道。")
	} else {
		width := 0
		for _, entry := range impact.ROM {
			if w := displayWidth(entry.Key); w > width {
				width = w
			}
		}
		for _, entry := range impact.ROM {
			value := entry.DisplayValue
			if value == "" {
				value = "-"
			}
			fmt.Fprintf(out, "   %s%s %-11s %s\n", entry.Key, strings.Repeat(" ", width-displayWidth(entry.Key)),
				entry.Status, truncateForLine(value, 32))
			fmt.Fprintf(out, "   %s%s%s\n", strings.Repeat(" ", width), strings.Repeat(" ", 12), entry.Note)
		}
	}

	fmt.Fprintf(out, "\nB. 改 ROM 不该当身份证据的通道：%d 条\n", len(impact.Runtime))
	if len(impact.Runtime) == 0 {
		fmt.Fprintln(out, "   没有这类通道。")
	} else {
		for _, entry := range impact.Runtime {
			value := entry.DisplayValue
			if value == "" {
				value = "-"
			}
			fmt.Fprintf(out, "   %-46s %-11s %s\n", entry.Key, entry.Status, truncateForLine(value, 28))
		}
		fmt.Fprintln(out, "   说明：display.* 全部通道判定链都不读（刷新率、窗口尺寸、可见显示器还会随采样变化），")
		fmt.Fprintln(out, "         memory.availableRam、电池与网络读数同理——它们描述的是「采样的那一刻」。")
	}
	fmt.Fprintln(out, "\n为什么这个分法对判定重要：")
	fmt.Fprintln(out, "   "+impactWhyText)
	if len(impact.MissingROM) > 0 {
		fmt.Fprintf(out, "\n   本份报告未归档、但属于 A 类的通道有 %d 条，清单见上面「诊断结论」第 2 节。\n",
			len(impact.MissingROM))
	}
	if impact.MissingRuntime > 0 {
		fmt.Fprintf(out, "   另有 %d 条 B 类通道本份报告未归档。\n", impact.MissingRuntime)
	}
}

func renderROMGates(out io.Writer, gates romGates) {
	fmt.Fprintln(out, "\n字段集闸门")
	romRule(out)
	if gates.VerdictAllowed {
		fmt.Fprintln(out, "   结论闸门：字段集 ≥ 24，后台会给出 band。")
	} else {
		fmt.Fprintln(out, "   结论闸门：字段集 < 24，后台拒绝出结论（field_set_too_old）——修法只有换新字段集重采。")
	}
	if gates.EnvironmentJudged {
		fmt.Fprintln(out, "   环境闸门：字段集 ≥ 26，环境维度可判（system.bootQemu 等通道在档）。")
	} else if gates.VerdictAllowed {
		fmt.Fprintln(out, "   环境闸门：字段集 24/25，环境维度记 unknown（field_set_no_environment）；数值分照给。")
	} else {
		fmt.Fprintln(out, "   环境闸门：结论闸门已经拦住了这份报告，不再叠一条环境缺口。")
	}
	for _, note := range gates.Notes {
		fmt.Fprintln(out, "   注："+note)
	}
}

func filterROMStatus(channels []romChannel, status string) []romChannel {
	out := make([]romChannel, 0, 8)
	for _, channel := range channels {
		if channel.Status == status {
			out = append(out, channel)
		}
	}
	return out
}

// romKeysByGroup turns a flat key list into one line per group, so a missing-channel
// list does not consume a screen per channel.
func romKeysByGroup(keys []string) []string {
	grouped := make(map[string][]string, 4)
	order := make([]string, 0, 4)
	for _, key := range keys {
		group, name, _ := strings.Cut(key, ".")
		if _, ok := grouped[group]; !ok {
			order = append(order, group)
		}
		grouped[group] = append(grouped[group], name)
	}
	lines := make([]string, 0, len(order))
	for _, group := range order {
		names := grouped[group]
		sort.Strings(names)
		lines = append(lines, group+": "+strings.Join(names, ", "))
	}
	return lines
}

func truncateForLine(value string, limit int) string {
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	return string(runes[:limit]) + "…"
}

// displayWidth approximates terminal columns: East Asian wide runes count as two. This
// exists so the ASCII columns (STATUS, 来源) line up next to Chinese values, which the
// table would otherwise shift by one column per wide rune.
func displayWidth(text string) int {
	width := 0
	for _, r := range text {
		if r >= 0x1100 && (r <= 0x115F ||
			(r >= 0x2E80 && r <= 0xA4CF) ||
			(r >= 0xAC00 && r <= 0xD7A3) ||
			(r >= 0xF900 && r <= 0xFAFF) ||
			(r >= 0xFE30 && r <= 0xFE6F) ||
			(r >= 0xFF00 && r <= 0xFF60) ||
			(r >= 0xFFE0 && r <= 0xFFE6)) {
			width += 2
			continue
		}
		width++
	}
	return width
}
