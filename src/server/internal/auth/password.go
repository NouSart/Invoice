// Package auth 提供密码哈希、会话签名与 CSRF 三件原语。
//
// 依据 design-v1.5：
//   - 密码用 argon2id（m=64MiB, t=3, p=2），存 PHC 字符串；
//   - 会话用 HMAC-SHA256 签名的 Cookie（HttpOnly、SameSite=Lax、12h）；
//   - CSRF 用双提交：Cookie 里的值必须与 X-CSRF-Token 头一致。
//
// 本包不碰数据库、不碰 HTTP，便于单测；接线由 handlers 负责。
package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"golang.org/x/crypto/argon2"
)

// argon2id 参数，与 design-v1.5 一致。
const (
	argonMemory  uint32 = 64 * 1024 // KiB，即 64 MiB
	argonTime    uint32 = 3
	argonThreads uint8  = 2
	argonKeyLen  uint32 = 32
	saltLen             = 16
)

// ErrHashFormat 表示数据库里的密码哈希不是本包生成的 PHC 格式。
var ErrHashFormat = errors.New("auth: 密码哈希格式不合法")

// HashPassword 生成 argon2id 的 PHC 字符串。
//
// 输出形如 $argon2id$v=19$m=65536,t=3,p=2$<salt>$<hash>，参数随哈希一起存，
// 以后调参不需要迁移旧数据。
func HashPassword(password string) (string, error) {
	if password == "" {
		return "", errors.New("auth: 密码不能为空")
	}
	salt := make([]byte, saltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("auth: 生成盐失败: %w", err)
	}
	key := argon2.IDKey([]byte(password), salt, argonTime, argonMemory, argonThreads, argonKeyLen)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, argonMemory, argonTime, argonThreads,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(key),
	), nil
}

// VerifyPassword 校验明文密码是否与 PHC 字符串匹配。
//
// 哈希里的参数被解析出来使用，因此旧参数生成的哈希仍然可验。
// 比较走 subtle.ConstantTimeCompare，避免按字节提前返回。
func VerifyPassword(encoded, password string) (bool, error) {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[0] != "" || parts[1] != "argon2id" {
		return false, ErrHashFormat
	}

	version, err := parseUint(strings.TrimPrefix(parts[2], "v="), 32)
	if err != nil {
		return false, ErrHashFormat
	}
	if version != argon2.Version {
		return false, fmt.Errorf("auth: 不支持的 argon2 版本 %d", version)
	}

	params := strings.Split(parts[3], ",")
	if len(params) != 3 {
		return false, ErrHashFormat
	}
	mem, err := parseUint(strings.TrimPrefix(params[0], "m="), 32)
	if err != nil {
		return false, ErrHashFormat
	}
	iter, err := parseUint(strings.TrimPrefix(params[1], "t="), 32)
	if err != nil {
		return false, ErrHashFormat
	}
	par, err := parseUint(strings.TrimPrefix(params[2], "p="), 8)
	if err != nil {
		return false, ErrHashFormat
	}

	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil {
		return false, ErrHashFormat
	}
	want, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil {
		return false, ErrHashFormat
	}
	if len(salt) == 0 || len(want) == 0 {
		return false, ErrHashFormat
	}

	got := argon2.IDKey([]byte(password), salt, uint32(iter), uint32(mem), uint8(par), uint32(len(want)))
	return subtle.ConstantTimeCompare(got, want) == 1, nil
}

// parseUint 解析十进制无符号整数，位宽用于挡住越界参数。
func parseUint(s string, bits int) (uint64, error) {
	return strconv.ParseUint(s, 10, bits)
}
