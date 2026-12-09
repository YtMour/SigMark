// 行为轴：虚拟化/模拟器痕迹，以及「拒绝读」本身的定价。
//
// 从 score.go 拆出。这一轴是误插事故的高发区：qemu 启动标志、结构型虚拟证据、
// 固件读取被拒三类判据共用同一张「已定价」表（alreadyPriced），插错分支会让某条
// 判据只在别人的分支里执行——代码在、永不运行。独立成文件后这类改动一眼可见。
//
// 拆分（行为轴切分）：本文件只留**编排与汇总**——价目表、五条价目常量、behaviorAxis
// 的执行顺序（五段），以及「这台机器是否已被认定为虚拟」的汇总查询。各条通道的读取
// 与扣分构造搬到 axis_behavior_channels.go。
//
// 为什么按「通道」切，而不是按「凑够行数」切：
//
//   - 行为轴的语义全在顺序与短路里：价目表 → 结构矛盾 → QEMU 启动标志 → 固件通道
//     → 拒绝读。编排全部留在本文件，改顺序时 diff 只落在一处，评审一眼就能看出账本
//     顺序动了；编排一旦分到两个文件，「先扣哪条」就再也无法在一屏里核对。
//   - 每条通道的读取函数和它的定价理由成组搬走。那些注释讲的是「为什么这条通道只能
//     加证据、不能自证清白」（ro.boot.qemu 一条 resetprop 就能删，DMI 表删不掉），
//     它们必须贴在代码旁边；留在编排文件里会变成没人读的引用。
//   - 五个价目常量（三个 35 与一个 10）刻意**不跟着通道走**：它们是同一个事实的不同
//     观测方式，必须并排放才看得出「同价」。分散到两个文件后，下一个人只会调其中
//     一个，而那个错（一台模拟器为一个原因被扣 105 分）正是这些常量在防的事。
//   - 段函数（第 1–5 段）留在这里而不是通道文件：它们只做顺序、短路与闸门，与
//     behaviorAxis 是一块东西；从上往下读，就是读一遍执行顺序。
//
// 搬运纪律：通道函数逐字搬运（函数体与每条定价理由一个字没改）；behaviorAxis 本体
// 按段拆成五个段函数，调用顺序、短路（markerHit）、扣分值全部照原样，并用离线重放
// 75 份归档报告逐字节比对过。本文件若再涨到接近上限，把段函数整体搬去
// axis_behavior_stages.go 即可——它们本身连贯，搬走不用动通道文件。

package main

// Axis-internal weight tables. A label may appear in exactly one table; the
// virtual_build_markers exception is handled explicitly in declarationAxis().
// behaviorScoreTable is the priced part of the behavior axis: six labels, each with a
// nominal point value on the axis's own 0–100 scale.
//
// Two of the ten profile labels are deliberately NOT here — see
// behaviorDisplayOnlyLabels. They stay in the profile (the console shows them) but they
// are not priced and they do not enter this axis's coverage denominator, because a
// coverage number that counts channels nobody scores is measuring the wrong thing.
var behaviorScoreTable = []struct {
	Label    string
	Code     string
	Points   int
	Decisive bool
	Detail   string
}{
	{"hook_injection", "HOOK_INJECTION", 25, false, "hook 或非原生挂载痕迹不是 none"},
	{"debugger_attached", "DEBUGGER_ATTACHED", 20, false, "调试器已连接（直连标志或 TracerPid）"},
	{"selinux_permissive", "SELINUX_PERMISSIVE", 15, false, "SELinux 处于宽容模式"},
	{"root_manager_visible", "ROOT_MANAGER_VISIBLE", 12, false, "可见 root 管理器包"},
	{"multi_open", "MULTI_OPEN", 8, false, "运行在分身／工作资料中"},
	{"virtual_build_markers", "VIRTUAL_BUILD_MARKERS", 35, true, "构建标记指向模拟器或虚拟设备"},
}

// structuralVirtualPoints prices a *self-contradiction*, not a name match.
//
// It exists because VIRTUAL_BUILD_MARKERS is answered by the device itself: it reads
// cpu.hardware / system.product / system.device, three strings an emulator chooses. LDPlayer
// 9 reports qcom / RMX5010 / unicorn and the 35-point decisive rule never fires — measured,
// report ce1bdc7f-f128-4e8b-a225-bbeb2bee7c35, verdict `?`.
//
// The channels behind this constant are different in kind: cpu.cpuInfo is a /proc read the
// emulator passes through from its host, and system.boardPlatform asks whether the platform
// string is a plausible SoC codename at all. Only the first is expensive to fake.
//
// CORRECTION, measured on LDPlayer 9 over adb: system.boardPlatform is read from the
// property ro.board.platform, so it costs one `setprop` — the same price as the three keys
// the blocklist already reads. An earlier version of this comment called it a build
// artifact and implied both channels had to be rewritten by different mechanisms. That was
// wrong. What actually holds is:
//
//	channel 1 (cpuInfo):        /proc/cpuinfo, -r--r--r--, shell writes are denied
//	channel 2 (boardPlatform):  ro.board.platform, one setprop clears it
//
// So the rule's real strength is one hard channel plus one soft one, not two hard ones. Set
// ro.board.platform to a real codename and channel 2 goes blind; the 35 points then rest
// entirely on channel 1. TestRedteamFakingPlatformAloneIsCheap and
// TestRedteamCpuInfoSurvivesPlatformRewrite pin that boundary.
//
// Same 35 points and decisive as the blocklist rule, and the two are mutually exclusive in
// scoring: see structuralVirtualDeduction, which stays silent when the marker rule already
// hit, so one device is never charged twice for one cause (R2).
const structuralVirtualPoints = 35

// qemuBootFlagPoints prices the third virtualisation channel: system.bootQemu == "1".
//
// Same 35 as the other two because it is the same fact observed a third way, and the three
// are mutually exclusive in scoring (see qemuBootFlagDeduction and structuralVirtualDeduction).
// Charging 35 per channel would let one emulator collect 105 points for one cause.
//
// It is the weakest of the three, not the strongest, despite coming from the bootloader:
// a property can be deleted, and a deleted property is indistinguishable from one that was
// never set. So it can only add evidence — its absence proves nothing.
const qemuBootFlagPoints = 35

// firmwareVirtualPoints prices the two channels that are not properties: DMI presence and
// loaded virtio drivers. Same 35 as the rest because it is the same fact again, and all
// five channels are mutually exclusive in scoring (see firmwareVirtualDeductions).
const firmwareVirtualPoints = 35

// behaviorDisplayOnlyLabels are the profile labels this axis reports but does not price.
// Naming them is the whole point: an omission that is written down can be reviewed, and
// TestScoreBehaviorAccountsForEveryLabel fails if a new label is added to the profile and
// silently dropped here — which is exactly what happened to these two.
//
// Why not price them:
//   - software_drm: a Widevine L3 tier is a playback capability, not a disguise signal.
//     The clean MI 8 anchor reports L3; pricing it would turn a stock device into a
//     "有疑点" one, i.e. a false positive on the negative control.
//   - rom_verification: verity off / debuggable is a real state, but on its own it says
//     the bootloader is unlocked, which is a normal choice rather than evidence of a
//     misdescribed device. Worth showing, not worth a band.
//
// The cost of this choice is documented in docs/SECURITY-SCORE.md §2.3 and §5.2: the
// behavior axis has six priced labels, not eight, and its coverage is 6-based.
var behaviorDisplayOnlyLabels = []string{"rom_verification", "software_drm"}

// firmwareReadDeniedPoints prices a *refusal to answer* on the two firmware channels.
//
// Why it exists at all. A denial used to be free. `availableParameter` returns false for a
// RESTRICTED row, so `firmwareVirtualDeductions` skipped it and the ledger showed nothing —
// which told an attacker that closing the door is cheaper than answering. Measured in the
// erasure experiment (本地专题文档 erasure-experiment.md（不进版本库） §4.3): `chmod 000 /sys/module` on
// LDPlayer 9 produced RESTRICTED and the verdict did not move.
//
// Why 10 and not 35, and why not decisive. These two reads are *supposed* to succeed on an
// honest handset — `/sys/module` is `-r-xr-xr-x` on every real device, and `/sys/class/dmi`
// is absent (ENOENT) rather than denied — so a denial is anomalous. But "anomalous" is not
// "convicted": a hardened custom ROM, an enterprise MDM profile, or a vendor SELinux policy
// can deny a plain app the same listing without the device being virtual at all. Charging the
// full 35 would turn a locked-down fleet phone into a confirmed emulator. Ten points is under
// a third of the real proof, so the ledger ranks it as a suspicion, and it is never decisive.
//
// Ten and not eight or twelve: eight and ten are indistinguishable in effect, while ten reads
// as a deliberate fraction of the 35 rather than a tuned constant; twelve is what
// FRESH_BOOT_ON_AGED_ROM already costs, and that is a *measured* fact, whereas this is the
// absence of a measurement — pricing an absence like a measurement would flatten the
// difference the whole score is built on.
//
// What ten points still does: R11 forbids band A as soon as any axis carries a deduction, so
// on an MDM phone this costs the top band. That is a real false-positive cost and it is
// deliberate — "nothing disagreed" cannot be claimed about a device that refused to be read —
// but it is the reason the points stay small: the band is already the whole consequence.
const firmwareReadDeniedPoints = 10

// behaviorAxis prices what the device *does*: the ten profile labels the behaviour table
// owns, plus the three virtualization channels that read raw parameters (structural,
// qemu boot flag, firmware). gates 是可选闸门（见 scoreGateOf）。
//
// 本体只做编排：五段按原顺序依次调用，段与段之间只共享一个状态 markerHit。
// 为什么把「段」和下面的通道函数分开放：段负责**顺序、短路与闸门**（改顺序必须
// 一眼可见），通道函数负责**读哪一个参数、判什么、值多少分**。两者混在一起时，
// 「先扣哪条」就藏在循环和 if 里，评审只能靠读整段代码来确认账本顺序没动。
func behaviorAxis(labels []profileLabel, parameters []Parameter, gates ...scoreGate) (scoreAxis, []scoreCap, []scoreUndetermined) {
	gate := scoreGateOf(gates)
	axis := newScoreAxis(axisBehavior)
	caps := []scoreCap{}
	undetermined := []scoreUndetermined{}

	// 第 1 段：价目表——六条 profile 标签。这一段的判定数/通道数就是轴的覆盖率分母。
	decided, total, markerHit, labelCaps, labelGaps := behaviorLabelChannels(labels, &axis)
	caps = append(caps, labelCaps...)
	undetermined = append(undetermined, labelGaps...)

	// 第 2 段：结构自相矛盾 → QEMU 启动标志。先结构后标志：结构证据更难伪造。
	// markerHit 在段内、段间都当真——一个原因只扣一次（R2）。
	propertyDeductions, propertyCaps, markerHit := behaviorPropertyVirtualChannels(parameters, gate, markerHit)
	axis.Deductions = append(axis.Deductions, propertyDeductions...)
	caps = append(caps, propertyCaps...)

	// 第 3 段：固件与非属性通道（DMI 表、virtio 模块）。setprop/resetprop 动不了它们，
	// 所以它们排在前面两条之后，并且同样服从 markerHit。
	firmwareDeductions, firmwareCaps, markerHit := behaviorFirmwareVirtualChannels(parameters, markerHit)
	axis.Deductions = append(axis.Deductions, firmwareDeductions...)
	caps = append(caps, firmwareCaps...)

	// 第 4 段：拒绝读。A refusal to answer is not a conviction, so it is appended after every
	// decisive channel has had its chance (R2) and it never adds a cap. It is the last thing the
	// axis says because it is the weakest thing the axis can say: something was asked and not
	// answered.
	axis.Deductions = append(axis.Deductions, firmwareReadDeniedDeductions(parameters, markerHit)...)

	// 第 5 段：缺口——命名，不定价，不加 cap，不动 markerHit。
	// The refusal channels are named, not priced. A RESTRICTED cpuInfo is not evidence of
	// anything except that the question went unanswered, and pricing it would mean charging
	// a device for its own lockdown — the same reason FIRMWARE_READ_DENIED sits at 10 and
	// never carries a cap. Before this line the two structural keys were invisible to the
	// ledger: the channel said nothing and the axis printed the same document it prints for
	// a handset that was read and agreed.
	undetermined = append(undetermined, behaviorUndeterminedChannels(parameters, gate)...)

	// environment.capBnd is deliberately NOT priced here. It is collected, projected and
	// archived, and the archived value is always 0000000000000000 for this process — measured
	// on a Pixel 6 and on LDPlayer 14, and true of every app-uid process on both (only init,
	// zygote and system daemons hold 0x1ffffffffff). An app process is forked by zygote with
	// its bounding set cleared, so a threshold over this field can only ever return "normal":
	// a rule that cannot fire is indistinguishable from a rule that never ran, which is the
	// same failure this repository keeps paying for. See field_dictionary.go for what the
	// field is for now — a recorded fact, not a judgement.
	//
	// 收尾必须放在**全部追加之后**：第 2/3 段是往已经建好的轴里追加 35 分扣分，而
	// finalizeScoreAxis 一旦先跑过，印出来的文档就自相矛盾——扣分合计 50 却写着轴分 85
	// （= 100 − 15），加权总分两边都推不出来。LDPlayer 9 上实测过（结构通道正是它触发的
	// 那一条）：轴自称 85，它自己的账本写着 50。所以 finalize 只留在这里一处。
	finalizeScoreAxis(&axis, decided, total)
	return axis, caps, undetermined
}

// behaviorLabelChannels 是第 1 段：定价价目表里的六条 profile 标签。
//
// 单独成段的理由：这是唯一按「标签」走的段，其余四段读原始参数。它的循环里有两条
// 容易被长函数埋掉的规则——命中也必须把读不到的行的缺口报出去（§5.1），以及
// 「未观测」（not_observed，算已判定）与「读数缺失」（default，算未判定）是两件事。
func behaviorLabelChannels(labels []profileLabel, axis *scoreAxis) (decided, total int, markerHit bool,
	caps []scoreCap, undetermined []scoreUndetermined) {
	for _, rule := range behaviorScoreTable {
		label, _ := scoreLabelByCode(labels, rule.Label)
		total++
		switch label.State {
		case "hit":
			decided++
			keys := scoreAvailableKeys(label)
			detail := rule.Detail + "：" + scoreEvidenceSummary(label, keys)
			axis.Deductions = append(axis.Deductions, scoreDeduction{Code: rule.Code, Label: rule.Label,
				Axis: axis.Code, Points: rule.Points, Keys: keys, Detail: detail})
			// §5.1: a hit still has to name the rows it could not read. Otherwise the
			// administrator sees "hook detected" and never learns that the mount-hint row
			// was RESTRICTED, which is the difference between one channel and two.
			if gaps, reason := scoreUnreadableKeys(label); len(gaps) > 0 {
				undetermined = append(undetermined, scoreUndetermined{Axis: axis.Code,
					Keys: gaps, Reason: reason})
			}
			if rule.Decisive {
				caps = append(caps, scoreCap{Code: "DECISIVE_VIRTUAL_BUILD", Band: bandD, Reason: detail})
				markerHit = true
			}
		case "not_observed":
			decided++
		default:
			undetermined = append(undetermined, scoreUndeterminedFor(axis.Code, label))
		}
	}
	return decided, total, markerHit, caps, undetermined
}

// behaviorPropertyVirtualChannels 是第 2 段：两条从原始参数里读出来的虚拟化通道。
//
// One cause, one deduction: the structural channel only speaks when the blocklist
// stayed silent. It adds itself after the table so the deduction order stays stable.
//
// The QEMU boot flag is the third channel, and the last one to speak. It is the
// device's own bootloader telling the kernel it is under QEMU, which is why it is
// priced at the same 35 as the other two: it is the same fact, observed differently.
// It only speaks when neither of the other two did (R2), so a device that reports all
// three does not collect 105 points for one cause.
//
// 环境闸门：字段集 <26 的报告里 system.bootQemu 这条通道根本不存在（since=26）。
// 「不存在」不能被读成「读到了干净的 0」——真机和缺字段的老报告在文档上会变得
// 一模一样，而这恰恰是这一整轮要消灭的那类误读。所以这里不判它：既不扣分，也不
// 让它的缺席冒充阴性，改由第 5 段的环境缺口把它记成 unknown。
func behaviorPropertyVirtualChannels(parameters []Parameter, gate scoreGate, alreadyPriced bool) (deductions []scoreDeduction, caps []scoreCap, markerHit bool) {
	markerHit = alreadyPriced
	if deduction, ok := structuralVirtualDeduction(parameters, markerHit); ok {
		deductions = append(deductions, deduction)
		caps = append(caps, scoreCap{Code: "DECISIVE_VIRTUAL_BUILD", Band: bandD, Reason: deduction.Detail})
		markerHit = true // one cause, one deduction: the qemu flag must not charge again.
	}
	if !gate.environmentUnknown() {
		if deduction, ok := qemuBootFlagDeduction(parameters, markerHit); ok {
			deductions = append(deductions, deduction)
			caps = append(caps, scoreCap{Code: "DECISIVE_VIRTUAL_BUILD", Band: bandD, Reason: deduction.Detail})
			markerHit = true
		}
	}
	return deductions, caps, markerHit
}

// behaviorFirmwareVirtualChannels 是第 3 段。
//
// The firmware and driver channels are stronger than any property, because they are not
// properties: DMI is a table the kernel registers or does not, and /sys/module is the set
// of drivers the running kernel actually loaded. setprop and resetprop cannot touch
// either one. They are still priced the same 35 and still yield to the channels above
// (R2), so a device that trips several of them is charged once.
func behaviorFirmwareVirtualChannels(parameters []Parameter, alreadyPriced bool) (deductions []scoreDeduction, caps []scoreCap, markerHit bool) {
	markerHit = alreadyPriced
	for _, deduction := range firmwareVirtualDeductions(parameters, markerHit) {
		deductions = append(deductions, deduction)
		caps = append(caps, scoreCap{Code: "DECISIVE_VIRTUAL_BUILD", Band: bandD, Reason: deduction.Detail})
		markerHit = true
	}
	return deductions, caps, markerHit
}

// behaviorUndeterminedChannels 是第 5 段：把「问了但没答上」和「字段集里压根没有」分开记成缺口。
//
// 环境闸门：字段集 24/25 的报告没有 environment.overlayEvidence（since=25）与
// system.bootQemu（since=26）——这两条就是这份报告里「环境维度」的全部通道。
// 一条都不存在时，环境既不能判成虚拟，也不能判成干净，只能记成 unknown 并说明
// 原因是字段集，不是权限，也不是设备拒绝回答（那是 RESTRICTED 的语义）。
// 记成一条缺口而不是两条：修法是同一个（换字段集重采），拆成两条会让运维以为
// 有两处独立问题要处理。
func behaviorUndeterminedChannels(parameters []Parameter, gate scoreGate) []scoreUndetermined {
	undetermined := structuralChannelGaps(parameters)
	if gate.environmentUnknown() {
		return append(undetermined, scoreUndetermined{Axis: axisBehavior,
			Keys:   environmentGateKeys(gate),
			Reason: scoreUndecidedFieldSetNoEnvironment})
	}
	return append(undetermined, qemuBootFlagGaps(parameters)...)
}

// virtualEvidenceConfirmed reports whether this capture has already been identified as a
// virtual device, by either of the two channels the behaviour axis prices.
//
// It exists so the usage axis can ask "is this machine already known to be an emulator?"
// without re-deriving the verdict: the marker label is read from the labels that were
// already computed, and the structural channel from the same two parameters the deduction
// reads. No third opinion is formed here.
//
// gates 是可选闸门（见 scoreGateOf）。环境闸门触发时这里也必须跳过 qemu 通道：一条
// 「本轮不判」的通道若还能改变使用轴的 U2 抑制，它就是被一个别的轴的规则偷偷用了，
// 而「不判」这两个字在报告上就成了一句空话。
func virtualEvidenceConfirmed(labels []profileLabel, parameters []Parameter, gates ...scoreGate) bool {
	gate := scoreGateOf(gates)
	if marker, ok := scoreLabelByCode(labels, "virtual_build_markers"); ok && marker.State == "hit" {
		return true
	}
	if len(structuralVirtualEvidence(structuralVirtualRead(parameters))) > 0 {
		return true
	}
	// The boot flag is the third channel, and it must count here too. If it only priced
	// the behaviour axis but did not confirm virtualisation, a device whose sole evidence
	// is ro.boot.qemu=1 would be charged 35 points and then *also* charged 12 for a fresh
	// boot on an aged image — the same cause billed twice, which is what R2 forbids.
	if !gate.environmentUnknown() {
		if _, ok := qemuBootFlagDeduction(parameters, false); ok {
			return true
		}
	}
	// And the firmware channels, for the same reason: a device convicted by its DMI table
	// must not also be charged for a fresh boot on an aged image.
	if len(firmwareVirtualDeductions(parameters, false)) > 0 {
		return true
	}
	return false
}
