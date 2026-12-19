package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"invoice/server/internal/db"
)

// newTestDeps 在临时目录建三库，返回 handler 依赖。
func newTestDeps(t *testing.T) (Deps, *db.DB) {
	t.Helper()
	d, err := db.Open(context.Background(), db.Config{
		Dir:           t.TempDir(),
		MigrationsDir: "../../migrations",
	})
	if err != nil {
		t.Fatalf("打开三库失败: %v", err)
	}
	t.Cleanup(func() { _ = d.Close() })
	return Deps{DB: d}, d
}

// TestHealth_OK 确认 200 的响应体与 openapi 的 Health schema 一致。
func TestHealth_OK(t *testing.T) {
	deps, _ := newTestDeps(t)

	rec := httptest.NewRecorder()
	NewRouter(deps).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/health", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("状态码 = %d，期望 200，响应体: %s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json; charset=utf-8" {
		t.Fatalf("Content-Type = %q", ct)
	}

	var got map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("响应不是合法 JSON: %v", err)
	}
	for _, k := range []string{"status", "db", "version"} {
		if _, ok := got[k]; !ok {
			t.Fatalf("响应缺少字段 %q，实际: %v", k, got)
		}
	}
	if got["status"] != "ok" || got["db"] != "ok" {
		t.Fatalf("status/db = %v/%v，期望 ok/ok", got["status"], got["db"])
	}
}

// TestHealth_DBError 确认库不可读时返回 503 + Problem。
func TestHealth_DBError(t *testing.T) {
	deps, d := newTestDeps(t)
	if err := d.Close(); err != nil {
		t.Fatalf("关闭库失败: %v", err)
	}

	rec := httptest.NewRecorder()
	NewRouter(deps).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/health", nil))

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("状态码 = %d，期望 503", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/problem+json; charset=utf-8" {
		t.Fatalf("Content-Type = %q，期望 problem+json", ct)
	}

	var p map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatalf("响应不是合法 JSON: %v", err)
	}
	if p["status"] != float64(503) {
		t.Fatalf("problem.status = %v，期望 503", p["status"])
	}
	if p["type"] != "/errors/db-unavailable" {
		t.Fatalf("problem.type = %v", p["type"])
	}
}

// TestHealth_MethodNotAllowed 确认只接受 GET。
func TestHealth_MethodNotAllowed(t *testing.T) {
	deps, _ := newTestDeps(t)

	rec := httptest.NewRecorder()
	NewRouter(deps).ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/health", nil))

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("状态码 = %d，期望 405", rec.Code)
	}
}
