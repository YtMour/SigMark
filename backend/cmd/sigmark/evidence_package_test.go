package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func evidenceParam(group, key, status, value string) Parameter {
	var ptr *string
	if value != "" || status == "AVAILABLE" {
		v := value
		ptr = &v
	}
	return Parameter{Group: group, Key: key, Status: status, Value: ptr, Source: "public-api"}
}

// 同一批参数换个顺序，指纹必须一样。客户端上报顺序不受我们控制，
// 而「同一批输入」不该算出两个指纹——否则复核方第一件事就会怀疑我们。
func TestInputDigestIgnoresParameterOrder(t *testing.T) {
	a := []Parameter{
		evidenceParam("system", "model", "AVAILABLE", "Pixel 6"),
		evidenceParam("cpu", "cores", "AVAILABLE", "8"),
		evidenceParam("memory", "totalRam", "AVAILABLE", "7800000"),
	}
	b := []Parameter{a[2], a[0], a[1]}
	if inputDigest(a) != inputDigest(b) {
		t.Fatalf("顺序不同算出不同指纹: %s vs %s", inputDigest(a), inputDigest(b))
	}
	if inputDigest(a) == inputDigest(a[:2]) {
		t.Fatal("少一个参数却算出同一指纹")
	}
}

// `RESTRICTED` 与「读到空值」必须在指纹层面就分开：前者是系统拒绝，后者是设备答了空。
// 这两种情况在字节上看起来很像，但它们指向完全不同的复核结论。
func TestInputDigestSeparatesRestrictedFromEmpty(t *testing.T) {
	restricted := []Parameter{{Group: "memory", Key: "cmaTotal", Status: "RESTRICTED"}}
	emptyValue := ""
	empty := []Parameter{{Group: "memory", Key: "cmaTotal", Status: "AVAILABLE", Value: &emptyValue}}
	if inputDigest(restricted) == inputDigest(empty) {
		t.Fatal("拒绝读取与读到空值算出了同一指纹")
	}
}

// 证据包的形状：版本三件套、字段计数、指纹算法说明、复算入口，一个都不能少。
// 少任何一个，复核方都会退化成「只能相信导出人」。
func TestEvidencePackageCarriesWhatAReviewerNeeds(t *testing.T) {
	report := Report{
		Model:           "Pixel 6",
		CapturedAt:      time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC).UnixMilli(),
		FieldSetVersion: 29,
		Parameters: []Parameter{
			evidenceParam("system", "model", "AVAILABLE", "Pixel 6"),
			evidenceParam("memory", "cmaTotal", "RESTRICTED", ""),
		},
	}
	pkg := buildEvidencePackage(report, "6f1d0a8e-5d3b-4c1a-9d1e-2b7c9f0a1b2c", "b-2026-11-20",
		time.Date(2026, 11, 20, 10, 1, 0, 0, time.UTC), nil)

	if pkg.PackageVersion != evidencePackageVersion {
		t.Fatalf("packageVersion = %q", pkg.PackageVersion)
	}
	if pkg.Versions.FieldSet != latestFieldSet || pkg.Versions.Dictionary != dictionaryVersion ||
		pkg.Versions.Profile != profileVersion || pkg.Versions.Score != scoreVersion ||
		pkg.Versions.ReleaseContract != releaseContractVersion {
		t.Fatalf("版本三件套不全: %+v", pkg.Versions)
	}
	if pkg.FieldCount != 2 || pkg.AvailableCount != 1 {
		t.Fatalf("计数不对: fields=%d available=%d", pkg.FieldCount, pkg.AvailableCount)
	}
	if pkg.InputDigest == "" || !strings.Contains(pkg.InputDigestAlgorithm, "sha256") {
		t.Fatalf("缺少可复算的指纹说明: %q / %q", pkg.InputDigest, pkg.InputDigestAlgorithm)
	}
	if !strings.Contains(pkg.Recompute.Endpoint, pkg.ReportID) {
		t.Fatalf("复算入口没带报告 id: %q", pkg.Recompute.Endpoint)
	}
	if len(pkg.Labels) == 0 {
		t.Fatal("中间推导（标签）不该为空：复核方需要知道结论走了哪条通道")
	}
	// 有 RESTRICTED 通道时必须说清楚「拿不到」不等于「没有」。
	joined := strings.Join(pkg.Caveats, " / ")
	if !strings.Contains(joined, "RESTRICTED") {
		t.Fatalf("有被拒绝的通道却没有对应说明: %v", pkg.Caveats)
	}
}

// 字段集比当前旧时要主动说明「新版通道必然缺失」。这句话不能写成通用免责声明，
// 它必须只在真的旧的时候出现——否则复核方会学会跳过整段文字。
func TestEvidencePackageOnlyMentionsOldFieldSetWhenItIsOld(t *testing.T) {
	current := Report{FieldSetVersion: latestFieldSet, Parameters: []Parameter{
		evidenceParam("system", "model", "AVAILABLE", "Pixel 6"),
	}}
	for _, caveat := range buildEvidencePackage(current, "id", "b", time.Now(), nil).Caveats {
		if strings.Contains(caveat, "字段集") {
			t.Fatalf("当前字段集不该出现旧字段集提示: %q", caveat)
		}
	}

	old := Report{FieldSetVersion: 20, Parameters: []Parameter{
		evidenceParam("system", "model", "AVAILABLE", "Pixel 6"),
	}}
	joined := strings.Join(buildEvidencePackage(old, "id", "b", time.Now(), nil).Caveats, " / ")
	if !strings.Contains(joined, "字段集 20") {
		t.Fatalf("旧字段集必须给出具体版本号: %q", joined)
	}
}

// 纯函数：同样的输入两次算出同样的包（除了时间字段由调用方给）。
// 这条测试挡的是「把当前时间或全局状态掺进包里」这类改动。
func TestEvidencePackageIsDeterministic(t *testing.T) {
	report := Report{FieldSetVersion: 29, Parameters: []Parameter{
		evidenceParam("system", "device", "AVAILABLE", "oriole"),
		evidenceParam("cpu", "cores", "AVAILABLE", "8"),
	}}
	at := time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)
	first := buildEvidencePackage(report, "id", "b", at, nil)
	second := buildEvidencePackage(report, "id", "b", at, nil)
	if first.InputDigest != second.InputDigest || first.Score.Band != second.Score.Band {
		t.Fatalf("同样输入两次结果不同: %s/%s vs %s/%s",
			first.InputDigest, first.Score.Band, second.InputDigest, second.Score.Band)
	}
}

// 包必须自己回答「能不能证明来源」，而不是让读者从缺字段去猜：
//   - 没配密钥：signature 为 null，并且 signatureHint 明说「只能验完整性、不能证来源」；
//   - 配了密钥：包里有 signature 对象，hint 不再出现（两句话同时出现会互相矛盾）。
//
// 这条守住的是「绝不静默生成临时密钥」：临时密钥会让每次重启后的验签都失败，
// 第三方看到的是「包坏了」，而真实原因是「服务端没配置」——错误归因比缺签名更糟。
func TestEvidencePackageSaysWhetherItCanProveOrigin(t *testing.T) {
	at := time.Date(2026, 11, 20, 10, 2, 0, 0, time.UTC)
	type shape struct {
		Signature     json.RawMessage `json:"signature"`
		SignatureHint *string         `json:"signatureHint"`
	}
	decode := func(pkg evidencePackage) shape {
		t.Helper()
		raw, err := json.Marshal(pkg)
		if err != nil {
			t.Fatalf("marshal 失败: %v", err)
		}
		var out shape
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatalf("unmarshal 失败: %v", err)
		}
		return out
	}

	unsigned := buildEvidencePackage(testEvidenceReport(), testEvidenceReportID, "b-2026-11-20", at, nil)
	if err := sealEvidencePackage(&unsigned, nil, at); err != nil {
		t.Fatal(err)
	}
	got := decode(unsigned)
	if string(got.Signature) != "null" {
		t.Fatalf("未配置密钥时 signature 必须是 null，实际 %q", got.Signature)
	}
	if got.SignatureHint == nil || *got.SignatureHint != evidenceUnconfiguredHint {
		t.Fatalf("未配置密钥时缺少交代原因的 hint: %v", got.SignatureHint)
	}

	signed := buildEvidencePackage(testEvidenceReport(), testEvidenceReportID, "b-2026-11-20", at, nil)
	if err := sealEvidencePackage(&signed, mustEvidenceSigner(t, "package"), at); err != nil {
		t.Fatal(err)
	}
	got = decode(signed)
	if len(got.Signature) == 0 || string(got.Signature) == "null" {
		t.Fatalf("配置了密钥却没有签名: %q", got.Signature)
	}
	if got.SignatureHint != nil {
		t.Fatalf("已签名时不该再出现 hint: %q", *got.SignatureHint)
	}
}
