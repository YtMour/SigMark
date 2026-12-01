# ROM 产物哈希绑定（field set 30）

一句话：让「这一版的结论」能指向「这一份产物」，同时**不假装**能证明采集者真的用了它。

## 一、为什么需要它

到 v1.9 为止，一份报告的结论（分数、真实性、ROM 复核）绑在「某次采集」上，而不是绑在
「某份 ROM 产物」上。后果有两个：

1. **复核不可复现**。「这版 ROM 我们测过，D 档」——哪一版？buildId 换过三次，产物 zip
   有五个候选，人只能靠记忆对上。
2. **矛盾不可判**。两份报告声明做了同一份实验、报了同一份 ROM，但 buildId 不同。以前这只能
   靠人肉比对字段；现在它可以被机器判，而且**不需要信任任何第三方**。

## 二、能力边界（这一段决定整个功能的诚实度）

| 说法 | 成立吗 | 说明 |
| --- | --- | --- |
| 「这份结论属于 SHA-256 为 X 的产物」 | 成立 | 声明值进签名范围，与结论同一份字节里 |
| 「采集者确实用的是这份产物」 | **不成立** | 声明无法自证；要证明得有构建流水线签名 |
| 「同一份产物报出了两种 buildId」这个矛盾成立 | 成立 | 只用到报告自身内容，不需要外部信任 |
| 「App 读到了 ROM 包的哈希」 | **不可能** | ROM zip 不在手机上，App 无权读它 |

所以字典里这条字段的 `observer` 是 **`DECLARED`**，源必须写清谁声明的。把声明写成观察
（`APP_PROC` / `APP_SYSFS` 之类）是这套系统里最便宜的一种谎，测试会拦：
`TestSysfsEverySystemVersionedFieldIsRegistered` 要求每个 `system.*` 的新字段要么注册成
真实节点通道，要么在 `sysfsExemptSystemFields` 里写明它其实不是读取——本条用的是新增的
`channelDeclaration`（`operator declaration`）。

## 三、字段契约

| 项 | 值 |
| --- | --- |
| 键 | `system.romArtifactSha256` |
| 起始字段集 | 30（`latestFieldSet = 30`，字典 `sigmark-lan-fields/21`） |
| 取值 | 64 位**小写**十六进制，`^[0-9a-f]{64}$` |
| 状态 | 有值 → `AVAILABLE`；未注入 → `UNAVAILABLE` + `OPTIONAL_UNSET`；注入但写错 → `UNAVAILABLE` + `INVALID_VALUE` |
| 源（App） | `declared:build-pipeline` |
| 观察者 | `DECLARED` |
| 值类别 | `hex_sha256` |

为什么只认小写：产物哈希相同意味着字节相同，字节相同却有两种写法，聚合时就成了两条不同的
产物。大小写宽容在这里不是友好，是**制造歧义**。

## 四、App 侧：构建期注入，不是运行期手填

```powershell
.\gradlew.bat :app:assembleDebug -PSIGMARK_ROM_ARTIFACT_SHA256=<64 位小写十六进制>
```

为什么放在构建期：这个值描述的是「这版 APK 被拿去测的是哪一份 ROM」，属于构建上下文。
运行期让用户在界面上手填，得到的是一个**无法追溯来源**的字符串——而那正是取证的敌人。

三种结果刻意分开（`RomArtifact.declare`，4 个 JVM 用例钉住）：

- 空 → `UNAVAILABLE` + `OPTIONAL_UNSET`（没声明，不是错误）
- 合法 → `AVAILABLE` + 值
- 有值但不合法 → `UNAVAILABLE` + `INVALID_VALUE`（**必须能被看见**）

第三种如果并进第一种，一个拼错的哈希就会静默消失，而「静默消失」是取证系统最不能有的
失败方式：它让人以为这条通道没启用。

## 五、服务端：按产物聚合 + 一致性判定

`GET /api/admin/rom-artifacts`

```json
{
  "schema": "sigmark-rom-artifacts/1",
  "field": "system.romArtifactSha256",
  "reportsTotal": 11,
  "reportsWithArtifact": 0,
  "reportsWithout": 11,
  "artifacts": 0,
  "conflicts": 0,
  "items": []
}
```

判定只有一条：**同一份产物下出现多于一族的 build 身份 = 矛盾**（`build-conflict`）。
build 身份用 `buildId + incremental` 一起做键——只按 buildId 折会漏掉「产物没变而镜像变了」。

反方向的宽容也是刻意的：**多种产物各自一致是正常的**（刷了很多版）。把它们判成冲突会让
这个端点失去意义——真正要抓的是「一份产物对应多个镜像」这种不可能同时成立的状态。

只统计 `origin='real'` 的报告：伪造来源的报告不该参与「同一份产物是否自相矛盾」的判断，
否则灌十份假报告就能把 verdict 推成 conflict，把真结论淹掉。

## 六、实测

```
readyz fieldSet = 30
字典条目 {"key":"system.romArtifactSha256","sinceFieldSet":30,"valueKind":"hex_sha256",
          "observer":"DECLARED","scope":"lan_projection","minSchemaVersion":4}
字典版本 sigmark-lan-fields/21 | latestFieldSet 30
GET /api/admin/rom-artifacts → reportsTotal=11 withArtifact=0 without=11 artifacts=0 conflicts=0
```

`withArtifact=0` 是当前的真实状态：还没有人声明过产物哈希。它**不代表「一切正常」**，
所以响应里同时给了 `reportsWithout`——空通道和零异常必须能被区分开。

单测（`backend/cmd/sigmark/rom_artifact_test.go`，10 个）：同产物同 build 一致、
同产物异 build 判冲突、只改 incremental 也算异身份、空 buildId 自成一类、
多产物各自一致不判冲突、未声明不进分组、排序（报告多的在前）、
正则的六个反例、字段集 30 的协议校验四态、字段集 29 不许携带。

## 六点五、一个必须说清的时序限制

新声明的产物**不会立刻出现**在这个端点上。查询只统计 `origin='real'` 的报告，而没有聚簇
归属的报告（刚入库、还没跑分类的那一段）不参与统计。这是刻意的：如果放开过滤，
灌几份未分类的假报告就能把 `conflicts` 推上去，把真结论淹掉。

代价是「刚声明完看不到」。所以响应里同时给出 `reportsWithout`——看到
`withArtifact=0 / without=11` 时的正确解读是「还没有人声明」，不是「声明了但没生效」。
如果将来需要「入库即可见」，正确做法是给这些报告一个 `pending` 计数与对应的聚合视图，
而不是把过滤条件放宽。

## 七、锁步清单（加一个 LAN 字段要一起动的六处）

这份清单来自 field set 27 的真实事故（漏了 sysfs 注册，整份报告被 400 拒掉）：

1. `protocol.go` 的 `versionedParameters` + 值校验（本轮：`romArtifactPattern`）
2. `protocol.go` 的 `maxFieldsFor` 阶梯（30 → 265 = 241 固定键 + 24 分区行）
3. `field_dictionary.go` 的 `latestFieldSet` / `dictionaryVersion` / `describeField`
4. `protocol_sysfs_test.go` 的 `sysfsExemptSystemFields`（本轮新增 `channelDeclaration`）
5. `app/src/test/resources/lan-projection-v30.txt`（241 行，与字典逐条对齐）
6. App：`LanFieldSetVersion`、`LanDetails` 投影表、采集器、以及 `LanReportTest` 里那个
   唯一的字面量断言

## 八、下一步（没做，写清楚免得被当成已做）

1. **真正的产物担保**：构建流水线对产物签名，把签名链进报告。到那时这条字段才能从
   「声明」升级成「可验证声明」，`observer` 也会跟着改名。
2. **产物级结论页**：把 `rom-artifacts` 的每个分组接上该产物的分数分布与 rom-review 结论，
   让「这版 ROM 什么水平」变成一个页面，而不是一次查询。
3. **真机验证**：用带 `-PSIGMARK_ROM_ARTIFACT_SHA256` 的 APK 在 Pixel 6 上跑一次上传，
   确认 `AVAILABLE` 与源字样如约出现在报告里（目前只有 JVM 用例）。
