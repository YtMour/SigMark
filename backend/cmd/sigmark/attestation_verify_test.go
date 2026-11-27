package main

// Tests for attestation_verify.go.
//
// Everything here is local: the chains are generated with crypto/x509 at test
// time, no certificate is fetched and no revocation endpoint is contacted. The one
// remote thing in this file is the embedded Google root public key, and the only
// thing asserted about it is that it parses to the properties the task requires
// (550 DER bytes, RSA 4096, E=65537).
//
// The single most important test here is
// TestVerifyAttestationWrongAnchorProvesSignatureIsChecked: it proves the signature
// check is load-bearing by verifying the *same* certificate under two different
// public keys and requiring one to pass and the other to fail. Commenting out the
// verification call is caught by mutation; so is verifying with the wrong key.

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// ---------------------------------------------------------------------------
// DER encoders
// ---------------------------------------------------------------------------
//
// Hand-rolled so the fixtures encode exactly the bytes a real device emits,
// including the [n] EXPLICIT wrapping that the App probe got wrong. Using
// encoding/asn1 struct tags here would hide the very layer under test.

func kaTestLength(n int) []byte {
	if n < 0x80 {
		return []byte{byte(n)}
	}
	var body []byte
	for v := n; v > 0; v >>= 8 {
		body = append([]byte{byte(v)}, body...)
	}
	return append([]byte{0x80 | byte(len(body))}, body...)
}

func kaTestTLV(class byte, constructed bool, tag int, content []byte) []byte {
	first := class << 6
	if constructed {
		first |= 0x20
	}
	if tag < 31 {
		first |= byte(tag)
	} else {
		first |= 0x1f
	}
	out := []byte{first}
	if tag >= 31 {
		var groups []byte
		for v := tag; ; v >>= 7 {
			groups = append([]byte{byte(v & 0x7f)}, groups...)
			if v < 0x80 {
				break
			}
		}
		for i := 0; i < len(groups)-1; i++ {
			groups[i] |= 0x80
		}
		out = append(out, groups...)
	}
	out = append(out, kaTestLength(len(content))...)
	return append(out, content...)
}

func kaTestConcat(parts ...[]byte) []byte {
	var out []byte
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

func kaTestIntContent(n int64) []byte {
	if n == 0 {
		return []byte{0x00}
	}
	var body []byte
	for v := n; v > 0; v >>= 8 {
		body = append([]byte{byte(v)}, body...)
	}
	if body[0]&0x80 != 0 {
		body = append([]byte{0x00}, body...)
	}
	return body
}

func kaTestInt(n int64) []byte  { return kaTestTLV(0, false, 2, kaTestIntContent(n)) }
func kaTestEnum(n int64) []byte { return kaTestTLV(0, false, 10, kaTestIntContent(n)) }
func kaTestOctet(b []byte) []byte {
	return kaTestTLV(0, false, 4, b)
}
func kaTestBool(v bool) []byte {
	if v {
		return kaTestTLV(0, false, 1, []byte{0xff})
	}
	return kaTestTLV(0, false, 1, []byte{0x00})
}
func kaTestSeq(parts ...[]byte) []byte { return kaTestTLV(0, true, 16, kaTestConcat(parts...)) }
func kaTestExplicit(tag int, inner []byte) []byte {
	return kaTestTLV(2, true, tag, inner)
}

// kaTestRootOfTrust is the RootOfTrust the fixtures embed.
type kaTestRootOfTrust struct {
	VerifiedBootKey []byte
	DeviceLocked    bool
	State           int64
	Hash            []byte
}

func (r kaTestRootOfTrust) encode() []byte {
	key := r.VerifiedBootKey
	if key == nil {
		key = bytes.Repeat([]byte{0xAB}, 32)
	}
	hash := r.Hash
	if hash == nil {
		hash = bytes.Repeat([]byte{0xCD}, 32)
	}
	return kaTestSeq(kaTestOctet(key), kaTestBool(r.DeviceLocked), kaTestEnum(r.State), kaTestOctet(hash))
}

// kaTestKeyDescriptionOptions drives the KeyDescription fixture.
type kaTestKeyDescriptionOptions struct {
	Challenge          []byte
	SecurityLevel      int64
	KeyMintVersion     int64
	RootOfTrustState   int64
	DeviceLocked       bool
	IncludeRootOfTrust bool
	IncludeLists       bool
	OSVersion          int64
	OSPatchLevel       int64
	VendorPatchLevel   int64
	BootPatchLevel     int64
}

func kaTestKeyDescription(opts kaTestKeyDescriptionOptions) []byte {
	challenge := opts.Challenge
	if challenge == nil {
		challenge = []byte("sigmark-challenge-0001")
	}
	fields := [][]byte{
		kaTestInt(3),                   // attestationVersion
		kaTestEnum(opts.SecurityLevel), // attestationSecurityLevel
		kaTestInt(opts.KeyMintVersion), // keyMintVersion
		kaTestEnum(opts.SecurityLevel), // keyMintSecurityLevel
		kaTestOctet(challenge),         // attestationChallenge
		kaTestOctet(nil),               // uniqueId
	}
	if opts.IncludeLists {
		rot := kaTestRootOfTrust{DeviceLocked: opts.DeviceLocked, State: opts.RootOfTrustState}
		hw := [][]byte{}
		if opts.IncludeRootOfTrust {
			hw = append(hw, kaTestExplicit(attestationTagRootOfTrust, rot.encode()))
		}
		hw = append(hw,
			// The four patch/version tags, each wrapped in its [n] EXPLICIT layer.
			// This is the layer the App probe dropped, which made osVersion come back
			// as 131362 (0x020102 - the INTEGER's own tag and length bytes).
			kaTestExplicit(attestationTagOSVersion, kaTestInt(opts.OSVersion)),
			kaTestExplicit(attestationTagOSPatchLevel, kaTestInt(opts.OSPatchLevel)),
			kaTestExplicit(attestationTagVendorPatchLevel, kaTestInt(opts.VendorPatchLevel)),
			kaTestExplicit(attestationTagBootPatchLevel, kaTestInt(opts.BootPatchLevel)),
		)
		fields = append(fields, kaTestSeq(), kaTestSeq(hw...))
	}
	return kaTestSeq(fields...)
}

// ---------------------------------------------------------------------------
// Chain fixtures
// ---------------------------------------------------------------------------

var (
	kaTestKeyOnce sync.Once
	kaTestKeyErr  error
	kaTestRootKey *rsa.PrivateKey
	kaTestIntKey  *rsa.PrivateKey
	kaTestLeafKey *rsa.PrivateKey
)

// kaTestKeys generates the three fixture keys once per test binary. Key generation
// dominates the runtime otherwise, and the keys are not what any test varies.
func kaTestKeys(t *testing.T) (root, intermediate, leaf *rsa.PrivateKey) {
	t.Helper()
	kaTestKeyOnce.Do(func() {
		if kaTestRootKey, kaTestKeyErr = rsa.GenerateKey(rand.Reader, 2048); kaTestKeyErr != nil {
			return
		}
		if kaTestIntKey, kaTestKeyErr = rsa.GenerateKey(rand.Reader, 2048); kaTestKeyErr != nil {
			return
		}
		kaTestLeafKey, kaTestKeyErr = rsa.GenerateKey(rand.Reader, 2048)
	})
	if kaTestKeyErr != nil {
		t.Fatalf("generate fixture keys: %v", kaTestKeyErr)
	}
	return kaTestRootKey, kaTestIntKey, kaTestLeafKey
}

// kaTestChainOptions drives the chain fixture.
type kaTestChainOptions struct {
	// Challenge is embedded in the KeyDescription.
	Challenge []byte
	// NoExtension builds a leaf with no attestation extension at all.
	NoExtension bool
	// ExtensionValue overrides the generated KeyDescription payload verbatim.
	ExtensionValue []byte
	// KeyDescription, when non-zero, supplies options to the generated payload.
	KeyDescription *kaTestKeyDescriptionOptions

	OmitRoot         bool
	OmitIntermediate bool

	// Corrupt* flips the last byte of that certificate's DER, i.e. inside its
	// signature. Nothing else changes, so the failing check is unambiguous.
	CorruptLeaf         bool
	CorruptIntermediate bool
	CorruptRoot         bool

	// LeafSerial overrides the leaf serial (default 0x4D3A21).
	LeafSerial *big.Int
}

// kaTestChain is a fully built fixture.
type kaTestChain struct {
	Certs        []*x509.Certificate
	DER          []byte
	PEM          []byte
	Leaf         *x509.Certificate
	Intermediate *x509.Certificate
	Root         *x509.Certificate
	Challenge    []byte
	// ExtensionValue is the exact KeyDescription payload placed in the leaf, so a
	// test can assert against the same bytes without re-deriving them.
	ExtensionValue []byte
}

func kaTestBuildChain(t *testing.T, opts kaTestChainOptions) *kaTestChain {
	t.Helper()
	rootKey, intKey, leafKey := kaTestKeys(t)

	notBefore := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	notAfter := time.Date(2035, 1, 1, 0, 0, 0, 0, time.UTC)

	mustCreate := func(tmpl, parent *x509.Certificate, pub any, priv *rsa.PrivateKey) []byte {
		der, err := x509.CreateCertificate(rand.Reader, tmpl, parent, pub, priv)
		if err != nil {
			t.Fatalf("create certificate %q: %v", tmpl.Subject.CommonName, err)
		}
		return der
	}

	rootTmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(0x1001),
		Subject:               pkix.Name{CommonName: "SigMark Test Attestation Root", Organization: []string{"SigMark Test"}},
		NotBefore:             notBefore,
		NotAfter:              notAfter,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
		SignatureAlgorithm:    x509.SHA256WithRSA,
	}
	rootDER := mustCreate(rootTmpl, rootTmpl, &rootKey.PublicKey, rootKey)

	intTmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(0x2002),
		Subject:               pkix.Name{CommonName: "SigMark Test Attestation Intermediate", Organization: []string{"SigMark Test"}},
		NotBefore:             notBefore,
		NotAfter:              notAfter,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
		MaxPathLen:            0,
		MaxPathLenZero:        true,
		SignatureAlgorithm:    x509.SHA256WithRSA,
	}
	intDER := mustCreate(intTmpl, rootTmpl, &intKey.PublicKey, rootKey)

	leafSerial := opts.LeafSerial
	if leafSerial == nil {
		leafSerial = big.NewInt(0x4D3A21)
	}
	kdo := kaTestKeyDescriptionOptions{
		Challenge:          opts.Challenge,
		SecurityLevel:      1, // TrustedEnvironment
		KeyMintVersion:     300,
		RootOfTrustState:   0, // Verified
		DeviceLocked:       true,
		IncludeRootOfTrust: true,
		IncludeLists:       true,
		OSVersion:          20231001,
		OSPatchLevel:       202309,
		VendorPatchLevel:   202309,
		BootPatchLevel:     202309,
	}
	if opts.KeyDescription != nil {
		kdo = *opts.KeyDescription
	}
	extValue := kaTestKeyDescription(kdo)
	if opts.ExtensionValue != nil {
		extValue = opts.ExtensionValue
	}

	leafTmpl := &x509.Certificate{
		SerialNumber:       leafSerial,
		Subject:            pkix.Name{CommonName: "Android Keystore Key"},
		NotBefore:          notBefore,
		NotAfter:           notAfter,
		KeyUsage:           x509.KeyUsageDigitalSignature,
		SignatureAlgorithm: x509.SHA256WithRSA,
	}
	if !opts.NoExtension {
		leafTmpl.ExtraExtensions = []pkix.Extension{{
			Id:       attestationKeyDescriptionOID,
			Critical: true,
			Value:    extValue,
		}}
	}
	leafDER := mustCreate(leafTmpl, intTmpl, &leafKey.PublicKey, intKey)

	// Assemble in protocol order, then apply signature corruption and re-parse so the
	// mutated bytes are what the verifier actually sees.
	ders := [][]byte{leafDER, intDER, rootDER}
	corrupt := []bool{opts.CorruptLeaf, opts.CorruptIntermediate, opts.CorruptRoot}
	for i := range ders {
		if corrupt[i] {
			if len(ders[i]) == 0 {
				t.Fatalf("cannot corrupt certificate %d: empty DER", i)
			}
			ders[i] = append([]byte(nil), ders[i]...)
			ders[i][len(ders[i])-1] ^= 0xFF
		}
	}

	chain := &kaTestChain{Challenge: kdo.Challenge, ExtensionValue: extValue}
	order := []int{0, 1, 2}
	if opts.OmitIntermediate {
		order = []int{0, 2}
	}
	if opts.OmitRoot {
		order = []int{0, 1}
		if opts.OmitIntermediate {
			order = []int{0}
		}
	}
	var derConcat []byte
	for _, idx := range order {
		cert, err := x509.ParseCertificate(ders[idx])
		if err != nil {
			t.Fatalf("re-parse certificate %d: %v", idx, err)
		}
		chain.Certs = append(chain.Certs, cert)
		derConcat = append(derConcat, ders[idx]...)
		var pemBlock bytes.Buffer
		if err := pem.Encode(&pemBlock, &pem.Block{Type: "CERTIFICATE", Bytes: ders[idx]}); err != nil {
			t.Fatalf("pem encode: %v", err)
		}
		chain.PEM = append(chain.PEM, pemBlock.Bytes()...)
	}
	chain.DER = derConcat

	parse := func(idx int) *x509.Certificate {
		cert, err := x509.ParseCertificate(ders[idx])
		if err != nil {
			t.Fatalf("parse fixture certificate %d: %v", idx, err)
		}
		return cert
	}
	chain.Leaf = parse(0)
	chain.Intermediate = parse(1)
	chain.Root = parse(2)
	return chain
}

// kaTestLocalAnchor is the anchor that a locally generated chain verifies under.
func kaTestLocalAnchor(t *testing.T, chain *kaTestChain) *rsa.PublicKey {
	t.Helper()
	pub, ok := chain.Root.PublicKey.(*rsa.PublicKey)
	if !ok {
		t.Fatalf("fixture root public key is %T, want *rsa.PublicKey", chain.Root.PublicKey)
	}
	return pub
}

// ---------------------------------------------------------------------------
// The trust anchor
// ---------------------------------------------------------------------------

// TestGoogleRootPublicKeyLoads is the guard on the embedded constant. The task
// requires this key to be genuinely embedded and genuinely a 4096-bit RSA public
// key, so the assertions here are exact rather than "it parsed".
func TestGoogleRootPublicKeyLoads(t *testing.T) {
	if got, want := len(attestationGoogleRootCABase64), 736; got != want {
		t.Fatalf("base64 length = %d, want %d (the Java constant is 12 concatenated literals; a partial copy is 64 chars)", got, want)
	}
	der, err := base64.StdEncoding.DecodeString(attestationGoogleRootCABase64)
	if err != nil {
		t.Fatalf("base64 decode: %v", err)
	}
	if len(der) != 550 {
		t.Fatalf("DER length = %d, want 550", len(der))
	}
	parsed, err := x509.ParsePKIXPublicKey(der)
	if err != nil {
		t.Fatalf("ParsePKIXPublicKey: %v", err)
	}
	key, ok := parsed.(*rsa.PublicKey)
	if !ok {
		t.Fatalf("parsed key type = %T, want *rsa.PublicKey", parsed)
	}
	if bits := key.N.BitLen(); bits != 4096 {
		t.Fatalf("modulus = %d bits, want 4096", bits)
	}
	if key.E != 65537 {
		t.Fatalf("public exponent = %d, want 65537", key.E)
	}
	// The accessor used by the verifier must resolve to the same key, or the constant
	// and the code path have drifted apart.
	resolved := attestationGoogleRootPublicKey()
	if resolved == nil {
		t.Fatalf("attestationGoogleRootPublicKey() returned nil: %v", attestationAnchorErr)
	}
	if !resolved.Equal(key) {
		t.Fatal("attestationGoogleRootPublicKey() does not equal the key decoded from the constant")
	}
}

// TestVerifyAttestationWrongAnchorProvesSignatureIsChecked is the mutation proof.
//
// One certificate, two public keys. Its own issuer's key must verify it; any other
// key must not. If the signature check were removed, or if the verifier compared
// names instead of cryptography, the "wrong key" half of this test would pass
// silently - which is exactly the failure mode a comment-out mutation is meant to
// catch, caught here without editing the production file.
func TestVerifyAttestationWrongAnchorProvesSignatureIsChecked(t *testing.T) {
	chain := kaTestBuildChain(t, kaTestChainOptions{})
	rightKey := kaTestLocalAnchor(t, chain)

	if err := verifyAttestationSignatureWithKey(rightKey, chain.Root); err != nil {
		t.Fatalf("the root's own key must verify the root, got: %v", err)
	}

	wrongKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate wrong key: %v", err)
	}
	if err := verifyAttestationSignatureWithKey(&wrongKey.PublicKey, chain.Root); err == nil {
		t.Fatal("a different RSA key verified the root certificate: the signature check is not load-bearing")
	}

	// And the same contrast through the full pipeline: same bytes, two anchors.
	if got := verifyAttestationChainWithAnchor(chain.DER, rightKey, AttestationOptions{}); !got.Trusted {
		t.Fatalf("chain under its own anchor: Trusted=false reason=%s detail=%s", got.Reason, got.Detail)
	}
	if got := verifyAttestationChainWithAnchor(chain.DER, &wrongKey.PublicKey, AttestationOptions{}); got.Trusted {
		t.Fatal("chain verified under an unrelated anchor")
	}
}

// TestVerifyAttestationLocalChainIsNotGoogleRooted confirms the public entry point
// never accepts a locally generated chain: without the Google private key, no
// locally built chain can reach ATTESTED.
func TestVerifyAttestationLocalChainIsNotGoogleRooted(t *testing.T) {
	chain := kaTestBuildChain(t, kaTestChainOptions{})
	got := VerifyAttestationChain(chain.DER, AttestationOptions{})
	if got.Trusted {
		t.Fatal("a locally generated chain must not verify under the embedded Google root")
	}
	if got.Reason != AttestationReasonRootNotGoogle {
		t.Fatalf("reason = %q, want %q", got.Reason, AttestationReasonRootNotGoogle)
	}
	if got.RootKind != AttestationRootSelfSigned {
		t.Fatalf("rootKind = %q, want %q", got.RootKind, AttestationRootSelfSigned)
	}
	if got.FailedAt != "root" {
		t.Fatalf("failedAt = %q, want \"root\"", got.FailedAt)
	}
}

// TestVerifyAttestationNonGoogleChainReportsRootNotGoogle is the "the root check
// is really doing the work" test, at the level the caller sees.
//
// It builds a chain from keys that are provably not Google's (they are generated in
// this test), hands it to the *public* entry point - which anchors only on the
// embedded Google root - and requires the exact reason ROOT_NOT_GOOGLE. Not
// PARSE_FAILED, not a signature reason, not a generic failure: the chain is
// perfectly valid cryptography, it is simply rooted somewhere we do not accept.
//
// The second half is what makes the first half meaningful: the same bytes under
// their own anchor verify cleanly. So the only thing that rejected the chain was the
// root's identity, not a parse bug or a broken fixture.
func TestVerifyAttestationNonGoogleChainReportsRootNotGoogle(t *testing.T) {
	// Deliberately not the shared fixture keys: fresh keys, fresh root subject.
	rootKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate root key: %v", err)
	}
	leafKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate leaf key: %v", err)
	}
	notBefore := time.Date(2024, 6, 1, 0, 0, 0, 0, time.UTC)
	notAfter := time.Date(2034, 6, 1, 0, 0, 0, 0, time.UTC)

	rootTmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(0x9001),
		Subject:               pkix.Name{CommonName: "Not Google Root CA", Organization: []string{"Some Other Vendor"}},
		NotBefore:             notBefore,
		NotAfter:              notAfter,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
		SignatureAlgorithm:    x509.SHA256WithRSA,
	}
	rootDER, err := x509.CreateCertificate(rand.Reader, rootTmpl, rootTmpl, &rootKey.PublicKey, rootKey)
	if err != nil {
		t.Fatalf("create root: %v", err)
	}
	leafTmpl := &x509.Certificate{
		SerialNumber:       big.NewInt(0x9002),
		Subject:            pkix.Name{CommonName: "Android Keystore Key"},
		NotBefore:          notBefore,
		NotAfter:           notAfter,
		KeyUsage:           x509.KeyUsageDigitalSignature,
		SignatureAlgorithm: x509.SHA256WithRSA,
		ExtraExtensions: []pkix.Extension{{
			Id:       attestationKeyDescriptionOID,
			Critical: true,
			Value: kaTestKeyDescription(kaTestKeyDescriptionOptions{
				Challenge: []byte("non-google-chain"), SecurityLevel: 1, KeyMintVersion: 300,
				IncludeRootOfTrust: true, IncludeLists: true,
				OSVersion: 20231001, OSPatchLevel: 202309, VendorPatchLevel: 202309, BootPatchLevel: 202309,
			}),
		}},
	}
	leafDER, err := x509.CreateCertificate(rand.Reader, leafTmpl, rootTmpl, &leafKey.PublicKey, rootKey)
	if err != nil {
		t.Fatalf("create leaf: %v", err)
	}
	chainDER := append(append([]byte(nil), leafDER...), rootDER...)

	// Public entry point: embedded Google anchor only.
	got := VerifyAttestationChain(chainDER, AttestationOptions{ExpectedChallenge: []byte("non-google-chain")})
	if got.Trusted {
		t.Fatal("a chain rooted in a non-Google key was trusted")
	}
	if got.Reason != AttestationReasonRootNotGoogle {
		t.Fatalf("reason = %q, want exactly %q (a generic failure would not prove the root check ran)",
			got.Reason, AttestationReasonRootNotGoogle)
	}
	if got.FailedAt != "root" {
		t.Fatalf("failedAt = %q, want \"root\"", got.FailedAt)
	}
	if got.RootKind != AttestationRootSelfSigned {
		t.Fatalf("rootKind = %q, want %q", got.RootKind, AttestationRootSelfSigned)
	}
	// The chain was otherwise fine: the challenge was not even reached, so a "clean"
	// looking field must not appear here.
	if got.ChallengeChecked {
		t.Fatal("the challenge was checked on a chain whose root was already rejected")
	}

	// Same bytes, their own anchor: this must pass, proving the rejection above was
	// the root's identity and nothing else.
	ok := verifyAttestationChainWithAnchor(chainDER, &rootKey.PublicKey,
		AttestationOptions{ExpectedChallenge: []byte("non-google-chain")})
	if !ok.Trusted {
		t.Fatalf("the same chain under its own anchor was rejected: %s %s", ok.Reason, ok.Detail)
	}
	if ok.RootKind != AttestationRootPinned {
		t.Fatalf("rootKind = %q, want %q under a caller-supplied anchor", ok.RootKind, AttestationRootPinned)
	}
}

// TestVerifyAttestationPublicEntryDoesNotPanicOnEmptyInput is the explicit "empty
// input must fail, not crash and not pass" case, with the recover written out so the
// requirement is visible rather than implied by the absence of a panic.
func TestVerifyAttestationPublicEntryDoesNotPanicOnEmptyInput(t *testing.T) {
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("VerifyAttestationChain panicked on empty input: %v", r)
		}
	}()
	got := VerifyAttestationChain(nil, AttestationOptions{ExpectedChallenge: []byte("x")})
	if got.Trusted {
		t.Fatal("empty input reported Trusted=true")
	}
	if got.Reason != AttestationReasonChainEmpty {
		t.Fatalf("reason = %q, want %q", got.Reason, AttestationReasonChainEmpty)
	}
	if got.RevocationStatus != AttestationRevocationNotChecked {
		t.Fatalf("revocationStatus = %q, want %q even on a rejected chain",
			got.RevocationStatus, AttestationRevocationNotChecked)
	}
}

// ---------------------------------------------------------------------------
// Happy paths
// ---------------------------------------------------------------------------

func TestVerifyAttestationTrustedChain(t *testing.T) {
	challenge := []byte("challenge-for-this-capture")
	chain := kaTestBuildChain(t, kaTestChainOptions{Challenge: challenge})
	got := verifyAttestationChainWithAnchor(chain.DER, kaTestLocalAnchor(t, chain),
		AttestationOptions{ExpectedChallenge: challenge})

	if !got.Trusted {
		t.Fatalf("Trusted=false reason=%s failedAt=%s detail=%s", got.Reason, got.FailedAt, got.Detail)
	}
	if got.Reason != "" || got.FailedAt != "" {
		t.Fatalf("success carried reason=%q failedAt=%q", got.Reason, got.FailedAt)
	}
	if got.RootKind != AttestationRootPinned {
		t.Fatalf("rootKind = %q, want %q for a non-Google anchor", got.RootKind, AttestationRootPinned)
	}
	if got.ChainLength != 3 {
		t.Fatalf("chainLength = %d, want 3", got.ChainLength)
	}
	if !got.ChallengeChecked || !got.ChallengeMatched {
		t.Fatalf("challenge checked=%v matched=%v, want true/true", got.ChallengeChecked, got.ChallengeMatched)
	}
	if got.SecurityLevel != "TRUSTED_ENVIRONMENT" {
		t.Fatalf("securityLevel = %q, want TRUSTED_ENVIRONMENT", got.SecurityLevel)
	}
	if got.VerifiedBootState != "VERIFIED" {
		t.Fatalf("verifiedBootState = %q, want VERIFIED", got.VerifiedBootState)
	}
	if got.DeviceLocked == nil || !*got.DeviceLocked {
		t.Fatalf("deviceLocked = %v, want true", got.DeviceLocked)
	}
	// The revocation skip must be visible on a successful result too.
	if got.RevocationChecked {
		t.Fatal("RevocationChecked must be false when no file was supplied")
	}
	if got.RevocationStatus != AttestationRevocationNotChecked {
		t.Fatalf("revocationStatus = %q, want %q", got.RevocationStatus, AttestationRevocationNotChecked)
	}
}

func TestVerifyAttestationPEMInput(t *testing.T) {
	chain := kaTestBuildChain(t, kaTestChainOptions{})
	got := verifyAttestationChainWithAnchor(chain.PEM, kaTestLocalAnchor(t, chain), AttestationOptions{})
	if !got.Trusted {
		t.Fatalf("PEM chain rejected: reason=%s detail=%s", got.Reason, got.Detail)
	}
	if got.ChainLength != 3 {
		t.Fatalf("chainLength = %d, want 3", got.ChainLength)
	}
}

// ---------------------------------------------------------------------------
// Chain-level failures
// ---------------------------------------------------------------------------

func TestVerifyAttestationChainEmpty(t *testing.T) {
	for name, input := range map[string][]byte{
		"nil":             nil,
		"zero length":     {},
		"only whitespace": []byte("   \n\t "),
	} {
		t.Run(name, func(t *testing.T) {
			got := VerifyAttestationChain(input, AttestationOptions{})
			if got.Trusted {
				t.Fatal("empty input reported Trusted")
			}
			if got.Reason != AttestationReasonChainEmpty {
				t.Fatalf("reason = %q, want %q", got.Reason, AttestationReasonChainEmpty)
			}
		})
	}
}

func TestVerifyAttestationChainIncomplete(t *testing.T) {
	t.Run("leaf only", func(t *testing.T) {
		chain := kaTestBuildChain(t, kaTestChainOptions{OmitRoot: true, OmitIntermediate: true})
		got := verifyAttestationChainWithAnchor(chain.DER, kaTestLocalAnchor(t, chain), AttestationOptions{})
		if got.Reason != AttestationReasonChainIncomplete {
			t.Fatalf("reason = %q, want %q", got.Reason, AttestationReasonChainIncomplete)
		}
	})

	t.Run("root omitted", func(t *testing.T) {
		// leaf + intermediate, but the chain stops before the self-signed root.
		chain := kaTestBuildChain(t, kaTestChainOptions{OmitRoot: true})
		got := verifyAttestationChainWithAnchor(chain.DER, kaTestLocalAnchor(t, chain), AttestationOptions{})
		if got.Trusted {
			t.Fatal("a chain that does not reach a root was trusted")
		}
		if got.Reason != AttestationReasonChainIncomplete {
			t.Fatalf("reason = %q, want %q (detail %q)", got.Reason, AttestationReasonChainIncomplete, got.Detail)
		}
	})

	t.Run("intermediate omitted", func(t *testing.T) {
		// leaf + root: the names do not chain, so this is a missing certificate rather
		// than a signature failure. The distinction is the point of the reason split.
		chain := kaTestBuildChain(t, kaTestChainOptions{OmitIntermediate: true})
		got := verifyAttestationChainWithAnchor(chain.DER, kaTestLocalAnchor(t, chain), AttestationOptions{})
		if got.Trusted {
			t.Fatal("a chain missing its intermediate was trusted")
		}
		if got.Reason != AttestationReasonChainIncomplete {
			t.Fatalf("reason = %q, want %q (detail %q)", got.Reason, AttestationReasonChainIncomplete, got.Detail)
		}
	})
}

func TestVerifyAttestationSignatureFailures(t *testing.T) {
	t.Run("leaf signature invalid", func(t *testing.T) {
		chain := kaTestBuildChain(t, kaTestChainOptions{CorruptLeaf: true})
		got := verifyAttestationChainWithAnchor(chain.DER, kaTestLocalAnchor(t, chain), AttestationOptions{})
		if got.Trusted {
			t.Fatal("tampered leaf was trusted")
		}
		if got.Reason != AttestationReasonLeafSignature {
			t.Fatalf("reason = %q, want %q (detail %q)", got.Reason, AttestationReasonLeafSignature, got.Detail)
		}
		if got.FailedAt != "chain[0]" {
			t.Fatalf("failedAt = %q, want chain[0]", got.FailedAt)
		}
	})

	t.Run("intermediate signature invalid", func(t *testing.T) {
		chain := kaTestBuildChain(t, kaTestChainOptions{CorruptIntermediate: true})
		got := verifyAttestationChainWithAnchor(chain.DER, kaTestLocalAnchor(t, chain), AttestationOptions{})
		if got.Trusted {
			t.Fatal("tampered intermediate was trusted")
		}
		if got.Reason != AttestationReasonIntermediateSignature {
			t.Fatalf("reason = %q, want %q (detail %q)", got.Reason, AttestationReasonIntermediateSignature, got.Detail)
		}
		if got.FailedAt != "chain[1]" {
			t.Fatalf("failedAt = %q, want chain[1]", got.FailedAt)
		}
	})

	t.Run("root signature invalid", func(t *testing.T) {
		chain := kaTestBuildChain(t, kaTestChainOptions{CorruptRoot: true})
		got := verifyAttestationChainWithAnchor(chain.DER, kaTestLocalAnchor(t, chain), AttestationOptions{})
		if got.Trusted {
			t.Fatal("a root with a broken self-signature was trusted")
		}
		if got.Reason != AttestationReasonRootSignature {
			t.Fatalf("reason = %q, want %q (detail %q)", got.Reason, AttestationReasonRootSignature, got.Detail)
		}
	})
}

func TestVerifyAttestationRejectsGarbage(t *testing.T) {
	cases := map[string][]byte{
		"random bytes":       {0x01, 0x02, 0x03, 0x04, 0x05},
		"asn1 indefinite":    {0x30, 0x80, 0x02, 0x01, 0x01, 0x00, 0x00},
		"truncated sequence": {0x30, 0x82, 0x7F, 0xFF, 0x02, 0x01},
		"length overrun":     {0x30, 0x7F, 0x01},
		"pem without body":   []byte("-----BEGIN CERTIFICATE-----\n-----END CERTIFICATE-----\n"),
		"text":               []byte("this is not a certificate chain"),
		"single tag byte":    {0x30},
	}
	for name, input := range cases {
		t.Run(name, func(t *testing.T) {
			got := VerifyAttestationChain(input, AttestationOptions{})
			if got.Trusted {
				t.Fatal("garbage input reported Trusted")
			}
			if got.Reason == "" {
				t.Fatal("garbage input produced no reason")
			}
			if got.Reason != AttestationReasonParseFailed && got.Reason != AttestationReasonChainEmpty {
				t.Fatalf("reason = %q, want PARSE_FAILED or CHAIN_EMPTY", got.Reason)
			}
		})
	}
}

// TestVerifyAttestationTruncatedCertificate feeds a real certificate cut short at
// every length. None may panic, and none may be trusted.
func TestVerifyAttestationTruncatedCertificate(t *testing.T) {
	chain := kaTestBuildChain(t, kaTestChainOptions{})
	for cut := 1; cut < len(chain.DER); cut++ {
		got := VerifyAttestationChain(chain.DER[:cut], AttestationOptions{})
		if got.Trusted {
			t.Fatalf("%d-byte prefix of a chain was trusted", cut)
		}
		if got.Reason == "" {
			t.Fatalf("%d-byte prefix produced no reason", cut)
		}
	}
}

// TestVerifyAttestationNeverPanicsOnRandomInput is the direct answer to "feed it
// garbage, it must not panic and must not report trusted". 500 samples across four
// size classes, seeded from crypto/rand so it is not the same 500 every run.
func TestVerifyAttestationNeverPanicsOnRandomInput(t *testing.T) {
	sizes := []int{1, 7, 64, 300, 1024}
	for _, size := range sizes {
		for i := 0; i < 100; i++ {
			buf := make([]byte, size)
			if _, err := rand.Read(buf); err != nil {
				t.Fatalf("rand: %v", err)
			}
			// Half the samples are made to look like DER, so the parser is walked
			// further than the "first byte is wrong" path.
			if i%2 == 0 && size > 2 {
				buf[0] = 0x30
			}
			got := VerifyAttestationChain(buf, AttestationOptions{ExpectedChallenge: []byte("x")})
			if got.Trusted {
				t.Fatalf("random %d-byte input reported Trusted", size)
			}
			if got.Reason == "" {
				t.Fatalf("random %d-byte input produced no reason", size)
			}
		}
	}
}

// ---------------------------------------------------------------------------
// Extension-level failures
// ---------------------------------------------------------------------------

func TestVerifyAttestationExtensionMissing(t *testing.T) {
	chain := kaTestBuildChain(t, kaTestChainOptions{NoExtension: true})
	got := verifyAttestationChainWithAnchor(chain.DER, kaTestLocalAnchor(t, chain), AttestationOptions{})
	if got.Trusted {
		t.Fatal("a leaf with no attestation extension was trusted")
	}
	if got.Reason != AttestationReasonExtensionMissing {
		t.Fatalf("reason = %q, want %q", got.Reason, AttestationReasonExtensionMissing)
	}
	if got.FailedAt != "leaf.extension" {
		t.Fatalf("failedAt = %q, want leaf.extension", got.FailedAt)
	}
}

func TestVerifyAttestationExtensionMalformed(t *testing.T) {
	cases := map[string][]byte{
		"empty":                 {},
		"truncated":             {0x30, 0x05, 0x02},
		"not a sequence":        {0x02, 0x01, 0x03},
		"too few fields":        kaTestSeq(kaTestInt(3), kaTestEnum(1)),
		"challenge is an int":   kaTestSeq(kaTestInt(3), kaTestEnum(1), kaTestInt(300), kaTestEnum(1), kaTestInt(7), kaTestOctet(nil)),
		"trailing bytes":        append(kaTestKeyDescription(kaTestKeyDescriptionOptions{IncludeLists: true, SecurityLevel: 1, KeyMintVersion: 300, OSVersion: 20231001, OSPatchLevel: 202309, VendorPatchLevel: 202309, BootPatchLevel: 202309}), 0x00),
		"garbage":               {0xDE, 0xAD, 0xBE, 0xEF},
		"indefinite length seq": {0x30, 0x80, 0x02, 0x01, 0x03},
	}
	for name, value := range cases {
		t.Run(name, func(t *testing.T) {
			chain := kaTestBuildChain(t, kaTestChainOptions{ExtensionValue: value})
			got := verifyAttestationChainWithAnchor(chain.DER, kaTestLocalAnchor(t, chain), AttestationOptions{})
			if got.Trusted {
				t.Fatal("a leaf with a malformed KeyDescription was trusted")
			}
			if got.Reason != AttestationReasonExtensionMalformed {
				t.Fatalf("reason = %q, want %q (detail %q)", got.Reason, AttestationReasonExtensionMalformed, got.Detail)
			}
		})
	}
}

// TestParseKeyDescriptionUnwrapsExplicitTags pins the exact bug the Android probe had:
// without the extra unwrap, osVersion 20231001 reads back as 131362 (0x020102 - the
// INTEGER's tag and length bytes), and rootOfTrust cannot be parsed at all.
func TestParseKeyDescriptionUnwrapsExplicitTags(t *testing.T) {
	raw := kaTestKeyDescription(kaTestKeyDescriptionOptions{
		Challenge:          []byte("probe-challenge"),
		SecurityLevel:      2, // StrongBox
		KeyMintVersion:     400,
		RootOfTrustState:   0,
		DeviceLocked:       true,
		IncludeRootOfTrust: true,
		IncludeLists:       true,
		OSVersion:          20231001,
		OSPatchLevel:       202309,
		VendorPatchLevel:   202308,
		BootPatchLevel:     202307,
	})
	kd, err := parseAttestationKeyDescription(raw)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if kd.OSVersion == nil {
		t.Fatal("osVersion not parsed")
	}
	if *kd.OSVersion != 20231001 {
		t.Fatalf("osVersion = %d, want 20231001 (131362 means the [n] EXPLICIT layer was not unwrapped)", *kd.OSVersion)
	}
	if *kd.OSPatchLevel != 202309 || *kd.VendorPatchLevel != 202308 || *kd.BootPatchLevel != 202307 {
		t.Fatalf("patch levels = %d/%d/%d, want 202309/202308/202307",
			*kd.OSPatchLevel, *kd.VendorPatchLevel, *kd.BootPatchLevel)
	}
	if kd.RootOfTrust == nil {
		t.Fatal("rootOfTrust not parsed ([704] explicit layer not unwrapped)")
	}
	if !kd.RootOfTrust.DeviceLocked {
		t.Fatal("deviceLocked = false, want true")
	}
	if kd.RootOfTrust.VerifiedBootState != 0 {
		t.Fatalf("verifiedBootState = %d, want 0", kd.RootOfTrust.VerifiedBootState)
	}
	if len(kd.RootOfTrust.VerifiedBootKey) != 32 || len(kd.RootOfTrust.VerifiedBootHash) != 32 {
		t.Fatalf("rootOfTrust key/hash lengths = %d/%d, want 32/32",
			len(kd.RootOfTrust.VerifiedBootKey), len(kd.RootOfTrust.VerifiedBootHash))
	}
	if kd.AttestationSecurityLevel != 2 {
		t.Fatalf("attestationSecurityLevel = %d, want 2", kd.AttestationSecurityLevel)
	}
	if kd.KeyMintVersion != 400 {
		t.Fatalf("keyMintVersion = %d, want 400", kd.KeyMintVersion)
	}
	if !bytes.Equal(kd.AttestationChallenge, []byte("probe-challenge")) {
		t.Fatalf("challenge = %q", kd.AttestationChallenge)
	}
}

// TestParseKeyDescriptionSkipsUnknownTags: Google adds AuthorizationList tags over
// time. An unrecognised tag must be skipped, not treated as corruption, or every
// future Keymaster revision becomes unverifiable.
func TestParseKeyDescriptionSkipsUnknownTags(t *testing.T) {
	hw := kaTestSeq(kaTestExplicit(9999, kaTestInt(1)))
	raw := kaTestSeq(
		kaTestInt(3), kaTestEnum(1), kaTestInt(300), kaTestEnum(1),
		kaTestOctet([]byte("c")), kaTestOctet(nil),
		kaTestSeq(), hw,
	)
	kd, err := parseAttestationKeyDescription(raw)
	if err != nil {
		t.Fatalf("an unknown AuthorizationList tag was rejected: %v", err)
	}
	if kd.RootOfTrust != nil {
		t.Fatal("a rootOfTrust materialised from tag 9999")
	}
}

// ---------------------------------------------------------------------------
// Challenge binding
// ---------------------------------------------------------------------------

func TestVerifyAttestationChallengeMismatch(t *testing.T) {
	chain := kaTestBuildChain(t, kaTestChainOptions{Challenge: []byte("this-capture")})
	got := verifyAttestationChainWithAnchor(chain.DER, kaTestLocalAnchor(t, chain),
		AttestationOptions{ExpectedChallenge: []byte("another-capture")})
	if got.Trusted {
		t.Fatal("a chain carrying a different challenge was trusted")
	}
	if got.Reason != AttestationReasonChallengeMismatch {
		t.Fatalf("reason = %q, want %q", got.Reason, AttestationReasonChallengeMismatch)
	}
	if got.FailedAt != "challenge" {
		t.Fatalf("failedAt = %q, want challenge", got.FailedAt)
	}
	if !got.ChallengeChecked || got.ChallengeMatched {
		t.Fatalf("checked=%v matched=%v, want true/false", got.ChallengeChecked, got.ChallengeMatched)
	}
}

func TestVerifyAttestationChallengeNotRequestedIsVisible(t *testing.T) {
	chain := kaTestBuildChain(t, kaTestChainOptions{Challenge: []byte("ignored")})
	got := verifyAttestationChainWithAnchor(chain.DER, kaTestLocalAnchor(t, chain), AttestationOptions{})
	if !got.Trusted {
		t.Fatalf("chain rejected: %s", got.Reason)
	}
	if got.ChallengeChecked || got.ChallengeMatched {
		t.Fatalf("checked=%v matched=%v, want false/false when no challenge was supplied",
			got.ChallengeChecked, got.ChallengeMatched)
	}
}

// TestVerifyAttestationEmptyChallengeIsARequirement distinguishes nil ("do not
// check") from an empty non-nil slice ("require the challenge to be empty").
func TestVerifyAttestationEmptyChallengeIsARequirement(t *testing.T) {
	chain := kaTestBuildChain(t, kaTestChainOptions{Challenge: []byte("present")})
	got := verifyAttestationChainWithAnchor(chain.DER, kaTestLocalAnchor(t, chain),
		AttestationOptions{ExpectedChallenge: []byte{}})
	if got.Reason != AttestationReasonChallengeMismatch {
		t.Fatalf("reason = %q, want %q", got.Reason, AttestationReasonChallengeMismatch)
	}

	empty := kaTestBuildChain(t, kaTestChainOptions{KeyDescription: &kaTestKeyDescriptionOptions{
		Challenge: []byte{}, SecurityLevel: 1, KeyMintVersion: 300,
		IncludeRootOfTrust: true, IncludeLists: true,
		OSVersion: 20231001, OSPatchLevel: 202309, VendorPatchLevel: 202309, BootPatchLevel: 202309,
	}})
	ok := verifyAttestationChainWithAnchor(empty.DER, kaTestLocalAnchor(t, empty),
		AttestationOptions{ExpectedChallenge: []byte{}})
	if !ok.Trusted {
		t.Fatalf("empty challenge did not match an empty requirement: %s %s", ok.Reason, ok.Detail)
	}
	if !ok.ChallengeChecked || !ok.ChallengeMatched {
		t.Fatalf("checked=%v matched=%v, want true/true", ok.ChallengeChecked, ok.ChallengeMatched)
	}
}

// ---------------------------------------------------------------------------
// Revocation
// ---------------------------------------------------------------------------

func kaTestWriteRevocationFile(t *testing.T, entries map[string]attestationRevocationEntry) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "attestation-status.json")
	body, err := json.Marshal(map[string]any{"entries": entries})
	if err != nil {
		t.Fatalf("marshal revocation list: %v", err)
	}
	if err := os.WriteFile(path, body, 0o600); err != nil {
		t.Fatalf("write revocation list: %v", err)
	}
	return path
}

func TestVerifyAttestationRevocationClean(t *testing.T) {
	chain := kaTestBuildChain(t, kaTestChainOptions{})
	path := kaTestWriteRevocationFile(t, map[string]attestationRevocationEntry{
		"SOMEOTHER0000": {Reason: "KEY_COMPROMISE", Status: "REVOKED"},
	})
	got := verifyAttestationChainWithAnchor(chain.DER, kaTestLocalAnchor(t, chain),
		AttestationOptions{RevocationFile: path})
	if !got.Trusted {
		t.Fatalf("chain rejected: %s %s", got.Reason, got.Detail)
	}
	if !got.RevocationChecked {
		t.Fatal("RevocationChecked = false, want true")
	}
	if got.RevocationStatus != AttestationRevocationClean {
		t.Fatalf("revocationStatus = %q, want %q", got.RevocationStatus, AttestationRevocationClean)
	}
}

func TestVerifyAttestationRevoked(t *testing.T) {
	chain := kaTestBuildChain(t, kaTestChainOptions{})
	serial := attestationCertificateSerialHex(chain.Leaf)
	if serial == "" {
		t.Fatal("fixture leaf has no serial")
	}
	// Write the serial with colons and lower case: the normaliser must still match it.
	spaced := strings.ToLower(serial)
	var withColons strings.Builder
	for i, r := range spaced {
		if i > 0 && i%2 == 0 {
			withColons.WriteByte(':')
		}
		withColons.WriteRune(r)
	}
	path := kaTestWriteRevocationFile(t, map[string]attestationRevocationEntry{
		withColons.String(): {Reason: "KEY_COMPROMISE", Status: "REVOKED"},
	})
	got := verifyAttestationChainWithAnchor(chain.DER, kaTestLocalAnchor(t, chain),
		AttestationOptions{RevocationFile: path})
	if got.Trusted {
		t.Fatal("a revoked leaf was trusted")
	}
	if got.Reason != AttestationReasonRevoked {
		t.Fatalf("reason = %q, want %q", got.Reason, AttestationReasonRevoked)
	}
	if got.RevocationStatus != AttestationRevocationListed {
		t.Fatalf("revocationStatus = %q, want %q", got.RevocationStatus, AttestationRevocationListed)
	}
	if got.RevocationReason != "KEY_COMPROMISE" {
		t.Fatalf("revocationReason = %q, want KEY_COMPROMISE", got.RevocationReason)
	}
	if !got.RevocationChecked {
		t.Fatal("RevocationChecked = false on a revoked result")
	}
}

func TestVerifyAttestationRevocationUnusableFailsClosed(t *testing.T) {
	chain := kaTestBuildChain(t, kaTestChainOptions{})
	anchor := kaTestLocalAnchor(t, chain)

	t.Run("missing file", func(t *testing.T) {
		got := verifyAttestationChainWithAnchor(chain.DER, anchor,
			AttestationOptions{RevocationFile: filepath.Join(t.TempDir(), "does-not-exist.json")})
		if got.Trusted {
			t.Fatal("a requested but unavailable revocation check was treated as clean")
		}
		if got.Reason != AttestationReasonRevocationFailed {
			t.Fatalf("reason = %q, want %q", got.Reason, AttestationReasonRevocationFailed)
		}
		if got.RevocationStatus != AttestationRevocationCheckFailed {
			t.Fatalf("revocationStatus = %q, want %q", got.RevocationStatus, AttestationRevocationCheckFailed)
		}
	})

	t.Run("not json", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "bad.json")
		if err := os.WriteFile(path, []byte("not json at all"), 0o600); err != nil {
			t.Fatalf("write: %v", err)
		}
		got := verifyAttestationChainWithAnchor(chain.DER, anchor, AttestationOptions{RevocationFile: path})
		if got.Trusted {
			t.Fatal("an unparsable revocation list was treated as clean")
		}
		if got.Reason != AttestationReasonRevocationFailed {
			t.Fatalf("reason = %q, want %q", got.Reason, AttestationReasonRevocationFailed)
		}
	})
}

// ---------------------------------------------------------------------------
// Reason coverage
// ---------------------------------------------------------------------------

// TestAttestationReasonsAreDistinct keeps the reason set from collapsing: the whole
// point of the task is that these are not one boolean.
func TestAttestationReasonsAreDistinct(t *testing.T) {
	reasons := []string{
		AttestationReasonChainEmpty,
		AttestationReasonChainIncomplete,
		AttestationReasonParseFailed,
		AttestationReasonLeafSignature,
		AttestationReasonIntermediateSignature,
		AttestationReasonRootSignature,
		AttestationReasonRootNotGoogle,
		AttestationReasonExtensionMissing,
		AttestationReasonExtensionMalformed,
		AttestationReasonChallengeMismatch,
		AttestationReasonRevoked,
		AttestationReasonRevocationFailed,
	}
	seen := map[string]bool{}
	for _, r := range reasons {
		if r == "" {
			t.Fatal("an empty reason is in the list")
		}
		if seen[r] {
			t.Fatalf("duplicate reason %q", r)
		}
		seen[r] = true
	}
	if len(seen) != 12 {
		t.Fatalf("reason count = %d, want 12", len(seen))
	}
}

// TestAttestationSecurityLevelNames pins the mapping, including the deliberate
// "unknown stays unknown" behaviour.
func TestAttestationSecurityLevelNames(t *testing.T) {
	cases := map[int64]string{
		0: "SOFTWARE",
		1: "TRUSTED_ENVIRONMENT",
		2: "STRONG_BOX",
		7: "UNKNOWN(7)",
	}
	for in, want := range cases {
		if got := attestationSecurityLevelName(in); got != want {
			t.Fatalf("attestationSecurityLevelName(%d) = %q, want %q", in, got, want)
		}
	}
}

func TestAttestationVerifiedBootStateNames(t *testing.T) {
	cases := map[int64]string{
		0: "VERIFIED",
		1: "SELF_SIGNED",
		2: "UNVERIFIED",
		3: "FAILED",
		9: "UNKNOWN(9)",
	}
	for in, want := range cases {
		if got := attestationVerifiedBootStateName(in); got != want {
			t.Fatalf("attestationVerifiedBootStateName(%d) = %q, want %q", in, got, want)
		}
	}
}
