package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"invoice/server/internal/auth"
	"invoice/server/internal/db"
	"invoice/server/internal/repositories"
	"invoice/server/internal/services"
	"invoice/server/internal/storage"
)

// recordEnv 是一套「真库 + 真仓储 + 已登录」的环境。
type recordEnv struct {
	deps    Deps
	handler http.Handler
	session *http.Cookie
	csrf    *http.Cookie
	userID  string
}

// newRecordEnv 建三库、seed 一个管理员并登录。
func newRecordEnv(t *testing.T) *recordEnv {
	t.Helper()
	ctx := context.Background()

	d, err := db.Open(ctx, db.Config{Dir: t.TempDir(), MigrationsDir: "../../migrations"})
	if err != nil {
		t.Fatalf("打开三库失败: %v", err)
	}
	t.Cleanup(func() { _ = d.Close() })

	const (
		userID   = "1000000001"
		password = "Passw0rd!2026"
	)
	hash, err := auth.HashPassword(password)
	if err != nil {
		t.Fatalf("HashPassword 失败: %v", err)
	}
	if _, err := d.SeedAdmin(ctx, userID, "管理员", hash); err != nil {
		t.Fatalf("SeedAdmin 失败: %v", err)
	}

	key, err := auth.RandomKey(32)
	if err != nil {
		t.Fatalf("RandomKey 失败: %v", err)
	}
	signer, err := auth.NewSigner(key)
	if err != nil {
		t.Fatalf("NewSigner 失败: %v", err)
	}

	files, err := storage.New(t.TempDir())
	if err != nil {
		t.Fatalf("storage.New 失败: %v", err)
	}
	exportFiles, err := storage.New(t.TempDir())
	if err != nil {
		t.Fatalf("storage.New(exports) 失败: %v", err)
	}
	materials := repositories.NewMaterialStore(d.SQL())

	wg := &sync.WaitGroup{}
	t.Cleanup(wg.Wait)

	deps := Deps{
		WG:          wg,
		DB:          d,
		Users:       repositories.NewUserStore(d.SQL()),
		Invoices:    repositories.NewInvoiceStore(d.SQL()),
		Logs:        repositories.NewCmtLogStore(d.SQL()),
		Materials:   materials,
		Exports:     repositories.NewExportStore(d.SQL()),
		ExportFiles: exportFiles,
		Status:      services.NewStatusService(materials, files),
		Files:       files,
		Signer:      signer,
		Limiter:     NewLoginLimiter(5, 5),
	}
	h := NewRouter(deps)

	body, _ := json.Marshal(loginRequest{ID: userID, Password: password})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/auth/login", bytes.NewReader(body)))
	if rec.Code != http.StatusOK {
		t.Fatalf("登录失败: %d %s", rec.Code, rec.Body.String())
	}

	session := findCookie(rec.Result().Cookies(), auth.SessionCookie)
	csrf := findCookie(rec.Result().Cookies(), auth.CSRFCookie)
	if session == nil || csrf == nil {
		t.Fatal("登录没下发完整 Cookie")
	}

	return &recordEnv{deps: deps, handler: h, session: session, csrf: csrf, userID: userID}
}

// do 发一个带会话的请求；withCSRF 控制是否带 CSRF 头。
func (e *recordEnv) do(t *testing.T, method, path, body string, withCSRF bool) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.AddCookie(&http.Cookie{Name: auth.SessionCookie, Value: e.session.Value})
	req.AddCookie(&http.Cookie{Name: auth.CSRFCookie, Value: e.csrf.Value})
	if withCSRF {
		req.Header.Set("X-CSRF-Token", e.csrf.Value)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	e.handler.ServeHTTP(rec, req)
	return rec
}

const validRecord = `{"date":"20261210","seller":"某某文具店","amount":12345,"amo_type":1,"tip":"打印纸"}`

// rawPOST 发一个不带 Cookie 的 JSON POST（登录、改密这类入口用）。
func (e *recordEnv) rawPOST(t *testing.T, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	e.handler.ServeHTTP(rec, req)
	return rec
}

// TestCreateRecord 确认 201、返回 12 位 ID、状态为未处理。
func TestCreateRecord(t *testing.T) {
	e := newRecordEnv(t)

	rec := e.do(t, http.MethodPost, "/api/records", validRecord, true)
	if rec.Code != http.StatusCreated {
		t.Fatalf("状态码 = %d，期望 201，响应: %s", rec.Code, rec.Body.String())
	}

	var got recordResp
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("响应不是合法 JSON: %v", err)
	}
	if len(got.ID) != 12 {
		t.Fatalf("id = %q，长度 %d，期望 12", got.ID, len(got.ID))
	}
	if got.InvType != 0 {
		t.Fatalf("inv_type = %d，期望 0", got.InvType)
	}
	if !strings.Contains(got.SetDate, "T") {
		t.Fatalf("set_date 不是 RFC3339: %q", got.SetDate)
	}
}

// TestCreateRecord_NeedsCSRF 确认缺 CSRF 头回 403 且没建出记录。
func TestCreateRecord_NeedsCSRF(t *testing.T) {
	e := newRecordEnv(t)

	rec := e.do(t, http.MethodPost, "/api/records", validRecord, false)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("状态码 = %d，期望 403", rec.Code)
	}

	list := e.do(t, http.MethodGet, "/api/records", "", false)
	var page struct {
		Total int64 `json:"total"`
	}
	_ = json.Unmarshal(list.Body.Bytes(), &page)
	if page.Total != 0 {
		t.Fatalf("CSRF 失败却建出了记录，total=%d", page.Total)
	}
}

// TestCreateRecord_Validation 确认非法入参回 400。
func TestCreateRecord_Validation(t *testing.T) {
	e := newRecordEnv(t)

	cases := []string{
		`{"date":"2026","seller":"s","amount":1,"amo_type":0}`,
		`{"date":"20261210","seller":"","amount":1,"amo_type":0}`,
		`{"date":"20261210","seller":"s","amount":0,"amo_type":0}`,
		`{"date":"20261210","seller":"s","amount":1,"amo_type":2}`,
		`not-json`,
	}
	for _, body := range cases {
		rec := e.do(t, http.MethodPost, "/api/records", body, true)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("请求体 %q 状态码 = %d，期望 400", body, rec.Code)
		}
	}
}

// TestListAndDetail 确认列表、详情、计数三者一致。
func TestListAndDetail(t *testing.T) {
	e := newRecordEnv(t)

	created := e.do(t, http.MethodPost, "/api/records", validRecord, true)
	var inv recordResp
	if err := json.Unmarshal(created.Body.Bytes(), &inv); err != nil {
		t.Fatalf("解析创建响应失败: %v", err)
	}

	list := e.do(t, http.MethodGet, "/api/records", "", false)
	if list.Code != http.StatusOK {
		t.Fatalf("列表状态码 = %d，期望 200", list.Code)
	}
	var page struct {
		Items []recordResp `json:"items"`
		Total int64        `json:"total"`
	}
	if err := json.Unmarshal(list.Body.Bytes(), &page); err != nil {
		t.Fatalf("解析列表失败: %v", err)
	}
	if page.Total != 1 || len(page.Items) != 1 || page.Items[0].ID != inv.ID {
		t.Fatalf("列表内容不对: %+v", page)
	}

	detail := e.do(t, http.MethodGet, "/api/records/"+inv.ID, "", false)
	if detail.Code != http.StatusOK {
		t.Fatalf("详情状态码 = %d，期望 200", detail.Code)
	}

	counts := e.do(t, http.MethodGet, "/api/records/counts", "", false)
	if counts.Code != http.StatusOK {
		t.Fatalf("计数状态码 = %d，期望 200", counts.Code)
	}
	var c struct {
		Counts map[string]int64 `json:"counts"`
		Total  int64            `json:"total"`
	}
	if err := json.Unmarshal(counts.Body.Bytes(), &c); err != nil {
		t.Fatalf("解析计数失败: %v", err)
	}
	if c.Counts["unprocessed"] != 1 || c.Total != 1 {
		t.Fatalf("计数不对: %+v", c)
	}
}

// TestDetail_NotFound 确认不存在回 404。
func TestDetail_NotFound(t *testing.T) {
	e := newRecordEnv(t)

	rec := e.do(t, http.MethodGet, "/api/records/202601019999", "", false)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("状态码 = %d，期望 404", rec.Code)
	}
}

// TestList_RequiresAuth 确认不带会话一律 401。
func TestList_RequiresAuth(t *testing.T) {
	e := newRecordEnv(t)

	for _, path := range []string{"/api/records", "/api/records/counts"} {
		rec := httptest.NewRecorder()
		e.handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("%s 状态码 = %d，期望 401", path, rec.Code)
		}
	}
}

// TestList_SortParam 确认非法 sort 回 400、合法 sort 生效。
func TestList_SortParam(t *testing.T) {
	e := newRecordEnv(t)

	if rec := e.do(t, http.MethodGet, "/api/records?sort=bad", "", false); rec.Code != http.StatusBadRequest {
		t.Fatalf("非法 sort 状态码 = %d，期望 400", rec.Code)
	}
	if rec := e.do(t, http.MethodGet, "/api/records?sort=-amount&page_size=1", "", false); rec.Code != http.StatusOK {
		t.Fatalf("合法 sort 状态码 = %d，期望 200", rec.Code)
	}
}
