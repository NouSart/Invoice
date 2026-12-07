// Package models 定义跨层共享的数据形状与枚举。
//
// 依据 design-v1.4「数据归属」与 supplement-v1.4 字段约定：
//   - 枚举值必须与数据库 CHECK / 列注释一致，避免"概念漂移"；
//   - 时间在 DB 存 14 位字符串，API 层转 RFC3339；本包只放 DB 侧原样。
package models

// MaterialType 材料类型，取值与 invoice_materials.material_type 的 CHECK 一致。
// 注意：查验是 "check"，不是 "verify"（见 supplement-v1.4 §5.2 / design-v1.4）。
type MaterialType string

const (
	MaterialInvoice MaterialType = "invoice" // 发票
	MaterialCheck   MaterialType = "check"   // 查验
	MaterialPayment MaterialType = "payment" // 支付记录
	MaterialUsage   MaterialType = "usage"   // 使用记录
)

// AllMaterialTypes 是四类材料的固定顺序。
var AllMaterialTypes = []MaterialType{MaterialInvoice, MaterialCheck, MaterialPayment, MaterialUsage}

// ExpenseType 费用类型，对应 invoice.amo_type。
type ExpenseType int

const (
	ExpenseNonPhysical ExpenseType = 0 // 非实物类，不要求使用记录
	ExpensePhysical    ExpenseType = 1 // 实物类，必须有使用记录
)

// InvType 记录状态，对应 invoice.inv_type（v1.4 四态）。
type InvType int

const (
	InvUnprocessed     InvType = 0 // 未处理
	InvProcessed       InvType = 1 // 已处理
	InvReimbursed      InvType = 2 // 已报销（终态）
	InvPendingRevision InvType = 3 // 待修订（流程态，不参与完整性判定）
)

// Invoice 一条报销记录（invoice 表）。
type Invoice struct {
	ID           string      // 12 位系统 ID（YYYYMMDD + 4 位当日序号）
	Code         string      // 票面代码，可重复
	IssueDate    string      // 开票日期，14 位
	Seller       string      // 销售方
	Buyer        string      // 购买方
	Amount       int64       // 金额，整数分
	Currency     string      // ISO 4217
	ExpenseType  ExpenseType // amo_type
	InvType      InvType     // inv_type
	Tip          string      // 费用说明
	ReimburseAt  string      // 报销时间，未报销为空
	CreatedAt    string
	UpdatedAt    string
	OwnerID      string // 创建者 users.id
}

// Material 一份材料（invoice_materials 表）。
type Material struct {
	ID        string       // material.id，与落盘文件名同名
	InvoiceID string       // 归属记录
	Type      MaterialType // material_type
	Filename  string       // 原始文件名（展示用）
	Size      int64
	Sha256    string
	Readable  bool   // 文件存在且可读；false 时不计为已提供（§5.2.1）
	DeletedAt string // 软删标记，空为未删
	CreatedAt string
}

// User 用户（users 表）。
type User struct {
	ID          string
	Name        string
	Status      int  // 1 启用 / 0 禁用
	AcCmt       bool // 可提交/编辑、上传材料
	AcCheck     bool // 可最终确认（已处理→已报销）、可看全部
	AcExport    bool // 可导出
	AcSet       bool // 可进后台
	AcList      bool // 可看自己的历史
}

// CmtLog 操作日志（cmt_log 表）。
type CmtLog struct {
	ID         int64
	CmtType    int    // 0 创建 / 1 更新 / 2 撤回 / 3 提交 / 4 确认 / 5 导出 / 6 权限 / 7 登录失败 / 8 删除 / 9 启停 / 10 新建用户
	TargetType int    // 0 记录 / 1 用户 / 3 系统
	InvoiceID  string
	TargetID   string
	ActorID    string
	CreatedAt  string
}

// ExportTask 导出任务（export_tasks 表）。
type ExportTask struct {
	ID         string
	Category   InvType // 导出针对的业务类别 0/1/2
	RecordIDs  string // 快照（JSON），生成任务时的记录 id 列表
	Status     string // pending / running / done / failed
	Error      string
	FilePath   string
	CreatedBy  string
	CreatedAt  string
	FinishedAt string
}
