// 判定链的工具层：轴内小函数、原因码排序、basis 分类、参数读取。
//
// 从 score.go 拆出。这些函数被三根轴以及 authenticity.go / report_compare.go 共用，
// 留在轴文件里会让人误以为它们只服务某根轴；集中到一处后，「改工具」与「改判据」
// 是两次可以分开评审的改动，而不是同一段 3667 行里的又一次编辑。
package main

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

func dedupeStrings(values []string) []string {
	if len(values) < 2 {
		return values
	}
	out := values[:1]
	for _, value := range values[1:] {
		if value != out[len(out)-1] {
			out = append(out, value)
		}
	}
	return out
}

func scoreLabelByCode(labels []profileLabel, code string) (profileLabel, bool) {
	for _, label := range labels {
		if label.Code == code {
			return label, true
		}
	}
	return profileLabel{Code: code, State: "insufficient"}, false
}

// R1: a deduction may only cite rows that were actually archived. Available rows
// are preferred; a label with no readable row still cites its real keys so the
// reviewer can open the report and see why nothing was measurable.
func scoreAvailableKeys(label profileLabel) []string {
	keys := []string{}
	for _, row := range label.Evidence {
		if row.Status == "AVAILABLE" && strings.TrimSpace(row.Value) != "" &&
			!strings.EqualFold(strings.TrimSpace(row.Value), "unknown") {
			keys = append(keys, row.Key)
		}
	}
	if len(keys) == 0 {
		for _, row := range label.Evidence {
			keys = append(keys, row.Key)
		}
	}
	return keys
}

// hardwareConflictKeys names the evidence rows that actually took part in a
// HARDWARE_CHANNEL_CONFLICT, instead of every row that happened to be readable.
//
// H9: the 30-point line used to cite scoreAvailableKeys(hardware) — all ten archived
// rows — so 17/75 reports shared system.device with MODEL_CODENAME_CONFLICT and read as
// if the two findings were about the same channel. `Keys` is the report's public
// "which fields participated in this judgement" contract; a row that merely answered
// is not a participant. One basis maps to the measured row(s) that produced it.
//
// The declared side (system.socModel) is deliberately not added. It is the same field
// for every channel, so adding it back would recreate the overlap this function exists
// to remove; the deduction detail already starts with the basis names.
//
// The RAM channel is special: only rows that were parsed into a usable size took part
// in the dispersion comparison. A row that answered with `not-a-size` is a separate
// UNPARSEABLE gap, not a participant here.
func hardwareConflictKeys(label profileLabel, conflictBasis []string) []string {
	wanted := map[string]bool{}
	for _, basis := range conflictBasis {
		switch {
		case basis == "ram_dispersion":
			for _, key := range []string{"memory.totalRam", "memory.physicalRam", "memory.kernelMemTotal"} {
				wanted[key] = true
			}
		case basis == "cpu_core_set":
			wanted["cpu.cpuParts"] = true
		case basis == "gpu_family":
			wanted["runtime.glesRenderer"] = true
		case basis == "cpu_capacity_mismatch":
			wanted["cpu.cpuCapacity"] = true
		case basis == "cma_total_mismatch":
			wanted["memory.cmaTotal"] = true
		case basis == "kernel_projection":
			wanted[kernelProvenanceParameter] = true
		case basis == "file_identity_inconsistent":
			wanted[fileIntegrityParameter] = true
		case strings.HasPrefix(basis, "foreign_policy:"):
			wanted[selinuxVendorParameter] = true
		case strings.HasPrefix(basis, "foreign_profile:"):
			// Foreign-profile is priced by its own 30-point branch, but keep the mapping
			// complete: a future caller that prices a mixed label must not silently drop
			// the channel it knows about.
			wanted[strings.TrimPrefix(basis, "foreign_profile:")] = true
		}
	}
	keys := []string{}
	for _, row := range label.Evidence {
		if !wanted[row.Key] {
			continue
		}
		if row.Status != "AVAILABLE" || strings.TrimSpace(row.Value) == "" ||
			strings.EqualFold(strings.TrimSpace(row.Value), "unknown") {
			continue
		}
		if row.Key == "memory.totalRam" || row.Key == "memory.physicalRam" || row.Key == "memory.kernelMemTotal" {
			value, ok := gibValue(row.Value)
			if !ok || value <= 0.5 {
				continue
			}
		}
		keys = append(keys, row.Key)
	}
	if len(keys) == 0 {
		// A priced deduction must never cite zero fields (R1). This arm is only reachable
		// if a new basis is added to conflictBasisOf without a mapping here; the broad
		// fallback is ugly, but a naked number is worse.
		return scoreAvailableKeys(label)
	}
	return keys
}

func scoreEvidenceSummary(label profileLabel, keys []string) string {
	wanted := map[string]bool{}
	for _, key := range keys {
		wanted[key] = true
	}
	parts := []string{}
	for _, row := range label.Evidence {
		if !wanted[row.Key] || row.Status != "AVAILABLE" || row.Value == "" {
			continue
		}
		parts = append(parts, row.Key+"="+summarizeEvidenceValue(row.Key, row.Value))
	}
	return strings.Join(parts, "；")
}

// evidenceValueCap 是扣分明细里单个值的最大长度（按 rune 计）。
//
// 为什么必须截断：扣分明细会被前端渲染、被导出成证据包、被智能体整段读。
// 一条 5 KB 的证书链、一条 270 字符的内核身份串原样塞进去，结果是
// 「明细里全是一段十六进制」而真正的结论被淹掉。明细的作用是指出**是哪条通道**，
// 不是复述那条通道的全部内容。
const evidenceValueCap = 96

// summarizeEvidenceValue 把一条证据值压成一句「看得出是什么、看得出不一样」的短语。
//
// 二进制/结构化字段各有一套压法，因为它们要表达的东西不同：
//   - 证书链：只报 base64 长度。内容无法在明细里读，长度足以区分不同采集。
//   - 内核身份：报第一组探针的路径与判定所需的关键数（dev/ino/size/blocks），
//     而不是五个探针拼起来的整串。
//   - 策略指纹：报 files/bytes 与命中最多的两个 token，那是结论的依据。
//   - 其余：按 evidenceValueCap 截断。
func summarizeEvidenceValue(key, value string) string {
	switch key {
	case "environment.attestationChain":
		return "<" + strconv.Itoa(len(value)) + " 字符的证书链>"
	case "environment.kernelProvenance":
		// 只报第一组：明细要说的是「哪个文件不对」，不是「五个都不对」。
		first := value
		if index := strings.IndexByte(value, ';'); index >= 0 {
			first = value[:index]
		}
		return truncateRunes(first, evidenceValueCap)
	case "environment.selinuxVendorEvidence":
		// 只报「读了什么、命中了什么」，不报那一长串零。
		//
		// 原样截断的版本里，96 个字符刚好装下 files/bytes 和前几个词，
		// 阅读时看到的是 `tensor=0;qti=0;adreno=0;msm=0;kalama=0;mtk=…`——
		// 全是没有命中的词，而结论恰恰是「命中的那些」。摘要要按结论排，不按词表排。
		reading := parseSelinuxVendor(value)
		if !reading.Parsed {
			return "<策略指纹解析失败>"
		}
		parts := []string{"files=" + strconv.Itoa(reading.Files), "bytes=" + strconv.Itoa(reading.Bytes)}
		hit := 0
		for _, token := range selinuxVendorTokens {
			if reading.Counts[token] > 0 {
				parts = append(parts, token+"="+strconv.Itoa(reading.Counts[token]))
				hit++
			}
		}
		if hit == 0 {
			parts = append(parts, "无厂商词命中")
		}
		return truncateRunes(strings.Join(parts, " "), evidenceValueCap)
	}
	if len(value) > evidenceValueCap {
		return truncateRunes(value, evidenceValueCap) + "…"
	}
	return value
}

// R4: every row that could not answer becomes a named gap on the axis, carrying the
// archived status as the reason so the client can distinguish "not collected" from
// "collected but rejected".
// scoreUnreadableKeys returns only the evidence rows that could not be read. Unlike
// scoreUndeterminedFor it never falls back to the readable keys, so it can be used on a
// label that already fired: a hit still has gaps worth naming, and §5.1 requires them.
func scoreUnreadableKeys(label profileLabel) ([]string, string) {
	keys := []string{}
	reason := ""
	for _, row := range label.Evidence {
		if row.Status == "AVAILABLE" && strings.TrimSpace(row.Value) != "" &&
			!strings.EqualFold(strings.TrimSpace(row.Value), "unknown") {
			continue
		}
		keys = append(keys, row.Key)
		reason = scoreReasonRank(row.Status, reason)
	}
	if reason == "" && len(keys) > 0 {
		reason = "UNAVAILABLE"
	}
	return keys, reason
}

func scoreUndeterminedFor(axis string, label profileLabel) scoreUndetermined {
	gap := scoreUndetermined{Axis: axis, Keys: []string{}}
	reason := ""
	for _, row := range label.Evidence {
		if row.Status == "AVAILABLE" && strings.TrimSpace(row.Value) != "" &&
			!strings.EqualFold(strings.TrimSpace(row.Value), "unknown") {
			continue
		}
		gap.Keys = append(gap.Keys, row.Key)
		reason = scoreReasonRank(row.Status, reason)
	}
	if len(gap.Keys) == 0 {
		gap.Keys = scoreAvailableKeys(label)
	}
	if reason == "" {
		reason = "UNAVAILABLE"
	}
	gap.Reason = reason
	return gap
}

// basisKeys returns the evidence rows named by a basis prefix, in evidence order so the
// output is deterministic.
func basisKeys(label profileLabel, prefix string) []string {
	named := map[string]bool{}
	for _, basis := range label.Basis {
		if key, ok := strings.CutPrefix(basis, prefix); ok {
			named[key] = true
		}
	}
	keys := []string{}
	for _, row := range label.Evidence {
		if named[row.Key] {
			keys = append(keys, row.Key)
		}
	}
	return keys
}

// profileUnsetKeys returns the evidence rows whose channel the registry left unset, in
// evidence order so the output is deterministic.
//
// It delegates to basisKeys rather than keeping a second copy of the walk: the two questions
// ("registry has no expectation" and "device answered unreadably") differ only in their
// prefix, and two hand-maintained copies of an evidence-order walk drift the moment one of
// them gains a tie-break rule the other does not have.
func profileUnsetKeys(label profileLabel) []string {
	return basisKeys(label, "profile_unset:")
}

// policyUndecidedGaps 把「读了但没能下结论」的几种状态变成缺口。
//
// 不合并成一条：四者的建议动作不同（补采 / 换判据 / 补登记表），合并会让人去做无用功。
//
// ## 为什么必须有一条 unregistered 的缺口
//
// 声明 SoC 没有登记时，`hardwareFactsLabel` 会把每一条实测通道都记成
// `unregistered_soc:<字段名>` 并塞进 unset。以前这条 unset 既不进矛盾清单
// （正确）也不进缺口清单（**错误**），于是「这颗 SoC 我们根本没有参照值」
// 这件事在报告上一个字都没有——一份没有任何缺口的报告，读者只会得出
// 「都查过了、没问题」。
//
// 这与 PROFILE_UNSET 不是同一件事，修法也不同：
//   - unregistered：`socProfiles` 里**没有这颗 SoC 的条目**，要新增一条；
//   - profile_unset：条目**在**，但其中某个期望值留空（例如 sdm845 的 capacities），
//     要往已有条目里补字段。
//
// 把两者合成一句「该补登记表」会让人去改错的地方。
func policyUndecidedGaps(axis string, label profileLabel) []scoreUndetermined {
	out := []scoreUndetermined{}
	if keys := basisKeys(label, "unregistered_soc:"); len(keys) > 0 {
		out = append(out, scoreUndetermined{Axis: axis, Keys: keys,
			Reason: scoreReasonSocUnregistered, Detail: socUnregisteredDetail(label)})
	}
	if keys := basisKeys(label, "below_attribution_floor:"); len(keys) > 0 {
		out = append(out, scoreUndetermined{Axis: axis, Keys: keys,
			Reason: scoreReasonBelowAttributionFloor})
	}
	if keys := basisKeys(label, "ambiguous_tokens:"); len(keys) > 0 {
		out = append(out, scoreUndetermined{Axis: axis, Keys: keys,
			Reason: scoreReasonAmbiguousPolicyTokens})
	}
	if keys := basisKeys(label, "probe_failed:"); len(keys) > 0 {
		out = append(out, scoreUndetermined{Axis: axis, Keys: keys,
			Reason: scoreReasonProbeFailed})
	}
	if keys := basisKeys(label, "probe_skipped:"); len(keys) > 0 {
		out = append(out, scoreUndetermined{Axis: axis, Keys: keys,
			Reason: scoreReasonProbeSkipped,
			Detail: "探针没跑：这个内核版本没有这些伪文件（采集端对跳过的探针各记一条 ~path 在串尾）。" +
				"核对过的探针照旧给结论；这几条重采没用，查内核版本与 SELinux 策略才有用。"})
	}
	return out
}

// socUnregisteredDetail is the sentence SOC_UNREGISTERED carries when the same report
// has already identified a registered chip through FOREIGN_PROFILE.
//
// H8: 24/75 reports said both「没有可对照的基准」(this gap's generic label) and
// 「实测 … 与已登记 SoC gs101 的画像值一致」(the 30-point deduction). Both statements
// were true — the declared name really is absent from socProfiles, and the measured
// profile really does match gs101 — but read together they accuse the report of
// contradicting itself. The reason and keys must not move: the frontend keys its label
// table and its reason vocabulary off the reason code. So the correction travels in
// Detail, and only reports that can actually name the chip get it.
//
// Empty means "use the generic SOC_UNREGISTERED label": when no foreign profile named a
// chip, the registry is the limit and there is nothing to correct.
func socUnregisteredDetail(label profileLabel) string {
	chip := foreignProfileChip(label)
	if chip == "" {
		return ""
	}
	declared := labelEvidenceValue(label, "system.socModel")
	subject := "声明的 SoC"
	if declared != "" {
		subject = "system.socModel=" + declared
	}
	return subject + " 不在登记表里；但实测画像匹配 " + socDisplayName(chip) +
		"（见 FOREIGN_PROFILE），所以不是「无基准」，而是「声明名与实测画像不一致」"
}

// scoreReasonRank keeps the most specific status when a label has several gaps:
// a rejected read explains more than a field the client never sent.
//
// ## 为什么 AVAILABLE 必须在这里被当成「没有原因」
//
// 缺口的原因是**为什么没读到**，而 AVAILABLE 的意思正好相反：读到了。
// 但它在两种情况下会混进来：
//
//   - 证据行的 Status 是 AVAILABLE，Value 却是空串或 "unknown"
//     （`scoreUndeterminedFor` / `scoreUnreadableKeys` 的跳过条件只放过「有值」的行，
//     所以这种行会进入缺口，然后带着 AVAILABLE 参与排队）；
//   - rank 表里没有 AVAILABLE，查出来是 0，与 rank[""] 相等，
//     而判据是 `rank[status] >= rank[current]`，于是 AVAILABLE 覆盖了空串。
//
// 结果是缺口里出现 `reason: "AVAILABLE"` —— 一个既不是四态、也不是任何记账码的词。
// 前端 reasonLabels 没有它，操作员看到的是原始英文，而且语义正好相反
// （「缺口的原因是：读到了」）。
//
// 所以这里把 AVAILABLE 归一成空，让调用方的 `reason == ""` 兜底把 UNAVAILABLE 填上。
// 归一放在**这一个函数**里，而不是在三个调用方各补一句：那三处都已经有
// `if reason == ""` 的兜底，缺的只是「AVAILABLE 不算原因」这一个前提。
func scoreReasonRank(status, current string) string {
	if status == "AVAILABLE" {
		status = ""
	}
	rank := map[string]int{"": 0, "NOT_ARCHIVED": 1, "ERROR": 2, "UNAVAILABLE": 3, "RESTRICTED": 4}
	if rank[status] >= rank[current] {
		return status
	}
	return current
}

// R6: the deduction total of one axis is capped at that axis's weight, so an axis
// can lose at most its own share and never goes negative.
func finalizeScoreAxis(axis *scoreAxis, decided, total int) {
	sum := 0
	for _, deduction := range axis.Deductions {
		sum += deduction.Points
	}
	// R6: a deduction's points are on a 0–100 scale *inside* the axis, and the axis
	// weight is only the axis's share of the cross-axis average. The two are different
	// units and must not be converted into each other:
	//
	//   - Normalising by weight ("share of budget survived") makes one hook hit on the
	//     35-weight behaviour axis cost 25/35 = 71% of the axis, i.e. an axis score of 29.
	//     A single finding would then outweigh nine clean channels, which is not what a
	//     25-point nominal value means.
	//   - Capping the sum at the weight instead makes the worst declaration axis 60 and
	//     the worst possible device total 66, so D is reachable only through a decisive
	//     cap and "everything disagrees" can never get there on its own.
	//
	// Clamping the sum at 100 gives both properties: the axis spans the full 0–100 range,
	// and the nominal points keep the meaning they were chosen with.
	applied := sum
	if applied > 100 {
		applied = 100
	}
	score := 100 - applied
	if score < 0 {
		score = 0
	}
	if score > 100 {
		score = 100
	}
	axis.computed = score
	axis.Score = &score
	if total > 0 {
		axis.Coverage = roundScore(float64(decided) / float64(total))
	}
	if axis.Deductions == nil {
		axis.Deductions = []scoreDeduction{}
	}
}

// conflictBasisOf 从硬件的判定依据里取出**真正的分歧**，用于 30 分的通道冲突。
//
// ## 为什么从「排除法」改成「白名单」
//
// 以前是排除法：除了 overlay_codename 和几个「未判定」前缀，其余一切都算矛盾。
// 那个方向的默认值是**指控**。每加一种「我们没测出来」的理由，就得同步加一条排除，
// 漏一次就多一条无声的指控 —— 这个仓库已经踩过四次（unregistered_soc、unparseable、
// profile_unset、below_attribution_floor）。
//
// 现在反过来：默认值是**不指控**。只有明确列在这里的名字才算分歧。
//
// ## 但「默认不指控」也有它自己的坑
//
// 漏登记一个**真冲突**的名字，后果是漏判 —— 那又是「沉默被读成干净」。
// 所以这个函数不只返回冲突，还返回**它不认识的名字**，由调用方记成缺口。
// 于是未登记的名字既不会被算成指控，也不会消失。
//
// 两条方向都用同一句话兜住：**沉默可以，无声不行。**
func conflictBasisOf(basis []string) (conflicts, unclassified []string) {
	// 精确名字：这些 basis 本身就表示「两条独立通道给了不同的值」。
	exact := map[string]bool{
		"ram_dispersion":             true, // 内存口径之间对不上
		"cpu_core_set":               true, // 实测核集与声明 SoC 不符
		"gpu_family":                 true, // 实测 GPU 族与声明 SoC 不符
		"cpu_capacity_mismatch":      true, // 算力权重与登记值不符
		"cma_total_mismatch":         true, // 预留连续内存与登记值不符
		"kernel_projection":          true, // 内核伪文件身份不符
		"file_identity_inconsistent": true, // 文件长度与实际读出不符
	}
	// 前缀：后面跟的是**字段名**，不是通道名（见 hardware_facts.go 里的映射表）。
	//
	// 这两个前缀不能只判「非空就算」：那样 `foreign_profile:any_garbage` 也会被
	// 当成真冲突，等于把「拼错一个字段名」变成一条指控。所以后面那段必须是
	// **真实存在的字段名**——但也不能白名单化（那会变成第二份字段清单，
	// 新增字段时又得同步改两处，正是这个仓库反复踩的坑）。
	//
	// 折中：只要求它「看起来像字段名」且非空。真正的字段存在性由
	// basisKeys / 证据行自己去核（找不到行时缺口自然不产生）。
	prefixes := []string{
		"foreign_profile:", // 撞上另一颗已登记 SoC
		"foreign_policy:",  // 策略指纹命中别的厂商家族
	}
	conflicts, unclassified = []string{}, []string{}
	for _, b := range basis {
		if exact[b] {
			conflicts = append(conflicts, b)
			continue
		}
		matched := false
		for _, prefix := range prefixes {
			if strings.HasPrefix(b, prefix) && looksLikeFieldName(strings.TrimPrefix(b, prefix)) {
				matched = true
				break
			}
		}
		if matched {
			conflicts = append(conflicts, b)
			continue
		}
		// overlay_codename 单独按 15 分计价，不进这一档；它也不是「不认识」。
		if b == "overlay_codename" {
			continue
		}
		// 「未判定」的五类：它们不该被指控，也不需要「不认识」这条告警。
		if isUndecidedBasis(b) {
			continue
		}
		// 剩下的只有一种解释：有人往 Basis 里写了一个新名字，而这里没同步。
		unclassified = append(unclassified, b)
	}
	return conflicts, unclassified
}

// looksLikeFieldName 回答「这段字符串看起来是不是一个字段名」。
//
// 字段名在本仓库的形态是 `group.key`，**两段都可能是驼峰**
// （`cpu.cpuParts`、`memory.cmaTotal`、`runtime.glesRenderer`），
// 所以大小写都要放行。`foreign_policy:` 后面跟的是家族名（`samsung`）。
//
//	foreign_profile:cpu.cpuParts  → 通过
//	foreign_policy:samsung        → 通过
//	foreign_policy:               → 空，拒绝
//	foreign_policy:Some Garbage   → 含空格，拒绝
//	foreign_profile:随便写的       → 非 ASCII，拒绝
//
// 这不是「字段是否存在」的校验（那需要另一份清单），只是挡住明显的垃圾。
// 存在性由证据行自己核：找不到行时，缺口自然不产生。
func looksLikeFieldName(cell string) bool {
	if cell == "" || len(cell) > 96 {
		return false
	}
	for _, r := range cell {
		switch {
		case r >= 'a' && r <= 'z':
		case r >= 'A' && r <= 'Z':
		case r >= '0' && r <= '9':
		case r == '.' || r == '_' || r == '-':
		default:
			return false
		}
	}
	return true
}

// isUndecidedBasis 回答「这条 basis 表示的是『没测出来』而不是『有分歧』」。
//
// 集中成一张表：新增一种未判定理由时往这里加一行。
// 漏了的表现是它出现在 unclassified 里 —— 那是**噪音**（一条本不该有的告警），
// 而不是指控。这个方向的失败比排除法那一侧轻得多，这是有意选的。
func isUndecidedBasis(basis string) bool {
	for _, prefix := range undecidedBasisPrefixes() {
		if strings.HasPrefix(basis, prefix) {
			return true
		}
	}
	return false
}

// undecidedBasisPrefixes 是「没有构成判定」的 basis 前缀全集。
//
// 测试也读这张表，所以它必须是函数而不是字面量：`TestEveryBasisStringIsClassified`
// 用它检查「每个前缀都真有代码产生」。
func undecidedBasisPrefixes() []string {
	return []string{
		unparseableBasisPrefix,
		implausibleValuePrefix,
		"unregistered_soc:",
		"profile_unset:",
		"below_attribution_floor:",
		"ambiguous_tokens:",
		"probe_failed:",
		"probe_skipped:",
	}
}

// identityMismatchKeys names the conflict channels that identify *a chip*, not a value.
//
// The 30-point HARDWARE_CHANNEL_CONFLICT branch collects every non-overlay channel into one
// deduction, and one `if` used to decide whether the whole branch was decisive. That is why
// it could not be decisive at all: `ram_dispersion` shares the branch, and `ram_dispersion`
// fires on honest handsets — three RAM readings are never equal (`kernelMemTotal` is always
// below `totalRam`), and score_redteam_clean_test.go:18 pins an honest Pixel 6 at 88/B on a
// 38% dispersion. Giving the branch a cap would have convicted that fixture first.
//
// The fix is not to promote the branch but to read *which channel spoke*. These two are
// identity-level, because the reading does not come from the declaration:
//
//   - cpu_core_set: MIDR parts come from the kernel's registers. setprop cannot reach them,
//     so "the measured cores belong to no part of the declared SoC" is not a disagreement
//     about a value, it is a different chip.
//   - gpu_family: the GLES renderer string is what the driver reports, and a disguise that
//     rewrites Build.* / SystemProperties does not touch it.
//
// Deliberately NOT in this set, both for measured reasons:
//
//   - ram_dispersion: as above, honest devices trip it.
//   - overlay_codename: two properties, the pair a disguise layer rewrites first, and already
//     priced separately at 15. `conflictBasisOf` removes it before this function sees it.
//   - cma_total_mismatch: `cma=` lives in the machine's dtsi and kernel command line, not in
//     the SoC's shared dtsi, and hardware_facts.go says so where it leaves sdm845 unset. A
//     vendor OTA that changes the reservation would convict an honest fleet.
//   - cpu_capacity_mismatch: the design argued it in (capacity-dmips-mhz is written in the
//     SoC dtsi, so it should be OEM-stable) but that argument rests on documentation, not on
//     measurement — we have no second OEM handset on the same SoC. It stays out until that
//     sample exists. The falsifiable test: if two OEM machines on one SoC ever report
//     different cpuCapacity, this exclusion is the only thing that was already correct.
//
// Excluding it costs nothing on the corpus as measured: the two reports this cap newly
// convicts (32632a5c, 77ac0fc8) are both carried by gpu_family, and the documented "edit the
// profile to a value nobody owns" attack is carried by cpu_core_set.
func identityMismatchKeys(basis []string) []string {
	identity := map[string]bool{"cpu_core_set": true, "gpu_family": true}
	keys := []string{}
	for _, b := range basis {
		// Exact equality, never a prefix: `unregistered_soc:cpu_core_set` means the SoC was
		// never in the registry, so no comparison happened and there is nothing to convict.
		if identity[b] {
			keys = append(keys, b)
		}
	}
	return keys
}

// foreignProfileAttribution reports whether the hardware conflict was decided by the
// foreign-profile branch, and which measured channels carried it. It reads the basis the
// hardware verdict published instead of re-deriving it: re-asking hardwareFactsLabel
// with a restricted evidence view was a second implementation of the same question, and
// it would silently misattribute the moment hardware_facts.go learned a new rule that a
// single measured channel can decide.
func foreignProfileAttribution(label profileLabel) (bool, []string) {
	const prefix = "foreign_profile:"
	keys := []string{}
	for _, basis := range label.Basis {
		if !strings.HasPrefix(basis, prefix) {
			continue
		}
		if channel := strings.TrimPrefix(basis, prefix); channel != "" {
			keys = append(keys, channel)
		}
	}
	if len(keys) == 0 {
		return false, nil
	}
	return true, keys
}

// overlayCodenameState projects the overlay channel out of the hardware label's own
// evidence rows. It is a plain string comparison of two archived declarations, not a
// hardware inference, and it answers a different question than the conflict label:
// "was the codename rewritten for this app?" rather than "does the SoC add up?".
func overlayCodenameState(label profileLabel) (state string, keys []string, detail string, reason string) {
	rows := map[string]profileEvidence{}
	for _, row := range label.Evidence {
		rows[row.Key] = row
	}
	device, overlay := rows["system.device"], rows["environment.overlayDeviceCodename"]
	readable := func(row profileEvidence) bool {
		return row.Status == "AVAILABLE" && usableIdentity(row.Value) != ""
	}
	if !readable(device) || !readable(overlay) {
		// Name the side that could not answer, not the side that did.
		for _, row := range []profileEvidence{device, overlay} {
			if readable(row) {
				continue
			}
			keys = append(keys, row.Key)
			reason = scoreReasonRank(row.Status, reason)
		}
		if len(keys) == 0 {
			keys = []string{"system.device", "environment.overlayDeviceCodename"}
		}
		if reason == "" {
			reason = "UNAVAILABLE"
		}
		return "insufficient", keys, "", reason
	}
	if identityComparableForm(strings.TrimSpace(device.Value)) != identityComparableForm(strings.TrimSpace(overlay.Value)) {
		return "hit", []string{"system.device", "environment.overlayDeviceCodename"},
			fmt.Sprintf("system.device=%s 与 environment.overlayDeviceCodename=%s 不一致", device.Value, overlay.Value), ""
	}
	return "not_observed", nil, "", ""
}

// summaryBootState pulls the boot state out of the device's own keyProtection summary.
//
// The App writes "verifiedBootState=Verified；" (SecurityObservations.probeKey), with the
// vocabulary parsed out of the certificate's rootOfTrust: Verified / SelfSigned / Unverified /
// Failed. Anything that is not one of those four is treated as unknown and returned empty —
// a summary that says "未解出" means the probe could not parse the field, and guessing at a
// boot state from a partial sentence is how a rule starts reporting things nobody measured.
func summaryBootState(summary string) string {
	const marker = "verifiedBootState="
	at := strings.Index(summary, marker)
	if at < 0 {
		return ""
	}
	rest := summary[at+len(marker):]
	// The App terminates each field with a full-width semicolon.
	if end := strings.IndexAny(rest, "；;\x00 "); end >= 0 {
		rest = rest[:end]
	}
	switch rest {
	case "Verified", "SelfSigned", "Unverified", "Failed":
		return rest
	}
	return ""
}

// parameterStatus returns the archived status of one key, or "" when the row is absent.
//
// Absent and UNAVAILABLE are both silent here and are treated as the same thing: a report from
// a field set that predates these two rows never asked the question, so it has nothing to
// answer for. Only RESTRICTED — the device was asked and refused — is a finding.
//
// A denial anywhere wins over any other row for the same key. A real capture carries exactly
// one row per key, so this only matters for fixtures that describe a key twice; when they do,
// the honest reading is the refusal, because that is the one fact that must never be dropped.
func parameterStatus(parameters []Parameter, key string) string {
	status := ""
	for _, p := range parameters {
		if p.Group+"."+p.Key != key {
			continue
		}
		if p.Status == "RESTRICTED" {
			return "RESTRICTED"
		}
		if status == "" {
			status = p.Status
		}
	}
	return status
}

// dmiIdentityIsGuest reports whether the DMI table looks like a virtual machine's.
// "none" means the kernel registered no DMI class, which is what every ARM handset does,
// so it is not evidence. Any non-empty value other than "none" is a table that exists —
// and no ARM phone has one, so the mere presence is the finding.
func dmiIdentityIsGuest(value string) bool {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" || strings.EqualFold(trimmed, "none") {
		return false
	}
	// A partial read (some node denied) still proves the class exists.
	return true
}

// virtualModulesAreLoaded reports whether the loaded module list names a virtualisation
// driver. "none" means the listing succeeded and found nothing, which is a handset.
func virtualModulesAreLoaded(value string) bool {
	trimmed := strings.TrimSpace(value)
	return trimmed != "" && !strings.EqualFold(trimmed, "none")
}

// availableParameter returns the value of one key when the archive recorded it as
// AVAILABLE. A RESTRICTED or UNAVAILABLE row is a gap, and a gap is never evidence.
func availableParameter(parameters []Parameter, key string) (string, bool) {
	for _, p := range parameters {
		if p.Group+"."+p.Key != key || p.Status != "AVAILABLE" || p.Value == nil {
			continue
		}
		return strings.TrimSpace(*p.Value), true
	}
	return "", false
}

var partitionYearPattern = regexp.MustCompile(`([0-9]{4})-[0-9]{2}-[0-9]{2}`)

// oldestPartitionYear reads the earliest build date in system.partitionBuildDates.
// The oldest partition is the honest answer to "how old is this ROM".
func oldestPartitionYear(value string) (int, bool) {
	oldest := 0
	for _, match := range partitionYearPattern.FindAllStringSubmatch(value, -1) {
		year, err := strconv.Atoi(match[1])
		if err != nil {
			continue
		}
		if oldest == 0 || year < oldest {
			oldest = year
		}
	}
	return oldest, oldest > 0
}

func scoreReasonOr(status, fallback string) string {
	if status == "" {
		return fallback
	}
	return status
}
