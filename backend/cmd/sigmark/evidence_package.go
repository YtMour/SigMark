package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
)

// evidencePackageVersion 变了就代表包的结构变了；下游脚本可以据此拒绝解析。
const evidencePackageVersion = "sigmark-evidence/1"

// 一个可复核证据包回答的是一个很窄的问题：**不看我们的代码，能不能得出同一个结论。**
//
// 所以包里必须同时有三样东西，缺一样就不能复核：
//
//  1. 原始输入（每个参数的 group/key/status/value 与来源），因为它才是唯一事实；
//  2. 中间推导（profileSignals 产生的标签与其 basis），因为它说明结论走的是哪条通道；
//  3. 版本三件套（fieldSet / profile / score / releaseContract），因为同一份输入在
//     不同版本下允许得出不同结论——没有版本号的结论是不可复核的。
//
// 另外给一个 inputDigest：只由参数决定、可被第三方独立算出来的指纹。它让「我们说的这份
// 参数」和「你手里的那份参数」能被对上，而不需要trust我们导出的 JSON。
//
// 包里刻意**不含**任何设备唯一标识（asset id 要显式要求才给），因为证据包会被外发。
type evidencePackage struct {
	PackageVersion string           `json:"packageVersion"`
	ReportID       string           `json:"reportId"`
	Batch          string           `json:"batch"`
	Received       time.Time        `json:"receivedAt"`
	TrashedAt      *time.Time       `json:"trashedAt,omitempty"`
	Versions       evidenceVersions `json:"versions"`
	// InputDigest 是 parameters 的规范化指纹，算法写在 inputDigestAlgorithm 里，
	// 第三方照着它就能自己算一遍并对比。
	InputDigest          string            `json:"inputDigest"`
	InputDigestAlgorithm string            `json:"inputDigestAlgorithm"`
	FieldCount           int               `json:"fieldCount"`
	AvailableCount       int               `json:"availableCount"`
	Fields               []evidenceField   `json:"fields"`
	Labels               []profileLabel    `json:"labels"`
	Score                deviceScore       `json:"score"`
	Recompute            evidenceRecompute `json:"recompute"`
	Caveats              []string          `json:"caveats"`
	// Signature 把整份包（signature 自身除外）锁进一个 Ed25519 签名，回答 inputDigest
	// 回答不了的问题：这包是不是我们出的。为 null 表示服务端没配置签名密钥，
	// 此时 SignatureHint 必须出现并说明「只能证明完整性，不能证明来源」。
	// 定义与算法见 evidence_sign.go，校验器见 evidence_verify.go。
	Signature     *evidenceSignature `json:"signature"`
	SignatureHint string             `json:"signatureHint,omitempty"`

	// Asset 是「出具这份包时，这份资产在时间轴上的样子」。它必须进签名范围：
	// 第三方拿着包说「这份报告属于一台说法规规矩矩的机器」时，依据就在这一段里。
	// 它是时点的快照（资产将来新增采集会变），所以同时给出 endpoint 与 verdictText，
	// 让复核方能自己重取一遍、看见变化。
	Asset *evidenceAsset `json:"asset,omitempty"`
}

// evidenceAsset 是资产上下文（时点快照）。
//
// CapturesTruncated 回答一个 Captures 单独回答不了的问题：那个数字是「这份资产一共
// 有这么多份采集」，还是「这次读了这么多份、可能还有更早的」？漂移读取有上限
// （driftScanLimit），撞上时 Captures 只是窗口内的份数，而这段进签名——
// 一个被签过的「captures: 200」如果不带这个标记，第三方会把它读成全集。
//
// omitempty 是刻意的：未截断时这个键根本不出现，既有包的 canonical 字节
// 与签名都不受影响（签名是对 canonical JSON 算的，少一个键就少一段字节）。
type evidenceAsset struct {
	AssetID           string   `json:"assetId"`
	Captures          int      `json:"captures"`
	CapturesTruncated bool     `json:"capturesTruncated,omitempty"`
	Verdict           string   `json:"verdict"`
	VerdictText       string   `json:"verdictText"`
	DeclaredSocs      []string `json:"declaredSocs"`
	Transitions       int      `json:"transitions"`
	Endpoint          string   `json:"endpoint"`
}

type evidenceVersions struct {
	FieldSet        int    `json:"fieldSet"`
	Dictionary      string `json:"dictionaryVersion"`
	Profile         string `json:"profileVersion"`
	Score           string `json:"scoreVersion"`
	ReleaseContract int    `json:"releaseContract"`
}

// evidenceField 是参数的原样投影。字段名与 Parameter 的 JSON 名保持一致，避免同一份数据
// 在包里和接口里叫两个名字——复核方最容易错的地方就是字段名对不上。
type evidenceField struct {
	Group  string  `json:"group"`
	Key    string  `json:"key"`
	Status string  `json:"status"`
	Value  *string `json:"value"`
	Source string  `json:"source,omitempty"`
	Reason string  `json:"reason,omitempty"`
	Note   string  `json:"note,omitempty"`
}

type evidenceRecompute struct {
	Endpoint string   `json:"endpoint"`
	Command  string   `json:"command"`
	Notes    []string `json:"notes"`
}

const inputDigestAlgorithm = "sha256 of newline-joined 'group.key<TAB>status<TAB>source<TAB>value' " +
	"rows, sorted by group.key; nil value is the literal '-'"

// canonicalInput 把参数规范化成可哈希的文本。排序是必须的：客户端上报顺序不保证稳定，
// 而「同一批参数」不该因为顺序不同算出两个指纹。
//
// 状态参与哈希、值不参与逃逸：`RESTRICTED` 与「读到空串」在字节上必须能区分，
// 否则一份「系统拒绝读取」的报告会和一份「读到空值」的报告算出同一个指纹。
func canonicalInput(parameters []Parameter) string {
	lines := make([]string, 0, len(parameters))
	for _, p := range parameters {
		value := "-"
		if p.Value != nil {
			value = *p.Value
		}
		lines = append(lines, p.Group+"."+p.Key+"\t"+p.Status+"\t"+p.Source+"\t"+value)
	}
	sort.Strings(lines)
	return strings.Join(lines, "\n")
}

func inputDigest(parameters []Parameter) string {
	sum := sha256.Sum256([]byte(canonicalInput(parameters)))
	return hex.EncodeToString(sum[:])
}

// buildEvidencePackage 是纯函数：只吃报告内容与它自己的元数据，不碰数据库。
// 纯函数的意义在于能对着固定输入写断言——一旦有人偷偷把「当前时间」或「全局状态」
// 掺进包里，测试会立刻红。
func buildEvidencePackage(report Report, id, batch string, received time.Time, trashedAt *time.Time) evidencePackage {
	out := evidencePackage{
		PackageVersion:       evidencePackageVersion,
		ReportID:             id,
		Batch:                batch,
		Received:             received,
		TrashedAt:            trashedAt,
		InputDigest:          inputDigest(report.Parameters),
		InputDigestAlgorithm: inputDigestAlgorithm,
		FieldCount:           len(report.Parameters),
		Fields:               make([]evidenceField, 0, len(report.Parameters)),
	}
	out.Versions = evidenceVersions{
		FieldSet:        latestFieldSet,
		Dictionary:      dictionaryVersion,
		Profile:         profileVersion,
		Score:           scoreVersion,
		ReleaseContract: releaseContractVersion,
	}

	restricted := 0
	for _, p := range report.Parameters {
		if p.Status == "AVAILABLE" && p.Value != nil {
			out.AvailableCount++
		}
		if p.Status == "RESTRICTED" {
			restricted++
		}
		out.Fields = append(out.Fields, evidenceField{
			Group: p.Group, Key: p.Key, Status: p.Status, Value: p.Value,
			Source: p.Source, Reason: p.Reason, Note: p.Note,
		})
	}

	out.Labels = profileSignals(report.Parameters)
	out.Score = buildDeviceScore(report.Parameters, out.Labels, report.CapturedAt)

	out.Recompute = evidenceRecompute{
		Endpoint: "/api/admin/reports/" + id + "/device-profile",
		Command: "curl -s -H \"Authorization: Bearer $SIGMARK_ADMIN_TOKEN\" " +
			"/api/admin/reports/" + id + "/device-profile",
		Notes: []string{
			"分数不落库：同一个请求永远按当前 profileVersion/scoreVersion 重算。换了版本，值可能变——这正是必须同时给出结论和版本号的原因。",
			"inputDigest 只由 fields 决定。若你手里的参数与上面算出的指纹不同，那么结论不该被拿来比较，先对齐输入。",
			"asset 段是出具这份包时的资产快照（同一份资产的其他活跃报告聚合而来），进签名范围；资产后来新增采集时它会变，所以要复核就按 asset.endpoint 重取一遍，看的是当时与现在是否一致。",
		},
	}

	out.Caveats = evidenceCaveats(report, restricted)
	return out
}

// evidenceCaveats 把「这个结论站在什么地基上」写成能被无歧义复述的句子。
// 每一句都必须对应报告里真实存在的某种限制，不能是通用免责声明——
// 通用免责声明会让复核方学会跳过整段文字。
func evidenceCaveats(report Report, restricted int) []string {
	caveats := []string{
		"数据由采集端在应用上下文中获得；被系统拒绝的通道记 RESTRICTED，不以 ADB shell 读数冒充。",
	}
	if restricted > 0 {
		caveats = append(caveats, fmt.Sprintf(
			"有 %d 个通道被系统拒绝（RESTRICTED）：那是「拿不到」，不是「没有」。", restricted))
	}
	// 字段集闸门（另一个任务里也在改这块）用的就是同一个比较：旧字段集缺的通道是「没有」，
	// 而不是「设备报了个空值」。这里只说事实，不重复闸门的判定。
	if report.FieldSetVersion > 0 && report.FieldSetVersion < latestFieldSet {
		caveats = append(caveats, fmt.Sprintf(
			"这份报告用的是字段集 %d，当前版本是 %d：新版才有的通道在这里必然缺失，缺失不等于异常。",
			report.FieldSetVersion, latestFieldSet))
	}
	return caveats
}

// reportEvidencePackage 是 GET /api/admin/reports/{id}/evidence-package 的处理器。
func (s server) reportEvidencePackage(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if !requestPattern.MatchString(id) {
		fail(w, 400, "invalid_report_id")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
	defer cancel()
	var batch string
	var received time.Time
	var trashedAt *time.Time
	var assetID *string
	var doc Report
	err := s.db.QueryRow(ctx, `SELECT batch,received_at,body,trashed_at,asset_id FROM reports WHERE id=$1`, id).
		Scan(&batch, &received, &doc, &trashedAt, &assetID)
	if errors.Is(err, pgx.ErrNoRows) {
		fail(w, 404, "report_not_found")
		return
	}
	if err != nil {
		fail(w, 503, "storage_unavailable")
		return
	}
	pkg := buildEvidencePackage(doc, id, batch, received, trashedAt)
	// 资产上下文在**封签之前**写入，所以它天然进签名范围（canonical 覆盖除
	// signature/signatureHint 之外的一切）。这是这一段的全部意义：第三方拿到包说
	// 「这台机器说法一直在变」时，能指到一段被签过的字节，而不是一个网页截图。
	if assetID != nil && *assetID != "" {
		if drift, driftErr := loadAssetDrift(ctx, s.db, *assetID); driftErr == nil {
			pkg.Asset = assetEvidence(*assetID, drift)
		} else {
			// 资产上下文读不到时不让整份包失败：包的主体（字段、分数、inputDigest）
			// 仍然成立。但必须在 caveat 里说清「这一段缺席」，否则读者会以为它是空的。
			pkg.Caveats = append(pkg.Caveats,
				"资产上下文这次没能读到，所以包内没有 asset 段；这不影响字段与分数的可复核性，但「这份报告属于一台说法是否一致的机器」这个问题在本包里没有答案。")
		}
	}
	// 签不签由服务端配置决定：未配置 → signature=null + hint（绝不生成临时密钥）；
	// 配坏了 → 503，让运维立刻看见，而不是让每个包悄悄退化成「不可证明来源」。
	signer, err := evidenceSignerFromEnv()
	if err != nil {
		log.Print("evidence signing key is invalid")
		fail(w, 503, "evidence_key_invalid")
		return
	}
	if err := sealEvidencePackage(&pkg, signer, time.Now().UTC()); err != nil {
		fail(w, 503, "evidence_package_unavailable")
		return
	}
	// 封签之后把它收进透明日志。放在封签之后而不是之前，是因为日志记的是
	// 「已签发出去的那份包」的 digest：先记后签会记下一个可能与实际签名不一致的摘要。
	// 失败不影响签发：包本身的可复核性不依赖日志，日志库抖动不该变成可用性风险。
	evidenceLogAppendBestEffort(ctx, s.db, signer, id, pkg)
	send(w, 200, pkg)
}

// assetEvidence 把漂移结论压成包里要签的那一段。
//
// 刻意只放「结论 + 用来重取的入口」，不放整条时间线：包里已经有本份报告的字段，
// 时间线上的其他报告会随时间增长——把整条时间线塞进签名会让同一个事件每过几天
// 就换一个 signedDigest，复核方会以为是我们反复改口。
func assetEvidence(assetID string, drift assetDriftReport) *evidenceAsset {
	return &evidenceAsset{
		AssetID:           assetID,
		Captures:          len(drift.Captures),
		CapturesTruncated: drift.Truncated,
		Verdict:           drift.Verdict,
		VerdictText:       drift.VerdictText,
		DeclaredSocs:      drift.DeclaredSocs,
		Transitions:       len(drift.Transitions),
		Endpoint:          "/api/admin/assets/" + assetID + "/drift",
	}
}
