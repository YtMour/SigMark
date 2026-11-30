package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"
)

// 证据包签名回答的是 inputDigest 回答不了的那个问题：**这份包是不是我们出的。**
//
// inputDigest 是自证：谁能改包，谁就能顺手把 digest 也改掉。只有一把服务端独占的私钥，
// 才能让「离线、不信任我们、也不看我们代码」的第三方确认来源。所以这里签的不是
// 「参数」，而是**整份包的 canonical 字节**——参数的每个值、版本三件套、caveats
// 全都被锁在签名里。
//
// 为什么不复用发布签名设施（release_signer.go / builds.go）：
//   - 那套东西里服务端**从不持有私钥**。它只接收构建产物、记录 APK 签名证书的
//     sha256（buildJob.SignerSHA256），发布端点 releaseSigner 也只是把这串摘要
//     回读出来。签名动作发生在构建机上的 Android 签名器里，密钥不在 Go 进程内。
//   - 证据包需要的是相反的东西：服务端进程自己持有一把私钥，对 HTTP 响应体逐份签名。
//     复用那套「只记录摘要」的结构等于让证据包没有真正的签名者。
//   - 照它的风格新做一套：密钥只从环境变量注入、不落盘、不生成临时密钥、失败必须
//     说出原因（release_signer 的 503 build_store_unavailable 就是同一风格）。
//
// `signature` 为 null 时给 `signatureHint` 明说原因。**绝不能**静默生成一把临时密钥：
// 那样每次重启都验不过，第三方会以为包坏了，而不是以为服务端没配置——错误归因比
// 缺少签名更糟。

const (
	// evidenceKeyEnv 是 Ed25519 seed（32 字节）的 base64（标准字母表，含 padding）。
	// 只经环境变量注入，不读文件、不读数据库，避免「密钥从哪来」这个问题没有答案。
	evidenceKeyEnv = "SIGMARK_EVIDENCE_KEY"

	evidenceSignatureAlgorithm = "Ed25519"

	// evidenceUnconfiguredHint 是未配置密钥时包里的原话。它必须同时说清三件事：
	// 没配什么、还能验证什么、不能证明什么。少一句，读者就会把「没签名」当成「包坏了」。
	evidenceUnconfiguredHint = "服务端未配置签名密钥（SIGMARK_EVIDENCE_KEY），本包仅可用 inputDigest 校验完整性，不能证明来源"
)

// evidenceCanonicalization 是写进每个已签名包里的逐字说明。它必须让一个只有
// 一份包文件、一把公钥、没有我们代码的人，能重算出被签的那串字节。
//
// 规则本身要满足两点：
//  1. 对源文本的空白、缩进、成员顺序**不敏感**（否则任何 JSON 美化工具都会毁掉签名）；
//  2. 不依赖任何 map 的内存序（Go 对 struct 是字段序、对 map 是键序，这里统一成排序后的键序）。
//
// 落地实现见 canonicalEvidenceJSON：先 marshal 成 JSON，再解码成通用对象、删掉
// signature/signatureHint、按 key 排序重编码。排序由 encoding/json 保证，不依赖迭代顺序。
const evidenceCanonicalization = "对被签名的包 JSON 对象做四步：(1) 删除顶层成员 signature 与 signatureHint，其余成员一个不删（嵌套对象与数组里的对象同样处理）；(2) 每个对象的成员按成员名的 UTF-8 字节序升序排列；(3) 紧凑输出：成员之间只用 ','，键与值之间只用 ':'，不写任何空白，末尾不加换行；字符串只做 RFC 8259 必需的转义（不把 < > & 转成 \\u003c 一类；字符 U+2028 与 U+2029 按 Go encoding/json 规则转义为 \\u2028 / \\u2029）；数字写成 Go encoding/json 的最短往返十进制形式（整数不带小数点，例如 85 而不是 85.0）。这串字节的 sha256（64 位小写十六进制）就是 signedDigest；signature 是 Ed25519 对 signedDigest 解码后的 32 字节的签名，不是对 64 个十六进制字符签名。"

// evidenceSignature 是包里 signature 字段的形状。注意 signedDigest 与 signature 本身
// 都在被删除的顶层成员里：它们描述签名，不参与被签的字节，否则就是自指。
type evidenceSignature struct {
	Algorithm        string    `json:"algorithm"`
	KeyID            string    `json:"keyId"`
	SignedDigest     string    `json:"signedDigest"`
	Signature        string    `json:"signature"`
	SignedAt         time.Time `json:"signedAt"`
	Canonicalization string    `json:"canonicalization"`
}

// evidenceSigner 是进程内唯一持有私钥的地方。public 留着是为了公钥端点：
// 端点发布的必须就是签名用的那把键，否则第三方验不过却被我们告知「公钥在这」。
type evidenceSigner struct {
	keyID   string
	public  ed25519.PublicKey
	private ed25519.PrivateKey
}

// evidenceKeyID 是从公钥派生的稳定短 id：同一把种子永远得到同一个 id，换私钥就换 id。
// 它是公开信息（签名里也带着），用来让第三方对上「我拿到的公钥是不是签发这把」。
func evidenceKeyID(public ed25519.PublicKey) string {
	sum := sha256.Sum256(public)
	return "ed25519-" + hex.EncodeToString(sum[:])[:16]
}

// evidenceSignerFromSeed 从 32 字节 seed 造签名器。seed 是 Ed25519 的种子形式，
// 不是 64 字节私钥——环境变量里放种子，长度对不上时报错而不是猜。
func evidenceSignerFromSeed(seed []byte) (*evidenceSigner, error) {
	if len(seed) != ed25519.SeedSize {
		return nil, fmt.Errorf("seed 是 %d 字节，Ed25519 seed 必须是 %d 字节", len(seed), ed25519.SeedSize)
	}
	private := ed25519.NewKeyFromSeed(seed)
	public := private.Public().(ed25519.PublicKey)
	return &evidenceSigner{keyID: evidenceKeyID(public), public: public, private: private}, nil
}

// evidenceSignerFromEnv 读取 SIGMARK_EVIDENCE_KEY。
//
// 返回值语义必须精确：
//   - (nil, nil)：没配置。调用方发未签名的包并附 hint，**不是**错误。
//   - (nil, err)：配了但配坏了。这是运维错误，必须响亮地失败，不能降级成「未签名」，
//     否则一份被写坏的密钥会让所有包悄悄变成不可证明来源。
//   - (signer, nil)：正常。
func evidenceSignerFromEnv() (*evidenceSigner, error) {
	raw := strings.TrimSpace(os.Getenv(evidenceKeyEnv))
	if raw == "" {
		return nil, nil
	}
	seed, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		return nil, fmt.Errorf("%s 不是合法的 base64：%w", evidenceKeyEnv, err)
	}
	return evidenceSignerFromSeed(seed)
}

func (s *evidenceSigner) publicKeyBase64() string {
	return base64.StdEncoding.EncodeToString(s.public)
}

// canonicalEvidenceJSON 把任意一份「形态正确的证据包 JSON」变成被签的那串字节。
//
// 先 UseNumber 解码，避免 float64 把整数（如 capturedAtEpochMs 这类大数）或
// 原有数字写法改掉：数字按源文本的十进制写法原样保留，再交给排序后的重编码。
// 字符串经过一次解码/编码，所以源文本里是 \\u003c 还是 < 都不影响结果——
// 这正是「JSON 美化工具不会毁掉签名」的原因。
func canonicalEvidenceJSON(raw []byte) ([]byte, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var generic any
	if err := decoder.Decode(&generic); err != nil {
		return nil, err
	}
	object, ok := generic.(map[string]any)
	if !ok {
		return nil, errors.New("证据包顶层不是 JSON 对象")
	}
	delete(object, "signature")
	delete(object, "signatureHint")
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(object); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(out.Bytes(), []byte("\n")), nil
}

// sealEvidencePackage 把签名写进包。signer 为 nil 时写 null + hint（未配置），
// 否则按 canonicalEvidenceJSON 的结果签。
//
// 它是纯函数式的：同样的包内容、同样的签名器、同样的时间，产出逐字节相同的签名对象
// （Ed25519 是确定性签名，没有随机 nonce）。这保证了测试能对固定输入写断言。
func sealEvidencePackage(pkg *evidencePackage, signer *evidenceSigner, signedAt time.Time) error {
	pkg.Signature = nil
	pkg.SignatureHint = ""
	if signer == nil {
		pkg.SignatureHint = evidenceUnconfiguredHint
		return nil
	}
	raw, err := json.Marshal(pkg)
	if err != nil {
		return err
	}
	canonical, err := canonicalEvidenceJSON(raw)
	if err != nil {
		return err
	}
	digest := sha256.Sum256(canonical)
	pkg.Signature = &evidenceSignature{
		Algorithm:        evidenceSignatureAlgorithm,
		KeyID:            signer.keyID,
		SignedDigest:     hex.EncodeToString(digest[:]),
		Signature:        base64.StdEncoding.EncodeToString(ed25519.Sign(signer.private, digest[:])),
		SignedAt:         signedAt.UTC(),
		Canonicalization: evidenceCanonicalization,
	}
	return nil
}

// evidencePublicKey 是 GET /api/admin/evidence-key 的响应体。它只发布公钥：
// 第三方要判断「这包是不是我们出的」，需要的是公钥 + 包 + 本工具，不需要连我们。
type evidencePublicKey struct {
	Algorithm string `json:"algorithm"`
	KeyID     string `json:"keyId"`
	PublicKey string `json:"publicKey"`
	Note      string `json:"note"`
}

// evidenceKey 是 GET /api/admin/evidence-key 的处理器（read 组，鉴权由路由层的
// requireRepositoryRead 负责，main.go 负责挂载）。
//
// 未配置密钥时返回 503 evidence_key_unconfigured：这个端点存在的唯一意义就是给出
// 「验签用的那把公钥」，没有公钥时回 200 + 空字段会让脚本把空串当成公钥去验。
func (s server) evidenceKey(w http.ResponseWriter, r *http.Request) {
	signer, err := evidenceSignerFromEnv()
	if err != nil {
		fail(w, 503, "evidence_key_invalid")
		return
	}
	if signer == nil {
		fail(w, 503, "evidence_key_unconfigured")
		return
	}
	send(w, 200, evidencePublicKey{
		Algorithm: evidenceSignatureAlgorithm,
		KeyID:     signer.keyID,
		PublicKey: signer.publicKeyBase64(),
		Note: "这是证据包的 Ed25519 公钥（base64，32 字节）。离线校验：sigmark evidence-verify <包.json> --key <publicKey>。" +
			"公钥不随包走；换私钥后 keyId 会变，签名里的 keyId 与这里不一致就说明包不是当前这把键签的。",
	})
}
