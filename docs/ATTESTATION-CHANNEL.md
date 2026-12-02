# 硬件证明（TEE）通道：验证器、换根事故与信任锚

这份文档记录一件事：**为什么 TEE 通道一开始恒为 `unread`，以及为什么会验不过**。
两件事都已修，但结论里有几条必须记住的边界。

## 一、链长什么样（真机，Pixel 6 / Android 14）

5 张证书，全部 ECDSA：

| # | Subject | Issuer | 自签 |
| --- | --- | --- | --- |
| 0 | `CN=Android Keystore Key` | `CN=fab2f4ed…,O=TEE` | 否 |
| 1 | `CN=fab2f4ed…,O=TEE`（批次密钥，短命） | `CN=Droid CA3,O=Google LLC` | 否 |
| 2 | `CN=Droid CA3,O=Google LLC` | `CN=Droid CA2,O=Google LLC` | 否 |
| 3 | `CN=Droid CA2,O=Google LLC` | `CN=Key Attestation CA1,OU=Android,O=Google LLC,C=US` | 否 |
| 4 | `CN=Key Attestation CA1,…` | 同左 | **是** |

第 4 张就是信任根。它的 SHA-256 指纹是
`6d9db4ce6c5c0b293166d08986e05774a8776ceb525d9e4329520de12ba4bcc0`。

## 二、事故：Google 换了根，我们只认旧的

我们内置的锚 `attestationGoogleRootCABase64` 是 **RSA-4096**（`GOOGLE_ROOT_CA_PUB_KEY`，
来自 `google/android-key-attestation`）。而真机链的顶端是 **ECDSA P-384**。

这是 Google 在 RKP（Remote Key Provisioning）迁移里做的事：把每条 Android
key-attestation 链顶端的证书从 RSA 换成 ECDSA P-384，新根叫 `Key Attestation CA1`。
见 [Android 官方 key attestation 文档](https://developer.android.com/privacy-and-security/security-key-attestation?hl=en)、
[换根说明](https://protectt.ai/blog/android-key-attestation-root-certificate-rotation) 与
[SimpleWebAuthn 的同一个坑](https://github.com/MasterKale/SimpleWebAuthn/issues/816)。

后果：**所有现代手机都会被判 `ROOT_NOT_GOOGLE`**。这不是「设备可疑」，是「我们的锚过期了」。
这两种失败必须能分开，否则一条过期的信任配置会伪装成安全结论 —— 那比没有验证更危险。

### 修法（两条，缺一不可）

1. **锚类型泛化**：`verifyAttestationSignatureWithKey` 接受 `crypto.PublicKey`，
   按实际类型设 `PublicKeyAlgorithm`（RSA / ECDSA / Ed25519）。
   一律写 RSA 会让 ECDSA 根的验签永远失败，而失败原因看起来像「根不对」。
2. **支持外部锚**：`SIGMARK_ATTESTATION_EXTRA_ROOTS`，逗号分隔的 base64 PKIX 公钥。

**不从设备链里提取根**。那等于「设备说自己是根就信它」，把验证器变成橡皮章。
运营者必须自己从 Google 官方渠道取根后钉进来。

### 验证（真机样本，可复现）

```
注入 ECDSA 根后：
  Trusted=true  RootKind=GOOGLE_HARDWARE
  SecurityLevel=TRUSTED_ENVIRONMENT  BootState=UNVERIFIED
  ChallengeChecked=true
```

三个测试钉住这条线：

- `TestEmbeddedGoogleAnchor`：内置锚是 RSA-4096、PKIX 可解析、与验证器用的是同一把；
- `TestRealDeviceChainVerifies`：**不**注入外部锚时必须失败在 root / `ROOT_NOT_GOOGLE`
  （这条断言记录「默认配置已过期」这个事实，而不是把它悄悄放过）；
- `TestRealChainVerifiesUnderPinnedEcdsaRoot`：注入后必须验过，且 `ChallengeChecked=true`。

## 三、`BootState=UNVERIFIED` 是红方的痕迹

链验过了，但证书里写的 boot state 是 **UNVERIFIED**，不是 `Verified`。

对照探针日志（`SigMarkAttest: vbs=Verified`）：设备**自己解析**出来的 boot state 是 Verified，
而**链里**写的是 UNVERIFIED。两者矛盾 —— 这正是 `ATTESTATION_CONFLICT` 规则要抓的形状：
`ro.boot.verifiedbootstate` 说绿，TEE 签的证书说未验证。

所以这台自定义 ROM 的 bootloader 状态**被属性层改写过**，而 TEE 没被改。
这是一条真实的红方痕迹，不是我们的 bug。

## 四、边界：对谁硬，对谁不硬

| 对手 | TEE 通道的强度 |
| --- | --- |
| 用户空间改机工具（改 `Build.*`、属性、`Settings`） | **很硬**：碰不到安全世界 |
| 别人的设备（抄一条链来冒用） | **很硬**：挑战值比对会把它判成 `Unbound` |
| **被测者自己控制整份 ROM** | **不硬**：谁写 ROM，谁就能换掉 KeyMint 与证书链 |

第三条必须写在文档里，否则这条通道会被读成「证明机器是真的」。它证明的是
「这套 ROM 的 KeyMint 对这份挑战值签了这些内容」，仅此而已。

## 五、还没做的

1. **吊销检查**：`RevocationStatus` 恒为 `NOT_CHECKED`。要做需要拉 Google 的吊销列表，
   而部署环境默认没有出站网络。
2. **把官方 ECDSA 根内置进二进制**：目前靠 `SIGMARK_ATTESTATION_EXTRA_ROOTS` 手工钉。
   内置需要拿到官方字节（本轮网络被 SSRF 策略拦下，取不到），拿到后应替换掉环境变量这条路。
3. **挑战值来源**：现在是客户端随机生成。真正的绑定需要服务端下发挑战值并在上传时校验，
   否则「链属于这次采集」只对客户端诚实。

---

## 六、官方根已内置：软肋消掉了

上一轮把新根钉进了 `SIGMARK_ATTESTATION_EXTRA_ROOTS`，但那个值**是从本机真机链顶端抄的**。
链路能跑通，可「为什么信这个根」这一步的答案是「信这台手机一次」——这是整条结论唯一的软肋。

现在两个官方根都内置进了二进制：

| 根 | 算法 | Subject | 证书有效期 |
| --- | --- | --- | --- |
| 旧根 | RSA-4096 | `SERIALNUMBER=f92009e853b6b045` | 2042-03-15 |
| 新根 | ECDSA P-384 | `CN=Key Attestation CA1,OU=Android,O=Google LLC,C=US` | 2035-07-15 |

来源：`google/android-keyattestation` 的 `roots.json`（Android 团队发给验证器用的同一份文件），
用 `x509.MarshalPKIXPublicKey` 转换，**不手抄 PEM**——手抄会被换行与截断弄坏，而坏掉的锚
在运行时只表现为「所有链都验不过」，看起来像设备问题。

### 一次有价值的交叉验证

官方 `roots.json` 里 ECDSA 根的公钥，与那台 Pixel 6 递来的链顶端那张自签根的公钥
**逐字节一致**（都是 160 字符 base64）。

这意味着两件事：设备没有伪造根（红方没动 TEE）；我们之前「从设备抄根」抄到的确实是官方根。
但**抄对了不等于方法对**——方法对是指「根来自 Google 而不是来自被测设备」。

### 决定性验证

把 `SIGMARK_ATTESTATION_EXTRA_ROOTS` 从 `.env` 里**删掉**、只靠内置根重启，同一份报告仍是：

```
evidenceTier: ATTESTED「含已验签的硬件证据」
```

这是唯一能证明「软肋真的消掉了」的验证方式：如果还依赖手工值，删掉之后必然退回
`PARTIALLY_ATTESTED`。

## 七、老手机怎么办：两个根必须同时认

这是本轮最重要的一条工程判断，也是用户提出的问题：**不能要求一台几年前上市的手机去用最新的根。**

Google 换根（RKP 迁移）不是「旧的作废」，而是「两代并存」：

| 设备出厂时间 | 链顶端 | 认哪个根 |
| --- | --- | --- |
| 换根之前（老设备） | RSA-4096 旧根 | 旧根 |
| 换根之后（新设备） | ECDSA P-384 `Key Attestation CA1` | 新根 |

所以验证器**必须同时内置两个**。只认新的，会把所有老设备判成可疑；只认旧的（我们之前的
状态），会把所有新设备判成可疑。两种都是**把配置问题伪装成安全结论**——这比没有验证更危险，
因为它会让人做出错误的处置。

代码里的落实方式：`attestationAnchorMatches` 依次试 RSA 内置根、ECDSA 内置根、外部锚，
任一验过即 `GOOGLE_HARDWARE`。**根证书的有效期不是判断依据**：根天生是长期证书
（2042 / 2035），用它「够不够新」来决定信不信，是把两件事搞混了。

---

## 八、服务端下发挑战值（已实现，但有一处未验证）

### 做了什么

GET /api/admin/attestation/challenge 生成并落库一个一次性挑战值：

| 项 | 值 |
| --- | --- |
| 长度 | 32 字节随机数，base64 后 44 字符 |
| 寿命 | 10 分钟 |
| 一次性 | consumed_at 非空即失效 |
| 存储 | PostgreSQL ttestation_challenges 表（不是内存） |

三条设计约束：

1. **一次性**：可重复使用等于可重放——录下一次合法的链，之后反复提交都能过。
2. **有寿命**：没有寿命的挑战值会在库里越积越多，且一条几个月前泄露的链永远可用。
3. **落库而非内存**：容器重启会让内存里的挑战值静默失效，表现成「明明刚领的挑战值被判无效」，
   那是最难查的一类问题。

消费用一条 UPDATE ... RETURNING 完成「检查 + 标记已用」，避免 SELECT 再 UPDATE 的竞态：
两个并发请求拿同一个挑战值时，只有一个能拿到行。

### 三种失败必须能分开

consumeAttestationChallenge 返回的原因区分：

- 未提交挑战值 —— 客户端没接这条通道
- 这个挑战值不是服务端下发的 —— 伪造或来自别的部署
- 这个挑战值已经被用过（一次性，防重放） —— 重放
- 这个挑战值已过期 —— 时钟不对或超时

因为这三者指向完全不同的故障，压成一个 invalid 等于让排查靠猜。

### 一处必须写明的未验证

**上传路径的端到端验证没做成。** 我用库里导出的真机报告回放时，
服务端稳定返回 400 invalid_report，而同一份报告在 Go 单测里 alid() 返回 true。
两者不一致的原因没有查清——回放脚本缺了什么、或服务端与本地在某个字段上有分歧，都不确定。

因此现在的状态是：

| 项 | 状态 |
| --- | --- |
| 挑战值领取 | ✅ 线上验证通过（44 字符、10 分钟、两次领取不同值） |
| 一次性 / 过期 / 伪造 的判定逻辑 | ✅ 单测覆盖（连库部分在无 DB 时跳过） |
| 上传时校验挑战值 | ⚠️ **代码已接在 storeReport 之前，但端到端未验证** |
| 伪造挑战值被拒 | ⚠️ 未验证（回放脚本本身就先被 invalid_report 拒了） |

**下一步**：用真机 App（字段集 31）走一次完整流程——领挑战值 → 采集 → 上传，
看它是否通过；再用同一个挑战值重发一次，确认被拒。这比任何脚本回放都可靠。
