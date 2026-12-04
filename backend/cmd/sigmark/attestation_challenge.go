package main

// 服务端下发的证明挑战值。
//
// 背景：字段集 31 让客户端把 TEE 证书链传上来了，但挑战值一直是**客户端自己生成的随机数**。
// 那能防「抄别人的链」（服务端比对挑战值），防不了「客户端自己编一个挑战值再自己核对」——
// 后者意味着 `ChallengeChecked=true` 这句话的含金量打了折：它只证明「链里有这段数」，
// 不证明「这段数是我们要的」。
//
// 这里补上服务端下发：客户端先领一个一次性挑战值，再拿它去生成钥匙。
// 三条设计约束：
//
//  1. **一次性**。同一个挑战值只能被消费一次。可重复使用等于可重放：
//     别人录下一次合法的链，之后拿同一个挑战值反复提交都能过。
//  2. **有寿命**。领取后 N 分钟内必须上传，过期即失效。没有寿命的挑战值会在库里越积越多，
//     而且一条几个月前泄露的链永远可用。
//  3. **不落明文日志**。挑战值本身不是秘密（它会出现在证书里），但它的**消费状态**是判定依据，
//     日志里写全值会让排查时把「谁领了哪个」和「谁提交了哪个」混在一起。
//
// 存哪：直接进 PostgreSQL，不引入内存状态。进程重启后已领取的挑战值仍然有效——
// 内存方案在容器重启时会静默失效，表现为「明明刚领的挑战值被判无效」，那是最难查的一类问题。

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"golang.org/x/time/rate"
)

// errNoDatabase 表示这个进程没有连库。挑战值必须落库才能「一次性」，
// 所以没有库时领不到挑战值——这是能力缺失，不是拒绝服务，上层回 503 让客户端降级。
var errNoDatabase = errors.New("attestation challenge: 没有数据库连接")

const (
	// 挑战值 32 字节随机数：与 KeyMint 的 attestationChallenge 字段容量匹配，
	// 也给「同一秒内两次领取不撞」留足空间。
	attestationChallengeBytes = 32
	// 领取后 10 分钟内必须上传。比一次完整采集（含 GNSS/网络探测）的耗时留了余量，
	// 又短到让「几个月前泄露的链」不可能还在窗口内。
	attestationChallengeTTL = 10 * time.Minute
	// 一次清理最多删多少行：清理是顺手做的，不该变成一次大事务。
	attestationChallengeSweepLimit = 200
)

type attestationChallengeIssue struct {
	Challenge string `json:"challenge"`
	ExpiresAt string `json:"expiresAt"`
	Algorithm string `json:"algorithm"`
	Note      string `json:"note"`
}

// issueAttestationChallenge 生成并落库一个一次性挑战值。
func (s server) issueAttestationChallenge(ctx context.Context) (attestationChallengeIssue, error) {
	// 没有库就别往下走：挑战值必须落库才能「一次性」，纯内存方案在容器重启后
	// 会静默失效（表现为「刚领的挑战值被判无效」）。这里显式报错，让上层回 503。
	if s.db == nil {
		return attestationChallengeIssue{}, errNoDatabase
	}
	raw := make([]byte, attestationChallengeBytes)
	if _, err := rand.Read(raw); err != nil {
		return attestationChallengeIssue{}, err
	}
	encoded := base64.StdEncoding.EncodeToString(raw)
	expires := time.Now().Add(attestationChallengeTTL)
	_, err := s.db.Exec(ctx, `
		INSERT INTO attestation_challenges (challenge, expires_at)
		VALUES ($1, $2)`, encoded, expires)
	if err != nil {
		return attestationChallengeIssue{}, err
	}
	// 顺手清理过期行。失败不影响本次领取：清理是维护动作，不该让主流程失败。
	if _, sweepErr := s.db.Exec(ctx, `
		DELETE FROM attestation_challenges
		 WHERE challenge IN (SELECT challenge FROM attestation_challenges
		                      WHERE expires_at < now() LIMIT $1)`,
		attestationChallengeSweepLimit); sweepErr != nil {
		log.Printf("attestation challenge sweep failed: %v", sweepErr)
	}
	return attestationChallengeIssue{
		Challenge: encoded,
		ExpiresAt: expires.UTC().Format(time.RFC3339),
		Algorithm: "Ed25519-free; KeyMint attestationChallenge (raw bytes, base64)",
		Note: "领取后 10 分钟内上传；一次性，消费即失效。" +
			"客户端必须把它原样交给 KeyGenParameterSpec.setAttestationChallenge，不要自己再生成一个。",
	}, nil
}

// 挑战值来源。这三个值决定 TEE 证据的**绑定强度**，不是一个布尔「通过/不通过」。
const (
	// challengeServerIssued：服务端下发、未过期、本次首次使用。
	// 只有这一档能证明「这条链是为这次采集签的」。
	challengeServerIssued = "server-issued"
	// challengeSelfIssued：客户端自己生成的挑战值。App 在字段集 31 时就是这么做的
	// （`UUID.randomUUID()`），服务端没发过它。这**不是错误**——它仍然防「抄别人的链」，
	// 只是防不了「客户端自己编一个再自己核对」。把它当错误拒掉，等于让所有真实上传失败。
	challengeSelfIssued = "self-issued"
	// challengeReplayed：服务端发过、但已经用过。这是真异常，必须拒。
	challengeReplayed = "replayed"
	// challengeExpired：服务端发过、但已过期。时钟不对或超时，必须拒。
	challengeExpired = "expired"
)

// classifyAttestationChallenge 判定挑战值来源并消费它。
//
// ## 一次真实的误判（这段注释比代码重要）
//
// 我第一版把「服务端没发过」直接判成 400，结果**所有真实上传全部失败**：
// App 的挑战值是 `UUID.randomUUID()` 自己生成的，从来不在服务端表里。
// 日志连续四条「这个挑战值不是服务端下发的」就是现场。
//
// 错在把「绑定强度」当成了「合法性」。客户端自生成的挑战值不是攻击，是**当前客户端的实现**；
// 正确的处置是照收，但把它标成 `self-issued`，让下游知道这条证据的绑定强度低一档。
// 安全上的失败方向应该是「降级并说明」，不是「拒绝服务」。
func (s server) classifyAttestationChallenge(ctx context.Context, challenge string) (string, string) {
	challenge = strings.TrimSpace(challenge)
	if s.db == nil {
		// 没库就判不了来源，只能按最保守的一档记：不声称绑定过。
		return challengeSelfIssued, "服务端没有数据库连接，无法核对挑战值来源"
	}
	if challenge == "" {
		// 空值：客户端接了这个字段但取值失败（探针抛异常）。照收，
		// 因为拒掉它等于让「探针坏了」变成「上传失败」，两个问题会混成一个。
		return challengeSelfIssued, "挑战值为空，无法判断绑定强度"
	}
	// 一条 UPDATE ... RETURNING 完成「检查 + 标记已用」，避免 SELECT 再 UPDATE 之间的竞态。
	// 两个并发请求拿同一个挑战值时，只有一个能拿到行。
	var expiresAt time.Time
	err := s.db.QueryRow(ctx, `
		UPDATE attestation_challenges
		   SET consumed_at = now()
		 WHERE challenge = $1 AND consumed_at IS NULL AND expires_at > now()
		RETURNING expires_at`, challenge).Scan(&expiresAt)
	if err == nil {
		return challengeServerIssued, ""
	}
	// 没抢到：查一次分清「发过但用过/过期」与「压根没发过」。
	// 前两者是真异常（重放 / 时钟），第三者只是客户端自生成。
	var rowExpires time.Time
	var rowConsumed *time.Time
	queryErr := s.db.QueryRow(ctx, `
		SELECT expires_at, consumed_at FROM attestation_challenges WHERE challenge = $1`,
		challenge).Scan(&rowExpires, &rowConsumed)
	switch {
	case queryErr != nil:
		return challengeSelfIssued, "客户端自生成的挑战值（服务端未下发）"
	case rowConsumed != nil:
		return challengeReplayed, "这个挑战值已经被用过（一次性，防重放）"
	default:
		return challengeExpired, "这个挑战值已过期"
	}
}

// existingReceipt 回答「这份报告是不是已经在库里」，并回它的 id 与是否已绑档案。
//
// 它只在一种判断里用：挑战值被判「重放」时，先分清这是客户端重试还是真重放。
//
// ## 为什么必须回 id，而不是只回一个 bool
//
// 只回 bool 的版本会走到 storeReport，而那时 report.ChallengeBinding 已经被改成
// `replayed`（第一次入库时是 `server-issued`）。正文变了，storeReport 的幂等比较
// （`body=$3::jsonb`）判成「同 id 不同内容」，返回 409 request_id_conflict。
// 也就是说：网络抖一下，客户端重试，服务端回 409——而报告其实早就进库了。
// 现场表现是「上传失败，但后台已经有这条」，最难解释的一类。
//
// 所以重试必须走「回执原样再发一次」这条路，不能重新入库。
func (s server) existingReceipt(ctx context.Context, batch, requestID string) (id string, linked bool, found bool) {
	if s.db == nil || requestID == "" {
		return "", false, false
	}
	err := s.db.QueryRow(ctx, `SELECT id, asset_id IS NOT NULL FROM reports WHERE batch=$1 AND request_id=$2`,
		batch, requestID).Scan(&id, &linked)
	if err != nil {
		if !errors.Is(err, pgx.ErrNoRows) {
			log.Printf("attestation challenge retry check failed: %v", err)
		}
		return "", false, false
	}
	return id, linked, true
}

// attestationChallengeOf 从参数里取挑战值，并回答「报告到底带没带这个字段」。
//
// 为什么要把「带了空值」与「没带」分开：前者是客户端接了这个字段但取值失败
// （探针抛异常），后者是旧版客户端根本没有这个字段。前者该拒，后者该放行。
func attestationChallengeOf(parameters []Parameter) (string, bool) {
	for _, p := range parameters {
		if p.Group != "environment" || p.Key != "attestationChallenge" {
			continue
		}
		if p.Status != "AVAILABLE" || p.Value == nil {
			// 字段在、但没值：客户端接了这条通道却没拿到东西。
			// 交给上层按「空挑战值」处理（会被 consume 拒掉），而不是当成没带。
			return "", true
		}
		return *p.Value, true
	}
	return "", false
}

func (s server) attestationChallenge(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	issue, err := s.issueAttestationChallenge(ctx)
	if err != nil {
		log.Printf("attestation challenge issue failed: %v", err)
		fail(w, 503, "storage_unavailable")
		return
	}
	send(w, 200, map[string]any{
		"schema":    "sigmark-attestation-challenge/1",
		"challenge": issue.Challenge,
		"expiresAt": issue.ExpiresAt,
		"algorithm": issue.Algorithm,
		"note":      issue.Note,
	})
}

// mountAttestationChallengeRoutes 把领取挑战值的入口挂在 **api 根下**，不是管理端。
//
// 为什么不是管理端：会领挑战值的是采集 App，它手里只有报告接口的匿名额度，
// 没有任何管理令牌。挂在 `/api/admin/` 下面，App 拿到的永远是 401，
// 于是 `issue()` 返回 null、退回本地随机数——闭包看起来接好了，
// 真机上却永远是 `self-issued`。这类「代码通了、链路没通」的错必须靠挂载位置避免。
//
// 匿名可达是否安全：挑战值本身会出现在证书里，不是秘密；秘密是「谁领过它」。
// 谁都能提交报告，所以谁都能领挑战值，两者权限必须一致，否则绑定链就天生断一半。
func (s server) mountAttestationChallengeRoutes(r httpRouter) {
	// 限流与上报接口同档：每次领取都会写一行库、还会顺手做一次清理，
	// 不设限的话一个死循环客户端能把库刷成挑战值垃圾场。
	r.Get("/v1/attestation/challenge",
		limit(rate.NewLimiter(2, 10))(http.HandlerFunc(s.attestationChallenge)).ServeHTTP)
}

// httpRouter 是 chi.Router 的最小子集，避免这个文件为了一个方法去 import chi。
type httpRouter interface {
	Get(pattern string, handlerFn http.HandlerFunc)
}
