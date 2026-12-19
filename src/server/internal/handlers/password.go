package handlers

import (
	"encoding/json"
	"net/http"
	"time"

	"invoice/server/internal/auth"
)

// changePasswordRequest 对应 openapi 的 ChangePasswordRequest。
type changePasswordRequest struct {
	OldPassword string `json:"old_password"`
	NewPassword string `json:"new_password"`
}

// ChangePassword 处理 POST /api/auth/password。
//
// 需要旧密码；成功后清掉当前 Cookie 并让所有旧会话失效
// （会话里存了密码哈希指纹，改密后指纹不一致即拒绝）。
func (d Deps) ChangePassword(w http.ResponseWriter, r *http.Request) {
	user, ok := userFrom(r.Context())
	if !ok {
		writeProblem(w, problem{Type: "/errors/unauthorized", Title: "未登录", Status: http.StatusUnauthorized})
		return
	}

	var in changePasswordRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&in); err != nil {
		writeProblem(w, problem{Type: "/errors/bad-request", Title: "请求体不是合法 JSON", Status: http.StatusBadRequest})
		return
	}
	switch {
	case in.OldPassword == "":
		writeProblem(w, problem{Type: "/errors/bad-request", Title: "旧密码不能为空", Status: http.StatusBadRequest})
		return
	case len(in.NewPassword) < 8 || len(in.NewPassword) > 64:
		writeProblem(w, problem{Type: "/errors/bad-request", Title: "新密码长度需在 8..64 之间", Status: http.StatusBadRequest})
		return
	case in.NewPassword == in.OldPassword:
		writeProblem(w, problem{Type: "/errors/bad-request", Title: "新密码不能与旧密码相同", Status: http.StatusBadRequest})
		return
	}

	okOld, err := auth.VerifyPassword(user.PassHash, in.OldPassword)
	if err != nil || !okOld {
		writeProblem(w, problem{Type: "/errors/unauthorized", Title: "旧密码不正确", Status: http.StatusUnauthorized})
		return
	}

	hash, err := auth.HashPassword(in.NewPassword)
	if err != nil {
		d.log().Error("生成新密码哈希失败", "err", err)
		writeProblem(w, problem{Type: "/errors/internal", Title: "修改密码失败", Status: http.StatusInternalServerError})
		return
	}
	if err := d.Users.UpdatePassword(r.Context(), user.ID, hash, nowStamp()); err != nil {
		d.log().Error("更新密码失败", "err", err)
		writeProblem(w, problem{Type: "/errors/internal", Title: "修改密码失败", Status: http.StatusInternalServerError})
		return
	}

	d.writeLog(r.Context(), 1, user.ID, user.ID)
	clearAuthCookies(w)
	w.WriteHeader(http.StatusNoContent)
}

// loginSession 组装登录后的会话，带上密码指纹。
func loginSession(userID, passHash string, now time.Time) auth.Session {
	return auth.Session{
		UserID: userID,
		Issued: now.Unix(),
		PwdFP:  auth.Fingerprint(passHash),
	}
}
