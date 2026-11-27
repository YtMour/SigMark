# 字段集发布检查（第七处）

字段集升级要同步七处，前六处已经有测试锁着，第七处——**重建/重新部署后台镜像**——以前没有任何检查。

| # | 位置 | 谁锁着 |
|---|------|--------|
| 1 | `backend/cmd/sigmark/field_dictionary.go` 的 `latestFieldSet` | `protocol_test.go`、`protocol_fieldset*_test.go` |
| 2 | 同文件 `dictionaryVersion` | 同上 |
| 3 | `profileVersion`（`device_profile.go`） | `device_profile_test.go` |
| 4 | `scoreVersion`（`score.go`） | `score_*_test.go` |
| 5 | `maxFieldsFor`（`protocol.go`） | `protocol_test.go` |
| 6 | App 侧 `LanFieldSetVersion` + `app/src/test/resources/lan-projection-v{N}.txt` | `field_dictionary_contract_test.go` |
| 7 | **重建/重新部署后台镜像** | **本页 + `fieldset_release_*` 检查** |

## 为什么需要它

2026-11-27 实测事故：手机已经是字段集 29，上传被后台 `400` 拒绝，原因是 api 容器里的二进制还编译自字段集 28。

这个故障对外完全不可见：

- `docker ps` 显示 `Up 16 hours`；
- `/readyz` 返回 `{"status":"ready"}`；
- `docker compose up -d` **不会**重建镜像，运维跑一遍以为已经部署。

只有把「运行时二进制编译进去的字段集」和「本地源码的字段集」放在一起比，才能看出来。所以 `/readyz` 现在会报出它自己编译进去的版本。

## 服务端改了什么

唯一的服务端改动在 `main.go` 的 `ready()`（复用已有 `/readyz`，没有新开端点）：

```json
{
  "status": "ready",
  "releaseContract": 1,
  "fieldSet": 29,
  "dictionaryVersion": "sigmark-lan-fields/20",
  "profileVersion": "sigmark-profile/9",
  "build": ""
}
```

`fieldSet` 是 `latestFieldSet` 这个**常量**，不是从数据库或请求里推导的——只有编译进二进制的值才能区分新旧镜像。这几个数字本来就是 `400 field_set_ahead` 响应里会给到客户端的内容（前提是带上 App 标记 `X-SigMark-Client: android-lan`），所以没有新增信息面。

`build` 可以由链接参数注入，便于在报告里对上提交：

```bash
go build -ldflags "-X main.buildStamp=$(git rev-parse --short HEAD)" ./cmd/sigmark
```

留空也正常，检查不会因为它为空而失败。

`releaseContract` 是这一块 JSON 的版本号。**一个连这个键都没有的 `/readyz`，就是早于本检查的旧镜像**——这正是事故当天的形态，检查会把它判为失败而不是「不知道，算了」。

## 怎么跑

### 1）发布前必跑（推荐入口）

```bash
cd backend
go run ./cmd/sigmark deploycheck
```

退出码：`0` 通过；`1` 失败；`2` 跳过（找不到部署地址）。

它会自动定位运行中的后台，顺序是：

1. `SIGMARK_DEPLOY_URL`（显式指定，例如 `http://192.168.1.114:48272`）；
2. `backend/.env` 里的 `LAN_BIND` / `LAN_PORT`（compose 启动时用的就是这两个值）；
3. `docker inspect sigmark-lan-api-1` 的端口映射（容器名可用 `SIGMARK_DEPLOY_CONTAINER` 覆盖）。

三种都拿不到才跳过，**跳过永远不是通过**。

### 2）作为 `go test` 跑

```bash
cd backend
SIGMARK_DEPLOY_CHECK=1 go test -count=1 -run 'TestDeployed' -v ./cmd/sigmark
```

两个连真实部署的用例默认是 skip，原因很实际：工作区改完还没构建是常态，如果默认就红，这个检查会被删掉而不是被修。`SIGMARK_DEPLOY_CHECK=1` 是发布闸门的开关。

### 3）只比镜像时间（方向 B，兜底）

```bash
cd backend
SIGMARK_DEPLOY_CHECK=1 SIGMARK_DEPLOY_IMAGE=sigmark-lan-api:latest \
  go test -count=1 -run TestDeployedImageIsNotOlderThanFieldSetSources -v ./cmd/sigmark
```

## 判定逻辑

**方向 A（主判据）：比对编译进镜像的字段集。** 读 `/readyz` 的 `releaseContract` / `fieldSet` / `dictionaryVersion`，与 `latestFieldSet` / `dictionaryVersion` 比：

| 运行中的镜像 | 本地源码 | 结论 | 该做什么 |
|---|---|---|---|
| 没有 `releaseContract` | 任意 | 镜像早于本检查（事故形态） | 重建镜像 |
| `fieldSet` 更小 | 29 | **后台旧** | 重建镜像 |
| `fieldSet` 更大 | 29 | **本地旧** | `git pull` 同步源码，别用重建去迁就旧源码 |
| 相同，`dictionaryVersion` 不同 | — | 字典版本漂移 | 重建镜像 |
| 相同 | 相同 | 通过 | — |

**方向 B（兜底）：镜像构建时间 vs 字段集相关源码的 mtime。** 覆盖方向 A 唯一看不见的形态——镜像早到连 `releaseContract` 都没有，它的字段集问不出来，只能证明「镜像比源码旧」。源码清单在 `fieldset_release_image.go` 的 `fieldSetSources`：`field_dictionary.go`、`protocol.go`、`score.go`、`device_profile.go`、`main.go`。

`deploycheck` 会把这个时间比对作为**附加证据**打在失败信息里，不单独当第二个判决——工作区里刚改过文件是常态，方向 A 才是权威判据。

## 失败长什么样

线上真实输出（旧镜像，2026-11-27）：

```
  目标来源：..\backend\.env 的 LAN_BIND/LAN_PORT
字段集发布检查：失败
  结论：运行中的镜像早于字段集发布契约：/readyz 没有 releaseContract 块，说明它编译自还没有这项报告的代码
  部署地址：http://192.168.1.114:48272
  /readyz：200 {"status":"ready"}
  本地源码：fieldSet=29，dictionaryVersion=sigmark-lan-fields/20
  这正是 2026-11-27 事故的形态：容器 Up、/readyz 返回 ready，但它编译进的是旧字段集。
  附加证据（镜像时间）：镜像比源码旧：cmd\sigmark\score.go 比镜像新 1h7m37s
  动作：
    重建镜像：cd backend && docker compose up -d --build api
    （docker compose up -d 不会重建镜像，必须带 --build）
    重建后复跑：go run ./cmd/sigmark deploycheck
```

字段集真的落后一格时（本地 30 / 部署 29）：

```
  结论：后台旧：镜像里编译进的是字段集 29，本地源码已经是 30
  ...
    重建并重启镜像：cd backend && docker compose up -d --build api
```

通过时：

```
字段集发布检查：通过
  结论：运行中的后台就是本地源码：字段集 29，字典 sigmark-lan-fields/20
```

## 重建镜像（失败后的动作）

```bash
cd backend
docker compose up -d --build api     # 必须带 --build
docker compose ps                    # 等 healthcheck 通过
go run ./cmd/sigmark deploycheck     # 复跑，必须 0 退出
```

`docker compose up -d` 单独用不会重建镜像，这就是事故的根因之一。

## 检查不到的边界

1. **镜像早于 `releaseContract` 时，字段集数字问不出来。** 此时方向 A 只能报「这是旧镜像」，具体是 28 还是 27 由方向 B 的 mtime 或人工确认补。重建一次之后该问题永久消失。
2. **方向 B 依赖 mtime，git checkout 不保留 mtime。** 所以它只证明「源码比镜像新」，不证明提交来源；别把它当唯一判据。
3. **没有 docker 也没有 `.env` / `SIGMARK_DEPLOY_URL` 的环境会跳过（退出码 2）。** 跳过有原因输出，脚本必须把 2 当失败处理，否则会放过未检查的部署。
4. **App 侧字段集（`LanFieldSetVersion` 与投影文件）不在本检查范围**，它们由 `field_dictionary_contract_test.go` 等测试锁着；本检查只管后台部署这一处。

## 相关文件

- `backend/cmd/sigmark/fieldset_release_deploy.go` — 方向 A 的判定、目标发现、`deploycheck` 入口
- `backend/cmd/sigmark/fieldset_release_image.go` — 方向 B 的镜像时间比对
- `backend/cmd/sigmark/fieldset_release_deploy_test.go` — 方向 A 的正反用例（含 CLI 退出码）
- `backend/cmd/sigmark/fieldset_release_image_test.go` — 方向 B 的正反用例
- `backend/cmd/sigmark/main.go` — `deploycheck` 分发与 `/readyz` 的 release 块
