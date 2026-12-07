// Package repositories 定义数据访问契约。
//
// 依据 tasks-v1 §4.3 与 §1.2「只通过接口通信」：
//   - service 只依赖这里声明的 interface，不写 SQL；
//   - 实现放 internal/repositories 的其它文件，本文件只有接口与查询对象。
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
	OwnerID   string // 为空表示不按 owner 过滤（ac_check / ac_set）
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
// ListByInvoice 必须返回"未软删"的全部材料，其中 Readable 由实现负责判定
// （文件存在且可读），供 B4 的完整性判定直接使用。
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
	CmtType   *int
	TargetID  string
	ActorID   string
	Page      int
	PageSize  int
}

// ExportRepo 导出任务仓储。
type ExportRepo interface {
	Create(ctx context.Context, in *models.ExportTask) (models.ExportTask, error)
	Get(ctx context.Context, id string) (models.ExportTask, error)
	UpdateStatus(ctx context.Context, id string, status string, errMsg string, filePath string) error
	ListPending(ctx context.Context) ([]models.ExportTask, error)
}
