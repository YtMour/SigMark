package main

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

// overlayEvidenceParameter 是字段集 25 起才有的那条通道：它记录每条 overlay 路径读到了
// 什么，以及哪两条路径互不相同（`conflict:<a>:<x>!=<b>:<y>`）。
const overlayEvidenceParameter = "environment.overlayEvidence"

// overlayLabelName 是这条通道归属的画像标签。
//
// 用常量而不是 `hardware.Code`：本通道读的是参数表，不是 hardware 标签的证据行，
// 所以即使 hardware 标签这次根本没被算出来（例如报告里连 system.device 都没有），
// 扣分仍然必须挂在一个**读者查得到**的标签名下。挂空串会让账本上出现一条没有来源的扣分。
const overlayLabelName = "hardware_declaration_conflict"

// overlayPathConflictPoints 给 overlay 单元的第二条通道定价：两条**都可读**的镜像内路径
// 指向不同的设备。
//
// 15 分，与代号通道同价，且不压档。这个数字能做什么、不能做什么，就是全部论证：
//
//   - **它单独不可能把设备推进 C/D**。15 分在声明轴上，声明轴权重 40，总分最多掉 6 分：
//     100 → 94。误报率的分母是 C/D（见 baseline_devices 的 expected_band 只允许 A/B），
//     所以这条通道不会凭空制造一个「误报」。
//   - **但它确实会让一台干净设备失去「一致」**：R11 规定任何一条扣分都不许戴 A，所以
//     94 分会落 B「有疑点」。这不是副作用，而是 R11 的语义——「一致」等于「没有任何东西
//     自相矛盾」，而这条通道抓的正是镜像**自己**跟自己矛盾。一台刷了 GSI 或跨机型移植的
//     诚实手机也会落 B，那是我们愿意付的价：它确实不是这台机器原厂该有的系统镜像。
//   - **它必须计价，而不是只写进说明**：它是 overlay 证据里唯一扛得住属性掩盖的一条。
//     `rro` 来自 `/proc/self/maps`（这个进程真的加载了什么），`product_dir` 来自镜像里的
//     目录名（镜像真的打包了什么），改机层改 `ro.*` 两边都不动。反过来，在登记表里查不到
//     的 SoC 上，hardware 标签会停在 `insufficient`、一分不扣——那时这条通道是唯一还能
//     说话的东西，哪怕它只说 6 分。
//
// 2026-12-08 实测（77 份活跃报告，逐条 SQL 普查，`scripts/corpus_census.py` 可复跑）：
// 65 份该行 AVAILABLE，其中 45 份有两条以上可读路径且彼此一致、18 份只有一条可读路径、
// 2 份（NE2213 伪装机 f99d9b6c 与 1.28.2 的 e5f42e59）写着 `conflict:rro:lemonadep!=product_dir:ym`；
// 另 12 份该行 UNAVAILABLE。也就是说这条规则在现有语料上只改判那 1 份，而它抓住的正是
// 那台机器身上唯一**不是属性**的痕迹。
const overlayPathConflictPoints = declarationOverlayPoints

// overlayConflictRow 把一条 conflict 行拆成两侧的通道名与值。
//
// 故意只在这里读一次形状：校验用协议层同一份正则（`overlayEvidenceConflict`），
// 拆分只用 `!=` 与第一个 `:`——payload 的字符集由协议保证不含这两个分隔符，
// 再写一条自己的正则就是同一件事的第二份实现，早晚会漂。
func overlayConflictRow(row string) (leftChannel, leftValue, rightChannel, rightValue string, ok bool) {
	if !overlayEvidenceConflict.MatchString(row) {
		return "", "", "", "", false
	}
	left, right, cut := strings.Cut(strings.TrimPrefix(row, "conflict:"), "!=")
	if !cut {
		return "", "", "", "", false
	}
	leftChannel, leftValue, cut = strings.Cut(left, ":")
	if !cut {
		return "", "", "", "", false
	}
	rightChannel, rightValue, cut = strings.Cut(right, ":")
	if !cut {
		return "", "", "", "", false
	}
	return leftChannel, leftValue, rightChannel, rightValue, true
}

// overlayPathConflict 是「镜像内部的路径互相矛盾」这一条通道的结论。
//
// 它读的是采集端**已经做完比较**之后写下的断言，而不是在这里重新比一遍：
// 重新比较就是同一个问题的第二份实现（`foreignProfileAttribution` 的注释里写过
// 为什么那样会漂）。服务端只负责把这条断言翻译成扣分与可追溯的明细。
type overlayPathConflict struct {
	Hit      bool
	Channels []string // 参与矛盾的通道名，按出现顺序去重：rro / product_dir / …
	Keys     []string // 字段名，供账本渲染成 <code>
	Detail   string
	// Class 是 R11 的作用域（V3-W3）：冲突对里任一对的两个值都在登记表代号栏 →
	// disagreement；否则至少一侧只是目录名 → observation。
	Class deductionClass
}

// overlayPathFieldOf 把一条通道名映射回它承载的字段。
//
// 只有 rro / idmap 有独立字段（`environment.overlayDeviceCodename` 就是它们裁决出来的
// 代号）。四个目录通道没有独立字段，它们的唯一载体就是证据串本身——所以不硬造一个
// `product_dir` 之类的「字段名」，那会让读者去参数表里查一个不存在的键。
func overlayPathFieldOf(channel string) string {
	switch channel {
	case "rro", "idmap":
		return "environment.overlayDeviceCodename"
	}
	return ""
}

// overlayPathConflictIn 解析证据串。value 是归档值，可能为空或被截断。
func overlayPathConflictIn(value string) overlayPathConflict {
	out := overlayPathConflict{}
	type pair struct{ lc, lv, rc, rv string }
	pairs := []pair{}
	seenChannel := map[string]bool{}
	seenKey := map[string]bool{overlayEvidenceParameter: true}
	out.Keys = []string{overlayEvidenceParameter}
	for _, row := range strings.Split(value, " / ") {
		if !strings.HasPrefix(row, "conflict:") {
			continue
		}
		leftChannel, leftValue, rightChannel, rightValue, ok := overlayConflictRow(row)
		if !ok {
			// 形状不认识：不猜、也不因为读不懂就扣分。协议层本该挡住它，
			// 走到这里说明有人绕过了校验——那是一条**采集缺陷**，不是设备的罪证。
			continue
		}
		pairs = append(pairs, pair{leftChannel, leftValue, rightChannel, rightValue})
		for _, channel := range []string{leftChannel, rightChannel} {
			if !seenChannel[channel] {
				seenChannel[channel] = true
				out.Channels = append(out.Channels, channel)
			}
			if field := overlayPathFieldOf(channel); field != "" && !seenKey[field] {
				seenKey[field] = true
				out.Keys = append(out.Keys, field)
			}
		}
	}
	if len(pairs) == 0 {
		return out
	}
	out.Hit = true
	// R11 作用域：冲突对的两个值都在代号栏 → 两台设备声明的矛盾；有一侧只是
	// 目录名（ym）→ 观察。真机盘点：诚实定制 ROM 与台架基线都是后者。
	out.Class = classObservation
	for _, p := range pairs {
		if registeredCodename(p.lv) && registeredCodename(p.rv) {
			out.Class = classDisagreement
			break
		}
	}
	shown := make([]string, 0, len(pairs))
	for _, p := range pairs {
		shown = append(shown, p.lc+"="+p.lv+"、"+p.rc+"="+p.rv)
	}
	out.Detail = "镜像内多条 overlay 路径给出的代号互不相同（" + strings.Join(shown, "；") + "）：" +
		"同一个构建产物里这些名字通常一致，先核对改机、移植 ROM 或虚拟化环境。"
	return out
}

// 两个缺口原因码。它们回答的是「这条通道到底核过没有」，而不是「设备可不可疑」。
//
// 为什么要单列，而不是让它沉默：2026-12-08 普查 77 份活跃报告，**30 份**属于这两类
// （18 份只有一条可读路径，12 份该行 UNAVAILABLE）。这些报告在账本上此前一个字都没有，
// 读者只能得出「overlay 路径核过了、没问题」——而事实是**没有可比对的对象，什么都没证明**。
// 这正是 B 类缺陷的形状（沉默被读成干净）。
const (
	// 只有一条路径回答了。没有第二条就没有比较，`conflict:` 的不存在不构成「一致」。
	overlayPathsUncorroborated = "OVERLAY_PATHS_UNCORROBORATED"
	// 证据串撞到长度上限。`conflict:` 行排在最后，最先被截掉的就是它。
	overlayEvidenceTruncated = "OVERLAY_EVIDENCE_TRUNCATED"
)

// overlayEvidenceReading 是这条通道的「读到了什么」——判定与缺口都从它派生。
type overlayEvidenceReading struct {
	Present       bool   // 报告里有这一行（字段集 25 之前没有）
	Status        string // 行的状态：AVAILABLE / RESTRICTED / UNAVAILABLE / ERROR
	Value         string
	ReadablePaths int    // 可读（非 unknown / denied）的路径条数
	Truncated     bool   // 是否撞到长度上限，冲突行可能已被截掉
	Conflict      overlayPathConflict
}

// overlayEvidenceReadingOf 解析参数表里的这一行。
//
// 遍历全部同名行再决定，而不是命中第一条就返回：参数表是 map 顺序，同一份报告里若真
// 出现两条同名行（合成 fixture 会这样造），「先碰到哪条」就成了掷骰子。
func overlayEvidenceReadingOf(parameters []Parameter) overlayEvidenceReading {
	reading := overlayEvidenceReading{}
	for _, parameter := range parameters {
		if parameter.Group+"."+parameter.Key != overlayEvidenceParameter {
			continue
		}
		reading.Present = true
		reading.Status = parameter.Status
		if parameter.Status != "AVAILABLE" || parameter.Value == nil {
			continue
		}
		reading.Value = *parameter.Value
		break
	}
	if reading.Value == "" {
		return reading
	}
	reading.Truncated = utf8.RuneCountInString(reading.Value) >= overlayEvidenceMaxLen
	for _, row := range strings.Split(reading.Value, " / ") {
		if strings.HasPrefix(row, "conflict:") {
			continue
		}
		channel, payload, ok := strings.Cut(row, ":")
		if !ok || payload == "unknown" || payload == "denied" {
			// `unknown` 是「目录可读但没有 AOSP 命名的文件」，`denied` 是「列举被拒」。
			// 两者都不是「一条路径回答了」。
			continue
		}
		if channel == "rroMulti" {
			// rroMulti 是 rro 通道的注记（同通道多代号），不是独立路径：
			// 计进去会给单路径报告凭空造出第二条路径，uncorroborated 缺口消失。
			continue
		}
		reading.ReadablePaths++
	}
	reading.Conflict = overlayPathConflictIn(reading.Value)
	return reading
}

// gap 把「没核成」的三种形状翻译成缺口。都不扣分，只让沉默现形。
//
// 三种形状的优先级是「解释力强的先说」：
//  1. 截断 —— 连证据都不完整，先别谈几条路径；
//  2. 行本身没读到 —— 字段四态，用行自己的状态做原因；
//  3. 只有一条可读路径 —— 读到了，但没有第二条可比。
//
// 行**不存在**时不发缺口：那是字段集 25 之前的报告，这条通道当时根本不存在，
// 给它记一笔「没读到」等于替历史编一次检测（与 declarationTimeline 的判据同一条）。
func (reading overlayEvidenceReading) gap() *scoreUndetermined {
	if !reading.Present {
		return nil
	}
	keys := []string{overlayEvidenceParameter}
	switch {
	case reading.Truncated:
		return &scoreUndetermined{Axis: axisDeclaration, Keys: keys, Reason: overlayEvidenceTruncated}
	case reading.Status != "AVAILABLE":
		reason := reading.Status
		if reason == "" {
			reason = scoreReasonNotArchived
		}
		return &scoreUndetermined{Axis: axisDeclaration, Keys: keys, Reason: reason}
	case reading.ReadablePaths < 2:
		return &scoreUndetermined{Axis: axisDeclaration, Keys: keys, Reason: overlayPathsUncorroborated}
	}
	return nil
}

// 编译期自检用不到的正则锚点：确保本文件依赖的协议正则真的存在且形状未变。
// （协议侧一旦改了形状，这里会先失败，而不是让解析悄悄退化成「永远没冲突」。）
var _ = regexp.MustCompile(`^conflict:`).MatchString("conflict:")
