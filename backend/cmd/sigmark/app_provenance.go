package main

import "strings"

// 报告来源自洽：这份报告是不是由**我们的采集器**产生的。
//
// ## 为什么这条值得做
//
// 判定链一直在判断「设备是不是伪装」，但从没判断过「**报告是不是我们发的那个 App 产生的**」。
// 一份由改包（重签名、换 applicationId）的采集器产出的报告，数据可能仍然真实，
// 但它绕过了我们发布的采集逻辑——那意味着字段口径、采集视角、屏蔽规则都可能被改过。
//
// 两条判据：
//
//	① `app.package` 必须是我们的包名（`com.sigmark.app`）；
//	② `app.certSha256` 必须在**已知签名表**里。
//
// ## 已知签名表要维护，这是它的代价
//
// 换签名密钥（debug → release，或轮换）时这里必须同步更新，否则**所有诚实报告都会被报缺口**。
// 所以这条缺口的原因码文案里直接写着「若你刚换了签名，改 appProvenance.go 的已知签名表」——
// 让下一个人第一时间知道该改哪里，而不是去查判定链。
//
// 实测（库里 5 份报告）：`com.sigmark.app` + `e424900e…3904`，全部在表里。
//
// ## 口径：只记缺口，不扣分
//
// 它证明「这份报告不是官方 APK 产生的」，不证明「设备是假的」。
const sigmarkPackageName = "com.sigmark.app"

// knownSignerSha256 是**我们发布过的**签名证书 SHA-256（小写、去冒号）。
//
// 现在只有 debug keystore 一个。发版换成 release keystore 时**必须加在这里**，
// 否则所有诚实报告都会被 `PRIVATE_SIGNER_UNKNOWN` 报出来。
var knownSignerSha256 = map[string]string{
	"e424900e635efe79ab05f904d6436394e980e26246085ac39f5ec9cc50463904": "debug keystore（当前开发与真机采集都用它）",
}

// appProvenanceFinding 返回两条来源判据里的第一条命中的（一次只报一条，避免重复）。
func appProvenanceFinding(parameters []Parameter) *scoreUndetermined {
	if pkg := identityComparableForm(parameterValue(parameters, "app.package")); pkg != "" && pkg != sigmarkPackageName {
		return &scoreUndetermined{
			Axis: axisDeclaration, Keys: []string{"app.package"},
			Reason: scoreReasonForeignPackage,
		}
	}
	cert := normalizeSha256(parameterValue(parameters, "app.certSha256"))
	if cert == "" {
		return nil
	}
	if _, known := knownSignerSha256[cert]; known {
		return nil
	}
	return &scoreUndetermined{
		Axis: axisDeclaration, Keys: []string{"app.certSha256"},
		Reason: scoreReasonUnknownSigner,
	}
}

// normalizeSha256：小写、去冒号与空格。证书指纹在不同工具里有三种写法，
// 不归一化会让同一条证书看起来像两个。
func normalizeSha256(raw string) string {
	trimmed := strings.TrimSpace(raw)
	trimmed = strings.ReplaceAll(trimmed, ":", "")
	trimmed = strings.ReplaceAll(trimmed, " ", "")
	return strings.ToLower(trimmed)
}
