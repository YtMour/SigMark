package main

// 对抗台账：把「谁改了什么、哪条通道看见、S 怎么变」写成只追加的行。
//
// 为什么要落库而不是写在本子上：这套循环的每一步结论都依赖于「上一轮的 S 是多少」。
// 手记会漏、会改、会记错；而这份台账以后还要回答一个更硬的问题——
// **某一次伪装的可信度提升，是改对了，还是检测器那几天刚好在改规则？**
//
// 因此三条约束：
//   - 只追加：没有 update / delete 接口，改错了就再记一条更正（错也留痕）。
//   - 单方改动：一行只能属于 red 或 blue。两边同一轮一起改，结果归因不清。
//   - 可选预测：`survivability_after` 允许为空——动手之前的预测和事后的实测都记，
//     两者不一致本身就是最有价值的信号。

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const (
	adversarySideRed     = "red"
	adversarySideBlue    = "blue"
	adversaryMoveRefFmt  = "%s-%03d"
	adversaryMaxMoveBody = 8 << 10
	adversaryMaxMoves    = 200
)

type adversaryMove struct {
	Seq                 int64    `json:"seq"`
	Ref                 string   `json:"ref"`
	Side                string   `json:"side"`
	Change              string   `json:"change"`
	ChannelSeen         string   `json:"channelSeen,omitempty"`
	SurvivabilityBefore *float64 `json:"survivabilityBefore"`
	SurvivabilityAfter  *float64 `json:"survivabilityAfter"`
	NextMove            string   `json:"nextMove,omitempty"`
	Note                string   `json:"note,omitempty"`
	CreatedAt           string   `json:"createdAt"`
}

type adversaryMoveInput struct {
	Side                string   `json:"side"`
	Change              string   `json:"change"`
	ChannelSeen         string   `json:"channelSeen"`
	SurvivabilityBefore *float64 `json:"survivabilityBefore"`
	SurvivabilityAfter  *float64 `json:"survivabilityAfter"`
	NextMove            string   `json:"nextMove"`
	Note                string   `json:"note"`
}

func adversaryMoveRef(side string, seq int64) string {
	prefix := "B"
	if side == adversarySideRed {
		prefix = "R"
	}
	return sprintfMoveRef(prefix, seq)
}

func sprintfMoveRef(prefix string, seq int64) string {
	text := strconv.FormatInt(seq, 10)
	for len(text) < 3 {
		text = "0" + text
	}
	return prefix + "-" + text
}

// validateAdversaryMove 校验一行台账。返回的字符串是错误码，供 400 使用。
func validateAdversaryMove(input adversaryMoveInput) string {
	if input.Side != adversarySideRed && input.Side != adversarySideBlue {
		return "invalid_side"
	}
	change := strings.TrimSpace(input.Change)
	if change == "" || len([]rune(change)) > 600 {
		return "invalid_change"
	}
	for _, value := range []*float64{input.SurvivabilityBefore, input.SurvivabilityAfter} {
		if value != nil && (*value < 0 || *value > 1) {
			return "invalid_survivability"
		}
	}
	if len([]rune(input.ChannelSeen)) > 200 || len([]rune(input.NextMove)) > 300 || len([]rune(input.Note)) > 400 {
		return "invalid_text"
	}
	return ""
}

func (s server) adversaryMoves(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 || limit > adversaryMaxMoves {
		limit = 50
	}
	side := strings.TrimSpace(r.URL.Query().Get("side"))
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	query := `SELECT seq, side, change_text, coalesce(channel_seen,''),
	                 survivability_before, survivability_after,
	                 coalesce(next_move,''), coalesce(note,''), created_at
	            FROM adversary_moves`
	args := []any{}
	if side == adversarySideRed || side == adversarySideBlue {
		query += ` WHERE side = $1`
		args = append(args, side)
	}
	query += ` ORDER BY seq DESC LIMIT ` + strconv.Itoa(limit)
	rows, err := s.db.Query(ctx, query, args...)
	if err != nil {
		log.Printf("adversary moves query failed: %v", err)
		fail(w, 503, "storage_unavailable")
		return
	}
	defer rows.Close()
	items := make([]adversaryMove, 0, limit)
	for rows.Next() {
		var move adversaryMove
		var createdAt time.Time
		if err := rows.Scan(&move.Seq, &move.Side, &move.Change, &move.ChannelSeen,
			&move.SurvivabilityBefore, &move.SurvivabilityAfter,
			&move.NextMove, &move.Note, &createdAt); err != nil {
			log.Printf("adversary moves scan failed: %v", err)
			fail(w, 503, "storage_unavailable")
			return
		}
		move.Ref = adversaryMoveRef(move.Side, move.Seq)
		move.CreatedAt = createdAt.UTC().Format(time.RFC3339)
		items = append(items, move)
	}
	send(w, 200, map[string]any{
		"schema": "sigmark-adversary-moves/1",
		"items":  items,
		"note":   "只追加。改错了就再记一条更正，错也留痕。一行只能属于 red 或 blue：同一轮两边一起改，结果就归因不清了。",
	})
}

func (s server) appendAdversaryMove(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, adversaryMaxMoveBody))
	if err != nil {
		fail(w, 413, "body_too_large")
		return
	}
	var input adversaryMoveInput
	if err := json.Unmarshal(raw, &input); err != nil {
		fail(w, 400, "invalid_json")
		return
	}
	if code := validateAdversaryMove(input); code != "" {
		fail(w, 400, code)
		return
	}
	input.Side = strings.TrimSpace(input.Side)
	input.Change = strings.TrimSpace(input.Change)
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	var move adversaryMove
	var createdAt time.Time
	err = s.db.QueryRow(ctx, `
		INSERT INTO adversary_moves (side, change_text, channel_seen, survivability_before,
		                             survivability_after, next_move, note)
		VALUES ($1,$2,nullif($3,''),$4,$5,nullif($6,''),nullif($7,''))
		RETURNING seq, side, change_text, coalesce(channel_seen,''), survivability_before,
		          survivability_after, coalesce(next_move,''), coalesce(note,''), created_at`,
		input.Side, input.Change, strings.TrimSpace(input.ChannelSeen), input.SurvivabilityBefore,
		input.SurvivabilityAfter, strings.TrimSpace(input.NextMove), strings.TrimSpace(input.Note),
	).Scan(&move.Seq, &move.Side, &move.Change, &move.ChannelSeen, &move.SurvivabilityBefore,
		&move.SurvivabilityAfter, &move.NextMove, &move.Note, &createdAt)
	if err != nil {
		log.Printf("adversary move insert failed: %v", err)
		fail(w, 503, "storage_unavailable")
		return
	}
	move.Ref = adversaryMoveRef(move.Side, move.Seq)
	move.CreatedAt = createdAt.UTC().Format(time.RFC3339)
	send(w, 201, move)
}

type blindSetEntry struct {
	Label     string `json:"label"`
	Kind      string `json:"kind"`
	Note      string `json:"note,omitempty"`
	CreatedAt string `json:"createdAt,omitempty"`
}

func (s server) adversaryBlindSet(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	items, err := s.blindSetEntries(ctx)
	if err != nil {
		log.Printf("blind set query failed: %v", err)
		fail(w, 503, "storage_unavailable")
		return
	}
	send(w, 200, map[string]any{
		"schema": "sigmark-adversary-blind-set/1",
		"items":  items,
		"note": "盲测集只用于打分，不参与规则设计。看板照常显示它，但平均 S 会剔除它——" +
			"纪律一旦破，前面所有对比都白做。",
	})
}

func (s server) blindSetEntries(ctx context.Context) ([]blindSetEntry, error) {
	rows, err := s.db.Query(ctx, `SELECT label, kind, coalesce(note,''), created_at
	                                FROM adversary_blind_set ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]blindSetEntry, 0, 8)
	for rows.Next() {
		var entry blindSetEntry
		var createdAt time.Time
		if err := rows.Scan(&entry.Label, &entry.Kind, &entry.Note, &createdAt); err != nil {
			return nil, err
		}
		entry.CreatedAt = createdAt.UTC().Format(time.RFC3339)
		items = append(items, entry)
	}
	return items, rows.Err()
}

func (s server) appendBlindSet(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4<<10))
	if err != nil {
		fail(w, 413, "body_too_large")
		return
	}
	var input blindSetEntry
	if err := json.Unmarshal(raw, &input); err != nil {
		fail(w, 400, "invalid_json")
		return
	}
	input.Label = strings.TrimSpace(input.Label)
	input.Kind = strings.TrimSpace(input.Kind)
	if input.Label == "" || len([]rune(input.Label)) > 120 {
		fail(w, 400, "invalid_label")
		return
	}
	if input.Kind != "asset" && input.Kind != "model" && input.Kind != "rom" {
		fail(w, 400, "invalid_kind")
		return
	}
	if len([]rune(input.Note)) > 400 {
		fail(w, 400, "invalid_text")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	var entry blindSetEntry
	var createdAt time.Time
	err = s.db.QueryRow(ctx, `
		INSERT INTO adversary_blind_set (label, kind, note) VALUES ($1,$2,nullif($3,''))
		ON CONFLICT (label, kind) DO UPDATE SET note = excluded.note
		RETURNING label, kind, coalesce(note,''), created_at`,
		input.Label, input.Kind, strings.TrimSpace(input.Note),
	).Scan(&entry.Label, &entry.Kind, &entry.Note, &createdAt)
	if err != nil {
		log.Printf("blind set insert failed: %v", err)
		fail(w, 503, "storage_unavailable")
		return
	}
	entry.CreatedAt = createdAt.UTC().Format(time.RFC3339)
	send(w, 201, entry)
}
