package main

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"testing"

	"github.com/go-chi/chi/v5"
)

// 透明日志的证据链测试。
//
// 这一组的分工：树本身的形状（root/路径）与验证算法必须互相独立地证明对方——
// 生成路径的代码和验证路径的代码是两段逻辑，只有它们对同一批输入给出同一个根，
// 才能说明「路径是对的」。只用同一段代码自证，等于什么也没证明。

func randomLeaf(t *testing.T) []byte {
	t.Helper()
	nonce := make([]byte, evidenceLogNonceSize)
	if _, err := rand.Read(nonce); err != nil {
		t.Fatalf("rand: %v", err)
	}
	return evidenceLogLeafHash(nonce, []byte("package"))
}

func logLeaves(t *testing.T, count int) [][]byte {
	t.Helper()
	out := make([][]byte, 0, count)
	for index := 0; index < count; index++ {
		nonce := make([]byte, evidenceLogNonceSize)
		nonce[0] = byte(index + 1)
		out = append(out, evidenceLogLeafHash(nonce, []byte("package-"+string(rune('a'+index)))))
	}
	return out
}

func TestEvidenceLogLeafHashIsDomainSeparated(t *testing.T) {
	nonce := bytes.Repeat([]byte{7}, evidenceLogNonceSize)
	canonical := []byte(`{"a":1}`)
	leaf := evidenceLogLeafHash(nonce, canonical)

	// 叶与「内部节点」必须落在不同的域里：没有 0x00/0x01 前缀，
	// 一棵高度为 1 的树和一片叶在字节上无法区分，攻击者就能拿内部节点当叶子提交。
	node := evidenceLogNodeHash(nonce, canonical)
	if bytes.Equal(leaf, node) {
		t.Fatal("叶哈希与节点哈希撞上了：域分隔没起作用")
	}

	// 盐必须真的参与计算：同一份包、不同 nonce，叶哈希必须不同。
	other := evidenceLogLeafHash(bytes.Repeat([]byte{8}, evidenceLogNonceSize), canonical)
	if bytes.Equal(leaf, other) {
		t.Fatal("换 nonce 却算出同一个叶哈希：加盐无效")
	}
}

func TestEvidenceLogRootShapes(t *testing.T) {
	if len(evidenceLogRoot(nil)) != evidenceLogHashSize {
		t.Fatal("空树的 root 应是 SHA-256(\"\")，长度 32 字节")
	}
	one := logLeaves(t, 1)
	if !bytes.Equal(evidenceLogRoot(one), one[0]) {
		t.Fatal("只有一个叶时 root 就是叶本身（叶子已经带 0x00 前缀哈希过）")
	}
	two := logLeaves(t, 2)
	if !bytes.Equal(evidenceLogRoot(two), evidenceLogNodeHash(two[0], two[1])) {
		t.Fatal("两个叶时 root = node(leaf0,leaf1)")
	}
	// 奇节点提升：3 个叶时 root = node(root(前2), leaf2)，第三片自己升一级，不与空气配对。
	three := logLeaves(t, 3)
	expected := evidenceLogNodeHash(evidenceLogRoot(three[:2]), three[2])
	if !bytes.Equal(evidenceLogRoot(three), expected) {
		t.Fatal("奇节点提升规则不对：3 个叶的 root 形状不对")
	}
}

func TestEvidenceLogInclusionRoundTrip(t *testing.T) {
	for size := 1; size <= 9; size++ {
		leaves := logLeaves(t, size)
		root := evidenceLogRoot(leaves)
		for index := 0; index < size; index++ {
			path, err := evidenceLogInclusionPath(leaves, index)
			if err != nil {
				t.Fatalf("size=%d index=%d 生成路径失败：%v", size, index, err)
			}
			recomputed, err := verifyInclusionInLog(leaves[index], index, size, path)
			if err != nil {
				t.Fatalf("size=%d index=%d 验证报错：%v", size, index, err)
			}
			if !bytes.Equal(recomputed, root) {
				t.Fatalf("size=%d index=%d 重算树根与真实根不一致", size, index)
			}
		}
	}
}

func TestEvidenceLogInclusionRejectsTampering(t *testing.T) {
	leaves := logLeaves(t, 7)
	path, err := evidenceLogInclusionPath(leaves, 3)
	if err != nil {
		t.Fatalf("生成路径失败：%v", err)
	}
	root := evidenceLogRoot(leaves)

	// 改一个字节的叶子：重算出的根必须变。
	tamperedLeaf := append([]byte(nil), leaves[3]...)
	tamperedLeaf[0] ^= 0x01
	if got, err := verifyInclusionInLog(tamperedLeaf, 3, 7, path); err == nil && bytes.Equal(got, root) {
		t.Fatal("篡改叶子后仍然验出真实根：收录证明形同虚设")
	}

	// 路径少一项：必须报错而不是悄悄给出一个「也算出来的根」。
	if _, err := verifyInclusionInLog(leaves[3], 3, 7, path[:len(path)-1]); err == nil {
		t.Fatal("路径太短应当报错")
	}

	// 越界下标：必须报错。
	if _, err := verifyInclusionInLog(leaves[3], 9, 7, path); err == nil {
		t.Fatal("下标越界应当报错")
	}
}

func TestEvidenceLogConsistencyHonestProofsVerify(t *testing.T) {
	leaves := logLeaves(t, 9)
	var failures []string
	for second := 1; second <= len(leaves); second++ {
		secondRoot := evidenceLogRoot(leaves[:second])
		for first := 0; first <= second; first++ {
			proof, err := evidenceLogConsistencyPath(leaves[:second], first)
			if err != nil {
				t.Fatalf("first=%d second=%d 生成一致性证明失败：%v", first, second, err)
			}
			if !verifyConsistencyProof(first, second, evidenceLogRoot(leaves[:first]), secondRoot, proof) {
				failures = append(failures, "first="+itoaText(first)+" second="+itoaText(second))
			}
		}
	}
	if len(failures) > 0 {
		t.Fatalf("诚实证明应全部通过，这些没过：%v", failures)
	}
}

func TestEvidenceLogConsistencyRejectsRollback(t *testing.T) {
	leaves := logLeaves(t, 8)
	secondRoot := evidenceLogRoot(leaves)
	proof, err := evidenceLogConsistencyPath(leaves, 5)
	if err != nil {
		t.Fatalf("生成证明失败：%v", err)
	}
	firstRoot := evidenceLogRoot(leaves[:5])
	if !verifyConsistencyProof(5, 8, firstRoot, secondRoot, proof) {
		t.Fatal("诚实证明应当通过")
	}
	// 把「旧根」换成别的：这模拟日志被回滚/替换，必须验不过。
	bogus := append([]byte(nil), firstRoot...)
	bogus[0] ^= 0xff
	if verifyConsistencyProof(5, 8, bogus, secondRoot, proof) {
		t.Fatal("旧根被替换后仍然通过：一致性证明没在起作用")
	}
	// 参数颠倒也必须失败，而不是恰好通过。
	if verifyConsistencyProof(8, 5, secondRoot, firstRoot, proof) {
		t.Fatal("first>second 不该通过")
	}
}

func TestEvidenceLogCheckpointMessageBindsBothFields(t *testing.T) {
	root := logLeaves(t, 1)[0]
	first := checkpointMessage(3, root)
	second := checkpointMessage(4, root)
	if bytes.Equal(first, second) {
		t.Fatal("tree_size 必须进被签字节，否则可以换掉大小而保留根")
	}
	otherRoot := logLeaves(t, 2)[1]
	if bytes.Equal(checkpointMessage(3, root), checkpointMessage(3, otherRoot)) {
		t.Fatal("root 必须进被签字节")
	}
}

func TestEvidenceLogRoutesKeepStaticPathsFirst(t *testing.T) {
	router := chi.NewRouter()
	server{}.mountEvidenceLogRoutes(router)
	pattern := map[string]bool{}
	for _, route := range router.Routes() {
		pattern[route.Pattern] = true
	}
	for _, expected := range []string{
		"/evidence-log",
		"/evidence-log/checkpoint",
		"/evidence-log/proof",
		"/evidence-log/{seq}/proof",
	} {
		if !pattern[expected] {
			t.Fatalf("缺路由 %s（有 %v）", expected, pattern)
		}
	}
	// 顺序断言：/evidence-log/checkpoint 必须注册在 /evidence-log/{seq}/proof 之前，
	// 否则 chi 会先拿 {seq} 去匹配 "checkpoint"，解析成数字失败后返回 400。
	order := []string{}
	for _, route := range router.Routes() {
		order = append(order, route.Pattern)
	}
	indexOf := func(target string) int {
		for index, pattern := range order {
			if pattern == target {
				return index
			}
		}
		return -1
	}
	if indexOf("/evidence-log/checkpoint") > indexOf("/evidence-log/{seq}/proof") {
		t.Fatalf("静态路由必须排在 {seq} 之前：%v", order)
	}
}

func TestEvidenceLogLeafIndexIgnoresGaps(t *testing.T) {
	// seq 有空洞（3 被回滚掉了）：叶下标按「有多少行的 seq 不大于它」数出来，
	// 不该因为空洞错位。
	seqs := []int64{1, 2, 4, 5}
	if index, ok := evidenceLogLeafIndex(seqs, 4); !ok || index != 2 {
		t.Fatalf("seq=4 应是第 2 片叶子，得到 index=%d ok=%v", index, ok)
	}
	if _, ok := evidenceLogLeafIndex(seqs, 3); ok {
		t.Fatal("空洞里的 seq 不该找到叶子")
	}
}

func itoaText(value int) string {
	if value == 0 {
		return "0"
	}
	digits := []byte{}
	for value > 0 {
		digits = append([]byte{byte('0' + value%10)}, digits...)
		value /= 10
	}
	return string(digits)
}

var _ = hex.EncodeToString
