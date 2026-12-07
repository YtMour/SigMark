# SigMark 下一阶段路线：v1.7「先让数据能进来」

> 上一阶段（v1.6）交付了诚实基准、盲测准确率、ROM 产物绑定的**代码与接口**，
> 然后卡在同一个地方：**没有新数据**。这一阶段的排序据此重排。

---

## 零、现在的实测状态（2026-12-08 02:30，不是文档抄写）

| 项 | 值 | 来源 |
| --- | --- | --- |
| 活跃报告 | **77**（2026-12-08 夜新增 2 份：原版机 `22a7e8f6`、自定义机 `e5f42e59`） | `/readyz` 的 `archive.active` |
| 报告来自几台设备 | **2**（原版 Pixel 6 `<serial-stock>`、属性被改写为 NE2213 的 Pixel 6 `<serial-custom>`） | 归档 `device_assets` + 两台在线的 `adb` 指纹 |
| 诚实基准 | **1 台**（band A/100） | `/api/admin/baseline/accuracy` |
| 盲测标注 | **2 份**（抓到 1 / 通过 1 / 没结论 0） | `/api/admin/adversary/accuracy` |
| ROM 产物声明 | **0 / 20**（全部 `OPTIONAL_UNSET`） | `/api/admin/rom-artifacts` |
| 字段集 / 字典 / 画像 / 判定 | 34 / `sigmark-lan-fields/25` / `sigmark-profile/10` / `sigmark-score/10` | `/readyz` |
| 判定口径的验证回路 | **2.4s**（dev 回路）；离线重放 0.2s | [DEV-LOOP.md](DEV-LOOP.md) |

一句话：**判定链能跑、能测、能提速，但唯一的输入源已经断了。**

---

## 一、唯一的「总闸」：采集回路是断的

两台在线设备上的 APK **都不带 LAN origin**。实测：

```
adb -s <serial-custom> shell "am instrument -w -r -e lanUpload live com.sigmark.app.test/com.sigmark.app.CapabilitySmoke"
# java.lang.IllegalStateException: This build has no LAN origin; rebuild with -PSIGMARK_LAN_URL
```

这条断路的后果是**一条链**，不是四个独立问题：

| 断点 | 直接后果 | 被卡住的交付项 |
| --- | --- | --- |
| 采不到新报告 | 诚实基准停在 1 台、准确率停在 n=2 | v1.6 交付项 1、2 的「扩大样本」 |
| 采不到新报告 | `romArtifactSha256` 永远是 `OPTIONAL_UNSET` | v1.6 交付项 3 |
| 采不到新报告 | overlay 路径通道那 **18 份「只有一条可读路径」**永远修不成「核过」 | 本轮新增的缺口只能提示，不能消除 |

所以 v1.7 的第一件事**不是加通道，是发一版能上传的 APK**。

---

## 二、同一版 App 要搭的三件事（一次发完，别发三次）

| # | 改动 | 为什么必须搭同一版 | 依赖 |
| --- | --- | --- | --- |
| 1 | 构建带 `-PSIGMARK_LAN_URL` | 总闸。不带它，按钮能点、报告能生成、请求根本不发出去，而且**没有任何报错** | 无 |
| 2 | overlay 证据串给 `conflict:` 留位置（超长时先优掉 `sku:`/`soc:` 旁证） | 现在 `take(200)` 从尾部切，而冲突行排在最后 → **最先被截掉的正是它**。[OVERLAY-ROBUSTNESS.md](OVERLAY-ROBUSTNESS.md) §3.4 | 若要同时抬上限，服务端先抬 |
| 3 | ROM 产物哈希 | 等真实哈希；`backend/scripts/rom-artifact-release.ps1` 一条命令 | 一份真实 ROM 的 64 位哈希 |

**顺序不可颠倒**：服务端先升、App 后发（[INSTALL-ORDER.md](INSTALL-ORDER.md)）。App 一旦发出去就没有回滚通道。

---

## 三、发出去之后，第一批数据要回答什么（可证伪，写清判定标准）

| 问题 | 怎么采 | 什么结果算「答上了」 | 现在能不能答 |
| --- | --- | --- | --- |
| 诚实设备会不会被误判 | 原版 Pixel 6 采 3 份（不同时段） | 三份全 A 或 B；任何一份 C/D 都是一次真实误报，要进总账 | 部分能（1 台，n=1） |
| 伪装设备会不会被放过 | 属性被改写那台采 3 份 | 三份全 C/D；出现 A 就是漏判 | 部分能（1 台） |
| 同一份 ROM 会不会被聚合 | 同一台机连续采 2 份（带同一哈希） | `rom-artifacts` 把它们聚到同一 sha256、`conflicts=0` | 不能（没有哈希） |
| overlay 路径能不能「核过」 | 一台三条路径都可读的机器 | 缺口从 `OVERLAY_PATHS_UNCORROBORATED` 消失 | 不能（现有 18 份都是单路径） |
| 时间线容差会不会误伤 | 一台刚 OTA 的机器 | 不产生 `DECLARATION_TIMELINE_INVERSION` | 不能（只有 Pixel 6 的 21 天） |

**验收口径（写死，免得事后自我安慰）**：3 台设备 × 3 份 = 9 份新报告；诚实侧全 A/B、伪装侧全 C/D；
准确率从 n=2 涨到 n≈8 —— **仍然 <10，所以它证明的是「分支覆盖」而不是「准确率」**。后者要 ≥20 份带标注样本。

---

## 四、不需要设备就能做的两件事（现在就能开工）

### 4.1 单厂商证据清单（把「只在一个 OEM 上验证过」写明白）

判定链里有一批规则的证据基础是**一台机器**。它们的错法不是「漏判」，是「把诚实的别人判成可疑」。
把它们列出来，每条给一个**最便宜的证伪实验**，比继续加通道有用：

| 规则 | 现有证据 | 若错了会怎样 | 最便宜的证伪 |
| --- | --- | --- | --- |
| `OVERLAY_PATH_CONFLICT` 15 分 | 1 台 Pixel 6（三路径一致）+ 1 台伪装机（冲突） | 刷 GSI / 移植 ROM 的**诚实**机落 94/B「有疑点」 | 一台刷 GSI 的 Pixel，或任意 OEM 的原厂机 + 移植镜像 |
| `OVERLAY_CODENAME_MISMATCH` 15 分 | Pixel 6 `oriole` / 伪装机 `lemonadep` | 同上 | 同上 |
| `DECLARATION_TIMELINE_INVERSION` 90 天容差 | Pixel 6（补丁与构建差 21 天） | 原厂 ROM 被判「未来补丁」 | 一台刚做跨月 OTA 的机器 |
| `FOREIGN_PROFILE` 30 分 | `socProfiles` 8 条，实测值来自 Pixel 6 / MI 8 | 同 SoC 的第二个 OEM 被认成「另一颗芯片」 | 同 SoC 的第二家 OEM 机器 |
| `SOC_FREQ_TABLE_MISMATCH` 12 分 | `socFreqTables` 只有 `gs101` / `sdm845` 两条手测 | 第三条 SoC 的 OPP 阶梯被误扣 | 任意第三条 SoC 的 `/sys/.../cpufreq` 抓取 |
| RAM 分散度 | 诚实 Pixel 6 自己就 38% 分散 | （已因此排除出决定性通道，见 §13 F2） | — |

这条清单本身就是一次**对抗评审**：它把「我们以为的证据」和「实际只有一台」摊开在同一页上。

> **2026-12-08 夜补记**：上面那条「型号 ↔ 代号」已经从「没有判定」变成「只报缺口不扣分」——
> `model_codenames.go` 用一张 4 条的表做单向判据（表里没这个型号就一个字都不说），
> 语料实测 20 份报告新增缺口、**0 份判定变化**。定分仍要等第二台 OEM 设备来证伪误报。

### 4.2 还有哪些通道在「没核成」时不出声（B 类清点）

本轮只补了 overlay 路径通道的两条缺口。同一个形状的通道还有一批：读到了、但**没有可比对的对象**，
于是账本一个字都不说。清点办法：对每个「比较两条读数」的规则，问三件事——
（a）只有一侧可读时它说什么？（b）两侧都不可读时说什么？（c）两侧可读但值不可解析时说什么？
这三问答不上来的，就是下一条 B6。

### 4.3 2026-12-08 三路只读探查的实测结论（团队跑的，写下来免得重查）

| 结论 | 证据 |
| --- | --- |
| 仓库里**没有** `twin` / 双胞胎检测：全仓仅 1 处命中，是 `foreignCores` 测试里的一个英文比喻 | `backend/cmd/sigmark/hardware_foreign_cores_test.go:70` |
| 「声明 ↔ 实测」的比对有四套（`foreignCores` / `foreignProfile` / 真伪轴 `coresPair` / 存活率 `surviveOf`），**没有一套是「型号 ↔ 代号」** | [DEFECT-LEDGER.md](DEFECT-LEDGER.md) R1 |
| `report-facets` 与 `field-coverage` 是**两个**端点；`channel_coverage` 是后者的内部实现名，不是第三个接口 | `main.go` 只挂了 `/report-facets` 与 `/field-coverage`；`channel-coverage.tsx` 打的是 `field-coverage` |
| 对抗页实际是 **8 块**（4 组 GET + 2 组 POST），其中「按机器看存活率」复用 `survivability` 的数据、不额外请求 | `backend/web/src/adversary.tsx:262-460` |
| `report-facets` 那段 disjunctive 计数 SQL **没有断言**（只有参数校验与 401 两条测试） | `report_facets_test.go` |
| `AdversaryPage` 没有任何前端测试（`backend/web/test/` 里没有 `adversary.test.mjs`） | 目录清单 |
| 出口流量会被代理挡住一次：`git push` 首次 `Failed to connect to github.com port 443`，重试即成功（本机走 mihomo TUN） | 2026-12-08 实测 |

---

## 五、明确不做（避免下次重新讨论）

| 方向 | 为什么不做 |
| --- | --- |
| 字段集 35+（继续加通道） | 瓶颈是**解释**与**样本**，不是维度。已有 246+ 键，可是 18 份报告连第二条 overlay 路径都读不到、12 份该行根本没读到——**先把现有通道核得过，再加新的** |
| 增量聚类 | 阈值 5000 份，现在 77 份。提前做等于为一个不存在的规模问题付复杂度 |
| 对外报准确率 | n=2（发版后 ≈8）仍然 <10。报了就要接受它可能很低，而低的原因是样本不是规则 |
| 把 ROM 判定折进单机 band | 保持旁路。产物绑定是「结论属于哪份文件」，不是「这台机器可不可疑」 |

---

## 六、决定与待决（2026-12-08 更新）

### 已决定：不发就不推进 —— APK 已发

旧版之所以一直被用，只有一个原因：**它采不了**（构建时没带 `-PSIGMARK_LAN_URL`）。
2026-12-08 已构建并发布 **1.28.2 (73)**（`sha256=5d9c9e0b…645a`，`signerSha256=e4249…3904`），
两台设备（原版 Pixel 6 `<serial-stock>`、自定义 NE2213 `<serial-custom>`）都已安装**同一个发布包**。
同版还带上 overlay 冲突预留（`conflict:` 行不再被 `take(200)` 从尾部切掉）。

首次真机数据：原版机 `22a7e8f6` → **100/A**、无缺口；自定义机 `e5f42e59` → **82/D**
（`HARDWARE_CHANNEL_CONFLICT 30 + OVERLAY_PATH_CONFLICT 15`），证据串与 1.28.0 时逐字一致：

```
rro:oriole   / vendor_dir:oriole  / product_dir:oriole / sku:gb7n6
rro:lemonadep / vendor_dir:unknown / product_dir:ym     / conflict:rro:lemonadep!=product_dir:ym
```

### 已决定：**不对外报单一「准确率」数字**

这是我的判断，理由三条：

1. **分母不够**：带标注样本 n=2（发版后最多 8）。一个百分比对外就是一句产品承诺，而它的置信区间现在是 0–100%。
2. **规则侧还有 6 条只有一台机器的证据**（§4.1）。对外报数字等于把这些风险打包成一个承诺；而我们自己都还没证伪它们。
3. **对外真正可辩护的是「证据 + 局限」**：本仓库一贯的口径就是「输出可疑度与证据，不是结论」。对外能给的是——这个结论由哪几条通道支撑、哪几条没核成（缺口）、样本几台几份、已知局限是什么。

**对外口径（写死）**：`判定 + 证据清单 + 缺口清单 + n（样本份数与设备数）+ 已知局限`。
**门槛**：什么时候可以对外报区间——带标注样本 **≥20 份**、覆盖 **≥2 个 OEM**、**≥3 条 SoC**，
且报的是**区间**而不是点估计，必须同时给出 n 与样本来源。达不到就只给上面那五项。

### 仍待决

**能不能拿到第二台 OEM 设备（非 Pixel / 非 Xiaomi）？** 拿不到的话 §4.1 那六条规则永远只有一台机器的证据，
而它们的错法全是「冤枉诚实设备」。

---

## 七、与既有文档的关系

| 文档 | 关系 |
| --- | --- |
| [ROADMAP-V1.6.md](ROADMAP-V1.6.md) | 上一阶段。本文档不改它的交付定义，只把「没有数据」这个前提挪到第一位 |
| RED-TEAM.md（本地文档，不进版本库） | 红队样本现状与「改 ROM 之后怎么验」的线路。§4.1 那张单厂商证据表的六条规则，就是它 §4 盲区清单的蓝队侧 |
| [INSTALL-ORDER.md](INSTALL-ORDER.md) | 第二节的执行顺序由它规定（服务端先升、App 后发） |
| [DEV-LOOP.md](DEV-LOOP.md) | 判定口径改动的验证回路（2.4s）。本节所有「改判定」的工作都靠它 |
| [DEFECT-LEDGER.md](DEFECT-LEDGER.md) | B 类（沉默被读成干净）与 P 类（锚点盲区）是本文档 §4 的输入 |
| [CORPUS-CENSUS](../backend/scripts/corpus_census.py) | 文档里引用的份数必须由它复现；不一致就是文档过期 |
