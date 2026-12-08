package main

// rom_diagnose.go implements `sigmark romcheck`: the offline reader a custom-ROM team
// runs against one exported report, on a bench with no backend and no database.
//
// Why this exists separately from the server path: every other way to ask "what does
// this ROM expose, what did the OS refuse, and which channels would my edits move?"
// goes through the archive (upload → PostgreSQL → details endpoint). A ROM team
// iterating on an image needs that answer before upload, on a phone that may not even
// be on the network. So this file reads one local JSON file and nothing else: no
// network, no database, no admin token.
//
// Three properties are load-bearing and pinned by tests:
//
//  1. Both wire shapes decode. The upload contract puts Report fields at the top level;
//     the details endpoint wraps the same object in {"report": {...}}. A diagnostic that
//     only ate one of the two would send the operator through the console to find a
//     copy that happens to match.
//  2. A report the upload path would reject is still diagnosed. `romcheck` never calls
//     Report.valid(). "This report is broken" is a finding, not a reason to refuse.
//  3. Channel semantics come from this repository, not from imagination. Every curated
//     sentence is in rom_diagnose_vocabulary.go and cites the rule that reads the key
//     (score.go / device_profile.go / hardware_facts.go), and TestROMChannelSpecsAreRealKeys
//     pins the key list against the field dictionary, so an invented key is a test
//     failure rather than a lie in front of a customer.
//
// The value truncation rule is deliberately asymmetric: the human table cuts at 48
// runes because some values are kilobyte-scale lists (cpu.cpuInfo, cpu.cpufreqTable),
// while --json carries the full archived value plus the truncated form, so a script can
// diff what a person sees against what was actually archived.
//
// 拆分说明（god_module_scan 量出 1152 行 / 33 个函数 / 17 个声明块，"均衡"只是因为
// 没有单个函数特别长）：33 个函数挤在一个文件里，职责必然混杂。按**语义边界**而不是
// 行数切成四份：
//
//   - rom_diagnose.go            入口：参数解析、两种线格式解码、退出码与用法文案
//   - rom_diagnose_vocabulary.go 常量与词汇：通道 role/impact 说明表、三条建议文案
//   - rom_diagnose_findings.go   通道读取与归一化 + 各通道判据组装 + 输出契约类型
//   - rom_diagnose_report.go     人类可读渲染：分段通道表、诊断结论、影响面、字段集闸门
//
// 为什么是这个切法：这四块对"改动风险"的响应完全不同——词汇表改文案、判据改组结论、
// 渲染改排版、入口改参数；它们混在一起时，改一行动机不明的代码要读 1100 行才能确认
// 自己没碰判定口径。前两层被别的文件复用（report_compare.go / rom_diff.go /
// rom_review.go 都用 decodeROMCheckInput / romParamValue / sortROMChannels /
// truncateROMValue，报告比对还用 displayWidth），所以切分只搬文件、签名与执行顺序
// 一字未动：同一包内符号，调用点不需要改。

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
)

const (
	// romCheckVersion is the JSON shape version, bumped whenever a consumer would have
	// to change a field name or a meaning. Stable field names matter more here than
	// anywhere else in the repo: this output is the input of ROM teams' own scripts.
	romCheckVersion    = "sigmark-romcheck/1"
	romCheckInputLimit = 8 << 20 // a real report is <128 KiB; this only stops a runaway file

	romCheckExitOK    = 0
	romCheckExitUsage = 2
	romCheckExitInput = 3
)

const romCheckUsageText = `用法（三选一，都要支持）：
  sigmark romcheck --report <报告JSON文件>
  sigmark romcheck --stdin  < report.json
  sigmark romcheck --report <报告JSON文件> --json

输入支持两种形状：
  · 上传契约本体：顶层就是 fieldSetVersion / parameters / ...
  · 后台详情接口：外面包一层 {"report": { ... }}

只读本地文件；不发网络请求、不连数据库。人类可读输出把超长值截断到 48 字符，
--json 同时给出完整值与截断值。
`

// ---------------------------------------------------------------------------
// Entry point
// ---------------------------------------------------------------------------

func runROMCheck(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("romcheck", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() { fmt.Fprint(stderr, romCheckUsageText) }
	reportPath := flags.String("report", "", "本地报告 JSON 文件路径")
	fromStdin := flags.Bool("stdin", false, "从标准输入读取报告 JSON")
	asJSON := flags.Bool("json", false, "输出结构化 JSON")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return romCheckExitOK
		}
		return romCheckExitUsage
	}
	if flags.NArg() > 0 {
		fmt.Fprintf(stderr, "romcheck: 多余的参数 %q\n%s", flags.Arg(0), romCheckUsageText)
		return romCheckExitUsage
	}
	if (*reportPath != "") == *fromStdin {
		fmt.Fprintf(stderr, "romcheck: --report 与 --stdin 必须二选一\n%s", romCheckUsageText)
		return romCheckExitUsage
	}
	var (
		data   []byte
		source string
		err    error
	)
	if *fromStdin {
		source = "stdin"
		data, err = io.ReadAll(io.LimitReader(stdin, romCheckInputLimit))
	} else {
		source = *reportPath
		data, err = os.ReadFile(*reportPath)
	}
	if err != nil {
		fmt.Fprintf(stderr, "romcheck: 读不到输入：%v\n", err)
		return romCheckExitInput
	}
	if len(data) > romCheckInputLimit {
		fmt.Fprintf(stderr, "romcheck: 输入超过 %d 字节，拒绝读取\n", romCheckInputLimit)
		return romCheckExitInput
	}
	report, shape, err := decodeROMCheckInput(data)
	if err != nil {
		fmt.Fprintf(stderr, "romcheck: 不是可识别的报告 JSON：%v\n", err)
		return romCheckExitInput
	}
	result := diagnoseROM(report, shape, source)
	if *asJSON {
		encoder := json.NewEncoder(stdout)
		encoder.SetIndent("", "  ")
		encoder.SetEscapeHTML(false)
		if err := encoder.Encode(result); err != nil {
			fmt.Fprintf(stderr, "romcheck: 输出失败：%v\n", err)
			return romCheckExitInput
		}
		return romCheckExitOK
	}
	renderROMCheckHuman(stdout, result)
	return romCheckExitOK
}

// decodeROMCheckInput accepts both wire shapes. It deliberately does not use
// decodeStrict: a report with an unknown extra field is still diagnosable, and the
// upload path's own strictness must not be re-litigated here.
//
// A UTF-8 BOM is stripped first: on Windows the tool's own users save these files from
// an editor, and an editor-added BOM is not a broken report. (json.Unmarshal rejects the
// BOM with a confusing "invalid character 'ï'", which is exactly the kind of message
// that sends someone to the wrong problem.)
//
// 为什么留在入口文件：它是"输入"这一侧的边界。放进判据文件会把"这份 JSON 到底算不算
// 报告"和"这份报告算成什么结论"混成一件事，而这两件事的失败方式完全不同。
func decodeROMCheckInput(data []byte) (Report, string, error) {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	var top map[string]json.RawMessage
	if err := json.Unmarshal(data, &top); err != nil {
		return Report{}, "", err
	}
	if top == nil {
		return Report{}, "", errors.New("顶层不是 JSON 对象")
	}
	if raw, wrapped := top["report"]; wrapped {
		if string(raw) == "null" {
			return Report{}, "", errors.New(`{"report":null} 里没有报告`)
		}
		var report Report
		if err := json.Unmarshal(raw, &report); err != nil {
			return Report{}, "", fmt.Errorf("report 字段：%w", err)
		}
		return report, "detail", nil
	}
	// The App's own "export" button writes DeviceInfo.toJson — a local snapshot whose
	// top level is schemaVersion/collectorVersion/sections/items, not the upload
	// contract. Decoding it as a Report yields zero parameters, and a zero-parameter
	// report reads as "this ROM exposes nothing", which is the opposite of the truth.
	// Naming the mistake here is cheaper than letting someone conclude their ROM is
	// empty because they exported the wrong screen.
	if _, snapshot := top["sections"]; snapshot {
		return Report{}, "", errors.New("这是 App 的本机快照导出（顶层是 sections/items），不是上传契约；" +
			`请改用后台报告导出的 ZIP（每个文件是 {"report":{…}} 详情形状）或上传契约本体`)
	}
	var report Report
	if err := json.Unmarshal(data, &report); err != nil {
		return Report{}, "", err
	}
	return report, "report", nil
}
