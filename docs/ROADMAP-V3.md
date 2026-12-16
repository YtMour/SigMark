# SigMark 路线 V3（草案）：真机验证轮之后往哪投

> 这份文档只回答一个问题：**真机验证轮（2026-12-16）收工之后，下一步该往哪投，为什么是这几件。**
> 判断依据全部来自真机报告与仓库现状，不是设想。V2 的十二轮收口（§1738 unavailable 分支、
> R1③ 真机出声/沉默）已闭环，见 [缺陷总账](DEFECT-LEDGER.md) 真机验证轮一节与 [HANDOFF](HANDOFF.md) 补记。

## 一句话定位

V2 做到的是「**两条未验证项在活后台与台架上走完**」。
V3 要做到的是「**判定口径被真机数据校准、台架动作被脚本固化**」：
今天这一轮真机验证用了四十多次坐标点击和两次误触才走完，下一轮必须是一条命令；
今天三份真机报告露出的扣分形状（诚实件 94/B、基线 72/B、伪装件 82/B），
必须变成判定口径的校准输入，而不是停在观察。

---

## 一、五条线索（每条都有真机或仓库证据）

### L1 · rro 通道的多代号折叠与「不跟画像切回」

- 现场：`a7e80f99` 的 NE2213 画像下 rro 通道读 `rro:oriole`；广播路径的同一画像
  （`d86f3349`）读 `rro:lemonadep`。清除→重apply 一圈之后，RRO 激活层没跟画像切回。
- 代码面：[SecurityProbes.kt:286](../app/src/main/java/com/sigmark/app/collector/SecurityProbes.kt#L286)
  的 `firstOverlayCodename(frameworkRro.findAll(text)...)` 把 maps 里**多个** framework RRO
  代号折叠成第一个——第二个代号静默丢失，连 conflict 行都不留（conflict 只记通道间差异，
  不记同通道多值）。
- ROM 侧交叉印证：12-01 的 CMA 投影台账里「修 `environment.overlayDeviceCodename=oriole`
  （rro:oriole 来自 /proc/self/maps）」本来就挂着未闭环。
- 工作包：① App 侧 maps 里 ≥2 个不同 framework RRO 代号时证据串多一段（多代号并列），
  Go 解析 + 单测 + 真机复跑；② 台架走第三画像（samsung 系）采集一次，裁「两个都 loaded」
  还是「只 loaded oriole」；③ 台账定级。
- 完成定义：两个代号同时 loaded 时**报告自己会说**；只 loaded 一个时证据串形状不变。

### L2 · R1② 评分校准：三份真机报告的扣分盘点

- `8642a78a`（诚实真机，清除画像）：**只有一条扣分** `OVERLAY_PATH_CONFLICT`
  （rro=oriole vs product_dir=ym）→ R11「任何扣分都不许戴 A」把 94/A 压成 94/B。
  而 product_dir=ym 是 ROM 的 /product/overlay **目录名**，不是代号声明——
  「目录名 vs 代号」这一对冲突在任何跑定制 ROM 的真机上结构性必报。
- `a7e80f99`（台架基线）：四条扣分。其中 `MODEL_CODENAME_MISMATCH` 原文
  「NE2213 的代号应为 ovaltine，实测却报 lemonadep」——矩阵画像 `oneplus_10_pro`
  发布的是 NE2213+lemonadep（lemonadep 属 le2123），**画像数据自己就不自洽**，
  台架基线本身是一台半伪装件；`HARDWARE_CHANNEL_CONFLICT`（ram_dispersion：
  totalRam 12 GiB vs physicalRam 7.44 GiB）说明画像改了 totalRam 没改 physicalRam。
- `e8029606`（pixel_6 画像）：`HARDWARE_CHANNEL_CONFLICT`（cpu_capacity_mismatch）
  = 画像 capacity 列 vs 登记表 gs101 列。
- 工作包：扣分**分类表**（分歧类 / 缺口类 / 观察类）→ 裁 R11 的作用域（哪几类压 A）→
  裁冲突对的定义（product_dir 目录名与 rro 代号是否同类声明）→ 矩阵画像数据修单 →
  三份真机报告进 golden fixture。
- 完成定义：定制 ROM 上的诚实真机能戴 A；伪装件的 R11 压档不变；守卫测试钉住两者。

### L3 · 台架走查脚本：把今天四十多次点击变成一条命令

- 现场：今天这一轮靠 uiautomator dump + input tap 手工走完，踩了五个坑（键盘盖下拉、
  Gboard 拼音吃 keyevent、行选择器两级、实验确认对话框、清除画像重置搜索）。
  坑都在总账里，但**散文不会自己点屏幕**。
- 工作包：一个脚本（adb + python）固化整条链：厂商下拉 → globe → 搜索 → 两级行选择 →
  应用实验画像 → 确认对话框 → force-stop SigMark → 整体获取 → 上传 → 取全 id →
  打 `/device-profile` 断言 undetermined 列表。
- 完成定义：`python bench_profile_walk.py apply pixel_6` 与 `... clear` 与 `... apply oneplus_10_pro`
  三条命令走完今天手工三轮的动作，且每步带 dump 校验与失败重试。

### L4 · 开放缺陷积压分诊

- 总账里还挂着的：H10/H11（入口级分歧）、H15（`downgraded` 漏渲染）、H16（反事实探针
  只认 note/ignored）、BL26（两个「本应变化却恒定」字段）、R 类未修清单。
- 工作包：一遍分诊（复现 → 定级 → 排期或关闭理由），不修代码。
- 完成定义：每条有「修 / 不修 + 理由」一行。

### L5 · R1① 第二 OEM（硬件门控）

- 现有第二台 **Xiaomi MI 8（dipper，未改装，API 29）** 只覆盖「跨 OEM 诚实基线」；
  R1① 要的是**第二台带伪装层的设备**——矩阵装上去之前，跨 OEM 的伪装形状只有一台样本。
- 工作包：硬件到之前的清单准备（矩阵安装核对、画像列表导出、首采基线形状）；
  硬件到之后走 L3 脚本复跑。
- 完成定义：清单进仓库；硬件到后一轮脚本走完。

---

## 二、顺序与理由

| 序 | 工作包 | 为什么在这个位置 |
| --- | --- | --- |
| W1 | L3 台架走查脚本 | 它是 W2/W5 的 harness：rro 多代号要复跑真机、第二 OEM 到了也要复跑，先固化动作 |
| W2 | L1 rro 多代号 + 跟回 | 唯一的新增技术线索，且 App 改动小、有真机现场可钉 |
| W3 | L2 评分校准 | 三份真机扣分盘点已在手，决策材料齐；但改判定链要先有 W1 的复跑能力兜底 |
| W4 | L4 积压分诊 | 纯纸面工作，任何时候可插空做 |
| W5 | L5 第二 OEM | 硬件门控，清单先行 |

共同验收口径：**改判定链的部分（W2/W3）不许让已有真机报告的 band 无故漂移**——
复跑走 W1 脚本，逐份比对 undetermined 列表与扣分清单，变化必须逐条说得出来。

## 三、明确不做

- 不做矩阵画像数据的代修（ym 侧的活，只出修单）；
- 不做第二 OEM 的采购决策（爸爸的事）；
- 不做 V3 的功能加法（新通道、新轴）——V3 是校准与固化轮，不是扩张轮。