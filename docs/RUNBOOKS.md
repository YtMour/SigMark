# SigMark 运维手册（RUNBOOKS）

三本小册子合订：数据库备份与恢复、管理令牌轮换、MI 8 回归 kit。
都是「出事那天才翻」的文档，所以每节先给命令、再给「为什么是这条命令」。
占位符纪律与 [AGENTS](../AGENTS.md) 第 13 条同源：地址与令牌走环境变量，
默认值里只有回环与容器名。

---

## 1. 数据库备份与恢复

报告库默认长期保留（AGENTS 9），卷是唯一真相；JSON 下载不是备份。

### 备份

```
powershell -NoProfile -ExecutionPolicy Bypass -File backend/scripts/backup_db.ps1
```

环境变量（全可选）：`SIGMARK_DB_CONTAINER`（默认 `sigmark-lan-db-1`）、
`SIGMARK_DB_USER`（默认 `sigmark`）、`SIGMARK_DB_NAME`（默认 `sigmark`）、
`SIGMARK_BACKUP_DIR`（默认 `<REPO>\output\backups`）、`SIGMARK_BACKUP_KEEP`（默认 14）。

为什么是这条命令而不是 `pg_dump > file`：pwsh 的 stdout 重定向会 corrupt 二进制。
脚本先 `pg_dump -Fc` 落容器 `/tmp`，`pg_restore -l` 在容器内验目录（空 dump 与活 dump
在 cp 之后长得一样，验证必须发生在拷贝之前），再 `docker cp` 出来。
保留窗口按文件名时间戳排，只删 `sigmark-*.dump`。

### 恢复

```
docker exec -i sigmark-lan-db-1 pg_restore -U sigmark -d sigmark --clean --if-exists < <某份>.dump
```

恢复前停写：`docker compose stop api`，恢复完 `docker compose up -d api`。
`--clean --if-exists` 先 drop 再建——恢复的语义是「回到这份 dump」，不是合并。

### 验收

恢复完跑一次 `GET /api/downloads/current` 与 `GET /api/admin/adversary/survivability`：
前者证明产物表活着，后者证明快照与报告表活着。两个端点都读库且互不依赖，
一起绿才算恢复完整。

---

## 2. 管理令牌轮换

令牌来自 compose 的 `ADMIN_TOKEN`（`server_main.go` 读环境变量，缺失即 fatal——
这是对的：没有令牌的服务器等于没有门）。

```
# 1) 新令牌
$tok = -join ((48..57)+(97..122) | Get-Random -Count 48 | ForEach-Object { [char]$_ })
# 2) 落 compose 读的地方（.env 或 shell env，看部署时怎么给的）
#    ADMIN_TOKEN=<新值>
# 3) 只重建 api（db 不动）
docker compose up -d --force-recreate api
# 4) 新令牌验门、旧令牌验死
curl -s -H "Authorization: Bearer <新>" http://<LAN-IP>:48272/api/admin/rom-artifacts   # 200
curl -s -H "Authorization: Bearer <旧>" http://<LAN-IP>:48272/api/admin/rom-artifacts   # 401
```

为什么 `--force-recreate` 而不是 restart：`ADMIN_TOKEN` 是环境变量，restart 不重读
compose env——只有 recreate 才会把新值注入容器。旧令牌在 recreate 那一刻死，
没有过渡期：两份报告副本里的旧令牌脚本要同步换（QA 脚本走 `SIGMARK_QA_TOKEN`）。

---

## 3. MI 8 回归 kit（波1 左半）

盲测集纪律：MI 8 是未改装对照组，只打分不调参（`adversary_blind_set` kind='model' 行，
2026-12-01 登记；登记至今活跃样本 0）。爸爸回场后这一节是完整流程。

### 采集与上传

1. MI 8 装构建中心当前包（`GET /api/downloads/current` 核对 version/versionCode/sha256 三项）。
   debug 包签名与实验台一致时 `adb install -r` 可用；不一致只能卸载重装（MI 8 无活跃样本，
   重装不清掉任何东西）。
2. 整体采集 → LAN 上传（1.43.10 的 reason 修正在这条链上：AVAILABLE 不再配
   OPTIONAL_UNSET，上传不该再吃 400）。
3. 跑核对脚本：

```
SIGMARK_SERVER=http://<LAN-IP>:48272 SIGMARK_QA_TOKEN=<token> `
  python backend/scripts/qa_mi8_regression.py
```

脚本核四件事：MI 8 资产行在且 `blindSet=true`；行不进舰队报告计数；
overlay 通道状态可读（pending-retest 时缺口清单有它）；S 在 [0,1] 或 nil。
**回归前的基线**：行不存在时脚本以 FAIL「资产行里没有 MI 8」退出——那是基线，不是 bug。

### 回归后记进总账

- 行形状：blindSet / reports / overlay 状态 / S / 缺口行；
- 舰队计数差：盲测剔除生效（reports 不含 MI 8 那份）；
- 趋势：MI 8 行第一天 `direction` 应为空串（没有上一轮）；
- G8 左半：MI 8 是盲测对照组，它的行 + 这份 diff 就是 AGENTS 14 双机门禁的左半；
  右半（Pixel 6 实验台）已在 G7 轮记过。

### 上传进库了但看板没有行：资产绑定

新设备的安装键是 **opt-in**（App 按设备×服务器记开关，开了才发 `X-SigMark-Asset-Key`）。
没开过 opt-in 的设备：报告进库、资产行缺席、看板无行。两种接法：

```
# A) 设备侧：上传页开一次身份键 opt-in，下一份报告自动绑新资产
# B) 服务端手动绑（新设备默认正路）：
curl -s -X POST http://<LAN-IP>:48272/api/admin/device-assets/assign `
  -H "Authorization: Bearer <token>" -H "X-SigMark-Admin: 1" -H "Content-Type: application/json" `
  -d '{"ids":["<report-id>"],"label":"MI 8 盲测对照组"}'
```

少 `X-SigMark-Admin: 1` 吃 `same_origin_required`——这个头是写操作的对齐闸，不是装饰。

### kit 的第一份现场教材（2026-12-17 闪退轮）

第一次上机：1.43.10/104 在 MI 8（API 29）点图标即闪退——`WindowInsets.Type.systemBars()`
是 API 30 方法，调用点求值，函数体的 SDK_INT 守卫慢一步，NoSuchMethodError。
修在 1.43.11/105（Common.kt 参数求值搬进守卫 + InsetMarginsTest 源码扫描钉桩）。
教训进 kit：**回归测试的第一价值是替 API 29 机器把 ≥30 的 API 调用筛出来**——
以后每次发版，最低档机器至少要开一次 App。

### oriole digest 轴（同一趟回场，若 Pixel 6 台也上线）

Pixel 6 台采一份 fs35 报告 → `sensors.fingerprint` 进库 →
`sha256(整串)` 填进 `sensor_fingerprint.go` 的 oriole 行 digest，
**同一提交**：删 `sensor_registry_axis_test.go` 的空串钉、注释写源报告 id。
三步缺一步，钉桩测试会红。

**2026-12-17 更新**：oriole 的 digest 轴**已经填了**——报告 f650cd7f 的串
（sha256 `17cdde33…`）当年按声明层记成了 lemonadep 家族，5aaaa50e 拆穿后
搬回 oriole 名下；守卫改钉 `TestLemonadepDigestAxis…`（lemonadep 的空轴
成为新的命名沉默：谁先填 lemonadep 的 digest，谁给出第一份真 NE2213 的
fs35 报告 id）。**残余**：oriole 诚实资产的 fs35 报告还是没有——Pixel 6
现在披着 NE2213 壳，解除伪装后再采一份，让 9ce43551 那条行的
sensor.fingerprint 从 unread 变成可判定。

### adb 驱动：Compose 对话框要 motionevent（2026-12-17 Pixel 6 轮）

`input tap x y`（瞬时 down+up）**打不中 Compose 对话框里的按钮**——主窗口
按钮（整体获取/上传报告）能中，对话框里的（选择这份报告/全部上传/关闭）
全灭，无 logcat、无服务端报告。**`input motionevent DOWN x y` +
`input motionevent UP x y` 分开打就中**。坐标用 display space（Pixel 6
1:1，touch range 0..1079×0..2399 = viewport 逻辑=物理 1080×2400）。
`mOverrideDisplayInfo` 的「app 1080x2146」是红鲱鱼。附带两条：

- **run-as 拉库在 Android 14 死了**：shell uid 能 `ls` 不能 open
  （app_data_file SELinux 域收紧），cat/cp/base64 全 0 字节；
  `adb backup` 撞 `allowBackup="false"` 也是 0 字节。要库就走 SAF 导出
  或上传接口，别在 run-as 上耗。
- **pwsh 重定向写 UTF-16**：`psql -t -A -c … > file` 落盘带 0xff BOM，
  python utf-8 解码炸。用 `Set-Content -Encoding utf8` 或 python
  `encoding='utf-16'` 读。

## 4. 版本漂移审计

哪些机器还在跑旧版 App：旧版 = 旧字段集 = 新通道成片 missing/unread，
看板把「App 旧」读成「机器可疑」（dm1q 现场：fs25 的报告当 latest，
provenance/selinux/attestation 全 missing——不是设备没回答，是 App 没问）。

```
python -B backend/scripts/qa_version_drift.py
```

口径：只数活报告且绑了资产的；每资产取最新一份活报告的 app.version；
漂移 = versionCode < 舰队最大。未绑资产的报告单独普查（不判漂移但抬分母）。
在服务器宿主上跑（docker exec 进 psql）；`SIGMARK_PSQL` 换前缀。
2026-12-17 活体：24 个版本共存，5 个资产行里 3 个漂移
（8f2ff9ec 1.27.1 / 00e18d1c 1.27.5 / 9ce43551 1.28.2，舰队最大 1.43.11）。

## 5. git push 的 noreply 署名

仓库本地的 `user.email` 是 GitHub noreply（`<id>+<user>@users.noreply.github.com`），
只进 `.git/config`（repo-local），不进版本库——**泄漏纪律的署名面**：
真邮箱进提交消息的 author/committer 就是个人邮箱进公共历史。两条注意：

- **新克隆/新 worktree 不带 repo-local config**：push 前 `git config user.email`
  核一眼是 noreply；`git log --format='%ae %ce' -5` 核最近五份的两侧署名。
- **push 报 `NativeCommandError` / stderr 红字不一定是失败**：pwsh 把 git 的
  stderr 进度当错误流；看最后一行 `old..new main -> main` 才算数，
  `git log origin/main -1` 复核。443 连不上是网络抖动，重推即可。