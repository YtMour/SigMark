# 自定义 ROM 的验收闭环：采集、`sigmark romcheck` 与迭代对比

> 对象：正在优化自定义 Android ROM 的团队。
> 工具：`sigmark.exe romcheck`（实现见 `backend/cmd/sigmark/rom_diagnose.go`），
> 输出格式版本 `sigmark-romcheck/1`。
> 字段语义一律以本仓库代码为准：`field_dictionary.go`（字段字典与 group/key）、
> `device_profile.go`（画像标签用到哪些键）、`score.go`（判定与 `DECISIVE_*`）、
> `hardware_facts.go`（SoC / 核集 / 算力与预留内存）。
> 本文按字段集 **29**（`latestFieldSet = 29`，词典 `sigmark-lan-fields/20`）写；
> 字段集升级时以代码常量为准，不要以本文的版本号为准备忘。

---

## 0. 这份文档解决什么

一轮 ROM 改动之后，团队通常只能问「分数变了没有」。那太晚，也太粗。本文让下面三个问题
在**不连后台**的情况下就能回答：

1. 这版 ROM 到底暴露了多少条通道（`AVAILABLE`），哪些被系统拒绝（`RESTRICTED`），
   哪些这份报告根本没有（`NOT_ARCHIVED`）。
2. 哪些通道是「改 ROM 就能改」的声明面，哪些是内核/硬件写的实测通道——
   两者的关系决定了「美化」会不会让报告自相矛盾。
3. 一轮改动前后，哪些通道从不可用变成可用，哪些反而掉了。

边界先说清楚：`romcheck` **不算分、不给 band、不给画像标签**。它读的是一份报告，
回答的是「这份报告里有什么」。分数与结论要回后台看（见 §3.4）。

---

## 1. 采集前

### 1.1 装哪个 APK

- 用**与管理端字段集对齐的内网 Debug 包**：当前要求 `fieldSetVersion = 29`
  （`latestFieldSet`）。下载入口是后台的 `GET /downloads/sigmark.apk`，或管理端
  「构建中心」里已发布的那一版。装完核对包名、`versionName` 与 SHA-256。
- **字段集要求**：字段集 29 定义了 **240 条固定通道**，单份报告最多
  `maxFieldsFor(29) = 264` 条（240 固定 + 最多 24 条动态 `system.partition_*`）。
  字段集 < 26 的报告，环境维度无法判定（`system.bootQemu` 自 26 起才归档）；
  < 24 的报告，后台**一律不出结论**（`field_set_too_old`）。
- 怎么当场确认装对了：App 里「查看上传参数」，看 `schemaVersion: 4`、
  `fieldSetVersion: 29`、`collectorVersion` 是 `x.y.z` 三段式。只要不是 29，先换包，
  别开始采。

### 1.2 硬规则：不要用 root / adb shell 冒充 App 读数

这是本仓库的硬规则（`AGENTS.md` §3，实测依据见 `docs/FIELD-CHANNEL-AUDIT.md`）：

- 普通应用被系统拒绝时，报告记 `RESTRICTED`；**不得**以 ADB shell、root 或其他特权
  上下文的读数冒充「App 能拿到的值」。
- `adb shell run-as` 都只是近似：它的 SELinux 域是 `u:r:runas_app:s0`，真实应用是
  `u:r:untrusted_app:s0`，读权限多数相同但不保证一致。
- 所以：`RESTRICTED` 是**结果**，不是缺陷。想让某条通道可读，去改 ROM 的策略/API 分级
  或换等价接口（§4.1），不要拿特权读数把它「补齐」。

### 1.3 把采集条件钉住

同一轮对比里，下面这些条件必须一致，否则两次采样的差异不是 ROM 改动的效果：

- 采样方案 `environment.capturePlan`（`standard / full / rom / network / usb / gnss`）。
  实验通道只有对应方案才采：`network.check*`、`runtime.usb*`、`system.gnssCheck*`。
- 权限状态：电话权限、定位精度、定位开关（`environment.capture*` 四个字段会如实记录）。
- 网络类型（wifi/蜂窝）与是否插卡——会改变 `network.*`、`cellular.*` 的可用性。
- 同一台机器、同一份 ROM 版本；改前一份、改后一份。

### 1.4 采集前检查表

- [ ] APK 的 `fieldSetVersion = 29`（至少 ≥ 26；< 24 后台不出结论）
- [ ] 没有 root、没有用 adb shell 读数代替 App 读数
- [ ] 记录本轮采样方案（`capturePlan`），前后两次保持一致
- [ ] 记录电话/定位权限状态，避免把权限变化当成 ROM 变化
- [ ] 上一版报告 JSON 已存好（对比基线），文件名带 ROM 版本与时间

---

## 2. 采集中：什么叫「一份有效报告」

在 App 里点「整体获取」保存本次采样。判断有效性看这五条，全部能在 `romcheck` 输出里看到：

1. **字段集对**：头部「字段集」是 `29 / 本二进制 29`，没有出现「未携带」或「比本二进制新」。
2. **结论闸门开**：输出末尾「字段集闸门 → 结论闸门：字段集 ≥ 24」。
   若关闭，这份报告回后台也只会得到 `band="?"`。
3. **可用通道数不掉**：和你自己上一版比，`AVAILABLE` 数量不应明显下降。
   掉了就是采集面变小（权限、方案、字段集、策略收紧），不是「ROM 变干净」。
4. **`RESTRICTED` 集合稳定**：正常机器上通常就是固定那几条（例如 SELinux 实时模式节点、
   个别电池驱动温度）。`RESTRICTED` 突然变多，先查策略，不要先怀疑硬件。
5. **`NOT_ARCHIVED` 能解释**：缺的应当是采样方案之外的实验通道，或字段集/App 更旧；
   如果 `system.*` 身份通道成片缺失，先确认包和字段集（§4.2）。

反直觉但重要：**有效报告不等于「全部 AVAILABLE」**。全绿通常意味着采集面被绕过、
字段集被改写，或 App 不是正常安装的——这比一条 `RESTRICTED` 更值得查。

> 注意：`romcheck` 只做诊断，**不重放上传契约的校验**。它能读的报告，后台仍可能以
> `invalid_report` / `field_set_ahead` 等 400 拒绝。能读 ≠ 一定收得下（§4.4）。

---

## 3. 采集后：怎么用 `romcheck`

### 3.1 先拿到能喂给它的 JSON

`romcheck` 只读本地文件，两种形状都吃：

| 形状 | 顶层 | 从哪里来 |
| --- | --- | --- |
| 上传契约本体 | `schemaVersion / fieldSetVersion / parameters / ...` | 上传流水线保存的请求体；自有工具链导出的报告正文 |
| 后台详情形状 | `{"report": { ... }}`（可带 `id/batch/receivedAt`） | 后台报告导出 ZIP 里的每个 `reports/<id>.json` |

- **后台报告导出**：管理端 `POST /api/admin/reports/export`（需要管理鉴权与
  `X-SigMark-Admin: 1`）拿到 ZIP，解出来的每个文件都是详情形状，**可以直接喂**。
- **不要**拿 App 首页「导出」保存的文件：那是 App 的本机快照（顶层是
  `sections/items`），不是上传契约。`romcheck` 会明确告诉你这一点并以退出码 3 结束——
  它不会把 0 参数当成「这颗 ROM 什么都没暴露」。

### 3.2 命令

```text
sigmark.exe romcheck --report <报告JSON文件>
type report.json | sigmark.exe romcheck --stdin
sigmark.exe romcheck --report <报告JSON文件> --json
```

- 退出码：`0` 正常；`2` 参数用法错；`3` 读不到/不是可识别的报告。
- `--json` 字段名稳定（脚本用），并且**保留完整参数值**；人类可读表只截断到 48 字符。
- 只读本地文件：不发网络请求、不连数据库；UTF-8 BOM 会自动忽略。

### 3.3 输出逐节怎么读

1. **头部**：机型、设备代号、`Android API`、字段集、schema、采集时间、App 版本；
   下面一行是统计（报告内条数 / 可用 / 被拒绝 / 不可用 / 异常），再一行是
   「字段集定义 N 条，本份报告未上报 M 条」，最后是**一句话结论**
   「这颗 ROM 暴露了 X/Y 个通道」。
2. **按 group 分段的表**：`key`、`status`、`value`（>48 字符截断）、`来源`。
   `status` 取值就是报告里的原值：`AVAILABLE / RESTRICTED / UNAVAILABLE / ERROR`。
3. **诊断结论**（重点，三类）：
   - `RESTRICTED`：系统拒绝读取——SELinux 策略或 API 分级造成的，不是硬件没有；
     并给出通用放开方向。
   - `NOT_ARCHIVED`：这份报告没这个字段——**不是**「手机不支持」。
   - `AVAILABLE`：每条通道在判定里做什么（一句，来自真实规则）。
4. **ROM 影响面**：A 类「改 ROM 能改的通道」、B 类「改 ROM 不该当身份证据的通道」，
   以及为什么这个分法对判定重要。
5. **字段集闸门**：这份报告能不能出结论、环境维度能不能判。

### 3.4 哪些结论你自己能下，哪些必须回后台

**自己就能下**（`romcheck` 的输出足够）：

- 这版暴露了哪些通道、几条被系统拒绝、缺了哪些字段。
- 哪些通道属于声明面（A 类），哪些不该当身份证据（B 类）。
- 字段集够不够出结论 / 判环境（闸门）。
- 同一台机器两次采样之间，哪些通道状态发生了变化。

**必须回后台**（`romcheck` 看不到，因为只有一份报告、没有登记表和历史）：

- 分数与 band（`A≥85 / B≥70 / C≥50 / D`，`sigmark-score/9`）。
- 10 个设备画像标签（hook、root、多开、SELinux 宽容、虚拟构建标记、身份冲突、
  overlay 代号、硬件声明冲突、软件 DRM、ROM 校验）。
- SoC 是否命中登记表：`DECISIVE_FOREIGN_PROFILE`、`DECISIVE_PROFILE_UNMATCHED`
  需要把实测值拿去和 `socProfiles` 比对。
- 同资产身份历史、设备聚类、报告批次对比、attestation/签名类证据。

一句话：`romcheck` 回答「这份报告里有什么」，后台回答「这条通道在这台设备上意味着什么」。

---

## 4. 常见失败与方向性建议

### 4.1 `RESTRICTED`：系统拒绝读取

**成因**（按出现频率）：

- SELinux 策略拒绝（报告里常见 `errno=13`，`EACCES`）；
- API 分级：`targetSdk` 对应的 API 门槛不够（同一接口在新 API 上要求更严）；
- 权限未授予（定位/电话）；
- 节点或接口不存在——这走的是 `UNAVAILABLE`/`ERROR`，**不是** `RESTRICTED`，
  两者不要混。

**方向**（只给通用方向，具体按你们自己的策略定；不同设备树的路径和命令不同，写死会误导）：

- 放宽 SELinux 标签；
- 把 `targetSdk` 对应的 API 分级提上去；
- 或改用不需要权限的等价接口。

**注意**：把 `RESTRICTED` 变成 `AVAILABLE` 只说明「这条通道现在可读了」，不等于
「设备更真实」。用特权上下文读数冒充 App 读数违反 §1.2 的硬规则。

实测参考（本仓库记录）：`system.selinux` 在 Pixel 6 / MI 8 上都长期是
`RESTRICTED / ACCESS_DENIED / errno=13`；这属于「预期内的固定受限」，不是 ROM 故障。

### 4.2 `NOT_ARCHIVED` 与「不支持」的区别

- `NOT_ARCHIVED` = **字段集定义了这条通道，但这份报告里没有这一行**。
- 常见原因：采样方案之外（`network/usb/gnss` 实验通道）、字段集较旧（该键 `since` 更大）、
  App 版本较旧、采集分支提前返回。
- 真正的「不支持」是用 `UNAVAILABLE` + `reason` 表达，或者根本没有这个键的定义。
- 所以：**不要**把 `NOT_ARCHIVED` 推断成「手机不支持」，也不要因此改 ROM 去「补」它。
  先看字段集与采样方案。

### 4.3 字段集过旧的表现

| 字段集 | 后台 | `romcheck` 里的表现 |
| --- | --- | --- |
| < 24 | `band="?"`，`undecidedReasons` 含 `field_set_too_old` | 结论闸门关闭；修法只有换新字段集重采 |
| 24 / 25 | 数值分照给；环境维度 `unknown`（`field_set_no_environment`） | 环境闸门关闭，提示不再叠一条缺口 |
| ≥ 26 | 环境维度可判 | 两个闸门都开 |
| 报告 > 二进制（29） | 上传 400 `field_set_ahead`（带 `serverFieldSet`/`reportFieldSet`） | 头部标「比本二进制的 29 新」，未上报清单仅供参考 |

`fieldSetVersion` 只有 `schemaVersion 4` 才携带；`schemaVersion < 4` 的老报告在
`romcheck` 里显示「未携带」，并按旧 schema 计算期望通道。

### 4.4 其它常见失败

- **`romcheck` 能读，但上传被拒**：`romcheck` 不校验上传契约。常见码：
  `invalid_report`（400，字段或取值不合契约）、`field_set_ahead`（400，报告比后台新，
  响应里带 `serverFieldSet` / `reportFieldSet`）、`lan_app_required`（403，缺
  `X-SigMark-Client: android-lan` 或请求带了 `Origin`）、`json_required`（415）、
  `report_too_large`（413，请求体上限 128 KiB）、`uploads_paused`（503，后台暂停接收）。
- **导出了 App 本机快照**：`sections/items` 形状不是报告，工具会点名并退出 3。
- **值太长看不见全貌**：人类可读表截断到 48 字符；`--json` 里 `value` 是完整值，
  `displayValue` 是截断值，`truncated` 标出是否被截。
- **文件带 BOM / 编码不是 UTF-8**：BOM 会自动忽略；其它编码请先转 UTF-8。

---

## 5. 一轮 ROM 迭代的验收闭环

目标：让「这次改动到底动了哪些通道」变成一个可复核的差异，而不是一句感觉。

### 步骤

1. **改前采一份**（基线）：同一台机器、同一个采样方案，App「整体获取」→ 取到 JSON，
   命名 `rom-A-<版本>-<时间>.json`。
2. **跑体检**：`sigmark.exe romcheck --report rom-A-....json --json > rom-A.json`。
   存下 JSON（字段名稳定，供脚本对比）。
3. **改 ROM**：只动这一轮要改的东西；顺手改的其它东西会让差异说不清。
4. **改后再采一份**：同机、同方案、同权限状态，命名 `rom-B-...`，同样跑一遍 `romcheck --json`。
5. **对比通道状态**（PowerShell，读的就是 `romcheck --json` 的稳定字段）：

   ```powershell
   $a = Get-Content rom-A.json -Raw | ConvertFrom-Json
   $b = Get-Content rom-B.json -Raw | ConvertFrom-Json
   $before = @{}
   $a.channels | ForEach-Object { $before[$_.key] = $_.status }
   $a.notArchivedChannels | ForEach-Object { $before[$_.key] = 'NOT_ARCHIVED' }

   "== 状态变化 =="
   $b.channels | ForEach-Object {
       $was = if ($before.ContainsKey($_.key)) { $before[$_.key] } else { 'NOT_ARCHIVED' }
       if ($was -ne $_.status) { "{0}: {1} -> {2}" -f $_.key, $was, $_.status }
   }
   $b.notArchivedChannels | ForEach-Object {
       if ($before.ContainsKey($_.key) -and $before[$_.key] -ne 'NOT_ARCHIVED') {
           "{0}: {1} -> NOT_ARCHIVED" -f $_.key, $before[$_.key]
       }
   }

   "== 可用数 =="
   "改前 {0} / 改后 {1}" -f $a.totals.available, $b.totals.available
   ```

6. **回后台看结论**（有网络时）：上传改后报告，看 band、10 个画像标签与同机历史。
   `romcheck` 的差异是「通道面」的证据，后台的 band 是「结论面」的证据，两者不要互相替代。

### 验收判据

- [ ] 两份报告的字段集都是 29、`schemaVersion` 都是 4
- [ ] 目标通道确实从 `NOT_ARCHIVED` / `RESTRICTED` 变成 `AVAILABLE`（用上面的脚本举证）
- [ ] 可用通道数没有意外下降；若有下降，逐条说明原因（权限、方案、策略）
- [ ] `RESTRICTED` 集合没有新增项——除非这一轮的目标就是放开/收紧策略
- [ ] 声明面没有被「美化」：`system.buildId`、`system.romHint`、`system.selinux*` 等
      A 类通道如果被改写，同机的内核通道（`cpu.cpuCapacity`、`memory.cmaTotal`、
      `cpu.cpuParts`、`runtime.glesRenderer`）会给出相反读数，后台会判自相矛盾
- [ ] 后台 band / 画像标签与你的预期一致（或能解释差异）

### 一句话原则

**同一台机器两次采样的差异，才是 ROM 改动的效果。**
跨机器对比说明的是「两台设备不同」，不说明「你的改动生效了」；分数变化可能来自
采样条件、权限、字段集，而不是你的补丁。
---

## 八、用 SigMark 自测「伪装型」ROM

如果这一版 ROM 的目标是**让设备看起来像另一台机器**（改 `ro.product.*`、塞 overlay、
伪造 `/proc/cpuinfo`），那 SigMark 就是最直接的对手方。2026-11-28 有一份真实样本可以当教材：

| 通道 | 读数 | 属于哪一侧 |
| --- | --- | --- |
| `system.model` / `system.board` | SM-S911B / kalama | 声明面（可改） |
| `runtime.glesRenderer` | Adreno 740 | 厂商驱动（改属性动不到） |
| `cpu.cpuParts` | 0xd05 / 0xd0b / 0xd44 | `/proc/cpuinfo`（**可被 hook 伪造**） |
| `cpu.cpuCapacity` | 160/498/1024 | 内核 OPP（要改设备树） |
| `memory.cmaTotal` | 652 MiB | 内核预留（要改 cmdline/设备树） |
| `environment.overlayDeviceCodename` | oriole | 已加载 overlay 的文件名 |

结果：`sigmark-score/9` → **D / 82**，归到 `gs101|0xd05+0xd0b+0xd44` 簇、`origin=forge`。

读这份结果要分两层，别混成一句「被识破了」：

1. **簇跟着「实际像什么」走。** 因为 `cpuParts`/`cpuCapacity`/`cmaTotal` 全被改成了 Tensor G1 的读数，
   簇把这份报告归到了 gs101。簇是「硬件证据」的结论，不是「它声称是谁」的结论。
2. **`origin=forge` 与 D 结论同时成立。** 它声称 SM-S911B，实测却是一整套 Pixel 6 指纹，
   两边对不上 → 自相矛盾 → D。**「声称」和「实测」是两条独立的线，两条都要留痕**，
   这正是为什么伪装样本永远不参与机型期望值（`origin=real` 才参与）。

### 自测时的三个提醒

- **别只改声明面。** 只改 `ro.product.*` 而不动内核侧，`cpuCapacity`/`cmaTotal`/`glesRenderer`
  会立刻给出相反读数，D 结论来得更快。想「像」必须整条链一起改，而整条链一起改的成本远高于收益。
- **`cpuParts` 是软肋也是陷阱。** 它读 `/proc/cpuinfo`，hook 能改；但改了它，簇会把你归到
  你伪造的那颗芯片上——于是你的「真机样本」会污染那个簇的期望值吗？**不会**，因为
  `origin=forge` 不进期望值。这条设计就是为了让「伪造得越像」不等于「越能骗过统计」。
- **用同一台机器做前后对比。** 改之前采一份、改之后采一份，用 `sigmark romcheck` 看哪几个通道
  从不可用变可用、哪几个读数变了。跨机器对比只能说明两台设备不同。

### 想验证「能不能过」时的正确问法

不要问「这份报告能不能判 A」。要问：**「我改了哪些通道、这些通道在判定里各自值多少分、
剩下没改的通道会不会反过来暴露我」**。`sigmark romcheck --json` 的 `impact` 段就是为这个问题准备的：
它把通道分成「改 ROM 能改」与「改 ROM 不该当身份证据」两组，并写明每条通道在判定里的作用。
