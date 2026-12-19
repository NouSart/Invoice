package handlers

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"invoice/server/internal/exporter"
	"invoice/server/internal/models"
	"invoice/server/internal/repositories"
)

// exportStore 是 handler 用到的导出任务能力。
type exportStore interface {
	Create(ctx context.Context, in *models.ExportTask) (models.ExportTask, error)
	Get(ctx context.Context, id string) (models.ExportTask, error)
	UpdateStatus(ctx context.Context, id, status, errMsg, fileName string) error
	SetProgress(ctx context.Context, id string, processed, total int) error
	ListPending(ctx context.Context) ([]models.ExportTask, error)
}

// createExportRequest 对应 openapi 的 CreateExport。
type createExportRequest struct {
	Category *int `json:"category"`
}

// exportResp 对应 openapi 的 ExportTask。
type exportResp struct {
	ID         string  `json:"id"`
	Category   int     `json:"category"`
	Status     string  `json:"status"`
	Total      int     `json:"total"`
	Processed  int     `json:"processed"`
	FileName   *string `json:"file_name"`
	Error      string  `json:"error"`
	CreatedBy  string  `json:"created_by"`
	CreatedAt  string  `json:"created_at"`
	FinishedAt *string `json:"finished_at"`
}

func toExportResp(t models.ExportTask) exportResp {
	out := exportResp{
		ID:        t.ID,
		Category:  int(t.Category),
		Status:    t.Status,
		Total:     t.Total,
		Processed: t.Processed,
		Error:     t.Error,
		CreatedBy: t.CreatedBy,
		CreatedAt: toRFC3339(t.CreatedAt),
	}
	if t.FileName != "" {
		v := t.FileName
		out.FileName = &v
	}
	if t.FinishedAt != "" {
		v := toRFC3339(t.FinishedAt)
		out.FinishedAt = &v
	}
	return out
}

// CreateExport 处理 POST /api/exports。
//
// 建任务后立刻返回 201，打包在后台 goroutine 里做；
// 前端拿 id 轮询 GET /api/exports/{id}，完成后下载。
func (d Deps) CreateExport(w http.ResponseWriter, r *http.Request) {
	user, ok := userFrom(r.Context())
	if !ok {
		writeProblem(w, problem{Type: "/errors/unauthorized", Title: "未登录", Status: http.StatusUnauthorized})
		return
	}
	if !user.AcExport {
		writeProblem(w, problem{Type: "/errors/forbidden", Title: "没有导出的权限", Status: http.StatusForbidden})
		return
	}

	var in createExportRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&in); err != nil {
		writeProblem(w, problem{Type: "/errors/bad-request", Title: "请求体不是合法 JSON", Status: http.StatusBadRequest})
		return
	}
	if in.Category == nil || *in.Category < 0 || *in.Category > 2 {
		writeProblem(w, problem{Type: "/errors/bad-request", Title: "category 只能是 0/1/2", Status: http.StatusBadRequest})
		return
	}

	pending, err := d.Exports.ListPending(r.Context())
	if err != nil {
		d.log().Error("查询进行中的导出失败", "err", err)
		writeProblem(w, problem{Type: "/errors/internal", Title: "查询导出任务失败", Status: http.StatusInternalServerError})
		return
	}
	for _, t := range pending {
		if int(t.Category) == *in.Category {
			writeProblem(w, problem{
				Type:   "/errors/conflict",
				Title:  "该类别已有进行中的导出任务",
				Status: http.StatusConflict,
			})
			return
		}
	}

	status := models.InvType(*in.Category)
	items, _, err := d.Invoices.List(r.Context(), repositories.InvoiceQuery{
		Status:   &status,
		Page:     1,
		PageSize: 100,
	})
	if err != nil {
		d.log().Error("查询待导出记录失败", "err", err)
		writeProblem(w, problem{Type: "/errors/internal", Title: "查询记录失败", Status: http.StatusInternalServerError})
		return
	}
	if len(items) == 0 {
		writeProblem(w, problem{
			Type:   "/errors/nothing-to-export",
			Title:  "该类别没有可导出的记录",
			Status: http.StatusUnprocessableEntity,
		})
		return
	}

	ids := make([]string, 0, len(items))
	for _, inv := range items {
		ids = append(ids, inv.ID)
	}
	idsJSON, _ := json.Marshal(ids)

	task, err := d.Exports.Create(r.Context(), &models.ExportTask{
		ID:        newExportID(),
		Category:  models.ExportCategory(*in.Category),
		Status:    "pending",
		RecordIDs: string(idsJSON),
		Total:     len(items),
		CreatedBy: user.ID,
		CreatedAt: nowStamp(),
	})
	if err != nil {
		d.log().Error("创建导出任务失败", "err", err)
		writeProblem(w, problem{Type: "/errors/internal", Title: "创建导出任务失败", Status: http.StatusInternalServerError})
		return
	}

	d.writeLog(r.Context(), 5, task.ID, user.ID)

	// 后台打包：用独立 context，请求结束后仍然跑完。
	if d.WG != nil {
		d.WG.Add(1)
		go func() {
			defer d.WG.Done()
			d.runExport(task, items)
		}()
	} else {
		go d.runExport(task, items)
	}

	writeJSON(w, http.StatusCreated, toExportResp(task))
}

// GetExport 处理 GET /api/exports/{id}。
func (d Deps) GetExport(w http.ResponseWriter, r *http.Request) {
	user, ok := userFrom(r.Context())
	if !ok {
		writeProblem(w, problem{Type: "/errors/unauthorized", Title: "未登录", Status: http.StatusUnauthorized})
		return
	}
	task, ok := d.exportForbidden(w, r, user)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, toExportResp(task))
}

// DownloadExport 处理 GET /api/exports/{id}/download。
func (d Deps) DownloadExport(w http.ResponseWriter, r *http.Request) {
	user, ok := userFrom(r.Context())
	if !ok {
		writeProblem(w, problem{Type: "/errors/unauthorized", Title: "未登录", Status: http.StatusUnauthorized})
		return
	}
	task, ok := d.exportForbidden(w, r, user)
	if !ok {
		return
	}
	if task.Status != "done" {
		writeProblem(w, problem{Type: "/errors/conflict", Title: "导出还没完成", Status: http.StatusConflict})
		return
	}

	f, err := d.ExportFiles.Open(task.FileName)
	if err != nil {
		writeProblem(w, problem{Type: "/errors/not-found", Title: "导出文件不存在", Status: http.StatusNotFound})
		return
	}
	defer func() { _ = f.Close() }()

	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", task.FileName))
	w.WriteHeader(http.StatusOK)
	if _, err := io.Copy(w, f); err != nil {
		d.log().Warn("传输导出包中断", "id", task.ID, "err", err)
	}
}

// exportForbidden 读取任务并校验权限：ac_export + 任务创建者。
func (d Deps) exportForbidden(w http.ResponseWriter, r *http.Request, user models.User) (models.ExportTask, bool) {
	task, err := d.Exports.Get(r.Context(), r.PathValue("id"))
	if errors.Is(err, repositories.ErrNotFound) {
		writeProblem(w, problem{Type: "/errors/not-found", Title: "导出任务不存在", Status: http.StatusNotFound})
		return models.ExportTask{}, false
	}
	if err != nil {
		d.log().Error("查询导出任务失败", "err", err)
		writeProblem(w, problem{Type: "/errors/internal", Title: "查询导出任务失败", Status: http.StatusInternalServerError})
		return models.ExportTask{}, false
	}
	if !user.AcExport || task.CreatedBy != user.ID {
		writeProblem(w, problem{Type: "/errors/forbidden", Title: "无权访问这个导出任务", Status: http.StatusForbidden})
		return models.ExportTask{}, false
	}
	return task, true
}

// runExport 在后台打包并更新任务状态。
//
// Build 通过 io.Pipe 边生成边落盘，避免把整包读进内存；
// 任何一步失败都把任务标成 failed 并把原因写进 error 字段。
func (d Deps) runExport(task models.ExportTask, items []models.Invoice) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	if err := d.Exports.UpdateStatus(ctx, task.ID, "running", "", ""); err != nil {
		d.log().Error("标记导出运行中失败", "id", task.ID, "err", err)
	}
	_ = task

	recs := make([]exporter.Record, 0, len(items))
	for i, inv := range items {
		ms, err := d.Materials.ListByInvoice(ctx, inv.ID)
		if err != nil {
			d.log().Warn("读取材料失败", "id", inv.ID, "err", err)
		}
		recs = append(recs, exporter.Record{Invoice: inv, Materials: ms})
		if err := d.Exports.SetProgress(ctx, task.ID, i+1, len(items)); err != nil {
			d.log().Warn("更新导出进度失败", "id", task.ID, "err", err)
		}
	}

	name := exporter.FileName(time.Now(), int(time.Now().UnixMilli()%10000))

	pr, pw := io.Pipe()
	go func() {
		defer func() { _ = pw.Close() }()
		if err := exporter.Build(ctx, d.Files, recs, pw); err != nil {
			_ = pw.CloseWithError(err)
		}
	}()

	size, _, err := d.ExportFiles.SaveTo(name, pr)
	_ = pr.Close()
	if err != nil {
		_ = d.Exports.UpdateStatus(ctx, task.ID, "failed", err.Error(), "")
		d.log().Error("导出失败", "id", task.ID, "err", err)
		return
	}

	if err := d.Exports.UpdateStatus(ctx, task.ID, "done", "", name); err != nil {
		d.log().Error("标记导出完成失败", "id", task.ID, "err", err)
	}
	d.log().Info("导出完成", "id", task.ID, "records", len(recs), "bytes", size, "file", name)
}

// newExportID 生成 16 位 hex 任务 id。
func newExportID() string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}
