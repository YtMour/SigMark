package main

// 上报协议：**类型、常量、字段上限表**，外加几个全包共用的原语。
//
// ## 为什么这 889 行要拆成三个文件
//
// 原协议文件同时装着三件变化频率完全不同的事：wire 类型与上限、键与值的白名单、
// 校验规则。加一个采集字段要动白名单（几乎每周），对齐 Android 投影层要动上限表
// （一个数字都不能错），而校验规则几乎不动。混在一起的结果是：每次加字段都得
// 通读一份谁也不敢改的 900 行文件，而真正危险的那几个常量（字段上限）就夹在
// 一堆无关代码中间，改错也看不出来。
//
// 拆法按**职责**，不按行数：
//
//	protocol.go           类型 + 常量 + 字段上限表 + 共用原语
//	protocol_catalog.go   白名单：哪些 group/key 存在、每个键认哪些值
//	protocol_validate.go  校验规则：状态、长度、形状、跨键一致性
//
// 拆的时候守住两条底线：
//
//  1. **字段上限的数值一个都没改**。它们与 Android 投影层的截断阈值逐字节对齐
//     （LanFieldLimitTest / docs/LIMIT-PAIRS.md），改一个数字就是跨语言契约破裂；
//     而且 Android 侧截断后留下的半截二进制会被上游判成「伪造」，比空着更糟。
//  2. **`Parameter.valid` 的短路顺序与返回语义保持原样**。这份协议被 submit、
//     判定链和跨语言标签守卫同时依赖，顺序变了 firstInvalid 就变了，用户看到的
//     400 文案跟着变。这件事不靠眼睛看，靠拆分前后的 A/B 指纹逐字节比对证明。

import (
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// ---------------------------------------------------------------------------
// 一、wire 类型：报告、参数、覆盖率。
// ---------------------------------------------------------------------------

type Metric struct {
	Key    string `json:"key"`
	Status string `json:"status"`
	Reason string `json:"reason,omitempty"`
}

type Parameter struct {
	Group  string  `json:"group"`
	Key    string  `json:"key"`
	Label  string  `json:"label"`
	Value  *string `json:"value"`
	Source string  `json:"source"`
	Status string  `json:"status"`
	Reason string  `json:"reason,omitempty"`
	Errno  *int    `json:"errno,omitempty"`
	Note   string  `json:"note,omitempty"`
}

type Coverage struct {
	Group       string `json:"group"`
	Available   int    `json:"available"`
	Restricted  int    `json:"restricted"`
	Unavailable int    `json:"unavailable"`
	Errors      int    `json:"errors"`
}

func (row Coverage) counts() [4]int {
	return [4]int{row.Available, row.Restricted, row.Unavailable, row.Errors}
}

type Report struct {
	SchemaVersion    int         `json:"schemaVersion"`
	RequestID        string      `json:"requestId"`
	CapturedAt       int64       `json:"capturedAtEpochMs"`
	Model            string      `json:"model"`
	AndroidAPI       int         `json:"androidApi"`
	AppVersion       string      `json:"appVersion"`
	CollectorVersion string      `json:"collectorVersion,omitempty"`
	FieldSetVersion  int         `json:"fieldSetVersion,omitempty"`
	Network          string      `json:"network"`
	WifiBand         string      `json:"wifiBand"`
	Radio            string      `json:"radio"`
	Metrics          []Metric    `json:"metrics"`
	Feedback         string      `json:"feedback,omitempty"`
	Parameters       []Parameter `json:"parameters,omitempty"`
	// ChallengeBinding 记录证明链里那个挑战值的来源，服务端在 submit 时写入，客户端不上传。
	// server-issued = 链里的 challenge 是服务端这次下发的，能证明「链和这次采集绑在一起」；
	// self-issued   = 链里的 challenge 是 App 自己生成的，只能证明「链里有这么一段数」，绑不住本次采集。
	// 两种情况下 evidenceTier 都可能是 ATTESTED，不写出来读者就会把后者误读成前者。
	ChallengeBinding string     `json:"challengeBinding,omitempty"`
	Coverage         []Coverage `json:"coverage,omitempty"`
}

var (
	batchPattern      = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)
	requestPattern    = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	modelPattern      = regexp.MustCompile(`^[\p{L}\p{N} ._+()-]{1,40}$`)
	versionPattern    = regexp.MustCompile(`^[0-9]{1,3}\.[0-9]{1,3}\.[0-9]{1,3}$`)
	platformCode      = regexp.MustCompile(`^[a-z0-9_.-]{1,32}$`)
	skuCode           = regexp.MustCompile(`^[A-Za-z0-9._-]{1,32}$`)
	productModelCode  = regexp.MustCompile(`^[\p{L}\p{N} ._+()-]{1,91}$`)
	productDeviceCode = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)
)

// ---------------------------------------------------------------------------
// 二、常量：字段上限。这些数字两侧共用一个值，改动等于改跨语言契约；
// 每条注释都写着「为什么是这么大」，是给下一个想改它的人留的成本清单。
// ---------------------------------------------------------------------------

const (
	// 一条 3 证书链 base64 后约 6 KB；留一倍余量给 OEM 的更长的链。
	attestationChainMaxLen = 12288
	// 挑战值是 16–64 字节随机数的 base64，上限给到 512 足够。
	attestationChallengeMaxLen = 512
	// 传感器器件指纹实测 37 行 × 约 55 字符 ≈ 2 KB（见 docs/SENSOR-CAMERA-FINGERPRINT.md
	// 的 37 项清单）；64 行上限乘最宽一行也才 3 KB 出头，给 4096 是留一倍余量。
	// 它走通用 512 的话会被截在第五、六行之间，而截断后的指纹仍然「形状合法」——
	// 比空着更糟：判定层会拿半份器件清单去和声明对。
	sensorFingerprintMaxLen = 4096
)

// overlayEvidenceMaxLen 是这条证据串的**两侧共同**上限。
//
// App 侧 `SecurityProbes.kt` 的 `overlayEvidenceMaxChars` 也在 200 处截断，两侧必须相等
// （docs/LIMIT-PAIRS.md）。它在这里不只是校验：判定链靠它判断「这串是不是被截断了」——
// 证据串按固定顺序拼、`conflict:` 行在最后，一旦超过上限，**最先被截掉的正是冲突行**。
// 那意味着「镜像内部路径互相矛盾」这条证据会无声消失，而报告看上去一切正常。
//
// 所以这个数字一旦被改动，`overlayEvidenceTruncated` 的判定阈值要跟着动，否则会给
// 一条完整的 240 字符串错发「可能被截断」的缺口。钉住它的是
// TestOverlayEvidenceLimitMatchesTheTruncationCheck。
const overlayEvidenceMaxLen = 200

// partitionFieldCeiling is how many dynamic partition rows the ceiling reserves room for.
const partitionFieldCeiling = 24

// maxFieldsFor is the wire field ceiling for one field set: the fixed allowlist for that set
// plus up to 24 dynamic partition rows.
//
// It lives in its own function, rather than inline in valid(), so a test can read the number
// the server will actually enforce. The ceiling is a hand-maintained constant and the fixed
// key count is derived from three tables; the only thing that ever keeps the two in step is an
// assertion that compares them, and such an assertion needs a way to ask. That is this.
func maxFieldsFor(fieldSet int) int {
	if fieldSet >= 35 {
		return 271 // 247 fixed keys and up to 24 dynamic partition rows.
	}
	if fieldSet >= 34 {
		return 270 // 246 fixed keys and up to 24 dynamic partition rows.
	}
	if fieldSet >= 33 {
		return 269 // 245 fixed keys and up to 24 dynamic partition rows.
	}
	if fieldSet >= 32 {
		return 268 // 244 fixed keys and up to 24 dynamic partition rows.
	}
	if fieldSet >= 31 {
		return 267 // 243 fixed keys and up to 24 dynamic partition rows.
	}
	if fieldSet >= 30 {
		return 265 // 241 fixed keys and up to 24 dynamic partition rows.
	}
	if fieldSet >= 29 {
		return 264 // 240 fixed keys and up to 24 dynamic partition rows.
	}
	if fieldSet >= 28 {
		return 263 // 239 fixed keys and up to 24 dynamic partition rows.
	}
	if fieldSet >= 27 {
		return 262 // 238 fixed keys and up to 24 dynamic partition rows.
	}
	if fieldSet >= 26 {
		return 260 // 236 fixed keys and up to 24 dynamic partition rows.
	}
	if fieldSet >= 25 {
		return 259 // 235 fixed keys and up to 24 dynamic partition rows.
	}
	if fieldSet >= 24 {
		return 258 // 234 fixed keys and up to 24 dynamic partition rows.
	}
	if fieldSet >= 23 {
		return 256 // 232 fixed keys and up to 24 dynamic partition rows.
	}
	if fieldSet >= 22 {
		return 255 // 231 fixed keys and up to 24 dynamic partition rows.
	}
	if fieldSet >= 21 {
		return 250 // 226 fixed keys and up to 24 dynamic partition rows.
	}
	if fieldSet >= 20 {
		return 248 // 224 fixed keys and up to 24 dynamic partition rows.
	}
	if fieldSet >= 19 {
		return 246 // 222 fixed keys and up to 24 dynamic partition rows.
	}
	if fieldSet >= 18 {
		return 243 // 219 fixed keys and up to 24 dynamic partition rows.
	}
	if fieldSet >= 17 {
		return 242 // 218 fixed keys and up to 24 dynamic partition rows.
	}
	if fieldSet >= 16 {
		return 231
	}
	if fieldSet >= 15 {
		return 228 // 204 fixed keys and up to 24 dynamic partition rows.
	}
	if fieldSet >= 13 {
		return 224
	}
	if fieldSet >= 12 {
		return 208 // Covers the static allowlist plus up to 24 partition rows.
	}
	return 192
}

// ---------------------------------------------------------------------------
// 三、共用原语。
//
// 它们不是协议独有的：textValid 被 baselines / builds / channel_coverage 等
// 十来个文件调用，compactIntRange 被 configuration_evidence / identity_* 调用。
// 放在这里是因为协议层是它们的第一批使用者，而拆分只许动 protocol*.go——
// 硬塞进「校验规则」会让读的人以为它们只服务于 valid()。
// ---------------------------------------------------------------------------

func oneOf(s string, options ...string) bool {
	for _, o := range options {
		if s == o {
			return true
		}
	}
	return false
}

// textValid 判「这段自由文本能不能进库」：长度按**字符**算（不是字节，
// 中文路径与中文型号都在这里过），并且不许出现任何控制字符。
func textValid(s string, max int) bool {
	return utf8.RuneCountInString(s) <= max && strings.IndexFunc(s, unicode.IsControl) < 0
}

// stateValid 判状态与原因码的组合是否自洽。四种状态的 reason 词表各不相同
// 是刻意的：允许任意 reason 等于把「为什么没读到」退回成一句自由文本，
// 判定链就没法按原因分类（RESTRICTED 与 UNAVAILABLE 完全不是一回事）。
func stateValid(status, reason string) bool {
	return oneOf(status, "AVAILABLE", "UNAVAILABLE", "RESTRICTED", "ERROR") && (reason == "" ||
		(status == "RESTRICTED" && oneOf(reason, "PERMISSION_REQUIRED", "LOCATION_DISABLED", "ACCESS_DENIED")) ||
		(status == "UNAVAILABLE" && oneOf(reason, "NOT_REPORTED", "NODE_MISSING", "INVALID_VALUE", "OPTIONAL_UNSET",
			"INTERFACE_UNSUPPORTED", "MODEM_NOT_REPORTED", "NO_REGISTERED_LTE")) ||
		(status == "ERROR" && reason == "READ_FAILED"))
}

func compactIntRange(value string, min, max int) bool {
	if !compactInt.MatchString(value) {
		return false
	}
	n, err := strconv.Atoi(value)
	return err == nil && n >= min && n <= max
}

func decodeStrict(r io.Reader, dst any) error {
	d := json.NewDecoder(r)
	d.DisallowUnknownFields()
	if err := d.Decode(dst); err != nil {
		return err
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return errors.New("trailing data")
	}
	return nil
}
