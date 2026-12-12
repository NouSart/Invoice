package services

import (
	"context"
	"strings"
	"testing"

	"invoice/server/internal/models"
	"invoice/server/internal/repositories"
	"invoice/server/internal/storage"
)

// fakeMaterials 是 MaterialRepo 的内存实现。
type fakeMaterials struct {
	rows []models.Material
}

func (f *fakeMaterials) Insert(_ context.Context, in *models.Material) (models.Material, error) {
	f.rows = append(f.rows, *in)
	return *in, nil
}

func (f *fakeMaterials) ListByInvoice(_ context.Context, invoiceID string) ([]models.Material, error) {
	var out []models.Material
	for _, m := range f.rows {
		if m.InvoiceID == invoiceID && m.DeletedAt == "" {
			out = append(out, m)
		}
	}
	return out, nil
}

func (f *fakeMaterials) Get(_ context.Context, id string) (models.Material, error) {
	for _, m := range f.rows {
		if m.ID == id {
			return m, nil
		}
	}
	return models.Material{}, repositories.ErrNotFound
}

func (f *fakeMaterials) SoftDelete(_ context.Context, id string) error {
	for i := range f.rows {
		if f.rows[i].ID == id {
			f.rows[i].DeletedAt = "20261212000000"
			return nil
		}
	}
	return repositories.ErrNotFound
}

// newService 建一个带真文件存储的状态服务。
func newService(t *testing.T) (*StatusService, *fakeMaterials, *storage.Store) {
	t.Helper()
	st, err := storage.New(t.TempDir())
	if err != nil {
		t.Fatalf("storage.New 失败: %v", err)
	}
	fm := &fakeMaterials{}
	return NewStatusService(fm, st), fm, st
}

// put 造一份「行 + 真实文件」的材料。
func put(t *testing.T, fm *fakeMaterials, st *storage.Store, invoiceID string, kind models.MaterialType) {
	t.Helper()
	ref, err := st.Save(context.Background(), invoiceID, ".pdf", strings.NewReader("content-"+string(kind)))
	if err != nil {
		t.Fatalf("Save 失败: %v", err)
	}
	if _, err := fm.Insert(context.Background(), &models.Material{
		ID:        ref.ID,
		InvoiceID: invoiceID,
		Type:      kind,
		Filename:  "f.pdf",
		Path:      ref.Path,
		Mime:      "application/pdf",
		Size:      ref.Size,
		Sha256:    ref.Sha256,
		CreatedAt: "20261212000000",
	}); err != nil {
		t.Fatalf("Insert 失败: %v", err)
	}
}

// TestDerive_Physical 确认实物类四件齐才「已处理」。
func TestDerive_Physical(t *testing.T) {
	ctx := context.Background()
	inv := models.Invoice{ID: "202612110001", ExpenseType: models.ExpensePhysical, InvType: models.InvUnprocessed}

	svc, fm, st := newService(t)

	got, err := svc.Derive(ctx, inv)
	if err != nil {
		t.Fatalf("Derive 失败: %v", err)
	}
	if got != models.InvUnprocessed {
		t.Fatalf("一份材料都没有时 = %d，期望 0", got)
	}

	for _, k := range []models.MaterialType{models.MaterialInvoice, models.MaterialCheck, models.MaterialPayment} {
		put(t, fm, st, inv.ID, k)
	}
	got, _ = svc.Derive(ctx, inv)
	if got != models.InvUnprocessed {
		t.Fatalf("缺使用记录时 = %d，期望 0", got)
	}

	put(t, fm, st, inv.ID, models.MaterialUsage)
	got, _ = svc.Derive(ctx, inv)
	if got != models.InvProcessed {
		t.Fatalf("四类齐全时 = %d，期望 1", got)
	}
}

// TestDerive_NonPhysical 确认非实物类三件齐即可，多传使用记录不影响。
func TestDerive_NonPhysical(t *testing.T) {
	ctx := context.Background()
	inv := models.Invoice{ID: "202612110002", ExpenseType: models.ExpenseNonPhysical, InvType: models.InvUnprocessed}
	svc, fm, st := newService(t)

	for _, k := range []models.MaterialType{models.MaterialInvoice, models.MaterialCheck, models.MaterialPayment} {
		put(t, fm, st, inv.ID, k)
	}
	got, _ := svc.Derive(ctx, inv)
	if got != models.InvProcessed {
		t.Fatalf("三类齐全时 = %d，期望 1", got)
	}

	put(t, fm, st, inv.ID, models.MaterialUsage)
	got, _ = svc.Derive(ctx, inv)
	if got != models.InvProcessed {
		t.Fatalf("多传使用记录后 = %d，期望仍是 1", got)
	}
}

// TestDerive_TerminalAndRevision 确认已报销与待修订不参与判定。
func TestDerive_TerminalAndRevision(t *testing.T) {
	ctx := context.Background()
	svc, _, _ := newService(t)

	cases := []models.InvType{models.InvReimbursed, models.InvPendingRevision}
	for _, want := range cases {
		inv := models.Invoice{ID: "202612110003", ExpenseType: models.ExpensePhysical, InvType: want}
		got, err := svc.Derive(ctx, inv)
		if err != nil {
			t.Fatalf("Derive 失败: %v", err)
		}
		if got != want {
			t.Fatalf("状态 %d 被改成了 %d，应当保持不变", want, got)
		}
	}
}

// TestDerive_FileMissing 确认「行在但文件没了」不算已提供。
func TestDerive_FileMissing(t *testing.T) {
	ctx := context.Background()
	inv := models.Invoice{ID: "202612110004", ExpenseType: models.ExpenseNonPhysical, InvType: models.InvUnprocessed}
	svc, fm, st := newService(t)

	for _, k := range []models.MaterialType{models.MaterialInvoice, models.MaterialCheck, models.MaterialPayment} {
		put(t, fm, st, inv.ID, k)
	}
	// 把「查验」那份文件从磁盘删掉
	if err := st.Remove(fm.rows[1].Path); err != nil {
		t.Fatalf("Remove 失败: %v", err)
	}

	got, err := svc.Derive(ctx, inv)
	if err != nil {
		t.Fatalf("Derive 失败: %v", err)
	}
	if got != models.InvUnprocessed {
		t.Fatalf("文件缺失时 = %d，期望 0（§5.2.1）", got)
	}
}

// TestIssues 确认四类各一条，且未要求的是 not_required。
func TestIssues(t *testing.T) {
	ctx := context.Background()
	inv := models.Invoice{ID: "202612110005", ExpenseType: models.ExpenseNonPhysical}
	svc, fm, st := newService(t)

	put(t, fm, st, inv.ID, models.MaterialInvoice)

	issues, err := svc.Issues(ctx, inv)
	if err != nil {
		t.Fatalf("Issues 失败: %v", err)
	}
	if len(issues) != 4 {
		t.Fatalf("issue 条数 = %d，期望 4", len(issues))
	}

	got := map[models.MaterialType]IssueStatus{}
	for _, i := range issues {
		got[i.MaterialType] = i.Status
	}
	if got[models.MaterialInvoice] != IssueProvided {
		t.Fatalf("发票应 provided，实际 %v", got[models.MaterialInvoice])
	}
	if got[models.MaterialCheck] != IssueMissing {
		t.Fatalf("查验应 missing，实际 %v", got[models.MaterialCheck])
	}
	if got[models.MaterialUsage] != IssueNotRequired {
		t.Fatalf("非实物类的使用记录应 not_required，实际 %v", got[models.MaterialUsage])
	}
}
