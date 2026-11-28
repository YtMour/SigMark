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
//     sentence below cites the rule that reads the key (score.go / device_profile.go /
//     hardware_facts.go), and TestROMChannelSpecsAreRealKeys pins the key list against
//     the field dictionary, so an invented key is a test failure rather than a lie in
//     front of a customer.
//
// The value truncation rule is deliberately asymmetric: the human table cuts at 48
// runes because some values are kilobyte-scale lists (cpu.cpuInfo, cpu.cpufreqTable),
// while --json carries the full archived value plus the truncated form, so a script can
// diff what a person sees against what was actually archived.

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"time"
)

const (
	// romCheckVersion is the JSON shape version, bumped whenever a consumer would have
	// to change a field name or a meaning. Stable field names matter more here than
	// anywhere else in the repo: this output is the input of ROM teams' own scripts.
	romCheckVersion      = "sigmark-romcheck/1"
	romValueDisplayLimit = 48
	romCheckInputLimit   = 8 << 20 // a real report is <128 KiB; this only stops a runaway file
	romStatusNotArchived = "NOT_ARCHIVED"

	// The two halves of the ROM impact split. See romChannelSpecs and impactWhyText.
	romImpactROM     = "rom"
	romImpactRuntime = "runtime"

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

// ---------------------------------------------------------------------------
// Human rendering
// ---------------------------------------------------------------------------

func renderROMCheckHuman(out io.Writer, result romCheckResult) {
	fmt.Fprintf(out, "SigMark ROM 体检  %s\n", romCheckVersion)
	fmt.Fprintln(out, "只读本地报告：不发网络请求、不连数据库。")
	source := result.Input.Source
	if source == "" {
		source = "stdin"
	}
	fmt.Fprintf(out, "输入        %s（%s 形状）\n", source, romShapeLabel(result.Input.Shape))
	romRule(out)

	romHeaderLine(out, "机型", romOrDash(result.Report.Model))
	romHeaderLine(out, "设备代号", romOrDash(result.Report.Device))
	romHeaderLine(out, "Android API", fmt.Sprintf("%d", result.Report.AndroidAPI))
	romHeaderLine(out, "字段集", romFieldSetLabel(result.Report))
	romHeaderLine(out, "schema", fmt.Sprintf("%d", result.Report.SchemaVersion))
	romHeaderLine(out, "采集时间", romCapturedAt(result.Report.CapturedAtEpochMs))
	romHeaderLine(out, "App 版本", romOrDash(result.Report.AppVersion))
	romRule(out)

	totals := result.Totals
	fmt.Fprintf(out, "通道统计    报告内 %d 条：可用 %d / 被拒绝 %d / 不可用 %d / 异常 %d\n",
		totals.Archived, totals.Available, totals.Restricted, totals.Unavailable, totals.Error)
	fmt.Fprintf(out, "字段集定义  %d 条，本份报告未上报 %d 条\n", totals.Expected, totals.NotArchived)
	fmt.Fprintf(out, "结论        %s\n", result.Verdict.Sentence)
	romRule(out)

	fmt.Fprintln(out, "\n按 group 分段的通道表（VALUE 超过 48 字符截断，--json 保留完整值）")
	renderROMGroupTables(out, result.Channels)

	renderROMDiagnosis(out, result)
	renderROMImpact(out, result.Impact)
	renderROMGates(out, result.Gates)

	fmt.Fprintln(out, "\n提示：脚本请用 --json（字段名稳定、值不截断）；换 ROM 后的对比见 docs/ROM-TESTING.md。")
}

func romShapeLabel(shape string) string {
	if shape == "detail" {
		return `{"report":{…}}`
	}
	return "上传契约本体"
}

func romRule(out io.Writer) {
	fmt.Fprintln(out, strings.Repeat("-", 72))
}

func romHeaderLine(out io.Writer, label, value string) {
	pad := 10 - displayWidth(label)
	if pad < 1 {
		pad = 1
	}
	fmt.Fprintf(out, "%s%s%s\n", label, strings.Repeat(" ", pad), value)
}

func romOrDash(value string) string {
	if strings.TrimSpace(value) == "" {
		return "-"
	}
	return value
}

func romFieldSetLabel(report romCheckHeader) string {
	if !report.FieldSetCarried {
		return fmt.Sprintf("未携带（schemaVersion=%d，字段集概念从 schemaVersion 4 开始）", report.SchemaVersion)
	}
	if report.FieldSetVersion > latestFieldSet {
		return fmt.Sprintf("%d（比本二进制的 %d 新）", report.FieldSetVersion, latestFieldSet)
	}
	return fmt.Sprintf("%d / 本二进制 %d", report.FieldSetVersion, latestFieldSet)
}

func romCapturedAt(epochMs int64) string {
	if epochMs <= 0 {
		return "未携带"
	}
	return time.UnixMilli(epochMs).Local().Format("2006-01-02 15:04:05 -0700")
}

func renderROMGroupTables(out io.Writer, channels []romChannel) {
	order := make([]string, 0, len(dossierGroups)+2)
	known := make(map[string]bool, len(dossierGroups))
	for _, group := range dossierGroups {
		order = append(order, group)
		known[group] = true
	}
	extra := make([]string, 0, 2)
	for _, channel := range channels {
		if !known[channel.Group] {
			known[channel.Group] = true
			extra = append(extra, channel.Group)
		}
	}
	sort.Strings(extra)
	order = append(order, extra...)
	for _, group := range order {
		rows := make([]romChannel, 0, 16)
		for _, channel := range channels {
			if channel.Group == group {
				rows = append(rows, channel)
			}
		}
		if len(rows) == 0 {
			continue
		}
		fmt.Fprintf(out, "\n[%s] %d 条\n", group, len(rows))
		renderROMTable(out, rows)
	}
}

func renderROMTable(out io.Writer, rows []romChannel) {
	header := [4]string{"KEY", "STATUS", "VALUE", "来源"}
	widths := [4]int{}
	for i, cell := range header {
		widths[i] = displayWidth(cell)
	}
	table := make([][4]string, 0, len(rows))
	for _, channel := range rows {
		value := channel.DisplayValue
		if channel.Value == nil {
			value = "-"
		} else if value == "" {
			value = `""`
		}
		source := romOrDash(channel.Source)
		cell := [4]string{channel.Key, channel.Status, value, source}
		for i := range cell {
			if width := displayWidth(cell[i]); width > widths[i] {
				widths[i] = width
			}
		}
		table = append(table, cell)
	}
	write := func(cell [4]string) {
		var line strings.Builder
		for i, text := range cell {
			line.WriteString(text)
			if i < len(cell)-1 {
				pad := widths[i] - displayWidth(text) + 2
				if pad < 1 {
					pad = 1
				}
				line.WriteString(strings.Repeat(" ", pad))
			}
		}
		line.WriteString("\n")
		io.WriteString(out, line.String())
	}
	write(header)
	for _, cell := range table {
		write(cell)
	}
}

func renderROMDiagnosis(out io.Writer, result romCheckResult) {
	fmt.Fprintln(out, "\n诊断结论")
	romRule(out)

	restricted := filterROMStatus(result.Channels, "RESTRICTED")
	fmt.Fprintf(out, "1) RESTRICTED（系统拒绝读取）：%d 条\n", len(restricted))
	if len(restricted) == 0 {
		fmt.Fprintln(out, "   这份报告没有被系统拒绝的通道。")
	} else {
		fmt.Fprintln(out, "   "+restrictedAdviceText)
		for _, channel := range restricted {
			detail := ""
			if channel.Errno != nil {
				detail = fmt.Sprintf("errno=%d  ", *channel.Errno)
			}
			if channel.Source != "" {
				detail += "来源 " + channel.Source
			}
			if channel.Reason != "" {
				detail += "  原因 " + channel.Reason
			}
			fmt.Fprintf(out, "   %-40s %s\n", channel.Key, strings.TrimSpace(detail))
		}
	}

	missing := result.NotArchived
	fmt.Fprintf(out, "\n2) NOT_ARCHIVED（缺字段）：%d 条\n", len(missing))
	if len(missing) == 0 {
		fmt.Fprintln(out, "   本字段集定义的通道都在这份报告里。")
	} else {
		fmt.Fprintln(out, "   "+notArchivedAdviceText)
		if len(result.Impact.MissingROM) > 0 {
			fmt.Fprintln(out, "   其中改 ROM 会影响判定的通道缺了这些（照样只代表「没这个字段」）：")
			for _, line := range romKeysByGroup(result.Impact.MissingROM) {
				fmt.Fprintf(out, "     %s\n", line)
			}
		}
		other := len(missing) - len(result.Impact.MissingROM)
		if other > 0 {
			fmt.Fprintf(out, "   其余 %d 条是非判定/运行期通道，缺了不改变身份结论。\n", other)
		}
	}

	available := filterROMStatus(result.Channels, "AVAILABLE")
	fmt.Fprintf(out, "\n3) AVAILABLE（可用）：%d 条，下面写它们在判定里的作用\n", len(available))
	scored := make([]romChannel, 0, len(available))
	for _, channel := range available {
		if romChannelIsCurated(channel.Key) {
			scored = append(scored, channel)
		}
	}
	if len(scored) == 0 {
		fmt.Fprintln(out, "   这份报告里没有进入判定链的可用通道。")
	} else {
		width := 0
		for _, channel := range scored {
			if w := displayWidth(channel.Key); w > width {
				width = w
			}
		}
		if width > 52 {
			width = 52
		}
		for _, channel := range scored {
			pad := width - displayWidth(channel.Key)
			if pad < 1 {
				pad = 1
			}
			fmt.Fprintf(out, "   %s%s%s\n", channel.Key, strings.Repeat(" ", pad), channel.Role)
		}
	}
	if result.Diagnosis.UnscoredAvailable > 0 {
		fmt.Fprintf(out, "   其余 %d 条可用通道不进入判定链（上表已列出，改它们不影响分数）。\n",
			result.Diagnosis.UnscoredAvailable)
	}
}

func renderROMImpact(out io.Writer, impact romImpact) {
	fmt.Fprintln(out, "\nROM 影响面")
	romRule(out)
	fmt.Fprintf(out, "A. 改 ROM（镜像 / 内核 / 设备树 / SELinux 策略）能改的通道：%d 条\n", len(impact.ROM))
	if len(impact.ROM) == 0 {
		fmt.Fprintln(out, "   这份报告没有归档到任何改 ROM 能动的通道。")
	} else {
		width := 0
		for _, entry := range impact.ROM {
			if w := displayWidth(entry.Key); w > width {
				width = w
			}
		}
		for _, entry := range impact.ROM {
			value := entry.DisplayValue
			if value == "" {
				value = "-"
			}
			fmt.Fprintf(out, "   %s%s %-11s %s\n", entry.Key, strings.Repeat(" ", width-displayWidth(entry.Key)),
				entry.Status, truncateForLine(value, 32))
			fmt.Fprintf(out, "   %s%s%s\n", strings.Repeat(" ", width), strings.Repeat(" ", 12), entry.Note)
		}
	}

	fmt.Fprintf(out, "\nB. 改 ROM 不该当身份证据的通道：%d 条\n", len(impact.Runtime))
	if len(impact.Runtime) == 0 {
		fmt.Fprintln(out, "   没有这类通道。")
	} else {
		for _, entry := range impact.Runtime {
			value := entry.DisplayValue
			if value == "" {
				value = "-"
			}
			fmt.Fprintf(out, "   %-46s %-11s %s\n", entry.Key, entry.Status, truncateForLine(value, 28))
		}
		fmt.Fprintln(out, "   说明：display.* 全部通道判定链都不读（刷新率、窗口尺寸、可见显示器还会随采样变化），")
		fmt.Fprintln(out, "         memory.availableRam、电池与网络读数同理——它们描述的是「采样的那一刻」。")
	}
	fmt.Fprintln(out, "\n为什么这个分法对判定重要：")
	fmt.Fprintln(out, "   "+impactWhyText)
	if len(impact.MissingROM) > 0 {
		fmt.Fprintf(out, "\n   本份报告未归档、但属于 A 类的通道有 %d 条，清单见上面「诊断结论」第 2 节。\n",
			len(impact.MissingROM))
	}
	if impact.MissingRuntime > 0 {
		fmt.Fprintf(out, "   另有 %d 条 B 类通道本份报告未归档。\n", impact.MissingRuntime)
	}
}

func renderROMGates(out io.Writer, gates romGates) {
	fmt.Fprintln(out, "\n字段集闸门")
	romRule(out)
	if gates.VerdictAllowed {
		fmt.Fprintln(out, "   结论闸门：字段集 ≥ 24，后台会给出 band。")
	} else {
		fmt.Fprintln(out, "   结论闸门：字段集 < 24，后台拒绝出结论（field_set_too_old）——修法只有换新字段集重采。")
	}
	if gates.EnvironmentJudged {
		fmt.Fprintln(out, "   环境闸门：字段集 ≥ 26，环境维度可判（system.bootQemu 等通道在档）。")
	} else if gates.VerdictAllowed {
		fmt.Fprintln(out, "   环境闸门：字段集 24/25，环境维度记 unknown（field_set_no_environment）；数值分照给。")
	} else {
		fmt.Fprintln(out, "   环境闸门：结论闸门已经拦住了这份报告，不再叠一条环境缺口。")
	}
	for _, note := range gates.Notes {
		fmt.Fprintln(out, "   注："+note)
	}
}

func filterROMStatus(channels []romChannel, status string) []romChannel {
	out := make([]romChannel, 0, 8)
	for _, channel := range channels {
		if channel.Status == status {
			out = append(out, channel)
		}
	}
	return out
}

// romKeysByGroup turns a flat key list into one line per group, so a missing-channel
// list does not consume a screen per channel.
func romKeysByGroup(keys []string) []string {
	grouped := make(map[string][]string, 4)
	order := make([]string, 0, 4)
	for _, key := range keys {
		group, name, _ := strings.Cut(key, ".")
		if _, ok := grouped[group]; !ok {
			order = append(order, group)
		}
		grouped[group] = append(grouped[group], name)
	}
	lines := make([]string, 0, len(order))
	for _, group := range order {
		names := grouped[group]
		sort.Strings(names)
		lines = append(lines, group+": "+strings.Join(names, ", "))
	}
	return lines
}

func truncateForLine(value string, limit int) string {
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	return string(runes[:limit]) + "…"
}

// displayWidth approximates terminal columns: East Asian wide runes count as two. This
// exists so the ASCII columns (STATUS, 来源) line up next to Chinese values, which the
// table would otherwise shift by one column per wide rune.
func displayWidth(text string) int {
	width := 0
	for _, r := range text {
		if r >= 0x1100 && (r <= 0x115F ||
			(r >= 0x2E80 && r <= 0xA4CF) ||
			(r >= 0xAC00 && r <= 0xD7A3) ||
			(r >= 0xF900 && r <= 0xFAFF) ||
			(r >= 0xFE30 && r <= 0xFE6F) ||
			(r >= 0xFF00 && r <= 0xFF60) ||
			(r >= 0xFFE0 && r <= 0xFFE6)) {
			width += 2
			continue
		}
		width++
	}
	return width
}
