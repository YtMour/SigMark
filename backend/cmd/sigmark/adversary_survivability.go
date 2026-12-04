package main

// 身份存活率 S —— 红蓝两边共用的一块记分板。
//
// 背景：检测器（蓝方）与自定义系统（红方）互相攻坚时，最容易退化的状态是「各说各话」：
// 蓝方说「我加了三条通道」，红方说「我改了十处属性」，没人能回答一个简单问题——
// **这次伪装之后，还剩几条独立通道在说同一个谎？**
//
// S 就是这个问题的数：S = 一致的通道数 / (一致 + 冲突)。未读、无参照、我们还没做的通道
// 都不进分母（诚实：算不出来就别假装算过），单独列成缺口。
//
// 三条设计约束：
//
//  1. **只统计「有参照」的通道**。声明一颗未登记的 SoC 时，核集无从判定，记 no-reference，
//     不是「一致」也不是「冲突」。把无法判定算成一致，是这套记分板最容易被自欺的地方。
//  2. **每个通道标注真相层**（declared / kernel / build-artifact / vendor-blob / tee）。
//     红方要伪造某一层的代价完全不同：这比 S 本身更有用，它直接就是红方的攻坚清单。
//  3. **盲测集不参与平均**。留作打分的那台设备/那个 ROM 版本，只能被看，不能被用来调规则。
//     看板里照样显示它，但从「平均 S」里剔除——否则纪律会在一周内消失。

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
)

const adversarySurvivabilityVersion = "sigmark-survivability/1"

// 真相层：这条通道的值是从哪儿来的，也就决定了伪造它的代价。
const (
	layerDeclared = "declared"
	layerKernel   = "kernel"
	layerBuild    = "build-artifact"
	layerVendor   = "vendor-blob"
	layerTEE      = "tee"
)

// 通道状态。agree/conflict 进分母；unread/no-reference 不进；missing 是我们还没有这条通道。
const (
	surviveAgree       = "agree"
	surviveConflict    = "conflict"
	surviveUnread      = "unread"
	surviveNoReference = "no-reference"
	surviveMissing     = "missing"
)

const (
	surviveVerdictConsistent   = "consistent"
	surviveVerdictDisguised    = "disguised"
	surviveVerdictInsufficient = "insufficient"
)

type surviveChannel struct {
	Key    string `json:"key"`
	Label  string `json:"label"`
	Layer  string `json:"layer"`
	State  string `json:"state"`
	Detail string `json:"detail,omitempty"`
}

type surviveReport struct {
	Status        string           `json:"status"`
	Reason        string           `json:"reason,omitempty"`
	Model         string           `json:"model,omitempty"`
	Device        string           `json:"device,omitempty"`
	SocDeclared   string           `json:"socDeclared,omitempty"`
	SocMeasured   string           `json:"socMeasured,omitempty"`
	CoreSet       string           `json:"coreSet,omitempty"`
	Channels      []surviveChannel `json:"channels"`
	Survivability *float64         `json:"survivability"`
	Evaluated     int              `json:"evaluated"`
	Agree         int              `json:"agree"`
	Conflicts     int              `json:"conflicts"`
	Gaps          []string         `json:"gaps,omitempty"`
}

// surviveParams 是通道读取的统一入口。键的拼法与 classifyCluster 一致（group + "." + key）：
// 两处拼法不同会让通道读到空值，而空值看起来和「设备没回答」一模一样。
func surviveParams(parameters []Parameter) func(string) string {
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

// surviveOf 计算一份报告的通道明细与 S。纯函数，测试直接喂参数。
func surviveOf(parameters []Parameter, model string) surviveReport {
	// 先扣掉「文件不是它声称的那个」的读数，再算三条内核通道。
	//
	// 不做这一句的后果很具体：一台装了 libc 投影的机器，/proc/cpuinfo 报的核集
	// 与声明的 SoC 完全自洽，于是 hardware.coreSet 记 agree —— S 被一条根本不是内核
	// 给出的读数抬上去。那是这张表最不该出现的一件事：分数变高，证据变假。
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

	add := func(channel surviveChannel) {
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
	parts := coreParts(read("cpu.cpuParts"))
	switch {
	case len(parts) == 0:
		add(surviveChannel{"hardware.coreSet", "实测核集", layerKernel, surviveUnread, "cpu.cpuParts 没读到"})
	case !known:
		// 声明未登记时不该直接躺平：如果实测核集正面命中另一颗已登记芯片，
		// 那就是「声明不是它」的硬矛盾，而不是「我们没参照」。
		// 保留这层判断意味着红方不能靠「声明一颗表外芯片」把核集通道关掉。
		if id, ok := foreignCores("", parts); ok {
			add(surviveChannel{"hardware.coreSet", "实测核集", layerKernel, surviveConflict,
				"实测核集 " + report.CoreSet + " 正面命中登记芯片 " + id + "，而声明 " + report.SocDeclared + " 不是它"})
			break
		}
		add(surviveChannel{"hardware.coreSet", "实测核集", layerKernel, surviveNoReference,
			"声明的 SoC 未登记，实测核集也没命中任何登记芯片"})
	case sameCoreSet(profile.cores, parts):
		add(surviveChannel{"hardware.coreSet", "实测核集", layerKernel, surviveAgree,
			"核集与声明 SoC 的登记值一致：" + report.CoreSet})
	default:
		add(surviveChannel{"hardware.coreSet", "实测核集", layerKernel, surviveConflict,
			"实测 " + report.CoreSet + "，声明 " + declaredID + " 登记的是 " + coreSetText(profile.cores)})
	}

	// 通道二：cpu_capacity 阶梯（内核按实际核心类型写入）。
	capacity := read("cpu.cpuCapacity")
	switch {
	case capacity == "":
		add(surviveChannel{"hardware.cpuCapacity", "算力权重阶梯", layerKernel, surviveUnread, "cpu.cpuCapacity 没读到"})
	case !known || profile.capacities == "":
		add(surviveChannel{"hardware.cpuCapacity", "算力权重阶梯", layerKernel, surviveNoReference,
			"声明的 SoC 没有登记 capacities"})
	case capacity == profile.capacities:
		add(surviveChannel{"hardware.cpuCapacity", "算力权重阶梯", layerKernel, surviveAgree, capacity})
	default:
		add(surviveChannel{"hardware.cpuCapacity", "算力权重阶梯", layerKernel, surviveConflict,
			"实测 " + capacity + "，登记值 " + profile.capacities})
	}

	// 通道三：CmaTotal（内核启动时预留的连续内存池，设备树值）。
	cmaRaw := read("memory.cmaTotal")
	cma, cmaOK := cmaValue(cmaRaw)
	switch {
	case cmaRaw == "":
		add(surviveChannel{"hardware.cmaTotal", "预留连续内存", layerKernel, surviveUnread, "memory.cmaTotal 没读到"})
	case !known && foreignProfile("", cmaText(cma), func(p socProfile) string { return cmaText(p.cmaMiB) }):
		add(surviveChannel{"hardware.cmaTotal", "预留连续内存", layerKernel, surviveConflict,
			"实测 " + cmaText(cma) + " 命中另一颗登记芯片的预留池，声明 " + report.SocDeclared + " 不是它"})
	case !known || profile.cmaMiB == 0:
		add(surviveChannel{"hardware.cmaTotal", "预留连续内存", layerKernel, surviveNoReference,
			"声明的 SoC 没有登记 CmaTotal"})
	case !cmaOK:
		add(surviveChannel{"hardware.cmaTotal", "预留连续内存", layerKernel, surviveUnread, "CmaTotal 解析失败：" + cmaRaw})
	case cma == profile.cmaMiB:
		add(surviveChannel{"hardware.cmaTotal", "预留连续内存", layerKernel, surviveAgree, cmaText(cma)})
	default:
		add(surviveChannel{"hardware.cmaTotal", "预留连续内存", layerKernel, surviveConflict,
			"实测 " + cmaText(cma) + "，登记值 " + cmaText(profile.cmaMiB)})
	}

	// 通道四：GPU 驱动串（vendor blob，红方可以换，但换了就是另一家的驱动）。
	renderer := read("runtime.glesRenderer")
	gpu := gpuFamilyOf(renderer)
	switch {
	case renderer == "":
		add(surviveChannel{"gpu.family", "GPU 驱动家族", layerVendor, surviveUnread, "runtime.glesRenderer 没读到"})
	case !known && foreignProfile("", gpu, func(p socProfile) string {
		if len(p.gpus) == 0 {
			return ""
		}
		return p.gpus[0]
	}):
		add(surviveChannel{"gpu.family", "GPU 驱动家族", layerVendor, surviveConflict,
			"实测 GPU 家族 " + gpu + " 命中另一颗登记芯片，声明 " + report.SocDeclared + " 不是它"})
	case !known || len(profile.gpus) == 0:
		add(surviveChannel{"gpu.family", "GPU 驱动家族", layerVendor, surviveNoReference,
			"声明的 SoC 没有登记 GPU 家族"})
	case oneOf(gpu, profile.gpus...):
		add(surviveChannel{"gpu.family", "GPU 驱动家族", layerVendor, surviveAgree, gpu})
	default:
		add(surviveChannel{"gpu.family", "GPU 驱动家族", layerVendor, surviveConflict,
			"实测 " + gpu + "，声明 SoC 登记的是 " + strings.Join(profile.gpus, "/")})
	}

	// 通道五：overlay 代号（构建产物）。改机层改属性不会重建构建期生成的 overlay 文件，
	// 所以这条通道抓到的就是「属性与镜像不是一个来源」。
	overlay := read("environment.overlayEvidence")
	overlaySoc := overlaySocToken(overlay)
	switch {
	case overlay == "":
		add(surviveChannel{"build.overlaySoc", "overlay 构建产物代号", layerBuild, surviveUnread,
			"environment.overlayEvidence 没读到"})
	case overlaySoc == "":
		add(surviveChannel{"build.overlaySoc", "overlay 构建产物代号", layerBuild, surviveUnread,
			"overlay 串里没有 soc: 段"})
	case declaredID == "":
		add(surviveChannel{"build.overlaySoc", "overlay 构建产物代号", layerBuild, surviveNoReference,
			"没有可对照的声明 SoC"})
	case strings.Contains(overlaySoc, declaredID) || strings.Contains(declaredID, overlaySoc):
		add(surviveChannel{"build.overlaySoc", "overlay 构建产物代号", layerBuild, surviveAgree, overlaySoc})
	default:
		add(surviveChannel{"build.overlaySoc", "overlay 构建产物代号", layerBuild, surviveConflict,
			"overlay 说 " + overlaySoc + "，声明说 " + declaredID})
	}

	// 通道六：TEE 证明。判定不在这里重写，直接取 score.go 的 attestationEvidence ——
	// 这条通道曾经写成「尚未实现」，而实际上链校验早就有了（VerifyAttestationChain）。
	// 「代码没写」和「这份采集没带链」是两件事：前者是缺口，后者只是未读。
	// 写成 missing 会让这个本来就该能触发、也确实能触发的判定永远不参与 S —— 那是
	// 「一条不会响的警报，和一个没装的警报长得一样」。
	//
	// 四种状态各自落到哪里（这是红方最硬的一关，所以不能含糊）：
	//   Verified → agree：链条验过、信任根是 Google 硬件、challenge 对得上；
	//   Rejected → conflict：验过，但链条是错的（谁改的不用知道）；
	//   Unbound  → conflict：链条自洽，但不属于这一次采集 —— 搬别人的证据；
	//   Absent   → unread：这次没带链，记未读并进缺口清单，不冒充「验过」。
	attestation := attestationEvidence(parameters)
	switch attestation.State {
	case AttestationStateVerified:
		add(surviveChannel{"tee.attestation", "TEE 硬件证明", layerTEE, surviveAgree,
			"链条已验签：" + attestation.RootKind + "；安全级别 " + attestation.SecurityLevel})
	case AttestationStateRejected:
		add(surviveChannel{"tee.attestation", "TEE 硬件证明", layerTEE, surviveConflict,
			"链校验失败：" + attestation.Reason})
	case AttestationStateUnbound:
		// 不记 conflict：没有证据说硬件与声明矛盾，只是这条证据绑不到本次采集。
		// 把它算成冲突会让每一台「链是真的但没挑战值」的机器被误判成伪装失败。
		add(surviveChannel{"tee.attestation", "TEE 硬件证明", layerTEE, surviveNoReference,
			"链条验过但绑不上本次采集（无挑战值或挑战值不合法）：" + attestation.Reason})
	default:
		// 声明接在下面，是因为它同样是「设备自述」，两者要一起读才不会被自述骗。
		add(surviveChannel{"tee.attestation", "TEE 硬件证明", layerTEE, surviveUnread,
			"这次采集没带证明链；设备自述信任根=" + orNone(attestation.Claimed) +
				"，自述 boot state=" + orNone(attestation.ClaimedBootState)})
	}

	// 通道：内核伪文件的身份。
	//
	// 它和上面三条内核通道不是一回事：那三条问「值对不对」，这条问「值是不是内核给的」。
	// 分开列的理由是它们会分裂——一台装了投影的机器，内容可以完全自洽（三条都 agree），
	// 而身份一条都对不上。只有单列一条，读者才能看见「一致」这个词在这里指的是什么。
	//
	// 四种状态互不替代：
	//   没带      → missing：字段集 32 之前没有这一项，那些报告确实没做这项核对
	//   带了坏    → unread ：解析不了，绝不当成通过
	//   带了不一致 → conflict
	//   带了一致   → agree
	provenance := kernelProvenanceOf(parameters)
	switch {
	case !provenance.Present:
		add(surviveChannel{"kernel.provenance", "内核伪文件身份", layerKernel, surviveMissing,
			"字段集 32 之前没有这一项，这次采集没做这项核对"})
	case !provenance.Parsed:
		add(surviveChannel{"kernel.provenance", "内核伪文件身份", layerKernel, surviveUnread,
			"带了这一项但解析不了（形状不合法或没有可用探针）"})
	case len(provenance.projected()) > 0:
		bad := provenance.projected()
		add(surviveChannel{"kernel.provenance", "内核伪文件身份", layerKernel, surviveConflict,
			"内核伪文件的身份与它声称的不一致：" + bad[0].Path + "（" + bad[0].Basis() + "），" +
				"这条读数不是内核给出的"})
	default:
		add(surviveChannel{"kernel.provenance", "内核伪文件身份", layerKernel, surviveAgree,
			"探针的 dev/ino/size/blocks 与路径侧一致，读数确实来自内核"})
	}

	// 通道：SELinux 策略里的厂商指纹。
	//
	// 它和上面那条「内核伪文件身份」是一对，但问的不是同一件事：
	// 内核身份问「读数是不是内核给的」，这条问「这个镜像属于哪个厂商」。
	// 分开列的理由是它们会分裂——一台装了 libc 投影的机器可以让内核身份全红，
	// 而策略文件动不了（改了 init 起不来）；反过来，一个刷了别家 vendor 分区的机器
	// 内核身份可能全绿，策略指纹却是别家的。
	//
	// 四态与那份设计文档 §5.3 一致，沉默绝不等于通过。
	sel := selinuxVendorEvidenceOf(parameters)
	switch {
	case !sel.Present:
		add(surviveChannel{"kernel.selinuxPolicy", "SELinux 策略厂商指纹", layerBuild, surviveMissing,
			"字段集 33 之前没有这一项，这次采集没做这项核对"})
	case !sel.Parsed:
		add(surviveChannel{"kernel.selinuxPolicy", "SELinux 策略厂商指纹", layerBuild, surviveUnread,
			"带了这一项但解析不了（或一个文件都没读到）"})
	default:
		socID, family := declaredFamily(parameters)
		switch {
		case family == "":
			add(surviveChannel{"kernel.selinuxPolicy", "SELinux 策略厂商指纹", layerBuild, surviveNoReference,
				"声明的 SoC 未登记（" + orNone(socID) + "），没有家族可对"})
		case len(sel.confirmedFamily(family)) > 0:
			// 确认本家族：阈值 1，它不指控任何人。
			add(surviveChannel{"kernel.selinuxPolicy", "SELinux 策略厂商指纹", layerBuild, surviveAgree,
				"策略里命中本家族 token：" + strings.Join(sel.confirmedFamily(family), "/")})
		default:
			// 指控外家族：阈值 5，单个 token 的巧合不能定罪。
			foreign := sel.foreignFamilies(family)
			if len(foreign) > 0 {
				name := sortedFamilyNames(foreign)[0]
				add(surviveChannel{"kernel.selinuxPolicy", "SELinux 策略厂商指纹", layerBuild, surviveConflict,
					"策略里命中 " + name + " 家族的 token（" + strings.Join(foreign[name], "/") +
						"），与声明的 " + family + " 家族不符"})
				break
			}
			reason := "读了 " + strconv.Itoa(sel.Files) + " 个文件、" + strconv.Itoa(sel.Bytes) +
				" 字节，但没有命中任何厂商词"
			if sel.anyTokenPresent() {
				reason = "读了 " + strconv.Itoa(sel.Files) + " 个文件、" + strconv.Itoa(sel.Bytes) +
					" 字节，出现了厂商词但次数低于指认下限（" + strconv.Itoa(selinuxVendorAttributionFloor) + "）"
			}
			add(surviveChannel{"kernel.selinuxPolicy", "SELinux 策略厂商指纹", layerBuild, surviveNoReference, reason})
		}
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

func orNone(value string) string {
	if value == "" {
		return "未知"
	}
	return value
}

// surviveAsset 是一台机器（资产）的当前状态 + 身份统计。
//
// S 取「最近一份报告」：红方每改一次，看板要动；把历史混进平均会让改进看起来永远不动。
// 身份数与核集数是**历史折叠**，因为它们要回答「这台机器一共演过多少个角色」。
type surviveAsset struct {
	AssetID     string        `json:"assetId"`
	Reports     int           `json:"reports"`
	Identities  []string      `json:"identities"`
	CoreSets    []string      `json:"coreSets"`
	LastCapture string        `json:"lastCapturedAt,omitempty"`
	Latest      surviveReport `json:"latest"`
	BlindSet    bool          `json:"blindSet"`
	// Worst / Mean 是这台机器历次采样的 S 区间：只看最新一份会被「换回清白身份」骗过，
	// 而这正是伪装实验台最常做的动作。
	Worst       *float64 `json:"worstSurvivability"`
	Mean        *float64 `json:"meanSurvivability"`
	Disguised   int      `json:"disguisedReports"`
	VerdictText string   `json:"verdictText"`
}

// surviveFleet 是看板顶部的总数。平均 S 剔除盲测集——这是纪律的执行点，不是注释。
type surviveFleet struct {
	Version              string   `json:"version"`
	Reports              int      `json:"reports"`
	Assets               int      `json:"assets"`
	Disguised            int      `json:"disguised"`
	Consistent           int      `json:"consistent"`
	Insufficient         int      `json:"insufficient"`
	BlindSetAssets       int      `json:"blindSetAssets"`
	AverageSurvivability *float64 `json:"averageSurvivability"`
	WeakestChannel       string   `json:"weakestChannel,omitempty"`
	Gaps                 []string `json:"gaps"`
	Note                 string   `json:"note"`
}

// surviveAggregate 把报告折成资产行。纯函数，测试直接喂数据。
func surviveAggregate(captures []assetSurviveCapture, blind map[string]bool) ([]surviveAsset, surviveFleet) {
	type bucket struct {
		reports    int
		identities map[string]bool
		coreSets   map[string]bool
		latest     surviveReport
		latestAt   time.Time
		values     []float64
		disguised  int
	}
	buckets := map[string]*bucket{}
	order := []string{}
	for _, capture := range captures {
		if capture.AssetID == "" {
			continue
		}
		item, ok := buckets[capture.AssetID]
		if !ok {
			item = &bucket{identities: map[string]bool{}, coreSets: map[string]bool{}}
			buckets[capture.AssetID] = item
			order = append(order, capture.AssetID)
		}
		item.reports++
		identity := strings.TrimSpace(capture.Report.Model) + "|" + capture.Report.Device
		if strings.Trim(identity, "|") != "" {
			item.identities[identity] = true
		}
		if capture.Report.CoreSet != "" {
			item.coreSets[capture.Report.CoreSet] = true
		}
		if capture.Report.Survivability != nil {
			item.values = append(item.values, *capture.Report.Survivability)
		}
		if capture.Report.Status == surviveVerdictDisguised {
			item.disguised++
		}
		if item.latestAt.IsZero() || capture.CapturedAt.After(item.latestAt) {
			item.latestAt = capture.CapturedAt
			item.latest = capture.Report
		}
	}

	rows := make([]surviveAsset, 0, len(buckets))
	for _, assetID := range order {
		item := buckets[assetID]
		row := surviveAsset{
			AssetID:     assetID,
			Reports:     item.reports,
			Disguised:   item.disguised,
			Identities:  sortedSet(item.identities),
			CoreSets:    sortedSet(item.coreSets),
			Latest:      item.latest,
			BlindSet:    blind[assetID],
			VerdictText: surviveVerdictText(item.latest, len(item.identities), len(item.coreSets)),
		}
		if len(item.values) > 0 {
			// 最差的那一份才是这台机器的真实战绩：只报告最新一份，红方换回「清白身份」
			// 就能把看板刷绿，而这恰恰是伪装实验台最常做的事。
			sum, worst := 0.0, item.values[0]
			for _, value := range item.values {
				sum += value
				if value < worst {
					worst = value
				}
			}
			mean := sum / float64(len(item.values))
			row.Worst, row.Mean = &worst, &mean
		}
		if !item.latestAt.IsZero() {
			row.LastCapture = item.latestAt.UTC().Format(time.RFC3339)
		}
		rows = append(rows, row)
	}
	// 排序：先按 S 从低到高（最惨的最需要看），再按报告数降序。
	sort.SliceStable(rows, func(i, j int) bool {
		left, right := rows[i].Latest.Survivability, rows[j].Latest.Survivability
		if left == nil || right == nil {
			return (left == nil) != (right == nil) && right == nil
		}
		if *left != *right {
			return *left < *right
		}
		return rows[i].Reports > rows[j].Reports
	})

	fleet := surviveFleet{
		Version: adversarySurvivabilityVersion,
		Assets:  len(rows),
		Gaps:    missingChannelGaps(rows),
		Note: "S = 一致通道 / (一致 + 冲突)。未读与无参照的通道不进分母，单列为缺口。" +
			"盲测集计入行数但不计入平均——那是用来打分的，不是用来调规则的。",
	}
	// 计数按**报告**而不是按资产：一个资产下混着「清白样本」和「伪装样本」时，
	// 按资产数会把两者折成一个数，红方只要多跑一份干净样本就能稀释战绩。
	total, counted := 0.0, 0
	for _, row := range rows {
		if row.BlindSet {
			fleet.BlindSetAssets++
		}
	}
	for _, capture := range captures {
		if blind[capture.AssetID] {
			continue
		}
		fleet.Reports++
		switch capture.Report.Status {
		case surviveVerdictDisguised:
			fleet.Disguised++
		case surviveVerdictConsistent:
			fleet.Consistent++
		default:
			fleet.Insufficient++
		}
		if capture.Report.Survivability != nil {
			total += *capture.Report.Survivability
			counted++
		}
	}
	if counted > 0 {
		value := total / float64(counted)
		fleet.AverageSurvivability = &value
	}
	fleet.WeakestChannel = weakestChannelOf(rows)
	return rows, fleet
}

var blindSetLabels = map[string]bool{}

func sortedSet(set map[string]bool) []string {
	out := make([]string, 0, len(set))
	for key := range set {
		if strings.TrimSpace(key) != "" {
			out = append(out, key)
		}
	}
	sort.Strings(out)
	return out
}

func surviveVerdictText(report surviveReport, identities, coreSets int) string {
	switch report.Status {
	case surviveVerdictDisguised:
		return "伪装没守住：" + strconv.Itoa(report.Conflicts) + " 条独立通道与声明冲突（声明 " +
			strconv.Itoa(identities) + " 个身份，实测 " + strconv.Itoa(coreSets) + " 套核集）"
	case surviveVerdictConsistent:
		return "这一轮伪装在 " + strconv.Itoa(report.Evaluated) + " 条可判定通道上自洽；不能推出「是真的」"
	default:
		return "没有可判定通道：这台机器的读数为空或 SoC 未登记，先补采集再谈存活率"
	}
}

// missingChannelGaps 收齐所有行里「我们还没实现」的通道，去重后返回。这就是蓝方的待办清单。
func missingChannelGaps(rows []surviveAsset) []string {
	seen := map[string]bool{}
	for _, row := range rows {
		for _, gap := range row.Latest.Gaps {
			seen[gap] = true
		}
	}
	return sortedSet(seen)
}

// weakestChannelOf 找出冲突最多的通道。红方看这个知道往哪打，蓝方看这个知道哪里薄。
func weakestChannelOf(rows []surviveAsset) string {
	counts := map[string]int{}
	for _, row := range rows {
		for _, channel := range row.Latest.Channels {
			if channel.State == surviveConflict {
				counts[channel.Key]++
			}
		}
	}
	best, bestCount := "", 0
	for key, count := range counts {
		if count > bestCount || (count == bestCount && key < best) {
			best, bestCount = key, count
		}
	}
	return best
}

type assetSurviveCapture struct {
	AssetID    string
	CapturedAt time.Time
	Report     surviveReport
}

// loadSurviveCaptures 取所有未删除、已关联资产的报告，算出每份的通道状态。
//
// 只取已关联资产的报告：S 是「同一台机器演了多少个角色」的指标，没关联的报告连
// 「同一台」都无从谈起，混进来只会把分母弄脏。
func (s server) loadSurviveCaptures(ctx context.Context) ([]assetSurviveCapture, error) {
	rows, err := s.db.Query(ctx, `
		SELECT coalesce(asset_id::text,''), received_at, body
		  FROM reports
		 WHERE trashed_at IS NULL AND asset_id IS NOT NULL
		 ORDER BY received_at DESC, id DESC LIMIT 2000`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]assetSurviveCapture, 0, 128)
	for rows.Next() {
		var assetID string
		var receivedAt time.Time
		var body []byte
		if err := rows.Scan(&assetID, &receivedAt, &body); err != nil {
			return nil, err
		}
		var report Report
		if err := json.Unmarshal(body, &report); err != nil {
			continue // 一份坏报告不该让整个看板挂掉
		}
		capturedAt := receivedAt
		if report.CapturedAt > 0 {
			capturedAt = time.UnixMilli(report.CapturedAt)
		}
		out = append(out, assetSurviveCapture{
			AssetID:    assetID,
			CapturedAt: capturedAt,
			Report:     surviveOf(report.Parameters, report.Model),
		})
	}
	return out, rows.Err()
}

// blindSetLabels 读盲测集并折成「按资产 id」的标记。
//
// 三种登记方式都支持：整台机器（asset）、一个机型名单（model）、一个 ROM 版本（rom）。
// 机型与 ROM 要靠最近一份报告去匹配，所以这里同时拿到 captures。
func (s server) blindSetFlags(ctx context.Context, captures []assetSurviveCapture) (map[string]bool, error) {
	rows, err := s.db.Query(ctx, `SELECT label, kind FROM adversary_blind_set`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	labels := map[string]bool{} // 机型/ROM 标签
	assets := map[string]bool{} // 直接按资产登记
	for rows.Next() {
		var label, kind string
		if err := rows.Scan(&label, &kind); err != nil {
			return nil, err
		}
		label = strings.ToLower(strings.TrimSpace(label))
		if label == "" {
			continue
		}
		if kind == "asset" {
			assets[label] = true
			continue
		}
		labels[label] = true
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	flags := map[string]bool{}
	for assetID := range assets {
		flags[assetID] = true
	}
	if len(labels) == 0 {
		return flags, nil
	}
	for _, capture := range captures {
		if flags[capture.AssetID] {
			continue
		}
		model := strings.ToLower(strings.TrimSpace(capture.Report.Model))
		device := strings.ToLower(strings.TrimSpace(capture.Report.Device))
		if labels[model] || labels[device] {
			flags[capture.AssetID] = true
		}
	}
	return flags, nil
}

// adversarySurvivability 是看板的 HTTP 入口。
func (s server) adversarySurvivability(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	captures, err := s.loadSurviveCaptures(ctx)
	if err != nil {
		log.Printf("adversary survivability query failed: %v", err)
		fail(w, 503, "storage_unavailable")
		return
	}
	blind, err := s.blindSetFlags(ctx, captures)
	if err != nil {
		// 盲测集读失败不该让整块看板消失，但必须写进响应：否则「平均 S」会悄悄
		// 把保留集算进去，纪律就这样破了还没人知道。
		log.Printf("adversary blind set query failed: %v", err)
		blind = map[string]bool{}
	}
	rows, fleet := surviveAggregate(captures, blind)
	// 顺手记一笔当天的快照（adversary_history.go）：没有历史，这块看板只能回答「现在是多少」，
	// 回答不了红蓝双方真正要决定的那个问题——这一轮比上一轮好还是差。
	// 写失败只记日志、绝不改动下面这行：指标是给人看的，不该因为写历史失败而消失。
	s.recordAdversarySnapshot(ctx, fleet)
	send(w, 200, map[string]any{
		"schema": "sigmark-adversary-survivability/1",
		"fleet":  fleet,
		"assets": rows,
	})
}

func (s server) mountAdversaryRoutes(r chi.Router) {
	r.Get("/adversary/survivability", s.adversarySurvivability)
	r.Get("/adversary/history", s.adversaryHistory)
	r.Get("/adversary/moves", s.adversaryMoves)
	r.Post("/adversary/moves", s.appendAdversaryMove)
	r.Get("/adversary/blind-set", s.adversaryBlindSet)
	r.Post("/adversary/blind-set", s.appendBlindSet)
}
