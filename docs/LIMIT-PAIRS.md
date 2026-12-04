# 长度上限对照表（唯一真相）

> 这张表是**唯一真相**。Go 的 `TestProtocolLimitsArePinned` 与 Kotlin 的
> `LanFieldLimitTest` 都对着它断。改任何一侧的数字，必须同时改这里和另一侧。

## 为什么需要跨语言钉住

Go 的常量与 Kotlin 的常量在编译期互不可见。而这个仓库已经有**两次**因为两侧不一致
在真机上失败：

| 日期 | 字段 | 事故 |
| --- | --- | --- |
| 2026-12-02 | `attestationChain` | Android 按统一 512 截断，半截 DER 被上游判成「链是假的」 |
| 2026-12-04 | `fileIntegrity` | Android 按统一 512 截断，后半截路径断在中间 → `invalid_report` |

第二次是第一次的翻版，中间隔了两周，而且 AGENTS.md 第 11 条已经写过这条规则。
**「记得」不管用，只有成对的数字能管住。**

更糟的是第三次：第二次的修法把 512 改成 **2048**，而 Go 侧是 **4096** ——
仍然小，仍然危险，只是把触发阈值挪远了。真机载荷当时 550 字符，所以看不出问题。

## 表

| 线上字段 | Go 常量 | Android 常量 | 值 | 说明 |
| --- | --- | --- | --- | --- |
| `attestationChain` | `attestationChainMaxLen` | `lanAttestationChainLimit` | **12288** | 证书链 base64 |
| `attestationChallenge` | `attestationChallengeMaxLen` | （通用 512） | **512** | 挑战值 |
| `kernelProvenance` | `kernelProvenanceMaxLen` | `lanKernelProvenanceLimit` | **1024** | 内核伪文件身份，8 段 |
| `selinuxVendorEvidence` | `selinuxVendorMaxLen` | （通用 512） | **512** | 策略厂商指纹，12 个 token |
| `fileIntegrity` | `fileIntegrityMaxLen` | `lanFileIntegrityLimit` | **4096** | 文件长度交叉校验，两段式 |
| 其它全部 | `textValid(..., 512)` | 通用 512 | **512** | — |

## 不变量

```
Android 上限 >= Go 上限
```

**Android 更小是危险方向**：它会把 Go 本来愿意接受的合法值截断，截断后形状不合法，
整份报告被 400 拒收。Android 更大则只是允许一个 Go 会拒的值上传（Go 会明确回
`invalid_report` + `firstInvalid`），可诊断。

## 改法

1. 改 Go 常量；
2. 改 Kotlin 常量；
3. 改本表；
4. 改 `backend/cmd/sigmark/limit_pairs_test.go` 的 `want` 表；
5. 改 `app/src/test/java/com/sigmark/app/lan/LanFieldLimitTest.kt` 的断言；
6. 至少一条测试要用**接近上限的真实形状**去撞，而不是「今天恰好装得下」。

第 6 步漏掉的后果：测试全绿，真机报错。这是 2026-12-04 那次的直接成因 ——
当时的测试只断言「512 不够用」，没断言「新的那个数够用」。

## 附带：形状校验也必须存在

只有长度上限时，任何在这长度以内的一串字符都算合法，包括全是垃圾。
所以每条特殊字段除了上限，还必须有一个正则/解析校验：

| 字段 | 形状校验 |
| --- | --- |
| `attestationChain` | `attestationChainB64`（base64 字符集） |
| `kernelProvenance` | `kernelProvenanceWire`（`path|8段十六进制`，`;` 分隔，最多 8 组） |
| `fileIntegrity` | `fileIntegrityWire`（`sizes=…` + 可选 `#domain=…`，路径必须绝对） |
| `selinuxVendorEvidence` | `selinuxVendorWireValid`（正则 + 拒绝重复 token） |

守卫：`TestEverySpecialFieldHasAShapeCheck`（正样本必须过、坏样本必须拒）。
