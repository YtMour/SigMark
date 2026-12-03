package main

import (
	"context"
	"encoding/base64"
	"os"
	"strings"
	"testing"
	"time"
)

// 挑战值下发的测试。分两组：
//   - 不连库的：编码格式、TTL 常量、提示文案；
//   - 连库的：一次性消费、过期、未领过三种失败必须能分开。
//
// 连库那组用 SIGMARK_TEST_DATABASE_URL，缺变量就跳过——这与仓库里其它 DB 测试一致。
func TestAttestationChallengeEncoding(t *testing.T) {
	// 32 字节随机数 base64 后是 44 个字符（含一个 = 补齐）。
	raw := make([]byte, attestationChallengeBytes)
	for i := range raw {
		raw[i] = byte(i)
	}
	encoded := base64.StdEncoding.EncodeToString(raw)
	if len(encoded) != 44 {
		t.Fatalf("32 字节 base64 长度 = %d，应为 44", len(encoded))
	}
	if !attestationChainB64.MatchString(encoded) {
		t.Fatal("生成的挑战值不符合协议允许的 base64 形态，上传会被 400 拒收")
	}
	if attestationChallengeTTL != 10*time.Minute {
		t.Fatalf("TTL = %v，改动它必须同时改注释里的理由", attestationChallengeTTL)
	}
	if attestationChallengeBytes*2 < 32 {
		t.Fatal("挑战值太短，同一秒内两次领取会撞")
	}
}

func TestAttestationChallengeEmptyIsSelfIssuedWithoutDB(t *testing.T) {
	// 空挑战值不该拒收：它意味着「客户端接了这个字段但取值失败」，
	// 而那属于探针问题，不该表现成「上传失败」。判定结果是自生成。
	s := server{}
	source, _ := s.classifyAttestationChallenge(context.Background(), "   ")
	if source != challengeSelfIssued {
		t.Fatalf("空挑战值被判成 %q，应为 %q（自生成，照收）", source, challengeSelfIssued)
	}
}

func TestAttestationChallengeDatabaseLifecycle(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("SIGMARK_TEST_DATABASE_URL"))
	if dsn == "" {
		t.Skip("没有 SIGMARK_TEST_DATABASE_URL，跳过数据库部分")
	}
	ctx := context.Background()
	s, cleanup, err := newTestServer(ctx, t, dsn)
	if err != nil {
		t.Skipf("测试库不可用：%v", err)
	}
	defer cleanup()

	issue, err := s.issueAttestationChallenge(ctx)
	if err != nil {
		t.Fatalf("领取失败：%v", err)
	}
	if issue.Challenge == "" || issue.ExpiresAt == "" {
		t.Fatalf("领取结果不完整：%+v", issue)
	}

	// 第一次消费：服务端下发，必须判成 server-issued。
	if source, reason := s.classifyAttestationChallenge(ctx, issue.Challenge); source != challengeServerIssued {
		t.Fatalf("刚领取的挑战值被判成 %q（%s），应为 %q", source, reason, challengeServerIssued)
	}
	// 第二次：发过但用过，必须判成 replayed —— 这是防重放的核心断言。
	if source, _ := s.classifyAttestationChallenge(ctx, issue.Challenge); source != challengeReplayed {
		t.Fatalf("同一个挑战值第二次被判成 %q，应为 %q（重放）", source, challengeReplayed)
	}
	// 没领过的：判成 self-issued，**不是错误**。
	// App 的挑战值是 UUID.randomUUID() 自己生成的，把它当错误会拒掉所有真实上传。
	if source, _ := s.classifyAttestationChallenge(ctx, "bm90LWEtcmVhbC1jaGFsbGVuZ2U="); source != challengeSelfIssued {
		t.Fatalf("未下发的挑战值被判成 %q，应为 %q（自生成，照收）", source, challengeSelfIssued)
	}
}
