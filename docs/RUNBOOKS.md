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