package auth

import (
	"strings"
	"testing"
	"time"
)

func newTestSigner(t *testing.T) *Signer {
	t.Helper()
	key, err := RandomKey(32)
	if err != nil {
		t.Fatalf("RandomKey 失败: %v", err)
	}
	s, err := NewSigner(key)
	if err != nil {
		t.Fatalf("NewSigner 失败: %v", err)
	}
	return s
}

// TestSigner_RoundTrip 确认签发后能原样验回来。
func TestSigner_RoundTrip(t *testing.T) {
	s := newTestSigner(t)
	now := time.Now()
	sess := Session{UserID: "1000000001", Issued: now.Unix(), PwdAt: now.Unix()}

	token, err := s.Sign(sess)
	if err != nil {
		t.Fatalf("Sign 失败: %v", err)
	}
	got, err := s.Parse(token, now.Add(time.Hour))
	if err != nil {
		t.Fatalf("Parse 失败: %v", err)
	}
	if got.UserID != sess.UserID || got.Issued != sess.Issued || got.PwdAt != sess.PwdAt {
		t.Fatalf("解析结果 = %+v，期望 %+v", got, sess)
	}
}

// TestSigner_Tampered 确认改一个字符就失效。
func TestSigner_Tampered(t *testing.T) {
	s := newTestSigner(t)
	token, err := s.Sign(Session{UserID: "1000000001", Issued: time.Now().Unix()})
	if err != nil {
		t.Fatalf("Sign 失败: %v", err)
	}

	// 篡改 payload 段的最后一个字符
	i := strings.LastIndex(token, ".")
	body := token[:i]
	tampered := body[:len(body)-1] + flip(body[len(body)-1]) + token[i:]

	if _, err := s.Parse(tampered, time.Now()); err == nil {
		t.Fatal("被篡改的 token 应当失效")
	}
}

// TestSigner_Expired 确认超过 12h 失效。
func TestSigner_Expired(t *testing.T) {
	s := newTestSigner(t)
	issued := time.Now()
	token, err := s.Sign(Session{UserID: "1000000001", Issued: issued.Unix()})
	if err != nil {
		t.Fatalf("Sign 失败: %v", err)
	}

	if _, err := s.Parse(token, issued.Add(11*time.Hour)); err != nil {
		t.Fatalf("11 小时内应当有效: %v", err)
	}
	if _, err := s.Parse(token, issued.Add(13*time.Hour)); err == nil {
		t.Fatal("超过 12h 应当失效")
	}
}

// TestSigner_WrongKey 确认换密钥后旧 token 失效。
func TestSigner_WrongKey(t *testing.T) {
	s1 := newTestSigner(t)
	s2 := newTestSigner(t)

	token, err := s1.Sign(Session{UserID: "1000000001", Issued: time.Now().Unix()})
	if err != nil {
		t.Fatalf("Sign 失败: %v", err)
	}
	if _, err := s2.Parse(token, time.Now()); err == nil {
		t.Fatal("不同密钥签发的 token 不该通过")
	}
}

// TestSigner_ShortKey 确认密钥太短直接拒绝。
func TestSigner_ShortKey(t *testing.T) {
	if _, err := NewSigner([]byte("too-short")); err == nil {
		t.Fatal("短密钥应当报错")
	}
}

// TestSigner_Malformed 确认各种垃圾输入不 panic。
func TestSigner_Malformed(t *testing.T) {
	s := newTestSigner(t)
	for _, tok := range []string{"", ".", "abc", "abc.", ".abc", "a.b.c", "%%%.%%%"} {
		if _, err := s.Parse(tok, time.Now()); err == nil {
			t.Fatalf("token %q 应当失败", tok)
		}
	}
}

// TestCSRF 确认 token 生成与恒定时间比较的行为。
func TestCSRF(t *testing.T) {
	a, err := NewCSRFToken()
	if err != nil {
		t.Fatalf("NewCSRFToken 失败: %v", err)
	}
	b, err := NewCSRFToken()
	if err != nil {
		t.Fatalf("NewCSRFToken 失败: %v", err)
	}
	if a == b {
		t.Fatal("两次生成的 token 相同")
	}
	if len(a) < 40 {
		t.Fatalf("token 太短: %d", len(a))
	}
	if !CSRFEqual(a, a) {
		t.Fatal("同值应当相等")
	}
	if CSRFEqual(a, b) {
		t.Fatal("不同值不该相等")
	}
	if CSRFEqual("", "") || CSRFEqual(a, "") || CSRFEqual("", a) {
		t.Fatal("空值不该相等")
	}
}

// flip 把 base64url 字符换成另一个合法字符，用于构造篡改样本。
func flip(c byte) string {
	if c == 'A' {
		return "B"
	}
	return "A"
}
