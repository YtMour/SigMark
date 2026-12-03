# 双向攻坚循环：记分板、台账、盲测集

这份文档把「红蓝互相完善」从一句话变成一套可执行的东西。它包含三件已经在跑的东西，
以及一条必须靠人守住的纪律。

- 红方：`D:\SigMark` 之外的 Pixel 6 自定义系统（改 `Build.*`、系统属性、`Settings`、per-UID 伪装）。
- 蓝方：SigMark 检测器（本仓库），从报告里复算「声明与实测是否对得上」。
- 目标不是「抓假机」，而是**让两边同时变快**：检测器每加一条独立通道，红方就多一道必须绕过的关；
  红方每改一次，检测器就多一份回归样本。

## 一、S：两边共用的一块记分板

```
S = 一致的通道数 / (一致 + 冲突)
```

分子分母都不含「未读到」「无参照」「我们还没做」的通道——它们单独列进**缺口**。
把算不出来的通道算成一致，是这块板最容易被自欺的地方：S 会虚高，看板永远是绿的，红方从此不用干活。

每份报告算一次 S，资产行同时给出**最近 / 均值 / 最差**三个数。为什么必须给最差：
红方换回一个「清白身份」再采一次，最近一份就是满分；只报最新一份等于给实验台发免死金牌。

### 通道与真相层

| 通道 | 真相层 | 红方伪造代价 |
| --- | --- | --- |
| `hardware.coreSet`（`cpu.cpuParts` 核集） | 内核 | 要自定义内核；寄存器读取，用户空间改不到 |
| `hardware.cpuCapacity`（算力权重阶梯） | 内核 | 同上，内核按实际核心类型写入 |
| `hardware.cmaTotal`（预留连续内存） | 内核 | 同上，设备树值 |
| `build.overlaySoc`（overlay 构建产物代号） | 构建产物 | 要重建构建产物，改属性不够 |
| `gpu.family`（GL 渲染器家族） | 驱动层 | 要换 vendor blob |
| `tee.attestation`（KeyMint 证明值） | TEE | **还没实现**——蓝方最大的空白，红方最硬的一关 |

「真相层」这一列比 S 本身更有用：同样的 0.5 分，扣在内核层和扣在驱动层，红方的下一步完全不同。

### 声明未登记时不躺平

声明写成表外芯片（或写成 `Tensor` 这种标签）时，不能直接记「无法判定」：
如果实测核集**正面命中**另一颗已登记芯片，那就是「声明不是它」的硬矛盾，照判冲突。
否则红方只要声明一颗表外芯片，就能把核集通道关掉。标签（`Tensor`）会按登记名反查回 id。

## 一点五、TEE 通道：从「没做」改成「这次没带链」

这一条在本轮被修正过一次，值得写下来，因为**错误的失败形态**比没做更危险。

原来记分板上写着：

```
tee.attestation | TEE 硬件证明 | tee | missing | 尚未实现：KeyMint 对 Build 指纹与 boot state 的签名值没有采集
```

这是错的。`score.go` 里 `attestationEvidence` 早就在跑，`VerifyAttestationChain` 也在，
证书链、信任根、安全级别、boot state 都能判。写成 `missing` 等于：

- 把「这份采集没带链」说成「我们没实现」；
- 让一条**本来能触发、也确实会触发**的判定永远不参与 S ——
  「一条不会响的警报，和一个没装的警报长得一样」。

现在这条通道直接取 `attestationEvidence` 的结果：

| attestation 状态 | 记分板 | 含义 |
| --- | --- | --- |
| `Verified` | `agree` | 链验过、信任根是 Google 硬件、challenge 对得上 |
| `Rejected` | `conflict` | 验过，但链是错的（谁改的不需要知道） |
| `Unbound` | `conflict` | 链自洽，但不属于这一次采集 —— 搬别人的证据 |
| `Absent` | `unread` + 缺口 | 这次没带链；设备自述的信任根与 boot state 单独附在 detail 里 |

第四种的 detail 现在长这样，自述与判定分开写清楚：

```
这次采集没带证明链；设备自述信任根=GOOGLE_HARDWARE，自述 boot state=Verified
```

**不要把「自述」读成「结论」**：这两个值来自 `environment.keyProtection`，是设备自己写的；
它们能跟 `ro.boot.verifiedbootstate` 对撞（ATTESTATION_CONFLICT），但不能换来一个 tier。

### 缺口清单的口径

缺口 = **没有参与判定的通道**，包含两种：`missing`（我们没实现）与 `unread`（这次没数据）。
两种都不进分母，但都必须被看见 —— 否则 `S = 1` 会被读成「六条通道全验过」，而实际有两条没参与。
当前实测就是这样：

```
fleet: reports=51 disguised=40 avgS=0.320
gaps = ['build.overlaySoc', 'hardware.cpuCapacity', 'tee.attestation']
TEE 通道: state=unread | 这次采集没带证明链；设备自述信任根=GOOGLE_HARDWARE，自述 boot state=Verified
```

三条缺口说明三件事，而不是「一切正常」：overlay 证据没采、内核不暴露 cpu_capacity、
这次没带证明链。

### 一个被撤回的方案（记下来免得再犯）

中途我加过 `tee.securityLevel` / `tee.verifiedBootState` / `tee.attestationDigest`
三个字段（字段集 31），写完才发现它们**和 `environment.keyProtection` + `attestationEvidence`
重复**：同一件事有两条通道，比较时永远说不清该信哪条 —— 正是这份文档批评过的「两个真相源」。
已整体撤回（`protocol.go`、`field_dictionary.go`、`lan-projection-v31.txt` 全部还原）。
结论：**TEE 不靠新字段，靠接上已有的判定。**

## 二、台账：只追加

表 `adversary_moves`。一行只能属于一方（`red` / `blue`），带 `survivability_before/after`、`channel_seen`、`next_move`。

- **只追加**：没有 update / delete 接口。改错了就再记一条更正，错也留痕。
- **单方改动**：两边同一轮一起改，结果归因不清。
- **预测可选但建议填**：动手前填 `after` 的预测值，事后填实测值；两者不一致本身就是最有价值的信号。

首行已经记下（`R-001`）：

```
ref    R-001
side   red
change Pixel 6 自定义系统：按 UID 逐份改写 model/device/buildId，41 份报告演出 41 个机型
seen   hardware.coreSet、hardware.cpuCapacity、hardware.cmaTotal、build.overlaySoc 全部看见；声明层自洽
S      0.17（均值）
next   把改写层下沉到内核与构建产物：cpuinfo 供应商段、overlay 重建、boot state 处理
```

## 三、盲测集：纪律由代码执行

表 `adversary_blind_set`，登记 `asset` / `model` / `rom` 三类标签。看板照常显示这些行，
但**平均 S 会剔除它们**。已登记：`MI 8`（未改装对照组，stock kernel 4.9，只用来看分数）。

这条纪律为什么必须写进代码：只要平均 S 能被用来调参，下一次改规则的人就会顺手拿保留集试效果，
保留集就废了；而且这件事没有任何报错，只会让所有对比悄悄失效。

## 四、端点

| 端点 | 用途 |
| --- | --- |
| `GET /api/admin/adversary/survivability` | 看板：fleet 汇总 + 每台资产的 S 区间与通道明细 |
| `GET /api/admin/adversary/moves?limit=30&side=red` | 台账（倒序） |
| `POST /api/admin/adversary/moves` | 记一笔（只追加） |
| `GET /api/admin/adversary/blind-set` | 盲测集 |
| `POST /api/admin/adversary/blind-set` | 登记盲测集（同标签同类型覆盖备注） |

页面：控制台 → 分析 → **对抗攻防**（`backend/web/src/adversary.tsx`）。

## 五、当前实测（2026-12-01）

```
报告 51（剔除盲测集 MI 8 的 2 份）· 资产 10
伪装未守住 40 · 自洽 11 · 无法判定 0
平均 S 0.346 · 最弱通道 hardware.cmaTotal · 缺口 tee.attestation
```

| 资产 | 报告 | 伪装 | 身份 | 核集 | 最近 S | 最差 S | 均值 S |
| --- | --- | --- | --- | --- | --- | --- | --- |
| `1891f976`（Pixel 6 自定义系统实验台） | 41 | 39 | **41** | **1** | 0 | 0 | 0.17 |
| `00e18d1c`（安装键被搬用） | 3 | 1 | 2 | 3 | 1 | 0.33 | 0.78 |
| `693735ae`（MI 8 未改装，盲测集） | 2 | 0 | 1 | 1 | 1 | 1 | 1 |

读数：红方目前的伪装**只在声明层成立**。41 个身份全部落在同一套 Tensor 核集上，
四条内核/构建产物通道同时否掉 39 份样本，红方平均存活率 0.17。

## 七点五、TEE 通道真机跑通了（附一次换根事故）

真机（Pixel 6 / Android 14）第一次把证明链完整传上来之后，暴露了两个问题：

1. **投影层截断**：LanDetails.lanFieldValue 统一 clean(value, 512)，把 4136 字符的链截成 512，
   半截 DER 会被判成「链是假的」。已按 key 给上限（attestationChain → 12288）。
2. **锚过期**：Google 在 RKP 迁移里把链顶端的根从 RSA-4096 换成了 ECDSA P-384
   （CN=Key Attestation CA1），我们只认旧 RSA 锚，于是**所有现代手机**都被判
   ROOT_NOT_GOOGLE。已把锚类型泛化并支持 SIGMARK_ATTESTATION_EXTRA_ROOTS。

修完之后的真机结论：

`
Trusted=true  RootKind=GOOGLE_HARDWARE
SecurityLevel=TRUSTED_ENVIRONMENT  BootState=UNVERIFIED
ChallengeChecked=true
`

**BootState=UNVERIFIED 是红方的痕迹**：设备自己解析出来是 Verified，
而 TEE 签的证书写的是 UNVERIFIED —— 这正是 ATTESTATION_CONFLICT 要抓的形状。
这台自定义 ROM 改写了属性层，但没动安全世界。

细节与边界见 [硬件证明通道](ATTESTATION-CHANNEL.md)。

## 八、R-001 的连带后果：三条内核通道会一起失守

这一条是本轮最重要的判断，写在这里是因为它决定了优先级。

`R-001`（红方把改写层下沉到内核与构建产物）不是一次普通改动。蓝方现在最硬的三条通道
**全部由内核生成**：

| 通道 | 载体 | 红方下沉后 |
| --- | --- | --- |
| `hardware.coreSet` | `/proc/cpuinfo` 文本 | 自定义内核改 `arch/arm64/kernel/cpuinfo.c` 的输出即可 |
| `hardware.cpuCapacity` | `/sys/.../cpu_capacity` | 内核按自己的表写 |
| `hardware.cmaTotal` | `/proc/meminfo` 的 CmaTotal | 内核启动参数 |

也就是说：**R-001 做成之后，这三条不再是独立证据**。它们仍然会「读到东西」，但读到的东西
是红方写的——比读不到更危险，因为读不到会被记成未读，读到了会被当成一致。

红方绕不过去的只剩两样：

1. **MIDR 寄存器**（`MIDR_EL1`）——真实核心型号在这里，普通 App 读不到，只有内核能读；
2. **TEE 认证**——KeyMint 跑在安全世界，内核改不了它签出来的东西。

第 2 条就是本轮把证明链搬上传输层的原因：它不是锦上添花，而是**红方做完 R-001 之后
唯一还站得住的硬证据**。

台账已记 `B-002`：

```
change  识别出 R-001 的连带后果：cpuinfo / cpu_capacity / CmaTotal 三条通道全部由内核生成
seen    三条内核通道会同时失守；只剩 MIDR 寄存器与 TEE 认证
next    把 TEE 证明链作为主证据线（字段集 31 已上线链与挑战值）
note    由此确定优先级：证链不是锦上添花，而是红方做完 R-001 后唯一还站得住的硬证据
```

### 蓝方的两条应对（还没做）

- **通道可信度降级**：一旦某份报告的 `cpu.cpuParts` 与 TEE 链同源可疑，这三条内核通道
  应该从「独立证据」降级成「设备自述」。现在是 S 直接采信它们。
- **把 MIDR 拉进来**：Android 上没有公开 API 读 `MIDR_EL1`，但 `/proc/cpuinfo` 的
  `CPU implementer/part` 是从寄存器来的——**除非内核改写它**。所以红方一旦动手，
  这条通道就从「内核读数」退化成「内核文本」，需要在字典里改 `observer` 才能说实话。

## 六、还没做的（写清免得被当成已做）

- **证明链：服务端已能收，客户端还没发**。字段集 31 与字典 `sigmark-lan-fields/22` 已上线：
  `environment.attestationChain`（base64 DER，上限 12288 字符，因为一条 3 证书链 base64 后约 4–6 KB，
  通用 512 上限会让这条通道永远通不了）与 `environment.attestationChallenge`（base64，512）。
  服务端 `attestationEvidence` 已改成「有挑战值就比对、挑战值解不开就记未绑定」，所以客户端
  一旦开始发，`tee.attestation` 会立刻从 `unread` 变成 `agree / conflict / no-reference`，
  不需要再动判定代码。
  **App 仍在字段集 30**，今天仍没有一份报告带链 —— 这是有意的：报告装配路径没改完之前，
  推客户端版本号只会让字段永远空着。
- **`Unbound` 不再算 conflict**：链验过但绑不上本次采集（没挑战值 / 挑战值不合法）时记
  `no-reference`。算成冲突会把每一台「链是真的但没绑」的机器误判成伪装失败。
- **传输要三处一起改**：客户端装配、协议白名单、投影清单。缺一处就是「报告被 400 拒收」
  或者「字段永远空着」。白名单与投影已就位，只剩客户端。

1. **TEE 证明通道**：`tee.attestation` 目前是缺口。这是唯一带密码学根基的通道，也是红方最硬的一关。
2. **红方内核层统一改写**：`R-001` 的 next move 还没实施，实施后 S 应该会动；不动就说明这条通道没用。
3. **ROM 产物绑定进台账**：`system.romArtifactSha256` 已上线但声明数为 0，尚未把「产物」纳入同一张战绩表。
4. **时序/物理旁证**：传感器标定、面板 ID、热区表、GNSS 硬件，都还没有通道。

## 七、趋势：这一轮比上一轮好还是差

看板只有当前快照时，红蓝双方没法回答「改对了吗」。所以每次拉看板会把 fleet 汇总
**按天 upsert** 一行（`adversary_snapshots`），另给一个端点读最近 N 天：

```
GET /api/admin/adversary/history?days=30
→ {schema:"sigmark-adversary-history/1", days, items:[{day, reports, disguised,
   averageSurvivability, weakestChannel, direction, delta}], note}
```

三条刻意的「不说谎」：

1. **没有上一轮就不给方向**。首行与单点的 `direction` 是空串，不是 `flat` ——
   把「只有一天」写成「打平」等于替不存在的数据编结论。
2. **不跨过空档比较**。中间某天 `average_s` 为空时，不拿它和更早的值比；否则会把三天前
   说成「上一轮」。
3. **S 归一化到 3 位小数再比**。`average_s` 是 real（float32），回读会带 -1e-8 尾巴，
   不归一化就会出现「上升 0.0000001」这种假进步。

落库失败**只记日志**，绝不影响看板返回：指标是给人看的，不该因为写历史失败而消失。
日界由数据库的 UTC 时钟算（`(now() AT TIME ZONE 'utc')::date`），否则两个写入方时区不同
会把同一天裂成两行。

页面：对抗攻防 → 趋势区块，每行一天，横条用原生 `<meter>` 复用站点已有的 `.coverage-meter`，
不用内联 style（CSP 一旦收紧，内联宽度会静默变空，而空条看起来和「S 掉到 0」一模一样）。
