package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"invoice/server/internal/models"
	"invoice/server/internal/repositories"
)

// statusStore 是状态流转用到的记录能力。
type statusStore interface {
	Get(ctx context.Context, id string) (models.Invoice, error)
	Update(ctx context.Context, in *models.Invoice) error
	Delete(ctx context.Context, id string) error
	MarkReimbursed(ctx context.Context, id string) (bool, error)
	MarkRevision(ctx context.Context, id string) (bool, error)
	MarkSubmitted(ctx context.Context, id string, to models.InvType) (bool, error)
}

// updateRecordRequest 对应 openapi 的 UpdateRecord（全部可选）。
type updateRecordRequest struct {
	Code     *string `json:"code"`
	Date     *string `json:"date"`
	Seller   *string `json:"seller"`
	Buyer    *string `json:"buyer"`
	Amount   *int64  `json:"amount"`
	Currency *string `json:"currency"`
	AmoType  *int    `json:"amo_type"`
	Tip      *string `json:"tip"`
}

// ownerOrForbidden 读取记录并确认调用者能看到/操作它。
//
// 返回 (记录, 是否放行)；不放行时已经把响应写好了。
func (d Deps) ownerOrForbidden(w http.ResponseWriter, r *http.Request, user models.User) (models.Invoice, bool) {
	id := r.PathValue("id")
	inv, err := d.Invoices.Get(r.Context(), id)
	if errors.Is(err, repositories.ErrNotFound) {
		writeProblem(w, problem{Type: "/errors/not-found", Title: "记录不存在", Status: http.StatusNotFound})
		return models.Invoice{}, false
	}
	if err != nil {
		d.log().Error("查询记录失败", "err", err)
		writeProblem(w, problem{Type: "/errors/internal", Title: "查询记录失败", Status: http.StatusInternalServerError})
		return models.Invoice{}, false
	}

	owner, hasOwner, err := d.Logs.OwnerOf(r.Context(), id)
	if err != nil {
		d.log().Error("查询创建者失败", "err", err)
	}
	if !seeAll(user) && (!hasOwner || owner != user.ID) {
		writeProblem(w, problem{Type: "/errors/forbidden", Title: "无权操作这条记录", Status: http.StatusForbidden})
		return models.Invoice{}, false
	}
	return inv, true
}

// writeLog 写一条操作日志；失败只记日志，不影响主流程。
func (d Deps) writeLog(ctx context.Context, cmtType int, targetID, actorID string) {
	if d.Logs == nil {
		return
	}
	if err := d.Logs.Append(ctx, &models.CmtLog{
		CmtType:    cmtType,
		TargetType: 0,
		TargetID:   targetID,
		ActorID:    actorID,
	}); err != nil {
		d.log().Warn("写操作日志失败", "cmt_type", cmtType, "target", targetID, "err", err)
	}
}

// UpdateRecord 处理 PATCH /api/records/{id}。
func (d Deps) UpdateRecord(w http.ResponseWriter, r *http.Request) {
	user, ok := userFrom(r.Context())
	if !ok {
		writeProblem(w, problem{Type: "/errors/unauthorized", Title: "未登录", Status: http.StatusUnauthorized})
		return
	}
	inv, ok := d.ownerOrForbidden(w, r, user)
	if !ok {
		return
	}
	if inv.InvType == models.InvReimbursed {
		writeProblem(w, problem{Type: "/errors/forbidden", Title: "已报销的记录只读", Status: http.StatusForbidden})
		return
	}
	if !user.AcCmt {
		writeProblem(w, problem{Type: "/errors/forbidden", Title: "没有编辑记录的权限", Status: http.StatusForbidden})
		return
	}

	var in updateRecordRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&in); err != nil {
		writeProblem(w, problem{Type: "/errors/bad-request", Title: "请求体不是合法 JSON", Status: http.StatusBadRequest})
		return
	}
	if msg := applyUpdate(&inv, in); msg != "" {
		writeProblem(w, problem{Type: "/errors/bad-request", Title: msg, Status: http.StatusBadRequest})
		return
	}

	if err := d.Invoices.Update(r.Context(), &inv); err != nil {
		if errors.Is(err, repositories.ErrNotFound) {
			writeProblem(w, problem{Type: "/errors/not-found", Title: "记录不存在", Status: http.StatusNotFound})
			return
		}
		d.log().Error("更新记录失败", "err", err)
		writeProblem(w, problem{Type: "/errors/internal", Title: "更新记录失败", Status: http.StatusInternalServerError})
		return
	}

	d.writeLog(r.Context(), 1, inv.ID, user.ID)
	writeJSON(w, http.StatusOK, toRecordResp(inv))
}

// DeleteRecord 处理 DELETE /api/records/{id}。
func (d Deps) DeleteRecord(w http.ResponseWriter, r *http.Request) {
	user, ok := userFrom(r.Context())
	if !ok {
		writeProblem(w, problem{Type: "/errors/unauthorized", Title: "未登录", Status: http.StatusUnauthorized})
		return
	}
	inv, ok := d.ownerOrForbidden(w, r, user)
	if !ok {
		return
	}
	if inv.InvType == models.InvReimbursed {
		writeProblem(w, problem{Type: "/errors/forbidden", Title: "已报销的记录不能删除", Status: http.StatusForbidden})
		return
	}
	if !user.AcCmt {
		writeProblem(w, problem{Type: "/errors/forbidden", Title: "没有删除记录的权限", Status: http.StatusForbidden})
		return
	}

	if err := d.Invoices.Delete(r.Context(), inv.ID); err != nil {
		if errors.Is(err, repositories.ErrNotFound) {
			writeProblem(w, problem{Type: "/errors/not-found", Title: "记录不存在", Status: http.StatusNotFound})
			return
		}
		d.log().Error("删除记录失败", "err", err)
		writeProblem(w, problem{Type: "/errors/internal", Title: "删除记录失败", Status: http.StatusInternalServerError})
		return
	}

	d.writeLog(r.Context(), 8, inv.ID, user.ID)
	w.WriteHeader(http.StatusNoContent)
}

// ConfirmRecord 处理 POST /api/records/{id}/confirm（已处理 → 已报销）。
func (d Deps) ConfirmRecord(w http.ResponseWriter, r *http.Request) {
	user, ok := userFrom(r.Context())
	if !ok {
		writeProblem(w, problem{Type: "/errors/unauthorized", Title: "未登录", Status: http.StatusUnauthorized})
		return
	}
	if !user.AcCheck {
		writeProblem(w, problem{Type: "/errors/forbidden", Title: "没有最终确认的权限", Status: http.StatusForbidden})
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

	if inv.InvType != models.InvProcessed {
		writeProblem(w, problem{
			Type:   "/errors/conflict",
			Title:  "只有「已处理」的记录才能确认报销",
			Status: http.StatusConflict,
		})
		return
	}

	// 确认前重算一次：材料可能在「已处理」之后被删过。
	if d.Status != nil {
		now, derr := d.Status.Derive(r.Context(), inv)
		if derr != nil {
			d.log().Error("重算状态失败", "err", derr)
		} else if now != models.InvProcessed {
			writeProblem(w, problem{
				Type:   "/errors/material-missing",
				Title:  "材料不齐，不能确认报销",
				Status: http.StatusUnprocessableEntity,
			})
			return
		}
	}

	changed, err := d.Invoices.MarkReimbursed(r.Context(), inv.ID)
	if err != nil {
		d.log().Error("确认报销失败", "err", err)
		writeProblem(w, problem{Type: "/errors/internal", Title: "确认报销失败", Status: http.StatusInternalServerError})
		return
	}
	if !changed {
		writeProblem(w, problem{
			Type:   "/errors/conflict",
			Title:  "记录状态已被其他人改动，请刷新后重试",
			Status: http.StatusConflict,
		})
		return
	}

	d.writeLog(r.Context(), 4, inv.ID, user.ID)
	if updated, err := d.Invoices.Get(r.Context(), inv.ID); err == nil {
		inv = updated
	}
	writeJSON(w, http.StatusOK, toRecordResp(inv))
}

// WithdrawRecord 处理 POST /api/records/{id}/withdraw（未处理/已处理 → 待修订）。
func (d Deps) WithdrawRecord(w http.ResponseWriter, r *http.Request) {
	user, ok := userFrom(r.Context())
	if !ok {
		writeProblem(w, problem{Type: "/errors/unauthorized", Title: "未登录", Status: http.StatusUnauthorized})
		return
	}
	inv, ok := d.ownerOrForbidden(w, r, user)
	if !ok {
		return
	}
	if !user.AcCmt {
		writeProblem(w, problem{Type: "/errors/forbidden", Title: "没有撤回的权限", Status: http.StatusForbidden})
		return
	}

	switch inv.InvType {
	case models.InvReimbursed:
		writeProblem(w, problem{Type: "/errors/forbidden", Title: "已报销的记录不能撤回", Status: http.StatusForbidden})
		return
	case models.InvPendingRevision:
		writeProblem(w, problem{Type: "/errors/conflict", Title: "记录已经是待修订", Status: http.StatusConflict})
		return
	}

	changed, err := d.Invoices.MarkRevision(r.Context(), inv.ID)
	if err != nil {
		d.log().Error("撤回失败", "err", err)
		writeProblem(w, problem{Type: "/errors/internal", Title: "撤回失败", Status: http.StatusInternalServerError})
		return
	}
	if !changed {
		writeProblem(w, problem{Type: "/errors/conflict", Title: "记录状态已被其他人改动", Status: http.StatusConflict})
		return
	}

	d.writeLog(r.Context(), 2, inv.ID, user.ID)
	if updated, err := d.Invoices.Get(r.Context(), inv.ID); err == nil {
		inv = updated
	}
	writeJSON(w, http.StatusOK, toRecordResp(inv))
}

// SubmitRecord 处理 POST /api/records/{id}/submit（待修订 → 未处理/已处理）。
func (d Deps) SubmitRecord(w http.ResponseWriter, r *http.Request) {
	user, ok := userFrom(r.Context())
	if !ok {
		writeProblem(w, problem{Type: "/errors/unauthorized", Title: "未登录", Status: http.StatusUnauthorized})
		return
	}
	inv, ok := d.ownerOrForbidden(w, r, user)
	if !ok {
		return
	}
	if !user.AcCmt {
		writeProblem(w, problem{Type: "/errors/forbidden", Title: "没有提交的权限", Status: http.StatusForbidden})
		return
	}
	if inv.InvType != models.InvPendingRevision {
		writeProblem(w, problem{Type: "/errors/conflict", Title: "只有「待修订」的记录才能提交", Status: http.StatusConflict})
		return
	}

	// 提交前按材料重算：齐全 → 已处理，不齐 → 未处理。
	next := models.InvUnprocessed
	if d.Status != nil {
		derived, err := d.Status.Evaluate(r.Context(), inv)
		if err != nil {
			d.log().Error("重算状态失败", "err", err)
			writeProblem(w, problem{Type: "/errors/internal", Title: "重算状态失败", Status: http.StatusInternalServerError})
			return
		}
		next = derived
	}

	changed, err := d.Invoices.MarkSubmitted(r.Context(), inv.ID, next)
	if err != nil {
		d.log().Error("提交失败", "err", err)
		writeProblem(w, problem{Type: "/errors/internal", Title: "提交失败", Status: http.StatusInternalServerError})
		return
	}
	if !changed {
		writeProblem(w, problem{Type: "/errors/conflict", Title: "记录状态已被其他人改动", Status: http.StatusConflict})
		return
	}

	d.writeLog(r.Context(), 3, inv.ID, user.ID)
	if updated, err := d.Invoices.Get(r.Context(), inv.ID); err == nil {
		inv = updated
	}
	writeJSON(w, http.StatusOK, toRecordResp(inv))
}

// applyUpdate 把可选字段写进 inv；返回空串表示通过。
func applyUpdate(inv *models.Invoice, in updateRecordRequest) string {
	if in.Date != nil {
		if !datePattern.MatchString(*in.Date) {
			return "开票日期必须是 8 位 YYYYMMDD"
		}
		inv.IssueDate = *in.Date
	}
	if in.Seller != nil {
		if *in.Seller == "" || len(*in.Seller) > 200 {
			return "销售方不能为空且不超过 200 字"
		}
		inv.Seller = *in.Seller
	}
	if in.Buyer != nil {
		if len(*in.Buyer) > 200 {
			return "购买方名称过长"
		}
		inv.Buyer = *in.Buyer
	}
	if in.Amount != nil {
		if *in.Amount <= 0 {
			return "金额必须大于 0（单位：分）"
		}
		inv.Amount = *in.Amount
	}
	if in.Currency != nil {
		inv.Currency = *in.Currency
	}
	if in.AmoType != nil {
		if *in.AmoType != 0 && *in.AmoType != 1 {
			return "amo_type 只能是 0 或 1"
		}
		inv.ExpenseType = models.ExpenseType(*in.AmoType)
	}
	if in.Code != nil {
		if len(*in.Code) > 32 {
			return "票面代码过长"
		}
		inv.Code = *in.Code
	}
	if in.Tip != nil {
		if len(*in.Tip) > 500 {
			return "费用说明过长"
		}
		inv.Tip = *in.Tip
	}
	return ""
}
