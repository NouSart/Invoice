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

// invoiceColumns 是 invoices 表的读取列，顺序与 scanInvoice 一致。
const invoiceColumns = `id, code, date, seller, buyer, amount, currency,
	amo_type, tip, set_date, update_time, inv_type, finish_date`

// InvoiceStore 是 InvoiceRepo 的 SQLite 实现。invoices 表在 inv 库。
type InvoiceStore struct{ h *sql.DB }

// NewInvoiceStore 用主连接（已 ATTACH）构造报销记录仓储。
func NewInvoiceStore(h *sql.DB) *InvoiceStore { return &InvoiceStore{h: h} }

var _ InvoiceRepo = (*InvoiceStore)(nil)

// Create 生成 12 位系统 ID 并写入记录。
//
// ID = 创建日 YYYYMMDD + 当天 4 位序号。取号与插入在同一个事务里：
// 先 upsert id_seq 拿到序号，再插记录，任何一步失败都整体回滚，
// 因此不会出现"号被占了但记录没写"的空号。
func (s *InvoiceStore) Create(ctx context.Context, in *models.Invoice) (models.Invoice, error) {
	if in.IssueDate == "" || in.Seller == "" || in.Amount <= 0 {
		return models.Invoice{}, errors.New("repositories: 开票日期、销售方、金额都不能为空")
	}

	now := time.Now()
	day := now.Format("20060102")
	stamp := now.Format("20060102150405")

	tx, err := s.h.BeginTx(ctx, nil)
	if err != nil {
		return models.Invoice{}, fmt.Errorf("repositories: 开启事务失败: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var seq int
	if err := tx.QueryRowContext(ctx, `
		INSERT INTO inv.id_seq(day, last) VALUES(?, 1)
		ON CONFLICT(day) DO UPDATE SET last = last + 1
		RETURNING last`, day).Scan(&seq); err != nil {
		return models.Invoice{}, fmt.Errorf("repositories: 取号失败: %w", err)
	}
	if seq <= 0 || seq > 9999 {
		return models.Invoice{}, errors.New("repositories: 当日序号已用尽")
	}
	id := fmt.Sprintf("%s%04d", day, seq)

	var reimburse any
	if in.ReimburseAt != "" {
		reimburse = in.ReimburseAt
	}

	_, err = tx.ExecContext(ctx, `
		INSERT INTO inv.invoices(id, code, date, seller, buyer, amount, currency,
			amo_type, tip, set_date, update_time, inv_type, finish_date)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, in.Code, in.IssueDate, in.Seller, in.Buyer, in.Amount,
		currencyOr(in.Currency), int(in.ExpenseType), in.Tip,
		stamp, stamp, int(in.InvType), reimburse)
	if err != nil {
		return models.Invoice{}, fmt.Errorf("repositories: 创建记录失败: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return models.Invoice{}, fmt.Errorf("repositories: 提交失败: %w", err)
	}

	return s.Get(ctx, id)
}

// Get 按 ID 读取一条记录。
func (s *InvoiceStore) Get(ctx context.Context, id string) (models.Invoice, error) {
	row := s.h.QueryRowContext(ctx, `SELECT `+invoiceColumns+` FROM inv.invoices WHERE id = ?`, id)
	inv, err := scanInvoice(row)
	if errors.Is(err, sql.ErrNoRows) {
		return models.Invoice{}, ErrNotFound
	}
	if err != nil {
		return models.Invoice{}, fmt.Errorf("repositories: 查询记录失败: %w", err)
	}
	return inv, nil
}

// List 按条件分页查询，返回当页数据与总条数。
//
// ownerID 非空时按「创建者」过滤：invoices 表没有 owner_id 列（D5），
// 创建者只能从 cmt_log 的首条创建日志（cmt_type=0）推导。
func (s *InvoiceStore) List(ctx context.Context, q InvoiceQuery) ([]models.Invoice, int64, error) {
	where, args := buildInvoiceWhere(q)

	var total int64
	countSQL := `SELECT count(*) FROM inv.invoices i WHERE ` + where
	if err := s.h.QueryRowContext(ctx, countSQL, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("repositories: 统计记录失败: %w", err)
	}

	page, size := q.Page, q.PageSize
	if page < 1 {
		page = 1
	}
	if size < 1 || size > 100 {
		size = 20
	}

	order := "i.set_date DESC, i.id DESC"
	switch {
	case q.Sort == "":
		// 默认按创建时间倒序
	case q.Sort == "date":
		order = "i.date ASC, i.id ASC"
	case q.Sort == "-date":
		order = "i.date DESC, i.id DESC"
	case q.Sort == "amount":
		order = "i.amount ASC, i.id ASC"
	case q.Sort == "-amount":
		order = "i.amount DESC, i.id DESC"
	case q.Sort == "update_time":
		order = "i.update_time ASC, i.id ASC"
	case q.Sort == "-update_time":
		order = "i.update_time DESC, i.id DESC"
	}

	args = append(args, size, (page-1)*size)
	rows, err := s.h.QueryContext(ctx,
		`SELECT `+qualify(invoiceColumns, "i")+` FROM inv.invoices i WHERE `+where+
			` ORDER BY `+order+` LIMIT ? OFFSET ?`, args...)
	if err != nil {
		return nil, 0, fmt.Errorf("repositories: 查询记录列表失败: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []models.Invoice
	for rows.Next() {
		inv, err := scanInvoice(rows)
		if err != nil {
			return nil, 0, fmt.Errorf("repositories: 扫描记录失败: %w", err)
		}
		out = append(out, inv)
	}
	return out, total, rows.Err()
}

// Update 覆写一条记录的可编辑字段（不含 id 与状态流转）。
func (s *InvoiceStore) Update(ctx context.Context, in *models.Invoice) error {
	res, err := s.h.ExecContext(ctx, `
		UPDATE inv.invoices SET code = ?, date = ?, seller = ?, buyer = ?, amount = ?,
			currency = ?, amo_type = ?, tip = ?, update_time = ?
		WHERE id = ?`,
		in.Code, in.IssueDate, in.Seller, in.Buyer, in.Amount,
		currencyOr(in.Currency), int(in.ExpenseType), in.Tip,
		time.Now().Format("20060102150405"), in.ID)
	if err != nil {
		return fmt.Errorf("repositories: 更新记录失败: %w", err)
	}
	return mustAffect(res, "记录")
}

// SetStatus 只改状态与更新时间，其他字段不动。
//
// 材料增删后重算状态走这里：它不碰金额、日期，避免把用户的编辑覆盖掉。
func (s *InvoiceStore) SetStatus(ctx context.Context, id string, t models.InvType) error {
	res, err := s.h.ExecContext(ctx,
		`UPDATE inv.invoices SET inv_type = ?, update_time = ? WHERE id = ?`,
		int(t), time.Now().Format("20060102150405"), id)
	if err != nil {
		return fmt.Errorf("repositories: 更新记录状态失败: %w", err)
	}
	return mustAffect(res, "记录")
}

// Delete 删除一条记录。
//
// 材料行不在这里级联：软删材料是 B5 的职责，调用方按业务顺序处理。
func (s *InvoiceStore) Delete(ctx context.Context, id string) error {
	res, err := s.h.ExecContext(ctx, `DELETE FROM inv.invoices WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("repositories: 删除记录失败: %w", err)
	}
	return mustAffect(res, "记录")
}

// Counts 返回四态计数；ownerID 非空时只统计该创建者的记录。
func (s *InvoiceStore) Counts(ctx context.Context, ownerID string) (Counts, error) {
	var (
		c    Counts
		args []any
	)
	where := "1=1"
	if ownerID != "" {
		where = `EXISTS (SELECT 1 FROM log.cmt_log c
			WHERE c.target_type = 0 AND c.cmt_type = 0 AND c.invoice_id = i.id AND c.id = ?)`
		args = append(args, ownerID)
	}

	err := s.h.QueryRowContext(ctx, `
		SELECT
			COALESCE(SUM(CASE WHEN inv_type = 0 THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN inv_type = 1 THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN inv_type = 2 THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN inv_type = 3 THEN 1 ELSE 0 END), 0),
			COUNT(*)
		FROM inv.invoices i WHERE `+where, args...).
		Scan(&c.Unprocessed, &c.Processed, &c.Reimbursed, &c.PendingRevision, &c.Total)
	if err != nil {
		return Counts{}, fmt.Errorf("repositories: 统计四态失败: %w", err)
	}
	return c, nil
}

// buildInvoiceWhere 把查询条件翻译成 SQL 片段与参数。
func buildInvoiceWhere(q InvoiceQuery) (string, []any) {
	conds := []string{"1=1"}
	var args []any

	if q.Status != nil {
		conds = append(conds, "i.inv_type = ?")
		args = append(args, int(*q.Status))
	}
	if q.DateFrom != "" {
		conds = append(conds, "i.date >= ?")
		args = append(args, q.DateFrom)
	}
	if q.DateTo != "" {
		conds = append(conds, "i.date <= ?")
		args = append(args, q.DateTo)
	}
	if q.AmountMin != nil {
		conds = append(conds, "i.amount >= ?")
		args = append(args, *q.AmountMin)
	}
	if q.AmountMax != nil {
		conds = append(conds, "i.amount <= ?")
		args = append(args, *q.AmountMax)
	}
	if q.Expense != nil {
		conds = append(conds, "i.amo_type = ?")
		args = append(args, int(*q.Expense))
	}
	if q.Keyword != "" {
		conds = append(conds, "(i.id LIKE ? OR i.code LIKE ? OR i.seller LIKE ?)")
		like := "%" + q.Keyword + "%"
		args = append(args, like, like, like)
	}
	if q.OwnerID != "" {
		conds = append(conds, `EXISTS (SELECT 1 FROM log.cmt_log c
			WHERE c.target_type = 0 AND c.cmt_type = 0 AND c.invoice_id = i.id AND c.id = ?)`)
		args = append(args, q.OwnerID)
	}
	return strings.Join(conds, " AND "), args
}

// qualify 给列名加表别名，避免 join 时歧义。
func qualify(cols, alias string) string {
	parts := strings.Split(cols, ",")
	for i, p := range parts {
		parts[i] = alias + "." + strings.TrimSpace(p)
	}
	return strings.Join(parts, ", ")
}

// scanInvoice 把一行映射成模型。
func scanInvoice(r rowScanner) (models.Invoice, error) {
	var (
		inv     models.Invoice
		amo     int
		invType int
		finish  sql.NullString
	)
	err := r.Scan(&inv.ID, &inv.Code, &inv.IssueDate, &inv.Seller, &inv.Buyer,
		&inv.Amount, &inv.Currency, &amo, &inv.Tip,
		&inv.CreatedAt, &inv.UpdatedAt, &invType, &finish)
	if err != nil {
		return models.Invoice{}, err
	}
	inv.ExpenseType = models.ExpenseType(amo)
	inv.InvType = models.InvType(invType)
	inv.ReimburseAt = finish.String
	return inv, nil
}

// currencyOr 给币种一个默认值。
func currencyOr(c string) string {
	if c == "" {
		return "CNY"
	}
	return c
}
