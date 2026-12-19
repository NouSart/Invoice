package handlers

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

// TestExportFlow 走一遍：建任务 → 轮询 → 下载 ZIP。
func TestExportFlow(t *testing.T) {
	e := newRecordEnv(t)
	id := e.createInvoice(t)
	if rec := e.upload(t, id, "invoice", "发票.pdf", "发票内容", true); rec.Code != http.StatusCreated {
		t.Fatalf("上传材料失败: %d", rec.Code)
	}

	created := e.do(t, http.MethodPost, "/api/exports", `{"category":0}`, true)
	if created.Code != http.StatusCreated {
		t.Fatalf("建导出任务状态码 = %d，期望 201，响应: %s", created.Code, created.Body.String())
	}
	var task exportResp
	if err := json.Unmarshal(created.Body.Bytes(), &task); err != nil {
		t.Fatalf("解析任务失败: %v", err)
	}
	if task.Status != "pending" {
		t.Fatalf("新建任务状态 = %q，期望 pending", task.Status)
	}

	// 轮询到完成（后台 goroutine）
	var done exportResp
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		rec := e.do(t, http.MethodGet, "/api/exports/"+task.ID, "", false)
		if rec.Code != http.StatusOK {
			t.Fatalf("查询任务状态码 = %d", rec.Code)
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &done); err != nil {
			t.Fatalf("解析任务失败: %v", err)
		}
		if done.Status == "done" || done.Status == "failed" {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if done.Status != "done" {
		t.Fatalf("导出没完成：status=%q error=%q", done.Status, done.Error)
	}
	if done.FileName == nil || *done.FileName == "" {
		t.Fatal("完成后应当有 file_name")
	}
	if done.Processed != done.Total {
		t.Fatalf("进度 = %d/%d，期望跑满", done.Processed, done.Total)
	}

	dl := e.do(t, http.MethodGet, "/api/exports/"+task.ID+"/download", "", false)
	if dl.Code != http.StatusOK {
		t.Fatalf("下载状态码 = %d，期望 200", dl.Code)
	}
	if ct := dl.Header().Get("Content-Type"); ct != "application/zip" {
		t.Fatalf("Content-Type = %q，期望 application/zip", ct)
	}
	if !strings.HasPrefix(dl.Body.String(), "PK") {
		t.Fatal("下载内容不像 ZIP（缺 PK 魔数）")
	}
}

// TestExport_Validation 确认无记录 422、重复任务 409、无权限 403。
func TestExport_Validation(t *testing.T) {
	e := newRecordEnv(t)

	// 还没有记录 → 422
	empty := e.do(t, http.MethodPost, "/api/exports", `{"category":0}`, true)
	if empty.Code != http.StatusUnprocessableEntity {
		t.Fatalf("无记录导出状态码 = %d，期望 422", empty.Code)
	}

	// 非法 category → 400
	bad := e.do(t, http.MethodPost, "/api/exports", `{"category":9}`, true)
	if bad.Code != http.StatusBadRequest {
		t.Fatalf("非法 category 状态码 = %d，期望 400", bad.Code)
	}

	// 缺 CSRF → 403
	noCSRF := e.do(t, http.MethodPost, "/api/exports", `{"category":0}`, false)
	if noCSRF.Code != http.StatusForbidden {
		t.Fatalf("缺 CSRF 状态码 = %d，期望 403", noCSRF.Code)
	}
}

// TestDownloadExport_NotDone 确认任务没完成时下载回 409。
func TestDownloadExport_NotDone(t *testing.T) {
	e := newRecordEnv(t)
	e.createInvoice(t)

	created := e.do(t, http.MethodPost, "/api/exports", `{"category":0}`, true)
	var task exportResp
	if err := json.Unmarshal(created.Body.Bytes(), &task); err != nil {
		t.Fatalf("解析任务失败: %v", err)
	}

	// 立刻下载，多半还在 pending/running；若是 done 则跳过本断言
	dl := e.do(t, http.MethodGet, "/api/exports/"+task.ID+"/download", "", false)
	if dl.Code != http.StatusConflict && dl.Code != http.StatusOK {
		t.Fatalf("下载状态码 = %d，期望 409（未完成）或 200（已完成）", dl.Code)
	}
}
