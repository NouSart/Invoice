package handlers

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"invoice/server/internal/db"
)

// Deps 是 handler 需要的依赖，通过显式注入而不是包级变量。
type Deps struct {
	DB  *db.DB
	Log *slog.Logger
}

// NewRouter 返回带路由表的 handler。
//
// 用 Go 1.22 起支持的「方法 + 路径」模式，路由表一眼能看完。
func NewRouter(d Deps) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", d.Health)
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
