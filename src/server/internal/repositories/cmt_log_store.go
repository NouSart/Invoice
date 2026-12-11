package repositories

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"invoice/server/internal/models"
)

// cmtLogColumns 是 cmt_log 表的读取列，顺序与 scanCmtLog 一致。
const cmtLogColumns = `idx, time, id, cmt_type, target_type, invoice_id`

// CmtLogStore 是 CmtLogRepo 的 SQLite 实现。cmt_log 表在 log 库。
type CmtLogStore struct{ h *sql.DB }

// NewCmtLogStore 用主连接（已 ATTACH）构造日志仓储。
func NewCmtLogStore(h *sql.DB) *CmtLogStore { return &CmtLogStore{h: h} }

var _ CmtLogRepo = (*CmtLogStore)(nil)

// Append 写一条操作日志。
//
// idx 是 14 位 YYYYMMDDHHMMSS，同一秒内两条日志会撞主键；
// 撞了就往后挪一秒重试（最多 5 次）。这是设计里写明的已知限制
// （>1 条/秒 会推迟 idx），不是这里私自放宽。
func (s *CmtLogStore) Append(ctx context.Context, in *models.CmtLog) error {
	if in.CmtType < 0 || in.TargetType < 0 {
		return errors.New("repositories: cmt_type/target_type 不能为负")
	}
	at := in.CreatedAt
	if at == "" {
		at = time.Now().Format("20060102150405")
	}

	base, err := time.ParseInLocation("20060102150405", at, time.Local)
	if err != nil {
		return fmt.Errorf("repositories: 时间格式不合法 %q: %w", at, err)
	}

	for attempt := 0; attempt < 5; attempt++ {
		idx := base.Add(time.Duration(attempt) * time.Second).Format("20060102150405")
		_, err := s.h.ExecContext(ctx, `
			INSERT INTO log.cmt_log(idx, time, id, cmt_type, target_type, invoice_id)
			VALUES(?, ?, ?, ?, ?, ?)`,
			idx, at, in.ActorID, in.CmtType, in.TargetType, in.TargetID)
		if err == nil {
			return nil
		}
		if !isUniqueViolation(err) {
			return fmt.Errorf("repositories: 写日志失败: %w", err)
		}
	}
	return errors.New("repositories: 日志 idx 连续冲突，放弃写入")
}

// List 按条件分页查询日志。
func (s *CmtLogStore) List(ctx context.Context, q CmtLogQuery) ([]models.CmtLog, int64, error) {
	conds := []string{"1=1"}
	var args []any
	if q.CmtType != nil {
		conds = append(conds, "cmt_type = ?")
		args = append(args, *q.CmtType)
	}
	if q.TargetType != nil {
		conds = append(conds, "target_type = ?")
		args = append(args, *q.TargetType)
	}
	if q.TargetID != "" {
		conds = append(conds, "invoice_id = ?")
		args = append(args, q.TargetID)
	}
	if q.ActorID != "" {
		conds = append(conds, "id = ?")
		args = append(args, q.ActorID)
	}
	if q.DateFrom != "" {
		conds = append(conds, "time >= ?")
		args = append(args, q.DateFrom)
	}
	if q.DateTo != "" {
		conds = append(conds, "time <= ?")
		args = append(args, q.DateTo+"235959")
	}
	where := strings.Join(conds, " AND ")

	var total int64
	if err := s.h.QueryRowContext(ctx, `SELECT count(*) FROM log.cmt_log WHERE `+where, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("repositories: 统计日志失败: %w", err)
	}

	page, size := q.Page, q.PageSize
	if page < 1 {
		page = 1
	}
	if size < 1 || size > 100 {
		size = 20
	}
	args = append(args, size, (page-1)*size)

	rows, err := s.h.QueryContext(ctx,
		`SELECT `+cmtLogColumns+` FROM log.cmt_log WHERE `+where+` ORDER BY idx DESC LIMIT ? OFFSET ?`, args...)
	if err != nil {
		return nil, 0, fmt.Errorf("repositories: 查询日志失败: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []models.CmtLog
	for rows.Next() {
		var c models.CmtLog
		if err := rows.Scan(&c.ID, &c.CreatedAt, &c.ActorID, &c.CmtType, &c.TargetType, &c.TargetID); err != nil {
			return nil, 0, fmt.Errorf("repositories: 扫描日志失败: %w", err)
		}
		out = append(out, c)
	}
	return out, total, rows.Err()
}

// OwnerOf 返回某条记录的创建者。
//
// invoices 表没有 owner_id（D5），所有权只能从 cmt_log 的首条创建日志
// （cmt_type=0）推导；查不到时返回空串与 false。
func (s *CmtLogStore) OwnerOf(ctx context.Context, invoiceID string) (string, bool, error) {
	var actor string
	err := s.h.QueryRowContext(ctx, `
		SELECT id FROM log.cmt_log
		WHERE target_type = 0 AND cmt_type = 0 AND invoice_id = ?
		ORDER BY idx ASC LIMIT 1`, invoiceID).Scan(&actor)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("repositories: 查询创建者失败: %w", err)
	}
	return actor, true, nil
}
