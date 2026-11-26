# 逐 UID 分裂：为什么 `adb shell` 和 App 读到不同的值

## 一、现象

同一台 Pixel 6，同一条 `getprop`，两个 UID 读出两台不同的机器：

```
$ adb shell getprop ro.product.model
Pixel 6

$ adb shell run-as com.sigmark.app getprop ro.product.model
SM-S928B
```

`adb shell` 是 uid 2000（`shell`），App 是 uid 10xxx（应用沙箱）。伪装层**只对应用 UID 生效**。

## 二、这不是 Android 的行为，是改机层的行为

Android 本身没有「按 UID 返回不同属性」的机制。`__system_property_get` 读的是共享内存区，对所有进程返回同一份数据。要做到按 UID 分裂，必须**在进程内 hook**：

| 实现方式 | 作用点 | 典型工具 |
| --- | --- | --- |
| `libc` 的 `__system_property_get` / `__system_property_find` hook | 进程内函数调用 | Xposed / LSPosed 模块 |
| `Build` 类的静态字段替换 | Java 层反射 | 改机 App |
| `Runtime.exec("getprop")` 的返回值 hook | 子进程输出 | 较粗糙的实现 |

三种方式都**只在被注入的进程里生效**。`adb shell` 启动的 `getprop` 是干净进程，没有被注入，所以读到真值。

### 边界条件（实测确认）

1. **只在被改装的设备上分裂。** 未改装的 MI 8，`shell` 与 `run-as` 读到的属性**完全一致**（`ro.boot.hardware.sku` 两边都读空，因为该键根本不存在）。所以分裂本身是伪装层的指纹，不是 Android 的常态。

2. **分裂的范围取决于 hook 的覆盖度。** 三星伪装实测中，18 个关键属性有 13 个分裂，5 个不分裂。不分裂的包括 `ro.product.locale`、`ro.product.cpu.abi`、`ro.build.version.sdk`、`ro.build.version.security_patch`、`ro.build.tags`——伪装层选择沿用真机值。

3. **`ro.debuggable` / `ro.secure` 在 App 侧读空。** 这不是 `RESTRICTED`，是键不存在。说明伪装层替换了属性源，连键的可见性都改了。

## 三、对产品的三条硬约束

### 约束 1：产品只认 App 视角，不认 adb

`docs/AGENTS.md` 第 3 条已经写明：「普通应用被系统拒绝时记录 `RESTRICTED`，不以 ADB shell 或特权上下文读数冒充 App 可获得的值。」

这条不是洁癖。如果产品拿 `adb shell` 的值当证据：
- 在改装机上会读到**真值**，从而**漏判**（因为伪装层不作用于 shell）
- 在未改装机上读到和 App 一样的值，没有额外信息
- 结论：shell 视角在改装机上是**负资产**，它让攻击者更容易通过检测

### 约束 2：不能拿「两个 UID 一致」当「没改装」的证明

反例：`ro.product.locale` 两边都是 `en-US`。这不代表没伪装，只代表伪装层没动这个键。

正确表述：**「被改装的设备上，属性按 UID 改写；未改装设备上两个 UID 一致。」** 前半句是充要条件，后半句只是必要条件——不能反推。

### 约束 3：判据要问「内核和属性是否一致」，不是「属性是否符合某个白名单」

因为属性层整体可被改写，白名单比对必然失效（攻击者改一个值就能绕过）。而内核层不在 hook 范围内（见 [`blind-spots.md`](blind-spots.md)），所以**跨层一致性**才是可靠的判据。

## 四、实测数据（2026-11-26，三星伪装）

| 属性 | shell | app | 分裂 |
| --- | --- | --- | --- |
| `ro.product.brand` | `google` | `samsung` | 是 |
| `ro.product.model` | `Pixel 6` | `SM-S928B` | 是 |
| `ro.product.device` | `oriole` | `e3q` | 是 |
| `ro.build.fingerprint` | `google/oriole/...` | `samsung/e3qxeea/...` | 是 |
| `ro.board.platform` | `gs101` | `pineapple` | 是 |
| `ro.boot.hardware` | `oriole` | `qcom` | 是 |
| `ro.boot.hardware.sku` | `GR1YH` | `SM-S928B` | 是 |
| `ro.build.date` | `CST 2026` | `UTC 2024` | 是 |
| `ro.debuggable` | `0` | （空） | 是 |
| `ro.secure` | `1` | （空） | 是 |
| `ro.product.locale` | `en-US` | `en-US` | 否 |
| `ro.product.cpu.abi` | `arm64-v8a` | `arm64-v8a` | 否 |
| `ro.build.version.sdk` | `34` | `34` | 否 |
| `ro.build.version.security_patch` | `2026-07-05` | `2026-07-05` | 否 |
| `ro.build.tags` | `release-keys` | `release-keys` | 否 |

完整表格见 [`pixel6-samsung-disguise.md`](pixel6-samsung-disguise.md) 第二节。

## 五、一个产品化推论：我们能不能主动检测分裂？

**不能，App 做不到。** 因为 App 只能看到自己视角的值，看不到 shell 视角的值。要检测分裂，App 必须能读到「另一个 UID 下的同一属性」，这在沙箱模型下不可能。

**但可以间接推断**：如果属性值之间**自相矛盾**（比如 `ro.board.platform = pineapple` 但 `MemTotal` 只有 7.44 GiB），那不需要知道分裂也能判定伪装。这正是当前 `hardware_declaration_conflict` 的做法——**不检测分裂，检测矛盾**。

这是一个重要的设计取舍：检测分裂需要跨 UID 能力（我们没有），检测矛盾只需要自洽性校验（我们有）。

## 六、复现命令

```bash
DEVICE=35241FDF6S1P3K
for p in ro.product.brand ro.product.model ro.board.platform \
         ro.boot.hardware ro.build.date ro.debuggable; do
  printf '%-28s shell=[%s] app=[%s]\n' "$p" \
    "$(adb -s $DEVICE shell getprop $p | tr -d '\r')" \
    "$(adb -s $DEVICE shell run-as com.sigmark.app getprop $p | tr -d '\r')"
done
```

## 七、与其他文档的关系

- 主案例：[`pixel6-samsung-disguise.md`](pixel6-samsung-disguise.md)
- 内核通道：[`blind-spots.md`](blind-spots.md)
- 第一版观察（小米时期）：[`../DEVICE-DISGUISE-SURFACE.md`](../DEVICE-DISGUISE-SURFACE.md) 第一节
