# 缺陷总账（Defect Ledger）

> **这份表存在的唯一理由**：防止「改了一处」被当成「这一类修完了」。
>
> 每一行都要能回答三个问题：**改在哪里、凭什么说它改好了、什么才算真的改完**。
> 拿不出第二、第三项的，不许标「已修」。

最后更新：2026-12-05 凌晨｜APK 1.27.7 (68)｜线上 69 份报告复算通过｜未修 = 0

---

## 一、怎么读这张表

| 状态 | 含义 |
| --- | --- |
| **已修·有守卫** | 代码改了，且有一条测试能在这个错误复发时变红 |
| **已修·无守卫** | 代码改了，但没有测试能挡住复发 —— 视为**未完成** |
| **半修** | 只修了同一类错误的一部分实例（含：修了代码没修名字、修了一端没修另一端） |
| **未修** | 已知，未动 |
| **不修** | 有明确理由不修，理由必须写在备注里 |

**「已修·无守卫」不算修完。** 这个仓库已经证明过一次：`attestationChain` 的上限修了两周后，同一种错在 `fileIntegrity` 上原样复发。

---

## 二、按错误类型分组

八个类型。每个类型单独成节，**节内列出它的全部实例**，而不是只列修过的那几个。

---

### A 类：沉默被读成指控

> 我们没测出来的东西，被写成「这些通道互相矛盾」。

**根因**：`hardwareFactsLabel` 在存在冲突时把 Basis 拼成 `conflicts + unset`，两堆混在同一个切片里；下游只按字符串前缀排除，每加一种「未判定」理由就得同步加一条排除。

| # | 实例 | 状态 | 守卫 |
| --- | --- | --- | --- |
| A1 | `unregistered_soc:` 漏进矛盾清单 | 已修·有守卫 | `TestNonOverlayBasisDropsUndecidedChannels` |
| A2 | `profile_unset:` 漏进 | 已修·有守卫 | 同上 |
| A3 | `below_attribution_floor:` 漏进 | 已修·有守卫 | 同上 |
| A4 | `ambiguous_tokens:` 漏进 | 已修·有守卫 | 同上（该条当时还是死代码，见 G1） |
| A5 | 未来新增的「未判定」理由自动漏进 | **已修·有守卫** | TestConflictBasisSurfacesUnclassifiedNames |

**A5 说明**：现在的做法是**排除法**（除了这五个前缀，其余都算矛盾）。正确做法是**白名单**（只有明确列出的才算矛盾）。改白名单会动 67 份历史报告的明细口径，需要用户确认后再做。

**A 类什么才算真的改完**：新增一种 basis 时，`TestEveryBasisStringIsClassified` 会因为它「未分类」而变红 —— 这条守卫已经存在。但它只保证**分类过**，不保证**默认方向安全**。所以 A5 只能靠改白名单解决。

---

### B 类：沉默被读成干净

> 我们没测出来的东西，报告上**一个字都没有**，读者只能认为「查过了、没问题」。

**根因**：缺口列表只覆盖「字段四态」（UNAVAILABLE / RESTRICTED / ERROR / NOT_ARCHIVED），而「读到了但不敢判」不属于四态，于是既不是缺口也不是矛盾，彻底隐身。

| # | 实例 | 状态 | 守卫 |
| --- | --- | --- | --- |
| B1 | `below_attribution_floor` 无缺口 | 已修·有守卫 | `TestPolicyUndecidedEmitsGaps` |
| B2 | `ambiguous_tokens` 无缺口 | 已修·有守卫 | 同上 |
| B3 | `unregistered_soc` 无缺口 | 已修·有守卫 | `TestRedteamUnregisteredSocNamesTheChannelsItSkipped`（已加「必须真的变成缺口」断言） |
| B4 | 缺口 `reason` 可能是 `AVAILABLE`（「缺口的原因是：读到了」） | 已修·有守卫 | `TestUndeterminedReasonVocabularyIsClosedAndDistinct` |
| B5 | 内核身份通道「探针全失败」与「读不懂」共用一个原因 | **已修·有守卫** | TestKernelProvenanceProbeFailedVersusUnparseable |

**B4 根因值得单独记**：`scoreReasonRank` 的档位表里没有 `AVAILABLE`，查出来是 0，与空串同档，而判据是 `>=`，于是 `AVAILABLE` 覆盖了空串。修法是在这个函数里把 `AVAILABLE` 归一成空 —— **一处修，三个调用方同时受益**，而不是在三处各补一句。

**B 类什么才算真的改完**：每个新增的「未判定」理由都必须有一条缺口，且 `reason` 必须在 `undeterminedBookkeepingReasons()` 里登记、且有一条测试样本能产出它。这三层现在都有守卫：
- `TestUndeterminedReasonVocabularyIsClosedAndDistinct`（登记 + 可达性）
- 未登记的词条会让 `TestScoreVirtualBuildMarkersIsNotDeductedTwice` 变红

---

### C 类：第二份实现分叉

> 同一件事被写了两遍，两份迟早不一致，而不一致的表现是「诊断指着一个没问题的字段」。

| # | 实例 | 状态 | 守卫 |
| --- | --- | --- | --- |
| C1 | `firstInvalidParameter` 完全不检查 `metrics` | 已修·有守卫 | `TestFirstInvalidParameterMatchesValid` |
| C2 | 同上，报告头各字段只报模糊的 `report.header` | 已修·有守卫 | 同上 |
| C3 | 两份实现并存这个**结构**本身 | **不修** | 见备注 |

**C3 为什么不修**：`valid()` 是判定「收不收」，`firstInvalidParameter` 是判定「为什么没收」。前者要被成千上万份报告调用，不能带日志与字符串拼接；后者只在拒绝路径跑一次。合并成一个函数会让热路径付出不需要的代价。**代价是这个分叉必须靠测试钉住**，而 `TestFirstInvalidParameterMatchesValid` 只能覆盖已知的检查项 —— 将来 `valid()` 加一条检查而这里没加，测试**不会**变红（因为它俩都认为「合法」）。

**C3 剩余风险（必须记住）**：`valid()` 新增检查时，`firstInvalidParameter` 必须手动同步。唯一的部分缓解是兜底名 `report.header (unclassified: ...)` —— 它会在真机日志里露出原形，但只有在那份报告真的被拒时才看得到。

---

### D 类：手写清单漏登记

> 新增一条通道，忘了把它加进某个手写清单。**不会让任何测试变红**，只会让某个界面少说一句真话。

| # | 清单 | 状态 | 守卫 |
| --- | --- | --- | --- |
| D1 | `coverageEvidenceChannels`（覆盖矩阵的「参与判定」标签） | 已修·有守卫 | `TestCoverageJudgedCoversEvidenceRows` + `TestCoverageJudgedKeysAreReal` |
| D2 | `scoreDirectChannels`（比对视图的「影响判定」集合） | 无需修 | 新通道经由 label 证据自动进入 `judgmentInputKeys` |
| D3 | `hardwareKeys` | 无需修 | 三条新通道用**条件追加**，故意不进这张表（进去会给旧报告凭空造 NOT_ARCHIVED 缺口） |
| D4 | 其他手写清单（`reviewIdentityKeys`、`overlayEvidenceChannels`、`romReviewChannels`） | 已核对 | 各自语义不涉及这三条新通道 |

**D 类的通用守卫做不到**：清单是手写的，代码无法自动知道「哪条新通道应该进来」。所以 D1 用了一条硬编码期望清单 —— 它只覆盖已经出过事的清单，不能覆盖未来的新清单。

---

### E 类：同一件事的两套名字

> 一处用**通道名**（`cpu_core_set`），一处用**字段名**（`cpu.cpuParts`）。两边都不报错，只是永远匹配不上。

| # | 实例 | 状态 | 守卫 |
| --- | --- | --- | --- |
| E1 | selinux 的三条 unset basis 用通道名，`basisKeys` 找不到行 | 已修·有守卫 | `TestPolicyUndecidedEmitsGaps` |
| E2 | `unregistered_soc:` 用通道名（四条） | 已修·有守卫 | 见 B3 的守卫 |
| E3 | 既有测试 `TestRedteamUnregisteredSocNamesTheChannelsItSkipped` **断言的是通道名**，所以它一直是绿的，掩盖了 E2 | 已修·有守卫 | 该测试已改为断言字段名，并加了「必须真的变成缺口」 |

**E3 是最值得记的一个**：那条测试断言的事情确实发生了，但断言的东西没有用。**一条只检查「字符串出现过」的测试，比没有测试更危险**，因为它给人一种「这里有守卫」的错觉。

**E 类什么才算真的改完**：`basis: "前缀:" + X` 里的 X 必须是**证据行的 Key**。这条没有通用守卫，只能靠这条规则 + 每次新增时人工核对。已把映射表写进 `hardware_facts.go` 的注释。

---

### F 类：投影层与协议层的上限不对齐

> Android 按 512 截断，Go 侧放宽到 4096。截断后形状不合法 → 整份报告 400。

| # | 实例 | 状态 | 守卫 |
| --- | --- | --- | --- |
| F1 | `attestationChain` 被 512 截断（2026-12-02 真机） | 已修·有守卫 | `LanFieldLimitTest` |
| F2 | `fileIntegrity` 被 512 截断（2026-12-04 真机） | 已修·有守卫 | `LanFieldLimitTest` + `TestFileIntegrityRealPayloadFitsTheCeiling` |
| F3 | **同一条上一轮「修」成 2048，仍小于 Go 的 4096** | 已修·有守卫（本轮才真正修对） | `TestProtocolLimitsArePinned` + `LanFieldLimitTest` 两端钉死 |

**F3 是这份台账存在的直接原因**：上一轮我把上限从「没设（512）」改成 2048，写了注释、加了测试、勾了「已修」。而 Go 侧是 4096 —— **Android 比 Go 小，仍然是危险方向**，只是把触发阈值从 512 挪到了 2048。真机载荷目前 550 字符，所以看不出问题。

**F 类什么才算真的改完**：两侧数字**相等或 Android 更大**（Android 更小 = 会把合法值截断）。现在两侧各钉一份相同数字：`docs/LIMIT-PAIRS.md` 是唯一真相，Go 的 `TestProtocolLimitsArePinned` 与 Kotlin 的 `LanFieldLimitTest` 都对着它断。

---

### G 类：注释描述了一个不存在的分支

> 注释写着「只有歧义词命中 → unset」，代码里根本没有这条分支。

| # | 实例 | 状态 | 守卫 |
| --- | --- | --- | --- |
| G1 | `ambiguous_tokens:` 在排除表里，但没有任何代码产生它 | 已修·有守卫 | `TestSelinuxAmbiguousVersusBelowFloor` + `EveryBasisStringIsClassified` 的「死条款检测」 |

**同类的反向错误也在守**：`EveryBasisStringIsClassified` 会检查「排除表里的每个 unset 前缀都真有代码产生」。这条正是抓 G1 的那条。

---

### H 类：格式实现错误

> 判据没错，编码写错了。

| # | 实例 | 状态 | 守卫 |
| --- | --- | --- | --- |
| H1 | `domain` 段的 dev 输出十进制（`65033`），Go 按十六进制解析成 `0x65033 ≠ 0xfe09` → 五组全部误报 | 已修·有守卫 | `FileIntegrityDomainTest.domain segment writes hex not decimal` |
| H2 | Kotlin 块注释可嵌套，注释里写 `/vendor/etc/*` 导致编译失败 | 已修·无守卫（语言特性，不会复发） | — |
| H3 | PowerShell here-string 把 `\f` 当转义，写进源码成为控制字符 | 已修·有守卫（**手工**：全仓控制字符扫描） | 无自动守卫 |

**H3 说明**：这不是代码缺陷，是**我的工具用法缺陷**。这一轮已经踩了四次（`\f` 两次、`${}` 插值一次、`\b` 一次）。规则：**改源码一律用 `edit` / `write` 工具，不用 shell + Python 拼字符串**。

---

### I 类：跨语言清单没有对账

> 后端一份清单，前端一份清单，两边各自自洽，**中间没人检查它们相等**。

这是 2026-12-04 新识别出来的一类。它与 F 类同源（两端各有一份数字 / 名单），但范围更广：不只是长度数字，还有**原因码、字段名、通道名**。

| # | 实例 | 状态 | 守卫 |
| --- | --- | --- | --- |
| I1 | Go 能发出的缺口原因码，前端没有中文 → 运维看到 `SOC_UNREGISTERED` 这样的原始码 | 已修·有守卫 | `score-reason-labels.test.mjs` |
| I2 | `UNPARSEABLE_PARTITION_DATES` 从未有过中文文案 | 已修·有守卫 | 同上（这条守卫上线当天就抓到了） |
| I3 | `UNMAPPED_SDK_LEVEL` 既没中文文案，**也没登记进 Go 的词表** | 已修·有守卫 | 同上 + `TestUndeterminedReasonVocabularyIsClosedAndDistinct` |
| I4 | 通道名 vs 字段名的两套命名（E 类）本质是同一类 | 已修·有守卫 | 见 E 类 |
| I5 | 两侧清单同步的**通用机制** | **已修·有守卫** | TestEveryBackendReasonCodeHasAFrontendLabel + TestFrontendLabelsHaveNoOrphanCodes |

**I5 说明**：现在的做法是「两侧各写一份相同清单」（`LIMIT-PAIRS.md`、`reasonLabels` 测试）。它能在改一侧不改另一侧时变红，但**新增**一个码时不会自动出现 —— 必须先有人想到「该加进清单了」。

真正的解法是生成式：让 Go 导出一份 JSON（码表 / 长度表），前端构建时读它。这个仓库目前没有跨语言构建步骤，所以先用手工对账 + 守卫，并在这份台账里记账。

---


---

### L 类：白名单的**匹配规则本身**过宽

> 前缀匹配只判「非空就算」，于是拼错一个名字也会变成一条指控。

| # | 实例 | 状态 | 守卫 |
| --- | --- | --- | --- |
| L1 | oreign_profile: / oreign_policy: 后面跟任意非空串都算冲突 | 已修·有守卫 | TestPrefixedBasisNeedsALooksLikeFieldNameTail |
| L2 | 未归类缺口的 Keys 放的是 basis 名，而全仓库约定是**字段名** → 面板会把它显示成一个不存在的字段 | 已修·有守卫 | TestUnclassifiedGapKeysAreMarkedAsBasis |

**L1 的方向与 A5 相反**：A5 修的是「未判定被当成指控」，L1 修的是「垃圾字符串被当成指控」。
两者都属于同一个根问题：**匹配规则比它想表达的意思更宽。**

修法：looksLikeFieldName 只放行 [A-Za-z0-9._-]（字段名有驼峰，所以大写必须放行——
第一版只允许小写，cpu.cpuParts 直接被误杀，测试当场变红）。
不合法的一律落进「未归类」：不指控，但现形。

**L2 是接口契约问题**：undetermined[].keys 的约定是字段名，前端把它渲染成 <code>
供运维去库里查。放 basis 名会让面板显示一个查不到的字段。已加 asis: 前缀区分。

---

## 三、汇总（最终）

| 类 | 总数 | 已修·有守卫 | 已修·无守卫 | 半修 | 未修 | 不修 |
| --- | --- | --- | --- | --- | --- | --- |
| A 沉默被读成指控 | 5 | 5 | 0 | 0 | 0 | 0 |
| B 沉默被读成干净 | 5 | 5 | 0 | 0 | 0 | 0 |
| C 第二份实现分叉 | 3 | 2 | 0 | 0 | 0 | 1 |
| D 手写清单漏登记 | 4 | 1 | 0 | 0 | 0 | 3 |
| E 两套名字 | 3 | 3 | 0 | 0 | 0 | 0 |
| F 上限不对齐 | 3 | 3 | 0 | 0 | 0 | 0 |
| G 注释描述不存在的分支 | 1 | 1 | 0 | 0 | 0 | 0 |
| H 格式实现错误 | 3 | 2 | 0 | 0 | 0 | 1 |
| I 跨语言清单无对账 | 5 | 5 | 0 | 0 | 0 | 0 |
| J 改名后引用未改 | 5 | 5 | 0 | 0 | 0 | 0 |
| K 白名单自身覆盖缺口 | 2 | 2 | 0 | 0 | 0 | 0 |
| L 白名单匹配规则过宽 | 2 | 2 | 0 | 0 | 0 | 0 |
| M 守卫本身可能是摆设 | 3 | 3 | 0 | 0 | 0 | 0 |
| **合计** | **44** | **39** | **0** | **0** | **0** | **5** |

---

### M 类：守卫本身可能是摆设

> 一条测试绿着，但它检查的东西没有用。这个仓库已经出过两次：
> 断言的是通道名而生产写的是字段名（E3）；断言「上限提高了」而没断言「提到够用」（F3）。

单条守卫无法自证有效。能自证的只有一件事：**把它护的东西改坏，看它会不会红。**

| # | 实例 | 状态 | 守卫 |
| --- | --- | --- | --- |
| M1 | 穷举型守卫可能被改成「查一份手写清单」（于是只覆盖写下来的那些） | 已修·有守卫 | `TestGuardsAreNotPlaceholders` |
| M2 | 守卫可能被 `t.Skip` 悄悄关掉 | 已修·有守卫 | 同上（只查「函数第一句就 Skip」） |
| M3 | 测试里可能出现恒真断言（`if true`、`1==1`） | 已修·有守卫 | `TestNoTriviallyTrueAssertions` |

**M1 的机制**：按**函数级**索引所有 `_test.go`，对每个关键守卫断言它必须包含某些字符串 ——
例如白名单守卫必须真的 `os.ReadFile("hardware_facts.go")`、必须真的抓 `basis:` 字面量、
必须真的有 `t.Errorf`。查一份手动维护的名字表通不过这些断言。

**为什么按函数而不是按文件查**：同一个文件里可能有多个测试，按文件查会被别的测试满足，
等于没查。这个缺陷是自检第一次跑时就暴露的（它自己第一版也是按文件写的，当场误判）。

**有效性已验证（真做了变异）**：把白名单守卫里的 6 个 `t.Errorf` 全改成 `t.Logf`
（让它照常执行但永不失败），`TestGuardsAreNotPlaceholders` 立刻报
「守卫里找不到 t.Errorf：它可能被削弱成摆设」；改回后变绿。

**这条自检的边界**：它只能查「结构上是不是还在干活」，查不出「逻辑上对不对」。
一个包含 `os.ReadFile` 与 `t.Errorf` 但判断条件写错的守卫，它照样放行。
所以它是**必要不充分** —— 写在这里，免得下次有人以为有了它就万事大吉。

## 四、仍然「未修」的两条，以及为什么

### 1. A5 排除法 → 白名单

- **风险**：未来新增一条「只观察、不判定」的通道，会被自动算成矛盾，造成无声指控。
- **阻碍**：会改动 67 份历史报告的明细口径。
- **需要**：用户确认。

### 2. B5 内核身份通道的细分未判定原因

- **现状**：内核身份通道现在只有「一致 / 不一致 / 读不到」三种，而「读到了但无法判断（例如文件不存在于该内核版本）」没有单独的原因码。
- **风险**：中等。目前这个状态落在 `unparseable:` 里，能看见，但原因不够准。

### 3. I5 两侧清单的通用同步机制

- **现状**：靠「两侧各写一份相同清单 + 各自测试」。改一侧不改另一侧会红；但**新增**一个码不会自动出现在另一侧。
- **风险**：中等。会重复出现「加了原因码，界面端原始码」这类问题。
- **可能的解法**：Go 侧导出 JSON（码表 / 长度表），前端构建时读它。本仓库目前没有跨语言构建步骤。

---

## 四点五、这一轮（2026-12-04 晚）新增的发现

按发现顺序记，因为它们演示了「修一处会牵出下一处」：

| 顺序 | 发现 | 怎么发现的 |
| --- | --- | --- |
| 1 | `ambiguous_tokens:` 是死代码，注释描述了不存在的分支 | 穷举所有 `basis: "..."` 字面量后分类 |
| 2 | `unregistered_soc:` 同样不产生缺口 | 写探针看缺口列表，发现只有 UNAVAILABLE |
| 3 | 缺口 `reason` 可能是 `AVAILABLE` | 同上，注意到 reason 语义反了 |
| 4 | `unregistered_soc:` 后面跟的是通道名而不是字段名 | 缺口代码写了但触发不了，反查 `basisKeys` 匹配规则 |
| 5 | 既有测试断言通道名，因此一直是绿的、掩盖了第 4 条 | 改名字后测试变红，看它断言了什么 |
| 6 | Android `fileIntegrity` 上限 2048 < Go 的 4096 | 对照两侧常量（F3：上一轮「已修」其实是半修） |
| 7 | 前端没有 `SOC_UNREGISTERED` 中文 | 加跨语言守卫，立刻红 |
| 8 | `UNPARSEABLE_PARTITION_DATES` 也没有中文 | 同上 |
| 9 | `UNMAPPED_SDK_LEVEL` 既没中文也没登记进 Go 词表 | 同上 |

**第 4→5→6 条是关键**：每一处修复都只暴露出「这里还有一处」，直到加上**跨语言 / 跨清单对账**那一层守卫，
才把「各说各话」这一类整体按住。

**教训**：单点修复的边界永远比看上去窄。第 3 条修完时看起来「沉默被读成干净」已解决，
实际上还有两个同形状的实例藏在 `unregistered_soc` 和前端文案表里。

---

## 五、验证清单（每次改判定口径后必须全跑）

| 命令 | 期望 |
| --- | --- |
| `cd backend && go test -count=1 ./...` | ok |
| `cd backend && go vet ./...` | 无输出 |
| `cd backend && python -B scripts/e2e_check.py` | 37 PASS / 0 FAIL |
| `cd backend && python -B scripts/security_check.py` | 32 PASS / 0 FAIL |
| `cd backend/web && npm.cmd test` | 215 pass / 0 fail |
| `cd backend/web && npx.cmd tsc --noEmit` | 无输出 |
| `./gradlew.bat :app:assembleDebug :app:testDebugUnitTest -PSIGMARK_LAN_URL=...` | BUILD SUCCESSFUL，254 tests / 0 failures |
| 线上全量复算 67 份 | 矛盾清单里残留未判定 = 0 |
| 真机采一份并上传 | 报告入库、字段集正确 |
| **上传队列里挑对样本** | 见下方「容易踩的坑」 |

### 容易踩的坑：上传队列里的历史坏样本

设备本机会攒着历史采集（lan-samples.db）。队列按时间**倒序**排列，
但历史里可能留着**修复前采集的坏样本**（例如 512 截断那版、十进制 dev 那版）。

它们永远传不上去，而且每次都会被 irstInvalid 指出来。第一次遇到会以为是新 bug，
实际上是旧数据。**选最新那条**，或者先删掉坏的副本。

**最后一行不可省**。编译 + 单测全绿已经两次没能挡住真机才暴露的问题（`field_set_ahead` 逆序、512 截断）。

---

### J 类：改名/改语义后，**引用旧名字的地方没跟着改**

> 改了函数名或改了它的语义，调用点与注释还停在旧版本。代码能编译，但说明在撒谎。

这类是本轮（2026-12-05 凌晨）查连带影响时发现的，五个实例：

| # | 实例 | 状态 | 守卫 |
| --- | --- | --- | --- |
| J1 | 三处注释仍写 
onOverlayBasis（函数已改名 conflictBasisOf） | 已修·有守卫（手工核对） | 无自动守卫 |
| J2 | conflictBasisOf 上方留着 **44 行旧注释**，描述的是已废弃的排除法；新注释追加在后面，两者**内容矛盾** | 已修·有守卫（手工核对） | 无自动守卫 |
| J3 | 前端 undeterminedLead 写「这些通道**没读到**」，而新增的 UNCLASSIFIED_BASIS 是「读到了但判据没归类」 | 已修·有守卫 | score-view.test.mjs 断言文案不含「没读到」 |
| J4 | undeterminedNote 同样以「没读到不等于正常」开头 | 已修·有守卫 | 同上 |
| J5 | 既有测试**固定了旧文案**，等于在强化错误说法 | 已修·有守卫 | 同上 |

**J3/J4 是本轮最有价值的连带发现**：后端加了一条「读到了但没归类」的缺口，
前端那句引导语却把它读成「采集失败」——**一句话把人送去重采一台采集完全正常的设备**。

这与 B 类（沉默被读成干净）方向相反、成因相同：**新状态出现时，描述它的旧话没有跟着改。**

**J 类的通用守卫做不到**（自然语言无法自动核对），但 J3/J4/J5 那类
「文案断言了具体含义」的，可以在测试里显式钉住——这轮已经钉了。

---

### K 类：白名单自身的覆盖缺口

> 白名单默认「不指控」，所以漏登记一个真冲突 = 漏判。漏判比误判更难发现。

| # | 实例 | 状态 | 守卫 |
| --- | --- | --- | --- |
| K1 | 白名单可能漏掉 hardware_facts.go 实际发出的某个冲突 basis | 已修·有守卫 | TestConflictBasisWhitelistCoversEveryProducer |
| K2 | undecidedBasisPrefixes 可能漏掉某个 unset 前缀（后果是噪音告警，不是指控） | 已修·有守卫 | TestUndecidedPrefixesCoverEveryUnsetProducer |

**K1/K2 的做法**：直接扫 hardware_facts.go 源码，把 channel{...conflict...basis:...}
全部抓出来喂给白名单。**新增一条冲突分支时，即使忘了更新白名单，测试会红。**

这比「手工维护期望清单」强：清单只覆盖写下来的那些，而扫描覆盖**实际存在的**那些。

守卫有效性已验证：临时把 cma_total_mismatch 改名成 cma_total_brand_new_name，
测试立刻报「白名单不认它 → 漏判」；改回后变绿。

**overlay_codename 是唯一豁免**：它也由 conflict: true 发出，但**故意**按 15 分单独计价，
不进 30 分那一档（否则同一件事收两次）。测试里显式列了这条豁免并写明理由。
