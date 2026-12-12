package handlers

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"path/filepath"
	"strings"

	"invoice/server/internal/models"
	"invoice/server/internal/repositories"
	"invoice/server/internal/services"
	"invoice/server/internal/storage"
)

// materialStore 是 handler 用到的材料能力。
type materialStore interface {
	Insert(ctx context.Context, in *models.Material) (models.Material, error)
	Get(ctx context.Context, id string) (models.Material, error)
	ListByInvoice(ctx context.Context, invoiceID string) ([]models.Material, error)
	SoftDelete(ctx context.Context, id string) error
}

// statusDeriver 是状态服务的窄接口，便于测试替换。
type statusDeriver interface {
	Derive(ctx context.Context, inv models.Invoice) (models.InvType, error)
	Evaluate(ctx context.Context, inv models.Invoice) (models.InvType, error)
}

// maxUploadBytes 是单份材料的上限（20 MiB）。
const maxUploadBytes = 20 << 20

// materialResp 对应 openapi 的 Material schema。
type materialResp struct {
	ID           string  `json:"id"`
	InvoiceID    string  `json:"invoice_id"`
	MaterialType string  `json:"material_type"`
	Filename     string  `json:"filename"`
	Mime         string  `json:"mime"`
	Size         int64   `json:"size"`
	Sha256       string  `json:"sha256"`
	UploadedBy   string  `json:"uploaded_by"`
	CreatedAt    string  `json:"created_at"`
	DeletedAt    *string `json:"deleted_at"`
}

// toMaterialResp 把库行映射成响应体。
func toMaterialResp(m models.Material) materialResp {
	out := materialResp{
		ID:           m.ID,
		InvoiceID:    m.InvoiceID,
		MaterialType: string(m.Type),
		Filename:     m.Filename,
		Mime:         m.Mime,
		Size:         m.Size,
		Sha256:       m.Sha256,
		UploadedBy:   m.UploadedBy,
		CreatedAt:    toRFC3339(m.CreatedAt),
	}
	if m.DeletedAt != "" {
		v := toRFC3339(m.DeletedAt)
		out.DeletedAt = &v
	}
	return out
}

// UploadMaterial 处理 POST /api/records/{id}/materials。
//
// 顺序：鉴权 → 落盘 → 写材料行 → 重算状态。
// 落盘与写库不是同一个事务（文件系统不参与事务），所以先落盘再写库：
// 万一写库失败，最多留一个孤儿文件；反过来会留下「库里有行、文件没有」，
// 那才是会让完整性判定假绿的方向。
func (d Deps) UploadMaterial(w http.ResponseWriter, r *http.Request) {
	user, ok := userFrom(r.Context())
	if !ok {
		writeProblem(w, problem{Type: "/errors/unauthorized", Title: "未登录", Status: http.StatusUnauthorized})
		return
	}

	invoiceID := r.PathValue("id")
	inv, err := d.Invoices.Get(r.Context(), invoiceID)
	if errors.Is(err, repositories.ErrNotFound) {
		writeProblem(w, problem{Type: "/errors/not-found", Title: "记录不存在", Status: http.StatusNotFound})
		return
	}
	if err != nil {
		d.log().Error("查询记录失败", "err", err)
		writeProblem(w, problem{Type: "/errors/internal", Title: "查询记录失败", Status: http.StatusInternalServerError})
		return
	}

	if !user.AcCmt {
		writeProblem(w, problem{Type: "/errors/forbidden", Title: "没有上传材料的权限", Status: http.StatusForbidden})
		return
	}
	owner, hasOwner, _ := d.Logs.OwnerOf(r.Context(), invoiceID)
	if !hasOwner || owner != user.ID {
		writeProblem(w, problem{Type: "/errors/forbidden", Title: "只能给自己的记录上传材料", Status: http.StatusForbidden})
		return
	}
	if inv.InvType == models.InvReimbursed {
		writeProblem(w, problem{Type: "/errors/forbidden", Title: "已报销的记录不能改材料", Status: http.StatusForbidden})
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBytes+(1<<20))
	if err := r.ParseMultipartForm(maxUploadBytes); err != nil {
		writeProblem(w, problem{Type: "/errors/bad-request", Title: "上传内容过大或不是 multipart 表单", Status: http.StatusBadRequest})
		return
	}
	kind := models.MaterialType(r.FormValue("material_type"))
	if !validMaterialType(kind) {
		writeProblem(w, problem{Type: "/errors/bad-request", Title: "material_type 只能是 invoice/check/payment/usage", Status: http.StatusBadRequest})
		return
	}

	file, header, err := r.FormFile("file")
	if err != nil {
		writeProblem(w, problem{Type: "/errors/bad-request", Title: "缺少 file 字段", Status: http.StatusBadRequest})
		return
	}
	defer func() { _ = file.Close() }()

	ref, err := d.Files.Save(r.Context(), invoiceID, strings.ToLower(filepath.Ext(header.Filename)), io.LimitReader(file, maxUploadBytes))
	if err != nil {
		d.log().Error("保存材料失败", "err", err)
		writeProblem(w, problem{Type: "/errors/internal", Title: "保存文件失败", Status: http.StatusInternalServerError})
		return
	}
	if ref.Size == 0 {
		_ = d.Files.Remove(ref.Path)
		writeProblem(w, problem{Type: "/errors/unprocessable", Title: "文件是空的", Status: http.StatusUnprocessableEntity})
		return
	}

	mimeType := header.Header.Get("Content-Type")
	if mimeType == "" {
		mimeType = mime.TypeByExtension(filepath.Ext(header.Filename))
	}
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}

	saved, err := d.Materials.Insert(r.Context(), &models.Material{
		ID:         ref.ID,
		InvoiceID:  invoiceID,
		Type:       kind,
		Filename:   filepath.Base(header.Filename),
		Path:       ref.Path,
		Mime:       mimeType,
		Size:       ref.Size,
		Sha256:     ref.Sha256,
		UploadedBy: user.ID,
		CreatedAt:  nowStamp(),
	})
	if err != nil {
		_ = d.Files.Remove(ref.Path)
		d.log().Error("写材料行失败", "err", err)
		writeProblem(w, problem{Type: "/errors/internal", Title: "写材料记录失败", Status: http.StatusInternalServerError})
		return
	}

	if err := d.syncStatus(r.Context(), inv); err != nil {
		d.log().Warn("重算状态失败", "id", invoiceID, "err", err)
	}

	writeJSON(w, http.StatusCreated, toMaterialResp(saved))
}

// DeleteMaterial 处理 DELETE /api/materials/{mid}：软删并重算状态。
func (d Deps) DeleteMaterial(w http.ResponseWriter, r *http.Request) {
	user, ok := userFrom(r.Context())
	if !ok {
		writeProblem(w, problem{Type: "/errors/unauthorized", Title: "未登录", Status: http.StatusUnauthorized})
		return
	}

	m, err := d.Materials.Get(r.Context(), r.PathValue("mid"))
	if errors.Is(err, repositories.ErrNotFound) || (err == nil && m.DeletedAt != "") {
		writeProblem(w, problem{Type: "/errors/not-found", Title: "材料不存在", Status: http.StatusNotFound})
		return
	}
	if err != nil {
		d.log().Error("查询材料失败", "err", err)
		writeProblem(w, problem{Type: "/errors/internal", Title: "查询材料失败", Status: http.StatusInternalServerError})
		return
	}

	inv, err := d.Invoices.Get(r.Context(), m.InvoiceID)
	if err != nil {
		d.log().Error("查询记录失败", "err", err)
		writeProblem(w, problem{Type: "/errors/internal", Title: "查询记录失败", Status: http.StatusInternalServerError})
		return
	}
	if !user.AcCmt {
		writeProblem(w, problem{Type: "/errors/forbidden", Title: "没有删材料的权限", Status: http.StatusForbidden})
		return
	}
	owner, hasOwner, _ := d.Logs.OwnerOf(r.Context(), m.InvoiceID)
	if !hasOwner || owner != user.ID {
		writeProblem(w, problem{Type: "/errors/forbidden", Title: "只能删自己记录的材料", Status: http.StatusForbidden})
		return
	}
	if inv.InvType == models.InvReimbursed {
		writeProblem(w, problem{Type: "/errors/forbidden", Title: "已报销的记录不能改材料", Status: http.StatusForbidden})
		return
	}

	if err := d.Materials.SoftDelete(r.Context(), m.ID); err != nil {
		if errors.Is(err, repositories.ErrNotFound) {
			writeProblem(w, problem{Type: "/errors/not-found", Title: "材料不存在", Status: http.StatusNotFound})
			return
		}
		d.log().Error("软删材料失败", "err", err)
		writeProblem(w, problem{Type: "/errors/internal", Title: "删除材料失败", Status: http.StatusInternalServerError})
		return
	}

	if err := d.syncStatus(r.Context(), inv); err != nil {
		d.log().Warn("重算状态失败", "id", inv.ID, "err", err)
	}

	w.WriteHeader(http.StatusNoContent)
}

// DownloadMaterial 处理 GET /api/materials/{mid}/file。
func (d Deps) DownloadMaterial(w http.ResponseWriter, r *http.Request) {
	user, ok := userFrom(r.Context())
	if !ok {
		writeProblem(w, problem{Type: "/errors/unauthorized", Title: "未登录", Status: http.StatusUnauthorized})
		return
	}

	m, err := d.Materials.Get(r.Context(), r.PathValue("mid"))
	if errors.Is(err, repositories.ErrNotFound) {
		writeProblem(w, problem{Type: "/errors/not-found", Title: "材料不存在", Status: http.StatusNotFound})
		return
	}
	if err != nil {
		d.log().Error("查询材料失败", "err", err)
		writeProblem(w, problem{Type: "/errors/internal", Title: "查询材料失败", Status: http.StatusInternalServerError})
		return
	}

	owner, hasOwner, _ := d.Logs.OwnerOf(r.Context(), m.InvoiceID)
	if !seeAll(user) && (!hasOwner || owner != user.ID) {
		writeProblem(w, problem{Type: "/errors/forbidden", Title: "无权下载这份材料", Status: http.StatusForbidden})
		return
	}

	f, err := d.Files.Open(m.Path)
	if errors.Is(err, storage.ErrNotFound) {
		writeProblem(w, problem{Type: "/errors/not-found", Title: "文件已不在磁盘上", Status: http.StatusNotFound})
		return
	}
	if err != nil {
		d.log().Error("打开材料失败", "err", err)
		writeProblem(w, problem{Type: "/errors/internal", Title: "打开文件失败", Status: http.StatusInternalServerError})
		return
	}
	defer func() { _ = f.Close() }()

	w.Header().Set("Content-Type", m.Mime)
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", m.Filename))
	w.WriteHeader(http.StatusOK)
	if _, err := io.Copy(w, f); err != nil {
		d.log().Warn("传输材料中断", "id", m.ID, "err", err)
	}
}

// syncStatus 重算记录状态并在变化时写回。
func (d Deps) syncStatus(ctx context.Context, inv models.Invoice) error {
	if d.Status == nil {
		return nil
	}
	next, err := d.Status.Derive(ctx, inv)
	if err != nil {
		return err
	}
	if next == inv.InvType {
		return nil
	}
	return d.Invoices.SetStatus(ctx, inv.ID, next)
}

// validMaterialType 只接受四类材料。
func validMaterialType(k models.MaterialType) bool {
	switch k {
	case models.MaterialInvoice, models.MaterialCheck, models.MaterialPayment, models.MaterialUsage:
		return true
	}
	return false
}

// 编译期确认。
var (
	_ materialStore = (*repositories.MaterialStore)(nil)
	_ statusDeriver = (*services.StatusService)(nil)
)
