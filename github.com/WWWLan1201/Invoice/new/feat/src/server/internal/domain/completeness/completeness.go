// Package completeness 实现发票系统的「材料完整性判定」。
//
// 对应 tasks-v1.md B4-T1：输入一条报销记录的费用类型与已上传材料，
// 输出「是否满足已处理」以及「还缺哪些必需材料」。
//
// 依据：需求基线 V1.0 §5.2、§8.2；需求补充 v1.4 §1.2（四态）；
// design-v1.4 的 internal/domain 边界。
//
//   - 实物类（amo_type=1）必需四类：发票 / 查验 / 支付记录 / 使用记录
//   - 非实物类（amo_type=0）必需三类：发票 / 查验 / 支付记录；使用记录可有可无
//   - 「已提供」= 材料行存在且文件可读（§5.2.1），由调用方（B5）判定后传入
//   - 判定是纯函数：不读库、不碰文件、不依赖时间，便于表驱动测试
//
// 本包只负责「材料齐不齐」。记录当前状态与四态推导属 B4-T2 的 StatusService；
// 类型与取值一律来自 models，本包不重复定义，避免概念漂移。
package completeness

import "invoice/server/internal/models"

// NeedsEvaluation 判断该状态的记录是否要按材料完整性重新判定。
//
// 依据 v1.4 §1.2：已报销是终态、待修订不参与判定，其余（未处理/已处理）
// 才按材料齐全与否推导。与 Evaluate 分开，是为了让「状态机」和「材料矩阵」
// 各自可测，也避免调用方漏判 2/3 两态。
func NeedsEvaluation(t models.InvType) bool {
	return t != models.InvReimbursed && t != models.InvPendingRevision
}

// Required 返回该费用类型下的必需材料列表。
//
// 依据需求 §5.2：非实物类不要求使用记录；其余三类两类都要求。
func Required(t models.ExpenseType) []models.MaterialType {
	if t == models.ExpensePhysical {
		return []models.MaterialType{
			models.MaterialInvoice,
			models.MaterialCheck,
			models.MaterialPayment,
			models.MaterialUsage,
		}
	}
	return []models.MaterialType{
		models.MaterialInvoice,
		models.MaterialCheck,
		models.MaterialPayment,
	}
}

// Result 是判定结果。
type Result struct {
	// Complete 为 true 表示材料齐全，记录应处于「已处理」。
	Complete bool
	// Missing 列出缺失的必需材料，顺序与 Required 一致；齐全时为空切片。
	Missing []models.MaterialType
}

// Evaluate 判定一条记录的材料是否齐全。
//
// readable 表示「该材料已上传且文件可读」——不是「有材料行」。
// 需求 §5.2.1 要求文件可正常访问，读不了的文件不算已提供。
//
// 调用前应先确认 NeedsEvaluation(当前状态) 为 true。
func Evaluate(t models.ExpenseType, readable map[models.MaterialType]bool) Result {
	req := Required(t)
	missing := make([]models.MaterialType, 0, len(req))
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
