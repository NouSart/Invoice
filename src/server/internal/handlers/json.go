package handlers

import (
	"encoding/json"
	"log/slog"
	"net/http"
)

// problem 是 RFC 7807 的错误体，字段与 api/openapi.yaml 的 Problem 一致。
type problem struct {
	Type   string `json:"type"`
	Title  string `json:"title"`
	Status int    `json:"status"`
	Detail string `json:"detail,omitempty"`
}

// writeJSON 输出 JSON，并显式声明 charset，避免中文被当成 latin-1。
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		// 响应头已经发出，这里只能记录，无法再改状态码。
		slog.Error("写 JSON 响应失败", "err", err)
	}
}

// writeProblem 输出 problem+json。
func writeProblem(w http.ResponseWriter, p problem) {
	w.Header().Set("Content-Type", "application/problem+json; charset=utf-8")
	w.WriteHeader(p.Status)
	if err := json.NewEncoder(w).Encode(p); err != nil {
		slog.Error("写 Problem 响应失败", "err", err)
	}
}
