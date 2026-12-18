# SigMark 智能体交接 · 1.43.1 / 字段集 34

更新于 **2026-12-15（Asia/Shanghai）**（正文仍停在 1.21.2 / 字段集 25，覆盖块已更新）。接手先读 [仓库约定](../AGENTS.md) 和本页，再从 [路线图](ROADMAP.md) 选任务。本文区分已实现、已验证和待办；历史记录里的旧规则不代表现行行为。

> **本页正文仍停在 1.21.2 / 字段集 25，下面这段是覆盖它的事实。** 后台已经走到
> **字段集 34**（`latestFieldSet=34`、词典 `sigmark-lan-fields/25`、**246 个静态键**、
> `/readyz` 报 `fieldSet=34`），App **1.43.1（92）** 已发布到构建中心（debug keystore 的
> release 产物），源码侧 `LanFieldSetVersion=34`。
> 第 26–34 轮：26（`bootQemu`）、27（两条固件行）、28（OPP 阶梯）、29（`environment.capBnd`）、
> 30（`system.romArtifactSha256`）、31（证明链 + 服务端挑战值）、32（`environment.kernelProvenance`）、
> 33（`environment.selinuxVendorEvidence`）、34（`environment.fileIntegrity`）。
> **下文所有 25 / 235 / 259 / 241 的数字都已过期**，别照抄。
>
> 规则版本：`sigmark-score/10`、**`sigmark-profile/10`**（正文写 /8）、`sigmark-identity/2`。
> 三支脚本当前实测（2026-12-15 对活后台）：`e2e_check.py` **37/37**、`security_check.py` **35/35**、
> `load_test.py` 全部判定通过。
>
> **上传失败分诊主线（1.35.0 → 1.38.0，全部真机验证）**：1.35.0 把单份失败拆成
> 连不上 / 服务器拒收 / 其它三类（`UploadFailure` 密封类 + 纯函数文案，地址与错误码只从真实
> 配置与响应取）；1.36.0 把「全部上传」批量路径接上同一个分类器（完成文案按类别计数、
> 失败行逐行原因、`failedIds` 从原因表派生）；1.37.0 把 400 家族按错误码拆成**四码**
> （`field_set_ahead` / `attestation_challenge_invalid` / `invalid_asset_key` / `invalid_report`），
> 每码一句处置建议，四条文案两两不相等由单测钉死；1.38.0 把原因落进 ReportShelf v2 的
> `failure` 列（重启不丢，库的第一条真迁移）并给单份上传加批量守卫；L2 上线工程化
> （2026-12-15）加隐私说明页与采集自检页（更多工具菜单）、release 用 debug keystore 签
> 并成为构建中心第一个 release 产物（`build_worker` 的门改包名/单签名者三查）。见
> [缺陷总账](DEFECT-LEDGER.md)「已修（App 侧 1.35.0 / 1.36.0 / 1.37.0 / 1.38.0）」各节。
>
> **L1 证据前移（2026-12-15，1.40.0/87）**：判定链编成 js/wasm 进 App——`verdict_wasm.go`
> （js 构建入口，直接复用 `deviceProfileOf`，两端同一段代码）、`bridge.html`
> （WebViewAssetLoader 给真 origin）、更多工具「本机判定」面板（Compose 展示、WebView 只当计算器）。
> release 构建由 `verdictWasm` 任务重编 wasm（8.4 MB 剥离符号，不进仓库）；debug 不编，面板退化成
> 一句话。真机对照：同一份报告 `dc9df3e3-4c7c-4feb-b268-3a816571c886`，面板与服务端
> `/device-profile` 同 **D / 78 / 0.94 / 10 标签**。见 [缺陷总账](DEFECT-LEDGER.md) L1 一节。
>
> **L4 对抗验证（2026-12-15，雷电 9 台架，1.41.1/89）**：32 个属性键分四档累计擦除
> （身份 12 / 构建 8 / 平台与 CPU 声明 7 / 版本与序列号 5，`su 0 setprop` 不重启），
> 六轮「采集 → 报告库捞 body → PC 代 POST → 两端对照」全程 **D / 71 / 0.73** 同档同分；
> 定罪的是擦不掉的固件/内核通道：桌面 CPU 信息（AMD Ryzen 9 9950X）、SELinux 宽容、
> virtio、认证链 ROOT_NOT_GOOGLE。重启回滚档复原同结果。台架附带发现两条：雷电
> Android 14 内核 **app uid 段 socket() EPERM**（shell/root 放行、应用 uid 全灭，上传在机上
> 走不通，PC 代 POST 绕过）；manifest 的 `usesCleartextTraffic="false"` 在 API 34 真拦、
> API 33 真机放行——补了 `network_security_config.xml` 写死意图。见 [缺陷总账](DEFECT-LEDGER.md)
> L4 一节。
>
> **L3 校准与样本（2026-12-15，1.42.0/90）**：[corpus_report.py](../backend/scripts/corpus_report.py)
> 把服务端全部报告过一遍判定链成语料表（基线 32 行：五通道命中态 + 三轴 + cap + 设备列），
> 面板「导出报告体」做端上出口（报告体落系统下载目录，PC 代 POST 回服务端即进语料）。
> D 占 29/32；第一个真机假阳候选进语料：SM-S911B 真机撞 DECISIVE_FOREIGN_PROFILE
> （samsung 策略 = exynos 假设在骁龙版翻车），cap 改不改拿语料下一轮定。台架发现升级：
> **socket() EPERM 跨设备**——Pixel 6 的 App 上传同样 EPERM（shell nc 同机通），雷电 uid 扫描
> 钉死边界 uid ≥ 10000 全灭、0/1000/2000 全通。见 [缺陷总账](DEFECT-LEDGER.md) L3 一节。
>
> **L3 校准 pass（2026-12-15，1.43.0/91）**：三条 cap 规则拿语料改——samsung 族只确认不指控
> （T1 五文件 ground-truth 扫描：Pixel 6 与 NE2213 逐 token 相同，AOSP 模板残留没有分辨力）；
> FOREIGN_PROFILE 压档要硅身份背书（核集确认声明那颗时画像撞车只扣 30 分不压档；核集撞上
> 别的登记芯片或核集不确认则保留）；内核身份不一致分两类——open 侧缓存类（fd 落 rootfs 连续
> inode、stat 侧真伪文件、内容长度与真机相符 = NE2213 的 13/17 份采集）记 probe_failed 缺口
> 不压档，身份类（fd/stat 至少一侧外来）才是投影。语料重放 **A=2 / B=14 / D=16**（基线
> A=2 / B=1 / D=29）；三行身份类 NE2213 重读为真阳（Mali-G78 + exynos 解码器 + android13 内核
> 声明着 SM8450，gpu_family 定罪改由 PROFILE_UNMATCHED 承担）；SM-S911B 核集逐字是 gs101 那套，
> 压档保留是对的。真机：NE2213 装 91、整体获取 291 项、上传 39、新报告 12d3b5e8 → B/78 无 cap；
> 发布三项核对 sha256 `20f1d536…`。台架记录：serial <SERIAL-NE2213> 这台是 NE2213（此前笔记的
> 「Pixel 6」标签在这台 serial 上记错或中途换过机）。见 [缺陷总账](DEFECT-LEDGER.md) L3 校准一节。
>
> **残余扫描轮（2026-12-15，1.43.1/92）**：账本与路线图从头扫一遍，「未修/半修/观察/未做」
> 逐条落进五个桶之一。修两条：**B5** 内核身份第三种「没结论」——探针没跑（这个内核版本没有
> 这条伪文件）以 `~path` 记在串尾，App 记名单、Go 出 `Skipped`、新码 `PROBE_SKIPPED` 缺口
> （重采没用，查内核版本），与 probe_failed / unparseable 三分；**bootQemu 命名缺口**——
> `virtualModulesGap` 推广成 `namedRefusalGap`，64 行 UNAVAILABLE 不再沉默（replay 逐份对上，
> 0 判定变化）。四条 note 分母前置（counterfactual_rank / blindspot / survivability /
> counterfactual fallback 拆 ①②）；盲区面板拆出 `BlindspotView` 渲染 `downgraded`（H15，
> Web 284 PASS）；文档核销五条（A5 白名单早已在、I5 被双向跨语言守卫取代、时间线规则、
> authenticity 轴、批量删除二次确认——对话框 + 服务器 confirmation 守卫早已在，产品决策：
> 所有批量动作都过对话框）。replay 75 份差异全有归属：+64 bootQemu（本轮）+ 12 probe_failed
> + 11 floor + 8 份 D→B（12-11 基线早于 L3 校准），基线按老规矩重生成。真机：NE2213 装 92、
> 新报告 bf9218d4 → B/78 带 bootQemu 缺口；发布三项核对 sha256 `5f85975b…`。第 12 轮尾巴：
> adversary_snapshots status 列、R1③ overlay product_dir。见 [缺陷总账](DEFECT-LEDGER.md)
> 残余扫描轮一节。
>
> **收口轮（2026-12-15，第 12 轮）**：路线图最后两条未闭环项，**没有 App 改动**（不发新包）。
> **§1738**：`adversary_snapshots` 补 `blindset_status` 列（ALTER 迁移、空串 legacy 行归一成
> excluded），趋势 delta 在总体换过的相邻两天之间不给——清单没读到的那天平均 S 含保留样本，
> 「这一轮比上一轮好还是差」不能悄悄换题；前端 unavailable 行挂徽标、空串拆成两种成因、
> 人话总结先答状态再答方向。**R1③**：型号↔代号表分两栏（codenames / productDirs，NE2213 目录
> ym 与代号 ovaltine 不同名，14 份真机采集实证），`modelProductDirMismatch` 只出缺口一档
> （矛盾档跟 R1② 一起等标定），注册表接批 4 尾部（批 4 顺序钉内联序，这条无顺序语义）。
> 重放 75 份：0 判定变化、+2 缺口且都是真阳（NE2213 伪装件抄 oriole 目录、Pixel 6 Pro 声明
> Pixel 6 目录）。语料观察：库内 112 份、未回收站 36 份（12-11 基线 75 份里 73 份后来进了
> 回收站），基线按当前导出约定重生成。服务端重建上线：当日快照行落 `excluded`、history 带
> `blindSetStatus`。见 [缺陷总账](DEFECT-LEDGER.md) 收口轮一节。
>
> v2.0 五条路线与红蓝攻坚基础设施（S 存活率、`adversary_moves`、盲测集）不变，见下段。
>
> **仍未验证的部分（不要当成已做）**：批量路径的「其它」分支与单份上传的批量守卫只有
> 单测（真机造不出既非 socket 故障也非 HTTP 状态码的异常、也造不出「预览已开+批量在跑」）；
> `qa_device_profile.py` 常量已修到 34 / `sigmark-lan-fields/25` / `sigmark-profile/10`
> 且整轮容器回归跑过（2026-12-15 全 PASS），但 `--browser` 档没跑；浏览器 QA 需要
> 真实部署地址与管理员令牌。
> L1 的两条：面板与服务端只核到**头部三字段 + 决定性项 + 首条扣分 + 标签状态**逐条对上，
> 十个标签的 evidence 行没有逐行 diff（wasm 与服务端同函数，风险在解析层，解析层有 5 条单测）；
> debug 构建的「引擎没编」退化分支只有代码路径、没拍真机。
> L4 的两条：model 擦空后声明轴覆盖停在 0.33 没再掉，是声明轴对空值的兜底还是别的原因，
> 没拆到轴内看；雷电 socket() EPERM 只定位到 uid 段（shell 2000 放行、10085/10107 全灭），
> 没落到 LSM/eBPF 的哪一层。
> L3 的三条：qa `--browser` 已跑通（playwright chromium 补装 + 13 支 QA 脚本 pageerror 过滤 + lab.cjs 字段集 12→25 + device-dossier 空清单分支，
> pageerror 放行 chromium 新版的 `Transition was skipped` 噪声）；隐私纯离线分支整页渲染有截图，
> 但页底「本次构建 · 纯离线构建」块在折叠线下、Pixel 6 上对话框列的拖拽滚不动它，手势失效
> 记观察项；检查更新的 release 升级路径只有失败分支的真机证据（90→87 降级被 install 拒绝 +
> 台架 App 网络死落「检查失败」），成功分支被这两件事挡着，路由有 Go 测试。
> 残余轮的两条：B5 的跳过路径**真机没走过**——NE2213 五条探针全跑通，1.43.1 首采
> bf9218d4 没有 `~path` 行；跳过形状由两端单测（Go 解析三分 + Kotlin parse）与语料重放的
> 解析层钉住，真机首条 PROBE_SKIPPED 要等一台缺伪文件的内核；bootQemu 命名缺口只在
> 活后台核到一份新采集（bf9218d4 的 `behavior:UNAVAILABLE:system.bootQemu`），控制台
> 缺口列表的渲染没拍屏。
> 收口轮的两条：§1738 的「清单没读到」分支只有单测——真机要制造一次 blind-set 查询失败，
> 写入路径只走过 excluded；R1③ 的两条真阳都来自 12-11 语料重放，没有一台真机现场报过
> 这条缺口（NE2213 诚实件沉默是预期，伪装件的缺口要等下一次台架伪装）。
> **——两条都已在 2026-12-16 的真机验证轮走完，见下一段。**
>
> **真机验证轮（2026-12-16）**：上面收口轮的两条未验证项在活后台 + 台架上走完，没加新设备。
> **§1738**：`blindSetFlags` 只查 `adversary_blind_set` 一张表，配方因此是改表名制造一次真失败——
> fleet 落 `unavailable`、note 改口、日志 `relation "adversary_blind_set" does not exist`、
> 当日行 ON CONFLICT 覆写、history 相邻两天 delta 抑制、控制台徽标 +「不可比」文案，
> 拍屏 `output/adversary_trend_unavailable.png`（脚本 `backend/web/qa/adversary-trend.cjs`）；
> 改回表名回退 `excluded`。**R1③**：画像矩阵（`com.ym.profilematrixdriver` 的
> `APPLY_PROFILE --es profile_id`，15 个画像；物理硬件是 Pixel 6，台架基线 oneplus_10_pro）
> 切 pixel_6 采集 `b5b1a4aa`——真机现场报出 `MODEL_PRODUCT_DIR_MISMATCH`（product_dir=ym
> 不在 Pixel 6 两栏，0 分不压档）；切回 oneplus_10_pro 采集 `d86f3349` 沉默。顺带两条新观察：
> 逐 UID 画像层是**逐进程缓存**（活进程保留旧 epoch 映射，7e3cd19d 是这形状，force-stop 才换）；
> rro 通道跟画像走、product_dir 不跟——`conflict:rro!=product_dir` 行是画像切换的指纹。
> 见 [缺陷总账](DEFECT-LEDGER.md) 真机验证轮一节。
>
> **同日下午补记**：切换与身份读数各归各位——切换走 `com.ym.deviceprofile` 的 UI（厂商下拉 →
> 搜索 → 机型行两级选择器 → 应用实验画像 → 实验确认对话框「确认实验应用」），清除画像恢复真机；
> 身份读数全部取上传报告，不再 adb shell getprop。三份报告：`e8029606`（pixel_6 经 UI 应用，
> 缺口出声 82/B）、`8642a78a`（清除画像恢复真机，缺口照旧出声 94/B——ym 是 ROM 的 /product/overlay
> 目录，不是画像 artefact；真机还露 vendor_dir=oriole / sku=GR1YH，cpufreq/gles 读到了）、
> `a7e80f99`（oneplus_10_pro 经 UI 回基线，九条 undetermined 台架形状、无 R1③，72/B）。
> 新观察：清除→重apply 一圈后 rro 通道不跟画像切回（a7e80f99 的 NE2213 画像下读 rro:oriole，
> 广播路径同画像读 rro:lemonadep）——「rro 跟画像走」加限定：跟的是首次激活。
> 路线见 [ROADMAP-V3](ROADMAP-V3.md)：W1 台架走查脚本 → W2 rro 多代号折叠 → W3 评分校准
> （三份真机扣分盘点已落总账）→ W4 积压分诊 → W5 第二 OEM（硬件门控）。
> W1 同日落地：`backend/scripts/bench_profile_walk.py`，clear/apply×2 三走全绿
> （`18e76407` / `aa9d57d7` / `a907ab43`）；机型选择走品牌→机型选择器弹窗，**不走搜索框**
> （搜索框路径每次都撞 Gboard 翻译按钮）。W2 同日落地：rro 多代号 `rroMulti` 注记行
> （App 1.43.2(93) 已发布，真机 `8b92d8dd` 出声 `rroMulti:lemonadep,ym`）。
> W3 同日落地：扣分分类（disagreement / observation）+ R11 作用域 + golden 四份；
> 真机 `9472ff22` 诚实件 **94/A**（校准前 94/B）。
> W4 同日分诊：H10/H11/H15/§1732 结项，H16 Web 侧修，BL26 内边距修（1.43.4(95)，
> 真机 `48af4cca` 上 128/下 126），散文顺序两处记不修；W5 第二 OEM 清单
> （[SECOND-OEM-CHECKLIST.md](SECOND-OEM-CHECKLIST.md)）纸面结项，执行硬件门。
>
> 已修的性能债：`/api/admin/core-families` 从 **793 ms 降到 23 ms**（物化 CTE，`shared hit` 58 315 → 571，
> 结果 md5 一致）。前端：导航按任务分组、7 个分析页路由级分包（首屏 597 kB → 413 kB / gzip 137 kB）、
> 共享数据层 `api-cache.ts`。详见 [控制台页面](WORKSPACE-UI.md)、[测试·压力·安全](TESTING-STRESS-SECURITY.md)。

## 现在交付到哪里

| 层 | 当前状态 | 以什么为准 |
| --- | --- | --- |
| Android | **1.21.2（50）已发布到构建中心**，Android 8.0 / API 26 起；采集、本机判断、实测硬件核对、overlay 代号与证据串核对、内核口径核对已实现 | [构建配置](../app/build.gradle.kts)、[Android 投影](../app/src/main/java/com/sigmark/app/lan/LanDetails.kt) |
| 内网后台 | 代码与部署均已支持 LAN JSON `schemaVersion: 4`、最新字段集 **25**（`latestFieldSet=25`、词典 `sigmark-lan-fields/16`、235 个静态键、`maxFields` 分档 `>=25 → 259`） | [协议白名单](../backend/cmd/sigmark/protocol.go)、[部署手册](LAN-PILOT.md) |
| 默认更新 | **已是 1.21.2（50）**。构建中心 job id `b62209513e1b43c991ae4964dbf248a0`，发布方式 `build_worker.py import-apk --publish`；`GET /api/downloads/current` 返回 `version=1.21.2 versionCode=50 size=12006913 sha256=85ec158f… signerSha256=e424900e…`。下载渠道不再是 1.16.0（43） | 管理端「构建中心」与 `GET /api/downloads/current`，两者分别核对 |
| 规则 | 字段词典 `sigmark-lan-fields/16`（235 个静态键）；观测风险 `sigmark-observation-risk/5`；复测 `rom-evidence/6`；资产画像 **`sigmark-profile/8`**（新增 `sdm845` 登记会改变该家族设备的判定结果，故升版；证据行仍 10 条、标签仍 10 个）；仓库身份分布 `sigmark-identity/2` | [检查口径](SECURITY-EVIDENCE.md)、[复测契约](REGRESSION-WORKFLOW.md) |
| 真机闭环 | 1.21.2 在 **Pixel 6（改装）与 Xiaomi MI 8（未改装，API 29）两台**上完成安装、本机采集（各 258 项）、证据导出与**真实上传**（Pixel 6 报告 `745264e0…`／归档 207 项／`state=hit`；MI 8 报告 `77e577c1…`／归档 204 项／`state=not_observed`），两台均 `assetLinked=true` | [设备验证记录](DEVICE-VALIDATION.md)，勿用浏览器模拟或构建成功代替 |

**试装 APK（当前主机、Git 忽略的构建产物）**：`<REPO>\app\build\outputs\apk\debug\SigMark-1.21.2-LAN-debug.apk`（1.21.2 / 50，字段集 25，**12 006 913 字节**，已注入 LAN 地址 `http://127.0.0.1:48272`，手机端上传入口可用）。SHA-256：`85ec158ffa40737f70c2c0988b1e85bf3e114c22ddd1948362cec337ae134833`。**此版已发布到构建中心**（job id `b62209513e1b43c991ae4964dbf248a0`，`signerSha256=e424900e…`）。此前所有散列（`b80abba5…`、`30e015d3…`、`0debb136…`）**全部作废**，中间产物不再可用。1.21.2 相比 1.21.0 多了两处实质改动：`SafeReader.listNames` 改为先 `Os.stat` 再列举（修掉「被拒目录被报成目录不存在」的真实缺陷），以及 SoC 登记表新增 `sdm845`。更早的 1.21.0（`b80abba5…`）、1.20.0（`4fa62aab…`）、1.19.0（`d5152b1c…`）、1.18.0（`525c21ba…`）与 1.17.0（`aff1a40f…`）仍在同目录。重新构建后应重新校验版本、来源地址、签名和散列；不同构建主机可能没有同一签名密钥。

**源码交接**：2026-11-25 主工作目录 `<REPO>`，分支 `main`，HEAD `37cd7cf`，包含多轮尚未提交的修改和新文件。只拉取 HEAD 会漏掉当前实现。接手先执行 `git status --short`，保留现有修改；若另建工作环境，先确认当前工作树的源码如何交接。尤其别漏掉 `IdentityConsistency.kt`、`HardwareConsistency.kt`、`SecurityProbes.kt`、`identity_consistency.go`、`hardware_facts.go`、`lan-projection-v25.txt`、`lan-projection-v24.txt`、`lan-projection-v23.txt`，也要保留现有的历史对照新文件。交接源码不夹带 `.env`、签名密钥、真实报告或整个数据库卷。

## 采集与结论的边界

1. **产品主流程**：手机「整体获取」→ 本机保存并检查 → 用户选择报告、预览并确认上传 → 后台打开归档即检查。上传不会再次采集。App 使用普通应用权限；验收不使用 ADB、root 或其他观察者补齐 App 读数。
2. **同义核对证明的是“改写是否完整”，实测核对才碰到硬件。** 字段集 21 的型号／设备代号／SKU 三对读数可能被同一改写层一起覆盖，全一致也只能说改写自洽。字段集 22 另加三条不走声明链的通道：`/proc/cpuinfo` 的全分块 MIDR、`/proc/meminfo` 与 `sysconf` 的内存口径、EGL 报告的 GPU 字符串；字段集 23 再加一条构建产物通道：`/proc/self/maps` 里 framework RRO overlay 文件名带的产品代号；字段集 24 再加两条**内核写入值**：`/sys/devices/system/cpu/cpu{N}/cpu_capacity` 的算力权重序列，和 `/proc/meminfo` 的 `CmaTotal` 预留连续内存池；字段集 25 把 overlay 代号扩成**多路径冗余证据串** `environment.overlayEvidence`（`rro:` / `idmap:` / `vendor_dir:` / `product_dir:` / `system_ext_dir:` / `odm_dir:` / `sku:` / `soc:` / `conflict:`）。任何一条与声明冲突都只提示核对测试条件，仍不判定设备真伪；SoC 不在登记表内、或实测值不在登记表内一律记未确认，不猜。伪装面与盲区的完整清单见 机型伪装可覆盖面与盲区（本地文档，不进版本库）。
3. **把证据缺口与异常分开。** `RESTRICTED` 是明确拒读，`UNAVAILABLE` 是未上报／无有效值，`ERROR` 是读取失败，`NOT_ARCHIVED` 是后台判定归档缺行，不是 App 写入的采集状态。任一可比对有差异才提示复核；部分读数一致仍不是完全覆盖。旧报告保持原样，新派生规则可以复算但不回写。
4. **历史 6 项是外部对照，不是 App 的 6 项异常。** 它来自早期 App 报告和同机电脑 ADB 读数，保持在默认收起的「辅助对照 · 外部记录」。同资产页可能显示来源报告的历史对照；不代表当前样本重采到了同样差异，不纳入 App 分级、风险依据导出或设备身份验证。不要以“凑齐 6 项”为验收指标。
5. **界面与隐私**：首页和上传确认页只放结论、必要提示和主要操作。字段键、来源、详细原因留在可展开详情和导出；不增加唯一设备标识或后台自动上传。资产归组是显式关系，不用于确认物理设备身份。
6. **上传被 400 拒收时，先查字段集是否对齐，不要先怀疑设备时间。** 客户端 `LanFieldSetVersion` 现在是 25，后台 `latestFieldSet` 也曾短暂落后过（23→24→25 都经历过）；两者不一致时后台会**整份拒收**，而客户端把 400 统一提示为「报告未通过校验。请检查设备时间，刷新采集后重试。」（[LanReport.kt:131](../app/src/main/java/com/sigmark/app/lan/LanReport.kt)），这条文案会把排查方向带偏。正确顺序是：① 比对手机 App 的字段集与后台 `GET /api/admin/field-dictionary` 的 `latestFieldSet`／`dictionaryVersion`；② 再看报告 `capturedAt` 是否越界；③ 最后才怀疑设备时间或签名。在客户端把这条提示按错误码细分之前，交接和现场排查都要按这个顺序走。

## 接手优先级

### P0 · 字段集 25 的后台闭环（已完成）＋ 三项遗留收口（已完成）

**本轮（1.21.2 / 50）已完成**：上一版列的「已知未覆盖项」第 1、2、3 条全部做掉了，并额外登记了一个 SoC。

1. **仪器测试（原第 1 条）**：新增 `app/src/androidTest/java/com/sigmark/app/collector/SafeReaderInstrumentedTest.kt`，**22 条断言全 PASS**。跑法是 `-e probe`，不是 `-e class`（runner 是手写 Instrumentation）：

   ```powershell
   adb -s <serial-custom> shell am instrument -w -e probe safereader com.sigmark.app.test/com.sigmark.app.CapabilitySmoke
   # → SafeReader instrumented: 22 passed, 0 failed
   ```

   覆盖 `cpuCapacitySignature` 9 条（非空、每段正整数、无重复段、`maxCores=1` 只有一段、`maxCores=0` 返回 null、段数不超存在核心数）与 `listNames` 13 条（可读目录 `/proc/self/task`、升序、默认上限 64、`maxEntries=3`、不存在路径、被拒目录 `/data/resource-cache`）。

2. **浏览器 QA（原第 2 条）**：`backend/web/package.json` 加 devDependency `playwright ^1.65.1`（**不下载自带 Chromium**，用系统 `channel:'chrome'`，回落 `msedge`）；新增 `backend/web/qa/run-browser-qa.cjs` 与 `backend/web/qa/README.md`，加 `"qa": "node qa/run-browser-qa.cjs"`。对着真实部署 `http://127.0.0.1:48272` 实跑，两个脚本 PASS。同时修掉三处**脚本假设问题**（不是 UI 缺陷）：`details[open]` 计数过严（真实报告有 11 个展开项，因 `device-profile.tsx:61` 在有历史时额外渲染 `data-profile="identity-history"`）、`ROM-B`／`未授予精确位置` 是种子数据假设、`/errno=13/` 撞 strict mode。

3. **SKU per-UID 跨机型（原第 3 条）**：第二部手机是 **Xiaomi MI 8（`dipper`）API 29、内核 4.9.186、未改装**。结论有反转——per-UID 改写**不是 Android 行为，是改机层行为**：未改装机上 `ro.boot.hardware.sku` 根本不存在（两个 UID 都读空），`model`／`device` 两 UID 一致。因此「属性一律按 UID 改写」收窄为「**被改装的设备上属性按 UID 改写；未改装设备上两个 UID 一致**」。详见下文「真机 B」与 [设备验证记录](DEVICE-VALIDATION.md)。

4. **新增 SoC 登记 `sdm845`**：画像规则因此 `sigmark-profile/7` → **`/8`**（新增登记会改变该家族设备的判定结果）。登记内容 label `Snapdragon 845`、cores `0x802`／`0x803`、gpu `adreno`、alias `snapdragon 845`，**capacities 与 cmaMiB 故意留空**（内核 4.9 不暴露 `cpu_capacity`；`CmaTotal` 是设备树值不是 SoC 常量，不猜），通过 `ro.board.platform` 解析（API 29 没有 `ro.soc.model`）。证据行仍 10 条、标签仍 10 个。

**本轮还修掉一个真实缺陷（重要）**：仪器测试暴露了 `listNames` 的行为错误——原来 `File.list()` 对「不存在」和「无权限」都返回 `null`，两者都落到 `UNAVAILABLE / NOT_REPORTED`，**被拒的目录被报成「目录不存在」**，这正是伪装检测最不能犯的错（把「读不到」当成「没有」）。现在先 `Os.stat(path)`：stat 抛 ENOENT/ENOTDIR → `UNAVAILABLE / NODE_MISSING`（errno 有值）；stat 成功但不是目录 → `UNAVAILABLE / NODE_MISSING`（detail「该路径存在但不是目录。」）；stat 成功但 `list()` 返回 null → **`RESTRICTED / ACCESS_DENIED`，errno=13**，detail「目录存在（stat 可见）但列出条目被拒绝，不能据此断言其中没有文件。」；正常 → `AVAILABLE`，升序、截断。实测 `/data/resource-cache` 从 `UNAVAILABLE/NOT_REPORTED` 变为 `RESTRICTED/ACCESS_DENIED errno=13`；`SecurityProbes.scanOverlayDir` 相应简化为只看 `RESTRICTED`。

**上一轮（1.21.0 / 48，字段集 25 主功能）已完成**：Pixel 6 采集 258 项、归档 207 项、`fieldSet=25`、`assetLinked=true`；后台 `latestFieldSet=25`、词典 `sigmark-lan-fields/16`（235 项）、`maxFields >=25 → 259`、`/readyz` ready。当时报告 `7c786f17-5652-4070-8e86-42066093200e`（`requestId=5b1dbad0-7f74-42d2-b48c-4778e280213d`）。1.21.2 上真机重采后报告换成下面这一组。

**再上一轮（1.20.0 / 47，字段集 24）已完成**：快照 257 项、归档 206 项、报告 `c0f517f1-5bc6-4766-a7ae-3c507bf4c07d`（`requestId=a9fa8fbf-424c-4d59-b82d-0e427b84c030`）；`cpu.cpuCapacity = 160/498/1024`、`memory.cmaTotal = 652 MiB` 两条均与 `gs101` 登记值一致而与声明 `mt6985` 冲突。

**仍未覆盖，属于下一步**：

1. 换机型复测：API 26–28 与其它非 AOSP ROM 上核对 `cpu.cpuCapacity`、`memory.cmaTotal`、`environment.overlayEvidence` 的可读性与状态。设备类别来自人工登记，不从型号字符串反推。目前只有 Pixel 6（改装）与 MI 8（未改装，API 29）两台样本。
2. 后台稳定性对照：由操作者分别确认上传两台设备的真机样本，不改变全局接收批次或历史报告。合成数据只进临时隔离栈。
3. 兼容性收口：确认字段集 21–24 客户端仍能被接收，v25 新键在 v24 报告里被拒绝（`environment.overlayEvidence` 的 `since=25`）。
4. 登记表补全：`mt6985`、`sm8550`、`sm8450`、`sm8250` 的 `capacity_profile` 与 `CmaTotal` 目前为空，只有 `gs101` 有值；`sdm845` 是**故意留空**（见上）。补之前，这两条通道对非 Tensor 机型只能判未确认——这是设计如此，不是缺陷。
5. 回滚风险：回滚到字段集 22 会让 v23+ 客户端整份 400，而客户端提示是「请检查设备时间」，完全误导。回滚与兼容细节见 [发布与回滚兼容](RELEASE-COMPAT.md)。
6. **`sku:` 通道只是旁证**：被改装的 Pixel 6 上 `ro.boot.hardware.sku` 在 shell（`GR1YH`）与 `run-as`（`23078PND5G`）之间分裂，App 侧声明 SKU 与三个 overlay 候选都不匹配，按设计退回「逗号并列全部候选」（`sku:g9s9b,gb7n6,gr1yh`）。它**不参与代号判定**，代号仍由 `rro`／`vendor_dir`／`product_dir` 裁决。未改装的 MI 8 上该属性**根本不存在**（两个 UID 都读空），因此这条通道在旧机型上是诚实降级。

### P1 · 提升判定质量，先不扩大采集范围

- **统一身份子规则的跨栈用例**：补一份 Kotlin、Go、TypeScript 共用的固定样本表，覆盖同义匹配／冲突、部分匹配、拒读、占位符、旧字段集、API 30/31 边界、非等价主板／平台、外部对照不进入分级。断言可比对数和结果；手机与后台的整体分级有各自口径，不把身份子规则一致等同于两端总体标签相同。
- **传感器指纹值得做，相机指纹明确不做**：复测确认传感器侧 App 的 37 项与 shell 的 `Total 37 h/w sensors` 逐项同名同 vendor，全是 Pixel 6 原厂器件，可作 `type + name + vendor` 通道；相机侧改机层注入了整个假 HAL provider（`ICameraProvider/ym/0-1`，设备 `ym/42`、`ym/43`），App 只看到伪造的 2 路，真机 `internal/0`、`internal/1` 不可见——通道已被接管，拿它当指纹等于用伪装层的答案审伪装层。细节见 [传感器与相机指纹级比对](SENSOR-CAMERA-FINGERPRINT.md) 与 伪装面与盲区（本地文档，不进版本库） 第三节第 6 小节。
- **分清可读性与 ROM 回归**：从同一资产、较早、测试条件相近的基线出发；字段集变化与权限变化单列。结合已上线的 AVC/GLES、网络、GNSS 等按已知条件复现；防止把同一资产的重复采样当作许多独立设备。ROM 团队只接收实验编号、构建、可复现步骤和必要的脱敏读数，不把跨来源差异作为修 ROM 的直接结论。

### P2 · 有明确需求才另立功能

- 独立设备证明是后续功能，与当前本机密钥自测、App 声明和配置摘要分开。先明确参考设备、验证策略和隐私边界，再设计测试，保持“不支持、未执行、验证失败”可区分；不把此项列为已交付。
- 新字段须先说明它回答什么问题、设备/API 适用性、来源／单位／状态和获益。若确需上传，再同步修改 Android 投影、Go 白名单、词典、共享注册表、隐私提示和兼容测试；不改写旧报告。

## 代码入口与复验

| 任务 | 入口 |
| --- | --- |
| App 采集与冻结 | [DeviceCollectors.kt](../app/src/main/java/com/sigmark/app/collector/DeviceCollectors.kt)、[SafeReader.kt](../app/src/main/java/com/sigmark/app/collector/SafeReader.kt)、[MainViewModel.kt](../app/src/main/java/com/sigmark/app/MainViewModel.kt) |
| 端上结论与上传交互 | [IdentityConsistency.kt](../app/src/main/java/com/sigmark/app/security/IdentityConsistency.kt)、[HardwareConsistency.kt](../app/src/main/java/com/sigmark/app/security/HardwareConsistency.kt)、[DevicePosture.kt](../app/src/main/java/com/sigmark/app/security/DevicePosture.kt)、[SecurityPanel.kt](../app/src/main/java/com/sigmark/app/SecurityPanel.kt)、[LanReportDialog.kt](../app/src/main/java/com/sigmark/app/lan/LanReportDialog.kt) |
| LAN 契约锁步 | [LanReport.kt](../app/src/main/java/com/sigmark/app/lan/LanReport.kt)、[v25 共享字段表](../app/src/test/resources/lan-projection-v25.txt)（235 行；旧版对照仍在 [v24](../app/src/test/resources/lan-projection-v24.txt)、[v23](../app/src/test/resources/lan-projection-v23.txt)）、[protocol.go](../backend/cmd/sigmark/protocol.go)、[field_dictionary.go](../backend/cmd/sigmark/field_dictionary.go) |
| 后台观测与历史 | [security-rules.ts](../backend/web/src/security-rules.ts)、[risk-assessment.ts](../backend/web/src/risk-assessment.ts)、[identity_consistency.go](../backend/cmd/sigmark/identity_consistency.go)、[device_profile.go](../backend/cmd/sigmark/device_profile.go)、[hardware_facts.go](../backend/cmd/sigmark/hardware_facts.go)、[identity_summary.go](../backend/cmd/sigmark/identity_summary.go) |
| 独立历史对照 | [observation-panel.tsx](../backend/web/src/observation-panel.tsx)、[identity_review.go](../backend/cmd/sigmark/identity_review.go)，不接入 App 观测分级 |
| 专题文档 | 机型伪装可覆盖面与盲区（本地文档，不进版本库）、[overlay 代号多路径冗余抽取](OVERLAY-ROBUSTNESS.md)、[传感器与相机指纹级比对](SENSOR-CAMERA-FINGERPRINT.md)、[发布与回滚兼容](RELEASE-COMPAT.md) |

已落地并验证（字段集 25）：`protocol.go` 新增 `environment.overlayEvidence`（`since=25`，值域 `^[a-z0-9_,]+$` 的通道串，含冲突串校验），`maxFields` 增加 `>=25 → 259` 分档；`field_dictionary.go` 升到 `latestFieldSet=25`、词典 `sigmark-lan-fields/16`（235 个静态键），部署后 `/api/admin/field-dictionary` 已确认；fixture `lan-projection-v25.txt` 235 行；手机侧 `SecurityProbes.kt` 新增多路径抽取（`maps` 的 framework RRO → `maps` 的 idmap → 四个分区 overlay 目录扫描），目录列举走 `SafeReader.listNames`（`bounded` 400 ms 包裹 + `Os.stat` 三态判别），`LanReport.kt`／`LanDetails.kt` 同步白名单。画像规则已升到 **`sigmark-profile/8`**：新增 `sdm845` 登记，证据行仍 10 条、标签仍 10 个。

真机 A（Pixel 6，改装机，1.21.2 / 50，APK SHA-256 `85ec158f…`）：本机快照 258 项，LAN 归档 **207** 项，`fieldSet=25`，`assetLinked=true`。真实上传报告 `745264e0-3227-452b-bb87-65f9bd314fe9`（`requestId=70233f02-5043-445b-ae11-28e2a901f906`），后台 `hardware_declaration_conflict` **`state=hit`**，10 条证据全 `AVAILABLE`，含 `cpu.cpuCapacity=160/498/1024`、`memory.cmaTotal=652 MiB`。两条 overlay 字段实测值：

- `environment.overlayEvidence = AVAILABLE · rro:oriole / vendor_dir:oriole / product_dir:oriole / sku:g9s9b,gb7n6,gr1yh / soc:gs101 · /proc/self/maps + /vendor|product|system_ext|odm/overlay`
- `environment.overlayDeviceCodename = AVAILABLE · oriole · /proc/self/maps`（旧字段保留不变）
- `overlay_codename` 行 = `REVIEW · 属性报告的设备代号为 corot，镜像 overlay 记录的却是 oriole。…`

**`sku:` 段的偏差已实测解释**：设计预测 `sku:gr1yh`，真机是 `sku:g9s9b,gb7n6,gr1yh`。因为改装层的按 UID 改写也覆盖了 `ro.boot.hardware.sku`——shell 读到 `GR1YH`，`run-as com.sigmark.app` 读到 `23078PND5G`，App 侧声明 SKU 与三个候选全不匹配，按设计退回逗号并列。**这是设计正确降级**，`sku:` 只作旁证、不参与代号判定。详见 [overlay 代号多路径冗余抽取](OVERLAY-ROBUSTNESS.md) §3.4。

真机 B（Xiaomi MI 8 / `dipper`，**未改装**，API 29，内核 4.9.186，1.21.2 / 50）：本机快照 258 项（`AVAILABLE=233`、`UNAVAILABLE=21`、`RESTRICTED=4`），LAN 归档 **204** 项，`fieldSet=25`，`assetLinked=true`。真实上传报告 `77e577c1-c84b-4c5e-bb53-a9fe882be7bf`（`requestId=63807aa3-da73-45d7-b6af-9836352b38d0`）。后台 `/device-profile` 返回 `ruleVersion=sigmark-profile/8`、10 个标签、`hardware_declaration_conflict` **`state=not_observed`**（一致，不是 hit）。证据行实测值：`memory.totalRam/physicalRam/kernelMemTotal` 全 `5.50 GiB`；`cpu.cpuParts = 0x51:0x802×4 / 0x51:0x803×4`；`runtime.glesRenderer = Adreno (TM) 630`；`system.device = dipper`；`memory.cmaTotal = 200 MiB`；`system.socModel = NOT_ARCHIVED`（API 29 无 `ro.soc.model`）；`environment.overlayDeviceCodename = UNAVAILABLE`；`cpu.cpuCapacity = UNAVAILABLE`。

**MI 8 的两个降级事实要记住**：① 内核 4.9 不暴露 `cpu_capacity`，`cpuCapacity` 记 `UNAVAILABLE/NOT_REPORTED`——**不是 0，不是猜**；② MIUI 的 overlay 是自有命名（`CarrierConfigResCommon.apk`、`AccentColorBlack` 等），没有 `__device_user__auto_generated_rro` 模式，`overlayEvidence` 记 `UNAVAILABLE`。这两条恰好证明新字段在旧内核／非 AOSP ROM 上是**诚实降级**，不是崩掉。

上一轮（1.21.0 / 48 / 字段集 25 主功能）记录：Pixel 6 报告 `7c786f17-5652-4070-8e86-42066093200e`、归档 207 项。再上一轮（1.20.0 / 47 / 字段集 24）：快照 257 项、归档 206 项、报告 `c0f517f1-5bc6-4766-a7ae-3c507bf4c07d`；`cpu.cpuCapacity = 160/498/1024`、`memory.cmaTotal = 652 MiB`。再上一轮（1.19.0 / 字段集 23）：Android 单测 115 项、采集 255 项、报告 `4263018e…`、归档 204 项、8 条证据。

测试（1.21.2 完成时点）：Android JVM 单测 27 类 / **139 项** / 0 失败；Android **仪器测试 22 条断言全 PASS**；Go `go test -count=1 ./...` 全绿、`go vet` 干净；Web `npm test` **85 / 85 / 0**、`npm run build` exit 0；**浏览器 QA 两个脚本 PASS**。字段集 26 落地后这些项数会变，以最新一次运行为准。

**已知未覆盖（真实限制，不要写成已完成）**：
1. `cpuCapacitySignature` 的 ENOENT 跳过分支、`bounded` 的 400 ms 超时分支、`cpuCapacity` 的非 ENOENT errno 分支**仍然测不了**：`cpuCapacityBase` 是私有常量无法注入，本机 cpu0–cpu7 八个 `cpu_capacity` 全部存在且可读，超时分支需要卡死的挂载点才能复现。
2. `backend/scripts/qa_device_profile.py` **已过期且未修**：它硬断言 `latestFieldSet==21`、`dictionaryVersion=='sigmark-lan-fields/12'`、`ruleVersion=='sigmark-profile/5'`、9 个标签、`buildId=='ROM-B'`、字段集 12，而现在分别是 25 / `/16` / `/8` / 10 个标签 / 真机值。它会在跑到浏览器之前就失败。
3. MI 8 的 `cpu.cpuCapacity` 与 `environment.overlayEvidence` 降级路径**只在 MI 8 一台旧内核机上验证过**；API 26–28 与其它非 AOSP ROM 未测。
4. 回滚风险（见 [发布与回滚兼容](RELEASE-COMPAT.md)）：回滚到字段集 22 会让 v23+ 客户端整份 400，而客户端提示是「请检查设备时间」，完全误导。

已收口（1.21.0 起）：目录列举不再用 `java.io.File(path).list()` 直读，改走 `SafeReader.listNames`（`bounded` 400 ms 包裹、升序、截断 64 项），1.21.2 又补上 `Os.stat` 三态判别，修掉「被拒目录被报成目录不存在」。

本轮未执行：`backend/scripts/qa_device_profile.py` 的更新（见上第 2 条），以及 API 26–28 机型上的复测。

复验命令（分别在仓库根、`backend/`、`backend/web/`）：

```powershell
# 仓库根：Android 构建和本地单测；试装联网包另按 LAN-PILOT 配置地址
.\gradlew.bat :app:assembleDebug :app:testDebugUnitTest

# 仓库根：仪器测试（runner 是手写 Instrumentation，用 -e probe 不是 -e class）
adb -s <serial-custom> shell am instrument -w -e probe safereader com.sigmark.app.test/com.sigmark.app.CapabilitySmoke

# backend：Go 单测和隔离集成；脚本自建临时容器，不写线上库
go test ./...

# backend/web：前端单测、构建、浏览器 QA（QA 脚本需要真实部署地址与 admin token）
cd backend/web
npm.cmd test
npm.cmd run build
$env:SIGMARK_QA_URL='http://127.0.0.1:48272'
$env:SIGMARK_QA_TOKEN='<ADMIN_TOKEN>'
$env:SIGMARK_QA_DOSSIER_ASSET='<ASSET_ID>'
npm.cmd run qa
```

浏览器 QA 用系统 Chrome（`channel:'chrome'`，回落 `msedge`），**不下载自带 Chromium**；说明见 [backend/web/qa/README.md](../backend/web/qa/README.md)。注意 `backend/scripts/qa_device_profile.py` 目前**已过期**（断言的是字段集 21 / `sigmark-profile/5`），会在跑到浏览器之前失败，见「已知未覆盖」第 2 条。

Web 修改前按 [仓库约定](../AGENTS.md) 使用 Modern Web Guidance。浏览器回归用 `npm.cmd run qa`（Playwright + 系统 Chrome，见 [qa/README.md](../backend/web/qa/README.md)），不再需要手配 Playwright 下载 Chromium；隔离脚本仍可加 `--browser`。线上检查只读，维护升级只重建 API，保留 PostgreSQL 容器与卷。记录健康、公开版本、新契约及抽检散列；报告 JSON 或 ZIP 不是数据库备份。

## 观感与体验审计（2026-12-16 收口，1.43.5 / 96）

逐页截图审计（Web 12 工作区 + 阅读页全幅、窄屏三页、App 四屏）→ 修复 → 复拍。
全表与证据路径在 [缺陷总账 §观感与体验审计](DEFECT-LEDGER.md)；这里只记接手要知道的：

- **阅读页与构建记录是两堵墙**：225 项分类全展开 14120px、87 条构建记录 8573px。
  现在分类组缺省只开第一组（筛选自动开全、跳转先展开再滚入），构建记录 15/页带分页器。
- **对抗攻防通道列的真凶是 `table-layout:fixed`**：七列均分把徽章容器挤到 175px，
  八枚徽章排成一柱。`qa/dbg-pills.cjs` 用 getComputedStyle 量出 td 175→471px 收口，
  不靠眼睛猜。以后任何「flex 明明写了却没生效」的表格问题，先量计算样式。
- **App 说明墙**：275 行每行常驻「来源：…」小字。现在收进行展开态（整行可点 + 行尾箭头），
  值列折叠态 4 行收 2 行；「指纹安全 / 更多工具」从裸 TextButton 改成 `ToolChip` 药丸。
- **截图前 force-stop `com.ym.cam`**：左上角彩色矩形是它的 `SYSTEM_ALERT_WINDOW` 悬浮窗，
  launcher 上也在，不是 SigMark 的内容。
- **部署链**：Web 的 dist 在 `backend/Dockerfile` 的 node 阶段构建、进 `go:embed web`，
  所以改前端必须 `docker compose up -d --build api`（在 `backend/`），本地 `npm run build`
  只用来快速吃 TS 报错；收口前用 `/readyz` 与首页引用的 `assets/index-*.js` 哈希核对是不是新包。
- 验证：Web 287/287、App 单测 322/322、发布 1.43.5(96) `sha256=8fabfe6b…848d0` 与本地 APK 一致、
  Pixel 6 `install -r` 复拍。未验证残余：阅读页跳转/筛选自动展开没被浏览器脚本点过；
  窄屏只复拍三页。

## EVO 换骨（2026-12-16 收口，1.43.6 / 100）

规范在本地 `<USER-HOME>\Downloads\EVO DESIGN`（规范 md + tokens.css + 六个组件标本页）。
全表与发布链在 [缺陷总账 §EVO 换骨与交互补证](DEFECT-LEDGER.md)，接手要知道的：

- **令牌仍只有一份权威**：Web 是 `design-tokens.css`（双主题 + 自托管 Chakra Petch +
  `.slash` 斜切 + `.latin/.num`），App 是 `MintClover.kt` 镜像 dark 块。换肤改这两处，
  组件里不许再出现色值与圆角字面量——`console-design.css` 顶部那五个 hex 是例外，
  给 a11y 守卫读值用的。
- **tone-* 四档必须是字面量 hex**：`test/a11y-contrast` 只认六位 hex，`color-mix()` 与
  `var()` 都解析不了。换主题色时记得暗/亮两组一起写。
- **M3 形状不走主题 shapes**：Button/OutlinedButton 默认整胶囊，`MaterialTheme(shapes=…)`
  压不动，要显式传 `shape`。换形状后逐屏截图，别只看令牌。
- **交互补证脚本**：`backend/web/qa/reader-interactions.cjs`（阅读页折叠四条路径，
  八条断言）与 `qa/shoot-console.cjs` 一起构成前端回归；前者退出码就是结论。
- **发布链规矩没变**：服务端先升、App 后发；debug 包带 `-PSIGMARK_LAN_URL`；
  发布后核 version/versionCode/sha256 三项。1.43.6 一路 97→100 是截图驱动的四次补刀，
  不是一次过——胶囊按钮那种事只有截图看得见。

## 器件指纹通道九（2026-12-16 晚，字段集 35 / 1.43.7）

- **字段集 35 的七处同改**全走了一遍：`field_dictionary.go`（latestFieldSet/dictionaryVersion）、
  `protocol_catalog.go`（versionedParameters）、`protocol_validate.go`（structuredValueAllowed 终局分支）、
  `protocol_catalog_values.go`（sensorFingerprintText + 行正则）、`LanReport.kt`（LanFieldSetVersion）、
  `LanDetails.kt`（diagnosticFields + lanSensorFingerprintLimit）、`lan-projection-v35.txt`（247 键）。
  `maxFieldsFor` 加 35 档 = 271；`protocol_test.go` 的 247 与字典头、`release_contract_test.go`
  的两侧 35 都跟着改——这三处是字段集升级的固定三件套，下次升级照抄。
- **通道九判据是双轴**：sha256(整串指纹) 认机器（digest 轴）、声明别名认声明（别名轴）。
  vendor 集合**永远不定罪**（商品化厂商跨 OEM 共用，NE2213 真机打回了零交集草稿）。
  加机器进登记表只动 `sensor_fingerprint.go` 的 `sensorFingerprintFamilies`，digest 用真机报告的
  串现算；oriole 行 digest 轴还空着，第一份真 oriole 报告进来补。
- **上传不带资产键**：「全部上传」路径 `attempt.associate=false` → `X-SigMark-Asset-Key` 不发 →
  报告 assetId=null → S 板看不到它。f650cd7f 就是这么躲开看板的。活体证明只能靠合成报告挂
  资产键打。下一个要查的洞：associate 标志在什么条件下为 true。
- **合成报告的最小合法形状**（验证用，别重新踩）：header 要 wifiBand/radio/metrics(≥1，
  只有 key/status/reason 三字段，没有 value)/coverage；body 必须按 **UTF-8 字节**发
  （pwsh 5.1 字符串 body 会把 " · " 编坏，值被投影降级成 INVALID_VALUE 而报告仍 200）；
  资产键要 GUID 形状。清理用 `POST /api/admin/reports/{id}/trash` + `X-SigMark-Admin: 1`。

## 迭代二（2026-12-16 深夜）

- **通道十的 `capturedAtMs` 是变长参数**：`surviveOf(parameters, model, capturedAtMs...)`。
  加第十一条通道时如果需要采集时刻，直接传；不需要就别碰这张签名。生产调用点在
  `adversary_survivability.go` 的 captures 循环，`capturedAt` 变量已有（receivedAt 兜底）。
- **补丁窗双常量** `timePatchAheadSlack=45d / timePatchBehindSlack=180d`：前者放 Google
  内部补丁级，后者放一年没更新的真机。改任何一个方向之前先看 Pixel 6 实验台那条误报。
- **uptime 解析只认采集器格式** `^(\d+) 天 (\d+) 小时 (\d+) 分钟$`（SystemCollector 三单位全写）。
  坏形状进注不冒充违反。将来采集器改格式，解析器要跟着改，否则启动窗静默跳过。
- **合成报告探针脚本**留在 `output/post-time-verify.ps1`（pwsh 内联函数会被解析器咬，
  写文件跑；`powershell.exe -ExecutionPolicy Bypass -File` 执行）。
- **资产键默认不关联是设计不是 bug**：勾选框在 LanReportDialog，后果文案在勾选框下面。
  翻默认值 = 隐私决定，要动先过 AGENTS 6。

## 迭代三（2026-12-16 夜）

- **G2 降级在结算之前**：`surviveOf` 先收 channels 切片、算 coreState + attestation 状态，
  过 `kernelTrustDemotion` 把 agree 改成 no-reference（带「可信度降级：」前缀），再进 addChannel。
  加第十三条通道时若它也是内核生成读数，把它加进降级表的键里。
- **no-reference 不进缺口清单**：只有 missing/unread 进。降级走 no-reference 是故意的——
  「没有参照」和「不可信」都不该抬 S，但只有 unread 才配在缺口里喊「这次没带」。
- **固件通道的 source 闸**：`system.dmiIdentity`/`system.virtualModules` 在 `sysfsFields`，
  合成报告 source 写错直接被 `channelAllowed` 拒（400 invalid_report，firstInvalid 只回键名）。
  节点路径见 configuration_evidence.go。
- **词表锁**：`TestKernelObserverVocabulary` 锁 KERNEL_ 前缀词表；将来加 MIDR 读取路径时
  把 cpuParts 升 KERNEL_REGISTER，这条锁会翻红提醒你改它——那是设计好的翻红。
- **golden 漂移流程**：`-update-score-golden` 后必须 `git diff` 看 golden，一行一行解释；
  迭代三只解释 mi8 一行（EvidenceTierNote 多了 G2 镜像句）。

## 泄漏擦洗轮（2026-12-16）：公开面与强推
- **状态**：main 已重写（历史消息 + blob 擦洗、红队簇与构建产物出库）；
  origin/main 还是旧历史 → 剩一步 **git push --force origin main**（无 tags），
  推完公开侧才干净。重写前备份：output/leak-pre.bundle，推成功确认后删。
- **本地独占簇**：docs/disguise/ 十八份 + RED-TEAM.md + SCORE-REDTEAM.md +
  ADVERSARY-LOOP.md，只在磁盘。新红队文档进这簇，或进库但**不写真机序列号 /
  LAN IP / 宿主绝对路径**——要写就用占位符 <SERIAL-*>、<LAN-IP>、<REPO>。
- **提交消息纪律**：消息同样不带序列号 / LAN IP / 宿主路径 / token 默认值；
  验证证据写进消息时用报告 id 前缀、通道号、测试名，不写设备序列号或 IP。
- **复审命令**：blob 审计 + 消息审计两个计数都应为 0（脚本见总账本轮条目）。

## G6 声明路径轮（2026-12-17）

- **闭合**：`-PSIGMARK_ROM_ARTIFACT_SHA256` 注入构建 → BuildConfig → `RomArtifact.declare`
  → collector → 上传 → 库。活证报告 `cea5384c`（1.43.10/104，发布 sha 核对三项全对）。
- **矛盾对**：AVAILABLE + OPTIONAL_UNSET 被后台契约 400 拒收；reason/detail 收进
  `RomArtifact.reportReason` / `reportDetail`，有值 ⇒ reason null；测试钉表。
  判定形状钉桩在 `rom_artifact_test.go`（五 verdict + 聚合）。
- **记名残余**：端点 `/api/admin/rom-artifacts` 只聚合 origin='real'；实验台 NX789S
  判 forge → withArtifact 0。下一份 real 源声明上传抬升。
- **实验台操作旁证**：NX789S 的 uiautomator dump 被系统挡（退出 0 不出文件），
  bench 走查脚本失效；screencap + 坐标点按可完成采集上传。上传对话框里带错误行的
  条目行高更高，「选择这份报告」y 坐标会漂（370 ↔ 438），点按前先看屏。
  待上传副本是**采集时刻**序列化的——装新包不会修旧副本，reason 修正只救新采集。

## G10 多身份告警轮（2026-12-17）

- **闭合**：判词 `backend/web/src/multi-identity-alert.mjs`（身份 > 1 且核集 === 1），
  徽章 / 一页纸 / 导出三处共用；测试 `test/multi-identity-alert.test.mjs` 五枚。
- **活证**：合成对（同资产键、model 不同、cpuParts 同）→ 端点 id=2/core=1 → 渲染踩中；
  trash 清掉回 4 行全 id=1。身份串 = 顶层 model + 设备串，不是 socModel。
- **部署核对**：S 板判词在懒加载 chunk（adversary-*.js），index.html grep 是假阴性；
  核 chunk 清单或文件名哈希。容器重建：`docker compose up -d --build api`（web 在镜像里）。
- **内层 shell 坑**：DSH pwsh 工具里再调 `& script.ps1` 被执行策略挡；
  走 `powershell.exe -NoProfile -ExecutionPolicy Bypass -File`。

## G7 双样本 + G8 门禁轮（2026-12-17）

- **闭合**：汇总层双样本改写（`overlayPendingRetest`）+ AGENTS 第 14 条门禁纪律。
  活体 diff：1 样本资产行降 pending-retest（S 0.5→0.667、eval 4→3、缺口一行）；
  2 样本与 11 样本行沉默；unread 样本不垫阈值。before/after JSON 在
  output/g7-before.json / g7-after.json（未跟踪），diff 脚本 output/g7-diff.py。
- **复算口径**：`/api/admin/adversary/survivability` 整份 ConvertTo-Json 落盘；
  diff 按资产行比 S / evaluated / 通道状态 / 缺口四样。PowerShell 5 的
  Set-Content -Encoding UTF8 带 BOM，python 读要 utf-8-sig。
- **守卫**：web 测试读死源文件名会撞 `TestNoTestPinsASingleSourceFile`（go/mjs
  跨语言同一条纪律）；改 readdirSync 枚举。
- **注册**：oriole digest 轴空串钉在 `sensor_registry_axis_test.go`；MI 8 盲测
  「行在、样本无」进路线残余表。

## 波0/2/3 自审轮（2026-12-17）

决议：波0+波2 直接推；波1 备好 kit 等爸爸 MI 8 回归；波3 文档+软件能推的推。

- **波0**：ruleVersion 戳（快照列→fleet→history→前端换版不可比）；双口径定案钉桩；
  最弱通道口径钉桩；常量 0/5；切片别名拷贝；聚合黄金 `survive_golden_test.go`
  （`-update-survive-golden` 旗标，testdata/golden_survivability/）。
- **波2**：`backend/scripts/backup_db.ps1`（活证 2.1 MB/110 条）；
  `backend/scripts/qa_mi8_regression.py`（基线 FAIL「资产行里没有 MI 8」已录）；
  `docs/RUNBOOKS.md` 三节；rom-artifacts `originSplit`（活体 forge=1）。
- **波3**：ADVERSARY-LOOP §八 三手（G10 盲区注记 / G7 代号分歧注记 / G6 真哈希边界）；
  `noCoreEvidenceNote` 进一页纸；`overlayTokenSpreadNote` 进汇总层。
- **验证**：go 全量绿（~13.4s）；web 293/293；tsc 0；活体三查
  （fleet.ruleVersion=g7-20261217、history 12-17 行 direction 空串、originSplit forge=1）。
- **残余**：MI 8 回归（kit 就绪）、oriole digest 轴、rom-artifacts web 消费者、
  产物登记处（边界记名）。

## MI 8 闪退轮（2026-12-17）

- 现场：MI 8（API 29）1.43.10 闪退 → logcat FATAL NoSuchMethodError
  `WindowInsets$Type.systemBars()`，Common.kt:91 调用点参数求值，函数体 SDK_INT 守卫慢一步。
- 修：platformMargins 收 lambda，求值搬进守卫；1.43.11/105；
  InsetMarginsTest 源码扫描钉桩（形态错即红）。
- adb 现场注记：四设备并行（`<SERIAL-MI8>` / `<SERIAL-PIXEL6>` / 实验台 127.0.0.1:5555
  与 emulator-5554 双身份）；MI 8 中途 offline 一次，`adb reconnect offline` 救回；
  `am start -W` 在崩溃启动时会挂住，改用不带 -W 的 am start + pidof 判活。
- kit 状态：1.43.11 装好后照 RUNBOOKS §3 走采集-上传-qa。

## MI 8 回归轮（2026-12-17 第二场）

- 上传成功但资产行缺席 → 根因：安装键 opt-in 没开（X-SigMark-Asset-Key 头没发）。
  `POST /api/admin/device-assets/assign`（带 X-SigMark-Admin: 1）绑到新资产
  `c49b703e`「MI 8 盲测对照组」→ qa 脚本 FAIL→OK。
- 行形状：MI 8|dipper / 0x802+0x803 / S 0.75 / blindSet 剔除生效。
- **盲测集第一份误报**：time.consistency 判 stock MI 8 conflict（构建 2021-10-28 vs
  补丁 2020-12-01，EOL 设备停更补丁）。记名，规则不为盲测行动。
- G8 左半齐：行在、diff 在、总账在。MIUI「USB 调试（安全设置）」打不开（INJECT_EVENTS
  被拦）——不影响回归，只影响我远程点按钮。

## time 窗降注记级轮（2026-12-17 第三场）

- MI 8 误报修法落地：behind 窗定罪级→注记级，ahead 窗不动；ruleVersion 第二次
  bump（time-drift-20261217），趋势戳第一次在真实换版上工作（12-17 dir=''）。
- G8 第二份门禁 diff：四行老资产全 unchanged，MI 8 单行 S 0.75→1；
  fleet avgS 纹丝不动 = 盲测剔除的活证。qa S=1 OK。
- 黄金 drift 一行（ruleVersion）人读后重生成。

## 指纹形状轮（2026-12-17 第四场）

- MI 8 第一份 fs35 的 sensor.fingerprint 被服务端 type 段 {1,6} 拒了（小米私有
  号段 8 位）→ 归档未读。改 {1,10}（int 位数），dipperStyle 真机 39 行钉住。
- LIMIT-PAIRS 补一行事故 + 两行表。G8 diff 五行全 unchanged（协议层修复）。
- 残余：bench 老 App 指纹截在 512（静默错形状），更新 App 即愈。
- **等爸爸**：MI 8 整体获取 + 上传报告一次，指纹通道才复活（幂等回执不重校验）。

## 指纹复活轮（2026-12-17 第五场）

- 重传 4706f45f：指纹 1422 字符 39 行入库，{1,10} 真机验证；opt-in 自动绑定通。
- 资产合并 5b8e30db → c49b703e（merge-preview + merge，undo 窗 24h）。
- MI 8 行终态：reports=2 / S=1 / fingerprint no-reference。qa OK。
- 残余：MI 8 指纹 digest 未登记（同 oriole 流程），下轮登记表维护。

## R0 登记表补空轮（2026-12-17 第六场）

- sm8450 阶梯 256/640/1024 + CmaTotal 448（13 份 NE2213 一致，升不变量）；
  命名沉默表删 sm8450（守卫第二方向当场红一格抓住「补了忘删」）。
- dipper 指纹家族登记（digest c8401ec6… 来自 4706f45f）；MI 8 指纹 agree。
- oriole digest 轴保持沉默：G2 降级压着三条内核通道，等新 fs35 带链捕获。
- G8 diff：两行 lemonadep eval +2、MI 8 eval +1、S 全不变、avgS 不变、
  ruleVersion 不 bump。
- 下一手：Pixel 6 装 1.43.11 + adb tap 整体获取/上传报告（stock 无 INJECT_EVENTS）
  → oriole digest 登记。

## R0b oriole digest 搬家轮（2026-12-17 第七场）

- Pixel 6 adb 驱动：**`input motionevent DOWN`+`UP` 能中 Compose 对话框，
  `input tap` 不能**（主窗口能中）。整体获取+上传报告全程免手指。
- 报告 5aaaa50e 拆穿 mislabel：17cdde33 是 oriole 的串（源 f650cd7f，
  无资产绑定，声明层 NE2213）。digest 搬回 oriole 家族，lemonadep 轴
  命名沉默。守卫改钉 TestLemonadepDigestAxis…。
- G8 diff：6bbfb1ed fingerprint agree→conflict（S 1→0.875），
  avgS 0.9353→0.9132。登记表第一次活体定罪。
- 下一手：R1 dm1q 深挖（缺形取证 + coreSet conflict 细节 + overlaySoc
  pending-retest）。

## R1 dm1q 深挖轮（2026-12-17 第八场）

- **12-08 语料裁剪留错报告**：dm1q 资产 8 份 7 trash，看板 latest 停在
  e81b58de（fs25 最薄）。restore 916f5143（fs34 最富）→ S 0.667→0.800，
  fleet 17→18。
- **红方的漏**：伪文件全换（fd_stat_disagree 三通道降级）但 GL_RENDERER
  漏了 Mali-G78（gs101 真 GPU）→ gpu conflict；SELinux 策略漏了
  exynos/gs101 词（低于指认下限）；TEE 根是 GOOGLE_HARDWARE（通道只查
  验签+绑定，根 vs 声明是残余）。
- **反事实 rank**：band 翻转键 = glesRenderer + socModel；
  MODEL_CODENAME_CONFLICT（NE2213/SM8450/taro 三代不一致）；
  ATTESTATION_CONFLICT（verifiedBoot 去掉清码）。
- 下一手：R2 rom-artifacts web panel + 浅色主题/窄屏走查。

## R2 rom-artifacts 面板轮（2026-12-17 第九场）

- `rom-artifact-panel.tsx`：四态 verdict（untested/split/measured/conflict）
  + originSplit 分显行 + 产物表。挂在对抗攻防页 AccuracyPanel 之后。
- 波2 记名残余「端点无 web 消费者」接上。web 套件 299/299，tsc 干净。
- 观感走查：12 页 + 3 窄屏截图（output/r2-web/）。窄屏无溢出。
- **顺手发现**：MI 8 资产机型「MI 8 ??????」CJK 乱码——R3 别名卫生素材。
- 下一手：R3 运维自动化（版本漂移审计脚本 + RUNBOOKS noreply + trend
  era note + motionevent 注记）。

## R3 运维自动化轮（2026-12-17 第十场）

- `qa_version_drift.py`：24 版本共存，3/5 资产漂移（8f2ff9ec 1.27.1 /
  00e18d1c 1.27.5 / 9ce43551 1.28.2）。
- `trendEraNotes`：报告数裁半 = 时代边界，趋势条加「不可直接比」注记。
- RUNBOOKS §3 motionevent + §4 版本漂移 + §5 noreply 署名。
- 下一手：R4 ROADMAP-V4 草稿。

## R4 ROADMAP-V4 轮（2026-12-17 第十一场）

- `docs/ROADMAP-V4.md`：五条线索（L1 digest 轴闭合 / L2 attestation 根×声明
  交叉 / L3 核集第二观察者 / L4 版本漂移清偿 / L5 overlaySoc+G6+tee），
  波次顺序（W1 漂移清偿∥W3 代码活 → W2 真机轮 → W4 App 发版 → W5 裁决），
  记名残余表（V3 移交 10 条）。
- 元教训：看板的可信度也是判定对象——登记面/分母/采集面/判据/趋势五面审计。
- R0–R4 全轮收工：54ad8c4 → 62a40f3 → 09e4f52 → 991bf5b → ea47c62 → R4。

## R5·L2 链根指纹交叉轮（2026-12-18 第十二场）

- **取证**：13 条活体链解析（临时 Go 测试 + psql dump）。两种链形状：
  5 证书（O=TEE 设备根 + Droid CA3/CA2/CA1）和 4 证书（SERIALNUMBER 根）。
  叶证书每次现签（md5 全不同），根按置备稳定。4 证书根被重签（同密钥同 DN，
  notBefore 不同）→ sha256(Raw) 漂，sha256(RawSubject) 稳。
- **实现**：`attestationDeviceIdentityFingerprint`（从链顶往下跳过 Google 共享 CA，
  第一个非共享证书的 RawSubject sha256 前 16 位 = 设备硬件身份证）。
  `rootCrossAssetRewrite`（aggregate 层）：四种形状三条纪律（flip / agree /
  hist-note / drift-note），分母重算，drift note 在 flip 路径也追加。
- **G8 diff**：dm1q 0.8→0.6（flip fab2f4ed↔8f2ff9ec）、6bbfb1ed 0.875→0.75
  （flip 912c3f51↔8f2ff9ec latest）、8f2ff9ec 1→0.857（flip + drift 3 根）、
  9ce43551 hist-root note、c49b703e 无链。舰队 avgS 不变（0.9069）。
- **测试**：5 条新测试（flip / unique / unread-note / drift-note / verifier-unit）
  + rom-artifact-panel.test.mjs 改 readdirSync 枚举（TestNoTestPinsASingleSourceFile
  抓的）。
- **记名残余**：8f2ff9ec 三把设备根要设备波次钉死；9ce43551 hist-root 要 oriole
  fs35 带链才能升格；MI 8 链 UNAVAILABLE = W5③ tee challenge 入口。
- 下一手：W5③ MI 8 tee 调查 → W1③ MI 8 别名 CJK 重命名 → 设备波次。

## R5·W5③ + W1③：MI 8 tee 记名边界 + 别名重命名（2026-12-18 第十二场·续）

- **W5③ MI 8 tee**：c49b703e 两份报告 attestationChain/Challenge=UNAVAILABLE。
  keyProtection note：「ProviderException: Failed to generate attestation
  certificate chain；ro.hardware.keystore 为空」。challengeBinding=self-issued
  （全舰队唯一）。API 29（Android 10）→ KeyMaster HAL 无 attestation。
  **记名边界**：MI 8 有 TEE 但没 KeyMint attestation HAL，tee 通道永远 unread。
- **W1③ MI 8 别名**：device_assets.label=`MI 8 ?????`（hex 4d492038203f3f3f3f3f，
  0x3f 占位，CJK 在写入前已丢失）。无 UPDATE API 路由，直接 SQL 重命名为 `MI 8`。
- 残余表更新：MI 8 tee + MI 8 别名 → 已闭合。剩 6 条开放残余。
- 下一手：设备波次（W1① 版本漂移升级 + W2 fs35 双采）。

## R5·设备波次：三设备采集 + W2 反伪装调查 + 链根漂移实测（2026-12-18 第十三场）

### 波次执行

adb 连着的设备逐台采集 + 上传，清版本漂移，实测 W3·L2 链根漂移检测。

| 设备 | 采集 | 上传 | 结果 |
|---|---|---|---|
| 实验台 NX789S | 257 项 | ✓ `4f52a825` | unbound, 1.43.11 fs35 server-issued |
| Pixel 6（NE2213 伪装） | 292 项 | ✓ `39a60d64` | bound 6bbfb1ed, 1.43.11 fs35, **链根漂移触发** |
| MI 8 | 266 项（本地） | ✗ | 上传按钮卡住（0 pending samples） |
| OP10Pro | — | — | 未连 adb |
| dm1q | — | — | 未连 adb |

### 关键发现

1. **链根漂移实测触发**：`39a60d64` 根 = `4ca2daf5a0bb03bd`，旧根 = `912c3f51`。
   rootCrossAssetRewrite drift note：「资产内链根 2 个：重新置provisioned 或换过硬件」。
   W3·L2 在真实设备波次上的首次实测。
2. **MIUI 杂志锁屏 overlay 阻挡触摸**：`com.mfashiongallery.emag` 的
   `.lks.minusonescreen.overlay.OverlayService` 覆盖 SigMark，`input tap` 不响应。
   `am force-stop com.mfashiongallery.emag` 解决。
3. **MI 8 整体获取 不创建新 sample**：266 项数据未变 → app 去重 → `lan-samples.db`
   只有 2 条旧样本 → 上传按钮 0 pending。MI 8 最新 4706f45f 已 1.43.11，无漂移。
4. **W2 反伪装完整逆向**：`persist.ym.profile.*` 约 120 条属性构成 OnePlus 10 Pro
   身份档案。per-UID 属性命名空间（app 进程 getprop 返回 NE2213，shell 返回 Pixel 6）。
   `com.ym.romtools`（YM Tools）管理但 UI 无 profile 开关。禁用需 root。
   Pixel 6 无 su → **记名边界**。
5. **MI 8 唤醒**：`svc power stayon true` + `wm dismiss-keyguard`（keyevent 全无效）。

### 版本漂移（波次后）

3/5 漂移：8f2ff9ec 1.27.1（OP10Pro 未连）、00e18d1c 1.27.5（dm1q 未连）、
9ce43551 1.28.2（需反伪装）。6bbfb1ed + c49b703e 已 1.43.11。

### survivability（波次后）

6bbfb1ed root 4ca2daf5a0bb03bd（新根，drift note 触发）；
c49b703e root 空（MI 8 tee 边界）；9ce43551 root 空（oriole chain Absent）。

### 下一手

- **R5 闭合**：ledger + HANDOFF + leak audit + commit + push + goal complete。
- 开放残余（波次后）：8f2ff9ec 漂移（OP10Pro 未连）、00e18d1c 漂移（dm1q 未连）、
  9ce43551 漂移（需反伪装 root）、MI 8 上传卡住（数据去重）、
  oriole fs35、lemonadep digest、overlaySoc 2/2、G6 登记处、rro 多代号。
