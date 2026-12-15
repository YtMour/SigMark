package main

// SELinux 策略里的厂商指纹（字段集 33）。
//
// 这条通道回答的问题与内核那三条不同：内核三条问「读数是不是内核给的」，
// 这条问「这个镜像属于哪个厂商」。它之所以值得做，是因为**防护成本在对方那边**：
// 策略文件里的类型名同时存在于 precompiled_sepolicy 与内核的 selinuxfs 里，
// 改一处就加载失败、init 起不来。改 context 文本则会破坏「路径 → 类型」映射。
//
// 设计输入见 本地专题文档 SELinux策略采集设计建议.md（不进版本库）。本文只记**实现取舍**，
// 不重复那份文档的实测数据。

import (
	"sort"
	"strconv"
	"strings"
)

const (
	// 这条通道的参数名。常量名里带 selinux 前缀，避免与内核身份那条混在一起读。
	selinuxVendorParameter = "environment.selinuxVendorEvidence"
	selinuxVendorMaxLen    = 512
)

// 固定词表，顺序即线上顺序。与 Android 侧 SelinuxVendorEvidence.tokens 必须逐字一致：
// 少一个词，那条证据就永远到不了服务端；多一个词，解析会静默丢字段。
//
// `tensor` 只计数、**不参与指认**（不在 selinuxVendorFamilies 里）。理由见 ambiguousSelinuxTokens。
var selinuxVendorTokens = []string{
	"exynos", "slsi", "gs101", "tensor",
	"qti", "adreno", "msm", "kalama",
	"mtk", "mt6", "kirin",
	"mali",
}

// selinuxVendorAttributionFloor 是「指控别的家族」所需的最低出现次数。
//
// 为什么必须有这个下限：设计文档 §6 说得清楚——「单个 token 可能是巧合，
// 5 次以上基本可以认定是平台特征」。没有下限时，一处注释里的 `exynos`
// 就足以让一台诚实的联发科设备被判成**外来策略、直接压到 D**。
// 误报比漏报贵得多，所以取文档给的 5。
//
// **这个下限只用于「指控」，不用于「确认」。** 两者必须分开：
//   - 确认本家族：命中 1 次即可。它不指控任何人，取低阈值只会让诚实的 Pixel 6
//     更容易被判成 selinux_vendor；取高了反而会把诚实设备推到「沉默」。
//   - 指控外家族：命中 5 次以上。它是压档依据，必须高。
//
// 一刀切用同一个阈值是错的：高了会让诚实设备沉默，低了会让诚实设备被定罪。
const selinuxVendorAttributionFloor = 5

// selinuxVendorFamilies 把 token 归到 SoC 家族。
//
// **mali 与 tensor 刻意不在任何家族里**：
//   - `mali` 是 ARM 的 GPU，三星 Exynos 和 MediaTek 都在用；
//   - `tensor` 是英文常用词，vendor 里遍地是 `tensorflow` / `tensor_hub` / ML HAL 名字，
//     拿它指认会把每一台带 ML 组件的设备都算进 samsung 族。
//
// 仓库里 `sm8550` 误用 `mt6985` 三件套那次是同一类错，只是换了一层：
// 一个词在别的家族里也合法，就不能用它指认任何家族。
var selinuxVendorFamilies = map[string][]string{
	"samsung":   {"exynos", "slsi", "gs101"},
	"qualcomm":  {"qti", "adreno", "msm", "kalama"},
	"mediatek":  {"mtk", "mt6"},
	"hisilicon": {"kirin"},
}

// ambiguousSelinuxTokens 是「只记数、不指认」的那一类。写成显式清单而不是靠
// 「不在 families 里」推断：将来加词时，漏登记会变成「静默不指认」而不是「静默指认」，
// 前者是漏报、后者是误报，误报更贵。
var ambiguousSelinuxTokens = []string{"mali", "tensor"}

// socFamily 把登记表的 SoC id 折成「策略指纹家族」。未登记的 SoC 返回空串——
// 那时没有声明可对，判定只能落 no-reference，不能猜。
//
// ## gs101 属于 samsung 家族，这是刻意的
//
// Tensor G1/G2 由**三星代工**，策略里留的就是三星的类型名（`hal_exynos_rild_hwservice`、
// `vendor.samsung_slsi.*`）。所以一台诚实的 Pixel 6 一定会在 samsung 这一族命中。
// 把 gs101 单独归成 "google" 会让**每一台真 Pixel 6 都被判成 FOREIGN_POLICY**——
// 那是最坏的一种误报：诚实设备全体报红。
//
// 名字上要小心：这里的 "samsung" 指「三星流片的硅」，不是「三星品牌的手机」。
// 两者靠别的通道区分（`system.model` / `socModel` 的声明），不靠这条。
func socFamily(socID string) string {
	switch strings.ToLower(strings.TrimSpace(socID)) {
	case "gs101", "zuma", "gs201":
		return "samsung"
	case "sm8450", "sm8475", "sm8550", "sm4450", "sdm845", "sdm710":
		return "qualcomm"
	case "mt6985", "mt6989":
		return "mediatek"
	}
	return ""
}

// selinuxVendorReading 是解析结果。Present 与 Parsed 分开的理由与内核身份那条相同：
// 「没带」和「带了但读不懂」必须分开，后者要记成缺口，绝不能当成通过。
type selinuxVendorReading struct {
	Present bool
	Parsed  bool
	Files   int
	Bytes   int
	Counts  map[string]int
}

func parseSelinuxVendor(raw string) selinuxVendorReading {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return selinuxVendorReading{}
	}
	out := selinuxVendorReading{Present: true, Counts: map[string]int{}}
	for _, cell := range strings.Split(raw, ";") {
		cell = strings.TrimSpace(cell)
		if cell == "" {
			continue
		}
		key, value, ok := strings.Cut(cell, "=")
		if !ok {
			return selinuxVendorReading{Present: true}
		}
		switch key {
		case "tier":
			// 本轮只实现 T1。将来加了 T2–T4 仍然是同一套计数口径，
			// 所以这里不校验具体值，只要求它非空（下面统一判）。
			if value == "" {
				return selinuxVendorReading{Present: true}
			}
		case "files", "bytes":
			n, err := strconv.Atoi(value)
			if err != nil || n < 0 {
				return selinuxVendorReading{Present: true}
			}
			if key == "files" {
				out.Files = n
			} else {
				out.Bytes = n
			}
		default:
			n, err := strconv.Atoi(value)
			if err != nil || n < 0 {
				return selinuxVendorReading{Present: true}
			}
			out.Counts[key] = n
		}
	}
	out.Parsed = out.Files > 0
	return out
}

// selinuxVendorEvidenceOf 从参数里取出这条证据。
func selinuxVendorEvidenceOf(parameters []Parameter) selinuxVendorReading {
	for _, p := range parameters {
		if p.Group != "environment" || p.Key != "selinuxVendorEvidence" {
			continue
		}
		if p.Status != "AVAILABLE" || p.Value == nil {
			return selinuxVendorReading{Present: true}
		}
		return parseSelinuxVendor(*p.Value)
	}
	return selinuxVendorReading{}
}

// familyHits 统计每个家族命中了几个 token（不是次数）。
//
// 用「命中了几个不同 token」而不是「总次数」：一个 token 出现 40 次和出现 1 次
// 说的是同一件事——这个家族在这份策略里存在。按次数加权会让一份啰嗦的策略
// 比一份简洁的策略看起来更「像那个厂商」，那不是证据强度，那是文件长度。
// familyTokens 返回某家族里「出现了至少 floor 次」的 token，按词表顺序。
//
// floor 由调用方给，因为「确认本家族」与「指控外家族」是两个不同的判断，
// 阈值必须不同（理由见 selinuxVendorAttributionFloor 的注释）。
func (r selinuxVendorReading) familyTokens(family string, floor int) []string {
	out := make([]string, 0, 4)
	for _, token := range selinuxVendorTokens {
		for _, mine := range selinuxVendorFamilies[family] {
			if mine == token && r.Counts[token] >= floor {
				out = append(out, token)
			}
		}
	}
	return out
}

// confirmedFamily 回答「声明的家族在策略里出现了吗」。阈值 1：
// 它只用来避免误报，不指控任何人。
func (r selinuxVendorReading) confirmedFamily(family string) []string {
	return r.familyTokens(family, 1)
}

// foreignFamilies 回答「哪些**别的**家族在这里出现得足够多，可以指控」。
// 阈值 5：它是压档依据，单个 token 的巧合不能定罪。
//
// ## samsung 只确认、不指控（2026-12-15 语料校准）
//
// 基线语料 32 份里 samsung 族的 token 在**每一台**设备上都在场：Pixel 6（google/oriole）
// 与 OnePlus NE2213 的 T1 五文件扫描结果逐 token 相同——exynos=12、slsi=22、gs101=12，
// 且两台的 qti/adreno 都是 0。来源是 AOSP 模板带进 vendor_hwservice_contexts 的
// rild_exynos / libion_exynos / vendor.samsung_slsi.* 条目（Pixel 上逐文件核过：
// hwservice 一个文件就贡献 exynos=6、slsi=11），不是任何一家的平台特征。
//
// 于是 samsung 族作为指控方没有分辨力：它指控的不是「镜像来自三星流片的硅」，
// 而是「这台机器不是三星流片之外还装了 AOSP 模板」。非 samsung 声明的设备全体报红——
// 语料里 NE2213 的三份 DECISIVE_FOREIGN_POLICY 就是这么来的。
// 确认方向不动：声明 samsung 家族（gs101/zuma/gs201）的设备照旧在策略里确认本家族。
func (r selinuxVendorReading) foreignFamilies(declared string) map[string][]string {
	out := map[string][]string{}
	for family := range selinuxVendorFamilies {
		if family == declared || family == "samsung" {
			continue
		}
		if tokens := r.familyTokens(family, selinuxVendorAttributionFloor); len(tokens) > 0 {
			out[family] = tokens
		}
	}
	return out
}

// anyTokenPresent 回答「有没有任何厂商词出现过，哪怕只有一次」。
//
// 它的用途只有一个：把「读了但没词」与「有词但不够判定」分成两个不同的缺口。
// 两者都是 gap，但修法不同——前者要确认文件到底读没读到，后者要补采或降阈值。
func (r selinuxVendorReading) anyTokenPresent() bool {
	for _, token := range selinuxVendorTokens {
		if r.Counts[token] > 0 {
			return true
		}
	}
	return false
}

// onlyAmbiguousPresent 回答「出现过的**只有**歧义词（mali / tensor）」。
//
// ## 为什么这必须和 below_attribution_floor 分开
//
// 两种情况现在都报成 `below_attribution_floor:selinux_vendor`，但原因是相反的：
//
//   - below_attribution_floor：命中了**可指认**的厂商词（exynos=2），只是次数
//     没到 5。补采或降阈值就能定案，**再读一次有意义**。
//   - 本函数为真：命中的**全是** mali / tensor 这类无法归族的词。
//     再读十次也还是同一个答案——它们本身就不能指认任何家族。
//
// 把后者报成前者，会让人去调阈值，而调阈值永远解决不了「这个词不属于任何一家」。
// 这就是「两个不同的缺口被压成一个名字」，仓库里修过多次的同一种错。
func (r selinuxVendorReading) onlyAmbiguousPresent() bool {
	present := false
	for _, token := range selinuxVendorTokens {
		if r.Counts[token] <= 0 {
			continue
		}
		ambiguous := false
		for _, a := range ambiguousSelinuxTokens {
			if token == a {
				ambiguous = true
				break
			}
		}
		if !ambiguous {
			// 有一个非歧义词出现，就不是「只有歧义」。
			return false
		}
		present = true
	}
	return present
}

// selinuxVendorWireValid 做正则之外的两件事：拒绝重复 token、拒绝未知 token。
//
// 为什么不由正则一个人扛：正则表达不了「同一个 token 只出现一次」，
// 而重复出现是真实的坏形状——两个 exynos= 会被解析成后者覆盖前者，
// 于是「客户端报了 12 次」在库里可能变成 2 次。沉默地丢掉一条计数，
// 比整份报告被拒更糟。
func selinuxVendorWireValid(value string) bool {
	if !selinuxVendorWire.MatchString(value) {
		return false
	}
	seen := map[string]bool{}
	for _, cell := range strings.Split(value, ";") {
		key, _, ok := strings.Cut(cell, "=")
		if !ok || key == "tier" || key == "files" || key == "bytes" {
			continue
		}
		if seen[key] {
			return false
		}
		seen[key] = true
	}
	return true
}

// selinuxVendorFromRow 是 hardwareFactsLabel 用的入口：它拿到的是证据行，不是参数表。
//
// 两条入口（参数表 / 证据行）都留，是因为调用方不同：判定轴手里是参数表，
// hardware_facts 手里是它自己的证据视图。硬要把两条合成一条，就得让人在两个调用点
// 各写一次类型转换——那才是真正的重复。
func selinuxVendorFromRow(row profileEvidence) selinuxVendorReading {
	switch {
	case row.Status == "" || row.Status == "NOT_ARCHIVED":
		return selinuxVendorReading{}
	case row.Status != "AVAILABLE" || strings.TrimSpace(row.Value) == "":
		return selinuxVendorReading{Present: true}
	}
	return parseSelinuxVendor(row.Value)
}

// sortedFamilyNames 按家族名字典序返回命中的家族，保证两次采集输出一致。
func sortedFamilyNames(hits map[string][]string) []string {
	names := make([]string, 0, len(hits))
	for name := range hits {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// declaredSocFamily 是 declaredSoc 的家族版：直接回 (规范 id, 画像, 家族)。
// 三个返回值里画像多半用不上，但调用方若只想拿家族，少一个字段就得自己再查一次表。
func declaredSocFamily(read func(string) string) (string, socProfile, string) {
	id, profile, _ := declaredSoc(read)
	return id, profile, socFamily(id)
}

// declaredFamily 从参数里读声明 SoC 并折成家族。
//
// 复用 declaredSoc 而不是自己比对字符串：声明写法不统一（`Tensor`、`SM8450`、`gs101`），
// 而 declaredSoc 已经处理了别名与大小写。第二套归一化逻辑迟早会和第一套分叉。
//
// 键名用 `group.key`：declaredSoc 期待的就是这个形态（surviveParams 也是这么拼的）。
// 写成 `group/key` 曾让这条通道在真机与测试里都稳定返回「声明的 SoC 未登记」——
// 一个拼写错误而已，但它伪装成了「数据缺失」。
func declaredFamily(parameters []Parameter) (socID, family string) {
	read := func(key string) string {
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
	canonical, _, _ := declaredSoc(read)
	return canonical, socFamily(canonical)
}
