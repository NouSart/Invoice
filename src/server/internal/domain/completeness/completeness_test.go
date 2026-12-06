package completeness

import (
	"reflect"
	"testing"
)

// material 用一组 kind 快速构造 readable map。
func material(kinds ...MaterialKind) map[MaterialKind]bool {
	m := make(map[MaterialKind]bool, len(kinds))
	for _, k := range kinds {
		m[k] = true
	}
	return m
}

// TestEvaluate_TableDriven 是 B4-T1 的验收主体：
// 把「费用类型 × 材料组合」逐条钉死，任何一条判错就红。
func TestEvaluate_TableDriven(t *testing.T) {
	cases := []struct {
		name     string
		expense  ExpenseType
		readable map[MaterialKind]bool
		wantOK   bool
		wantMiss []MaterialKind
	}{
		{
			name:     "实物类_四类齐全_已处理",
			expense:  Physical,
			readable: material(KindInvoice, KindVerify, KindPayment, KindUsage),
			wantOK:   true,
			wantMiss: []MaterialKind{},
		},
		{
			name:     "实物类_缺使用记录_未处理",
			expense:  Physical,
			readable: material(KindInvoice, KindVerify, KindPayment),
			wantOK:   false,
			wantMiss: []MaterialKind{KindUsage},
		},
		{
			name:     "实物类_缺查验_未处理",
			expense:  Physical,
			readable: material(KindInvoice, KindPayment, KindUsage),
			wantOK:   false,
			wantMiss: []MaterialKind{KindVerify},
		},
		{
			name:     "实物类_缺查验和使用_两条缺失",
			expense:  Physical,
			readable: material(KindInvoice, KindPayment),
			wantOK:   false,
			wantMiss: []MaterialKind{KindVerify, KindUsage},
		},
		{
			name:     "实物类_一份都没有_缺四类",
			expense:  Physical,
			readable: material(),
			wantOK:   false,
			wantMiss: []MaterialKind{KindInvoice, KindVerify, KindPayment, KindUsage},
		},
		{
			name:     "非实物类_三类齐全_已处理",
			expense:  NonPhysical,
			readable: material(KindInvoice, KindVerify, KindPayment),
			wantOK:   true,
			wantMiss: []MaterialKind{},
		},
		{
			name:     "非实物类_多传了使用记录_仍然已处理",
			expense:  NonPhysical,
			readable: material(KindInvoice, KindVerify, KindPayment, KindUsage),
			wantOK:   true,
			wantMiss: []MaterialKind{},
		},
		{
			name:     "非实物类_缺支付记录_未处理",
			expense:  NonPhysical,
			readable: material(KindInvoice, KindVerify, KindUsage),
			wantOK:   false,
			wantMiss: []MaterialKind{KindPayment},
		},
		{
			name:     "非实物类_只有使用记录_缺三类",
			expense:  NonPhysical,
			readable: material(KindUsage),
			wantOK:   false,
			wantMiss: []MaterialKind{KindInvoice, KindVerify, KindPayment},
		},
		{
			name:     "实物类_使用记录存在但不可读_按缺失算",
			expense:  Physical,
			readable: map[MaterialKind]bool{KindInvoice: true, KindVerify: true, KindPayment: true, KindUsage: false},
			wantOK:   false,
			wantMiss: []MaterialKind{KindUsage},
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

// TestRequired 单独钉住「哪些材料是必需的」，防止以后改规则没人发现。
func TestRequired(t *testing.T) {
	if got := len(Required(Physical)); got != 4 {
		t.Fatalf("实物类必需 %d 类，期望 4", got)
	}
	if got := len(Required(NonPhysical)); got != 3 {
		t.Fatalf("非实物类必需 %d 类，期望 3", got)
	}
	for _, k := range Required(NonPhysical) {
		if k == KindUsage {
			t.Fatal("非实物类不应要求使用记录")
		}
	}
}

// TestEvaluate_IsPure 确认判定不依赖外部状态：同样输入调两次，结果一致。
func TestEvaluate_IsPure(t *testing.T) {
	in := material(KindInvoice, KindVerify, KindPayment)
	a := Evaluate(NonPhysical, in)
	b := Evaluate(NonPhysical, in)
	if a.Complete != b.Complete || !reflect.DeepEqual(a.Missing, b.Missing) {
		t.Fatal("同样的输入产生了不同结果，判定不是纯函数")
	}
}

// TestNeedsEvaluation 钉住 v1.4 §1.2 的四态口径：
// 已报销（终态）与待修订（撤回中）都不参与完整性判定。
func TestNeedsEvaluation(t *testing.T) {
	cases := []struct {
		name string
		in   InvType
		want bool
	}{
		{"未处理_需要判定", Unprocessed, true},
		{"已处理_需要判定", Processed, true},
		{"已报销_终态不判定", Reimbursed, false},
		{"待修订_不参与判定", PendingRevision, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := NeedsEvaluation(c.in); got != c.want {
				t.Fatalf("NeedsEvaluation(%d) = %v, 期望 %v", c.in, got, c.want)
			}
		})
	}
}
