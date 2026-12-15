//go:build js

// 端上判定入口（ROADMAP L1 证据前移）：把整条判定链编进 wasm，在 App 的 WebView 里跑。
//
// ## 为什么是 wasm 而不是手抄一份 Kotlin
//
// L1 的验收是「App 内离线跑同一套判据，结果与 /device-profile 逐字段一致（同一份报告，
// 两边 band 相同）」。这句话用两种实现都能满足，但代价不同：
//
//   - 手抄：判定链约六千行 Go（signals / hardware facts / 三条轴 / authenticity / 证据档位），
//     抄过来当天就一致；可 scoreVersion 已经走过十代——**每一代都是两侧同改**，抄的那份
//     从抄完那一刻开始漂移， parity 测试只能钉住夹具覆盖到的那几条路。
//   - wasm：两端跑同一段代码，「逐字段一致」是构造保证而不是测试保证；判定链改版时端上
//     重新编一次就行。代价是 24 MB 的 wasm（整个 API 编进 js/wasm）与一个 WebView 桥。
//
// 选 wasm 的理由就是「逐字段一致」这四个字：它从验收口径里来，不是从偏好里来。
// 大小那一笔账记在 docs/DEFECT-LEDGER.md 的 L1 一节。
//
// ## 入口只做三件事
//
// 收报告体 JSON → `deviceProfileOf` → 回 labels + score 的 JSON。
// 不含历史：`historyHits` / `identityHistory` 来自资产时间轴，端上没有那个库——
// 与 `/device-profile` 的对齐面是目标段（labels + score），历史段是服务端独有的增量。
package main

import (
	"encoding/json"
	"syscall/js"
)

// verdictResult 是面板的 wire 形状：两个规则版本 + 目标段标签 + 判定。
// Error 只在解析失败时出现——桥上的失败要看得见，不能回空串让面板画一片空白。
// ReportID / CapturedAt 是 L4 擦除实验的配对位：面板与服务端各说一份结论，
// 没有报告 id 就配不成对，「两端一致」只能靠肉眼比截图。
type verdictResult struct {
	ProfileVersion string         `json:"profileVersion"`
	ScoreVersion   string         `json:"scoreVersion"`
	ReportID       string         `json:"reportId,omitempty"`
	CapturedAt     int64          `json:"capturedAtEpochMs,omitempty"`
	Error          string         `json:"error,omitempty"`
	Labels         []profileLabel `json:"labels"`
	Score          deviceScore    `json:"score"`
}

func main() {
	js.Global().Set("verdictOf", js.FuncOf(func(this js.Value, args []js.Value) interface{} {
		encode := func(out verdictResult) string {
			body, err := json.Marshal(out)
			if err != nil {
				return `{"error":"verdict marshal: ` + err.Error() + `"}`
			}
			return string(body)
		}
		if len(args) == 0 {
			return encode(verdictResult{ProfileVersion: profileVersion, ScoreVersion: scoreVersion,
				Error: "verdictOf called without a report body"})
		}
		var doc Report
		if err := json.Unmarshal([]byte(args[0].String()), &doc); err != nil {
			head := args[0].String()
			if len(head) > 24 {
				head = head[:24]
			}
			return encode(verdictResult{ProfileVersion: profileVersion, ScoreVersion: scoreVersion,
				Error: "report body: " + err.Error() + " head=" + head})
		}
		labels, score := deviceProfileOf(doc)
		return encode(verdictResult{ProfileVersion: profileVersion, ScoreVersion: scoreVersion,
			ReportID: doc.RequestID, CapturedAt: doc.CapturedAt, Labels: labels, Score: score})
	}))
	select {}
}