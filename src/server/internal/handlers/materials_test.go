package handlers

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"invoice/server/internal/auth"
	"invoice/server/internal/models"
)

// upload 发一次 multipart 上传请求。
func (e *recordEnv) upload(t *testing.T, invoiceID, kind, filename, content string, withCSRF bool) *httptest.ResponseRecorder {
	t.Helper()

	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	if err := mw.WriteField("material_type", kind); err != nil {
		t.Fatalf("写表单字段失败: %v", err)
	}
	fw, err := mw.CreateFormFile("file", filename)
	if err != nil {
		t.Fatalf("建表单文件失败: %v", err)
	}
	if _, err := fw.Write([]byte(content)); err != nil {
		t.Fatalf("写文件内容失败: %v", err)
	}
	if err := mw.Close(); err != nil {
		t.Fatalf("关闭 multipart 失败: %v", err)
	}

	req := httptest.NewRequest(http.MethodPost, "/api/records/"+invoiceID+"/materials", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.AddCookie(&http.Cookie{Name: auth.SessionCookie, Value: e.session.Value})
	req.AddCookie(&http.Cookie{Name: auth.CSRFCookie, Value: e.csrf.Value})
	if withCSRF {
		req.Header.Set("X-CSRF-Token", e.csrf.Value)
	}
	rec := httptest.NewRecorder()
	e.handler.ServeHTTP(rec, req)
	return rec
}

// createInvoice 建一条记录并返回 id。
func (e *recordEnv) createInvoice(t *testing.T) string {
	t.Helper()
	rec := e.do(t, http.MethodPost, "/api/records", validRecord, true)
	if rec.Code != http.StatusCreated {
		t.Fatalf("建记录失败: %d %s", rec.Code, rec.Body.String())
	}
	var inv recordResp
	if err := json.Unmarshal(rec.Body.Bytes(), &inv); err != nil {
		t.Fatalf("解析创建响应失败: %v", err)
	}
	return inv.ID
}

// TestUploadMaterials_DrivesStatus 确认传齐四类材料后状态自动变「已处理」。
func TestUploadMaterials_DrivesStatus(t *testing.T) {
	e := newRecordEnv(t)
	id := e.createInvoice(t)

	kinds := []string{"invoice", "check", "payment", "usage"}
	for i, k := range kinds {
		rec := e.upload(t, id, k, "f.pdf", "内容-"+k, true)
		if rec.Code != http.StatusCreated {
			t.Fatalf("上传 %s 失败: %d %s", k, rec.Code, rec.Body.String())
		}

		var m materialResp
		if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil {
			t.Fatalf("解析材料响应失败: %v", err)
		}
		if len(m.ID) != 32 {
			t.Fatalf("材料 id = %q，长度 %d，期望 32", m.ID, len(m.ID))
		}

		// 只有传齐最后一类后状态才会变 1
		detail := e.do(t, http.MethodGet, "/api/records/"+id, "", false)
		var inv recordResp
		if err := json.Unmarshal(detail.Body.Bytes(), &inv); err != nil {
			t.Fatalf("解析详情失败: %v", err)
		}
		wantType := 0
		if i == len(kinds)-1 {
			wantType = 1
		}
		if inv.InvType != wantType {
			t.Fatalf("传了 %d 类后 inv_type = %d，期望 %d", i+1, inv.InvType, wantType)
		}
	}
}

// TestUploadMaterials_BadType 确认非法 material_type 回 400。
func TestUploadMaterials_BadType(t *testing.T) {
	e := newRecordEnv(t)
	id := e.createInvoice(t)

	rec := e.upload(t, id, "wrong", "f.pdf", "x", true)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("状态码 = %d，期望 400", rec.Code)
	}
}

// TestUploadMaterials_NeedsCSRF 确认缺 CSRF 头回 403。
func TestUploadMaterials_NeedsCSRF(t *testing.T) {
	e := newRecordEnv(t)
	id := e.createInvoice(t)

	rec := e.upload(t, id, "invoice", "f.pdf", "x", false)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("状态码 = %d，期望 403", rec.Code)
	}
}

// TestUploadMaterials_NotFound 确认记录不存在回 404。
func TestUploadMaterials_NotFound(t *testing.T) {
	e := newRecordEnv(t)

	rec := e.upload(t, "202601019999", "invoice", "f.pdf", "x", true)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("状态码 = %d，期望 404", rec.Code)
	}
}

// TestDownloadMaterial 确认下载回来的字节与上传一致。
func TestDownloadMaterial(t *testing.T) {
	e := newRecordEnv(t)
	id := e.createInvoice(t)

	const content = "这是一份发票扫描件"
	rec := e.upload(t, id, "invoice", "发票.pdf", content, true)
	var m materialResp
	if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil {
		t.Fatalf("解析材料响应失败: %v", err)
	}

	dl := e.do(t, http.MethodGet, "/api/materials/"+m.ID+"/file", "", false)
	if dl.Code != http.StatusOK {
		t.Fatalf("下载状态码 = %d，期望 200", dl.Code)
	}
	if dl.Body.String() != content {
		t.Fatalf("下载内容 = %q，期望 %q", dl.Body.String(), content)
	}
	if ct := dl.Header().Get("Content-Type"); ct == "" {
		t.Fatal("下载响应缺少 Content-Type")
	}
}

// TestDeleteMaterial_RollsStatusBack 确认删掉必需材料后状态回「未处理」。
func TestDeleteMaterial_RollsStatusBack(t *testing.T) {
	e := newRecordEnv(t)
	id := e.createInvoice(t)

	ids := make([]string, 0, 4)
	for _, k := range []string{"invoice", "check", "payment", "usage"} {
		rec := e.upload(t, id, k, "f.pdf", "内容-"+k, true)
		var m materialResp
		if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil {
			t.Fatalf("解析材料响应失败: %v", err)
		}
		ids = append(ids, m.ID)
	}

	del := e.do(t, http.MethodDelete, "/api/materials/"+ids[3], "", true)
	if del.Code != http.StatusNoContent {
		t.Fatalf("删除状态码 = %d，期望 204", del.Code)
	}

	detail := e.do(t, http.MethodGet, "/api/records/"+id, "", false)
	var inv recordResp
	if err := json.Unmarshal(detail.Body.Bytes(), &inv); err != nil {
		t.Fatalf("解析详情失败: %v", err)
	}
	if inv.InvType != int(models.InvUnprocessed) {
		t.Fatalf("删掉使用记录后 inv_type = %d，期望 0", inv.InvType)
	}

	// 删除已删的材料应当 404
	again := e.do(t, http.MethodDelete, "/api/materials/"+ids[3], "", true)
	if again.Code != http.StatusNotFound {
		t.Fatalf("重复删除状态码 = %d，期望 404", again.Code)
	}
}
