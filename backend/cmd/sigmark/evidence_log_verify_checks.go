package main

// evidence-log-verify 的**校验规则**本体。
//
// 与 evidence_log_verify.go 的分工：那个文件负责「命令怎么跑」（解析、读文件、汇总、输出），
// 这个文件负责「一条检查凭什么红」。分开的理由只有一个——判定文本是这个 CLI 的对外契约，
// 谁想改一句提示，应该只需要读一个文件，而不是在一段 160 行的控制流里翻。
//
// 三条检查与两个树算法都在这里，且互相不调用：叶重算不看树、收录不看签名、树头不看包。
// 这种「互不依赖」不是巧合，是让任何一条的失败都能单独定位。

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
)

// checkEvidenceLogLeafRecompute 是第一查：叶哈希必须能从「包 + nonce」独立重算出来。
//
// 它是三条里唯一会 canonical 化证据包的，所以「包本身坏了」与「包不是这条记录的那一份」
// 在这里被分成两句不同的话——前者是输入问题，后者才是证明问题。
func checkEvidenceLogLeafRecompute(report *evidenceLogVerifyReport, packageRaw []byte, proof evidenceLogProofFile) {
	canonical, err := canonicalEvidenceJSON(packageRaw)
	if err != nil {
		report.add("leaf-recompute", "failed", "证据包无法 canonical 化："+err.Error())
		return
	}
	nonce, nonceErr := base64.StdEncoding.DecodeString(proof.Nonce)
	leaf, leafErr := decodeHexField("leaf", proof.Leaf)
	switch {
	case nonceErr != nil:
		report.add("leaf-recompute", "failed", "nonce 不是合法 base64。")
	case leafErr != nil:
		report.add("leaf-recompute", "failed", leafErr.Error())
	case len(nonce) != evidenceLogNonceSize:
		report.add("leaf-recompute", "failed",
			fmt.Sprintf("nonce 是 %d 字节，本格式要求 %d 字节。", len(nonce), evidenceLogNonceSize))
	default:
		recomputed := evidenceLogLeafHash(nonce, canonical)
		if bytes.Equal(recomputed, leaf) {
			report.add("leaf-recompute", "ok", "叶哈希可独立重算且与证明一致。")
		} else {
			report.add("leaf-recompute", "failed",
				"叶哈希对不上：这份包不是这条日志记录对应的那一份（或 nonce 不属于它）。")
		}
	}
}

// checkEvidenceLogInclusion 是第二查：用 auditPath 重算树根。
//
// leaf 自己解不出来时它什么都不追加——那句错误第一查已经说过了，同一个原因说两遍
// 只会让人以为有两处坏掉。
func checkEvidenceLogInclusion(report *evidenceLogVerifyReport, proof evidenceLogProofFile) {
	leaf, leafErr := decodeHexField("leaf", proof.Leaf)
	if leafErr != nil {
		return
	}
	path := make([][]byte, 0, len(proof.AuditPath))
	for index, item := range proof.AuditPath {
		decoded, err := hex.DecodeString(item)
		if err != nil || len(decoded) != evidenceLogHashSize {
			report.add("inclusion", "failed", fmt.Sprintf("auditPath[%d] 不是 %d 字节的十六进制。", index, evidenceLogHashSize))
			return
		}
		path = append(path, decoded)
	}
	root, err := verifyInclusionInLog(leaf, proof.LeafIndex, proof.TreeSize, path)
	declaredRoot, rootErr := decodeHexField("root", proof.Root)
	switch {
	case err != nil:
		report.add("inclusion", "failed", err.Error())
	case rootErr != nil:
		report.add("inclusion", "failed", rootErr.Error())
	case bytes.Equal(root, declaredRoot):
		report.add("inclusion", "ok",
			fmt.Sprintf("这条记录确实在 size=%d 的树里（位置 %d），重算树根与证明一致。", proof.TreeSize, proof.LeafIndex))
	default:
		report.add("inclusion", "failed", "重算树根与证明里的 root 不一致：路径或叶子被改过。")
	}
}

// checkEvidenceLogCheckpoint 是第三查（可选）：树头签名。
//
// 没给 checkpoint 就明说「这一查没做」，而不是让它悄悄通过——缺一项检查却显示全部 OK
// 是最坏的输出。这里的每一句失败文本都在回答同一个问题的不同版本：
// 「我拿到的这个树头，是不是签发方为这棵树发过的那个」。
func checkEvidenceLogCheckpoint(report *evidenceLogVerifyReport, proof evidenceLogProofFile, publicKey ed25519.PublicKey, checkpointPath string) {
	if checkpointPath == "" {
		report.add("checkpoint", "skipped", "没有提供 --checkpoint：树头签名这一查没有做（不代表失败，也不代表通过）。")
		return
	}
	raw, err := os.ReadFile(checkpointPath)
	if err != nil {
		report.add("checkpoint", "failed", "读不到 checkpoint 文件："+err.Error())
		return
	}
	var checkpoint evidenceLogCheckpointFile
	if err := json.Unmarshal(raw, &checkpoint); err != nil {
		report.add("checkpoint", "failed", "checkpoint 不是合法 JSON："+err.Error())
		return
	}
	root, rootErr := decodeHexField("root", checkpoint.Root)
	signature, sigErr := base64.StdEncoding.DecodeString(checkpoint.Signature.Signature)
	switch {
	case rootErr != nil:
		report.add("checkpoint", "failed", rootErr.Error())
	case sigErr != nil:
		report.add("checkpoint", "failed", "checkpoint 签名不是合法 base64。")
	case checkpoint.TreeSize != proof.TreeSize:
		report.add("checkpoint", "failed",
			fmt.Sprintf("checkpoint 的 treeSize=%d 与证明的 treeSize=%d 不同：拿错了树头。",
				checkpoint.TreeSize, proof.TreeSize))
	case !ed25519.Verify(publicKey, checkpointMessage(int64(checkpoint.TreeSize), root), signature):
		report.add("checkpoint", "failed", "树头签名不成立：checkpoint 被改过，或公钥不是签发这把。")
	default:
		report.add("checkpoint", "ok", "树头签名成立，且 treeSize 与证明一致。")
	}
}

// verifyInclusionInLog 用 RFC 9162 §2.1.3.2 的规则从叶子重算树根。
//
// path 里每一项是「另一侧子树的根」，顺序由叶到根。规则的关键在于：
// 当下标是奇数、或者当前下标已经是该层最后一个节点时，路径元素在**左**边；
// 否则在右边。把这条规则写错会让所有 size 不是 2 的幂的树全部验不过，
// 而 size 是 2 的幂的那些反而看起来正常——这也是它容易被漏测的原因。
func verifyInclusionInLog(leaf []byte, index, size int, path [][]byte) ([]byte, error) {
	if index < 0 || size <= 0 || index >= size {
		return nil, fmt.Errorf("leafIndex=%d 超出 treeSize=%d 的范围", index, size)
	}
	current := append([]byte(nil), leaf...)
	fn := index
	sn := size - 1
	for _, sibling := range path {
		if fn%2 == 1 || fn == sn {
			current = evidenceLogNodeHash(sibling, current)
			for fn%2 == 0 && fn != 0 {
				fn >>= 1
				sn >>= 1
			}
		} else {
			current = evidenceLogNodeHash(current, sibling)
		}
		fn >>= 1
		sn >>= 1
	}
	if sn != 0 {
		return nil, errors.New("证明路径长度与 treeSize 不匹配：路径太短")
	}
	return current, nil
}

// verifyConsistencyProof 判断「size=second 的树是 size=first 的树的扩展」。
//
// 这一步与收录证明是两件事：收录证明说「这份包在树里」，一致性证明说
// 「今天的树包含昨天那棵树，没有回滚、没有替换」。少了后者，一个可以随时重建整棵树的
// 日志在数学上是可以事后把某条记录悄悄抹掉的。
func verifyConsistencyProof(first, second int, firstRoot, secondRoot []byte, proof [][]byte) bool {
	if first < 0 || second < first {
		return false
	}
	if first == 0 {
		// 空树是任何树的扩展；此时证明必须为空，否则说明调用方把两个参数搞反了。
		return len(proof) == 0
	}
	if first == second {
		return len(proof) == 0 && bytes.Equal(firstRoot, secondRoot)
	}
	for _, item := range proof {
		if len(item) != evidenceLogHashSize {
			return false
		}
	}
	// first 是 2 的幂时，证明的第一项按 RFC 9162 就是它自己的根。
	items := proof
	if isPowerOfTwo(first) {
		items = append([][]byte{firstRoot}, proof...)
	}
	if len(items) == 0 {
		return false
	}
	fn := first - 1
	sn := second - 1
	for fn%2 == 1 {
		fn >>= 1
		sn >>= 1
	}
	fr := append([]byte(nil), items[0]...)
	sr := append([]byte(nil), items[0]...)
	for _, item := range items[1:] {
		if sn == 0 {
			return false
		}
		if fn%2 == 1 || fn == sn {
			fr = evidenceLogNodeHash(item, fr)
			sr = evidenceLogNodeHash(item, sr)
			for fn != 0 && fn%2 == 0 {
				fn >>= 1
				sn >>= 1
			}
		} else {
			sr = evidenceLogNodeHash(sr, item)
		}
		fn >>= 1
		sn >>= 1
	}
	return sn == 0 && bytes.Equal(fr, firstRoot) && bytes.Equal(sr, secondRoot)
}

func isPowerOfTwo(value int) bool { return value > 0 && value&(value-1) == 0 }

func decodeHexField(name, value string) ([]byte, error) {
	if value == "" {
		return nil, fmt.Errorf("%s 是空的", name)
	}
	raw, err := hex.DecodeString(value)
	if err != nil {
		return nil, fmt.Errorf("%s 不是十六进制：%w", name, err)
	}
	return raw, nil
}

// evidenceLogSizesForTest 是测试用的小工具：把 int 切片渲染成可读字符串，
// 让失败信息能直接看出「哪两个 size 对不上」。
func evidenceLogSizesForTest(values []int) string {
	out := ""
	for index, value := range values {
		if index > 0 {
			out += ","
		}
		out += strconv.Itoa(value)
	}
	return out
}

// silenceUnused 保住 sha256 的引用：本文件通过 evidenceLogNodeHash 间接使用它，
// 但某些构建标签下的裁剪会让导入看起来多余。
var _ = sha256.Size
