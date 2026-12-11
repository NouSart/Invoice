package repositories

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"invoice/server/internal/models"
)

// materialColumns 是 invoice_materials 表的读取列，顺序与 scanMaterial 一致。
const materialColumns = `id, invoice_id, material_type, filename, path, mime, size, sha256,
	uploaded_by, created_at, COALESCE(deleted_at, '')`

// MaterialStore 是 MaterialRepo 的 SQLite 实现。材料表在 inv 库。
type MaterialStore struct{ h *sql.DB }

// NewMaterialStore 用主连接（已 ATTACH）构造材料仓储。
func NewMaterialStore(h *sql.DB) *MaterialStore { return &MaterialStore{h: h} }

var _ MaterialRepo = (*MaterialStore)(nil)

// Insert 写入一条材料行。
func (s *MaterialStore) Insert(ctx context.Context, in *models.Material) (models.Material, error) {
	if in.ID == "" || in.InvoiceID == "" || in.Type == "" || in.Path == "" {
		return models.Material{}, errors.New("repositories: 材料缺少必要字段")
	}
	var deleted any
	if in.DeletedAt != "" {
		deleted = in.DeletedAt
	}
	_, err := s.h.ExecContext(ctx, `
		INSERT INTO inv.invoice_materials(id, invoice_id, material_type, filename, path,
			mime, size, sha256, uploaded_by, created_at, deleted_at)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		in.ID, in.InvoiceID, string(in.Type), in.Filename, in.Path,
		in.Mime, in.Size, in.Sha256, in.UploadedBy, in.CreatedAt, deleted)
	if err != nil {
		return models.Material{}, fmt.Errorf("repositories: 写入材料失败: %w", err)
	}
	return s.Get(ctx, in.ID)
}

// ListByInvoice 返回某条记录未软删的材料，按上传时间升序。
//
// 不判断文件是否可读——那是 storage 的职责（评审要求的分层）。
func (s *MaterialStore) ListByInvoice(ctx context.Context, invoiceID string) ([]models.Material, error) {
	rows, err := s.h.QueryContext(ctx,
		`SELECT `+materialColumns+` FROM inv.invoice_materials
		 WHERE invoice_id = ? AND deleted_at IS NULL ORDER BY created_at ASC, id ASC`, invoiceID)
	if err != nil {
		return nil, fmt.Errorf("repositories: 查询材料失败: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []models.Material
	for rows.Next() {
		m, err := scanMaterial(rows)
		if err != nil {
			return nil, fmt.Errorf("repositories: 扫描材料失败: %w", err)
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// Get 按 id 读取材料（含已软删的，调用方自行看 DeletedAt）。
func (s *MaterialStore) Get(ctx context.Context, id string) (models.Material, error) {
	row := s.h.QueryRowContext(ctx, `SELECT `+materialColumns+` FROM inv.invoice_materials WHERE id = ?`, id)
	m, err := scanMaterial(row)
	if errors.Is(err, sql.ErrNoRows) {
		return models.Material{}, ErrNotFound
	}
	if err != nil {
		return models.Material{}, fmt.Errorf("repositories: 查询材料失败: %w", err)
	}
	return m, nil
}

// SoftDelete 打上删除时间；已删的再删返回 ErrNotFound。
func (s *MaterialStore) SoftDelete(ctx context.Context, id string) error {
	res, err := s.h.ExecContext(ctx,
		`UPDATE inv.invoice_materials SET deleted_at = ? WHERE id = ? AND deleted_at IS NULL`,
		time.Now().Format("20060102150405"), id)
	if err != nil {
		return fmt.Errorf("repositories: 软删材料失败: %w", err)
	}
	return mustAffect(res, "材料")
}

// scanMaterial 把一行映射成模型。
func scanMaterial(r rowScanner) (models.Material, error) {
	var (
		m    models.Material
		kind string
	)
	err := r.Scan(&m.ID, &m.InvoiceID, &kind, &m.Filename, &m.Path,
		&m.Mime, &m.Size, &m.Sha256, &m.UploadedBy, &m.CreatedAt, &m.DeletedAt)
	if err != nil {
		return models.Material{}, err
	}
	m.Type = models.MaterialType(kind)
	return m, nil
}
