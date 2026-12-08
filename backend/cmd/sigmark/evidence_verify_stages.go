package main

// 这里放 `evidence-verify` 的**三关内核**：解包 → 签名字段形状 → 重算 signedDigest →
// 验 Ed25519 → 汇总（inputDigest 与结论）。
//
// ## 为什么按「关」拆而不是按行数拆
//
// 原本 verifyEvidencePackage 有 136 行，最要命的不是长度而是**失败语义**挤在一起：
// 每一关都有 2~3 种「怎么不通过」（形状错 / 值不对 / 算法不认识），各带不同的原因码
// 与退出码，还都必须「就地返回、不许继续」。一个函数里九个 `return report, nil` 时，
// review 里没人能确认「顺序没变、该停的地方停了」。拆开后每个阶段只管一关：
// 自己判定、自己写原因码、自己决定停不停，编排函数里不再有任何判定，
// 于是「顺序」与「失败即停」只剩一份可读的骨架。
//
// ## 纪律：只许搬家
//
// 不许重排、不许把检查改成「先收集再统一报」、不许把 `return` 改成继续。
// 原因码与 detail 是 `--json` 的稳定契约，逐字照抄；顺序变了，
// 第三方拿到的「第一处失败」就变了。

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
)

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
//
// 它只编排、不判定：五个阶段各自「自己停」，这里只把「停了就返回」串起来。
// 想改校验行为，改阶段；想改顺序，改这里——改动点因此是唯一的。
func verifyEvidencePackage(raw []byte, public ed25519.PublicKey) (evidenceVerifyReport, error) {
	view, report, stopped, err := evidenceVerifyUnpack(raw)
	if err != nil {
		return evidenceVerifyReport{}, err
	}
	if stopped {
		return report, nil
	}
	if !evidenceVerifySignatureShape(&report, view.Signature) {
		return report, nil
	}
	digest, signed, err := evidenceVerifySignedDigest(&report, raw, view.Signature)
	if err != nil {
		return evidenceVerifyReport{}, err
	}
	if !signed {
		return report, nil
	}
	if !evidenceVerifySignature(&report, public, digest, view.Signature) {
		return report, nil
	}
	evidenceVerifySummarize(&report, view)
	return report, nil
}

// ① 解包：把 JSON 读成宽松视图，以及处理「压根没签名」。stopped=true 表示到此为止
// （未签名 = 配置问题，退出码 3，不是证据问题）。单独成阶段是因为它的 error 语义
// 与其它阶段不同：这里的 error 意味着「拿到的根本不是证据包」，调用方要把它翻成
// 退出码 2，而不是一份失败报告。
func evidenceVerifyUnpack(raw []byte) (evidencePackageView, evidenceVerifyReport, bool, error) {
	var view evidencePackageView
	if err := json.Unmarshal(raw, &view); err != nil {
		return view, evidenceVerifyReport{}, true, fmt.Errorf("不是可解析的证据包 JSON：%w", err)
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
		return view, report, true, nil
	}
	return view, report, false, nil
}

// ② 签名字段形状：algorithm 认不认识、signedDigest 是不是 64 位十六进制。必须在验签
// 之前单独做：形状不对时「验签失败」这个结论没有信息量——它会把「这一段本身被换掉了」
// 伪装成「公钥不对」，让复核方去找错的责任方。
func evidenceVerifySignatureShape(report *evidenceVerifyReport, signature *evidenceSignature) bool {
	report.KeyID = signature.KeyID
	if signature.Algorithm != evidenceSignatureAlgorithm {
		report.Checks = append(report.Checks, evidenceVerifyCheck{
			Name: "signature", Pass: false,
			Detail: fmt.Sprintf("signature.algorithm = %q，本工具只认 %s", signature.Algorithm, evidenceSignatureAlgorithm),
		})
		report.Reason = evidenceVerifyReasonSignatureMalformed
		report.Detail = fmt.Sprintf("签名算法不认识（%q）", signature.Algorithm)
		report.ExitCode = evidenceVerifyExitFail
		return false
	}
	if len(signature.SignedDigest) != sha256.Size*2 {
		report.Checks = append(report.Checks, evidenceVerifyCheck{
			Name: "signature", Pass: false,
			Detail: fmt.Sprintf("signature.signedDigest 是 %d 个字符，sha256 的十六进制必须是 %d 个", len(signature.SignedDigest), sha256.Size*2),
		})
		report.Reason = evidenceVerifyReasonSignatureMalformed
		report.Detail = "signedDigest 形状不对（不是 64 位十六进制）"
		report.ExitCode = evidenceVerifyExitFail
		return false
	}
	if _, err := hex.DecodeString(signature.SignedDigest); err != nil {
		report.Checks = append(report.Checks, evidenceVerifyCheck{
			Name: "signature", Pass: false,
			Detail: fmt.Sprintf("signedDigest 不是十六进制：%v", err),
		})
		report.Reason = evidenceVerifyReasonSignatureMalformed
		report.Detail = "signedDigest 不是十六进制"
		report.ExitCode = evidenceVerifyExitFail
		return false
	}
	return true
}

// ③ 第一关：按包自己的 canonicalization 规则重算被签字节。校验器不读
// signature.canonicalization 的文本去执行——那段是给人看的说明，实现是本工具
// 内置的同一个函数；两边版本对不上时，这一关就会失败，而这正是应该失败。
// 重算出的 32 字节交给下一关：签名对象是这些字节，不是 64 个十六进制字符，
// 让验签阶段自己再算一遍是最容易写歪的地方。
func evidenceVerifySignedDigest(report *evidenceVerifyReport, raw []byte, signature *evidenceSignature) ([sha256.Size]byte, bool, error) {
	var sum [sha256.Size]byte
	canonical, err := canonicalEvidenceJSON(raw)
	if err != nil {
		return sum, false, fmt.Errorf("无法重算 canonical 字节：%w", err)
	}
	sum = sha256.Sum256(canonical)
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
		return sum, false, nil
	}
	report.Checks = append(report.Checks, evidenceVerifyCheck{Name: "signedDigest", Pass: true, Detail: recomputed})
	return sum, true, nil
}

// ④ 第二关：验签。签名对象是 digest 的 32 字节，不是 64 个十六进制字符。
// 「签名段不是 64 字节的 base64」与「这把公钥验不过」是两个不同结论，分开报。
func evidenceVerifySignature(report *evidenceVerifyReport, public ed25519.PublicKey, digest [sha256.Size]byte, signature *evidenceSignature) bool {
	signatureBytes, err := base64.StdEncoding.DecodeString(strings.TrimSpace(signature.Signature))
	if err != nil || len(signatureBytes) != ed25519.SignatureSize {
		report.Checks = append(report.Checks, evidenceVerifyCheck{
			Name: "signature", Pass: false,
			Detail: fmt.Sprintf("signature 不是 %d 字节签名的 base64（%d 字节，%v）", ed25519.SignatureSize, len(signatureBytes), err),
		})
		report.Reason = evidenceVerifyReasonSignatureMalformed
		report.Detail = "签名不是 64 字节的 base64：这一段本身被换掉了"
		report.ExitCode = evidenceVerifyExitFail
		return false
	}
	if !ed25519.Verify(public, digest[:], signatureBytes) {
		detail := "这把公钥验不过该签名：公钥不是签发这把，或 signature 被换过"
		report.Checks = append(report.Checks, evidenceVerifyCheck{Name: "signature", Pass: false, Detail: detail})
		report.Reason = evidenceVerifyReasonSignatureInvalid
		report.Detail = detail
		report.ExitCode = evidenceVerifyExitFail
		return false
	}
	signedAt := "签名时间未记录"
	if !signature.SignedAt.IsZero() {
		signedAt = signature.SignedAt.UTC().Format("2006-01-02T15:04:05.999999999Z07:00")
	}
	report.Checks = append(report.Checks, evidenceVerifyCheck{
		Name: "signature", Pass: true,
		Detail: fmt.Sprintf("Ed25519 验证通过，keyId=%s，signedAt=%s", signature.KeyID, signedAt),
	})
	return true
}

// ⑤ 汇总：第三关（inputDigest）与最终结论。第三关留在签名过了之后才跑，
// 是因为它证明的是另一件事：①和②只证明「这份包是我们签的」，证明不了
// 「包里的 fields 真是它声称的那批输入」。顺带保住原有顺序语义——前两关不过时
// report.InputDigest 保持为空，JSON 里不会出现一个没被验证过的指纹字段。
func evidenceVerifySummarize(report *evidenceVerifyReport, view evidencePackageView) {
	report.InputDigest = view.InputDigest
	if strings.TrimSpace(view.InputDigestAlgorithm) != inputDigestAlgorithm {
		report.Checks = append(report.Checks, evidenceVerifyCheck{
			Name: "inputDigest", Pass: false,
			Detail: fmt.Sprintf("包里的 inputDigestAlgorithm 不是本工具实现的算法：%q", view.InputDigestAlgorithm),
		})
		report.Reason = evidenceVerifyReasonInputAlgorithm
		report.Detail = "inputDigestAlgorithm 不认识，无法独立重算 inputDigest"
		report.ExitCode = evidenceVerifyExitFail
		return
	}
	recomputedInput := inputDigest(evidenceFieldsAsParameters(view.Fields))
	if !strings.EqualFold(recomputedInput, view.InputDigest) {
		detail := fmt.Sprintf("重算 %s，包内 inputDigest 是 %s", recomputedInput, view.InputDigest)
		report.Checks = append(report.Checks, evidenceVerifyCheck{Name: "inputDigest", Pass: false, Detail: detail})
		report.Reason = evidenceVerifyReasonInputDigest
		report.Detail = "fields 与 inputDigest 对不上：原始输入被改（或 inputDigest 本身被改）"
		report.ExitCode = evidenceVerifyExitFail
		return
	}
	report.Checks = append(report.Checks, evidenceVerifyCheck{Name: "inputDigest", Pass: true, Detail: recomputedInput})

	report.OK = true
	report.ExitCode = evidenceVerifyExitOK
}
