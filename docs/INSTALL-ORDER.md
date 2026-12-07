# 安装顺序：为什么服务端必须先进

> **一句话**：字段集只准往上走，所以**服务端先升、App 后发**；反过来做，新 App 的每一份报告都会被 400 拒收。

---

## 一、硬约束来自一段代码

`main.go` 的 `submit` 在解码之后、校验之前有一处判断：

```go
if report.SchemaVersion == 4 && report.FieldSetVersion > latestFieldSet {
    send(w, 400, map[string]any{
        "error":          "field_set_ahead",
        "serverFieldSet": latestFieldSet,
        "reportFieldSet": report.FieldSetVersion,
    })
    return
}
```

实测（2026-12-04，线上服务端 `latestFieldSet=34`）：

```
POST /api/v1/reports  fieldSetVersion=35
→ 400 {"error":"field_set_ahead","reportFieldSet":35,"serverFieldSet":34}
```

**所以顺序不是习惯问题，是协议决定的。**

| 顺序 | 结果 |
| --- | --- |
| 服务端 34 → App 34 | ✅ 正常 |
| 服务端 34 → App 33 | ✅ 正常（旧 App 带着旧字段集，按它自己的版本校验） |
| **服务端 33 → App 34** | ❌ **每一份报告 400 `field_set_ahead`** |

第三行就是这套顺序的全部理由。新 App 装着新的字段集，它会**无条件**上报新字段；服务端不认识那些键，只能整份拒收。

## 二、为什么不是「App 先发、服务端跟上」

因为 App 一旦发布到构建中心，设备上的「检查更新」就会拉到它，**没有回滚通道**。
如果那时服务端还停在旧字段集：

- 用户采到的每一份报告都传不上去；
- 而这些报告只存在本机（`lan-samples.db`），不是丢了，但用户会以为是「网络坏了」；
- 唯一的修法是把服务端补上——所以顺序反过来做，只是在制造一段**必然失败的窗口**。

服务端先行则没有任何代价：旧 App 仍然能传（它带的是旧字段集）。

## 三、完整顺序

每一步都有对应的核对动作，不核对就等于没做。

### 第 1 步：后端

```bash
cd backend
go test -count=1 ./...
docker compose up -d --build api
```

核对：

```
GET /readyz
→ {"status":"ready","fieldSet":34,"dictionaryVersion":"sigmark-lan-fields/25",...}
```

`fieldSet` 与 `dictionaryVersion` 必须是新的那两个数。**只看 `status: ready` 不够**——
容器 Up 而二进制是旧的，正是 `readyz` 特意把这两个数报出来的原因。

### 第 2 步：构建 App（带服务器地址）

```bash
./gradlew.bat :app:assembleDebug :app:testDebugUnitTest \
  -PSIGMARK_LAN_URL=http://<LAN_BIND>:<LAN_PORT>
```

**不传 `-PSIGMARK_LAN_URL` 会得到一个静默残废的包**：`BuildConfig.LAN_ORIGIN` 是空串，
`lanEndpoint("")` 返回 null，整条 LAN 链路失效——按钮能点、报告能生成、请求根本不发，
而且没有任何报错。核对：

```powershell
Get-Content app/build/generated/source/buildConfig/debug/com/sigmark/app/BuildConfig.java |
  Select-String LAN_ORIGIN
```

必须不是空串。

### 第 3 步：发布到构建中心

```bash
cd backend
python -B scripts/build_worker.py import-apk <apk 绝对路径> \
  --origin http://<LAN_BIND>:<LAN_PORT> --name "<版本> <一句话>" --publish
```

核对**三项**（只核前两项不够）：

```
GET /api/downloads/current
→ version / versionCode / sha256
```

`sha256` 对不上说明发布的不是刚构建的那个包。`signerSha256` 必须与设备上已装应用的
签名一致，否则只能卸载重装——那会清掉本机样本，先问用户。

### 第 4 步：装机

```bash
adb install -r app/build/outputs/apk/debug/app-debug.apk
adb shell dumpsys package com.sigmark.app | findstr versionName
```

### 第 5 步：真机采一份并上传

这不是可选步骤。编译通过 + 单测全绿**不能**替代它——本轮就先被 `field_set_ahead`
的逆序打过一次，又被 512 截断打过一次，两次都是「本地全绿、真机全红」。

核对：

```sql
-- 报告必须真的进库，且字段集是新的
SELECT id, body->>'fieldSetVersion', body->>'challengeBinding' FROM reports ORDER BY received_at DESC LIMIT 1;
```

## 四、顺序错了怎么看出来

| 现象 | 原因 |
| --- | --- |
| 上传 400 `field_set_ahead` | **服务端旧、App 新**。补服务端，不用重采 |
| 上传 400 `invalid_report`，日志有 `firstInvalid=...` | 某条参数形状不合法。看日志里那个 `group.key` |
| 上传 400 `invalid_report`，日志只有计数 | 报告头本身不合法（schema/条数/覆盖率） |
| 上传 400 `attestation_challenge_invalid` | 挑战值被同一份报告之外的东西用过 |
| 按钮能点但毫无反应、无报错 | `LAN_ORIGIN` 是空串，见第 2 步 |
| 采集卡住不动 | 某条通道没有时间预算。见 `本地专题文档 selinux-vendor-evidence.md（不进版本库）` 与 `file-integrity.md` 的 deadline |

## 五、回滚

**没有 App 侧回滚**。构建中心只认「versionCode 更大」的包，旧的不能重新发布。

所以唯一的回滚方向是服务端：新版 App 若不兼容，改服务端比回滚 App 快。
这也反过来说明为什么必须服务端先行——它是唯一可回滚的一侧，让它先承担风险。

## 六、字段集升级的六个同步点

少一处就会出现「本地全绿、真机报错」：

| # | 位置 | 本轮的值 |
| --- | --- | --- |
| 1 | Android 采集器（新字段的 observation） | `fileIntegrity` |
| 2 | Android 投影清单 `LanDetails.kt` | 加键 + **单独的长度上限** |
| 3 | Android `LanFieldSetVersion` | 34 |
| 4 | Go 白名单 `versionedParameters` + `maxFieldsFor` | `{...,34}` / 270 |
| 5 | Go 字段字典 `latestFieldSet` + `dictionaryVersion` | 34 / `sigmark-lan-fields/25` |
| 6 | 契约断言 `lan-projection-vNN.txt` + Go 侧静态键数 | v34 / 246 |

第 2 条的「单独长度上限」是单独列出来的：本轮正是漏了它，值被截在 512，
后半截路径断在中间，服务端判形状不合法。**加了字段忘了加上限**，是这套锁步里
最容易漏的一环，因为前五处漏了会编译失败或测试变红，第六处漏了会当场报错，
只有这一处漏了**什么都不会发生**，直到真机上传。
