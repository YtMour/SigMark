package main

import (
	"sort"
	"strconv"
	"strings"
)

// 判据盲区扫描（blindspot scan）：把反事实反过来用。
//
// ## 为什么反过来用
//
// counterfactualOf 回答的是「改这一处会被抓吗」，一次问一个字段。要问「**哪些字段改了也没人看**」，
// 就得把它问满一遍：拿一份**已知诚实**的报告（真值 honest、判定干净），逐个字段换成
// 「另一个看起来合理、但不该被接受的值」，跑同一条判定链，看有没有任何扣分或缺口变化。
//
//   - 变了  → 有判据在守这个字段；
//   - 没变  → 这个字段在判定面上是裸的，改它零成本。
//
// 但「没变」有两种，**必须分开列**，否则这份清单会说假话：
//   - 没有判据在用它     → 真盲区，进 silent；
//   - 判据在用它但值被丢弃 → 不是盲区，进 downgraded。
//
// 第二种的来源是内核投影：/proc/cpuinfo、cpu_capacity、/proc/meminfo 的文件身份对不上时，
// 打分入口在读之前就把这几行降级成未读（suppressProjectedKernelChannels），于是改它们
// 永远「沉默」。把这种沉默印成「没人用它」，读者会去补一条本来就在的判据，而真问题
// 是内核被换掉了——H11 在 rom-review 上就是这个形状，这里是同一件事的另一张脸。
//
// 这份清单的价值在于它是**算出来的**，不是评审会上回忆出来的。人工猜盲区，猜到的永远是
// 自己想得起来的那些字段；扫一遍才知道哪些字段连一条判据都没有。
//
// ## 试算值怎么选（这一路唯一的真判断，别糊弄）
//
// 三条纪律：
//
//  1. **不许换垃圾串**（`garbage`、`!!!`、`x`×40 这类）。垃圾串会被 unparseable / 格式类判据
//     在门口就拦住，于是**每个**字段都「被发现」，扫出来的是一张全绿的假清单——它证明的是
//     「格式校验在工作」，而我们要问的是「语义判据在不在工作」。所以身份类的试算值必须是
//     「长得完全合法、只是说的是另一台机器」：`oriole` → `raven`、`Pixel 6` → `Pixel 6 Pro`、
//     `GB7N6` → `GLUOG`。这类值能过任何正则，只有语义判据才拦得住它；它沉默了，才叫盲区。
//  2. **兄弟值必须是真的**。代号 / 型号的替换只从仓库已有的登记表
//     （modelCodenameExpectations）里取，且只取「同一条产品线的相邻型号」；取不到就跳过。
//     在代码里现编一个 `oriole2` 会同时违反第 1 条——那还是个垃圾串，只是长得像代号，
//     而且它会让「我们没想到兄弟值」伪装成「判据抓到了」。
//  3. **给不出的字段跳过，不要硬造**。跳过不是失败，跳过是诚实；硬造是把清单往安全的方向拉。
//
// ## 只读
//
// 与 counterfactual 同一套纪律：不动库、不写表、不改判定链。判定一律复用 counterfactualOf，
// 这里一个字都不重写——两侧判定只要有一侧换了算法，这份清单立刻失效。

const blindspotSchema = "sigmark-blindspot/1"

// blindspotMagnitudeFactor 是「另一个量级」的缩放比例。见 blindspotMagnitudeShift 的注释。
const blindspotMagnitudeFactor = 0.78

// blindspotRow 是一个沉默字段的证词：把它换成 Trial 之后，判定一点没变。
type blindspotRow struct {
	Key      string `json:"key"`
	Trial    string `json:"trial"`    // 试算用的值
	Detected bool   `json:"detected"` // 有没有任何扣分/缺口变化
	// AddedCodes 留在这里是为了让「被发现」的字段也能用同一个结构描述（当前 Silent 只装
	// 没被发现的，所以恒为空）；字段名与 counterfactualResult.AddedCodes 对齐。
	AddedCodes []string `json:"addedCodes"`
}

// blindspotDowngradedRow 是「改了不会有反应，但不是因为没人看它」的字段。
//
// 这一栏是这张清单的第二类真话。被投影降级的行（cpu.cpuParts / cpu.cpuCapacity /
// memory.cmaTotal / memory.kernelMemTotal / cpu.cpuInfo）值在读之前就被打分入口丢掉了，
// 所以探它必然「沉默」——但那不是盲区：判据正在用这个字段，只是这次拿不到可信的值。
// 以前它们落进 Silent，于是「内核被换掉了」被印成「没人用它」，读者会去补一条本来就有的判据。
type blindspotDowngradedRow struct {
	Key    string `json:"key"`
	Reason string `json:"reason"`
}

type blindspotScan struct {
	Schema     string                   `json:"schema"`
	ReportID   string                   `json:"reportId"`
	Probes     int                      `json:"probes"`     // 实际试了几个字段（跳过的不算）
	Detected   int                      `json:"detected"`   // 其中有变化的个数
	Silent     []blindspotRow           `json:"silent"`     // 改了但没人发现，按 Key 升序
	Downgraded []blindspotDowngradedRow `json:"downgraded"` // 值在判定前就被丢弃的字段，按 Key 升序
	Note       string                   `json:"note"`
}

// blindspotIdentityFields 是「身份类」字段：值回答的是「这是哪台机器」。
//
// 它们的试算值必须**同族不同型**。换成另一条产品线（Pixel 6 → 一加 9 Pro 的代号）也能被抓，
// 但那证明的是「跨品牌比对在跑」，不是「同族换型拦得住」——两种结论混在一起，清单就没法读了。
var blindspotIdentityFields = map[string]bool{
	"system.model":          true,
	"system.device":         true,
	"system.product":        true,
	"system.board":          true,
	"cpu.hardware":          true,
	"system.sku":            true,
	"system.hardwareSku":    true,
	"system.propertyModel":  true,
	"system.propertyDevice": true,
}

// 代号兄弟表：只登记「同一条产品线相邻型号」这一种关系。
//
// 表小是故意的：每一条都得能说出「这是谁家兄弟」。表里的**目标值**还会再过一遍
// registeredCodename（必须在 modelCodenameExpectations 里登记过），所以写错一个字母
// 的结果是「跳过」，不是「编出一台不存在的机器」。
var blindspotCodenameSiblings = map[string]string{
	"oriole":    "raven",     // Pixel 6 → Pixel 6 Pro（同一条产品线的两个代号）
	"raven":     "oriole",    // 反向
	"lemonadep": "ovaltine",  // 一加 9 Pro → 一加 10 Pro（两台都已登记）
	"ovaltine":  "lemonadep", // 反向
}

// 型号兄弟表：型号名与机型码都是身份读数，替换值同样必须是登记过的型号。
var blindspotModelSiblings = map[string]string{
	"pixel 6":     "Pixel 6 Pro", // 同一型号的高配版
	"pixel 6 pro": "Pixel 6",
	"ne2213":      "LE2123", // 一加 10 Pro → 一加 9 Pro（两台都已登记）
	"le2123":      "NE2213",
}

// SKU 兄弟表：Pixel 6 系列的公开机型码。
//
// 与上面两张表不同，SKU 没有登记表可校验（仓库里只有 skuCode 这个格式正则），
// 所以这里只放**确实存在**的两组公开机型码，别的一律跳过。
var blindspotSkuSiblings = map[string]string{
	"gb7n6": "GLUOG", // Pixel 6 → Pixel 6 Pro
	"gluog": "GB7N6",
}

// ARM midr 的部件号 → 同档次的下一代核心。
//
// A55 → A510、A76 → A710、X1 → X2：换完描述的是一台**真实存在**的新机器会报出来的核集。
// 这是 cpuParts 唯一有意义的「另一个合理值」——量级缩放在这里会描述出一颗不存在的芯片。
var blindspotCoreSiblings = map[string]string{
	"0xd05": "0xd46", // Cortex-A55 → Cortex-A510
	"0xd0b": "0xd47", // Cortex-A76 → Cortex-A710
	"0xd44": "0xd48", // Cortex-X1  → Cortex-X2
	"0xd46": "0xd05", // 反向
	"0xd47": "0xd0b",
	"0xd48": "0xd44",
}

// blindspotScanOf 扫一份报告的判定盲区。纯函数：同样的输入永远同样的输出（两栏都已排序）。
func blindspotScanOf(doc Report) blindspotScan {
	scan := blindspotScan{
		Schema:     blindspotSchema,
		ReportID:   doc.RequestID,
		Silent:     []blindspotRow{},
		Downgraded: []blindspotDowngradedRow{},
	}
	// 值在判定之前就被丢弃的行要单独列：探它们必然「沉默」，而那种沉默不是盲区。
	// 与 counterfactualOf 取同一份判断（同一个函数），两侧才可能给出一致的说法。
	downgrades := projectedDowngrades(doc.Parameters)
	seen := map[string]bool{}
	skipped := 0
	for _, parameter := range doc.Parameters {
		key := parameter.Group + "." + parameter.Key
		if seen[key] {
			continue // 同一个 group.key 出现两次时只探一次：两次探的是同一行。
		}
		seen[key] = true
		if why, ok := downgrades[key]; ok {
			// 既不算探过、也不算沉默：改成什么都不可能被发现，试它只会把清单拉长。
			scan.Downgraded = append(scan.Downgraded, blindspotDowngradedRow{Key: key, Reason: why})
			continue
		}
		// 没有值就没有「另一个值」。把缺失改成有值问的是另一个问题（「凭空补一行会不会被抓」），
		// 混进来会让 Probes 的含义变糊，所以这里直接跳过。
		if parameter.Status != "AVAILABLE" || parameter.Value == nil {
			skipped++
			continue
		}
		trial, ok := blindspotTrialValue(key, strings.TrimSpace(*parameter.Value))
		if !ok {
			skipped++
			continue
		}
		scan.Probes++
		// 判定复用 counterfactualOf：扣分码、缺口、分值、档位全部由它算。
		result := counterfactualOf(doc, []counterfactualOverride{{Key: key, Value: trial}})
		if blindspotDetected(result) {
			scan.Detected++
			continue
		}
		scan.Silent = append(scan.Silent, blindspotRow{
			Key: key, Trial: trial, Detected: false, AddedCodes: []string{},
		})
	}
	sort.Slice(scan.Silent, func(a, b int) bool { return scan.Silent[a].Key < scan.Silent[b].Key })
	sort.Slice(scan.Downgraded, func(a, b int) bool { return scan.Downgraded[a].Key < scan.Downgraded[b].Key })
	scan.Note = blindspotNote(scan, skipped)
	return scan
}

// blindspotDetected 只认「判定结果变了」：扣分码、缺口、分值、档位。
//
// 缺口也算变化，哪怕它 0 分：缺口回答的是「这条通道核过没有」，一条通道从「核过」变成
// 「核不过」，说明有判据在盯这个字段——那不是盲区。
func blindspotDetected(result counterfactualResult) bool {
	return len(result.AddedCodes) > 0 || len(result.RemovedCodes) > 0 ||
		len(result.AddedGaps) > 0 || len(result.RemovedGaps) > 0 ||
		result.ValueDelta != 0 || result.BandChanged
}

// blindspotNote 把「这份清单能说明什么」写进响应，而不是留给读者猜。
//
// 顺序是**分母在前、计数在后**（2026-12-15，§2297 第 2 处）：先说「探了 N 个」，
// 后面才补「另有 S 跳过」「还有 D 被丢弃」，读者会在第二句之前就把 N 当分母用——
// 而 N 里混着既不算探过也不算沉默的行。前提先读，计数才有口径。
func blindspotNote(scan blindspotScan, skipped int) string {
	note := "本次探了 " + strconv.Itoa(scan.Probes) + " 个字段"
	if len(scan.Downgraded) > 0 {
		// 这一句不能省：不写它，读者会把「没列进 silent」读成「这条已经验过了」，
		// 而真相是这几条读数的来源被判为投影，值压根没进判定。
		note += "——先说分母：其中 " + strconv.Itoa(len(scan.Downgraded)) +
			" 个字段的值在判定之前就被丢弃了（见 downgraded），既不算探过也不算沉默：" +
			"判据在用它们，只是这次拿不到可信的值"
	}
	if skipped > 0 {
		note += "；另有 " + strconv.Itoa(skipped) + " 个字段没有可读值或找不到同族兄弟值，已跳过"
	}
	note += "：" + strconv.Itoa(scan.Detected) + " 个被发现，" +
		strconv.Itoa(len(scan.Silent)) + " 个沉默"
	return note + "。沉默 ≠ 无害：它只说明现在没有判据在看这个字段（或两侧都判不出来），" +
		"改了没人发现不等于改了是安全的——这份清单要的是「去补一条判据」，不是「这个字段可以随便改」。"
}

// blindspotTrialValue 按字段语义给出试算值；给不出就 ok=false（跳过）。
//
// 分三档，顺序就是优先级：核集指纹 → 身份 → 量级 → 其它。
func blindspotTrialValue(key, value string) (string, bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", false
	}
	switch {
	case key == "cpu.cpuParts":
		return blindspotCoreSetSibling(value)
	case blindspotIdentityFields[key]:
		return blindspotIdentitySibling(key, value)
	case key == "cpu.cpuCapacity" || strings.HasPrefix(key, "memory."):
		return blindspotMagnitudeShift(value)
	}
	// 其它字段没有可讲的语义，给一个格式合法、语义上等于「不知道」的值。
	// 这条看着弱，但结论是有效的：判据连「不知道」都不问，就是真没在看这个字段。
	if identityComparableForm(value) == "unknown" {
		return "", false // 原值已经是 unknown，换了等于没换。
	}
	return "unknown", true
}

// blindspotIdentitySibling 按「这是哪一类身份读数」挑兄弟值。
func blindspotIdentitySibling(key, value string) (string, bool) {
	normalized := identityComparableForm(value)
	switch key {
	case "system.sku", "system.hardwareSku":
		sibling, ok := blindspotSkuSiblings[normalized]
		return sibling, ok
	case "system.model", "system.propertyModel":
		return blindspotModelSibling(normalized)
	}
	sibling, ok := blindspotCodenameSiblings[normalized]
	if !ok {
		return "", false
	}
	// 目标代号必须是登记过的：写错一个字母要变成「跳过」，而不是「编一台新机器」。
	if !registeredCodename(sibling) {
		return "", false
	}
	return sibling, true
}

// blindspotModelSibling 给型号找同族兄弟。
//
// 先查表（表里每条都能说清来源），再试「同族变体」：型号名末尾加 / 去掉 `Pro`。
// 变体规则只在**结果仍是登记表里的型号**时才用——否则就是在编型号名，
// 而编出来的型号名会被「认不出型号」的缺口吃掉，把盲区结论污染成假阳性。
func blindspotModelSibling(normalized string) (string, bool) {
	if sibling, ok := blindspotModelSiblings[normalized]; ok {
		if registeredModel(sibling) {
			return sibling, true
		}
		return "", false
	}
	if strings.HasSuffix(normalized, " pro") {
		base := strings.TrimSuffix(normalized, " pro")
		if registeredModel(base) {
			return base, true
		}
		return "", false
	}
	candidate := normalized + " pro"
	if registeredModel(candidate) {
		return candidate, true
	}
	return "", false
}

// blindspotMagnitudeShift 把值里的每个数字按同一个比例缩小，得到「另一个量级」的读数。
//
// 为什么乘 0.78：诚实读数 7.44 GiB 乘 0.78 正好是 5.80 GiB——一台 8 GB 机的另一种合理读数。
// 缩得太狠（比如 3.71 GiB）会被「容量与 SoC 对不上」这类判据一眼抓住，缩成 1.0 倍又等于没改；
// 0.78 落在「同档位、但不是原值」这一段里。
//
// 保留原来的小数位（有小数点就留两位，没有就留整数），是为了让试算值在格式校验面前依然合法：
// 试算值一旦被格式判据拦下，测的就不是语义判据了（见文件头第 1 条）。
func blindspotMagnitudeShift(value string) (string, bool) {
	var out strings.Builder
	changed := false
	for i := 0; i < len(value); {
		start := i
		for i < len(value) && (blindspotIsDigit(value[i]) || value[i] == '.') {
			i++
		}
		if start == i {
			out.WriteByte(value[i])
			i++
			continue
		}
		run := value[start:i]
		shifted, ok := blindspotShiftNumber(run)
		if !ok {
			out.WriteString(run) // 不是数字（例如 `1.2.3`）：原样留着，别把值弄坏。
			continue
		}
		if shifted != run {
			changed = true
		}
		out.WriteString(shifted)
	}
	if !changed {
		return "", false // 一个数字都没有（`unknown` / `none`）：量级缩放没话说，跳过。
	}
	return out.String(), true
}

// blindspotShiftNumber 按原格式缩放一个数字串。
func blindspotShiftNumber(run string) (string, bool) {
	number, err := strconv.ParseFloat(run, 64)
	if err != nil {
		return "", false
	}
	shifted := number * blindspotMagnitudeFactor
	if strings.Contains(run, ".") {
		return strconv.FormatFloat(shifted, 'f', 2, 64), true
	}
	return strconv.FormatFloat(shifted, 'f', 0, 64), true
}

// blindspotCoreSetSibling 把核集里的 ARM midr 部件号换成同档次的下一代核心。
//
// 一次扫描、不回头替换：表里正反两向都在，顺序替换会把 `0xd05` 先变 `0xd46`、
// 再被反向规则变回 `0xd05`，等于没改。所以这里只扫原文，写出去的结果不再重扫。
func blindspotCoreSetSibling(value string) (string, bool) {
	var out strings.Builder
	changed := false
	for i := 0; i < len(value); {
		if i+1 < len(value) && value[i] == '0' && (value[i+1] == 'x' || value[i+1] == 'X') {
			j := i + 2
			for j < len(value) && blindspotIsHex(value[j]) {
				j++
			}
			token := identityComparableForm(value[i:j])
			if sibling, ok := blindspotCoreSiblings[token]; ok {
				out.WriteString(sibling)
				changed = true
			} else {
				out.WriteString(value[i:j]) // `0x41` 是实现厂商（ARM），不动。
			}
			i = j
			continue
		}
		out.WriteByte(value[i])
		i++
	}
	if !changed {
		return "", false // 这份报告的核集我们一个都不认识，跳过。
	}
	return out.String(), true
}

// registeredCodename 问登记表：这个代号是不是真的存在。
func registeredCodename(codename string) bool {
	target := identityComparableForm(codename)
	for _, family := range modelCodenameExpectations {
		for _, code := range family.codenames {
			if identityComparableForm(code) == target {
				return true
			}
		}
	}
	return false
}

// registeredModel 问登记表：这个型号是不是真的存在。
func registeredModel(model string) bool {
	_, ok := modelCodenameExpectations[identityComparableForm(model)]
	return ok
}

func blindspotIsDigit(b byte) bool { return b >= '0' && b <= '9' }

func blindspotIsHex(b byte) bool {
	return blindspotIsDigit(b) || (b >= 'a' && b <= 'f') || (b >= 'A' && b <= 'F')
}
