package main

// 透明日志的存储与端点。
//
// 这一层只做四件事：把签发出去的证据包收进只追加的树、给任意一条发收录证明、
// 给任意两个树大小发一致性证明、以及定期出一个签过名的 checkpoint。
//
// 为什么现在就做（读者还只有我们自己时）：它守的不是「对外证明」，而是三件自我审计——
//
//  1. 我们有没有在不知情的时候改写过历史。迁移、回填、批量修复、判定链升版，
//     任何一次操作都可能让旧包重新算出一个新 digest；日志能证明「这条记录在我们第一次
//     签它的时候就已经存在」。
//  2. 迁移完整性。seq 单调且不复用，丢行会立刻表现为「某段 seq 不见了」——比「跑完没报错」强。
//  3. 把「结论变了」和「包变了」分开。scoreVersion 升级时同一份包的值会变，日志固定住包本身。
//
// 必须写明的边界：没有第二方之前，日志**证明不了「我们没有能力改」**，只能证明
// 「按当前结构我们没改过」。所以它按公开的形状建（加盐叶、RFC 9162 树、签名 checkpoint），
// 让将来公开是一次配置翻转而不是重建——见 docs/TRANSPARENCY-LOG.md。

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// evidenceLogDBSchema 是这两张表的权威定义。仓库里只有一份 schema.sql（由 Lead 维护并在启动时
// 整体执行），所以这段常量是给人看的：它说明列与约束，实际建表语句在 schema.sql 里逐字对应。
const evidenceLogDBSchema = `
evidence_log(
  seq bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  leaf bytea NOT NULL,                 -- SHA-256(0x00 || nonce || canonical(package))
  nonce bytea NOT NULL,                -- 32 字节盐；删除它 = 遗忘，日志行保留
  tree_size bigint NOT NULL,           -- 写入时这棵树有几个叶
  root bytea NOT NULL,                 -- 写入时的树根
  report_id uuid,                      -- 指向报告；报告被删也不许级联删日志
  package_digest text,                 -- signedDigest（64 位小写十六进制）
  inserted_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (report_id, package_digest)   -- 幂等键：同一份包重复签发不重复收录
)
evidence_checkpoints(
  tree_size bigint PRIMARY KEY,
  root bytea NOT NULL,
  signature text NOT NULL,             -- Ed25519 over checkpointMessage(size, root)
  key_id text NOT NULL,
  signed_at timestamptz NOT NULL
)`

// evidenceLogKeyPrefix 是 checkpoint 被签字节的域分隔前缀。
// 没有它，一段 checkpoint 的签名和一段别的什么东西的签名在字节上可能撞上。
const evidenceLogKeyPrefix = "sigmark-evidence-checkpoint/1"

type evidenceLogRow struct {
	Seq           int64
	Leaf          []byte
	Nonce         []byte
	TreeSize      int64
	Root          []byte
	ReportID      *string
	PackageDigest string
	InsertedAt    time.Time
}

// checkpointMessage 是 checkpoint 被签的那串字节。tree_size 与 root 都要进，
// 少一个就等于允许「换掉根但保留大小」这种替换。
func checkpointMessage(treeSize int64, root []byte) []byte {
	return []byte(evidenceLogKeyPrefix + "\n" + strconv.FormatInt(treeSize, 10) + "\n" + hex.EncodeToString(root))
}

// recordEvidenceLog 把一份刚刚封签的证据包收进日志。
//
// 三条设计取舍：
//  1. **未签名的包不进日志**。没有 signedDigest 就没有可锚定的对象，收进去只会让树里
//     长出一批「也不知道是什么」的叶子。
//  2. **幂等**：同一 (report_id, package_digest) 只收录一次。同一份包再签发一次是同一件事，
//     重复收录会让「我们出过几份包」这个计数失真。
//  3. **失败不致命**：日志写不进去时只记 stderr，不让签发失败。理由是包本身的可复核性
//     （字段、分数、签名）不依赖日志；反过来，因为日志库抖动就拒绝签发，等于让审计设施
//     变成可用性风险。
func recordEvidenceLog(ctx context.Context, db driftDB, signer *evidenceSigner, reportID string, pkg evidencePackage) error {
	if signer == nil {
		return nil
	}
	raw, err := jsonMarshal(pkg)
	if err != nil {
		return err
	}
	canonical, err := canonicalEvidenceJSON(raw)
	if err != nil {
		return err
	}
	digest := sha256Hex(canonical)

	rows, err := loadEvidenceLogRows(ctx, db)
	if err != nil {
		return err
	}
	for _, row := range rows {
		if row.PackageDigest == digest && row.ReportID != nil && *row.ReportID == reportID {
			return nil
		}
	}

	leaves := make([][]byte, 0, len(rows)+1)
	for _, row := range rows {
		leaves = append(leaves, row.Leaf)
	}
	nonce := make([]byte, evidenceLogNonceSize)
	if _, err := rand.Read(nonce); err != nil {
		return err
	}
	leaf := evidenceLogLeafHash(nonce, canonical)
	leaves = append(leaves, leaf)
	root := evidenceLogRoot(leaves)
	treeSize := int64(len(leaves))

	execer, ok := db.(interface {
		Exec(context.Context, string, ...any) (interface{ RowsAffected() int64 }, error)
	})
	_ = execer // 保留：部分测试替身只实现 Query；真正的写入走下面的断言分支。

	writer, ok := db.(evidenceLogWriter)
	if !ok {
		return errors.New("evidence log: 该连接不支持写入")
	}
	if _, err := writer.Exec(ctx,
		`INSERT INTO evidence_log(leaf,nonce,tree_size,root,report_id,package_digest)
		 VALUES($1,$2,$3,$4,$5::uuid,$6) ON CONFLICT (report_id,package_digest) DO NOTHING`,
		leaf, nonce, treeSize, root, nullableUUID(reportID), digest); err != nil {
		return err
	}
	signature := base64.StdEncoding.EncodeToString(ed25519.Sign(signer.private, checkpointMessage(treeSize, root)))
	if _, err := writer.Exec(ctx,
		`INSERT INTO evidence_checkpoints(tree_size,root,signature,key_id,signed_at)
		 VALUES($1,$2,$3,$4,$5) ON CONFLICT (tree_size) DO NOTHING`,
		treeSize, root, signature, signer.keyID, time.Now().UTC()); err != nil {
		return err
	}
	return nil
}

// evidenceLogWriter 是写入侧的最小依赖面。用 pgconn.CommandTag 而不是自造接口：
// pgx 的 Exec 返回的是具体类型，自造一个形状相似的接口会让类型断言永远失败，
// 而这种失败在测试里表现为「日志永远是空的」。
type evidenceLogWriter interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}

// jsonMarshal 与 sha256Hex 是本文件用的两个小工具。
func jsonMarshal(value any) ([]byte, error) { return json.Marshal(value) }

func sha256Hex(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func nullableUUID(id string) any {
	if strings.TrimSpace(id) == "" {
		return nil
	}
	return id
}

func loadEvidenceLogRows(ctx context.Context, db driftDB) ([]evidenceLogRow, error) {
	// 顺序必须显式：叶下标由「有多少行的 seq 不大于它」数出来，行序不对就等于把树画歪。
	rows, err := db.Query(ctx,
		`SELECT seq,leaf,nonce,tree_size,root,report_id::text,coalesce(package_digest,''),inserted_at
		 FROM evidence_log ORDER BY seq`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]evidenceLogRow, 0, 64)
	for rows.Next() {
		var row evidenceLogRow
		if err := rows.Scan(&row.Seq, &row.Leaf, &row.Nonce, &row.TreeSize, &row.Root,
			&row.ReportID, &row.PackageDigest, &row.InsertedAt); err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

// ------------------------------------------------------------------ 端点

func (s server) evidenceLogList(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	limit := queryInt(r, "limit", 20, 1, 100)
	rows, err := loadEvidenceLogRows(ctx, s.db)
	if err != nil {
		fail(w, 503, "evidence_log_unavailable")
		return
	}
	items := make([]map[string]any, 0, limit)
	for index := len(rows) - 1; index >= 0 && len(items) < limit; index-- {
		row := rows[index]
		items = append(items, map[string]any{
			"seq":           row.Seq,
			"treeSize":      row.TreeSize,
			"leaf":          hex.EncodeToString(row.Leaf),
			"packageDigest": row.PackageDigest,
			"insertedAt":    row.InsertedAt.UTC().Format(time.RFC3339),
		})
	}
	send(w, 200, map[string]any{
		"schema": evidenceLogVersion,
		"total":  len(rows),
		"items":  items,
		"note":   "seq 单调且不复用；删报告不会删日志行。",
	})
}

func (s server) evidenceLogCheckpoint(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	rows, err := loadEvidenceLogRows(ctx, s.db)
	if err != nil {
		fail(w, 503, "evidence_log_unavailable")
		return
	}
	if len(rows) == 0 {
		send(w, 200, map[string]any{
			"schema": evidenceLogVersion, "treeSize": 0, "signed": false,
			"note": "日志还是空的：还没有签发过证据包。空树的 root 是 SHA-256(\"\")，它同样可以有 checkpoint。",
		})
		return
	}
	signer, signErr := evidenceSignerFromEnv()
	if signErr != nil {
		// 密钥配坏了要立刻可见，而不是给一个「看起来正常」的无签名 checkpoint。
		fail(w, 503, "evidence_key_invalid")
		return
	}
	root := evidenceLogRoot(leavesOf(rows))
	message := checkpointMessage(int64(len(rows)), root)
	payload := map[string]any{
		"schema":        evidenceLogVersion,
		"treeSize":      len(rows),
		"root":          hex.EncodeToString(root),
		"hashAlgorithm": evidenceLogHashAlgorithm,
	}
	if signer != nil {
		payload["signature"] = map[string]any{
			"algorithm":   "Ed25519",
			"keyId":       signer.keyID,
			"signature":   base64.StdEncoding.EncodeToString(ed25519.Sign(signer.private, message)),
			"signedAt":    time.Now().UTC().Format(time.RFC3339),
			"signedValue": "sha256-free：签名直接作用于 \"" + evidenceLogKeyPrefix + "\" + '\\n' + treeSize + '\\n' + hex(root)",
		}
	}
	send(w, 200, payload)
}

func (s server) evidenceLogProof(w http.ResponseWriter, r *http.Request) {
	seq, err := strconv.ParseInt(strings.TrimSpace(chi.URLParam(r, "seq")), 10, 64)
	if err != nil {
		fail(w, 400, "invalid_seq")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	rows, err := loadEvidenceLogRows(ctx, s.db)
	if err != nil {
		fail(w, 503, "evidence_log_unavailable")
		return
	}
	seqs := make([]int64, 0, len(rows))
	for _, row := range rows {
		seqs = append(seqs, row.Seq)
	}
	index, found := evidenceLogLeafIndex(seqs, seq)
	if !found {
		fail(w, 404, "seq_not_found")
		return
	}
	leaves := leavesOf(rows)
	path, err := evidenceLogInclusionPath(leaves, index)
	if err != nil {
		fail(w, 500, "proof_unavailable")
		return
	}
	send(w, 200, map[string]any{
		"schema":        evidenceLogVersion,
		"seq":           seq,
		"leafIndex":     index,
		"treeSize":      len(leaves),
		"root":          hex.EncodeToString(evidenceLogRoot(leaves)),
		"hashAlgorithm": evidenceLogHashAlgorithm,
		"auditPath":     hexPath(path),
		"leaf":          hex.EncodeToString(leaves[index]),
		"nonce":         base64.StdEncoding.EncodeToString(rows[index].Nonce),
		"leafFormat":    evidenceLogLeafFormat,
		"nodeFormat":    evidenceLogNodeFormat,
	})
}

func (s server) evidenceLogConsistency(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	rows, err := loadEvidenceLogRows(ctx, s.db)
	if err != nil {
		fail(w, 503, "evidence_log_unavailable")
		return
	}
	leaves := leavesOf(rows)
	first := queryInt(r, "first", 0, 0, len(leaves))
	second := queryInt(r, "second", len(leaves), 0, len(leaves))
	if first > second {
		fail(w, 400, "invalid_range")
		return
	}
	path, err := evidenceLogConsistencyPath(leaves[:second], first)
	if err != nil {
		fail(w, 400, "invalid_range")
		return
	}
	send(w, 200, map[string]any{
		"schema":        evidenceLogVersion,
		"first":         first,
		"second":        second,
		"firstRoot":     hex.EncodeToString(evidenceLogRoot(leaves[:first])),
		"secondRoot":    hex.EncodeToString(evidenceLogRoot(leaves[:second])),
		"hashAlgorithm": evidenceLogHashAlgorithm,
		"proof":         hexPath(path),
		"note":          "证明 size=second 的树是 size=first 的扩展：不是回滚、不是替换。",
	})
}

func (s server) mountEvidenceLogRoutes(r chi.Router) {
	// 静态段必须注册在 {seq} 之前，否则 /evidence-log/checkpoint 会被当成 seq 解析成数字失败。
	r.Get("/evidence-log", s.evidenceLogList)
	r.Get("/evidence-log/checkpoint", s.evidenceLogCheckpoint)
	r.Get("/evidence-log/proof", s.evidenceLogConsistency)
	r.Get("/evidence-log/{seq}/proof", s.evidenceLogProof)
}

func leavesOf(rows []evidenceLogRow) [][]byte {
	out := make([][]byte, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.Leaf)
	}
	return out
}

func hexPath(path [][]byte) []string {
	out := make([]string, 0, len(path))
	for _, item := range path {
		out = append(out, hex.EncodeToString(item))
	}
	return out
}

func queryInt(r *http.Request, key string, fallback, min, max int) int {
	raw := strings.TrimSpace(r.URL.Query().Get(key))
	if raw == "" {
		return fallback
	}
	value, err := strconv.Atoi(raw)
	if err != nil {
		return fallback
	}
	if value < min {
		return min
	}
	if value > max {
		return max
	}
	return value
}

// evidenceLogAppendBestEffort 是签发路径用的包装：日志失败不影响签发。
func evidenceLogAppendBestEffort(ctx context.Context, db driftDB, signer *evidenceSigner, reportID string, pkg evidencePackage) {
	if err := recordEvidenceLog(ctx, db, signer, reportID, pkg); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		log.Printf("evidence log append skipped: %v", err)
	}
}
