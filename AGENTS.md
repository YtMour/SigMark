# SigMark 仓库协作说明（AX）

适用于本仓库的开发和智能体任务。

1. 先读 `README.md`、`docs/ARCHITECTURE.md` 和相关需求文档。需求文档是设计输入，不等于已实现功能。
   **动判定逻辑之前先读 [缺陷总账](docs/DEFECT-LEDGER.md)**：它按错误类型列出已知缺陷、每条的状态（已修·有守卫 / 半修 / 未修）和「什么才算真的改完」。**只修了同类错误中的一个实例，不许标已修**——那份台账存在的唯一理由就是这件事。长度上限的跨语言对照表在 [长度上限对照](docs/LIMIT-PAIRS.md)。
2. 保留未跟踪的原始需求文档和用户数据；不要清理整仓或擅自推送。构建产物在 `app/build/`，由 `.gitignore` 排除。
3. 采集字段必须说明来源、单位与状态。公开 API 优先；普通应用被系统拒绝时记录 `RESTRICTED`，不以 ADB shell 或特权上下文读数冒充 App 可获得的值。
4. `Build.*`、系统属性和 `/proc` 的值可能因应用环境不同而变化。报告应标明观察视角，避免把推断写成事实。
5. 改动采集或 JSON 契约时补单元测试，并运行 `./gradlew.bat :app:assembleDebug :app:testDebugUnitTest`。真机验证需分别记录构建、安装、页面、导出证据；不得以编译成功替代真机结论。
6. 默认本地采集、无后台上传。新增敏感标识或对外传输时，先更新用户提示和隐私文档。
7. 最终汇报区分已验证与未验证，给出 APK 路径、测试结果和剩余限制；Git 推送留给用户手动执行。
8. 修改 LAN 采集字段同时检查 Android 投影和 Go 白名单，按 `group + key` 定位。不要推断旧版报告未保存的值。查询使用 [内网试验手册](docs/LAN-PILOT.md) 的分页和详情接口；验证用独立合成批次，不混入真实报告。
9. 报告库默认长期保留。保留原 PostgreSQL 卷；在合成批次验证分页、搜索和对比后只清理该批次。勿把 JSON 下载当成完整数据库备份。
10. **改了 App 就必须发布到构建中心**，否则其他设备永远收不到更新。App 内「检查更新」只读 `GET /api/downloads/current`，那是构建中心的已发布产物，不是本地 `app/build/` 里的 APK。发布命令：

    ```
    cd backend
    python -B scripts/build_worker.py import-apk <apk 绝对路径> --origin http://<LAN_BIND>:<LAN_PORT> --name "<版本> <一句话>" --publish
    ```

    发布后用 `GET /api/downloads/current` 核对 `version` / `versionCode` / `sha256` 三项；只核对前两项不够，sha256 对不上说明发布的不是刚构建的那个包。覆盖安装要求签名一致（debug keystore 的证书 SHA-256 应与 `signerSha256` 相同），不一致时不能 `adb install -r`，只能卸载重装——那会清掉本机样本，先问用户。

    **debug 包必须显式传服务器地址**：`-PSIGMARK_LAN_URL=http://<LAN_BIND>:<LAN_PORT>`。不传时 `BuildConfig.LAN_ORIGIN` 是空串，`lanEndpoint("")` 返回 null，整条 LAN 链路静默失效——按钮能点、报告能生成、上传请求根本不发出去，而且没有任何报错。发布前用 `Get-Content app/build/generated/source/buildConfig/debug/com/sigmark/app/BuildConfig.java` 确认那一行不是空串。

    **顺序：服务端先升、App 后发**。`submit` 里有一处判断——报告的 `fieldSetVersion` 大于服务端编译进去的 `latestFieldSet` 就回 400 `field_set_ahead`。所以旧服务端 + 新 App 会让**每一份报告**被拒收；反过来旧 App + 新服务端正常（旧 App 按自己的旧字段集校验）。App 一旦发布就没有回滚通道，服务端是唯一可回滚的一侧，让它先承担风险。完整五步与每步的核对动作见 [安装顺序](docs/INSTALL-ORDER.md)。
11. **投影层与协议层的上限必须对齐**。Go 侧放宽了某个字段的长度（例如 `attestationChain` 12288），Android 的 `lanFieldValue` 仍会按统一上限截断；截断后的半截二进制会被上游判成「伪造」，比字段空着更糟。加长字段时两边一起改，并用单元测试钉住（`LanFieldLimitTest`）。
12. **新增「可选增强」型网络调用时，先确认端点挂在哪一组路由下**。采集 App 手里只有报告接口的匿名额度，没有管理令牌；把增强接口挂进 `admin.Group` 会让 App 永远拿 401，然后静默降级。这类错的现场是「代码通了、单测全绿、真机行为永远是降级档」，只能靠挂载位置测试（`TestAttestationChallengeRouteIsAnonymous`）挡住。
13. **真机/本机信息不进版本库**（2026-12-16 泄漏擦洗轮定规，占位符与簇名单见条尾）。进库前两类面都查：**跟踪内容**与**提交消息**。真机序列号、LAN IP、宿主绝对路径、本机用户名、token 默认值属于禁带项——文档用占位符（`<SERIAL-*>`、`<LAN-IP>`、`<REPO>`、`<ROM-TREE>`、`<USER-HOME>`），代码与脚本用回环或环境变量（`SIGMARK_ADB` / `SIGMARK_SERIAL` / `SIGMARK_QA_TOKEN` / `PSScriptRoot` / `parents[2]`），提交消息写报告 id 前缀、通道号、测试名。红队文档簇（`docs/disguise/` 十八份 + `RED-TEAM.md` + `SCORE-REDTEAM.md` + `ADVERSARY-LOOP.md`）**本地独占**，不进库；新红队文档默认进这簇。判定只认审计不认输出：可达 blob 逐 blob 扫模式 + 消息扫模式，两个计数都应为 0（replace-text 的分隔符是 `==>` 不是 `==`，写错静默零命中）。细则与复审命令见 [HANDOFF](docs/HANDOFF.md) 泄漏擦洗轮一节。
14. **判定层变更附双机复算 diff**（2026-12-17 G8 门定规，与「服务端先升」同级）。改动触及判定层（通道判定、汇总改写、登记表判据）时，发布前从 `/api/admin/adversary/survivability` 存一份 before 落盘，发布后再存一份 after，按资产行逐行 diff（S、evaluated、通道状态、缺口）记进[缺陷总账](docs/DEFECT-LEDGER.md)：MI 8 盲测对照组（`adversary_blind_set` 里 kind='model' 的行）与 Pixel 6 实验台资产各一份。盲测集 0 样本时记「行在、样本无」为记名残余；同轮 score 层黄金文件应不变（复算 diff 只看 S 板口径）。第一份真实门禁 diff 是 G7 双样本那轮：Pixel 6 行两样本规则沉默、1 样本资产行降 pending-retest。
