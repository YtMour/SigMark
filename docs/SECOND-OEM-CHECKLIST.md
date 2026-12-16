# 第二 OEM 清单（ROADMAP-V3 · W5）

> 2026-12-16 分诊产出。W5 是硬件门：清单本身是纸面活，**执行要第二台设备在场**。
> 本文写清三件事：MI 8 已经覆盖了什么、它覆盖不到什么、设备到手后按什么顺序走。
> 状态查询的现场依据：`adb devices` 只有 `<SERIAL-NE2213>`（Pixel 6 改装）与两台
> 雷电（`unicorn / NX789S`，`127.0.0.1:5555` 与 `emulator-5554` 同一台）——
> MI 8 的 `<SERIAL-MI8>` 不在线，所以本轮 W5 只出清单。

## 一、MI 8（dipper）已经覆盖的

| 覆盖 | 证据 |
| --- | --- |
| 跨 OEM 诚实基线 | 报告 `77e577c1`（fieldSet 28，1.22.0）：`hardware_declaration_conflict = not_observed`（一致，不是 hit）；SECURITY-SCORE §781 的诚实零售机三件之一「MI 8 100/A」 |
| 旧内核诚实降级 | API 29 / 内核 4.9.186：`cpu.cpuCapacity = UNAVAILABLE`、`system.socModel = NOT_ARCHIVED`、`memory.cmaTotal = 200 MiB` 全部记缺失不记猜（DEVICE-VALIDATION §110、FRAMEWORK-DIAGNOSTICS §199） |
| overlay 通道的**负对照** | MIUI 的 `/product/overlay` 是 MIUI 命名（`CarrierConfigResCommon.apk` 等），没有 `__device_user__auto_generated_rro` 模式 → `overlayEvidence = UNAVAILABLE`（FRAMEWORK-DIAGNOSTICS §225）。W2 的 rroMulti 注记行在这台机器上应该是**一行都没有**：零代号 → 无 rro 行 → 证据串 UNAVAILABLE，走缺口不进通道 |
| sdm845 核集登记 | `score-mi8.golden.json`：`0x51:0x802×4 / 0x51:0x803×4` 与 sdm845 登记核集一致；DEVICE-LIBRARY sdm845 簇 `real=2` |

## 二、它覆盖不到的（W5 的门）

1. **登记表没有它**：`modelCodenameExpectations` 四条（pixel 6 / pixel 6 pro / ne2213 / le2123）
   没有 `mi 8`。于是 R1 的型号↔代号通道在 MI 8 上**整条沉默**（modelKnown=false）——
   R1①「表扩到能覆盖第二家 OEM 需要设备来证伪」的那一步还没走。
2. **画像矩阵有没有 MI 8 行没核**：台架走查的 15 份画像里 Xiaomi 行是否存在、
   `MI 8 · dipper` 行文本是什么，没在树里核过（ym 侧数据）。
3. **productDirs 目录栏没有 dipper**：R1③ 的目录登记只有 pixel 6 / ne2213 两条；
   MI 8 的 overlay 走 MIUI 命名 → product_dir 通道读不到 → R1③ 缺口在 MI 8 上沉默，
   这是**设计接受**的沉默（与 overlay 负对照同源），但清单要写明，免得下一个人当缺陷修。
4. **API 26–30 覆盖**（RELEASE-COMPAT G-4）：只有 API 29 一份基线；API 26/27/28/30
   三处新增读数（overlayDeviceCodename、cpuParts、physicalRam）没跑过。

## 三、设备到手后的执行顺序

1. **登记表扩一条**：`"mi 8": {codenames: ["dipper"], productDirs: nil, evidence: "verified"}`。
   来源：自己的真机报告 `77e577c1` + 公开信息；表守卫 ≤12 条、≥1 条 verified，现 4+1=5 条不撞。
   productDirs 留 nil 的理由写进注释：MIUI overlay 非 AOSP 命名，目录栏读不到是设计沉默。
2. **golden 第 5 份**：`77e577c1` 的参数表进 `testdata/golden_v3/`（或新建 golden 目录），
   期望 100/A、零扣分；这是「第二 OEM 诚实基线」的复算锚。
3. **核矩阵行**：`bench_profile_walk.py status` 走一遍 Xiaomi 品牌 → 看 MI 8 行在不在；
   不在就开 ym 侧修单（与 oneplus_10_pro 的 lemonadep 修单同一张）。
4. **走查**：`apply --brand Xiaomi --row "MI 8 · dipper" --capture` →
   断言 model=MI 8、undetermined 里 overlay 相关是缺口不是扣分。
5. **rroMulti 负对照钉死**：MI 8 的报告里 `environment.overlayEvidence` 必须 UNAVAILABLE
   （或单代号 legacy 形状），出现 `rroMulti:` 就是负对照破了。
6. **R1① 证伪**：回到 Pixel 6 台架，走 NE2213 画像（或改机层声明 MI 8）→
   `MODEL_CODENAME_CONFLICT` 必须出声（NE2213 的代号应为 ovaltine，实测 dipper 是另一台已登记型号）。
   这一步是 R1① 等的就是它：表里有第二 OEM，矛盾才判得出来。
7. **RELEASE-COMPAT G-4 补档**（可选，要 API 26/27/28/30 设备）：三处新增读数的旧内核行为。

## 四、不做什么

- 不为 MI 8 加判据：它的通道行为（overlay 沉默、capacity 沉默）都是**设计接受**的诚实降级，
  已有文档与真机样本钉住；加判据就是给沉默加罪。
- 不把 `score-mi8.golden.json` 并进 `golden_v3`：那份钉的是单轴核集判定，不是总分档位；
  两份各钉各的，第 5 份 golden 才进 golden_v3。