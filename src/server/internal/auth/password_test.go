package auth

import (
	"strings"
	"testing"
)

// TestHashAndVerify 确认正确密码通过、错误密码不通过。
func TestHashAndVerify(t *testing.T) {
	const pwd = "correct-horse-battery"

	encoded, err := HashPassword(pwd)
	if err != nil {
		t.Fatalf("HashPassword 失败: %v", err)
	}
	if !strings.HasPrefix(encoded, "$argon2id$") {
		t.Fatalf("哈希前缀不对: %s", encoded)
	}
	if strings.Contains(encoded, pwd) {
		t.Fatal("哈希里不该出现明文密码")
	}

	ok, err := VerifyPassword(encoded, pwd)
	if err != nil {
		t.Fatalf("VerifyPassword 失败: %v", err)
	}
	if !ok {
		t.Fatal("正确密码应当通过")
	}

	ok, err = VerifyPassword(encoded, pwd+"x")
	if err != nil {
		t.Fatalf("VerifyPassword 失败: %v", err)
	}
	if ok {
		t.Fatal("错误密码不该通过")
	}
}

// TestHash_SaltIsRandom 确认同一密码两次哈希不同（盐随机）。
func TestHash_SaltIsRandom(t *testing.T) {
	a, err := HashPassword("same-password")
	if err != nil {
		t.Fatalf("HashPassword 失败: %v", err)
	}
	b, err := HashPassword("same-password")
	if err != nil {
		t.Fatalf("HashPassword 失败: %v", err)
	}
	if a == b {
		t.Fatal("两次哈希相同，盐没有随机")
	}
}

// TestVerify_BadFormat 确认坏哈希返回 ErrHashFormat 而不是 panic。
func TestVerify_BadFormat(t *testing.T) {
	cases := []string{
		"",
		"not-a-hash",
		"$argon2i$v=19$m=65536,t=3,p=2$c2FsdA$aGFzaA",
		"$argon2id$v=19$m=65536,t=3$c2FsdA$aGFzaA",
		"$argon2id$v=19$m=65536,t=3,p=2$!!!$aGFzaA",
	}
	for _, c := range cases {
		if _, err := VerifyPassword(c, "x"); err == nil {
			t.Fatalf("格式 %q 应当报错", c)
		}
	}
}

// TestHash_EmptyPassword 确认空密码被拒绝。
func TestHash_EmptyPassword(t *testing.T) {
	if _, err := HashPassword(""); err == nil {
		t.Fatal("空密码应当报错")
	}
}

// TestHash_UnicodePassword 确认中文/emoji 密码也能正常往返。
func TestHash_UnicodePassword(t *testing.T) {
	const pwd = "发票系统-🔒-2026"
	encoded, err := HashPassword(pwd)
	if err != nil {
		t.Fatalf("HashPassword 失败: %v", err)
	}
	ok, err := VerifyPassword(encoded, pwd)
	if err != nil || !ok {
		t.Fatalf("Unicode 密码校验失败: ok=%v err=%v", ok, err)
	}
}
