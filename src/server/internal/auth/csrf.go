package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
)

// csrfBytes 是 CSRF token 的随机字节数（32 字节 → 43 字符 base64url）。
const csrfBytes = 32

// NewCSRFToken 生成一个新的 CSRF token。
func NewCSRFToken() (string, error) {
	b := make([]byte, csrfBytes)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("auth: 生成 CSRF token 失败: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// CSRFEqual 以恒定时间比较 Cookie 里的 token 与请求头里的 token。
//
// 双方都为空时返回 false：缺头不该被当成"一致"。
func CSRFEqual(cookieValue, headerValue string) bool {
	if cookieValue == "" || headerValue == "" {
		return false
	}
	if len(cookieValue) != len(headerValue) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(cookieValue), []byte(headerValue)) == 1
}
