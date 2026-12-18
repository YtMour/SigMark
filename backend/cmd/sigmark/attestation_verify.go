package main

// 本文件是 attestation 验证的**入口与编排**：对外 API、结果类型、判据词汇表，
// 以及「第 1..7 步按顺序跑一遍」的那 40 行。
//
// 为什么这样拆：
//   - 原来一个文件 1184 行、28 个函数，改一处判据要在 1000 行里找位置；
//     本批 26 条判据里出现过六次「新判据插进别人的 if 分支」，原因就是找不到位置。
//   - 拆分维度是**职责**而不是行数：这里只放「顺序」和「词汇」，
//     链的密码学判断在 attestation_verify_chain.go，字段解读在 attestation_verify_fields.go，
//     信任锚的字节在 attestation_roots_data.go。三处各自可独立评审，也各自可独立替换。
//   - 拆分不改变语义：每个阶段的拒绝原因、失败阶段名、审计字段都与原实现一一对应，
//     43KB 的 attestation_verify_test.go 是这次拆分的验收标准，一条断言都不许改。
//
// 另一个必须知道的坑：scripts/god_module_scan.py 量「最长函数」是从一行 func
// 量到**下一个 func**，所以函数后面的常量堆会被算进这个函数头上。原来那个
// 「204 行」的 attestationGoogleRootPublicKey 其实只有 21 行逻辑，其余 180 行是
// 它后面紧跟的常量与类型声明。这也解释了为什么这次拆分除了把数据搬走，还要把
// 声明块挪到文件开头：否则下一个「204 行」会立刻出现在别的函数上。

import (
	"bytes"
	"crypto/rsa"
	"fmt"
)

// ---------------------------------------------------------------------------
// 判据词汇表：RootKind / 失败原因 / 吊销状态
// ---------------------------------------------------------------------------
//
// 这三组常量是**输出契约**：score.go、界面、测试都按字符串认值。它们留在入口文件，
// 是为了改判据时能在一屏里看见全部同义词——分开摆放最容易出现「加了新原因，
// 前端不认识」这类跨语言漂移（同类的守卫是 reason_labels_crosslang_test.go）。

// RootKind names which trust anchor the chain's root verified against. It is part
// of the output because "trusted" alone cannot distinguish a Google-rooted chain
// from one rooted in an OEM key we pinned ourselves, and the caller must be able to
// tell the difference before promoting anything to ATTESTED.
const (
	// AttestationRootGoogleHardware: the root verified under the embedded Google
	// Hardware Attestation Root key. This is the only root that supports the
	// ATTESTED evidence tier.
	AttestationRootGoogleHardware = "GOOGLE_HARDWARE"
	// AttestationRootPinned: the root verified under a caller-supplied anchor.
	// Reachable only through the unexported seam, which exists for tests and for a
	// future OEM-pinning entry point. VerifyAttestationChain never returns this.
	AttestationRootPinned = "PINNED"
	// AttestationRootSelfSigned: the chain is internally consistent and ends in a
	// self-signed root, but that root is not an accepted anchor. An emulator, a
	// rooted device, or a self-manufactured chain looks exactly like this.
	AttestationRootSelfSigned = "SELF_SIGNED"
	// AttestationRootUnknown: we never got far enough to look at a root.
	AttestationRootUnknown = "UNKNOWN"
)

// Failure reasons. Each is a distinct string so that callers, logs and tests can
// tell "the device has no attestation support" apart from "someone tampered with
// the chain". Requirement: never collapse these into one boolean.
const (
	// AttestationReasonChainEmpty: no bytes, or no certificate could be found.
	AttestationReasonChainEmpty = "CHAIN_EMPTY"
	// AttestationReasonChainIncomplete: fewer than two certificates, the issuer and
	// subject names do not line up, or the top certificate is not self-signed. In
	// every case the chain does not reach a root we can anchor to.
	AttestationReasonChainIncomplete = "CHAIN_INCOMPLETE"
	// AttestationReasonParseFailed: the bytes are not a certificate chain at all.
	AttestationReasonParseFailed = "PARSE_FAILED"
	// AttestationReasonLeafSignature: the leaf's signature does not verify under the
	// next certificate's public key.
	AttestationReasonLeafSignature = "LEAF_SIGNATURE_INVALID"
	// AttestationReasonIntermediateSignature: some certificate other than the leaf
	// and the root has a signature that does not verify.
	AttestationReasonIntermediateSignature = "INTERMEDIATE_SIGNATURE_INVALID"
	// AttestationReasonRootSignature: the root is not validly self-signed.
	AttestationReasonRootSignature = "ROOT_SIGNATURE_INVALID"
	// AttestationReasonRootNotGoogle: the chain is cryptographically sound but its
	// root is not a root we accept.
	AttestationReasonRootNotGoogle = "ROOT_NOT_GOOGLE"
	// AttestationReasonExtensionMissing: the leaf has no Key Attestation extension.
	AttestationReasonExtensionMissing = "KEY_DESCRIPTION_MISSING"
	// AttestationReasonExtensionMalformed: the extension is present but its payload
	// is not a well-formed KeyDescription.
	AttestationReasonExtensionMalformed = "KEY_DESCRIPTION_MALFORMED"
	// AttestationReasonChallengeMismatch: the challenge in the KeyDescription is not
	// the challenge this capture issued. This is the replay check.
	AttestationReasonChallengeMismatch = "CHALLENGE_MISMATCH"
	// AttestationReasonRevoked: the leaf's serial is on the revocation list.
	AttestationReasonRevoked = "REVOKED"
	// AttestationReasonRevocationFailed: a revocation list was supplied but could not
	// be used. The caller asked for a check and did not get one, so this fails closed.
	AttestationReasonRevocationFailed = "REVOCATION_CHECK_FAILED"
)

// Revocation status. This is reported on every result, including successful ones,
// because "we did not check revocation" and "revocation was checked and clean" must
// never look alike. Requirement 4: the skip has to be visible.
const (
	// AttestationRevocationNotChecked: no revocation file was supplied.
	AttestationRevocationNotChecked = "NOT_CHECKED"
	// AttestationRevocationClean: a revocation file was supplied and the leaf's
	// serial is not on it.
	AttestationRevocationClean = "CHECKED_CLEAN"
	// AttestationRevocationListed: the leaf's serial is on the list.
	AttestationRevocationListed = "LISTED_REVOKED"
	// AttestationRevocationCheckFailed: a file was supplied but unusable.
	AttestationRevocationCheckFailed = "CHECK_FAILED"
)

// ---------------------------------------------------------------------------
// Public API
// ---------------------------------------------------------------------------

// AttestationOptions controls what is checked beyond the signature chain.
type AttestationOptions struct {
	// ExpectedChallenge is the challenge this capture issued. It is compared
	// byte-for-byte with the KeyDescription's attestationChallenge, which is what
	// makes a chain non-transferable between devices or between captures.
	//
	// A nil slice means "do not check the challenge". An empty but non-nil slice
	// means "require the challenge to be empty". The distinction matters: callers
	// that do not implement challenges should pass nil and then read
	// Result.ChallengeChecked to see that the binding was not established.
	ExpectedChallenge []byte

	// RevocationFile is a path to the JSON revocation list published at
	// https://android.googleapis.com/attestation/status. Empty means "do not check
	// revocation", which is the default because the deployed backend has no outbound
	// network. The skip is always reported in Result.RevocationStatus.
	RevocationFile string
}

// AttestationResult is the structured outcome of a verification.
//
// Trusted, RootKind, FailedAt and Reason are the decision. Everything below them is
// reported so that a reader can see what was and was not checked — the same
// principle as the rest of this package's verdicts: "we did not check" must never
// be presented as "checked and clean".
type AttestationResult struct {
	// Trusted is true only when every check passed and the root verified under an
	// accepted anchor.
	Trusted bool
	// RootKind is one of the AttestationRoot* constants.
	RootKind string
	// RootFingerprint is the first 16 hex chars of sha256 over the root certificate's
	// DER, set whenever the chain reaches a root — accepted or not. It is the chain's
	// hardware identity: the leaf is signed fresh per capture, but the root is stable per
	// provisioning, so the same fingerprint under two assets is the same TEE key, i.e.
	// the same hardware wearing two masks. The S-board's cross-asset check reads it.
	RootFingerprint string
	// FailedAt names the stage that rejected the chain: "chain", "chain[0]",
	// "chain[1]", "root", "leaf.extension", "challenge", "revocation", or "" on
	// success.
	FailedAt string
	// Reason is one of the AttestationReason* constants, or "" on success.
	Reason string
	// Detail is human-readable context for a failure, or the security level and boot
	// state on success. Never used for decisions.
	Detail string

	// ChainLength is the number of certificates the caller supplied.
	ChainLength int

	// ChallengeChecked reports whether a challenge was compared at all.
	ChallengeChecked bool
	// ChallengeMatched reports whether the compared challenge was identical.
	ChallengeMatched bool

	// RevocationChecked reports whether a revocation list was consulted.
	RevocationChecked bool
	// RevocationStatus is one of the AttestationRevocation* constants. It is set on
	// success *and* on failure, so that a caller logging a rejection can still tell
	// whether revocation was consulted.
	RevocationStatus string
	// RevocationReason is the reason code recorded in the revocation list, when the
	// serial was listed.
	RevocationReason string

	// SecurityLevel is "SOFTWARE", "TRUSTED_ENVIRONMENT", "STRONG_BOX" or
	// "UNKNOWN(n)" - the attestationSecurityLevel from the KeyDescription. A chain
	// can verify to the Google root while this says SOFTWARE (emulators do exactly
	// that), which is why it is reported rather than folded into Trusted.
	SecurityLevel string
	// VerifiedBootState is "VERIFIED", "SELF_SIGNED", "UNVERIFIED", "FAILED",
	// "UNKNOWN(n)" or "" when there was no rootOfTrust entry.
	VerifiedBootState string
	// DeviceLocked is the parsed rootOfTrust deviceLocked flag, or nil when there was
	// no rootOfTrust entry. A pointer because "false" and "not stated" are different
	// statements.
	DeviceLocked *bool
}

// VerifyAttestationChain verifies an Android Key Attestation chain against the
// embedded Google Hardware Attestation Root.
//
// chain may be concatenated DER certificates or one or more PEM CERTIFICATE blocks;
// the form is detected from the content.
//
// It never panics and never returns Trusted=true for input it could not parse. Both
// properties are tested directly (TestVerifyAttestationRejectsGarbage,
// TestVerifyAttestationNeverPanicsOnRandomInput).
//
// 这是唯一带记忆化的入口（见 attestation_cache.go）：同一个链字节 + 同一个挑战值
// + 同一套外部锚，第二次起直接返回第一次的结果，省掉 67.65% 判定耗时的那次
// ECDSA 验签。命中与否的返回值完全相同，调用方无需知道缓存存在。
// verifyAttestationChainWithAnchor 刻意不走缓存——它是测试与 OEM 钉锚的接缝，
// 每次都必须真的算，否则「换一把锚就该失败」这类对照实验会假绿。
func VerifyAttestationChain(chain []byte, opts AttestationOptions) AttestationResult {
	return attestationVerifyCached(chain, opts)
}

// AttestationChainSubmitted reports whether chain carries anything a verifier could
// examine, and is the single place that decides "no chain was submitted" versus
// "a chain was submitted and must be judged".
//
// The distinction is the whole reason this function exists as a separate predicate
// rather than an inline len() check: the scoring layer must report the two cases
// differently, and a caller that inlines the check will eventually compare a chain of
// whitespace and call it submitted. Note that a chain consisting only of whitespace is
// NOT submitted — that is what the verifier itself would reject as ChainEmpty, but for
// the tier the meaningful question is whether the device sent evidence at all.
func AttestationChainSubmitted(chain []byte) bool {
	return len(bytes.TrimSpace(chain)) > 0
}

// verifyAttestationChainWithAnchor is the test and OEM-pinning seam: same pipeline,
// different trust anchor. It is unexported so that production code has exactly one
// entry point, and that entry point accepts exactly one anchor - Google's. A pinned
// anchor produces RootKind=AttestationRootPinned, which VerifyAttestationChain can
// never return, so a caller cannot mistake a pinned chain for a Google-verified one.
func verifyAttestationChainWithAnchor(chain []byte, anchor *rsa.PublicKey, opts AttestationOptions) AttestationResult {
	return verifyAttestationChain(chain, anchor, opts)
}

// ---------------------------------------------------------------------------
// 编排
// ---------------------------------------------------------------------------

// attestationRejection 是一次链拒绝：由某个阶段返回，由入口统一落到 AttestationResult 上。
//
// 为什么不让每个阶段直接写 result：原实现是一个 185 行的函数，十几处 return fail(...)，
// 读的人必须一路往上翻才知道「现在这一步是第几步」。拆成阶段之后，每个阶段只回答
// 「过没过、没过是因为什么」，编排里就能按顺序读成七行检查。
// 代价是拒绝要多走一次赋值，所以 apply 必须保持原实现的语义：**不清空已有字段**——
// ChainLength、RevocationStatus 这些审计字段是调用方记录拒绝时的唯一线索。
type attestationRejection struct {
	Reason   string
	FailedAt string
	Detail   string
}

// attestationReject 造一个拒绝。判定理由与失败阶段名必须分别传入：
// 同一个理由可能在不同阶段出现（例如 CHAIN_INCOMPLETE 既可能是名字断链，也可能是根不闭合），
// 合并成一个字段就分不出是哪一步。
func attestationReject(reason, failedAt, detail string) *attestationRejection {
	return &attestationRejection{Reason: reason, FailedAt: failedAt, Detail: detail}
}

// apply 把拒绝落到已经填过的 result 上，返回给调用方。
func (rej *attestationRejection) apply(result AttestationResult) AttestationResult {
	result.Trusted = false
	result.Reason = rej.Reason
	result.FailedAt = rej.FailedAt
	result.Detail = rej.Detail
	return result
}

func verifyAttestationChain(chain []byte, anchor *rsa.PublicKey, opts AttestationOptions) (result AttestationResult) {
	result.RootKind = AttestationRootUnknown
	// Revocation defaults to "not checked" for every outcome, including early
	// rejections. A caller logging a failure must still be able to see that
	// revocation was not consulted; an empty string would be indistinguishable from
	// "field never filled in".
	result.RevocationStatus = AttestationRevocationNotChecked

	// Belt and braces. Every parse below is bounds-checked, but this is a verifier
	// fed attacker-controlled bytes; a panic here would be a remote crash. A recovered
	// panic becomes PARSE_FAILED, which is the honest description and fails closed.
	// 拆成阶段之后这条兜底必须留在**最外层**：任何阶段的 panic 都还在它下面。
	defer func() {
		if r := recover(); r != nil {
			result = AttestationResult{
				Trusted:           false,
				RootKind:          AttestationRootUnknown,
				FailedAt:          "chain",
				Reason:            AttestationReasonParseFailed,
				Detail:            fmt.Sprintf("parser panic recovered: %v", r),
				RevocationStatus:  AttestationRevocationNotChecked,
				RevocationChecked: false,
			}
		}
	}()

	// 顺序就是判据文档里的 1..7 步。每一步失败都立刻返回，且都带上已经填好的审计字段。
	certs, rej := attestationChainCertificates(chain, &result)
	if rej != nil {
		return rej.apply(result)
	}
	if rej = attestationCheckChainLinks(certs); rej != nil {
		return rej.apply(result)
	}
	root, rej := attestationCheckChainRoot(certs)
	if rej != nil {
		return rej.apply(result)
	}
	// 链根指纹在锚判定**之前**算：设备身份在链的中间，与顶根是否被认可无关
	// （被拒的自签链同样有设备身份）。见 attestationDeviceIdentityFingerprint。
	result.RootFingerprint = attestationDeviceIdentityFingerprint(certs)
	if rej = attestationResolveRootAnchor(root, anchor, &result); rej != nil {
		return rej.apply(result)
	}
	kd, rej := attestationInterpretLeaf(certs[0], &result)
	if rej != nil {
		return rej.apply(result)
	}
	if rej = attestationCheckChallenge(kd, opts, &result); rej != nil {
		return rej.apply(result)
	}
	if rej = attestationCheckRevocation(certs[0], opts, &result); rej != nil {
		return rej.apply(result)
	}

	result.Trusted = true
	result.Detail = fmt.Sprintf("chain of %d verified under %s; security level %s, boot state %q",
		len(certs), result.RootKind, result.SecurityLevel, result.VerifiedBootState)
	if !result.RevocationChecked {
		result.Detail += "; revocation not checked"
	}
	return result
}

// attestationCheckChallenge 是重放检查：链里的挑战值必须逐字节等于本次采集签发的那个。
//
// 只有非 nil 的 ExpectedChallenge 才打开这项检查。没有挑战机制的调用方拿到
// ChallengeChecked=false，也就能看出「这条链是真的，但没绑到这次采集」。
func attestationCheckChallenge(kd *kaKeyDescription, opts AttestationOptions, result *AttestationResult) *attestationRejection {
	if opts.ExpectedChallenge == nil {
		return nil
	}
	result.ChallengeChecked = true
	if !bytes.Equal(kd.AttestationChallenge, opts.ExpectedChallenge) {
		return attestationReject(AttestationReasonChallengeMismatch, "challenge",
			fmt.Sprintf("challenge is %d byte(s) and does not match the %d byte(s) this capture issued",
				len(kd.AttestationChallenge), len(opts.ExpectedChallenge)))
	}
	result.ChallengeMatched = true
	return nil
}

// ---------------------------------------------------------------------------
// Name mapping
// ---------------------------------------------------------------------------

func attestationSecurityLevelName(v int64) string {
	switch v {
	case 0:
		return "SOFTWARE"
	case 1:
		return "TRUSTED_ENVIRONMENT"
	case 2:
		return "STRONG_BOX"
	}
	// Unknown levels are reported as-is rather than mapped to the nearest known one:
	// a level we do not recognise must not be presented as one we do.
	return fmt.Sprintf("UNKNOWN(%d)", v)
}

func attestationVerifiedBootStateName(v int64) string {
	switch v {
	case 0:
		return "VERIFIED"
	case 1:
		return "SELF_SIGNED"
	case 2:
		return "UNVERIFIED"
	case 3:
		return "FAILED"
	}
	return fmt.Sprintf("UNKNOWN(%d)", v)
}
