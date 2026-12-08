package main

// 收录证明与一致性证明的**验证**侧，以及离线子命令 `sigmark evidence-log-verify`。
//
// 为什么要单独写验证侧：证明只有能被别人独立验才算证明。把「我们算出来的路径」原样
// 交出去、让对方运行我们的代码，那只是换了个姿势相信我们。
//
// 这里的验证全部只依赖三样输入：包、证明、公钥。不联网、不读库、不读令牌。
//
// # 为什么拆成两个文件
//
// 这个文件原本 402 行，其中 `runEvidenceLogVerify` 一个函数 160 行：参数解析、读文件、
// 三条检查、两种输出全挤在同一层。它的阅读成本不在长度，而在**找一条检查的判定文本时
// 必须穿过另外两条**，而且在里面改任何一行都看不出会影响哪一段输出。
//
// 所以按「读者要回答的问题」切两半：
//
//	evidence_log_verify.go         入口与输出：解析 → 读输入 → 逐条校验 → 汇总 → 输出
//	evidence_log_verify_checks.go  校验规则本体：树算法与三条检查各自怎么判、判红说什么
//
// 阶段之间只通过返回值交接，不共享可变状态：任何一个阶段的退出码都会原样上抛，
// 「读输入失败」不可能被后面的检查吞掉。**契约一个字没动**——退出码（0/1/2）与
// stdout/stderr 的逐字节文本都是脚本在解析的东西，不是内部实现细节。

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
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

// evidenceLogVerifyContinue 是阶段函数的「继续往下走」哨兵：任何 >= 0 的返回值都是
// 真正的退出码，原样上抛。用 -1 而不是 0 当哨兵，是因为 0 本身是一个合法退出码。
const evidenceLogVerifyContinue = -1

// evidenceLogVerifyOptions 是手写解析的结果。
type evidenceLogVerifyOptions struct {
	path        string
	packagePath string
	key         string
	checkpoint  string
	asJSON      bool
}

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

// evidenceLogVerifyInputs 是「读输入」阶段的全部产物。三样东西（证明、包、公钥）到齐之后，
// 后面的检查只碰内存里的字节，不再碰文件系统——这样「检查阶段会不会因为 IO 顺序变了而改输出」
// 这个问题根本不存在。
type evidenceLogVerifyInputs struct {
	proof      evidenceLogProofFile
	packageRaw []byte
	publicKey  ed25519.PublicKey
}

// evidenceLogVerifyReport 是「汇总」阶段的载体：逐条明细 + 一个总判定。
//
// 总判定由 add 顺手维护，而不是让调用方事后遍历明细再算一遍：两处各算一次，
// 迟早会出现「明细里有 failed、结论却说全部通过」这种最坏的输出。
type evidenceLogVerifyReport struct {
	checks []map[string]any
	ok     bool
}

func (report *evidenceLogVerifyReport) add(name, state, detail string) {
	report.checks = append(report.checks, map[string]any{"check": name, "state": state, "detail": detail})
	if state == "failed" {
		report.ok = false
	}
}

// runEvidenceLogVerify 是 `sigmark evidence-log-verify` 的入口。
// 与 runEvidenceVerify 一致：只返回退出码，不在这里 os.Exit。
//
// 本函数只做「串起来」这一件事：五个阶段各自是独立的函数，任一阶段给出退出码就立刻返回。
func runEvidenceLogVerify(args []string, stdout, stderr io.Writer) int {
	opts, exitCode := parseEvidenceLogVerifyStage(args, stderr)
	if exitCode != evidenceLogVerifyContinue {
		return exitCode
	}
	inputs, exitCode := readEvidenceLogVerifyInputs(opts, stderr)
	if exitCode != evidenceLogVerifyContinue {
		return exitCode
	}
	report := collectEvidenceLogVerifyChecks(opts, inputs)
	return writeEvidenceLogVerifyReport(stdout, opts.asJSON, inputs.proof, report)
}

// parseEvidenceLogVerifyStage 是「参数解析」阶段，包含它的两条失败出口。
func parseEvidenceLogVerifyStage(args []string, stderr io.Writer) (evidenceLogVerifyOptions, int) {
	// 手写解析，不用 flag 包：flag 遇到第一个位置参数就停止，而
	// `evidence-log-verify <proof.json> --package P --key K` 这种写法里 flag 在位置参数之后，
	// 用 flag 会把 --package 当成多余参数并直接报用法错误。两种顺序都得能用。
	opts, parseErr := parseEvidenceLogVerifyArgs(args)
	if parseErr != nil {
		fmt.Fprintf(stderr, "evidence-log-verify: %v\n%s", parseErr, evidenceLogVerifyUsageText)
		return opts, 2
	}
	if opts.path == "" || opts.packagePath == "" || opts.key == "" {
		fmt.Fprint(stderr, evidenceLogVerifyUsageText)
		return opts, 2
	}
	return opts, evidenceLogVerifyContinue
}

// readEvidenceLogVerifyInputs 是「读输入」阶段。
//
// 四步的顺序是契约的一部分：证明文件读不出来时不该先说包读不出来，两者都坏时
// 用户必须先看到证明那一句。所以这里保持原顺序，不做并发读——快不了多少，却会让
// 「到底哪一句先打印」变成调度器的运气。
func readEvidenceLogVerifyInputs(opts evidenceLogVerifyOptions, stderr io.Writer) (evidenceLogVerifyInputs, int) {
	var inputs evidenceLogVerifyInputs

	proofRaw, err := os.ReadFile(opts.path)
	if err != nil {
		fmt.Fprintf(stderr, "读不到证明文件：%v\n", err)
		return inputs, 2
	}
	if err := json.Unmarshal(proofRaw, &inputs.proof); err != nil {
		fmt.Fprintf(stderr, "证明文件不是合法 JSON：%v\n", err)
		return inputs, 2
	}
	packageRaw, err := os.ReadFile(opts.packagePath)
	if err != nil {
		fmt.Fprintf(stderr, "读不到证据包：%v\n", err)
		return inputs, 2
	}
	inputs.packageRaw = packageRaw
	publicRaw, err := base64.StdEncoding.DecodeString(opts.key)
	if err != nil || len(publicRaw) != ed25519.PublicKeySize {
		fmt.Fprintf(stderr, "--key 不是 32 字节 Ed25519 公钥的 base64\n")
		return inputs, 2
	}
	inputs.publicKey = publicRaw
	return inputs, evidenceLogVerifyContinue
}

// collectEvidenceLogVerifyChecks 是「逐条校验」阶段：三条检查各判各的，谁红都不影响别人继续跑，
// 明细统一进 report。
//
// 三行的顺序不能改：文本输出就是按 checks 的顺序逐行打印的，换序等于换了 CLI 输出。
func collectEvidenceLogVerifyChecks(opts evidenceLogVerifyOptions, inputs evidenceLogVerifyInputs) evidenceLogVerifyReport {
	report := evidenceLogVerifyReport{checks: make([]map[string]any, 0, 4), ok: true}
	checkEvidenceLogLeafRecompute(&report, inputs.packageRaw, inputs.proof)
	checkEvidenceLogInclusion(&report, inputs.proof)
	checkEvidenceLogCheckpoint(&report, inputs.proof, inputs.publicKey, opts.checkpoint)
	return report
}

// writeEvidenceLogVerifyReport 是「输出」阶段，也是唯一决定退出码 0 / 1 的地方（2 在各阶段内部）。
// 两种格式共用同一份 report：JSON 与文本从同一处取数，就不会出现「文本说通过、JSON 说不过」。
func writeEvidenceLogVerifyReport(stdout io.Writer, asJSON bool, proof evidenceLogProofFile, report evidenceLogVerifyReport) int {
	if asJSON {
		payload := map[string]any{"ok": report.ok, "seq": proof.Seq, "treeSize": proof.TreeSize, "checks": report.checks}
		encoder := json.NewEncoder(stdout)
		encoder.SetEscapeHTML(false)
		encoder.SetIndent("", "  ")
		_ = encoder.Encode(payload)
	} else {
		fmt.Fprintf(stdout, "证据日志收录校验：seq=%d treeSize=%d\n", proof.Seq, proof.TreeSize)
		for _, check := range report.checks {
			fmt.Fprintf(stdout, "  [%s] %s：%s\n", check["state"], check["check"], check["detail"])
		}
		if report.ok {
			fmt.Fprintln(stdout, "结论：全部通过（离线完成，未联网、未读库）。")
		} else {
			fmt.Fprintln(stdout, "结论：有检查未通过，详见上面。")
		}
	}
	if !report.ok {
		return 1
	}
	return 0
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
