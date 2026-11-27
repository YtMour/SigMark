# 缺陷 ②③④ 补丁级修复方案

> **⚠️ 阅读顺序**：§八 是 Lead 的复核修正，§九 是按 **61 份**语料重算的字段集普查。
> **§一–§七 是初稿**，其中三处已被推翻，读到即跳过：
>
> 1. 语料基数 **30 份 → 61 份**（列表接口 `pageSize` 硬编码 30，初稿只取了第一页）；
> 2. 缺陷 ④ 的 `"0"` **不是干净信号**，要记 gap（真机 14/14 是属性不存在，`"0"` 只在雷电上出现过）；
> 3. **不升 `/8`**，升版判据写死在 §8.5（四元组有任何一份变化才升）。
>
> 一切以 §八 / §九 为准。

> **落地状态（2026-11-27）**：三条已全部落地。② `UNPARSEABLE_RAM`（12 条测试）、③ `structuralChannelGaps`、④ `qemuBootFlagGaps`，实现在 [score.go:1950](../backend/cmd/sigmark/score.go#L1950) 起的三个函数，护栏测试在 `score_behavior_gap_test.go` 与 `score_unparseable_ram_test.go`。
>
> 实测与 §九 的预测**逐项对上**：61 份语料重放新增缺口 7 份（③ 1 份 `e1d255b5`、④ 6 份 fs=27 的雷电采集），`(value, band, coverage, evidenceTier)` 四元组逐份不变，故**不升 `scoreVersion`**。三个 emulator 黄金文件各 +1 条 `behavior / system.boardPlatform / UNAVAILABLE`。
>
> 本文以下仍按「只给方案」的口吻写，是历史记录，不是当前状态。

本文只给方案，不改任何 `.go` 代码。`score.go` 这一轮由另一路独占改写，动它会冲突。

每一条都写到能直接照抄的粒度：根因位置（`文件:行号`）、`before` 块（当前文件原文）、`after` 块、为什么不误伤诚实设备、测试怎么写、要不要升 `scoreVersion`。

## 〇、快照声明

本文引用的行号全部在这一份文件上 grep 确认，不是凭印象：

| 文件 | 行数 | SHA-256 前 12 位 | 最后修改 |
|---|---|---|---|
| `backend/cmd/sigmark/score.go` | 2442 | `D1FE8F849DFC` | 2026-11-27 17:14 |
| `backend/cmd/sigmark/hardware_facts.go` | 784 | `0DB53E55F2BB` | 2026-11-27 16:32 |
| `backend/cmd/sigmark/score_test.go` | 1734 | `7406B7E030B6` | 2026-11-27 16:00 |
| `backend/cmd/sigmark/protocol.go` | 726 | `652219CD2D16` | 2026-11-27 12:55 |

`scoreVersion = "sigmark-score/7"`（`score.go:105`）。

**这一条很重要：`score.go` 在我抓取行号的过程中被改写了两次**（2430 行 → 2442 行，`structuralVirtualRead` 从 1831 漂到 1843，`qemuBootFlagDeduction` 从 1900 漂到 1912）。所以 `before` 块给出的是**上表这个 hash 下的原文**。落地时若 hash 已变，请按 `before` 块的**内容**重新定位，不要按行号硬贴。

## 一、判据：这三条为什么属于同一类

三条缺陷的形状完全相同：

> **采集到了、但判据读不懂；读不懂的分支和"没有问题"走同一个出口。**

不是"少扣了分"，是"少扣了分这件事不可见"。所以三条的修法都不是加权重，而是**把不可见变成可见**——加一个 gap，不加分。这和仓库里已经存在的两条先例对齐：

| 先例 | 位置 | 干的事 |
|---|---|---|
| `UNPARSEABLE_PARTITION_DATES` | `score.go:2368` | 分区日期读到了但解析不出年份 → 记 gap，不扣分 |
| `UNMAPPED_SDK_LEVEL` | `score.go:2379` | SDK 整数读到了但映射不到年份 → 记 gap，不扣分 |
| `unregistered_soc:` | `hardware_facts.go:553-557` | 声明了 SoC 但登记表里没有 → 记 4 个 gap，不扣分 |

这三条缺陷就是同一件事没做。**新代码不需要发明形状，照抄上表即可。**

还要注意一条边界，仓库已经在 `hardware_facts.go:549-552` 写死了：

> 一份**没有这个字段**的报告，和一份**问了被拒绝**的报告，是两件事。给前者造 gap 会把"这份旧报告没有这个字段"变成"我们试过但失败了"，是反向的错误。

三条修法都必须遵守这条分界：**只在"行存在且状态非 AVAILABLE"或"行存在且值不可解析"时记 gap；行根本不存在时保持沉默。**

## 二、缺陷 ②：内存字段乱填不留痕

### 2.1 根因

| 位置 | 干了什么 |
|---|---|
| `hardware_facts.go:123` | `gibPattern` 的正文是 `^([0-9]+(?:\.[0-9]+)?) GiB$` — 只认 `"8.00 GiB"` 这一种写法，`"8 GB"` / `"8.0GB"` / `"8192 MiB"` 全部不匹配 |
| `hardware_facts.go:444-451` | `gibValue` 用上面的正则匹配，不匹配就返回 `(0, false)` |
| `hardware_facts.go:524-529` | 三个内存字段逐个试 `gibValue`，失败就**静默丢弃**：不 append、不记 gap、不改状态 |
| `hardware_facts.go:530` | `if len(ram) >= 2` — 丢弃到只剩 0 或 1 个时，`ram_dispersion` 通道根本不生成 |
| `hardware_facts.go:656` | `if cma, ok := cmaValue(read("memory.cmaTotal")); ok {` — 同一个形状，`cmaPattern`（`:715`）同样只认 `"652 MiB"` |

后果链条：三个内存字段被改成 `"8 GB"` → 三个都被 `gibValue` 丢弃 → `len(ram) == 0` → 没有 `ram_dispersion` 通道 → 硬件标签由剩余通道决定（比如 `cpu_core_set` 命中 confirmed）→ `State = not_observed` → 声明轴 `decided++` → 分数、档位、gap 列表和一台没被动过的设备**逐字节相同**。

采集端写的是 `String.format(Locale.US, "%.2f GiB", ...)`（`DeviceCollectors.kt:52`），所以**正常采集永远能解析**。解析失败只有两种可能：客户端被改，或者报告被伪造。两种都该留痕。

### 2.2 before（`hardware_facts.go:524-538`，原文）

```go
	var ram []float64
	for _, key := range []string{"memory.totalRam", "memory.physicalRam", "memory.kernelMemTotal"} {
		if value, ok := gibValue(read(key)); ok && value > 0.5 {
			ram = append(ram, value)
		}
	}
	if len(ram) >= 2 {
		low, high := ram[0], ram[0]
		for _, value := range ram[1:] {
			low = math.Min(low, value)
			high = math.Max(high, value)
		}
		channels = append(channels, channel{conflict: (high-low)/high > 0.08, confirmed: (high-low)/high <= 0.08,
			basis: "ram_dispersion"})
	}
```

### 2.3 after（`hardware_facts.go`，替换上面整块）

```go
	ramKeys := []string{"memory.totalRam", "memory.physicalRam", "memory.kernelMemTotal"}
	var ram []float64
	var ramUnparseable []string
	for _, key := range ramKeys {
		if value, ok := gibValue(read(key)); ok && value > 0.5 {
			ram = append(ram, value)
			continue
		}
		// A row that answered in a unit we cannot parse is not a row that never answered.
		// Before this arm the two were identical from here down: the value was dropped, no
		// channel was appended, and a device whose memory readings had all been rewritten
		// to junk was graded on its remaining channels alone — same value, same band and the
		// same gap list as an untouched handset. Measured 2026-11-27 on MI 8 / Pixel 6 /
		// emulator fixtures: all three parse, so the arm changes none of them.
		//
		// Only a row the archive actually filled is named. A report that never carried the
		// field is a different case and stays silent — the same line draw between "no such
		// field" and "we asked and failed" that `unregistered_soc` above already respects.
		if row := lookup(key); row.Status == "AVAILABLE" && strings.TrimSpace(row.Value) != "" {
			ramUnparseable = append(ramUnparseable, key)
		}
	}
	if len(ram) >= 2 {
		low, high := ram[0], ram[0]
		for _, value := range ram[1:] {
			low = math.Min(low, value)
			high = math.Max(high, value)
		}
		channels = append(channels, channel{conflict: (high-low)/high > 0.08, confirmed: (high-low)/high <= 0.08,
			basis: "ram_dispersion"})
	}
	// Published through the same `channels` list the rest of this function uses, so the
	// label's basis carries the fact. It is neither a conflict nor a confirmation, so it
	// rides the `unset` arm: `unset` already means "this channel contributed no verdict",
	// and the prefix keeps it out of PROFILE_UNSET, which means something else entirely.
	for _, key := range ramUnparseable {
		channels = append(channels, channel{unset: true, basis: "unparseable:" + key})
	}
```

同一个补丁要覆盖 `cmaValue`，形状一样，改法一样。before（`hardware_facts.go:656`）：

```go
	if cma, ok := cmaValue(read("memory.cmaTotal")); ok {
```

after：

```go
	cma, cmaOK := cmaValue(read("memory.cmaTotal"))
	if cmaRow := lookup("memory.cmaTotal"); !cmaOK &&
		cmaRow.Status == "AVAILABLE" && strings.TrimSpace(cmaRow.Value) != "" {
		channels = append(channels, channel{unset: true, basis: "unparseable:memory.cmaTotal"})
	}
	if cmaOK {
```

（`if cma, ok := ...; ok {` 是 Go 的初始化语句 + 条件，改成两段是为了能在 `!ok` 时也看一眼状态。`switch` 体不动。）

### 2.4 计分层：把 prefix 认出来

`hardware_facts.go` 只负责把事实写进 `Basis`。**gap 是在 `score.go` 里发的**，所以要加一个通用的 prefix 提取器，把 `profileUnsetKeys` 泛化掉，而不是再复制一份。

before（`score.go:1040-1054`，原文）：

```go
func profileUnsetKeys(label profileLabel) []string {
	unset := map[string]bool{}
	for _, basis := range label.Basis {
		if key, ok := strings.CutPrefix(basis, "profile_unset:"); ok {
			unset[key] = true
		}
	}
	keys := []string{}
	for _, row := range label.Evidence {
		if unset[row.Key] {
			keys = append(keys, row.Key)
		}
	}
	return keys
}
```

after：

```go
// basisKeys returns the evidence rows named by a basis prefix, in evidence order so the
// output is deterministic.
func basisKeys(label profileLabel, prefix string) []string {
	named := map[string]bool{}
	for _, basis := range label.Basis {
		if key, ok := strings.CutPrefix(basis, prefix); ok {
			named[key] = true
		}
	}
	keys := []string{}
	for _, row := range label.Evidence {
		if named[row.Key] {
			keys = append(keys, row.Key)
		}
	}
	return keys
}

// profileUnsetKeys returns the evidence rows whose channel the registry left unset.
func profileUnsetKeys(label profileLabel) []string {
	return basisKeys(label, "profile_unset:")
}
```

新增常量（放在 `scoreReasonProfileUnset` 同级，`score.go:1019` 下方）：

```go
// scoreReasonUnparseable names a row that answered in a unit the parser does not
// recognise. It is a bookkeeping gap, not a field state: the device answered, we could not
// read the answer. The precedent is UNPARSEABLE_PARTITION_DATES in the usage axis, and the
// same rule applies — "unreadable" must never render as "clean".
const scoreReasonUnparseable = "UNPARSEABLE_RAM"
```

发射点，接在 PROFILE_UNSET 那一块后面。before（`score.go:1251-1254`，原文）：

```go
	if keys := profileUnsetKeys(hardware); len(keys) > 0 {
		undetermined = append(undetermined, scoreUndetermined{Axis: axis.Code,
			Keys: keys, Reason: scoreReasonProfileUnset})
	}
```

after（原块不动，后面追加）：

```go
	if keys := profileUnsetKeys(hardware); len(keys) > 0 {
		undetermined = append(undetermined, scoreUndetermined{Axis: axis.Code,
			Keys: keys, Reason: scoreReasonProfileUnset})
	}
	// Symmetric with the block above and for the same reason: the aggregate state answers
	// "is there a conflict?", this answers "was the memory channel actually comparable?".
	// A device can be not_observed on the strength of cpu_core_set while all three memory
	// readings were unparseable, and hiding that behind the aggregate state is how a reader
	// concludes a channel was verified when it was merely never evaluated.
	if keys := basisKeys(hardware, "unparseable:"); len(keys) > 0 {
		undetermined = append(undetermined, scoreUndetermined{Axis: axis.Code,
			Keys: keys, Reason: scoreReasonUnparseable})
	}
```

前端补一行（`backend/web/src/score-view.ts:154-163` 的 `reasonLabels` 表）：

```ts
  UNPARSEABLE_RAM: '读到内存值，但单位不是可解析的 GiB',
```

不补也不会崩：`score-view.ts:153` 已经写明"不认识的 reason 原样透出是安全的兜底"。补是为了不给运维看裸标识符。

### 2.5 为什么不误伤诚实设备

实测，不是推演。30 份真实报告全扫（`memory.totalRam` / `physicalRam` / `kernelMemTotal` / `cmaTotal` 四个键逐个用同一套正则验）：

| 口径 | 数量 |
|---|---|
| 扫描报告总数 | 30（field set 26 ×2 / 27 ×24 / 28 ×4） |
| **`AVAILABLE` 但正则解析失败的** | **0** |
| 三个内存字段全可解析 | 30 / 30 |

三个 fixture：

| fixture | `totalRam` | `physicalRam` | `kernelMemTotal` | `cmaTotal` | 改后是否新增 gap |
|---|---|---|---|---|---|
| `pixel6Evidence`（`score_test.go:120`） | 12.00 GiB | 12.00 GiB | 7.44 GiB | 652 MiB | 否（四个都可解析；注意这一行三个值本身就差 38%，`ram_dispersion` 本来就判 conflict——那是另一个通道的事，和本缺陷无关） |
| `mi8Evidence`（`score_test.go:166`） | 5.50 GiB | 5.50 GiB | 5.50 GiB | 200 MiB | 否 |
| `emulatorEvidence`（`score_test.go:217`） | 2.42 GiB | 2.42 GiB | 2.42 GiB | UNAVAILABLE | 否（UNAVAILABLE 不是 AVAILABLE） |

⚠️ **fixture 不等于真实报告**，两张表都要分开看。真实 Pixel 6 报告（`4adac1b1…`）三个字段都是 **7.44 GiB**，而 `pixel6Evidence` fixture 是 **12.00 / 12.00 / 7.44**——后者是另一次采集的框架口径值。写"不误伤"论证时必须引用真实报告的数字，否则会拿一个本来就有 conflict 的合成样本去证明"干净"。

诚实 MI 8 的真实报告数字（**不是黄金文件那个 100/A**）：

| 报告 | field set | 现值 | 档 | 说明 |
|---|---|---|---|---|
| `748b904d-0438-4cee-bedf-196a0371c58f` | 28 | **97** | **B** | 行为轴 90（`system.virtualModules=RESTRICTED` → `FIRMWARE_READ_DENIED` −10） |
| `dd334a08-d646-4208-bc09-e4a974c7671b` | 26 | 100 | A | 该字段集没有 `virtualModules` 键 → NOT_ARCHIVED，不触发 −10 |

黄金文件里的 `score-mi8.golden.json` 是 100/A，因为它是**合成 fixture**，`statuses` 里没有 `system.virtualModules`，所以走到 NOT_ARCHIVED 而不是 RESTRICTED。真实库里同一台 MI 8 在 fs=28 下是 97/B。修 ② 之后这两份都不动——它们的四个内存字段全部可解析。

诚实 Pixel 6（两份，`4adac1b1…` / `8e6d0d39…`）：都是 97/B，内存 7.44 GiB 三字段可解析，`system.virtualModules=RESTRICTED` 同理 −10。修后不动。

**结论：修 ② 在现有 30 份报告上移动 0 个分数、0 个档位、0 个 gap。**它是一个纯增量：只有出现"AVAILABLE 但不可解析"这种今天不存在的数据时才会说话。

唯一会变的是 golden 是否需要重生成——不变，因为三个 fixture 都不触发。

### 2.6 测试

| 测试名 | fixture | 断言 |
|---|---|---|
| `TestScoreUnparseableRamNamesTheGap` | `mi8Evidence()` + 把三个 `memory.*Ram` 覆盖成 `"5.5 GB"`（无 `GiB` 后缀） | `declaration` 轴 gap 里存在 `reason == "UNPARSEABLE_RAM"` 且 `keys` 含 `memory.physicalRam`；`value` 与未改 fixture **相同**（证明只加 gap 不加分） |
| `TestScoreUnparseableRamKeepsTheBand` | 同上 | `band` 不变、`coverage` 不变 |
| `TestScoreAbsentRamStaysSilent` | `emulatorEvidence()`（`memory.cmaTotal` = UNAVAILABLE，三个 Ram 字段缺失） | 没有任何 `UNPARSEABLE_RAM` gap（证明"没有这个字段"不记账） |
| `TestScoreHonestDevicesUnaffected` | `pixel6Evidence()` / `mi8Evidence()` | 两个 fixture 的 `Undetermined` 与改动前**逐项相同**（这条是防回归的主力：它会在有人后来放松正则时立刻变红） |
| `TestScoreUnparseableCmaNamesTheGap` | `pixel6Evidence()` + `memory.cmaTotal` 改成 `"652MB"` | `UNPARSEABLE_RAM` gap 含 `memory.cmaTotal` |

变异验证：把 `gibPattern` 的 `GiB` 改成 `GiB|GB`，`TestScoreUnparseableRamNamesTheGap` 必须变红。

### 2.7 scoreVersion

**建议升 `/8`。**理由：这条规则改变了"同样的字节会得到什么 gap 列表"，即使今天 0 份报告受影响。版本号是运维判断"两份报告能不能直接比"的唯一依据，规则语义变了就该动。

代价见 §六 的清单（`score.go:105` + `score_usage_u2_test.go:217` + `score-view.ts:142` + 3 个 web 测试 + 5 个 golden）。

若团队约定是"只有分数的数字会动才升版本"，那就不升——但要在提交信息里写明"规则变了、数据没动"，否则下一个人会以为 `/7` 前后等价。

## 三、缺陷 ③：被挡住被当成没问题

### 3.1 根因

| 位置 | 干了什么 |
|---|---|
| `score.go:1843-1855` | `structuralVirtualRead` 直接遍历 `parameters`，`p.Status != "AVAILABLE"` 就 `continue` |
| `score.go:1845` | 只读两个键：`cpu.cpuInfo`、`system.boardPlatform` |
| `score.go:1863-1884` | `structuralVirtualDeduction`，`score.go:1875` 是 `if len(basis) == 0 { return scoreDeduction{}, false }` — 两个都读不到 → `values` 空 → `basis` 空 → 返回"没有扣分"，也**没有 gap** |

关键点：这两个键**只被 `structuralVirtualRead` 消费**，从来不进任何 `profileLabel` 的 `Evidence`。而全仓库的 R4 记账（`scoreUnreadableKeys` / `scoreUndeterminedFor`）都是**从 label 的 Evidence 里**取行。所以这两个键的读失败在计分层**没有任何入口**能看见。

第三个键 `system.virtualModules` 是反例：它虽然也读不到，但 `firmwareReadDeniedDeductions`（`score.go:2042-2050`）专门为它开了一条 `RESTRICTED` → −10 的路，所以它至少留了痕（代价是分数掉了 10，而且**只有 RESTRICTED 才算，UNAVAILABLE 不算**，见 `score.go:2050`）。

实测现状（30 份）：

| 键 | AVAILABLE | RESTRICTED | UNAVAILABLE | 缺席 |
|---|---|---|---|---|
| `cpu.cpuInfo` | 29 | 0 | 1 | 0 |
| `system.boardPlatform` | 30 | 0 | 0 | 0 |
| `system.virtualModules` | 16 | 12 | 0 | 2 |

也就是说：`cpuInfo` / `boardPlatform` 在诚实话机上**几乎总是可读**（29/30、30/30），所以"读不到"本身就是异常信号，值得记 gap。但同一份语料里诚实话机的 `system.bootQemu` 恰恰是 `UNAVAILABLE`（12/12，见 §四），所以那两个键的门槛**不能**照搬到 `bootQemu` 上——那条通道得反着写。

### 3.2 before（`score.go:1843-1855`，原文）

```go
func structuralVirtualRead(parameters []Parameter) map[string]string {
	values := make(map[string]string, 2)
	for _, key := range []string{"cpu.cpuInfo", "system.boardPlatform"} {
		for _, p := range parameters {
			if p.Group+"."+p.Key != key || p.Status != "AVAILABLE" || p.Value == nil {
				continue
			}
			values[key] = *p.Value
			break
		}
	}
	return values
}
```

### 3.3 after

`structuralVirtualRead` **一个字不动**。新增一个函数（放在它后面）：

```go
// structuralChannelGaps names the two structural channels that could not be read.
//
// structuralVirtualRead walks `parameters` directly and skips every row that is not
// AVAILABLE, which means a RESTRICTED or UNAVAILABLE cpuInfo left no trace anywhere: the
// channel silently said nothing, and the axis reported exactly what it reports on a handset
// that was read and agreed. R4 already requires the opposite for the table labels — every
// row that could not answer becomes a named gap — and these two keys are the only ones the
// behaviour axis reads without going through a label.
//
// Measured 2026-11-27 across 30 archived reports: cpu.cpuInfo is AVAILABLE in 29 and
// UNAVAILABLE in 1; system.boardPlatform is AVAILABLE in 30. On a handset both are ordinary
// readable sources, so "could not read" is itself the signal worth naming.
//
// A key the report never carried is deliberately NOT named: that is "this capture predates
// the field", not "we asked and were refused". Same line hardware_facts.go draws for
// `unregistered_soc`.
func structuralChannelGaps(parameters []Parameter) []scoreUndetermined {
	gaps := []scoreUndetermined{}
	for _, key := range []string{"cpu.cpuInfo", "system.boardPlatform"} {
		for _, p := range parameters {
			if p.Group+"."+p.Key != key {
				continue
			}
			if p.Status == "RESTRICTED" || p.Status == "UNAVAILABLE" {
				gaps = append(gaps, scoreUndetermined{Axis: axisBehavior,
					Keys: []string{key}, Reason: p.Status})
			}
			break
		}
	}
	return gaps
}
```

发射点。before（`score.go:1798`，原文）：

```go
	axis.Deductions = append(axis.Deductions, firmwareReadDeniedDeductions(parameters, markerHit)...)
```

after（这一行不动，紧跟其后插入）：

```go
	axis.Deductions = append(axis.Deductions, firmwareReadDeniedDeductions(parameters, markerHit)...)
	// The refusal channels are named, not priced. A RESTRICTED cpuInfo is not evidence of
	// anything except that the question went unanswered, and pricing it would mean charging
	// a device for its own lockdown — the same reason FIRMWARE_READ_DENIED sits here at 10
	// instead of 35 and never carries a cap.
	undetermined = append(undetermined, structuralChannelGaps(parameters)...)
```

### 3.4 为什么不误伤诚实设备

gap 不参与 `decided` / `total`，所以**分数和 coverage 一位都不会动**；它只让 `undetermined` 数组多一项。

| fixture / 报告 | `cpu.cpuInfo` | `system.boardPlatform` | 改后 |
|---|---|---|---|
| `pixel6Evidence` | 缺席 | `mt6985` AVAILABLE | 无新增 gap |
| `mi8Evidence` | 缺席 | `sdm845` AVAILABLE | 无新增 gap |
| `emulatorEvidence` + 两个变体（`user10` / `permissive` 都从它派生） | 缺席 | **`UNAVAILABLE`（在 statuses 里，`score_test.go:261`）** | **+1 条 gap**：`behavior` / `system.boardPlatform` / `UNAVAILABLE` |
| 真实 Pixel 6 ×2（97/B） | AVAILABLE | `gs101` AVAILABLE | 无新增 gap |
| 真实 MI 8 fs=28（97/B） | AVAILABLE | AVAILABLE | 无新增 gap |
| `e1d255b5…`（56，D） | **UNAVAILABLE / NOT_REPORTED** | `aosp-user` AVAILABLE | +1 条 gap 同形状；该报告已由 `DECISIVE_VIRTUAL_BUILD` 压到 D，档位不变 |

**所以三个 emulator 黄金文件要重生成。**这不是误伤，而是修复本身要证明的事：那份 fixture 的 `system.boardPlatform` 本来就是 `UNAVAILABLE`（`score_test.go:261`），改完之后报告会如实说"这条通道没读到"。改之前它和"读到了并确认一致"输出完全一样，这正是缺陷 ③。

`pixel6Evidence` 和 `mi8Evidence` 的 `cpu.cpuInfo` 都是**缺席**、`boardPlatform` 都是 AVAILABLE，所以这两个黄金文件不动——这就是"只在行存在且状态非 AVAILABLE 时记账"这条边界的作用。

### 3.5 测试

| 测试名 | fixture | 断言 |
|---|---|---|
| `TestScoreRestrictedCpuInfoIsNamed` | `pixel6Evidence()` + `cpuInfo` 设为 `RESTRICTED`，`boardPlatform` 保持 AVAILABLE | `behavior` 轴 gap 含 `keys == ["cpu.cpuInfo"]`、`reason == "RESTRICTED"`；`value`/`band`/`coverage` 与未改 fixture 相同 |
| `TestScoreUnavailableBoardPlatformIsNamed` | `mi8Evidence()` + `boardPlatform` 设为 `UNAVAILABLE` | 同理，`reason == "UNAVAILABLE"` |
| `TestScoreAbsentStructuralKeyStaysSilent` | `pixel6Evidence()`（`cpu.cpuInfo` 缺席，`boardPlatform` AVAILABLE） | 没有任何 `cpu.cpuInfo` / `system.boardPlatform` 的 gap（证明"报告没有这个字段"不记账） |
| `TestScoreEmulatorBoardPlatformGap` | `emulatorEvidence()`（`boardPlatform` = `UNAVAILABLE`，`score_test.go:261`） | 恰好一条 `behavior` / `system.boardPlatform` gap；`value`/`band` 与基线相同（这是新规则唯一会动的 fixture，钉住它） |
| `TestScoreStructuralGapNeverDeducts` | 上面两个用例 | `behavior` 轴的 `Deductions` 长度与基线相同，且没有 `DECISIVE_VIRTUAL_BUILD` cap |

变异验证：把 `structuralChannelGaps` 里的 `||` 改成 `&&`，第一条测试必须变红。

### 3.6 scoreVersion

**建议随 ② 一起升 `/8`**（同一次改动、同一个版本号，别分两次）。若只做 ③ 而不做 ②，同样建议升：它把一条"读不到就当没问题"的路径改成"读不到就记账"，是规则语义变化。

## 四、缺陷 ④：bootQemu 只认 "1"

### 4.1 根因，以及一个必须先说清的事实

| 位置 | 干了什么 |
|---|---|
| `score.go:1912-1936` | `qemuBootFlagDeduction`：`AVAILABLE` 且值等于 `"1"` → 35 分 + cap；否则 `return …, false`（无分、无 gap） |
| `score.go:1921-1924` | 注释已经承认这件事：「`"0"` is a real answer… Anything else is a value we do not recognise, and an unrecognised value is not evidence」 |

**但是："`true`" 这种值根本到不了服务端。** 采集端有白名单：

| 位置 | 代码 |
|---|---|
| `DeviceCollectors.kt:139` | `declaredProperty("bootQemu", "ro.boot.qemu", "QEMU 启动标记", Regex("[01]"), false, …)` |
| `DeviceCollectors.kt:120-128` | `normalized.takeIf { pattern.matches(it) }` — 不匹配返回 `null` |
| `SafeReader.kt:154` | 值为 `null` → `ReadResult(null, ValueStatus.UNAVAILABLE, …)` |

所以官方 APK 读到 `ro.boot.qemu=true` 会把它变成 **UNAVAILABLE** 上报，服务端看到的和真机"没有这个属性"**完全一样**。要让 `"true"` 以 `AVAILABLE` 身份进库，只能靠改过的客户端或直接构造 POST。

这条事实改变了对 ④ 的定级：**它的现实攻击面比看上去小**，因为真正的擦除路径（删属性）本来就走不通、而且注释里已经写明这个通道"只能定罪不能洗白"。但**服务端不能相信客户端自己的白名单**——那是让对手替我们做过滤。所以 gap 该记，只是不该记成扣分。

另一条实测事实：30 份报告里 `system.bootQemu` 的分布是

| 取值 | 份数 | 是谁 |
|---|---|---|
| `AVAILABLE`，值 `1` | 12 | 全是 RMX5010（雷电批次） |
| `AVAILABLE`，值 `0` | 6 | 全是 RMX5010（同一台雷电，不同次采集） |
| `UNAVAILABLE`（属性不存在） | 12 | **全部是真机**：Pixel 6 ×2、MI 8 ×2、SM-S911B ×4、SM-S928B ×2、23078PND5G ×2 |

**12 份真机无一例外是 UNAVAILABLE。**这条决定了修法的形状：`UNAVAILABLE` 必须保持沉默，否则每一台诚实手机都会多一条 gap。

### 4.2 before（`score.go:1912-1936`，原文）

```go
func qemuBootFlagDeduction(parameters []Parameter, alreadyPriced bool) (scoreDeduction, bool) {
	if alreadyPriced {
		return scoreDeduction{}, false
	}
	for _, p := range parameters {
		if p.Group+"."+p.Key != "system.bootQemu" || p.Status != "AVAILABLE" || p.Value == nil {
			continue
		}
		if strings.TrimSpace(*p.Value) != "1" {
			// "0" is a real answer and means the bootloader did not claim QEMU. Anything
			// else is a value we do not recognise, and an unrecognised value is not
			// evidence — a channel that fires on surprises would fire on every new format.
			return scoreDeduction{}, false
		}
		return scoreDeduction{
			Code:   "QEMU_BOOT_FLAG",
			Label:  "qemu_boot_flag",
			Axis:   axisBehavior,
			Points: qemuBootFlagPoints,
			Keys:   []string{"system.bootQemu"},
			Detail: "bootloader 自报 QEMU 启动（system.bootQemu=1）",
		}, true
	}
	return scoreDeduction{}, false
}
```

### 4.3 after

`qemuBootFlagDeduction` **不动**（扣分语义保持"只认 1"，这是对的——AOSP 只会写 `1`）。新增一个只发 gap 的函数：

```go
// qemuBootFlagGaps names a boot flag the rule could not interpret.
//
// The deduction above prices exactly one spelling, "1". Every other value falls through
// silently, and "silent" is the same output an honest handset produces: measured 2026-11-27,
// all 12 real reports in the library read UNAVAILABLE, because ro.boot.qemu only exists when
// a bootloader or an emulator put it there. That is why "0" must stay silent — it is a real
// answer ("not QEMU") and 6 archived captures already carry it. A value that is neither is a
// captured fact nobody can interpret, and it must not look like a clean read.
//
// It is a gap and not a deduction on purpose: an unrecognised spelling is not evidence of
// QEMU, it is evidence that this channel was not comparable. Same distinction
// UNPARSEABLE_PARTITION_DATES draws in the usage axis.
//
// Note that the official collector cannot produce this state: DeviceCollectors.kt:139
// whitelists the property against `[01]` and coerces anything else to a null reading, which
// surfaces as UNAVAILABLE. So a gap here means the report did not come from the shipped APK,
// and the server must make that judgement itself rather than trust the client's filter.
func qemuBootFlagGaps(parameters []Parameter) []scoreUndetermined {
	for _, p := range parameters {
		if p.Group+"."+p.Key != "system.bootQemu" || p.Status != "AVAILABLE" || p.Value == nil {
			continue
		}
		switch strings.TrimSpace(*p.Value) {
		case "1", "0":
			return nil
		default:
			return []scoreUndetermined{{Axis: axisBehavior,
				Keys: []string{"system.bootQemu"}, Reason: "UNRECOGNISED_BOOT_FLAG"}}
		}
	}
	return nil
}
```

发射点：跟 §三 那行并排（同一个插入位置，两行连写）：

```go
	undetermined = append(undetermined, structuralChannelGaps(parameters)...)
	undetermined = append(undetermined, qemuBootFlagGaps(parameters)...)
```

前端 `reasonLabels` 同样补一行：

```ts
  UNRECOGNISED_BOOT_FLAG: '读到启动标记，但取值不是 1 或 0',
```

### 4.4 为什么不误伤诚实设备

| 取值 | 份数 | 改后 |
|---|---|---|
| `AVAILABLE`，值 `1` | 12 | 不变（照旧 35 分 + cap） |
| `AVAILABLE`，值 `0` | 6 | **不变**（识别为明确的"否"，不记 gap、不扣分） |
| `UNAVAILABLE` | 12 | **不变**（新函数要求 `Status == "AVAILABLE"`，直接跳过） |
| 其它任意值 | **0** | — |

三个 fixture 都没有 `system.bootQemu` 键，全部走不到新分支，**黄金文件不需要重生成**。

诚实设备一行不动。这条修法在现有语料上的影响面是**空集**，唯一的收益是把"未来出现 `true`"从静默变成可见。

**为什么不再往前走一步（把 `true` 当成真值扣 35 分）**：那等于替 AOSP 发明一套它不会写的取值集合。仓库对这类事的立场是明确的——`hardware_facts.go:107` 对没登记的频率峰值写的是「An unset peak means the peak check stays silent… That is the honest state」。要宽化真值集，得先有一份 `ro.boot.qemu=true` 的实测采集作为依据，现在没有。**先记 gap，等证据。**

### 4.5 测试

| 测试名 | fixture | 断言 |
|---|---|---|
| `TestScoreUnrecognisedBootFlagIsNamed` | `emulatorEvidence()` + `system.bootQemu = "true"` | `behavior` 轴 gap 含 `system.bootQemu` + `UNRECOGNISED_BOOT_FLAG`；`value`/`band` 与不含该键的基线相同（证明只记 gap 不扣分） |
| `TestScoreZeroBootFlagStaysSilent` | `emulatorEvidence()` + `bootQemu = "0"` | 无 `UNRECOGNISED_BOOT_FLAG` gap，且无 `QEMU_BOOT_FLAG` 扣分 |
| `TestScoreQemuFlagStillPricesOne` | `emulatorEvidence()` + `bootQemu = "1"` | 有 `QEMU_BOOT_FLAG` 35 分 + `DECISIVE_VIRTUAL_BUILD` cap（防回归：别把老路改坏） |
| `TestScoreAbsentBootFlagStaysSilent` | `pixel6Evidence()`（无该键） | 无新增 gap |

变异验证：把 `case "1", "0":` 改成 `case "1":`，`TestScoreZeroBootFlagStaysSilent` 必须变红。

### 4.6 scoreVersion

**建议随同一次改动升 `/8`。** 若单独修 ④：它是新增 gap、不改分数，可以判"不升"，但同样要在提交信息里写明规则变了。

## 五、哪个最该先修

| 维度 | ②内存乱填 | ③RESTRICTED | ④bootQemu |
|---|---|---|---|
| **用户可见程度** | 高：一台被改乱内存的设备显示 100/A「一致」 | 中：显示 97/B，至少不是 A | 低：官方 APK 根本递不出这个值 |
| **误判方向** | **假阴性**（伪造通过） | **假阴性**（挡住就算干净）但只掉 10 分 | 假阴性，且已被客户端白名单挡了一层 |
| **修复风险** | 低：没有通道，纯加 gap；三个 fixture 都不触发 | 最低：连分数都不动，只多一条 `undetermined` | 最低：现有语料影响面是空集 |
| **代码面** | `hardware_facts.go` 两处 + `score.go` 一处 + 前端一行 | `score.go` 一个函数 + 一行调用 | `score.go` 一个函数 + 一行调用 |
| **要先决定的事** | 是否升 `/8` | 无 | 是否宽化真值集（建议不） |

**排序：② → ③ → ④。**

理由不是"分数影响大小"，而是**假阴性的形状**。④ 的擦除路径（删属性）本来就修不了，而且注释已经承认；③ 至少还有 `FIRMWARE_READ_DENIED` 掉了 10 分把人拉回 B；② 是唯一一条"把设备改得更假，报告反而更好看"的路径——三个内存字段全改乱，分数不掉、gap 不长、档位不变，和一台原装机逐字节相同。这是三条里唯一会让人**看着 100/A 去相信一台被改过的设备**的。

② 还有一个额外理由：它和 `cmaValue` 是同一形状的两处，一起改一次就收口，分开改必然漏一处。

**建议一次提交做三条**：它们共用同一个插入点（`behaviorAxis` 里 `firmwareReadDeniedDeductions` 之后）、共用同一个版本号、共用同一次 golden 复核。分三次做要 bump 三次版本或写三段例外说明。

## 六、版本影响清单

### 6.1 七层里哪几层要动

| 层 | 常量位置 | 这三条补丁要不要动 | 为什么 |
|---|---|---|---|
| `latestFieldSet` | `protocol.go` | **不动** | 没有新字段、没有新状态。`undetermined[].reason` 不在 `stateValid`（`protocol.go:126-132`）的约束里，那是**参数行**的状态校验，gap 的 reason 是自由文本 |
| `dictionaryVersion` | `field_dictionary.go` | **不动** | `field_dictionary.go` 里没有任何 reason 码登记（已 grep 确认，0 处） |
| `profileVersion` | `device_profile.go` | **不动** | 不改任何 `profileLabel` 的判定逻辑，只改分数层怎么记账 |
| `maxFields` | `protocol.go` | **不动** | 没有新增字段 |
| `LanFieldSetVersion` | Android 侧 | **不动** | 不改采集 |
| `scoreVersion` | `score.go:105` | **建议动 → `/8`** | 规则语义变了（三条都新增 gap 出口） |
| 采样 schema | `protocol.go` | 不动 | — |

所以任务描述里那句"六层锁步"是不成立的：**字段集和判据版本是两条独立的轴**。`680000b` 就是一次规则变更而没动 `scoreVersion` 的例子。升 `scoreVersion` 不牵动字段集，反之亦然。

### 6.2 升 `scoreVersion` 的完整改动点

已 grep 全仓，`sigmark-score/7` 出现在这些地方：

| 文件 | 行 | 性质 |
|---|---|---|
| `backend/cmd/sigmark/score.go` | 105 | 常量本体 |
| `backend/cmd/sigmark/score_usage_u2_test.go` | 217-218 | 断言字面量 + 报错文案 |
| `backend/web/src/score-view.ts` | 142 | 前端常量 |
| `backend/web/test/firmware-channels.test.mjs` | 25、49 | 夹具 `version` |
| `backend/web/test/score-tier-panel.test.mjs` | 18 | 夹具 `version` |
| `backend/web/test/score-view.test.mjs` | 11、317、351（注释 280） | 夹具 + 两处断言 + 一行注释 |
| `backend/cmd/sigmark/testdata/score-*.golden.json` | 2 | 5 个文件，用 `-update-score-golden` 重生成 |

`TestScoreGoldenKeepsTheWireShape`（`score_golden_test.go:92`）比较的是 `scoreVersion` 常量而不是字面量，所以常量一改、golden 一重生成就自洽——但**必须逐份看 diff，确认只有 `version` 变，没有 `value`/`band`/`coverage` 变**。这是这次改动唯一能证明"规则变了但真实设备判定没变"的手段。

### 6.3 golden 复核判据

| 文件 | 预期 diff |
|---|---|
| `score-pixel6.golden.json` | 只有 `version` 变 |
| `score-mi8.golden.json` | 只有 `version` 变 |
| `score-emulator.golden.json` | `version` + **新增一条** `undetermined`：`behavior` / `system.boardPlatform` / `UNAVAILABLE` |
| `score-emulator-permissive.golden.json` | 同上 |
| `score-emulator-user10.golden.json` | 同上 |

判断标准分两半：

1. **`value` / `band` / `coverage` / `axes[].score` 一律不许动。**任何一份出现这四项的变化，都说明补丁越界了，必须停下来查。这一条是"不误伤真实设备"的机械证明。
2. `undetermined` 只允许**新增**（三个 emulator 文件各一条 `system.boardPlatform`），不允许删、不允许改顺序、不允许改已有的 reason。

如果第 2 条出现"某个真实设备的 gap 少了一条"，那是把 `unparseable:` 或 `structuralChannelGaps` 的边界写反了（比如漏了 `Status == "AVAILABLE"` 的放行，把可读的值也当成了不可读）。

## 七、未做与限制

- **没有跑 `go test`。**本任务禁改 `.go`，补丁没有落地，测试是设计方案不是执行结果。表里每个测试名都是**待写**，不是已存在。
- **没有跑 `-update-score-golden`。**golden 未变动。
- **③ 的 `system.virtualModules` 没有纳入 gap。**它已经有 `FIRMWARE_READ_DENIED` 这条 −10 的路，再记一条 gap 会让同一件事出现两次（R2 的精神）。但要注意它**只认 RESTRICTED、不认 UNAVAILABLE**（`score.go:2050`），这是一个独立的、更小的口子，本文没有覆盖。
- **④ 的"宽化真值集"没有做**，理由见 §4.4：没有实采证据。
- **没有验证 ② 的修复在"四个字段全部不可解析"时的 axis 状态归属。**分两种情况，落地前必须各测一次：
  - **有别的通道下了结论**（真机常态：`cpu_core_set` 之类命中）→ `label.State` 仍是 `not_observed` 或 `hit` → `decided++` 照旧 → **覆盖率不变**，只多一条 gap。这是期望行为。
  - **没有任何别的通道**（攻击者把其它通道也一起打掉）→ `State` 停在 `insufficient`（`hardware_facts.go:493` 的初始值）→ 声明轴走 `default` 分支 → 覆盖率掉 1/3。这一路是对的（那一路确实没判），但要确认它**不会**同时把总分抬上去——按 R7（`len(Deductions) > 0` 可低于覆盖率地板仍进分母）推演不会，仍需实测。
- **`gibValue` 只有 `hardware_facts.go:526` 一个调用点**，所以 ② 的补丁覆盖了全部使用者；`cmaValue` 同理只有 `:656` 一处。但 `hardware_facts_test.go:76-79` 已经有一条断言承认"`7798708 kB` 不可解析"——那条测试只钉了解析器的严格性，没有钉住"不可解析要留痕"，这正是缺陷 ② 漏掉的那半。补丁的测试必须补上这一半，否则以后有人把 `:79` 改成"容忍 kB"时会以为自己在修 bug。
- 行号全部基于 §〇 的 hash。`score.go` 在我写作期间被并发改写了两次，落地前请重新 `grep` 定位。

---

## 八、Lead 复核修正（2026-11-27，落地前必读）

作者交付后我逐条复核了这份方案。**§一至§七的根因定位和补丁粒度全部成立**，但有三处数据与实测不符，其中一处会改变缺陷 ④ 的写法。以下为实测结果，**与前面章节冲突时以本节为准**。

### 8.1 语料基数是 61 份，不是 30 份

报告库列表接口单页上限 30，作者取到的是第一页。库里**活跃报告 61 份**（另有 19 份历史软删）。

全量重查 `system.bootQemu`：

| `system.bootQemu` | 状态 | 台数 | 机型 |
| --- | --- | --- | --- |
| `1` | AVAILABLE | **15** | 全部 RMX5010（雷电） |
| `0` | AVAILABLE | **6** | 全部 RMX5010（雷电） |
| — | UNAVAILABLE | **14** | SM-S911B×5、Pixel 6×3、MI 8×2、SM-S928B×2、23078PND5G×2 |
| 无此行 | — | **26** | 字段集较老的报告 |

### 8.2 缺陷 ④ 的方向要改：`"0"` 不是干净信号，是模拟器信号

§4.4 的处理是「`UNAVAILABLE` 沉默、`"0"` 沉默、只有既非 1 也非 0 才说话」。前半对，**后半错**。

6 份 `"0"` 全部来自雷电——这恰恰说明**`"0"` 在我们的语料里只出现在模拟器上，一次都没在真机上出现过**。真机的形态是这个属性**根本不存在**（14/14 `UNAVAILABLE`）。

所以：属性存在且值为 `"0"` 这个形态本身在真机样本里没有先例，把它写成等价于「干净」正是这份文档要消除的那种缺陷形状。正确做法：

| 输入 | 处理 |
| --- | --- |
| 行不存在 | 沉默（26 份老字段集） |
| `UNAVAILABLE` | 沉默（14/14 真机） |
| `"1"` | 扣分（现状） |
| **`"0"`** | **记 gap，不扣分** —— 属性存在但值为 0，真机样本无先例 |
| 其它值 | gap `UNRECOGNISED_BOOT_FLAG` |

不扣分的理由不是「0 很干净」，而是雷电已被其它通道抓住，这里只需要留下痕迹。

### 8.3 §七 那个未验证情形，已实测

用真实报告 `c2bee523`（Pixel 6 原机，97/B，字段集 29）原文重放 `scoreEvidenceAt`，不构造 fixture：

| 场景 | value | band | 声明轴 | 声明轴 cov | gap 列表 |
| --- | --- | --- | --- | --- | --- |
| M0 现状 | 97 | B | 100 | 1.00 | 2 条 |
| **M1 四个内存字段全变不可解析** | **97** | **B** | **100** | **1.00** | **与 M0 完全相同** |
| M2 只坏 `cmaTotal` | 97 | B | 100 | 1.00 | 相同 |
| M3 只坏三个 RAM 字段 | 97 | B | 100 | 1.00 | 相同 |

结论：

1. **总分不会因为读不懂而上升**（97→97），§七 的 R7 推演成立。
2. **但 §七 预期的「覆盖率掉 1/3、`State` 停在 `insufficient`」没有发生**：声明轴 coverage 全程 1.00 不动。说明这个通道今天是**彻底无声**的，不是「变弱了」。所以 ② 的可见性**只能靠显式 gap**；任何以「coverage 会掉」为前提的验收判据都会假绿。
3. **M2 证明 `cmaTotal` 不可解析时 `foreignProfile` 分支同样不吭声**，`cmaValue` 必须与三个 RAM 字段一起改。

### 8.4 真实 Pixel 6 的内存值跟字段集有关

§2 的对照表把「真实 Pixel 6」写成 `7.44 / 7.44 / 7.44` 三连。实测同一台机器：

| 报告 | 字段集 | totalRam | physicalRam | kernelMemTotal | cmaTotal |
| --- | --- | --- | --- | --- | --- |
| `8e6d0d39` | 27 | 7.44 | 7.44 | 7.44 | 652 |
| `4adac1b1` | 27 | 7.44 | 7.44 | 7.44 | 652 |
| `c2bee523` | **29** | **8.00** | **8.00** | **7.44** | 652 |

`physicalRam` 在字段集 27→29 之间换了取值来源。影响 ② 的实现：解析逻辑不能假设单一来源，也不能假设 `physicalRam == kernelMemTotal`。

### 8.5 升不升 `/8`：不升，但触发判据写死

三条补丁未实现，`/7` 未提交，它们属于同一个未发布批次。语义上 `/7` 仍定义为「`evidenceTier` 改为验签结论 + gap 必须指名真实缺失字段」。

**升 `/8` 的判据**：三条实现完、重建后台后跑全量 61 份活跃报告，若 `(value, band, coverage, evidenceTier)` 四元组**有任何一份变化** → 升 `/8` 并逐个说明；全不变 → 保持 `/7`，并在提交信息写明「规则变了、数据未动」。

### 8.6 复核确认无误的部分

- 三条缺陷的根因位置（`hardware_facts.go` 的 `gibValue` / `cmaValue` 同形状、`score.go` 的 `structuralVirtualRead` 绕过 label、`qemuBootFlag` 只认 `"1"`）我逐个 grep 过，全部成立。
- §4.1 关于 `DeviceCollectors.kt:139` 那个 `Regex("[01]")` 白名单的判断成立，官方 APK 确实递不出 `"true"`。
- 排序 ② → ③ → ④ 我同意，理由也同意：② 是唯一一条「把设备改得更假、报告反而更好看」的路径。
- 语料影响按全量重算：**0/61**（所有 `AVAILABLE` 的内存值都是 `652 MiB` / `7.44 GiB` 这类规范格式，没有一份不可解析）。

## 九、61 份语料的字段集人口普查（作者按 §八 口径重算）

§八 给了结论。本节把它摊成逐字段的普查，因为三条补丁的判定边界全部挂在「**这个字段存在吗**」上，而字段集从 16 跨到 29 共 10 档——只看 fs=27/28 会得出完全错误的分界。

### 9.1 `system.bootQemu`：独立复算，与 §8.1 完全一致

| 取值 | 份数 | 机型 | 进入字段集 |
|---|---|---|---|
| 属性不存在 | **26** | 23078PND5G×19、MI 8×5、RMX5010×2 | **fs ≤ 25 全部如此** |
| `AVAILABLE`，值 `1` | **15** | 全部 RMX5010 | fs ≥ 26 |
| `AVAILABLE`，值 `0` | **6** | 全部 RMX5010 | fs ≥ 26 |
| `UNAVAILABLE` | **14** | SM-S911B×5、Pixel 6×3、MI 8×2、SM-S928B×2、23078PND5G×2 | fs ≥ 26 |

合计 26 + 15 + 6 + 14 = **61** ✓，与 §8.1 逐格一致。

**普查补充了一条 §8.2 没写出的机制**：`system.bootQemu` 是 **fs=26 才进字段集**的。所以「行不存在」的 26 份不是"设备不报"，而是"那一版采集根本不采这个字段"——**它是字段集事实，不是设备事实**。这正好和 §8.2 的规则对齐：

| 输入 | 处理 | 61 份里的份数 | 为什么 |
|---|---|---|---|
| 行不存在 | 沉默 | 26 | fs ≤ 25 没这个字段，不是"问了被拒" |
| `UNAVAILABLE` | 沉默 | 14 | 真机形态：属性根本没被设置 |
| `"1"` | 扣 35 分 | 15 | 现状 |
| **`"0"`** | **记 gap，不扣分** | **6** | 属性存在且为 0，真机 14/14 无先例 |
| 其它值 | gap `UNRECOGNISED_BOOT_FLAG` | 0 | — |

**这 6 份的现有判定**（改后应完全不变，只多一条 gap）：

| 报告 | fs | 现 value | 现 band | 现 cap |
|---|---|---|---|---|
| `32632a5c` | 27 | 80 | B | — |
| `77ac0fc8` | 27 | 76 | B | — |
| `e73b5d24` | 27 | 71 | D | `DECISIVE_VIRTUAL_BUILD` |
| `4a66ee08` | 27 | 71 | D | `DECISIVE_VIRTUAL_BUILD` |
| `1ba7dc95` | 27 | 71 | D | `DECISIVE_VIRTUAL_BUILD` |
| `cc48944c` | 27 | 71 | D | `DECISIVE_VIRTUAL_BUILD` |

按 §8.5 的四元组判据（`value`/`band`/`coverage`/`evidenceTier`）核对：**6 份全部不变** → 仍不升 `/8`。

### 9.2 四个内存字段：谁在哪个字段集出现

| 字段集 | 份数 | `totalRam` | `physicalRam` | `kernelMemTotal` | `cmaTotal` |
|---|---|---|---|---|---|
| 16 | 3 | GiB | **缺席** | **缺席** | **缺席** |
| 20 | 5 | GiB | **缺席** | **缺席** | **缺席** |
| 22 | 1 | GiB | GiB | GiB | **缺席** |
| 23 | 3 | GiB | GiB | GiB | **缺席** |
| 24 | 2 | GiB | GiB | GiB | MiB |
| 25 | 12 | GiB | GiB | GiB | MiB ×11 / UNAVAILABLE ×1 |
| 26 | 3 | GiB | GiB | GiB | MiB ×2 / UNAVAILABLE ×1 |
| 27 | 24 | GiB | GiB | GiB | MiB ×8 / UNAVAILABLE ×16 |
| 28 | 4 | GiB | GiB | GiB | MiB ×2 / UNAVAILABLE ×2 |
| 29 | 4 | GiB | GiB | GiB | MiB ×2 / UNAVAILABLE ×2 |

**`AVAILABLE` 但正则不匹配的：0 / 61。**（每个 `AVAILABLE` 值都逐条过了 `^([0-9]+(?:\.[0-9]+)?) GiB$` 和 `^([0-9]+) MiB$`。）

这张表对 ② 的实现有三条硬约束：

1. **`memory.physicalRam` 和 `memory.kernelMemTotal` 在 fs ≤ 20 的 8 份报告里根本不存在。**所以 §2.3 的 `if row := lookup(key); row.Status == "AVAILABLE" && ...` 那个 `Status == "AVAILABLE"` 判断是**必须的**，不是防御性代码——去掉它，`profileEvidence` 给缺席键合成的是 `NOT_ARCHIVED`，会凭空给 8 份老报告各造 2 个 gap。
2. **`memory.cmaTotal` 在 fs ≤ 23 的 12 份里不存在（fs16×3 + fs20×5 + fs22×1 + fs23×3），在 fs ≥ 25 的 22 份里是 `UNAVAILABLE`（fs25×1 + fs26×1 + fs27×16 + fs28×2 + fs29×2）；只有 fs=24 起的 33 份里出现过 `MiB` 值。**这就是 §八 8.3 说的"`foreignProfile` 不吭声"的实际分布：改 `cmaValue` 时同样不能假设行存在，也不能假设它一旦存在就一定是可读的。反过来算一遍：12（缺席）+ 22（不可读）+ 27（MiB，fs24×2 + fs25×11 + fs26×2 + fs27×8 + fs28×2 + fs29×2）= 61 ✓
3. **解析器只能判"单位"，不能判"值"。**§8.4 已经证明同一台 Pixel 6 在 fs=27 报 `7.44/7.44/7.44`、在 fs=29 报 `8.00/8.00/7.44`。如果补丁顺手加了"`physicalRam` 应该等于 `kernelMemTotal`"之类的交叉校验，fs=29 的 4 份会立刻误判。**这条通道的正确职责只有一件：这个字符串能不能按它自己声明的单位读成数。**

### 9.3 三个结构通道：③ 在真实库里的影响面

| 通道 | AVAILABLE | RESTRICTED | UNAVAILABLE | 缺席 |
|---|---|---|---|---|
| `cpu.cpuInfo` | **60** | 0 | **1** | 0 |
| `system.boardPlatform` | **58** | 0 | 0 | **3** |
| `system.virtualModules` | 18 | **14** | 0 | **29** |

（§三 §3.1 那张表是按 30 份算的，以本表为准。）

| 通道 | `structuralChannelGaps` 改后 | 说明 |
|---|---|---|
| `cpu.cpuInfo` | **1 份**多一条 `UNAVAILABLE` gap | 60/61 可读 → "读不到"是异常 |
| `system.boardPlatform` | **0 份** | 58 可读 + 3 缺席，没有 RESTRICTED/UNAVAILABLE |
| `system.virtualModules` | 不在本补丁范围 | 14 份 `RESTRICTED` 已由 `FIRMWARE_READ_DENIED` 扣 10 分 |

所以 ③ 在**真实报告库**里的影响面是 **1 / 61**，而且那 1 份（`e1d255b5`，fs=28，56/D）已被 `DECISIVE_VIRTUAL_BUILD` 压到 D，档位不变。

③ 唯一会移动的是**黄金文件**：`emulatorEvidence` 的 `system.boardPlatform` 是 `UNAVAILABLE`（在 statuses 里，`score_test.go:261`），`user10()` / `permissive()` 都从它派生（`score_variants_test.go:41-56`），所以三个 emulator golden 各多一条 gap。这是对的——那份 fixture 本来就该说"这条通道没读到"。

### 9.4 结论

| 补丁 | 61 份真实报告 impact | 黄金文件 impact | 触发 §8.5 升 `/8` 判据 |
|---|---|---|---|
| ② | **0 / 61** | 0 | 否 |
| ③ | **1 / 61**（`e1d255b5`，档位不变） | 3 个 emulator 各 +1 gap | 否（四元组不变） |
| ④ | **6 / 61**（各 +1 gap，档位不变） | 0 | 否（四元组不变） |

三条全部落地后跑全量 61 份，`(value, band, coverage, evidenceTier)` 四元组应为**逐份不变**；若出现任何一份变化，按 §8.5 升 `/8` 并逐个说明。**这是这份方案的最终验收判据，比任何单条测试都强。**
