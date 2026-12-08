package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// 真值标注：把「多标注几台」从一条 SQL 变成一次点击。
//
// ## 为什么需要它
//
// `byCode`（逐条判据的误报账）只有在**有标注**时才说话。此前标注只能手写 SQL：
// 于是「样本太少，先观察」变成一句永远等下去的话——不是缺数据，是缺一个能落数据的手。
//
// ## 纪律：写标注的路径与判定路径不许交叉
//
// 判定链只读 `reports`，本文件只写 `report_truth`，两边没有共享代码。`TestJudgmentPathNeverReadsGroundTruth`
// 扫源码把这条钉死；这里同样不 import 任何判定函数。
//
// ## 允许覆盖，但要留下痕迹
//
// 标注是会改的（先判定为伪装、复核后改成诚实）。所以 upsert 而不是 insert-only，
// 但每次覆盖都必须带 note——否则半年后没人知道为什么改。

// truthRequest 是标注请求体。
type truthRequest struct {
	GroundTruth string `json:"groundTruth"`
	Note        string `json:"note"`
}

// truthEndpoints 把标注能力挂到管理组：它写库，不能挂在只读组。
func (s server) reportTruthHandler(w http.ResponseWriter, r *http.Request) {
	reportID := strings.TrimSpace(r.PathValue("id"))
	if !uuidShaped(reportID) {
		fail(w, 400, "invalid_report_id")
		return
	}
	var request truthRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&request); err != nil {
		fail(w, 400, "invalid_truth_request")
		return
	}
	groundTruth := strings.ToLower(strings.TrimSpace(request.GroundTruth))
	if groundTruth != "honest" && groundTruth != "disguised" {
		// 这两个值就是表上的 CHECK 约束。先在这里挡住，能说清是哪一个字段不对；
		// 交给数据库只会得到一句 23514，运维还得去翻约束名。
		fail(w, 400, "invalid_ground_truth")
		return
	}
	note := strings.TrimSpace(request.Note)
	if len([]rune(note)) > 500 {
		fail(w, 400, "truth_note_too_long")
		return
	}
	if note == "" {
		// 空白标注等于没标：半年后没人知道当初凭什么这么判。
		fail(w, 400, "truth_note_required")
		return
	}

	// 先校验参数、再碰数据库：坏请求不论有没有库都该得到 400 说得清的那句话，
	// 而不是一句 storage_unavailable 把人引去查连接。
	if s.db == nil {
		fail(w, 503, "storage_unavailable")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()

	// 报告不在库（或已进回收站）时不许凭空造一条标注：外键会拦，但拦出来的错说不清。
	var exists bool
	if err := s.db.QueryRow(ctx,
		`select exists(select 1 from reports where id = $1 and trashed_at is null)`,
		reportID).Scan(&exists); err != nil {
		log.Printf("truth: report probe failed: %v", err)
		fail(w, 503, "storage_unavailable")
		return
	}
	if !exists {
		fail(w, 404, "report_not_found")
		return
	}

	var labelledAt string
	if err := s.db.QueryRow(ctx, `
		insert into report_truth (report_id, ground_truth, note, labelled_at)
		values ($1, $2, $3, now())
		on conflict (report_id) do update
		set ground_truth = excluded.ground_truth,
		    note = excluded.note,
		    labelled_at = excluded.labelled_at
		returning to_char(labelled_at at time zone 'utc', 'YYYY-MM-DD"T"HH24:MI:SS"Z"')`,
		reportID, groundTruth, note).Scan(&labelledAt); err != nil {
		log.Printf("truth: upsert failed: %v", err)
		fail(w, 503, "storage_unavailable")
		return
	}
	send(w, 200, reportTruth{
		ReportID:    reportID,
		GroundTruth: groundTruth,
		Note:        note,
		LabelledAt:  labelledAt,
	})
}

// uuidShaped 只做形状校验（36 位、四个连字符、其余十六进制）。
//
// 不做「真实 UUID」校验：这个端点的目的不是拒绝一切怪东西，而是让拼错的 ID 得到一个
// 说得清的 400，而不是数据库抛出来的 22P02。
func uuidShaped(value string) bool {
	if len(value) != 36 {
		return false
	}
	for i, r := range value {
		switch i {
		case 8, 13, 18, 23:
			if r != '-' {
				return false
			}
		default:
			isHex := (r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') || (r >= 'A' && r <= 'F')
			if !isHex {
				return false
			}
		}
	}
	return true
}

// reportTruthGetHandler 读一份报告的真值。没有任何标注时返回 labelled=false，
// 而不是 404 ——「没标过」是一个正常状态，页面要据此显示「未标注」并给按钮。
func (s server) reportTruthGetHandler(w http.ResponseWriter, r *http.Request) {
	reportID := strings.TrimSpace(r.PathValue("id"))
	if !uuidShaped(reportID) {
		fail(w, 400, "invalid_report_id")
		return
	}
	if s.db == nil {
		fail(w, 503, "storage_unavailable")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()

	out := reportTruthState{ReportID: reportID}
	err := s.db.QueryRow(ctx, `
		select ground_truth, note, to_char(labelled_at at time zone 'utc', 'YYYY-MM-DD"T"HH24:MI:SS"Z"')
		from report_truth where report_id = $1`, reportID).
		Scan(&out.GroundTruth, &out.Note, &out.LabelledAt)
	if errors.Is(err, pgx.ErrNoRows) {
		send(w, 200, out)
		return
	}
	if err != nil {
		log.Printf("truth get failed: %v", err)
		fail(w, 503, "storage_unavailable")
		return
	}
	out.Labelled = true
	send(w, 200, out)
}

// reportTruthState 是 GET 的返回体：Labelled 为 false 时其余字段为空。
type reportTruthState struct {
	ReportID    string `json:"reportId"`
	Labelled    bool   `json:"labelled"`
	GroundTruth string `json:"groundTruth,omitempty"`
	Note        string `json:"note,omitempty"`
	LabelledAt  string `json:"labelledAt,omitempty"`
}
