# 红队攻防路线：矩阵、反向索引、fixture 路线

> 状态：v1.0，2026-12-16。这份文档是**路线层**：把散在六份红队文档里的攻防事实
> 收成一张矩阵（一条攻击向量 → 蓝方在哪看见 → 怎么判 → 谁守卫 → 闭合没有），
> 加一张反向索引（一条通道 → 它抓哪些向量），加一条 fixture 路线（每个向量的
> 证明落在哪个文件）。它不重复任何一份文档的细节，只负责**指路**。
>
> 红队文档簇分工（六份，各管一层）：
>
> | 文档 | 管什么 | 不管什么 |
> | --- | --- | --- |
> | [ADVERSARY-LOOP](ADVERSARY-LOOP.md) | 循环机制：S 记分板、缺口口径、台账、盲测集、趋势 | 单条向量的攻防细节 |
> | [CLOSURE-BLUEPRINT](CLOSURE-BLUEPRINT.md) | 闭合蓝图：G1–G11 缺口、S 板通道表、迭代记录 | 红方视角的代价与路线 |
> | [RED-TEAM](RED-TEAM.md) | 红方工作手册：自定义 ROM 会什么、§5 逐条验表 | 蓝方通道实现 |
> | [SCORE-REDTEAM](SCORE-REDTEAM.md) | 威胁模型与绕过路径（**历史快照**，11-26 冻结） | 当前状态 |
> | [disguise/](disguise/README.md) | 伪装专题簇：18 份实测、勘误闸门、红方路线 | 通道与 S 板机制 |
> | **本文** | 矩阵 / 反向索引 / fixture 路线 / 阅读路线 | 以上任何一层的细节 |

---

## 0. 阅读路线（四种来法）

| 来法 | 顺序 |
| --- | --- |
| 新读者 | 根 [README](../README.md) → [HANDOFF](HANDOFF.md) → 本文 §1 矩阵扫一遍 |
| 动判定逻辑 | [DEFECT-LEDGER](DEFECT-LEDGER.md) 闸门 → [ADVERSARY-LOOP](ADVERSARY-LOOP.md)（S/缺口/台账/盲测） → 本文 §2 反向索引确认波及面 |
| 动红方 ROM | [RED-TEAM](RED-TEAM.md) §5 逐条验表 → [disguise/red-team-roadmap](disguise/red-team-roadmap.md) §四 → 本文 §3 fixture 路线 |
| 动闭合清单 | [CLOSURE-BLUEPRINT](CLOSURE-BLUEPRINT.md) G 表 → 本文 §4 残余 → 迭代记录对齐 |

---

## 1. 攻防矩阵：一条向量一行

状态口径：**闭合** = 通道上板 + fixture 守卫 + 活体或语料证明；**半闭合** = 通道上板
但证明面缺一角（记名在 §4）；**开着** = 蓝图 G 号还挂着。

| # | 攻击向量 | 红方入口 | 蓝方看见 | 判定与守卫 | 状态 |
| --- | --- | --- | --- | --- | --- |
| 1 | **R-000 声明层逐 UID 改写** | bionic/prop 层按 UID 返回另一套 model/device/sku | 声明三对同义读数自洽，但内核/驱动/构建产物对不上 | `hardware.coreSet` + `gpu.family` + `build.overlaySoc` 三通道同时否；`TestModelCoresResolutionRules` 钉解析规则 | 闭合 |
| 2 | **R-001 内核内容下沉（libc 投影）** | `open()` hook 按 UID 换字节：cpuinfo / cpu_capacity / CmaTotal | 内容自洽但**文件身份**对不上：fstat fd 与 stat path 的 dev/ino/size/blocks | `kernel.provenance`（字段集 32）判 conflict + cap `DECISIVE_KERNEL_PROJECTION`；`kernel_provenance_test` 三形状（诚实/投影/open 缓存类） | 闭合（内容侧） |
| 3 | **R-001 信任侧：内核读数不再独立** | 同上 + 链缺席或搬链 | 无链时内核三条是「红方自己写出来的自洽」 | **G2 降级**：Absent+同族降三条、Unbound+异族降阶梯与预留池（核集 conflict 保留）；**G3** observer 诚实化 KERNEL_TEXT；`kernel_trust_test` 八形状 + `kernel_trust_unbound_test` 真机链三状态 | 闭合（MIDR 寄存器档 = 未来） |
| 4 | **TEE 链抄链 / 自编 / 重签** | 搬真链、自签根、重签链 | KeyMint 在安全世界签名，挑战值 server-issued 绑定本次采集 | `tee.attestation` 四状态（Verified/Rejected/Unbound/Absent）+ ATTESTATION_CONFLICT；三条绕过路径逐条复核全失效，只剩 self-issued 自述路（买不到 tier） | 闭合 |
| 5 | **搬链（绑定断）** | 带别的采集期的链 | 链验过但挑战值缺席/对不上 | Unbound（缺席）/ Rejected CHALLENGE_MISMATCH（带了但对不上）；`realchain-ne2213.json` 一份链端到端驱动三状态 | 闭合 |
| 6 | **固件伪装 / DMI 清空冒充真机** | 注册 DMI 类、加载 virtio、hypervisor flag | DMI 双向（none=真机正面回答）、virtio 单向（只能定罪）、hypervisor 护栏 | `firmware.identity` 通道十二；`firmware_identity_test` 六状态 + 合成雷电报告活体；语料探针 132 份 features 唯一命中=合成 guest | 闭合（pKVM 宿主侧=残余） |
| 7 | **传感器声明改写** | 属性/驱动层改传感器清单 | 器件名抹不掉：name+vendor 多重集 digest+alias 双轴 | `sensor.fingerprint` 通道九（字段集 35）+ 缺口清单双口径 | 半闭合（oriole digest 轴空） |
| 8 | **时间轴回溯（旧补丁配新构建）** | 改 buildTime/patch/分区日期 | 四点交叉：分区窗 30 天、补丁窗 ±45/180 天、启动窗、量级 | `time.consistency` 通道十；`time_consistency_test` 九形状 + `post-time-verify.ps1` 合成活体 | 闭合 |
| 9 | **SELinux 策略厂商指纹擦除** | 拒读或替换策略文件 | 策略类型名是编译产物，改了 init 起不来 | `kernel.selinuxPolicy`（字段集 33）通道上板 | 通道闭合；**G7** 双样本行层改写 + 活体 diff 进总账 | 闭合 |
| 10 | **ROM 产物换绑** | 换 ROM 目录/产物 | `system.romArtifactSha256` 声明路径活证（报告 `cea5384c` AVAILABLE+哈希；注入构建 1.43.10） | 端点聚合只认 origin=real，实验台 forge 不抬计数 | 闭合（端点计数抬升=记名残余） |
| 11 | **模拟器 / 虚拟化** | x86 VM 装真机壳 | DMI + virtio + features + 虚拟判据矩阵 | VIRTUALIZATION-MATRIX + 通道十二固件侧 | 闭合 |
| 12 | **纪律类：平均 S 调参 / 免死金牌 / 台账洗白** | 拿保留集调规则、只报最新一份、改台账 | 盲测集代码剔除、资产行最近/均值/最差三数、台账只追加 | `adversary_blind_set` 代码纪律 + 趋势三条不说谎规则 | 闭合 |

---

## 2. 反向索引：一条通道 → 它抓哪些向量

S 板十二条通道（口径见 [CLOSURE-BLUEPRINT §2](CLOSURE-BLUEPRINT.md)）：

| 通道 | 真相层 | 抓的向量（§1 行号） |
| --- | --- | --- |
| `hardware.coreSet` | 内核文本（G3 后诚实命名） | 1, 2, 3 |
| `hardware.cpuCapacity` | 内核文本 | 1, 2, 3 |
| `hardware.cmaTotal` | 内核文本 | 1, 2, 3 |
| `build.overlaySoc` | 构建产物 | 1 |
| `gpu.family` | 驱动层 | 1 |
| `tee.attestation` | TEE | 4, 5 |
| `kernel.provenance` | 内核（文件身份） | 2 |
| `kernel.selinuxPolicy` | 构建产物 | 9 |
| `sensor.fingerprint` | 器件 HAL | 7 |
| `time.consistency` | 多源交叉 | 8 |
| `firmware.identity` | 固件/驱动 | 6, 11 |
| （打分侧 cap 与盲测纪律） | — | 12 |

读法：从矩阵某行往左找入口，从通道往右找向量——**两个方向都要通**，否则矩阵或索引
有一边过期。加第十三条通道时两张表一起改。

---

## 3. fixture 路线：每个向量的证明落在哪

| 证明物 | 路径 | 钉住什么 |
| --- | --- | --- |
| 真机链（NE2213） | [testdata/realchain-ne2213.json](../backend/cmd/sigmark/testdata/realchain-ne2213.json) | Verified / Unbound / Rejected 三状态端到端（§1 行 4、5） |
| 真机链原始 DER | `backend/cmd/sigmark/output/chain.b64` + `challenge.b64` | 锚路径与 ECDSA 根（[realchain_pinned_test](../backend/cmd/sigmark/realchain_pinned_test.go)） |
| 分数黄金样本 | `testdata/score-mi8/pixel6/emulator.golden.json` | 三台真机/实验台全档冻结；漂移逐字解释 |
| 真报告归档 | `backend/cmd/sigmark/output/real-report.json` | NE2213 全字段形状 |
| 时序合成活体 | [output/post-time-verify.ps1](../output/post-time-verify.ps1) | 补丁窗双方向 + 启动窗 + agree（§1 行 8） |
| 固件合成活体 | [output/post-fw-verify.ps1](../output/post-fw-verify.ps1) | 雷电 conflict / 真机 agree（§1 行 6） |
| 器件指纹活体 | `output/fs35b-*`（home/dlg/receipt/ids） | 通道九上板截图链（§1 行 7） |
| 盲测集 | 表 `adversary_blind_set`（MI 8 已登记） | 平均 S 剔除纪律（§1 行 12） |

合成活体的两个共用坑（都踩过）：DMI/virtio 在 `sysfsFields` 里，source 必须写登记
节点路径，`fixture` 会被通道闸拒；coverage 行数按分组对。admin 列表端点的
`items[].report` 是摘要**不带 parameters**——探针要查全字段走 psql `body` jsonb。

---

## 4. 残余缺口（开着 / 半闭合的角）

| 缺口 | 性质 | 归属 |
| --- | --- | --- |
| oriole digest 轴空 | vendor 弱证据轴在、digest 轴等第一份真 oriole fs35 报告（探针：活跃 Pixel 6 全 fs34）；空串钉在 `sensor_registry_axis_test.go` | 记名残余 |
| MI 8 盲测登记 | 行在（kind=model，2026-12-01）、活跃样本 0；G8 左半复算 diff 等盲测机回场 | 记名残余 |
| pKVM 宿主侧反例 | 「宿主内核不出 hypervisor flag」是推理+语料零命中，非真机实测 | G5 尾 |
| MIDR 寄存器档 | KERNEL_REGISTER 档要 MIDR 读取路径存在才配得上 | G3 尾 |
| G6 ROM 产物绑定 | 声明路径已活证；端点 origin=real 闸使实验台 forge 声明不抬计数——下一份 real 源声明上传才抬升 | 记名残余 |
| G7 SELinux 双样本 | 已结：行层 pending-retest 改写 + 三枚形状钉 + 活体 diff；第二份真机样本是双样本阈值的来源，不是通道缺口 | G7 尾 |
| G8 真机门禁纪律 | 已结：AGENTS 第 14 条 + 第一份双机复算 diff 进总账（G7 轮）；MI 8 左半等盲测机 | G8 尾 |

---

## 5. 簇内时效表（哪份会过期、怎么知道）

| 文档 | 时效 | 过期信号 |
| --- | --- | --- |
| ADVERSARY-LOOP | 活：§五/§七的实测数字是 12-01 快照，机制层常新 | 通道表行数 ≠ S 板通道数 |
| CLOSURE-BLUEPRINT | 活：每迭代追加 §6 小节 | G 表状态与 §6 最新小节打架 |
| RED-TEAM | 半活：§5 验表随字段集抬升 | 验表项引用的字段集落后于 latestFieldSet |
| SCORE-REDTEAM | **历史快照**：只读，不改 | 有人在里面追加新内容（那就该是本文或蓝图） |
| disguise/ | 活：勘误闸门 + 修订块追加式 | 修订块插在正文中间而不是顶部/底部标注 |
| 本文 | 活：矩阵行随通道加 | §2 反向索引与 §1 矩阵行号对不上 |

> 维护纪律一条：**矩阵行加一行，反向索引加一格，fixture 表加一份**——三张表同一次
> 提交里改完，否则读矩阵的人会在索引里撞见不存在的行号。