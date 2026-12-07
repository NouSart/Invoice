// Package models 定义跨层共享的数据形状与枚举。
//
// 依据 design-v1.4「数据归属」与 supplement-v1.4 字段约定：
//   - 枚举值必须与数据库 CHECK / 列注释一致，避免「概念漂移」；
//   - 本包只放 DB 行，与建表逐列对应；运行时结果（如「文件是否可读」）不进这里；
//   - 时间列按各自列宽存字符串，API 层再转 RFC3339。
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

// ExportCategory 导出类别，对应 export_tasks.category 的 CHECK。
//
// 只含三个业务类别（0/1/2）；待修订（3）不参与任何导出，
// 因此单独命名而不复用 InvType，避免把「流程态」当成可导出类别。
type ExportCategory int

const (
	ExportUnprocessed ExportCategory = 0 // 导出未处理
	ExportProcessed   ExportCategory = 1 // 导出已处理
	ExportReimbursed  ExportCategory = 2 // 导出已报销
)

// Invoice 一条报销记录（invoices 表），与建表逐列对应。
//
// 不含 OwnerID：invoices 表没有 owner_id 列（D5 明确不加）；
// 创建者需从 cmt_log 的首条创建日志 join/EXISTS 推导，
// 归属信息放响应 DTO，不在 DB 行模型里出现。
type Invoice struct {
	ID          string      // 12 位系统 ID（YYYYMMDD + 4 位当日序号）
	Code        string      // 票面代码，可重复
	IssueDate   string      // 开票日期，YYYYMMDD（8 位）
	Seller      string      // 销售方
	Buyer       string      // 购买方
	Amount      int64       // 金额，整数分
	Currency    string      // ISO 4217
	ExpenseType ExpenseType // amo_type
	InvType     InvType     // inv_type
	Tip         string      // 费用说明
	ReimburseAt string      // 报销时间，14 位；未报销为空
	CreatedAt   string      // 创建时间，14 位
	UpdatedAt   string      // 更新时间，14 位
}

// Material 一份材料（invoice_materials 表），与建表逐列对应。
//
// 不含 Readable：「文件是否存在且可读」是运行时结果，由 service 调
// FileStore 校验后组装给 completeness.Evaluate，不属于 DB 行。
type Material struct {
	ID         string       // material.id，与落盘文件名同名
	InvoiceID  string       // 归属记录
	Type       MaterialType // material_type
	Filename   string       // 原始文件名（展示用）
	Path       string       // 落盘相对路径
	Mime       string       // MIME 类型
	Size       int64        // 字节数
	Sha256     string       // 上传时计算的摘要，提交时校验
	UploadedBy string       // 上传者 users.id
	DeletedAt  string       // 软删标记，空为未删
	CreatedAt  string       // 14 位
}

// User 用户（users 表），与建表逐列对应。
type User struct {
	ID          string
	Name        string
	PassHash    string // pass_hash，argon2id 摘要；B1 登录必需
	Status      int    // 1 启用 / 0 禁用
	AcCmt       bool   // 可提交/编辑、上传材料
	AcCheck     bool   // 可最终确认（已处理→已报销）、可看全部
	AcExport    bool   // 可导出
	AcSet       bool   // 可进后台
	AcList      bool   // 可看自己的历史
	CreatedAt   string // 14 位
	UpdatedAt   string // 14 位
	LastLoginAt string // 14 位；从未登录为空
}

// CmtLog 操作日志（cmt_log 表）。
//
// ID 用 string：cmt_log.idx 是 TEXT，存 14 位字符串，不是自增整数。
//
// 只有 target_id 一个字段：cmt_log 的唯一标识列叫 invoice_id（L541），
// 但它按 D6 的语义是「目标 id」，不限于发票——故模型里命名为 TargetID，
// 与列名 invoice_id 一一映射，不再保留第二个 InvoiceID 造成重复。
type CmtLog struct {
	ID         string // idx，14 位
	CmtType    int    // 0 创建 / 1 更新 / 2 撤回 / 3 提交或重提 / 4 最终确认 / 5 导出 / 6 权限变更 / 7 登录失败 / 8 删除 / 9 启停 / 10 新建用户
	TargetType int    // 0 发票 / 1 用户 / 2 导出 / 3 登录 / 4 系统
	TargetID   string // 映射 cmt_log.invoice_id（D6：语义是目标 id）
	ActorID    string
	CreatedAt  string // 14 位
}

// ExportTask 导出任务（export_tasks 表），与建表逐列对应。
//
// 不存路径：export_tasks 只有 file_name（L514）；ZIP 的实际路径由
// EXPORTS_DIR + FileName 推导（L711-712），下载与 worker 都按这个规则拼。
type ExportTask struct {
	ID         string
	Category   ExportCategory // 只含 0/1/2
	RecordIDs  string         // 快照（JSON），生成任务时的记录 id 列表
	Status     string         // pending / running / done / failed
	Total      int            // 本任务包含的记录数
	Processed  int            // 已处理记录数，用于进度
	FileName   string         // 产物文件名（如 export-20261207-0001.zip）
	Error      string
	CreatedBy  string
	CreatedAt  string
	FinishedAt string
}
