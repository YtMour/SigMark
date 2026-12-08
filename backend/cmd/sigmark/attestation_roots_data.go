package main

// 本文件只放**信任锚数据**，不含任何判定逻辑。
//
// 为什么单独一个文件：
//   - 判据文件（attestation_verify.go / _chain.go / _fields.go）要能一眼读出
//     「查了什么、按什么顺序查、哪一步拒绝的」；两串 736 与 160 字符的 base64 夹在
//     函数之间，会让真正的逻辑被数据淹没。数据搬走，判据只剩逻辑。
//   - 这两串同时也是**唯一**需要定期比对上游的常量。单独成文件，做锚更新时
//     只需要 diff 一个文件，评审范围也跟着收窄。
//
// ⚠️ 这段不是可编辑配置，改动等于改变信任根。
// 它们决定「谁的签名才算 Google 硬件根」。任何一个字节的变化，都让全部真实设备的链
// 验不过，而且失败表现是 ROOT_NOT_GOOGLE —— 读起来像「设备可疑」，实际上是「配置被改」。
// 要换锚（例如 Google 再发新根），必须同时做到：从官方来源取字节、在测试里用真实链
// 对照、把新锚与旧锚**并列**（见下面 ECDSA 那段注释），而不是覆盖旧的。
//
// 下面两段内容自 attestation_verify.go 原样搬来，字符一个未改；
// 搬运的可验证性由 git diff 与 GOOGLE_ROOT 常量长度的测试共同钉住。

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
