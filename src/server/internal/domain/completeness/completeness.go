// Package completeness 实现发票系统的「材料完整性判定」。
//
// 对应 tasks-v1.md B4-T1：输入一条报销记录的费用类型与已上传材料，
// 输出「是否满足已处理」以及「还缺哪些必需材料」。
//
// 依据：需求基线 V1.0 §5.2、§8.2；需求补充 v1.4 §1.2（四态）；
// 设计 v1.4 的 internal/domain 边界。
//
//   - 实物类（amo_type=1）必需四类：发票 / 查验 / 支付记录 / 使用记录
//   - 非实物类（amo_type=0）必需三类：发票 / 查验 / 支付记录；使用记录可有可无
//   - 「已提供」= 材料行存在且文件可读（§5.2.1），由调用方（B5）判定后传入
//   - 判定是纯函数：不读库、不碰文件、不依赖时间，便于表驱动测试
//
// 本包只负责「材料齐不齐」。记录当前处于哪个状态（含 v1.4 的四态推导）
// 由 B4-T2 的 StatusService 负责；这里只回答「该不该参与判定」。
package completeness

// ExpenseType 费用类型，取值与数据库字段 amo_type 对齐。
type ExpenseType int

const (
	// NonPhysical 非实物类（服务、差旅等），不要求使用记录。
	NonPhysical ExpenseType = 0
	// Physical 实物类（采购、领用等），必须有使用记录。
	Physical ExpenseType = 1
)

// InvType 记录状态，取值与数据库字段 invoice.inv_type 对齐（v1.4 四态）。
type InvType int

const (
	// Unprocessed 未处理：已进入流程，但必需材料未备齐。
	Unprocessed InvType = 0
	// Processed 已处理：材料备齐，等待 ac_check 最终确认。
	Processed InvType = 1
	// Reimbursed 已报销：终态，只读。
	Reimbursed InvType = 2
	// PendingRevision 待修订：已撤回、编辑中，不参与完整性判定。
	PendingRevision InvType = 3
)

// NeedsEvaluation 判断该状态的记录是否要按材料完整性重新判定。
//
// 依据 v1.4 §1.2：已报销是终态、待修订不参与判定，其余（未处理/已处理）
// 才按材料齐全与否推导。这条与 Evaluate 分开，是为了让「状态机」和
// 「材料矩阵」各自可测，也避免调用方漏判 2/3 两态。
func NeedsEvaluation(t InvType) bool {
	return t != Reimbursed && t != PendingRevision
}

// MaterialKind 四类材料。
type MaterialKind string

const (
	KindInvoice MaterialKind = "invoice" // 发票
	KindVerify  MaterialKind = "verify"  // 查验
	KindPayment MaterialKind = "payment" // 支付记录
	KindUsage   MaterialKind = "usage"   // 使用记录
)

// AllKinds 是四类材料的固定顺序，用于稳定输出顺序。
var AllKinds = []MaterialKind{KindInvoice, KindVerify, KindPayment, KindUsage}

// Required 返回该费用类型下的必需材料列表。
//
// 依据需求 §5.2：非实物类不要求使用记录；其余三类两类都要求。
func Required(t ExpenseType) []MaterialKind {
	if t == Physical {
		return []MaterialKind{KindInvoice, KindVerify, KindPayment, KindUsage}
	}
	return []MaterialKind{KindInvoice, KindVerify, KindPayment}
}

// Result 是判定结果。
type Result struct {
	// Complete 为 true 表示材料齐全，记录应处于「已处理」。
	Complete bool
	// Missing 列出缺失的必需材料，顺序与 Required 一致；齐全时为空切片。
	Missing []MaterialKind
}

// Evaluate 判定一条记录的材料是否齐全。
//
// readable 表示「该材料已上传且文件可读」——不是「有材料行」。
// 需求 §5.2.1 要求文件可正常访问，读不了的文件不算已提供。
//
// 调用前应先确认 NeedsEvaluation(当前状态) 为 true；对已报销/待修订的记录
// 不应调用本函数结果去改状态。
func Evaluate(t ExpenseType, readable map[MaterialKind]bool) Result {
	req := Required(t)
	missing := make([]MaterialKind, 0, len(req))
	for _, k := range req {
		if !readable[k] {
			missing = append(missing, k)
		}
	}
	return Result{
		Complete: len(missing) == 0,
		Missing:  missing,
	}
}
