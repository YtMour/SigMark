package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func signedTestEvidencePackage(t *testing.T) (*evidenceSigner, evidencePackage, []byte) {
	t.Helper()
	signer := mustEvidenceSigner(t, "verify")
	pkg := testEvidencePackage(t)
	at := time.Date(2026, 11, 20, 10, 2, 0, 0, time.UTC)
	if err := sealEvidencePackage(&pkg, signer, at); err != nil {
		t.Fatalf("封签失败: %v", err)
	}
	return signer, pkg, mustJSON(t, pkg)
}

// tamperEvidenceDoc 按需改一份包里的任意一个值，再序列化回去。
// 用 UseNumber 读是为了让没被改的数字保持原字面量，否则「改了值」的副作用
// 会混进对数字格式的讨论里。
func tamperEvidenceDoc(t *testing.T, raw []byte, mutate func(map[string]any)) []byte {
	t.Helper()
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var doc map[string]any
	if err := decoder.Decode(&doc); err != nil {
		t.Fatalf("包不是 JSON 对象: %v", err)
	}
	mutate(doc)
	return mustJSON(t, doc)
}

func writeEvidenceFile(t *testing.T, name string, data []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatalf("写临时包失败: %v", err)
	}
	return path
}

// 三关全过才算 PASS，且必须真的跑了三关（不是「没报错所以算过」）。
func TestVerifyEvidencePackagePasses(t *testing.T) {
	_, _, raw := signedTestEvidencePackage(t)
	signer := mustEvidenceSigner(t, "verify")
	report, err := verifyEvidencePackage(raw, signer.public)
	if err != nil {
		t.Fatalf("校验器读不了签好的包: %v", err)
	}
	if !report.OK || report.ExitCode != evidenceVerifyExitOK {
		t.Fatalf("应当 PASS: %+v", report)
	}
	if report.Reason != "" || report.Detail != "" {
		t.Fatalf("PASS 不应带失败原因: %+v", report)
	}
	want := []string{"signedDigest", "signature", "inputDigest"}
	if len(report.Checks) != len(want) {
		t.Fatalf("应当有 %d 关，实际 %+v", len(want), report.Checks)
	}
	for index, name := range want {
		if report.Checks[index].Name != name || !report.Checks[index].Pass {
			t.Fatalf("第 %d 关 = %+v，期望 %s 通过", index+1, report.Checks[index], name)
		}
	}
}

// 核心用例：改动任意一个字段的值，必须判「内容被改」，而不是「签名格式错」。
// 两者对第三方的含义完全不同——前者是证据问题，后者会让人以为工具坏了。
func TestVerifyEvidencePackageDetectsTamperedValue(t *testing.T) {
	_, _, raw := signedTestEvidencePackage(t)
	signer := mustEvidenceSigner(t, "verify")

	mutators := map[string]func(map[string]any){
		"fields 里某个 value": func(doc map[string]any) {
			fields := doc["fields"].([]any)
			fields[0].(map[string]any)["value"] = "Pixel 7"
		},
		"顶层 reportId": func(doc map[string]any) {
			doc["reportId"] = "6f1d0a8e-0000-4000-8000-000000000000"
		},
		"顶层 batch": func(doc map[string]any) {
			doc["batch"] = "b-2026-11-21"
		},
		"数字 fieldCount": func(doc map[string]any) {
			doc["fieldCount"] = json.Number("99")
		},
		"caveats 追加一句": func(doc map[string]any) {
			doc["caveats"] = append(doc["caveats"].([]any), "这是一句被塞进去的话")
		},
	}
	for name, mutate := range mutators {
		t.Run(name, func(t *testing.T) {
			tampered := tamperEvidenceDoc(t, raw, mutate)
			report, err := verifyEvidencePackage(tampered, signer.public)
			if err != nil {
				t.Fatalf("篡改后的包仍然是合法 JSON，不该读不了: %v", err)
			}
			if report.OK || report.ExitCode != evidenceVerifyExitFail {
				t.Fatalf("篡改后仍然判过: %+v", report)
			}
			if report.Reason == evidenceVerifyReasonSignatureMalformed {
				t.Fatalf("篡改值被误报成签名格式错: %+v", report)
			}
			if report.Reason != evidenceVerifyReasonSignedDigest {
				t.Fatalf("原因码 = %q，期望 %q", report.Reason, evidenceVerifyReasonSignedDigest)
			}
			if !strings.Contains(report.Detail, "被改") {
				t.Fatalf("失败说明没说清是内容被改: %q", report.Detail)
			}
			if len(report.Checks) == 0 || report.Checks[0].Name != "signedDigest" || report.Checks[0].Pass {
				t.Fatalf("第一关应当是 signedDigest 失败: %+v", report.Checks)
			}
			// 篡改的是值，不是签名文本本身：签名仍然是一个形状正确的 base64。
			if len(report.Checks) > 1 && report.Checks[1].Name == "signature" &&
				strings.Contains(report.Checks[1].Detail, "base64") {
				t.Fatalf("值被改时不该先报签名格式问题: %+v", report.Checks)
			}
		})
	}
}

// 公钥不匹配：signedDigest 对得上（内容完整），但验签失败。这条路径必须与「内容被改」分开，
// 因为它的处置完全不同——重新要一把正确的公钥，而不是怀疑包。
func TestVerifyEvidencePackageRejectsWrongKey(t *testing.T) {
	_, _, raw := signedTestEvidencePackage(t)
	wrong := mustEvidenceSigner(t, "someone-else")
	report, err := verifyEvidencePackage(raw, wrong.public)
	if err != nil {
		t.Fatal(err)
	}
	if report.OK || report.ExitCode != evidenceVerifyExitFail {
		t.Fatalf("错公钥仍然判过: %+v", report)
	}
	if report.Reason != evidenceVerifyReasonSignatureInvalid {
		t.Fatalf("原因码 = %q，期望 %q", report.Reason, evidenceVerifyReasonSignatureInvalid)
	}
	if len(report.Checks) < 2 || !report.Checks[0].Pass || report.Checks[1].Pass {
		t.Fatalf("应当是 signedDigest 过、signature 不过: %+v", report.Checks)
	}
	if !strings.Contains(report.Checks[1].Detail, "公钥") {
		t.Fatalf("失败说明没提到公钥: %q", report.Checks[1].Detail)
	}
}

// 签名段本身被换掉（不是包内容被改）：报「签名格式错」，退出码 1。
func TestVerifyEvidencePackageRejectsMalformedSignature(t *testing.T) {
	_, _, raw := signedTestEvidencePackage(t)
	signer := mustEvidenceSigner(t, "verify")

	for name, mutate := range map[string]func(map[string]any){
		"signature 不是 base64": func(doc map[string]any) {
			doc["signature"].(map[string]any)["signature"] = "!!!not-base64!!!"
		},
		"algorithm 被换掉": func(doc map[string]any) {
			doc["signature"].(map[string]any)["algorithm"] = "RSA-SHA256"
		},
		"signedDigest 不是十六进制": func(doc map[string]any) {
			doc["signature"].(map[string]any)["signedDigest"] = strings.Repeat("z", 64)
		},
	} {
		t.Run(name, func(t *testing.T) {
			report, err := verifyEvidencePackage(tamperEvidenceDoc(t, raw, mutate), signer.public)
			if err != nil {
				t.Fatal(err)
			}
			if report.OK || report.ExitCode != evidenceVerifyExitFail {
				t.Fatalf("应当失败: %+v", report)
			}
			if report.Reason != evidenceVerifyReasonSignatureMalformed {
				t.Fatalf("原因码 = %q，期望 %q", report.Reason, evidenceVerifyReasonSignatureMalformed)
			}
		})
	}
}

// 未签名 = 配置问题（退出码 3），不是证据问题（退出码 1）。
// 这条既测核心函数，也测 CLI 的退出码，因为脚本读的是后者的退出码。
func TestVerifyEvidencePackageUnsignedIsConfigurationProblem(t *testing.T) {
	pkg := testEvidencePackage(t)
	if err := sealEvidencePackage(&pkg, nil, time.Now()); err != nil {
		t.Fatal(err)
	}
	raw := mustJSON(t, pkg)
	path := writeEvidenceFile(t, "unsigned.json", raw)
	publicKey := mustEvidenceSigner(t, "verify").publicKeyBase64()

	var stdout, stderr bytes.Buffer
	code := runEvidenceVerify([]string{path, "--key", publicKey}, &stdout, &stderr)
	if code != evidenceVerifyExitUnsigned {
		t.Fatalf("退出码 = %d，期望 %d（stderr=%s）", code, evidenceVerifyExitUnsigned, stderr.String())
	}
	output := stdout.String()
	if !strings.Contains(output, "UNSIGNED") || !strings.Contains(output, "配置问题") {
		t.Fatalf("人读输出没说清这是配置问题:\n%s", output)
	}
	if !strings.Contains(output, evidenceUnconfiguredHint) {
		t.Fatalf("人读输出没有转述服务端给出的 hint:\n%s", output)
	}
}

// 三关里的第三关：签名与 signedDigest 都对，但 fields 与 inputDigest 对不上
// （模拟服务端自己写包写错）。必须单独报 input_digest_mismatch，而不是笼统的「失败」。
func TestVerifyEvidencePackageRejectsInconsistentInputDigest(t *testing.T) {
	signer := mustEvidenceSigner(t, "verify")
	pkg := testEvidencePackage(t)
	pkg.InputDigest = strings.Repeat("ab", 32)
	if err := sealEvidencePackage(&pkg, signer, time.Date(2026, 11, 20, 10, 2, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	report, err := verifyEvidencePackage(mustJSON(t, pkg), signer.public)
	if err != nil {
		t.Fatal(err)
	}
	if report.Reason != evidenceVerifyReasonInputDigest || report.ExitCode != evidenceVerifyExitFail {
		t.Fatalf("原因码 = %q / 退出码 = %d", report.Reason, report.ExitCode)
	}
	if len(report.Checks) != 3 || !report.Checks[0].Pass || !report.Checks[1].Pass || report.Checks[2].Pass {
		t.Fatalf("应当前两关过、第三关不过: %+v", report.Checks)
	}
}

// 用法错误统一退出码 2：参数、公钥、文件、JSON 形状都在这里，
// 与「包本身有问题」（1）和「包没签名」（3）分开。
func TestRunEvidenceVerifyUsage(t *testing.T) {
	publicKey := mustEvidenceSigner(t, "verify").publicKeyBase64()
	notJSON := writeEvidenceFile(t, "not-a-package.json", []byte("{not json"))
	for name, args := range map[string][]string{
		"没有参数":          nil,
		"只有文件没有 key":    {"pkg.json"},
		"只有 key 没有文件":   {"--key", publicKey},
		"key 后面缺值":      {"pkg.json", "--key"},
		"key 不是 base64": {"pkg.json", "--key", "not-base64!!"},
		"key 长度不对":      {"pkg.json", "--key", "AAAA"},
		"未知参数":          {"pkg.json", "--key", publicKey, "--force"},
		"两个文件":          {"a.json", "b.json", "--key", publicKey},
		"文件不存在":         {"definitely-missing.json", "--key", publicKey},
		"不是证据包 JSON":    {notJSON, "--key", publicKey},
		"key 给了两次":      {"a.json", "--key", publicKey, "--key", publicKey},
	} {
		t.Run(name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := runEvidenceVerify(args, &stdout, &stderr)
			if code != evidenceVerifyExitUsage {
				t.Fatalf("退出码 = %d，期望 %d（stdout=%s stderr=%s）",
					code, evidenceVerifyExitUsage, stdout.String(), stderr.String())
			}
			if stderr.Len() == 0 {
				t.Fatal("用法错误必须往 stderr 写原因")
			}
		})
	}

	var stdout, stderr bytes.Buffer
	if code := runEvidenceVerify([]string{"--help"}, &stdout, &stderr); code != evidenceVerifyExitOK {
		t.Fatalf("--help 的退出码 = %d，期望 0", code)
	}
	if !strings.Contains(stdout.String(), "evidence-verify") {
		t.Fatal("--help 没有输出用法")
	}
}

// --json 是给脚本看的：ok/exitCode/reason/checks 必须稳定可解析，
// 而且退出码与 JSON 里的 exitCode 必须一致（不能一个说 1 一个说 0）。
func TestRunEvidenceVerifyJSON(t *testing.T) {
	signer, _, raw := signedTestEvidencePackage(t)
	publicKey := signer.publicKeyBase64()
	path := writeEvidenceFile(t, "signed.json", raw)

	var stdout, stderr bytes.Buffer
	code := runEvidenceVerify([]string{"--json", path, "--key", publicKey}, &stdout, &stderr)
	if code != evidenceVerifyExitOK {
		t.Fatalf("PASS 的退出码 = %d（stderr=%s）", code, stderr.String())
	}
	var passed evidenceVerifyReport
	if err := json.Unmarshal(stdout.Bytes(), &passed); err != nil {
		t.Fatalf("--json 输出不是合法 JSON: %v\n%s", err, stdout.String())
	}
	if !passed.OK || passed.ExitCode != evidenceVerifyExitOK || passed.ExitCode != code {
		t.Fatalf("JSON 报告与退出码不一致: %+v / code=%d", passed, code)
	}
	if len(passed.Checks) != 3 {
		t.Fatalf("JSON 里应当有三关: %+v", passed.Checks)
	}
	if passed.KeyID != signer.keyID {
		t.Fatalf("JSON 里的 keyId = %q", passed.KeyID)
	}

	tampered := tamperEvidenceDoc(t, raw, func(doc map[string]any) {
		doc["fields"].([]any)[0].(map[string]any)["value"] = "Pixel 7"
	})
	tamperedPath := writeEvidenceFile(t, "tampered.json", tampered)
	stdout.Reset()
	stderr.Reset()
	code = runEvidenceVerify([]string{"--json", tamperedPath, "--key", publicKey}, &stdout, &stderr)
	if code != evidenceVerifyExitFail {
		t.Fatalf("篡改包的退出码 = %d，期望 %d", code, evidenceVerifyExitFail)
	}
	var failed evidenceVerifyReport
	if err := json.Unmarshal(stdout.Bytes(), &failed); err != nil {
		t.Fatalf("--json 输出不是合法 JSON: %v\n%s", err, stdout.String())
	}
	if failed.OK || failed.ExitCode != code || failed.Reason != evidenceVerifyReasonSignedDigest {
		t.Fatalf("篡改包的 JSON 报告不对: %+v / code=%d", failed, code)
	}

	// 参数顺序两种都要能用：<包> --key 和 --key <包>。
	stdout.Reset()
	stderr.Reset()
	if code := runEvidenceVerify([]string{"--key", publicKey, path}, &stdout, &stderr); code != evidenceVerifyExitOK {
		t.Fatalf("--key 在前时退出码 = %d（stderr=%s）", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "PASS") {
		t.Fatalf("人读输出没有 PASS:\n%s", stdout.String())
	}
}
