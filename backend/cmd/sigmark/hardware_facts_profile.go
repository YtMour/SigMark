package main

// 知识层：我们认识哪些芯片、它们该长什么样，以及把报告里的字面量变成画像的解析原语。
//
// ## 为什么这三样放一起
//
// 登记表（socProfiles / socAliases / socFreqTables）是「我们知道的事实」；
// 解析原语（coreParts / gibValue / cmaValue / declaredSoc / foreignProfile /
// foreignCores / hasASCIILetter）是「把报告里的字面量读成值」的唯一入口；
// hardwareFactsDecl 是两者交汇后的一次解析结果。它们共同的性质是**不含判定**：
// 这里没有一个函数会 append 通道、不会改变 label 状态、不会产生理由码。
// 拆分前它们散落在 1138 行里，与判据交错，于是「改一个解析函数会不会改到判定」
// 只能靠把整个文件读完来回答。
//
// 判据在 hardware_facts.go，顺序与汇总在 hardware_facts_labels.go，
// 频率阶梯在 hardware_facts_ladder.go。
//
// ## 登记表的两条纪律
//
//   - 只登记有书面参照的芯片。没登记的芯片停在 insufficient，不靠「长得像」去猜。
//   - 两个字段各自独立可空，空 = 「从没测过」。通道们已经把空解释成沉默，而不是通过。

import (
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Only SoCs with a written reference are listed. An unlisted chip stays
// insufficient instead of being guessed from a similar-looking string.
type socProfile struct {
	label string
	cores map[string]bool
	gpus  []string
	// capacities is the distinct cpu_capacity profile in core order; cmaMiB is the
	// contiguous pool the kernel reserved at boot. Both come from the SoC layout.
	capacities string
	cmaMiB     int
}

var socProfiles = map[string]socProfile{
	// Pixel 6 / 6 Pro: Cortex-X1 + A76 + A55, Mali-G78. Measured on a Pixel 6:
	// cpu0-3 = 160, cpu4-5 = 498, cpu6-7 = 1024; CmaTotal 667648 kB = 652 MiB.
	"gs101": {"Tensor G1", set("0xd44", "0xd0b", "0xd05"), []string{"mali-g78"}, "160/498/1024", 652},
	// Redmi K60 Ultra class: Cortex-X3 + A715 + A510, Immortalis-G715.
	"mt6985": {"Dimensity 9200+", set("0xd4e", "0xd4d", "0xd46"), []string{"mali-g715", "immortalis-g715"}, "", 0},
	// Snapdragon 8 Gen 2. Four part numbers, not three: 1×X3 + 2×A715 + 2×A710 + 3×A510.
	//
	// This entry used to carry mt6985's three-part set (X3 + A715 + A510) because the two
	// chips share those three clusters and the difference was never checked. Corrected on
	// 2026-11-28 against public specifications while cross-checking the newly registered
	// SoCs: a genuine 8 Gen 2 reports an A710 part as well, so under the three-part entry
	// that fourth part would be "a part the declared SoC does not have" — i.e. every real
	// 8 Gen 2 device would have been convicted by the exact rule this batch just tightened.
	// No sample in the corpus is a real 8 Gen 2, which is why it had never shown up.
	"sm8550": {"Snapdragon 8 Gen 2", set("0xd4e", "0xd4d", "0xd47", "0xd46"), []string{"adreno"}, "", 0},
	// Snapdragon 8 Gen 1. Capacities and CmaTotal promoted 2026-12-17 from thirteen
	// agreeing NE2213 (lemonadep) captures across two assets — the multi-sample
	// invariant bar of DEVICE-LIBRARY §二, not a single-capture guess. Before this
	// the channels printed named silence on every report ("登记了核集但 capacities
	// 是命名沉默"), which is honest but carries zero information; with 13 samples
	// the ladder 256/640/1024 and the 448 MiB pool are measured facts.
	// 256/640/1024 = 1×X2-class + 3×A710-class + 4×A510-class in core order.
	"sm8450": {"Snapdragon 8 Gen 1", set("0xd48", "0xd47", "0xd46"), []string{"adreno"}, "256/640/1024", 448},
	// Snapdragon 865.
	"sm8250": {"Snapdragon 865", set("0xd0d", "0xd05"), []string{"adreno"}, "", 0},
	// Snapdragon 845: Cortex-A75 + A55, Adreno 630. Measured on a Mi 8 running the
	// stock kernel 4.9, which exposes no cpu_capacity at all, so only the two channels
	// that device actually answers for are registered. CmaTotal is a device-tree value
	// rather than a SoC constant, so it is left unset instead of guessed.
	"sdm845": {"Snapdragon 845", set("0x802", "0x803"), []string{"adreno"}, "", 0},

	// The entries below were added on 2026-11-28 from second-hand devices that were
	// collected as *real* samples and then judged band D by the reverse-MIDR path,
	// because their own SoC was not on file and their core set happened to look like a
	// registered one. Registering the SoC is the honest fix: the device stops being
	// "unknown SoC that resembles X" and starts being "known SoC that matches itself".
	//
	// Only `cores` and `gpus` are filled. capacities and cmaMiB stay empty because one
	// capture per model is not enough to promote them to invariants — see
	// docs/DEVICE-LIBRARY.md §二/§三. Empty means "never measured", which the channels
	// already treat as silence rather than as a pass.
	//
	// Measured values (report id prefix → declared model), cross-checked against public
	// specifications on 2026-11-28 — the device model names come from the spec sheets, the
	// part numbers from the captures:
	//   sm8350 ← Xiaomi 11, M2011K2C: 0xd05×4 / 0xd41×3 / 0xd44×1, Adreno 660  (1×X1+3×A78+4×A55)
	//   sm8475 ← Xiaomi 12S Pro, 2206122SC: 0xd46×4 / 0xd47×3 / 0xd48×1, Adreno 730 (1×X2+3×A710+4×A510)
	//   mt6833 ← Redmi Note 13 5G, 2312DRAABC: 0xd05×6 / 0xd0b×2, Mali-G57 MC2 (2×A76+6×A55)
	//   sm4450 ← Redmi Note 12R, 23076RA4BC: 0xd05×6 / 0xd41×2, Adreno 613 (2×A78+6×A55)
	//   sdm710 ← Mi 9 SE, no SOC_MODEL on Android 10: 0x802×2 / 0x803×6, Adreno 616
	//   sdm660 ← vivo X21A: 0x800×4 / 0x801×4, Adreno 512 (4×A73+4×A53)
	//
	// Two naming traps worth keeping in the comments, because both made an earlier draft
	// wrong: the Mi 9 SE ships Snapdragon 712, which is a binned sdm710 and still reports
	// `ro.board.platform=sdm710`, so the registry key stays `sdm710`; and 2312DRAABC is a
	// Redmi Note 13 5G, whose Dimensity 6080 is an mt6833, not a Dimensity 700 handset.
	//
	// The 0x80x part numbers are Qualcomm's own Kryo identifiers, not ARM's: sdm845 and
	// sdm710 both report {0x802, 0x803} for A75 + A55, where a MediaTek or Samsung part
	// would report the ARM numbers. That is why a shared set is treated as ambiguous
	// rather than as a positive identification.
	"sm8350": {"Snapdragon 888", set("0xd05", "0xd41", "0xd44"), []string{"adreno"}, "", 0},
	"sm8475": {"Snapdragon 8+ Gen 1", set("0xd46", "0xd47", "0xd48"), []string{"adreno"}, "", 0},
	"mt6833": {"Dimensity 6080 / 700", set("0xd05", "0xd0b"), []string{"mali-g57"}, "", 0},
	"sm4450": {"Snapdragon 4 Gen 2", set("0xd05", "0xd41"), []string{"adreno"}, "", 0},
	"sdm710": {"Snapdragon 712 / 710", set("0x802", "0x803"), []string{"adreno"}, "", 0},
	"sdm660": {"Snapdragon 660", set("0x800", "0x801"), []string{"adreno"}, "", 0},
}

// capacitySilenceReasons 给每一颗「登记了核集但 capacities / cmaMiB 为空」的芯片
// **命名**它的沉默。
//
// ## 为什么空着也要写一行
//
// 空字符串在通道里早就被当沉默而不是通过（见上面 2026-11-28 那批的注释），
// 但注释管不住读者：看板上一句「声明的 SoC 没有登记 capacities」会把
// 「从没测过」「测了但只有一份样本」「设备树根本不给」三种完全不同的沉默
// 印成同一句话。而 G4（闭合蓝图）要问的恰恰是第三种：哪一种沉默是纪律，
// 哪一种沉默是欠账。
//
// 纪律的形状：capacities 升为不变量要**两份独立样本**（DEVICE-LIBRARY §二/§三），
// 所以 2026-11-28 那批全部命名沉默等第二份；sdm845 是设备树问题；
// mt6985 是实验台的声明壳（硬件是 gs101，读数归 gs101）。
//
// 守卫是 TestCapacitySilenceIsNamed：登记表里空 capacities 的芯片必须在这里
// 有名字，这里的名字必须在登记表里且确实空着——两个方向都钉住。
var capacitySilenceReasons = map[string]string{
	"mt6985": "实验台声明 mt6985 但硬件是 gs101，它的 cpu_capacity 读数是 gs101 的；舰队里没有真 mt6985 设备",
	"sm8550": "报告库里没有声明 8 Gen 2 且带 cpu_capacity 读数的样本",
	// sm8450 的沉默在 2026-12-17 解除：13 份 NE2213 捕获（两个资产）阶梯与
	// CmaTotal 一致，升为不变量（见 socProfiles 注释）。名字表里的旧理由是
	// 「报告库里没有声明 8 Gen 1 且带 cpu_capacity 读数的样本」——那份样本
	// 一直在库里，只是当时没人把 13 份一致读数当不变量看。守卫
	// TestCapacitySilenceIsNamed 的第二个方向（名字必须在登记表里且确实空着）
	// 当场红了一格，正是它设计的用法。
	"sm8250": "报告库里没有声明 865 且带 cpu_capacity 读数的样本",
	"sdm845": "MI 8 的 stock kernel 4.9 不暴露 cpu_capacity；CmaTotal 是设备树值，不是 SoC 常量",
	"sm8350": "2026-11-28 单份捕获，不升为不变量；等第二份独立样本",
	"sm8475": "2026-11-28 单份捕获，不升为不变量；等第二份独立样本",
	"mt6833": "2026-11-28 单份捕获，不升为不变量；等第二份独立样本",
	"sm4450": "2026-11-28 单份捕获，不升为不变量；等第二份独立样本",
	"sdm710": "2026-11-28 单份捕获，不升为不变量；等第二份独立样本",
	"sdm660": "2026-11-28 单份捕获，不升为不变量；等第二份独立样本",
}

// capacitySilence 答「这颗芯片的 capacities 为什么空着」，没登记名字时返回空串。
func capacitySilence(id string) string { return capacitySilenceReasons[id] }

var socAliases = map[string]string{
	"tensor": "gs101", "tensor g1": "gs101", "google tensor": "gs101",
	"dimensity 9200+": "mt6985", "dimensity 9200": "mt6985",
	"snapdragon 8 gen 2": "sm8550", "snapdragon 8 gen 1": "sm8450", "snapdragon 865": "sm8250",
	"snapdragon 845": "sdm845",
	// Added with the 2026-11-28 registry batch. Marketing names matter because Android 10
	// and older report no Build.SOC_MODEL at all — the Mi 9 SE only says "sdm710" through
	// ro.board.platform, and a Xiaomi 12S Pro only says "SM8475".
	"snapdragon 888": "sm8350", "snapdragon 8+ gen 1": "sm8475",
	"dimensity 700": "mt6833", "dimensity 6080": "mt6833", "snapdragon 4 gen 2": "sm4450",
	// Snapdragon 712 is a binned sdm710 (same two clusters, higher clocks) and the kernel
	// on the Mi 9 SE still reports `sdm710`, so both names have to land on the same entry —
	// otherwise a device that names the marketing part would be "unregistered" again.
	"snapdragon 710": "sdm710", "sdm712": "sdm710", "snapdragon 712": "sdm710",
	"snapdragon 660": "sdm660",
}

// socFreqTable is the measured OPP ladder of a registered SoC, used to check the one
// fingerprint a property-level disguise cannot reach.
//
// `scaling_available_frequencies` is written by the kernel from the device tree at boot and
// is world-readable on every shipping handset, so a fake `ro.board.platform` cannot move it.
// Forging it means editing the DTB or intercepting the sysfs read. That makes it a real
// cross-check on the SoC declaration rather than another property in disguise.
//
// Only values that were actually measured are listed, and the two fields are independently
// optional — the same convention socProfile already uses for capacities and cmaMiB. An empty
// prefix or a zero peak means "we never measured this SoC's ladder", and a check that has
// nothing to compare stays silent instead of guessing.
type socFreqTable struct {
	// prefix is cpu0's four lowest frequencies then cpu4's, semicolon-separated, in exactly
	// the form the collector emits. The low end of a ladder is set by the DTB's OPP nodes and
	// differs sharply between SoCs even when the peak does not.
	prefix string
	// clusterPeaks is the top of each measured cluster, in cluster order. Per-cluster rather
	// than one aggregate maximum, because an aggregate cannot be compared fairly: gs101's
	// registry entry was built from a two-cluster capture, so a real Pixel 6's third cluster
	// (2802000 kHz) looks like the device exceeding its own SoC. Measured 2026-11-27: that
	// comparison rejected the undisguised Pixel 6 report against itself.
	//
	// Nil means "we never measured this SoC's peaks", and the peak check stays silent — the
	// same convention prefix already uses. A guessed peak would be a fabricated constant in a
	// comparison table, which is worse than no entry.
	clusterPeaks []int
}

var socFreqTables = map[string]socFreqTable{
	// Pixel 6, measured 2026-11-27 from two independent reports of the same handset
	// (c2bee523 undisguised, be09b564 disguised as an SM-S911B — the ladder was byte-identical
	// in both, which is why the ladder is the channel a property disguise cannot reach):
	//   cpu0 300000 574000 738000 930000 … 1803000
	//   cpu4 400000 553000 696000 799000 … 2253000
	//   cpu7 500000 851000 984000 1106000 … 2802000
	// The earlier entry recorded only the first two clusters, which made the honest device look
	// like it exceeded its own SoC. The third cluster is not a guess: it is in the capture above.
	"gs101": {
		prefix:       "300/574/738/930;400/553/696/799;500/851/984/1106",
		clusterPeaks: []int{1803000, 2253000, 2802000},
	},
	// Mi 8, measured 2026-11-26, truncated at the eleventh and thirteenth entry:
	//   cpu0 300000 403200 480000 576000 … 1420800 …
	//   cpu4 825600 902400 979200 1056000 … 1843200 …
	// The prefixes are complete. The peaks are NOT, and clusterPeaks stays nil.
	//
	// 2026-11-27: I briefly recorded {1420800, 1843200} here, reading those as the cluster
	// maxima. A real Mi 8 capture (`748b904d`) shows cpu0 tops out at 1766400 and cpu4 at
	// 2649600 — the capture had simply been cut short after eleven and thirteen entries. The
	// guessed pair produced a SOC_FREQ_TABLE_MISMATCH of -12 on an honest device, dropping it
	// from 100/A to 92/B. This is exactly the failure the comment above warns about, and it was
	// caught by real data rather than by review.
	//
	// An unset peak means the peak check stays silent for this SoC. That is the honest state:
	// the prefix still identifies the SoC, and silence is not a pass.
	"sdm845": {
		prefix: "300/403/480/576;825/902/979/1056",
	},
}

func set(values ...string) map[string]bool {
	out := make(map[string]bool, len(values))
	for _, v := range values {
		out[v] = true
	}
	return out
}

// unparseableBasisPrefix names a channel whose row the archive filled but whose value this
// package could not read. It rides the `unset` arm so the label's aggregate state is not
// disturbed — an unreadable memory figure is not a conflict and not a confirmation, exactly
// like a registry entry with no expectation — and the prefix is what lets score.go tell the
// two apart: `profile_unset:` means "our registry has nothing to compare against",
// `unparseable:` means "the device answered in a unit we do not recognise". Different facts,
// different fixes, so they must not share a reason code.
const unparseableBasisPrefix = "unparseable:"

// implausibleValuePrefix 是第三种形状：**单位读懂了，但数值不可能是它声称的那个量**。
//
// 例：`memory.totalRam = 0.10 GiB`。`gibValue` 能解析它，可它不可能是 RAM 容量；
// 旧实现直接把它从离散度比较里丢掉，于是「四份内存读数全被改成 0.1」与「一切正常」
// 在报告上一模一样（无通道、无缺口、低覆盖率也没有）。
//
// 它与 unparseable 分开，因为修法不同：unparseable 要补解析器，这个要查采集端的单位。
const implausibleValuePrefix = "implausible_value:"

var corePartToken = regexp.MustCompile(`0x[0-9a-f]{1,4}`)
var gibPattern = regexp.MustCompile(`^([0-9]+(?:\.[0-9]+)?) GiB$`)

// "0x41:0xd05×4 / 0x41:0xd0b×2" -> {"0xd05", "0xd0b"}
func coreParts(signature string) map[string]bool {
	out := map[string]bool{}
	for _, chunk := range strings.Split(signature, "/") {
		chunk = strings.TrimSpace(chunk)
		if cut := strings.Index(chunk, "×"); cut >= 0 {
			chunk = chunk[:cut]
		}
		if cut := strings.LastIndex(chunk, ":"); cut >= 0 {
			chunk = chunk[cut+1:]
		}
		if corePartToken.MatchString(chunk) && corePartToken.FindString(chunk) == chunk {
			out[chunk] = true
		}
	}
	return out
}

func gibValue(raw string) (float64, bool) {
	m := gibPattern.FindStringSubmatch(strings.TrimSpace(raw))
	if m == nil {
		return 0, false
	}
	value, err := strconv.ParseFloat(m[1], 64)
	return value, err == nil
}

// declaredSoc resolves the archived declaration to a known profile. The order
// mirrors the phone so both sides pick the same claim when several disagree.
func declaredSoc(read func(string) string) (string, socProfile, bool) {
	for _, key := range []string{"system.socModel", "system.boardPlatform", "cpu.hardware", "system.board"} {
		value := strings.ToLower(strings.TrimSpace(read(key)))
		if value == "" {
			continue
		}
		if _, ok := socProfiles[value]; ok {
			return value, socProfiles[value], true
		}
		if id, ok := socAliases[value]; ok {
			return id, socProfiles[id], true
		}
	}
	return "", socProfile{}, false
}

// socDeclared reports whether the report names an SoC at all. declaredSoc returning
// `known == false` conflates two different situations — "no declaration was archived" and
// "a declaration exists but the registry has never heard of it" — and only the second is a
// gap in our coverage. This separates them without changing the resolution order.
func socDeclared(read func(string) string) bool {
	for _, key := range []string{"system.socModel", "system.boardPlatform", "cpu.hardware", "system.board"} {
		if strings.TrimSpace(read(key)) != "" {
			return true
		}
	}
	return false
}

var cmaPattern = regexp.MustCompile(`^([0-9]+) MiB$`)

func cmaValue(raw string) (int, bool) {
	m := cmaPattern.FindStringSubmatch(strings.TrimSpace(raw))
	if m == nil {
		return 0, false
	}
	value, err := strconv.Atoi(m[1])
	return value, err == nil
}

func cmaText(mib int) string { return strconv.Itoa(mib) + " MiB" }

// foreignProfile reports whether the measured value equals a registered SoC other than
// the declared one. That is a positive identification, so nothing has to be assumed
// about what the declared SoC should measure.
func foreignProfile(declaredID, measured string, field func(socProfile) string) bool {
	if measured == "" {
		return false
	}
	for id, candidate := range socProfiles {
		if id == declaredID {
			continue
		}
		if want := field(candidate); want != "" && want == measured {
			return true
		}
	}
	return false
}

// foreignCores answers the reverse-MIDR question: the declared SoC is not in the registry,
// but do the measured core parts match exactly one SoC that is? It returns that candidate's
// registry id so the caller can name it in the deduction detail.
//
// Four guards keep this from turning into a false-positive machine, all learned the hard way:
//
//  1. **The set must be equal, not a subset.** Requiring only "every measured part appears
//     in the candidate" identified a MediaTek Dimensity 6080 (0xd05×6 / 0xd0b×2) as Google
//     Tensor, because gs101 registers {0xd44, 0xd0b, 0xd05}. Measured 2026-11-28 on a real
//     Redmi (2312DRAABC) that was charged band D by exactly that overlap. A proper subset is
//     not evidence of anything: it is what a *smaller* chip looks like next to a bigger one.
//  2. **A single part is not an identification.** `0xd46` (Cortex-A510) alone appears in
//     mt6985, sm8550 and sm8450, so one shared little-core part would identify an unregistered
//     Exynos 2200 as three different Qualcomm SoCs at once.
//  3. **The match must be unique.** Registry entries legitimately share a set — sdm845 and
//     sdm710 both report Qualcomm's {0x802, 0x803}, sm8450 and sm8475 both report
//     {0xd46, 0xd47, 0xd48} — and when two entries fit, the core set cannot say which chip
//     this is. Returning either one would be a coin flip dressed as a finding: the same
//     reading would convict a genuine Snapdragon 670 as an 845 depending on map iteration
//     order. Ambiguity is therefore reported as "no identification", which the caller turns
//     into a gap rather than a charge.
//  4. **The declared id is skipped**, like foreignProfile does, so a registered device can
//     never be identified as itself through this path.
//
// This never invents expected values. It only reuses core sets already recorded in the
// registry, which is why it is safe to run when `known == false` — unlike the capacity and
// CMA comparisons, it needs no per-SoC expectation for the *declared* device.
func foreignCores(declaredID string, parts map[string]bool) (string, bool) {
	if len(parts) < 2 {
		return "", false
	}
	found, ambiguous := "", false
	for id, candidate := range socProfiles {
		if id == declaredID || len(candidate.cores) == 0 || len(candidate.cores) != len(parts) {
			continue
		}
		matches := true
		for part := range parts {
			if !candidate.cores[part] {
				matches = false
				break
			}
		}
		if !matches {
			continue
		}
		if found != "" {
			ambiguous = true
			break
		}
		found = id
	}
	if ambiguous {
		return "", false
	}
	if found == "" {
		return "", false
	}
	return found, true
}

// gpuFamilyCoverage 是「这个渲染器串的 GPU 族名，在登记表里覆盖哪几颗芯片」的答案。
//
// ## 为什么需要它
//
// GPU 通道判的是「**声明那颗** SoC 的 GPU 族有没有出现在渲染器串里」。除 gs101 外，
// 登记表里每一家的 gpus 都是 `adreno` 这种一家通吃的词，所以 GPU 冲突只说明「不是声明
// 那颗芯片的 GPU 族」，**不说明**「不属于任何已登记的 GPU 族」。
//
// 2026-12-11 实测（75 份语料，var/report-bodies.json 重放）：GPU 通道出现在**真冲突**
// （label.State == hit）里 6 份，其中 1 份同时被 cpuCapacity/cmaTotal 指认成同一颗（gs101），
// 另外 5 份只有 GPU 一条通道能指认芯片——而这 5 份的渲染器串都是 `Mali-G78`，登记表里
// **只对应 gs101**。「adreno 一家通吃导致点不出名字」在语料里一次都没发生（GPU 冲突里
// adreno 的 0 份），所以这条规则的两半都要写：能唯一指认时点名，不能时才说「无法唯一确定」。
//
// 这也纠正了一句流传的说法：那 5 份报告当时的说明是「实测身份通道指向任何已登记画像
// 之外」——而 mali-g78 明明就是 gs101 的已登记画像。说成「一颗都不是」，读者会去补一条
// 本来就有的登记。
//
// ## 它不含判定
//
// 这个类型只回答「要说到芯片名的时候，这个名字站不站得住」。GPU 通道该不该冲突仍由
// hardwareFactsCheckGPUFamily 一条说了算；这里不 append 通道、不改 label 状态、不参与
// 打分。加这一层的唯一目的是：说到名字时不许编，说不出的名字时要说明为什么说不出。
type gpuFamilyCoverage struct {
	// Tokens 是命中的登记族名（登记表写法），按字典序去重。
	Tokens []string
	// Owners 是登记表里带这些族名的芯片 id，按字典序。
	//
	//	长度 1  → 能唯一指认，可以点名；
	//	长度 ≥2 → 族名太粗，**不许**从中挑一颗当结论；
	//	长度 0  → 这一串不在登记表里（真正的「不在画像内」）。
	Owners []string
}

// gpuFamilyCoverageOf 用与 hardwareFactsCheckGPUFamily **逐字相同**的包含规则扫全表。
//
// 规则必须一致（都先小写、都用 strings.Contains），否则「算不算冲突」与「指不指得着谁」
// 会给出两套答案：同一个渲染器串一边被判成「不属于声明芯片」，一边又被算出唯一所有者，
// 读者只能信错一边。
//
// 占位词（unknown）与纯数字/纯标点垃圾串一律答「谁都不是」：它们不是 GPU 名字，问它们
// 属于哪颗芯片没有意义——这与通道里那两道门的判据是同一条（usableIdentity + 字母）。
func gpuFamilyCoverageOf(renderer string) gpuFamilyCoverage {
	lowered := strings.ToLower(strings.TrimSpace(renderer))
	coverage := gpuFamilyCoverage{Tokens: []string{}, Owners: []string{}}
	if usableIdentity(lowered) == "" || !hasASCIILetter(lowered) {
		return coverage
	}
	tokens, owners := map[string]bool{}, map[string]bool{}
	for _, id := range sortedSocProfileIDs() {
		for _, gpu := range socProfiles[id].gpus {
			if gpu == "" || !strings.Contains(lowered, gpu) {
				continue
			}
			tokens[gpu] = true
			owners[id] = true
		}
	}
	coverage.Tokens = sortedGpuSet(tokens)
	coverage.Owners = sortedGpuSet(owners)
	return coverage
}

// sortedGpuSet 把集合摊成有序切片：map 顺序不能进响应，否则同一份报告两次给出不同句子。
func sortedGpuSet(set map[string]bool) []string {
	out := make([]string, 0, len(set))
	for value := range set {
		out = append(out, value)
	}
	sort.Strings(out)
	return out
}

// gpuFamilyConflictNote 是 GPU 通道在冲突说明里唯一该说的一句话。
//
// named 是**别的**通道已经正面指认出的芯片 id（没有就传 ""）。四种情况，四句话，不许合并：
//
//	唯一所有者      → 可以点名（这是登记表的族名归属，不是「这台机就是它」）
//	多个所有者      → 明说覆盖哪几颗 + 「无法唯一确定」，这是本轮要修的那句假话
//	多个所有者+named → 沿用别的通道的芯片名，GPU 只作旁证
//	零个所有者      → 才可以说「不在登记表里」
//
// 返回的句子以「；」开头，直接拼在冲突说明后面；调用点只有一行，GPU 的定名口径全在这里，
// 下一轮登记表加一颗 adreno 芯片时不会有人要去两个文件里各改一次。
func gpuFamilyConflictNote(renderer, named string) string {
	coverage := gpuFamilyCoverageOf(renderer)
	switch {
	case len(coverage.Owners) == 1:
		// 点名的是**登记表的归属**，不是「这台机器就是它」：句子只说这张表里只有一颗
		// 芯片用这个族名，读者自己接下一步。
		return "；GPU 族名 " + strings.Join(coverage.Tokens, "/") + " 在登记表里只对应 " +
			socDisplayName(coverage.Owners[0])
	case len(coverage.Owners) > 1:
		note := "；GPU 族名指向 " + strconv.Itoa(len(coverage.Owners)) + " 颗登记芯片（" +
			strings.Join(coverage.Tokens, "/") + " 覆盖 " + strings.Join(coverage.Owners, "/") + "），无法唯一确定"
		if named != "" {
			// 沿用别的通道的正面定名，并说清这个名字是谁给的：GPU 自己不指认。
			note += "；芯片名取自另一条通道的正面定名 " + socDisplayName(named)
			if !oneOf(named, coverage.Owners...) {
				note += "（GPU 族名覆盖的是 " + strings.Join(coverage.Owners, "/") + "，两条证据不指向同一颗）"
			}
		}
		return note
	case named != "":
		return "；GPU 族名不在登记表里（这一串谁都对不上）；芯片名取自另一条通道的正面定名 " + socDisplayName(named)
	default:
		return "；GPU 族名不在登记表里（没有一颗登记芯片的 GPU 族与这一串相符）"
	}
}

// hasASCIILetter 判断一个串里有没有 ASCII 字母。
//
// 用它把「渲染器串」与「探针垃圾」分开：`Mali-G78`、`Adreno (TM) 730`、`PowerVR Rogue GE8320`
// 都有字母；纯数字或纯标点的输出（`12345`、`---`）没有——那不是 GPU 名字，不该被当成
// 「换了芯片」，否则一条诚实设备的驱动返回垃圾就会判 D。
func hasASCIILetter(s string) bool {
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
			return true
		}
	}
	return false
}

// hardwareFactsDecl 是「声明指到哪颗 SoC」加「本机量到的核集合」的一次解析结果。
//
// 为什么要有这个结构体：十一条通道里有七条要看这两件事（known / profile / parts）。
// 以前它们在 467 行的函数体里各自重算或共享零散局部变量，「哪条通道用的是哪一次解析」
// 只存在于行号的先后关系里。现在整个 label 只解析一次，七条通道共享同一组答案——
// 不会出现「core_set 按 A 判、capacity 按 B 判」这种自相矛盾的报告，也不会有第二条
// 解析路径在将来某次改动里悄悄分叉。
type hardwareFactsDecl struct {
	id      string
	profile socProfile
	known   bool
	parts   map[string]bool
}

// hardwareFactsParseReport 只解析一次。read 是「拿不到值就给空串」的视角，
// 两个解析器（declaredSoc / coreParts）都按它原本的优先级与写法工作。
func hardwareFactsParseReport(read func(string) string) hardwareFactsDecl {
	id, profile, known := declaredSoc(read)
	return hardwareFactsDecl{
		id:      id,
		profile: profile,
		known:   known,
		parts:   coreParts(read("cpu.cpuParts")),
	}
}
