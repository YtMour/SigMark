package main

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
)

// 离线校验是这份签名存在的理由：第三方拿到「一份包 + 一把公钥」，不连我们的服务、
// 不看我们的代码，就能自己得出「这包是我们出的、且没被改过」。
//
// 校验必须依次过三关，缺一关结论就不成立：
//
//	① signedDigest：按包里 canonicalization 的规则重算被签字节的 sha256；
//	② signature   ：用收到的公钥验 Ed25519 签名（对 signedDigest 的 32 字节，不是对十六进制文本）；
//	③ inputDigest ：用包里 fields 重算原始输入的指纹，确认「原始输入」没被换过。
//
// ①和②证明「整份包没被改、且是我们签的」；③证明「sign 的那份包里的参数，
// 与它自己声称的 inputDigest 自洽」。只有①过、③不过，是服务端自己写包写错了；
// 只有②不过、①过，是公钥不对或签名被换——三种失败指向三种不同的责任方，
// 所以退出码与原因码必须分开。
//
// 本文件只放**命令行的契约与入口**（退出码/原因码/用法/参数/公钥/人读输出）。
// 三关的判定顺序与失败语义在 evidence_verify_stages.go；两者拆开的理由写在那个文件头上。

const (
	evidenceVerifyExitOK       = 0
	evidenceVerifyExitFail     = 1
	evidenceVerifyExitUsage    = 2
	evidenceVerifyExitUnsigned = 3

	// evidenceVerifyInputLimit：单份包 32 MiB 足够容纳上万条 fields；超出说明拿错文件了。
	evidenceVerifyInputLimit = 32 << 20
)

// 原因码。它们进 --json 输出，所以是稳定契约，不能随手改字面量。
const (
	evidenceVerifyReasonUnsigned           = "unsigned"
	evidenceVerifyReasonSignatureMalformed = "signature_malformed"
	evidenceVerifyReasonSignedDigest       = "signed_digest_mismatch"
	evidenceVerifyReasonSignatureInvalid   = "signature_invalid"
	evidenceVerifyReasonInputAlgorithm     = "input_digest_algorithm_unsupported"
	evidenceVerifyReasonInputDigest        = "input_digest_mismatch"
)

const evidenceVerifyUsageText = `用法：sigmark evidence-verify <包.json> --key <base64 公钥> [--json]

  离线校验一份可复核证据包，不联网、不需要管理令牌。
  ① 重算 signedDigest；② 验 Ed25519 签名；③ 用 fields 重算 inputDigest。三关都过才 PASS。

  --key <base64>   签发方发布的 Ed25519 公钥（GET /api/admin/evidence-key 的 publicKey）
  --json           输出结构化 JSON（含 checks 与原因码），便于脚本消费
  --help, -h       显示本说明

退出码：
  0  三关全过
  1  校验失败（内容被改 / 签名不对 / inputDigest 对不上）
  2  用法或输入错误（参数、公钥格式、文件读不了、不是证据包 JSON）
  3  包未签名（服务端没配置签名密钥：这是配置问题，不是证据问题）
`

// evidenceVerifyCheck 是一关的结果。Name 取 signedDigest / signature / inputDigest，
// 与顶层原因码分开：一个包可能三关都不过，但原因码只报**第一处**失败，
// 因为后面的失败常常是前面的后果（例如内容被改必然连带验签失败）。
type evidenceVerifyCheck struct {
	Name   string `json:"name"`
	Pass   bool   `json:"pass"`
	Detail string `json:"detail"`
}

// evidenceVerifyReport 是 --json 的完整输出，也是人读模式的底稿。
type evidenceVerifyReport struct {
	File           string                `json:"file"`
	OK             bool                  `json:"ok"`
	ExitCode       int                   `json:"exitCode"`
	Reason         string                `json:"reason,omitempty"`
	Detail         string                `json:"detail,omitempty"`
	PackageVersion string                `json:"packageVersion,omitempty"`
	ReportID       string                `json:"reportId,omitempty"`
	KeyID          string                `json:"keyId,omitempty"`
	SignedDigest   string                `json:"signedDigest,omitempty"`
	InputDigest    string                `json:"inputDigest,omitempty"`
	Checks         []evidenceVerifyCheck `json:"checks"`
}

type evidenceVerifyOptions struct {
	path   string
	key    string
	asJSON bool
}

// parseEvidenceVerifyArgs 手写解析，不用 flag 包：flag 遇到第一个位置参数就停止，
// 而 `evidence-verify <包.json> --key K` 这种写法里 --key 在位置参数之后，
// 用 flag 会把 --key 当成多余参数。两种顺序都要能用。
func parseEvidenceVerifyArgs(args []string) (evidenceVerifyOptions, error) {
	var opts evidenceVerifyOptions
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--":
			for _, item := range args[i+1:] {
				if opts.path != "" {
					return opts, fmt.Errorf("多余的参数 %q", item)
				}
				opts.path = item
			}
			return finishEvidenceVerifyOptions(opts)
		case arg == "--json" || arg == "-json":
			opts.asJSON = true
		case arg == "--key" || arg == "-key":
			if i+1 >= len(args) {
				return opts, errors.New("--key 后面缺值")
			}
			i++
			if opts.key != "" {
				return opts, errors.New("--key 只能给一次")
			}
			opts.key = args[i]
		case strings.HasPrefix(arg, "--key=") || strings.HasPrefix(arg, "-key="):
			if opts.key != "" {
				return opts, errors.New("--key 只能给一次")
			}
			opts.key = arg[strings.IndexByte(arg, '=')+1:]
		case arg == "-h" || arg == "--help" || arg == "-help":
			return opts, flag.ErrHelp
		case strings.HasPrefix(arg, "-") && arg != "-":
			return opts, fmt.Errorf("未知参数 %q", arg)
		default:
			if opts.path != "" {
				return opts, fmt.Errorf("多余的参数 %q", arg)
			}
			opts.path = arg
		}
	}
	return finishEvidenceVerifyOptions(opts)
}

func finishEvidenceVerifyOptions(opts evidenceVerifyOptions) (evidenceVerifyOptions, error) {
	if opts.path == "" {
		return opts, errors.New("缺少包文件路径")
	}
	if opts.key == "" {
		return opts, errors.New("缺少 --key <base64 公钥>")
	}
	return opts, nil
}

// decodeEvidencePublicKey 只接受 32 字节 Ed25519 公钥的 base64。
// 长度不对立刻报错：把 64 字节私钥或 32 字节 seed 当公钥传给校验器，
// 会得到「签名不对」这个极具误导性的结论。
func decodeEvidencePublicKey(text string) (ed25519.PublicKey, error) {
	key, err := base64.StdEncoding.DecodeString(strings.TrimSpace(text))
	if err != nil {
		return nil, fmt.Errorf("不是合法的 base64：%w", err)
	}
	if len(key) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("解码后是 %d 字节，Ed25519 公钥必须是 %d 字节（别把 seed 或私钥当公钥）",
			len(key), ed25519.PublicKeySize)
	}
	return ed25519.PublicKey(key), nil
}

// renderEvidenceVerifyHuman 是给人看的三关报告。每一关都写「过了什么/不过什么」，
// 因为「FAIL」这个字本身就够让人去猜是包坏了还是命令错了。
func renderEvidenceVerifyHuman(out io.Writer, report evidenceVerifyReport) {
	if report.Reason == evidenceVerifyReasonUnsigned {
		fmt.Fprintf(out, "UNSIGNED  %s\n", report.File)
		fmt.Fprintf(out, "  未签名  %s\n", report.Detail)
		fmt.Fprintln(out, "  退出码 3：包未签名是服务端配置问题（没配 SIGMARK_EVIDENCE_KEY），不是证据问题。")
		return
	}
	status := "PASS"
	if !report.OK {
		status = "FAIL"
	}
	fmt.Fprintf(out, "%s  %s\n", status, report.File)
	if report.PackageVersion != "" || report.ReportID != "" {
		fmt.Fprintf(out, "  包版本 %s，报告 %s\n", report.PackageVersion, report.ReportID)
	}
	for _, check := range report.Checks {
		mark := "OK"
		if !check.Pass {
			mark = "FAIL"
		}
		fmt.Fprintf(out, "  %-12s %-4s %s\n", check.Name, mark, check.Detail)
	}
	if !report.OK {
		fmt.Fprintf(out, "  原因 %s：%s\n", report.Reason, report.Detail)
	}
}

// runEvidenceVerify 是 `sigmark evidence-verify` 的入口。main.go 负责分派，
// 它只返回退出码，不调用 os.Exit —— 和 runROMCheck / runDeployCheck 一致。
func runEvidenceVerify(args []string, stdout, stderr io.Writer) int {
	opts, err := parseEvidenceVerifyArgs(args)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fmt.Fprint(stdout, evidenceVerifyUsageText)
			return evidenceVerifyExitOK
		}
		fmt.Fprintf(stderr, "evidence-verify: %v\n%s", err, evidenceVerifyUsageText)
		return evidenceVerifyExitUsage
	}
	public, err := decodeEvidencePublicKey(opts.key)
	if err != nil {
		fmt.Fprintf(stderr, "evidence-verify: --key %v\n", err)
		return evidenceVerifyExitUsage
	}
	raw, err := os.ReadFile(opts.path)
	if err != nil {
		fmt.Fprintf(stderr, "evidence-verify: 读不到 %s：%v\n", opts.path, err)
		return evidenceVerifyExitUsage
	}
	if len(raw) > evidenceVerifyInputLimit {
		fmt.Fprintf(stderr, "evidence-verify: %s 有 %d 字节，超过上限 %d\n", opts.path, len(raw), evidenceVerifyInputLimit)
		return evidenceVerifyExitUsage
	}
	report, err := verifyEvidencePackage(raw, public)
	if err != nil {
		fmt.Fprintf(stderr, "evidence-verify: %v\n", err)
		return evidenceVerifyExitUsage
	}
	report.File = opts.path
	if opts.asJSON {
		encoder := json.NewEncoder(stdout)
		encoder.SetIndent("", "  ")
		encoder.SetEscapeHTML(false)
		if err := encoder.Encode(report); err != nil {
			fmt.Fprintf(stderr, "evidence-verify: 输出失败：%v\n", err)
			return evidenceVerifyExitUsage
		}
		return report.ExitCode
	}
	renderEvidenceVerifyHuman(stdout, report)
	return report.ExitCode
}
