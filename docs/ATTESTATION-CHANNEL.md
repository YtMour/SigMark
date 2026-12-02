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
