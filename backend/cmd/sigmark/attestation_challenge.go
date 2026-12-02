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
	"log"
	"net/http"
	"strings"
	"time"
)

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

// consumeAttestationChallenge 校验并消费一个挑战值。
//
// 返回 (true, "") 表示这个挑战值是**服务端发过、未过期、未被用过**的。
// 其余情况返回 false 和一句人话原因——原因要能区分「没领过」「过期了」「用过了」，
// 因为这三者指向完全不同的故障：客户端没接、时钟不对、重放。
func (s server) consumeAttestationChallenge(ctx context.Context, challenge string) (bool, string) {
	challenge = strings.TrimSpace(challenge)
	if challenge == "" {
		return false, "未提交挑战值"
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
		return true, ""
	}
	// 没抢到：区分三种原因。这里再查一次是为了给出准确的诊断，不参与判定。
	var rowExpires time.Time
	var rowConsumed *time.Time
	queryErr := s.db.QueryRow(ctx, `
		SELECT expires_at, consumed_at FROM attestation_challenges WHERE challenge = $1`,
		challenge).Scan(&rowExpires, &rowConsumed)
	switch {
	case queryErr != nil:
		return false, "这个挑战值不是服务端下发的"
	case rowConsumed != nil:
		return false, "这个挑战值已经被用过（一次性，防重放）"
	default:
		return false, "这个挑战值已过期"
	}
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

func (s server) mountAttestationChallengeRoutes(r httpRouter) {
	r.Get("/attestation/challenge", s.attestationChallenge)
}

// httpRouter 是 chi.Router 的最小子集，避免这个文件为了一个方法去 import chi。
type httpRouter interface {
	Get(pattern string, handlerFn http.HandlerFunc)
}
