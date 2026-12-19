package handlers

import (
	"encoding/json"
	"net/http"
	"testing"
)

// TestChangePassword 确认改密成功、旧会话失效、新密码可登录、旧密码不行。
func TestChangePassword(t *testing.T) {
	e := newRecordEnv(t)
	const oldPwd = "Passw0rd!2026"
	const newPwd = "NewPassw0rd!2027"

	body, _ := json.Marshal(changePasswordRequest{OldPassword: oldPwd, NewPassword: newPwd})
	rec := e.do(t, http.MethodPost, "/api/auth/password", string(body), true)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("改密状态码 = %d，期望 204，响应: %s", rec.Code, rec.Body.String())
	}

	// 旧会话应当失效（指纹变了）
	me := e.do(t, http.MethodGet, "/api/auth/me", "", false)
	if me.Code != http.StatusUnauthorized {
		t.Fatalf("改密后旧会话状态码 = %d，期望 401", me.Code)
	}

	// 新密码能登录
	if code := e.loginCode(t, oldPwd); code != http.StatusUnauthorized {
		t.Fatalf("旧密码登录状态码 = %d，期望 401", code)
	}
	if code := e.loginCode(t, newPwd); code != http.StatusOK {
		t.Fatalf("新密码登录状态码 = %d，期望 200", code)
	}
}

// TestChangePassword_Validation 确认各类非法入参。
func TestChangePassword_Validation(t *testing.T) {
	e := newRecordEnv(t)

	cases := []struct {
		name string
		body string
		want int
	}{
		{"旧密码错", `{"old_password":"wrong","new_password":"NewPassw0rd!2027"}`, http.StatusUnauthorized},
		{"新密码太短", `{"old_password":"Passw0rd!2026","new_password":"short"}`, http.StatusBadRequest},
		{"新旧相同", `{"old_password":"Passw0rd!2026","new_password":"Passw0rd!2026"}`, http.StatusBadRequest},
		{"缺旧密码", `{"new_password":"NewPassw0rd!2027"}`, http.StatusBadRequest},
		{"坏 JSON", `not-json`, http.StatusBadRequest},
	}
	for _, c := range cases {
		rec := e.do(t, http.MethodPost, "/api/auth/password", c.body, true)
		if rec.Code != c.want {
			t.Fatalf("%s：状态码 = %d，期望 %d", c.name, rec.Code, c.want)
		}
	}
}

// TestChangePassword_NeedsCSRF 确认缺 CSRF 头回 403。
func TestChangePassword_NeedsCSRF(t *testing.T) {
	e := newRecordEnv(t)
	body := `{"old_password":"Passw0rd!2026","new_password":"NewPassw0rd!2027"}`

	rec := e.do(t, http.MethodPost, "/api/auth/password", body, false)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("状态码 = %d，期望 403", rec.Code)
	}
}

// loginCode 试一次登录，返回状态码。
func (e *recordEnv) loginCode(t *testing.T, password string) int {
	t.Helper()
	body, _ := json.Marshal(loginRequest{ID: e.userID, Password: password})
	rec := e.rawPOST(t, "/api/auth/login", string(body))
	return rec.Code
}
