package main

// 透明日志的树结构。这个文件只做一件事：**把一组叶哈希折叠成一棵 RFC 9162 的 Merkle 树，
// 并为任意一个叶、任意一次树增长产出可离线复核的路径。** 它不碰数据库、不碰 HTTP、不碰密钥，
// 所以它的每一条性质都能用纯函数测试钉住。
//
// 为什么按 RFC 9162（Certificate Transparency 的树）而不是自己发明一套：
//
//  1. 这套树有公开的验证算法（inclusion / consistency），第三方不需要我们的代码就能复核。
//     自创格式等于要求复核方也自己写一遍，那和「相信我们」没有区别。
//  2. 它的形状决定了**历史条目永远能补发证明**：只要叶子都留着，任何旧 tree_size 的
//     root 与路径都能重算。如果只存「seq → digest」，历史条目就只有「从今天起可证明」。
//  3. 奇节点在第 k 层被提升（左右子树按「最大的小于 n 的 2 的幂」切分），这条规则让
//     inclusion 与 consistency 两条路径在任意 n 上都自洽——见 docs/TRANSPARENCY-LOG.md。
//
// 两个前缀常量是**抗混淆**的，不是装饰：没有 0x00/0x01 域分隔，一棵高度为 1 的树
// （node = H(L||R)）和一片叶子（leaf = H(data)）在字节上无法区分，攻击者就能拿一段
// 内部节点当叶子提交，让同一串字节既是叶又是节点。CT 的规范把这叫 domain separation。

import (
	"crypto/sha256"
	"errors"
	"fmt"
)

const (
	// evidenceLogVersion 进 checkpoint 的被签字节与所有证明响应：格式一变就必须变，
	// 否则旧 prove 出来的东西会被新格式的解码器静默误读。
	evidenceLogVersion = "sigmark-evidence-log/1"

	evidenceLogHashAlgorithm = "SHA-256"

	evidenceLogHashSize = sha256.Size

	// evidenceLogNonceSize：32 字节随机盐。为什么正好 32：它要撑住「猜到包内容也验证不了
	// 它在不在树里」这件事，而 128 位以上的碰撞/猜测空间就不该靠边际参数省字节；
	// 同时它必须和 SHA-256 的输出同宽，才不会让叶子的字节布局出现可区分的长度差。
	evidenceLogNonceSize = 32

	// 叶子前缀 0x00、内部节点前缀 0x01。见文件头注释。
	evidenceLogLeafPrefix = 0x00
	evidenceLogNodePrefix = 0x01
)

// evidenceLogLeafFormat 是随每份证明发出去的原话。它必须让一个只有「包 + 证明文件 + 公钥」
// 的人能自己重算出叶哈希——和证据包里的 canonicalization 说明同一纪律：
// 说明文字是给人看的，实现是校验器内置的同一个函数。
const evidenceLogLeafFormat = "leaf = SHA-256(0x00 || nonce || canonical(package))。" +
	"nonce 是 32 字节随机数（证明文件里 base64）；" +
	"canonical(package) 就是证据包 signature.canonicalization 描述的那串字节" +
	"（删除顶层 signature 与 signatureHint，其余成员按成员名升序紧凑重编码）。"

// evidenceLogNodeFormat 说明内部节点怎么算。奇节点提升规则写在这里而不是只写在代码里，
// 因为复核方重算 root 时必须知道「最后剩下的那个子树是原样上去的，不是和空气配对」。
const evidenceLogNodeFormat = "node = SHA-256(0x01 || left || right)；" +
	"n 个叶的树按 k = 最大的小于 n 的 2 的幂切分：root = node(root(叶[0:k]), root(叶[k:n]))；" +
	"n=1 时 root 就是叶哈希本身（叶子已经在 0x00 前缀里被哈希过一次），n=0 时 root = SHA-256(\"\")。"

var (
	errEvidenceLogIndexOutOfRange = errors.New("evidence log: 叶下标超出树的范围")
	errEvidenceLogSizeOutOfRange  = errors.New("evidence log: 树大小超出范围")
)

// evidenceLogLeafHash 是加盐叶：leaf = SHA-256(0x00 || nonce || canonical)。
//
// 为什么加盐而不是直接 SHA-256(canonical)：取证包的结构是固定的（版本三件套、字段表、
// 分数、caveats 都在），公开裸叶哈希等于给出一台「确认预言机」——任何人拿到一份候选的包
// 内容就能算出叶哈希并问「这份包在不在你们的树里」，而取证包恰恰是最不该被这样确认的内容。
// 加盐后，只有持有 nonce 的人才能做这个计算，而 nonce 只在证明文件里发放（docs §二、§三）。
func evidenceLogLeafHash(nonce, canonical []byte) []byte {
	h := sha256.New()
	h.Write([]byte{evidenceLogLeafPrefix})
	h.Write(nonce)
	h.Write(canonical)
	return h.Sum(nil)
}

// evidenceLogNodeHash 是内部节点。务必走同一个函数：前缀错一个字节，整棵树的 root 就
// 会和所有 RFC 9162 实现都对不上，而这种错误在单测里表现为「随机」的不一致。
func evidenceLogNodeHash(left, right []byte) []byte {
	h := sha256.New()
	h.Write([]byte{evidenceLogNodePrefix})
	h.Write(left)
	h.Write(right)
	return h.Sum(nil)
}

// evidenceLogLargestPowerOfTwoUnder 返回最大的、严格小于 n 的 2 的幂。
//
// 这个 k 是 RFC 9162 切分点的定义，也是「奇节点提升」的全部来源：n=3 时 k=2，
// 于是 root = node(root(2 叶), 叶[2])——第三片叶子自己一级升上去，不与空气配对。
// 把 k 写成 `n/2` 或 `1<<floor(log2(n))` 的等价形式都可以，但**不能**写成
// 「最大的小于等于 n 的 2 的幂」：n=4 时那会得到 4，切出空子树。
func evidenceLogLargestPowerOfTwoUnder(n int) int {
	k := 1
	for k*2 < n {
		k *= 2
	}
	return k
}

// evidenceLogRoot 是 MTH(D[n]) 的递归定义，输入已经是叶哈希。
//
// 复杂度 O(n) 次哈希（每层只算一次），但每一次追加都会重算全树；这是刻意选的：
// local 档的规模是自家报告库（几十到几千行），重算一棵树的代价远小于「增量维护 root
// 却把某个中间状态写错」的风险。等真的需要十万级再谈增量，形状不用改。
func evidenceLogRoot(leaves [][]byte) []byte {
	n := len(leaves)
	switch n {
	case 0:
		// 空树的 root 是 SHA-256("")：它是**定义**，不是哨兵。checkpoint 的 tree_size=0
		// 之所以还能签，就是因为这里有一个确定的 root。
		sum := sha256.Sum256(nil)
		return sum[:]
	case 1:
		// 叶子已在 evidenceLogLeafHash 里做过 0x00 前缀哈希，这里不再哈希一次，
		// 否则叶哈希的域分隔会被套两层，第三方按说明重算就会对不上。
		return leaves[0]
	}
	k := evidenceLogLargestPowerOfTwoUnder(n)
	return evidenceLogNodeHash(evidenceLogRoot(leaves[:k]), evidenceLogRoot(leaves[k:]))
}

// evidenceLogInclusionPath 产出 RFC 9162 §2.1.3.2 的 PATH(index, D[n])：
// 从叶往上，每层给出「另一侧子树的 root」，顺序由叶到根。
func evidenceLogInclusionPath(leaves [][]byte, index int) ([][]byte, error) {
	if index < 0 || index >= len(leaves) {
		return nil, fmt.Errorf("%w: index=%d size=%d", errEvidenceLogIndexOutOfRange, index, len(leaves))
	}
	return evidenceLogPath(index, leaves), nil
}

func evidenceLogPath(index int, leaves [][]byte) [][]byte {
	n := len(leaves)
	if n == 1 {
		return nil
	}
	k := evidenceLogLargestPowerOfTwoUnder(n)
	if index < k {
		return append(evidenceLogPath(index, leaves[:k]), evidenceLogRoot(leaves[k:]))
	}
	return append(evidenceLogPath(index-k, leaves[k:]), evidenceLogRoot(leaves[:k]))
}

// evidenceLogConsistencyPath 产出 RFC 9162 §2.1.4.2 的 PROOF(first, D[second])：
// 证明「second 个叶的树是 first 个叶的树的扩展」所需的那些子树 root。
//
// first == second 时按规范是空路径（同一棵树不需要证明）；first == 0 也是空路径
// （空树是任何树的扩展）。这两种情况返回空切片而不是错误，是因为它们**不是**异常，
// 调用方（一致性端点）自己决定要不要拒绝 0。
func evidenceLogConsistencyPath(leaves [][]byte, first int) ([][]byte, error) {
	second := len(leaves)
	if first < 0 || first > second {
		return nil, fmt.Errorf("%w: first=%d second=%d", errEvidenceLogSizeOutOfRange, first, second)
	}
	if first == 0 || first == second {
		return nil, nil
	}
	return evidenceLogSubproof(first, leaves, true), nil
}

// evidenceLogSubproof 是 RFC 9162 的 SUBPROOF。
//
// complete 这个布尔值的意义只有一个：**当 m 正好等于当前子树大小时，要不要把这个子树的
// root 交出去**。递归进入左子树的第一次是 true（起始那次），进入右子树时一律 false——
// 因为右子树的边界必须被证明方交出来，验证方才拼得回第一棵树的 root。
// 把 complete 写成「永远 true」会让 proof 少一个元素，验证方拼出的 firstRoot 永远对不上；
// 写成「永远 false」会多一个元素，验证方会以为 proof 太长而失败。
func evidenceLogSubproof(m int, leaves [][]byte, complete bool) [][]byte {
	if m == len(leaves) {
		if complete {
			return nil
		}
		return [][]byte{evidenceLogRoot(leaves)}
	}
	k := evidenceLogLargestPowerOfTwoUnder(len(leaves))
	if m <= k {
		return append(evidenceLogSubproof(m, leaves[:k], complete), evidenceLogRoot(leaves[k:]))
	}
	return append(evidenceLogSubproof(m-k, leaves[k:], false), evidenceLogRoot(leaves[:k]))
}

// evidenceLogLeafIndex 返回某个 seq 在树里的 0 基叶下标。
//
// 为什么不用 seq-1：seq 由 IDENTITY 生成，一次失败事务或回滚会在序列上留下空洞，
// 而空洞不该让「第几片叶子」跟着漂移——否则今天算出的路径明天就指向错位置，
// 历史条目全部失效。所以叶下标按「有多少行的 seq 不大于它」数出来，与空洞无关。
func evidenceLogLeafIndex(seqs []int64, seq int64) (int, bool) {
	index := 0
	for _, candidate := range seqs {
		if candidate > seq {
			break
		}
		if candidate == seq {
			return index, true
		}
		index++
	}
	return 0, false
}
