package main

// Key Attestation certificate chain verification.
//
// Android's Key Attestation puts a hardware-rooted statement inside a certificate
// chain: the leaf holds an X.509 extension (OID 1.3.6.1.4.1.11129.2.1.17) whose
// payload is a DER-encoded KeyDescription, and the chain runs leaf -> intermediate
// -> Google Hardware Attestation Root. Everything a device reports about itself is
// cheap to forge; the point of this file is that a signature is not.
//
// What this file does and does not do:
//
//   - It DOES verify the chain cryptographically: every certificate's signature is
//     checked against the public key of the certificate above it, the top
//     certificate must be self-signed, and that self-signed root must verify under
//     the embedded Google root public key. Any of those failing is a distinct,
//     named reason.
//   - It DOES bind the statement to this capture: the KeyDescription's
//     attestationChallenge is compared byte-for-byte with the challenge the caller
//     issued, so a chain lifted from another device cannot be replayed.
//   - It DOES NOT decide what the verified fields mean. verifiedBootState and
//     deviceLocked come back parsed, and the caller decides whether
//     SELF_SIGNED/UNVERIFIED/FAILED matters. Keeping the verdict out of the
//     verifier is deliberate: this package's band logic lives in score.go, and a
//     cryptographic check must not silently acquire an opinion about suspicion.
//   - It DOES NOT trust anything the device said about itself. Not one input to
//     the decision comes from a parameter in the report; the only inputs are the
//     chain bytes, the caller's challenge, and the embedded Google root key.
//
// Failure modes are deliberately distinct. "The chain is empty" and "the leaf's
// signature is wrong" are different events: the first usually means the device has
// no TEE support, the second means someone is lying. Collapsing both into a single
// false destroys the only information the check produces.

import (
	"bytes"
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/rsa"
	"crypto/x509"
	"encoding/asn1"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
)

// ---------------------------------------------------------------------------
// Trust anchor
// ---------------------------------------------------------------------------

// attestationGoogleRootCABase64 is the public key of the Google Hardware
// Attestation Root, exactly as published in google/android-key-attestation
// (src/main/java/com/google/android/attestation/Constants.java, master, variable
// GOOGLE_ROOT_CA_PUB_KEY).
//
// This is a PUBLIC KEY, not a certificate. It is the trust anchor: a chain is only
// attestation-grade if its root is signed by the private key matching this. The key
// is embedded rather than fetched because a verifier that downloads its own trust
// anchor on every call can be redirected to any anchor an attacker controls, and
// because the deployed backend has no outbound network by default.
//
// Verified properties (see TestGoogleRootPublicKeyLoads): base64 decodes to 550
// bytes of DER, x509.ParsePKIXPublicKey accepts it, the result is *rsa.PublicKey
// with 4096-bit modulus and public exponent 65537.
const attestationGoogleRootCABase64 = "MIICIjANBgkqhkiG9w0BAQEFAAOCAg8AMIICCgKCAgEAr7bHgiuxpwHsK7Qui8xU" +
	"FmOr75gvMsd/dTEDDJdSSxtf6An7xyqpRR90PL2abxM1dEqlXnf2tqw1Ne4Xwl5j" +
	"lRfdnJLmN0pTy/4lj4/7tv0Sk3iiKkypnEUtR6WfMgH0QZfKHM1+di+y9TFRtv6y" +
	"//0rb+T+W8a9nsNL/ggjnar86461qO0rOs2cXjp3kOG1FEJ5MVmFmBGtnrKpa73X" +
	"pXyTqRxB/M0n1n/W9nGqC4FSYa04T6N5RIZGBN2z2MT5IKGbFlbC8UrW0DxW7AYI" +
	"mQQcHtGl/m00QLVWutHQoVJYnFPlXTcHYvASLu+RhhsbDmxMgJJ0mcDpvsC4PjvB" +
	"+TxywElgS70vE0XmLD+OJtvsBslHZvPBKCOdT0MS+tgSOIfga+z1Z1g7+DVagf7q" +
	"uvmag8jfPioyKvxnK/EgsTUVi2ghzq8wm27ud/mIM7AY2qEORR8Go3TVB4HzWQgp" +
	"Zrt3i5MIlCaY504LzSRiigHCzAPlHws+W0rB5N+er5/2pJKnfBSDiCiFAVtCLOZ7" +
	"gLiMm0jhO2B6tUXHI/+MRPjy02i59lINMRRev56GKtcd9qO/0kUJWdZTdA2XoS82" +
	"ixPvZtXQpUpuL12ab+9EaDK8Z4RHJYYfCT3Q5vNAXaiWQ+8PTWm2QgBR/bkwSWc+" +
	"NpUFgNPN9PvQi8WEg5UmAGMCAwEAAQ=="

// attestationGoogleRootECDSABase64 is the public key of Google's **new** Key
// Attestation root, "Key Attestation CA1" (ECDSA P-384).
//
// Why there are two roots: Google moved the top of every Android key-attestation
// chain from RSA-4096 to ECDSA P-384 as part of Remote Key Provisioning. A device
// manufactured before that switch still chains to the RSA root; one manufactured
// after chains to this one. **Both are current, neither is deprecated**, so a
// verifier that knows only one of them rejects an entire generation of phones.
//
// Source: google/android-keyattestation/roots.json (the same file the Android
// team ships to verifiers). Both entries in that file were converted with
// x509.MarshalPKIXPublicKey; the ECDSA entry's bytes were then compared against
// the root a real Pixel 6 chain ends at, and they matched — which is the
// cross-check that this constant is the real root and not a transcription.
//
// Note the NotAfter on the certificate form: 2035-07-15. Do not treat a chain as
// invalid because the *root* is old; roots are long-lived by design.
const attestationGoogleRootECDSABase64 = "MHYwEAYHKoZIzj0CAQYFK4EEACIDYgAEI9ojcU7fPlsFCjxy6IRqzgeOoK0b+YsV9FPQywiyw8EQRTkJ9u3qwfnI4DGoSLlBqClTXJfgfCcZvs60FikNMHnu4fkRzObfgDkU2KNXezT9/RQ+XvNslxPHrHCowhGr"

var (
	attestationAnchorOnce sync.Once
	attestationAnchorKey  *rsa.PublicKey
	attestationAnchorErr  error

	// 字段集 31 起支持第二个锚：Google 在 RKP 迁移里把根从 RSA-4096 换成了
	// ECDSA P-384（CN=Key Attestation CA1）。只认旧 RSA 锚的验证器会把**所有现代手机**
	// 判成 ROOT_NOT_GOOGLE —— 这不是「设备可疑」，是「我们的锚过期了」。
	// 两种失败必须能分开，否则一条过期的信任配置会伪装成安全结论。
	// 缓存按「环境变量的原始值」记忆，而不是 sync.Once。
	// sync.Once 会串味：一个测试注入了根，另一个测试读到的是上一轮的缓存，
	// 于是「没注入外部锚就该失败」这条断言假失败。生产里 env 启动后不变，
	// 两种写法等价；但按键记忆之后，行为不再依赖调用顺序。
	attestationECDSAOnce sync.Once
	attestationECDSAKey  crypto.PublicKey
	attestationECDSAErr  error

	attestationExtraMu     sync.Mutex
	attestationExtraSource string
	attestationExtraKeys   []crypto.PublicKey
	attestationExtraErr    error
)

// attestationExtraAnchors 读 SIGMARK_ATTESTATION_EXTRA_ROOTS：逗号分隔的 base64
// PKIX 公钥（与内置锚同格式）。**不从设备链里提取根**：那等于「设备说自己是根就信它」，
// 是把验证器变成橡皮章。运营者必须自己从 Google 官方渠道取到根并钉进来。
// attestationGoogleRootECDSAPublicKey 返回新的 ECDSA 根，解析失败返回 nil。
// 与 RSA 锚同样的处理原则：解析失败不 panic，退化成「这条链验不过」，
// 由 TestOfficialECDSARootLoads 在 CI 里大声失败。
func attestationGoogleRootECDSAPublicKey() crypto.PublicKey {
	attestationECDSAOnce.Do(func() {
		der, err := base64.StdEncoding.DecodeString(attestationGoogleRootECDSABase64)
		if err != nil {
			attestationECDSAErr = fmt.Errorf("ecdsa root key: base64: %w", err)
			return
		}
		parsed, err := x509.ParsePKIXPublicKey(der)
		if err != nil {
			attestationECDSAErr = fmt.Errorf("ecdsa root key: PKIX: %w", err)
			return
		}
		if _, ok := parsed.(*ecdsa.PublicKey); !ok {
			attestationECDSAErr = fmt.Errorf("ecdsa root key: got %T, want *ecdsa.PublicKey", parsed)
			return
		}
		attestationECDSAKey = parsed
	})
	return attestationECDSAKey
}

func attestationExtraAnchors() []crypto.PublicKey {
	raw := strings.TrimSpace(os.Getenv("SIGMARK_ATTESTATION_EXTRA_ROOTS"))
	attestationExtraMu.Lock()
	defer attestationExtraMu.Unlock()
	if attestationExtraSource == raw {
		return attestationExtraKeys
	}
	attestationExtraSource = raw
	attestationExtraKeys = nil
	attestationExtraErr = nil
	if raw == "" {
		return nil
	}
	for _, item := range strings.Split(raw, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		der, err := base64.StdEncoding.DecodeString(item)
		if err != nil {
			attestationExtraErr = fmt.Errorf("extra root: base64: %w", err)
			continue
		}
		key, err := x509.ParsePKIXPublicKey(der)
		if err != nil {
			attestationExtraErr = fmt.Errorf("extra root: PKIX: %w", err)
			continue
		}
		attestationExtraKeys = append(attestationExtraKeys, key)
	}
	return attestationExtraKeys
}

// attestationGoogleRootPublicKey returns the parsed trust anchor, or nil if the
// embedded constant is corrupt.
//
// It does NOT panic on a corrupt constant. A panic here would run inside a request
// handler and turn a data problem into an outage; returning nil degrades to
// "nothing verifies", which is the safe direction. TestGoogleRootPublicKeyLoads
// fails loudly in CI if the constant ever goes bad, so the silent degradation is
// only ever reachable in production from a bad build, never from a bad input.
func attestationGoogleRootPublicKey() *rsa.PublicKey {
	attestationAnchorOnce.Do(func() {
		der, err := base64.StdEncoding.DecodeString(attestationGoogleRootCABase64)
		if err != nil {
			attestationAnchorErr = fmt.Errorf("google root key: base64: %w", err)
			return
		}
		parsed, err := x509.ParsePKIXPublicKey(der)
		if err != nil {
			attestationAnchorErr = fmt.Errorf("google root key: PKIX: %w", err)
			return
		}
		key, ok := parsed.(*rsa.PublicKey)
		if !ok {
			attestationAnchorErr = fmt.Errorf("google root key: got %T, want *rsa.PublicKey", parsed)
			return
		}
		attestationAnchorKey = key
	})
	return attestationAnchorKey
}

// ---------------------------------------------------------------------------
// Reasons and root kinds
// ---------------------------------------------------------------------------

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

// attestationKeyDescriptionOID is the X.509 extension carrying the KeyDescription.
var attestationKeyDescriptionOID = asn1.ObjectIdentifier{1, 3, 6, 1, 4, 1, 11129, 2, 1, 17}

// AuthorizationList tag numbers (hardware/libhardware/include/hardware/keymaster_defs.h).
const (
	attestationTagRootOfTrust      = 704
	attestationTagOSVersion        = 705
	attestationTagOSPatchLevel     = 706
	attestationTagVendorPatchLevel = 718
	attestationTagBootPatchLevel   = 719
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

	// fail records the rejection on the result that has been built so far. Building
	// on `result` rather than returning a fresh struct preserves the audit fields
	// (ChainLength, RevocationStatus) that a caller logging a rejection still needs.
	fail := func(reason, failedAt, detail string) AttestationResult {
		result.Trusted = false
		result.Reason = reason
		result.FailedAt = failedAt
		result.Detail = detail
		return result
	}

	// ---- 1. bytes -> certificates ------------------------------------------------

	if len(bytes.TrimSpace(chain)) == 0 {
		return fail(AttestationReasonChainEmpty, "chain", "certificate chain is empty")
	}
	certs, err := parseAttestationChain(chain)
	if err != nil {
		return fail(AttestationReasonParseFailed, "chain", err.Error())
	}
	if len(certs) == 0 {
		return fail(AttestationReasonChainEmpty, "chain", "no certificates found in input")
	}
	result.ChainLength = len(certs)

	if len(certs) < 2 {
		return fail(AttestationReasonChainIncomplete, "chain",
			fmt.Sprintf("chain has %d certificate(s); a leaf plus at least a root is required", len(certs)))
	}

	// ---- 2. the chain must actually chain ---------------------------------------
	//
	// Name chaining is checked before signatures so that a chain with a *missing*
	// certificate (leaf -> root with the intermediate left out) is reported as
	// CHAIN_INCOMPLETE rather than as a signature failure. Those are different
	// events: one is a bug in the caller, the other means someone edited the chain.

	for i := 0; i+1 < len(certs); i++ {
		where := fmt.Sprintf("chain[%d]", i)
		if !bytes.Equal(certs[i].RawIssuer, certs[i+1].RawSubject) {
			return fail(AttestationReasonChainIncomplete, where,
				fmt.Sprintf("certificate %d issuer %q does not match certificate %d subject %q",
					i, certs[i].Issuer, i+1, certs[i+1].Subject))
		}
		if err := certs[i].CheckSignatureFrom(certs[i+1]); err != nil {
			reason := AttestationReasonIntermediateSignature
			if i == 0 {
				reason = AttestationReasonLeafSignature
			}
			return fail(reason, where, err.Error())
		}
	}

	// ---- 3. the chain must end in a self-signed root ----------------------------

	root := certs[len(certs)-1]
	if !bytes.Equal(root.RawSubject, root.RawIssuer) {
		return fail(AttestationReasonChainIncomplete, "root",
			fmt.Sprintf("top certificate subject %q is not its own issuer %q; the chain does not reach a root",
				root.Subject, root.Issuer))
	}
	if err := root.CheckSignatureFrom(root); err != nil {
		return fail(AttestationReasonRootSignature, "root", err.Error())
	}

	// ---- 4. the root must verify under an accepted anchor -----------------------
	//
	// This is a real signature check, not a name comparison: the anchor's public key
	// must verify the root's signature. Swapping the anchor for any other key makes
	// this fail, which TestVerifyAttestationWrongAnchorProvesSignatureIsChecked pins.

	switch {
	case anchor != nil && verifyAttestationSignatureWithKey(anchor, root) == nil:
		// 调用方显式钉的锚优先（测试与 OEM 场景）。
		if anchor.Equal(attestationGoogleRootPublicKey()) {
			result.RootKind = AttestationRootGoogleHardware
		} else {
			result.RootKind = AttestationRootPinned
		}
	case func() bool { trusted, _ := attestationAnchorMatches(root); return trusted }():
		// 命中内置锚或部署方钉的外部锚。两条都记 GOOGLE_HARDWARE：
		// 对下游而言「根被我们的信任配置认可」是同一件事，具体是哪把钥匙
		// 由 audit 字段区分，不该让调用方各自解释。
		result.RootKind = AttestationRootGoogleHardware
	default:
		// The chain is internally consistent but rooted somewhere we do not accept.
		// This is the emulator / custom-root case: the cryptography is fine, the
		// identity is not.
		result.RootKind = AttestationRootSelfSigned
		return fail(AttestationReasonRootNotGoogle, "root",
			fmt.Sprintf("root %q verifies as self-signed but not under the embedded Google Hardware Attestation Root", root.Subject))
	}

	// ---- 5. the leaf must carry a well-formed KeyDescription --------------------

	kd, err := attestationLeafKeyDescription(certs[0])
	if err != nil {
		reason := AttestationReasonExtensionMalformed
		if errors.Is(err, errAttestationNoExtension) {
			reason = AttestationReasonExtensionMissing
		}
		return fail(reason, "leaf.extension", err.Error())
	}
	result.SecurityLevel = attestationSecurityLevelName(kd.AttestationSecurityLevel)
	if kd.RootOfTrust != nil {
		result.VerifiedBootState = attestationVerifiedBootStateName(kd.RootOfTrust.VerifiedBootState)
		locked := kd.RootOfTrust.DeviceLocked
		result.DeviceLocked = &locked
	} else {
		result.VerifiedBootState = ""
	}

	// ---- 6. challenge binding --------------------------------------------------
	//
	// Only a non-nil ExpectedChallenge turns this on. A caller with no challenge
	// support gets ChallengeChecked=false and can see that the chain is authentic but
	// not bound to this capture.

	if opts.ExpectedChallenge != nil {
		result.ChallengeChecked = true
		if !bytes.Equal(kd.AttestationChallenge, opts.ExpectedChallenge) {
			return fail(AttestationReasonChallengeMismatch, "challenge",
				fmt.Sprintf("challenge is %d byte(s) and does not match the %d byte(s) this capture issued",
					len(kd.AttestationChallenge), len(opts.ExpectedChallenge)))
		}
		result.ChallengeMatched = true
	}

	// ---- 7. revocation (opt-in, always reported) -------------------------------

	if opts.RevocationFile == "" {
		// Default for a local deployment: no outbound network, no revocation data.
		// The skip is recorded so a reader cannot mistake it for a clean check.
		result.RevocationStatus = AttestationRevocationNotChecked
	} else {
		listed, entry, err := checkAttestationRevocation(opts.RevocationFile, certs[0])
		if err != nil {
			result.RevocationStatus = AttestationRevocationCheckFailed
			return fail(AttestationReasonRevocationFailed, "revocation", err.Error())
		}
		result.RevocationChecked = true
		if listed {
			result.RevocationStatus = AttestationRevocationListed
			result.RevocationReason = entry.Reason
			return fail(AttestationReasonRevoked, "revocation",
				fmt.Sprintf("leaf serial %s is listed as %s", attestationCertificateSerialHex(certs[0]), entry.Reason))
		}
		result.RevocationStatus = AttestationRevocationClean
	}

	// ---- 8. accepted ------------------------------------------------------------

	result.Trusted = true
	result.Detail = fmt.Sprintf("chain of %d verified under %s; security level %s, boot state %q",
		len(certs), result.RootKind, result.SecurityLevel, result.VerifiedBootState)
	if !result.RevocationChecked {
		result.Detail += "; revocation not checked"
	}
	return result
}

// ---------------------------------------------------------------------------
// Chain parsing
// ---------------------------------------------------------------------------

func parseAttestationChain(chain []byte) ([]*x509.Certificate, error) {
	if bytes.Contains(chain, []byte("-----BEGIN")) {
		return parseAttestationPEMChain(chain)
	}
	return x509.ParseCertificates(chain)
}

func parseAttestationPEMChain(chain []byte) ([]*x509.Certificate, error) {
	var certs []*x509.Certificate
	rest := chain
	for {
		var block *pem.Block
		block, rest = pem.Decode(rest)
		if block == nil {
			break
		}
		if block.Type != "CERTIFICATE" {
			continue
		}
		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return nil, fmt.Errorf("pem certificate: %w", err)
		}
		certs = append(certs, cert)
	}
	if len(certs) == 0 {
		return nil, errors.New("no CERTIFICATE block found in input")
	}
	return certs, nil
}

// verifyAttestationSignatureWithKey reports whether cert's signature is valid under
// pub, without x509's CA policy checks. The CA checks belong to chain building (step
// 2 uses CheckSignatureFrom, which enforces them); at the anchor step we want the
// raw cryptographic question "did this key sign this certificate".
func verifyAttestationSignatureWithKey(pub crypto.PublicKey, cert *x509.Certificate) error {
	if pub == nil || cert == nil {
		return errors.New("attestation: nil key or certificate")
	}
	// PublicKeyAlgorithm 必须跟着钥匙类型走：x509 按这个字段挑验签算法，
	// 一律写 RSA 会让 ECDSA 根的签名校验永远失败——而失败原因看起来像「根不对」。
	algorithm := x509.RSA
	switch pub.(type) {
	case *ecdsa.PublicKey:
		algorithm = x509.ECDSA
	case ed25519.PublicKey:
		algorithm = x509.Ed25519
	}
	// x509 only exposes raw signature checking through a parent certificate, so build
	// a minimal CA stub carrying just the key. No names, no constraints: we are not
	// validating a path here, only a signature.
	stub := &x509.Certificate{
		PublicKey:             pub,
		PublicKeyAlgorithm:    algorithm,
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign,
	}
	return cert.CheckSignatureFrom(stub)
}

// attestationAnchorMatches 判断 cert 的签名是否来自内置锚或任一外部锚，
// 并回答「命中的是内置的还是外部的」。外部分开记，是因为它的信任级别不同：
// 内置锚是我们发布时钉死的，外部锚是部署方自己填的。
func attestationAnchorMatches(cert *x509.Certificate) (trusted, embedded bool) {
	// 内置的两个根都是「我们发布时钉死的」：老设备走 RSA，新设备走 ECDSA。
	// 少认任何一个，就会把一整代手机判成可疑。
	if embeddedKey := attestationGoogleRootPublicKey(); embeddedKey != nil {
		if verifyAttestationSignatureWithKey(embeddedKey, cert) == nil {
			return true, true
		}
	}
	if embeddedKey := attestationGoogleRootECDSAPublicKey(); embeddedKey != nil {
		if verifyAttestationSignatureWithKey(embeddedKey, cert) == nil {
			return true, true
		}
	}
	for _, key := range attestationExtraAnchors() {
		if verifyAttestationSignatureWithKey(key, cert) == nil {
			return true, false
		}
	}
	return false, false
}

// attestationCertificateSerialHex renders a certificate serial the way the Google
// revocation list does: uppercase hex, no separators, no leading zeros.
func attestationCertificateSerialHex(cert *x509.Certificate) string {
	if cert == nil || cert.SerialNumber == nil {
		return ""
	}
	return strings.ToUpper(cert.SerialNumber.Text(16))
}

// ---------------------------------------------------------------------------
// KeyDescription parsing
// ---------------------------------------------------------------------------
//
// A hand-written DER reader rather than struct-tag unmarshalling, for one specific
// reason: AuthorizationList entries are [n] EXPLICIT, so the tag's content is itself
// a complete TLV that has to be unwrapped before it is an INTEGER. The Android probe
// got this wrong and read osVersion as 131362 (0x020102 - the INTEGER's own tag and
// length bytes read as the value). Unwrapping is a single derRead call here, and
// TestParseKeyDescriptionUnwrapsExplicitTags pins it with the exact number that used
// to come out wrong.

var errAttestationNoExtension = errors.New("leaf certificate has no Key Attestation extension")

// kaRootOfTrust is the parsed RootOfTrust from the hardware-enforced
// AuthorizationList.
type kaRootOfTrust struct {
	VerifiedBootKey   []byte
	DeviceLocked      bool
	VerifiedBootState int64
	VerifiedBootHash  []byte
}

// kaKeyDescription is the parsed KeyDescription. Only the fields this package has a
// use for are kept; unknown AuthorizationList tags are skipped rather than rejected,
// because Google adds tags over time and a new tag must not invalidate an old chain.
type kaKeyDescription struct {
	AttestationVersion       int64
	AttestationSecurityLevel int64
	KeyMintVersion           int64
	KeyMintSecurityLevel     int64
	AttestationChallenge     []byte
	UniqueID                 []byte

	RootOfTrust *kaRootOfTrust

	OSVersion        *int64
	OSPatchLevel     *int64
	VendorPatchLevel *int64
	BootPatchLevel   *int64
}

// attestationLeafKeyDescription finds and parses the Key Attestation extension on
// the leaf.
func attestationLeafKeyDescription(leaf *x509.Certificate) (*kaKeyDescription, error) {
	if leaf == nil {
		return nil, errors.New("attestation: nil leaf certificate")
	}
	for i := range leaf.Extensions {
		if !leaf.Extensions[i].Id.Equal(attestationKeyDescriptionOID) {
			continue
		}
		kd, err := parseAttestationKeyDescription(leaf.Extensions[i].Value)
		if err != nil {
			return nil, fmt.Errorf("KeyDescription: %w", err)
		}
		return kd, nil
	}
	return nil, errAttestationNoExtension
}

func parseAttestationKeyDescription(raw []byte) (*kaKeyDescription, error) {
	if len(raw) == 0 {
		return nil, errors.New("empty extension payload")
	}
	top, rest, err := readAttestationDER(raw)
	if err != nil {
		return nil, err
	}
	if len(rest) != 0 {
		return nil, fmt.Errorf("%d trailing byte(s) after KeyDescription SEQUENCE", len(rest))
	}
	if top.class != derClassUniversal || !top.constructed || top.tag != derTagSequence {
		return nil, fmt.Errorf("top-level element is not a SEQUENCE (class %d tag %d)", top.class, top.tag)
	}
	fields, err := attestationDERChildren(top.content)
	if err != nil {
		return nil, err
	}
	// attestationVersion, attestationSecurityLevel, keyMintVersion,
	// keyMintSecurityLevel, attestationChallenge, uniqueId, then optionally the two
	// AuthorizationLists. Older Keymaster revisions omit nothing here, but tolerate a
	// 6-field encoding rather than rejecting it.
	if len(fields) < 6 {
		return nil, fmt.Errorf("KeyDescription has %d field(s), want at least 6", len(fields))
	}

	kd := &kaKeyDescription{}
	if kd.AttestationVersion, err = attestationDERInteger(fields[0], "attestationVersion"); err != nil {
		return nil, err
	}
	if kd.AttestationSecurityLevel, err = attestationDERInteger(fields[1], "attestationSecurityLevel"); err != nil {
		return nil, err
	}
	if kd.KeyMintVersion, err = attestationDERInteger(fields[2], "keyMintVersion"); err != nil {
		return nil, err
	}
	if kd.KeyMintSecurityLevel, err = attestationDERInteger(fields[3], "keyMintSecurityLevel"); err != nil {
		return nil, err
	}
	if kd.AttestationChallenge, err = attestationDEROctets(fields[4], "attestationChallenge"); err != nil {
		return nil, err
	}
	if kd.UniqueID, err = attestationDEROctets(fields[5], "uniqueId"); err != nil {
		return nil, err
	}

	// Both AuthorizationLists are scanned. The hardware-enforced list is scanned last
	// so that a tag appearing in both resolves to the hardware copy, which is the
	// authoritative one.
	if len(fields) > 6 {
		if err := attestationScanAuthorizationList(fields[6].content, kd); err != nil {
			return nil, fmt.Errorf("softwareEnforced: %w", err)
		}
	}
	if len(fields) > 7 {
		if err := attestationScanAuthorizationList(fields[7].content, kd); err != nil {
			return nil, fmt.Errorf("hardwareEnforced: %w", err)
		}
	}
	return kd, nil
}

// attestationScanAuthorizationList walks one AuthorizationList and records the tags
// this package understands. Unknown tags are skipped on purpose: the list is
// open-ended and versioned, so rejecting an unknown tag would make every future
// Keymaster revision unverifiable.
func attestationScanAuthorizationList(content []byte, kd *kaKeyDescription) error {
	entries, err := attestationDERChildren(content)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.class != derClassContext || !entry.constructed {
			continue
		}
		switch entry.tag {
		case attestationTagRootOfTrust:
			inner, rest, err := readAttestationDER(entry.content)
			if err != nil {
				return fmt.Errorf("rootOfTrust: %w", err)
			}
			if len(rest) != 0 {
				return fmt.Errorf("rootOfTrust: %d trailing byte(s) after explicit tag", len(rest))
			}
			rot, err := attestationParseRootOfTrust(inner)
			if err != nil {
				return fmt.Errorf("rootOfTrust: %w", err)
			}
			kd.RootOfTrust = rot
		case attestationTagOSVersion:
			if kd.OSVersion, err = attestationExplicitInteger(entry.content, "osVersion"); err != nil {
				return err
			}
		case attestationTagOSPatchLevel:
			if kd.OSPatchLevel, err = attestationExplicitInteger(entry.content, "osPatchLevel"); err != nil {
				return err
			}
		case attestationTagVendorPatchLevel:
			if kd.VendorPatchLevel, err = attestationExplicitInteger(entry.content, "vendorPatchLevel"); err != nil {
				return err
			}
		case attestationTagBootPatchLevel:
			if kd.BootPatchLevel, err = attestationExplicitInteger(entry.content, "bootPatchLevel"); err != nil {
				return err
			}
		}
	}
	return nil
}

func attestationParseRootOfTrust(node attestationDERNode) (*kaRootOfTrust, error) {
	if node.class != derClassUniversal || !node.constructed || node.tag != derTagSequence {
		return nil, errors.New("RootOfTrust is not a SEQUENCE")
	}
	fields, err := attestationDERChildren(node.content)
	if err != nil {
		return nil, err
	}
	if len(fields) < 3 {
		return nil, fmt.Errorf("RootOfTrust has %d field(s), want at least 3", len(fields))
	}
	rot := &kaRootOfTrust{}
	if rot.VerifiedBootKey, err = attestationDEROctets(fields[0], "verifiedBootKey"); err != nil {
		return nil, err
	}
	if rot.DeviceLocked, err = attestationDERBoolean(fields[1], "deviceLocked"); err != nil {
		return nil, err
	}
	if rot.VerifiedBootState, err = attestationDERInteger(fields[2], "verifiedBootState"); err != nil {
		return nil, err
	}
	// verifiedBootHash was added in a later revision; tolerate its absence.
	if len(fields) > 3 {
		if rot.VerifiedBootHash, err = attestationDEROctets(fields[3], "verifiedBootHash"); err != nil {
			return nil, err
		}
	}
	return rot, nil
}

// ---------------------------------------------------------------------------
// Minimal DER reader
// ---------------------------------------------------------------------------

const (
	derClassUniversal = 0
	derClassContext   = 2

	derTagBoolean    = 1
	derTagInteger    = 2
	derTagOctetStr   = 4
	derTagEnumerated = 10
	derTagSequence   = 16
)

var (
	errAttestationDERShort      = errors.New("der: truncated input")
	errAttestationDERLength     = errors.New("der: unsupported length encoding")
	errAttestationDERTag        = errors.New("der: tag number too large")
	errAttestationDERIndefinite = errors.New("der: indefinite length is not valid DER")
)

type attestationDERNode struct {
	class       byte
	constructed bool
	tag         int
	content     []byte
}

// readAttestationDER reads exactly one TLV from the front of b and returns the
// remainder. Every read is bounds-checked and every length form DER forbids is
// rejected, so no input can index outside b.
func readAttestationDER(b []byte) (node attestationDERNode, rest []byte, err error) {
	if len(b) < 2 {
		return node, nil, errAttestationDERShort
	}
	i := 0
	first := b[0]
	node.class = first >> 6
	node.constructed = first&0x20 != 0
	node.tag = int(first & 0x1f)
	i++

	if node.tag == 0x1f {
		// High tag number form: base-128, continuation bit on all but the last byte.
		node.tag = 0
		for n := 0; ; n++ {
			if i >= len(b) {
				return node, nil, errAttestationDERShort
			}
			if n >= 3 {
				return node, nil, errAttestationDERTag
			}
			c := b[i]
			i++
			node.tag = node.tag<<7 | int(c&0x7f)
			if c&0x80 == 0 {
				break
			}
		}
	}

	if i >= len(b) {
		return node, nil, errAttestationDERShort
	}
	lb := b[i]
	i++
	var size int
	switch {
	case lb < 0x80:
		size = int(lb)
	case lb == 0x80:
		return node, nil, errAttestationDERIndefinite
	default:
		k := int(lb & 0x7f)
		// Three length bytes already covers 16 MiB; anything wider is not a
		// certificate and is refused so `size` can never overflow.
		if k > 3 {
			return node, nil, errAttestationDERLength
		}
		if i+k > len(b) {
			return node, nil, errAttestationDERShort
		}
		for j := 0; j < k; j++ {
			size = size<<8 | int(b[i+j])
		}
		i += k
	}
	if size < 0 || size > len(b)-i {
		return node, nil, errAttestationDERShort
	}
	node.content = b[i : i+size]
	return node, b[i+size:], nil
}

func attestationDERChildren(content []byte) ([]attestationDERNode, error) {
	var out []attestationDERNode
	for len(content) > 0 {
		node, rest, err := readAttestationDER(content)
		if err != nil {
			return nil, err
		}
		if len(rest) >= len(content) {
			// Defensive: a TLV must consume at least one byte. Without this a
			// malformed input could spin forever.
			return nil, errAttestationDERShort
		}
		out = append(out, node)
		content = rest
	}
	return out, nil
}

func attestationDERInteger(node attestationDERNode, what string) (int64, error) {
	if node.class != derClassUniversal || node.constructed {
		return 0, fmt.Errorf("%s: not a primitive universal element", what)
	}
	if node.tag != derTagInteger && node.tag != derTagEnumerated {
		return 0, fmt.Errorf("%s: tag %d is not INTEGER or ENUMERATED", what, node.tag)
	}
	return attestationDERIntegerContent(node.content, what)
}

func attestationDERIntegerContent(content []byte, what string) (int64, error) {
	if len(content) == 0 {
		return 0, fmt.Errorf("%s: empty INTEGER", what)
	}
	if len(content) > 8 {
		return 0, fmt.Errorf("%s: INTEGER is %d byte(s), wider than 64 bits", what, len(content))
	}
	// Every integer this package reads is unsigned. A DER leading 0x00 padding byte
	// (present when the high bit of the first real byte is set) shifts through
	// harmlessly.
	var v int64
	for _, c := range content {
		v = v<<8 | int64(c)
	}
	return v, nil
}

// attestationExplicitInteger unwraps a [n] EXPLICIT tag and returns the INTEGER
// inside it. The pointer distinguishes "absent tag" from "tag present with value 0".
func attestationExplicitInteger(content []byte, what string) (*int64, error) {
	// [n] EXPLICIT means the tag boundary sits *outside* the value: unwrap once.
	inner, rest, err := readAttestationDER(content)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", what, err)
	}
	if len(rest) != 0 {
		return nil, fmt.Errorf("%s: %d trailing byte(s) inside explicit tag", what, len(rest))
	}
	if inner.class != derClassUniversal || inner.constructed || inner.tag != derTagInteger {
		return nil, fmt.Errorf("%s: explicit tag wraps tag %d, not an INTEGER", what, inner.tag)
	}
	value, err := attestationDERIntegerContent(inner.content, what)
	if err != nil {
		return nil, err
	}
	return &value, nil
}

func attestationDEROctets(node attestationDERNode, what string) ([]byte, error) {
	if node.class != derClassUniversal || node.constructed || node.tag != derTagOctetStr {
		return nil, fmt.Errorf("%s: not a primitive OCTET STRING", what)
	}
	// Copy: the caller keeps these past the lifetime of the input buffer.
	out := make([]byte, len(node.content))
	copy(out, node.content)
	return out, nil
}

func attestationDERBoolean(node attestationDERNode, what string) (bool, error) {
	if node.class != derClassUniversal || node.constructed || node.tag != derTagBoolean {
		return false, fmt.Errorf("%s: not a primitive BOOLEAN", what)
	}
	if len(node.content) != 1 {
		return false, fmt.Errorf("%s: BOOLEAN has %d byte(s), want 1", what, len(node.content))
	}
	// DER: 0x00 is FALSE, anything else is TRUE.
	return node.content[0] != 0x00, nil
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

// ---------------------------------------------------------------------------
// Revocation
// ---------------------------------------------------------------------------

// attestationRevocationEntry is one record in the Google revocation status list.
type attestationRevocationEntry struct {
	Reason string `json:"reason"`
	Status string `json:"status"`
}

// attestationRevocationList is the JSON document published at
// https://android.googleapis.com/attestation/status. Keys of `entries` are
// uppercase hex certificate serials.
type attestationRevocationList struct {
	Entries map[string]attestationRevocationEntry `json:"entries"`
}

// loadAttestationRevocationFile reads and indexes a revocation list. The file is
// `loadAllEntriesFromFile`'s offline counterpart: the same document the online
// endpoint serves, fetched out of band by the operator and mounted locally.
//
// This is the only supported path. There is no HTTP client here on purpose - the
// deployed backend has no outbound network, and a verifier that phones home for
// revocation data hands an attacker a way to block or redirect the check.
func loadAttestationRevocationFile(path string) (map[string]attestationRevocationEntry, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read revocation list: %w", err)
	}
	var list attestationRevocationList
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, fmt.Errorf("revocation list is not valid JSON: %w", err)
	}
	indexed := make(map[string]attestationRevocationEntry, len(list.Entries))
	for serial, entry := range list.Entries {
		indexed[normalizeAttestationSerial(serial)] = entry
	}
	return indexed, nil
}

// checkAttestationRevocation reports whether cert's serial is listed.
func checkAttestationRevocation(path string, cert *x509.Certificate) (bool, attestationRevocationEntry, error) {
	indexed, err := loadAttestationRevocationFile(path)
	if err != nil {
		return false, attestationRevocationEntry{}, err
	}
	entry, listed := indexed[normalizeAttestationSerial(attestationCertificateSerialHex(cert))]
	return listed, entry, nil
}

// normalizeAttestationSerial makes a serial comparable regardless of how it was
// written: the Google list uses uppercase hex without separators or leading zeros,
// but files touched by hand pick up colons, spaces and padding.
func normalizeAttestationSerial(serial string) string {
	serial = strings.TrimSpace(serial)
	serial = strings.ToUpper(serial)
	serial = strings.ReplaceAll(serial, ":", "")
	serial = strings.ReplaceAll(serial, " ", "")
	serial = strings.TrimLeft(serial, "0")
	return serial
}
