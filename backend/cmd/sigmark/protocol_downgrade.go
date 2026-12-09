package main

// 上报协议：**字段级降级**——只救「单条参数的值不合法」这一种拒收。
//
// ## 为什么要有这个口子
//
// 2026-12-10 真机上，设备里两份 2026/12/4 采集的报告一直发不出去：
//
//	submit report rejected: schema=4 fieldSet=34 params=225 metrics=6
//	                        firstInvalid=environment.fileIntegrity (status=AVAILABLE,reason=)
//
// `environment.fileIntegrity` 现在认的形状是 `sizes=path|hash|...` 的五段式，那两份是
// 旧版采集器的写法。**一条字段的值过时 → 整份 400 → 另外 224 条证据一起丢**。
// 对「报告库长期保留」的产品，这个代价不对劲：升级 App 只能保证以后不再产生这种报告，
// 已经采到、存在手机里的那两份没有任何补救通道，只能重采。
//
// ## 这个口子有多窄（改这里之前先读完这一节）
//
// 只降级**一种**形状：`status=AVAILABLE` + `value != nil` + 其它四个维度全部合法 +
// 只有值本身（长度/形状/词表）被当前字段集拒收。也就是「客户端确实读到了一个值，
// 只是那个写法服务端现在不认了」。
//
// 除它以外全部原样 400，一个字都不改：
//
//   - 键不认识 / 分组不认识（协议对不上，不是值）；
//   - status / reason 不在词表里（未知状态，不是值）；
//   - AVAILABLE 却带 errno，或非 AVAILABLE 却带值（两个维度互相打脸）；
//   - AVAILABLE 却没有值（那是客户端的序列化 bug；收进库等于记住一句「读到了空的」）；
//   - label / source 为空或超长（文本结构，不是值）；
//   - 报告头、metrics、条数上限、覆盖率账本、时序实验、field_set_ahead（都在 valid() 里）。
//
// 上限 8 条：一次提交里 9 条字段同时「值不合法」，更像一份生成坏了的报告，而不是旧版
// 采集器。这时候整份拒收比往长期库里塞 9 条空记录便宜——空记录会永久压低这台设备的
// 覆盖率，而覆盖率是判定链的分母。
//
// ## 降级之后的报告必须仍然是一份合法报告
//
// 这不是洁癖。把一条 AVAILABLE 改成 UNAVAILABLE，覆盖率账本里那一格就对不上了
// （validCoverage 按参数行的状态**逐条扣账**），所以账本要跟着挪一格；挪不动就整份拒收。
// 最后用 report.valid() 复验一次：**只有它能抓住跨行约束**（覆盖率、时序实验、重复键）。
// 宁可拒收，也不往长期库里写一份连自己都过不了校验的正文——那样的报告在库里既不能
// 当证据，也不能当"坏样本"，只会让下一个人以为是校验器坏了。
//
// ## 这个口径赔掉了什么
//
//  1. 值不合法一律变成「没读到」，包括值其实能解析、只是服务端更严的边界情况。
//     信息量是**降级**而不是丢弃：降级后的行说得清「这条没进库」，说不了「这条是什么」。
//  2. 判定链会照实看见一条 UNAVAILABLE，覆盖率因此略低。这是诚实的代价——
//     把值偷偷截断成合法形状，会造出一条「看起来读到了」的假证据，比缺一条贵得多。

import "strconv"

const (
	// downgradeValueReason 是降级行的原因码。
	//
	// 为什么用现成的 INVALID_VALUE，而不是一个专门的 LAN_VALUE_REJECTED：reason 是
	// **跨语言枚举**，三处消费方各自持有同一份词表——服务端 stateValid、Android 的
	// ReadReason、Web 的 reports.ts 映射表。新造一个词，这三家一个都不认识：Web 会把
	// 原始码直接显示给读报告的人，Android 侧也没有对应的中文短语。
	//
	// 更硬的一条：stateValid 不认识的原因码会让**降级后的报告自己变成非法报告**，
	// 于是每一次降级都会走到下面的复验里被整份拒收——这个功能会 100% 失效。
	// 要换专用码，必须同时改 stateValid 的词表 + app + web，那是一次跨端契约变更，
	// 不属于这次「只动三个文件」的口径。
	//
	// 语义上 INVALID_VALUE 就是这件事：`kernel_provenance.go` 的
	// suppressProjectedKernelChannels 早就在用它做同一件事（值不可信 → 未读）。
	downgradeValueReason = "INVALID_VALUE"

	// downgradeValueLimit 是一次提交里最多降级的字段数。超过就整份拒收。
	downgradeValueLimit = 8
)

// downgradeNote 是降级行的说明，写进 Note。
//
// 为什么非要写一句：只把状态改成 UNAVAILABLE/INVALID_VALUE，库里那行看起来就像
// 「手机读到了但解析不了」——那是一句谎话。手机当时明明交了一个值出来，是服务端不收。
// 两个月后有人来查这个字段为什么一直是空的，会照着 INVALID_VALUE 去采集端找一个
// 不存在的解析 bug。这句说明把责任放在该在的一侧。
//
// 长度按字符算（textValid 的上限 280），这里是几十个字符，随便加一句都够。
func downgradeNote(fieldSet int) string {
	return "服务端按字段集 " + strconv.Itoa(fieldSet) + " 不认这条值的格式（旧版采集器的写法），" +
		"已按未读归档；原值未入库，也不参与判定。"
}

// downgradeReportValues 是降级的**完整形状**：参数行、覆盖率账本、复验一起做完。
//
// 返回 (降级后的报告, 被降级的键列表 "group.key", 是否仍应整份拒收)。
// 拒收时第一个返回值是**原报告**（不是半改过的）：调用方要拿它去打 firstInvalid 那行日志，
// 而那份日志的全部意义就是指出客户端真正发来的哪一条不合法。
//
// 纯函数：不读配置、不碰库、不改入参（切片先复制）。
func downgradeReportValues(report Report) (Report, []string, bool) {
	repaired := report
	repaired.Parameters = make([]Parameter, len(report.Parameters))
	copy(repaired.Parameters, report.Parameters)
	var keys []string
	ledger := map[string]int{}
	for i, p := range repaired.Parameters {
		if p.valid(report.SchemaVersion, report.FieldSetVersion) {
			continue
		}
		if !p.valueRejected(report.SchemaVersion, report.FieldSetVersion) {
			// 不是「值不合法」：结构问题，原样拒收（调用方回原来的 400）。
			return report, nil, true
		}
		if len(keys) >= downgradeValueLimit {
			// 洪水。已经降级的那些也不再继续：整份退回比半个接受好解释。
			return report, nil, true
		}
		repaired.Parameters[i] = p.withRejectedValue(report.FieldSetVersion)
		keys = append(keys, p.Group+"."+p.Key)
		ledger[p.Group]++
	}
	if len(keys) == 0 {
		// 一条都没降级：这份报告不合法，但与「值」无关，按原行为拒收。
		return report, nil, !report.valid()
	}
	rows, ok := repairCoverageLedger(report.Coverage, ledger)
	if !ok {
		return report, nil, true
	}
	repaired.Coverage = rows
	if !repaired.valid() {
		// 还有跨行约束没过（覆盖率、时序实验、重复键……）。宁可拒收。
		return report, nil, true
	}
	return repaired, keys, false
}

// downgradeInvalidValues 是降级的**参数行视图**，给只需要「行怎么变、还被不被拒」的
// 调用方与单元测试用。
//
// submit 走的是上面那个报告级的版本：降级必须和账本一起发生，否则落库的正文过不了
// 自己的 validCoverage。两个入口共用一个实现，不存在第二套判定。
func downgradeInvalidValues(report Report) ([]Parameter, []string, bool) {
	repaired, keys, shouldReject := downgradeReportValues(report)
	return repaired.Parameters, keys, shouldReject
}

// valueRejected 回答「这一行除值以外全部合法，且值被当前字段集拒收」。
//
// 它就是 Parameter.valid 那条 && 链去掉最后一环：**顺序与维度一个字没动**，只把结论
// 从「整行合法」换成「只有值是问题」。这一条是这次改动唯一的新判据，所以它必须窄到
// 一眼能读完——宽一点就等于把 400 的一条缝撬成了门。
//
// Status == "AVAILABLE" && Value != nil 不是多余的条件：
//   - 非 AVAILABLE 带值是「两个维度互相打脸」，降级会把 RESTRICTED + errno 这样的
//     权限证据悄悄抹成「值不合法」，那是篡改证据，不是归档；
//   - AVAILABLE 却没有值是客户端的序列化 bug（valid() 里专门有注释：这条不挡会 500），
//     降级等于把「读到了空的」写进长期库。
func (p Parameter) valueRejected(schema, fieldSet int) bool {
	return p.Status == "AVAILABLE" && p.Value != nil &&
		p.keyAllowed(schema, fieldSet) &&
		p.stateTextAllowed() &&
		p.channelAllowed() &&
		p.errnoAllowed(schema, fieldSet) &&
		!p.valueAllowed(fieldSet)
}

// withRejectedValue 把一行「值被拒」降级成未读。
//
// Note 是**覆盖**而不是拼接：原来的 note 描述的是那个我们没入库的值，留着它会让读报告
// 的人以为值还在某处——描述一个不存在的值的备注，比没有备注糟。
func (p Parameter) withRejectedValue(fieldSet int) Parameter {
	p.Status = "UNAVAILABLE"
	p.Reason = downgradeValueReason
	p.Value = nil
	p.Note = downgradeNote(fieldSet)
	return p
}

// repairCoverageLedger 把账本里被降级的那几格从 available 挪到 unavailable。
//
// 为什么必须挪：validCoverage 按参数行的状态逐条扣账，一条 AVAILABLE 变成 UNAVAILABLE
// 而账本不动，这份正文就永远过不了自己的校验。挪一格是这次降级能承诺的最小代价：
// 组不变、总数不变，只是「读到了」改成「没读到」。
//
// available 不够扣，或 unavailable 加完会越过 validCoverage 的 1024 上限，返回 false——
// 那种情况下账本已经不可信（客户端自己就没对齐），拒收比写一份自相矛盾的正文好。
//
// 没有账本（schema < 3）却有降级行也返回 false：旧 schema 的正文里本来就不许有账本，
// 这时候的「降级」已经超出了这次口径承诺的范围。
func repairCoverageLedger(rows []Coverage, downgraded map[string]int) ([]Coverage, bool) {
	if len(downgraded) == 0 {
		return rows, true
	}
	if len(rows) == 0 {
		return rows, false
	}
	out := make([]Coverage, len(rows))
	copy(out, rows)
	for i := range out {
		moved, hit := downgraded[out[i].Group]
		if !hit {
			continue
		}
		if out[i].Available < moved || out[i].Unavailable+moved > 1024 {
			return rows, false
		}
		out[i].Available -= moved
		out[i].Unavailable += moved
	}
	return out, true
}
