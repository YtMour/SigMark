// 证据档位层的另一半：**参数读取与状态组装**（档位政策留在 score_evidence_tier.go）。
// 为什么这样拆：原 attestationEvidence 一个 149 行的函数里同时有读参数、解 base64、验签、
// 判状态四件事，而「拒绝是粘性的」只在读循环中间出现一次，改它的人看不见它。按读面切开后，
// 粘性只在 readAttestationInputs 一处，四状态映射只在 decideState 一处，各自一屏可读。
package main

import (
	"encoding/base64"
	"strings"
)

// attestationChainParameter is the wire key carrying the chain. It is NOT in the protocol allowlist
// yet (the App does not transport it), but reading it is what makes the wiring real.
const attestationChainParameter = "environment.attestationChain"

// attestationChallengeParameter 与链成对；字段集 31 起进白名单，在此之前 ExpectedChallenge
// 恒为 nil，任何采集最多只能到 Unbound。
const attestationChallengeParameter = "environment.attestationChallenge"

type attestationInputs struct {
	// chain 与 challenge 是未解码的字段原值（线上 base64 单行）；summary 只记录不采信。
	chain         string
	challenge     string
	summary       string
	haveChain     bool
	haveChallenge bool
}

// attestationEvidence 从采集里取出证明材料并判定四种状态之一。有链就验签：Trusted + Google 硬件根
// + 挑战值匹配是到 Verified 的唯一路径。没有链就是 Absent，无论自述多自信——自述仍解析进 Claimed
// （「自称 Google 根却什么都没交」是审查者要看见的事），但它买不到档位；四状态不许塌成布尔。
func attestationEvidence(parameters []Parameter) AttestationEvidence {
	inputs := readAttestationInputs(parameters)
	evidence := AttestationEvidence{State: AttestationStateAbsent}
	// The claim is recorded even when no chain is submitted: it is what the device said,
	// and comparing it to a verified result is the point of ATTESTATION_CONFLICT.
	evidence.Claimed, evidence.ClaimedBootState = claimFromSummary(inputs.summary)
	stateFromInputs(inputs, &evidence)
	return evidence
}

// readAttestationInputs 按读面把参数行读成一份输入；链与挑战值共用一条粘性纪律。
func readAttestationInputs(parameters []Parameter) attestationInputs {
	chain, chainPresent, chainRefused := readAttestationRow(parameters, attestationChainParameter)
	challenge, challengePresent, challengeRefused := readAttestationRow(
		parameters, attestationChallengeParameter)
	// A refusal is sticky. A capture that carries a RESTRICTED row and an AVAILABLE row for the
	// same key must not be read generously — the refusal is the one fact that must never be
	// dropped, which is the same rule parameterStatus follows (score_helpers.go). Without
	// this flag, a later AVAILABLE row would silently overwrite the denial.
	// 拒绝只压链（原实现是 `if refused { haveChain = false }`）：被拒的挑战值行也不该让链被
	// 当成已提交，但它不会凭空造出一个挑战值。
	refused := chainRefused || challengeRefused
	return attestationInputs{
		chain:         chain,
		challenge:     challenge,
		summary:       readKeyProtectionSummary(parameters),
		haveChain:     chainPresent && !refused,
		haveChallenge: challengePresent,
	}
}

// readAttestationRow 读一个「组.键」，返回值、是否拿到值、是否被拒。拒绝单独返回，让「拒绝压住什么」在调用处显式成立。
func readAttestationRow(parameters []Parameter, wireKey string) (value string, present, refused bool) {
	for _, p := range parameters {
		if p.Group+"."+p.Key != wireKey {
			continue
		}
		if p.Status != "AVAILABLE" {
			refused = true
			continue
		}
		if p.Value != nil {
			value, present = *p.Value, true
		}
	}
	return value, present, refused
}

// readKeyProtectionSummary 拼出设备自述：值是覆盖，备注是追加（第二行值覆盖第一行，但备注追加在
// 上一行留下的值后面）。这是原实现的逐行语义，改它就是改判定输入，故原样保留。
func readKeyProtectionSummary(parameters []Parameter) string {
	var summary string
	for _, p := range parameters {
		if p.Key != "keyProtection" {
			continue
		}
		if p.Value != nil {
			summary = *p.Value
		}
		if p.Note != "" {
			summary += "\x00" + p.Note
		}
	}
	return summary
}

// claimFromSummary 把自述解析成自称的信任根与自称的 boot 状态；只记录、不采信，故宁宽勿窄。
func claimFromSummary(summary string) (claimed, claimedBootState string) {
	switch {
	case strings.Contains(summary, "信任根=Google 硬件认证根"):
		claimed = AttestationRootGoogleHardware
	case strings.Contains(summary, "信任根=软件认证根"):
		claimed = "SOFTWARE"
	case strings.Contains(summary, "信任根=非 Google 根"):
		claimed = "OEM"
	}
	return claimed, summaryBootState(summary)
}

// stateFromInputs 是状态组装骨架：解码 → 提交判定 → 挑战值 → 验签 → 定状态。每段都「失败即返回」，让「没有链」和「链解不开」走两个不同出口——旧实现里它们同一个布尔。
func stateFromInputs(inputs attestationInputs, evidence *AttestationEvidence) {
	if !inputs.haveChain {
		detailNoSubmission(evidence)
		return
	}
	chainBytes, ok := decodeChainBytes(inputs.chain, evidence)
	if !ok {
		return
	}
	if !AttestationChainSubmitted(chainBytes) {
		// 只有空白字节：探针什么都没找到时会这样发，按「没提交」算。
		detailNoSubmission(evidence)
		return
	}
	// 字段集 31 起挑战值随链一起传输。只验签名只能证明「这条链是真的」，
	// 不能证明「它是这次采集的」，所以没挑战值只能到 Unbound。
	expectedChallenge, ok := decodeChallengeBytes(inputs, evidence)
	if !ok {
		return
	}
	result := VerifyAttestationChain(chainBytes, AttestationOptions{ExpectedChallenge: expectedChallenge})
	// 验签器说的每一条都搬上来，不省略任何一项：报告要能分别说清「查了什么」「没查什么」。
	evidence.RootKind, evidence.Reason = result.RootKind, result.Reason
	evidence.RootFingerprint = result.RootFingerprint
	evidence.ChallengeChecked = result.ChallengeChecked
	evidence.SecurityLevel, evidence.VerifiedBootState = result.SecurityLevel, result.VerifiedBootState
	decideState(result, evidence)
}

// detailNoSubmission 是「没东西可验」的说法，分「什么都没说」与「自称了却什么都没交」。
func detailNoSubmission(evidence *AttestationEvidence) {
	evidence.Detail = "本次采集没有提交可用于验签的证书链，认证结论只能算设备自述。"
	if evidence.Claimed == AttestationRootGoogleHardware {
		evidence.Detail = "本次采集没有提交可用于验签的证书链，" +
			"但设备自述信任根为 Google 硬件认证根——这一句是设备自己写的，未经验签，不能作为证据。"
	}
}

// decodeChainBytes 解链。解码失败时**不要**退回原文去验：那段乱码会被当成"链"喂进解析器，
// 得到 PARSE_FAILED，看起来像"链是假的"；宁可显式说"这段值不是链"。
func decodeChainBytes(value string, evidence *AttestationEvidence) ([]byte, bool) {
	decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(value))
	if err != nil {
		evidence.State = AttestationStateRejected
		evidence.Reason = AttestationReasonParseFailed
		evidence.Detail = "attestationChain 不是合法 base64，无法当作证书链验签。"
		return nil, false
	}
	return decoded, true
}

// decodeChallengeBytes 解挑战值。解不开时不要猜：显式记为未绑定，不是当作没有挑战值放行。
func decodeChallengeBytes(inputs attestationInputs, evidence *AttestationEvidence) ([]byte, bool) {
	if !inputs.haveChallenge {
		return nil, true
	}
	// 挑战值不做 TrimSpace，原实现就没有——解码按字段原样，判定才谈绑定。
	decoded, err := base64.StdEncoding.DecodeString(inputs.challenge)
	if err != nil {
		evidence.State = AttestationStateUnbound
		evidence.Reason = AttestationReasonParseFailed
		evidence.Detail = "挑战值不是合法 base64，无法确认这条链属于本次采集。"
		return nil, false
	}
	return decoded, true
}

// decideState 是验签结果到四状态的唯一映射，顺序即优先级：验签失败 > 不是 Google 硬件根 >
// 没绑定 > 通过。顺序本身就是政策，所以它只出现在这一处 switch 里。
func decideState(result AttestationResult, evidence *AttestationEvidence) {
	switch {
	case !result.Trusted:
		evidence.State = AttestationStateRejected
		evidence.Detail = "提交了认证证书链，但验签失败（" + result.Reason + "，失败阶段 " +
			result.FailedAt + "）。这是对证据本身的否定，不是「没读到」。"
	case result.RootKind != AttestationRootGoogleHardware:
		evidence.State = AttestationStateRejected
		evidence.Detail = "证书链自洽，但信任根不是 Google 硬件认证根（" + result.RootKind +
			"），无法据此认定硬件签名证据。"
	case !result.ChallengeChecked:
		// Verified, but a chain copied from another device would pass every check above.
		evidence.State = AttestationStateUnbound
		evidence.Detail = "证书链验签通过，但本次采集没有挑战值可比对，" +
			"无法确认这份声明属于本次采集（可能是从别的设备抄来的）。"
	default:
		evidence.State = AttestationStateVerified
		evidence.Detail = "证书链验签通过并绑定本次采集，信任根为 Google 硬件认证根。"
	}
}
