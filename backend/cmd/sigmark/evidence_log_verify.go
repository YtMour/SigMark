package main

// 收录证明与一致性证明的**验证**侧，以及离线子命令 `sigmark evidence-log-verify`。
//
// 为什么要单独写验证侧：证明只有能被别人独立验才算证明。把「我们算出来的路径」原样
// 交出去、让对方运行我们的代码，那只是换了个姿势相信我们。
//
// 这里的验证全部只依赖三样输入：包、证明、公钥。不联网、不读库、不读令牌。

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
)

const evidenceLogVerifyUsageText = `用法：
  sigmark evidence-log-verify <proof.json> --package <包.json> --key <base64 公钥> [--checkpoint <checkpoint.json>] [--json]

三查（全部离线，不联网、不读库、不需要令牌）：
  1. 重算叶：leaf == SHA-256(0x00 || nonce || canonical(package))
  2. 收录：用 auditPath 与 leafIndex 重算树根，必须等于 proof.root
  3. 树头：给了 --checkpoint 时校验 checkpoint 的 Ed25519 签名（treeSize + root）

退出码：0 全部通过；1 有一查未通过；2 用法或输入错误。
`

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

// evidenceLogProofFile 是端点返回的收录证明，离线命令按这一份字段读。
type evidenceLogProofFile struct {
	Schema    string   `json:"schema"`
	Seq       int64    `json:"seq"`
	LeafIndex int      `json:"leafIndex"`
	TreeSize  int      `json:"treeSize"`
	Root      string   `json:"root"`
	Leaf      string   `json:"leaf"`
	Nonce     string   `json:"nonce"`
	AuditPath []string `json:"auditPath"`
}

type evidenceLogCheckpointFile struct {
	TreeSize  int    `json:"treeSize"`
	Root      string `json:"root"`
	Signature struct {
		Algorithm string `json:"algorithm"`
		KeyID     string `json:"keyId"`
		Signature string `json:"signature"`
	} `json:"signature"`
}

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

// runEvidenceLogVerify 是 `sigmark evidence-log-verify` 的入口。
// 与 runEvidenceVerify 一致：只返回退出码，不在这里 os.Exit。
func runEvidenceLogVerify(args []string, stdout, stderr io.Writer) int {
	// 手写解析，不用 flag 包：flag 遇到第一个位置参数就停止，而
	// `evidence-log-verify <proof.json> --package P --key K` 这种写法里 flag 在位置参数之后，
	// 用 flag 会把 --package 当成多余参数并直接报用法错误。两种顺序都得能用。
	opts, parseErr := parseEvidenceLogVerifyArgs(args)
	if parseErr != nil {
		fmt.Fprintf(stderr, "evidence-log-verify: %v\n%s", parseErr, evidenceLogVerifyUsageText)
		return 2
	}
	if opts.path == "" || opts.packagePath == "" || opts.key == "" {
		fmt.Fprint(stderr, evidenceLogVerifyUsageText)
		return 2
	}
	checkpointPath := &opts.checkpoint
	asJSON := &opts.asJSON

	proofRaw, err := os.ReadFile(opts.path)
	if err != nil {
		fmt.Fprintf(stderr, "读不到证明文件：%v\n", err)
		return 2
	}
	var proof evidenceLogProofFile
	if err := json.Unmarshal(proofRaw, &proof); err != nil {
		fmt.Fprintf(stderr, "证明文件不是合法 JSON：%v\n", err)
		return 2
	}
	packageRaw, err := os.ReadFile(opts.packagePath)
	if err != nil {
		fmt.Fprintf(stderr, "读不到证据包：%v\n", err)
		return 2
	}
	publicRaw, err := base64.StdEncoding.DecodeString(opts.key)
	if err != nil || len(publicRaw) != ed25519.PublicKeySize {
		fmt.Fprintf(stderr, "--key 不是 32 字节 Ed25519 公钥的 base64\n")
		return 2
	}

	checks := make([]map[string]any, 0, 4)
	ok := true
	add := func(name, state, detail string) {
		checks = append(checks, map[string]any{"check": name, "state": state, "detail": detail})
		if state == "failed" {
			ok = false
		}
	}

	// 第一查：叶哈希必须能从「包 + nonce」独立重算出来。
	canonical, err := canonicalEvidenceJSON(packageRaw)
	if err != nil {
		add("leaf-recompute", "failed", "证据包无法 canonical 化："+err.Error())
	} else {
		nonce, nonceErr := base64.StdEncoding.DecodeString(proof.Nonce)
		leaf, leafErr := decodeHexField("leaf", proof.Leaf)
		switch {
		case nonceErr != nil:
			add("leaf-recompute", "failed", "nonce 不是合法 base64。")
		case leafErr != nil:
			add("leaf-recompute", "failed", leafErr.Error())
		case len(nonce) != evidenceLogNonceSize:
			add("leaf-recompute", "failed",
				fmt.Sprintf("nonce 是 %d 字节，本格式要求 %d 字节。", len(nonce), evidenceLogNonceSize))
		default:
			recomputed := evidenceLogLeafHash(nonce, canonical)
			if bytes.Equal(recomputed, leaf) {
				add("leaf-recompute", "ok", "叶哈希可独立重算且与证明一致。")
			} else {
				add("leaf-recompute", "failed",
					"叶哈希对不上：这份包不是这条日志记录对应的那一份（或 nonce 不属于它）。")
			}
		}
	}

	// 第二查：收录。用 auditPath 重算树根。
	if leaf, leafErr := decodeHexField("leaf", proof.Leaf); leafErr == nil {
		path := make([][]byte, 0, len(proof.AuditPath))
		broken := false
		for index, item := range proof.AuditPath {
			decoded, err := hex.DecodeString(item)
			if err != nil || len(decoded) != evidenceLogHashSize {
				add("inclusion", "failed", fmt.Sprintf("auditPath[%d] 不是 %d 字节的十六进制。", index, evidenceLogHashSize))
				broken = true
				break
			}
			path = append(path, decoded)
		}
		if !broken {
			root, err := verifyInclusionInLog(leaf, proof.LeafIndex, proof.TreeSize, path)
			declaredRoot, rootErr := decodeHexField("root", proof.Root)
			switch {
			case err != nil:
				add("inclusion", "failed", err.Error())
			case rootErr != nil:
				add("inclusion", "failed", rootErr.Error())
			case bytes.Equal(root, declaredRoot):
				add("inclusion", "ok",
					fmt.Sprintf("这条记录确实在 size=%d 的树里（位置 %d），重算树根与证明一致。", proof.TreeSize, proof.LeafIndex))
			default:
				add("inclusion", "failed", "重算树根与证明里的 root 不一致：路径或叶子被改过。")
			}
		}
	}

	// 第三查（可选）：树头签名。没给 checkpoint 就明说「这一查没做」，
	// 而不是让它悄悄通过——缺一项检查却显示全部 OK 是最坏的输出。
	if *checkpointPath == "" {
		add("checkpoint", "skipped", "没有提供 --checkpoint：树头签名这一查没有做（不代表失败，也不代表通过）。")
	} else {
		raw, err := os.ReadFile(*checkpointPath)
		if err != nil {
			add("checkpoint", "failed", "读不到 checkpoint 文件："+err.Error())
		} else {
			var checkpoint evidenceLogCheckpointFile
			if err := json.Unmarshal(raw, &checkpoint); err != nil {
				add("checkpoint", "failed", "checkpoint 不是合法 JSON："+err.Error())
			} else {
				root, rootErr := decodeHexField("root", checkpoint.Root)
				signature, sigErr := base64.StdEncoding.DecodeString(checkpoint.Signature.Signature)
				switch {
				case rootErr != nil:
					add("checkpoint", "failed", rootErr.Error())
				case sigErr != nil:
					add("checkpoint", "failed", "checkpoint 签名不是合法 base64。")
				case checkpoint.TreeSize != proof.TreeSize:
					add("checkpoint", "failed",
						fmt.Sprintf("checkpoint 的 treeSize=%d 与证明的 treeSize=%d 不同：拿错了树头。",
							checkpoint.TreeSize, proof.TreeSize))
				case !ed25519.Verify(ed25519.PublicKey(publicRaw), checkpointMessage(int64(checkpoint.TreeSize), root), signature):
					add("checkpoint", "failed", "树头签名不成立：checkpoint 被改过，或公钥不是签发这把。")
				default:
					add("checkpoint", "ok", "树头签名成立，且 treeSize 与证明一致。")
				}
			}
		}
	}

	if *asJSON {
		payload := map[string]any{"ok": ok, "seq": proof.Seq, "treeSize": proof.TreeSize, "checks": checks}
		encoder := json.NewEncoder(stdout)
		encoder.SetEscapeHTML(false)
		encoder.SetIndent("", "  ")
		_ = encoder.Encode(payload)
	} else {
		fmt.Fprintf(stdout, "证据日志收录校验：seq=%d treeSize=%d\n", proof.Seq, proof.TreeSize)
		for _, check := range checks {
			fmt.Fprintf(stdout, "  [%s] %s：%s\n", check["state"], check["check"], check["detail"])
		}
		if ok {
			fmt.Fprintln(stdout, "结论：全部通过（离线完成，未联网、未读库）。")
		} else {
			fmt.Fprintln(stdout, "结论：有检查未通过，详见上面。")
		}
	}
	if !ok {
		return 1
	}
	return 0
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

// evidenceLogVerifyOptions 是手写解析的结果。
type evidenceLogVerifyOptions struct {
	path        string
	packagePath string
	key         string
	checkpoint  string
	asJSON      bool
}

// parseEvidenceLogVerifyArgs 接受任意顺序的选项与一个位置参数。
func parseEvidenceLogVerifyArgs(args []string) (evidenceLogVerifyOptions, error) {
	var opts evidenceLogVerifyOptions
	needValue := func(index int, name string) (string, error) {
		if index+1 >= len(args) {
			return "", fmt.Errorf("%s 后面缺值", name)
		}
		return args[index+1], nil
	}
	for index := 0; index < len(args); index++ {
		arg := args[index]
		trimmed := strings.TrimPrefix(strings.TrimPrefix(arg, "-"), "-")
		name, inlineValue, hasInline := strings.Cut(trimmed, "=")
		if !strings.HasPrefix(arg, "-") {
			if opts.path != "" {
				return opts, fmt.Errorf("多余的参数 %q", arg)
			}
			opts.path = arg
			continue
		}
		switch name {
		case "json":
			opts.asJSON = true
		case "package", "key", "checkpoint":
			value := inlineValue
			if !hasInline {
				next, err := needValue(index, "--"+name)
				if err != nil {
					return opts, err
				}
				index++
				value = next
			}
			switch name {
			case "package":
				if opts.packagePath != "" {
					return opts, errors.New("--package 只能给一次")
				}
				opts.packagePath = value
			case "key":
				if opts.key != "" {
					return opts, errors.New("--key 只能给一次")
				}
				opts.key = value
			case "checkpoint":
				if opts.checkpoint != "" {
					return opts, errors.New("--checkpoint 只能给一次")
				}
				opts.checkpoint = value
			}
		default:
			return opts, fmt.Errorf("不认识的选项 %q", arg)
		}
	}
	return opts, nil
}
