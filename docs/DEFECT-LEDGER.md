# 缺陷总账（Defect Ledger）

> **这份表存在的唯一理由**：防止「改了一处」被当成「这一类修完了」。
>
> 每一行都要能回答三个问题：**改在哪里、凭什么说它改好了、什么才算真的改完**。
> 拿不出第二、第三项的，不许标「已修」。

最后更新：2026-12-08 凌晨｜APK **1.28.2 (73)**｜线上 77 份报告**离线重放**通过（新增 I6 改判 1 份的分值，band 未动；新增两条 overlay 缺口原因码，不改分数）｜未修 = 0（R1 已修：两侧都是已登记机型时扣 10 分、不压档；表里认不出的代号只报缺口）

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

按错误类型分组。每个类型单独成节，**节内列出它的全部实例**，而不是只列修过的那几个。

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
| B6 | overlay 路径通道在三种「没核成」的形状下**一个字都不说**：只有一条可读路径、该行没读到、证据串被截断 | **已修·有守卫** | `TestOverlayEvidenceGapNamesAnUncorroboratedChannel` / `…NamesTruncatedEvidence` / `…UsesTheFieldState`，反向由 `…IsSilentWhenPathsAgree` 与 `…IsSilentWhenTheRowNeverExisted` 钉住 |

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
| I6 | App 侧 `DevicePosture` 把 overlay 的 `conflict:` 标成 REVIEW，服务端账本一分不扣 —— 同一件事，两个面给两个结论 | **已修·有守卫** | `TestOverlayPathConflictPricesReadableDisagreement` + `TestOverlayPathConflictIsFreeOnAConsistentImage` |

**I6 的形状与本类其它条目略有不同**：不是两份「清单」不一致，而是两份**结论**不一致 —— 一台机器在本机提示上写着「镜像内多条路径给出的代号不一致，先核对改机/移植 ROM」，服务端却给它 100/A「一致」。这种不一致比清单漂移更难发现，因为两个面各自都自洽，没人会同时看两处。

发现路径：问「这台伪装机身上哪条痕迹是属性改不掉的」时，逐字段过了一遍 `conflict:rro:lemonadep!=product_dir:ym`，才发现它从来没进过账本。修法与守卫见 [SECURITY-SCORE.md](SECURITY-SCORE.md) §2.3；`unknown` 不计价这条边界由 `TestOverlayPathConflictDoesNotPriceUnreadablePaths` 钉住（那是 P1 的错误形状）。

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

---

### N 类：验证方法自身在骗人（自证性缺陷）

> 结论正确，但证据是循环的；或者验证脚本本身坏了，输出一个「看起来通过」的结果。

| # | 实例 | 状态 | 守卫 |
| --- | --- | --- | --- |
| N1 | 「线上 band 分布不变」是**自己算再跟自己比**，没有独立来源（/api/admin/summary 不含 band 分布） | 已修·有方法 | 见下文「独立证据三件套」 |
| N2 | A/B 探针从 
eport.parameters 取参数，而列表接口**不含该字段** → 拿到空数组，70 份全判成 ?，差点宣布「没改坏」 | 已修·有方法 | 同上第 3 条 |
| N3 | 探针硬编码 capturedAt，没用报告里的真实值 | 已修 | 同上 |
| N4 | psql 输出带 BOM，JSON 解析失败；且 Python here-string 三次吃掉 Go 转义 | 已修·有方法 | 用 edit/write 改源码；管道输出必须 utf-8-sig 读取 |
| N5 | 「红队赢没赢」只写在文档里，没有可执行的判据 → 每次改完 ROM 靠肉眼读判定 | **已修·有守卫** | `backend/scripts/redteam_check.ps1`（`-Expect caught/clean`，不符退出码 1；两条分支都反证过） |

**独立证据三件套**（缺一不可）：

1. **改动前提交的 golden 快照** —— git diff <改动前提交> HEAD -- testdata/。
   它由旧代码生成、已入库，新代码必须逐字段复现它。这是唯一「旧代码当裁判」的证据。
2. **旧代码二进制跑同一输入** —— git worktree add <dir> <改动前提交>，把同一批原始参数
   分别喂给新旧两版，逐份对比 band/value/缺口。参数必须从**数据库 ody->'parameters'** 取，
   不能从列表接口取（那里没有这个字段）。
3. **线上 API 快照** —— 只作三方对照，**不能当作独立证据**：它和被测代码是同一套逻辑。

**N2 是本轮最值得记的一条**：探针输出的「旧=新=全 ?」看起来是完美的一致，
实际上两边都没读到数据。**一个把输入读空的探针，会让任何改动都「验证通过」。**

**这类缺陷的检测方式**：先核对输出**是否落在合理区间**（线上明明是 D52/B14/A2/?2，
探针给出全 ? 就该立刻怀疑工具），再看「新旧是否一致」。顺序反了就会被骗。

---

## 三点五、修复是否真的生效：行为差异对照（2026-12-05）

「测试全绿」只能证明我写下的断言成立。要证明**缺陷真的修了**，必须把
**原本会触发缺陷的那类输入**喂给新旧两版，看判定行为有没有变。

做法：git worktree 检出改动前提交 936406a，两版各有相同的探针（临时文件，用完即删），
跑同一批**构造的病态 basis**。真实报告里诚实设备不会带垃圾 basis，
所以「真实数据结论不变」证明不了修好了——只能证明没改坏。

| # | 输入 basis | 旧版判为矛盾 | 新版判为矛盾 | 新版未归类告警 | 说明 |
| --- | --- | --- | --- | --- | --- |
| 1 | 只有 
am_dispersion gpu_family | 2 条 | 2 条 | — | **不变**（正确的真冲突） |
| 2 | 1 条真冲突 + 5 条未判定 | **6 条** | **1 条** | — | A 类：未判定不再被指控 |
| 3 | 只有 2 条未判定 | **2 条** | 0 | — | A 类：不指控也不告警 |
| 4 | 拼错的 mystery_channel | **判为矛盾** | 0 | **2 条** | L 类 + 白名单配套：不指控但现形 |
| 5 | oreign_profile:any garbage 等 | **3 条** | 1 条 | **2 条** | L 类：匹配收紧 |
| 6 | overlay_codename + 真冲突 | 1 条 | 1 条 | — | **不变**（overlay 单独计价） |

**两处「不变」和第 2/3/4/5 处的「变了」一样重要**：

- 第 1 组若也变了 → 「真冲突也不指控」是灾难；
- 第 6 组若也变了 → overlay_codename 被重复计价，违反 R2。

**「只有该变的才变」是修复；「全都变了」是另一种破坏。**

这套对照的定位：它证明的是**行为**（同一输入两版怎么判），不是**正确性**
（判得对不对最终仍要真机与对抗验证）。

---

## 六、收尾验收（2026-12-05 13:52）

### 1. 三个从未在生产出现的原因码：已端到端验证

用真实报告 body 作模板，构造三份合成报告（改 socModel 与 selinuxVendorEvidence），
走完整上传链路（每份单独领挑战值），然后在 /device-profile 里读回：

| 合成用例 | 期望原因码 | 线上实际 |
| --- | --- | --- |
| 声明 exynos9999（未登记） | SOC_UNREGISTERED | ✅ e779c8e |
| 声明 sm8550，策略 exynos=3 | BELOW_ATTRIBUTION_FLOOR | ✅ 804f56b |
| 声明 sm8550，策略 mali=7 | AMBIGUOUS_POLICY_TOKENS | ✅ 86cd5c0e |

三份已移入回收站（合成批次按 AGENTS 规则 9 清理），活跃报告恢复 70 份。

**这一步补的是之前最大的缺口**：这三个码此前只有单元测试覆盖，
真机上从未出现过——「只有测试能产出它」等于没有端到端证据。

### 2. 真机端到端：通过

APK 1.27.8 (69) 在 OnePlus NE2213 上采集并上传：

`
报告 715ab81d | 字段集 34 | server-issued | 已绑定资产
判定 D / 79 | 压档 DECISIVE_KERNEL_PROJECTION
缺口：declaration UNAVAILABLE / behavior RESTRICTED / behavior UNAVAILABLE
`

### 3. 全量回归：全绿

| 项 | 结果 |
| --- | --- |
| Go 单测（含 golden） | ok |
| go vet | 干净 |
| e2e_check | 37 PASS / 0 FAIL |
| security_check | 32 PASS / 0 FAIL |
| Web 单测 | 218 pass / 0 fail |
| Web tsc | 干净 |
| App 单测 | 255 / 0 |

### 4. 仍未验证的（诚实清单）

1. **「判得对不对」没有独立标准。** 上面证明的是「行为按预期变了」与「端到端跑通」，
   不是「新判断在对抗条件下仍然正确」。后者需要红方配合做对抗验证。
2. **诚实基准缺失。** 库里全是改装机样本，没有一台未改装设备作对照。
3. **T2–T4 策略文件、inode 域交叉校验**未实现（属后续阶段，非缺陷）。
---

### P 类：锚点盲区（fixture 缺行，误报在测试里不可见）

> 规则在 golden fixture 上从不触发，因为 fixture 里没有那一行；而**线上每一份报告都有**。
> 于是一条 100% 误报的规则，在全部测试里都是绿的。

这一类的发现者是 **v1.6 交付项 1（诚实基准集）**——它第一次跑就抓出两条。

| # | 实例 | 状态 | 守卫 |
| --- | --- | --- | --- |
| P1 | `FIRMWARE_READ_DENIED` 的 `system.virtualModules` 分支：注释断言「真机 /sys/module 普通 App 可列」，实测原版 Pixel 6 上 `untrusted_app` 被 SELinux 拒绝 | 已修·有守卫 | `TestFirmwareReadDeniedOnEitherChannelLeavesATrace` + `TestScoreDopingsAreLive` |
| P2 | `DECLARATION_TIMELINE_INVERSION` 的容差只有 1 天；原版 Pixel 6 上「补丁 2024-09-05 晚于编译 2024-08-15」差 21 天，被当成时间线矛盾 | 已修·有守卫 | `TestScoreDeclarationTimelineWindow`（含两台真机的实测值） |

#### P1 的证据链

```
$ adb shell ls -ldZ /sys/module
drwxr-xr-x 371 root root u:object_r:sysfs:s0        ← DAC 644，人人可读

$ adb shell run-as com.sigmark.app ls /sys/module
ls: /sys/module: Permission denied                  ← SELinux 拒绝 untrusted_app
```

设备：原版 Pixel 6（`oriole`，`AP2A.240905.003.F1`，真 Google 签名）。

线上统计（修复前）：**61 / 71 份**报告的 `virtualModules` 都是 `RESTRICTED`。
也就是说这条 10 分扣分**给每一台设备都在扣，包括诚实的原版机**。

修法：删除该分支。`dmiIdentity` 保留——它在全部 61 份里都是 `AVAILABLE`
（没有 DMI 表是原厂机的正常状态，App 记 AVAILABLE；「有表但拒绝读」才是可疑）。
删后 `TestScoreDopingsAreLive` 立刻报「该扣分在所有锚点上都是惰性的」，
把探针改成 `dmiIdentity` 后才恢复——这条守卫按设计工作了。

#### P2 的证据链

原版 Pixel 6 实测：

| 属性 | 值 |
| --- | --- |
| `ro.build.date.utc` | 2024-08-15（**编译**时间） |
| `ro.build.version.security_patch` | 2024-09-05（**补丁**级别） |
| `ro.build.id` | `AP2A.240905.003.F1` ← ID 里的 240905 就是补丁日期 |

**build id 取的是发布的补丁级别，`ro.build.date` 取的是编译时间**，
三周差是 Google 的正常发布节奏，而且 id 与补丁日期互相印证。

修法：容差 1 天 → 90 天。**这是 n=1 校准**：90 天必须明显大于已知最大合法值（21 天）、
明显小于已知伪装值（约 700 天）。再拿到 2–3 台不同厂商的原厂样本后必须重看。
这条限制写在常量注释里，因为下一次改动的理由就在那里。

#### 修复后的实测影响（72 份活跃报告）

| 指标 | 修复前 | 修复后 |
| --- | --- | --- |
| band A | 2 | **7** |
| band B | 14 | **9** |
| band D | 52 | 54 |
| 带 `FIRMWARE_READ_DENIED` | 61 | **0** |

精确归因：把误报的 10 分加回去，**6 份**报告会从 B 跨回 A
（现值 82/88，加 10 得 92/98）。这 6 台机器一直因为一条误报被判「不足以信任」。

#### P 类的通用教训

**fixture 是样本，不是值域。** `TestScoreDopingsAreLive` 早就用三个形状不同的锚点
防「规则不可达」，但它防不住「规则在锚点上可达、在线上必然误报」。
两者的差别就是 **fixture 里有没有那一行**。

补法不是再加锚点，而是**诚实基准**：一个已知该判 A 的真实设备，
把「规则在真机上到底怎么走」变成可测的事实。

---

### P 类追加（2026-12-07 第二轮）：P3 overlay 文件名正则

| # | 实例 | 状态 | 守卫 |
| --- | --- | --- | --- |
| P3 | `overlayDeviceCodename` 的三条正则硬要求 `_user__`，而现代 AOSP 的文件名是 `<target>__<codename>__auto_generated_rro_<partition>.apk` | 已修·有守卫 | `overlayCodenameAcceptsTheModernAospNameWithoutUserSegment` |

#### 证据链

原版 Pixel 6（Android 14）`run-as` 实测的真实文件名：

```
/vendor/overlay/DMService__oriole__auto_generated_rro_vendor.apk
/product/overlay/AccessibilityMenu__oriole__auto_generated_rro_product.apk
/product/overlay/CompanionDeviceManager__nosdcard__auto_generated_characteristics_rro.apk
```

旧正则要求 `<codename>_user__auto_generated_rro`，实际是 `<codename>__auto_generated_rro`
——**双下划线、没有 `_user`**。于是：

| 设备 | 修复前 | 修复后 |
| --- | --- | --- |
| 原版 Pixel 6 | `UNAVAILABLE` / `NOT_REPORTED` | **`AVAILABLE` `oriole`** |
| 原版 evidence | 空 | `rro:oriole / vendor_dir:oriole / product_dir:oriole / sku:gb7n6` |

修复后三条路径（maps / vendor_dir / product_dir）全部命中。

#### 为什么这条比 P1/P2 更值得记

它的方向是**反的**：诚实设备上永远沉默，伪装设备上靠 `maps` 里的 idmap 反而能说话。
一条「只在可疑设备上出声」的通道，看着像在工作，实际上把「没读到」当成了「没问题」。
这正是仓库里那条原则的反例——**沉默可以，无声不行**：原版机的沉默被记成了 NOT_REPORTED
（一个缺口），但那个缺口被当成正常状态读了很久。

#### 教训

`_user` 是 Android 8–11 时代的命名。三条正则都抄了同一个过时样本，
所以三条一起错、一起沉默，互相之间没有交叉验证。
**同一个假设被复制到三处，不会互相校验，只会一起错。**

修复方式：`(?:_user)?` 让新旧命名都接受，codename 组改成非贪婪 `{2,32}?`
以免把 `_user` 吞进 codename。老命名有独立断言（`corot` 用例）保证不回归。

---

### P 类追加（2026-12-08 第三轮）：P4 我自己在上一轮写错的普查与上界

> 这一节记的是**文档与注释层面的错误**，但它比代码错误更值得记：它让「这条通道有多危险」
> 这个结论错了两次，而两次都写进了文档和测试注释。

| # | 实例 | 状态 | 守卫 |
| --- | --- | --- | --- |
| P4a | 普查把 `conflict:` 行里的通道名也数成「路径」，于是 1 份冲突报告被算成「4 条可读路径」，并据此写下「62 份里绝大多数路径值正是 `unknown`」 | 已修·有守卫 | 普查 SQL 先剥 `conflict:` 行（[SECURITY-SCORE.md](SECURITY-SCORE.md) §2.3 收录了可复跑的那一条） |
| P4b | 注释与文档写「这条通道**绝不可能**把设备推进 C/D」 | 已修·有守卫 | `TestOverlayPathConflictCanTipAnAlreadyDeductedDevice`（B→C，恰好 6 分） |
| P4c | 上一轮把「30 份报告没法核」说成「此前账本一个字都没说」——话对，但没给出**可复跑的查询**，读者只能信我 | 已修·有守卫 | `TestOverlayEvidenceGapNamesAnUncorroboratedChannel` + `score_replay_offline_test.go` 的输出里带 `gaps` |
| P4d | 环境闸门的缺口无条件是 `overlayEvidence + bootQemu` 两个键，而 `overlayEvidence` 自字段集 25 起就存在 → 一份 fs=25 的报告被两个轴分别说成「读了但没法比对」和「这条通道不存在」 | 已修·有守卫 | `TestFieldSetGateJudgesNeitherDirectionOfTheEnvironmentBelow26`（fs=25 断言点名里**不含** overlayEvidence，fs=24 含） |

#### P4a 的现场

```sql
-- 错的写法：conflict:rro:lemonadep!=product_dir:ym 会被这条正则数出两个通道名
select count(*) from regexp_matches(value, '(?:rro|idmap|vendor_dir|...):([a-z0-9_,]+)', 'g')
```

一份只有「1 条可读路径 + 1 条冲突行」的报告因此显示成 `readable_paths=4`。结论被带偏成
「语料里路径值大量是 unknown」——而真相相反：**44 份有三条以上可读路径**，只有 18 份只读到一条。
错误的普查数字一旦写进文档，下一次判断就会拿它当依据。

#### P4b 的现场

上一版注释原文：「它**绝不可能**独自把设备推进 C/D——而误报率的分母正是 C/D。」
这句话对**其余干净**的设备成立，对一台已经因为别的通道扣到 72/B 的设备**不成立**：
那 6 分是叠加的，72 − 6 = 66 → C。修法不是改代码，而是**改结论的措辞**，并补一条钉住
叠加效应的测试（它就是那份 fixture）。教训：**「单独不可能」与「叠加后不可能」是两个命题**，
写前者时用后者的口气，等于给了读者一个假保证。

#### P4c 的现场

「30 份报告此前完全沉默」这句话本身是对的（缺口确实是本轮才有的），但它此前只写在注释里，
而注释不是证据。现在它有两个可复跑的出口：一条断言（`TestOverlayEvidenceGapNamesAnUncorroboratedChannel`）
和一条带 `gaps` 字段的离线重放输出（`replay-gaps.json` 里 `uncorroborated=18 / unavailable=12`）。

### R 类：红队已证实、蓝队尚未补的（未修）

> 这一类不是「代码写错了」，而是**红队用一台真机证明了某个判定根本不存在**。
> 每一条都要带实测证据与「补它需要什么」，否则下一次会以为它已经被考虑过。

| # | 实例 | 状态 | 证据 |
| --- | --- | --- | --- |
| R1 | **型号 ↔ 代号 曾经没有交叉校验（2026-12-08 已修）**：自定义机报 `system.model=NE2213`（一加 10 Pro）却报 `system.device=lemonadep`（一加 9 Pro），三对同义读数各自自洽，于是零扣分 | **已修·有守卫** | 报告 `e5f42e59`（1.28.2）：`identity_conflict` 不命中（model↔propertyModel、device↔propertyDevice、sku↔hardwareSku 全一致）；`hardware_declaration_conflict` 只按 SoC 画像比（SM8450 的核集/GPU 都对得上）；overlay 通道比的是「声明代号 vs 镜像路径」，两边都是 `lemonadep` |

**R1 为什么值得记**：它现在是**最便宜的洗白路径**——只要把 `device` / `propertyDevice` 抄成同族另一台机器的代号，
所有既有通道都不会说话；而真实机型（`model`）本来就是公开信息，红队没有理由改错它。

**已修（2026-12-08）：两档口径——矛盾扣 10 分，认不出只报缺口。**
`model_codenames.go` 拿一张**故意很小**的 `型号 → 代号` 表做单向判据：
表里有这个型号、且实测代号不在允许集合里 → 报一条 `MODEL_CODENAME_MISMATCH` **缺口**；
表里没这个型号、或任一侧读不到 → **一个字都不说**。

为什么不做成扣分（这是刻意的）：表覆盖不全，且二手机/工程机存在同型号多代号；用一张不全的表扣分，
就是把「我们没登记」当成「设备有问题」——P1 那个错误的翻版。缺口不改变 band/value，
语料实测：**20 份报告新增这条缺口，0 份判定变化**。

表目前 4 条（Pixel 6 `oriole` 是 `verified`，其余三条 `public`；`TestModelCodenameTableStaysSmallAndSourced`
卡住「不超过 12 条 + 每条必须标注证据档 + 至少一条 verified」）。

守卫：`TestModelCodenameMismatchIsAGapNotAPenalty`（出声且不进账本）、`…SilentWhenCodenamesAgree`、
`…SilentForUnknownModels`（**这条是命门**：不认识不等于可疑）、`…SilentWhenOneSideIsMissing`。

**还差的一半**：① 表扩到能覆盖第二家 OEM（需要设备来证伪）；② 若标定后确认误报为零，
再考虑给它分值（届时必须同时改 docs/SECURITY-SCORE.md 的契约表与
`TestScoreDeductionTableMatchesTheDocumentedContract`）；③ 同一张表还能顺手补 overlay 的 `product_dir`
（见本地 RED-TEAM 文档 §4.4）。

**当初为什么先只做缺口**：手抄一张不知道全不全的表去定 10 分，就是「单厂商证据」那个毛病再犯一次。
现在先让它以**零成本的方式**现形，等第二台 OEM 设备到手再谈定分。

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
| N 验证方法自身在骗人 | 4 | 4 | 0 | 0 | 0 | 0 |
| P 锚点盲区（fixture 缺行 / 过时命名） | 3 | 3 | 0 | 0 | 0 | 0 |
| **合计** | **51** | **46** | **0** | **0** | **0** | **5** |

---


---

## 盲区清单（2026-12-08 夜，由 `blindspot_sweep.ps1` 产出）

扫法：对每份报告逐个字段换成「同族但不同的合理值」，看判定有没有变化。沉默 = 没人发现。
**沉默 ≠ 无害**：它只说明现在没有判据在看这个字段。

实测（5 份在库报告）：**179 个字段在 ≥2 份报告上沉默**，5/5 全沉默的包含
`system.buildId`、`system.brand`、`system.type`、`runtime.glesProbeResult`、`media.*`、
`cellular.*`、`display.densityDpi`、`environment.captureLocationAccess`。

| # | 缺陷 | 状态 |
| --- | --- | --- |
| BL1 | **读不到没人说话**：`buildId` / `brand` / `type` / `board` / `product` / `cpu.hardware` 在档但读不到时，判定文档里一个字都没有（rom-review 有 target-silent，但那是另一个端点，判定文档看不到） | **已修·有守卫**（`identity_coverage.go`，0 分只记缺口；三条沉默边界：不在档 / 可读 / 已被点名） |
| BL2 | **改值没人发现**：`buildId` / `brand` / `type` 改成另一个合理值，判定完全不动 | **半修·有守卫**：`buildId` 已补「构建号里的代号 ↔ 声明代号」自洽判据（`buildid_codename.go`，10 分不压档，不需要基线）；`brand`/`type` 仍要基线，等有可信样本 |
| BL3 | `cpu.hardware` / `system.board` / `system.product` 抄成别的机型零成本（identity 三对只比 model/device/sku） | **半修·有守卫**：`system.product` 已补「product 是另一台已登记机型的代号 → 扣 10 分」（`board_product_codename.go`）。**`board` 刻意不比**——MI 8 的 `board=sdm845` 是 SoC 名不是代号，第一版把它拉进来，诚实机立刻多一条噪音，golden 红了才发现。`cpu.hardware` 也已补（`hardware_codename.go`，只认「另一台已登记机型的代号」，平台名 qcom/mtk/exynos 沉默——实测库里 3/5 报告的 hardware 是平台名，直接比 device 会误报） |

B1 的语料实测：**缺口 0 变化、判定 0 变化**——现有 5 份报告里这六个字段要么有值、要么整行不在档，
从来没有「在档但读不到」的形状。所以它是**预防性**修复，防的是「交了 buildId 却被 SELinux 拒读」。

---

## 盲区清单 · 第二批（非身份类）

| # | 缺陷 | 状态 |
| --- | --- | --- |
| BL4 | **屏幕几何不自洽没人查**：`resolution` / `densityDpi` / `sizeEstimate` 三者满足 `对角线像素 ÷ dpi ≈ 对角线英寸`，但从来没有判据算过它。改 `densityDpi` 是最省事的「换一台机器」手法（420↔560），分辨率与尺寸不会跟着变 | **已修·有守卫**（`display_geometry.go`，容差 25%，只记缺口不扣分） |

**实测（离线重放 75 份）**：22 份新增 `DISPLAY_GEOMETRY_INCONSISTENT`，**判定 0 变化**。
其中 20 份是同一台自定义 ROM 机（`NE2213`），另两份是它换过型号声明之后的形态：
`XQ-DQ72` 1644×3840@420 算出 9.95″、声明 6.5″（差 53%）；`CPH2449` 1440×3216@420 算出 8.39″、
声明 6.7″（差 25.2%，正好压在容差线上）。两台诚实机（Pixel 6 6.27″ vs 6.4″、MI 8 6.02″ vs 6.1″）
与三份模拟器样本全部沉默。

**为什么这轮只记缺口不扣分**：容差 25% 是照真机「密度桶 ≠ 物理 dpi」的偏差定的，
而 `CPH2449` 那份恰好压在 25.2%——离边界太近。按「先有证据再定价」的规矩，
等第二批真实样本确认零误报，再考虑给它分值。| BL5 | **图形栈前后不一致没人查**：`glesVendor` 与 `glesRenderer` 各说各的（Qualcomm 配 Mali），或 `glesProbeResult=pass` 而读数其实是垃圾 | **已修·有守卫**（`graphics_stack.go`，只记缺口） |

**BL5 实测**：离线重放 75 份 **0 变化**——库里 `vendor`/`renderer` 要么成对一致、要么一侧为空。
所以它是预防性判据：它防的是「把 GPU 字符串改成另一家、vendor 忘了改」这种改一半的手法。
`Imagination`/`ARM`/`Qualcomm` 之外的厂商名一律放过（认不出不等于矛盾），
这条纪律由 `TestGraphicsStackPassesUnknownVendors` 钉住——第一版把 `Imagination` 当成
「认不出的厂商」写进测试，反而暴露了我把「认得出 PowerVR」写错了期望。
**控制台已接（2026-12-08 夜）**：报告详情页现在有三块新面板——真值标注、反事实探针、判据盲区。
盲区面板直接调 `POST /api/admin/reports/{id}/blindspot`，把「探了 N 个 / 发现 M 个 / 沉默 K 个」
与沉默字段表摊在同一页；文案里写着「只算不改，不落库」与「沉默 ≠ 无害」。
守卫 `test/blindspot-panel.test.mjs` 渲染真实 markup，断言首帧没有结果表。| BL6 | **堆上限与刷新率没人做算术**：`heapAllocated > heapMax` 在真机上不可能；`display.refresh` 必须在 `display.modes` 里 | **已修·有守卫**（`runtime_consistency.go`，两条都只记缺口） |

**BL6 实测**：离线重放 75 份 **0 变化**——库里 `heapAllocated` 50.3–256.0 MiB / `heapMax` 恒 256.0，
`refresh` 与 `modes` 三种组合全部对得上。预防性判据。

**一条被显式否掉的检查**（写下来防止下一个人「顺手」加上）：
`heapAllocated + heapFree ≤ heapMax` **不是**真机成立的关系——实测 256.0 + 251.3 = 507.3 > 256，
说明 `heapFree` 的口径是 ART 内部可分配余量，不是「上限减已用」。拿它做判据会在真实报告上误报，
`TestHeapFreeIsNotCheckedAgainstMax` 把这个诱惑钉死。| BL7 | **窗口比屏幕大没人查**：`display.windowSize` 与 `display.resolution` 的包含关系从未被验过 | **已修·有守卫**（`window_bounds.go`，按**面积**比较、容差 5%、只记缺口） |

**BL7 的三次修正（都记在这里，因为每一次都是真实数据逼出来的）**：
1. 解析器第一版按 `Fields` 切 `1080 × 2400 px`，乘号两侧的空格让 `1080` 被单独切出来 → 永远解析失败，
   探针测试立刻红（`reason code defined but no probe produced it`）。改成先统一乘号、再删所有空格。
2. 容差第一版 2%，而真实偏差（1080×2400 窗口 vs 1080×2340 屏幕，导航栏算进窗口高度）是 **2.6%** → 误报。
   改成 5%。
3. 逐边比较在折叠机上误报：Galaxy Z Fold5 `window=1080×2400`、`resolution=1812×2176`，
   2400 > 2176 但那是外屏窗口配内屏分辨率。改成**面积比较**（2.59M < 3.94M，正常），
   顺带解决旋转问题。

**实测**：离线重放 75 份 **0 变化**（第三次修正后）。前两次修正各抓到 1 份误报，都写在上面。| BL8 | **电池「状态 ↔ 电流方向」**：本想做成判据（说在充电 → 电流应为正），**调研后否掉** | **确认不可做** |

**否掉的证据（离线重放 75 份，3 份真实报告违反）**：

| 报告 | model | status | current | pct |
| --- | --- | --- | --- | --- |
| `18fcffaf` | M2011K2C | 充电中 | **-1527.0 mA** | 13% |
| `5f67ad25` | MI 8 | 充电中 | **-353.0 mA** | 99% |
| `f99d9b6c` | NE2213 | 未充电 | **+179.4 mA** | 100% |

原因都合法：`BatteryManager.current_now` 报的是**净电流**——边充边重度使用时净值为负（充电 3A、
消耗 4.5A）；99% 时涓流为负；「未充电」但插着 USB 供电时为正。

**结论**：`status` 与 `current` 的符号**不是不变量**，这条判据会在真实设备上误报 3/5。
代码已全部撤掉（`battery_state.go` 及其测试、原因码、接入、前端文案），不留半成品。| BL9 | **Wi-Fi 频率没人验**：频率落在哪个频段是**标准规定**的，从未与声明比对过 | **已修·有守卫**（`wifi_band.go`：越界与声明不符各一条缺口，只记缺口） |

**BL9 实测**：离线重放 75 份 **0 变化**——库里 2437/2462 MHz（2.4G）与 5220 MHz（5G）全部合法，
且 `wifiBand` 多为空/`unknown`（两侧都有值才比）。预防性判据，但它守的是**标准**而不是机型表：
2.4 GHz = 2401–2495、5 GHz = 5150–5925、6 GHz = 5925–7125。| BL10 | **CPU ABI 没人做集合校验**：`abi64` 是否是 `abis` 的子集、是否与 `arch` 位数一致，从未验过 | **已修·有守卫**（`abi_consistency.go`，只记缺口） |

**BL10 实测**：离线重放 75 份 **0 变化**——库里 `abi64=arm64-v8a`、`abi32=armeabi-v7a, armeabi`、
`abis=arm64-v8a, armeabi-v7a, armeabi`、`arrch64`，完全自洽。ABI 名是 NDK 的标准枚举，
所以这条与 BL9 同类：守的是**标准**，不是厂商语义。

**本轮踩的两个坑（都记下来）**：
1. 第一次把 ABI 检查插进了 `declarationTimeline` 的 `if` 分支内部——于是它只在「时间线有问题」时才跑，
   探针测试立刻红（`ABI_INCONSISTENT defined but no probe produced it`）。这比不插入更糟：
   代码看着在，实际几乎永不执行。
2. 修第 1 条时用 `RemoveRange` 删掉了相邻的 Wi-Fi 调用，导致 `WIFI_*` 两个码失去探针。
   两次都是「改一行、坏邻行」，靠探针测试与词表测试当场抓住。
---

## 结构守卫（2026-12-08 夜，第 12 轮的教训制度化）

`TestNoFindingCallNestsInsideAnotherBranch`：扫 `score.go` 的语法树，凡是在
`if a, b := f(); ...` 的 **Body 内部**调用的 `*Finding` / `*Conflict` / `*Mismatch` 函数都报错。

**它守的是什么**：第 12 轮把 ABI 检查插进了 `declarationTimeline` 的 if 分支内部，
于是那条判据只在「时间线有问题」时才执行——代码看着在，实际几乎永不运行。
探针测试抓到了那一次（原因码没有真实路径能产生它），但探针只覆盖**登记过的码**；
一条不产生新码的判据藏进去就没人抓得住。

**反证**：把 ABI 检查移回 timeline 分支 → 立刻红，报文精确到行：
`abiConsistencyFinding @ score.go:2278:13  行内容: if gap := abiConsistencyFinding(parameters); gap != nil {`

**它的弱点写在代码里**：靠命名约定（`*Finding` / `*Conflict` / `*Mismatch`）。
新判据不按这个命名就会逃过检查——所以约定本身就是这条守卫的边界。| BL11 | **编解码器厂商前缀没人比**：`c2.qti.*` / `c2.exynos.*` / `c2.mtk.*` 的厂商段由 SoC 决定，从未与 `cpu.hardware` 比过 | **已修·有守卫**（`codec_vendor.go`，只认 qcom/exynos/mtk 三个明确关键字，只记缺口） |

**BL11 实测（本轮最强的一条）**：离线重放 75 份，**37 份新增 `CODEC_VENDOR_MISMATCH`，判定 0 变化**。

那 37 份全是同一台自定义 ROM 机（它先后报过 29 种不同 `system.model`），共同形状是
`hw=qcom` + `dec=c2.exynos.h264.decoder`——**它把 Pixel 的编解码器命名也一起伪装了**，
而 `cpu.hardware` 仍说 qcom。同一台机在另外 13 份报告里报 `c2.qti.avc.decoder`，
**两种解码器族出现在同一台机上**，这本身就是信号。

沉默的 38 份逐类核过：
- MI 8 / vivo X21A / MI 9 SE：`OMX.qcom.video.decoder.avc`（legacy 前缀，规则不认 → 沉默，不误报）；
- Pixel 全系（oriole/raven/akita/husky/cheetah/panther/shiba/tokay/caiman/redfin/barbet）：
  `hw` 是代号不是厂商关键字 → 沉默；
- SM-A556B：`hw=exynos` + exynos 组件 → 一致；
- 2312DRAABC：`hw=mt6833` + `c2.mtk.*` → 沉默（mt6833 不含 "mtk"，规则不认）。

**零误报**。这条与 BL4（屏幕几何）并列为本轮目标里最有产出的两条。| BL12 | **跨报告一致性没人做**：同一资产下出现两种互斥的编解码器族（一份 `c2.qti.*`、另一份 `c2.exynos.*`），单份报告各自自洽 | **已修·有守卫**（`codec_family_asset.go` + `GET /api/admin/device-assets/codec-family?asset=<id>`） |

**为什么单独成端点**：它需要**多份**报告。塞进单份报告的 undetermined 会让同一份报告在不同批次里
得到不同结论——「结论取决于你问了谁」，比没有结论更糟。

**判据**：同一 asset 下出现 **两种以上明确的族**（qti / exynos / mtk）才算冲突；
`unknown`（legacy `OMX.*` / `c2.android.*`）不参与，否则「一半报告用 legacy 前缀」会误报。

**线上实测**：资产 `9ce43551` → `single-family`，2 份都是 `exynos`（Pixel 6）。
线上没有命中的原因：清理后活跃集只剩 5 份，样本不在了。**离线证据已补齐**：

- 测试 `TestCodecFamiliesCoexistInTheRealSnapshot` 读 `backend/var/report-bodies.json`（75 份，含已进回收站的），
  按编解码器族统计：**exynos 52 份 / qti 16 份 / mtk 1 份**，其中 `exynos` 覆盖 **41 个不同型号声明**、
  `qti` 覆盖 4 个 —— 两种明确的族在同一批采集里并存，BL12 的前提在真实语料上成立。
- 库里（含回收站）按资产分组：`00e18d1c` 有 **2 种族（exynos 7 / qti 1）**，`(无资产)` 那批有 2 种（12 份）。
  这两个是真实命中，只是活跃集里看不到。

**一条自我更正**：测试注释里先写了 `GET /api/devices-assets/...`（多了个 s），
实际端点是 `/api/admin/device-assets/codec-family`。这类错不报错、只误导，记在这里。
所以这条目前只有单元测试与离线重放证据，**线上还没有命中**，如实记下。

---

## 盲区目标总表（2026-12-08，BL1–BL12）

一张表读完这条线的全部产出。**「语料」列是离线重放 75 份的实测变化**，不是估计。

| 编号 | 缺陷 | 状态 | 语料 |
| --- | --- | --- | --- |
| BL1 | 身份/构建类字段读不到没人说话 | 已修·有守卫 | 0 变化（预防性） |
| BL2 | `buildId` 里的代号与声明代号矛盾 | 已修·有守卫（brand/type 待基线） | 0 变化（预防性） |
| BL3 | `product` / `cpu.hardware` 抄成别的已登记机型 | 已修·有守卫（board 刻意不比） | 0 变化（预防性） |
| BL4 | 屏幕几何（分辨率 ÷ 密度 vs 对角线）不自洽 | 已修·有守卫 | **22 份命中**，零误报 |
| BL5 | 图形栈 vendor ↔ renderer 不是一家 | 已修·有守卫 | 0 变化（预防性） |
| BL6 | 堆分配 > 上限；刷新率不在模式列表 | 已修·有守卫 | 0 变化（预防性） |
| BL7 | 窗口面积 > 屏幕面积 | 已修·有守卫（三次修正） | 0 变化（预防性） |
| BL8 | 电池状态 ↔ 电流方向 | **否掉**（净电流不是不变量） | 3/5 真实报告违反 |
| BL9 | Wi-Fi 频率不在合法频段 / 与声明不符 | 已修·有守卫 | 0 变化（预防性） |
| BL10 | ABI 集合与 arch 位数不一致 | 已修·有守卫 | 0 变化（预防性） |
| BL11 | 编解码器厂商前缀与 SoC 厂商不一致 | 已修·有守卫 | **37 份命中**，零误报 |
| BL12 | 同一资产下两种编解码器族并存 | 已修·有守卫（新端点） | 库内 2 个资产命中 |

**另有两条结构守卫**（不是判据，是防复发）：
- `TestNoFindingCallNestsInsideAnotherBranch`：判据调用不许藏在别人的 `if` 分支里（BL10 的教训）；
- `TestUndocumentedJudgementReasonCodes` 一类的词表守卫：每个原因码必须有真实路径能产生它。

**收尾体检（2026-12-08 第 17 轮）**：`go test ./...` 全绿、e2e **37 PASS**、security **35 PASS**、
web 全绿、`tsc` 干净；离线重放与上一基线 **0 处差异**（BL12 不进单份判定，符合设计）。
---

## 第 18 轮：发布级复核抓住两处**我自己的死代码**

新增 `TestFieldSetContractIsUntouchedByJudgementWork` 与 `TestNewJudgementsOnlyReadExistingFields`
（后者用**字段字典**核对，不是 fixture——第一版用 fixture，误报了 20 个字段）。两条一起抓出：

| 判据 | 读了什么 | 字典里有吗 | 结论 |
| --- | --- | --- | --- |
| BL9 Wi-Fi | `network.wifiBand` | **没有**（语料 75 份也没有） | 「频段不符」分支**永不触发**，已删（原因码、标签、探针一并删） |
| BL11 编解码器 | `media.avcEncoder` / `hevcDecoder` / `hevcEncoder` | **没有** | 三条分支永不执行，已删；只留 `media.avcDecoder` |

**删除后语料 0 处差异**——这正好证明它们原本就是死代码：如果它们曾经生效，删掉必然改变结果。

这件事的意义：台账上 BL9/BL11 都写着「已修·有守卫」，而其中一部分**一次都不会出声**。
不是判据写错，是**判据的输入根本不存在**。这条比 BL8（判据不成立）更隐蔽：
BL8 会在真实数据上误报，一眼看得出；死代码只会永远沉默，看起来像「没有样本」。
---

## 判据准入清单（2026-12-08，从 12 条判据的失败里长出来的）

新判据落地前必须过这五问。**任何一问答不上来，就不许进代码**——这不是流程洁癖，
是这条线上真实发生过的四类失败各对应一问。

### 一问：它依赖的字段真的被采集吗？

> 反例：BL9 读了 `network.wifiBand`、BL11 读了 `media.avcEncoder`，两个键**都不在字段字典里**。
> 判据永远沉默，台账上却写着「已修」。
> **怎么验**：`TestNewJudgementsOnlyReadExistingFields`（用字段字典，不是 fixture）。

### 二问：它依赖的关系是不变量，还是可变语义？

> 反例：BL8 假设「说在充电 → 电流为正」。可 `BatteryManager.current_now` 是**净电流**，
> 边充边重度使用时为负——3/5 真实报告违反。
> **怎么验**：先查语料分布，再问「这条关系有没有合法的例外」。

### 三问：它在诚实样本上会不会误报？

> 反例：BL7 逐边比较窗口与屏幕，在折叠机（Z Fold5）上误报；容差 2% 又在导航栏差异上误报。
> **怎么验**：至少两台诚实机 + 一份模拟器 fixture 必须沉默；golden 五份必须无差异。

### 四问：它真的接进链路了吗？

> 反例：BL10 的 ABI 检查被插进了 `declarationTimeline` 的 `if` 分支内部——只在「时间线有问题」
> 时才执行。代码看着在，实际几乎永不运行。
> **怎么验**：一条**文档级**断言（扣分账本里必须恰好出现一次）+ `TestNoFindingCallNestsInsideAnotherBranch`。

### 五问：它有真实路径能产生吗？

> 反例：上面第一条就是。词表守卫要求每个原因码都有探针能造出来。
> **怎么验**：`TestUndeterminedReasonVocabularyIsClosedAndDistinct` 的探针集必须覆盖它。

### 附带一条：它该扣分还是只记缺口？

这条没有机械判据，但有经验线：
- **扣分**只在「两个已知事实互相矛盾」时用（型号↔代号、构建号里的代号、product/hardware 抄了别的机型）；
- **只记缺口**用于「报告内部算术不成立」「我们认不出」「通道没核成」这三类；
- 任何需要「表覆盖够全」才能成立的判据，默认只记缺口——扩表是风险动作。

### 12 条判据的过审记录

| 编号 | 一（字段存在） | 二（不变量） | 三（诚实样本） | 四（接进链路） | 五（可达） |
| --- | --- | --- | --- | --- | --- |
| BL1–BL3 | ✅ | ✅ | ✅ | ✅ | ✅ |
| BL4 屏幕几何 | ✅ | ✅ | ✅ | ✅ | ✅（22 份命中） |
| BL5 图形栈 | ✅ | ✅ | ✅ | ✅ | ✅ |
| BL6 堆/刷新率 | ✅ | ✅ | ✅ | ✅ | ✅ |
| BL7 窗口面积 | ✅ | ✅ | ✅（三次修正后） | ✅ | ✅ |
| BL8 电池 | ✅ | ❌ **否掉** | — | — | — |
| BL9 Wi-Fi | ✅（删掉 wifiBand 后） | ✅ | ✅ | ✅ | ✅ |
| BL10 ABI | ✅ | ✅ | ✅ | ✅（修正后） | ✅ |
| BL11 编解码器 | ✅（删掉三个死键后） | ✅ | ✅ | ✅ | ✅（37 份命中） |
| BL12 跨报告 | ✅ | ✅ | ✅ | ✅（独立端点） | ✅ || BL13 | **传感器子集关系没人查**：`sensors.fifoCount`（支持批处理的个数）不可能超过 `sensors.count`（总数） | **已修·有守卫**（`sensor_count.go`，只记缺口） |

**BL13 实测**：离线重放 75 份 **0 变化**——库里两组真实值 `35/29`、`37/31` 都满足，
且都是**真子集**（不是「全有或全无」），说明这条判据对真实设备有区分力。
改写 `sensors.count` 伪造机型档次（旗舰机传感器多）是最省事的手法之一，而 `fifoCount` 往往不跟着改。

**这轮又被结构守卫救了一次**：我第一次把调用插进了 `declarationTimeline` 的 `if` 分支内部，
`TestNoFindingCallNestsInsideAnotherBranch` 当场红并精确指出位置——第 13 轮加的那条守卫，
第一次实战就抓到了新代码。这条记在案。| BL14 | **采集器的 SELinux 域没人验**：报告若不是由普通应用上下文读出的（`su` / `shell` / `system_app`），其中读数不能当「App 可获得的值」——而这条纪律只写在文档里，没有判据 | **已修·有守卫**（`selinux_domain.go`，前缀判断，只记缺口） |

**BL14 实测**：离线重放 75 份 **0 变化**——库里 5 份全是 `untrusted_app`。
判据只做**前缀**判断（`untrusted_app` 与 `untrusted_app_NN`），因为域后缀随 targetSdk 变；
不做枚举，避免「targetSdk 一升级就误报」。

这条补的是一个**口径漏洞**而不是新信号：AGENTS.md 第 3 条写着「不以 ADB shell 或特权上下文读数
冒充 App 可获得的值」，但在此之前**没有任何判据检查过视角**——报告的 `selinuxDomain` 一直只是
一个展示字段。现在它若是特权域，报告会自己说出来。| BL15 | **可用核数 > 内核配置核数**（声明了硬件里没有的核） | **已修·有守卫**（`cpu_core_count.go`，只记缺口） |
| BL16 | **核集之和 == 可用核数** | **否掉**（两个方向无法区分，见下） |

**BL15**：`cores ≤ coresConfigured` 是不变量（能用的核不可能是硬件里没有的）。实测 8/8、9/9 全部满足。

**BL16 为什么否掉**：第一版写的就是「核集之和必须等于 cores」。语料立刻抓到 3 份反例：
`cores=9` 而 `cpu.cpuParts` 合计只有 **8**。原因是逐核读 MIDR 时某一核可能读失败，签名只有 8 段。
而这个形状与「把 cores 从 8 改成 9 伪造档次」**在算术上完全无法区分**——两个都是 `sum < cores`。

判据若无法区分「读少了一个」与「声明多了一个」，就不能做——调阈值也不行（攻击者只加 1）。
这与 BL8 同类：**关系不成立就不做**。代码已删，只留 BL15 那条方向唯一的不变量。| BL17 | **`verifiedBoot` 的取值不认识**（不在 green/orange/yellow/red 里） | **已修·有守卫**（`boot_state.go`，复用 `propertyBootVocabulary`，只记缺口） |
| BL18 | **`verifiedBoot=green` 但 dm-verity 没在强制执行** | **已修·有守卫**（`boot_state.go`，只记缺口） |

**BL17/BL18 实测**：离线重放 75 份 **0 变化**——库里 `orange+enforcing ×2`、`green+enforcing ×3`，
两种组合都满足。BL17 的判据**复用** attestation 那条的 `propertyBootVocabulary`，
没有重抄第二份词表（第 6 轮抽词表就是为了这种复用）。

**BL18 的方向说明**：green 的含义是「启动链验证通过且 dm-verity 在强制执行」——
同一个状态的两个面，不是两个独立观测。反过来 `orange + logging` 是可能的（解锁后可以关 verity），
所以只在 green 这一侧判，不在 orange 侧判。

**顺带记一个反复犯的错**：接入时我第二次把调用插进了 `declarationTimeline` 的 `if` 分支内部，
`TestNoFindingCallNestsInsideAnotherBranch` 再次当场抓到（报文精确到行）。这条守卫到现在抓了两次，
两次都是我。| BL19 | **报告的来源没人验**：包名与签名是否来自我们发布的 App，从未检查过 | **已修·有守卫**（`app_provenance.go`，两条缺口：`FOREIGN_PACKAGE` / `UNKNOWN_SIGNER`） |

**为什么这条值得做**：判定链一直在判断「设备是不是伪装」，却从没判断过「**报告是不是我们发的那个
App 产生的**」。一份改包（换 applicationId / 重签名）的采集器产出的报告，数据可能仍真实，
但它绕过了我们发布的采集逻辑——字段口径、采集视角、屏蔽规则都可能被改过。

**它的代价写进代码了**：`knownSignerSha256` 是**需要维护**的表。换签名密钥时必须同步更新，
否则所有诚实报告会被报成 `UNKNOWN_SIGNER`。所以缺口文案里直接写「若你刚换了签名，改
app_provenance.go 的已知签名表」——让下一个人知道该改哪里，而不是去查判定链。

**实测**：离线重放 75 份 **0 变化**（库里 `com.sigmark.app` + `e424900e…3904` 全在表里）。
守卫四条，含「同一条证书的大小写与冒号写法都必须认」——不归一化会让一条证书看起来像两个。

**第三次被同一条守卫抓到**：接入时我又把调用插进了 `declarationTimeline` 的 `if` 分支内部，
`TestNoFindingCallNestsInsideAnotherBranch` 第三次当场发现。三次都是同一个位置、同一个错误。| BL20 | **进程位宽与架构能力没人比**：64 位进程必须跑在 64 位 arch/ABI 上 | **已修·有守卫**（`process_bitness.go`，只判 64 方向，只记缺口） |

**BL20 与 BL10 的分工**：BL10 比「abi64 ⊆ abis」与「64 位 ABI 配 32 位 arch」；这条补另一半——
即使把 `arch` 与 `abi64` **一起**改成 32 位的自洽组合，`processBitness` 仍会说「我是 64 位」，
那时只有这条能发现。

**反方向不判**：32 位进程跑在 64 位内核上完全正常（很多应用至今只有 armeabi-v7a 包）。
这条纪律由 `TestBitnessSilentOnRealAndPlausibleValues` 里 `32/aarch64` 那一组钉住。

**实测**：离线重放 75 份 **0 变化**（库里全 `64 / aarch64 / arm64-v8a`）。

**这轮接入位置是对的**：这次先查 `declarationTimeline` 的行号、插到它**前面**，
`TestNoFindingCallNestsInsideAnotherBranch` 没再报——前三次的错法到此为止。| BL21 | **同一个事实的两次读数没人比**：`runtime.openGlEs`（系统声明）与 `runtime.glesProbeVersion`（驱动实测） | **已修·有守卫**（`gles_version.go`，只在探测通过时比，只记缺口） |

**为什么值得做**：这两个字段是**同一个事实的两次独立观测**——一个来自 `PackageManager` 的系统声明，
一个来自真正建了 EGL 上下文后读到的驱动版本。不相等意味着「系统配置被改过」或「驱动被换过而配置没跟着改」。
这是本批判据里第一种「同一事实两次读数」的形状，比跨字段推断硬。

**两条纪律**：
- **只在 `glesProbeResult=pass` 时比**：探测失败时版本可能是残值，拿它比会得出假结论；
- 只比主次版本（`3.2` vs `3.2.0` 视为相同），且只记缺口——厂商声明保守、驱动高一级是可能合法的。

**实测**：离线重放 75 份 **0 变化**（库里两者都是 `3.2`）。| BL22 | **同一块屏的两次读数没人比**：`display.resolution`（DisplayMetrics）与 `display.visibleDisplays` 里「默认显示」那一项 | **已修·有守卫**（`display_default.go`，只记缺口） |

**为什么值得做**：两个字段来自显示子系统的不同调用（`DisplayMetrics` vs `DisplayManager.getDisplays()`），
默认显示只有一块，宽高必须一致。这是 BL21 同型的「同一事实两次独立观测」，
本批已出现两次，说明这个形状在真实数据里很常见。

**纪律**：找不到「默认显示」那一项 → 沉默（认不出就不判）；允许旋转（宽高互换）；
多屏设备的副屏不参与比较。

**实测**：离线重放 75 份 **0 变化**（库里三组分辨率两处都一致）。| BL23 | **Android 版本名与 API 级别没人对**：`system.release` ↔ `system.api` 是平台规定的一一对应 | **已修·有守卫**（`android_release.go`，标准映射表，只记缺口） |

**为什么这条与「扩表」不同**：这张表是 **Android 平台规定**（14↔34、15↔35…），不是设备登记表。
扩它的风险极低：新版本发布时补一行；**不补也不会误报**，只会沉默（表外版本名一律不判）。
这一点写在 `androidApiOfRelease` 的注释里，与 BL16 的教训同源——任何表都必须说清「不全会怎样」。

**实测**：离线重放 75 份 **0 变化**（库里 14/34 全部匹配）。| BL24 | **补丁日期 ≤ 构建日期 + 90 天** | **否掉**（68/75 命中，含诚实机 MI 8，无法与「厂商补丁更新」区分） |

**否掉的证据（离线重放 75 份）**：

| 构建号 | 补丁 | 份数 | 差 |
| --- | --- | --- | --- |
| UKQ1.230924.001 | 2026-07-05 | 25 | ~1000 天 |
| UP1A.231005.007 | 2026-07-05 | 15 | ~1000 天 |
| UKQ1.230804.001 | 2026-07-05 | 4 | ~1000 天 |
| **QKQ1.190828.002** | **2020-12-01** | **4** | **466 天** |

前几组是实验室机器的统一特征（补丁级别被改成 2026-07-05，构建号日期不变）——**信号是真的**。
但 `QKQ1.190828.002 / 2020-12-01` 那 4 份是 **MI 8**，我们自己的诚实机：
它在真机上就是 466 天，说明「补丁晚于构建」在真实设备上**可以合法发生**（厂商 OTA 只更新补丁级别）。
把容差抬到两年就抓不到任何东西了，所以这条判据**不成立**，代码已全部撤掉。

**留下的观察**：`2026-07-05` 这个补丁值出现在 60+ 份旧构建号上，本身就是实验室机器的指纹。
它值得记在这里，但**不能变成判据**——因为判据要能区分它与合法的 OTA 更新，而我做不到。| BL25 | **同一块屏的刷新率没人比**：`display.refresh` 与 `display.visibleDisplays` 里「默认显示」项的刷新率 | **已修·有守卫**（`display_default.go`，只记缺口） |

**为什么值得做**：把 90 Hz 写成 120 Hz 能让机器看起来更新，而 `visibleDisplays` 里的当前模式不会跟着改。
这是第三次同型判据（BL21 GLES 版本、BL22 默认屏分辨率、BL25 刷新率）——「同一事实有两条独立读取路径」
是本批最有产出的形状。

**纪律**：0.5 Hz 容差（60.0 vs 59.94）；找不到默认项沉默；副屏不参与。
与 BL22 共用 `defaultDisplayEntry`，不重抄一份列表解析。

**实测**：离线重放 75 份 **0 变化**（库里 90/90、120/120 全部一致）。
---

## 盲区目标总表（续，BL13–BL25）

| 编号 | 缺陷 | 状态 | 语料 |
| --- | --- | --- | --- |
| BL13 | 传感器 `fifoCount` 不可能超过 `count` | 已修·有守卫 | 0 变化（预防性） |
| BL14 | 采集器的 SELinux 域必须是普通应用域 | 已修·有守卫 | 0 变化（预防性） |
| BL15 | 可用核数不可能超过内核配置核数 | 已修·有守卫 | 0 变化（预防性） |
| BL16 | 核集之和 == 可用核数 | **否掉**（读失败的核与「声明多一个」无法区分） | — |
| BL17 | `verifiedBoot` 取值必须在词表里 | 已修·有守卫 | 0 变化（预防性） |
| BL18 | `verifiedBoot=green` 必须配 `verityMode=enforcing` | 已修·有守卫 | 0 变化（预防性） |
| BL19 | 报告来源：包名 + 签名必须是我们发布过的 | 已修·有守卫 | 0 变化（预防性） |
| BL20 | 64 位进程必须跑在 64 位 arch/ABI 上 | 已修·有守卫 | 0 变化（预防性） |
| BL21 | GLES 版本：系统声明 vs 驱动实测 | 已修·有守卫 | 0 变化（预防性） |
| BL22 | 默认屏分辨率：DisplayMetrics vs visibleDisplays | 已修·有守卫 | 0 变化（预防性） |
| BL23 | Android 版本名与 API 级别必须成对 | 已修·有守卫 | 0 变化（预防性） |
| BL24 | 补丁日期 ≤ 构建日期 + 90 天 | **否掉**（MI 8 真机违反 466 天） | — |
| BL25 | 默认屏刷新率：`refresh` vs visibleDisplays | 已修·有守卫 | 0 变化（预防性） |

**统计**：25 条里 22 条落地、3 条否掉（BL8 电池、BL16 核集、BL24 补丁日期）。
真命中仍是 **BL4（22 份）** 与 **BL11（37 份）**；其余都是预防性（语料 0 变化）。

**三次否掉的共同点**：理论关系成立，但**真实设备有合法例外**。准入清单第二问
（是不变量还是可变语义）连抓三次，它是这份清单里最有价值的一问。

**六次接入位置错误**：BL10、BL13、BL15、BL19 与两次更早的插入都误把调用放进
`declarationTimeline` 的 if 分支内，全部被 `TestNoFindingCallNestsInsideAnotherBranch` 当场抓住。
这条结构守卫是本批最有用的一条测试——它抓的不是判据写错，而是**判据压根没跑**。
---

## 常量字段审计（2026-12-09，脚本 `backend/scripts/constant_fields.py`）

**为什么做这个**：一条判据的前提是「这个字段会变」。若某字段在整批语料里永远是同一个值，
围绕它写的判据**不可能命中**，而台账上会显示「已修·有守卫」——这与 BL9/BL11 的死代码同类，
只是原因不同（那边是字段没被采集，这边是采到了但恒定）。

**实测（快照 75 份，222 个带值字段）**：**74 个字段只有一个取值**。判断分三类：

| 类别 | 例子 | 结论 |
| --- | --- | --- |
| 硬件/系统唯一决定，恒定正常 | `cpu.arch=aarch64`、`cpu.pageSize=4096 B`、`environment.selinuxDomain=untrusted_app`、`media.audioSampleRate=48000 Hz` | 无害 |
| Android 语义上本就该恒定 | `environment.capBnd=0000…0`（普通应用的 capability 集为空）、`app.package=com.sigmark.app`、`app.certSha256=e4249…` | 无害（但因此**不能**用来区分机器） |
| **可疑：本应变化的字段恒定** | 见下 | **BL26** |

### BL26：两个「本应变化却恒定」的字段（未验证，待查）

| 字段 | 恒定值 | 份数 | 为什么可疑 |
| --- | --- | --- | --- |
| `battery.sysBatteryTemp` | `310` | 75/75 | 电池温度不可能在两个月、两台机上永远是 31.0°C。更像读的是某个固定节点，或单位换算写死 |
| `display.cutoutInsets` / `display.systemBarInsets` | 全 0 | 75/75 | 真实设备一定有状态栏内边距；全 0 说明读取时的窗口状态不对（或读错了 API） |

**状态：已用真机证据确认（2026-12-09，设备 `<SERIAL-NE2213>`）**

- **电池温度**：`adb shell dumpsys battery` → `temperature: 241`（24.1°C），
  `cat /sys/class/power_supply/battery/temp` → `241`。而 75 份报告全是 `310`。
  **采集器报的温度与实时读数不符，且两个月、两台机都是同一个值** —— 这个字段没有区分力。
- **窗口内边距**：`adb shell dumpsys window displays` →
  `cur=1080x2400 app=1080x2146`，即系统栏占 **254 px**。而 75 份报告全是「左 0 · 上 0 · 右 0 · 下 0」。
  **采集器把内边距读成了 0**，这个字段同样没有区分力。

两处都是**采集侧的缺陷**（App 读数写错或读错节点），不是判定链的问题。修它要改 App 并重新发版，
本轮只做记录——按准入清单，**没有可靠输入的判据不写**：`systemBarInsets` 从今天起不能用来判断任何事。

**一处必须补充的事实（2026-12-09 复核）**：`310` 的来源**仍未确定**，别当成已经查清。

- 采集器读的是 `/sys/class/power_supply/battery/temp`（`SysfsReadings.kt` 的 `BATTERY_TEMP`），
  它在设备上读出来是 **241**；备选节点 `/sys/class/power_supply/bms/temp` 在那台机上**不存在**
  （`No such file or directory`），所以「主节点失败走了备选」这个解释**不成立**。
- 那么 310 只能来自别处：可能是 App 进程读该节点被 SELinux 拒绝后走了另一条代码路径，
  也可能是某个旧版本留下的常量。**要确定它，必须抓一份新报告并对照 App 版本**
  ——本轮只有 shell 视角，拿不到 app uid 的读数。

**若未来修这两处**：改 `app/src/main/java/com/sigmark/app/collector/` 里对应的探针，
并确认 `dumpsys battery` 与 `WindowInsets` 的取值口径一致（一个是十分之一度，一个是 px）。 我尝试在线上设备上用 `dumpsys window` 复核内边距，
但一台离线（`<SERIAL-PIXEL6> offline`）、另一台的 `dumpsys window` 没有输出可用行，
所以**没有实测证据**，只能记录疑问。按准入清单，**没有证据就不写判据**——
这条留给下一次带设备的机会。

**顺带结论**：`memory.lowMemory=否`、`environment.tracerPid=0`、`app.debuggerConnected=否`
这些恒定的「正常值」字段**没有区分力**：它们是「预期为空」的字段，恒定是正常的，
不要围绕它们写判据。
---

## 盲区线结项（2026-12-09，BL1–BL26）

**最终回归**（跑在部署后的 `5ffbc72` 上）：`go test ./... -count=1` 全绿、e2e **37 PASS**、
security **35 PASS**、web **238 pass**、`tsc` 干净、`readyz` ready（fieldSet 34、活跃 5 份）、
`local = remote = 5ffbc72`。

**账**：26 条里 **22 条落地判据**、**1 条结项为采集缺陷（BL26）**、**3 条否掉**（BL8 / BL16 / BL24）。
真命中仍是 **BL4（22 份）** 与 **BL11（37 份）**；其余为预防性（语料 0 变化）。

**这条线最值钱的三件东西**（都不是判据本身）：

1. **《判据准入清单》五问**：三次否掉（BL8/BL16/BL24）全是第二问「是不变量还是可变语义」抓的；
   一次死代码（BL9/BL11）是第一问「字段真的被采集吗」抓的。
2. **`TestNoFindingCallNestsInsideAnotherBranch`**：抓到我六次把判据插进别人的 if 分支——
   那不是判据写错，是**判据压根没跑**。
3. **`constant_fields.py`**：从「字段恒定」反推采集缺陷，第二次运行就抓到 BL26 两个字段，
   并被真机读数证实（温度 310 vs 241、内边距全 0 vs 254 px）。

**留给下一次的**：
- BL26 的**原因**仍未确定（310 从哪来），需要抓一份新报告对照 App 版本；
- `battery.sysBatteryTemp` 与 `display.systemBarInsets` 在查清前**不可用于任何判据**；
- 盲区清单剩余 150+ 个沉默字段未逐条判断，但已证明其中不少是「本来就恒定」的字段，
  按 `constant_fields.py` 的输出可以快速排除，不必逐个人工看。
---

## 结构与性能（2026-12-09，`2b311b9`）

| 项 | 结果 |
| --- | --- |
| 证书链验签缓存 | 单次验签 **1.40 ms → 1.62 µs**；判定全流程 **1.09 ms → 0.27 ms**（≈4×） |
| 判据注册表 | 骨架 + 接线 1 条（`PRIVILEGED_SELINUX_DOMAIN`），内联调用已删 |
| 行为中性验证 | 离线重放 75 份：缓存接入 **0 差异**、注册表接线 **0 差异** |
| 线上确认 | `readyz` ready；自定义机仍 78/D、7 条缺口；e2e 37 PASS |

**一个测量才发现的事实**：75 份里只有 19 条唯一链，但 1000 份次判定走了 **756 次验签**——
**同一份带链报告在一次判定里平均验 3 次签**。所以缓存的收益不是「跨报告重复」，
而是「单份内部的重复调用」也被吃掉了。

**注册表为什么值得做**：本批 26 条判据里，我**六次**把新判据插进别人的 `if` 分支内部，
每次都是 `TestNoFindingCallNestsInsideAnotherBranch` 事后抓出来的。注册表把「插在哪」这个问题取消掉，
比那条守卫更彻底。分类迁移计划写在 `declaration_registry.go` 的注释里——
**产 cap 的、三个覆盖率单元、三条互斥 if-else 明确不搬**（接口装不下，硬搬只是换个马甲）。
---

## 第十类缺陷：测试把「代码放在哪个文件」当成契约（2026-12-09）

**同一形状出现六次**，全部发生在拆分大文件的过程中：

| # | 位置 | 症状 |
| --- | --- | --- |
| 1 | `judgement_nesting_test.go` 写死 `score.go` | 静默变窄：axis_declaration.go 的 14 处判据调用脱离视野 |
| 2 | `baseline_accuracy_test.go` 手写判定文件清单 | 静默变窄：新拆的 6 个文件漏检 |
| 3 | `basis_whitelist_coverage_test.go` 写死 `hardware_facts.go` | 拆分者为迁就它，不敢把 basis 字面量搬走 |
| 4 | `reason_labels_crosslang_test.go` 写死 `score-view.ts` | 拆成 7 个文件后直接变红 |
| 5 | `device-profile-evidence.test.mjs` 写死 `hardware_facts.go` | 拆成 4 个文件后 TypeError |
| 6 | `challenge_binding_test.go` 写死 `main.go` | 元守卫上线当天抓到（main.go 是下一个最可能被拆的） |

**为什么这是一种缺陷而不是洁癖**：前三次是「守卫还在跑，但保护面少了一半」——测试是绿的，
所以没人会去看它。后三次是「直接红」——但红的原因是测试过期，不是代码坏了，于是最省事的
修法就是改断言，而那会把守卫改成只看新文件名，下一次拆分再犯一遍。

**根治手段**：`TestNoTestPinsASingleSourceFile`（`source_scan_guard_test.go`）。
它扫所有 `*_test.go` 与 `web/test/*.mjs`，凡是 `ReadFile("xxx.go")` 这类「按名字读单个源文件」
的写法就报错，只放行写清理由的豁免项（目前只有语料快照 `report-bodies.json`）。

**它上线当天就抓到第 6 例**，而且是其中最危险的一个：`main.go` 是路由 + 处理函数 + 启动逻辑
挤在一起的文件，下一个该拆的就是它。

**修第 6 例时踩到的第二个坑**：把「读一个文件」改成「拼起整个包」之后，那条守卫比的是
**字节偏移量**（`reset < classify < assign`）。跨文件拼接的偏移量毫无意义——拼接顺序决定结论。
所以正确改法不是「拼起来」，而是「找到包含锚点的那一个文件，在它内部比较顺序」。
这条写进了那条测试的注释。

**顺带记一条元教训**：这六次里有五次是别的 agent 做的，一次是我做的。它们的共同点是
「测试里写了一个文件名字符串」——而字符串不会报错、不会过期报警，它只是慢慢地不再覆盖新代码。
---

## 重构本身的教训（2026-12-09，上帝模块清理）

### 1. A/B 对拍抓到过一次真正的行为改变

拆 `protocol_catalog.go` 时，用「254 键 × 5003 值 = 1,270,762 组」的对拍矩阵验证。
矩阵红了两次，**第二次是真 bug**：

> `system.propertyDevice ← "有服务"` 新实现判 true、旧实现判 false。
> 原因：原实现 propertyModel 用 `productModelCode`、propertyDevice 用 `productDeviceCode`；
> 合并 case 时两边都用了 model 的正则，等于**放宽了 device 代号的字符集**
> （中文能过 `\p{L}`，过不了 ASCII 正则）。

如果没有这条对拍，它会以「编译通过、单测全绿、**协议悄悄放宽**」的形态进库——
这正是本仓库最怕的一类缺陷：没有任何东西报错，但接受面变宽了。

**结论**：像 `validXXX` 这种「输入检查」函数，重构后必须用**矩阵对拍**而不是「跑几个例子」。
例子只能证明你想得到的分支没坏；矩阵能证明你想不到的分支也没变。

### 2. 工具自己会误判，量级复查是必须的

给 `god_module_scan.py` 加「数据型不参与打分」之后，第一次跑出 **178 个数据型文件**——
明显不对。原因是判据只看「函数少、无长函数」，于是 60 行 2 函数的小文件全被算成“数据型”。
改成「**必须同时又长又简单**」（行数超半阈值或声明块超阈值）后变成 4 个，都是真的数据表。

**如果不复核输出量级**，这次修改会被当成「优化了扫描器」，实际是把大部分真实超标项藏起来了。

### 3. 元守卫的正则要按「实际出现过的写法」写

`TestNoTestPinsASingleSourceFile` 第一版只匹配 `os.ReadFile("x.go")`。
放宽到 `readFileSync(new URL('../src/x.tsx'))` 之后，**一次从 1 处涨到 7 处**——
说明这一类缺陷的规模比最初的观察大得多。

守则：写「禁止某种写法」的守卫时，先把仓库里**所有真实出现过的写法**枚举一遍，
不要只写自己脑子里那一种。

### 4. 进度（第 5 轮结束时）

超标文件：**27 → 4**（另有 4 个数据型文件按设计不计分）。
拆掉的大文件：`score.go` 3667、`attestation_verify.go` 1184、`rom_diagnose.go` 1152、
`hardware_facts.go` 1138、`rom_review.go` 943、`protocol.go` 889、`main.go` 740、
`score-view.ts` 651、`cluster_store.go` 519、`device_profile.go` 430、`evidence_verify.go` 411、
`protocol_catalog.go` 400、`core_family.go` 353、`score_evidence_tier.go` 317、
`identity_summary.go` 310、`security.tsx` 249、`assets.tsx` 229、`field_dictionary.go` 223、
`score-panel.tsx` 158。

**每一次都要求重放 SHA256 与 `D0F3B3BF…E458` 逐字节相同**，而拆掉的路径里有一半
（`romcheck` / `cluster` / `valid` / `evidence-log-verify` / `core_family` / `identity_summary`）
**根本不在重放覆盖内**——那些都另外做了 A/B，并在回话里写清「用什么证明的」。
### 5. 收尾（第 6 轮）：超标文件归零

`god_module_scan.py` 报 **0 个执行型超标文件**，另有 6 个数据型文件按设计不计分
（`declaration_registry_batch4` 这类「一个函数就是一张登记表」——扫描器用 `Code:` 字面量
密度 ≥8 条来识别，因为拆它只会把同一张表摊散，而**顺序就是语义**）。

累计拆掉 **22 个大文件**，从 `score.go` 3667 行到 `score-panel.tsx` 158 行。
其中**一半以上不在离线重放覆盖范围内**（`romcheck` / `cluster` / `valid` / `evidence-log-verify` /
`core_family` / `identity_summary` / `surviveAggregate` / `behaviorAxis` 的顺序），
那些都另外做了 A/B，并且都写清了「用什么证明的」。

**一处必须记住的区分**：重放证明的是「判定产物没变」；A/B 证明的是「这个函数没变」。
`axis_behavior` 那次就遇到了这个问题——重放写盘前会 `sort.Strings`，
所以它只能证明「扣分集合与分值没变」，证不了**顺序**。所以那次另外探了排序之前的
`scoreAssembleAxes` 状态，导出 75 份报告的原序，哈希相同才算过。
### 6. 清单本身会空转（第 8 轮，写清单的守卫抓到第一例）

写 `TestReplayCoverageDeclarationMatchesCode` 的目的，是把
`docs/RESTRUCTURE-CHECKLIST.md` 里那份「哪些路径被重放覆盖」的清单变成可执行断言
（从 `scoreReportDocument` 做调用图可达性分析，逐条核对声明）。

**它第一次跑就绿了——但有一条是假的。** 我在「未被重放覆盖」那栏写了
`validateParameterValue`（我以为是上报校验的最外层函数），**这个函数在包里根本不存在**，
于是 `reachable[name]` 恒为 `false`，那一条**静默空转通过**。

发现方式：掉过头去 grep 这个名字，零命中。

于是补了一条前置检查：**清单里的每个名字必须在包内真实存在**，否则直接报「名字写错了，
这一条正在空转通过。改清单，不要删检查」。加上之后它立刻把那条揪出来。

**这是本仓库第十次遇到同一类形状**：检查还在跑、还是绿的、但保护面已经空了。
清单、守卫、测试、扫描器——四种载体，一个病因：
**「它通过了」不等于「它检查了」。**
---

## 真机端到端验证（2026-12-10 01:44，报告 `c7e57ad3`）

设备重新插上后第一次跑完整闭环：**App 采集 → 上传 → 服务端判定**。

### 结果：78/D，三条扣分，七条缺口

| 项 | 值 |
| --- | --- |
| 报告 id | `c7e57ad3-d43f-4b5b-8f4f-6d4974199d22` |
| 判定 | **78 / D**，覆盖率 0.94 |
| 扣分 | `HARDWARE_CHANNEL_CONFLICT -30`、`OVERLAY_PATH_CONFLICT -15`、`MODEL_CODENAME_CONFLICT -10` |
| 缺口 | 7 条（含 `DISPLAY_GEOMETRY_INCONSISTENT`、`MODEL_CODENAME_MISMATCH`） |

### 这台机器的实际状态（值得记）

`adb shell getprop` 与 App 读到的 `Build.*` **不一致**：

| 通道 | model | device |
| --- | --- | --- |
| `adb getprop ro.product.model` | Pixel 6 | oriole |
| 报告里的 `system.model` / `system.device` | **NE2213** | **lemonadep** |

也就是说这台机器上至少叠了两层改机：native 属性层伪装成 Pixel 6，Java `Build` 层伪装成
OnePlus NE2213。两个伪装层自己也没对齐，于是本系统的多条独立通道同时报警：

- `MODEL_CODENAME_CONFLICT`：型号 NE2213 的代号应为 `ovaltine`，实测报 `lemonadep`（另一台已登记型号 le2123 的代号）；
- `HARDWARE_CHANNEL_CONFLICT`：`totalRam=12.00 GiB` vs `physicalRam=7.44 GiB`（差 4.5 GiB）、
  `socModel=SM8450`、`selinuxVendorEvidence` 里 exynos/slsi/gs101 指纹与 qcom 声明并存；
- `OVERLAY_PATH_CONFLICT`：镜像内 overlay 路径给出 `rro=lemonadep`、`product_dir=ym` 两个不同代号。

**这是本系统第一次在真实设备上、由真实采集触发完整判定链并给出可解释的结论**，
而不是靠合成 fixture 或离线重放。三条扣分各自的 `detail` 都指向具体字段对比，人工复核可直接跟。

### 这次暴露的两个操作层问题（不是判定问题）

1. **上传不是自动的**：设备上积压了 **12 份待上传报告**，`选择这份报告 → 重试本次提交` 才能发出。
   服务端在此之前 30 分钟内**没有任何 submit 请求**。App 的「整体获取」只采集，不上传。
2. **adb 点击需要取 clickable 节点的 bounds**，不是文字节点的 bounds —— 我按文字位置点了两次都没反应，
   `uiautomator dump` 里 `clickable="true"` 的节点才是可点区域（差 60-90 px）。
---

## 还债：DB 分支终于有运行期证据（2026-12-10）

### 之前的错误结论

我在重构报告里写过「`cluster_store` / `rom_review` 的 DB 分支没有运行期证据——本机无 Postgres」。
**那是错的**：`docker compose` 里就有 `db`（postgres:17-alpine），只是它**没有把 5432 暴露到宿主机**，
所以宿主机上 `go test` 连不上，看起来像「没有库」。

正确做法：**在 compose 网络里跑 Go 测试**，DSN 指向服务名 `db`。

### 结果

```
=== 全量（隔离库 sigmark_test，真实 schema）===
PASS 1065   FAIL 0   SKIP 11
```

之前跳过的 DB 测试现在真的在跑并通过，包括：
`TestAttestationChallengeDatabaseLifecycle`、`TestBaselineAccuracyReadsRealSchema`、
`TestStaleClusterReportsAgainstPostgres`、`TestAccuracyUnknownGroundTruthIsUndecided`、
`TestBaselineFalsePositiveIsCounted`、`TestJudgmentPathNeverReadsGroundTruth`（换成真库仍成立）。

剩下 11 条 SKIP 全部是**容器环境限制**，与 DB 无关：容器里没有 `python`（扫描器守卫）、
没有 `docker` CLI（镜像年龄守卫）、以及需要外部语料/环境变量的几条。

### 三处必须记住的坑（都实际踩了）

1. **绝不能用生产库跑测试**：这些测试会 `insert into reports / device_assets / baseline_devices`。
   脚本先建 `sigmark_test`，用 `pg_dump --schema-only` 灌真实结构，测试只碰它。
2. **PSQL DSN 里的大括号不能省**：`"$Database?sslmode=disable"` 会被 PowerShell 解析成变量
   `$Database?sslmode`（`?` 在变量名里合法），DSN 变成 `.../=disable`，
   连接时报 `database "=disable" does not exist`。必须写 `${Database}` + 拼接。
3. **这些测试不是幂等的**：它们往库里插 fixture，第二次跑会撞上「空库才对」的断言。
   所以脚本支持 `-Reset` 重建测试库。

### 交付物

`backend/scripts/run_db_tests.ps1`：一条命令建隔离库、灌 schema、在 compose 网络里跑测试、核对 ok/FAIL。
用法：`powershell -NoProfile -ExecutionPolicy Bypass -File scripts\run_db_tests.ps1 [-Reset] [-Pattern ...]`。
---

## App 批量上传（2026-12-10，1.33.0 / versionCode 80）

### 为什么做

真机上积压 **12 份待上传**，每份都要点「选择这份报告 → 重试本次提交」，服务端 30 分钟内收不到任何 submit。
「整体获取」只采集不上传（与 `AGENTS.md` 的「默认本地采集、无后台上传」一致），所以人必须一份份点。

### 做了什么

`UploadBatch.kt`（进度模型 + 纯函数文案）+ `UploadCoordinator.submitAll()`（**串行** for 循环，
每份 `begin→freeze→send→finish`，单份 try/catch 只记账不抛出）+ 对话框上的「全部上传」按钮。

三处可见：对话框顶部「上传中 3/12」→「批量上传完成 · 成功 7、失败 4」；正在发的那行标「上传中…」；
失败的行标「上次未送达，仍在待上传」并**留在队列里**。批量跑时三个按钮全部置灰。

### 真机实测（设备 `<SERIAL-NE2213>`）

| 时点 | `reports` 行数 | max(received_at) |
| --- | --- | --- |
| 上传前 | 6 | 12-09 17:44:20 |
| 第一批后 | **13** | 12-09 18:06:04 |
| 第二批后 | **15** | 12-09 18:07:51 |

第一批「成功 7、失败 4」，第二批重跑那 4 份「成功 2、失败 2」——**正好证明「失败不中断、留待补发」能用**：
其中 2 份是瞬时失败，重试即过。

### 一个必须记下来的现象：两份 2026/12/4 的旧报告被服务端拒收

```
submit report rejected: schema=4 fieldSet=34 params=225 metrics=6
  firstInvalid=environment.fileIntegrity (status=AVAILABLE,reason=)
```

**判定：不是本次重构引入的回归。** 依据有三条：

1. 这两份一直躺在「待上传」队列里（12/4 起就没发成功过），不是今天才失败；
2. 库里 22 份**已接受**报告的 `environment.fileIntegrity` 全是 `sizes=` 前缀、549 字符、5 段，
   而那两份是另一种形状——**旧版采集器的格式**；
3. 12/09 那次 `protocol_catalog` 拆分的 A/B 覆盖了 1,270,762 组（含该键的全部字面量与变体），
   输出逐字节相同。

但它们**仍然暴露了一个设计问题**：一份报告因为**一个字段值格式过时**被整份拒收，
其余 224 个字段的证据全部丢弃。对「长期保留报告库」的产品来说，这等于让旧版 App 采集的数据永远进不了库。
是否改成「字段级降级（该字段记 RESTRICTED / 旧格式）」而不是整份 400，需要单独决策——本轮只记录，不擅自改。
---

## 批量上传的计账抽成纯函数（2026-12-10，1.34.0 / versionCode 81）

### 为什么还要再做一版

1.33.0 的「全部上传」在真机上验过（成功 7 失败 4），但那是**运行证据**，不是**每次提交都会跑**的证据：
`submitAll()` 里直接改 `UploadBatchProgress` 的字段，失败隔离与计数没有单测。

### 做了什么

`recordBatchOutcome(progress, id, ok)` —— 纯函数，无 Android 依赖：
`done+1`；成功 `succeeded+1`，失败 `failed+1` 且并入 `failedIds`；其它字段原样保留；不改入参。
`submitAll()` 改为逐份调它，删掉四个局部计数器。

### 单测：`UploadBatchTest` 10 条

- 三份全成功 → `done=3 / succeeded=3 / failed=0 / failedIds 空`；
- **中间一份失败、后面继续成功 → `done=3 / succeeded=2 / failed=1`，`failedIds` 恰好只含那一个 id**
  （这条钉的是「失败不中断」）；
- 同一 id 连败两次 → `failed=2` 但 `failedIds` 只有一个元素；
- `batchProgressText`：running 且 done=0 显示「上传中 **1**/12」；done=total 时不出 13/12。

全量：**44 个测试类 / 272 条通过 / 0 失败**。

### 真机复验（`<SERIAL-NE2213>`）

| 时点 | reports | 说明 |
| --- | --- | --- |
| 上传前 | 15 | 18:07:51 |
| 第一批（2 份旧格式） | 15 | 「成功 0、失败 2」——**失败只记账、不伪造成功** |
| 整体获取 1 份 + 全部上传 | **16** | 18:16:47，界面「成功 1、失败 2」 |

那 2 份 2026/12/4 的旧格式报告仍在队列里，属上一轮已记录的「旧格式整份拒收」问题，不是本次引入。

### 第二台设备：确实只连了一台

`adb kill-server` + `start-server` 之后仍只有 `<SERIAL-NE2213>`。
Windows PnP 只枚举到一个 Android 设备：

```
OK  Pixel 6
OK  Android Composite ADB Interface
```

**结论**：第二条线要么是充电线（不含数据线芯），要么设备端 USB 模式停在「仅充电」。
这属于硬件/线材问题，软件侧已确认没有第二个 ADB 设备可装。目标第 ③ 项因此**外部阻塞**，
不是遗漏——`<SERIAL-PIXEL6>` 上次出现是 12-09 20:xx，之后再未枚举到。
---

## 设备连接诊断（2026-12-10 04:45）

用户重新插了两部手机，`adb devices` 仍只有一台。逐层查下来是两个不同的问题：

### ① 第二部手机：**USB 描述符读不到**（不是 ADB 问题）

Windows PnP 里有一条错误节点：

```
Error  USB  未知 USB 设备(设备描述符请求失败)   USB\VID_0000&PID_0002\8&1FB63BB6&0&11
```

`VID_0000&PID_0002` 的含义是**主机读不到设备描述符**——故障在 USB 层，比 ADB 更下面。
常见原因：数据线只通电源不通数据、USB 2.0 端口供电不足、或设备 USB 状态卡死（需要拔插/换端口）。

尝试用 `Disable-PnpDevice` + `Enable-PnpDevice` 重启该节点，返回「常规故障」——**需要管理员权限**，
本会话没有提权，所以没做成。

### ② 第一部手机：在线但**锁屏**

`<SERIAL-NE2213>` 状态是 `device`，但 `uiautomator dump` 只拿到 29 个节点，
全是锁屏内容（`04:32`、`12月10日周四`、`已充满电`、`已连接到 USB 调试`）。
`input swipe` 上滑之后变成 92 个节点，仍然是锁屏 + 一条 USB 调试通知。

**结论**：UI 驱动的测试（点「整体获取」→「全部上传」）现在做不了——
既需要**解锁手机**，也需要**第二台真的枚举成 ADB 设备**。
两条都不是软件侧能解决的，已如实记录；设备一好就能继续。
---

## 旧格式字段不再让整份报告被拒（2026-12-10，字段级降级）

### 问题

真机上有 2 份 2026/12/4 的旧报告永远发不出去：

```
submit report rejected: schema=4 fieldSet=34 params=225 firstInvalid=environment.fileIntegrity
```

**一个字段的值格式过时 → 整份 400 → 其余 224 个字段的证据全部丢弃。**
对「长期保留报告库」来说，这等于旧版 App 采的数据永远进不了库。

### 做了什么（最保守口径）

`protocol_downgrade.go`：**只对「值不合法」这一种情况降级**——该参数改成
`UNAVAILABLE / INVALID_VALUE`、`Value` 置 nil、写一句说明「服务端按字段集 34 不认这条值的格式，
已按未读归档」，然后**整份复验**（参数级复验抓不住重复键、时序实验、账本这些跨行约束）。

`main_submit.go` 的 `if !report.valid()` 分支里先试降级：降级后仍不合法 → 保持原 400。
`field_set_ahead` 一个字没改。

**四处没按字面做，都有理由**：

| 偏差 | 理由 |
| --- | --- |
| 用 `INVALID_VALUE` 而不是新造 `LAN_VALUE_REJECTED` | `reason` 是跨语言枚举（服务端 / Android `ReadReason` / Web 三份词表）；新造词会让**降级后的报告自己非法**，功能 100% 失效。`INVALID_VALUE` 是现成词，`suppressProjectedKernelChannels` 早就在用它做同一件事 |
| 顺手挪了覆盖率账本一格 | `validCoverage` 按行状态扣账，AVAILABLE→UNAVAILABLE 而账本不动，落库正文就过不了自己的校验 |
| 只降级 `Status==AVAILABLE && Value!=nil` 的行 | `RESTRICTED` 带值、`AVAILABLE` 带 errno 是**两个维度互相打脸**，不是「值不合法」。放宽会把权限证据（`RESTRICTED+errno 13`）悄悄抹成「值不合法」 |
| 降级行多写一句 Note | 只改成 `UNAVAILABLE/INVALID_VALUE` 看起来像「手机读到了但解析不了」——那是谎话，手机明明交了值 |

### 验证

- 新增 10 条测试，含**真实语料护栏**：75 份真实报告降级列表必须全空（防误伤）；
- 真报告正向：225 行 → 降级 1 行、仍可用 209 行，`environment` 账本 34/2 → 33/3；
- 重放 `D0F3B3BF…E458` 逐字节相同（判定链没被改）；
- DB 测试（真 Postgres）`ok 7.199s`。

### 风险（写在这里，别当它不存在）

1. **进库 ≠ 有证据**：降级后该字段永久变成「没读到」，覆盖率下降，极端情况落到 R8（不出版分数）。
   旧报告能进库了，但结论强度比重新采一次低。
2. **上限 8 是拍的**：字段集大改导致一整片格式过时时，这个口子救不了，仍然整份 400。止疼药不是疫苗。
3. **它改了一处客户端自报的数**（coverage 账本）。让正文自洽，但不是真值——拿 coverage 当精确审计账本的人会看到一次来源不明的 available-1。
4. **降级口径现在是已落库正文的一部分**：以后改 reason 或 note 文案，同一份旧报告重试会「同 id 不同内容」→ 409。**改这段代码等于改数据。**
5. **形状错从「可疑信号」降成「少一条」**：故意写坏一个字段，效果和干脆不上报该字段一样（后者一直允许），所以没有新增逃逸路径；但以后想靠 400 抓采集器的格式 bug 就抓不到了，只剩 `grep downgraded` 日志，而日志会轮转。**这是这次改动真正的盲区。**
6. 旧 schema（2/3）没有账本，降级不可用，仍然 400。
---

## 降级生效的线上证据（`backend/scripts/downgrade_probe.py`）

单元测试证明不了「线上那一份真的会接受」——中间还隔着 HTTP 契约、限流、字段集闸门、防重放。
设备 ADB 不稳，不能每次改动都指望人手点一次，所以写了个探针直接模拟设备上报。

### 结果

```
种子：223 行真实报告，把 environment.fileIntegrity 改成旧格式
POST /api/v1/reports → HTTP 201 {"reportId":"78196172-…"}
落库状态：UNAVAILABLE|INVALID_VALUE
结论：降级生效 —— 报告被接受，目标字段按未读归档
```

### 探针自己踩了四个坑（都不是被测逻辑的问题，但都值一记）

1. **服务端 `decodeStrict` 拒收 `id`**：库里的正文带 `id`（落库时写的），上报契约不接受它，
   多一个未知字段就 400。而且**错误详情只进日志不进响应**（响应只有 `{"error":"invalid_report"}`），
   所以不能靠响应试错——必须按 `Report` 的 json tag 白名单过滤。
2. **种子里的一次性挑战值已被用过**：重投被判 `attestation_challenge_invalid`（防重放正常工作）。
   探针于是先剔掉 `attestationChain` / `attestationChallenge` 两个参数。
3. **服务端自己分配 reportId**：客户端那行 id 根本不在契约里，所以查库要用**响应里的 `reportId`**，
   拿本地 uuid 去查永远查不到。
4. **创建成功是 201 不是 200**：第一版断言写死 200，明明降级生效却判成失败。

第 4 条尤其值得记：**探针的红不一定是被测逻辑的红**，也可能是探针自己的断言写错了。
这与本仓库前面十次「守卫空转」是镜像问题——那边是绿得没意义，这边是红得没意义。

### 清理

探针会在库里留下测试报告。本轮跑完手工清了 5 份（按 `INVALID_VALUE` 标记与时间窗），
库回到 16 份、最新 `2026-12-09 18:16:47`（真机上传的那一份）。
生产库不该有测试残留——这一点写在探针输出的最后一行（给出 delete 语句）。
### 反例断言（同日补齐）

只证明「旧格式能被接受」是不够的——那样一个把 `status` 写成 `BOGUS` 的报告也会被当成
「值不合法」降级，于是任何垃圾都能进库。探针现在跑**两个方向**：

```
=== 正向：旧格式 fileIntegrity ===
HTTP 201  → 落库 UNAVAILABLE|INVALID_VALUE     降级生效
=== 反例：status 写成不认识的值 ===
HTTP 400  {"error":"invalid_report"}           符合预期——结构性错误仍然整份拒收
退出码 0
```

这条反例钉的是降级口径的另一半：**值不合法 ≠ 结构不合法**。
没有它，探针只能证明「能接受」，证明不了「该拒的还拒」。
---

## BL27：报告自报的 coverage 账本与实存参数行数不一致（2026-12-10 深挖发现）

### 证据（线上库，报告 `809e959b`）

```
ledger 合计          291
实存参数行           225
ledger available     269
实存 AVAILABLE 行    207
```

**账本比实际多了 62 行、其中 62 行「已获取」根本没有对应行。**

按组拆开，差异集中在采集受限的组：

| 组 | 账本合计 | 实存行数 | 差 |
| --- | --- | --- | --- |
| **sensors** | **42** | **5** | **37** |
| environment | 36 | 29 | 7 |
| runtime | 23 | 18 | 5 |
| cellular | 20 | 15 | 5 |
| app | 11 | 6 | 5 |
| media | 17 | 15 | 2 |
| battery | 17 | 16 | 1 |
| system | 61 | 57 | 4 |
| cpu / display / memory / network | 相等 | 相等 | 0 |

### 为什么这是「误导」而不是小瑕疵

1. 控制台把 `coverage` 当**证据账本**展示（`reports.ts` 的 `CoverageGroup`），
   上面那行「269 已获取 / 18 待确认」读起来就是「有 269 个值拿到了」——
   而实际只有 207 行带值。**读者会高估证据量**；
2. 这份账本随报告体一起归档，半年后回看仍然会这么说；
3. 最刺眼的是 `sensors`：账本说 42，实际只存了 5 行。差得越大越像「采集器在替设备吹牛」，
   哪怕它只是计数口径不同。

### 为什么判分没受影响（重要）

判定链的覆盖率**不是读这份账本**，而是 `scoreWeightedAndCoverage` 按轴自己的
`Coverage` 现算（`score.go:510`）。所以这条不影响分数与档位——
**它只影响人看到的那一栏数字**。这一点必须先说清，否则会把「展示问题」误报成「判分被污染」。

### 三种可能的原因（尚未定论，不猜死）

1. **计数口径不同**：客户端按「字段集里这一组有多少个字段」计数，按「这一组实际发出了几行」发送。
   `sensors` 42 vs 5 最像这种——传感器组字段多、实际能读到的少；
2. **客户端把「尝试读」算成 available**：读失败但没有行落库的墓碑没发；
3. **服务端在落库时丢了行**（例如重复键合并、超长截断），但账本原样保留。

**要判定是哪种，得看 App 采集侧的计数代码**——本轮没做（不在写作用域，且需要真机验证）。

### 该修哪一侧（两个方向，代价差别很大）

- **展示侧（便宜）**：控制台在账本与实存行数不一致时同时显示两个数
  （例如「已获取 207（自报 269）」），并注明差异；
- **采集侧（贵）**：让客户端只按「实际写进 parameters 的行」计数——
  但那要改 App、发版、真机复验。

### 结论更正（同轮内）：**这不是缺陷，是我看错了**

写上面那段之后我去读了控制台代码，`main.tsx` 的 `SnapshotCoverage` **早就把两笔数分开展示**：

```
手机快照 291 项 · 归档明细 225 项 · 仅本机 66 项
```

表格每行也是 `归档 X / 自报 Y` 两列。也就是说：

- 「手机快照」= 设备采集到的字段总数（含**只存本机、不上传**的私有字段）；
- 「归档明细」= 真正发上来的行；
- 「仅本机」= 两者的差，**界面明确写着**。

采集侧的设计本来就是「采集面 > 上传面」：有些字段只在本机可见（隐私或体积原因不上传）。
所以 291 vs 225 **是设计如此**，不是账本吹牛。

**判分侧**同样不读这份账本（`scoreWeightedAndCoverage` 按轴现算），这一点上一段说得对。

**教训（写在这里，因为它比这条“缺陷”值钱）**：
我拿到「291 ≠ 225」第一反应是「数据在骗人」，然后在同轮内自己推翻了。
**如果我不去读展示层就往台账里写一条缺陷，下一个人会花时间修一个不存在的东西**——
这与本仓库前面十次「守卫空转」是同一类错误的镜像：那边是绿得没意义，这边是**红得没意义**。

判据：**在把「数字对不上」记成缺陷之前，先找到那个数字被谁显示、按什么口径显示。**
---

## 数据误导专项审计（2026-12-10，三路并行）

三路都是「只读审计 + 修最危险的一条」，每条发现都带文件行号与测试证据。

### 路一：静默截断（上限落在「结论」上时，一处都没做）

扫了 22 个带上限的读点，**14 个已经带 `total` / `truncated` / `cursor` / `hasEarlier` / 「另有 N 条」/ 413**。
所以「凡 limit 必有罪」在这个仓库**不成立**。真正的规律是：

> **上限落在「列表」上时做对了；上限落在「结论」上时一处都没做。**
> 列表少给几条，读者会自己发现；**结论少给一半证据，读者只读到一句「一致」。**

8 条发现全部落在「输出是 verdict / 判据 / 被签名的结论」的端点上。修了最危险的两条：

| 修了 | 危险在哪 |
| --- | --- |
| `asset_drift.go` 的 `LIMIT 200` | **截断方向正对着「稳定的假象」**：`ORDER BY received_at DESC` 砍掉的是**最早**的采集，而「这台机器以前是另一套核集」只可能藏在最早那几份里。产物还进了**被签名的**证据包字节——第三方看到的是签过的「全部一致」 |
| `codec_family_asset.go` 的 `limit 200` | 窗口外那一族看不见 → verdict 退回 `single-family`，即**「干净」**。而代码注释里就写着真实发生过：同资产 13 份 `c2.qti.*` + 7 份 `c2.exynos.*` |

改法都是：上限变常量 + 取 `LIMIT n+1` + 纯函数判定截断 + **`verdictText` 自己改口**
（「只覆盖最近 200 份…『全部一致』只在这个窗口内成立」）——因为会被签名、会被人读的是那句话。

### 路二：错误被吞（最要命的一条：注释写着「必须写进响应」，代码只写了一行日志）

`adversary_survivability.go` 的盲测集读取失败 → `blind = {}`，于是**保留样本被算进计数与平均 S**，
而响应里还在发「盲测集计入行数但不计入平均」。**那句话在有错的那一版里已经是假的。**

实测偏差：同一批两份采集，保留样本 S=1、在用样本 S=0 → 读成功时平均 **0**，读失败时平均 **0.5**。

修法：把「清单内容」与「读到了没有」**绑成同一个值**（`surviveBlindSet{Excluded, Err}`），
只传 map 的旧写法现在**编译不过**；补 `blindSetStatus: excluded|unavailable` 与 `unreadableReports`；
读失败时 note 明说「这一版把保留样本也算进去了、不能与前几轮对比、不能拿它给规则打分」。

### 路三：展示口径（同一屏两句话互相打脸）

`consistency.tsx` 的 `driftHeadline()` 用 `captures.length` 数采集次数，而后端 verdictText 用的是
**comparable**（读不到核集的那几次不算）。两个数**并排印在同一屏上**。新测试实证：同一 payload，
前端 **4 次**、后端 **3 次**。

改法：数后端随每份采集已经算好并落在 wire 上的 `fingerprint`，差额点名写出来
（「另有 K 次采集读不到核集，不计入」）；全都读得到时一个字不加。

### 三路都推翻了任务书的一部分假设（记下来，免得下次重报）

- 不是「凡 limit 必有罪」，而是「上限落在结论上才危险」（见上）；
- `x, _ := probe.verdict()` 第二个返回值是 **basis 字符串**不是 error；
- `parameters, _ = suppressProjectedKernelChannels(...)` 第二个返回值是 `[]kernelProbe`，
  **降级已经写在 parameters 里**（`Status=UNAVAILABLE` + reason + note），上游看得见；
- `main.tsx` 的「手机快照 / 归档明细 / 仅本机」三项**不是缺陷**（BL27 已自我更正）。

### 未修、等排期的（按危险度）

`score_snapshot.go` 的 `{"all":true}` **LIMIT 1000 且 `received_at ASC`——丢的是最新的报告**，
会把「全量复算」变成「复算了一批旧数据然后宣布新口径没问题」（台账 N 类：验证方法自身在骗人）；
`rom_review` 的 drift/previous 读失败、`cluster_store` 的 staleness 读失败、
`accuracy` 的 active 计数读失败、`builds` 的发布状态读失败，都还是「读失败 = 正常没有」的形状。
`adversary_snapshots` 没有状态列，历史里那一刻的平均 S 仍带偏差，趋势图上看不出来。
---

## 收敛：把剩下五处「读失败 = 正常没有」改成「未知」（2026-12-10）

上一轮审计列出、本轮修完的五处：

| 位置 | 之前 | 现在 |
| --- | --- | --- |
| `score_snapshot.go` `{"all":true}` | LIMIT 1000 静默截断，且排序 `received_at ASC` **丢的是最新的报告** | 新增 `truncated` / `scanLimit`，注释写明「上限必须自己会说话：撞上时要说清丢的是哪一端」 |
| `rom_review_http.go` | drift / previous 读失败 → 字段直接缺失（与「真的没有」同形） | 补「不可用」状态 + caveat，仿 `evidence_package.go` 已有的写法 |
| `cluster_store.go` 陈旧检查 | 失败 → `staleReports=0` + 空 hint，与「真的不旧」同形 | 回执补「检查失败，这个数字未知」 |
| `accuracy.go` 活跃计数 | 失败 → `active=0`，note 却说「库里没有活跃报告」 | `Active` 改 `*int`，失败发 null 并改口；理由与 `Accuracy` 用 `*float64` 完全一样 |
| `builds.go` 发布/心跳 | 读失败显示成「没有已发布版本」/「worker 离线」 | 三态化：`reported` / `absent` / `unknown`；unknown 时 `workerOnline` 发 null |

**共同形状**：这些错误的危险不在于「数字少了一个」，而在于**失败被显示成一种具体结论**。
「没有已发布版本」会让运维去重新发布；「库里没有活跃报告」会让人去采集；
而真相可能只是「我们没读到」。

### 前端同步：不再硬编码后端已经会说的事

`adversary.tsx` 里两句硬编码（「已剔除盲测集」）现在由 `blindSetStatus` 驱动，
文案集中在新的 `adversary-blind-set.mjs`；`unavailable` 时显示「盲测集未读到：这里的平均 S 包含保留样本，
不可与前几轮对比」，盲测集计数显示「—」而不是 0（0 与「真没有保留样本」同形）。
导出 Markdown 走同一函数——**同一屏不能一边改口一边照旧**。

### 本轮的流程教训

后端那一路的最终回复是**半截思考文本**（它探到作用域外的 `v1_acceptance.py` 就断了），
所以我**没有采信它的汇报**，而是自己跑了 `go build` / `go vet` / `go test` / 重放 /
逐条 grep 它声称改过的地方。结果：改动确实落地、编译干净、测试全绿、重放逐字节相同。

**agent 的报告不是证据，树的状态才是。** 这与本仓库前面几次教训同源
（「它通过了」≠「它检查了」；这次是「它说了」≠「它做了」）。
---

## 收敛：控制台七处「三态同形」一次收完（2026-12-10）

判据统一成三种状态，没有第四态：

| 状态 | 判据 | 输出 |
| --- | --- | --- |
| 有值（含空数组 / 空串） | 后端算过 | **原话，一个字不改** |
| `null` 或枚举 `unknown` | 后端**明确**说算不出来 | 「后端明确说这次算不出来」 |
| 字段缺失 | 本该有却没有 | 「这一版接口没有给这个字段」 |

「本该有」的证据只有一条，逐处写进注释：**Go 结构体没有 `omitempty` ＋ 前端类型是必填**。
这样才能把「旧后端不发」与「读失败」分开——否则会凭空吓人。

收的七处：`blockedButScored`、`scoringRelevant`、`totals`、可用率、`drift` 的 `default` 分支、
`trend` 未知方向、`disguisedReports` 缺字段。顺手收掉 3 处同形状（通道差异表 / 通道覆盖表 / 抽样文案）。

文案集中在新的 `unknown-states.mjs`，页面只做委托；DOM 上留 `data-*-state` 区分 `explicit` 与 `absent`。
**另有 5 处经证据判定为不需要改**（空数组是结论不是缺失、`families:null ≡ 空库` 等），逐条写进注释。

验证：web **262 pass**、`tsc` 干净、`vite build` 成功；Go 全绿、重放逐字节相同。
「会失败」的证据：把判定在临时副本里改回旧行为，**16 条断言立刻红**。

---

## 新缺陷候选（2026-12-10 缺陷狩猎，未修，等决策）

### H1 · `VIRTIO_DRIVER_LOADED` 在当前语料上永不触发，且 RESTRICTED 不留痕 —— **已修·有守卫**

`system.virtualModules` 在 75 份语料里 **64/64 都是 RESTRICTED**、`AVAILABLE` 为 0；
而该通道只在 `AVAILABLE` 时参与，`firmwareReadDeniedDeductions` 里也**没有它**。
于是「问了、被拒」在判定文档里一个字都没有——**沉默被读成干净**。

还挂在 `scoreDirectChannels` 上，比对视图会说它是判定输入，实际 0 次参与。

**边界**：这不是死代码（哪天有 ROM 允许列 `/sys/module` 它就活），是「当前语料空转」。

### H2 · `CPU_CORE_COUNT_MISMATCH` 的原因码文案与代码方向相反 —— **已修·有守卫**

`score_reasons.go` 写「…或 coresConfigured **大于** cores」，而代码是 `cores > configured` 才报；
文案里那半句「cpuParts 核数之和」对应的判据 **BL16 就已否掉、代码已删**。

这不是纯注释：原因码文案就是运维在缺口列表里读到的那句话，也是跨语言标签守卫的对账基准。
台账 BL15 写的是「可用核数 > 配置核数」——与代码一致、与 `score_reasons.go` **相反**，两份文档自己打架。

### H3 · 同一颗芯片被扣两次：`FOREIGN_PROFILE`(30) + `SOC_FREQ_TABLE_MISMATCH`(12) —— **已修·有守卫**

75 份语料里 **16 份同时带这两条**，两条 detail 都指向 gs101（一条说实测画像等于 gs101，
另一条说内核频率表是 gs101 的阶梯）。而 R2 的口径是「同一根因只算一次」。

数值影响示例：声明轴 30+15+12=57 → 43，总分 77/D；去掉重复的 12 是 82/D。band 不变（cap 已压 D），
但 `value` 是排序键，台账上同一事实两行账。

**修法必须条件化**：只有 SOC_FREQ 的 owner 与 FOREIGN_PROFILE 已指认的芯片**相同**时才降权；
owner 是第三颗芯片时两条都留——那是两个不同的谎言。
**反方证据照实说**：设计文档把四条扣分并列累加，但从没为「FOREIGN_PROFILE 与 SOC_FREQ」
写过「两条不同事实」的论证——是**从没被审过**，不是已裁决。

### H4 · 同一个键的同一个缺口出现两次（6/75） —— **已修·有守卫**

`environment.overlayDeviceCodename` 的 `UNAVAILABLE` 缺口在同一份报告里出现两次
（axis/reason/keys 完全相同），因为 overlay 出口与 `unreadableChannelGaps(hardware)` 各发一条。
其中 `865f1255` 是 **A/100** 的干净机。

这与 `score.go` 的注释「a key that two channels failed to read is one gap」相反：
去重只在单条 gap 内部做，跨 gap 不做。
### H2 / H4 修复记录（2026-12-10）

**H2**：`score_reasons.go` 与 `score-view-labels.ts` 两处文案改成与代码一致
（「可用核数 cpu.cores 大于内核配置核数 cpu.coresConfigured（能用的核不可能是硬件里没有的）」），
删掉已随 BL16 一起消失的「cpuParts 核数之和」。
守卫 `TestCoreCountReasonWordingMatchesTheCodeDirection`：**只在那条常量/标签上方紧邻的注释块里**断言
（整文件禁「核集」会误伤——`cpu.cpuParts` 本来就叫核集），定位不到常量时 Fatal 而不是跳过。

**H4**：`dedupeScoreUndetermined` 按 `(axis, reason, 排序后 keys)` 去重，保留第一条，
在 `orderScoreUndetermined` 之后调用。**只合并三元组全同的**——不同 reason、不同键集不合并。

重放逐份核对（75 份）：**判定变化 0 份**（value/band/coverage/deductions 全同），
缺口 381 → 375，6 份各少一条重复（`004b1248` / `18fcffaf` / `78ba4b3d` / `865f1255` / `8f6be03f` / `9af00095`），
**没有任何一份新增缺口**。那份 100/A 的干净机 `865f1255` 现在 3 条缺口、无重复。

**残留风险（agent 主动报告，记下来）**：
① 近重复（三键缺口 + 单键缺口共用一键）**不合并**——按本轮口径是对的，但读者可能仍觉得说两遍；
② `scoreUndetermined` 现在只有三个字段，将来若加 detail，两条通道的 detail 可能不同而第一条静默胜出，
那时要回来重审去重函数；
③ 语料守卫在快照缺席时 Skip（不是假绿，但 CI 弱）。
### H1 / H3 修复记录（2026-12-11）

**H1**：`system.virtualModules` 行存在但非 AVAILABLE 时，判定文档发一条**命名缺口**
（`Reason` 用该字段自己的状态：RESTRICTED / UNAVAILABLE / ERROR），**只记缺口、绝不扣分**；
行不存在 → 沉默；AVAILABLE 空串 → `UNPARSEABLE_VALUE`（设备答了、我们读不懂，不是 `none`）。

**「没采集 ≠ 被拒绝」的三条活证据**：① 先判存在再判状态；② 字段集 25 的 11 份完全无该行，
重放 **+0 缺口、逐字节不变**；③ 三种非 AVAILABLE 状态各自保留原名，不合并成一句「读不到」。

重放隔离 A/B（同树开关钩子）：**判定 0 变化**（value/band/coverage/deductions/caps 全同），
缺口 **375 → 439（+64）**，正好 64 份 RESTRICTED 各 +1，11 份 absent +0。
含 4 份 **A/100** 的机器（`5a03dfbc` / `46723cef` / `865f1255` / `96be9e85`）分数仍是 A/100，
**但它们不再把一条没答上的通道说成干净**。

**H3**：先让 `FOREIGN_PROFILE` **说出它指认的是哪颗芯片**（`foreignProfileChip`：按 id 排序扫 `socProfiles`，
两个候选就返回空——不替报告挑一颗），再让 `declarationFreqAbsorbed` 作**唯一**合并判据，三个条件缺一不可：
频率表确实产出了矛盾判定、`socFreqLadderOwner` 认得出、且 `==` FOREIGN_PROFILE 指认的那颗。
成立时 12 分并进 30 分那条扣分的 `detail/keys`，**SOC_FREQ 那一行不再出现**。

A/B（75 份，前=切回旧行为重跑）：**16 份各少一条 12 分**（声明轴 −12，总分 +5 = 12×40%），
**band 变化 0**——这 16 份都带 `DECISIVE_FOREIGN_PROFILE`（R5 已压 D），且即便不看 cap，
77→82 / 73→78 / 67→72 也都在 [70,85) 的 B 档内。其余 59 份判定 0 变化（其中 27 份只改了 detail 文案：现在点名 gs101）。

**反证（都做过，贴了红）**：把 `foreignProfileChip` 强制返回空 → 2 条红；把 `declarationFreqAbsorbed`
直接返回空 → 2 条红，且报出「16 份仍然把同一颗芯片扣了两次」并列出 id；把它改成一刀切 → 2 条红
（第三颗芯片 / owner 认不出时必须保留 12 分）。

**残留风险**：① 30 分从 overlay 出口发是写作用域内的折中（只有它同时拿到 parameters + hardware），
长期应把 parameters 传给 `declarationHardwareOutlet`；② 频率表判据会重算一次 `hardwareFactsLabel`，
生产入口同源、测试输入才可能分叉；③ `foreignProfileChip` 只认识三条 foreign 通道，将来新增要同步教它
（不教只会**不合并**，不会误合并）；④ `docs/DEVICE-FINGERPRINT-MATRIX.md` 还引用旧 detail 文案。
---

## 第二轮缺陷狩猎（2026-12-11，找到三条高置信缺陷，未修）

**先做了一件基线卫生**：`backend/var/replay-refresh.json` 原来是 H1/H3/H4 之前的旧基线
（与当前树有 69/75 缺口差异、16 份核心字段差异）。本轮**已用当前树重生成**，
它就是现在唯一可信的基线——以后每轮的「逐字节相同」都以它为准。

### H5 · 真伪轴第 1 对「机型/代号 ↔ 核集」75/75 永远判不出 —— **已修·有守卫**

`authenticity.go` 把 `system.model` / `system.device` 送进 `coresPair`，
而 `readAuthenticityDeclaration` 只查 `socProfiles`（`gs101` / `sm8450` 这类 **SoC id**）
与 `socAliases`（`Tensor` / `Snapdragon 8 Gen 2` 这类**营销名**）。
手机型号与代号（`Pixel 6` / `oriole`、`NE2213` / `lemonadep`）不在其中，于是 `declared.known` 恒为 false。

**证据**：75 份里该 pair 状态 **unknown 75/75**，agree/conflict 0；而三个输入键
（`system.model` / `system.device` / `cpu.cpuParts`）**AVAILABLE 75/75**——不是没读到。

**现有测试把空转遮住了**：`authenticity_test.go` 用 `system.model="Tensor"`（现实中不存在的型号）
造出 agree/conflict，让这条 pair 看起来在工作。

### H6 · 控制台把 `field_set_no_environment` 当成闸门，A/100 的机器会同时显示「没有结论」 —— **已修·有守卫**

后端对任何 fs<26 都追加这个原因码，但 `scoreWithholdsVerdict` **并不因它收分**。
前端 `score-view-sections.ts` 的 `gateBlocked` 把它算作闸门，于是：

- 11 份 fs=25 报告里 **9 份已给分**，其中 `6954b0c9` 是 **A/100**——
  面板会同时显示「A / 100」和「这份报告没有结论，原因如下」；
- 另两份真正的停分原因是 `declaration_blind_and_undecisive`，但界面说
  「**不是读到的数据不够，而是缺少判定需要的那条通道**」——**正好说反**。

### H7 · `MODEL_CODENAME_MISMATCH` 标签说「不扣分 / 表未全覆盖」，实际 20/20 同时扣 10 分 —— **已修·有守卫**

`score-view-labels.ts` 的文案写「表未全覆盖、不扣分」，但同一对
（`model=NE2213` / `device=lemonadep`）在 20/75 份里**同时**产出 10 分 `MODEL_CODENAME_CONFLICT`，
且 detail 明说 `lemonadep` 属于已登记的 `le2123`——表并不缺。

同一份报告、同一对键：一条扣 10 分说「属于两台不同机型」，另一条缺口说「没进入判断」。
`model_codenames_test.go` 把这两条同时断言成了契约。

### 另两条同族（记账）

- `SOC_UNREGISTERED`（24/75）说「没有可对照的基准」，同报告 `FOREIGN_PROFILE` 却精确匹配 gs101 画像；
- `HARDWARE_CHANNEL_CONFLICT` 的 `Keys` 用 `scoreAvailableKeys(hardware)`（**所有** AVAILABLE 证据行），
  而不是 `conflictBasis` 命中的通道——归因过宽，17/75 与 `MODEL_CODENAME_CONFLICT` 共享 `system.device`。

### 一条观察项

`system.bootQemu` 64 行全是 UNAVAILABLE（11 份 fs=25 无该行），于是 35 分 QEMU 通道与两个缺口分支
在 75 份里 **0 次命中**。与 H1 同形，但「UNAVAILABLE 在真机上是预期状态」，
要不要像 H1 一样留命名缺口需要产品裁决——**先记账不动**。

### 新增守卫

`TestForeignProfileChipCoversEveryForeignProfileChannel`：AST 两头算——
生产侧扫所有 `foreign_profile:<key>` 字面量，识别侧扫 `foreignProfileChip` 的 switch/map/case，
断言前者 ⊆ 后者。**反证过两次**：删一个 case → 红并点名 `cpu.cpuCapacity`；
临时加一条 `foreign_profile:gpu.family` → 红并点名它。
*（这条守的是 H3 的残留风险：新增第四种 foreign 通道时若不教它认 owner，会静默不合并。）*
### H6 / H7 修复记录（2026-12-11）

**H6**：前端新增 `verdictWithholdingReasonCodes`，**只含后端 `scoreWithholdsVerdict` 真正会收分的四条**
（`field_set_too_old` / `coverage_below_floor` / `weights_all_zero` / `declaration_blind_and_undecisive`）。
`gateBlocked` 不再包含 `field_set_no_environment`；原因拆成 `verdictReasons`（只在未给分时进「为什么没有结论」）
与 `advisoryReasons`（环境缺口等说明）。已给分时 `ScoreUndecided` 整块不渲染，改渲 `ScoreEnvironmentNote`；
未给分时附注明确写「它们不是本次停分的原因」。

**H7**：标签改成「型号与设备代号对不上：这是两个字段互相打架，不是表里没有这个型号。
若该代号属于另一台已登记机型，会另记一条扣分」；同屏存在 `MODEL_CODENAME_CONFLICT` 时，
缺口文案追加「同屏的扣分项可能已就此扣分——两者是同一对字段的两个面向」。

**反证（都贴了红）**：把 `gateBlocked` 改回含 `field_set_no_environment` → 3 条红，
其中一条实测渲染出 `scored=true` 却含「没有结论」；把 `note` 改回用 `gateBlocked` → 红，
文案变成「不是读到的数据不够，而是缺通道」；H7 标签改回旧文案 → 2 条红（「表未全覆盖」仍在）。

web **269 pass**（新增 7 条）、`tsc` 干净、`vite build` 成功；Go 全绿；重放与基线
`9C573ADD…40242DC` **逐字节相同**（本轮只改前端）。

**两处后端注释仍在说反话**（agent 指出，我确认，留待单独清理）：
`score.go` 仍把 `field_set_no_environment` 称作「环境闸门」并说五个码是「为什么没有结论」的完整枚举；
`score_reasons.go` 第 20 行仍写 `MODEL_CODENAME_MISMATCH`「只报缺口、不扣分 / 表覆盖不全」——
**前端旧标签就是从这句抄来的**，留着会继续误导下一个实现者。

**一个可选的后端契约硬化**：现在「哪四条会收分」是前端硬编码清单，后端新增收分条件时前端不会知道。
彻底消除的办法是后端在 `undecidedReasons` 里带 `blocksVerdict` 标志，或返回顶层 `verdictWithheld`。
### 第 4 轮：清反向注释 + H5 哨兵（2026-12-11）

**三处注释改成正话**（纯注释，零逻辑改动）：
① `score.go` 明确写出「五个码里只有四条会收分，`field_set_no_environment` 只是环境说明」，
并写明「这里以前把它叫字段集闸门，于是读者会以为 fs=25 的报告一律没有结论——实际常常照样拿得到分数」；
② `score_reasons.go` 的 `MODEL_CODENAME_MISMATCH` 改成「缺口 0 分 ≠ 这一对键不扣分，
同一对两侧都登记过时会另出 10 分 `MODEL_CODENAME_CONFLICT`」；
③ 测试探针里重复那句话的注释一并改。**前端旧标签就是从②那句抄来的。**

**H5 哨兵**：`TestH5AuthenticityModelCoresPairJudgesNothingInTheRealCorpus` 读 75 份真实报告，
断言第 1 对 `agree+conflict > 0`。每次运行**都会打印分布**：

```
第 1 对分布：agree=0 conflict=0 unknown=75
归档 AVAILABLE：system.model=75 system.device=75 cpu.cpuParts=75
75 份全部落在「不是登记表里的 SoC 名」分支
```

**默认 Skip**（`SIGMARK_H5_SENTINEL=1` 才真跑，`scripts/h5_sentinel.ps1` 一条命令）——
理由：常驻一条红会让「红」失去信息量，真正的回归红会淹在噪声里；但分布仍然每次都打出来，
谁跑 `-v` 都能看见 75/75。

**H5 修法判断（agent 量过语料后给的）**：**建映射，别删 pair**，而且要建「型号 + 代号」两张、
值必须是**集合**：`NE2213`（一加 10 Pro）= SM8450、`lemonadep`（一加 9 Pro）= SM8350，
那 20 份的核集 18 份是 SM8450/SM8475、2 份是 Tensor G1——只建型号侧抓不到代号侧的谎。
覆盖 9 条映射即可让 34/75 份真的判出东西（约 12 agree + 20 conflict），且这些映射**本来就写在我们自己的注释里**。

**唯一的雷**：别把型号/代号塞进 `socAliases` 图省事——`declaredSoc` 还查 `system.board` 与
`cpu.hardware`，那份快照里 `cpu.hardware` 有 12 份就是代号；一旦混进共享表，
`socModel` 为空的报告会从「未登记 SoC」变成真硬件比对，band/value/75 份重放/5 份金标全跟着动。
**映射必须是这一对私有的解析器。**
### H5 修复记录（2026-12-11）

**做法**：给这一对建**私有**映射表 `modelCoresExpectations`（12 个键 / 9 条登记），
`model` 与 `device` 各自 → **允许的 SoC 集合**；`authenticity.go` 的第 1 对改走 `modelCoresPair()`。
`socAliases` **一个字没动**（那条雷没踩）。

**解析规则**：两侧都登记 → 交集为空即 conflict（「自称的机型和自称的代号指向两颗不同的硅」），
交集非空则核集必须精确等于其中一颗；只有一侧登记就与那一侧比；两侧都没登记 → unknown，
话术从「不是登记表里的 SoC 名」改成「**型号/代号不在映射表里（登记缺口，不是矛盾）**」。

**效果**：该 pair 从 **75/75 unknown** 变成 **agree=14 / conflict=20 / unknown=41**——
34 份真的判出东西，20 个 conflict 全是 `NE2213/lemonadep`（自称一加 10 Pro，却报一加 9 Pro 的代号）。
**判定 0 变化**：重放与基线 `9C573ADD…40242DC` **逐字节相同**，另做全量指纹（把 authenticity 置空后
比 value/band/decisive/coverage/三轴/caps/deductions/undetermined）两次相同。

**golden 改了 5 份 7 行，全在 authenticity 内**：`score-mi8` 的 state 从 unknown 变 agree（核集与 sdm845 精确一致）、
note 从「4 对一致/4 对无法判定」变「5 对一致/3 对无法判定」；另 4 份只改 detail 话术（型号不在表里）。

**哨兵转绿**：`SIGMARK_H5_SENTINEL=1 go test -run TestH5` → PASS，日志 `agree=14 conflict=20 unknown=41`，
「走『不是登记表里的 SoC 名』分支 **0 份**」。哨兵文件本身没改——它本来就是为这一刻写的。

**七条反证全红过**（都还原了）：把 NE2213 配上 lemonadep 的 SoC → 红（「指向两颗不同的硅」）；
表项指向未登记 SoC → 红；全部降成 public（无 verified）→ 红；加第 13 条键 → 红（超上限）；
删掉 dipper → golden 红；表键换成 socProfiles 的 id → 红（命名空间混用）；
表键换成 socAliases 的营销名 → 红（「declaredSoc 还查 cpu.hardware，会让 band/value 跟着动」）。

**遗留（不在写作用域）**：`rom_review_matching.go` 的 `authenticityTail` 会对 contradictory 追加一句
「先看 checks 里 matches-another-hardware 的那几条」，但这次新结论来自 `authenticity.evidence` 的型号/代号对，
不一定有对应 check。**新变 contradictory 的正好 10 份**（`17f5ae77` `18968144` `19e0003c` `29cc3ca6`
`640099f9` `715ab81d` `af968977` `b493cdd2` `de5bf397` `f99d9b6c`），文案对齐另开一单。
---

## H8 / H9 修复记录（2026-12-11）

**H8 · `SOC_UNREGISTERED` 不再说「没有可对照的基准」**

给 `scoreUndetermined` 加**可选**字段 `Detail`（`json:"detail,omitempty"`）；`socUnregisteredDetail()`
只在 `foreignProfileChip` 能**唯一指认**一颗登记芯片时才返回新文案，否则返回空串（老报告字节不变）。

实际文案（语料 `02397786`）：
`system.socModel=GS201 不在登记表里；但实测画像匹配 gs101（Tensor G1）（见 FOREIGN_PROFILE），所以不是「无基准」，而是「声明名与实测画像不一致」`

**24/75 份带 `SOC_UNREGISTERED` 的报告全部同时有 `FOREIGN_PROFILE`，现在 24/24 都改口并点名 gs101。**
`Reason` 与 `Keys` 完全没动。

**H9 · `HARDWARE_CHANNEL_CONFLICT` 的 `Keys` 只列真正参与矛盾的字段**

新增 `hardwareConflictKeys(hardware, conflictBasis)`，按 basis 映射到具体字段（`ram_dispersion` → 三条内存读数、
`gpu_family` → `runtime.glesRenderer`、`cpu_capacity_mismatch` → `cpu.cpuCapacity`…），
不再用 `scoreAvailableKeys(hardware)` 把**所有** AVAILABLE 行都列上。

**效果**：18 份受影响，`Keys` 合计 **159 → 69**（单份 7–10 个降到 3–5 个），
**与 `MODEL_CODENAME_CONFLICT` 共享 `system.device` 的份数 17 → 0**。30 分、压档、band、value 全未改。

**闭环补上了前端**：`ScoreUndetermined` 加可选 `detail`，视图保留它，缺口渲染 `detail.trim() ? detail : reasonText`。
**老报告没有这个字段时渲染逐字节不变**（拿改前真实 markup 做基线钉住），空串/纯空白同样回落。

**验证**：`detail` 与 `Keys` 的重放差异分三类列清——判定 **0/75**、`Keys` **18/75**、文案 **42/75**；
正式重放（只序列化 value/band/coverage/code:points/gap reason+keys）与基线 `9C573ADD…40242DC` **逐字节相同**。
web **274 pass**（新增 5 条）；反证四组全红过（不接线 / 空串当内容 / 删 detail / 不 trim）。

**前端列出的其它「后端会说、前端还说旧话」（未修）**：
`profileLabel.basis` 没上屏——`device_profile.go` 已逐条说明每个硬件标签**是哪条通道分支**定的
（`overlay_codename` / `foreign_profile:cpu.cpuCapacity` / `unregistered_soc:…`），
但 `device-profile.tsx` 只渲染通用解释，于是「overlay 代号对不上」与「CPU 容量与另一台机型一致」在屏幕上同一句话。
---

## 第 7 轮：basis 上屏 + 两条入口级分歧（H10 / H11，未修）

### 已完成：`profileLabel.basis` 接上控制台

`device-profile.tsx` 的 `Label` 加 `basis?: string|string[]`（后端实际是数组），
标签卡片在 basis 非空时多渲染一行「依据：」，把前缀族翻成人话
（`foreign_profile:` → 实测画像 / `overlay_codename` → overlay 代号 / `unregistered_soc:` → 未登记 SoC /
`profile_unset:` → 画像缺字段 / `foreign_policy:` → 策略指纹），**认不出的原样显示**（不臆造解释）。

**basis 缺失时渲染逐字节不变**——基线是从改前真实 SSR markup 抄下来的（1121 字节，SHA-256 `837BD41A…F6E2F6`），
不是手写。改 `basis.length>0` 为 `>=0` 会让这条基线红（多出一个空 `<p>`），证明守卫钉的是旧行为。

分布（75 份快照）：**750 个标签，75 个带 basis（全是 `hardware_declaration_conflict`），432 条 basis，19 种取值**。
web **277 pass**。

### H10 · rom-review 的 FOREIGN_PROFILE 结论取决于「声明名在不在登记表里」 —— **已修·有守卫**

**同一份报告** `0dc9ce70`（声明 `SM8650` + `boardPlatform=pineapple`，实测是 gs101 的画像）：

| 入口 | 结论 |
| --- | --- |
| `scoreReportDocument` | D / 82，cap `DECISIVE_FOREIGN_PROFILE`，detail 点名 gs101 |
| `rom_review` | **`plausible`**，四条 machine-constant 全 `same-as-baseline` |

**控制实验**：硬件一字未动，只把声明名改成已登记的 `mt6985` → rom-review 从 `plausible` 翻成 `suspicious`。

这正是打分入口注释里写明不许发生的攻击（`hardwareFactsCheckForeignCoreSet` 的注释）：
「没有这条，对手只要声明一颗没登记过的 SoC，就可以……」——**score 侧修了，rom-review 侧原样复发。**
根因：`rom_review_matching.go:216` 只查 `known && !fits`，而 `rom_review_matching.go:326` 对未登记名字返回 `known=false`，
于是 `baselineHoldsValue`（`matchesOtherHardware` 之前）先赢。

**规模**：43 份带 `DECISIVE_FOREIGN_PROFILE`，其中 **16 份 rom-review 不判 suspicious**。

### H11 · rom-review 读原始参数，绕过内核投影降级 —— **已修·有守卫**

`18968144`（`environment.kernelProvenance` 五条探针全部 `fd_stat_disagree`）：

- 打分入口：D / 78，cap `DECISIVE_KERNEL_PROJECTION`，四个字段记 `UNAVAILABLE` 缺口；
- rom-review：同一个响应里 `target.coreSet=0xd46…`、三条 check 全 `same-as-baseline`、`verdict=plausible`，
  而旁边就挂着 `target.authenticity.state=contradictory`——**一句话里自相矛盾**。

根因：`reviewFactsOf`（`rom_review_matching.go:64`）用 `availableParameter` 读原始参数行，
而打分入口先走 `suppressProjectedKernelChannels` 把它们降级；且 `romReviewChannels` 里没有
`environment.kernelProvenance`，决定性的 cap 在 rom-review 的 verdict 里完全不可见。
**规模 12/75（lemonadep 批），36 个字段行**。同根因的次生表现：`counterfactual` 说「这条字段没有判据在用它」、
`blindspotScan` 把 `cpu.cpuParts` 列进 silent。

### 这两条的共同教训

**「修好了一处」不等于「修好了」。** H1–H9 修的都是**打分入口**；rom-review 是同一事实的**第二份实现**，
它的判据、读数方式都是独立写的一份。这类分歧不会报错，只会让同一个系统对同一份报告说两套话。
### H10 / H11 修复记录（2026-12-11）

**H10**：判据链从「①声明矛盾 → ②基线一致 → ③命中别机 → ④与基线不同」改成
「①声明矛盾 → **②正面定名** → ③基线一致 → ④命中别机真值 → ⑤与基线不同」。
② 新增 `foreignHardwareOwner`，判据与打分链**同源**（`cpu.cpuParts` → `foreignCores`，
`cpu.cpuCapacity`/`memory.cmaTotal` → `foreignProfileOwner`），先过 `fitsDeclaredHardware` 闸
（声明芯片自己长得出的值不许说是抄来的，保住「共用核集是正常硬件重叠」那条）。
**GPU 刻意不加 foreign 支**：除 gs101 外每家登记的 gpus 都是 `adreno`，一个串能命中五六颗芯片，
正面定名会变成掷硬币——与打分链 GPU 通道无 foreign 支一致。

**H11**：① `reviewFactsOf` 第一行先过 `suppressProjectedKernelChannels`（与打分入口、profileSignals 同一处扣除）；
② `romReviewChannels` 新增 `environment.kernelProvenance`（新 kind `kernel-evidence`，探针对不上 → 新状态
`kernel-projection`/high）；③ `reviewFacts` 带 `Caps`，`weighReviewVerdict` 加一档：**有压档 → suspicious**，
`capSentence` 把压档代码写进 `verdictText`。
顺带两处：内核身份串**不许 160 字截断**（截半会把投影命中降级成 unparseable，展示规则改判定了）；
`authenticityTail` 那句「先看 matches-another-hardware 的 checks」改对（型号/代号矛盾只活在 authenticity.evidence）。

**翻转统计（75 份，目标=该份、基线=其余 74 份）**：plausible 42→19，suspicious 33→56，
**plausible→suspicious 23 份，反向 0 份，全是 band D（无 A/B 误伤）**。
按 cap：`DECISIVE_FOREIGN_PROFILE` **16**（与 H10 记录的 16 完全吻合）、`DECISIVE_KERNEL_PROJECTION` **7**
（H11 的 12 份里另 5 份本来就因 GPU 矛盾判了 suspicious）；**去重 = 23**（没有一份同时带两个 cap）。

**5 条新测试，每条都先证会失败**，其中两条是**反面**：表外新机型（exos9999，整套值不在登记表）必须
**保持 plausible**——未登记 ≠ 可疑；3 份内核身份诚实的报告保持 plausible，无假阳性。

**打分入口 0 变化**：重放 `9C573ADD…40242DC` 逐字节相同（只加读、没加算）。
**既有断言改了一条并说明理由**：`TestReviewDetectsValueFromAnotherHardware` 原来断言 advice 含 `Pixel 6`，
旧写法绑死了「抄基线的机型名」这个实现；新判据由登记表正面定名，值命中的是 `gs101（Tensor G1）`——
机型可改、登记画像不能，所以改成「Pixel 6 或 gs101 任一」。
---

## H12 · 探针侧的两张假脸（假 silent / 假「没判据」）—— **已修·有守卫**（2026-12-11）

**同一类债的第三次**：H10/H11 修了 rom-review 的「第二份实现」，这一轮查探针侧，果然还有两处。

| 入口 | 之前的假话 | 现在 |
| --- | --- | --- |
| `blindspotScanOf` | 直接遍历**原始**参数试算，而降级发生在 `scoreReportDocument` 内部 → 被投影的字段**必然沉默**。55 份把 `cpu.cpuParts` 列进 silent，其中 **12 份正是被投影的**，三键合计 **60 行假 silent** | 新增 `downgraded` 栏（`{key, reason}`）：这些行**既不算探过也不算沉默也不算跳过**，Note 明说「判据在用它们，只是这次拿不到可信的值」 |
| `counterfactualOf` | 对同样 12 份的投影字段报「这条字段没有判据在用它」——而判据就在用它，只是值被丢弃 | 新增 `downgraded` 字段（`Applied` 的子集）；Note 拆三态：全丢弃 / 部分丢弃 / 无丢弃。**键集合取自 `suppressProjectedKernelChannels` 的实际输出**，不是再抄一份名单 |
| `surviveOf` | 判据侧干净（已做投影降级、foreign 定名不依赖声明名），但**说明**说假话：`cpu.cpuParts 没读到`（与「设备没回答」逐字相同）；且未登记声明名时印成 `声明  不是它`（两个空格） | 三条内核通道改说「内核伪文件文件身份与声称不一致（fd_stat_disagree），读数按投影降级」；新增 `declaredPhrase()` 分三种情况说清（已登记 / 未登记 / 没有声明） |

**变化统计（75 份）**：被投影 12 份；blindspot 12 份 silent 变短、挪走 60 行（含 `cpu.cpuParts` 的份数 55→43）；
counterfactual 12 份说明变准；survivability **36 份 detail 变了共 103 句**，而 **status / evaluated / agree / conflicts / S 变化全为 0**
（说明变了、判据没变）。

**六条反证全红过**（换回 HEAD 版本再跑）：`cpu.cpuParts 没读到`、`声明  不是它`、
`这条字段没有判据在用它，或两侧都判不出来`、`cpu.cpuParts` 落进 Silent。另有三条**防过修**的绿灯：
`TestProjectedDowngradesMatchSuppression`（键必须与实际降级逐一对上）、
`TestCounterfactualWithoutProjectionKeepsPlainWording`（没投影时不许说丢弃）、
`TestSurviveKernelChannelsKeepHonestWording`（诚实采集不许被说成投影）。

### 这条债的通用写法（该进准入清单）

**同一事实的第二份实现必须问同一个「降级」来源。** 具体到本仓库：
`scoreReportDocument` / `rom_review` / `surviveOf` / `blindspotScanOf` / `counterfactualOf`
五处都要问 `suppressProjectedKernelChannels` 的结果——问一次不够，**每一处独立实现都要问**。
这一类不会报错，只会让同一个系统对不同入口说两套话。

### 未修（写清理由）

1. **`counterfactual_rank.go`** 仍在说半句假话：被丢弃的行被 `counterfactualRankRowMatters` 过滤，只计进「N 行没影响」。
   现在可以直接复用 `counterfactualResult.Downgraded` 补一栏——**下一轮做**。
2. **`gpu.family` 的正面定名太粗**：`adreno` 一家通吃，19/75 份 conflict 点不出是哪颗芯片（rom-review 正因此拒绝给 GPU 做正面定名）。
   这是**判据**层面的假阳性、会动 S，得单开一轮配证据；现只在注释与 detail 里标「族名较粗，只作线索」。# 缺陷总账（Defect Ledger）

> **这份表存在的唯一理由**：防止「改了一处」被当成「这一类修完了」。
>
> 每一行都要能回答三个问题：**改在哪里、凭什么说它改好了、什么才算真的改完**。
> 拿不出第二、第三项的，不许标「已修」。

最后更新：2026-12-08 凌晨｜APK **1.28.2 (73)**｜线上 77 份报告**离线重放**通过（新增 I6 改判 1 份的分值，band 未动；新增两条 overlay 缺口原因码，不改分数）｜未修 = 0（R1 已修：两侧都是已登记机型时扣 10 分、不压档；表里认不出的代号只报缺口）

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

按错误类型分组。每个类型单独成节，**节内列出它的全部实例**，而不是只列修过的那几个。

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
| B6 | overlay 路径通道在三种「没核成」的形状下**一个字都不说**：只有一条可读路径、该行没读到、证据串被截断 | **已修·有守卫** | `TestOverlayEvidenceGapNamesAnUncorroboratedChannel` / `…NamesTruncatedEvidence` / `…UsesTheFieldState`，反向由 `…IsSilentWhenPathsAgree` 与 `…IsSilentWhenTheRowNeverExisted` 钉住 |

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
| I6 | App 侧 `DevicePosture` 把 overlay 的 `conflict:` 标成 REVIEW，服务端账本一分不扣 —— 同一件事，两个面给两个结论 | **已修·有守卫** | `TestOverlayPathConflictPricesReadableDisagreement` + `TestOverlayPathConflictIsFreeOnAConsistentImage` |

**I6 的形状与本类其它条目略有不同**：不是两份「清单」不一致，而是两份**结论**不一致 —— 一台机器在本机提示上写着「镜像内多条路径给出的代号不一致，先核对改机/移植 ROM」，服务端却给它 100/A「一致」。这种不一致比清单漂移更难发现，因为两个面各自都自洽，没人会同时看两处。

发现路径：问「这台伪装机身上哪条痕迹是属性改不掉的」时，逐字段过了一遍 `conflict:rro:lemonadep!=product_dir:ym`，才发现它从来没进过账本。修法与守卫见 [SECURITY-SCORE.md](SECURITY-SCORE.md) §2.3；`unknown` 不计价这条边界由 `TestOverlayPathConflictDoesNotPriceUnreadablePaths` 钉住（那是 P1 的错误形状）。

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

---

### N 类：验证方法自身在骗人（自证性缺陷）

> 结论正确，但证据是循环的；或者验证脚本本身坏了，输出一个「看起来通过」的结果。

| # | 实例 | 状态 | 守卫 |
| --- | --- | --- | --- |
| N1 | 「线上 band 分布不变」是**自己算再跟自己比**，没有独立来源（/api/admin/summary 不含 band 分布） | 已修·有方法 | 见下文「独立证据三件套」 |
| N2 | A/B 探针从 
eport.parameters 取参数，而列表接口**不含该字段** → 拿到空数组，70 份全判成 ?，差点宣布「没改坏」 | 已修·有方法 | 同上第 3 条 |
| N3 | 探针硬编码 capturedAt，没用报告里的真实值 | 已修 | 同上 |
| N4 | psql 输出带 BOM，JSON 解析失败；且 Python here-string 三次吃掉 Go 转义 | 已修·有方法 | 用 edit/write 改源码；管道输出必须 utf-8-sig 读取 |
| N5 | 「红队赢没赢」只写在文档里，没有可执行的判据 → 每次改完 ROM 靠肉眼读判定 | **已修·有守卫** | `backend/scripts/redteam_check.ps1`（`-Expect caught/clean`，不符退出码 1；两条分支都反证过） |

**独立证据三件套**（缺一不可）：

1. **改动前提交的 golden 快照** —— git diff <改动前提交> HEAD -- testdata/。
   它由旧代码生成、已入库，新代码必须逐字段复现它。这是唯一「旧代码当裁判」的证据。
2. **旧代码二进制跑同一输入** —— git worktree add <dir> <改动前提交>，把同一批原始参数
   分别喂给新旧两版，逐份对比 band/value/缺口。参数必须从**数据库 ody->'parameters'** 取，
   不能从列表接口取（那里没有这个字段）。
3. **线上 API 快照** —— 只作三方对照，**不能当作独立证据**：它和被测代码是同一套逻辑。

**N2 是本轮最值得记的一条**：探针输出的「旧=新=全 ?」看起来是完美的一致，
实际上两边都没读到数据。**一个把输入读空的探针，会让任何改动都「验证通过」。**

**这类缺陷的检测方式**：先核对输出**是否落在合理区间**（线上明明是 D52/B14/A2/?2，
探针给出全 ? 就该立刻怀疑工具），再看「新旧是否一致」。顺序反了就会被骗。

---

## 三点五、修复是否真的生效：行为差异对照（2026-12-05）

「测试全绿」只能证明我写下的断言成立。要证明**缺陷真的修了**，必须把
**原本会触发缺陷的那类输入**喂给新旧两版，看判定行为有没有变。

做法：git worktree 检出改动前提交 936406a，两版各有相同的探针（临时文件，用完即删），
跑同一批**构造的病态 basis**。真实报告里诚实设备不会带垃圾 basis，
所以「真实数据结论不变」证明不了修好了——只能证明没改坏。

| # | 输入 basis | 旧版判为矛盾 | 新版判为矛盾 | 新版未归类告警 | 说明 |
| --- | --- | --- | --- | --- | --- |
| 1 | 只有 
am_dispersion gpu_family | 2 条 | 2 条 | — | **不变**（正确的真冲突） |
| 2 | 1 条真冲突 + 5 条未判定 | **6 条** | **1 条** | — | A 类：未判定不再被指控 |
| 3 | 只有 2 条未判定 | **2 条** | 0 | — | A 类：不指控也不告警 |
| 4 | 拼错的 mystery_channel | **判为矛盾** | 0 | **2 条** | L 类 + 白名单配套：不指控但现形 |
| 5 | oreign_profile:any garbage 等 | **3 条** | 1 条 | **2 条** | L 类：匹配收紧 |
| 6 | overlay_codename + 真冲突 | 1 条 | 1 条 | — | **不变**（overlay 单独计价） |

**两处「不变」和第 2/3/4/5 处的「变了」一样重要**：

- 第 1 组若也变了 → 「真冲突也不指控」是灾难；
- 第 6 组若也变了 → overlay_codename 被重复计价，违反 R2。

**「只有该变的才变」是修复；「全都变了」是另一种破坏。**

这套对照的定位：它证明的是**行为**（同一输入两版怎么判），不是**正确性**
（判得对不对最终仍要真机与对抗验证）。

---

## 六、收尾验收（2026-12-05 13:52）

### 1. 三个从未在生产出现的原因码：已端到端验证

用真实报告 body 作模板，构造三份合成报告（改 socModel 与 selinuxVendorEvidence），
走完整上传链路（每份单独领挑战值），然后在 /device-profile 里读回：

| 合成用例 | 期望原因码 | 线上实际 |
| --- | --- | --- |
| 声明 exynos9999（未登记） | SOC_UNREGISTERED | ✅ e779c8e |
| 声明 sm8550，策略 exynos=3 | BELOW_ATTRIBUTION_FLOOR | ✅ 804f56b |
| 声明 sm8550，策略 mali=7 | AMBIGUOUS_POLICY_TOKENS | ✅ 86cd5c0e |

三份已移入回收站（合成批次按 AGENTS 规则 9 清理），活跃报告恢复 70 份。

**这一步补的是之前最大的缺口**：这三个码此前只有单元测试覆盖，
真机上从未出现过——「只有测试能产出它」等于没有端到端证据。

### 2. 真机端到端：通过

APK 1.27.8 (69) 在 OnePlus NE2213 上采集并上传：

`
报告 715ab81d | 字段集 34 | server-issued | 已绑定资产
判定 D / 79 | 压档 DECISIVE_KERNEL_PROJECTION
缺口：declaration UNAVAILABLE / behavior RESTRICTED / behavior UNAVAILABLE
`

### 3. 全量回归：全绿

| 项 | 结果 |
| --- | --- |
| Go 单测（含 golden） | ok |
| go vet | 干净 |
| e2e_check | 37 PASS / 0 FAIL |
| security_check | 32 PASS / 0 FAIL |
| Web 单测 | 218 pass / 0 fail |
| Web tsc | 干净 |
| App 单测 | 255 / 0 |

### 4. 仍未验证的（诚实清单）

1. **「判得对不对」没有独立标准。** 上面证明的是「行为按预期变了」与「端到端跑通」，
   不是「新判断在对抗条件下仍然正确」。后者需要红方配合做对抗验证。
2. **诚实基准缺失。** 库里全是改装机样本，没有一台未改装设备作对照。
3. **T2–T4 策略文件、inode 域交叉校验**未实现（属后续阶段，非缺陷）。
---

### P 类：锚点盲区（fixture 缺行，误报在测试里不可见）

> 规则在 golden fixture 上从不触发，因为 fixture 里没有那一行；而**线上每一份报告都有**。
> 于是一条 100% 误报的规则，在全部测试里都是绿的。

这一类的发现者是 **v1.6 交付项 1（诚实基准集）**——它第一次跑就抓出两条。

| # | 实例 | 状态 | 守卫 |
| --- | --- | --- | --- |
| P1 | `FIRMWARE_READ_DENIED` 的 `system.virtualModules` 分支：注释断言「真机 /sys/module 普通 App 可列」，实测原版 Pixel 6 上 `untrusted_app` 被 SELinux 拒绝 | 已修·有守卫 | `TestFirmwareReadDeniedOnEitherChannelLeavesATrace` + `TestScoreDopingsAreLive` |
| P2 | `DECLARATION_TIMELINE_INVERSION` 的容差只有 1 天；原版 Pixel 6 上「补丁 2024-09-05 晚于编译 2024-08-15」差 21 天，被当成时间线矛盾 | 已修·有守卫 | `TestScoreDeclarationTimelineWindow`（含两台真机的实测值） |

#### P1 的证据链

```
$ adb shell ls -ldZ /sys/module
drwxr-xr-x 371 root root u:object_r:sysfs:s0        ← DAC 644，人人可读

$ adb shell run-as com.sigmark.app ls /sys/module
ls: /sys/module: Permission denied                  ← SELinux 拒绝 untrusted_app
```

设备：原版 Pixel 6（`oriole`，`AP2A.240905.003.F1`，真 Google 签名）。

线上统计（修复前）：**61 / 71 份**报告的 `virtualModules` 都是 `RESTRICTED`。
也就是说这条 10 分扣分**给每一台设备都在扣，包括诚实的原版机**。

修法：删除该分支。`dmiIdentity` 保留——它在全部 61 份里都是 `AVAILABLE`
（没有 DMI 表是原厂机的正常状态，App 记 AVAILABLE；「有表但拒绝读」才是可疑）。
删后 `TestScoreDopingsAreLive` 立刻报「该扣分在所有锚点上都是惰性的」，
把探针改成 `dmiIdentity` 后才恢复——这条守卫按设计工作了。

#### P2 的证据链

原版 Pixel 6 实测：

| 属性 | 值 |
| --- | --- |
| `ro.build.date.utc` | 2024-08-15（**编译**时间） |
| `ro.build.version.security_patch` | 2024-09-05（**补丁**级别） |
| `ro.build.id` | `AP2A.240905.003.F1` ← ID 里的 240905 就是补丁日期 |

**build id 取的是发布的补丁级别，`ro.build.date` 取的是编译时间**，
三周差是 Google 的正常发布节奏，而且 id 与补丁日期互相印证。

修法：容差 1 天 → 90 天。**这是 n=1 校准**：90 天必须明显大于已知最大合法值（21 天）、
明显小于已知伪装值（约 700 天）。再拿到 2–3 台不同厂商的原厂样本后必须重看。
这条限制写在常量注释里，因为下一次改动的理由就在那里。

#### 修复后的实测影响（72 份活跃报告）

| 指标 | 修复前 | 修复后 |
| --- | --- | --- |
| band A | 2 | **7** |
| band B | 14 | **9** |
| band D | 52 | 54 |
| 带 `FIRMWARE_READ_DENIED` | 61 | **0** |

精确归因：把误报的 10 分加回去，**6 份**报告会从 B 跨回 A
（现值 82/88，加 10 得 92/98）。这 6 台机器一直因为一条误报被判「不足以信任」。

#### P 类的通用教训

**fixture 是样本，不是值域。** `TestScoreDopingsAreLive` 早就用三个形状不同的锚点
防「规则不可达」，但它防不住「规则在锚点上可达、在线上必然误报」。
两者的差别就是 **fixture 里有没有那一行**。

补法不是再加锚点，而是**诚实基准**：一个已知该判 A 的真实设备，
把「规则在真机上到底怎么走」变成可测的事实。

---

### P 类追加（2026-12-07 第二轮）：P3 overlay 文件名正则

| # | 实例 | 状态 | 守卫 |
| --- | --- | --- | --- |
| P3 | `overlayDeviceCodename` 的三条正则硬要求 `_user__`，而现代 AOSP 的文件名是 `<target>__<codename>__auto_generated_rro_<partition>.apk` | 已修·有守卫 | `overlayCodenameAcceptsTheModernAospNameWithoutUserSegment` |

#### 证据链

原版 Pixel 6（Android 14）`run-as` 实测的真实文件名：

```
/vendor/overlay/DMService__oriole__auto_generated_rro_vendor.apk
/product/overlay/AccessibilityMenu__oriole__auto_generated_rro_product.apk
/product/overlay/CompanionDeviceManager__nosdcard__auto_generated_characteristics_rro.apk
```

旧正则要求 `<codename>_user__auto_generated_rro`，实际是 `<codename>__auto_generated_rro`
——**双下划线、没有 `_user`**。于是：

| 设备 | 修复前 | 修复后 |
| --- | --- | --- |
| 原版 Pixel 6 | `UNAVAILABLE` / `NOT_REPORTED` | **`AVAILABLE` `oriole`** |
| 原版 evidence | 空 | `rro:oriole / vendor_dir:oriole / product_dir:oriole / sku:gb7n6` |

修复后三条路径（maps / vendor_dir / product_dir）全部命中。

#### 为什么这条比 P1/P2 更值得记

它的方向是**反的**：诚实设备上永远沉默，伪装设备上靠 `maps` 里的 idmap 反而能说话。
一条「只在可疑设备上出声」的通道，看着像在工作，实际上把「没读到」当成了「没问题」。
这正是仓库里那条原则的反例——**沉默可以，无声不行**：原版机的沉默被记成了 NOT_REPORTED
（一个缺口），但那个缺口被当成正常状态读了很久。

#### 教训

`_user` 是 Android 8–11 时代的命名。三条正则都抄了同一个过时样本，
所以三条一起错、一起沉默，互相之间没有交叉验证。
**同一个假设被复制到三处，不会互相校验，只会一起错。**

修复方式：`(?:_user)?` 让新旧命名都接受，codename 组改成非贪婪 `{2,32}?`
以免把 `_user` 吞进 codename。老命名有独立断言（`corot` 用例）保证不回归。

---

### P 类追加（2026-12-08 第三轮）：P4 我自己在上一轮写错的普查与上界

> 这一节记的是**文档与注释层面的错误**，但它比代码错误更值得记：它让「这条通道有多危险」
> 这个结论错了两次，而两次都写进了文档和测试注释。

| # | 实例 | 状态 | 守卫 |
| --- | --- | --- | --- |
| P4a | 普查把 `conflict:` 行里的通道名也数成「路径」，于是 1 份冲突报告被算成「4 条可读路径」，并据此写下「62 份里绝大多数路径值正是 `unknown`」 | 已修·有守卫 | 普查 SQL 先剥 `conflict:` 行（[SECURITY-SCORE.md](SECURITY-SCORE.md) §2.3 收录了可复跑的那一条） |
| P4b | 注释与文档写「这条通道**绝不可能**把设备推进 C/D」 | 已修·有守卫 | `TestOverlayPathConflictCanTipAnAlreadyDeductedDevice`（B→C，恰好 6 分） |
| P4c | 上一轮把「30 份报告没法核」说成「此前账本一个字都没说」——话对，但没给出**可复跑的查询**，读者只能信我 | 已修·有守卫 | `TestOverlayEvidenceGapNamesAnUncorroboratedChannel` + `score_replay_offline_test.go` 的输出里带 `gaps` |
| P4d | 环境闸门的缺口无条件是 `overlayEvidence + bootQemu` 两个键，而 `overlayEvidence` 自字段集 25 起就存在 → 一份 fs=25 的报告被两个轴分别说成「读了但没法比对」和「这条通道不存在」 | 已修·有守卫 | `TestFieldSetGateJudgesNeitherDirectionOfTheEnvironmentBelow26`（fs=25 断言点名里**不含** overlayEvidence，fs=24 含） |

#### P4a 的现场

```sql
-- 错的写法：conflict:rro:lemonadep!=product_dir:ym 会被这条正则数出两个通道名
select count(*) from regexp_matches(value, '(?:rro|idmap|vendor_dir|...):([a-z0-9_,]+)', 'g')
```

一份只有「1 条可读路径 + 1 条冲突行」的报告因此显示成 `readable_paths=4`。结论被带偏成
「语料里路径值大量是 unknown」——而真相相反：**44 份有三条以上可读路径**，只有 18 份只读到一条。
错误的普查数字一旦写进文档，下一次判断就会拿它当依据。

#### P4b 的现场

上一版注释原文：「它**绝不可能**独自把设备推进 C/D——而误报率的分母正是 C/D。」
这句话对**其余干净**的设备成立，对一台已经因为别的通道扣到 72/B 的设备**不成立**：
那 6 分是叠加的，72 − 6 = 66 → C。修法不是改代码，而是**改结论的措辞**，并补一条钉住
叠加效应的测试（它就是那份 fixture）。教训：**「单独不可能」与「叠加后不可能」是两个命题**，
写前者时用后者的口气，等于给了读者一个假保证。

#### P4c 的现场

「30 份报告此前完全沉默」这句话本身是对的（缺口确实是本轮才有的），但它此前只写在注释里，
而注释不是证据。现在它有两个可复跑的出口：一条断言（`TestOverlayEvidenceGapNamesAnUncorroboratedChannel`）
和一条带 `gaps` 字段的离线重放输出（`replay-gaps.json` 里 `uncorroborated=18 / unavailable=12`）。

### R 类：红队已证实、蓝队尚未补的（未修）

> 这一类不是「代码写错了」，而是**红队用一台真机证明了某个判定根本不存在**。
> 每一条都要带实测证据与「补它需要什么」，否则下一次会以为它已经被考虑过。

| # | 实例 | 状态 | 证据 |
| --- | --- | --- | --- |
| R1 | **型号 ↔ 代号 曾经没有交叉校验（2026-12-08 已修）**：自定义机报 `system.model=NE2213`（一加 10 Pro）却报 `system.device=lemonadep`（一加 9 Pro），三对同义读数各自自洽，于是零扣分 | **已修·有守卫** | 报告 `e5f42e59`（1.28.2）：`identity_conflict` 不命中（model↔propertyModel、device↔propertyDevice、sku↔hardwareSku 全一致）；`hardware_declaration_conflict` 只按 SoC 画像比（SM8450 的核集/GPU 都对得上）；overlay 通道比的是「声明代号 vs 镜像路径」，两边都是 `lemonadep` |

**R1 为什么值得记**：它现在是**最便宜的洗白路径**——只要把 `device` / `propertyDevice` 抄成同族另一台机器的代号，
所有既有通道都不会说话；而真实机型（`model`）本来就是公开信息，红队没有理由改错它。

**已修（2026-12-08）：两档口径——矛盾扣 10 分，认不出只报缺口。**
`model_codenames.go` 拿一张**故意很小**的 `型号 → 代号` 表做单向判据：
表里有这个型号、且实测代号不在允许集合里 → 报一条 `MODEL_CODENAME_MISMATCH` **缺口**；
表里没这个型号、或任一侧读不到 → **一个字都不说**。

为什么不做成扣分（这是刻意的）：表覆盖不全，且二手机/工程机存在同型号多代号；用一张不全的表扣分，
就是把「我们没登记」当成「设备有问题」——P1 那个错误的翻版。缺口不改变 band/value，
语料实测：**20 份报告新增这条缺口，0 份判定变化**。

表目前 4 条（Pixel 6 `oriole` 是 `verified`，其余三条 `public`；`TestModelCodenameTableStaysSmallAndSourced`
卡住「不超过 12 条 + 每条必须标注证据档 + 至少一条 verified」）。

守卫：`TestModelCodenameMismatchIsAGapNotAPenalty`（出声且不进账本）、`…SilentWhenCodenamesAgree`、
`…SilentForUnknownModels`（**这条是命门**：不认识不等于可疑）、`…SilentWhenOneSideIsMissing`。

**还差的一半**：① 表扩到能覆盖第二家 OEM（需要设备来证伪）；② 若标定后确认误报为零，
再考虑给它分值（届时必须同时改 docs/SECURITY-SCORE.md 的契约表与
`TestScoreDeductionTableMatchesTheDocumentedContract`）；③ 同一张表还能顺手补 overlay 的 `product_dir`
（见本地 RED-TEAM 文档 §4.4）。

**当初为什么先只做缺口**：手抄一张不知道全不全的表去定 10 分，就是「单厂商证据」那个毛病再犯一次。
现在先让它以**零成本的方式**现形，等第二台 OEM 设备到手再谈定分。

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
| N 验证方法自身在骗人 | 4 | 4 | 0 | 0 | 0 | 0 |
| P 锚点盲区（fixture 缺行 / 过时命名） | 3 | 3 | 0 | 0 | 0 | 0 |
| **合计** | **51** | **46** | **0** | **0** | **0** | **5** |

---


---

## 盲区清单（2026-12-08 夜，由 `blindspot_sweep.ps1` 产出）

扫法：对每份报告逐个字段换成「同族但不同的合理值」，看判定有没有变化。沉默 = 没人发现。
**沉默 ≠ 无害**：它只说明现在没有判据在看这个字段。

实测（5 份在库报告）：**179 个字段在 ≥2 份报告上沉默**，5/5 全沉默的包含
`system.buildId`、`system.brand`、`system.type`、`runtime.glesProbeResult`、`media.*`、
`cellular.*`、`display.densityDpi`、`environment.captureLocationAccess`。

| # | 缺陷 | 状态 |
| --- | --- | --- |
| BL1 | **读不到没人说话**：`buildId` / `brand` / `type` / `board` / `product` / `cpu.hardware` 在档但读不到时，判定文档里一个字都没有（rom-review 有 target-silent，但那是另一个端点，判定文档看不到） | **已修·有守卫**（`identity_coverage.go`，0 分只记缺口；三条沉默边界：不在档 / 可读 / 已被点名） |
| BL2 | **改值没人发现**：`buildId` / `brand` / `type` 改成另一个合理值，判定完全不动 | **半修·有守卫**：`buildId` 已补「构建号里的代号 ↔ 声明代号」自洽判据（`buildid_codename.go`，10 分不压档，不需要基线）；`brand`/`type` 仍要基线，等有可信样本 |
| BL3 | `cpu.hardware` / `system.board` / `system.product` 抄成别的机型零成本（identity 三对只比 model/device/sku） | **半修·有守卫**：`system.product` 已补「product 是另一台已登记机型的代号 → 扣 10 分」（`board_product_codename.go`）。**`board` 刻意不比**——MI 8 的 `board=sdm845` 是 SoC 名不是代号，第一版把它拉进来，诚实机立刻多一条噪音，golden 红了才发现。`cpu.hardware` 也已补（`hardware_codename.go`，只认「另一台已登记机型的代号」，平台名 qcom/mtk/exynos 沉默——实测库里 3/5 报告的 hardware 是平台名，直接比 device 会误报） |

B1 的语料实测：**缺口 0 变化、判定 0 变化**——现有 5 份报告里这六个字段要么有值、要么整行不在档，
从来没有「在档但读不到」的形状。所以它是**预防性**修复，防的是「交了 buildId 却被 SELinux 拒读」。

---

## 盲区清单 · 第二批（非身份类）

| # | 缺陷 | 状态 |
| --- | --- | --- |
| BL4 | **屏幕几何不自洽没人查**：`resolution` / `densityDpi` / `sizeEstimate` 三者满足 `对角线像素 ÷ dpi ≈ 对角线英寸`，但从来没有判据算过它。改 `densityDpi` 是最省事的「换一台机器」手法（420↔560），分辨率与尺寸不会跟着变 | **已修·有守卫**（`display_geometry.go`，容差 25%，只记缺口不扣分） |

**实测（离线重放 75 份）**：22 份新增 `DISPLAY_GEOMETRY_INCONSISTENT`，**判定 0 变化**。
其中 20 份是同一台自定义 ROM 机（`NE2213`），另两份是它换过型号声明之后的形态：
`XQ-DQ72` 1644×3840@420 算出 9.95″、声明 6.5″（差 53%）；`CPH2449` 1440×3216@420 算出 8.39″、
声明 6.7″（差 25.2%，正好压在容差线上）。两台诚实机（Pixel 6 6.27″ vs 6.4″、MI 8 6.02″ vs 6.1″）
与三份模拟器样本全部沉默。

**为什么这轮只记缺口不扣分**：容差 25% 是照真机「密度桶 ≠ 物理 dpi」的偏差定的，
而 `CPH2449` 那份恰好压在 25.2%——离边界太近。按「先有证据再定价」的规矩，
等第二批真实样本确认零误报，再考虑给它分值。| BL5 | **图形栈前后不一致没人查**：`glesVendor` 与 `glesRenderer` 各说各的（Qualcomm 配 Mali），或 `glesProbeResult=pass` 而读数其实是垃圾 | **已修·有守卫**（`graphics_stack.go`，只记缺口） |

**BL5 实测**：离线重放 75 份 **0 变化**——库里 `vendor`/`renderer` 要么成对一致、要么一侧为空。
所以它是预防性判据：它防的是「把 GPU 字符串改成另一家、vendor 忘了改」这种改一半的手法。
`Imagination`/`ARM`/`Qualcomm` 之外的厂商名一律放过（认不出不等于矛盾），
这条纪律由 `TestGraphicsStackPassesUnknownVendors` 钉住——第一版把 `Imagination` 当成
「认不出的厂商」写进测试，反而暴露了我把「认得出 PowerVR」写错了期望。
**控制台已接（2026-12-08 夜）**：报告详情页现在有三块新面板——真值标注、反事实探针、判据盲区。
盲区面板直接调 `POST /api/admin/reports/{id}/blindspot`，把「探了 N 个 / 发现 M 个 / 沉默 K 个」
与沉默字段表摊在同一页；文案里写着「只算不改，不落库」与「沉默 ≠ 无害」。
守卫 `test/blindspot-panel.test.mjs` 渲染真实 markup，断言首帧没有结果表。| BL6 | **堆上限与刷新率没人做算术**：`heapAllocated > heapMax` 在真机上不可能；`display.refresh` 必须在 `display.modes` 里 | **已修·有守卫**（`runtime_consistency.go`，两条都只记缺口） |

**BL6 实测**：离线重放 75 份 **0 变化**——库里 `heapAllocated` 50.3–256.0 MiB / `heapMax` 恒 256.0，
`refresh` 与 `modes` 三种组合全部对得上。预防性判据。

**一条被显式否掉的检查**（写下来防止下一个人「顺手」加上）：
`heapAllocated + heapFree ≤ heapMax` **不是**真机成立的关系——实测 256.0 + 251.3 = 507.3 > 256，
说明 `heapFree` 的口径是 ART 内部可分配余量，不是「上限减已用」。拿它做判据会在真实报告上误报，
`TestHeapFreeIsNotCheckedAgainstMax` 把这个诱惑钉死。| BL7 | **窗口比屏幕大没人查**：`display.windowSize` 与 `display.resolution` 的包含关系从未被验过 | **已修·有守卫**（`window_bounds.go`，按**面积**比较、容差 5%、只记缺口） |

**BL7 的三次修正（都记在这里，因为每一次都是真实数据逼出来的）**：
1. 解析器第一版按 `Fields` 切 `1080 × 2400 px`，乘号两侧的空格让 `1080` 被单独切出来 → 永远解析失败，
   探针测试立刻红（`reason code defined but no probe produced it`）。改成先统一乘号、再删所有空格。
2. 容差第一版 2%，而真实偏差（1080×2400 窗口 vs 1080×2340 屏幕，导航栏算进窗口高度）是 **2.6%** → 误报。
   改成 5%。
3. 逐边比较在折叠机上误报：Galaxy Z Fold5 `window=1080×2400`、`resolution=1812×2176`，
   2400 > 2176 但那是外屏窗口配内屏分辨率。改成**面积比较**（2.59M < 3.94M，正常），
   顺带解决旋转问题。

**实测**：离线重放 75 份 **0 变化**（第三次修正后）。前两次修正各抓到 1 份误报，都写在上面。| BL8 | **电池「状态 ↔ 电流方向」**：本想做成判据（说在充电 → 电流应为正），**调研后否掉** | **确认不可做** |

**否掉的证据（离线重放 75 份，3 份真实报告违反）**：

| 报告 | model | status | current | pct |
| --- | --- | --- | --- | --- |
| `18fcffaf` | M2011K2C | 充电中 | **-1527.0 mA** | 13% |
| `5f67ad25` | MI 8 | 充电中 | **-353.0 mA** | 99% |
| `f99d9b6c` | NE2213 | 未充电 | **+179.4 mA** | 100% |

原因都合法：`BatteryManager.current_now` 报的是**净电流**——边充边重度使用时净值为负（充电 3A、
消耗 4.5A）；99% 时涓流为负；「未充电」但插着 USB 供电时为正。

**结论**：`status` 与 `current` 的符号**不是不变量**，这条判据会在真实设备上误报 3/5。
代码已全部撤掉（`battery_state.go` 及其测试、原因码、接入、前端文案），不留半成品。| BL9 | **Wi-Fi 频率没人验**：频率落在哪个频段是**标准规定**的，从未与声明比对过 | **已修·有守卫**（`wifi_band.go`：越界与声明不符各一条缺口，只记缺口） |

**BL9 实测**：离线重放 75 份 **0 变化**——库里 2437/2462 MHz（2.4G）与 5220 MHz（5G）全部合法，
且 `wifiBand` 多为空/`unknown`（两侧都有值才比）。预防性判据，但它守的是**标准**而不是机型表：
2.4 GHz = 2401–2495、5 GHz = 5150–5925、6 GHz = 5925–7125。| BL10 | **CPU ABI 没人做集合校验**：`abi64` 是否是 `abis` 的子集、是否与 `arch` 位数一致，从未验过 | **已修·有守卫**（`abi_consistency.go`，只记缺口） |

**BL10 实测**：离线重放 75 份 **0 变化**——库里 `abi64=arm64-v8a`、`abi32=armeabi-v7a, armeabi`、
`abis=arm64-v8a, armeabi-v7a, armeabi`、`arrch64`，完全自洽。ABI 名是 NDK 的标准枚举，
所以这条与 BL9 同类：守的是**标准**，不是厂商语义。

**本轮踩的两个坑（都记下来）**：
1. 第一次把 ABI 检查插进了 `declarationTimeline` 的 `if` 分支内部——于是它只在「时间线有问题」时才跑，
   探针测试立刻红（`ABI_INCONSISTENT defined but no probe produced it`）。这比不插入更糟：
   代码看着在，实际几乎永不执行。
2. 修第 1 条时用 `RemoveRange` 删掉了相邻的 Wi-Fi 调用，导致 `WIFI_*` 两个码失去探针。
   两次都是「改一行、坏邻行」，靠探针测试与词表测试当场抓住。
---

## 结构守卫（2026-12-08 夜，第 12 轮的教训制度化）

`TestNoFindingCallNestsInsideAnotherBranch`：扫 `score.go` 的语法树，凡是在
`if a, b := f(); ...` 的 **Body 内部**调用的 `*Finding` / `*Conflict` / `*Mismatch` 函数都报错。

**它守的是什么**：第 12 轮把 ABI 检查插进了 `declarationTimeline` 的 if 分支内部，
于是那条判据只在「时间线有问题」时才执行——代码看着在，实际几乎永不运行。
探针测试抓到了那一次（原因码没有真实路径能产生它），但探针只覆盖**登记过的码**；
一条不产生新码的判据藏进去就没人抓得住。

**反证**：把 ABI 检查移回 timeline 分支 → 立刻红，报文精确到行：
`abiConsistencyFinding @ score.go:2278:13  行内容: if gap := abiConsistencyFinding(parameters); gap != nil {`

**它的弱点写在代码里**：靠命名约定（`*Finding` / `*Conflict` / `*Mismatch`）。
新判据不按这个命名就会逃过检查——所以约定本身就是这条守卫的边界。| BL11 | **编解码器厂商前缀没人比**：`c2.qti.*` / `c2.exynos.*` / `c2.mtk.*` 的厂商段由 SoC 决定，从未与 `cpu.hardware` 比过 | **已修·有守卫**（`codec_vendor.go`，只认 qcom/exynos/mtk 三个明确关键字，只记缺口） |

**BL11 实测（本轮最强的一条）**：离线重放 75 份，**37 份新增 `CODEC_VENDOR_MISMATCH`，判定 0 变化**。

那 37 份全是同一台自定义 ROM 机（它先后报过 29 种不同 `system.model`），共同形状是
`hw=qcom` + `dec=c2.exynos.h264.decoder`——**它把 Pixel 的编解码器命名也一起伪装了**，
而 `cpu.hardware` 仍说 qcom。同一台机在另外 13 份报告里报 `c2.qti.avc.decoder`，
**两种解码器族出现在同一台机上**，这本身就是信号。

沉默的 38 份逐类核过：
- MI 8 / vivo X21A / MI 9 SE：`OMX.qcom.video.decoder.avc`（legacy 前缀，规则不认 → 沉默，不误报）；
- Pixel 全系（oriole/raven/akita/husky/cheetah/panther/shiba/tokay/caiman/redfin/barbet）：
  `hw` 是代号不是厂商关键字 → 沉默；
- SM-A556B：`hw=exynos` + exynos 组件 → 一致；
- 2312DRAABC：`hw=mt6833` + `c2.mtk.*` → 沉默（mt6833 不含 "mtk"，规则不认）。

**零误报**。这条与 BL4（屏幕几何）并列为本轮目标里最有产出的两条。| BL12 | **跨报告一致性没人做**：同一资产下出现两种互斥的编解码器族（一份 `c2.qti.*`、另一份 `c2.exynos.*`），单份报告各自自洽 | **已修·有守卫**（`codec_family_asset.go` + `GET /api/admin/device-assets/codec-family?asset=<id>`） |

**为什么单独成端点**：它需要**多份**报告。塞进单份报告的 undetermined 会让同一份报告在不同批次里
得到不同结论——「结论取决于你问了谁」，比没有结论更糟。

**判据**：同一 asset 下出现 **两种以上明确的族**（qti / exynos / mtk）才算冲突；
`unknown`（legacy `OMX.*` / `c2.android.*`）不参与，否则「一半报告用 legacy 前缀」会误报。

**线上实测**：资产 `9ce43551` → `single-family`，2 份都是 `exynos`（Pixel 6）。
线上没有命中的原因：清理后活跃集只剩 5 份，样本不在了。**离线证据已补齐**：

- 测试 `TestCodecFamiliesCoexistInTheRealSnapshot` 读 `backend/var/report-bodies.json`（75 份，含已进回收站的），
  按编解码器族统计：**exynos 52 份 / qti 16 份 / mtk 1 份**，其中 `exynos` 覆盖 **41 个不同型号声明**、
  `qti` 覆盖 4 个 —— 两种明确的族在同一批采集里并存，BL12 的前提在真实语料上成立。
- 库里（含回收站）按资产分组：`00e18d1c` 有 **2 种族（exynos 7 / qti 1）**，`(无资产)` 那批有 2 种（12 份）。
  这两个是真实命中，只是活跃集里看不到。

**一条自我更正**：测试注释里先写了 `GET /api/devices-assets/...`（多了个 s），
实际端点是 `/api/admin/device-assets/codec-family`。这类错不报错、只误导，记在这里。
所以这条目前只有单元测试与离线重放证据，**线上还没有命中**，如实记下。

---

## 盲区目标总表（2026-12-08，BL1–BL12）

一张表读完这条线的全部产出。**「语料」列是离线重放 75 份的实测变化**，不是估计。

| 编号 | 缺陷 | 状态 | 语料 |
| --- | --- | --- | --- |
| BL1 | 身份/构建类字段读不到没人说话 | 已修·有守卫 | 0 变化（预防性） |
| BL2 | `buildId` 里的代号与声明代号矛盾 | 已修·有守卫（brand/type 待基线） | 0 变化（预防性） |
| BL3 | `product` / `cpu.hardware` 抄成别的已登记机型 | 已修·有守卫（board 刻意不比） | 0 变化（预防性） |
| BL4 | 屏幕几何（分辨率 ÷ 密度 vs 对角线）不自洽 | 已修·有守卫 | **22 份命中**，零误报 |
| BL5 | 图形栈 vendor ↔ renderer 不是一家 | 已修·有守卫 | 0 变化（预防性） |
| BL6 | 堆分配 > 上限；刷新率不在模式列表 | 已修·有守卫 | 0 变化（预防性） |
| BL7 | 窗口面积 > 屏幕面积 | 已修·有守卫（三次修正） | 0 变化（预防性） |
| BL8 | 电池状态 ↔ 电流方向 | **否掉**（净电流不是不变量） | 3/5 真实报告违反 |
| BL9 | Wi-Fi 频率不在合法频段 / 与声明不符 | 已修·有守卫 | 0 变化（预防性） |
| BL10 | ABI 集合与 arch 位数不一致 | 已修·有守卫 | 0 变化（预防性） |
| BL11 | 编解码器厂商前缀与 SoC 厂商不一致 | 已修·有守卫 | **37 份命中**，零误报 |
| BL12 | 同一资产下两种编解码器族并存 | 已修·有守卫（新端点） | 库内 2 个资产命中 |

**另有两条结构守卫**（不是判据，是防复发）：
- `TestNoFindingCallNestsInsideAnotherBranch`：判据调用不许藏在别人的 `if` 分支里（BL10 的教训）；
- `TestUndocumentedJudgementReasonCodes` 一类的词表守卫：每个原因码必须有真实路径能产生它。

**收尾体检（2026-12-08 第 17 轮）**：`go test ./...` 全绿、e2e **37 PASS**、security **35 PASS**、
web 全绿、`tsc` 干净；离线重放与上一基线 **0 处差异**（BL12 不进单份判定，符合设计）。
---

## 第 18 轮：发布级复核抓住两处**我自己的死代码**

新增 `TestFieldSetContractIsUntouchedByJudgementWork` 与 `TestNewJudgementsOnlyReadExistingFields`
（后者用**字段字典**核对，不是 fixture——第一版用 fixture，误报了 20 个字段）。两条一起抓出：

| 判据 | 读了什么 | 字典里有吗 | 结论 |
| --- | --- | --- | --- |
| BL9 Wi-Fi | `network.wifiBand` | **没有**（语料 75 份也没有） | 「频段不符」分支**永不触发**，已删（原因码、标签、探针一并删） |
| BL11 编解码器 | `media.avcEncoder` / `hevcDecoder` / `hevcEncoder` | **没有** | 三条分支永不执行，已删；只留 `media.avcDecoder` |

**删除后语料 0 处差异**——这正好证明它们原本就是死代码：如果它们曾经生效，删掉必然改变结果。

这件事的意义：台账上 BL9/BL11 都写着「已修·有守卫」，而其中一部分**一次都不会出声**。
不是判据写错，是**判据的输入根本不存在**。这条比 BL8（判据不成立）更隐蔽：
BL8 会在真实数据上误报，一眼看得出；死代码只会永远沉默，看起来像「没有样本」。
---

## 判据准入清单（2026-12-08，从 12 条判据的失败里长出来的）

新判据落地前必须过这五问。**任何一问答不上来，就不许进代码**——这不是流程洁癖，
是这条线上真实发生过的四类失败各对应一问。

### 一问：它依赖的字段真的被采集吗？

> 反例：BL9 读了 `network.wifiBand`、BL11 读了 `media.avcEncoder`，两个键**都不在字段字典里**。
> 判据永远沉默，台账上却写着「已修」。
> **怎么验**：`TestNewJudgementsOnlyReadExistingFields`（用字段字典，不是 fixture）。

### 二问：它依赖的关系是不变量，还是可变语义？

> 反例：BL8 假设「说在充电 → 电流为正」。可 `BatteryManager.current_now` 是**净电流**，
> 边充边重度使用时为负——3/5 真实报告违反。
> **怎么验**：先查语料分布，再问「这条关系有没有合法的例外」。

### 三问：它在诚实样本上会不会误报？

> 反例：BL7 逐边比较窗口与屏幕，在折叠机（Z Fold5）上误报；容差 2% 又在导航栏差异上误报。
> **怎么验**：至少两台诚实机 + 一份模拟器 fixture 必须沉默；golden 五份必须无差异。

### 四问：它真的接进链路了吗？

> 反例：BL10 的 ABI 检查被插进了 `declarationTimeline` 的 `if` 分支内部——只在「时间线有问题」
> 时才执行。代码看着在，实际几乎永不运行。
> **怎么验**：一条**文档级**断言（扣分账本里必须恰好出现一次）+ `TestNoFindingCallNestsInsideAnotherBranch`。

### 五问：它有真实路径能产生吗？

> 反例：上面第一条就是。词表守卫要求每个原因码都有探针能造出来。
> **怎么验**：`TestUndeterminedReasonVocabularyIsClosedAndDistinct` 的探针集必须覆盖它。

### 附带一条：它该扣分还是只记缺口？

这条没有机械判据，但有经验线：
- **扣分**只在「两个已知事实互相矛盾」时用（型号↔代号、构建号里的代号、product/hardware 抄了别的机型）；
- **只记缺口**用于「报告内部算术不成立」「我们认不出」「通道没核成」这三类；
- 任何需要「表覆盖够全」才能成立的判据，默认只记缺口——扩表是风险动作。

### 12 条判据的过审记录

| 编号 | 一（字段存在） | 二（不变量） | 三（诚实样本） | 四（接进链路） | 五（可达） |
| --- | --- | --- | --- | --- | --- |
| BL1–BL3 | ✅ | ✅ | ✅ | ✅ | ✅ |
| BL4 屏幕几何 | ✅ | ✅ | ✅ | ✅ | ✅（22 份命中） |
| BL5 图形栈 | ✅ | ✅ | ✅ | ✅ | ✅ |
| BL6 堆/刷新率 | ✅ | ✅ | ✅ | ✅ | ✅ |
| BL7 窗口面积 | ✅ | ✅ | ✅（三次修正后） | ✅ | ✅ |
| BL8 电池 | ✅ | ❌ **否掉** | — | — | — |
| BL9 Wi-Fi | ✅（删掉 wifiBand 后） | ✅ | ✅ | ✅ | ✅ |
| BL10 ABI | ✅ | ✅ | ✅ | ✅（修正后） | ✅ |
| BL11 编解码器 | ✅（删掉三个死键后） | ✅ | ✅ | ✅ | ✅（37 份命中） |
| BL12 跨报告 | ✅ | ✅ | ✅ | ✅（独立端点） | ✅ || BL13 | **传感器子集关系没人查**：`sensors.fifoCount`（支持批处理的个数）不可能超过 `sensors.count`（总数） | **已修·有守卫**（`sensor_count.go`，只记缺口） |

**BL13 实测**：离线重放 75 份 **0 变化**——库里两组真实值 `35/29`、`37/31` 都满足，
且都是**真子集**（不是「全有或全无」），说明这条判据对真实设备有区分力。
改写 `sensors.count` 伪造机型档次（旗舰机传感器多）是最省事的手法之一，而 `fifoCount` 往往不跟着改。

**这轮又被结构守卫救了一次**：我第一次把调用插进了 `declarationTimeline` 的 `if` 分支内部，
`TestNoFindingCallNestsInsideAnotherBranch` 当场红并精确指出位置——第 13 轮加的那条守卫，
第一次实战就抓到了新代码。这条记在案。| BL14 | **采集器的 SELinux 域没人验**：报告若不是由普通应用上下文读出的（`su` / `shell` / `system_app`），其中读数不能当「App 可获得的值」——而这条纪律只写在文档里，没有判据 | **已修·有守卫**（`selinux_domain.go`，前缀判断，只记缺口） |

**BL14 实测**：离线重放 75 份 **0 变化**——库里 5 份全是 `untrusted_app`。
判据只做**前缀**判断（`untrusted_app` 与 `untrusted_app_NN`），因为域后缀随 targetSdk 变；
不做枚举，避免「targetSdk 一升级就误报」。

这条补的是一个**口径漏洞**而不是新信号：AGENTS.md 第 3 条写着「不以 ADB shell 或特权上下文读数
冒充 App 可获得的值」，但在此之前**没有任何判据检查过视角**——报告的 `selinuxDomain` 一直只是
一个展示字段。现在它若是特权域，报告会自己说出来。| BL15 | **可用核数 > 内核配置核数**（声明了硬件里没有的核） | **已修·有守卫**（`cpu_core_count.go`，只记缺口） |
| BL16 | **核集之和 == 可用核数** | **否掉**（两个方向无法区分，见下） |

**BL15**：`cores ≤ coresConfigured` 是不变量（能用的核不可能是硬件里没有的）。实测 8/8、9/9 全部满足。

**BL16 为什么否掉**：第一版写的就是「核集之和必须等于 cores」。语料立刻抓到 3 份反例：
`cores=9` 而 `cpu.cpuParts` 合计只有 **8**。原因是逐核读 MIDR 时某一核可能读失败，签名只有 8 段。
而这个形状与「把 cores 从 8 改成 9 伪造档次」**在算术上完全无法区分**——两个都是 `sum < cores`。

判据若无法区分「读少了一个」与「声明多了一个」，就不能做——调阈值也不行（攻击者只加 1）。
这与 BL8 同类：**关系不成立就不做**。代码已删，只留 BL15 那条方向唯一的不变量。| BL17 | **`verifiedBoot` 的取值不认识**（不在 green/orange/yellow/red 里） | **已修·有守卫**（`boot_state.go`，复用 `propertyBootVocabulary`，只记缺口） |
| BL18 | **`verifiedBoot=green` 但 dm-verity 没在强制执行** | **已修·有守卫**（`boot_state.go`，只记缺口） |

**BL17/BL18 实测**：离线重放 75 份 **0 变化**——库里 `orange+enforcing ×2`、`green+enforcing ×3`，
两种组合都满足。BL17 的判据**复用** attestation 那条的 `propertyBootVocabulary`，
没有重抄第二份词表（第 6 轮抽词表就是为了这种复用）。

**BL18 的方向说明**：green 的含义是「启动链验证通过且 dm-verity 在强制执行」——
同一个状态的两个面，不是两个独立观测。反过来 `orange + logging` 是可能的（解锁后可以关 verity），
所以只在 green 这一侧判，不在 orange 侧判。

**顺带记一个反复犯的错**：接入时我第二次把调用插进了 `declarationTimeline` 的 `if` 分支内部，
`TestNoFindingCallNestsInsideAnotherBranch` 再次当场抓到（报文精确到行）。这条守卫到现在抓了两次，
两次都是我。| BL19 | **报告的来源没人验**：包名与签名是否来自我们发布的 App，从未检查过 | **已修·有守卫**（`app_provenance.go`，两条缺口：`FOREIGN_PACKAGE` / `UNKNOWN_SIGNER`） |

**为什么这条值得做**：判定链一直在判断「设备是不是伪装」，却从没判断过「**报告是不是我们发的那个
App 产生的**」。一份改包（换 applicationId / 重签名）的采集器产出的报告，数据可能仍真实，
但它绕过了我们发布的采集逻辑——字段口径、采集视角、屏蔽规则都可能被改过。

**它的代价写进代码了**：`knownSignerSha256` 是**需要维护**的表。换签名密钥时必须同步更新，
否则所有诚实报告会被报成 `UNKNOWN_SIGNER`。所以缺口文案里直接写「若你刚换了签名，改
app_provenance.go 的已知签名表」——让下一个人知道该改哪里，而不是去查判定链。

**实测**：离线重放 75 份 **0 变化**（库里 `com.sigmark.app` + `e424900e…3904` 全在表里）。
守卫四条，含「同一条证书的大小写与冒号写法都必须认」——不归一化会让一条证书看起来像两个。

**第三次被同一条守卫抓到**：接入时我又把调用插进了 `declarationTimeline` 的 `if` 分支内部，
`TestNoFindingCallNestsInsideAnotherBranch` 第三次当场发现。三次都是同一个位置、同一个错误。| BL20 | **进程位宽与架构能力没人比**：64 位进程必须跑在 64 位 arch/ABI 上 | **已修·有守卫**（`process_bitness.go`，只判 64 方向，只记缺口） |

**BL20 与 BL10 的分工**：BL10 比「abi64 ⊆ abis」与「64 位 ABI 配 32 位 arch」；这条补另一半——
即使把 `arch` 与 `abi64` **一起**改成 32 位的自洽组合，`processBitness` 仍会说「我是 64 位」，
那时只有这条能发现。

**反方向不判**：32 位进程跑在 64 位内核上完全正常（很多应用至今只有 armeabi-v7a 包）。
这条纪律由 `TestBitnessSilentOnRealAndPlausibleValues` 里 `32/aarch64` 那一组钉住。

**实测**：离线重放 75 份 **0 变化**（库里全 `64 / aarch64 / arm64-v8a`）。

**这轮接入位置是对的**：这次先查 `declarationTimeline` 的行号、插到它**前面**，
`TestNoFindingCallNestsInsideAnotherBranch` 没再报——前三次的错法到此为止。| BL21 | **同一个事实的两次读数没人比**：`runtime.openGlEs`（系统声明）与 `runtime.glesProbeVersion`（驱动实测） | **已修·有守卫**（`gles_version.go`，只在探测通过时比，只记缺口） |

**为什么值得做**：这两个字段是**同一个事实的两次独立观测**——一个来自 `PackageManager` 的系统声明，
一个来自真正建了 EGL 上下文后读到的驱动版本。不相等意味着「系统配置被改过」或「驱动被换过而配置没跟着改」。
这是本批判据里第一种「同一事实两次读数」的形状，比跨字段推断硬。

**两条纪律**：
- **只在 `glesProbeResult=pass` 时比**：探测失败时版本可能是残值，拿它比会得出假结论；
- 只比主次版本（`3.2` vs `3.2.0` 视为相同），且只记缺口——厂商声明保守、驱动高一级是可能合法的。

**实测**：离线重放 75 份 **0 变化**（库里两者都是 `3.2`）。| BL22 | **同一块屏的两次读数没人比**：`display.resolution`（DisplayMetrics）与 `display.visibleDisplays` 里「默认显示」那一项 | **已修·有守卫**（`display_default.go`，只记缺口） |

**为什么值得做**：两个字段来自显示子系统的不同调用（`DisplayMetrics` vs `DisplayManager.getDisplays()`），
默认显示只有一块，宽高必须一致。这是 BL21 同型的「同一事实两次独立观测」，
本批已出现两次，说明这个形状在真实数据里很常见。

**纪律**：找不到「默认显示」那一项 → 沉默（认不出就不判）；允许旋转（宽高互换）；
多屏设备的副屏不参与比较。

**实测**：离线重放 75 份 **0 变化**（库里三组分辨率两处都一致）。| BL23 | **Android 版本名与 API 级别没人对**：`system.release` ↔ `system.api` 是平台规定的一一对应 | **已修·有守卫**（`android_release.go`，标准映射表，只记缺口） |

**为什么这条与「扩表」不同**：这张表是 **Android 平台规定**（14↔34、15↔35…），不是设备登记表。
扩它的风险极低：新版本发布时补一行；**不补也不会误报**，只会沉默（表外版本名一律不判）。
这一点写在 `androidApiOfRelease` 的注释里，与 BL16 的教训同源——任何表都必须说清「不全会怎样」。

**实测**：离线重放 75 份 **0 变化**（库里 14/34 全部匹配）。| BL24 | **补丁日期 ≤ 构建日期 + 90 天** | **否掉**（68/75 命中，含诚实机 MI 8，无法与「厂商补丁更新」区分） |

**否掉的证据（离线重放 75 份）**：

| 构建号 | 补丁 | 份数 | 差 |
| --- | --- | --- | --- |
| UKQ1.230924.001 | 2026-07-05 | 25 | ~1000 天 |
| UP1A.231005.007 | 2026-07-05 | 15 | ~1000 天 |
| UKQ1.230804.001 | 2026-07-05 | 4 | ~1000 天 |
| **QKQ1.190828.002** | **2020-12-01** | **4** | **466 天** |

前几组是实验室机器的统一特征（补丁级别被改成 2026-07-05，构建号日期不变）——**信号是真的**。
但 `QKQ1.190828.002 / 2020-12-01` 那 4 份是 **MI 8**，我们自己的诚实机：
它在真机上就是 466 天，说明「补丁晚于构建」在真实设备上**可以合法发生**（厂商 OTA 只更新补丁级别）。
把容差抬到两年就抓不到任何东西了，所以这条判据**不成立**，代码已全部撤掉。

**留下的观察**：`2026-07-05` 这个补丁值出现在 60+ 份旧构建号上，本身就是实验室机器的指纹。
它值得记在这里，但**不能变成判据**——因为判据要能区分它与合法的 OTA 更新，而我做不到。| BL25 | **同一块屏的刷新率没人比**：`display.refresh` 与 `display.visibleDisplays` 里「默认显示」项的刷新率 | **已修·有守卫**（`display_default.go`，只记缺口） |

**为什么值得做**：把 90 Hz 写成 120 Hz 能让机器看起来更新，而 `visibleDisplays` 里的当前模式不会跟着改。
这是第三次同型判据（BL21 GLES 版本、BL22 默认屏分辨率、BL25 刷新率）——「同一事实有两条独立读取路径」
是本批最有产出的形状。

**纪律**：0.5 Hz 容差（60.0 vs 59.94）；找不到默认项沉默；副屏不参与。
与 BL22 共用 `defaultDisplayEntry`，不重抄一份列表解析。

**实测**：离线重放 75 份 **0 变化**（库里 90/90、120/120 全部一致）。
---

## 盲区目标总表（续，BL13–BL25）

| 编号 | 缺陷 | 状态 | 语料 |
| --- | --- | --- | --- |
| BL13 | 传感器 `fifoCount` 不可能超过 `count` | 已修·有守卫 | 0 变化（预防性） |
| BL14 | 采集器的 SELinux 域必须是普通应用域 | 已修·有守卫 | 0 变化（预防性） |
| BL15 | 可用核数不可能超过内核配置核数 | 已修·有守卫 | 0 变化（预防性） |
| BL16 | 核集之和 == 可用核数 | **否掉**（读失败的核与「声明多一个」无法区分） | — |
| BL17 | `verifiedBoot` 取值必须在词表里 | 已修·有守卫 | 0 变化（预防性） |
| BL18 | `verifiedBoot=green` 必须配 `verityMode=enforcing` | 已修·有守卫 | 0 变化（预防性） |
| BL19 | 报告来源：包名 + 签名必须是我们发布过的 | 已修·有守卫 | 0 变化（预防性） |
| BL20 | 64 位进程必须跑在 64 位 arch/ABI 上 | 已修·有守卫 | 0 变化（预防性） |
| BL21 | GLES 版本：系统声明 vs 驱动实测 | 已修·有守卫 | 0 变化（预防性） |
| BL22 | 默认屏分辨率：DisplayMetrics vs visibleDisplays | 已修·有守卫 | 0 变化（预防性） |
| BL23 | Android 版本名与 API 级别必须成对 | 已修·有守卫 | 0 变化（预防性） |
| BL24 | 补丁日期 ≤ 构建日期 + 90 天 | **否掉**（MI 8 真机违反 466 天） | — |
| BL25 | 默认屏刷新率：`refresh` vs visibleDisplays | 已修·有守卫 | 0 变化（预防性） |

**统计**：25 条里 22 条落地、3 条否掉（BL8 电池、BL16 核集、BL24 补丁日期）。
真命中仍是 **BL4（22 份）** 与 **BL11（37 份）**；其余都是预防性（语料 0 变化）。

**三次否掉的共同点**：理论关系成立，但**真实设备有合法例外**。准入清单第二问
（是不变量还是可变语义）连抓三次，它是这份清单里最有价值的一问。

**六次接入位置错误**：BL10、BL13、BL15、BL19 与两次更早的插入都误把调用放进
`declarationTimeline` 的 if 分支内，全部被 `TestNoFindingCallNestsInsideAnotherBranch` 当场抓住。
这条结构守卫是本批最有用的一条测试——它抓的不是判据写错，而是**判据压根没跑**。
---

## 常量字段审计（2026-12-09，脚本 `backend/scripts/constant_fields.py`）

**为什么做这个**：一条判据的前提是「这个字段会变」。若某字段在整批语料里永远是同一个值，
围绕它写的判据**不可能命中**，而台账上会显示「已修·有守卫」——这与 BL9/BL11 的死代码同类，
只是原因不同（那边是字段没被采集，这边是采到了但恒定）。

**实测（快照 75 份，222 个带值字段）**：**74 个字段只有一个取值**。判断分三类：

| 类别 | 例子 | 结论 |
| --- | --- | --- |
| 硬件/系统唯一决定，恒定正常 | `cpu.arch=aarch64`、`cpu.pageSize=4096 B`、`environment.selinuxDomain=untrusted_app`、`media.audioSampleRate=48000 Hz` | 无害 |
| Android 语义上本就该恒定 | `environment.capBnd=0000…0`（普通应用的 capability 集为空）、`app.package=com.sigmark.app`、`app.certSha256=e4249…` | 无害（但因此**不能**用来区分机器） |
| **可疑：本应变化的字段恒定** | 见下 | **BL26** |

### BL26：两个「本应变化却恒定」的字段（未验证，待查）

| 字段 | 恒定值 | 份数 | 为什么可疑 |
| --- | --- | --- | --- |
| `battery.sysBatteryTemp` | `310` | 75/75 | 电池温度不可能在两个月、两台机上永远是 31.0°C。更像读的是某个固定节点，或单位换算写死 |
| `display.cutoutInsets` / `display.systemBarInsets` | 全 0 | 75/75 | 真实设备一定有状态栏内边距；全 0 说明读取时的窗口状态不对（或读错了 API） |

**状态：已用真机证据确认（2026-12-09，设备 `<SERIAL-NE2213>`）**

- **电池温度**：`adb shell dumpsys battery` → `temperature: 241`（24.1°C），
  `cat /sys/class/power_supply/battery/temp` → `241`。而 75 份报告全是 `310`。
  **采集器报的温度与实时读数不符，且两个月、两台机都是同一个值** —— 这个字段没有区分力。
- **窗口内边距**：`adb shell dumpsys window displays` →
  `cur=1080x2400 app=1080x2146`，即系统栏占 **254 px**。而 75 份报告全是「左 0 · 上 0 · 右 0 · 下 0」。
  **采集器把内边距读成了 0**，这个字段同样没有区分力。

两处都是**采集侧的缺陷**（App 读数写错或读错节点），不是判定链的问题。修它要改 App 并重新发版，
本轮只做记录——按准入清单，**没有可靠输入的判据不写**：`systemBarInsets` 从今天起不能用来判断任何事。

**一处必须补充的事实（2026-12-09 复核）**：`310` 的来源**仍未确定**，别当成已经查清。

- 采集器读的是 `/sys/class/power_supply/battery/temp`（`SysfsReadings.kt` 的 `BATTERY_TEMP`），
  它在设备上读出来是 **241**；备选节点 `/sys/class/power_supply/bms/temp` 在那台机上**不存在**
  （`No such file or directory`），所以「主节点失败走了备选」这个解释**不成立**。
- 那么 310 只能来自别处：可能是 App 进程读该节点被 SELinux 拒绝后走了另一条代码路径，
  也可能是某个旧版本留下的常量。**要确定它，必须抓一份新报告并对照 App 版本**
  ——本轮只有 shell 视角，拿不到 app uid 的读数。

**若未来修这两处**：改 `app/src/main/java/com/sigmark/app/collector/` 里对应的探针，
并确认 `dumpsys battery` 与 `WindowInsets` 的取值口径一致（一个是十分之一度，一个是 px）。 我尝试在线上设备上用 `dumpsys window` 复核内边距，
但一台离线（`<SERIAL-PIXEL6> offline`）、另一台的 `dumpsys window` 没有输出可用行，
所以**没有实测证据**，只能记录疑问。按准入清单，**没有证据就不写判据**——
这条留给下一次带设备的机会。

**顺带结论**：`memory.lowMemory=否`、`environment.tracerPid=0`、`app.debuggerConnected=否`
这些恒定的「正常值」字段**没有区分力**：它们是「预期为空」的字段，恒定是正常的，
不要围绕它们写判据。
---

## 盲区线结项（2026-12-09，BL1–BL26）

**最终回归**（跑在部署后的 `5ffbc72` 上）：`go test ./... -count=1` 全绿、e2e **37 PASS**、
security **35 PASS**、web **238 pass**、`tsc` 干净、`readyz` ready（fieldSet 34、活跃 5 份）、
`local = remote = 5ffbc72`。

**账**：26 条里 **22 条落地判据**、**1 条结项为采集缺陷（BL26）**、**3 条否掉**（BL8 / BL16 / BL24）。
真命中仍是 **BL4（22 份）** 与 **BL11（37 份）**；其余为预防性（语料 0 变化）。

**这条线最值钱的三件东西**（都不是判据本身）：

1. **《判据准入清单》五问**：三次否掉（BL8/BL16/BL24）全是第二问「是不变量还是可变语义」抓的；
   一次死代码（BL9/BL11）是第一问「字段真的被采集吗」抓的。
2. **`TestNoFindingCallNestsInsideAnotherBranch`**：抓到我六次把判据插进别人的 if 分支——
   那不是判据写错，是**判据压根没跑**。
3. **`constant_fields.py`**：从「字段恒定」反推采集缺陷，第二次运行就抓到 BL26 两个字段，
   并被真机读数证实（温度 310 vs 241、内边距全 0 vs 254 px）。

**留给下一次的**：
- BL26 的**原因**仍未确定（310 从哪来），需要抓一份新报告对照 App 版本；
- `battery.sysBatteryTemp` 与 `display.systemBarInsets` 在查清前**不可用于任何判据**；
- 盲区清单剩余 150+ 个沉默字段未逐条判断，但已证明其中不少是「本来就恒定」的字段，
  按 `constant_fields.py` 的输出可以快速排除，不必逐个人工看。
---

## 结构与性能（2026-12-09，`2b311b9`）

| 项 | 结果 |
| --- | --- |
| 证书链验签缓存 | 单次验签 **1.40 ms → 1.62 µs**；判定全流程 **1.09 ms → 0.27 ms**（≈4×） |
| 判据注册表 | 骨架 + 接线 1 条（`PRIVILEGED_SELINUX_DOMAIN`），内联调用已删 |
| 行为中性验证 | 离线重放 75 份：缓存接入 **0 差异**、注册表接线 **0 差异** |
| 线上确认 | `readyz` ready；自定义机仍 78/D、7 条缺口；e2e 37 PASS |

**一个测量才发现的事实**：75 份里只有 19 条唯一链，但 1000 份次判定走了 **756 次验签**——
**同一份带链报告在一次判定里平均验 3 次签**。所以缓存的收益不是「跨报告重复」，
而是「单份内部的重复调用」也被吃掉了。

**注册表为什么值得做**：本批 26 条判据里，我**六次**把新判据插进别人的 `if` 分支内部，
每次都是 `TestNoFindingCallNestsInsideAnotherBranch` 事后抓出来的。注册表把「插在哪」这个问题取消掉，
比那条守卫更彻底。分类迁移计划写在 `declaration_registry.go` 的注释里——
**产 cap 的、三个覆盖率单元、三条互斥 if-else 明确不搬**（接口装不下，硬搬只是换个马甲）。
---

## 第十类缺陷：测试把「代码放在哪个文件」当成契约（2026-12-09）

**同一形状出现六次**，全部发生在拆分大文件的过程中：

| # | 位置 | 症状 |
| --- | --- | --- |
| 1 | `judgement_nesting_test.go` 写死 `score.go` | 静默变窄：axis_declaration.go 的 14 处判据调用脱离视野 |
| 2 | `baseline_accuracy_test.go` 手写判定文件清单 | 静默变窄：新拆的 6 个文件漏检 |
| 3 | `basis_whitelist_coverage_test.go` 写死 `hardware_facts.go` | 拆分者为迁就它，不敢把 basis 字面量搬走 |
| 4 | `reason_labels_crosslang_test.go` 写死 `score-view.ts` | 拆成 7 个文件后直接变红 |
| 5 | `device-profile-evidence.test.mjs` 写死 `hardware_facts.go` | 拆成 4 个文件后 TypeError |
| 6 | `challenge_binding_test.go` 写死 `main.go` | 元守卫上线当天抓到（main.go 是下一个最可能被拆的） |

**为什么这是一种缺陷而不是洁癖**：前三次是「守卫还在跑，但保护面少了一半」——测试是绿的，
所以没人会去看它。后三次是「直接红」——但红的原因是测试过期，不是代码坏了，于是最省事的
修法就是改断言，而那会把守卫改成只看新文件名，下一次拆分再犯一遍。

**根治手段**：`TestNoTestPinsASingleSourceFile`（`source_scan_guard_test.go`）。
它扫所有 `*_test.go` 与 `web/test/*.mjs`，凡是 `ReadFile("xxx.go")` 这类「按名字读单个源文件」
的写法就报错，只放行写清理由的豁免项（目前只有语料快照 `report-bodies.json`）。

**它上线当天就抓到第 6 例**，而且是其中最危险的一个：`main.go` 是路由 + 处理函数 + 启动逻辑
挤在一起的文件，下一个该拆的就是它。

**修第 6 例时踩到的第二个坑**：把「读一个文件」改成「拼起整个包」之后，那条守卫比的是
**字节偏移量**（`reset < classify < assign`）。跨文件拼接的偏移量毫无意义——拼接顺序决定结论。
所以正确改法不是「拼起来」，而是「找到包含锚点的那一个文件，在它内部比较顺序」。
这条写进了那条测试的注释。

**顺带记一条元教训**：这六次里有五次是别的 agent 做的，一次是我做的。它们的共同点是
「测试里写了一个文件名字符串」——而字符串不会报错、不会过期报警，它只是慢慢地不再覆盖新代码。
---

## 重构本身的教训（2026-12-09，上帝模块清理）

### 1. A/B 对拍抓到过一次真正的行为改变

拆 `protocol_catalog.go` 时，用「254 键 × 5003 值 = 1,270,762 组」的对拍矩阵验证。
矩阵红了两次，**第二次是真 bug**：

> `system.propertyDevice ← "有服务"` 新实现判 true、旧实现判 false。
> 原因：原实现 propertyModel 用 `productModelCode`、propertyDevice 用 `productDeviceCode`；
> 合并 case 时两边都用了 model 的正则，等于**放宽了 device 代号的字符集**
> （中文能过 `\p{L}`，过不了 ASCII 正则）。

如果没有这条对拍，它会以「编译通过、单测全绿、**协议悄悄放宽**」的形态进库——
这正是本仓库最怕的一类缺陷：没有任何东西报错，但接受面变宽了。

**结论**：像 `validXXX` 这种「输入检查」函数，重构后必须用**矩阵对拍**而不是「跑几个例子」。
例子只能证明你想得到的分支没坏；矩阵能证明你想不到的分支也没变。

### 2. 工具自己会误判，量级复查是必须的

给 `god_module_scan.py` 加「数据型不参与打分」之后，第一次跑出 **178 个数据型文件**——
明显不对。原因是判据只看「函数少、无长函数」，于是 60 行 2 函数的小文件全被算成“数据型”。
改成「**必须同时又长又简单**」（行数超半阈值或声明块超阈值）后变成 4 个，都是真的数据表。

**如果不复核输出量级**，这次修改会被当成「优化了扫描器」，实际是把大部分真实超标项藏起来了。

### 3. 元守卫的正则要按「实际出现过的写法」写

`TestNoTestPinsASingleSourceFile` 第一版只匹配 `os.ReadFile("x.go")`。
放宽到 `readFileSync(new URL('../src/x.tsx'))` 之后，**一次从 1 处涨到 7 处**——
说明这一类缺陷的规模比最初的观察大得多。

守则：写「禁止某种写法」的守卫时，先把仓库里**所有真实出现过的写法**枚举一遍，
不要只写自己脑子里那一种。

### 4. 进度（第 5 轮结束时）

超标文件：**27 → 4**（另有 4 个数据型文件按设计不计分）。
拆掉的大文件：`score.go` 3667、`attestation_verify.go` 1184、`rom_diagnose.go` 1152、
`hardware_facts.go` 1138、`rom_review.go` 943、`protocol.go` 889、`main.go` 740、
`score-view.ts` 651、`cluster_store.go` 519、`device_profile.go` 430、`evidence_verify.go` 411、
`protocol_catalog.go` 400、`core_family.go` 353、`score_evidence_tier.go` 317、
`identity_summary.go` 310、`security.tsx` 249、`assets.tsx` 229、`field_dictionary.go` 223、
`score-panel.tsx` 158。

**每一次都要求重放 SHA256 与 `D0F3B3BF…E458` 逐字节相同**，而拆掉的路径里有一半
（`romcheck` / `cluster` / `valid` / `evidence-log-verify` / `core_family` / `identity_summary`）
**根本不在重放覆盖内**——那些都另外做了 A/B，并在回话里写清「用什么证明的」。
### 5. 收尾（第 6 轮）：超标文件归零

`god_module_scan.py` 报 **0 个执行型超标文件**，另有 6 个数据型文件按设计不计分
（`declaration_registry_batch4` 这类「一个函数就是一张登记表」——扫描器用 `Code:` 字面量
密度 ≥8 条来识别，因为拆它只会把同一张表摊散，而**顺序就是语义**）。

累计拆掉 **22 个大文件**，从 `score.go` 3667 行到 `score-panel.tsx` 158 行。
其中**一半以上不在离线重放覆盖范围内**（`romcheck` / `cluster` / `valid` / `evidence-log-verify` /
`core_family` / `identity_summary` / `surviveAggregate` / `behaviorAxis` 的顺序），
那些都另外做了 A/B，并且都写清了「用什么证明的」。

**一处必须记住的区分**：重放证明的是「判定产物没变」；A/B 证明的是「这个函数没变」。
`axis_behavior` 那次就遇到了这个问题——重放写盘前会 `sort.Strings`，
所以它只能证明「扣分集合与分值没变」，证不了**顺序**。所以那次另外探了排序之前的
`scoreAssembleAxes` 状态，导出 75 份报告的原序，哈希相同才算过。
### 6. 清单本身会空转（第 8 轮，写清单的守卫抓到第一例）

写 `TestReplayCoverageDeclarationMatchesCode` 的目的，是把
`docs/RESTRUCTURE-CHECKLIST.md` 里那份「哪些路径被重放覆盖」的清单变成可执行断言
（从 `scoreReportDocument` 做调用图可达性分析，逐条核对声明）。

**它第一次跑就绿了——但有一条是假的。** 我在「未被重放覆盖」那栏写了
`validateParameterValue`（我以为是上报校验的最外层函数），**这个函数在包里根本不存在**，
于是 `reachable[name]` 恒为 `false`，那一条**静默空转通过**。

发现方式：掉过头去 grep 这个名字，零命中。

于是补了一条前置检查：**清单里的每个名字必须在包内真实存在**，否则直接报「名字写错了，
这一条正在空转通过。改清单，不要删检查」。加上之后它立刻把那条揪出来。

**这是本仓库第十次遇到同一类形状**：检查还在跑、还是绿的、但保护面已经空了。
清单、守卫、测试、扫描器——四种载体，一个病因：
**「它通过了」不等于「它检查了」。**
---

## 真机端到端验证（2026-12-10 01:44，报告 `c7e57ad3`）

设备重新插上后第一次跑完整闭环：**App 采集 → 上传 → 服务端判定**。

### 结果：78/D，三条扣分，七条缺口

| 项 | 值 |
| --- | --- |
| 报告 id | `c7e57ad3-d43f-4b5b-8f4f-6d4974199d22` |
| 判定 | **78 / D**，覆盖率 0.94 |
| 扣分 | `HARDWARE_CHANNEL_CONFLICT -30`、`OVERLAY_PATH_CONFLICT -15`、`MODEL_CODENAME_CONFLICT -10` |
| 缺口 | 7 条（含 `DISPLAY_GEOMETRY_INCONSISTENT`、`MODEL_CODENAME_MISMATCH`） |

### 这台机器的实际状态（值得记）

`adb shell getprop` 与 App 读到的 `Build.*` **不一致**：

| 通道 | model | device |
| --- | --- | --- |
| `adb getprop ro.product.model` | Pixel 6 | oriole |
| 报告里的 `system.model` / `system.device` | **NE2213** | **lemonadep** |

也就是说这台机器上至少叠了两层改机：native 属性层伪装成 Pixel 6，Java `Build` 层伪装成
OnePlus NE2213。两个伪装层自己也没对齐，于是本系统的多条独立通道同时报警：

- `MODEL_CODENAME_CONFLICT`：型号 NE2213 的代号应为 `ovaltine`，实测报 `lemonadep`（另一台已登记型号 le2123 的代号）；
- `HARDWARE_CHANNEL_CONFLICT`：`totalRam=12.00 GiB` vs `physicalRam=7.44 GiB`（差 4.5 GiB）、
  `socModel=SM8450`、`selinuxVendorEvidence` 里 exynos/slsi/gs101 指纹与 qcom 声明并存；
- `OVERLAY_PATH_CONFLICT`：镜像内 overlay 路径给出 `rro=lemonadep`、`product_dir=ym` 两个不同代号。

**这是本系统第一次在真实设备上、由真实采集触发完整判定链并给出可解释的结论**，
而不是靠合成 fixture 或离线重放。三条扣分各自的 `detail` 都指向具体字段对比，人工复核可直接跟。

### 这次暴露的两个操作层问题（不是判定问题）

1. **上传不是自动的**：设备上积压了 **12 份待上传报告**，`选择这份报告 → 重试本次提交` 才能发出。
   服务端在此之前 30 分钟内**没有任何 submit 请求**。App 的「整体获取」只采集，不上传。
2. **adb 点击需要取 clickable 节点的 bounds**，不是文字节点的 bounds —— 我按文字位置点了两次都没反应，
   `uiautomator dump` 里 `clickable="true"` 的节点才是可点区域（差 60-90 px）。
---

## 还债：DB 分支终于有运行期证据（2026-12-10）

### 之前的错误结论

我在重构报告里写过「`cluster_store` / `rom_review` 的 DB 分支没有运行期证据——本机无 Postgres」。
**那是错的**：`docker compose` 里就有 `db`（postgres:17-alpine），只是它**没有把 5432 暴露到宿主机**，
所以宿主机上 `go test` 连不上，看起来像「没有库」。

正确做法：**在 compose 网络里跑 Go 测试**，DSN 指向服务名 `db`。

### 结果

```
=== 全量（隔离库 sigmark_test，真实 schema）===
PASS 1065   FAIL 0   SKIP 11
```

之前跳过的 DB 测试现在真的在跑并通过，包括：
`TestAttestationChallengeDatabaseLifecycle`、`TestBaselineAccuracyReadsRealSchema`、
`TestStaleClusterReportsAgainstPostgres`、`TestAccuracyUnknownGroundTruthIsUndecided`、
`TestBaselineFalsePositiveIsCounted`、`TestJudgmentPathNeverReadsGroundTruth`（换成真库仍成立）。

剩下 11 条 SKIP 全部是**容器环境限制**，与 DB 无关：容器里没有 `python`（扫描器守卫）、
没有 `docker` CLI（镜像年龄守卫）、以及需要外部语料/环境变量的几条。

### 三处必须记住的坑（都实际踩了）

1. **绝不能用生产库跑测试**：这些测试会 `insert into reports / device_assets / baseline_devices`。
   脚本先建 `sigmark_test`，用 `pg_dump --schema-only` 灌真实结构，测试只碰它。
2. **PSQL DSN 里的大括号不能省**：`"$Database?sslmode=disable"` 会被 PowerShell 解析成变量
   `$Database?sslmode`（`?` 在变量名里合法），DSN 变成 `.../=disable`，
   连接时报 `database "=disable" does not exist`。必须写 `${Database}` + 拼接。
3. **这些测试不是幂等的**：它们往库里插 fixture，第二次跑会撞上「空库才对」的断言。
   所以脚本支持 `-Reset` 重建测试库。

### 交付物

`backend/scripts/run_db_tests.ps1`：一条命令建隔离库、灌 schema、在 compose 网络里跑测试、核对 ok/FAIL。
用法：`powershell -NoProfile -ExecutionPolicy Bypass -File scripts\run_db_tests.ps1 [-Reset] [-Pattern ...]`。
---

## App 批量上传（2026-12-10，1.33.0 / versionCode 80）

### 为什么做

真机上积压 **12 份待上传**，每份都要点「选择这份报告 → 重试本次提交」，服务端 30 分钟内收不到任何 submit。
「整体获取」只采集不上传（与 `AGENTS.md` 的「默认本地采集、无后台上传」一致），所以人必须一份份点。

### 做了什么

`UploadBatch.kt`（进度模型 + 纯函数文案）+ `UploadCoordinator.submitAll()`（**串行** for 循环，
每份 `begin→freeze→send→finish`，单份 try/catch 只记账不抛出）+ 对话框上的「全部上传」按钮。

三处可见：对话框顶部「上传中 3/12」→「批量上传完成 · 成功 7、失败 4」；正在发的那行标「上传中…」；
失败的行标「上次未送达，仍在待上传」并**留在队列里**。批量跑时三个按钮全部置灰。

### 真机实测（设备 `<SERIAL-NE2213>`）

| 时点 | `reports` 行数 | max(received_at) |
| --- | --- | --- |
| 上传前 | 6 | 12-09 17:44:20 |
| 第一批后 | **13** | 12-09 18:06:04 |
| 第二批后 | **15** | 12-09 18:07:51 |

第一批「成功 7、失败 4」，第二批重跑那 4 份「成功 2、失败 2」——**正好证明「失败不中断、留待补发」能用**：
其中 2 份是瞬时失败，重试即过。

### 一个必须记下来的现象：两份 2026/12/4 的旧报告被服务端拒收

```
submit report rejected: schema=4 fieldSet=34 params=225 metrics=6
  firstInvalid=environment.fileIntegrity (status=AVAILABLE,reason=)
```

**判定：不是本次重构引入的回归。** 依据有三条：

1. 这两份一直躺在「待上传」队列里（12/4 起就没发成功过），不是今天才失败；
2. 库里 22 份**已接受**报告的 `environment.fileIntegrity` 全是 `sizes=` 前缀、549 字符、5 段，
   而那两份是另一种形状——**旧版采集器的格式**；
3. 12/09 那次 `protocol_catalog` 拆分的 A/B 覆盖了 1,270,762 组（含该键的全部字面量与变体），
   输出逐字节相同。

但它们**仍然暴露了一个设计问题**：一份报告因为**一个字段值格式过时**被整份拒收，
其余 224 个字段的证据全部丢弃。对「长期保留报告库」的产品来说，这等于让旧版 App 采集的数据永远进不了库。
是否改成「字段级降级（该字段记 RESTRICTED / 旧格式）」而不是整份 400，需要单独决策——本轮只记录，不擅自改。
---

## 批量上传的计账抽成纯函数（2026-12-10，1.34.0 / versionCode 81）

### 为什么还要再做一版

1.33.0 的「全部上传」在真机上验过（成功 7 失败 4），但那是**运行证据**，不是**每次提交都会跑**的证据：
`submitAll()` 里直接改 `UploadBatchProgress` 的字段，失败隔离与计数没有单测。

### 做了什么

`recordBatchOutcome(progress, id, ok)` —— 纯函数，无 Android 依赖：
`done+1`；成功 `succeeded+1`，失败 `failed+1` 且并入 `failedIds`；其它字段原样保留；不改入参。
`submitAll()` 改为逐份调它，删掉四个局部计数器。

### 单测：`UploadBatchTest` 10 条

- 三份全成功 → `done=3 / succeeded=3 / failed=0 / failedIds 空`；
- **中间一份失败、后面继续成功 → `done=3 / succeeded=2 / failed=1`，`failedIds` 恰好只含那一个 id**
  （这条钉的是「失败不中断」）；
- 同一 id 连败两次 → `failed=2` 但 `failedIds` 只有一个元素；
- `batchProgressText`：running 且 done=0 显示「上传中 **1**/12」；done=total 时不出 13/12。

全量：**44 个测试类 / 272 条通过 / 0 失败**。

### 真机复验（`<SERIAL-NE2213>`）

| 时点 | reports | 说明 |
| --- | --- | --- |
| 上传前 | 15 | 18:07:51 |
| 第一批（2 份旧格式） | 15 | 「成功 0、失败 2」——**失败只记账、不伪造成功** |
| 整体获取 1 份 + 全部上传 | **16** | 18:16:47，界面「成功 1、失败 2」 |

那 2 份 2026/12/4 的旧格式报告仍在队列里，属上一轮已记录的「旧格式整份拒收」问题，不是本次引入。

### 第二台设备：确实只连了一台

`adb kill-server` + `start-server` 之后仍只有 `<SERIAL-NE2213>`。
Windows PnP 只枚举到一个 Android 设备：

```
OK  Pixel 6
OK  Android Composite ADB Interface
```

**结论**：第二条线要么是充电线（不含数据线芯），要么设备端 USB 模式停在「仅充电」。
这属于硬件/线材问题，软件侧已确认没有第二个 ADB 设备可装。目标第 ③ 项因此**外部阻塞**，
不是遗漏——`<SERIAL-PIXEL6>` 上次出现是 12-09 20:xx，之后再未枚举到。
---

## 设备连接诊断（2026-12-10 04:45）

用户重新插了两部手机，`adb devices` 仍只有一台。逐层查下来是两个不同的问题：

### ① 第二部手机：**USB 描述符读不到**（不是 ADB 问题）

Windows PnP 里有一条错误节点：

```
Error  USB  未知 USB 设备(设备描述符请求失败)   USB\VID_0000&PID_0002\8&1FB63BB6&0&11
```

`VID_0000&PID_0002` 的含义是**主机读不到设备描述符**——故障在 USB 层，比 ADB 更下面。
常见原因：数据线只通电源不通数据、USB 2.0 端口供电不足、或设备 USB 状态卡死（需要拔插/换端口）。

尝试用 `Disable-PnpDevice` + `Enable-PnpDevice` 重启该节点，返回「常规故障」——**需要管理员权限**，
本会话没有提权，所以没做成。

### ② 第一部手机：在线但**锁屏**

`<SERIAL-NE2213>` 状态是 `device`，但 `uiautomator dump` 只拿到 29 个节点，
全是锁屏内容（`04:32`、`12月10日周四`、`已充满电`、`已连接到 USB 调试`）。
`input swipe` 上滑之后变成 92 个节点，仍然是锁屏 + 一条 USB 调试通知。

**结论**：UI 驱动的测试（点「整体获取」→「全部上传」）现在做不了——
既需要**解锁手机**，也需要**第二台真的枚举成 ADB 设备**。
两条都不是软件侧能解决的，已如实记录；设备一好就能继续。
---

## 旧格式字段不再让整份报告被拒（2026-12-10，字段级降级）

### 问题

真机上有 2 份 2026/12/4 的旧报告永远发不出去：

```
submit report rejected: schema=4 fieldSet=34 params=225 firstInvalid=environment.fileIntegrity
```

**一个字段的值格式过时 → 整份 400 → 其余 224 个字段的证据全部丢弃。**
对「长期保留报告库」来说，这等于旧版 App 采的数据永远进不了库。

### 做了什么（最保守口径）

`protocol_downgrade.go`：**只对「值不合法」这一种情况降级**——该参数改成
`UNAVAILABLE / INVALID_VALUE`、`Value` 置 nil、写一句说明「服务端按字段集 34 不认这条值的格式，
已按未读归档」，然后**整份复验**（参数级复验抓不住重复键、时序实验、账本这些跨行约束）。

`main_submit.go` 的 `if !report.valid()` 分支里先试降级：降级后仍不合法 → 保持原 400。
`field_set_ahead` 一个字没改。

**四处没按字面做，都有理由**：

| 偏差 | 理由 |
| --- | --- |
| 用 `INVALID_VALUE` 而不是新造 `LAN_VALUE_REJECTED` | `reason` 是跨语言枚举（服务端 / Android `ReadReason` / Web 三份词表）；新造词会让**降级后的报告自己非法**，功能 100% 失效。`INVALID_VALUE` 是现成词，`suppressProjectedKernelChannels` 早就在用它做同一件事 |
| 顺手挪了覆盖率账本一格 | `validCoverage` 按行状态扣账，AVAILABLE→UNAVAILABLE 而账本不动，落库正文就过不了自己的校验 |
| 只降级 `Status==AVAILABLE && Value!=nil` 的行 | `RESTRICTED` 带值、`AVAILABLE` 带 errno 是**两个维度互相打脸**，不是「值不合法」。放宽会把权限证据（`RESTRICTED+errno 13`）悄悄抹成「值不合法」 |
| 降级行多写一句 Note | 只改成 `UNAVAILABLE/INVALID_VALUE` 看起来像「手机读到了但解析不了」——那是谎话，手机明明交了值 |

### 验证

- 新增 10 条测试，含**真实语料护栏**：75 份真实报告降级列表必须全空（防误伤）；
- 真报告正向：225 行 → 降级 1 行、仍可用 209 行，`environment` 账本 34/2 → 33/3；
- 重放 `D0F3B3BF…E458` 逐字节相同（判定链没被改）；
- DB 测试（真 Postgres）`ok 7.199s`。

### 风险（写在这里，别当它不存在）

1. **进库 ≠ 有证据**：降级后该字段永久变成「没读到」，覆盖率下降，极端情况落到 R8（不出版分数）。
   旧报告能进库了，但结论强度比重新采一次低。
2. **上限 8 是拍的**：字段集大改导致一整片格式过时时，这个口子救不了，仍然整份 400。止疼药不是疫苗。
3. **它改了一处客户端自报的数**（coverage 账本）。让正文自洽，但不是真值——拿 coverage 当精确审计账本的人会看到一次来源不明的 available-1。
4. **降级口径现在是已落库正文的一部分**：以后改 reason 或 note 文案，同一份旧报告重试会「同 id 不同内容」→ 409。**改这段代码等于改数据。**
5. **形状错从「可疑信号」降成「少一条」**：故意写坏一个字段，效果和干脆不上报该字段一样（后者一直允许），所以没有新增逃逸路径；但以后想靠 400 抓采集器的格式 bug 就抓不到了，只剩 `grep downgraded` 日志，而日志会轮转。**这是这次改动真正的盲区。**
6. 旧 schema（2/3）没有账本，降级不可用，仍然 400。
---

## 降级生效的线上证据（`backend/scripts/downgrade_probe.py`）

单元测试证明不了「线上那一份真的会接受」——中间还隔着 HTTP 契约、限流、字段集闸门、防重放。
设备 ADB 不稳，不能每次改动都指望人手点一次，所以写了个探针直接模拟设备上报。

### 结果

```
种子：223 行真实报告，把 environment.fileIntegrity 改成旧格式
POST /api/v1/reports → HTTP 201 {"reportId":"78196172-…"}
落库状态：UNAVAILABLE|INVALID_VALUE
结论：降级生效 —— 报告被接受，目标字段按未读归档
```

### 探针自己踩了四个坑（都不是被测逻辑的问题，但都值一记）

1. **服务端 `decodeStrict` 拒收 `id`**：库里的正文带 `id`（落库时写的），上报契约不接受它，
   多一个未知字段就 400。而且**错误详情只进日志不进响应**（响应只有 `{"error":"invalid_report"}`），
   所以不能靠响应试错——必须按 `Report` 的 json tag 白名单过滤。
2. **种子里的一次性挑战值已被用过**：重投被判 `attestation_challenge_invalid`（防重放正常工作）。
   探针于是先剔掉 `attestationChain` / `attestationChallenge` 两个参数。
3. **服务端自己分配 reportId**：客户端那行 id 根本不在契约里，所以查库要用**响应里的 `reportId`**，
   拿本地 uuid 去查永远查不到。
4. **创建成功是 201 不是 200**：第一版断言写死 200，明明降级生效却判成失败。

第 4 条尤其值得记：**探针的红不一定是被测逻辑的红**，也可能是探针自己的断言写错了。
这与本仓库前面十次「守卫空转」是镜像问题——那边是绿得没意义，这边是红得没意义。

### 清理

探针会在库里留下测试报告。本轮跑完手工清了 5 份（按 `INVALID_VALUE` 标记与时间窗），
库回到 16 份、最新 `2026-12-09 18:16:47`（真机上传的那一份）。
生产库不该有测试残留——这一点写在探针输出的最后一行（给出 delete 语句）。
### 反例断言（同日补齐）

只证明「旧格式能被接受」是不够的——那样一个把 `status` 写成 `BOGUS` 的报告也会被当成
「值不合法」降级，于是任何垃圾都能进库。探针现在跑**两个方向**：

```
=== 正向：旧格式 fileIntegrity ===
HTTP 201  → 落库 UNAVAILABLE|INVALID_VALUE     降级生效
=== 反例：status 写成不认识的值 ===
HTTP 400  {"error":"invalid_report"}           符合预期——结构性错误仍然整份拒收
退出码 0
```

这条反例钉的是降级口径的另一半：**值不合法 ≠ 结构不合法**。
没有它，探针只能证明「能接受」，证明不了「该拒的还拒」。
---

## BL27：报告自报的 coverage 账本与实存参数行数不一致（2026-12-10 深挖发现）

### 证据（线上库，报告 `809e959b`）

```
ledger 合计          291
实存参数行           225
ledger available     269
实存 AVAILABLE 行    207
```

**账本比实际多了 62 行、其中 62 行「已获取」根本没有对应行。**

按组拆开，差异集中在采集受限的组：

| 组 | 账本合计 | 实存行数 | 差 |
| --- | --- | --- | --- |
| **sensors** | **42** | **5** | **37** |
| environment | 36 | 29 | 7 |
| runtime | 23 | 18 | 5 |
| cellular | 20 | 15 | 5 |
| app | 11 | 6 | 5 |
| media | 17 | 15 | 2 |
| battery | 17 | 16 | 1 |
| system | 61 | 57 | 4 |
| cpu / display / memory / network | 相等 | 相等 | 0 |

### 为什么这是「误导」而不是小瑕疵

1. 控制台把 `coverage` 当**证据账本**展示（`reports.ts` 的 `CoverageGroup`），
   上面那行「269 已获取 / 18 待确认」读起来就是「有 269 个值拿到了」——
   而实际只有 207 行带值。**读者会高估证据量**；
2. 这份账本随报告体一起归档，半年后回看仍然会这么说；
3. 最刺眼的是 `sensors`：账本说 42，实际只存了 5 行。差得越大越像「采集器在替设备吹牛」，
   哪怕它只是计数口径不同。

### 为什么判分没受影响（重要）

判定链的覆盖率**不是读这份账本**，而是 `scoreWeightedAndCoverage` 按轴自己的
`Coverage` 现算（`score.go:510`）。所以这条不影响分数与档位——
**它只影响人看到的那一栏数字**。这一点必须先说清，否则会把「展示问题」误报成「判分被污染」。

### 三种可能的原因（尚未定论，不猜死）

1. **计数口径不同**：客户端按「字段集里这一组有多少个字段」计数，按「这一组实际发出了几行」发送。
   `sensors` 42 vs 5 最像这种——传感器组字段多、实际能读到的少；
2. **客户端把「尝试读」算成 available**：读失败但没有行落库的墓碑没发；
3. **服务端在落库时丢了行**（例如重复键合并、超长截断），但账本原样保留。

**要判定是哪种，得看 App 采集侧的计数代码**——本轮没做（不在写作用域，且需要真机验证）。

### 该修哪一侧（两个方向，代价差别很大）

- **展示侧（便宜）**：控制台在账本与实存行数不一致时同时显示两个数
  （例如「已获取 207（自报 269）」），并注明差异；
- **采集侧（贵）**：让客户端只按「实际写进 parameters 的行」计数——
  但那要改 App、发版、真机复验。

### 结论更正（同轮内）：**这不是缺陷，是我看错了**

写上面那段之后我去读了控制台代码，`main.tsx` 的 `SnapshotCoverage` **早就把两笔数分开展示**：

```
手机快照 291 项 · 归档明细 225 项 · 仅本机 66 项
```

表格每行也是 `归档 X / 自报 Y` 两列。也就是说：

- 「手机快照」= 设备采集到的字段总数（含**只存本机、不上传**的私有字段）；
- 「归档明细」= 真正发上来的行；
- 「仅本机」= 两者的差，**界面明确写着**。

采集侧的设计本来就是「采集面 > 上传面」：有些字段只在本机可见（隐私或体积原因不上传）。
所以 291 vs 225 **是设计如此**，不是账本吹牛。

**判分侧**同样不读这份账本（`scoreWeightedAndCoverage` 按轴现算），这一点上一段说得对。

**教训（写在这里，因为它比这条“缺陷”值钱）**：
我拿到「291 ≠ 225」第一反应是「数据在骗人」，然后在同轮内自己推翻了。
**如果我不去读展示层就往台账里写一条缺陷，下一个人会花时间修一个不存在的东西**——
这与本仓库前面十次「守卫空转」是同一类错误的镜像：那边是绿得没意义，这边是**红得没意义**。

判据：**在把「数字对不上」记成缺陷之前，先找到那个数字被谁显示、按什么口径显示。**
---

## 数据误导专项审计（2026-12-10，三路并行）

三路都是「只读审计 + 修最危险的一条」，每条发现都带文件行号与测试证据。

### 路一：静默截断（上限落在「结论」上时，一处都没做）

扫了 22 个带上限的读点，**14 个已经带 `total` / `truncated` / `cursor` / `hasEarlier` / 「另有 N 条」/ 413**。
所以「凡 limit 必有罪」在这个仓库**不成立**。真正的规律是：

> **上限落在「列表」上时做对了；上限落在「结论」上时一处都没做。**
> 列表少给几条，读者会自己发现；**结论少给一半证据，读者只读到一句「一致」。**

8 条发现全部落在「输出是 verdict / 判据 / 被签名的结论」的端点上。修了最危险的两条：

| 修了 | 危险在哪 |
| --- | --- |
| `asset_drift.go` 的 `LIMIT 200` | **截断方向正对着「稳定的假象」**：`ORDER BY received_at DESC` 砍掉的是**最早**的采集，而「这台机器以前是另一套核集」只可能藏在最早那几份里。产物还进了**被签名的**证据包字节——第三方看到的是签过的「全部一致」 |
| `codec_family_asset.go` 的 `limit 200` | 窗口外那一族看不见 → verdict 退回 `single-family`，即**「干净」**。而代码注释里就写着真实发生过：同资产 13 份 `c2.qti.*` + 7 份 `c2.exynos.*` |

改法都是：上限变常量 + 取 `LIMIT n+1` + 纯函数判定截断 + **`verdictText` 自己改口**
（「只覆盖最近 200 份…『全部一致』只在这个窗口内成立」）——因为会被签名、会被人读的是那句话。

### 路二：错误被吞（最要命的一条：注释写着「必须写进响应」，代码只写了一行日志）

`adversary_survivability.go` 的盲测集读取失败 → `blind = {}`，于是**保留样本被算进计数与平均 S**，
而响应里还在发「盲测集计入行数但不计入平均」。**那句话在有错的那一版里已经是假的。**

实测偏差：同一批两份采集，保留样本 S=1、在用样本 S=0 → 读成功时平均 **0**，读失败时平均 **0.5**。

修法：把「清单内容」与「读到了没有」**绑成同一个值**（`surviveBlindSet{Excluded, Err}`），
只传 map 的旧写法现在**编译不过**；补 `blindSetStatus: excluded|unavailable` 与 `unreadableReports`；
读失败时 note 明说「这一版把保留样本也算进去了、不能与前几轮对比、不能拿它给规则打分」。

### 路三：展示口径（同一屏两句话互相打脸）

`consistency.tsx` 的 `driftHeadline()` 用 `captures.length` 数采集次数，而后端 verdictText 用的是
**comparable**（读不到核集的那几次不算）。两个数**并排印在同一屏上**。新测试实证：同一 payload，
前端 **4 次**、后端 **3 次**。

改法：数后端随每份采集已经算好并落在 wire 上的 `fingerprint`，差额点名写出来
（「另有 K 次采集读不到核集，不计入」）；全都读得到时一个字不加。

### 三路都推翻了任务书的一部分假设（记下来，免得下次重报）

- 不是「凡 limit 必有罪」，而是「上限落在结论上才危险」（见上）；
- `x, _ := probe.verdict()` 第二个返回值是 **basis 字符串**不是 error；
- `parameters, _ = suppressProjectedKernelChannels(...)` 第二个返回值是 `[]kernelProbe`，
  **降级已经写在 parameters 里**（`Status=UNAVAILABLE` + reason + note），上游看得见；
- `main.tsx` 的「手机快照 / 归档明细 / 仅本机」三项**不是缺陷**（BL27 已自我更正）。

### 未修、等排期的（按危险度）

`score_snapshot.go` 的 `{"all":true}` **LIMIT 1000 且 `received_at ASC`——丢的是最新的报告**，
会把「全量复算」变成「复算了一批旧数据然后宣布新口径没问题」（台账 N 类：验证方法自身在骗人）；
`rom_review` 的 drift/previous 读失败、`cluster_store` 的 staleness 读失败、
`accuracy` 的 active 计数读失败、`builds` 的发布状态读失败，都还是「读失败 = 正常没有」的形状。
`adversary_snapshots` 没有状态列，历史里那一刻的平均 S 仍带偏差，趋势图上看不出来。
---

## 收敛：把剩下五处「读失败 = 正常没有」改成「未知」（2026-12-10）

上一轮审计列出、本轮修完的五处：

| 位置 | 之前 | 现在 |
| --- | --- | --- |
| `score_snapshot.go` `{"all":true}` | LIMIT 1000 静默截断，且排序 `received_at ASC` **丢的是最新的报告** | 新增 `truncated` / `scanLimit`，注释写明「上限必须自己会说话：撞上时要说清丢的是哪一端」 |
| `rom_review_http.go` | drift / previous 读失败 → 字段直接缺失（与「真的没有」同形） | 补「不可用」状态 + caveat，仿 `evidence_package.go` 已有的写法 |
| `cluster_store.go` 陈旧检查 | 失败 → `staleReports=0` + 空 hint，与「真的不旧」同形 | 回执补「检查失败，这个数字未知」 |
| `accuracy.go` 活跃计数 | 失败 → `active=0`，note 却说「库里没有活跃报告」 | `Active` 改 `*int`，失败发 null 并改口；理由与 `Accuracy` 用 `*float64` 完全一样 |
| `builds.go` 发布/心跳 | 读失败显示成「没有已发布版本」/「worker 离线」 | 三态化：`reported` / `absent` / `unknown`；unknown 时 `workerOnline` 发 null |

**共同形状**：这些错误的危险不在于「数字少了一个」，而在于**失败被显示成一种具体结论**。
「没有已发布版本」会让运维去重新发布；「库里没有活跃报告」会让人去采集；
而真相可能只是「我们没读到」。

### 前端同步：不再硬编码后端已经会说的事

`adversary.tsx` 里两句硬编码（「已剔除盲测集」）现在由 `blindSetStatus` 驱动，
文案集中在新的 `adversary-blind-set.mjs`；`unavailable` 时显示「盲测集未读到：这里的平均 S 包含保留样本，
不可与前几轮对比」，盲测集计数显示「—」而不是 0（0 与「真没有保留样本」同形）。
导出 Markdown 走同一函数——**同一屏不能一边改口一边照旧**。

### 本轮的流程教训

后端那一路的最终回复是**半截思考文本**（它探到作用域外的 `v1_acceptance.py` 就断了），
所以我**没有采信它的汇报**，而是自己跑了 `go build` / `go vet` / `go test` / 重放 /
逐条 grep 它声称改过的地方。结果：改动确实落地、编译干净、测试全绿、重放逐字节相同。

**agent 的报告不是证据，树的状态才是。** 这与本仓库前面几次教训同源
（「它通过了」≠「它检查了」；这次是「它说了」≠「它做了」）。
---

## 收敛：控制台七处「三态同形」一次收完（2026-12-10）

判据统一成三种状态，没有第四态：

| 状态 | 判据 | 输出 |
| --- | --- | --- |
| 有值（含空数组 / 空串） | 后端算过 | **原话，一个字不改** |
| `null` 或枚举 `unknown` | 后端**明确**说算不出来 | 「后端明确说这次算不出来」 |
| 字段缺失 | 本该有却没有 | 「这一版接口没有给这个字段」 |

「本该有」的证据只有一条，逐处写进注释：**Go 结构体没有 `omitempty` ＋ 前端类型是必填**。
这样才能把「旧后端不发」与「读失败」分开——否则会凭空吓人。

收的七处：`blockedButScored`、`scoringRelevant`、`totals`、可用率、`drift` 的 `default` 分支、
`trend` 未知方向、`disguisedReports` 缺字段。顺手收掉 3 处同形状（通道差异表 / 通道覆盖表 / 抽样文案）。

文案集中在新的 `unknown-states.mjs`，页面只做委托；DOM 上留 `data-*-state` 区分 `explicit` 与 `absent`。
**另有 5 处经证据判定为不需要改**（空数组是结论不是缺失、`families:null ≡ 空库` 等），逐条写进注释。

验证：web **262 pass**、`tsc` 干净、`vite build` 成功；Go 全绿、重放逐字节相同。
「会失败」的证据：把判定在临时副本里改回旧行为，**16 条断言立刻红**。

---

## 新缺陷候选（2026-12-10 缺陷狩猎，未修，等决策）

### H1 · `VIRTIO_DRIVER_LOADED` 在当前语料上永不触发，且 RESTRICTED 不留痕 —— **已修·有守卫**

`system.virtualModules` 在 75 份语料里 **64/64 都是 RESTRICTED**、`AVAILABLE` 为 0；
而该通道只在 `AVAILABLE` 时参与，`firmwareReadDeniedDeductions` 里也**没有它**。
于是「问了、被拒」在判定文档里一个字都没有——**沉默被读成干净**。

还挂在 `scoreDirectChannels` 上，比对视图会说它是判定输入，实际 0 次参与。

**边界**：这不是死代码（哪天有 ROM 允许列 `/sys/module` 它就活），是「当前语料空转」。

### H2 · `CPU_CORE_COUNT_MISMATCH` 的原因码文案与代码方向相反 —— **已修·有守卫**

`score_reasons.go` 写「…或 coresConfigured **大于** cores」，而代码是 `cores > configured` 才报；
文案里那半句「cpuParts 核数之和」对应的判据 **BL16 就已否掉、代码已删**。

这不是纯注释：原因码文案就是运维在缺口列表里读到的那句话，也是跨语言标签守卫的对账基准。
台账 BL15 写的是「可用核数 > 配置核数」——与代码一致、与 `score_reasons.go` **相反**，两份文档自己打架。

### H3 · 同一颗芯片被扣两次：`FOREIGN_PROFILE`(30) + `SOC_FREQ_TABLE_MISMATCH`(12) —— **已修·有守卫**

75 份语料里 **16 份同时带这两条**，两条 detail 都指向 gs101（一条说实测画像等于 gs101，
另一条说内核频率表是 gs101 的阶梯）。而 R2 的口径是「同一根因只算一次」。

数值影响示例：声明轴 30+15+12=57 → 43，总分 77/D；去掉重复的 12 是 82/D。band 不变（cap 已压 D），
但 `value` 是排序键，台账上同一事实两行账。

**修法必须条件化**：只有 SOC_FREQ 的 owner 与 FOREIGN_PROFILE 已指认的芯片**相同**时才降权；
owner 是第三颗芯片时两条都留——那是两个不同的谎言。
**反方证据照实说**：设计文档把四条扣分并列累加，但从没为「FOREIGN_PROFILE 与 SOC_FREQ」
写过「两条不同事实」的论证——是**从没被审过**，不是已裁决。

### H4 · 同一个键的同一个缺口出现两次（6/75） —— **已修·有守卫**

`environment.overlayDeviceCodename` 的 `UNAVAILABLE` 缺口在同一份报告里出现两次
（axis/reason/keys 完全相同），因为 overlay 出口与 `unreadableChannelGaps(hardware)` 各发一条。
其中 `865f1255` 是 **A/100** 的干净机。

这与 `score.go` 的注释「a key that two channels failed to read is one gap」相反：
去重只在单条 gap 内部做，跨 gap 不做。
### H2 / H4 修复记录（2026-12-10）

**H2**：`score_reasons.go` 与 `score-view-labels.ts` 两处文案改成与代码一致
（「可用核数 cpu.cores 大于内核配置核数 cpu.coresConfigured（能用的核不可能是硬件里没有的）」），
删掉已随 BL16 一起消失的「cpuParts 核数之和」。
守卫 `TestCoreCountReasonWordingMatchesTheCodeDirection`：**只在那条常量/标签上方紧邻的注释块里**断言
（整文件禁「核集」会误伤——`cpu.cpuParts` 本来就叫核集），定位不到常量时 Fatal 而不是跳过。

**H4**：`dedupeScoreUndetermined` 按 `(axis, reason, 排序后 keys)` 去重，保留第一条，
在 `orderScoreUndetermined` 之后调用。**只合并三元组全同的**——不同 reason、不同键集不合并。

重放逐份核对（75 份）：**判定变化 0 份**（value/band/coverage/deductions 全同），
缺口 381 → 375，6 份各少一条重复（`004b1248` / `18fcffaf` / `78ba4b3d` / `865f1255` / `8f6be03f` / `9af00095`），
**没有任何一份新增缺口**。那份 100/A 的干净机 `865f1255` 现在 3 条缺口、无重复。

**残留风险（agent 主动报告，记下来）**：
① 近重复（三键缺口 + 单键缺口共用一键）**不合并**——按本轮口径是对的，但读者可能仍觉得说两遍；
② `scoreUndetermined` 现在只有三个字段，将来若加 detail，两条通道的 detail 可能不同而第一条静默胜出，
那时要回来重审去重函数；
③ 语料守卫在快照缺席时 Skip（不是假绿，但 CI 弱）。
### H1 / H3 修复记录（2026-12-11）

**H1**：`system.virtualModules` 行存在但非 AVAILABLE 时，判定文档发一条**命名缺口**
（`Reason` 用该字段自己的状态：RESTRICTED / UNAVAILABLE / ERROR），**只记缺口、绝不扣分**；
行不存在 → 沉默；AVAILABLE 空串 → `UNPARSEABLE_VALUE`（设备答了、我们读不懂，不是 `none`）。

**「没采集 ≠ 被拒绝」的三条活证据**：① 先判存在再判状态；② 字段集 25 的 11 份完全无该行，
重放 **+0 缺口、逐字节不变**；③ 三种非 AVAILABLE 状态各自保留原名，不合并成一句「读不到」。

重放隔离 A/B（同树开关钩子）：**判定 0 变化**（value/band/coverage/deductions/caps 全同），
缺口 **375 → 439（+64）**，正好 64 份 RESTRICTED 各 +1，11 份 absent +0。
含 4 份 **A/100** 的机器（`5a03dfbc` / `46723cef` / `865f1255` / `96be9e85`）分数仍是 A/100，
**但它们不再把一条没答上的通道说成干净**。

**H3**：先让 `FOREIGN_PROFILE` **说出它指认的是哪颗芯片**（`foreignProfileChip`：按 id 排序扫 `socProfiles`，
两个候选就返回空——不替报告挑一颗），再让 `declarationFreqAbsorbed` 作**唯一**合并判据，三个条件缺一不可：
频率表确实产出了矛盾判定、`socFreqLadderOwner` 认得出、且 `==` FOREIGN_PROFILE 指认的那颗。
成立时 12 分并进 30 分那条扣分的 `detail/keys`，**SOC_FREQ 那一行不再出现**。

A/B（75 份，前=切回旧行为重跑）：**16 份各少一条 12 分**（声明轴 −12，总分 +5 = 12×40%），
**band 变化 0**——这 16 份都带 `DECISIVE_FOREIGN_PROFILE`（R5 已压 D），且即便不看 cap，
77→82 / 73→78 / 67→72 也都在 [70,85) 的 B 档内。其余 59 份判定 0 变化（其中 27 份只改了 detail 文案：现在点名 gs101）。

**反证（都做过，贴了红）**：把 `foreignProfileChip` 强制返回空 → 2 条红；把 `declarationFreqAbsorbed`
直接返回空 → 2 条红，且报出「16 份仍然把同一颗芯片扣了两次」并列出 id；把它改成一刀切 → 2 条红
（第三颗芯片 / owner 认不出时必须保留 12 分）。

**残留风险**：① 30 分从 overlay 出口发是写作用域内的折中（只有它同时拿到 parameters + hardware），
长期应把 parameters 传给 `declarationHardwareOutlet`；② 频率表判据会重算一次 `hardwareFactsLabel`，
生产入口同源、测试输入才可能分叉；③ `foreignProfileChip` 只认识三条 foreign 通道，将来新增要同步教它
（不教只会**不合并**，不会误合并）；④ `docs/DEVICE-FINGERPRINT-MATRIX.md` 还引用旧 detail 文案。
---

## 第二轮缺陷狩猎（2026-12-11，找到三条高置信缺陷，未修）

**先做了一件基线卫生**：`backend/var/replay-refresh.json` 原来是 H1/H3/H4 之前的旧基线
（与当前树有 69/75 缺口差异、16 份核心字段差异）。本轮**已用当前树重生成**，
它就是现在唯一可信的基线——以后每轮的「逐字节相同」都以它为准。

### H5 · 真伪轴第 1 对「机型/代号 ↔ 核集」75/75 永远判不出 —— **已修·有守卫**

`authenticity.go` 把 `system.model` / `system.device` 送进 `coresPair`，
而 `readAuthenticityDeclaration` 只查 `socProfiles`（`gs101` / `sm8450` 这类 **SoC id**）
与 `socAliases`（`Tensor` / `Snapdragon 8 Gen 2` 这类**营销名**）。
手机型号与代号（`Pixel 6` / `oriole`、`NE2213` / `lemonadep`）不在其中，于是 `declared.known` 恒为 false。

**证据**：75 份里该 pair 状态 **unknown 75/75**，agree/conflict 0；而三个输入键
（`system.model` / `system.device` / `cpu.cpuParts`）**AVAILABLE 75/75**——不是没读到。

**现有测试把空转遮住了**：`authenticity_test.go` 用 `system.model="Tensor"`（现实中不存在的型号）
造出 agree/conflict，让这条 pair 看起来在工作。

### H6 · 控制台把 `field_set_no_environment` 当成闸门，A/100 的机器会同时显示「没有结论」 —— **已修·有守卫**

后端对任何 fs<26 都追加这个原因码，但 `scoreWithholdsVerdict` **并不因它收分**。
前端 `score-view-sections.ts` 的 `gateBlocked` 把它算作闸门，于是：

- 11 份 fs=25 报告里 **9 份已给分**，其中 `6954b0c9` 是 **A/100**——
  面板会同时显示「A / 100」和「这份报告没有结论，原因如下」；
- 另两份真正的停分原因是 `declaration_blind_and_undecisive`，但界面说
  「**不是读到的数据不够，而是缺少判定需要的那条通道**」——**正好说反**。

### H7 · `MODEL_CODENAME_MISMATCH` 标签说「不扣分 / 表未全覆盖」，实际 20/20 同时扣 10 分 —— **已修·有守卫**

`score-view-labels.ts` 的文案写「表未全覆盖、不扣分」，但同一对
（`model=NE2213` / `device=lemonadep`）在 20/75 份里**同时**产出 10 分 `MODEL_CODENAME_CONFLICT`，
且 detail 明说 `lemonadep` 属于已登记的 `le2123`——表并不缺。

同一份报告、同一对键：一条扣 10 分说「属于两台不同机型」，另一条缺口说「没进入判断」。
`model_codenames_test.go` 把这两条同时断言成了契约。

### 另两条同族（记账）

- `SOC_UNREGISTERED`（24/75）说「没有可对照的基准」，同报告 `FOREIGN_PROFILE` 却精确匹配 gs101 画像；
- `HARDWARE_CHANNEL_CONFLICT` 的 `Keys` 用 `scoreAvailableKeys(hardware)`（**所有** AVAILABLE 证据行），
  而不是 `conflictBasis` 命中的通道——归因过宽，17/75 与 `MODEL_CODENAME_CONFLICT` 共享 `system.device`。

### 一条观察项

`system.bootQemu` 64 行全是 UNAVAILABLE（11 份 fs=25 无该行），于是 35 分 QEMU 通道与两个缺口分支
在 75 份里 **0 次命中**。与 H1 同形，但「UNAVAILABLE 在真机上是预期状态」，
要不要像 H1 一样留命名缺口需要产品裁决——**先记账不动**。

### 新增守卫

`TestForeignProfileChipCoversEveryForeignProfileChannel`：AST 两头算——
生产侧扫所有 `foreign_profile:<key>` 字面量，识别侧扫 `foreignProfileChip` 的 switch/map/case，
断言前者 ⊆ 后者。**反证过两次**：删一个 case → 红并点名 `cpu.cpuCapacity`；
临时加一条 `foreign_profile:gpu.family` → 红并点名它。
*（这条守的是 H3 的残留风险：新增第四种 foreign 通道时若不教它认 owner，会静默不合并。）*
### H6 / H7 修复记录（2026-12-11）

**H6**：前端新增 `verdictWithholdingReasonCodes`，**只含后端 `scoreWithholdsVerdict` 真正会收分的四条**
（`field_set_too_old` / `coverage_below_floor` / `weights_all_zero` / `declaration_blind_and_undecisive`）。
`gateBlocked` 不再包含 `field_set_no_environment`；原因拆成 `verdictReasons`（只在未给分时进「为什么没有结论」）
与 `advisoryReasons`（环境缺口等说明）。已给分时 `ScoreUndecided` 整块不渲染，改渲 `ScoreEnvironmentNote`；
未给分时附注明确写「它们不是本次停分的原因」。

**H7**：标签改成「型号与设备代号对不上：这是两个字段互相打架，不是表里没有这个型号。
若该代号属于另一台已登记机型，会另记一条扣分」；同屏存在 `MODEL_CODENAME_CONFLICT` 时，
缺口文案追加「同屏的扣分项可能已就此扣分——两者是同一对字段的两个面向」。

**反证（都贴了红）**：把 `gateBlocked` 改回含 `field_set_no_environment` → 3 条红，
其中一条实测渲染出 `scored=true` 却含「没有结论」；把 `note` 改回用 `gateBlocked` → 红，
文案变成「不是读到的数据不够，而是缺通道」；H7 标签改回旧文案 → 2 条红（「表未全覆盖」仍在）。

web **269 pass**（新增 7 条）、`tsc` 干净、`vite build` 成功；Go 全绿；重放与基线
`9C573ADD…40242DC` **逐字节相同**（本轮只改前端）。

**两处后端注释仍在说反话**（agent 指出，我确认，留待单独清理）：
`score.go` 仍把 `field_set_no_environment` 称作「环境闸门」并说五个码是「为什么没有结论」的完整枚举；
`score_reasons.go` 第 20 行仍写 `MODEL_CODENAME_MISMATCH`「只报缺口、不扣分 / 表覆盖不全」——
**前端旧标签就是从这句抄来的**，留着会继续误导下一个实现者。

**一个可选的后端契约硬化**：现在「哪四条会收分」是前端硬编码清单，后端新增收分条件时前端不会知道。
彻底消除的办法是后端在 `undecidedReasons` 里带 `blocksVerdict` 标志，或返回顶层 `verdictWithheld`。
### 第 4 轮：清反向注释 + H5 哨兵（2026-12-11）

**三处注释改成正话**（纯注释，零逻辑改动）：
① `score.go` 明确写出「五个码里只有四条会收分，`field_set_no_environment` 只是环境说明」，
并写明「这里以前把它叫字段集闸门，于是读者会以为 fs=25 的报告一律没有结论——实际常常照样拿得到分数」；
② `score_reasons.go` 的 `MODEL_CODENAME_MISMATCH` 改成「缺口 0 分 ≠ 这一对键不扣分，
同一对两侧都登记过时会另出 10 分 `MODEL_CODENAME_CONFLICT`」；
③ 测试探针里重复那句话的注释一并改。**前端旧标签就是从②那句抄来的。**

**H5 哨兵**：`TestH5AuthenticityModelCoresPairJudgesNothingInTheRealCorpus` 读 75 份真实报告，
断言第 1 对 `agree+conflict > 0`。每次运行**都会打印分布**：

```
第 1 对分布：agree=0 conflict=0 unknown=75
归档 AVAILABLE：system.model=75 system.device=75 cpu.cpuParts=75
75 份全部落在「不是登记表里的 SoC 名」分支
```

**默认 Skip**（`SIGMARK_H5_SENTINEL=1` 才真跑，`scripts/h5_sentinel.ps1` 一条命令）——
理由：常驻一条红会让「红」失去信息量，真正的回归红会淹在噪声里；但分布仍然每次都打出来，
谁跑 `-v` 都能看见 75/75。

**H5 修法判断（agent 量过语料后给的）**：**建映射，别删 pair**，而且要建「型号 + 代号」两张、
值必须是**集合**：`NE2213`（一加 10 Pro）= SM8450、`lemonadep`（一加 9 Pro）= SM8350，
那 20 份的核集 18 份是 SM8450/SM8475、2 份是 Tensor G1——只建型号侧抓不到代号侧的谎。
覆盖 9 条映射即可让 34/75 份真的判出东西（约 12 agree + 20 conflict），且这些映射**本来就写在我们自己的注释里**。

**唯一的雷**：别把型号/代号塞进 `socAliases` 图省事——`declaredSoc` 还查 `system.board` 与
`cpu.hardware`，那份快照里 `cpu.hardware` 有 12 份就是代号；一旦混进共享表，
`socModel` 为空的报告会从「未登记 SoC」变成真硬件比对，band/value/75 份重放/5 份金标全跟着动。
**映射必须是这一对私有的解析器。**
### H5 修复记录（2026-12-11）

**做法**：给这一对建**私有**映射表 `modelCoresExpectations`（12 个键 / 9 条登记），
`model` 与 `device` 各自 → **允许的 SoC 集合**；`authenticity.go` 的第 1 对改走 `modelCoresPair()`。
`socAliases` **一个字没动**（那条雷没踩）。

**解析规则**：两侧都登记 → 交集为空即 conflict（「自称的机型和自称的代号指向两颗不同的硅」），
交集非空则核集必须精确等于其中一颗；只有一侧登记就与那一侧比；两侧都没登记 → unknown，
话术从「不是登记表里的 SoC 名」改成「**型号/代号不在映射表里（登记缺口，不是矛盾）**」。

**效果**：该 pair 从 **75/75 unknown** 变成 **agree=14 / conflict=20 / unknown=41**——
34 份真的判出东西，20 个 conflict 全是 `NE2213/lemonadep`（自称一加 10 Pro，却报一加 9 Pro 的代号）。
**判定 0 变化**：重放与基线 `9C573ADD…40242DC` **逐字节相同**，另做全量指纹（把 authenticity 置空后
比 value/band/decisive/coverage/三轴/caps/deductions/undetermined）两次相同。

**golden 改了 5 份 7 行，全在 authenticity 内**：`score-mi8` 的 state 从 unknown 变 agree（核集与 sdm845 精确一致）、
note 从「4 对一致/4 对无法判定」变「5 对一致/3 对无法判定」；另 4 份只改 detail 话术（型号不在表里）。

**哨兵转绿**：`SIGMARK_H5_SENTINEL=1 go test -run TestH5` → PASS，日志 `agree=14 conflict=20 unknown=41`，
「走『不是登记表里的 SoC 名』分支 **0 份**」。哨兵文件本身没改——它本来就是为这一刻写的。

**七条反证全红过**（都还原了）：把 NE2213 配上 lemonadep 的 SoC → 红（「指向两颗不同的硅」）；
表项指向未登记 SoC → 红；全部降成 public（无 verified）→ 红；加第 13 条键 → 红（超上限）；
删掉 dipper → golden 红；表键换成 socProfiles 的 id → 红（命名空间混用）；
表键换成 socAliases 的营销名 → 红（「declaredSoc 还查 cpu.hardware，会让 band/value 跟着动」）。

**遗留（不在写作用域）**：`rom_review_matching.go` 的 `authenticityTail` 会对 contradictory 追加一句
「先看 checks 里 matches-another-hardware 的那几条」，但这次新结论来自 `authenticity.evidence` 的型号/代号对，
不一定有对应 check。**新变 contradictory 的正好 10 份**（`17f5ae77` `18968144` `19e0003c` `29cc3ca6`
`640099f9` `715ab81d` `af968977` `b493cdd2` `de5bf397` `f99d9b6c`），文案对齐另开一单。
---

## H8 / H9 修复记录（2026-12-11）

**H8 · `SOC_UNREGISTERED` 不再说「没有可对照的基准」**

给 `scoreUndetermined` 加**可选**字段 `Detail`（`json:"detail,omitempty"`）；`socUnregisteredDetail()`
只在 `foreignProfileChip` 能**唯一指认**一颗登记芯片时才返回新文案，否则返回空串（老报告字节不变）。

实际文案（语料 `02397786`）：
`system.socModel=GS201 不在登记表里；但实测画像匹配 gs101（Tensor G1）（见 FOREIGN_PROFILE），所以不是「无基准」，而是「声明名与实测画像不一致」`

**24/75 份带 `SOC_UNREGISTERED` 的报告全部同时有 `FOREIGN_PROFILE`，现在 24/24 都改口并点名 gs101。**
`Reason` 与 `Keys` 完全没动。

**H9 · `HARDWARE_CHANNEL_CONFLICT` 的 `Keys` 只列真正参与矛盾的字段**

新增 `hardwareConflictKeys(hardware, conflictBasis)`，按 basis 映射到具体字段（`ram_dispersion` → 三条内存读数、
`gpu_family` → `runtime.glesRenderer`、`cpu_capacity_mismatch` → `cpu.cpuCapacity`…），
不再用 `scoreAvailableKeys(hardware)` 把**所有** AVAILABLE 行都列上。

**效果**：18 份受影响，`Keys` 合计 **159 → 69**（单份 7–10 个降到 3–5 个），
**与 `MODEL_CODENAME_CONFLICT` 共享 `system.device` 的份数 17 → 0**。30 分、压档、band、value 全未改。

**闭环补上了前端**：`ScoreUndetermined` 加可选 `detail`，视图保留它，缺口渲染 `detail.trim() ? detail : reasonText`。
**老报告没有这个字段时渲染逐字节不变**（拿改前真实 markup 做基线钉住），空串/纯空白同样回落。

**验证**：`detail` 与 `Keys` 的重放差异分三类列清——判定 **0/75**、`Keys` **18/75**、文案 **42/75**；
正式重放（只序列化 value/band/coverage/code:points/gap reason+keys）与基线 `9C573ADD…40242DC` **逐字节相同**。
web **274 pass**（新增 5 条）；反证四组全红过（不接线 / 空串当内容 / 删 detail / 不 trim）。

**前端列出的其它「后端会说、前端还说旧话」（未修）**：
`profileLabel.basis` 没上屏——`device_profile.go` 已逐条说明每个硬件标签**是哪条通道分支**定的
（`overlay_codename` / `foreign_profile:cpu.cpuCapacity` / `unregistered_soc:…`），
但 `device-profile.tsx` 只渲染通用解释，于是「overlay 代号对不上」与「CPU 容量与另一台机型一致」在屏幕上同一句话。
---

## 第 7 轮：basis 上屏 + 两条入口级分歧（H10 / H11，未修）

### 已完成：`profileLabel.basis` 接上控制台

`device-profile.tsx` 的 `Label` 加 `basis?: string|string[]`（后端实际是数组），
标签卡片在 basis 非空时多渲染一行「依据：」，把前缀族翻成人话
（`foreign_profile:` → 实测画像 / `overlay_codename` → overlay 代号 / `unregistered_soc:` → 未登记 SoC /
`profile_unset:` → 画像缺字段 / `foreign_policy:` → 策略指纹），**认不出的原样显示**（不臆造解释）。

**basis 缺失时渲染逐字节不变**——基线是从改前真实 SSR markup 抄下来的（1121 字节，SHA-256 `837BD41A…F6E2F6`），
不是手写。改 `basis.length>0` 为 `>=0` 会让这条基线红（多出一个空 `<p>`），证明守卫钉的是旧行为。

分布（75 份快照）：**750 个标签，75 个带 basis（全是 `hardware_declaration_conflict`），432 条 basis，19 种取值**。
web **277 pass**。

### H10 · rom-review 的 FOREIGN_PROFILE 结论取决于「声明名在不在登记表里」 —— **已修·有守卫**

**同一份报告** `0dc9ce70`（声明 `SM8650` + `boardPlatform=pineapple`，实测是 gs101 的画像）：

| 入口 | 结论 |
| --- | --- |
| `scoreReportDocument` | D / 82，cap `DECISIVE_FOREIGN_PROFILE`，detail 点名 gs101 |
| `rom_review` | **`plausible`**，四条 machine-constant 全 `same-as-baseline` |

**控制实验**：硬件一字未动，只把声明名改成已登记的 `mt6985` → rom-review 从 `plausible` 翻成 `suspicious`。

这正是打分入口注释里写明不许发生的攻击（`hardwareFactsCheckForeignCoreSet` 的注释）：
「没有这条，对手只要声明一颗没登记过的 SoC，就可以……」——**score 侧修了，rom-review 侧原样复发。**
根因：`rom_review_matching.go:216` 只查 `known && !fits`，而 `rom_review_matching.go:326` 对未登记名字返回 `known=false`，
于是 `baselineHoldsValue`（`matchesOtherHardware` 之前）先赢。

**规模**：43 份带 `DECISIVE_FOREIGN_PROFILE`，其中 **16 份 rom-review 不判 suspicious**。

### H11 · rom-review 读原始参数，绕过内核投影降级 —— **已修·有守卫**

`18968144`（`environment.kernelProvenance` 五条探针全部 `fd_stat_disagree`）：

- 打分入口：D / 78，cap `DECISIVE_KERNEL_PROJECTION`，四个字段记 `UNAVAILABLE` 缺口；
- rom-review：同一个响应里 `target.coreSet=0xd46…`、三条 check 全 `same-as-baseline`、`verdict=plausible`，
  而旁边就挂着 `target.authenticity.state=contradictory`——**一句话里自相矛盾**。

根因：`reviewFactsOf`（`rom_review_matching.go:64`）用 `availableParameter` 读原始参数行，
而打分入口先走 `suppressProjectedKernelChannels` 把它们降级；且 `romReviewChannels` 里没有
`environment.kernelProvenance`，决定性的 cap 在 rom-review 的 verdict 里完全不可见。
**规模 12/75（lemonadep 批），36 个字段行**。同根因的次生表现：`counterfactual` 说「这条字段没有判据在用它」、
`blindspotScan` 把 `cpu.cpuParts` 列进 silent。

### 这两条的共同教训

**「修好了一处」不等于「修好了」。** H1–H9 修的都是**打分入口**；rom-review 是同一事实的**第二份实现**，
它的判据、读数方式都是独立写的一份。这类分歧不会报错，只会让同一个系统对同一份报告说两套话。
### H10 / H11 修复记录（2026-12-11）

**H10**：判据链从「①声明矛盾 → ②基线一致 → ③命中别机 → ④与基线不同」改成
「①声明矛盾 → **②正面定名** → ③基线一致 → ④命中别机真值 → ⑤与基线不同」。
② 新增 `foreignHardwareOwner`，判据与打分链**同源**（`cpu.cpuParts` → `foreignCores`，
`cpu.cpuCapacity`/`memory.cmaTotal` → `foreignProfileOwner`），先过 `fitsDeclaredHardware` 闸
（声明芯片自己长得出的值不许说是抄来的，保住「共用核集是正常硬件重叠」那条）。
**GPU 刻意不加 foreign 支**：除 gs101 外每家登记的 gpus 都是 `adreno`，一个串能命中五六颗芯片，
正面定名会变成掷硬币——与打分链 GPU 通道无 foreign 支一致。

**H11**：① `reviewFactsOf` 第一行先过 `suppressProjectedKernelChannels`（与打分入口、profileSignals 同一处扣除）；
② `romReviewChannels` 新增 `environment.kernelProvenance`（新 kind `kernel-evidence`，探针对不上 → 新状态
`kernel-projection`/high）；③ `reviewFacts` 带 `Caps`，`weighReviewVerdict` 加一档：**有压档 → suspicious**，
`capSentence` 把压档代码写进 `verdictText`。
顺带两处：内核身份串**不许 160 字截断**（截半会把投影命中降级成 unparseable，展示规则改判定了）；
`authenticityTail` 那句「先看 matches-another-hardware 的 checks」改对（型号/代号矛盾只活在 authenticity.evidence）。

**翻转统计（75 份，目标=该份、基线=其余 74 份）**：plausible 42→19，suspicious 33→56，
**plausible→suspicious 23 份，反向 0 份，全是 band D（无 A/B 误伤）**。
按 cap：`DECISIVE_FOREIGN_PROFILE` **16**（与 H10 记录的 16 完全吻合）、`DECISIVE_KERNEL_PROJECTION` **7**
（H11 的 12 份里另 5 份本来就因 GPU 矛盾判了 suspicious）；**去重 = 23**（没有一份同时带两个 cap）。

**5 条新测试，每条都先证会失败**，其中两条是**反面**：表外新机型（exos9999，整套值不在登记表）必须
**保持 plausible**——未登记 ≠ 可疑；3 份内核身份诚实的报告保持 plausible，无假阳性。

**打分入口 0 变化**：重放 `9C573ADD…40242DC` 逐字节相同（只加读、没加算）。
**既有断言改了一条并说明理由**：`TestReviewDetectsValueFromAnotherHardware` 原来断言 advice 含 `Pixel 6`，
旧写法绑死了「抄基线的机型名」这个实现；新判据由登记表正面定名，值命中的是 `gs101（Tensor G1）`——
机型可改、登记画像不能，所以改成「Pixel 6 或 gs101 任一」。
---

## H12 · 探针侧的两张假脸（假 silent / 假「没判据」）—— **已修·有守卫**（2026-12-11）

**同一类债的第三次**：H10/H11 修了 rom-review 的「第二份实现」，这一轮查探针侧，果然还有两处。

| 入口 | 之前的假话 | 现在 |
| --- | --- | --- |
| `blindspotScanOf` | 直接遍历**原始**参数试算，而降级发生在 `scoreReportDocument` 内部 → 被投影的字段**必然沉默**。55 份把 `cpu.cpuParts` 列进 silent，其中 **12 份正是被投影的**，三键合计 **60 行假 silent** | 新增 `downgraded` 栏（`{key, reason}`）：这些行**既不算探过也不算沉默也不算跳过**，Note 明说「判据在用它们，只是这次拿不到可信的值」 |
| `counterfactualOf` | 对同样 12 份的投影字段报「这条字段没有判据在用它」——而判据就在用它，只是值被丢弃 | 新增 `downgraded` 字段（`Applied` 的子集）；Note 拆三态：全丢弃 / 部分丢弃 / 无丢弃。**键集合取自 `suppressProjectedKernelChannels` 的实际输出**，不是再抄一份名单 |
| `surviveOf` | 判据侧干净（已做投影降级、foreign 定名不依赖声明名），但**说明**说假话：`cpu.cpuParts 没读到`（与「设备没回答」逐字相同）；且未登记声明名时印成 `声明  不是它`（两个空格） | 三条内核通道改说「内核伪文件文件身份与声称不一致（fd_stat_disagree），读数按投影降级」；新增 `declaredPhrase()` 分三种情况说清（已登记 / 未登记 / 没有声明） |

**变化统计（75 份）**：被投影 12 份；blindspot 12 份 silent 变短、挪走 60 行（含 `cpu.cpuParts` 的份数 55→43）；
counterfactual 12 份说明变准；survivability **36 份 detail 变了共 103 句**，而 **status / evaluated / agree / conflicts / S 变化全为 0**
（说明变了、判据没变）。

**六条反证全红过**（换回 HEAD 版本再跑）：`cpu.cpuParts 没读到`、`声明  不是它`、
`这条字段没有判据在用它，或两侧都判不出来`、`cpu.cpuParts` 落进 Silent。另有三条**防过修**的绿灯：
`TestProjectedDowngradesMatchSuppression`（键必须与实际降级逐一对上）、
`TestCounterfactualWithoutProjectionKeepsPlainWording`（没投影时不许说丢弃）、
`TestSurviveKernelChannelsKeepHonestWording`（诚实采集不许被说成投影）。

### 这条债的通用写法（该进准入清单）

**同一事实的第二份实现必须问同一个「降级」来源。** 具体到本仓库：
`scoreReportDocument` / `rom_review` / `surviveOf` / `blindspotScanOf` / `counterfactualOf`
五处都要问 `suppressProjectedKernelChannels` 的结果——问一次不够，**每一处独立实现都要问**。
这一类不会报错，只会让同一个系统对不同入口说两套话。

### 未修（写清理由）

1. ~~**`counterfactual_rank.go`** 仍在说半句假话~~ —— **已修**（见 H13）：
   现在可以直接复用 `counterfactualResult.Downgraded` 补一栏——**下一轮做**。
2. ~~**`gpu.family` 的正面定名太粗**~~ —— **已修，但原归因是错的**（见 H14）：
   这是**判据**层面的假阳性、会动 S，得单开一轮配证据；现只在注释与 detail 里标「族名较粗，只作线索」。
---

## H13 / H14 修复记录（2026-12-11）

### H13 · `counterfactual_rank` 把降级的行记成「没影响」—— 已修

`counterfactualRank` 新增 `downgraded: [{key, reason}]`（空时是 `[]` 不是 `null`），分类**复用** `counterfactualResult.Downgraded`，
没有另抄判定。Note 改成三桶算术：`有影响 + 真没影响 + 降级 == 试算行数`，并写明
「这些行不是没影响，是这次拿不到可信的值——判据在用它们，只是内核投影把答案换掉了」。

### H14 · `gpu.family` 的归因是错的（实测推翻了台账原判）

**先量后改**（75 份）：

| 问题 | 实测 |
| --- | --- |
| 因 GPU 通道判 `FOREIGN_PROFILE` 的份数 | **0**（GPU 发的是 basis `gpu_family`，进 `HARDWARE_CHANNEL_CONFLICT` + `DECISIVE_PROFILE_UNMATCHED`，**从不发 `foreign_profile:`**） |
| GPU 判冲突的份数 | 20 |
| 其中只有 GPU 一条能指认芯片 | 19 |

**但这 19 份不是「点不出」，是「明明点得出却一个字都不说」**：它们的渲染器串都是 `Mali-G78`，
登记表里**只对应 gs101**。真正「adreno 一家通吃」的 GPU 冲突在语料里是 **0 份**。
剩下 13 份「点不出芯片」的：6 份只有 `ram_dispersion`（根本没有身份通道开口）、7 份是
`kernel_projection` + 策略指纹（renderer 为空或本来就匹配声明芯片）——**不是 GPU 的锅**。

**改法**：新增唯一判据 `gpuFamilyCoverageOf(renderer)`（用与 GPU 通道**逐字相同**的包含规则扫全表，
返回 `{tokens, owners}`；名单是**算出来的**，不是写死的）。文案分四种：唯一 → 点名；
多颗 → 「指向 N 颗登记芯片（adreno 覆盖 …），无法唯一确定」且**不许出现任何候选名**；
多颗 + 别的通道已定名 → 沿用并注明来源；零颗 → 才可以说「不在登记表里」。
顺带把压档理由里「指向**任何**已登记画像之外」改成「不属于它」——原句在 GPU 上说过头了。

**检出一点没降**：30 分与 `DECISIVE_PROFILE_UNMATCHED` 原样，重放逐字节相同。

### 一处越界，我核准了

文案落点在 `axis_declaration_outlets.go`（23 行，全是字符串）。**不接这两处，新判据在 75 份报告上一句都看不见**——
这正是「守卫还在跑 ≠ 守卫还在保护」。我批准了只改字符串、不碰判据与分数。

### 这条债的写法（同上一条，一并进准入清单）

**新判据函数写完不算改完**：要问一句「它在真实语料上有几句真的显示出来」。
`gpuFamilyCoverageOf` 如果只加在 hardware 层、不接 outlets，测试全绿而报告上一句话都不会变。

### 仍未做

前端还没渲染 `counterfactual_rank.downgraded`（本轮只到 API 响应）。
---

## 第 11 轮：反事实排行面板（此前根本不存在）+ H15/H16（2026-12-11）

### 先纠一个前提

我原以为「控制台把降级行显示成 N 行没影响」——**实测不成立**：`backend/web/src` 全量 grep
`counterfactualRank|排行榜|没影响` **零命中**，后端路由 `POST /api/admin/reports/{id}/counterfactual/rank`
在前端**零调用**，`dist` 老包也没有。所以「运维看到 N 行没影响」在 Web 上从来没发生过——
那句话只是后端 Note 的字符串，**界面上根本没地方显示**。

这不是「补一栏」，是**先把这块面板建起来**：新增 `counterfactual-rank-panel.tsx`（点一次才 POST，
含「只算不改，不落库」），挂到报告详情页；降级栏标题 `这些行被降级——不是「没影响」（N 行）`，
逐条列 `key` + 整条 reason（不截断、可折行）。

**逐字节基线不是手写的**：先写「没有降级栏」的组件 → 用真实渲染管线渲出 markup → 存为基线 →
再接降级栏；三态（缺失 / `[]` / `null`）全部与基线逐字节相等，有降级行时基线去掉收尾 `</div>`
必须是新输出的**前缀**（前面一个字节都没动）。

**四次变异全红过**：删整块降级栏 → 红；去掉 `length>0 &&` → 两条红；去掉归一化 → **组件渲崩**；
删折行样式 → 红。第三次顺手补了个窟窿：**组件渲崩时 harness 以前返回 null 导致测试跳过而不是红**，
「老响应把面板打白屏」会以「环境没装 esbuild」的样子混过去。现在崩溃写哨兵 → throw。

web **282 pass / 0 skipped**（改前 277）。

### H15 · 判据盲区面板漏渲染 `downgraded` —— 悬空引用（未修）

后端 note 明写「还有 K 个字段…（**见 downgraded**），既不算探过也不算沉默」，但
`blindspot-panel.tsx` 既没声明也没渲染 `scan.downgraded`——**屏幕上没有 downgraded 可看**，
且「探了 N 个」的分母静默少了那几行。本轮不改（它的散文没说「没影响」，且改它要走同一套基线纪律 +
它自己的首帧守卫），但**已记账**。

### H16 · 反事实探针面板只认 `note`/`ignored`，且 Go 侧那句话排在降级说明之前（未修）

`counterfactual-panel.tsx` 不渲染 `result.downgraded`；更糟的是「部分 applied 被降级」时，
`counterfactual.go` 那句「改这一处不影响任何扣分与缺口：这条字段没有判据在用它…」排在降级说明**前面**，
**屏幕上先读到「没影响」**。建议 `counterfactualChangeNote` 在 `applied ∩ downgraded` 非空时换掉那句。

### 一条流程教训

**白屏 `null` 混在 Skip 里**：harness 返回 null 既表示「没装 esbuild」也表示「组件崩了」，
测试跳过而不是红。这与前面十次「守卫空转」同源——**跳过和通过长得一样，比红色更危险**。
---

## H16 Go 侧收尾：被降级时不再先说「没影响」（2026-12-11）

旧代码是 `base + "另外，" + 降级说明`，于是部分降级时面板第一段就是那句
「改这一处不影响任何扣分与缺口：这条字段没有判据在用它」。现在直接分叉：
`applied ∩ downgraded` 非空 → **降级说明必须打头**；全被降级时不补任何「没影响」尾巴；
部分降级时后面接的是**新写**的 `counterfactualResidualChangeNote`（旧文案主语是「这一处」，
紧跟在被点名丢弃的行后面，读者会把变化安到那几行头上——只是换个方向把因果说反）。

顺手删掉 `counterfactualDowngradeNote` 里那句否定式引用「这不等于『没有判据在用它』」：
**守卫按子串钉，留着否定词，下一个人删掉「不等于」就悄悄变回原话，测试还绿。**

**三条断言 + 两个反证**（都红过）：部分降级断言丢弃句位置 < 「另外」的位置且变化段在其后；
全降级禁止「没有判据在用它」但仍要求点名字段与原因；无降级时那句结论必须还在
（免得从「说假话」修成「不说话」）。反证②文案一字不改、只把拼接顺序换回变化在前 → 同样红，
**证明这条断言咬的是顺序，不是措辞**。

**中途踩的坑记下来**：第一版锚点用 `被丢弃`，但后文「没被丢弃的那几处改动」也含这三个字，
顺序断言永远成立、**红不了——守卫空转**。改成整句锚点 `的值在判定之前就被丢弃了` 才真正有牙。

### 仍挂着：同类「先说结论、后说前提」四处（已记，未改）

1. `counterfactual_rank.go`：先印「N 行有影响，U 行没影响」，再说「另有 D 行被丢弃」——
   数字已被 H13 扣成三桶、算对了，但**读者在第一句就取数了**；
2. `blindspot_scan.go`：先「本次探了 N 个…K 个沉默」，后面才补「另有 S 个跳过」「还有 D 个字段…」——
   分母口径在后（H15 又叠了 Web 不渲染 `downgraded`）；
3. `adversary_survivability_aggregate.go`：S、平均 S、最弱通道全算完写进 Note 之后，才 append
   「另有 N 份报告的 body 读不懂、没进这张表」——**纯追加，数字先读、前提最后读**，形状最像 H16；
4. `counterfactual.go` 兜底句把「没有判据」与「两侧都判不出来」用一个「或」并进一句，
   读者分不开这两种原因。

**共同形状：结论在前、前提在后。** 这类不会算错，但会让人**在读到前提之前就用结论做事**。
---

## 真机闭环：第 12 轮复查（2026-12-11 07:00）

`<SERIAL-NE2213>` 在轮末重新上线（`adb devices` 可见、`transport_id=21`），于是补查一次：

| 项 | 结果 |
| --- | --- |
| 已装版本 | **1.34.0**（即本轮迭代前发布的最后一版，`adb dumpsys` 直接读到） |
| 报告库 | **16 份**，最新 `2026-12-09 18:16:47`（真机上次上传的那一份） |
| 启动 App | `am start` 成功 |
| `uiautomator dump` | **29 个节点，全是锁屏内容**（`07:00`、`12月11日周五`、`已充满电`） |

**结论：仍锁屏，UI 驱动的闭环（点「整体获取」→「全部上传」）依然做不了。**
这次不重复记录「设备不可用」——已连续三轮同一现象，`adb` 可见但锁屏是**用户侧动作**，
不是软件缺陷。设备解锁后一条命令即可继续（`powershell -File backend/scripts/h5_sentinel.ps1` 那类脚本模式可复用）。

**顺带记一条有用的**：本轮 12 轮迭代**全部只改了服务端与控制台**，App 侧一行没动，
所以设备停在 1.34.0 并不会错过任何修复——`fieldSetVersion` 未变、报告契约未变，
新报告上来即可吃到 H1–H16 的全部改进。
---

## 真机上传失败：真凶是服务端整晚没在跑（2026-12-11 23:45）

用户连上 WiFi 上传报告，App 显示失败。查下来**不是 App 的问题，也不是网络**：

```
sigmark-lan-api-1   Exited (255)  2 hours ago
sigmark-lan-db-1    Exited (255)  2 hours ago
```

- **服务端在过去 30 小时里一条 submit 日志都没有**——请求根本到不了，所以 App 只能报「失败」；
- 报告库仍是 16 份、最新 `2026-12-09 18:16`，**没有半份卡在队列里被拒**；
- `docker compose up -d` 之后 `readyz=ready`，库回到可用；线上探针双向复验通过
  （旧格式字段 201 接受并降级、结构性错误 400 拒收）。

### 为什么这是**产品缺陷**，不只是「手滑关了 Docker」

`compose.yaml` **没有 restart 策略**。Docker Desktop 一重启（关机、更新、睡眠恢复），
两个容器就停在 `Exited (255)`，**服务端整晚不可达**。

而 App 侧的表现是「上传失败」——**一句话把三种完全不同的原因合成一句**：

1. 手机没网；
2. 服务端不可达；
3. 服务端拒收（格式/字段集/挑战值）。

前两种要人去看服务器，第三种要人去看日志，**而屏幕上不区分**。用户今晚花时间以为是自己手机的问题。

### 已做

`compose.yaml` 两个服务都加 `restart: unless-stopped`（随 Docker 启动自动拉起，
但不覆盖手动 `stop` 的意图），已重建验证：`api Up / db Up (healthy) / readyz=ready`。

### 未做（记下来）

**App 侧的错误分类没修**：`UploadCoordinator` 把网络异常与 HTTP 拒收压成同一条「上传失败」。
应该至少分成「连不上服务器（服务器没开/不在同一 WiFi）」与「服务器拒收（附 error 码）」。
这是 H 系列的下一类：**同一个提示覆盖三种原因 = 让用户自己去猜**。
### 已修（App 侧 1.35.0 / versionCode 82）

`UploadFailure.kt`（新增）：`UploadFailure` 封闭类（`Unreachable(origin)` / `Rejected(status, error, detail)` / `Other(detail)`）
＋三个纯函数。三类文案：

| 类别 | 文案 |
| --- | --- |
| 连不上 | 「连不上服务器 127.0.0.1:48272：检查服务是否在跑、手机是否在同一个 WiFi。」 |
| 服务器拒收 | 「服务器拒收（HTTP 400 invalid_report）：…请确认应用与管理台版本匹配…」 |
| 其它 | 保留原文案 |

**分类顺序有讲究**：`LanFailure`（带状态码）**先判**，然后才是 `IOException`——判反了，
用户就会去重启一台刚刚明明回了 400 的服务器。

`LanReport.kt` 的状态码只读一次，400/403/413/409/429/503 各分支都带 status 抛出，
400 与 503 还带响应体里的 error 码（`[A-Za-z0-9_]{1,48}`，HTML 错误页读不到就返回 null，**不编**）。

Web/服务端侧核对：`fieldSet=34` 与 App 的 `LanFieldSetVersion=34` 相同，不会撞 `field_set_ahead`。

**8 条单测**（三类各一条 + 「三类两两不相等」守卫 + 4 条防退化：异常→分类映射、
`LanFailure` 不被误判成网络故障、错误码只从响应体读且读不到不编、地址跟着配置走）。
app 全量 **280 条 / 0 失败**。发布核对三项：**1.35.0 / 82 / `da1140a1…`**（本地与服务端一致）。

### 仍未做

**「全部上传」批量路径**仍只显示「成功 0、失败 12」而不说原因——**同一个缺陷的另一个入口**。
服务整晚不可达时，批量对话框仍然不告诉用户「是你服务器没开」。

### 已修（App 侧 1.36.0 / versionCode 83，2026-12-14）

上面「仍未做」那条的收口：批量路径接上单份上传的三分类，**不新造第二套**。

- `UploadBatchProgress` 新增 `failures: Map<String, UploadFailure>`，`failedIds` 改为从它派生
  （`get() = failures.keys`）——上一版 `failedIds` 与失败计数是两处手工状态，正是这个缺陷能
  在批量入口活下来的形状。`recordBatchOutcome(progress, id, failure)`：`null`=成功，
  非空=失败 +1 并把原因按 id 存入；同一份连续失败两次，计数 2、原因取最后一次
  （用户要修的是「现在为什么失败」，不是「第一次为什么失败」）。
- `UploadCoordinator.submitAll()` 的 catch 里当场 `uploadFailureOf(e, origin)` 分类；
  `sendOne` 返回 false 的边路（草稿 begin 不出尝试又无回执）归「其它」，保留原文案不编类别。
- `batchProgressText` 完成文案在**有原因可说**时追加类别计数：
  「批量上传完成 · 成功 0、失败 12（连不上 12）」；类别顺序固定（连不上、服务器拒收、其它）、
  零类别跳过、原因表为空退回原文案（失败计数是「尝试了几次」，不编一个「未知」冒充分类）。
- `SavedReportsDialog` 失败行显示该份的完整原因（`uploadFailureText`），
  原因表里没有（历史批次）才退回「上次未送达，仍在待上传」。

**9 条新单测**（UploadBatchTest 10→19）：原因按 id 存、同 id 二次失败取最新、
`failedIds` 派生防漂移、完成文案按类别计数、混合类别固定顺序、零类别不出现、
计数和=原因表大小、无原因退回原文案、批量分类走单份同一个 `uploadFailureOf`
（ConnectException→连不上、LanFailure(400)→拒收，两类文案两两不相等）。
app 全量 **289 条 / 0 失败 / 0 跳过**（改前 280）。

发布核对三项：**1.36.0 / 83 / `19c1b848…`**（本地 APK 与 `/api/downloads/current` 一致，
artifact `705c943c…`，`signerSha256=e424900e…` 不变→可覆盖安装）。
`BuildConfig.LAN_ORIGIN=http://127.0.0.1:48272` 非空。

**未验证**：真机批量路径——第二台设备仍卡在 USB 描述符层、第一台锁屏无法驱动 UI
（与 12-11 那轮同一现场）；「成功 0、失败 12（连不上 12）」的完成文案与失败行原因
只有纯函数级证据，没有真机截图。

### 真机复验（2026-12-14 19:07，Pixel 6 / NE2213 / Android 14）

上面「未验证」当晚就收掉了：第一台设备在线（`<SERIAL-NE2213>`，锁屏用 MENU + 快滑解开），
1.34.0/81 → `adb install -r` 1.36.0/83（签名一致，覆盖安装，shelf 保留）。

**成功路径**：对话框「待上传（3）」→「全部上传」→「批量上传完成 · 成功 3、失败 0」；
服务端 `/readyz` 归档 16→19（+3），控制台侧 `查看已上传（33→36）`。两端对账一致。

**失败路径**：用 `-PSIGMARK_LAN_URL=http://<LAN-IP>:48273`（无监听端口）重打包安装，
首页快照经「稍后上传」入 shelf →「全部上传」→ 完成文案「**批量上传完成 · 成功 0、失败 1（连不上 1）**」，
失败行红字「**连不上服务器 <LAN-IP>:48273：检查服务是否在跑、手机是否在同一个 WiFi。**」——
地址是构建参数里的 48273 而不是写死常量，正是这条缺陷当初的形状。
截图 `output/device-1.36.0-batch-unreachable.png`。随后重装真 origin 构建，83 / 1.36.0 复核一致。

**顺带观察（非本缺陷）**：shelf 是**同一个 `lan-samples.db` 按 origin 分片**
（每条查询都带 `WHERE origin=?`）——48273 构建里失败的那份草稿，回到 48272 构建后
不再出现在「待上传」列表。这是既有行为，不是 1.36.0 引入的。

**仍未验证**：批量路径的「服务器拒收」分支（需要一个会回 400 的现场，真机只跑了
连不上与成功两条）；「连不上 12」那种多份同因形态（真机只有 1 份失败草稿；
混合类别顺序与零类别跳过由单测钉死）。

### 真机补验「服务器拒收」分支与多份同因形态（2026-12-14 19:30，同一台 Pixel 6）

上面「仍未验证」的前两条当晚收掉。探针：`local-tools/probe400.py` 在 48274 端口对一切
请求回 `400 {"error":"invalid_report"}`，`adb reverse tcp:48274` 送到手机，再用
`-PSIGMARK_LAN_URL=http://127.0.0.1:48274` 重打包安装（与正式版同版本同签名，只换 origin；
防火墙加规则要管理员权限，reverse 隧道绕开）。三次「整体获取」攒出 3 份新快照
（19:27:36 / 19:29:22 / 19:29:41——整体获取会自动入 shelf，不需要走预览页），「全部上传」：

- 完成文案「**批量上传完成 · 成功 0、失败 3（服务器拒收 3）**」——多份同因形态；
- 三行各自红字「**服务器拒收（HTTP 400 invalid_report）：报告未通过后台校验：字段取值
  不符合后台契约。请确认应用与管理台版本匹配…**」——`uploadRejectionMessage` +
  `responseErrorCode` 全链路真机跑通，错误码来自探针的真实响应体；
- 探针日志 `POST /api/v1/reports ×3 → 400`：三份全部发出，失败隔离没有中断整批；
- 顺带看见 `GET /api/v1/attestation/challenge → 400`：挑战值接口是可选增强，探针回 400
  时 App 静默降级、没有拖垮批量——规则 12 说的挂载位置形状，在批量路径同样成立。

截图 `output/device-1.36.0-batch-rejected.png`。随后重装真 origin 构建（83 / 1.36.0 复核），
`adb reverse --remove`，探针停掉。

**仍未验证**：批量路径的「其它」分支——它要求一个既不是 socket 故障、也不是 HTTP 状态码
的异常（例如冻结字节的磁盘 I/O 错误），真机造不出来，只有单测；「连不上 12」那种 12 份
同因形态真机只跑了 3 份（计数与份数无关，由单测钉死）。