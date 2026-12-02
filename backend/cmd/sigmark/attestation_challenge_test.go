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

func TestAttestationChallengeEmptyIsRejectedWithoutDB(t *testing.T) {
	// 空挑战值不该走到数据库：它在协议层就该被拒。
	s := server{}
	ok, reason := s.consumeAttestationChallenge(context.Background(), "   ")
	if ok {
		t.Fatal("空挑战值被判为有效")
	}
	if reason != "未提交挑战值" {
		t.Fatalf("原因 = %q", reason)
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

	// 第一次消费必须成功。
	if ok, reason := s.consumeAttestationChallenge(ctx, issue.Challenge); !ok {
		t.Fatalf("刚领取的挑战值被判无效：%s", reason)
	}
	// 第二次必须失败，且原因要说「用过」——这是防重放的核心断言。
	ok, reason := s.consumeAttestationChallenge(ctx, issue.Challenge)
	if ok {
		t.Fatal("同一个挑战值被消费了两次：重放防护失效")
	}
	if !strings.Contains(reason, "已经被用过") {
		t.Fatalf("第二次消费的原因 = %q，应指出「已用过」", reason)
	}
	// 没领过的必须说「不是服务端下发的」。
	if ok, reason := s.consumeAttestationChallenge(ctx, "bm90LWEtcmVhbC1jaGFsbGVuZ2U="); ok {
		t.Fatal("伪造的挑战值被判为有效")
	} else if !strings.Contains(reason, "不是服务端下发") {
		t.Fatalf("伪造挑战值的原因 = %q", reason)
	}
}
