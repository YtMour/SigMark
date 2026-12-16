# 文档索引：八十三份文档各管什么

> 状态：v1.0，2026-12-16 整理。根 [README](../README.md) 的「文档地图」给入口十一种；
> 这份给**全量**：每份文档一行，回答「它管什么、什么时候读、还活不活」。
> 时效口径：**活** = 随迭代更新；**半活** = 设计定稿、只随字段集抬升补注；
> **快照** = 某天的结论冻结，只读不改（改它就该是别的文档）。
> 红队六份的分工与攻防矩阵见 [RED-TEAM-ROUTE](RED-TEAM-ROUTE.md)。
>
> **本地独占簇**：`docs/disguise/` 十八份与 `RED-TEAM.md`、`SCORE-REDTEAM.md`、
> `ADVERSARY-LOOP.md` 只在磁盘、不在版本库（2026-12-16 泄漏擦洗轮摘出历史）——
> 攻防细节与真机足迹是公开库最容易泄的一块，留本地；本索引与
> [RED-TEAM-ROUTE](RED-TEAM-ROUTE.md) 照旧引用它们，公开侧只有链接落空。

## 一、入口层（接手先读这七份）

| 文档 | 管什么 | 时效 |
| --- | --- | --- |
| [../README.md](../README.md) | 仓库门面：是什么、跑起来、文档地图入口 | 活 |
| [HANDOFF](HANDOFF.md) | **当前状态**：迭代记录、已验证/未验证分界、坑清单 | 活（每迭代追加） |
| [DEFECT-LEDGER](DEFECT-LEDGER.md) | **缺陷总账**：按错误类型列已知缺陷与「什么才算改完」；动判定逻辑前的闸门 | 活（只追加） |
| [ROADMAP](ROADMAP.md) | 主路线与优先级 | 活 |
| [ROADMAP-V3](ROADMAP-V3.md) | V3 路线（当前代） | 活 |
| [CLOSURE-BLUEPRINT](CLOSURE-BLUEPRINT.md) | 闭合蓝图：G1–G11、S 板十二通道表、迭代记录 | 活 |
| [RED-TEAM-ROUTE](RED-TEAM-ROUTE.md) | 红队攻防路线：矩阵/反向索引/fixture 路线 | 活 |

## 二、红队攻防层

| 文档 | 管什么 | 时效 |
| --- | --- | --- |
| [ADVERSARY-LOOP](ADVERSARY-LOOP.md) | 循环机制：S 记分板、缺口口径、台账、盲测集、趋势 | 活（§五/§七数字是快照） |
| [RED-TEAM](RED-TEAM.md) | 红方工作手册：自定义 ROM 会什么、§5 逐条验表 | 半活 |
| [SCORE-REDTEAM](SCORE-REDTEAM.md) | 威胁模型与绕过路径 | **快照**（11-26 冻结） |
| [disguise/](disguise/README.md) | 伪装专题簇索引 + 18 份实测（含勘误闸门、红方路线、SELinux 设计） | 活（追加式） |
| [KERNEL-PROVENANCE](KERNEL-PROVENANCE.md) | 内核伪文件身份通道（字段集 32）判定规则与边界 | 半活 |
| [ATTESTATION-CHANNEL](ATTESTATION-CHANNEL.md) | 硬件证明通道：链、锚、挑战值、四状态 | 半活 |
| [FIRMWARE-CHANNELS](FIRMWARE-CHANNELS.md) | DMI 与 virtio 固件通道技术细节 | 半活 |
| [SENSOR-CAMERA-FINGERPRINT](SENSOR-CAMERA-FINGERPRINT.md) | 传感器/相机器件指纹采集与判据 | 半活 |
| [VIRTUALIZATION-MATRIX](VIRTUALIZATION-MATRIX.md) | 模拟器/虚拟化判据矩阵 | 半活 |
| [OVERLAY-ROBUSTNESS](OVERLAY-ROBUSTNESS.md) | overlay 构建产物证据的鲁棒性 | 半活 |
| [USAGE-TRACE-CHANNELS](USAGE-TRACE-CHANNELS.md) | 使用痕迹通道簇 | 半活 |
| [DEVICE-DISGUISE-SURFACE](DEVICE-DISGUISE-SURFACE.md) | 伪装面第一版清单（Pixel 6 → 小米时期） | **快照** |
| [DEVICE-FINGERPRINT-MATRIX](DEVICE-FINGERPRINT-MATRIX.md) | 设备指纹矩阵 | 半活 |

## 三、协议与字段层

| 文档 | 管什么 | 时效 |
| --- | --- | --- |
| [ARCHITECTURE](ARCHITECTURE.md) | 架构与数据契约总图 | 半活 |
| [FRAMEWORK-DIAGNOSTICS](FRAMEWORK-DIAGNOSTICS.md) | 采集字段逐集说明（字段集 → 字段 → 来源） | 活（随抬升） |
| [FIELD-SET-17](FIELD-SET-17.md) / [FIELD-SET-19](FIELD-SET-19.md) | 早期字段集设计文档 | **快照** |
| [fieldset-release-check](fieldset-release-check.md) | 字段集抬升七处核对清单 | 活 |
| [LIMIT-PAIRS](LIMIT-PAIRS.md) | 投影层与协议层长度上限对照表 | 活 |
| [LAN-PILOT](LAN-PILOT.md) | 内网部署与 API 手册（分页/详情/合成批次纪律） | 活 |
| [RELEASE-COMPAT](RELEASE-COMPAT.md) | 版本兼容矩阵 | 半活 |
| [TRANSPARENCY-LOG](TRANSPARENCY-LOG.md) | 对外传输与隐私透明日志 | 活 |
| [CONFIGURATION-EVIDENCE](CONFIGURATION-EVIDENCE.md) | sysfs/proc 证据字段与节点路径登记 | 半活 |

## 四、流程层

| 文档 | 管什么 | 时效 |
| --- | --- | --- |
| [DEV-LOOP](DEV-LOOP.md) | 开发循环纪律 | 活 |
| [REGRESSION-WORKFLOW](REGRESSION-WORKFLOW.md) | 回归与对比流程 | 活 |
| [INSTALL-ORDER](INSTALL-ORDER.md) | 服务端先升、App 后发的五步核对 | 活 |
| [RELEASE-NOTES](RELEASE-NOTES.md) | 逐版变更 | 活 |
| [TESTING-STRESS-SECURITY](TESTING-STRESS-SECURITY.md) | 测试/压力/安全测试口径 | 半活 |
| [ROM-TESTING](ROM-TESTING.md) | ROM 侧测试方法 | 半活 |
| [EMULATOR-LAB](EMULATOR-LAB.md) | 雷电实验台手册 | 半活 |

## 五、设备与采集层

| 文档 | 管什么 | 时效 |
| --- | --- | --- |
| [DEVICE-VALIDATION](DEVICE-VALIDATION.md) | 真机验证记录（构建/安装/页面/导出四证据） | 活 |
| [DEVICE-LIBRARY](DEVICE-LIBRARY.md) | 设备库与登记签名 | 活 |
| [DEVICE-REFERENCES](DEVICE-REFERENCES.md) | 设备参考源清单 | 半活 |
| [SECOND-OEM-CHECKLIST](SECOND-OEM-CHECKLIST.md) | 第二厂商核对清单 | 活 |
| [ROM-ARTIFACT-BINDING](ROM-ARTIFACT-BINDING.md) | ROM 产物绑定设计 | 半活 |
| [ROM-REVIEW-API](ROM-REVIEW-API.md) | ROM 审查 API | 半活 |
| [GNSS-QUALITY](GNSS-QUALITY.md) | GNSS 探针质量口径 | 半活 |
| [NETWORK-DIAGNOSTICS](NETWORK-DIAGNOSTICS.md) | 网络诊断与隐私 | 半活 |
| [SYSCALL-BOUNDARIES](SYSCALL-BOUNDARIES.md) | syscall 与原生边界 | 半活 |

## 六、打分层

| 文档 | 管什么 | 时效 |
| --- | --- | --- |
| [SECURITY-SCORE](SECURITY-SCORE.md) | 打分体系与扣分账本（265 KB 主账） | 活 |
| [SCORE-PERF](SCORE-PERF.md) | 打分性能口径 | 半活 |
| [score/conflict-decisive-design](score/conflict-decisive-design.md) | 冲突决定性设计 | **快照** |

## 七、控制台与 UI 层

| 文档 | 管什么 | 时效 |
| --- | --- | --- |
| [BACKEND-DESIGN](BACKEND-DESIGN.md) | 后台设计 | 半活 |
| [CONSOLE-DESIGN](CONSOLE-DESIGN.md) | 控制台设计 | 半活 |
| [WORKSPACE-UI](WORKSPACE-UI.md) | 工作区 UI | 半活 |
| [FIELD-CHANNEL-AUDIT](FIELD-CHANNEL-AUDIT.md) | 字段→通道审计 | 半活 |

## 八、历史快照区（只读；引用它们时注明日期）

| 文档 | 冻结于 | 被谁接班 |
| --- | --- | --- |
| [ROADMAP-V1.6](ROADMAP-V1.6.md) / [V1.7](ROADMAP-V1.7.md) / [V2](ROADMAP-V2.md) | 11-28 / 12-08 / 12-08 | [ROADMAP](ROADMAP.md) + [ROADMAP-V3](ROADMAP-V3.md) |
| [ACCEPTANCE-1.0](ACCEPTANCE-1.0.md) | 11-25 | HANDOFF + 黄金样本 |
| [RESTRUCTURE-CHECKLIST](RESTRUCTURE-CHECKLIST.md) / [RESTRUCTURE-REPORT](RESTRUCTURE-REPORT.md) | 12-09 | 本索引 |
| [report-library-trash-incident](report-library-trash-incident.md) | 11-27 | 总账 trash 节 |
| [disguise/roadmap](disguise/roadmap.md) / [milestones](disguise/milestones.md) | 11-26 / 11-26 | [CLOSURE-BLUEPRINT](CLOSURE-BLUEPRINT.md) + 本文簇 |

## 九、数据区

| 路径 | 管什么 |
| --- | --- |
| [data/20261128-soc-reference.json](data/20261128-soc-reference.json) | SoC 参考表（登记签名源之一） |
| [score/conflict-decisive-design.md](score/conflict-decisive-design.md) | 冲突设计快照 |

---

> 维护纪律：加文档时进本索引一行（管什么 + 时效）；快照区只进不出；
> 「被谁接班」一栏写接班文档名，不写理由。