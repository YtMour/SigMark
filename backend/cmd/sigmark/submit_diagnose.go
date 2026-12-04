package main

import "strconv"

// firstInvalidParameter 回答「这份报告被哪一条卡住了」，只回字段名与状态。
//
// ## 为什么要有它
//
// `invalid_report` 只回一个 400 和一行计数时，排查只能靠猜：猜字段集、猜锚点、
// 猜 key 冲突。2026-12-02 那次连续猜了十几轮，真正的原因（回放脚本往 metrics 里
// 塞了 `value`）一直写在另一行日志里没人看。
//
// 一次猜错要花掉一整轮采集 + 上传 + 查库。把名字打出来，这类错就从「猜」变成「读」。
//
// ## 为什么只打名字
//
// 值里可能有用户数据（型号、运营商、序列号片段）。定位问题只需要知道是哪一条，
// 不需要知道那条是什么。状态和原因码也给：它们是我们自己的词表，不含用户内容。
//
// ## 与 valid() 的关系（这一节是维护这本文件的关键）
//
// 这是 valid() 的**第二份实现**，形状上就是风险：两份代码迟早分叉，而分叉的表现是
// 「日志指着一个没问题的字段」——比没有诊断更糟，因为它会把人送到错误的方向。
//
// 所以这里的规则只有一条：**valid() 查的每一类约束，这里都必须有一条对应的分支**。
// 提交前用 TestFirstInvalidParameterMatchesValid 对一遍。它现在覆盖：
//
//	报告头（schema / 各字段格式 / 条数 / 版本互斥）
//	metrics（重复 key、未知 key、状态）
//	参数（重复 key / 单条 valid）
//	覆盖率、时序实验
func firstInvalidParameter(report Report) string {
	if report.SchemaVersion != 4 {
		// 非 4 的 schema 有各自的条数上限与禁用项，逐条检查的语义不同，
		// 这里不做第二次实现，只标出来让人知道该看 schema 而不是看字段。
		return "report.schema=" + strconv.Itoa(report.SchemaVersion)
	}
	// 报告头：逐项比对，**每一项单独一条**。合并成一个 if 只能回答「头有问题」，
	// 而「哪个字段有问题」才是排查要的那句话。
	if !requestPattern.MatchString(report.RequestID) {
		return "report.requestId=" + clip(report.RequestID)
	}
	if !modelPattern.MatchString(report.Model) {
		return "report.model=" + clip(report.Model)
	}
	if !versionPattern.MatchString(report.AppVersion) {
		return "report.appVersion=" + clip(report.AppVersion)
	}
	if report.AndroidAPI < 0 || report.AndroidAPI > 999 {
		return "report.androidApi=" + strconv.Itoa(report.AndroidAPI)
	}
	if report.CapturedAt < 946684800000 || report.CapturedAt >= 4102444800000 {
		return "report.capturedAtEpochMs=" + strconv.FormatInt(report.CapturedAt, 10)
	}
	if !oneOf(report.Network, "wifi", "cellular", "ethernet", "vpn", "none", "other", "unknown") {
		return "report.network=" + clip(report.Network)
	}
	if !oneOf(report.WifiBand, "2.4", "4.9", "5", "6", "60", "unknown") {
		return "report.wifiBand=" + clip(report.WifiBand)
	}
	if !oneOf(report.Radio, "lte", "nr", "iwlan", "other", "unknown") {
		return "report.radio=" + clip(report.Radio)
	}
	if !textValid(report.Feedback, 300) {
		return "report.feedback"
	}
	if !versionPattern.MatchString(report.CollectorVersion) {
		return "report.collectorVersion=" + clip(report.CollectorVersion)
	}
	if report.FieldSetVersion < 2 || report.FieldSetVersion > latestFieldSet {
		return "report.fieldSetVersion=" + strconv.Itoa(report.FieldSetVersion) +
			" (server=" + strconv.Itoa(latestFieldSet) + ")"
	}
	if len(report.Metrics) == 0 || len(report.Metrics) > 6 {
		return "report.metricCount=" + strconv.Itoa(len(report.Metrics))
	}
	maxFields := maxFieldsFor(report.FieldSetVersion)
	if len(report.Parameters) == 0 {
		return "report.parameterCount=0"
	}
	if len(report.Parameters) > maxFields {
		return "report.parameterCount=" + strconv.Itoa(len(report.Parameters)) +
			">" + strconv.Itoa(maxFields)
	}
	if report.FieldSetVersion < 7 && len(report.Parameters) > 160 {
		return "report.parameterCount=" + strconv.Itoa(len(report.Parameters)) + ">160 (fieldSet<7)"
	}
	// metrics：valid() 在这里查重复 key / 未知 key / 状态三件事。
	// 漏掉这一段正是「分叉」的典型——一份只有 metrics 坏掉的报告会被报成
	// report.coverage 或 report.header，指向完全无关的地方。
	seenMetric := map[string]bool{}
	for _, m := range report.Metrics {
		if seenMetric[m.Key] {
			return "metrics." + m.Key + " (duplicate)"
		}
		seenMetric[m.Key] = true
		if !oneOf(m.Key, "system.selinux", "cpu.kernelFull", "network.wifiFrequency",
			"network.internetValidation", "cellular.dataRat", "cellular.cellDiagnostics") {
			return "metrics." + clip(m.Key) + " (unknown)"
		}
		if !stateValid(m.Status, m.Reason) {
			return "metrics." + m.Key + " (status=" + m.Status + ",reason=" + m.Reason + ")"
		}
	}
	seen := map[string]bool{}
	partitions := 0
	for _, field := range report.Parameters {
		key := field.Group + "." + field.Key
		if field.Group == "system" && partitionField.MatchString(field.Key) {
			partitions++
			if partitions > 24 {
				return "report.partitionCount=" + strconv.Itoa(partitions) + ">24"
			}
		}
		if seen[key] {
			return key + " (duplicate)"
		}
		seen[key] = true
		if !field.valid(report.SchemaVersion, report.FieldSetVersion) {
			return key + " (status=" + field.Status + ",reason=" + field.Reason + ")"
		}
	}
	// 参数都合法，剩下的只可能是覆盖率或时序实验那两条整体约束。
	if !validCoverage(report.Coverage, report.Parameters) {
		return "report.coverage"
	}
	if !validTimedExperiment(report.Parameters) {
		return "report.timedExperiment"
	}
	// 走到这里说明 valid() 的某一项这里没覆盖到。这是一个**代码缺陷**，
	// 不是数据缺陷——把它单列出来，否则会混进「报告头有问题」里查不出来。
	return "report.header (unclassified: valid() 有一项这里没覆盖，补分支)"
}

// clip 截断日志里的值片段。诊断只需要「这一行不正常」，不需要它的全部内容，
// 而值里可能有用户数据。24 个字符足够认出形状（比如 "r-1" 或 "NE2213 "）。
func clip(value string) string {
	const limit = 24
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	return string(runes[:limit]) + "…"
}
