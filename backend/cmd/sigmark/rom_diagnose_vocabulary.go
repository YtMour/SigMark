package main

// rom_diagnose_vocabulary.go 放着 romcheck 的**词表**：常量、每条通道在判定里的作用
// （role）、它落在 ROM 影响线的哪一侧（impact）、以及给人看的三段建议文案。
//
// 为什么单独一份文件：这是全工具唯一"可以说错话"的地方。判据算错了是算错，渲染色错了
// 是排版；而这里写错一句 role，就是在客户面前给这条通道编了一个它没有的作用。它的维护
// 节奏也跟代码不同——score.go 加一个 reader，这里就要补一行，TestROMChannelSpecsAreRealKeys
// 负责在"补漏"和"编造"两个方向上各抓一次。把它和判据放在同一文件里时，这种"文案 vs 逻辑"
// 的区分在一个 1100 行的文件里看不出来。

import "strings"

const (
	romValueDisplayLimit = 48
	romStatusNotArchived = "NOT_ARCHIVED"

	// The two halves of the ROM impact split. See romChannelSpecs and impactWhyText.
	romImpactROM     = "rom"
	romImpactRuntime = "runtime"
)

// ---------------------------------------------------------------------------
// Channel semantics
// ---------------------------------------------------------------------------

// romChannelSpec is what one channel does in this repository's judgement, plus which
// side of the ROM impact line it sits on.
//
// role is one sentence and must be traceable to code: the score rule that reads the
// key, the profile label it feeds, or the explicit "judgement does not read it". note
// explains why the impact classification matters for this particular channel and is
// shown in the impact section.
type romChannelSpec struct {
	role   string
	impact string
	note   string
}

// romChannelSpecs covers every key the judgement actually reads, plus the declaration
// channels a ROM team is most likely to touch. Keys outside this table get a default
// sentence ("the judgement does not read this channel") — which is only true because
// the scoring readers were enumerated first, not assumed. Adding a reader in score.go
// without adding the key here is a doc bug, and TestROMChannelSpecsAreRealKeys catches
// the reverse mistake (a key that no longer exists).
var romChannelSpecs = map[string]romChannelSpec{
	// system —— 声明面。改 ROM 最常见的落点。
	"system.buildId": {role: "档案构建号，R2 配置一致码（system.type/buildId/incremental/patch）的输入",
		impact: romImpactROM, note: "写进 build.prop：改了它只会让同机前后两份报告的机器码对不上，内核读到的实测通道不会跟着变"},
	"system.buildTime": {role: "声明轴 DECLARATION_TIMELINE_INVERSION（5 分）：安全补丁日期晚于构建日期即扣分",
		impact: romImpactROM, note: "构建时间由镜像写入，和 system.patch 成对参与同一条时间线规则"},
	"system.patch": {role: "同一条时间线规则的另一端（5 分）；R2 配置一致码输入",
		impact: romImpactROM, note: "补丁日期追得比构建日期还新时，规则直接判定时间线倒挂"},
	"system.type":        {role: "R2 配置一致码输入（user / userdebug 这类构建类型）", impact: romImpactROM},
	"system.incremental": {role: "R2 配置一致码输入", impact: romImpactROM},
	"system.release":     {role: "档案 Android 版本维度与设备页展示；判定链不读它", impact: romImpactROM},
	"system.romHint": {role: "档案搜索与设备页的 ROM 标识；不参与打分",
		impact: romImpactROM, note: "判定不读它，但改了会让档案搜索与详情和你以为的那版 ROM 对不上"},
	"system.selinux": {role: "行为轴 SELINUX_PERMISSIVE 15 分：值以 Permissive 开头即命中",
		impact: romImpactROM, note: "实时模式由 SELinux 策略与启动参数决定；宽容模式直接扣 15 分"},
	"system.selinuxPolicy": {role: "SELinux 证据通道：归档但判定只读 system.selinux 的模式串",
		impact: romImpactROM},
	"system.selinuxBootHint": {role: "SELinux 证据通道（启动侧线索）：归档但判定不读",
		impact: romImpactROM},
	"system.selinuxBuildHint": {role: "SELinux 证据通道（构建侧线索）：归档但判定不读",
		impact: romImpactROM},
	"system.selinuxEvidence": {role: "宽容模式判定的读法依据：非 exact 时该标签降级为 insufficient，不命中",
		impact: romImpactROM, note: "推断值不会冒充事实——这是判定链对「读不到」的诚实处理"},
	"system.model": {role: "身份对 system.model ↔ system.propertyModel；不一致 → 25 分 DECISIVE_IDENTITY_APP_UID（结论 D）",
		impact: romImpactROM, note: "两侧都是属性：同时改一致才不会触发；只改一侧反而制造矛盾"},
	"system.propertyModel": {role: "身份对 system.model ↔ system.propertyModel（App 进程内的属性读数）",
		impact: romImpactROM},
	"system.device": {role: "身份对 system.device ↔ system.propertyDevice；同时是虚拟化黑名单输入（sdk_gphone 前缀）",
		impact: romImpactROM},
	"system.propertyDevice": {role: "身份对 system.device ↔ system.propertyDevice",
		impact: romImpactROM},
	"system.sku": {role: "身份对 system.sku ↔ system.hardwareSku；只有这一对不一致时 15 分、非决定性",
		impact: romImpactROM},
	"system.hardwareSku": {role: "身份对 system.sku ↔ system.hardwareSku；只有这一对不一致时 15 分、非决定性",
		impact: romImpactROM},
	"system.api": {role: "身份对是否适用 SKU 那一对的门：API 1–30 且没有 system.sku 时跳过该对",
		impact: romImpactROM, note: "API 级别由镜像决定，它决定哪几对身份通道参与判定"},
	"system.brand":        {role: "档案 brand 维度筛选与展示；不参与打分", impact: romImpactROM},
	"system.manufacturer": {role: "档案展示；不参与打分", impact: romImpactROM},
	"system.board":        {role: "SoC 声明的解析输入（declaredSoc）；H2 硬件一致码输入", impact: romImpactROM},
	"system.boardPlatform": {role: "SoC 声明解析 + 结构性虚拟化通道（平台串不像 SoC 代号时命中 35 分决定性证据）",
		impact: romImpactROM, note: "它读的是 ro.board.platform，一次 setprop 就能改；判定里只是软通道"},
	"system.bootHardware":    {role: "设备身份历史里的启动硬件声明；判定链不直接读", impact: romImpactROM},
	"system.socModel":        {role: "SoC 声明解析的第一优先级通道", impact: romImpactROM},
	"system.socManufacturer": {role: "SoC 厂商声明；判定链不读", impact: romImpactROM},
	"system.initialSdk": {role: "H2 一致码输入 + 使用轴 U2：出厂 SDK 年份 vs 开机次数",
		impact: romImpactROM, note: "出厂 API 级别写在镜像里，改它会改变「这台机器自称哪一代」"},
	"system.partitionBuildDates": {role: "使用轴 U1：最老分区年份 vs 开机次数，命中扣 12 分 FRESH_BOOT_ON_AGED_ROM",
		impact: romImpactROM, note: "分区构建日期由镜像写入：重打包不改日期，就会出现「新系统配旧分区」"},
	"system.bootCount": {role: "使用轴计数端：与分区日期或出厂 SDK 成对才可判",
		impact: romImpactRuntime, note: "刷 ROM 会把它清零——它能反映「刚刷过机」，因此不是身份证据"},
	"system.bootQemu": {role: "字段集 26 起：=1 时 35 分决定性虚拟化证据",
		impact: romImpactROM, note: "读 ro.boot.qemu（bootloader 启动时写入）：它能加证据，被删掉却证明不了什么，所以只作决定性加分项"},
	"system.dmiIdentity": {role: "字段集 27 起：读到 DMI 表即 35 分决定性虚拟化证据",
		impact: romImpactROM, note: "内核注册的固件表；真机没有这张表，改属性也造不出来"},
	"system.virtualModules": {role: "字段集 27 起：/sys/module 列表，读到 virtio 等即虚拟化证据",
		impact: romImpactROM},
	"system.product": {role: "虚拟化黑名单输入（sdk_gphone 前缀）", impact: romImpactROM},
	"system.uptime":  {role: "运行时长；判定链不读", impact: romImpactRuntime},

	// cpu —— 内核口径。
	"cpu.cpuCapacity": {role: "字段集 24 起：与 SoC 画像比对，命中另一颗已登记 SoC → DECISIVE_FOREIGN_PROFILE（结论 D）",
		impact: romImpactROM, note: "内核按实际核心类型写入算力权重；改属性改不动它，改它就要改设备树"},
	"cpu.cpuParts": {role: "内核 MIDR 部件集（身份级）：指向未登记芯片 → DECISIVE_PROFILE_UNMATCHED（结论 D）",
		impact: romImpactROM, note: "来自内核寄存器，setprop 够不到"},
	"cpu.cpufreqTable": {role: "字段集 28 起：内核 OPP 阶梯，与 SoC 画像比对，永不决定性",
		impact: romImpactROM, note: "设备树在启动时写下的频率阶梯；伪造它要改内核或拦 sysfs"},
	"cpu.hardware": {role: "虚拟化黑名单输入（ranchu/goldfish/vbox86 等）+ H2 一致码输入",
		impact: romImpactROM},
	"cpu.cpuInfo": {role: "结构性虚拟化通道：/proc/cpuinfo 全分块特征指向虚拟机即 35 分决定性证据",
		impact: romImpactROM, note: "只读的 /proc 文件：改属性改不到它，所以它是这条规则里较硬的那一半"},
	"cpu.coresConfigured": {role: "H2 硬件一致码输入（配置核数）", impact: romImpactROM},
	"cpu.abis":            {role: "P2 商品一致码输入（支持的 ABI 列表）", impact: romImpactROM},

	// memory —— 内核口径与运行期快照。
	"memory.totalRam": {role: "RAM 离散度通道：三条内存读数相差 >8% 计 30 分硬件冲突（非身份级）",
		impact: romImpactROM, note: "三条读数由不同接口给出，改它们只会制造互相对不上的数字"},
	"memory.physicalRam":    {role: "RAM 离散度通道之一（30 分硬件冲突，非身份级）", impact: romImpactROM},
	"memory.kernelMemTotal": {role: "RAM 离散度通道之一（30 分硬件冲突，非身份级）", impact: romImpactROM},
	"memory.cmaTotal": {role: "字段集 24 起：CMA 预留池与 SoC 画像比对，命中另一颗已登记 SoC → DECISIVE_FOREIGN_PROFILE",
		impact: romImpactROM, note: "内核启动时从设备树/命令行预留，改它要改内核或 cmdline"},
	"memory.availableRam": {role: "判定链不读：采样时刻的可用内存，随运行状态波动",
		impact: romImpactRuntime, note: "同一台机器两次采样必然不同——拿它当身份证据会让报告自相矛盾"},

	// runtime / environment。
	"runtime.glesRenderer": {role: "GPU 族通道（身份级）：与声明 SoC 的 GPU 族不符 → DECISIVE_PROFILE_UNMATCHED",
		impact: romImpactROM, note: "GLES 渲染器串来自厂商驱动；改 Build/属性动不到它"},
	"environment.overlayDeviceCodename": {role: "镜像 overlay 代号通道：与 system.device 不一致 → OVERLAY_CODENAME_MISMATCH 15 分",
		impact: romImpactROM, note: "代码从已加载的 overlay 文件名里取代号：改属性不会重建这些文件"},
	"environment.overlayEvidence": {role: "环境维度是否被采集的标记（字段集 25 起）；值本身不参与打分",
		impact: romImpactROM, note: "记录分区 overlay 布线；缺了它，字段集 <26 时环境维度记 unknown"},
	"environment.verityMode":            {role: "rom_verification 标签：只展示，不计分", impact: romImpactRuntime},
	"environment.buildDebuggable":       {role: "rom_verification 标签：只展示，不计分", impact: romImpactRuntime},
	"environment.drmSecurityLevel":      {role: "software_drm 标签：只展示，不计分（L3 是播放能力，不是伪装信号）", impact: romImpactRuntime},
	"environment.verifiedBoot":          {role: "声明轴 ATTESTATION_CONFLICT（15 分）：自述启动链与认证记录矛盾时命中", impact: romImpactRuntime},
	"environment.keyProtection":         {role: "同一条认证矛盾规则的另一端（15 分）", impact: romImpactRuntime},
	"environment.hookSignals":           {role: "行为轴 HOOK_INJECTION 25 分：frida/xposed 等痕迹不是 none 即命中", impact: romImpactRuntime},
	"environment.rootMountHints":        {role: "HOOK_INJECTION 的第二条通道（overlay/tmpfs 挂载线索）", impact: romImpactRuntime},
	"environment.rootManagerVisible":    {role: "行为轴 ROOT_MANAGER_VISIBLE 12 分：可见 root 管理器即命中", impact: romImpactRuntime},
	"environment.tracerPid":             {role: "行为轴 DEBUGGER_ATTACHED 20 分：TracerPid ≠ 0 即命中", impact: romImpactRuntime},
	"environment.userProfile":           {role: "行为轴 MULTI_OPEN 8 分：secondary/managed 用户即命中", impact: romImpactRuntime},
	"environment.capBnd":                {role: "只归档不打分：zygote fork 出的应用进程边界集恒为 0000000000000000", impact: romImpactRuntime},
	"environment.capturePlan":           {role: "采样方案记录：决定 dossier 里「为什么没采到」，不改分数", impact: romImpactRuntime},
	"environment.capturePhoneAccess":    {role: "电话权限是否授予：只决定 dossier 的缺项原因", impact: romImpactRuntime},
	"environment.captureLocationAccess": {role: "定位精度是否授予：只决定 dossier 的缺项原因", impact: romImpactRuntime},
	"environment.captureLocationSwitch": {role: "定位开关状态：只决定 dossier 的缺项原因", impact: romImpactRuntime},
	"app.debuggerConnected":             {role: "行为轴 DEBUGGER_ATTACHED 20 分：已连接调试器即命中", impact: romImpactRuntime},
}

// romImpactDefaultNote is the explanation attached to a channel nobody wrote a spec for.
func romImpactDefaultNote(impact string) string {
	if impact == romImpactROM {
		return "由镜像 / 内核 / 设备树 / SELinux 策略写入：改它只动声明面，和内核读到的实测通道对不上就自相矛盾"
	}
	return "改 ROM 改变不了判定结论：要么由内核/硬件决定，要么只是运行期快照，要么判定链根本不读"
}

// romChannelImpact classifies a key. Order matters: the curated table wins, then the
// repository's own snapshot/configuration split (dossierFieldKind), then the default.
//
// The dynamic partition rows are not in the dictionary — they are a regexp, not a key —
// and they are build dates out of the image, so they belong on the ROM side.
func romChannelImpact(key string) (string, string) {
	if spec, ok := romChannelSpecs[key]; ok {
		note := spec.note
		if note == "" {
			note = romImpactDefaultNote(spec.impact)
		}
		return spec.impact, note
	}
	if strings.HasPrefix(key, "system.partition_") {
		return romImpactROM, "分区构建日期由镜像写入；使用轴只读 system.partitionBuildDates 这一条聚合通道"
	}
	group, name, _ := strings.Cut(key, ".")
	if dossierFieldKind(group, name) == "snapshot" {
		return romImpactRuntime, "运行期快照：每次采样都可能不同，不构成身份证据"
	}
	return romImpactRuntime, "判定链不读这条通道（改它不改变分数）"
}

func romChannelRole(key string) string {
	if spec, ok := romChannelSpecs[key]; ok {
		return spec.role
	}
	return "判定链不读这条通道（只归档）"
}

func romChannelIsCurated(key string) bool {
	_, ok := romChannelSpecs[key]
	return ok
}

// impactWhyText is the one paragraph a ROM team should read before it edits anything.
// Every claim in it is a rule that exists in this repository, not generic advice.
const impactWhyText = "改 ROM 能改的通道集中在声明面（声明轴 40 分）与硬件身份通道上；" +
	"cpu.cpuCapacity、memory.cmaTotal、cpu.cpuParts、runtime.glesRenderer 这些内核实测通道一旦和声明对不上，" +
	"就会产出 DECISIVE_FOREIGN_PROFILE 或 DECISIVE_PROFILE_UNMATCHED，把结论直接钉在 D。" +
	"所以「美化」系统属性不会让判定变好：内核实测通道不会跟着改，报告只会自相矛盾。" +
	"反过来，运行期通道（memory.availableRam、display.refresh、电池/网络读数）每次采样都在动，" +
	"把它们当身份证据只会让同一台机器两次采样互相矛盾——这也是同一台机器两次对比才是 ROM 改动效果的原因。"

const restrictedAdviceText = "系统拒绝读取 —— 这是 SELinux 策略或 API 分级造成的，不是硬件没有。" +
	"这类通道在自定义 ROM 上通常能怎么放开（通用方向，具体按你们自己的策略定）：放宽 SELinux 标签、" +
	"把 targetSdk 对应的 API 分级提上去、或改用不需要权限的等价接口。"

const notArchivedAdviceText = "这份报告没这个字段 —— 不代表手机不支持，也不代表改 ROM 能解决。" +
	"没归档≠不支持：它是「这次采集没有这一行」，字段集定义了、但报告里没有。常见原因有两种：" +
	"采样方案之外的实验通道（network / usb / gnss）本来就不会出现；以及 App/字段集版本偏旧，那条通道还没被采集。"
