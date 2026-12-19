package handlers

import (
	"context"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"invoice/server/internal/auth"
	"invoice/server/internal/db"
	"invoice/server/internal/storage"
)

// Deps 是 handler 需要的依赖，通过显式注入而不是包级变量。
type Deps struct {
	DB          *db.DB
	Log         *slog.Logger
	Users       userStore
	Invoices    invoiceStore
	Logs        logStore
	Materials   materialStore
	Exports     exportStore
	Status      statusDeriver
	Files       *storage.Store
	ExportFiles *storage.Store
	Signer      *auth.Signer
	Limiter     *LoginLimiter
	// WG 可选：后台导出任务会登记进来，测试与优雅退出可以等它跑完。
	WG *sync.WaitGroup
}

// NewRouter 返回带路由表的 handler。
//
// 公开端点：健康检查、登录。其余一律先过会话中间件；改状态的再过 CSRF。
func NewRouter(d Deps) http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /api/health", d.Health)

	mux.HandleFunc("POST /api/auth/login", d.Login)
	mux.HandleFunc("POST /api/auth/logout", d.WithSession(d.WithCSRF(d.Logout)))
	mux.HandleFunc("GET /api/auth/me", d.WithSession(d.Me))
	mux.HandleFunc("POST /api/auth/password", d.WithSession(d.WithCSRF(d.ChangePassword)))

	mux.HandleFunc("GET /api/records", d.WithSession(d.ListRecords))
	mux.HandleFunc("POST /api/records", d.WithSession(d.WithCSRF(d.CreateRecord)))
	mux.HandleFunc("GET /api/records/counts", d.WithSession(d.CountsRecords))
	mux.HandleFunc("GET /api/records/{id}", d.WithSession(d.GetRecord))
	mux.HandleFunc("PATCH /api/records/{id}", d.WithSession(d.WithCSRF(d.UpdateRecord)))
	mux.HandleFunc("DELETE /api/records/{id}", d.WithSession(d.WithCSRF(d.DeleteRecord)))
	mux.HandleFunc("POST /api/records/{id}/confirm", d.WithSession(d.WithCSRF(d.ConfirmRecord)))
	mux.HandleFunc("POST /api/records/{id}/withdraw", d.WithSession(d.WithCSRF(d.WithdrawRecord)))
	mux.HandleFunc("POST /api/records/{id}/submit", d.WithSession(d.WithCSRF(d.SubmitRecord)))

	mux.HandleFunc("POST /api/records/{id}/materials", d.WithSession(d.WithCSRF(d.UploadMaterial)))
	mux.HandleFunc("DELETE /api/materials/{mid}", d.WithSession(d.WithCSRF(d.DeleteMaterial)))
	mux.HandleFunc("GET /api/materials/{mid}/file", d.WithSession(d.DownloadMaterial))

	mux.HandleFunc("POST /api/exports", d.WithSession(d.WithCSRF(d.CreateExport)))
	mux.HandleFunc("GET /api/exports/{id}", d.WithSession(d.GetExport))
	mux.HandleFunc("GET /api/exports/{id}/download", d.WithSession(d.DownloadExport))

	return mux
}

// Health 处理 GET /api/health。
//
// 依据 api/openapi.yaml：200 返回 {status, db, version}；
// 三库任一不可读返回 503 + Problem（type=/errors/db-unavailable）。
func (d Deps) Health(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()

	h, err := d.DB.Health(ctx)
	if err != nil {
		d.log().Error("健康检查失败", "err", err)
		writeProblem(w, problem{
			Type:   "/errors/db-unavailable",
			Title:  "数据库不可用",
			Status: http.StatusServiceUnavailable,
			Detail: err.Error(),
		})
		return
	}
	writeJSON(w, http.StatusOK, h)
}

// log 保证 Deps 没传 Logger 时也不会 panic。
func (d Deps) log() *slog.Logger {
	if d.Log != nil {
		return d.Log
	}
	return slog.Default()
}
