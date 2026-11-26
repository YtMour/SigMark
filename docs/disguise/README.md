# 机型伪装专题 · 索引

本目录专门收拢**「一台机器把自己说成另一台机器」**这一类问题的实测记录、判据设计、失效分析和后续路线。它与仓库里其它文档的分工是：

| 文档 | 回答什么 | 不回答什么 |
| --- | --- | --- |
| **本目录** | 伪装层改了什么、没改什么、我们怎么发现、怎么判、还会怎么失效 | 不重复讲字段清单和协议版本 |
| [`docs/DEVICE-DISGUISE-SURFACE.md`](../DEVICE-DISGUISE-SURFACE.md) | 伪装面的**第一版**清单（Pixel 6 → Xiaomi 时期） | 停在字段集 25，未含三星伪装与内核通道 |
| [`docs/FIRMWARE-CHANNELS.md`](../FIRMWARE-CHANNELS.md) | DMI 与 virtio 两条固件通道的技术细节 | 不覆盖属性层的逐 UID 分裂 |
| [`docs/VIRTUALIZATION-MATRIX.md`](../VIRTUALIZATION-MATRIX.md) | 模拟器/虚拟化判据矩阵 | 不区分「真机刷伪装层」与「模拟器装真机」的判定顺序 |
| [`docs/SECURITY-SCORE.md`](../SECURITY-SCORE.md) | 打分体系与扣分账本 | 不记录单台设备的原始读数 |

## 为什么单独建目录

伪装问题是**唯一一类「判据本身会被对手主动改写」**的问题。其它采集问题（字段读不到、版本不兼容、权限被拒）都是静态的；伪装是动态对抗，每换一次伪装面，之前所有结论都可能失效。

实测已经证明这点：Pixel 6 从「伪装成小米 23078PND5G」换成「伪装成三星 SM-S928B」，**属性层全部跟着变，但内核层一个字节没变**。如果把这两件事混在其它文档里，读者会误以为「换伪装 = 换设备」，而真正稳的证据反而被淹没。

## 目录结构

| 文件 | 内容 |
| --- | --- |
| [`README.md`](README.md) | 本索引 |
| [`pixel6-samsung-disguise.md`](pixel6-samsung-disguise.md) | **当前主案例**：Pixel 6 伪装三星 SM-S928B 的完整实测（2026-11-26） |
| [`per-uid-split.md`](per-uid-split.md) | 逐 UID 分裂现象：为什么 `adb shell` 和 App 读到不同的值 |
| [`blind-spots.md`](blind-spots.md) | 伪装层覆盖不到的地方：内核通道清单与可擦除性实测 |
| [`downgrade-attack-surface.md`](downgrade-attack-surface.md) | **判定降级攻击面**：什么样的输入能让判定变轻（含已修/未修清单） |
| [`downgrade-audit.md`](downgrade-audit.md) | **同类缺陷系统审计**：6 个「未覆盖输入导致静默降级」的真实缺陷，逐项实跑验证 |
| [`erasure-experiment.md`](erasure-experiment.md) | **五通道擦除实验**：单条擦除零收益、五条全擦丢掉 cap（含代码层独立验证） |
| [`hardware-fingerprint-candidates.md`](hardware-fingerprint-candidates.md) | **扩展采集点实测清单**：OPP 频率表、MIDR 寄存器直读、电池设计容量，含被否候选与原因 |
| [`roadmap.md`](roadmap.md) | 后续路线：还能怎么扩展、哪些方向已证伪 |
| [`milestones.md`](milestones.md) | 大阶段目标：四个阶段的交付物、依赖条件与完成判据（**不含时间预估**） |

## 当前结论（一句话）

**伪装层改写的是「属性解释器」的输出，不是内核的事实。** 所以判据不能问「这台机器说自己是什么」，只能问「内核说的和属性说的是不是同一台机器」。三星伪装实测中，属性层 18 个关键键有 13 个在 UID 间分裂，而 `/proc/cpuinfo` 的 MIDR、`cpu_capacity` 簇结构、`CmaTotal` 在 shell 与 App 两个 UID 下**完全一致**——这才是能用的证据。

## 设备拓扑（2026-11-26）

| 设备 | 序列号 | 真实身份 | App 视角伪装 |
| --- | --- | --- | --- |
| Pixel 6 | `35241FDF6S1P3K` | Google oriole / gs101 / Tensor G1 | **samsung / SM-S928B / e3q / pineapple** |
| MI 8 | `5371113b` | Xiaomi dipper / sdm845 | 无伪装（原厂） |
| 雷电模拟器 | `127.0.0.1:5557` | x86_64 VM / AMD Ryzen 9 9950X | realme / RMX5010 / unicorn / aosp-user |

**注意**：Pixel 6 的伪装在 adb（uid 2000）视角下**完全不可见**，只有 App 视角才看得到。这是 per-UID 改写，见 [`per-uid-split.md`](per-uid-split.md)。
