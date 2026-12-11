package repositories

import (
	"context"
	"fmt"
	"time"

	"invoice/server/internal/models"
)

// MarkReimbursed 把「已处理」改成「已报销」并写完成时间。
//
// 用 WHERE inv_type = 1 做 CAS：并发下只有一个请求能改成，
// 其余拿到 affected=0，调用方据此回 409，而不是把重复确认当成成功。
func (s *InvoiceStore) MarkReimbursed(ctx context.Context, id string) (bool, error) {
	now := time.Now().Format("20060102150405")
	res, err := s.h.ExecContext(ctx, `
		UPDATE inv.invoices SET inv_type = ?, finish_date = ?, update_time = ?
		WHERE id = ? AND inv_type = ?`,
		int(models.InvReimbursed), now, now, id, int(models.InvProcessed))
	if err != nil {
		return false, fmt.Errorf("repositories: 确认报销失败: %w", err)
	}
	return affected(res)
}

// MarkRevision 把「未处理/已处理」改成「待修订」。
func (s *InvoiceStore) MarkRevision(ctx context.Context, id string) (bool, error) {
	res, err := s.h.ExecContext(ctx, `
		UPDATE inv.invoices SET inv_type = ?, update_time = ?
		WHERE id = ? AND inv_type IN (?, ?)`,
		int(models.InvPendingRevision), time.Now().Format("20060102150405"),
		id, int(models.InvUnprocessed), int(models.InvProcessed))
	if err != nil {
		return false, fmt.Errorf("repositories: 撤回失败: %w", err)
	}
	return affected(res)
}

// MarkSubmitted 把「待修订」改成给定状态（0 或 1），由材料判定决定。
func (s *InvoiceStore) MarkSubmitted(ctx context.Context, id string, to models.InvType) (bool, error) {
	if to != models.InvUnprocessed && to != models.InvProcessed {
		return false, fmt.Errorf("repositories: 提交后的状态只能是 0 或 1，收到 %d", to)
	}
	res, err := s.h.ExecContext(ctx, `
		UPDATE inv.invoices SET inv_type = ?, update_time = ?
		WHERE id = ? AND inv_type = ?`,
		int(to), time.Now().Format("20060102150405"), id, int(models.InvPendingRevision))
	if err != nil {
		return false, fmt.Errorf("repositories: 提交失败: %w", err)
	}
	return affected(res)
}

// affected 把 RowsAffected 折成 bool：0 行即「状态已被别人改走」。
func affected(res interface{ RowsAffected() (int64, error) }) (bool, error) {
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("repositories: 读取影响行数失败: %w", err)
	}
	return n > 0, nil
}
