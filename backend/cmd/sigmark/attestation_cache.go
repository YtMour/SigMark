package main

// 证书链验签的记忆化缓存。
//
// 为什么要这一层：docs/SCORE-PERF.md 实测「判定一份报告 1.09 ms」，其中 67.65%
// 花在 crypto/x509.CheckSignatureFrom 的 P-384 ECDSA 验签上；75 份快照里 19 份带链
// （≈4 ms/份）、56 份不带链（≈0.1 ms/份）。同一台设备的链会在多份报告里重复出现，
// 而参与判定的链数量上界就是设备数（几十条量级），所以「验过一次就记住」能让第 2 份
// 起从 4 ms 降到一次 sha256。
//
// 这个缓存之所以能存在，靠三条不变量，缺一条都不该有它：
//
//  1. 纯记忆化。缓存里存的必须是 verifyAttestationChain 对同样输入的原样输出，
//     不加工、不合并分支。命中与不命中必须给出完全相同的结构体——包括 Reason、
//     RootKind、VerifiedBootState、ChallengeChecked、SecurityLevel、Trusted。
//     TestAttestationCacheMatchesUncachedVerifier 直接把命中结果和不走缓存的
//     验证结果做 DeepEqual。
//  2. 键覆盖「全部会影响结果的输入」：链字节、挑战值（含 nil 与空串的区别）、
//     外部锚环境变量。漏掉任何一个，就会出现「同样输入、不同答案」，那种缓存比
//     没有缓存更糟，因为错误答案看起来和正确答案一模一样。
//  3. 失败结果也缓存。坏链被同一台设备反复上报时，每次重算都是白烧 4 ms，而结论
//     每次一模一样（失败原因只取决于链字节与挑战值）。缓存失败不会让任何调用方
//     看到不同的判断——判定结果里没有「这次算了多久」这种字段。

import (
	"crypto/sha256"
	"os"
	"strings"
	"sync"
	"sync/atomic"
)

// attestationCacheMaxEntries 是条数上限。
//
// 为什么用 256 而不是 LRU：条目数的自然上界是「有多少台设备提交过链」，实际是
// 几十条量级，256 已经是数倍余量。一旦超出，说明输入异常（有人在灌随机链，
// 或者某台设备每份报告都造一条新链），此时正确的取舍是**放弃优化、保住内存与
// 可预测性**，而不是继续为异常流量服务：LRU 的簿记（链表、时间戳、淘汰时的
// 加锁升级）恰恰会在灌数据时变成主要开销，等于用更贵的代价缓存更没用的东西。
// 「满了就不再写入」还让行为是单向的——已有条目永远命中，不会因为新输入被踢掉，
// 第 2 份报告的快就是稳定的快。
const attestationCacheMaxEntries = 256

// attestationCacheKey 是缓存键。
//
// 用可比较的结构体而不是拼接字符串：结构体键在 map 里不产生额外分配，比较是
// 定长的 32 字节块，也不需要「分隔符会不会在输入里出现」这种担心。
type attestationCacheKey struct {
	// chain 是链字节的摘要。**不存链本身**：一是没必要（结果才是要复用的东西），
	// 二是避免调用方复用同一块 slice 时缓存里留着旧内容，三是 12 KB 级的
	// attestationChain 乘上条目数就是白占的内存。
	chain [sha256.Size]byte
	// challenge 是期望挑战值的摘要，challengeSet 区分 nil 与非 nil。
	//
	// 这个布尔位不是洁癖：opts.ExpectedChallenge 为 nil 表示「不检查挑战值」，
	// 而长度为零的非 nil slice 表示「要求挑战值必须为空」。这两种语义会给出不同的
	// ChallengeChecked，但 sha256(nil) 和 sha256([]byte{}) 是同一个摘要——只看
	// 摘要就会把「没做比对」的结论发给「比对过且不匹配」的输入。
	challenge    [sha256.Size]byte
	challengeSet bool
	// anchors 是 SIGMARK_ATTESTATION_EXTRA_ROOTS 的原值摘要。
	//
	// 它参与判定（attestationAnchorMatches 会拿外部锚验根），而且每次调用都重新读
	// 环境变量，所以它是这个函数的输入之一，必须进键：否则运营者新增一个外部锚后，
	// 之前被判成 ROOT_NOT_GOOGLE 的链还会继续命中旧结论，等于让配置不生效。
	anchors [sha256.Size]byte
}

var (
	attestationCacheMu      sync.RWMutex
	attestationCacheEntries = make(map[attestationCacheKey]AttestationResult, attestationCacheMaxEntries)
	attestationCacheHits    atomic.Int64
	attestationCacheMisses  atomic.Int64
)

// attestationExtraAnchorSource 读外部锚环境变量的原始值，读法与
// attestationExtraAnchors 完全一致（同一个变量、同样的 TrimSpace），这样键和
// 真正被解析的输入不会漂移。TestAttestationCacheEnvAnchorIsPartOfKey 钉住这件事。
func attestationExtraAnchorSource() string {
	return strings.TrimSpace(os.Getenv("SIGMARK_ATTESTATION_EXTRA_ROOTS"))
}

// attestationCacheKeyFor 把一次验证的全部输入折成缓存键。
func attestationCacheKeyFor(chain []byte, opts AttestationOptions) attestationCacheKey {
	key := attestationCacheKey{
		chain:        sha256.Sum256(chain),
		anchors:      sha256.Sum256([]byte(attestationExtraAnchorSource())),
		challengeSet: opts.ExpectedChallenge != nil,
	}
	if key.challengeSet {
		key.challenge = sha256.Sum256(opts.ExpectedChallenge)
	}
	return key
}

// cloneAttestationResult 复制一份结果，唯一目的是隔离 DeviceLocked 指向的那个 bool。
//
// AttestationResult 是值类型，但 DeviceLocked 是 *bool：如果缓存和调用方共用同一次
// 验证产生的那个指针，某个调用方改了 *result.DeviceLocked，就会污染后面所有命中。
// 「同样输入必须同样输出」是这层缓存的前提，一个字节的分配换这条不变量，值。
func cloneAttestationResult(result AttestationResult) AttestationResult {
	if result.DeviceLocked != nil {
		locked := *result.DeviceLocked
		result.DeviceLocked = &locked
	}
	return result
}

// attestationVerifyCached 是 VerifyAttestationChain 的实现：带缓存的验证。
//
// 并发安全：读走 RLock、写走 Lock，计数器是原子量。服务是多 goroutine 的，
// 同一台设备的链会被多个请求同时验——两个 goroutine 同时未命中、同时算一遍是可
// 接受的（幂等），但不能出现「一个在写 map、另一个在读」。
func attestationVerifyCached(chain []byte, opts AttestationOptions) AttestationResult {
	if opts.RevocationFile != "" {
		// 吊销列表是进程外的可变输入：同一路径的同一份文件下一次调用就可能是另一份
		// 内容，而内容会直接决定结论（LISTED_REVOKED / CHECKED_CLEAN / CHECK_FAILED）。
		// 用「路径 + 大小 + 时间戳」去近似「同一个输入」是自欺：文件被原地改写、
		// 时间戳精度不足、网络盘、甚至同一秒内两次重写都能让近似失效，而失效的
		// 表现是「设备撤销了却仍然通过」。
		// 这个字段默认空（本地部署没有吊销数据也没有出网），生产热路径根本走不到
		// 这条分支，所以这里直接不进缓存，比省下来的那点 CPU 划算得多。
		return verifyAttestationChain(chain, attestationGoogleRootPublicKey(), opts)
	}

	key := attestationCacheKeyFor(chain, opts)

	attestationCacheMu.RLock()
	cached, ok := attestationCacheEntries[key]
	attestationCacheMu.RUnlock()
	if ok {
		attestationCacheHits.Add(1)
		return cloneAttestationResult(cached)
	}
	attestationCacheMisses.Add(1)

	result := verifyAttestationChain(chain, attestationGoogleRootPublicKey(), opts)

	attestationCacheMu.Lock()
	// 双检：先算后锁的窗口里，另一个 goroutine 可能已经把同一个键写进去了。
	// 两者的值必然相同（同一个纯函数、同一个输入），所以先到的那份留着即可。
	if _, exists := attestationCacheEntries[key]; !exists &&
		len(attestationCacheEntries) < attestationCacheMaxEntries {
		attestationCacheEntries[key] = cloneAttestationResult(result)
	}
	attestationCacheMu.Unlock()

	return result
}

// attestationCacheStats 供测试与运维观察：命中数、未命中数、当前条目数。
//
// 三个数放在一次调用里返回，是因为它们必须来自同一个瞬间——分开读会得到
// 「hits+misses 对不上 entries 变化」的快照，那种数只会误导排障。
// 未命中数包含「因为容量满而没能写入」的那些：它们确实没命中，也确实没记住。
func attestationCacheStats() (hits, misses, entries int) {
	attestationCacheMu.RLock()
	entries = len(attestationCacheEntries)
	attestationCacheMu.RUnlock()
	return int(attestationCacheHits.Load()), int(attestationCacheMisses.Load()), entries
}

// attestationCacheReset 只给测试用：清空条目与计数器，让每个缓存测试从确定的
// 零点开始。生产代码不需要它——进程重启就是清空。
func attestationCacheReset() {
	attestationCacheMu.Lock()
	attestationCacheEntries = make(map[attestationCacheKey]AttestationResult, attestationCacheMaxEntries)
	attestationCacheMu.Unlock()
	attestationCacheHits.Store(0)
	attestationCacheMisses.Store(0)
}
