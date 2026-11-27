# 外部生态调研：我们没采用的技术与项目（2026-11-26）

调研问题：**有没有已经成熟的、我们还没借鉴的技术或框架？**

先说结论：**有一条真正的空白——硬件密钥认证（Key Attestation）。我们现在的「启动完整性」判断读的是属性，而属性是可以 `setprop` 改的；TEE 签名的证书不能。**

其余方向分三类：值得借鉴的思路、明确不该抄的、以及我们做得已经比常见开源方案更对的。

> 调研限制：本次网络抓取被 DNS 拦截（`source.android.com`、`raw.githubusercontent.com` 均返回「解析到非公网地址」），只能用搜索摘要，**没有读到原文**。所有引用都标了出处，但凡涉及具体 API 行为的结论都在本机做了实测复核。未实测的部分明确标注。

---

## 一、最大空白：Key Attestation（硬件签名的设备状态证明）

### 我们现在的做法

`app/src/main/java/com/sigmark/app/collector/SecurityObservations.kt:129` 的 `probeKey` 做了这些事：

1. 生成一个临时 AES 密钥（可能 StrongBox）
2. 加解密一个固定字符串
3. 用 `KeyInfo.getSecurityLevel` 查这个密钥在 Software / TEE / StrongBox 里

`FrameworkCollectors.kt:253` 采的是 `ro.boot.verifiedbootstate`、`ro.boot.vbmeta.device_state`、`ro.boot.flash.locked`。

### 问题在哪

**这两个来源的可信度完全不同，但我们在判据里把它们当同一层用。**

实测三台设备的属性值：

| 设备 | `verifiedbootstate` | `vbmeta.device_state` | `flash.locked` |
| --- | --- | --- | --- |
| Pixel 6（伪装成三星） | `green` | `locked` | `1` |
| MI 8 | `green` | 空 | `1` |
| 雷电 | **空** | **空** | **空** |

这些是**属性**，`setprop` 就能改。Pixel 6 虽然被伪装成三星（`brand=samsung`、`model=SM-S928B`、`board.platform=pineapple`），但 `verifiedbootstate` 仍是 `green`、`flash.locked` 仍是 `1`——说明伪装层没覆盖这三个属性。这既是好消息（它们还能用），也是坏消息（**它们能被覆盖，只是当前没人覆盖**）。

### 外部方案：`setAttestationChallenge` + 证书链

Android 从 8.0 起支持 [Key Attestation](https://source.android.com/docs/security/features/keystore/attestation)：调用 `KeyGenParameterSpec.Builder.setAttestationChallenge(challenge)` 生成密钥后，`KeyStore.getCertificateChain(alias)` 会返回一条证书链，其中包含一个由 **TEE / StrongBox 私钥签名**的 attestation 记录，里面有这些字段：

| 字段 | 含义 | 为什么比属性强 |
| --- | --- | --- |
| `verifiedBootState` | `Verified`(0) / `SelfSigned`(1) / `Unverified`(2) / `Failed`(3) | 由 bootloader 在启动时写入 TEE，**属性可以假，这个要改就得改 bootloader** |
| `verifiedBootHash` | 当前 vbmeta 摘要（Android 12+） | 可以**跨报告比对**：同一台设备换了 ROM，这个值会变 |
| `deviceLocked` | bootloader 是否锁着 | 同上 |
| `osVersion` (tag 705) / `osPatchLevel` (tag 706) | 系统版本与补丁级别 | 与 `ro.build.version.security_patch` 交叉校验，**属性造假会在这里露馅** |
| `vendorPatchLevel` (718) / `bootPatchLevel` (719) | 厂商补丁与 boot 补丁（Android 13+） | 比 `osPatchLevel` 更细 |
| `attestationIdManufacturer` (716) / `attestationIdModel` (717) | 厂商与型号 | 与 `ro.product.model` 交叉校验 |
| `attestationApplicationId` (709) | 调用方包名与签名摘要 | **能证明「是哪个 App 在问」** |

> **字段名已核对官方定义**（`AuthorizationList ::= SEQUENCE`，见 [AOSP attestation 文档](https://source.android.com/docs/security/features/keystore/attestation) 与 [google/android-key-attestation](https://github.com/google/android-key-attestation) 的 `Constants.java`）。
> 特别注意：**没有 `patchLevel` 这个字段**，正确的是 `osPatchLevel`（tag `706`），且类型是 **`YearMonth`（年月）**，不是整数日期。
> `RootOfTrust` 的顺序是固定的：`verifiedBootKey`(0) / `deviceLocked`(1) / `verifiedBootState`(2) / `verifiedBootHash`(3)。

### 为什么这条对我们特别有价值

我们现有判据最大的结构性弱点是：**几乎所有证据都是「设备自己说的」**。`ro.product.model`、`ro.board.platform`、`cpu.cpufreqTable`、`/sys/module` —— 攻击者能改其中大部分，我们靠的是「改了一处会和另一处矛盾」。

Key Attestation 提供的是**第一种非自述证据**：一个由硬件密钥签名、我们能验证签名链的声明。它的信任根是 Google 的根证书，不是设备。

具体能补上三个我们现在补不了的洞：

1. **`verifiedBootState` 不可伪造**。现在 `bootEvidence()` 读属性，属性改了它就跟着错。attestation 里这个字段改不了。
2. **`attestationApplicationId` 能证明采样视角**。这直接对应 `AGENTS.md` 第 3、4 条的要求（「报告应标明观察视角」「不以特权上下文读数冒充 App 可获得的值」）。现在我们只能在文档里写「这是 App 视角」，attestation 能让**服务端验证**这句话。
3. **`verifiedBootHash` 是可跨报告比对的稳定标识**。同一台设备的多份报告，这个值应当一致；换 ROM 就变。这比我们现在的任何设备标识都稳（`Build.FINGERPRINT` 可以被改）。

### 成本与限制（必须先说清楚）

| 项 | 情况 |
| --- | --- |
| 代码量 | 中等。生成密钥加 `setAttestationChallenge`、取证书链、解析 ASN.1（`RootOfTrust` 扩展 OID `1.3.6.1.4.1.11129.2.1.17`） |
| 依赖 | 解析可以用 `@peculiar/asn1-android`（JS）或 BouncyCastle（Java）。**不引入新依赖也能做**：只提取 `verifiedBootState` 的话，手写 BER 解析约 100 行 |
| 服务端验证 | **必须验签**，否则等于没做。要内置 Google 硬件认证根证书，并校验证书链 + `attestationChallenge` 回环 |
| 无 GMS 设备 | 部分国产 ROM / 无 GMS 设备返回的证书链**根不在 Google 根证书里**。这种情况**必须落 gap，不能判红**——否则会把大量正常国产机判成可疑 |
| 模拟器 | 雷电这类模拟器**根本没有 TEE**，`setAttestationChallenge` 要么抛异常，要么返回软件证书链。这本身就是强信号，但要和「无 GMS 真机」区分开 |
| 我们的环境 | **已实测**：Pixel 6 完整工作（5 张链、`Verified`、Google 硬件根），雷电返回软件根，MI 8 因屏幕睡眠未测。详见下文「实测结果」 |

### 建议

**做成两段，不要一次上完整验证：**

1. **第一段（低成本，先做）**：只采「证书链能不能拿到」「`securityLevel` 是什么」「`verifiedBootState` 字段值是什么」，与属性值比对。**不一致就报 `ATTESTATION_CONFLICT`**——这不需要验签就能发现「属性说 green、证书说 Unverified」这类矛盾。
2. **第二段（需要验签）**：内置根证书，做完整链路验证。这一段工作量大，而且无 GMS 设备会大量落 gap，**必须先想清楚 gap 怎么展示**。

第一段就能拿到大部分价值，且不需要引入依赖。

### 实测结果（2026-11-26，三台设备）

已实现 [AttestationProbe.kt](../../app/src/main/java/com/sigmark/app/collector/AttestationProbe.kt) 并挂进 `SecurityObservations.probeKey`，在三台设备上实跑。日志 tag `SigMarkAttest`：

| 设备 | `ro.hardware.keystore` | keystore 特性 | 链长 | 认证扩展 | `verifiedBootState` | 根证书 |
| --- | --- | --- | --- | --- | --- | --- |
| **Pixel 6**（伪装成三星 SM-S911B） | **`trusty`** | **2** | **5** | 有 | **`Verified`** | `C=US,O=Google LLC,OU=Android,CN=Key Attestation CA1` |
| **MI 8**（小米，无 GMS） | **空** | **0** | — | — | — | **生成阶段就失败** |
| **雷电模拟器** | **空** | **0** | **3** | 有 | **`Unverified`** | `CN=Android Keystore Software Attestation Root,...` |

原始证据：

```
Pixel 6 logcat:  I SigMarkAttest: ok chain=5 ext=true vbs=Verified locked=true os=140000 pat-07 rootKind=GOOGLE_HARDWARE keystore=trusty root=C=US,O=Google LLC,OU=Android,CN=Key Attestation CA1
雷电 logcat:     I SigMarkAttest: ok chain=3 ext=true vbs=Unverified locked=false os=140000 pat-02 rootKind=SOFTWARE keystore=null root=CN=Android Keystore Software Attestation Root,...
MI 8 报告字段:   "note":"临时密钥加解密通过。 硬件认证不可用（ProviderException: Failed to generate attestation certificate chain）。..."
```

### 完整字段对照（解析器已实现并实测）

| 字段 | Pixel 6 | 雷电 | MI 8 |
| --- | --- | --- | --- |
| `verifiedBootState` | **`Verified`** | **`Unverified`** | — |
| `deviceLocked` | **`true`** | **`false`** | — |
| `osVersion` | `140000`（Android 14） | `140000` | — |
| `osPatchLevel` | **`2024-07`** | `2024-02` | — |
| `rootKind` | **`GOOGLE_HARDWARE`** | **`SOFTWARE`** | — |
| `ro.hardware.keystore` | **`trusty`** | **空** | **空** |
| 链长 | 5 | 3 | 生成失败 |

**`deviceLocked` 是这里最硬的一个字段**：雷电报 `false`、Pixel 6 报 `true`。这个布尔值由 bootloader 在启动时写入 TEE，`setprop ro.boot.flash.locked 1` 改不了它——改属性只会让**属性与证书矛盾**，反而是更强的可疑信号。

### 已落地的实现：`evidenceTier` 证据分层

借鉴 Play Integrity 的裁决分层（`BASIC` / `DEVICE` / `STRONG`），服务端 `deviceScore` 新增两个字段：

| 层级 | 含义 | 触发条件 |
| --- | --- | --- |
| `ATTESTED` | 含设备无法自述的证据 | detail 里有「信任根=Google 硬件认证根」 |
| `PARTIALLY_ATTESTED` | 有不可伪造渠道，但未验签 | 信任根为软件根或非 Google 厂商根 |
| `SELF_REPORTED` | 全部来自设备自述 | 无 `keyProtection` 字段、探针失败、或无法解析 |

**它与 `band` 正交**：`band` 回答「有多可疑」，`evidenceTier` 回答「多少结论来自设备自己写不了的东西」。

三条设计约束，每条都有测试钉住（`score_evidencetier_test.go` 7 例 + `score-view.test.mjs` 4 例）：

1. **不得改变分数**。golden 五个样本（Pixel 6 / MI 8 / 雷电三变体）的 `value`/`band`/`coverage`/`decisive` 全部一字未变，只多了一行字段。
2. **缺失不等于最弱**。没有 `keyProtection` 字段的旧报告，前端 `hasEvidenceTier=false`，**不显示任何层级**——把它渲染成「仅设备自述」是一次我们没做过的断言。
3. **未知枚举原样透出**。后端将来加新层级而前端未更新时，`evidenceTier` 照原样返回，说明文案留空，不编一段解释。

### 端到端实测（2026-11-26，真实 API）

```
321eb19e-348c-4186-8b52-bf3b5da847f1  score=79/D  tier=ATTESTED          ← Pixel 6 新采集
748b904d-0438-4cee-bedf-196a0371c58f  score=92/B  tier=SELF_REPORTED     ← MI 8，探针失败
（其余 28 份旧 APK 报告）              ——         tier=SELF_REPORTED     ← 采集时无此字段
```

**这个区分是真实的，不是打标**：Pixel 6 的硬件链被解析出来，MI 8 的 `ProviderException` 被正确记为「无认证」，两者落到不同层级。

### 尚未做的部分（必须说清）

`ATTESTED` 目前**只表示「解析到了 Google 硬件根签发的链」**，**没有做签名验证**。

- 没有把 Google 根公钥（`Constants.java` 里的 `GOOGLE_ROOT_CA_PUB_KEY`，RSA 4096）嵌进服务端；
- 没有逐级验签；
- 没有做吊销检查（官方是**在线**接口 `https://android.googleapis.com/attestation/status`，离线路径才是 `loadAllEntriesFromFile`）。

所以现在的 `ATTESTED` 强度是「有一个形状正确的链指向 Google 根」，不是「密码学上证明了」。这个区别写在这里，避免被读成已验签。

### 取 Google 根公钥时踩的坑（已踩过，记下来）

要验签就必须嵌入 Google 根公钥。正式位置：

```
google/android-key-attestation  →  src/main/java/com/google/android/attestation/Constants.java
变量名 GOOGLE_ROOT_CA_PUB_KEY
```

**两个坑，都实际踩了：**

1. **仓库根就是 `src/`**，没有 `server/` 前缀。我一开始按 `server/src/main/java/...` 去取，**404**。
2. **这个常量在 Java 源码里是 12 个字符串字面量用 `+` 跨行拼接的**。直接正则抓第一个引号里的内容，只会拿到 **64 字符的残缺串**——它解码出来是 48 字节，而 DER 头部 `30 82 02 22` 声明的是 546 字节长度。只看「能 base64 解码」会以为成功了，实际拿到的是废数据。

**正确做法**：找到 `GOOGLE_ROOT_CA_PUB_KEY` 的声明起点，截到该语句的分号，把这一段里**所有**引号内容按顺序拼接。拼完是 **736 字符 / 550 字节 DER**。

用 Go 实测验证过（不是只看字节头）：
```
DER 550 bytes
OK  RSA 4096 bits  E=65537
```
`x509.ParsePKIXPublicKey` 能直接解析成 `*rsa.PublicKey`。

**教训（和本项目其它坑同形）**：一个「能解码、不报错」的结果，不等于「拿对了」。650 字节的声明被读成 48 字节而不报错，正是「unknown rendered as clean」的又一种形态。任何二进制常量入库前必须**验语义**（这里是位长和指数），不能只验「解析没抛异常」。

网络注意：本机开了全局 TUN 时，`web_fetch` 会把 `raw.githubusercontent.com` 解析成 `198.18.0.0/15` 的非公网地址而被拒。用 pwsh 的 `Invoke-WebRequest` 可以正常访问。

### 多品牌兼容性：这是最重要的发现

你担心的「不同品牌手机的证书问题」**实测确认存在，而且分三种情况**：

| 情况 | 样本 | 表现 | 我们该怎么处理 |
| --- | --- | --- | --- |
| **有 TEE + Google 根** | Pixel 6 | 5 张链，`Verified`，根是 `Key Attestation CA1` | **可判可信**（验签后） |
| **无 keystore 实现** | MI 8（`ro.hardware.keystore` 为空） | `ProviderException: Failed to generate attestation certificate chain`，**连证书链都生成不出来** | **必须落 gap，不能判红** |
| **有软件 keystore** | 雷电 | 3 张链，`Unverified`，根是 `Software Attestation Root` | **强信号**，但要和上面两种区分 |

**关键结论：`ro.hardware.keystore` 为空基本等于 attestation 不可用。** 这可以作为**采集前的前置判断**——先读这个属性，为空就直接落 gap，不用浪费时间尝试生成密钥。

这也意味着：**attestation 不能当「通用判据」用**。小米、部分国产 ROM、老设备都可能拿不到。它只能做「**有则加分，无则落 gap**」的**单向证据**——不能因为拿不到就判可疑，否则会把大量正常国产机判成可疑。

另外注意 **MI 8 的 `verifiedbootstate` 属性是 `green`**，但 attestation 拿不到。如果我们只读属性，会以为这台设备启动完整性正常；实际是**根本无法独立验证**。这正是「未知被渲染成干净」的又一个实例。

### 这条实测证据为什么是决定性的
| **Pixel 6**（伪装成三星 SM-S911B） | **5** | 有 | **`Verified`** | `C=US,O=Google LLC,OU=Android,CN=Key Attestation CA1` |
| **雷电模拟器** | **3** | 有 | **`Unverified`** | `CN=Android Keystore Software Attestation Root,OU=Android,O=Google\, Inc.,...` |
| MI 8 | — | — | — | **未验证**（屏幕睡眠，UI 采集触发不了） |

原始日志：

```
Pixel 6:  I SigMarkAttest: ok chain=5 ext=true vbs=Verified root=C=US,O=Google LLC,OU=Android,CN=Key Attestation CA1
雷电:     I SigMarkAttest: ok chain=3 ext=true vbs=Unverified root=CN=Android Keystore Software Attestation Root,...
```

### 这条实测证据为什么是决定性的

**根证书的 CN 直接说穿了真相**：

- Pixel 6 → `Key Attestation CA1`（Google 硬件认证根，由 Titan M2 签名）
- 雷电 → `Android Keystore **Software** Attestation Root`（软件根，没有 TEE）

这不是「模拟器通常会怎样」的推断，是**两条完全不同的证书链**。要伪造 Pixel 6 那一条，得伪造 Google 的签名——这不是改属性、刷 Magisk 能做的事。

而且注意：**雷电也有 `ext=true`、也能解出 `verifiedBootState=Unverified`**。所以「能拿到证书链」本身**不是**判据——判据必须是**根证书是谁 + `verifiedBootState` 的值**。这一点如果没实测就会写错：只看 `hasAttestationExtension` 会把雷电判成「有认证」，方向反了。

### 顺带发现：Pixel 6 的伪装没被 attestation 掩盖

Pixel 6 当前被伪装成 `SM-S911B` / `dm1q` / `sm8550`，但 attestation 证书里 `verifiedBootState=Verified`、根是 Google 硬件根——**伪装层碰不到证书链**。这正是我们要的性质：属性能骗人，证书不能。

同时它给了个交叉校验点：`attestationApplicationId` 里会带**调用方包名与签名摘要**。如果哪天有 App 试图伪造报告，这一项能让服务端确认「确实是 `com.sigmark.app` 在问」。

---

## 二、值得借鉴的思路

### 2.1 Play Integrity API 的「verdict 分级」思路

[Play Integrity](https://developer.android.com/google/play/integrity) 的返回不是「真/假」，而是一组 verdict 标签：`MEETS_DEVICE_INTEGRITY`、`MEETS_BASIC_INTEGRITY`、`MEETS_STRONG_INTEGRITY`，加上 `deviceRecognitionVerdict`、`appIntegrity`、`accountDetails`。

**值得借鉴的是它的分层**：`BASIC` 只要求「没被 root」，`DEVICE` 要求「通过 Play 认证的设备」，`STRONG` 要求「近期有安全更新」。三级不是「分数高低」，而是**「证明了什么」**。

我们现在的 `A/B/C/D` 是**分数分档**，含义是「有多可疑」。这两者可以并存，而且**我们应该补一个「证明了什么」的维度**：

| 我们现在答的 | 用户真正想问的 |
| --- | --- |
| 这份报告 56 分，D 档 | **这台设备是不是真的？** |
| 命中 3 条扣分 | **哪几条是「设备自己说的」，哪几条是「硬件证明的」？** |

**具体建议**：在报告的 `score` 之外加一个 `evidenceTier` 字段：
- `SELF_REPORTED`：全部证据来自属性/文件（当前所有报告都是这一级）
- `PARTIALLY_ATTESTED`：有硬件证明且与自述一致
- `ATTESTED`：有硬件证明且签名链验证通过

这个字段比分数更能回答「我能信到什么程度」。

### 2.2 SensorID 论文：传感器校准指纹

[SensorID（USENIX Security 2017）](https://lists.w3.org/Archives/Public/public-device-apis-log/2020Feb/0018.html) 的核心发现：**加速度计和陀螺仪的出厂校准误差是每台设备唯一的**，可以在不申请任何权限的情况下提取出稳定的设备指纹。W3C 的 Devices and Sensors WG 讨论过是否要在 Generic Sensor API 里防范这个（[会议纪要](https://www.w3.org/2023/09/14-dap-minutes.html)）。

这条在 [roadmap.md](roadmap.md) 路线 1 已经列了，但**调研后发现它的价值被低估了**：

- 它是**唯一一条不需要任何权限、且物理上无法伪造**的指纹（要伪造得物理拆机换传感器）
- 它**不受任何 `setprop` / Magisk 影响**
- 代价是：需要采集原始传感器数据并做校准拟合，计算量不小；而且**同型号设备可能校准值相近**，需要实测确认区分度

**但有个关键限制**：它的用途是「识别同一台设备」（重识别），不是「判断真假」。模拟器的传感器数据通常是合成的（全零或理想值），这**恰好能当虚拟化信号**——比 SensorID 原论文的用途更直接。

### 2.3 `DeviceWarLock` 这类开源项目的结构参考

搜到两个中文开源项目：[DeviceWarLock](https://github.com/imxiaoc996/DeviceWarLock)（设备指纹采集 + 安全检测）、[RiskEngine](https://zhuanlan.zhihu.com/p/2036148602196714954)（设备指纹与风险监测 SDK）。

**没有读源码**（抓取被拦），但从 [DeepWiki 的目录](https://deepwiki.com/imxiaoc996/DeviceWarLock/5.3-native-detection) 看，它把检测分成了 `Native Detection`、`Bootloader` 等模块，并有独立的 `EVIDENCE.md` 记录证据。

**值得借鉴的只有一点**：它们把「证据」和「结论」显式分开，每类检测有独立的证据文档。我们已经在做这件事（`basis` + `undetermined`），**结构上不比它们差**。

**不建议抄**：这类项目的判据通常是硬编码黑名单（包名列表、文件路径列表），和我们的「交叉校验 + 落 gap」思路不同，抄过来会破坏我们现有的「必须说不知道」原则。

---

## 三、明确不该抄的

| 技术 | 为什么不抄 |
| --- | --- |
| **Play Integrity API 本身** | 需要 GMS + Google Cloud 项目 + 联网。我们的场景是内网 LAN 采集（`AGENTS.md` 第 6 条：默认本地采集、无后台上传），引入它就是引入外部依赖。**但它的 verdict 分层思路可以借鉴**（见 2.1） |
| **SafetyNet Attestation** | 已被 Play Integrity 取代，Google 已停止服务。不要在新代码里用 |
| **硬编码模拟器特征黑名单**（如 `goldfish`、`ranchu`、`Genymotion` 文件路径列表） | 这是我们一直在避免的做法。黑名单的问题是「漏一个就全漏」，而且会误伤自定义 ROM。我们用的是「矛盾检测」，更贵但更稳 |
| **FingerprintJS 这类浏览器指纹** | 场景不对。那是 Web 端，我们是 Android 原生 |
| **`dumpsys` / `getprop` 全量抓取** | 违反 `AGENTS.md` 第 3 条（不以特权上下文读数冒充 App 可获得的值） |

---

## 四、我们做得已经比常见方案更对的地方

调研中确认的，不是自夸，是**避免下次有人提议改成「主流做法」**：

| 我们的做法 | 常见开源做法 | 为什么我们更对 |
| --- | --- | --- |
| 判定不出结论时落 `undetermined`，7 种 reason | 直接返回 `false` / `safe` | 「读不到」和「没问题」被区分开了。这是本仓库最重要的一条设计 |
| 一因一果（R2），同一证据不重复计费 | 每条规则独立加分 | 避免「一个 root 命中 10 条规则扣 200 分」的荒谬结果 |
| coverage 低于 0.5 时该轴不出版分数 | 一律出版分数 | 证据不足时不假装有结论 |
| 五条虚拟化通道各自独立、先到先得 | 单条 `isEmulator()` 布尔 | 擦掉一条还有四条，且擦除行为本身留痕（本轮实测验证） |

---

## 五、优先级建议

| 优先级 | 事项 | 理由 |
| --- | --- | --- |
| **P0** | Key Attestation 第一段（只采不验签，做交叉比对） | 唯一能补上「非自述证据」的空白，且不需要新依赖 |
| **P1** | 报告加 `evidenceTier` 字段（借鉴 Play Integrity 分层） | 比分数更能回答「能信到什么程度」 |
| **P1** | 在 Pixel 6 上实测 `setAttestationChallenge` 能否拿到证书链 | 决定 P0 是否可行，成本极低（一个 adb 命令级别的验证） |
| **P2** | SensorID 式传感器校准指纹 | 价值高但计算量大，且需要多台同型号设备验证区分度 |
| **P2** | Key Attestation 第二段（完整验签） | 工作量大，无 GMS 设备落 gap 的策略要先想清楚 |

---

## 六、这次调研本身的方法论问题

1. **网络抓取被 DNS 拦截**，只能读搜索摘要。所有涉及具体 API 行为的结论，我都在本机用 `adb` 复核了（三台设备的 `verifiedbootstate` / `vbmeta.device_state` / `flash.locked`），但**没有读到任何一份官方文档原文**。引用链接里的具体字段名可能有误，实施前必须逐条核对。
2. **没读任何开源项目源码**。对 `DeviceWarLock` / `RiskEngine` 的评价基于目录结构和搜索摘要，**不足以支撑「它们做得不好」的判断**。上面写的是「不建议抄它们的判据风格」，不是「它们不好」。
3. **Key Attestation 已在 Pixel 6 和雷电上实测**（见 §一「实测结果」），**MI 8 未测**（屏幕睡眠唤不醒，UI 采集触发不了）。所以「真机都能拿到硬件根」这个结论目前只有 1 台真机支撑。
