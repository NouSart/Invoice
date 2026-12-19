package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

const (
	// SessionCookie 是会话 Cookie 名，与 openapi 的 securitySchemes 一致。
	SessionCookie = "session"
	// CSRFCookie 是双提交 CSRF 用的 Cookie 名。
	CSRFCookie = "csrf"
	// SessionTTL 是会话有效期（12h）。
	SessionTTL = 12 * time.Hour
	// MinKeyLen 是签名密钥的最小长度。
	MinKeyLen = 32
)

// ErrSessionInvalid 表示 Cookie 缺失、被篡改或已过期。
var ErrSessionInvalid = errors.New("auth: 会话无效")

// Session 是会话 Cookie 里承载的内容。
type Session struct {
	UserID string `json:"uid"`
	Issued int64  `json:"iat"`           // 签发时间（unix 秒）
	PwdAt  int64  `json:"pwa,omitempty"` // 密码最后修改时间（unix 秒）
	PwdFP  string `json:"pwf,omitempty"` // 密码哈希指纹；改密后指纹变，旧会话立即失效
}

// ExpiresAt 返回该会话的过期时间。
func (s Session) ExpiresAt() time.Time {
	return time.Unix(s.Issued, 0).Add(SessionTTL)
}

// Signer 负责会话 Cookie 的签名与校验。
type Signer struct{ key []byte }

// NewSigner 用 32 字节以上的密钥构造签名器。
func NewSigner(key []byte) (*Signer, error) {
	if len(key) < MinKeyLen {
		return nil, fmt.Errorf("auth: 会话密钥至少 %d 字节，当前 %d", MinKeyLen, len(key))
	}
	return &Signer{key: append([]byte(nil), key...)}, nil
}

// Sign 把会话编码成 `<payload>.<签名>`，两段都是 base64url。
func (s *Signer) Sign(sess Session) (string, error) {
	payload, err := json.Marshal(sess)
	if err != nil {
		return "", fmt.Errorf("auth: 编码会话失败: %w", err)
	}
	return b64(payload) + "." + b64(s.mac(payload)), nil
}

// Parse 校验签名与有效期，返回会话内容。
//
// 先验签再解码：签名不过的内容一个字节都不该被 JSON 解析。
func (s *Signer) Parse(token string, now time.Time) (Session, error) {
	var zero Session

	i := strings.LastIndex(token, ".")
	if i <= 0 || i == len(token)-1 {
		return zero, ErrSessionInvalid
	}
	payload, err := base64.RawURLEncoding.DecodeString(token[:i])
	if err != nil {
		return zero, ErrSessionInvalid
	}
	sig, err := base64.RawURLEncoding.DecodeString(token[i+1:])
	if err != nil {
		return zero, ErrSessionInvalid
	}
	if !hmac.Equal(sig, s.mac(payload)) {
		return zero, ErrSessionInvalid
	}

	var sess Session
	if err := json.Unmarshal(payload, &sess); err != nil {
		return zero, ErrSessionInvalid
	}
	if sess.UserID == "" {
		return zero, ErrSessionInvalid
	}
	if now.After(sess.ExpiresAt()) {
		return zero, ErrSessionInvalid
	}
	return sess, nil
}

func (s *Signer) mac(payload []byte) []byte {
	m := hmac.New(sha256.New, s.key)
	m.Write(payload)
	return m.Sum(nil)
}

// b64 统一用 URL 安全、无填充的 base64，Cookie 里不会出现 '%' 或 '='。
func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

// RandomKey 生成一把新密钥，供开发环境或首次部署时使用。
func RandomKey(n int) ([]byte, error) {
	if n < MinKeyLen {
		n = MinKeyLen
	}
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return nil, fmt.Errorf("auth: 生成密钥失败: %w", err)
	}
	return b, nil
}
