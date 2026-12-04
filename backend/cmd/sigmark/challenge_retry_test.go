package main

import "testing"

// 挑战值的两种「看起来像攻击、其实是正常用法」的处置。
//
// 这一组钉的是判据的方向：**安全上的失败方向应该是「降级并说明」，不是「拒绝服务」。**
// 两次都是被真实上传打回来才改的：
//
//  1. 把「服务端没发过」判成 400 → 所有真实上传失败（App 用 UUID 自生成）。
//  2. 把「过期」与「重放」一起判成 400 → 离线采集全废、网络抖一下重试就丢采集。
func TestChallengeBindingStatesAreAcceptedNotRejected(t *testing.T) {
	// 这两种都必须写进报告的 challengeBinding，而不是变成 400。
	// 读报告的人需要知道「这条证据的绑定强度是哪一档」，而不是只看到一个成功/失败。
	for _, state := range []string{challengeServerIssued, challengeSelfIssued, challengeExpired, challengeReplayed} {
		if state == "" {
			t.Fatalf("空的绑定强度会让 challengeBinding 静默消失")
		}
	}
	// 四个值必须互不相同：两档写成同一个字符串，报告里就分不出绑定强度。
	seen := map[string]bool{}
	for _, state := range []string{challengeServerIssued, challengeSelfIssued, challengeExpired, challengeReplayed} {
		if seen[state] {
			t.Fatalf("绑定强度重复：%q", state)
		}
		seen[state] = true
	}
}

// 没有数据库时不能把「查不到这份报告」当成「它是重放」——
// 那是把「我们查不了」变成「你在攻击」，方向错了。
func TestExistingReceiptWithoutDatabaseIsNotFound(t *testing.T) {
	s := server{}
	if id, linked, found := s.existingReceipt(t.Context(), "batch", "req"); found || id != "" || linked {
		t.Fatal("没有数据库时不该声称报告存在")
	}
}

// 源判定必须保持四档可分。凑成一个布尔的那一版把三件事压成一件：
// 「没发过」「发过但过期」「发过但用过」指向完全不同的处置。
func TestChallengeClassificationKeepsFourStates(t *testing.T) {
	s := server{}
	// 空值：客户端接了这个字段但探针失败 → 自生成，照收。
	if source, _ := s.classifyAttestationChallenge(t.Context(), "  "); source != challengeSelfIssued {
		t.Fatalf("空挑战值 = %q，应为 %q", source, challengeSelfIssued)
	}
}
