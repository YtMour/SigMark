package main

// 上传路径：`POST /api/v1/reports`。
//
// ## 为什么 submit 要拆成阶段函数
//
// 它原来是 159 行的一个函数，装着五段互不相同的判断：访问闸门、协议解析、环境闸门
// （配置 / 上传开关 / 资产键）、挑战值判定、落库与回执。行数本身不是问题，问题是
// **顺序即契约**却看不出来：
//
//   - 先 403 再 415 再 413/400，最后才 400 invalid_report——App 按错误码分诊，
//     调换两步等于把一个可修的错误报成另一个；
//   - 客户端声明的 challengeBinding 必须在**判定之前**被无条件清掉，否则客户端
//     不发挑战值也能把自生成链标成 server-issued（challenge_binding_test.go 守着，
//     而且它要求这三句 reset < classify < assign 出现在**同一个文件**里）。
//
// 所以拆成五个阶段函数、**文件内物理顺序与执行顺序一致**，并在 submit 里按顺序调用。
// 每一段都能单独指着说「它判断了什么、失败回哪个码」。
//
// ## 拆的时候不许动的东西
//
// 每一段的判断条件、日志文本、错误码、响应体形状都逐字保留。这不是洁癖：field_set_ahead
// 的 400 里带着 serverFieldSet / reportFieldSet，attestation_challenge_invalid 的 400 里
// 带着 reason / next，客户端和运维都按这些键写逻辑。搬家不改契约。

import (
	"context"
	"errors"
	"log"
	"mime"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// submit 只负责按顺序调阶段，不再自己承载任何一段逻辑。
//
// 顺序就是契约，所以这里除了五句调用之外什么都不放：
// 解析校验 → 归因/绑定 → 判定 → 落库 → 响应。
func (s server) submit(w http.ResponseWriter, r *http.Request) {
	report, ok := submitDecode(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
	defer cancel()
	config, key, ok := s.submitBinding(w, r, ctx, &report)
	if !ok {
		return
	}
	if !s.submitVerdict(w, ctx, config, &report) {
		return
	}
	id, linked, ok := s.submitStore(w, ctx, config, report, key)
	if !ok {
		return
	}
	submitReceipt(w, id, config.Batch, linked)
}

// 阶段 1：解析校验。
//
// 这里不碰 s：整段只依赖请求本身与协议层（Report.valid），所以不需要 server 实例。
// 每一步的顺序就是错误码优先级，改顺序等于改契约。
func submitDecode(w http.ResponseWriter, r *http.Request) (Report, bool) {
	var report Report
	// This is a protocol marker, not authentication. No admin secrets are used by the APK.
	if r.Header.Get("X-SigMark-Client") != "android-lan" || r.Header.Get("Origin") != "" {
		fail(w, 403, "lan_app_required")
		return report, false
	}
	media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if media != "application/json" {
		fail(w, 415, "json_required")
		return report, false
	}
	if err := decodeStrict(http.MaxBytesReader(w, r.Body, 128<<10), &report); err != nil {
		var large *http.MaxBytesError
		if errors.As(err, &large) {
			fail(w, 413, "report_too_large")
		} else {
			// 解码失败的原因要写日志：invalid_report 这个码把「未知字段」「类型不符」
			// 「尾部多余数据」压成同一个词，不给线索等于让排查靠猜。
			log.Printf("submit decode rejected: %v", err)
			fail(w, 400, "invalid_report")
		}
		return report, false
	}
	// A report written by a newer app than this server is the one 400 the operator can fix
	// without touching the phone. Saying so explicitly costs one branch and saves the
	// misleading "please update the app and capture again" advice, which sends the operator
	// to redo a capture that will fail identically until the server is rebuilt.
	if report.SchemaVersion == 4 && report.FieldSetVersion > latestFieldSet {
		send(w, 400, map[string]any{
			"error":          "field_set_ahead",
			"serverFieldSet": latestFieldSet,
			"reportFieldSet": report.FieldSetVersion,
		})
		return report, false
	}
	if !report.valid() {
		// 值级降级：只救「客户端确实读到了一个值，只是那个写法服务端现在不认了」这一种
		// 情况（口径见 protocol_downgrade.go 顶部）。它返回 true 时，下面的日志与 400
		// 一个字都不变——那条路径的契约是「其它一律保持原来的拒收」。
		//
		// 为什么这一段放在 valid() 的分支里、而不是放在它之前：只有「整份不合法」才需要
		// 决定要不要救；合法报告不进这个分支，连一次多余的切片复制都不做。
		repaired, downgraded, shouldReject := downgradeReportValues(report)
		if shouldReject || len(downgraded) == 0 {
			// 摘要一行 + **第一个不合法的字段名**。只打字段名（group.key）与状态，不打值：
			// 值可能含用户数据，而定位问题根本不需要它。
			//
			// 为什么加这一个名字：没有它的时候，一条 `invalid_report` 只给出计数，
			// 排查只能靠猜字段集、猜锚点、猜 key 冲突，猜了十几轮都不是原因——
			// 加一个新字段后上传被拒，第一件事永远是「是哪一条不合法」。
			log.Printf("submit report rejected: schema=%d fieldSet=%d params=%d metrics=%d firstInvalid=%s",
				report.SchemaVersion, report.FieldSetVersion, len(report.Parameters), len(report.Metrics),
				firstInvalidParameter(report))
			fail(w, 400, "invalid_report")
			return report, false
		}
		// 只打键名，不打值：这次降级的理由就是「这个值我们不收」，而值里可能含用户数据。
		// 响应体一个字段都不加：前端契约不动，降级的痕迹只留在日志和落库的那一行里。
		log.Printf("submit report accepted with downgraded fields: %s", strings.Join(downgraded, ", "))
		report = repaired
	}
	return report, true
}

// 阶段 2：归因 / 绑定的准备（环境闸门）。
//
// 三件事必须保持这个顺序：清客户端声明 → 读配置与上传开关 → 校验资产键。
// 第一句的**位置**是安全性质而不是风格：它必须早于任何判定（见文件顶部）。
func (s server) submitBinding(w http.ResponseWriter, r *http.Request, ctx context.Context, report *Report) (consoleSettings, string, bool) {
	// 客户端无权声明绑定强度，先把上传里的这一项清掉。
	//
	// 不清会怎样：客户端不发 attestationChallenge，却带上
	// `"challengeBinding":"server-issued"`，就凭空把一条自生成链标成服务端下发——
	// 那正是这个字段要防的事，而 DisallowUnknownFields 拦不住它（它是结构体里的已知字段）。
	// 服务端唯一有权写这个值，所以解码后无条件重置，只认下面判定的结果。
	report.ChallengeBinding = ""
	config, err := s.readSettings(ctx)
	if err != nil {
		fail(w, 503, "storage_unavailable")
		return consoleSettings{}, "", false
	}
	if !config.UploadsEnabled {
		fail(w, 503, "uploads_paused")
		return consoleSettings{}, "", false
	}
	key := r.Header.Get("X-SigMark-Asset-Key")
	if key != "" && (report.SchemaVersion != 4 || !requestPattern.MatchString(key)) {
		fail(w, 400, "invalid_asset_key")
		return consoleSettings{}, "", false
	}
	return config, key, true
}

// 阶段 3：判定挑战值来源，并决定「收 / 拒 / 直接回原回执」。
//
// 返回 false 表示响应已经写过了（拒收或重试回执），调用方直接结束。
// 判据本体的来历见 attestation_challenge.go 顶部那两次真实误判；
// 这里只保留「什么时候提前返回」这一层。
func (s server) submitVerdict(w http.ResponseWriter, ctx context.Context, config consoleSettings, report *Report) bool {
	// 挑战值：只有一种情况需要拒——**同一个挑战值被用来提交另一份报告**。
	//
	// 判据的演变，两步都是被真实上传打回来的：
	//
	//  1. 第一版把「服务端没发过」也判成 400，结果所有真实上传全部失败——
	//     App 的挑战值是 UUID.randomUUID() 自己生成的。绑定强度不足不是合法性不足。
	//  2. 第二版只拒「重放」和「过期」，结果**离线采集全废**：挑战值 10 分钟寿命，
	//     采完先存在本机、过一会儿再上传，就必然过期；而一次网络抖动后的重试，
	//     挑战值已经被第一次请求消费掉了，重试同样被判重放。
	//     这两个都不是攻击，是产品本来就承诺的行为（本地采集、上传可选）。
	//
	// 现在的判据：
	//
	//   - 过期   → 收，绑定强度记 expired。链里的挑战值仍然等于我们发过的那个，
	//             所以「这条链是我们发的挑战值签的」依然成立；失去的只是「在 10 分钟内」。
	//   - 重放   → 先查这份报告是不是已经在库里。
	//             在 → 这是客户端重试，交给 storeReport 做幂等（内容相同返回原 id，
	//                  内容不同返回 409），不能因为「重试」而丢掉一次真实采集。
	//             不在 → 同一个挑战值去签了另一份报告，这才是真重放，拒。
	//   - 自生成  → 收，绑定强度记 self-issued。
	if challenge, present := attestationChallengeOf(report.Parameters); present {
		source, reason := s.classifyAttestationChallenge(ctx, challenge)
		switch source {
		case challengeReplayed:
			// 先分清「客户端重试」与「真重放」。
			//
			// 关键：重试必须在这里就返回原回执，**不能**继续走到 storeReport。
			// 因为 challengeBinding 已经从第一次的 server-issued 变成 replayed，
			// 正文跟着变了，storeReport 的幂等比较会判成「同 id 不同内容」并回 409。
			// 现场就是「网络抖一下 → 重试 → 409，但报告其实早就在库里了」。
			if id, linked, found := s.existingReceipt(ctx, config.Batch, report.RequestID); found {
				log.Printf("attestation challenge already consumed by this report, returning its receipt: %s", report.RequestID)
				send(w, 201, map[string]any{"reportId": id, "batch": config.Batch, "assetLinked": linked})
				return false
			}
			log.Printf("attestation challenge rejected (%s): %s", source, reason)
			send(w, 400, map[string]any{
				"error":  "attestation_challenge_invalid",
				"reason": reason,
				"next":   "同一个挑战值只能签一份报告。重新领取 GET /api/v1/attestation/challenge 后重采。",
			})
			return false
		case challengeExpired:
			// 离线采集的正常结果，不是攻击。降级标注，不拒收。
			log.Printf("attestation challenge expired, accepting with reduced binding: %s", reason)
		case challengeSelfIssued:
			log.Printf("attestation challenge is self-issued: %s", reason)
		}
		// 绑定强度随报告一起落库，而不是只写日志：
		// 读报告的人应该能直接看到「这条证据是自生成、过期还是服务端下发」，
		// 而不是翻服务器日志才知道 ATTESTED 打了个折。
		report.ChallengeBinding = source
	}
	return true
}

// 阶段 4：落库，并让派生数据跟上。
//
// 错误映射保持原样：同 id 不同内容 → 409 request_id_conflict（这是幂等冲突，不是故障）；
// 其它写库失败 → 503 storage_unavailable，日志只说「写失败」不泄漏正文。
func (s server) submitStore(w http.ResponseWriter, ctx context.Context, config consoleSettings, report Report, key string) (string, bool, bool) {
	id, linked, err := s.storeReport(ctx, config.Batch, report, key)
	if errors.Is(err, pgx.ErrNoRows) {
		fail(w, 409, "request_id_conflict")
		return "", false, false
	}
	if err != nil {
		log.Print("report write failed")
		fail(w, 503, "storage_unavailable")
		return "", false, false
	}
	// 新报告进库 → 让派生数据跟上。这一步不阻塞响应，失败只记日志（见 cluster_auto.go）。
	s.nudgeClusters("ingest")
	return id, linked, true
}

// 阶段 5：回执。
//
// 抽出来的理由只有一个：**重试回执与首次回执必须是同一个形状**。
// 重试那条在阶段 3 里提前返回（正文没变但绑定强度变了），两边一旦各写一份 map，
// 客户端解析同一件事就要有两套代码。
func submitReceipt(w http.ResponseWriter, id, batch string, linked bool) {
	send(w, 201, map[string]any{"reportId": id, "batch": batch, "assetLinked": linked})
}
