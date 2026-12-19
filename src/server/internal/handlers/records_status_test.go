package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"invoice/server/internal/auth"
	"invoice/server/internal/models"
)

// addUser 直接往库里插一个用户并登录，返回它的会话与 CSRF Cookie。
func (e *recordEnv) addUser(t *testing.T, id, password string, acCheck, acCmt bool) (*http.Cookie, *http.Cookie) {
	t.Helper()
	hash, err := auth.HashPassword(password)
	if err != nil {
		t.Fatalf("HashPassword 失败: %v", err)
	}
	at := time.Now().Format("20060102150405")
	_, err = e.deps.DB.SQL().ExecContext(context.Background(), `
		INSERT INTO main.users(id, pass_hash, name, status,
			ac_cmt, ac_check, ac_export, ac_set, ac_list, created_at, updated_at, last_login_at)
		VALUES(?, ?, '受限用户', 1, ?, ?, 0, 0, 1, ?, ?, NULL)`,
		id, hash, boolInt(acCmt), boolInt(acCheck), at, at)
	if err != nil {
		t.Fatalf("插入用户失败: %v", err)
	}

	body, _ := json.Marshal(loginRequest{ID: id, Password: password})
	rec := httptest.NewRecorder()
	e.handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/auth/login", bytes.NewReader(body)))
	if rec.Code != http.StatusOK {
		t.Fatalf("受限用户登录失败: %d %s", rec.Code, rec.Body.String())
	}
	return findCookie(rec.Result().Cookies(), auth.SessionCookie),
		findCookie(rec.Result().Cookies(), auth.CSRFCookie)
}

// doAs 用另一套 Cookie 发请求。
func (e *recordEnv) doAs(t *testing.T, method, path, body string, session, csrf *http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
	req.AddCookie(&http.Cookie{Name: auth.SessionCookie, Value: session.Value})
	req.AddCookie(&http.Cookie{Name: auth.CSRFCookie, Value: csrf.Value})
	req.Header.Set("X-CSRF-Token", csrf.Value)
	rec := httptest.NewRecorder()
	e.handler.ServeHTTP(rec, req)
	return rec
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// uploadAll 传齐四类材料。
func (e *recordEnv) uploadAll(t *testing.T, id string) {
	t.Helper()
	for _, k := range []string{"invoice", "check", "payment", "usage"} {
		if rec := e.upload(t, id, k, "f.pdf", "内容-"+k, true); rec.Code != http.StatusCreated {
			t.Fatalf("上传 %s 失败: %d", k, rec.Code)
		}
	}
}

// invType 读当前状态。
func (e *recordEnv) invType(t *testing.T, id string) int {
	t.Helper()
	rec := e.do(t, http.MethodGet, "/api/records/"+id, "", false)
	var inv recordResp
	if err := json.Unmarshal(rec.Body.Bytes(), &inv); err != nil {
		t.Fatalf("解析详情失败: %v", err)
	}
	return inv.InvType
}

// TestConfirm 确认 已处理 → 已报销，重复确认 409。
func TestConfirm(t *testing.T) {
	e := newRecordEnv(t)
	id := e.createInvoice(t)
	e.uploadAll(t, id)

	if got := e.invType(t, id); got != int(models.InvProcessed) {
		t.Fatalf("传齐材料后 inv_type = %d，期望 1", got)
	}

	rec := e.do(t, http.MethodPost, "/api/records/"+id+"/confirm", "", true)
	if rec.Code != http.StatusOK {
		t.Fatalf("确认状态码 = %d，期望 200，响应: %s", rec.Code, rec.Body.String())
	}
	var inv recordResp
	if err := json.Unmarshal(rec.Body.Bytes(), &inv); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}
	if inv.InvType != int(models.InvReimbursed) {
		t.Fatalf("确认后 inv_type = %d，期望 2", inv.InvType)
	}
	if inv.FinishDate == "" {
		t.Fatal("确认后应当有 finish_date")
	}

	again := e.do(t, http.MethodPost, "/api/records/"+id+"/confirm", "", true)
	if again.Code != http.StatusConflict {
		t.Fatalf("重复确认状态码 = %d，期望 409", again.Code)
	}
}

// TestConfirm_RequiresAcCheck 确认没有 ac_check 的人确认不了。
func TestConfirm_RequiresAcCheck(t *testing.T) {
	e := newRecordEnv(t)
	id := e.createInvoice(t)
	e.uploadAll(t, id)

	session, csrf := e.addUser(t, "1000000002", "Passw0rd!2026", false, true)
	rec := e.doAs(t, http.MethodPost, "/api/records/"+id+"/confirm", "", session, csrf)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("无 ac_check 确认状态码 = %d，期望 403", rec.Code)
	}
}

// TestWithdrawAndSubmit 确认 未处理 → 待修订 → （材料不齐）未处理。
func TestWithdrawAndSubmit(t *testing.T) {
	e := newRecordEnv(t)
	id := e.createInvoice(t)

	w := e.do(t, http.MethodPost, "/api/records/"+id+"/withdraw", "", true)
	if w.Code != http.StatusOK {
		t.Fatalf("撤回状态码 = %d，期望 200", w.Code)
	}
	if got := e.invType(t, id); got != int(models.InvPendingRevision) {
		t.Fatalf("撤回后 inv_type = %d，期望 3", got)
	}

	w2 := e.do(t, http.MethodPost, "/api/records/"+id+"/withdraw", "", true)
	if w2.Code != http.StatusConflict {
		t.Fatalf("重复撤回状态码 = %d，期望 409", w2.Code)
	}

	s := e.do(t, http.MethodPost, "/api/records/"+id+"/submit", "", true)
	if s.Code != http.StatusOK {
		t.Fatalf("提交状态码 = %d，期望 200，响应: %s", s.Code, s.Body.String())
	}
	if got := e.invType(t, id); got != int(models.InvUnprocessed) {
		t.Fatalf("提交后 inv_type = %d，期望 0（没传材料）", got)
	}

	s2 := e.do(t, http.MethodPost, "/api/records/"+id+"/submit", "", true)
	if s2.Code != http.StatusConflict {
		t.Fatalf("非待修订提交状态码 = %d，期望 409", s2.Code)
	}
}

// TestUpdateRecord 确认部分字段更新，且已报销只读。
func TestUpdateRecord(t *testing.T) {
	e := newRecordEnv(t)
	id := e.createInvoice(t)

	rec := e.do(t, http.MethodPatch, "/api/records/"+id, `{"amount":999,"tip":"改过"}`, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("编辑状态码 = %d，期望 200，响应: %s", rec.Code, rec.Body.String())
	}
	var inv recordResp
	if err := json.Unmarshal(rec.Body.Bytes(), &inv); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}
	if inv.Amount != 999 || inv.Tip != "改过" {
		t.Fatalf("更新没生效: %+v", inv)
	}

	if bad := e.do(t, http.MethodPatch, "/api/records/"+id, `{"amount":0}`, true); bad.Code != http.StatusBadRequest {
		t.Fatalf("非法金额状态码 = %d，期望 400", bad.Code)
	}

	e.uploadAll(t, id)
	if c := e.do(t, http.MethodPost, "/api/records/"+id+"/confirm", "", true); c.Code != http.StatusOK {
		t.Fatalf("确认失败: %d %s", c.Code, c.Body.String())
	}
	ro := e.do(t, http.MethodPatch, "/api/records/"+id, `{"amount":1}`, true)
	if ro.Code != http.StatusForbidden {
		t.Fatalf("已报销编辑状态码 = %d，期望 403", ro.Code)
	}
	del := e.do(t, http.MethodDelete, "/api/records/"+id, "", true)
	if del.Code != http.StatusForbidden {
		t.Fatalf("已报销删除状态码 = %d，期望 403", del.Code)
	}
}

// TestDeleteRecord 确认删除 204、重复删 404。
func TestDeleteRecord(t *testing.T) {
	e := newRecordEnv(t)
	id := e.createInvoice(t)

	rec := e.do(t, http.MethodDelete, "/api/records/"+id, "", true)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("删除状态码 = %d，期望 204", rec.Code)
	}
	if again := e.do(t, http.MethodDelete, "/api/records/"+id, "", true); again.Code != http.StatusNotFound {
		t.Fatalf("重复删除状态码 = %d，期望 404", again.Code)
	}
}
