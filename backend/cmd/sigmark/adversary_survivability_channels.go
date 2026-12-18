package main

// 一份报告怎么读、怎么判：编排在 surviveOf，十二条通道各是一个 surviveChannelXxx。
//
// ## 为什么每条通道各自成函数
//
// surviveOf 原来是 263 行，把「八条通道各自怎么读」和「通道之间怎么抵消、怎么汇总成结论」
// 揉在一起。改它的两种场景根本不同：**加第 N+1 条通道**改的是一张顺序表，**修某一条
// 通道的判据**改的是那一条；揉在一起时两者互相挡视线，而漏判恰是本仓库反复出过的那类错。
// 仓库里已有先例：hardwareFactsLabel 470 行拆成 11 条通道后，编排只剩 25 行。
//
// 拆法只做一件事：每条通道从「就地 add(...)」变成「返回一个 surviveChannel」，
// 读取、判定分支、detail 文案**一个字都没动**——这是行为不变的前提，也是这一轮唯一的
// 目标（离线重放要与 var/replay-refresh.json 逐字节相同）。这是分区，不是改写：
// 判据该不该改属于另一轮，且要配重放证据。
//
// S 的定义、真相层与状态词表、surviveChannel/surviveReport 的 JSON 形状都在
// adversary_survivability.go：那是判定与看板共用的契约，改它们会同时动到两边。

import (
	"strconv"
	"strings"
)

// surviveReader 是通道读取的统一视角。命名类型和 hardwareFactsReader 同一个理由：
// 通道的签名读起来还是「读一个字段」；同时它钉住一件事——RESTRICTED / UNAVAILABLE 的行
// 在这里就已经是空串，任何一条通道都不可能顺手把被拒绝的行当成值来用。
type surviveReader func(string) string

// surviveParams 是通道读取的统一入口。键的拼法与 classifyCluster 一致（group + "." + key）：
// 两处拼法不同会让通道读到空值，而空值看起来和「设备没回答」一模一样。
func surviveParams(parameters []Parameter) surviveReader {
	return func(key string) string {
		for i := range parameters {
			if parameters[i].Group+"."+parameters[i].Key != key {
				continue
			}
			if parameters[i].Status != "AVAILABLE" || parameters[i].Value == nil {
				return ""
			}
			return strings.TrimSpace(*parameters[i].Value)
		}
		return ""
	}
}

// surviveDeclaredText 返回报告实际写下的声明串，键序与 declaredSoc 一致。
//
// 与 socDeclared 的分工：socDeclared 只答「有没有声明」，它答「声明的是什么」。
// 两个都要，因为 detail 里的三种情况必须能分开：已登记 / 未登记 / 没声明。
func surviveDeclaredText(read surviveReader) string {
	for _, key := range []string{"system.socModel", "system.boardPlatform", "cpu.hardware", "system.board"} {
		if value := strings.TrimSpace(read(key)); value != "" {
			return value
		}
	}
	return ""
}

// socByDeclaredLabel 把「声明写成标签」的情况解析回登记 id。
// 真机与自定义系统都可能报 Tensor、Snapdragon 8 Gen 2 这类名字而不是 id；
// 认不出来只能记 no-reference，但「认得出却装认不出」会让 S 被登记表的写法打赢。
func socByDeclaredLabel(read func(string) string) (string, bool) {
	for _, key := range []string{"system.socModel", "system.boardPlatform", "cpu.hardware", "system.board"} {
		value := strings.ToLower(strings.TrimSpace(read(key)))
		if len(value) < 4 {
			continue // 太短的串会误命中（如 8、g2）
		}
		for id, profile := range socProfiles {
			label := strings.ToLower(profile.label)
			if label == "" {
				continue
			}
			if strings.Contains(label, value) || strings.Contains(value, label) {
				return id, true
			}
		}
	}
	return "", false
}

// overlaySocToken 从 overlayEvidence 串里取 `soc:` 段（构建产物通道）。
func overlaySocToken(value string) string {
	for _, part := range strings.Split(value, "/") {
		part = strings.TrimSpace(part)
		if strings.HasPrefix(part, "soc:") {
			return strings.ToLower(strings.TrimSpace(strings.TrimPrefix(part, "soc:")))
		}
	}
	return ""
}

func orNone(value string) string {
	if value == "" {
		return "未知"
	}
	return value
}

// surviveDecl 是一条通道除读数之外需要的上下文。各条通道共用一份，因为 declaredSoc
// 只该被调用一次（它自己会按顺序试四个键）：散成参数表迟早有人在某条通道里再调一次，
// 于是两条通道可能看见两份不同的声明。
//
// parameters 是**已扣掉投影读数**的那一份（见 surviveOf 第一行）：attestation / provenance /
// selinux 三条通道要的是原始参数行，它们自己决定怎么读。
type surviveDecl struct {
	declaredID string
	profile    socProfile
	known      bool
	coreSet    string // report.CoreSet 的文案，通道一要在 detail 里指名它
	// declaredText 是报告**实际写下的**声明串，原样保留大小写。
	//
	// 它存在的唯一理由是：declaredID 只答「声明解析成了哪颗已登记芯片」，解析不出来时
	// 一律是空串——于是「没声明」与「声明了一个我们不认识的名字」在 detail 里长得一模一样。
	// 未登记声明正是红方最省事的伪装（写一个表外名字，让所有比对都失去参照），把它擦成
	// 空白等于替它把话说圆了。H10 的判据侧已经在 rom-review 修过（未登记声明不再能掩盖
	// 实测他机），这里是它的说明侧。
	declaredText string
	// downgraded 是「被内核投影降级、值没进判定」的键 → 一句原因。通道一/二/三要用它
	// 把「没读到」与「读到了但不能用」分开：两句话指向相反的修法。
	downgraded map[string]string
	parameters []Parameter
}

// downgrade 答「这个键这次是不是被投影降级了」，空串表示没有。
func (decl surviveDecl) downgrade(key string) string {
	if decl.downgraded == nil {
		return ""
	}
	return decl.downgraded[key]
}

// declaredPhrase 把「报告声明了什么」说全：已登记 / 未登记 / 根本没声明。
func (decl surviveDecl) declaredPhrase() string {
	switch {
	case decl.declaredID != "":
		return "声明的是 " + decl.declaredID
	case decl.declaredText != "":
		return "声明的 " + decl.declaredText + " 不在登记表里（这个名字我们没有参照值）"
	default:
		return "这份报告没有声明任何 SoC"
	}
}

// surviveOf 计算一份报告的通道明细与 S。纯函数，测试直接喂参数。
//
// 第一行先扣掉「文件不是它声称的那个」的读数，再算十条通道。不这么做的后果很具体：
// 一台装了 libc 投影的机器，/proc/cpuinfo 报的核集与声明的 SoC 完全自洽，于是
// hardware.coreSet 记 agree —— S 被一条根本不是内核给出的读数抬上去。分数变高、
// 证据变假，是这张表最不该出现的一件事。
//
// 本体只剩「按顺序跑各通道 + 汇总」。顺序就是优先级：读者从上往下读，红方的攻坚清单
// 也按这个顺序排。八条通道都是纯读数、不改共享状态，所以可以先全部算完再按同一顺序
// 结算——这正是把「读」和「记分」分开的直接好处。
// capturedAtMs 是可选的采集时刻（毫秒）：只有通道十的启动窗需要它，其余九条都不看。
// 做成变长参数而不是第三个必选参数，是为了不让二十处测试调用点陪着传 0；缺省 0 时
// 启动窗跳过并在注里说明，其余三条交叉照跑。
func surviveOf(parameters []Parameter, model string, capturedAtMs ...int64) surviveReport {
	capturedAt := int64(0)
	if len(capturedAtMs) > 0 {
		capturedAt = capturedAtMs[0]
	}
	// 投影的键要在扣之前从**原始行**上算：扣完再从结果里反推「哪几行是我扣掉的」
	// 也能做对，但两处各自推一次就多一处会漂的口径。这里只算一次，传给三条通道用。
	downgraded := projectedDowngrades(parameters)
	parameters, _ = suppressProjectedKernelChannels(parameters)
	read := surviveParams(parameters)
	declaredID, profile, known := declaredSoc(read)
	report := surviveReport{
		Model:       strings.TrimSpace(model),
		Device:      strings.ToLower(read("system.device")),
		SocDeclared: declaredID,
		CoreSet:     coreSetText(coreParts(read("cpu.cpuParts"))),
		Gaps:        []string{},
	}
	if report.Device == "" {
		report.Device = strings.ToLower(read("system.boardPlatform"))
	}
	decl := surviveDecl{declaredID: declaredID, profile: profile, known: known,
		coreSet: report.CoreSet, declaredText: surviveDeclaredText(read),
		downgraded: downgraded, parameters: parameters}
	// 链根指纹进报告行：汇总层的跨资产交叉检查读它。只有链验过/验败了才有值，
	// absent/unread 没有根可说——空串就是空串，不冒充指纹。
	report.RootFingerprint = attestationEvidence(decl.parameters).RootFingerprint

	channels := []surviveChannel{
		surviveChannelCoreSet(read, decl),
		surviveChannelCapacity(read, decl),
		surviveChannelCmaTotal(read, decl),
		surviveChannelGPUFamily(read, decl),
		surviveChannelOverlaySoc(read, decl),
		surviveChannelAttestation(decl),
		surviveChannelKernelProvenance(decl),
		surviveChannelSelinuxPolicy(decl),
		surviveChannelSensorFingerprint(read, decl),
		surviveChannelTimeConsistency(read, capturedAt),
		surviveChannelFirmwareIdentity(read),
	}
	// G2 的可信度降级在**结算之前**过一遍：三条内核通道能不能继续当独立证据，
	// 取决于核集通道这一轮判了什么、TEE 链又是什么状态——两者都要先算出来。
	// 降级只动 agree，unread/no-reference/conflict 本来就是别的说法，不碰。
	coreState := ""
	for _, channel := range channels {
		if channel.Key == "hardware.coreSet" {
			coreState = channel.State
		}
	}
	demoted, _ := kernelTrustDemotion(attestationEvidence(decl.parameters).State, coreState)
	for i := range channels {
		if reason, hit := demoted[channels[i].Key]; hit && channels[i].State == surviveAgree {
			channels[i].State = surviveNoReference
			channels[i].Detail += "；可信度降级：" + reason
		}
	}
	for _, channel := range channels {
		report.addChannel(channel)
	}

	if report.Evaluated == 0 {
		report.Status, report.Reason = surviveVerdictInsufficient, "没有可判定的通道"
		return report
	}
	value := float64(report.Agree) / float64(report.Evaluated)
	report.Survivability = &value
	if report.Conflicts > 0 {
		report.Status = surviveVerdictDisguised
		return report
	}
	report.Status = surviveVerdictConsistent
	return report
}

// addChannel 记一条通道，并按状态结算它进不进分母、算不算缺口。
//
// 它是唯一把「通道状态」翻译成「计数器」的地方。分散进八条通道里的后果是：迟早有一条
// 忘了进缺口清单，而 S 会被它悄悄抬高——「一条通道是否参与判定」会因它在哪个函数里而异。
func (report *surviveReport) addChannel(channel surviveChannel) {
	report.Channels = append(report.Channels, channel)
	switch channel.State {
	case surviveAgree:
		report.Agree++
		report.Evaluated++
	case surviveConflict:
		report.Conflicts++
		report.Evaluated++
	case surviveMissing, surviveUnread:
		// 按本页口径，「单列为缺口」包含两种：我们没做（missing），和这次没数据（unread）。
		// 两都不进分母，但必须让人看见 —— 否则 S=1 会读成「六条通道全验过」，
		// 而实际有一条根本没参与判定。
		report.Gaps = append(report.Gaps, channel.Key)
	}
}

// 通道一：核集（内核启动时从 CPU 寄存器读出，用户空间改不到）。
func surviveChannelCoreSet(read surviveReader, decl surviveDecl) surviveChannel {
	parts := coreParts(read("cpu.cpuParts"))
	switch {
	case len(parts) == 0:
		// 「被投影降级」与「没读到」必须分开说：前者是有人换了内核的回答（要去查取证链），
		// 后者是设备没回答（要去查采集）。两句都记 unread、都不进分母，但修法相反。
		if why := decl.downgrade("cpu.cpuParts"); why != "" {
			return surviveChannel{"hardware.coreSet", "实测核集", layerKernel, surviveUnread,
				"cpu.cpuParts 这次没有可信读数：" + why + "，内容不进判定——不是设备没回答"}
		}
		return surviveChannel{"hardware.coreSet", "实测核集", layerKernel, surviveUnread, "cpu.cpuParts 没读到"}
	case !decl.known:
		// 声明未登记时不该直接躺平：如果实测核集正面命中另一颗已登记芯片，
		// 那就是「声明不是它」的硬矛盾，而不是「我们没参照」。
		// 保留这层判断意味着红方不能靠「声明一颗表外芯片」把核集通道关掉。
		//
		// 判据与声明名是否登记**无关**：foreignCores 的声明参数传空串，它只问
		// 「这套核精确等于哪一颗登记芯片」。说明侧则必须把声明写全——这个分支里
		// declaredID 必然是空串（解析不出 id 才走到这儿），照着它写会印出「而声明  不是它」，
		// 把红方最省事的那种伪装（写一个表外名字）擦成空白。
		if id, ok := foreignCores("", parts); ok {
			return surviveChannel{"hardware.coreSet", "实测核集", layerKernel, surviveConflict,
				"实测核集 " + decl.coreSet + " 精确等于登记芯片 " + id + "；" + decl.declaredPhrase() +
					"，所以这套核不是它给出来的" + kernelTextNote}
		}
		return surviveChannel{"hardware.coreSet", "实测核集", layerKernel, surviveNoReference,
			decl.declaredPhrase() + "，实测核集也没命中任何登记芯片"}
	case sameCoreSet(decl.profile.cores, parts):
		return surviveChannel{"hardware.coreSet", "实测核集", layerKernel, surviveAgree,
			"核集与声明 SoC 的登记值一致：" + decl.coreSet + kernelTextNote}
	default:
		return surviveChannel{"hardware.coreSet", "实测核集", layerKernel, surviveConflict,
			"实测 " + decl.coreSet + "，声明 " + decl.declaredID + " 登记的是 " + coreSetText(decl.profile.cores) +
				kernelTextNote}
	}
}

// kernelTextNote 是 G3 的观察者口径。词典里 cpu.cpuParts 的 observer 写 KERNEL_TEXT：
// /proc/cpuinfo 是内核**写出来的文本**，R-001 之后红方内核可以整篇改写它；
// 「寄存器」那一档（KERNEL_REGISTER）要等真的读 MIDR 的路径存在才配得上。
// 三条用到核集读数的分支（agree + 两种 conflict）都带上这句，读者不必翻词典。
const kernelTextNote = "；observer=KERNEL_TEXT：/proc/cpuinfo 是内核文本，无 MIDR 读取路径"

// kernelTrustDemotion 是 G2 的降级规则：TEE 链的状态加上核集通道这一轮的判词，
// 决定内核三条（coreSet/capacity/cmaTotal）里哪几条失去独立证据身份。
//
//	链 Absent 且核集与声明同族 → 三条全降：R-001 之后红方内核可以一次生成这三条读数，
//	  自洽只是它自己写出来的自洽，没有链替它们背书；
//	链 Unbound 且核集≠声明（核集通道 conflict）→ 降 capacity 与 cmaTotal：
//	  链绑不上本次采集，内核侧的阶梯与预留池不再可信；核集的 conflict 保留——
//	  它是对声明的指控（实测核集精确等于另一颗登记芯片），不是自洽性主张，
//	  降掉它等于红方用「搬链」顺手缴械蓝方最好用的证据。
//	链 Verified / Rejected → 不降：Rejected 本身就是对证据的否定，conflict 已经响过。
//
// 打分侧的同源口径在 kernelTrustMirrorNote（score_evidence_tier_evidence.go 消费）。
func kernelTrustDemotion(state string, coreState string) (map[string]string, string) {
	demoted := map[string]string{}
	reason := ""
	switch {
	case state == AttestationStateAbsent && coreState == surviveAgree:
		reason = "链 Absent 且核集与声明同族：R-001 之后红方内核可以一次生成这三条读数，没有独立证据替它们背书"
		demoted["hardware.coreSet"] = reason
		demoted["hardware.cpuCapacity"] = reason
		demoted["hardware.cmaTotal"] = reason
	case state == AttestationStateUnbound && coreState == surviveConflict:
		reason = "链 Unbound 且声明≠核集登记芯片：链绑不上本次采集，内核侧阶梯与预留池不再可信（核集 conflict 是对声明的指控，保留）"
		demoted["hardware.cpuCapacity"] = reason
		demoted["hardware.cmaTotal"] = reason
	}
	return demoted, reason
}

// kernelTrustMirrorNote 是 G2 的打分侧口径，与 kernelTrustDemotion 同源：S 板那边把
// 降级的通道降成 no-reference，打分这边把同一句话挂进证据档位注记——否则读者看见
// tier=SELF_REPORTED 加一份核集全 agree 的报告，会读成「内核侧也背书了」。
func kernelTrustMirrorNote(evidence AttestationEvidence, parameters []Parameter) string {
	if evidence.State != AttestationStateAbsent && evidence.State != AttestationStateUnbound {
		return ""
	}
	read := surviveParams(parameters)
	_, profile, known := declaredSoc(read)
	parts := coreParts(read("cpu.cpuParts"))
	if !known || len(parts) == 0 {
		return ""
	}
	matches := sameCoreSet(profile.cores, parts)
	switch evidence.State {
	case AttestationStateAbsent:
		if matches {
			return "内核侧口径：核集与声明同族且没有链替它们背书——S 板把内核三条降为 no-reference（G2）。"
		}
	case AttestationStateUnbound:
		if !matches {
			return "内核侧口径：声明与核集登记芯片不同且链绑不上本次采集——阶梯与预留池不再独立可信（G2）。"
		}
	}
	return ""
}

// 通道二：cpu_capacity 阶梯（内核按实际核心类型写入）。
func surviveChannelCapacity(read surviveReader, decl surviveDecl) surviveChannel {
	capacity := read("cpu.cpuCapacity")
	switch {
	case capacity == "":
		if why := decl.downgrade("cpu.cpuCapacity"); why != "" {
			return surviveChannel{"hardware.cpuCapacity", "算力权重阶梯", layerKernel, surviveUnread,
				"cpu.cpuCapacity 这次没有可信读数：" + why + "，内容不进判定——不是设备没回答"}
		}
		return surviveChannel{"hardware.cpuCapacity", "算力权重阶梯", layerKernel, surviveUnread, "cpu.cpuCapacity 没读到"}
	case !decl.known:
		return surviveChannel{"hardware.cpuCapacity", "算力权重阶梯", layerKernel, surviveNoReference,
			"声明的 SoC 没有登记 capacities"}
	case decl.profile.capacities == "":
		// 登记了核集但阶梯空着：沉默要命名（capacitySilenceReasons），
		// 否则「从没测过」「单份样本」「设备树不给」在看板上印成同一句话。
		return surviveChannel{"hardware.cpuCapacity", "算力权重阶梯", layerKernel, surviveNoReference,
			"声明的 SoC " + decl.declaredID + " 登记了核集但 capacities 是命名沉默：" + orNone(capacitySilence(decl.declaredID))}
	case capacity == decl.profile.capacities:
		return surviveChannel{"hardware.cpuCapacity", "算力权重阶梯", layerKernel, surviveAgree, capacity}
	default:
		return surviveChannel{"hardware.cpuCapacity", "算力权重阶梯", layerKernel, surviveConflict,
			"实测 " + capacity + "，登记值 " + decl.profile.capacities}
	}
}

// 通道三：CmaTotal（内核启动时预留的连续内存池，设备树值）。
func surviveChannelCmaTotal(read surviveReader, decl surviveDecl) surviveChannel {
	cmaRaw := read("memory.cmaTotal")
	cma, cmaOK := cmaValue(cmaRaw)
	// 正面定名要连着名字一起取：foreignProfile 只答「是别人」，读者要的是「是谁」。
	// foreignProfileOwner 的布尔值就来自 foreignProfile，两处不可能不一致。
	cmaOwner, cmaForeign := foreignProfileOwner("", cmaText(cma),
		func(p socProfile) string { return cmaText(p.cmaMiB) })
	switch {
	case cmaRaw == "":
		if why := decl.downgrade("memory.cmaTotal"); why != "" {
			return surviveChannel{"hardware.cmaTotal", "预留连续内存", layerKernel, surviveUnread,
				"memory.cmaTotal 这次没有可信读数：" + why + "，内容不进判定——不是设备没回答"}
		}
		return surviveChannel{"hardware.cmaTotal", "预留连续内存", layerKernel, surviveUnread, "memory.cmaTotal 没读到"}
	case !decl.known && cmaForeign:
		return surviveChannel{"hardware.cmaTotal", "预留连续内存", layerKernel, surviveConflict,
			"实测 " + cmaText(cma) + " 的预留池是登记芯片 " + cmaOwner + " 的；" + decl.declaredPhrase() +
				"，这个池子不是它留的"}
	case !decl.known:
		return surviveChannel{"hardware.cmaTotal", "预留连续内存", layerKernel, surviveNoReference,
			"声明的 SoC 没有登记 CmaTotal"}
	case decl.profile.cmaMiB == 0:
		return surviveChannel{"hardware.cmaTotal", "预留连续内存", layerKernel, surviveNoReference,
			"声明的 SoC " + decl.declaredID + " 登记了核集但 CmaTotal 是命名沉默：" + orNone(capacitySilence(decl.declaredID))}
	case !cmaOK:
		return surviveChannel{"hardware.cmaTotal", "预留连续内存", layerKernel, surviveUnread, "CmaTotal 解析失败：" + cmaRaw}
	case cma == decl.profile.cmaMiB:
		return surviveChannel{"hardware.cmaTotal", "预留连续内存", layerKernel, surviveAgree, cmaText(cma)}
	default:
		return surviveChannel{"hardware.cmaTotal", "预留连续内存", layerKernel, surviveConflict,
			"实测 " + cmaText(cma) + "，登记值 " + cmaText(decl.profile.cmaMiB)}
	}
}

// 通道四：GPU 驱动串（vendor blob，红方可以换，但换了就是另一家的驱动）。
//
// 注意这条通道的定名比核集粗：登记表里的 GPU 家族名常常是「adreno」这种一家通吃的词，
// 一个串能同时命中五六颗芯片。这里沿用「命中即冲突」的口径（与打分链的 GPU 通道一致），
// 所以它给的是线索而不是定案——真正钉死芯片的是核集与 CmaTotal 那两条。
// 另见 rom_review_matching.go 里「GPU 族太粗，不做正面定名」的说明。
func surviveChannelGPUFamily(read surviveReader, decl surviveDecl) surviveChannel {
	renderer := read("runtime.glesRenderer")
	gpu := gpuFamilyOf(renderer)
	gpuOwner, gpuForeign := foreignProfileOwner("", gpu, func(p socProfile) string {
		if len(p.gpus) == 0 {
			return ""
		}
		return p.gpus[0]
	})
	switch {
	case renderer == "":
		return surviveChannel{"gpu.family", "GPU 驱动家族", layerVendor, surviveUnread, "runtime.glesRenderer 没读到"}
	case !decl.known && gpuForeign:
		return surviveChannel{"gpu.family", "GPU 驱动家族", layerVendor, surviveConflict,
			"实测 GPU 家族 " + gpu + " 与登记芯片 " + gpuOwner + " 一致；" + decl.declaredPhrase() +
				"，这个驱动家族不是它带来的（族名较粗，只作线索）"}
	case !decl.known || len(decl.profile.gpus) == 0:
		return surviveChannel{"gpu.family", "GPU 驱动家族", layerVendor, surviveNoReference,
			"声明的 SoC 没有登记 GPU 家族"}
	case oneOf(gpu, decl.profile.gpus...):
		return surviveChannel{"gpu.family", "GPU 驱动家族", layerVendor, surviveAgree, gpu}
	default:
		return surviveChannel{"gpu.family", "GPU 驱动家族", layerVendor, surviveConflict,
			"实测 " + gpu + "，声明 SoC 登记的是 " + strings.Join(decl.profile.gpus, "/")}
	}
}

// 通道五：overlay 代号（构建产物）。改机层改属性不会重建构建期生成的 overlay 文件，
// 所以这条通道抓到的就是「属性与镜像不是一个来源」。
func surviveChannelOverlaySoc(read surviveReader, decl surviveDecl) surviveChannel {
	overlay := read("environment.overlayEvidence")
	overlaySoc := overlaySocToken(overlay)
	switch {
	case overlay == "":
		return surviveChannel{overlaySocChannelKey, "overlay 构建产物代号", layerBuild, surviveUnread,
			"environment.overlayEvidence 没读到"}
	case overlaySoc == "":
		return surviveChannel{overlaySocChannelKey, "overlay 构建产物代号", layerBuild, surviveUnread,
			"overlay 串里没有 soc: 段"}
	case decl.declaredID == "":
		return surviveChannel{overlaySocChannelKey, "overlay 构建产物代号", layerBuild, surviveNoReference,
			"没有可对照的声明 SoC"}
	case strings.Contains(overlaySoc, decl.declaredID) || strings.Contains(decl.declaredID, overlaySoc):
		return surviveChannel{overlaySocChannelKey, "overlay 构建产物代号", layerBuild, surviveAgree, overlaySoc}
	default:
		return surviveChannel{overlaySocChannelKey, "overlay 构建产物代号", layerBuild, surviveConflict,
			"overlay 说 " + overlaySoc + "，声明说 " + decl.declaredID}
	}
}

// overlayTokenFromVerdictChannel 从出过结论的 overlay 通道里取回构建产物代号。
//
// 代号搭在 Detail 里：agree 的 Detail 就是代号本身；conflict 的 Detail 是
// 「overlay 说 X，声明说 Y」。两个生产者都是上面 surviveChannelOverlaySoc 的
// 两个分支，格式由聚合黄金钉住——不另开一个 Token 字段，是因为通道表的结构体
// 位置字面量有四十多处，为这一个通道全改成键式字面量是给整张表收税。
// 改判词格式的人记得这里：黄金会红，红就是提醒。
func overlayTokenFromVerdictChannel(channel surviveChannel) string {
	switch channel.State {
	case surviveAgree:
		return channel.Detail
	case surviveConflict:
		rest, ok := strings.CutPrefix(channel.Detail, "overlay 说 ")
		if !ok {
			return ""
		}
		token, _, found := strings.Cut(rest, "，声明说 ")
		if !found {
			return ""
		}
		return token
	}
	return ""
}

// 通道六：TEE 证明。判定不在这里重写，直接取 score.go 的 attestationEvidence ——
// 这条通道曾经写成「尚未实现」，而实际上链校验早就有了（VerifyAttestationChain）。
// 「代码没写」和「这份采集没带链」是两件事：前者是缺口，后者只是未读。
// 写成 missing 会让这个本来就该能触发、也确实能触发的判定永远不参与 S —— 那是
// 「一条不会响的警报，和一个没装的警报长得一样」。
//
// 四种状态各自落到哪里（这是红方最硬的一关，所以不能含糊）：
//
//	Verified → agree：链条验过、信任根是 Google 硬件、challenge 对得上；
//	Rejected → conflict：验过，但链条是错的（谁改的不用知道）；
//	Unbound  → conflict：链条自洽，但不属于这一次采集 —— 搬别人的证据；
//	Absent   → unread：这次没带链，记未读并进缺口清单，不冒充「验过」。
func surviveChannelAttestation(decl surviveDecl) surviveChannel {
	attestation := attestationEvidence(decl.parameters)
	switch attestation.State {
	case AttestationStateVerified:
		return surviveChannel{teeAttestationChannelKey, "TEE 硬件证明", layerTEE, surviveAgree,
			"链条已验签：" + attestation.RootKind + "；安全级别 " + attestation.SecurityLevel +
				"；链根 " + attestation.RootFingerprint}
	case AttestationStateRejected:
		return surviveChannel{"tee.attestation", "TEE 硬件证明", layerTEE, surviveConflict,
			"链校验失败：" + attestation.Reason}
	case AttestationStateUnbound:
		// 不记 conflict：没有证据说硬件与声明矛盾，只是这条证据绑不到本次采集。
		// 把它算成冲突会让每一台「链是真的但没挑战值」的机器被误判成伪装失败。
		return surviveChannel{"tee.attestation", "TEE 硬件证明", layerTEE, surviveNoReference,
			"链条验过但绑不上本次采集（无挑战值或挑战值不合法）：" + attestation.Reason}
	default:
		// 声明接在下面，是因为它同样是「设备自述」，两者要一起读才不会被自述骗。
		return surviveChannel{"tee.attestation", "TEE 硬件证明", layerTEE, surviveUnread,
			"这次采集没带证明链；设备自述信任根=" + orNone(attestation.Claimed) +
				"，自述 boot state=" + orNone(attestation.ClaimedBootState)}
	}
}

// 通道七：内核伪文件的身份。
//
// 它和上面三条内核通道不是一回事：那三条问「值对不对」，这条问「值是不是内核给的」。
// 分开列的理由是它们会分裂——一台装了投影的机器，内容可以完全自洽（三条都 agree），
// 而身份一条都对不上。只有单列一条，读者才能看见「一致」这个词在这里指的是什么。
//
// 四种状态互不替代：
//
//	没带      → missing：字段集 32 之前没有这一项，那些报告确实没做这项核对
//	带了坏    → unread ：解析不了，绝不当成通过
//	带了不一致 → conflict
//	带了一致   → agree
func surviveChannelKernelProvenance(decl surviveDecl) surviveChannel {
	provenance := kernelProvenanceOf(decl.parameters)
	switch {
	case !provenance.Present:
		return surviveChannel{"kernel.provenance", "内核伪文件身份", layerKernel, surviveMissing,
			"字段集 32 之前没有这一项，这次采集没做这项核对"}
	case !provenance.Parsed:
		return surviveChannel{"kernel.provenance", "内核伪文件身份", layerKernel, surviveUnread,
			"带了这一项但解析不了（形状不合法或没有可用探针）"}
	case len(provenance.projected()) > 0:
		// open 侧缓存类不算投影（2026-12-15 语料校准）：fd 是 rootfs 缓存小文件、
		// stat 侧真伪文件、缓存内容长度与真机相符——读数没被换过，只是 open 被
		// 缓存层服务着。看板记 agree，明细说出这一类。
		if len(provenance.projectedAdversarial()) == 0 {
			return surviveChannel{"kernel.provenance", "内核伪文件身份", layerKernel, surviveAgree,
				"fd 侧是 open 层缓存小文件（stat 侧仍是真伪文件），读数内容未被替换；" +
					"身份缺口见报告的 probe_failed 项"}
		}
		bad := provenance.projected()
		return surviveChannel{"kernel.provenance", "内核伪文件身份", layerKernel, surviveConflict,
			"内核伪文件的身份与它声称的不一致：" + bad[0].Path + "（" + bad[0].Basis() + "），" +
				"这条读数不是内核给出的"}
	default:
		return surviveChannel{"kernel.provenance", "内核伪文件身份", layerKernel, surviveAgree,
			"探针的 dev/ino/size/blocks 与路径侧一致，读数确实来自内核"}
	}
}

// 通道八：SELinux 策略里的厂商指纹。
//
// 它和上面那条「内核伪文件身份」是一对，但问的不是同一件事：
// 内核身份问「读数是不是内核给的」，这条问「这个镜像属于哪个厂商」。
// 分开列的理由是它们会分裂——一台装了 libc 投影的机器可以让内核身份全红，
// 而策略文件动不了（改了 init 起不来）；反过来，一个刷了别家 vendor 分区的机器
// 内核身份可能全绿，策略指纹却是别家的。
//
// 四态与那份设计文档 §5.3 一致，沉默绝不等于通过。
func surviveChannelSelinuxPolicy(decl surviveDecl) surviveChannel {
	sel := selinuxVendorEvidenceOf(decl.parameters)
	switch {
	case !sel.Present:
		return surviveChannel{"kernel.selinuxPolicy", "SELinux 策略厂商指纹", layerBuild, surviveMissing,
			"字段集 33 之前没有这一项，这次采集没做这项核对"}
	case !sel.Parsed:
		return surviveChannel{"kernel.selinuxPolicy", "SELinux 策略厂商指纹", layerBuild, surviveUnread,
			"带了这一项但解析不了（或一个文件都没读到）"}
	default:
		socID, family := declaredFamily(decl.parameters)
		switch {
		case family == "":
			return surviveChannel{"kernel.selinuxPolicy", "SELinux 策略厂商指纹", layerBuild, surviveNoReference,
				"声明的 SoC 未登记（" + orNone(socID) + "），没有家族可对"}
		case len(sel.confirmedFamily(family)) > 0:
			// 确认本家族：阈值 1，它不指控任何人。
			return surviveChannel{"kernel.selinuxPolicy", "SELinux 策略厂商指纹", layerBuild, surviveAgree,
				"策略里命中本家族 token：" + strings.Join(sel.confirmedFamily(family), "/")}
		default:
			// 指控外家族：阈值 5，单个 token 的巧合不能定罪。
			foreign := sel.foreignFamilies(family)
			if len(foreign) > 0 {
				name := sortedFamilyNames(foreign)[0]
				return surviveChannel{"kernel.selinuxPolicy", "SELinux 策略厂商指纹", layerBuild, surviveConflict,
					"策略里命中 " + name + " 家族的 token（" + strings.Join(foreign[name], "/") +
						"），与声明的 " + family + " 家族不符"}
			}
			reason := "读了 " + strconv.Itoa(sel.Files) + " 个文件、" + strconv.Itoa(sel.Bytes) +
				" 字节，但没有命中任何厂商词"
			if sel.anyTokenPresent() {
				reason = "读了 " + strconv.Itoa(sel.Files) + " 个文件、" + strconv.Itoa(sel.Bytes) +
					" 字节，出现了厂商词但次数低于指认下限（" + strconv.Itoa(selinuxVendorAttributionFloor) + "）"
			}
			return surviveChannel{"kernel.selinuxPolicy", "SELinux 策略厂商指纹", layerBuild, surviveNoReference, reason}
		}
	}
}

// 通道十二：固件身份（DMI / virtio / hypervisor flag）。
//
// 打分侧早就给这两条读数定了价（firmwareVirtualDeductions：DMI 表与 virtio 模块
// 是「内核注册不了、也卸不掉」的硬证据），但 S 板上一直没有它们——于是固件层伪装
// 在板上是半开的。这条通道把同一套读数搬上来，口径照 score 侧搬、不另写一套：
//
//   - **DMI 双向**：ARM 手机不注册 DMI 类，`dmiIdentity=none` 是真机的正面回答；
//     命中 guest 串 = 模拟器。none 与 guest 都进分母，「没回答」不进。
//   - **virtio 单向**：模块列表只能定罪不能背清白（真机列表里没 virtio 不代表
//     读得到），所以命中=conflict，没命中只在 DMI 也答了 none 时一起背清白。
//   - **hypervisor flag 带护栏**：cpuinfo flags 里有 hypervisor = 跑在 hypervisor 上；
//     pKVM 宿主不出这个 flag，所以真机不会误伤。它只进冲突侧。
//
// RESTRICTED / 没读到不进分母：两条都缺 → unread 进缺口清单（「这次没带 DMI 读数」
// 要看得见，不能消失）；只缺一边 → 缺的那边进注。
func surviveChannelFirmwareIdentity(read surviveReader) surviveChannel {
	dmi := read("system.dmiIdentity")
	virtio := read("system.virtualModules")
	feats := read("cpu.features")
	if dmi == "" && virtio == "" {
		return surviveChannel{"firmware.identity", "固件身份", layerFirmware, surviveUnread,
			"system.dmiIdentity 与 system.virtualModules 都没读到；DMI 与 virtio 是固件注册出来的、" +
				"改机层抹不掉，这次采集缺了这两问"}
	}
	problems, notes := []string{}, []string{}
	if dmi != "" {
		switch {
		case dmiIdentityIsGuest(dmi):
			problems = append(problems, "固件暴露 DMI 标识表（ARM 手机不注册 DMI 类）："+dmi)
		case dmi != "none":
			notes = append(notes, "dmiIdentity 的值认不得："+dmi)
		}
	} else {
		notes = append(notes, "dmiIdentity 这次没读到（RESTRICTED/缺失不进分母）")
	}
	if virtio != "" {
		if virtualModulesAreLoaded(virtio) {
			problems = append(problems, "内核加载了虚拟化驱动模块："+virtio)
		} else if virtio != "none" {
			notes = append(notes, "virtualModules 的值认不得："+virtio)
		}
	} else {
		notes = append(notes, "virtualModules 这次没读到（RESTRICTED/缺失不进分母）")
	}
	hypervisor := strings.Contains(strings.ToLower(feats), "hypervisor")
	state := surviveUnread
	detail := "DMI 与 virtio 的值都不成形（既不是 none 也不是 guest 形状），只有 none 能背清白"
	switch {
	case len(problems) > 0:
		state = surviveConflict
		detail = strings.Join(problems, "；")
	case hypervisor:
		// 护栏：pKVM 宿主不出这个 flag，所以真机不会误伤；它只进冲突侧。
		state = surviveConflict
		detail = "cpuinfo flags 有 hypervisor：跑在 hypervisor 上（pKVM 宿主不出这个 flag，不误伤真机）"
	case dmi == "none" && (virtio == "" || virtio == "none"):
		state = surviveAgree
		detail = "真机形状：DMI 类没注册"
		if virtio == "none" {
			detail += "、virtio 模块没加载"
		}
	}
	if len(problems) > 0 && hypervisor {
		detail += "；cpuinfo flags 也有 hypervisor"
	}
	return firmwareChannel(state, detail, notes)
}

// firmwareChannel 把状态、主句与注拼成通道。注永远跟在主句后面。
func firmwareChannel(state string, detail string, notes []string) surviveChannel {
	if len(notes) > 0 {
		detail += "；注：" + strings.Join(notes, "；")
	}
	return surviveChannel{"firmware.identity", "固件身份", layerFirmware, state, detail}
}
