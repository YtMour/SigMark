package main

import "strconv"

// firstInvalidParameter 回答「这份报告被哪一条参数卡住了」，只回字段名与状态。
//
// ## 为什么要有它
//
// `invalid_report` 只回一个 400 和一行计数时，排查只能靠猜：猜字段集、猜锚点、
// 猜 key 冲突。2026-12-02 那次连续猜了十几轮，真正的原因（回放脚本往 metrics 里
// 塞了 `value`）一直写在另一行日志里没人看；2026-12-03 这次加字段集 32 后上传被拒，
// 又一次只能从计数反推。
//
// 一次猜错要花掉一整轮采集 + 上传 + 查库。把名字打出来，这类错就从「猜」变成「读」。
//
// ## 为什么只打名字
//
// 值里可能有用户数据（型号、运营商、序列号片段）。定位问题只需要知道是哪一条，
// 不需要知道那条是什么。状态和原因码也给：它们是我们自己的词表，不含用户内容。
//
// 顺序与 valid() 一致：先查整体约束，再逐条。整体约束不合法时返回一个标记名，
// 让「报告头本身有问题」和「某条参数有问题」也能分开。
func firstInvalidParameter(report Report) string {
	if report.SchemaVersion != 4 {
		// 非 4 的 schema 有各自的条数上限与禁用项，逐条检查的语义不同，
		// 这里不做第二次实现，只标出来让人知道该看 schema 而不是看字段。
		return "report.schema=" + strconv.Itoa(report.SchemaVersion)
	}
	maxFields := maxFieldsFor(report.FieldSetVersion)
	if len(report.Parameters) > maxFields {
		return "report.parameterCount=" + strconv.Itoa(len(report.Parameters)) +
			">" + strconv.Itoa(maxFields)
	}
	seen := map[string]bool{}
	for _, field := range report.Parameters {
		key := field.Group + "." + field.Key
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
	return "report.header"
}
