package main

import (
	"context"
	"log"
	"net/http"
	"strings"
	"time"
)

// 报告的「进回收站 / 恢复」：让清理成为一等操作，而不是一条随手写的 SQL。
//
// ## 为什么需要它
//
// 2026-12-08 第一次真正清理语料时，只能手写 `update reports set trashed_at = now()`。
// 那有两个毛病：
//  1. 不可回滚（没有恢复接口，要恢复还得再写一条 SQL，且没人记得是哪一次清理的）；
//  2. 没有护栏——标了真值的报告（准确率的分母）可能被顺手清掉，而准确率只会「悄悄变小」，
//     不会报错。
//
// 所以这里做两件事：进回收站/恢复各一个端点，且**碰带真值的报告必须显式 force**。
//
// ## 与真值的关系
//
// `report_truth` 只在硬删除时被外键级联清掉；进回收站不动它。但准确率与 byCode 的读取
// 会过滤 `trashed_at is null`，所以「把带标注的报告丢进回收站」等于把它从分母里摘出去——
// 那不是灾难，但必须是有意为之。

// reportState 是这两个端点的返回体：只说清楚「现在是什么状态」。
type reportState struct {
	ReportID  string `json:"reportId"`
	Trashed   bool   `json:"trashed"`
	TrashedAt string `json:"trashedAt,omitempty"`
	// Labelled 告诉调用方这份报告是否被真值表引用——恢复之后它还会回到准确率的分母里。
	Labelled bool `json:"labelled"`
}

func (s server) reportTrashHandler(w http.ResponseWriter, r *http.Request) {
	s.setReportTrash(w, r, true)
}

func (s server) reportRestoreHandler(w http.ResponseWriter, r *http.Request) {
	s.setReportTrash(w, r, false)
}

func (s server) setReportTrash(w http.ResponseWriter, r *http.Request, trash bool) {
	reportID := strings.TrimSpace(r.PathValue("id"))
	if !uuidShaped(reportID) {
		fail(w, 400, "invalid_report_id")
		return
	}
	force := strings.TrimSpace(r.URL.Query().Get("force")) == "1"

	// 先校验参数、再碰数据库：坏请求不该被一句 storage_unavailable 引去查连接。
	if s.db == nil {
		fail(w, 503, "storage_unavailable")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()

	var exists, labelled bool
	var alreadyTrashed bool
	if err := s.db.QueryRow(ctx, `
		select exists(select 1 from reports where id = $1),
		       exists(select 1 from report_truth where report_id = $1),
		       coalesce((select trashed_at is not null from reports where id = $1), false)`,
		reportID).Scan(&exists, &labelled, &alreadyTrashed); err != nil {
		log.Printf("report trash probe failed: %v", err)
		fail(w, 503, "storage_unavailable")
		return
	}
	if !exists {
		fail(w, 404, "report_not_found")
		return
	}
	// 带真值的报告是准确率的分母。清掉它不会报错，只会让数字悄悄变小——
	// 那种「安静地变准」正是这个仓库最怕的错，所以要求显式 force。
	if trash && labelled && !force {
		fail(w, 409, "report_has_truth")
		return
	}

	var trashedAt *time.Time
	if trash {
		if err := s.db.QueryRow(ctx,
			`update reports set trashed_at = coalesce(trashed_at, now()) where id = $1 returning trashed_at`,
			reportID).Scan(&trashedAt); err != nil {
			log.Printf("report trash failed: %v", err)
			fail(w, 503, "storage_unavailable")
			return
		}
	} else {
		if _, err := s.db.Exec(ctx, `update reports set trashed_at = null where id = $1`, reportID); err != nil {
			log.Printf("report restore failed: %v", err)
			fail(w, 503, "storage_unavailable")
			return
		}
	}

	state := reportState{ReportID: reportID, Trashed: trash, Labelled: labelled}
	if trash && trashedAt != nil {
		state.TrashedAt = trashedAt.UTC().Format(time.RFC3339)
	}
	send(w, 200, state)
}
