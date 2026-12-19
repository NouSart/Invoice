package auth

import (
	"crypto/sha256"
	"encoding/hex"
)

// Fingerprint 返回密码哈希的短指纹（16 位 hex）。
//
// 会话里只存这个指纹，不存哈希本身：改密后指纹变化，旧会话立即失效；
// 指纹无法反推哈希，即使泄漏也不影响密码。
func Fingerprint(passHash string) string {
	if passHash == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(passHash))
	return hex.EncodeToString(sum[:8])
}
