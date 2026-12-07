package completeness

import (
	"reflect"
	"testing"

	"invoice/server/internal/models"
)

func material(kinds ...models.MaterialType) map[models.MaterialType]bool {
	m := make(map[models.MaterialType]bool, len(kinds))
	for _, k := range kinds {
		m[k] = true
	}
	return m
}

// TestEvaluate_TableDriven 是 B4-T1 的验收主体。
func TestEvaluate_TableDriven(t *testing.T) {
	cases := []struct {
		name     string
		expense  models.ExpenseType
		readable map[models.MaterialType]bool
		wantOK   bool
		wantMiss []models.MaterialType
	}{
		{
			name:     "实物类_四类齐全_已处理",
			expense:  models.ExpensePhysical,
			readable: material(models.MaterialInvoice, models.MaterialCheck, models.MaterialPayment, models.MaterialUsage),
			wantOK:   true,
			wantMiss: []models.MaterialType{},
		},
		{
			name:     "实物类_缺使用记录_未处理",
			expense:  models.ExpensePhysical,
			readable: material(models.MaterialInvoice, models.MaterialCheck, models.MaterialPayment),
			wantOK:   false,
			wantMiss: []models.MaterialType{models.MaterialUsage},
		},
		{
			name:     "实物类_缺查验_未处理",
			expense:  models.ExpensePhysical,
			readable: material(models.MaterialInvoice, models.MaterialPayment, models.MaterialUsage),
			wantOK:   false,
			wantMiss: []models.MaterialType{models.MaterialCheck},
		},
		{
			name:     "实物类_缺查验和使用_两条缺失",
			expense:  models.ExpensePhysical,
			readable: material(models.MaterialInvoice, models.MaterialPayment),
			wantOK:   false,
			wantMiss: []models.MaterialType{models.MaterialCheck, models.MaterialUsage},
		},
		{
			name:     "实物类_一份都没有_缺四类",
			expense:  models.ExpensePhysical,
			readable: material(),
			wantOK:   false,
			wantMiss: []models.MaterialType{models.MaterialInvoice, models.MaterialCheck, models.MaterialPayment, models.MaterialUsage},
		},
		{
			name:     "非实物类_三类齐全_已处理",
			expense:  models.ExpenseNonPhysical,
			readable: material(models.MaterialInvoice, models.MaterialCheck, models.MaterialPayment),
			wantOK:   true,
			wantMiss: []models.MaterialType{},
		},
		{
			name:     "非实物类_多传了使用记录_仍然已处理",
			expense:  models.ExpenseNonPhysical,
			readable: material(models.MaterialInvoice, models.MaterialCheck, models.MaterialPayment, models.MaterialUsage),
			wantOK:   true,
			wantMiss: []models.MaterialType{},
		},
		{
			name:     "非实物类_缺支付记录_未处理",
			expense:  models.ExpenseNonPhysical,
			readable: material(models.MaterialInvoice, models.MaterialCheck, models.MaterialUsage),
			wantOK:   false,
			wantMiss: []models.MaterialType{models.MaterialPayment},
		},
		{
			name:     "非实物类_只有使用记录_缺三类",
			expense:  models.ExpenseNonPhysical,
			readable: material(models.MaterialUsage),
			wantOK:   false,
			wantMiss: []models.MaterialType{models.MaterialInvoice, models.MaterialCheck, models.MaterialPayment},
		},
		{
			// 需求 §5.2.1：文件不可读时不得计为已提供。
			name:    "实物类_使用记录存在但不可读_按缺失算",
			expense: models.ExpensePhysical,
			readable: map[models.MaterialType]bool{
				models.MaterialInvoice: true,
				models.MaterialCheck:   true,
				models.MaterialPayment: true,
				models.MaterialUsage:   false,
			},
			wantOK:   false,
			wantMiss: []models.MaterialType{models.MaterialUsage},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := Evaluate(c.expense, c.readable)
			if got.Complete != c.wantOK {
				t.Fatalf("Complete = %v, 期望 %v（缺失 = %v）", got.Complete, c.wantOK, got.Missing)
			}
			if !reflect.DeepEqual(got.Missing, c.wantMiss) {
				t.Fatalf("Missing = %v, 期望 %v", got.Missing, c.wantMiss)
			}
		})
	}
}

// TestRequired 钉住「哪些材料是必需的」。
func TestRequired(t *testing.T) {
	if got := len(Required(models.ExpensePhysical)); got != 4 {
		t.Fatalf("实物类必需 %d 类，期望 4", got)
	}
	if got := len(Required(models.ExpenseNonPhysical)); got != 3 {
		t.Fatalf("非实物类必需 %d 类，期望 3", got)
	}
	for _, k := range Required(models.ExpenseNonPhysical) {
		if k == models.MaterialUsage {
			t.Fatal("非实物类不应要求使用记录")
		}
	}
}

// TestEvaluate_IsPure 确认判定不依赖外部状态。
func TestEvaluate_IsPure(t *testing.T) {
	in := material(models.MaterialInvoice, models.MaterialCheck, models.MaterialPayment)
	a := Evaluate(models.ExpenseNonPhysical, in)
	b := Evaluate(models.ExpenseNonPhysical, in)
	if a.Complete != b.Complete || !reflect.DeepEqual(a.Missing, b.Missing) {
		t.Fatal("同样的输入产生了不同结果，判定不是纯函数")
	}
}

// TestNeedsEvaluation 钉住 v1.4 §1.2 的四态口径。
func TestNeedsEvaluation(t *testing.T) {
	cases := []struct {
		name string
		in   models.InvType
		want bool
	}{
		{"未处理_需要判定", models.InvUnprocessed, true},
		{"已处理_需要判定", models.InvProcessed, true},
		{"已报销_终态不判定", models.InvReimbursed, false},
		{"待修订_不参与判定", models.InvPendingRevision, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := NeedsEvaluation(c.in); got != c.want {
				t.Fatalf("NeedsEvaluation(%d) = %v, 期望 %v", c.in, got, c.want)
			}
		})
	}
}
