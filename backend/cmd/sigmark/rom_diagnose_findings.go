package main

// rom_diagnose_findings.go 是 romcheck 的**判据侧**：把归档行读成通道、把通道算成结论，
// 以及那份 --json 输出契约的类型定义。
//
// 为什么类型也在这里：这些结构体不是"排版用的视图"，而是判据的产物——每一个字段都由
// 某条判据或某个门（buildROMVerdict / buildROMGates）填出来，字段名一变，ROM 团队的脚本
// 就断。把它们和渲染放在一起，会让"改了渲染顺手改了 JSON 契约"变成一件顺手的事。
//
// 为什么读取与归一化和结论组装同文件：这两半之间只有 channel 切片一处接口，拆成两文件
// 只会让人在两处之间来回跳；真正该分开的是"算"和"给人看"（后者见 rom_diagnose_report.go）。
//
// 判据顺序即语义：diagnoseROM 里 archived → notArchived → totals → impact → verdict →
// gates → diagnosis 的先后不能动——status 归一化在计数之前，impact 在 totals 之后读
// Unexpected，闸门读的是未归一化的 report.FieldSetVersion。这里逐字搬运，一行未改。

import (
	"fmt"
	"sort"
	"strings"
)

// ---------------------------------------------------------------------------
// Output model
// ---------------------------------------------------------------------------

type romCheckInput struct {
	Shape  string `json:"shape"`
	Source string `json:"source,omitempty"`
}

type romCheckHeader struct {
	Model             string `json:"model"`
	Device            string `json:"device,omitempty"`
	AndroidAPI        int    `json:"androidApi,omitempty"`
	SchemaVersion     int    `json:"schemaVersion"`
	FieldSetVersion   int    `json:"fieldSetVersion"`
	FieldSetCarried   bool   `json:"fieldSetCarried"`
	CapturedAtEpochMs int64  `json:"capturedAtEpochMs,omitempty"`
	AppVersion        string `json:"appVersion,omitempty"`
	CollectorVersion  string `json:"collectorVersion,omitempty"`
	Network           string `json:"network,omitempty"`
}

type romChannel struct {
	Group        string  `json:"group"`
	Key          string  `json:"key"`
	Status       string  `json:"status"`
	Value        *string `json:"value,omitempty"` // full archived value; never truncated
	DisplayValue string  `json:"displayValue,omitempty"`
	Truncated    bool    `json:"truncated,omitempty"`
	Source       string  `json:"source,omitempty"`
	Reason       string  `json:"reason,omitempty"`
	Errno        *int    `json:"errno,omitempty"`
	Role         string  `json:"role"`
	Impact       string  `json:"impact,omitempty"` // only set for archived channels
	ImpactNote   string  `json:"impactNote,omitempty"`
	// RomClassified is set on NOT_ARCHIVED rows: an absent channel is still a channel
	// the ROM team cares about, but it must never be counted as one of the channels
	// this ROM exposes, and it is not one of the impact groups.
	RomClassified bool `json:"romClassified,omitempty"`
	SinceFieldSet int  `json:"sinceFieldSet,omitempty"`
}

type romTotals struct {
	Archived    int `json:"archived"`
	Available   int `json:"available"`
	Restricted  int `json:"restricted"`
	Unavailable int `json:"unavailable"`
	Error       int `json:"error"`
	Other       int `json:"other"`
	Expected    int `json:"expected"`
	NotArchived int `json:"notArchived"`
	// Unexpected counts archived keys this field set does not define: a report from a
	// newer app, or a dynamic row. Named rather than dropped, because "the dictionary
	// doesn't know this key" is a fact worth seeing.
	Unexpected int `json:"unexpected"`
}

type romVerdict struct {
	Exposed    int    `json:"exposed"`
	Expected   int    `json:"expectedChannels"`
	Restricted int    `json:"restricted"`
	NotAsked   int    `json:"notArchived"`
	Sentence   string `json:"sentence"`
}

type romGates struct {
	VerdictAllowed      bool     `json:"verdictAllowed"`
	EnvironmentJudged   bool     `json:"environmentJudged"`
	ReportFieldSetAhead bool     `json:"reportFieldSetAhead"`
	UndecidedReasons    []string `json:"undecidedReasons,omitempty"`
	Notes               []string `json:"notes,omitempty"`
}

type romImpactEntry struct {
	Group        string `json:"group"`
	Key          string `json:"key"`
	Status       string `json:"status"`
	DisplayValue string `json:"displayValue,omitempty"`
	Note         string `json:"note"`
}

type romImpact struct {
	ROM     []romImpactEntry `json:"rom"`
	Runtime []romImpactEntry `json:"runtime"`
	// MissingROM names ROM-classified channels this report does not carry. They are
	// published apart from the two groups on purpose: a missing channel proves nothing
	// about the device, so it must not be read as "this ROM exposes it".
	MissingROM     []string `json:"missingRomClassified,omitempty"`
	MissingRuntime int      `json:"missingRuntimeClassified,omitempty"`
	Why            string   `json:"why"`
}

type romDiagnosis struct {
	RestrictedAdvice   string   `json:"restrictedAdvice"`
	NotArchivedAdvice  string   `json:"notArchivedAdvice"`
	MissingRomChannels []string `json:"missingRomChannels,omitempty"`
	UnscoredAvailable  int      `json:"unscoredAvailableChannels"`
}

type romCheckResult struct {
	Version     string         `json:"version"`
	Input       romCheckInput  `json:"input"`
	Report      romCheckHeader `json:"report"`
	Totals      romTotals      `json:"totals"`
	Verdict     romVerdict     `json:"verdict"`
	Gates       romGates       `json:"gates"`
	Channels    []romChannel   `json:"channels"`
	NotArchived []romChannel   `json:"notArchivedChannels"`
	Impact      romImpact      `json:"impact"`
	Diagnosis   romDiagnosis   `json:"diagnosis"`
}

// ---------------------------------------------------------------------------
// Reading one archived row into a channel
// ---------------------------------------------------------------------------

func romChannelFromParameter(parameter Parameter, field dictionaryField) romChannel {
	key := parameter.Group + "." + parameter.Key
	channel := romChannel{
		Group:  parameter.Group,
		Key:    key,
		Status: normalizeROMStatus(parameter.Status),
		Source: parameter.Source,
		Reason: parameter.Reason,
		Errno:  parameter.Errno,
		Role:   romChannelRole(key),
	}
	channel.Impact, channel.ImpactNote = romChannelImpact(key)
	channel.SinceFieldSet = field.SinceFieldSet
	if parameter.Value != nil {
		value := *parameter.Value
		channel.Value = &value
		channel.DisplayValue, channel.Truncated = truncateROMValue(value)
	}
	return channel
}

func normalizeROMStatus(status string) string {
	switch status {
	case "AVAILABLE", "RESTRICTED", "UNAVAILABLE", "ERROR":
		return status
	case "":
		return "UNKNOWN"
	}
	return status
}

// expectedROMFields answers "what should be in a report of this schema and field set?".
// It is the same gating the dossier uses: MinSchema is when the key first existed on the
// wire, SinceFieldSet is when it was added. An absent row inside that envelope is
// NOT_ARCHIVED; a key outside it is not a gap at all (a field set 20 report legitimately
// has no cpu.cpuCapacity).
func expectedROMFields(schemaVersion, fieldSetVersion int) []dictionaryField {
	fields := dictionary()
	out := make([]dictionaryField, 0, len(fields))
	for _, field := range fields {
		if schemaVersion < field.MinSchema {
			continue
		}
		if field.SinceFieldSet > fieldSetVersion {
			continue
		}
		out = append(out, field)
	}
	return out
}

func romParamValue(parameters []Parameter, key string) string {
	for _, parameter := range parameters {
		if parameter.Group+"."+parameter.Key != key {
			continue
		}
		if parameter.Status != "AVAILABLE" || parameter.Value == nil {
			return ""
		}
		return strings.TrimSpace(*parameter.Value)
	}
	return ""
}

// ---------------------------------------------------------------------------
// Analysis
// ---------------------------------------------------------------------------

func diagnoseROM(report Report, shape, source string) romCheckResult {
	result := romCheckResult{
		Version: romCheckVersion,
		Input:   romCheckInput{Shape: shape, Source: source},
		Report: romCheckHeader{
			Model:             report.Model,
			AndroidAPI:        report.AndroidAPI,
			SchemaVersion:     report.SchemaVersion,
			FieldSetVersion:   report.FieldSetVersion,
			FieldSetCarried:   report.SchemaVersion >= 4,
			CapturedAtEpochMs: report.CapturedAt,
			AppVersion:        report.AppVersion,
			CollectorVersion:  report.CollectorVersion,
			Network:           report.Network,
		},
	}
	if device := romParamValue(report.Parameters, "system.device"); device != "" {
		result.Report.Device = device
	}
	if result.Report.Model == "" {
		result.Report.Model = romParamValue(report.Parameters, "system.model")
	}

	expected := expectedROMFields(report.SchemaVersion, report.FieldSetVersion)
	expectedIndex := make(map[string]dictionaryField, len(expected))
	for _, field := range expected {
		expectedIndex[field.Key] = field
	}

	archived := make([]romChannel, 0, len(report.Parameters))
	present := make(map[string]bool, len(report.Parameters))
	for _, parameter := range report.Parameters {
		key := parameter.Group + "." + parameter.Key
		present[key] = true
		archived = append(archived, romChannelFromParameter(parameter, expectedIndex[key]))
	}
	sortROMChannels(archived)

	notArchived := make([]romChannel, 0, len(expected))
	for _, field := range expected {
		if present[field.Key] {
			continue
		}
		group, _, _ := strings.Cut(field.Key, ".")
		impact, _ := romChannelImpact(field.Key)
		notArchived = append(notArchived, romChannel{
			Group:         group,
			Key:           field.Key,
			Status:        romStatusNotArchived,
			Role:          romChannelRole(field.Key),
			RomClassified: impact == romImpactROM,
			SinceFieldSet: field.SinceFieldSet,
		})
	}
	sortROMChannels(notArchived)

	totals := romTotals{
		Archived:    len(archived),
		Expected:    len(expected),
		NotArchived: len(notArchived),
	}
	for _, channel := range archived {
		switch channel.Status {
		case "AVAILABLE":
			totals.Available++
		case "RESTRICTED":
			totals.Restricted++
		case "UNAVAILABLE":
			totals.Unavailable++
		case "ERROR":
			totals.Error++
		default:
			totals.Other++
		}
		if _, known := expectedIndex[channel.Key]; !known &&
			!strings.HasPrefix(channel.Key, "system.partition_") {
			totals.Unexpected++
		}
	}
	result.Totals = totals
	result.Channels = archived
	result.NotArchived = notArchived
	result.Impact = buildROMImpact(archived, notArchived)
	result.Verdict = buildROMVerdict(totals)
	result.Gates = buildROMGates(report, totals)
	result.Diagnosis = buildROMDiagnosis(archived, notArchived, totals)
	return result
}

func buildROMImpact(archived, notArchived []romChannel) romImpact {
	impact := romImpact{ROM: []romImpactEntry{}, Runtime: []romImpactEntry{}, Why: impactWhyText}
	for _, channel := range archived {
		entry := romImpactEntry{Group: channel.Group, Key: channel.Key, Status: channel.Status,
			DisplayValue: channel.DisplayValue, Note: channel.ImpactNote}
		if channel.Impact == romImpactROM {
			impact.ROM = append(impact.ROM, entry)
		} else {
			impact.Runtime = append(impact.Runtime, entry)
		}
	}
	for _, channel := range notArchived {
		if channel.RomClassified {
			impact.MissingROM = append(impact.MissingROM, channel.Key)
		} else {
			impact.MissingRuntime++
		}
	}
	return impact
}

func buildROMVerdict(totals romTotals) romVerdict {
	verdict := romVerdict{
		Exposed:    totals.Available,
		Expected:   totals.Expected,
		Restricted: totals.Restricted,
		NotAsked:   totals.NotArchived,
		Sentence:   fmt.Sprintf("这颗 ROM 暴露了 %d/%d 个通道", totals.Available, totals.Expected),
	}
	var extras []string
	if totals.Restricted > 0 {
		extras = append(extras, fmt.Sprintf("其中 %d 条被系统拒绝", totals.Restricted))
	}
	if totals.NotArchived > 0 {
		extras = append(extras, fmt.Sprintf("%d 条本份报告未上报", totals.NotArchived))
	}
	if totals.Unexpected > 0 {
		extras = append(extras, fmt.Sprintf("%d 条不在本字段集里（可能来自更新的 App）", totals.Unexpected))
	}
	if len(extras) > 0 {
		verdict.Sentence += "（" + strings.Join(extras, "，") + "）"
	}
	return verdict
}

// buildROMGates mirrors score.go's field-set gates exactly — including the part that is
// easy to get wrong: the environment gate does not stack on top of the verdict gate,
// because one older gate already explains the whole report and the fix is the same.
func buildROMGates(report Report, totals romTotals) romGates {
	gates := romGates{ReportFieldSetAhead: report.FieldSetVersion > latestFieldSet}
	fieldSet := report.FieldSetVersion
	switch {
	case fieldSet < minFieldSetForVerdict:
		gates.VerdictAllowed = false
		gates.EnvironmentJudged = false
		gates.UndecidedReasons = append(gates.UndecidedReasons, scoreUndecidedFieldSetTooOld)
	case fieldSet < minFieldSetForEnvironment:
		gates.VerdictAllowed = true
		gates.EnvironmentJudged = false
		gates.UndecidedReasons = append(gates.UndecidedReasons, scoreUndecidedFieldSetNoEnvironment)
	default:
		gates.VerdictAllowed = true
		gates.EnvironmentJudged = true
	}
	if report.SchemaVersion < 4 {
		gates.Notes = append(gates.Notes, "schemaVersion < 4 的报告不携带 fieldSetVersion，字段集按未携带处理。")
	}
	if report.SchemaVersion < 2 {
		gates.Notes = append(gates.Notes, "schemaVersion < 2 的报告只有 metrics，没有参数通道。")
	}
	if gates.ReportFieldSetAhead {
		gates.Notes = append(gates.Notes,
			fmt.Sprintf("报告字段集 %d 比本二进制（%d）新：未上报清单按 %d 计算，结论仅供参考。",
				fieldSet, latestFieldSet, latestFieldSet))
	}
	if totals.Unexpected > 0 {
		gates.Notes = append(gates.Notes,
			fmt.Sprintf("有 %d 条归档通道不在本二进制的字段字典里，未计入未上报统计。", totals.Unexpected))
	}
	return gates
}

func buildROMDiagnosis(archived, notArchived []romChannel, totals romTotals) romDiagnosis {
	diagnosis := romDiagnosis{
		RestrictedAdvice:   restrictedAdviceText,
		NotArchivedAdvice:  notArchivedAdviceText,
		MissingRomChannels: []string{},
	}
	unscored := 0
	for _, channel := range archived {
		if channel.Status == "AVAILABLE" && !romChannelIsCurated(channel.Key) {
			unscored++
		}
	}
	diagnosis.UnscoredAvailable = unscored
	for _, channel := range notArchived {
		if channel.RomClassified {
			diagnosis.MissingRomChannels = append(diagnosis.MissingRomChannels, channel.Key)
		}
	}
	return diagnosis
}

// sortROMChannels keeps groups in the archive's own display order (dossierGroups), then
// sorts keys inside the group. Unknown groups go last, alphabetically.
func sortROMChannels(channels []romChannel) {
	rank := func(group string) int {
		for i, candidate := range dossierGroups {
			if candidate == group {
				return i
			}
		}
		return len(dossierGroups)
	}
	sort.SliceStable(channels, func(i, j int) bool {
		if left, right := rank(channels[i].Group), rank(channels[j].Group); left != right {
			return left < right
		}
		if channels[i].Group != channels[j].Group {
			return channels[i].Group < channels[j].Group
		}
		return channels[i].Key < channels[j].Key
	})
}

// truncateROMValue returns the display form and whether it was cut. Truncation is by
// rune, not byte: cpu.cpuInfo and cpu.cpufreqTable are the fields that need it, and they
// are ASCII, but a value must never be split mid-character.
func truncateROMValue(value string) (string, bool) {
	single := strings.Map(func(r rune) rune {
		switch r {
		case '\n', '\r', '\t':
			return ' '
		}
		return r
	}, value)
	runes := []rune(single)
	if len(runes) <= romValueDisplayLimit {
		return single, false
	}
	return string(runes[:romValueDisplayLimit]) + "…", true
}
