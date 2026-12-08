# 判定链性能分析（2026-12-09）

## 一、先量再谈优化

新增 `backend/cmd/sigmark/score_bench_test.go`（用真实快照做输入，不用合成 fixture）：

```
BenchmarkScoreReportDocument   1,091,823 ns/op   ≈ 1.09 ms/份（75 份平均）
BenchmarkParameterLookup          14,472 ns/op   ≈ 12 次按键查找
```

CPU profile（`-cpuprofile` + `go tool pprof -top -cum`）给出真正的瓶颈：

```
67.65%  crypto/x509.(*Certificate).CheckSignatureFrom
55.88%    crypto/ecdsa.VerifyASN1
44.12%      declarationAxis → attestationEvidence → VerifyAttestationChain
```

**判定路径里 2/3 的时间在验证证书链的 P-384 ECDSA 签名**，不在判定逻辑、不在参数查找
（参数查找 12 次才 14 µs，占 0.3%）。

## 二、平均值掩盖了差距

快照 75 份里 **19 份带证书链、56 份不带**。按 profile 比例反推：

| 类别 | 份数 | 单份成本 |
| --- | --- | --- |
| 带证书链 | 19 | ≈ 4 ms |
| 不带链 | 56 | ≈ 0.1 ms |

**40 倍差距**，全部来自 ECDSA 验签。

## 三、模块化能提高性能吗

**不能显著提高。** 判定的瓶颈是一个具体的重活（验签），不是「函数切得不够细」——
把 `declarationAxis` 拆成 20 个文件，ECDSA 该验还是验。

**但模块化的真正收益是正确性**：`declarationAxis` 是 400+ 行顺序函数，本批 26 条判据里
**六次**把新判据插进别人的 `if` 分支内部（每次都是结构守卫事后抓出来的）。改成注册表后，
「插错位置」在结构上不可能发生。

## 四、已落地的两项优化（2026-12-09）

### ① 证书链验证缓存（`attestation_cache.go`）

键 = `sha256(链字节)` + `sha256(挑战值)` + 外部锚配置 + 「挑战值是否设置」标志；`RWMutex` + `map`，
容量上限 256（满了不再写入而非 LRU：条目上界是设备数，超出即输入异常，此时宁可放弃优化）。
吊销列表非空时**绕过缓存**（进程外可变输入，近似「同一输入」等于允许「设备被撤销了仍通过」）。

实测（同一台机 A/B）：

| 场景 | 数字 |
| --- | --- |
| 单次验签 | 1.40 ms → 命中 **1.62 µs**（≈866×） |
| 判定全流程（1000 份次） | 冷 1.19 ms/份 → 暖 **0.34 ms/份**（3.5×） |

**一个新事实**：75 份里 19 条唯一链，但 1000 份次判定走了 **756 次验签**——
**同一份带链报告在一次判定里平均要验 3 次签**。所以缓存不只赚「跨报告重复」，
连单份内部的重复调用也一起吃掉了。

### ② 判据注册表（`declaration_registry.go`）

`declarationProbe{Code, Run}` + `declarationArgs{Parameters, Hardware, Labels, Gate, Undetermined}`；
`runDeclarationProbes` 按注册顺序执行，**每条判据执行前把「到目前为止的全部缺口」复制一份传进去**
（共享会让一条写坏的判据改掉报告里已有的真缺口——这条用变异测试钉住过）。

当前只登记 1 条（`PRIVILEGED_SELINUX_DOMAIN`），`declarationAxis` 里那条内联调用已删除、改走注册表。
**分类迁移计划**写在代码注释里：产 cap 的、`decided++` 的三个覆盖率单元、三条互斥 if-else
**不搬**（接口装不下，硬搬等于把顺序内联换个马甲）；其余分 5 批搬，每批跑一次 golden。

## 五、验证

- `go test ./... -count=1` 全绿；
- **离线重放 75 份：缓存接入 0 差异、注册表接线 0 差异**（两项都行为中性）；
- 基准：`BenchmarkScoreReportDocument` **1.09 ms → 0.27 ms**（≈4×），冷/暖两组基准留在
  `attestation_cache_test.go` 里供下次复测。

## 六、其他方向的分析

- 判定是纯函数（无 DB、无网络），可水平扩展；瓶颈只在 CPU 的 ECDSA，已用缓存压掉；
- 快照端点 75 份 0.18 s ≈ 2.4 ms/份，比基准高的部分是 JSON 与 DB 读取——下一步可看
  「快照是否真的需要读 body」（它只算判定，但判定需要 body，除非把判定结果落库）；
- 当前活跃语料 5 份都没有证书链，所以线上是 ~0.1 ms 档；缓存的价值在**未来**带链报告进入时；
- 待办优先级：BL26 的 App 侧缺陷（温度/内边距）> 注册表分批迁移 > 178 个沉默字段的快速排除。

---

## 七、`-race` 这件事：不用在 Windows 装 gcc

**结论先说**：**不装 gcc**。`-race` 已经在容器里跑过了，全绿。

### 为什么一开始说「起不来」

Go 的 `-race`（数据竞争检测器）在 Windows 上需要 cgo，而 cgo 需要一个 C 编译器（gcc/clang）。
这台机器 `CGO_ENABLED=1` 时报 `cgo: C compiler "gcc" not found`，所以本机跑不了。

### gcc 是什么，装了会有什么后果

`gcc` 是 C 语言的编译器。Go 本身**不需要**它，只有用到 cgo（Go 调 C 代码）时才会找它。
在这台机器上装它的后果：

| 后果 | 说明 |
| --- | --- |
| 能跑 `go test -race` | 这是唯一想要的好处 |
| 安装体积 | 光 gcc 本体 ~100MB；MSYS2/MinGW 全家桶 ~500MB+ |
| **PATH 冲突** | `gcc.exe` / `ar.exe` / `ld.exe` 会进 PATH；Android NDK、MSVC、Rust 的 `cc` 都按名字找工具链，可能被抢到错的编译器 |
| 构建变慢 | `-race` 下的二进制慢 5-20 倍、体积翻倍（只在测试） |
| 不可逆 | 装完再卸，PATH 与残留目录常留痕 |

**所以不装。** 用容器跑，等价且零污染：

```bash
docker run --rm -v "D:\SigMark:/sigmark" -w /sigmark/backend golang:1.25 \
  go test ./cmd/sigmark -race -count=1
```

**实测结果（2026-12-09）**：`ok sigmark/lan/cmd/sigmark 8.187s`，**没有 DATA RACE 报告**。

**踩到的一个坑**（值得记）：第一次只挂 `backend` 到 `/src`，测试失败在
`TestArchiveDictionaryMatchesAndroidRegistry`——那个测试要读 `../../app/` 下的 Android 源码。
所以容器里**必须挂整个仓库**，工作目录设成 `backend`。

这条把上一轮「`-race` 起不来」的未完成项关掉了：并发安全现在有 race detector 背书，
不再只靠「RWMutex + atomic + 8 goroutine 压测」推断。