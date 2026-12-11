// Package repositories 定义数据访问契约。
//
// 依据 tasks-v1 §4.3 与 §1.2「只通过接口通信」：
//   - service 只依赖这里声明的 interface，不写 SQL；
//   - 实现放 internal/repositories 的其它文件，本文件只有接口与查询对象；
//   - 仓储只碰数据库，不碰文件系统（文件可读性属 storage.FileStore 的职责）。
package repositories

import "context"

import "invoice/server/internal/models"

// InvoiceQuery 列表/搜索的查询条件。
type InvoiceQuery struct {
	Status    *models.InvType
	DateFrom  string
	DateTo    string
	AmountMin *int64
	AmountMax *int64
	Expense   *models.ExpenseType
	Keyword   string
	OwnerID   string // 按创建者过滤；invoices 无 owner_id 列，需 join cmt_log 的首条创建日志
	Sort      string // date / -date / amount / -amount / update_time / -update_time；空为默认（创建时间倒序）
	Page      int
	PageSize  int
}

// Counts 四态计数。
type Counts struct {
	Unprocessed     int64
	Processed       int64
	Reimbursed      int64
	PendingRevision int64
	Total           int64
}

// InvoiceRepo 报销记录仓储。
type InvoiceRepo interface {
	Create(ctx context.Context, in *models.Invoice) (models.Invoice, error)
	Get(ctx context.Context, id string) (models.Invoice, error)
	List(ctx context.Context, q InvoiceQuery) ([]models.Invoice, int64, error)
	Update(ctx context.Context, in *models.Invoice) error
	Delete(ctx context.Context, id string) error
	Counts(ctx context.Context, ownerID string) (Counts, error)
}

// MaterialRepo 材料仓储。
//
// 只返回材料行本身（未软删），不判断文件是否存在、是否可读、size 是否大于 0——
// 那是 storage.FileStore 的职责，由 service 组装成 readable 再交给
// completeness.Evaluate。这样仓储不依赖文件系统，换对象存储时不必改这里，
// 单测也不需要造真实文件。
type MaterialRepo interface {
	Insert(ctx context.Context, in *models.Material) (models.Material, error)
	ListByInvoice(ctx context.Context, invoiceID string) ([]models.Material, error)
	Get(ctx context.Context, id string) (models.Material, error)
	SoftDelete(ctx context.Context, id string) error
}

// UserRepo 用户仓储。
type UserRepo interface {
	GetByID(ctx context.Context, id string) (models.User, error)
	Create(ctx context.Context, in *models.User) (models.User, error)
	List(ctx context.Context, q UserQuery) ([]models.User, int64, error)
	SetStatus(ctx context.Context, id string, status int) error
	SetPermissions(ctx context.Context, id string, u models.User) error
}

// UserQuery 用户列表查询条件。
type UserQuery struct {
	Keyword  string
	Page     int
	PageSize int
}

// CmtLogRepo 操作日志仓储。
type CmtLogRepo interface {
	Append(ctx context.Context, in *models.CmtLog) error
	List(ctx context.Context, q CmtLogQuery) ([]models.CmtLog, int64, error)
}

// CmtLogQuery 日志查询条件。
type CmtLogQuery struct {
	CmtType    *int
	TargetType *int
	TargetID   string
	ActorID    string
	DateFrom   string // YYYYMMDD
	DateTo     string // YYYYMMDD
	Page       int
	PageSize   int
}

// ExportRepo 导出任务仓储。
type ExportRepo interface {
	Create(ctx context.Context, in *models.ExportTask) (models.ExportTask, error)
	Get(ctx context.Context, id string) (models.ExportTask, error)
	UpdateStatus(ctx context.Context, id string, status string, errMsg string, filePath string) error
	SetProgress(ctx context.Context, id string, processed int, total int) error
	ListPending(ctx context.Context) ([]models.ExportTask, error)
}
