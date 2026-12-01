package main

// 工具集：把后端已有的只读接口变成智能体能直接调用的五个动作。
//
// 这里有一条贯穿全文件的取舍：**工具返回值是给模型读的，不是给人读的**。
// 所以每个工具都做两件事——裁剪与截断。后端为了人看网页返回的 checks 是逐通道全量、
// 每条 advice 上百字，直接塞进上下文等于一次调用吃掉几千 token，而其中绝大多数是
// 「这一维没问题」的常态信息。默认只回问题项，是让模型把注意力放在该看的地方。

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
)

// trimmedValueLimit 是单个字符串值的截断长度。120 个汉字足够表达一条结论，
// 也足够短到 13 条通道全量返回时不至于淹没上下文。
const trimmedValueLimit = 120

// tool 是工具的唯一形状。inputSchema 用原始对象而不是结构体，
// 因为 MCP 要求 JSON Schema，用 map 直写比给每个参数建类型更贴近规范本身。
type tool struct {
	name        string
	description string
	inputSchema map[string]any
	invoke      func(ctx context.Context, args map[string]any) (any, error)
}

func (t *tool) descriptor() map[string]any {
	return map[string]any{
		"name":        t.name,
		"description": t.description,
		"inputSchema": t.inputSchema,
	}
}

type toolset struct {
	client  *apiClient
	byName  map[string]*tool
	ordered []*tool
}

// newToolset 组装工具表。顺序固定：工具列表就是模型的说明书，
// 顺序稳定能减少「同样的提问拿到不同的工具清单」这种噪声。
func newToolset(client *apiClient) *toolset {
	tools := []*tool{
		romReviewTool(client),
		assetDriftTool(client),
		coreFamiliesTool(client),
		fieldCoverageTool(client),
		evidenceVerifyTool(),
	}
	set := &toolset{client: client, byName: make(map[string]*tool, len(tools))}
	for _, item := range tools {
		set.byName[item.name] = item
		set.ordered = append(set.ordered, item)
	}
	return set
}

func (t *toolset) list() []map[string]any {
	out := make([]map[string]any, 0, len(t.ordered))
	for _, item := range t.ordered {
		out = append(out, item.descriptor())
	}
	return out
}

func (t *toolset) names() []string {
	out := make([]string, 0, len(t.ordered))
	for _, item := range t.ordered {
		out = append(out, item.name)
	}
	return out
}

// ------------------------------------------------------------------ 工具定义

func romReviewTool(client *apiClient) *tool {
	return &tool{
		name: "rom_review",
		description: "比对一份自定义 ROM 采集报告与库中真机基线，给出 verdict（plausible / suspicious / " +
			"insufficient-baseline）与逐通道证据。改完 ROM 想确认「这一版有没有把硬件面改坏」时用它，" +
			"不需要开网页看。已入库的报告给 report_id；还没入库的直接把报告 JSON 放进 report_json。",
		inputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"report_id": map[string]any{"type": "string", "description": "已入库报告的 UUID。"},
				"report_json": map[string]any{
					"type":        "object",
					"description": "未入库的报告对象本身（不需要先上传）。给了它就忽略 report_id。",
				},
				"baseline": map[string]any{
					"type": "string", "enum": []string{"auto", "model", "soc", "all"},
					"description": "基线段。auto 按 同机型→同 SoC→全库 依次挑选，默认 auto。",
				},
				"verbose": map[string]any{
					"type":        "boolean",
					"description": "true 时返回全部通道（含 info），默认只返回高危项与计数。",
				},
			},
		},
		invoke: func(ctx context.Context, args map[string]any) (any, error) {
			baseline := defaultString(args, "baseline", "auto")
			verbose := boolArg(args, "verbose")
			query := url.Values{"baseline": []string{baseline}}
			if raw, ok := args["report_json"]; ok && raw != nil {
				payload, err := client.postJSON(ctx, "/api/admin/rom-review?"+query.Encode(), raw)
				if err != nil {
					return nil, err
				}
				return trimReviewPayload(payload, verbose), nil
			}
			id := strings.TrimSpace(stringArg(args, "report_id"))
			if id == "" {
				return nil, &toolFailure{
					Code: "missing_argument",
					What: "rom_review 需要 report_id 或 report_json 中的一个。",
					Next: []string{
						"已入库的报告：先调 reports 列表拿到 id，再传 report_id。",
						"还没入库：直接把报告对象放进 report_json。",
					},
				}
			}
			payload, err := client.get(ctx, "/api/admin/reports/"+url.PathEscape(id)+"/rom-review", query)
			if err != nil {
				return nil, err
			}
			return trimReviewPayload(payload, verbose), nil
		},
	}
}

func assetDriftTool(client *apiClient) *tool {
	return &tool{
		name: "asset_drift",
		description: "同一条安装键（一个资产）下的硬件漂移时间线：核集换过几次、声明的 SoC 变过几次、" +
			"结论是 stable / single / changed / soc-conflict。回答「这台机器一直是同一台吗」。",
		inputSchema: map[string]any{
			"type":     "object",
			"required": []string{"asset_id"},
			"properties": map[string]any{
				"asset_id": map[string]any{"type": "string", "description": "资产 UUID（device-assets 列表里取）。"},
				"verbose":  map[string]any{"type": "boolean", "description": "true 时返回完整时间线。"},
			},
		},
		invoke: func(ctx context.Context, args map[string]any) (any, error) {
			id := strings.TrimSpace(stringArg(args, "asset_id"))
			if id == "" {
				return nil, &toolFailure{
					Code: "missing_argument",
					What: "asset_drift 需要 asset_id。",
					Next: []string{"先取 /api/admin/device-assets 列表，用其中的 id。"},
				}
			}
			payload, err := client.get(ctx, "/api/admin/assets/"+url.PathEscape(id)+"/drift", nil)
			if err != nil {
				return nil, err
			}
			return trimGeneric(payload, boolArg(args, "verbose")), nil
		},
	}
}

func coreFamiliesTool(client *apiClient) *tool {
	return &tool{
		name: "core_families",
		description: "跨资产的核集家族：哪些资产共用同一套实测核集、哪些声明的 SoC 与实测讲不通。" +
			"用来抓「一批机器共用一套硬件身份」。",
		inputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"min_reports": map[string]any{"type": "integer", "minimum": 1, "description": "只保留报告数不少于这个值的家族，默认 2。"},
				"verbose":     map[string]any{"type": "boolean", "description": "true 时返回完整家族明细。"},
			},
		},
		invoke: func(ctx context.Context, args map[string]any) (any, error) {
			query := url.Values{}
			if limit := intArg(args, "min_reports", 2); limit > 1 {
				query.Set("min_reports", strconv.Itoa(limit))
			}
			payload, err := client.get(ctx, "/api/admin/core-families", query)
			if err != nil {
				return nil, err
			}
			return trimGeneric(payload, boolArg(args, "verbose")), nil
		},
	}
}

func fieldCoverageTool(client *apiClient) *tool {
	return &tool{
		name: "field_coverage",
		description: "字段覆盖矩阵：哪些通道在真机基线里真的有人提供、哪些永远为空。" +
			"判断一条结论有没有依据时先看它——空基线下的「与真机一致」是没有依据的。",
		inputSchema: map[string]any{
			"type":       "object",
			"properties": map[string]any{"verbose": map[string]any{"type": "boolean"}},
		},
		invoke: func(ctx context.Context, args map[string]any) (any, error) {
			payload, err := client.get(ctx, "/api/admin/field-coverage", nil)
			if err != nil {
				return nil, err
			}
			return trimGeneric(payload, boolArg(args, "verbose")), nil
		},
	}
}

// evidenceVerifyTool 是唯一不发网络请求的工具。它把「这份证据包是不是我们签的、
// 内容有没有被动过」变成纯本地计算：只要包、公钥、以及一条命令。
//
// 为什么值得单独做一个离线工具：验签如果依赖我们的服务，那「相信我们」就仍然是前提，
// 取证的意义就少了一半。离线验签让持有者不需要我们在线也能得出结论。
func evidenceVerifyTool() *tool {
	return &tool{
		name: "evidence_verify",
		description: "离线验证一份证据包：signedDigest 是否对得上、Ed25519 签名是否成立、inputDigest " +
			"是否与参数一致。不发任何网络请求。",
		inputSchema: map[string]any{
			"type":     "object",
			"required": []string{"package_json", "public_key_base64"},
			"properties": map[string]any{
				"package_json": map[string]any{
					"description": "证据包本身（对象或 JSON 字符串）。",
				},
				"public_key_base64": map[string]any{
					"type":        "string",
					"description": "Ed25519 公钥（32 字节）的 base64；后端 GET /api/admin/evidence-key 给出。",
				},
			},
		},
		invoke: func(ctx context.Context, args map[string]any) (any, error) {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			raw, err := rawJSONArg(args, "package_json")
			if err != nil {
				return nil, err
			}
			publicKey, err := ed25519PublicKey(stringArg(args, "public_key_base64"))
			if err != nil {
				return nil, err
			}
			return verifyEvidenceOffline(raw, publicKey)
		},
	}
}

// ------------------------------------------------------------------ 裁剪

// trimReviewPayload 是 rom-review 的裁剪：保住结论，砍掉常态。
//
// 「没问题的通道」对模型只有一种用途——确认它被看过。所以默认把它们压成一个计数，
// 而不是删掉：删掉会让模型以为那几维没被检查。
func trimReviewPayload(payload map[string]any, verbose bool) map[string]any {
	if payload == nil {
		return nil
	}
	// 两个入口的信封不一样：GET /api/admin/reports/{id}/rom-review 返回扁平结论，
	// 而 POST /api/admin/rom-review 返回 {inputShape, review:{...}}。
	// 之前只按扁平结构取键，于是 report_json 这条路把整份结论丢在 review 里，
	// 调用方拿到的是一个只剩信封头的空结果——最糟的一种失败：看起来成功了，但没有答案。
	if nested, ok := payload["review"].(map[string]any); ok {
		if _, has := nested["inputShape"]; !has {
			if shape, has := payload["inputShape"]; has {
				nested["inputShape"] = shape
			}
		}
		payload = nested
	}
	out := map[string]any{}
	for _, key := range []string{"schema", "generatedAt", "verdict", "verdictText", "inputShape"} {
		if value, ok := payload[key]; ok {
			out[key] = value
		}
	}
	if summary, ok := payload["summary"].(string); ok {
		out["summary"] = truncateText(summary, 400)
	}
	if target, ok := payload["target"]; ok {
		// authenticity 是「声明与实测对不对得上」这条轴的唯一出口：不含它，
		// band 为什么是 D 就无从解释，模型只能看到一个分数。
		out["target"] = trimGenericMap(target, []string{"model", "socModel", "declaredSoc", "fieldSet", "capturedAt", "assetId", "reportId", "source", "band", "value", "coreSet", "authenticity"})
	}
	if baseline, ok := payload["baseline"]; ok {
		out["baseline"] = trimGenericMap(baseline, []string{"segment", "reports", "models", "note"})
	}
	if signals, ok := payload["signals"]; ok {
		out["signals"] = trimGeneric(signals, verbose)
	}
	if previous, ok := payload["previousSubmission"]; ok && previous != nil {
		out["previousSubmission"] = trimGeneric(previous, verbose)
	}
	if steps, ok := payload["nextSteps"]; ok {
		out["nextSteps"] = trimGeneric(steps, false)
	}
	if caveats, ok := payload["caveats"]; ok {
		out["caveats"] = trimGeneric(caveats, false)
	}

	checks, _ := payload["checks"].([]any)
	if len(checks) == 0 {
		return out
	}
	kept := make([]any, 0, len(checks))
	// 计数用 map[string]any 而不是 map[string]int：这份结构会直接进 JSON 并被调用方
	// 按通用对象读取，混进具体类型的 map 会让断言静默失败（拿到 nil 而不是计数）。
	counts := map[string]any{}
	for _, item := range checks {
		check, ok := item.(map[string]any)
		if !ok {
			continue
		}
		severity, _ := check["severity"].(string)
		if existing, ok := counts[severity].(int); ok {
			counts[severity] = existing + 1
		} else {
			counts[severity] = 1
		}
		if verbose || severity != "info" {
			kept = append(kept, trimGenericMap(check,
				[]string{"channel", "kind", "status", "severity", "advice", "target", "baseline", "why"}))
		}
	}
	out["checks"] = kept
	// 被压掉的通道不是「不存在」，而是一个计数——这一点必须说出口，
	// 否则模型会把「只有一条高风险」误读成「只检查了一条」。
	out["checksTotal"] = len(checks)
	out["checksOmitted"] = len(checks) - len(kept)
	out["severityCounts"] = counts
	if !verbose {
		out["trimNote"] = "默认只列出 severity!=info 的通道；用 verbose=true 取全部 " + strconv.Itoa(len(checks)) + " 条。"
	}
	return out
}

// trimGenericMap 只保留白名单键。白名单而不是黑名单：后端加字段时默认不外泄，
// 少看见一个字段的代价，远小于把一个不该出现的字段送进别的对话。
func trimGenericMap(value any, keys []string) any {
	object, ok := value.(map[string]any)
	if !ok {
		return trimGeneric(value, true)
	}
	out := map[string]any{}
	for _, key := range keys {
		if item, exists := object[key]; exists {
			out[key] = trimGeneric(item, true)
		}
	}
	return out
}

// trimGeneric 递归截断长字符串。数组在非 verbose 时保留前 12 项并标注总数，
// 因为「有 200 项」和「这 12 项」是两种不同的信息，不能互相冒充。
func trimGeneric(value any, verbose bool) any {
	switch typed := value.(type) {
	case string:
		return truncateText(typed, trimmedValueLimit)
	case []any:
		if verbose || len(typed) <= 12 {
			out := make([]any, 0, len(typed))
			for _, item := range typed {
				out = append(out, trimGeneric(item, verbose))
			}
			return out
		}
		out := make([]any, 0, 13)
		for _, item := range typed[:12] {
			out = append(out, trimGeneric(item, verbose))
		}
		return append(out, "…（共 "+strconv.Itoa(len(typed))+" 项，已截断）")
	case map[string]any:
		out := make(map[string]any, len(typed))
		for key, item := range typed {
			out[key] = trimGeneric(item, verbose)
		}
		return out
	default:
		return value
	}
}

// truncateText 按 rune 截断：按字节切会把一个汉字切成半个，模型看到的就是乱码。
func truncateText(text string, limit int) string {
	if limit <= 0 || len([]rune(text)) <= limit {
		return text
	}
	runes := []rune(text)
	return string(runes[:limit]) + "…（已截断）"
}

// ------------------------------------------------------------------ 离线验签

func ed25519PublicKey(encoded string) (ed25519.PublicKey, error) {
	trimmed := strings.TrimSpace(encoded)
	if trimmed == "" {
		return nil, &toolFailure{
			Code: "missing_argument",
			What: "缺少 public_key_base64。",
			Next: []string{"用后端 GET /api/admin/evidence-key 拿到公钥 base64 再传进来。"},
		}
	}
	raw, err := base64.StdEncoding.DecodeString(trimmed)
	if err != nil {
		if raw, err = base64.RawStdEncoding.DecodeString(trimmed); err != nil {
			return nil, &toolFailure{
				Code: "bad_argument",
				What: "public_key_base64 不是合法 base64。",
				Next: []string{"原样复制 /api/admin/evidence-key 返回的 publicKeyBase64，不要自己换行或加空格。"},
			}
		}
	}
	if len(raw) != ed25519.PublicKeySize {
		return nil, &toolFailure{
			Code: "bad_argument",
			What: fmt.Sprintf("公钥是 %d 字节，Ed25519 公钥必须是 %d 字节。", len(raw), ed25519.PublicKeySize),
			Next: []string{"确认取的是 Ed25519 公钥本身，不是 PEM 文本或私钥。"},
		}
	}
	return ed25519.PublicKey(raw), nil
}

// canonicalEvidenceJSONLocal 是后端 canonicalEvidenceJSON 的逐字复刻。
//
// 为什么必须复刻而不是「差不多的规范化」：签名针对的正是这串字节，
// 少删一个成员、多一个空格、数字从 1700000000000 变成 1.7e+12，结果都是验签失败，
// 而失败信息不会告诉你是哪一步错了。
func canonicalEvidenceJSONLocal(raw []byte) (map[string]any, []byte, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var generic any
	if err := decoder.Decode(&generic); err != nil {
		return nil, nil, err
	}
	object, ok := generic.(map[string]any)
	if !ok {
		return nil, nil, errors.New("证据包顶层不是 JSON 对象")
	}
	delete(object, "signature")
	delete(object, "signatureHint")
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(object); err != nil {
		return nil, nil, err
	}
	return object, bytes.TrimSuffix(out.Bytes(), []byte("\n")), nil
}

// evidenceSignatureView 是「签名块 + 参数指纹」在删除前的快照。
type evidenceSignatureView struct {
	block     map[string]any
	digest    string
	signature string
	input     string
}

// readSignatureBlock 存在的原因只有一个：读签名块必须先读后删。
func readSignatureBlock(raw []byte) (evidenceSignatureView, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var generic any
	if err := decoder.Decode(&generic); err != nil {
		return evidenceSignatureView{}, err
	}
	object, ok := generic.(map[string]any)
	if !ok {
		return evidenceSignatureView{}, errors.New("证据包顶层不是 JSON 对象")
	}
	view := evidenceSignatureView{}
	if block, ok := object["signature"].(map[string]any); ok {
		view.block = block
		view.digest, _ = block["signedDigest"].(string)
		view.signature, _ = block["signature"].(string)
	}
	view.input, _ = object["inputDigest"].(string)
	return view, nil
}

// verifyEvidenceOffline 做三查并逐条说明结果。它不返回「true/false」了事：
// 验签失败时最需要知道的是「哪一查没过」，否则拿到结果的人只能整体怀疑。
func verifyEvidenceOffline(raw []byte, publicKey ed25519.PublicKey) (any, error) {
	object, canonical, err := canonicalEvidenceJSONLocal(raw)
	if err != nil {
		return nil, &toolFailure{
			Code: "bad_argument",
			What: "package_json 不是合法的证据包 JSON 对象。",
			Next: []string{"确认传的是后端 /evidence-package 返回的对象本身。"},
		}
	}
	digest := sha256.Sum256(canonical)
	digestHex := hex.EncodeToString(digest[:])

	checks := make([]map[string]any, 0, 4)
	ok := true
	appendCheck := func(name, state, detail string) {
		checks = append(checks, map[string]any{"check": name, "state": state, "detail": detail})
		if state != "ok" {
			ok = false
		}
	}

	// 签名块必须在 canonical 化**之前**读出来：canonicalEvidenceJSONLocal 会删掉顶层
	// signature（否则签名自指），拿删除后的对象去找签名，得到的永远是「没有签名」，
	// 于是一份完全合法的包会被判成 unsigned 草稿。
	declared, err := readSignatureBlock(raw)
	if err != nil {
		return nil, &toolFailure{
			Code: "bad_argument",
			What: "package_json 不是合法的证据包 JSON 对象。",
			Next: []string{"确认传的是后端 /evidence-package 返回的对象本身。"},
		}
	}
	signatureBlock := declared.block
	declaredDigest := declared.digest
	declaredSignature := declared.signature

	if signatureBlock == nil {
		appendCheck("signature-present", "failed", "这份包没有 signature 块：它是未签名的草稿，不能作为取证依据。")
	} else if declaredDigest == "" {
		appendCheck("signedDigest-present", "failed", "signature 块里没有 signedDigest。")
	} else if declaredDigest == digestHex {
		appendCheck("signedDigest", "ok", "包内容的 canonical 字节 sha256 与 signedDigest 一致。")
	} else {
		appendCheck("signedDigest", "failed",
			"包内容与 signedDigest 对不上：成员被改过、去掉过，或者数字写法变了（例如 85 变成 85.0）。"+
				"重算得到 "+digestHex+"，包里写的是 "+truncateText(declaredDigest, 64)+"。")
	}

	if declaredSignature != "" && declaredDigest != "" {
		// 签名针对的是 digest 解码后的 32 字节，不是那 64 个十六进制字符。
		// 这一条写成注释不是废话：按字符验签是这类实现最常见的错法。
		if signatureRaw, err := hex.DecodeString(declaredDigest); err == nil && len(signatureRaw) == sha256.Size {
			signatureBytes, decodeErr := base64.StdEncoding.DecodeString(declaredSignature)
			if decodeErr != nil {
				appendCheck("ed25519", "failed", "signature 不是合法 base64。")
			} else if len(signatureBytes) != ed25519.SignatureSize {
				appendCheck("ed25519", "failed",
					fmt.Sprintf("签名是 %d 字节，Ed25519 签名必须是 %d 字节。", len(signatureBytes), ed25519.SignatureSize))
			} else if ed25519.Verify(publicKey, signatureRaw, signatureBytes) {
				appendCheck("ed25519", "ok", "签名在这把公钥下成立。")
			} else {
				appendCheck("ed25519", "failed",
					"签名不成立：要么这把公钥不是签发这把，要么包内容被改过。先确认公钥来自 /api/admin/evidence-key。")
			}
		} else {
			appendCheck("ed25519", "failed", "signedDigest 不是 32 字节的十六进制摘要。")
		}
	}

	// 第三查：参数指纹。它是唯一「只看参数就能独立重算」的一查，
	// 所以即便签名成立，也要单独确认参数没被换过。
	if declared, _ := object["inputDigest"].(string); declared != "" {
		if parameters, ok := object["parameters"].([]any); ok {
			if recomputed, err := recomputeInputDigest(parameters); err == nil {
				if recomputed == declared {
					appendCheck("inputDigest", "ok", "参数指纹可独立重算且与包里一致。")
				} else {
					appendCheck("inputDigest", "failed",
						"参数被改过：重算得到 "+recomputed+"，包里写的是 "+truncateText(declared, 64)+"。")
				}
			} else {
				appendCheck("inputDigest", "skipped", "参数结构无法按 inputDigestAlgorithm 重算："+err.Error())
			}
		} else {
			appendCheck("inputDigest", "skipped", "这份包没有 parameters 数组，无法独立重算参数指纹。")
		}
	}

	verdict := "unsigned"
	if signatureBlock != nil {
		verdict = "valid"
		if !ok {
			verdict = "invalid"
		}
	}
	return map[string]any{
		"ok":          ok,
		"verdict":     verdict,
		"offline":     true,
		"networkNote": "本次校验没有发出任何网络请求；公钥由调用方提供。",
		"digest":      digestHex,
		"checks":      checks,
	}, nil
}

// recomputeInputDigest 复刻后端 inputDigest：按 group.key 排序，制表符分隔，
// nil 值写成字面量 '-'。状态参与哈希是刻意的——「RESTRICTED」与「读到空串」
// 必须在字节上可区分，否则两份含义完全不同的报告会算出同一个指纹。
func recomputeInputDigest(parameters []any) (string, error) {
	lines := make([]string, 0, len(parameters))
	for _, item := range parameters {
		parameter, ok := item.(map[string]any)
		if !ok {
			return "", errors.New("parameters 里有非对象元素")
		}
		group, _ := parameter["group"].(string)
		key, _ := parameter["key"].(string)
		status, _ := parameter["status"].(string)
		source, _ := parameter["source"].(string)
		value := "-"
		switch typed := parameter["value"].(type) {
		case string:
			value = typed
		case nil:
			value = "-"
		default:
			value = fmt.Sprint(typed)
		}
		lines = append(lines, group+"."+key+"\t"+status+"\t"+source+"\t"+value)
	}
	sort.Strings(lines)
	sum := sha256.Sum256([]byte(strings.Join(lines, "\n")))
	return hex.EncodeToString(sum[:]), nil
}

// ------------------------------------------------------------------ 参数取值

func stringArg(args map[string]any, key string) string {
	if value, ok := args[key].(string); ok {
		return value
	}
	return ""
}

func defaultString(args map[string]any, key, fallback string) string {
	if value := strings.TrimSpace(stringArg(args, key)); value != "" {
		return value
	}
	return fallback
}

func boolArg(args map[string]any, key string) bool {
	switch typed := args[key].(type) {
	case bool:
		return typed
	case string:
		return strings.EqualFold(strings.TrimSpace(typed), "true")
	default:
		return false
	}
}

func intArg(args map[string]any, key string, fallback int) int {
	switch typed := args[key].(type) {
	case float64:
		return int(typed)
	case json.Number:
		if parsed, err := typed.Int64(); err == nil {
			return int(parsed)
		}
	case string:
		if parsed, err := strconv.Atoi(strings.TrimSpace(typed)); err == nil {
			return parsed
		}
	}
	return fallback
}

// rawJSONArg 允许 package_json 既可以是对象也可以是字符串：
// 模型从对话里复述一个包时更常给字符串，强行只收对象会让它反复失败。
func rawJSONArg(args map[string]any, key string) ([]byte, error) {
	switch typed := args[key].(type) {
	case string:
		trimmed := strings.TrimSpace(typed)
		if trimmed == "" {
			return nil, &toolFailure{Code: "missing_argument", What: key + " 是空字符串。",
				Next: []string{"把证据包对象直接放进该参数。"}}
		}
		if !json.Valid([]byte(trimmed)) {
			return nil, &toolFailure{Code: "bad_argument", What: key + " 不是合法 JSON。",
				Next: []string{"确认字符串是完整 JSON 对象（成对的花括号、引号被正确转义）。"}}
		}
		return []byte(trimmed), nil
	case map[string]any:
		return marshalJSON(typed)
	case nil:
		return nil, &toolFailure{Code: "missing_argument", What: "缺少 " + key + "。",
			Next: []string{"把证据包对象放进 " + key + "。"}}
	default:
		return nil, &toolFailure{Code: "bad_argument",
			What: key + " 的类型不支持。", Next: []string{"传对象或 JSON 字符串。"}}
	}
}

// ------------------------------------------------------------------ 序列化

// marshalJSON 关掉 HTML 转义：否则 < > & 被写成 \u003c 一类，
// 模型读到的值与原始值看起来不同，而它没有办法区分「原本就是转义」和「工具加的转义」。
func marshalJSON(value any) ([]byte, error) {
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(out.Bytes(), []byte("\n")), nil
}

// renderJSON 是给模型读的最终文本：缩进过的 JSON 更容易被正确解析，
// 也比紧凑串更容易看出哪一层是哪一层。
func renderJSON(value any) string {
	raw, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return fmt.Sprintf(`{"error":"render_failed","detail":%q}`, err.Error())
	}
	return string(raw)
}
