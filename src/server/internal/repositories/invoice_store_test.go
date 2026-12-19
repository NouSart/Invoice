package repositories_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"invoice/server/internal/db"
	"invoice/server/internal/models"
	"invoice/server/internal/repositories"
)

// newStore 在临时目录建三库，返回报销记录仓储。
func newStore(t *testing.T) (*repositories.InvoiceStore, *db.DB) {
	t.Helper()
	d, err := db.Open(context.Background(), db.Config{
		Dir:           t.TempDir(),
		MigrationsDir: "../../migrations",
	})
	if err != nil {
		t.Fatalf("打开三库失败: %v", err)
	}
	t.Cleanup(func() { _ = d.Close() })
	return repositories.NewInvoiceStore(d.SQL()), d
}

// sample 造一条最小可用的记录。
func sample() models.Invoice {
	return models.Invoice{
		IssueDate:   "20261210",
		Seller:      "某某文具店",
		Buyer:       "NouSart",
		Amount:      12345,
		ExpenseType: models.ExpensePhysical,
		Tip:         "打印纸",
	}
}

// TestCreate_GeneratesSequentialID 确认 ID 是 12 位、当天日期 + 递增序号。
func TestCreate_GeneratesSequentialID(t *testing.T) {
	store, _ := newStore(t)
	ctx := context.Background()

	today := time.Now().Format("20060102")

	first, err := store.Create(ctx, ptr(sample()))
	if err != nil {
		t.Fatalf("Create 失败: %v", err)
	}
	second, err := store.Create(ctx, ptr(sample()))
	if err != nil {
		t.Fatalf("Create 失败: %v", err)
	}

	for i, inv := range []models.Invoice{first, second} {
		if len(inv.ID) != 12 {
			t.Fatalf("第 %d 条 ID = %q，长度 %d，期望 12", i+1, inv.ID, len(inv.ID))
		}
		if !strings.HasPrefix(inv.ID, today) {
			t.Fatalf("第 %d 条 ID = %q，期望以 %s 开头", i+1, inv.ID, today)
		}
	}
	if first.ID == second.ID {
		t.Fatalf("两条记录 ID 相同: %s", first.ID)
	}
	if first.ID[8:] != "0001" || second.ID[8:] != "0002" {
		t.Fatalf("序号不对: %s / %s", first.ID, second.ID)
	}
	if first.InvType != models.InvUnprocessed {
		t.Fatalf("新记录状态 = %d，期望 0（未处理）", first.InvType)
	}
	if first.Currency != "CNY" {
		t.Fatalf("币种 = %q，期望 CNY", first.Currency)
	}
}

// TestCreate_RequiresFields 确认缺必填时直接报错且不吞号。
func TestCreate_RequiresFields(t *testing.T) {
	store, _ := newStore(t)
	ctx := context.Background()

	cases := []models.Invoice{
		{Seller: "s", Amount: 1},
		{IssueDate: "20261210", Amount: 1},
		{IssueDate: "20261210", Seller: "s"},
	}
	for _, c := range cases {
		if _, err := store.Create(ctx, &c); err == nil {
			t.Fatalf("缺字段的记录应当报错: %+v", c)
		}
	}

	// 校验失败不该消耗序号：第一次成功创建仍是 0001
	first, err := store.Create(ctx, ptr(sample()))
	if err != nil {
		t.Fatalf("Create 失败: %v", err)
	}
	if first.ID[8:] != "0001" {
		t.Fatalf("校验失败消耗了序号：%s", first.ID)
	}
}

// TestGet_NotFound 确认查不到时返回 ErrNotFound。
func TestGet_NotFound(t *testing.T) {
	store, _ := newStore(t)
	if _, err := store.Get(context.Background(), "202601019999"); err != repositories.ErrNotFound {
		t.Fatalf("err = %v，期望 ErrNotFound", err)
	}
}

// TestList_Filters 确认状态、金额、关键词过滤与分页。
func TestList_Filters(t *testing.T) {
	store, _ := newStore(t)
	ctx := context.Background()

	a := sample()
	a.Seller, a.Amount = "文具店A", 1000
	b := sample()
	b.Seller, b.Amount = "打印店B", 5000
	if _, err := store.Create(ctx, &a); err != nil {
		t.Fatalf("Create 失败: %v", err)
	}
	if _, err := store.Create(ctx, &b); err != nil {
		t.Fatalf("Create 失败: %v", err)
	}

	// 按关键词
	items, total, err := store.List(ctx, repositories.InvoiceQuery{Keyword: "打印"})
	if err != nil {
		t.Fatalf("List 失败: %v", err)
	}
	if total != 1 || len(items) != 1 || items[0].Seller != "打印店B" {
		t.Fatalf("关键词过滤结果不对: total=%d items=%+v", total, items)
	}

	// 按金额下限
	min := int64(2000)
	items, total, err = store.List(ctx, repositories.InvoiceQuery{AmountMin: &min})
	if err != nil {
		t.Fatalf("List 失败: %v", err)
	}
	if total != 1 || items[0].Amount != 5000 {
		t.Fatalf("金额过滤结果不对: total=%d items=%+v", total, items)
	}

	// 按状态（未处理 2 条）
	status := models.InvUnprocessed
	_, total, err = store.List(ctx, repositories.InvoiceQuery{Status: &status})
	if err != nil {
		t.Fatalf("List 失败: %v", err)
	}
	if total != 2 {
		t.Fatalf("状态过滤 total=%d，期望 2", total)
	}

	// 分页：每页 1 条
	items, total, err = store.List(ctx, repositories.InvoiceQuery{PageSize: 1})
	if err != nil {
		t.Fatalf("List 失败: %v", err)
	}
	if total != 2 || len(items) != 1 {
		t.Fatalf("分页不对: total=%d len=%d", total, len(items))
	}
}

// TestCounts 确认四态计数。
func TestCounts(t *testing.T) {
	store, d := newStore(t)
	ctx := context.Background()

	inv, err := store.Create(ctx, ptr(sample()))
	if err != nil {
		t.Fatalf("Create 失败: %v", err)
	}
	if _, err := store.Create(ctx, ptr(sample())); err != nil {
		t.Fatalf("Create 失败: %v", err)
	}
	// 把第一条改成已报销
	if _, err := d.SQL().ExecContext(ctx, `UPDATE inv.invoices SET inv_type = 2 WHERE id = ?`, inv.ID); err != nil {
		t.Fatalf("改状态失败: %v", err)
	}

	c, err := store.Counts(ctx, "")
	if err != nil {
		t.Fatalf("Counts 失败: %v", err)
	}
	if c.Unprocessed != 1 || c.Reimbursed != 1 || c.Total != 2 {
		t.Fatalf("计数不对: %+v", c)
	}
}

// TestUpdateAndDelete 确认更新与删除，且删不存在的返回 ErrNotFound。
func TestUpdateAndDelete(t *testing.T) {
	store, _ := newStore(t)
	ctx := context.Background()

	inv, err := store.Create(ctx, ptr(sample()))
	if err != nil {
		t.Fatalf("Create 失败: %v", err)
	}

	inv.Tip = "改过的备注"
	inv.Amount = 999
	if err := store.Update(ctx, &inv); err != nil {
		t.Fatalf("Update 失败: %v", err)
	}
	got, err := store.Get(ctx, inv.ID)
	if err != nil {
		t.Fatalf("Get 失败: %v", err)
	}
	if got.Tip != "改过的备注" || got.Amount != 999 {
		t.Fatalf("更新没生效: %+v", got)
	}

	if err := store.Delete(ctx, inv.ID); err != nil {
		t.Fatalf("Delete 失败: %v", err)
	}
	if err := store.Delete(ctx, inv.ID); err != repositories.ErrNotFound {
		t.Fatalf("重复删除 err = %v，期望 ErrNotFound", err)
	}
}

// TestList_ByOwner 确认 owner 过滤依赖 cmt_log 的首条创建日志（D5）。
func TestList_ByOwner(t *testing.T) {
	store, d := newStore(t)
	ctx := context.Background()

	inv, err := store.Create(ctx, ptr(sample()))
	if err != nil {
		t.Fatalf("Create 失败: %v", err)
	}
	if _, err := store.Create(ctx, ptr(sample())); err != nil {
		t.Fatalf("Create 失败: %v", err)
	}

	// 没有创建日志时，按 owner 过滤查不到
	_, total, err := store.List(ctx, repositories.InvoiceQuery{OwnerID: "1000000001"})
	if err != nil {
		t.Fatalf("List 失败: %v", err)
	}
	if total != 0 {
		t.Fatalf("没有创建日志却查到 %d 条", total)
	}

	// 写一条创建日志（cmt_type=0, target_type=0）后就能查到
	if _, err := d.SQL().ExecContext(ctx, `
		INSERT INTO log.cmt_log(idx, time, id, cmt_type, target_type, invoice_id)
		VALUES('2026121123000001', '20261211230000', '1000000001', 0, 0, ?)`, inv.ID); err != nil {
		t.Fatalf("写日志失败: %v", err)
	}

	items, total, err := store.List(ctx, repositories.InvoiceQuery{OwnerID: "1000000001"})
	if err != nil {
		t.Fatalf("List 失败: %v", err)
	}
	if total != 1 || items[0].ID != inv.ID {
		t.Fatalf("owner 过滤结果不对: total=%d items=%+v", total, items)
	}
}

func ptr(in models.Invoice) *models.Invoice { return &in }
