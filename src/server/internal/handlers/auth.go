package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"sync"
	"time"

	"invoice/server/internal/auth"
	"invoice/server/internal/db"
	"invoice/server/internal/models"
	"invoice/server/internal/repositories"
)

// userStore 是 handler 用到的用户能力。
//
// 只声明用得到的三个方法，比直接依赖 repositories.UserRepo 更窄，
// 测试里替换成假实现也更容易。
type userStore interface {
	GetByID(ctx context.Context, id string) (models.User, error)
	UpdateLastLogin(ctx context.Context, id, at string) error
	UpdatePassword(ctx context.Context, id, passHash, at string) error
}

// ctxKey 是本包私有的 context key 类型，避免与其他包冲突。
type ctxKey int

const userCtxKey ctxKey = iota

// userFrom 取出中间件放进 context 的当前用户。
func userFrom(ctx context.Context) (models.User, bool) {
	u, ok := ctx.Value(userCtxKey).(models.User)
	return u, ok
}

// withUser 把用户放进 context。
func withUser(ctx context.Context, u models.User) context.Context {
	return context.WithValue(ctx, userCtxKey, u)
}

// loginRequest 对应 openapi 的 LoginRequest。
type loginRequest struct {
	ID       string `json:"id"`
	Password string `json:"password"`
}

// Login 处理 POST /api/auth/login。
//
// 账号不存在、被禁用、密码错都回同一个 401，不区分原因——否则等于告诉
// 攻击者哪些账号存在。失败次数超过阈值回 429，并带 Retry-After。
func (d Deps) Login(w http.ResponseWriter, r *http.Request) {
	var in loginRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&in); err != nil {
		writeProblem(w, problem{Type: "/errors/bad-request", Title: "请求体不是合法 JSON", Status: http.StatusBadRequest})
		return
	}
	if in.ID == "" || in.Password == "" {
		writeProblem(w, problem{Type: "/errors/bad-request", Title: "账号或密码为空", Status: http.StatusBadRequest})
		return
	}

	now := time.Now()
	if !d.Limiter.Allow(in.ID, now) {
		w.Header().Set("Retry-After", strconv.Itoa(int(d.Limiter.Window().Seconds())))
		writeProblem(w, problem{
			Type:   "/errors/too-many-attempts",
			Title:  "登录失败次数过多，请稍后再试",
			Status: http.StatusTooManyRequests,
		})
		return
	}

	u, err := d.Users.GetByID(r.Context(), in.ID)
	if err != nil || u.Status != 1 {
		d.Limiter.Fail(in.ID, now)
		d.log().Info("登录失败", "id", in.ID, "reason", "账号不存在或已禁用")
		writeProblem(w, problem{Type: "/errors/unauthorized", Title: "账号或密码错误", Status: http.StatusUnauthorized})
		return
	}

	ok, verr := auth.VerifyPassword(u.PassHash, in.Password)
	if verr != nil || !ok {
		d.Limiter.Fail(in.ID, now)
		d.log().Info("登录失败", "id", in.ID, "reason", "密码不匹配")
		writeProblem(w, problem{Type: "/errors/unauthorized", Title: "账号或密码错误", Status: http.StatusUnauthorized})
		return
	}

	d.Limiter.Reset(in.ID)

	at := now.Format(db.TimeLayout)
	if err := d.Users.UpdateLastLogin(r.Context(), u.ID, at); err != nil {
		// 记不上最近登录不该阻止登录本身。
		d.log().Warn("更新最近登录时间失败", "id", u.ID, "err", err)
	}
	u.LastLoginAt = at

	token, err := d.Signer.Sign(loginSession(u.ID, u.PassHash, now))
	if err != nil {
		d.log().Error("签发会话失败", "id", u.ID, "err", err)
		writeProblem(w, problem{Type: "/errors/internal", Title: "签发会话失败", Status: http.StatusInternalServerError})
		return
	}
	csrf, err := auth.NewCSRFToken()
	if err != nil {
		d.log().Error("生成 CSRF token 失败", "err", err)
		writeProblem(w, problem{Type: "/errors/internal", Title: "生成 CSRF token 失败", Status: http.StatusInternalServerError})
		return
	}

	setAuthCookies(w, token, csrf)
	d.log().Info("登录成功", "id", u.ID)
	writeJSON(w, http.StatusOK, map[string]any{"user": toUserResp(u)})
}

// Logout 处理 POST /api/auth/logout：清掉两个 Cookie。
func (d Deps) Logout(w http.ResponseWriter, r *http.Request) {
	clearAuthCookies(w)
	w.WriteHeader(http.StatusNoContent)
}

// Me 处理 GET /api/auth/me：返回当前用户与权限。
func (d Deps) Me(w http.ResponseWriter, r *http.Request) {
	u, ok := userFrom(r.Context())
	if !ok {
		writeProblem(w, problem{Type: "/errors/unauthorized", Title: "未登录", Status: http.StatusUnauthorized})
		return
	}
	writeJSON(w, http.StatusOK, toUserResp(u))
}

// WithSession 校验会话 Cookie 并把用户放进 context。
//
// 每个请求都回库查一次：账号被禁用或删除后，旧 Cookie 立刻失效。
func (d Deps) WithSession(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(auth.SessionCookie)
		if err != nil {
			writeProblem(w, problem{Type: "/errors/unauthorized", Title: "未登录", Status: http.StatusUnauthorized})
			return
		}
		sess, err := d.Signer.Parse(c.Value, time.Now())
		if err != nil {
			writeProblem(w, problem{Type: "/errors/unauthorized", Title: "会话已失效", Status: http.StatusUnauthorized})
			return
		}
		u, err := d.Users.GetByID(r.Context(), sess.UserID)
		if err != nil || u.Status != 1 {
			writeProblem(w, problem{Type: "/errors/unauthorized", Title: "账号不可用", Status: http.StatusUnauthorized})
			return
		}
		// 改密后旧会话立即失效：指纹对不上就拒绝（老 token 没指纹时放行一次）。
		if sess.PwdFP != "" && sess.PwdFP != auth.Fingerprint(u.PassHash) {
			writeProblem(w, problem{Type: "/errors/unauthorized", Title: "密码已变更，请重新登录", Status: http.StatusUnauthorized})
			return
		}
		next(w, r.WithContext(withUser(r.Context(), u)))
	}
}

// WithCSRF 校验双提交 CSRF：Cookie 里的值必须与 X-CSRF-Token 头一致。
//
// GET/HEAD/OPTIONS 不校验（它们不该改状态）；登录与健康检查不套本中间件。
func (d Deps) WithCSRF(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			next(w, r)
			return
		}
		c, err := r.Cookie(auth.CSRFCookie)
		if err != nil {
			writeProblem(w, problem{Type: "/errors/forbidden", Title: "缺少 CSRF Cookie", Status: http.StatusForbidden})
			return
		}
		if !auth.CSRFEqual(c.Value, r.Header.Get("X-CSRF-Token")) {
			writeProblem(w, problem{Type: "/errors/forbidden", Title: "CSRF 校验失败", Status: http.StatusForbidden})
			return
		}
		next(w, r)
	}
}

// setAuthCookies 下发会话与 CSRF 两个 Cookie。
//
// 会话 Cookie 必须 HttpOnly（JS 读不到）；CSRF Cookie 相反，要能被前端读到再放进请求头。
func setAuthCookies(w http.ResponseWriter, sessionToken, csrfToken string) {
	maxAge := int(auth.SessionTTL.Seconds())
	http.SetCookie(w, &http.Cookie{
		Name:     auth.SessionCookie,
		Value:    sessionToken,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
	http.SetCookie(w, &http.Cookie{
		Name:     auth.CSRFCookie,
		Value:    csrfToken,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: false,
		SameSite: http.SameSiteLaxMode,
	})
}

// clearAuthCookies 让两个 Cookie 立刻过期。
func clearAuthCookies(w http.ResponseWriter) {
	for _, name := range []string{auth.SessionCookie, auth.CSRFCookie} {
		http.SetCookie(w, &http.Cookie{
			Name:     name,
			Value:    "",
			Path:     "/",
			MaxAge:   -1,
			HttpOnly: name == auth.SessionCookie,
			SameSite: http.SameSiteLaxMode,
		})
	}
}

// LoginLimiter 是按账号计数的登录失败限流器。
//
// 只在单进程内有效；多实例部署时要换成共享存储。这里先够用，
// 并在 PR 里写明这个限制。
type LoginLimiter struct {
	mu     sync.Mutex
	fails  map[string]*failWindow
	max    int
	window time.Duration
}

type failWindow struct {
	count int
	until time.Time
}

// NewLoginLimiter 构造限流器：window 内失败超过 max 次即拒绝。
func NewLoginLimiter(max int, window time.Duration) *LoginLimiter {
	if max <= 0 {
		max = 5
	}
	if window <= 0 {
		window = 15 * time.Minute
	}
	return &LoginLimiter{fails: make(map[string]*failWindow), max: max, window: window}
}

// Window 返回限流窗口长度，用于 Retry-After。
func (l *LoginLimiter) Window() time.Duration { return l.window }

// Allow 判断这个账号现在还能不能尝试登录。
func (l *LoginLimiter) Allow(key string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	fw, ok := l.fails[key]
	if !ok {
		return true
	}
	if now.After(fw.until) {
		delete(l.fails, key)
		return true
	}
	return fw.count < l.max
}

// Fail 记一次失败；窗口内首次失败时开始计时。
func (l *LoginLimiter) Fail(key string, now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	fw, ok := l.fails[key]
	if !ok || now.After(fw.until) {
		l.fails[key] = &failWindow{count: 1, until: now.Add(l.window)}
		return
	}
	fw.count++
}

// Reset 登录成功后清掉计数。
func (l *LoginLimiter) Reset(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.fails, key)
}

// 确保 UserStore 满足 handler 需要的窄接口。
var _ userStore = (*repositories.UserStore)(nil)

// errUserNotFound 用于测试断言的哨兵错误。
var errUserNotFound = errors.New("测试用：用户不存在")
