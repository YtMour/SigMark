package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
)

const testEvidenceReportID = "6f1d0a8e-5d3b-4c1a-9d1e-2b7c9f0a1b2c"

// testEvidenceSeed 从标签派生固定种子：测试要能在任何机器上得到同一把键，
// 却又不能用真实密钥。sha256 只是把它变成 32 字节。
func testEvidenceSeed(label string) []byte {
	sum := sha256.Sum256([]byte("sigmark-evidence-test-" + label))
	return sum[:]
}

func mustEvidenceSigner(t *testing.T, label string) *evidenceSigner {
	t.Helper()
	signer, err := evidenceSignerFromSeed(testEvidenceSeed(label))
	if err != nil {
		t.Fatalf("从固定种子造签名器失败: %v", err)
	}
	return signer
}

func testEvidenceReport() Report {
	return Report{
		Model:           "Pixel 6",
		CapturedAt:      time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC).UnixMilli(),
		FieldSetVersion: latestFieldSet,
		Parameters: []Parameter{
			evidenceParam("system", "model", "AVAILABLE", "Pixel 6"),
			evidenceParam("system", "device", "AVAILABLE", "oriole"),
			evidenceParam("memory", "cmaTotal", "RESTRICTED", ""),
		},
	}
}

func testEvidencePackage(t *testing.T) evidencePackage {
	t.Helper()
	return buildEvidencePackage(testEvidenceReport(), testEvidenceReportID, "b-2026-11-20",
		time.Date(2026, 11, 20, 10, 1, 0, 0, time.UTC), nil)
}

func mustJSON(t *testing.T, value any) []byte {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal 失败: %v", err)
	}
	return raw
}

// 签了就要验得过，而且 signedDigest 必须真的是「去掉 signature 后的包字节」的 sha256，
// 不是某个别的拼接串。这条测试把签名对象里的每一段都钉在可独立复算的字节上。
func TestEvidenceSignatureRoundTrip(t *testing.T) {
	signer := mustEvidenceSigner(t, "a")
	pkg := testEvidencePackage(t)
	at := time.Date(2026, 11, 20, 10, 2, 0, 0, time.UTC)
	if err := sealEvidencePackage(&pkg, signer, at); err != nil {
		t.Fatalf("封签失败: %v", err)
	}
	if pkg.Signature == nil {
		t.Fatal("配置了密钥却没有签名")
	}
	if pkg.Signature.Algorithm != evidenceSignatureAlgorithm {
		t.Fatalf("algorithm = %q", pkg.Signature.Algorithm)
	}
	if pkg.Signature.KeyID != signer.keyID || !strings.HasPrefix(pkg.Signature.KeyID, "ed25519-") {
		t.Fatalf("keyId 不是自公钥派生的稳定 id: %q vs %q", pkg.Signature.KeyID, signer.keyID)
	}
	if len(pkg.Signature.SignedDigest) != sha256.Size*2 {
		t.Fatalf("signedDigest 不是 64 位十六进制: %q", pkg.Signature.SignedDigest)
	}
	signatureBytes, err := base64.StdEncoding.DecodeString(pkg.Signature.Signature)
	if err != nil || len(signatureBytes) != ed25519.SignatureSize {
		t.Fatalf("signature 不是 %d 字节签名的 base64: %v", ed25519.SignatureSize, err)
	}
	if !strings.Contains(pkg.Signature.Canonicalization, "UTF-8") ||
		!strings.Contains(pkg.Signature.Canonicalization, "sha256") ||
		!strings.Contains(pkg.Signature.Canonicalization, "32 字节") {
		t.Fatalf("canonicalization 说明不完整: %q", pkg.Signature.Canonicalization)
	}

	// 被签的那串字节必须真的不含 signature/signatureHint，否则就是自指。
	canonical, err := canonicalEvidenceJSON(mustJSON(t, pkg))
	if err != nil {
		t.Fatalf("重算 canonical 字节失败: %v", err)
	}
	if bytes.Contains(canonical, []byte(`"signature"`)) || bytes.Contains(canonical, []byte(`"signatureHint"`)) {
		t.Fatal("canonical 字节里仍然带着 signature 成员")
	}
	digest := sha256.Sum256(canonical)
	if hex.EncodeToString(digest[:]) != pkg.Signature.SignedDigest {
		t.Fatalf("signedDigest 不等于 canonical 字节的 sha256: %s vs %s",
			hex.EncodeToString(digest[:]), pkg.Signature.SignedDigest)
	}

	raw := mustJSON(t, pkg)
	report, err := verifyEvidencePackage(raw, signer.public)
	if err != nil {
		t.Fatalf("校验器读不了刚生成的包: %v", err)
	}
	if !report.OK || report.ExitCode != evidenceVerifyExitOK {
		t.Fatalf("验签没通过: %+v", report)
	}
	if len(report.Checks) != 3 {
		t.Fatalf("三关应当都跑过，实际 %d 关: %+v", len(report.Checks), report.Checks)
	}
	for _, check := range report.Checks {
		if !check.Pass {
			t.Fatalf("%s 关没过: %s", check.Name, check.Detail)
		}
	}
}

// Ed25519 是确定性签名：同样的内容、同样的键、同样的时间，签出来必须逐字节相同。
// 这条挡住的是「往签名路径里塞随机数或 time.Now()」这类改动，它们会让同一个包
// 每次导出都不同，复核方无法用哈希对账。
func TestEvidenceSignatureIsDeterministic(t *testing.T) {
	signer := mustEvidenceSigner(t, "a")
	at := time.Date(2026, 11, 20, 10, 2, 0, 0, time.UTC)
	first := testEvidencePackage(t)
	second := testEvidencePackage(t)
	for _, pkg := range []*evidencePackage{&first, &second} {
		if err := sealEvidencePackage(pkg, signer, at); err != nil {
			t.Fatal(err)
		}
	}
	if first.Signature.Signature != second.Signature.Signature ||
		first.Signature.SignedDigest != second.Signature.SignedDigest {
		t.Fatal("同一份包签了两次得到不同签名")
	}

	changed := testEvidencePackage(t)
	changed.Batch = "b-2026-11-21"
	if err := sealEvidencePackage(&changed, signer, at); err != nil {
		t.Fatal(err)
	}
	if changed.Signature.SignedDigest == first.Signature.SignedDigest {
		t.Fatal("改了 batch 却算出同一个 signedDigest")
	}
}

// 未配置密钥时：signature 必须是 null，hint 必须说清「能验完整性、不能证来源」。
// 绝不能静默生成临时密钥——那样每次重启都验不过，第三方会以为包坏了。
func TestUnsignedPackageExplainsItself(t *testing.T) {
	pkg := testEvidencePackage(t)
	if err := sealEvidencePackage(&pkg, nil, time.Now()); err != nil {
		t.Fatal(err)
	}
	if pkg.Signature != nil {
		t.Fatalf("没有密钥却生成了签名: %+v", pkg.Signature)
	}
	if pkg.SignatureHint != evidenceUnconfiguredHint {
		t.Fatalf("未配置时 hint 不对: %q", pkg.SignatureHint)
	}

	raw := mustJSON(t, pkg)
	var top map[string]json.RawMessage
	if err := json.Unmarshal(raw, &top); err != nil {
		t.Fatal(err)
	}
	signature, ok := top["signature"]
	if !ok || string(signature) != "null" {
		t.Fatalf("线上 JSON 的 signature 必须是 null，实际 %q（存在=%v）", signature, ok)
	}
	hint, ok := top["signatureHint"]
	if !ok || string(hint) == "null" {
		t.Fatal("未签名时 signatureHint 必须出现")
	}

	report, err := verifyEvidencePackage(raw, mustEvidenceSigner(t, "a").public)
	if err != nil {
		t.Fatal(err)
	}
	if report.ExitCode != evidenceVerifyExitUnsigned || report.OK {
		t.Fatalf("未签名包的退出码必须是 3: %+v", report)
	}
	if report.Reason != evidenceVerifyReasonUnsigned {
		t.Fatalf("原因码 = %q", report.Reason)
	}
	if report.Detail != evidenceUnconfiguredHint {
		t.Fatalf("校验器没有转述服务端的原话: %q", report.Detail)
	}
}

// canonical 字节必须只由「值」决定：成员顺序、缩进、空白、源文本的转义方式都不能影响它。
// 这是整份签名里最容易漏的一条：如果实现依赖了 map 的内存序或源文本的排版，
// 任何人用 JSON 格式化工具打开再保存一次，签名就废了。
func TestCanonicalBytesIgnoreMemberOrderAndWhitespace(t *testing.T) {
	pkg := testEvidencePackage(t)
	raw := mustJSON(t, pkg)
	base, err := canonicalEvidenceJSON(raw)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.HasSuffix(base, []byte("\n")) {
		t.Fatal("canonical 字节末尾不许有换行")
	}
	// 字符串内部可以有空格（命令、说明里本来就有），所以不能直接搜 " ";
	// 反过来把 canonical 字节再压一次，必须逐字节相同——多一个结构空白都会变短。
	var compacted bytes.Buffer
	if err := json.Compact(&compacted, base); err != nil {
		t.Fatalf("canonical 字节不是合法 JSON: %v", err)
	}
	if !bytes.Equal(compacted.Bytes(), base) {
		t.Fatalf("canonical 字节里还有字符串之外的多余空白: %s", base)
	}

	// 顶层成员按与原始顺序无关的降序重新拼接（值保持原样）。
	var members map[string]json.RawMessage
	if err := json.Unmarshal(raw, &members); err != nil {
		t.Fatal(err)
	}
	keys := make([]string, 0, len(members))
	for key := range members {
		keys = append(keys, key)
	}
	sort.Sort(sort.Reverse(sort.StringSlice(keys)))
	var reordered strings.Builder
	reordered.WriteByte('{')
	for index, key := range keys {
		if index > 0 {
			reordered.WriteByte(',')
		}
		reordered.WriteString(strconv.Quote(key))
		reordered.WriteByte(':')
		reordered.Write(members[key])
	}
	reordered.WriteByte('}')
	again, err := canonicalEvidenceJSON([]byte(reordered.String()))
	if err != nil {
		t.Fatalf("重排成员后重算 canonical 失败: %v", err)
	}
	if !bytes.Equal(base, again) {
		t.Fatalf("成员顺序不同算出了不同 canonical 字节:\n%s\n%s", base, again)
	}

	// 再套一层缩进/换行，结果必须一模一样。
	var pretty bytes.Buffer
	if err := json.Indent(&pretty, raw, "", "    "); err != nil {
		t.Fatal(err)
	}
	indented, err := canonicalEvidenceJSON(pretty.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(base, indented) {
		t.Fatal("缩进/空白改变了 canonical 字节")
	}

	// 反过来：值变了，canonical 必须变。
	var generic map[string]any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&generic); err != nil {
		t.Fatal(err)
	}
	generic["batch"] = "b-2026-11-21"
	changed, err := canonicalEvidenceJSON(mustJSON(t, generic))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(base, changed) {
		t.Fatal("改了值 canonical 字节却没变")
	}
}

// 密钥只从环境变量来：没设置 = 未配置（nil, nil），设了但坏了 = 运维错误（非 nil error），
// 设对了 = 稳定 keyId。三种情况必须分得开，否则「没配」会被误报成「配错了」。
func TestEvidenceSignerFromEnv(t *testing.T) {
	t.Setenv(evidenceKeyEnv, "")
	signer, err := evidenceSignerFromEnv()
	if signer != nil || err != nil {
		t.Fatalf("未设置时应当 (nil, nil)，实际 (%v, %v)", signer, err)
	}

	seed := testEvidenceSeed("env")
	t.Setenv(evidenceKeyEnv, base64.StdEncoding.EncodeToString(seed))
	signer, err = evidenceSignerFromEnv()
	if err != nil || signer == nil {
		t.Fatalf("合法种子应当加载成功: %v", err)
	}
	expected, _ := evidenceSignerFromSeed(seed)
	if signer.keyID != expected.keyID {
		t.Fatalf("同一把种子得到不同 keyId: %q vs %q", signer.keyID, expected.keyID)
	}
	if signer.publicKeyBase64() != base64.StdEncoding.EncodeToString(expected.public) {
		t.Fatal("公钥 base64 与派生的公钥不一致")
	}

	t.Setenv(evidenceKeyEnv, "!!not-base64!!")
	if signer, err := evidenceSignerFromEnv(); err == nil || signer != nil {
		t.Fatalf("坏 base64 必须报错，实际 (%v, %v)", signer, err)
	}
	t.Setenv(evidenceKeyEnv, base64.StdEncoding.EncodeToString([]byte("too-short")))
	if signer, err := evidenceSignerFromEnv(); err == nil || signer != nil {
		t.Fatalf("长度不对必须报错，实际 (%v, %v)", signer, err)
	}
}

// 公钥端点：配好了给 200 + 四个字段；没配给 503 + 明确错误码（而不是 200 + 空公钥，
// 那会让脚本拿着空串去验签然后报「签名不对」）。
func TestEvidenceKeyEndpoint(t *testing.T) {
	seed := testEvidenceSeed("endpoint")
	t.Setenv(evidenceKeyEnv, base64.StdEncoding.EncodeToString(seed))
	expected, err := evidenceSignerFromSeed(seed)
	if err != nil {
		t.Fatal(err)
	}

	recorder := httptest.NewRecorder()
	server{}.evidenceKey(recorder, httptest.NewRequest(http.MethodGet, "/api/admin/evidence-key", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("配好密钥时状态码 = %d，body=%s", recorder.Code, recorder.Body)
	}
	var body evidencePublicKey
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Algorithm != evidenceSignatureAlgorithm || body.KeyID != expected.keyID ||
		body.PublicKey != expected.publicKeyBase64() || body.Note == "" {
		t.Fatalf("公钥端点内容不对: %+v", body)
	}

	t.Setenv(evidenceKeyEnv, "")
	recorder = httptest.NewRecorder()
	server{}.evidenceKey(recorder, httptest.NewRequest(http.MethodGet, "/api/admin/evidence-key", nil))
	if recorder.Code != http.StatusServiceUnavailable || !strings.Contains(recorder.Body.String(), "evidence_key_unconfigured") {
		t.Fatalf("未配置时应当 503 evidence_key_unconfigured: %d %s", recorder.Code, recorder.Body)
	}

	t.Setenv(evidenceKeyEnv, "broken")
	recorder = httptest.NewRecorder()
	server{}.evidenceKey(recorder, httptest.NewRequest(http.MethodGet, "/api/admin/evidence-key", nil))
	if recorder.Code != http.StatusServiceUnavailable || !strings.Contains(recorder.Body.String(), "evidence_key_invalid") {
		t.Fatalf("配坏密钥时应当 503 evidence_key_invalid: %d %s", recorder.Code, recorder.Body)
	}
}

// 资产上下文必须进签名范围：改一个字就要验不过。
//
// 这条测试守的是「第三方能不能指到被签过的字节」。如果 asset 段没进 canonical，
// 一个包可以声称「这台机器说法在变」而签名照样通过——那这一段就只是装饰。
func TestEvidenceAssetContextIsSigned(t *testing.T) {
	signer := mustEvidenceSigner(t, "asset-context")
	at := time.Date(2026, 11, 20, 10, 2, 0, 0, time.UTC)

	withAsset := buildEvidencePackage(testEvidenceReport(), testEvidenceReportID, "b-2026-11-20", at, nil)
	withAsset.Asset = assetEvidence("3f2a1b4c-5d6e-4f70-8123-9abcdef01234", assetDriftReport{
		AssetID:      "3f2a1b4c-5d6e-4f70-8123-9abcdef01234",
		Verdict:      driftSocConflict,
		VerdictText:  "实测核集全程一致，但声明过 3 个不同的 SoC。",
		DeclaredSocs: []string{"gs101", "sm8550", "mt6985"},
		Captures:     make([]driftCapture, 3),
	})
	if err := sealEvidencePackage(&withAsset, signer, at); err != nil {
		t.Fatalf("封签失败：%v", err)
	}
	raw, err := json.Marshal(withAsset)
	if err != nil {
		t.Fatalf("序列化失败：%v", err)
	}
	if !strings.Contains(string(raw), `"asset"`) || !strings.Contains(string(raw), "soc-conflict") {
		t.Fatalf("包里没有 asset 段：%s", raw)
	}

	// ① 同样的内容再封一次，签名必须一样（确定性）。
	again := buildEvidencePackage(testEvidenceReport(), testEvidenceReportID, "b-2026-11-20", at, nil)
	again.Asset = withAsset.Asset
	if err := sealEvidencePackage(&again, signer, at); err != nil {
		t.Fatalf("封签失败：%v", err)
	}
	if again.Signature == nil || withAsset.Signature == nil || again.Signature.Signature != withAsset.Signature.Signature {
		t.Fatal("资产上下文相同，签名却不一致")
	}

	// ② 偷改 asset 段（不动 fields），验签必须失败。
	tampered := *withAsset.Asset
	tampered.Verdict = driftStable
	tampered.VerdictText = "一切正常。"
	fake := withAsset
	fake.Asset = &tampered
	var back evidencePackage
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatalf("反序列化失败：%v", err)
	}
	back.Asset = fake.Asset
	body, err := json.Marshal(back)
	if err != nil {
		t.Fatalf("序列化失败：%v", err)
	}
	if result, err := verifyEvidencePackage(body, signer.public); err != nil || result.OK {
		t.Fatal("改过 asset 段的包居然验签通过——那这一段就没有被签")
	}
}

// 资产上下文缺席时必须有 caveat：缺席不等于「没有异常」。
func TestEvidenceAssetContextAbsenceIsStated(t *testing.T) {
	pkg := buildEvidencePackage(testEvidenceReport(), testEvidenceReportID, "b", time.Now(), nil)
	// buildEvidencePackage 本身不碰数据库，所以 asset 一定是 nil；
	// 处理器在读到资产时填它，读不到时补一条 caveat。这里断言的是「出厂状态」。
	if pkg.Asset != nil {
		t.Fatal("纯函数不该凭空造一个资产上下文")
	}
	if !strings.Contains(strings.Join(pkg.Recompute.Notes, " "), "asset 段") {
		t.Fatalf("recompute 说明里必须讲清 asset 段是什么：%v", pkg.Recompute.Notes)
	}
}
