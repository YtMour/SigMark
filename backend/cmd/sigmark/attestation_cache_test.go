package main

import (
	"crypto/x509"
	"encoding/base64"
	"fmt"
	"math/big"
	"os"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

// 缓存这一层的守卫测试。
//
// 这类优化最危险的失败形态不是「没加速」，而是「加速了但答案变了」：判定链上多一个
// 假绿的 Trusted，比多花 4 ms 严重得多。所以这里的每一条都在钉同一件事——
// 缓存只允许复用结论，不允许改变结论。

// kaTestPinRootAnchor 把夹具链的根公钥塞进 SIGMARK_ATTESTATION_EXTRA_ROOTS。
//
// 没有这一步，夹具链永远卡在 ROOT_NOT_GOOGLE（它不可能用 Google 的私钥签），
// 挑战值比对那一步根本走不到，于是「挑战值有没有混进缓存键」在结果上看不出差别，
// 测试就会假绿。
func kaTestPinRootAnchor(t *testing.T) {
	t.Helper()
	rootKey, _, _ := kaTestKeys(t)
	pkix, err := x509.MarshalPKIXPublicKey(&rootKey.PublicKey)
	if err != nil {
		t.Fatalf("marshal root key: %v", err)
	}
	t.Setenv("SIGMARK_ATTESTATION_EXTRA_ROOTS", base64.StdEncoding.EncodeToString(pkix))
	kaTestResetAnchorParseCache()
}

// kaTestClearRootAnchor 把外部锚清空，并同样清掉「按 env 原值记忆」的解析缓存，
// 保证下一次读到的确实是空锚而不是上一个测试留下的那套。
func kaTestClearRootAnchor(t *testing.T) {
	t.Helper()
	t.Setenv("SIGMARK_ATTESTATION_EXTRA_ROOTS", "")
	kaTestResetAnchorParseCache()
}

func kaTestResetAnchorParseCache() {
	attestationExtraMu.Lock()
	attestationExtraSource = ""
	attestationExtraKeys = nil
	attestationExtraErr = nil
	attestationExtraMu.Unlock()
}

// TestAttestationCacheHitReturnsSameResult：同输入第二次必须命中，且结构体完全一致。
// 顺带钉住「失败结果也缓存」——坏链被同一台设备反复上报时不该重复烧 CPU。
func TestAttestationCacheHitReturnsSameResult(t *testing.T) {
	kaTestClearRootAnchor(t)
	attestationCacheReset()

	chain := kaTestBuildChain(t, kaTestChainOptions{})
	opts := AttestationOptions{}

	first := VerifyAttestationChain(chain.DER, opts)
	second := VerifyAttestationChain(chain.DER, opts)
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("同输入两次调用结果不同：\n第一次：%+v\n第二次：%+v", first, second)
	}
	hits, misses, entries := attestationCacheStats()
	if hits != 1 || misses != 1 || entries != 1 {
		t.Fatalf("hits/misses/entries = %d/%d/%d，应为 1/1/1", hits, misses, entries)
	}
	if first.Trusted || first.Reason != AttestationReasonRootNotGoogle {
		t.Fatalf("夹具链在无外部锚时应判 ROOT_NOT_GOOGLE，实得 Trusted=%v reason=%q",
			first.Trusted, first.Reason)
	}

	// 失败结果同样进缓存：解析不了的字节连报两次，第二次不该再解析一遍。
	garbage := []byte("this is not a certificate chain")
	g1 := VerifyAttestationChain(garbage, opts)
	g2 := VerifyAttestationChain(garbage, opts)
	if g1.Reason != AttestationReasonParseFailed {
		t.Fatalf("非证书字节的结论 = %q，应为 %q", g1.Reason, AttestationReasonParseFailed)
	}
	if !reflect.DeepEqual(g1, g2) {
		t.Fatalf("坏链两次调用结果不同：\n第一次：%+v\n第二次：%+v", g1, g2)
	}
	hits, misses, entries = attestationCacheStats()
	if hits != 2 || misses != 2 || entries != 2 {
		t.Fatalf("hits/misses/entries = %d/%d/%d，应为 2/2/2", hits, misses, entries)
	}
	t.Logf("同输入重复与其坏链重复：hits=%d misses=%d entries=%d", hits, misses, entries)
}

// TestAttestationCacheChallengeSeparatesEntries：链一样、挑战值不一样，必须是两条条目。
//
// 混成一条的后果很具体：一份挑战值对不上本次采集的链（可能就是从别的设备抄来的）
// 会拿到「挑战值已比对且匹配」的缓存结论，ATESTED 层级就被这种链骗开了。
func TestAttestationCacheChallengeSeparatesEntries(t *testing.T) {
	kaTestPinRootAnchor(t)
	attestationCacheReset()

	chain := kaTestBuildChain(t, kaTestChainOptions{Challenge: []byte("alpha")})
	good := AttestationOptions{ExpectedChallenge: []byte("alpha")}
	bad := AttestationOptions{ExpectedChallenge: []byte("beta")}

	matched := VerifyAttestationChain(chain.DER, good)
	if !matched.Trusted || !matched.ChallengeMatched || !matched.ChallengeChecked {
		t.Fatalf("挑战值匹配、外部锚命中时应整链通过，实得 %+v", matched)
	}
	mismatched := VerifyAttestationChain(chain.DER, bad)
	if mismatched.Trusted {
		t.Fatal("挑战值不匹配的链被判成可信")
	}
	if mismatched.Reason != AttestationReasonChallengeMismatch {
		t.Fatalf("挑战值不匹配的结论 = %q，应为 %q", mismatched.Reason, AttestationReasonChallengeMismatch)
	}

	hits, misses, entries := attestationCacheStats()
	if hits != 0 || misses != 2 || entries != 2 {
		t.Fatalf("两个挑战值应产生两条条目：hits/misses/entries = %d/%d/%d，应为 0/2/2",
			hits, misses, entries)
	}

	// 各自重复一次：必须命中自己那条，不能命中「同一条链」的另一条。
	if got := VerifyAttestationChain(chain.DER, good); !reflect.DeepEqual(got, matched) {
		t.Fatalf("挑战值匹配的那条命中后被换成了别的结论：\n期望：%+v\n实得：%+v", matched, got)
	}
	if got := VerifyAttestationChain(chain.DER, bad); !reflect.DeepEqual(got, mismatched) {
		t.Fatalf("挑战值不匹配的那条命中后被换成了别的结论：\n期望：%+v\n实得：%+v", mismatched, got)
	}

	// nil（不检查挑战值）与「非 nil 空 slice」（要求挑战值为空）语义不同，
	// 但 sha256 摘要相同，必须靠 challengeSet 位区分开。
	unchecked := VerifyAttestationChain(chain.DER, AttestationOptions{})
	if !unchecked.Trusted || unchecked.ChallengeChecked {
		t.Fatalf("nil 挑战值应「验过但不做比对」，实得 %+v", unchecked)
	}
	empty := VerifyAttestationChain(chain.DER, AttestationOptions{ExpectedChallenge: []byte{}})
	if empty.Trusted || empty.Reason != AttestationReasonChallengeMismatch {
		t.Fatalf("空挑战值应比对失败，实得 %+v", empty)
	}
	if got := VerifyAttestationChain(chain.DER, AttestationOptions{}); !reflect.DeepEqual(got, unchecked) {
		t.Fatalf("nil 与空 slice 的条目被混了：nil 那条拿到了空 slice 的结论 %+v", got)
	}
	hits, misses, entries = attestationCacheStats()
	if hits != 3 || misses != 4 || entries != 4 {
		t.Fatalf("四条条目各命中一次：hits/misses/entries = %d/%d/%d，应为 3/4/4",
			hits, misses, entries)
	}
	t.Logf("挑战值维度：hits=%d misses=%d entries=%d", hits, misses, entries)
}

// TestAttestationCacheEnvAnchorIsPartOfKey：外部锚变了，同样的链字节必须重算。
//
// 反例很实在：运营者新增了一个外部锚想让某台设备的链通过，结果缓存还拿着「上次
// 判它 ROOT_NOT_GOOGLE」的旧结论，配置看起来生效了、其实一条也没生效。
func TestAttestationCacheEnvAnchorIsPartOfKey(t *testing.T) {
	kaTestClearRootAnchor(t)
	attestationCacheReset()

	chain := kaTestBuildChain(t, kaTestChainOptions{})
	opts := AttestationOptions{}

	withoutAnchor := VerifyAttestationChain(chain.DER, opts)
	if withoutAnchor.Trusted || withoutAnchor.Reason != AttestationReasonRootNotGoogle {
		t.Fatalf("没有外部锚时应判 ROOT_NOT_GOOGLE，实得 %+v", withoutAnchor)
	}

	kaTestPinRootAnchor(t)
	withAnchor := VerifyAttestationChain(chain.DER, opts)
	if !withAnchor.Trusted {
		t.Fatalf("钉上外部锚后同一条链仍未通过：reason=%q detail=%s",
			withAnchor.Reason, withAnchor.Detail)
	}

	hits, misses, entries := attestationCacheStats()
	if hits != 0 || misses != 2 || entries != 2 {
		t.Fatalf("链字节相同但外部锚变了，不许命中：hits/misses/entries = %d/%d/%d，应为 0/2/2",
			hits, misses, entries)
	}
	t.Logf("外部锚参与缓存键：hits=%d misses=%d entries=%d", hits, misses, entries)
}

// TestAttestationCacheConcurrentCallsAgree：8 个 goroutine 各 100 次，结果全局一致。
//
// 服务是多 goroutine 的，同一台设备的链会被多个请求同时验。这里用 4 条不同的链
// 交错跑，让「同时读」和「同时写」都真的发生；配合 -race 才能证明没有数据竞争。
func TestAttestationCacheConcurrentCallsAgree(t *testing.T) {
	kaTestPinRootAnchor(t)
	attestationCacheReset()

	const variants = 4
	chains := make([]*kaTestChain, variants)
	references := make([]AttestationResult, variants)
	opts := []AttestationOptions{
		{ExpectedChallenge: []byte("concurrent-0")},
		{ExpectedChallenge: []byte("concurrent-1")},
		{ExpectedChallenge: []byte("concurrent-2")},
		{ExpectedChallenge: []byte("concurrent-3")},
	}
	for i := 0; i < variants; i++ {
		chains[i] = kaTestBuildChain(t, kaTestChainOptions{
			Challenge:  opts[i].ExpectedChallenge,
			LeafSerial: big.NewInt(int64(0x5A0000 + i)),
		})
		// 参考值走不走缓存的验证路径取，避免「缓存自己跟自己一致」这种循环论证。
		references[i] = verifyAttestationChain(chains[i].DER, attestationGoogleRootPublicKey(), opts[i])
		if !references[i].Trusted {
			t.Fatalf("夹具链 %d 在钉锚后应通过，实得 %+v", i, references[i])
		}
	}

	const goroutines = 8
	const rounds = 100
	failures := make(chan string, goroutines)
	var wg sync.WaitGroup
	for g := 0; g < goroutines; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for r := 0; r < rounds; r++ {
				idx := (g + r) % variants
				got := VerifyAttestationChain(chains[idx].DER, opts[idx])
				if !reflect.DeepEqual(got, references[idx]) {
					failures <- fmt.Sprintf("goroutine %d round %d 变体 %d：\n期望 %+v\n实得 %+v",
						g, r, idx, references[idx], got)
					return
				}
			}
		}(g)
	}
	wg.Wait()
	close(failures)
	for msg := range failures {
		t.Fatal(msg)
	}

	hits, misses, entries := attestationCacheStats()
	if hits+misses != goroutines*rounds {
		t.Fatalf("hits+misses = %d，应等于调用次数 %d", hits+misses, goroutines*rounds)
	}
	if entries != variants {
		t.Fatalf("entries = %d，应为 %d（4 条不同链就是 4 条条目）", entries, variants)
	}
	t.Logf("并发 8×100：hits=%d misses=%d entries=%d", hits, misses, entries)
}

// TestAttestationCacheCapacityCap：塞 300 条唯一输入，条目不许超过上限。
//
// 「满了就不再写入」而不是 LRU：条目数上界是设备数（几十条），超出说明输入异常，
// 此时该放弃优化而不是吃内存。这里同时钉住「满了之后旧的还能命中」——上限只能
// 拦住新条目，不能把已有条目的可用性一起搞坏。
func TestAttestationCacheCapacityCap(t *testing.T) {
	kaTestClearRootAnchor(t)
	attestationCacheReset()

	const total = 300
	for i := 0; i < total; i++ {
		input := []byte(fmt.Sprintf("attestation-cache-capacity-%d", i))
		VerifyAttestationChain(input, AttestationOptions{})
	}

	hits, misses, entries := attestationCacheStats()
	if entries > attestationCacheMaxEntries {
		t.Fatalf("entries = %d，超过上限 %d", entries, attestationCacheMaxEntries)
	}
	if entries != attestationCacheMaxEntries {
		t.Fatalf("entries = %d，应为 %d（300 条唯一输入足够塞满上限）", entries, attestationCacheMaxEntries)
	}
	if hits != 0 || misses != total {
		t.Fatalf("hits/misses = %d/%d，应为 0/%d", hits, misses, total)
	}

	// 上限之后：已有条目照样命中，而且结论与第一次那条一致。
	first := VerifyAttestationChain([]byte("attestation-cache-capacity-0"), AttestationOptions{})
	if first.Reason != AttestationReasonParseFailed {
		t.Fatalf("条目 0 的结论 = %q，应为 %q", first.Reason, AttestationReasonParseFailed)
	}
	hits, misses, entries = attestationCacheStats()
	if hits != 1 || misses != total || entries != attestationCacheMaxEntries {
		t.Fatalf("满容量后旧条目仍应命中：hits/misses/entries = %d/%d/%d，应为 1/%d/%d",
			hits, misses, entries, total, attestationCacheMaxEntries)
	}
	t.Logf("容量上限：hits=%d misses=%d entries=%d", hits, misses, entries)
}

// TestAttestationCacheMatchesUncachedVerifier：走缓存与不走缓存，逐字段完全相同。
//
// 这是整个缓存的正确性底线。缓存抄错一个字段（比如把 ChallengeChecked 抄成 false）
// 在别的测试里可能都在覆盖范围外，这里用同一批输入把两条路径直接对撞。
func TestAttestationCacheMatchesUncachedVerifier(t *testing.T) {
	kaTestClearRootAnchor(t)
	attestationCacheReset()

	local := kaTestBuildChain(t, kaTestChainOptions{Challenge: []byte("eq")})
	corrupt := kaTestBuildChain(t, kaTestChainOptions{CorruptLeaf: true, LeafSerial: big.NewInt(0x7A7A)})
	cases := []struct {
		name  string
		chain []byte
		opts  AttestationOptions
	}{
		{name: "DER 链", chain: local.DER},
		{name: "PEM 链", chain: local.PEM},
		{name: "挑战值匹配", chain: local.DER, opts: AttestationOptions{ExpectedChallenge: []byte("eq")}},
		{name: "挑战值为空 slice", chain: local.DER, opts: AttestationOptions{ExpectedChallenge: []byte{}}},
		{name: "坏叶子签名", chain: corrupt.DER},
		{name: "空输入", chain: nil},
		{name: "非证书字节", chain: []byte("garbage bytes, definitely not DER")},
		{name: "截断的 DER", chain: local.DER[:len(local.DER)/2]},
	}
	for _, c := range cases {
		cached := VerifyAttestationChain(c.chain, c.opts)
		direct := verifyAttestationChain(c.chain, attestationGoogleRootPublicKey(), c.opts)
		if !reflect.DeepEqual(cached, direct) {
			t.Fatalf("%s：走缓存与不走缓存结果不同\n缓存：%+v\n直接：%+v", c.name, cached, direct)
		}
		// 每个用例重复一次：命中路径也要给出同一个结构体。
		if again := VerifyAttestationChain(c.chain, c.opts); !reflect.DeepEqual(again, direct) {
			t.Fatalf("%s：第二次（命中）与直接验证结果不同\n命中：%+v\n直接：%+v", c.name, again, direct)
		}
	}
	hits, misses, entries := attestationCacheStats()
	t.Logf("等价性：%d 个用例，hits=%d misses=%d entries=%d", len(cases), hits, misses, entries)
}

// TestAttestationCacheRevocationBypassesCache：要求查吊销时一律真查，不进缓存。
//
// 吊销文件是进程外的可变输入，内容会直接改结论；用路径近似「同一个输入」等于
// 允许「设备被撤销了却仍然通过」。这条分支不进缓存，所以计数也不该动。
func TestAttestationCacheRevocationBypassesCache(t *testing.T) {
	kaTestClearRootAnchor(t)
	attestationCacheReset()

	chain := kaTestBuildChain(t, kaTestChainOptions{})
	path := kaTestWriteRevocationFile(t, map[string]attestationRevocationEntry{
		"4D3A21": {Reason: "KEY_COMPROMISE", Status: "REVOKED"},
	})
	opts := AttestationOptions{RevocationFile: path}

	VerifyAttestationChain(chain.DER, opts)
	VerifyAttestationChain(chain.DER, opts)

	hits, misses, entries := attestationCacheStats()
	if hits != 0 || misses != 0 || entries != 0 {
		t.Fatalf("带吊销文件时不该读写缓存：hits/misses/entries = %d/%d/%d，应为 0/0/0",
			hits, misses, entries)
	}
	t.Logf("吊销分支：hits=%d misses=%d entries=%d（按设计为 0/0/0）", hits, misses, entries)
}

// TestAttestationCacheWarmMeasured 打印真机链的实测数字：不缓存 vs 走缓存。
//
// 只打日志、不做严格计时断言：CI 机器负载不可控，把「快多少倍」写成断言会变成
// 一条随机失败的测试，而它想证明的事情已经有等价性与计数测试钉住了。
func TestAttestationCacheWarmMeasured(t *testing.T) {
	raw, err := os.ReadFile("output/chain.b64")
	if err != nil {
		t.Skip("没有真机链样本 output/chain.b64，跳过计时")
	}
	der, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(raw)))
	if err != nil {
		t.Fatalf("chain.b64 base64: %v", err)
	}
	opts := AttestationOptions{}

	const coldRounds = 20
	// 命中路径太快，单次测量会掉进 Windows 计时器分辨率里（读出 0s）；
	// 多跑几轮把它抬到毫秒量级，数字才有意义。
	const warmRounds = 5000

	// 不缓存：绕过缓存入口，每次都做完整的证书链验签。
	attestationCacheReset()
	coldStart := time.Now()
	for i := 0; i < coldRounds; i++ {
		verifyAttestationChain(der, attestationGoogleRootPublicKey(), opts)
	}
	cold := time.Since(coldStart)

	// 走缓存：先写一次（这一次必然未命中），之后每一次都应该是纯命中。
	attestationCacheReset()
	VerifyAttestationChain(der, opts)
	warmStart := time.Now()
	for i := 0; i < warmRounds; i++ {
		VerifyAttestationChain(der, opts)
	}
	warm := time.Since(warmStart)

	hits, misses, entries := attestationCacheStats()
	if hits != warmRounds {
		t.Fatalf("预热后 %d 次调用应全部命中，实得 hits=%d misses=%d", warmRounds, hits, misses)
	}
	sample := VerifyAttestationChain(der, opts)
	perHit := warm / warmRounds
	t.Logf("真机链 %d 字节：不缓存 %v/次（%d 次共 %v），命中 %v/次（%d 次共 %v）",
		len(der), cold/coldRounds, coldRounds, cold, perHit, warmRounds, warm)
	if perHit > 0 {
		t.Logf("提速约 %.0f 倍；预热那一次未命中 %v", float64(cold/coldRounds)/float64(perHit), cold/coldRounds)
	}
	t.Logf("hits=%d misses=%d entries=%d；该链结论 Trusted=%v RootKind=%s Reason=%s SecurityLevel=%s BootState=%s",
		hits, misses, entries, sample.Trusted, sample.RootKind, sample.Reason,
		sample.SecurityLevel, sample.VerifiedBootState)
}

// BenchmarkAttestationCacheCold 与本文件里的 BenchmarkAttestationCacheWarm 配对，
// 用来量化「命中 vs 不命中」的差距。没有真机链样本时跳过。
func benchmarkAttestationChain(b *testing.B) []byte {
	b.Helper()
	raw, err := os.ReadFile("output/chain.b64")
	if err != nil {
		b.Skip("没有真机链样本 output/chain.b64")
	}
	der, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(raw)))
	if err != nil {
		b.Fatalf("chain.b64 base64: %v", err)
	}
	return der
}

func BenchmarkAttestationCacheCold(b *testing.B) {
	der := benchmarkAttestationChain(b)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		verifyAttestationChain(der, attestationGoogleRootPublicKey(), AttestationOptions{})
	}
}

func BenchmarkAttestationCacheWarm(b *testing.B) {
	der := benchmarkAttestationChain(b)
	attestationCacheReset()
	VerifyAttestationChain(der, AttestationOptions{}) // 先写一次，之后每次都是命中
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		VerifyAttestationChain(der, AttestationOptions{})
	}
}

// 下面两个基准是同一个基准（score 全流程）的 A/B，用来量「缓存到底值多少」。
//
// 冷的那一侧不去改生产代码关缓存，而是先把缓存塞到容量上限：满了就不再写入，
// 于是每份带链的报告都必须真的验一遍签——这正是缓存不存在的效果。唯一多出来的
// 是每次一次 sha256 加一次未命中的查找，µs 级，不改变结论。

func BenchmarkScoreReportDocumentColdCache(b *testing.B) {
	docs := loadBenchmarkReports(b)
	if len(docs) == 0 {
		b.Skip("没有样本")
	}
	attestationCacheReset()
	for i := 0; i < attestationCacheMaxEntries; i++ {
		VerifyAttestationChain([]byte(fmt.Sprintf("bench-cache-filler-%d", i)), AttestationOptions{})
	}
	if _, _, entries := attestationCacheStats(); entries != attestationCacheMaxEntries {
		b.Fatalf("冷基准的模拟失败：entries = %d，应为 %d", entries, attestationCacheMaxEntries)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = scoreReportDocument(docs[i%len(docs)])
	}
}

func BenchmarkScoreReportDocumentWarmCache(b *testing.B) {
	docs := loadBenchmarkReports(b)
	if len(docs) == 0 {
		b.Skip("没有样本")
	}
	attestationCacheReset()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = scoreReportDocument(docs[i%len(docs)])
	}
	hits, misses, entries := attestationCacheStats()
	b.Logf("hits=%d misses=%d entries=%d", hits, misses, entries)
}
