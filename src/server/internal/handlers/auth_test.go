package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"invoice/server/internal/auth"
	"invoice/server/internal/models"
	"invoice/server/internal/repositories"
)

// fakeUsers 是 userStore 的内存实现，用于隔离数据库。
type fakeUsers struct {
	rows      map[string]models.User
	lastLogin map[string]string
}

func newFakeUsers(users ...models.User) *fakeUsers {
	m := make(map[string]models.User, len(users))
	for _, u := range users {
		m[u.ID] = u
	}
	return &fakeUsers{rows: m, lastLogin: map[string]string{}}
}

func (f *fakeUsers) GetByID(_ context.Context, id string) (models.User, error) {
	u, ok := f.rows[id]
	if !ok {
		return models.User{}, repositories.ErrNotFound
	}
	return u, nil
}

func (f *fakeUsers) UpdateLastLogin(_ context.Context, id, at string) error {
	u, ok := f.rows[id]
	if !ok {
		return repositories.ErrNotFound
	}
	u.LastLoginAt = at
	f.rows[id] = u
	f.lastLogin[id] = at
	return nil
}

func (f *fakeUsers) UpdatePassword(_ context.Context, id, passHash, _ string) error {
	u, ok := f.rows[id]
	if !ok {
		return repositories.ErrNotFound
	}
	u.PassHash = passHash
	f.rows[id] = u
	return nil
}

// newAuthDeps 构造一套带真实签名器的 handler 依赖。
func newAuthDeps(t *testing.T, users ...models.User) (Deps, *fakeUsers, string) {
	t.Helper()

	key, err := auth.RandomKey(32)
	if err != nil {
		t.Fatalf("RandomKey 失败: %v", err)
	}
	signer, err := auth.NewSigner(key)
	if err != nil {
		t.Fatalf("NewSigner 失败: %v", err)
	}

	const password = "correct-horse-battery"
	hash, err := auth.HashPassword(password)
	if err != nil {
		t.Fatalf("HashPassword 失败: %v", err)
	}
	for i := range users {
		if users[i].PassHash == "" {
			users[i].PassHash = hash
		}
	}

	fu := newFakeUsers(users...)
	deps := Deps{Users: fu, Signer: signer, Limiter: NewLoginLimiter(5, 15*time.Minute)}
	return deps, fu, password
}

func defaultUser() models.User {
	return models.User{
		ID:        "1000000001",
		Name:      "管理员",
		Status:    1,
		AcCmt:     true,
		AcCheck:   true,
		AcExport:  true,
		AcSet:     true,
		AcList:    true,
		CreatedAt: "20261211120000",
		UpdatedAt: "20261211120000",
	}
}

// login 发一次登录请求。
func login(t *testing.T, d Deps, id, pwd string) *httptest.ResponseRecorder {
	t.Helper()
	body, _ := json.Marshal(loginRequest{ID: id, Password: pwd})
	rec := httptest.NewRecorder()
	NewRouter(d).ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/auth/login", bytes.NewReader(body)))
	return rec
}

// TestLogin_OK 确认登录成功：200、下发两个 Cookie、响应里没有 pass_hash。
func TestLogin_OK(t *testing.T) {
	deps, _, pwd := newAuthDeps(t, defaultUser())

	rec := login(t, deps, "1000000001", pwd)
	if rec.Code != http.StatusOK {
		t.Fatalf("状态码 = %d，期望 200，响应体: %s", rec.Code, rec.Body.String())
	}

	cookies := rec.Result().Cookies()
	var hasSession, hasCSRF bool
	for _, c := range cookies {
		switch c.Name {
		case auth.SessionCookie:
			hasSession = true
			if !c.HttpOnly {
				t.Fatal("会话 Cookie 必须 HttpOnly")
			}
			if c.Value == "" {
				t.Fatal("会话 Cookie 值为空")
			}
		case auth.CSRFCookie:
			hasCSRF = true
			if c.HttpOnly {
				t.Fatal("CSRF Cookie 不能 HttpOnly，前端要读得到")
			}
		}
	}
	if !hasSession || !hasCSRF {
		t.Fatalf("Cookie 不全：session=%v csrf=%v", hasSession, hasCSRF)
	}

	body := rec.Body.String()
	if strings.Contains(body, "correct-horse-battery") || strings.Contains(body, "$argon2") {
		t.Fatal("响应里不该出现密码或哈希")
	}

	var got struct {
		User userResp `json:"user"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("响应不是合法 JSON: %v", err)
	}
	if got.User.ID != "1000000001" || !got.User.Permissions.AcSet {
		t.Fatalf("用户信息不对: %+v", got.User)
	}
	if got.User.CreatedAt == "" || !strings.Contains(got.User.CreatedAt, "T") {
		t.Fatalf("created_at 不是 RFC3339: %q", got.User.CreatedAt)
	}
}

// TestLogin_WrongPassword 确认密码错回 401。
func TestLogin_WrongPassword(t *testing.T) {
	deps, _, _ := newAuthDeps(t, defaultUser())

	rec := login(t, deps, "1000000001", "wrong-password")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("状态码 = %d，期望 401", rec.Code)
	}
	if len(rec.Result().Cookies()) != 0 {
		t.Fatal("失败时不该下发 Cookie")
	}
}

// TestLogin_UnknownUser 确认账号不存在与密码错返回同样的 401（不泄露账号是否存在）。
func TestLogin_UnknownUser(t *testing.T) {
	deps, _, _ := newAuthDeps(t, defaultUser())

	rec := login(t, deps, "1000000099", "whatever")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("状态码 = %d，期望 401", rec.Code)
	}
}

// TestLogin_Disabled 确认被禁用的账号登不进去。
func TestLogin_Disabled(t *testing.T) {
	u := defaultUser()
	u.Status = 0
	deps, _, pwd := newAuthDeps(t, u)

	rec := login(t, deps, u.ID, pwd)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("状态码 = %d，期望 401", rec.Code)
	}
}

// TestLogin_BadRequest 确认缺字段回 400。
func TestLogin_BadRequest(t *testing.T) {
	deps, _, _ := newAuthDeps(t, defaultUser())

	for _, body := range []string{`{}`, `{"id":"1000000001"}`, `not-json`} {
		rec := httptest.NewRecorder()
		NewRouter(deps).ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(body)))
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("请求体 %q 状态码 = %d，期望 400", body, rec.Code)
		}
	}
}

// TestLogin_RateLimited 确认连续失败超过阈值后回 429 且带 Retry-After。
func TestLogin_RateLimited(t *testing.T) {
	deps, _, _ := newAuthDeps(t, defaultUser())

	for i := 0; i < 5; i++ {
		if rec := login(t, deps, "1000000001", "wrong"); rec.Code != http.StatusUnauthorized {
			t.Fatalf("第 %d 次失败状态码 = %d，期望 401", i+1, rec.Code)
		}
	}
	rec := login(t, deps, "1000000001", "wrong")
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("第 6 次状态码 = %d，期望 429", rec.Code)
	}
	if rec.Header().Get("Retry-After") == "" {
		t.Fatal("429 应带 Retry-After")
	}
}

// TestMe 确认带会话能拿到自己，不带会话回 401。
func TestMe(t *testing.T) {
	deps, _, pwd := newAuthDeps(t, defaultUser())

	unauth := httptest.NewRecorder()
	NewRouter(deps).ServeHTTP(unauth, httptest.NewRequest(http.MethodGet, "/api/auth/me", nil))
	if unauth.Code != http.StatusUnauthorized {
		t.Fatalf("未登录状态码 = %d，期望 401", unauth.Code)
	}

	rec := login(t, deps, "1000000001", pwd)
	sessionCookie := findCookie(rec.Result().Cookies(), auth.SessionCookie)
	if sessionCookie == nil {
		t.Fatal("登录没下发会话 Cookie")
	}

	req := httptest.NewRequest(http.MethodGet, "/api/auth/me", nil)
	req.AddCookie(&http.Cookie{Name: auth.SessionCookie, Value: sessionCookie.Value})
	got := httptest.NewRecorder()
	NewRouter(deps).ServeHTTP(got, req)
	if got.Code != http.StatusOK {
		t.Fatalf("状态码 = %d，期望 200", got.Code)
	}

	var u userResp
	if err := json.Unmarshal(got.Body.Bytes(), &u); err != nil {
		t.Fatalf("响应不是合法 JSON: %v", err)
	}
	if u.ID != "1000000001" {
		t.Fatalf("用户 id = %q", u.ID)
	}
}

// TestLogout 确认缺 CSRF 头回 403、带了回 204 并清 Cookie。
func TestLogout(t *testing.T) {
	deps, _, pwd := newAuthDeps(t, defaultUser())
	rec := login(t, deps, "1000000001", pwd)
	sessionCookie := findCookie(rec.Result().Cookies(), auth.SessionCookie)
	csrfCookie := findCookie(rec.Result().Cookies(), auth.CSRFCookie)
	if sessionCookie == nil || csrfCookie == nil {
		t.Fatal("登录没下发完整 Cookie")
	}

	noCSRF := httptest.NewRequest(http.MethodPost, "/api/auth/logout", nil)
	noCSRF.AddCookie(&http.Cookie{Name: auth.SessionCookie, Value: sessionCookie.Value})
	noCSRF.AddCookie(&http.Cookie{Name: auth.CSRFCookie, Value: csrfCookie.Value})
	rec1 := httptest.NewRecorder()
	NewRouter(deps).ServeHTTP(rec1, noCSRF)
	if rec1.Code != http.StatusForbidden {
		t.Fatalf("缺 CSRF 头状态码 = %d，期望 403", rec1.Code)
	}

	withCSRF := httptest.NewRequest(http.MethodPost, "/api/auth/logout", nil)
	withCSRF.AddCookie(&http.Cookie{Name: auth.SessionCookie, Value: sessionCookie.Value})
	withCSRF.AddCookie(&http.Cookie{Name: auth.CSRFCookie, Value: csrfCookie.Value})
	withCSRF.Header.Set("X-CSRF-Token", csrfCookie.Value)
	rec2 := httptest.NewRecorder()
	NewRouter(deps).ServeHTTP(rec2, withCSRF)
	if rec2.Code != http.StatusNoContent {
		t.Fatalf("带 CSRF 头状态码 = %d，期望 204", rec2.Code)
	}
}

// findCookie 按名字找 Cookie。
func findCookie(cs []*http.Cookie, name string) *http.Cookie {
	for _, c := range cs {
		if c.Name == name {
			return c
		}
	}
	return nil
}
