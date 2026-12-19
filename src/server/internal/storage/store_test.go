package storage

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"strings"
	"testing"
)

func newStore(t *testing.T) *Store {
	t.Helper()
	s, err := New(t.TempDir())
	if err != nil {
		t.Fatalf("New 失败: %v", err)
	}
	return s
}

// TestSave_WritesFileAndDigest 确认文件落盘、sha256 与内容一致。
func TestSave_WritesFileAndDigest(t *testing.T) {
	s := newStore(t)
	const body = "发票扫描件内容"

	ref, err := s.Save(context.Background(), "202612110001", ".PDF", strings.NewReader(body))
	if err != nil {
		t.Fatalf("Save 失败: %v", err)
	}

	if len(ref.ID) != 32 {
		t.Fatalf("id = %q，长度 %d，期望 32", ref.ID, len(ref.ID))
	}
	if ref.Size != int64(len(body)) {
		t.Fatalf("size = %d，期望 %d", ref.Size, len(body))
	}
	sum := sha256.Sum256([]byte(body))
	if ref.Sha256 != hex.EncodeToString(sum[:]) {
		t.Fatalf("sha256 = %s，与内容不符", ref.Sha256)
	}
	if !strings.HasSuffix(ref.Path, ".pdf") {
		t.Fatalf("path = %q，期望 .pdf 后缀（扩展名要转小写）", ref.Path)
	}
	if strings.Contains(ref.Path, "\\") {
		t.Fatalf("path = %q，库里应存正斜杠", ref.Path)
	}

	f, err := s.Open(ref.Path)
	if err != nil {
		t.Fatalf("Open 失败: %v", err)
	}
	defer func() { _ = f.Close() }()
	got, _ := io.ReadAll(f)
	if string(got) != body {
		t.Fatalf("读回内容 = %q，期望 %q", string(got), body)
	}
}

// TestExists 确认只认「存在且非空」的文件。
func TestExists(t *testing.T) {
	s := newStore(t)

	ref, err := s.Save(context.Background(), "202612110001", ".jpg", strings.NewReader("x"))
	if err != nil {
		t.Fatalf("Save 失败: %v", err)
	}
	if !s.Exists(ref.Path) {
		t.Fatal("刚存的文件应当存在")
	}
	if s.Exists("202612110001/nope.jpg") {
		t.Fatal("不存在的文件不该报存在")
	}

	// 0 字节文件按不可读处理
	empty := ref.ID + "-empty.jpg"
	if err := os.WriteFile(s.Root()+"/202612110001/"+empty, nil, 0o644); err != nil {
		t.Fatalf("造空文件失败: %v", err)
	}
	if s.Exists("202612110001/" + empty) {
		t.Fatal("0 字节文件不该算作已提供")
	}
}

// TestOpen_RejectsTraversal 确认挡住 ../ 与绝对路径。
func TestOpen_RejectsTraversal(t *testing.T) {
	s := newStore(t)

	bad := []string{
		"",
		"../etc/passwd",
		"202612110001/../../x",
		"C:\\Windows\\win.ini",
		"/etc/passwd",
	}
	for _, p := range bad {
		if _, err := s.Open(p); !errors.Is(err, ErrInvalidPath) {
			t.Fatalf("路径 %q 应被拒绝，实际 err=%v", p, err)
		}
	}
}

// TestSave_BadExt 确认危险的扩展名被丢掉，只留安全后缀。
func TestSave_BadExt(t *testing.T) {
	s := newStore(t)
	cases := map[string]bool{
		".jpg":         true,
		".JPG":         true,
		"":             false,
		"jpg":          false,
		".j/../x":      false,
		".verylongext": false,
	}
	for ext, wantKeep := range cases {
		ref, err := s.Save(context.Background(), "202612110001", ext, strings.NewReader("y"))
		if err != nil {
			t.Fatalf("ext=%q Save 失败: %v", ext, err)
		}
		kept := strings.Contains(ref.Path, ".")
		if kept != wantKeep {
			t.Fatalf("ext=%q 处理不对：path=%q，期望保留后缀=%v", ext, ref.Path, wantKeep)
		}
	}
}

// TestRemove 确认删除幂等。
func TestRemove(t *testing.T) {
	s := newStore(t)
	ref, err := s.Save(context.Background(), "202612110001", ".pdf", strings.NewReader("z"))
	if err != nil {
		t.Fatalf("Save 失败: %v", err)
	}
	if err := s.Remove(ref.Path); err != nil {
		t.Fatalf("Remove 失败: %v", err)
	}
	if s.Exists(ref.Path) {
		t.Fatal("删除后仍报存在")
	}
	if err := s.Remove(ref.Path); err != nil {
		t.Fatalf("重复删除应当成功，实际: %v", err)
	}
}
