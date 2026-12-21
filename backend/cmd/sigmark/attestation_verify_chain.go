package main

// 本文件管**链的密码学**：字节怎么变成证书、证书之间能不能串起来、顶端能不能
// 验在某把被认可的钥匙下、以及（可选的）吊销名单。
//
// 为什么和入口分开：这里每一行都在做密码学判断，而入口那 40 行在做流程控制。
// 混在一起时，读的人分不清「这一步是在验签，还是在决定要不要验」。
// 分开之后，attestation_verify_chain.go 的每个函数都可以单独喂输入做对照实验
// （换锚必失败、错一级签名必失败），不需要经过完整 pipeline。
//
// 信任锚的**字节**不在这个文件里（见 attestation_roots_data.go）：那段数据要按
// 「换锚」的流程单独评审，和这里的加载逻辑不是同一件事。

import (
	"bytes"
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
)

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

// attestationExtraAnchors 读 SIGMARK_ATTESTATION_EXTRA_ROOTS：逗号分隔的 base64
// PKIX 公钥（与内置锚同格式）。**不从设备链里提取根**：那等于「设备说自己是根就信它」，
// 是把验证器变成橡皮章。运营者必须自己从 Google 官方渠道取到根并钉进来。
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
// 分阶段判据
// ---------------------------------------------------------------------------
//
// 每个阶段返回 *attestationRejection（nil 表示这一关过了），由入口按序调用。
// 之所以按「阶段」而不是按「文件里的先后」拆：这四个阶段对应四种不同的失败含义，
// 而「空链」「断链」「根不对」混淆在一起的时候，唯一的真相就丢了。

// attestationChainCertificates 是第 1 步：字节 -> 证书，并记下链长。
func attestationChainCertificates(chain []byte, result *AttestationResult) ([]*x509.Certificate, *attestationRejection) {
	if len(bytes.TrimSpace(chain)) == 0 {
		return nil, attestationReject(AttestationReasonChainEmpty, "chain", "certificate chain is empty")
	}
	certs, err := parseAttestationChain(chain)
	if err != nil {
		return nil, attestationReject(AttestationReasonParseFailed, "chain", err.Error())
	}
	if len(certs) == 0 {
		return nil, attestationReject(AttestationReasonChainEmpty, "chain", "no certificates found in input")
	}
	result.ChainLength = len(certs)
	if len(certs) < 2 {
		return nil, attestationReject(AttestationReasonChainIncomplete, "chain",
			fmt.Sprintf("chain has %d certificate(s); a leaf plus at least a root is required", len(certs)))
	}
	return certs, nil
}

// attestationCheckChainLinks 是第 2 步：名字链 + 逐级签名。
//
// Name chaining is checked before signatures so that a chain with a *missing*
// certificate (leaf -> root with the intermediate left out) is reported as
// CHAIN_INCOMPLETE rather than as a signature failure. Those are different
// events: one is a bug in the caller, the other means someone edited the chain.
func attestationCheckChainLinks(certs []*x509.Certificate) *attestationRejection {
	for i := 0; i+1 < len(certs); i++ {
		where := fmt.Sprintf("chain[%d]", i)
		if !bytes.Equal(certs[i].RawIssuer, certs[i+1].RawSubject) {
			return attestationReject(AttestationReasonChainIncomplete, where,
				fmt.Sprintf("certificate %d issuer %q does not match certificate %d subject %q",
					i, certs[i].Issuer, i+1, certs[i+1].Subject))
		}
		if err := certs[i].CheckSignatureFrom(certs[i+1]); err != nil {
			reason := AttestationReasonIntermediateSignature
			if i == 0 {
				reason = AttestationReasonLeafSignature
			}
			return attestationReject(reason, where, err.Error())
		}
	}
	return nil
}

// attestationCheckChainRoot 是第 3 步：顶端必须是一个自签根。
func attestationCheckChainRoot(certs []*x509.Certificate) (*x509.Certificate, *attestationRejection) {
	root := certs[len(certs)-1]
	if !bytes.Equal(root.RawSubject, root.RawIssuer) {
		return nil, attestationReject(AttestationReasonChainIncomplete, "root",
			fmt.Sprintf("top certificate subject %q is not its own issuer %q; the chain does not reach a root",
				root.Subject, root.Issuer))
	}
	if err := root.CheckSignatureFrom(root); err != nil {
		return nil, attestationReject(AttestationReasonRootSignature, "root", err.Error())
	}
	return root, nil
}

// attestationDeviceIdentityFingerprint 从链顶往下走，跳过 Google 共享 CA，
// 第一个非共享证书就是这台设备的置备身份——它的 RawSubject（DER 编码的 subject DN）
// 的 sha256 前 16 位 hex 即链根指纹。
//
// ## 为什么不是顶根
//
// 顶根是 Google 的（Key Attestation CA1 / Google Hardware Attestation Root），
// **所有**通过验签的链都抓在同一个顶根下——拿顶根当设备指纹，等于给全舰队发了
// 同一张身份证，跨资产检查会翻成一团。真正的设备身份在中间：5 证书链里是
// `CN=<32hex>,O=TEE` 的设备 TEE 中间证书（fab2f4ed / 912c3f51），4 证书链里
// SERIALNUMBER 根 f92009e8 本身就是顶（没有 Google 共享段可跳）。
//
// ## 为什么用 RawSubject 而不是 Raw
//
// 4 证书链的根证书（SERIALNUMBER=f92009e8）会被**重签**：同一把密钥、同一个
// subject DN，但 notBefore/notAfter 不同（每份报告现签），所以 DER 字节不同。
// sha256(Raw) 在两份报告之间会漂，sha256(RawSubject) 不会——subject DN 是
// 设备根密钥的名字，重签不改它。5 证书链的 certs[1]（O=TEE 设备根）DER 本身
// 就稳定（同一份中间证书），但用 RawSubject 对两种链形状一致。
//
// ## 共享段的判定
//
// Google 公开中间证书只有三个 CN：Droid CA2 / Droid CA3 / Key Attestation CA1。
// 加上 O=Google 的组织名双保险，避免名字碰巧撞上。
func attestationDeviceIdentityFingerprint(certs []*x509.Certificate) string {
	for i := len(certs) - 1; i >= 1; i-- {
		if !attestationIsGoogleSharedCert(certs[i]) {
			sum := sha256.Sum256(certs[i].RawSubject)
			return hex.EncodeToString(sum[:])[:16]
		}
	}
	// 整条链都是共享段（2 证书链：叶 + Google 根，模拟器形状）——退回到根本身。
	// 模拟器的链就是它的身份，共享也共享得诚实。
	sum := sha256.Sum256(certs[len(certs)-1].RawSubject)
	return hex.EncodeToString(sum[:])[:16]
}

func attestationIsGoogleSharedCert(cert *x509.Certificate) bool {
	// 设备 TEE 中间证书挂 O=TEE；Google 自家 CA 挂 O=Google LLC。组织名是 CA rotation
	// 的兜底——Google 换一个新 CN（Droid CA4 之类）也逃不掉，CN 名单退居双保险。
	// 2026-12-21 链级取证：39a60d64 五条链 cert[1]=CN=56cc01ca…,O=TEE（设备身份），
	// cert[2..4]=Droid CA3/CA2/Key Attestation CA1（O=Google LLC，共享段）。
	if strings.Contains(cert.Subject.String(), "O=Google LLC") {
		return true
	}
	switch cert.Subject.CommonName {
	case "Droid CA2", "Droid CA3", "Key Attestation CA1":
		return strings.Contains(cert.Subject.String(), "Google")
	}
	return false
}

// attestationResolveRootAnchor 是第 4 步：根的签名必须验在一把被认可的钥匙下。
//
// This is a real signature check, not a name comparison: the anchor's public key
// must verify the root's signature. Swapping the anchor for any other key makes
// this fail, which TestVerifyAttestationWrongAnchorProvesSignatureIsChecked pins.
func attestationResolveRootAnchor(root *x509.Certificate, anchor *rsa.PublicKey, result *AttestationResult) *attestationRejection {
	switch {
	case anchor != nil && verifyAttestationSignatureWithKey(anchor, root) == nil:
		// 调用方显式钉的锚优先（测试与 OEM 场景）。
		if anchor.Equal(attestationGoogleRootPublicKey()) {
			result.RootKind = AttestationRootGoogleHardware
		} else {
			result.RootKind = AttestationRootPinned
		}
	case attestationAnchorMatchesRoot(root):
		// 命中内置锚或部署方钉的外部锚。两条都记 GOOGLE_HARDWARE：
		// 对下游而言「根被我们的信任配置认可」是同一件事，具体是哪把钥匙
		// 由 audit 字段区分，不该让调用方各自解释。
		result.RootKind = AttestationRootGoogleHardware
	default:
		// The chain is internally consistent but rooted somewhere we do not accept.
		// This is the emulator / custom-root case: the cryptography is fine, the
		// identity is not.
		result.RootKind = AttestationRootSelfSigned
		return attestationReject(AttestationReasonRootNotGoogle, "root",
			fmt.Sprintf("root %q verifies as self-signed but not under the embedded Google Hardware Attestation Root", root.Subject))
	}
	return nil
}

// attestationAnchorMatchesRoot 只回答「根是否被内置锚或外部锚认可」，丢掉
// attestationAnchorMatches 的第二个返回值：编排层不需要区分是哪一把钥匙。
func attestationAnchorMatchesRoot(root *x509.Certificate) bool {
	trusted, _ := attestationAnchorMatches(root)
	return trusted
}

// attestationCheckRevocation 是第 7 步：可选，但「没查」与「查过且干净」必须可区分。
func attestationCheckRevocation(leaf *x509.Certificate, opts AttestationOptions, result *AttestationResult) *attestationRejection {
	if opts.RevocationFile == "" {
		// Default for a local deployment: no outbound network, no revocation data.
		// The skip is recorded so a reader cannot mistake it for a clean check.
		result.RevocationStatus = AttestationRevocationNotChecked
		return nil
	}
	listed, entry, err := checkAttestationRevocation(opts.RevocationFile, leaf)
	if err != nil {
		result.RevocationStatus = AttestationRevocationCheckFailed
		return attestationReject(AttestationReasonRevocationFailed, "revocation", err.Error())
	}
	result.RevocationChecked = true
	if listed {
		result.RevocationStatus = AttestationRevocationListed
		result.RevocationReason = entry.Reason
		return attestationReject(AttestationReasonRevoked, "revocation",
			fmt.Sprintf("leaf serial %s is listed as %s", attestationCertificateSerialHex(leaf), entry.Reason))
	}
	result.RevocationStatus = AttestationRevocationClean
	return nil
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
