package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strconv"

	"invoice/server/internal/models"
	"invoice/server/internal/repositories"
)

// invoiceStore 是 handler 用到的记录能力。
type invoiceStore interface {
	Create(ctx context.Context, in *models.Invoice) (models.Invoice, error)
	Get(ctx context.Context, id string) (models.Invoice, error)
	List(ctx context.Context, q repositories.InvoiceQuery) ([]models.Invoice, int64, error)
	Update(ctx context.Context, in *models.Invoice) error
	Delete(ctx context.Context, id string) error
	Counts(ctx context.Context, ownerID string) (repositories.Counts, error)
	SetStatus(ctx context.Context, id string, t models.InvType) error
	MarkReimbursed(ctx context.Context, id string) (bool, error)
	MarkRevision(ctx context.Context, id string) (bool, error)
	MarkSubmitted(ctx context.Context, id string, to models.InvType) (bool, error)
}

// logStore 是 handler 用到的日志能力。
type logStore interface {
	Append(ctx context.Context, in *models.CmtLog) error
	OwnerOf(ctx context.Context, invoiceID string) (string, bool, error)
}

// recordResp 对应 openapi 的 Record schema。
type recordResp struct {
	ID         string `json:"id"`
	Code       string `json:"code"`
	Date       string `json:"date"`
	Seller     string `json:"seller"`
	Buyer      string `json:"buyer"`
	Amount     int64  `json:"amount"`
	Currency   string `json:"currency"`
	AmoType    int    `json:"amo_type"`
	Tip        string `json:"tip"`
	SetDate    string `json:"set_date"`
	UpdateTime string `json:"update_time"`
	InvType    int    `json:"inv_type"`
	FinishDate string `json:"finish_date,omitempty"`
}

// toRecordResp 把库行映射成响应体。
func toRecordResp(inv models.Invoice) recordResp {
	return recordResp{
		ID:         inv.ID,
		Code:       inv.Code,
		Date:       inv.IssueDate,
		Seller:     inv.Seller,
		Buyer:      inv.Buyer,
		Amount:     inv.Amount,
		Currency:   inv.Currency,
		AmoType:    int(inv.ExpenseType),
		Tip:        inv.Tip,
		SetDate:    toRFC3339(inv.CreatedAt),
		UpdateTime: toRFC3339(inv.UpdatedAt),
		InvType:    int(inv.InvType),
		FinishDate: toRFC3339(inv.ReimburseAt),
	}
}

// createRecordRequest 对应 openapi 的 CreateRecord。
type createRecordRequest struct {
	Code     string `json:"code"`
	Date     string `json:"date"`
	Seller   string `json:"seller"`
	Buyer    string `json:"buyer"`
	Amount   int64  `json:"amount"`
	Currency string `json:"currency"`
	AmoType  int    `json:"amo_type"`
	Tip      string `json:"tip"`
}

// datePattern 是开票日期的格式：8 位数字。
var datePattern = regexp.MustCompile(`^[0-9]{8}$`)

// seeAll 表示能看到全部记录（ac_check 或 ac_set）。
func seeAll(u models.User) bool { return u.AcCheck || u.AcSet }

// seeOwn 表示至少能看到自己的记录（ac_list 或 ac_cmt）。
func seeOwn(u models.User) bool { return u.AcList || u.AcCmt }

// CreateRecord 处理 POST /api/records。
func (d Deps) CreateRecord(w http.ResponseWriter, r *http.Request) {
	u, ok := userFrom(r.Context())
	if !ok {
		writeProblem(w, problem{Type: "/errors/unauthorized", Title: "未登录", Status: http.StatusUnauthorized})
		return
	}
	if !u.AcCmt {
		writeProblem(w, problem{Type: "/errors/forbidden", Title: "没有提交记录的权限", Status: http.StatusForbidden})
		return
	}

	var in createRecordRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&in); err != nil {
		writeProblem(w, problem{Type: "/errors/bad-request", Title: "请求体不是合法 JSON", Status: http.StatusBadRequest})
		return
	}
	if msg := validateCreate(in); msg != "" {
		writeProblem(w, problem{Type: "/errors/bad-request", Title: msg, Status: http.StatusBadRequest})
		return
	}

	inv := models.Invoice{
		Code:        in.Code,
		IssueDate:   in.Date,
		Seller:      in.Seller,
		Buyer:       in.Buyer,
		Amount:      in.Amount,
		Currency:    in.Currency,
		ExpenseType: models.ExpenseType(in.AmoType),
		Tip:         in.Tip,
		InvType:     models.InvUnprocessed,
	}

	created, err := d.Invoices.Create(r.Context(), &inv)
	if err != nil {
		d.log().Error("创建记录失败", "err", err)
		writeProblem(w, problem{Type: "/errors/internal", Title: "创建记录失败", Status: http.StatusInternalServerError})
		return
	}

	// 写创建日志：owner 以后就靠这条日志推导（D5），漏写等于丢掉所有权。
	if err := d.Logs.Append(r.Context(), &models.CmtLog{
		CmtType:    0,
		TargetType: 0,
		TargetID:   created.ID,
		ActorID:    u.ID,
	}); err != nil {
		d.log().Error("写创建日志失败", "id", created.ID, "err", err)
	}

	writeJSON(w, http.StatusCreated, toRecordResp(created))
}

// ListRecords 处理 GET /api/records。
func (d Deps) ListRecords(w http.ResponseWriter, r *http.Request) {
	u, ok := userFrom(r.Context())
	if !ok {
		writeProblem(w, problem{Type: "/errors/unauthorized", Title: "未登录", Status: http.StatusUnauthorized})
		return
	}
	if !seeAll(u) && !seeOwn(u) {
		writeProblem(w, problem{Type: "/errors/forbidden", Title: "没有查看记录的权限", Status: http.StatusForbidden})
		return
	}

	q, msg := parseInvoiceQuery(r)
	if msg != "" {
		writeProblem(w, problem{Type: "/errors/bad-request", Title: msg, Status: http.StatusBadRequest})
		return
	}
	if !seeAll(u) {
		q.OwnerID = u.ID
	}

	items, total, err := d.Invoices.List(r.Context(), q)
	if err != nil {
		d.log().Error("查询记录失败", "err", err)
		writeProblem(w, problem{Type: "/errors/internal", Title: "查询记录失败", Status: http.StatusInternalServerError})
		return
	}

	out := make([]recordResp, 0, len(items))
	for _, inv := range items {
		out = append(out, toRecordResp(inv))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items":     out,
		"total":     total,
		"page":      q.Page,
		"page_size": q.PageSize,
	})
}

// GetRecord 处理 GET /api/records/{id}。
func (d Deps) GetRecord(w http.ResponseWriter, r *http.Request) {
	u, ok := userFrom(r.Context())
	if !ok {
		writeProblem(w, problem{Type: "/errors/unauthorized", Title: "未登录", Status: http.StatusUnauthorized})
		return
	}

	inv, err := d.Invoices.Get(r.Context(), r.PathValue("id"))
	if errors.Is(err, repositories.ErrNotFound) {
		writeProblem(w, problem{Type: "/errors/not-found", Title: "记录不存在", Status: http.StatusNotFound})
		return
	}
	if err != nil {
		d.log().Error("查询记录失败", "err", err)
		writeProblem(w, problem{Type: "/errors/internal", Title: "查询记录失败", Status: http.StatusInternalServerError})
		return
	}

	owner, hasOwner, err := d.Logs.OwnerOf(r.Context(), inv.ID)
	if err != nil {
		d.log().Error("查询创建者失败", "id", inv.ID, "err", err)
	}
	if !seeAll(u) && (!hasOwner || owner != u.ID) {
		writeProblem(w, problem{Type: "/errors/forbidden", Title: "无权查看这条记录", Status: http.StatusForbidden})
		return
	}

	writeJSON(w, http.StatusOK, toRecordResp(inv))
}

// CountsRecords 处理 GET /api/records/counts。
func (d Deps) CountsRecords(w http.ResponseWriter, r *http.Request) {
	u, ok := userFrom(r.Context())
	if !ok {
		writeProblem(w, problem{Type: "/errors/unauthorized", Title: "未登录", Status: http.StatusUnauthorized})
		return
	}
	if !seeAll(u) && !seeOwn(u) {
		writeProblem(w, problem{Type: "/errors/forbidden", Title: "没有查看记录的权限", Status: http.StatusForbidden})
		return
	}

	owner := ""
	if !seeAll(u) {
		owner = u.ID
	}
	c, err := d.Invoices.Counts(r.Context(), owner)
	if err != nil {
		d.log().Error("统计失败", "err", err)
		writeProblem(w, problem{Type: "/errors/internal", Title: "统计失败", Status: http.StatusInternalServerError})
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"counts": map[string]int64{
			"unprocessed":      c.Unprocessed,
			"processed":        c.Processed,
			"reimbursed":       c.Reimbursed,
			"pending_revision": c.PendingRevision,
		},
		"total": c.Total,
	})
}

// validateCreate 返回空串表示通过，否则返回给用户看的原因。
func validateCreate(in createRecordRequest) string {
	switch {
	case !datePattern.MatchString(in.Date):
		return "开票日期必须是 8 位 YYYYMMDD"
	case in.Seller == "":
		return "销售方不能为空"
	case in.Amount <= 0:
		return "金额必须大于 0（单位：分）"
	case len(in.Seller) > 200:
		return "销售方名称过长"
	case len(in.Buyer) > 200:
		return "购买方名称过长"
	case len(in.Code) > 32:
		return "票面代码过长"
	case len(in.Tip) > 500:
		return "费用说明过长"
	case in.AmoType != 0 && in.AmoType != 1:
		return "amo_type 只能是 0（非实物）或 1（实物）"
	}
	return ""
}

// parseInvoiceQuery 解析列表查询参数。
func parseInvoiceQuery(r *http.Request) (repositories.InvoiceQuery, string) {
	qv := r.URL.Query()
	q := repositories.InvoiceQuery{Page: 1, PageSize: 20}

	if v := qv.Get("page"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			return q, "page 必须是正整数"
		}
		q.Page = n
	}
	if v := qv.Get("page_size"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 100 {
			return q, "page_size 必须在 1..100"
		}
		q.PageSize = n
	}
	if v := qv.Get("status"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 || n > 3 {
			return q, "status 必须是 0..3"
		}
		t := models.InvType(n)
		q.Status = &t
	}
	if v := qv.Get("amo_type"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || (n != 0 && n != 1) {
			return q, "amo_type 只能是 0 或 1"
		}
		t := models.ExpenseType(n)
		q.Expense = &t
	}
	if v := qv.Get("date_from"); v != "" {
		if !datePattern.MatchString(v) {
			return q, "date_from 必须是 8 位 YYYYMMDD"
		}
		q.DateFrom = v
	}
	if v := qv.Get("date_to"); v != "" {
		if !datePattern.MatchString(v) {
			return q, "date_to 必须是 8 位 YYYYMMDD"
		}
		q.DateTo = v
	}
	if v := qv.Get("amount_min"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 0 {
			return q, "amount_min 必须是非负整数"
		}
		q.AmountMin = &n
	}
	if v := qv.Get("amount_max"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 0 {
			return q, "amount_max 必须是非负整数"
		}
		q.AmountMax = &n
	}
	if v := qv.Get("q"); v != "" {
		if len(v) > 100 {
			return q, "关键词不能超过 100 字"
		}
		q.Keyword = v
	}
	if v := qv.Get("sort"); v != "" {
		switch v {
		case "date", "-date", "amount", "-amount", "update_time", "-update_time":
			q.Sort = v
		default:
			return q, "sort 取值不合法"
		}
	}
	return q, ""
}

// 编译期确认仓储实现了 handler 需要的窄接口。
var (
	_ invoiceStore = (*repositories.InvoiceStore)(nil)
	_ logStore     = (*repositories.CmtLogStore)(nil)
)
