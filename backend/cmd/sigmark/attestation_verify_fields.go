package main

// 本文件管**字段解读**：叶子证书上的 Key Attestation 扩展（OID 1.3.6.1.4.1.11129.2.1.17）
// 怎么解成 KeyDescription，以及解出来的数字怎么变成人话。
//
// 为什么单独一层：这里有完整的 DER 读取器和一个自己写的 ASN.1 走查，是最容易
// 越界的地方（攻击者可控的字节直接喂进来）。把它和链验证分开，才能对「解析器」
// 单独做随机输入与截断输入的性质测试，而不用先伪造一条能过签名校验的链。
//
// 另一件必须留在注释里的事：AuthorizationList 的条目是 [n] EXPLICIT，tag 的
// 内容本身还是一个完整 TLV，必须先解一层才是 INTEGER。写错这一点的直接后果是
// osVersion 读成 131362（0x020102，把 INTEGER 自己的 tag 和长度当成了值）。
// TestParseKeyDescriptionUnwrapsExplicitTags 用那个曾经读错的数字钉住了它。

import (
	"crypto/x509"
	"encoding/asn1"
	"errors"
	"fmt"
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
// 第 5 步：字段解读
// ---------------------------------------------------------------------------

// attestationInterpretLeaf 读叶子上的 KeyDescription，并把字段落成可读字符串。
//
// 它只**解读**，不判定：SELF_SIGNED / UNVERIFIED 要不要紧由调用方决定。
// 把结论挡在验证器外面是刻意的——本包的档位逻辑在 score.go 里，
// 一个密码学检查不该悄悄长出一个关于「可疑」的看法。
func attestationInterpretLeaf(leaf *x509.Certificate, result *AttestationResult) (*kaKeyDescription, *attestationRejection) {
	kd, err := attestationLeafKeyDescription(leaf)
	if err != nil {
		reason := AttestationReasonExtensionMalformed
		if errors.Is(err, errAttestationNoExtension) {
			reason = AttestationReasonExtensionMissing
		}
		return nil, attestationReject(reason, "leaf.extension", err.Error())
	}
	result.SecurityLevel = attestationSecurityLevelName(kd.AttestationSecurityLevel)
	if kd.RootOfTrust != nil {
		result.VerifiedBootState = attestationVerifiedBootStateName(kd.RootOfTrust.VerifiedBootState)
		locked := kd.RootOfTrust.DeviceLocked
		result.DeviceLocked = &locked
	} else {
		result.VerifiedBootState = ""
	}
	return kd, nil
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
