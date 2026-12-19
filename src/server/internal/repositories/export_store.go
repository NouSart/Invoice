package repositories

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"invoice/server/internal/models"
)

// exportColumns 是 export_tasks 表的读取列，顺序与 scanExport 一致。
const exportColumns = `id, category, status, record_ids, total, processed, COALESCE(file_name, ''),
	error, created_by, created_at, COALESCE(finished_at, '')`

// ExportStore 是 ExportRepo 的 SQLite 实现。导出任务表在 inv 库。
type ExportStore struct{ h *sql.DB }

// NewExportStore 用主连接（已 ATTACH）构造导出仓储。
func NewExportStore(h *sql.DB) *ExportStore { return &ExportStore{h: h} }

var _ ExportRepo = (*ExportStore)(nil)

// Create 写入一条导出任务。
func (s *ExportStore) Create(ctx context.Context, in *models.ExportTask) (models.ExportTask, error) {
	if in.ID == "" || in.CreatedBy == "" {
		return models.ExportTask{}, errors.New("repositories: 导出任务缺少 id 或创建者")
	}
	var fileName any
	if in.FileName != "" {
		fileName = in.FileName
	}
	_, err := s.h.ExecContext(ctx, `
		INSERT INTO inv.export_tasks(id, category, status, record_ids, total, processed,
			file_name, error, created_by, created_at, finished_at)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NULL)`,
		in.ID, int(in.Category), in.Status, in.RecordIDs, in.Total, in.Processed,
		fileName, in.Error, in.CreatedBy, in.CreatedAt)
	if err != nil {
		return models.ExportTask{}, fmt.Errorf("repositories: 创建导出任务失败: %w", err)
	}
	return s.Get(ctx, in.ID)
}

// Get 按 id 读取任务。
func (s *ExportStore) Get(ctx context.Context, id string) (models.ExportTask, error) {
	row := s.h.QueryRowContext(ctx, `SELECT `+exportColumns+` FROM inv.export_tasks WHERE id = ?`, id)
	t, err := scanExport(row)
	if errors.Is(err, sql.ErrNoRows) {
		return models.ExportTask{}, ErrNotFound
	}
	if err != nil {
		return models.ExportTask{}, fmt.Errorf("repositories: 查询导出任务失败: %w", err)
	}
	return t, nil
}

// UpdateStatus 更新状态、错误信息与产物文件名；done/failed 时补 finished_at。
func (s *ExportStore) UpdateStatus(ctx context.Context, id, status, errMsg, fileName string) error {
	var finished any
	var fileNameArg any
	if status == "done" || status == "failed" {
		finished = time.Now().Format("20060102150405")
	}
	if fileName != "" {
		fileNameArg = fileName
	}
	res, err := s.h.ExecContext(ctx, `
		UPDATE inv.export_tasks
		SET status = ?, error = ?, file_name = COALESCE(?, file_name), finished_at = ?
		WHERE id = ?`, status, errMsg, fileNameArg, finished, id)
	if err != nil {
		return fmt.Errorf("repositories: 更新导出状态失败: %w", err)
	}
	return mustAffect(res, "导出任务")
}

// SetProgress 记录已处理条数。
func (s *ExportStore) SetProgress(ctx context.Context, id string, processed, total int) error {
	res, err := s.h.ExecContext(ctx,
		`UPDATE inv.export_tasks SET processed = ?, total = ? WHERE id = ?`, processed, total, id)
	if err != nil {
		return fmt.Errorf("repositories: 更新导出进度失败: %w", err)
	}
	return mustAffect(res, "导出任务")
}

// ListPending 返回还没结束的任务（服务重启后可以用来续跑）。
func (s *ExportStore) ListPending(ctx context.Context) ([]models.ExportTask, error) {
	rows, err := s.h.QueryContext(ctx,
		`SELECT `+exportColumns+` FROM inv.export_tasks
		 WHERE status IN ('pending', 'running') ORDER BY created_at ASC`)
	if err != nil {
		return nil, fmt.Errorf("repositories: 查询待处理任务失败: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []models.ExportTask
	for rows.Next() {
		t, err := scanExport(rows)
		if err != nil {
			return nil, fmt.Errorf("repositories: 扫描导出任务失败: %w", err)
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// scanExport 把一行映射成模型。
func scanExport(r rowScanner) (models.ExportTask, error) {
	var (
		t        models.ExportTask
		category int
		fileName string
	)
	err := r.Scan(&t.ID, &category, &t.Status, &t.RecordIDs, &t.Total, &t.Processed,
		&fileName, &t.Error, &t.CreatedBy, &t.CreatedAt, &t.FinishedAt)
	if err != nil {
		return models.ExportTask{}, err
	}
	t.Category = models.ExportCategory(category)
	t.FileName = fileName
	return t, nil
}
