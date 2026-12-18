# SigMark 路线 V4（草案）：登记表与看板闭合之后往哪投

> 这份文档只回答一个问题：**R0–R3 五轮（登记表补空 / oriole 搬家 / dm1q 翻板 /
> rom-artifacts 面板 / 运维自动化）收工之后，下一步该往哪投，为什么是这几件。**
> 判断依据全部来自活体语料（18 份活报告、5 个资产行、24 个 App 版本）与
> [缺陷总账](DEFECT-LEDGER.md) R0–R3 四节，不是设想。V3 的五条线索里
> L1（rro 多代号）由 overlaySoc 的 pending-retest 与双样本规则接住，
> L2（评分校准）被 G7/G8 双口径吸收，其余三条进残余表（§三）。

## 一句话定位

V3 要做到的是「**判定口径被真机数据校准、台架动作被脚本固化**」。
V4 要做到的是「**每条通道都有第二个观察者、每个沉默都有名字、每台机器都在最新版上**」：
R0b 证明登记表会记错主人（lemonadep 的 digest 是 oriole 的），R1 证明语料裁剪
会留错报告（fs25 当 latest），R3 证明 3/5 资产还在旧版上跑——
**看板本身的可信度也是判定对象**，这一轮把看板自己的盲区补完。

---

## 一、五条线索（每条都有活体证据）

### L1 · oriole / lemonadep digest 轴闭合

- 现场：R0b（2026-12-17）拆穿 17cdde33… 是 oriole 的串（源 f650cd7f，
  无资产绑定、声明层 NE2213 的伪装报告），搬回 oriole 名下；
  6bbfb1ed 的 fingerprint 从 agree（mislabel 替红方洗壳）翻成 conflict。
  **但两条轴都还空着**：oriole 诚实资产（9ce43551）的 latest 是 fs31 无指纹；
  lemonadep 真 NE2213（8f2ff9ec）的 latest 也是 fs31——**digest 轴等真机 fs35**。
- 代码面：`sensor_fingerprint.go` 两行注释已写名沉默理由；
  `TestLemonadepDigestAxis…` 钉着 lemonadep 的空轴。
- 工作包：① Pixel 6 解除伪装（恢复 ro.product.* 或重刷）采一份 fs35 →
  oriole 诚实串进库、9ce43551 的 fingerprint 从 unread 变可判定；
  ② 真 NE2213 采一份 fs35 → lemonadep digest 轴填上（同一提交写源报告 id）；
  ③ 两份报告各跑一次 G8 diff。
- 完成定义：两个资产行的 sensor.fingerprint 都有判定状态（agree/conflict/
  no-reference 三态之一，不是 unread）；lemonadep 空轴钉被源报告 id 换掉。

### L2 · Attestation RootKind × 声明厂商交叉 → **R5·L2 已闭合（链根指纹交叉）**

> **2026-12-18 闭合注记**：V4 设想的「RootKind × 声明厂商」交叉被取证数据
> **部分否决**——13 条活体链全部 ROOT=GOOGLE_HARDWARE（RKP 时代 GMS 设备都
> root 在 Google 硬件认证根下），真 OP10Pro 也是。根×厂商不分厂商，判别力为零。
> 链 md5 交叉也死（叶证书每次现签，13 条 md5 全不同）。**最终形状 = 链根指纹
> 交叉**：从链顶跳过 Google 共享 CA，第一个非共享证书的 RawSubject sha256 前 16 位
> = 设备硬件身份证。跨资产共享 = 同一块硬件演两个角色。详见 DEFECT-LEDGER
> R5·L2 节 + `attestationDeviceIdentityFingerprint` + `rootCrossAssetRewrite`。
> G8 diff：dm1q 0.8→0.6（flip fab2f4ed↔8f2ff9ec）、6bbfb1ed 0.875→0.75
> （flip 912c3f51↔8f2ff9ec latest）、8f2ff9ec 1→0.857（flip + drift 3 根）、
> 9ce43551 hist-root note。

- 现场：916f5143（dm1q restore 后）的 `tee.attestation` = **agree**——
  链验签 GOOGLE_HARDWARE + TRUSTED_ENVIRONMENT，挑战值绑定合法。
  **但声明是 lemonadep（Qualcomm 壳）**：真 OnePlus 10 Pro 的 attestation 根
  不可能是 GOOGLE_HARDWARE。报告级判定抓到了（ATTESTATION_CONFLICT code，
  反事实 rank 里 verifiedBoot 去掉清码 +6），**survive 通道只查验签+绑定**，
  根与声明的厂商没对过。
- 代码面：`adversary_survivability_channels.go` surviveChannelAttestation
  四态（verified/rejected/unbound/unread）；`attestation_roots_data.go`
  有根清单（Google Hardware 内置锚 + 额外根）。
- 工作包：① RootKind × 声明 SoC 厂商交叉核对（GOOGLE_HARDWARE 根 +
  qcom/tensor 之外的声明 = conflict；对不上厂商记 no-reference 不记 conflict
  ——根清单没覆盖的厂商是沉默不是矛盾）；② 反事实 rank 的 verifiedBoot
  行与通道状态对账；③ G8 diff（dm1q 行 S 0.800 应动）。
- 完成定义：dm1q 的 tee.attestation 从 agree 翻成 conflict（或显式
  no-reference 说出「根清单没这个厂商」）；诚实 Pixel 6（GOOGLE 根 +
  gs101 声明）不受影响。

### L3 · 核集通道的第二个观察者

- 现场：dm1q 的 coreSet 通道 detail 原文「observer=KERNEL_TEXT：/proc/cpuinfo
  是内核文本，无 MIDR 读取路径」——红方换了 /proc/cpuinfo（fd_stat_disagree），
  三条内核通道（coreSet/capacity/cma）全被投影降级成 unread。
  **降级是对的**（内容不可信≠矛盾），但「读不到」与「没人能读」是两件事：
  核集轴目前只有内核文本一个观察者，伪文件一换整轴全盲。
- 代码面：`adversary_survivability_channels.go` 通道一；App 侧无 MIDR 读取
  （getauxval AT_HWCAP2 或 sched_getaffinity 旁路都没有）。
- 工作包：① App 侧加一条不依赖 /proc 文本的核集读数（MIDR 寄存器路径，
  字段组 cpu，RESTRICTED 记状态不冒充）；② Go 侧 coreSet 通道双观察者
  （两路一致才 agree，一路被降级另一路还在就照判）；③ G8 diff。
- 完成定义：核集通道在伪文件被换的机器上仍能出声（两路其一）；
  通道 detail 说出观察者身份。

### L4 · 版本漂移清偿

- 现场：R3 审计活体——24 个版本共存，5 个资产行 3 个漂移：
  8f2ff9ec（1.27.1/62）、00e18d1c（1.27.5/66）、9ce43551（1.28.2/73），
  舰队最大 1.43.11/105。**旧版 = 旧字段集**：dm1q 的 fs25/fs34 报告
  就是「App 旧被看板读成机器可疑」的现场教材。
- 顺手面：资产管理窄屏页里 MI 8 资产机型显示「MI 8 ??????」——
  CJK 乱码（早期 ingest 的模型名带问号占位），别名卫生。
- 工作包：① 三台机器升 1.43.11（AGENTS 10 顺序：服务端已升、App 发布过，
  覆盖安装核 signerSha256）；② 每台升完重跑 `qa_version_drift.py` = 0 漂移；
  ③ MI 8 资产别名改名（服务端 alias 接口）；④ 漂移审计进 RUNBOOKS 例行。
- 完成定义：漂移审计 0 行；别名里没有问号。

### L5 · overlaySoc 第二样本与 G6 登记处裁决

- 现场：overlaySoc 通道对 dm1q 记 pending-retest（overlay 说 gs101、声明说
  sm8550，同资产样本 1/2）——双样本规则要两份 overlay 样本才出结论；
  restore 后 916f5143 的 overlayEvidence 没有 soc: 段（unread），
  样本还停在 1/2。rom-artifacts 面板显示 forge=1 在闸门外排队。
- 代码面：`overlayPendingRetest` 双样本规则；`overlaySocChannelKey`；
  rom-artifacts `originSplit`。
- 工作包：① 第二份 overlay 样本（新采集或 restore e81b58de 进判定面——
  后者改语料口径，要记名）；② G6 产物登记处裁决：白名单维护成本 > 攻击面
  就记成边界进残余表（蓝图原话），攻击面真实出现（第二份 forge 产物声明）
  才建；③ MI 8 tee 调查（挑战值从没 issued——1.43.x 的 challenge 路由
  挂载位置，AGENTS 12 的现场）。
- 完成定义：overlaySoc 出结论（agree/conflict，不是 pending-retest）；
  G6 边界有名字（建了或记名残余）；MI 8 的 tee 通道有状态不是永久 unread。

---

## 二、波次顺序（便宜的先走）

| 波 | 内容 | 前置 | 代价 |
|---|---|---|---|
| W1 | L4 版本漂移清偿 + 别名卫生 | 无 | 三台机器点几次升级 |
| W2 | L1 真机 fs35 双采（Pixel 6 解除伪装 + 真 NE2213） | W1（机器在最新版上采） | 真机一轮 |
| W3 | L2 attestation 根×声明交叉 | 无（代码活） | 判定层 + G8 diff |
| W4 | L3 核集第二观察者 | 无（代码活 + App 发版） | App + Go 双改 |
| W5 | L5 overlaySoc 样本 + G6 裁决 + MI 8 tee | W2（新采集顺带） | 裁决 + 调查 |

W1/W3 可以并行（一个动手一个动码）。W2 是唯一的真机轮，
W4 的 App 改动跟着 W2 的包一起发（省一次安装）。

---

## 三、记名残余表（V3 → V4 移交）

| 残余 | 状态 | 归宿 |
|---|---|---|
| oriole 诚实 fs35 报告 | 无（Pixel 6 披着 NE2213 壳）。**R5·设备波次 W2 调查**：伪装 = `persist.ym.profile.*` 约 120 条属性 per-UID 投影（app 进程 getprop 返回 NE2213，shell 返回 Pixel 6）。`com.ym.romtools` 管理但 UI 无 profile 开关。禁用需 root，Pixel 6 无 su → **记名边界** | L1① |
| lemonadep digest 轴 | 命名沉默（守卫钉着） | L1② |
| MI 8 tee 挑战值 | **R5·W5③ 闭合：记名边界**（API 29 / KeyMaster HAL 无 attestation；App 正确报 UNAVAILABLE，服务端正确分类 self-issued） | 已闭合 |
| overlaySoc 样本 2/2 | pending-retest | L5① |
| G6 产物登记处 | 记名边界（成本>攻击面） | L5② |
| MI 8 别名 CJK 乱码 | **R5·W1③ 闭合：重命名为 `MI 8`**（0x3f 占位，原文不可恢复，无 UPDATE API 路由） | 已闭合 |
| MI 8 整体获取 不创建新 sample | **R5·设备波次记名**：266 项数据未变 → app 去重 → `lan-samples.db` 0 pending → 上传按钮无内容。MI 8 最新 4706f45f 已 1.43.11，无漂移影响 | 记名（无漂移影响） |
| 版本漂移 3/5 资产 | 1.27.1/1.27.5/1.28.2。**R5·设备波次后仍 3/5**：8f2ff9ec（OP10Pro 未连 adb）、00e18d1c（dm1q 未连 adb）、9ce43551（需反伪装 root 禁用 persist.ym.profile）。6bbfb1ed + c49b703e 已 1.43.11 | L4① |
| V3 L1 rro 多代号 | overlaySoc 双样本接住 | L5① |
| V3 L3 真机出声/沉默 | 被 G7/G8 吸收 | 已闭合 |
| 12-08 裁剪其余 6 份 trash | 语料裁剪残余 | 记名（不 restore） |

---

## 四、这一轮的元教训

R0–R3 五轮全是同一件事的五个面：**看板的可信度也是判定对象**。

- 登记表会记错主人（R0b：digest 跟着声明层走，串没走）——**登记面要审计**。
- 语料裁剪会留错报告（R1：最老的活着、最富的躺 trash）——**分母要审计**。
- App 版本会漂移（R3：3/5 资产在旧字段集上）——**采集面要审计**。
- 通道会替红方洗壳（R0b：mislabel 家族给伪装 Pixel 6 发 agree）——**判据要审计**。
- 趋势会替裁剪撒谎（R3：时代边界两侧不可比）——**趋势要审计**。

五面合一：**S 看板的每一个数字背后都有一层「这个数字怎么来的」，
那一层和数字本身一样需要守卫**。V4 的 L2/L3 是判定层的第二个观察者，
L1/L4/L5 是把这五面审计的产出逐个清偿。