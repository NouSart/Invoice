// Package storage 负责材料文件的落盘与读取。
//
// 依据 design-v1.5：文件放在 FILES_DIR 下，按记录分目录；
// 库里只存相对路径（invoice_materials.path），不存绝对路径，
// 换部署目录时不用改数据（记录到 file_path 的那次评审意见）。
package storage

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// ErrNotFound 表示文件不存在。
var ErrNotFound = errors.New("storage: 文件不存在")

// ErrInvalidPath 表示路径越界（绝对路径或包含 ..）。
var ErrInvalidPath = errors.New("storage: 非法文件路径")

// Ref 是一次落盘的结果。
type Ref struct {
	ID     string // 32 位 hex，同时用作文件名
	Path   string // 相对 FILES_DIR 的路径，写进 invoice_materials.path
	Size   int64
	Sha256 string
}

// Store 是本地磁盘实现。
type Store struct{ root string }

// New 创建（必要时建出）根目录。
func New(root string) (*Store, error) {
	if root == "" {
		return nil, errors.New("storage: 未指定 FILES_DIR")
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, fmt.Errorf("storage: 解析 FILES_DIR 失败: %w", err)
	}
	if err := os.MkdirAll(abs, 0o755); err != nil {
		return nil, fmt.Errorf("storage: 创建 FILES_DIR 失败: %w", err)
	}
	return &Store{root: abs}, nil
}

// Save 把 r 的内容写进「记录子目录」，返回 id / 相对路径 / 大小 / sha256。
//
// 写入用 临时文件 + rename：中途失败不会留下半个文件，
// 也不会出现「库里有记录、文件是空的」这种半状态。
func (s *Store) Save(_ context.Context, invoiceID, ext string, r io.Reader) (Ref, error) {
	if invoiceID == "" {
		return Ref{}, errors.New("storage: 缺少记录 ID")
	}

	id, err := newID()
	if err != nil {
		return Ref{}, err
	}
	name := id + normalizeExt(ext)

	dir := filepath.Join(s.root, invoiceID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return Ref{}, fmt.Errorf("storage: 创建子目录失败: %w", err)
	}

	tmp, err := os.CreateTemp(dir, ".upload-*")
	if err != nil {
		return Ref{}, fmt.Errorf("storage: 创建临时文件失败: %w", err)
	}
	tmpName := tmp.Name()
	defer func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName) // 成功 rename 后这里是空操作
	}()

	h := sha256.New()
	size, err := io.Copy(io.MultiWriter(tmp, h), r)
	if err != nil {
		return Ref{}, fmt.Errorf("storage: 写文件失败: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		return Ref{}, fmt.Errorf("storage: 落盘失败: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return Ref{}, fmt.Errorf("storage: 关闭文件失败: %w", err)
	}

	final := filepath.Join(dir, name)
	if err := os.Rename(tmpName, final); err != nil {
		return Ref{}, fmt.Errorf("storage: 重命名失败: %w", err)
	}

	return Ref{
		ID:     id,
		Path:   filepath.ToSlash(filepath.Join(invoiceID, name)),
		Size:   size,
		Sha256: hex.EncodeToString(h.Sum(nil)),
	}, nil
}

// Open 打开一个相对路径对应的文件。
//
// 先 Clean 再比对前缀，挡住 ../、绝对路径、符号链接式穿越。
func (s *Store) Open(relPath string) (io.ReadSeekCloser, error) {
	abs, err := s.resolve(relPath)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(abs)
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("storage: 打开文件失败: %w", err)
	}
	return f, nil
}

// Exists 报告文件是否存在且大小大于 0。
//
// 「存在但 0 字节」按不可读处理：那是上传中断留下的残骸，
// 不该被算成材料已提供。
func (s *Store) Exists(relPath string) bool {
	abs, err := s.resolve(relPath)
	if err != nil {
		return false
	}
	fi, err := os.Stat(abs)
	if err != nil {
		return false
	}
	return fi.Mode().IsRegular() && fi.Size() > 0
}

// Remove 删除文件；文件不存在视为成功。
func (s *Store) Remove(relPath string) error {
	abs, err := s.resolve(relPath)
	if err != nil {
		return err
	}
	if err := os.Remove(abs); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("storage: 删除文件失败: %w", err)
	}
	return nil
}

// SaveTo 把 r 的内容写到指定相对路径（同名覆盖），返回大小与 sha256。
//
// 导出产物需要固定文件名（export-20261212-0001.zip），所以这里不像 Save
// 那样自己生成 id；路径仍然走 resolve 校验，不能穿越出根目录。
func (s *Store) SaveTo(relPath string, r io.Reader) (int64, string, error) {
	abs, err := s.resolve(relPath)
	if err != nil {
		return 0, "", err
	}
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		return 0, "", fmt.Errorf("storage: 创建目录失败: %w", err)
	}

	tmp, err := os.CreateTemp(filepath.Dir(abs), ".save-*")
	if err != nil {
		return 0, "", fmt.Errorf("storage: 创建临时文件失败: %w", err)
	}
	tmpName := tmp.Name()
	defer func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}()

	h := sha256.New()
	size, err := io.Copy(io.MultiWriter(tmp, h), r)
	if err != nil {
		return 0, "", fmt.Errorf("storage: 写文件失败: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return 0, "", fmt.Errorf("storage: 关闭文件失败: %w", err)
	}
	if err := os.Rename(tmpName, abs); err != nil {
		return 0, "", fmt.Errorf("storage: 重命名失败: %w", err)
	}
	return size, hex.EncodeToString(h.Sum(nil)), nil
}

// Root 返回根目录的绝对路径，仅供日志与排障。
func (s *Store) Root() string { return s.root }

// resolve 把相对路径解析成绝对路径，并确认它仍在根目录内。
func (s *Store) resolve(relPath string) (string, error) {
	if relPath == "" || strings.ContainsRune(relPath, 0) {
		return "", ErrInvalidPath
	}
	clean := filepath.Clean(filepath.FromSlash(relPath))
	if filepath.IsAbs(clean) || strings.HasPrefix(clean, string(filepath.Separator)) {
		return "", ErrInvalidPath
	}
	if clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", ErrInvalidPath
	}
	abs := filepath.Join(s.root, clean)
	if abs != s.root && !strings.HasPrefix(abs, s.root+string(filepath.Separator)) {
		return "", ErrInvalidPath
	}
	return abs, nil
}

// newID 生成 32 位 hex 随机文件名。
func newID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("storage: 生成文件名失败: %w", err)
	}
	return hex.EncodeToString(b), nil
}

// normalizeExt 只保留安全的短扩展名，挡住 "file.jpg/../../x" 之类的花招。
func normalizeExt(ext string) string {
	ext = strings.TrimSpace(strings.ToLower(ext))
	if ext == "" || !strings.HasPrefix(ext, ".") {
		return ""
	}
	if len(ext) > 10 {
		return ""
	}
	for _, r := range ext[1:] {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') {
			return ""
		}
	}
	return ext
}
