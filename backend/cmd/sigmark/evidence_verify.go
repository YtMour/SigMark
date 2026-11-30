package main

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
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

// evidencePackageView 是校验器对包的**宽松**读法：它只需要判定三关所需的最小集合，
// 不要求包里有本进程版本的每一个字段。证据包可能来自更早或更晚的服务端，
// 校验器拒收的唯一理由必须是「这一关过不了」，而不是「我不认识这个字段」。
type evidencePackageView struct {
	PackageVersion       string             `json:"packageVersion"`
	ReportID             string             `json:"reportId"`
	InputDigest          string             `json:"inputDigest"`
	InputDigestAlgorithm string             `json:"inputDigestAlgorithm"`
	Fields               []evidenceField    `json:"fields"`
	Signature            *evidenceSignature `json:"signature"`
	// SignatureHint 只在未签名时出现；读它是为了把服务端自己的原话转述给读者，
	// 而不是由校验器编一句类似的话。
	SignatureHint string `json:"signatureHint"`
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

// evidenceFieldsAsParameters 把包里的 fields 投影回 canonicalInput 认识的形状。
// 只取 group/key/status/source/value —— 那正好是 inputDigest 覆盖的五个维度；
// reason/note 不参与指纹，也不该参与，否则改一句备注就会让输入指纹变掉。
func evidenceFieldsAsParameters(fields []evidenceField) []Parameter {
	out := make([]Parameter, 0, len(fields))
	for _, field := range fields {
		out = append(out, Parameter{
			Group: field.Group, Key: field.Key, Status: field.Status,
			Value: field.Value, Source: field.Source,
		})
	}
	return out
}

// verifyEvidencePackage 是校验的核心，纯函数：raw 是包文件的字节，public 是公钥。
// 返回 error 只表示「这不是一份能读的证据包 JSON」（→ 退出码 2）；
// 包本身有问题一律落在 report.ExitCode 里（0/1/3），因为那是被校验对象的结论。
func verifyEvidencePackage(raw []byte, public ed25519.PublicKey) (evidenceVerifyReport, error) {
	var view evidencePackageView
	if err := json.Unmarshal(raw, &view); err != nil {
		return evidenceVerifyReport{}, fmt.Errorf("不是可解析的证据包 JSON：%w", err)
	}
	report := evidenceVerifyReport{
		PackageVersion: view.PackageVersion,
		ReportID:       view.ReportID,
		Checks:         []evidenceVerifyCheck{},
	}

	if view.Signature == nil {
		// 未签名 ≠ 签名不对：这是服务端没配置密钥，属于配置问题。用 3 而不是 1，
		// 就是为了让脚本能区分「回去配密钥」和「这包被动过」。
		report.Reason = evidenceVerifyReasonUnsigned
		hint := strings.TrimSpace(view.SignatureHint)
		if hint == "" {
			hint = "包里没有 signature 对象，也没有 signatureHint"
		}
		report.Detail = hint
		report.ExitCode = evidenceVerifyExitUnsigned
		return report, nil
	}

	signature := view.Signature
	report.KeyID = signature.KeyID
	if signature.Algorithm != evidenceSignatureAlgorithm {
		report.Checks = append(report.Checks, evidenceVerifyCheck{
			Name: "signature", Pass: false,
			Detail: fmt.Sprintf("signature.algorithm = %q，本工具只认 %s", signature.Algorithm, evidenceSignatureAlgorithm),
		})
		report.Reason = evidenceVerifyReasonSignatureMalformed
		report.Detail = fmt.Sprintf("签名算法不认识（%q）", signature.Algorithm)
		report.ExitCode = evidenceVerifyExitFail
		return report, nil
	}
	if len(signature.SignedDigest) != sha256.Size*2 {
		report.Checks = append(report.Checks, evidenceVerifyCheck{
			Name: "signature", Pass: false,
			Detail: fmt.Sprintf("signature.signedDigest 是 %d 个字符，sha256 的十六进制必须是 %d 个", len(signature.SignedDigest), sha256.Size*2),
		})
		report.Reason = evidenceVerifyReasonSignatureMalformed
		report.Detail = "signedDigest 形状不对（不是 64 位十六进制）"
		report.ExitCode = evidenceVerifyExitFail
		return report, nil
	}
	if _, err := hex.DecodeString(signature.SignedDigest); err != nil {
		report.Checks = append(report.Checks, evidenceVerifyCheck{
			Name: "signature", Pass: false,
			Detail: fmt.Sprintf("signedDigest 不是十六进制：%v", err),
		})
		report.Reason = evidenceVerifyReasonSignatureMalformed
		report.Detail = "signedDigest 不是十六进制"
		report.ExitCode = evidenceVerifyExitFail
		return report, nil
	}

	// 第一关：按包自己的 canonicalization 规则重算被签字节。校验器不读
	// signature.canonicalization 的文本去执行——那段是给人看的说明，实现是本工具
	// 内置的同一个函数；两边版本对不上时，这一关就会失败，而这正是应该失败。
	canonical, err := canonicalEvidenceJSON(raw)
	if err != nil {
		return evidenceVerifyReport{}, fmt.Errorf("无法重算 canonical 字节：%w", err)
	}
	sum := sha256.Sum256(canonical)
	recomputed := hex.EncodeToString(sum[:])
	report.SignedDigest = recomputed
	if !strings.EqualFold(recomputed, signature.SignedDigest) {
		detail := fmt.Sprintf("重算 %s，包内 signature.signedDigest 是 %s", recomputed, signature.SignedDigest)
		report.Checks = append(report.Checks, evidenceVerifyCheck{Name: "signedDigest", Pass: false, Detail: detail})
		// 原因码必须是「内容被改」而不是「签名格式错」：值被改时签名本身还是
		// 一个形状正确的 base64，只是它签的是旧的字节。
		report.Reason = evidenceVerifyReasonSignedDigest
		report.Detail = "signedDigest 对不上：包内容被改过（键序/空白不影响结果，某个成员的值变了）"
		report.ExitCode = evidenceVerifyExitFail
		return report, nil
	}
	report.Checks = append(report.Checks, evidenceVerifyCheck{Name: "signedDigest", Pass: true, Detail: recomputed})

	// 第二关：验签。签名对象是 digest 的 32 字节，不是 64 个十六进制字符。
	signatureBytes, err := base64.StdEncoding.DecodeString(strings.TrimSpace(signature.Signature))
	if err != nil || len(signatureBytes) != ed25519.SignatureSize {
		report.Checks = append(report.Checks, evidenceVerifyCheck{
			Name: "signature", Pass: false,
			Detail: fmt.Sprintf("signature 不是 %d 字节签名的 base64（%d 字节，%v）", ed25519.SignatureSize, len(signatureBytes), err),
		})
		report.Reason = evidenceVerifyReasonSignatureMalformed
		report.Detail = "签名不是 64 字节的 base64：这一段本身被换掉了"
		report.ExitCode = evidenceVerifyExitFail
		return report, nil
	}
	if !ed25519.Verify(public, sum[:], signatureBytes) {
		detail := "这把公钥验不过该签名：公钥不是签发这把，或 signature 被换过"
		report.Checks = append(report.Checks, evidenceVerifyCheck{Name: "signature", Pass: false, Detail: detail})
		report.Reason = evidenceVerifyReasonSignatureInvalid
		report.Detail = detail
		report.ExitCode = evidenceVerifyExitFail
		return report, nil
	}
	signedAt := "签名时间未记录"
	if !signature.SignedAt.IsZero() {
		signedAt = signature.SignedAt.UTC().Format("2006-01-02T15:04:05.999999999Z07:00")
	}
	report.Checks = append(report.Checks, evidenceVerifyCheck{
		Name: "signature", Pass: true,
		Detail: fmt.Sprintf("Ed25519 验证通过，keyId=%s，signedAt=%s", signature.KeyID, signedAt),
	})

	// 第三关：用包里的 fields 重算 inputDigest。①和②只能证明「这份包是我们签的」，
	// 证明不了「包里的 fields 真是它声称的那批输入」——那件事要单独算。
	report.InputDigest = view.InputDigest
	if strings.TrimSpace(view.InputDigestAlgorithm) != inputDigestAlgorithm {
		report.Checks = append(report.Checks, evidenceVerifyCheck{
			Name: "inputDigest", Pass: false,
			Detail: fmt.Sprintf("包里的 inputDigestAlgorithm 不是本工具实现的算法：%q", view.InputDigestAlgorithm),
		})
		report.Reason = evidenceVerifyReasonInputAlgorithm
		report.Detail = "inputDigestAlgorithm 不认识，无法独立重算 inputDigest"
		report.ExitCode = evidenceVerifyExitFail
		return report, nil
	}
	recomputedInput := inputDigest(evidenceFieldsAsParameters(view.Fields))
	if !strings.EqualFold(recomputedInput, view.InputDigest) {
		detail := fmt.Sprintf("重算 %s，包内 inputDigest 是 %s", recomputedInput, view.InputDigest)
		report.Checks = append(report.Checks, evidenceVerifyCheck{Name: "inputDigest", Pass: false, Detail: detail})
		report.Reason = evidenceVerifyReasonInputDigest
		report.Detail = "fields 与 inputDigest 对不上：原始输入被改（或 inputDigest 本身被改）"
		report.ExitCode = evidenceVerifyExitFail
		return report, nil
	}
	report.Checks = append(report.Checks, evidenceVerifyCheck{Name: "inputDigest", Pass: true, Detail: recomputedInput})

	report.OK = true
	report.ExitCode = evidenceVerifyExitOK
	return report, nil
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
