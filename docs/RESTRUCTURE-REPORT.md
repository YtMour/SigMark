# 上帝模块清理：收束报告（2026-12-09）

一天之内拆掉 **22 个超大文件**，执行型超标项从 **27 降到 0**（另有 6 个数据型文件按设计不计分）。
本报告记录：拆了什么、每一处用什么证明的、留下了什么债。

---

## 一、总量

| 项 | 数字 |
| --- | --- |
| 新增源文件 | **56** |
| 改动源文件 | **31** |
| 提交 | **12** |
| 拆掉的大文件 | **22** |
| 最大单个文件 | `score.go` 3667 行 → 552 行 |
| 最大单个函数 | `hardwareFactsLabel` 470 行 → 25 行编排 |
| App 发版 | 4 次（1.29.0 → 1.32.0） |

---

## 二、逐个：拆前 → 拆后，以及证明手段

「证明」一列写的是**这次凭什么说行为没变**——不同路径能用的证据不同，这是本报告最该看的部分。

| 文件 | 拆前 | 拆后 | 证明 |
| --- | --- | --- | --- |
| `score.go` | 3667 行 | 754（后 552） | 重放逐字节 |
| `score.go: buildDeviceScoreGated` | 230 行 | 编排 42 行 | 重放逐字节 |
| `attestation_verify.go` | 1184 行 | 4 文件（最大 444） | 60+ 条证明测试 + PEM sha256 逐字节 |
| `rom_diagnose.go` | 1152 行 | 4 文件（最大 437） | **A/B：679,686 字节输出逐行 diff**（重放不覆盖） |
| `hardware_facts.go` | 1138 行 | 4 文件（最大 484） | 重放逐字节 + basis 守卫 |
| `rom_review.go` | 943 行 | 3 文件 | **A/B：362,859 字节逐字节** |
| `protocol.go` | 889 行 | 3 文件 | **A/B：12,544,677 组指纹 + 字面量多重集差异 0** |
| `main.go` | 740 行 | 4 文件 | **A/B：85 条路由 + 10 个分支响应逐字节**；35 个决策点有序对照 |
| `score-view.ts` | 651 行 | 7 文件 | 渲染断言 64 条 + 43 导出符号 AST 核对 |
| `cluster_store.go` | 519 行 | 2 文件 | **A/B：12 条 SQL 的 `$n` 与实参个数逐条核对**（无 DB 可跑） |
| `device_profile.go` | 430 行 | 2 文件 | 重放 + **标签级 A/B 逐字节** |
| `evidence_verify.go` | 411 行 | 2 文件 | 自建 A/B |
| `protocol_catalog.go` | 400 行 | 2 文件 | **A/B：254 键 × 5003 值 = 1,270,762 组**（抓到一次真实协议放宽） |
| `core_family.go` | 353 行 | 3 文件 | **A/B：22,230 字节逐字节** |
| `score_evidence_tier.go` | 317 行 | 2 文件 | 重放 + 合成矩阵 A/B（27 种形状）+ 粘性独占测试 |
| `identity_summary.go` | 310 行 | 3 文件 | **A/B：34,366 字节逐字节** |
| `declaration_registry.go` | 767 行 | 5 文件（本体 232） | 注册表顺序守卫 11 条 + 重放 |
| `axis_declaration.go` | 909 行 | 4 文件 | 重放 + 三条结构守卫 |
| `adversary_survivability.go` | 754 行 | 2 文件 + 汇总层 | **A/B：75 份报告 → 14,133 字节逐字节** |
| `axis_behavior.go` | 557 行 | 2 文件 | 重放 + **排序前状态 A/B**（重放证不了顺序） |
| `console.tsx` | 246 行 | 3 文件 | **A/B：9 场景 markup + 冻结基线** |
| `security.tsx` | 249 行 | 3 文件 | **A/B：9 状态 markup 逐字节** |
| `assets.tsx` | 229 行 | 3 文件 | **A/B：94 个比较项 + 30 处分支标记** |
| `field_dictionary.go` | 223 行 | 2 文件 | **A/B：端点响应 51,856 字节逐字节** |
| `score-panel.tsx` | 158 行 | 3 文件 | **A/B：29 组场景 38,966 字符 markup 逐字节** |
| `MainActivity.kt` | 847 行 | 8 文件（本体 126） | 构建 + 单测 262 条 + 真机 |
| `DeviceCollectors.kt` | 596 行 | 11 文件（本体 11） | 构建 + 单测 |
| `MainViewModel.kt` | 348 行 | 6 文件（本体 83） | 构建 + 单测 |

---

## 三、留下的债（有据可查，不是遗忘）

1. **6 处测试仍按名字读单个源文件**——列在 `source_scan_guard_test.go` 的 `knownDebt` 里，每条带改法。
   它不会静默过期：新出现的违规照样红，只有这 6 条被点名放过。
2. **`cluster_store` / `rom_review` 的 DB 分支没有运行期证据**——本机无 Postgres，
   `SIGMARK_TEST_DATABASE_URL` 未设，相关测试全部 skip。只做到「SQL 文本与实参未变」这一层。
3. **`declaration_registry_batch4.go` 仍是 297 行单函数**——那是 12 条探针的登记表，
   拆开只会把同一张表摊散，而**顺序就是语义**（`IDENTITY_COVERAGE_GAP` 读 `args.Undetermined` 去重）。
   扫描器已能识别这类「字面量登记表」并单独归类。
4. **第二台真机 `<SERIAL-NE2213>` 始终 offline**，1.32.0 未装上去（`<SERIAL-PIXEL6>` 已装）。

---

## 四、一天里学到的六条（全部来自实际踩坑）

1. **重放证明「判定产物没变」，A/B 证明「这个函数没变」**——两者不能互相替代。
   重放写盘前会 `sort.Strings`，所以它证不了顺序（`axis_behavior` 那次）。
2. **输入检查类函数重构后必须用矩阵对拍**，不是「跑几个例子」。
   例子只能证明你想得到的分支没坏；矩阵能证明你想不到的分支也没变
   （`protocol_catalog` 靠它抓到一次 device 代号正则被误用成 model 的**协议放宽**）。
3. **手写文件清单的失效方式是「悄悄漏掉」，不是「报错」**。
   那一天它发生了 **13 次**；`fieldSetSources` 改成前缀族、元守卫改成 glob 之后才算根治。
4. **工具自己会退化**：给扫描器加「数据型不参与打分」后跑出 178 个数据型（应为个位数）。
   任何收紧/放宽检查的改动都要**复核输出量级**。
5. **清单空转比清单过期更糟**：`validateParameterValue` 这个函数根本不存在，
   于是「它不在判定链上」恒真、静默通过。现在清单里的每个名字都必须真实存在。
6. **切两块超行数就切三块，不要删注释凑数**——`core_family` 那位主动说明
   「要么砍注释、要么切三块，我选后者」，这是对的。

---

## 五、终检（第 10 轮，全部实跑）

| 项 | 结果 |
| --- | --- |
| `go test ./... -count=1` | 全绿（`cmd/sigmark` + `cmd/sigmark-mcp`） |
| `go vet ./cmd/sigmark` | 干净 |
| e2e 契约 | **37 PASS / 0 FAIL** |
| security 面 | **35 PASS / 0 FAIL** |
| App 单测（`:app:testDebugUnitTest`） | BUILD SUCCESSFUL |
| 离线重放 75 份 | `D0F3B3BF…E458`，与基线逐字节相同 |
| web `tsc --noEmit` | 干净 |
| web `node --test` | **238 pass / 0 fail** |
| web `vite build` | 成功 |
| `god_module_scan.py` | 执行型超标 **0**，数据型 6（按设计不计分） |
| `readyz` | ready，fieldSet 34，活跃 5 份 |
| `/api/downloads/current` | 1.32.0 / 79 / `befd6b06…` |
| 远端同步 | `local = remote = 815e5a5`，工作区干净 |

**唯一未完成项**：第二台真机 `<SERIAL-NE2213>` 持续 offline（`adb kill-server` + `start-server` 后仍空列表），
1.32.0 未装上去。第一台 `<SERIAL-PIXEL6>` 已装 1.32.0 并核对 `versionCode=79 / versionName=1.32.0`。