package repositories

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"math/big"
	"strings"

	"invoice/server/internal/models"
)

// ErrNotFound 表示按条件没有查到记录。
//
// 传输层据此回 404，而不是把 sql.ErrNoRows 泄漏出去。
var ErrNotFound = errors.New("repositories: 记录不存在")

// userColumns 是 users 表的读取列，顺序与 scanUser 一致。
//
// last_login_at 允许为 NULL，用 COALESCE 折成空串，避免 Scan 到 *string。
const userColumns = `id, name, pass_hash, status,
	ac_cmt, ac_check, ac_export, ac_set, ac_list,
	created_at, updated_at, COALESCE(last_login_at, '')`

// UserStore 是 UserRepo 的 SQLite 实现。users 表在 main 库。
type UserStore struct{ h *sql.DB }

// NewUserStore 用主连接构造用户仓储。
func NewUserStore(h *sql.DB) *UserStore { return &UserStore{h: h} }

// 确保实现了契约。
var _ UserRepo = (*UserStore)(nil)

// GetByID 按 10 位账号读取用户（含 pass_hash，供登录校验）。
func (s *UserStore) GetByID(ctx context.Context, id string) (models.User, error) {
	row := s.h.QueryRowContext(ctx, `SELECT `+userColumns+` FROM main.users WHERE id = ?`, id)
	u, err := scanUser(row)
	if errors.Is(err, sql.ErrNoRows) {
		return models.User{}, ErrNotFound
	}
	if err != nil {
		return models.User{}, fmt.Errorf("repositories: 查询用户失败: %w", err)
	}
	return u, nil
}

// Create 新建用户；in.ID 为空时自动生成 10 位账号（冲突重试 5 次）。
func (s *UserStore) Create(ctx context.Context, in *models.User) (models.User, error) {
	if in.Name == "" || in.PassHash == "" {
		return models.User{}, errors.New("repositories: 用户名与密码哈希不能为空")
	}

	for attempt := 0; attempt < 5; attempt++ {
		id := in.ID
		if id == "" {
			var err error
			if id, err = newUserID(); err != nil {
				return models.User{}, err
			}
		}
		_, err := s.h.ExecContext(ctx, `
			INSERT INTO main.users(id, pass_hash, name, status,
				ac_cmt, ac_check, ac_export, ac_set, ac_list,
				created_at, updated_at, last_login_at)
			VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NULL)`,
			id, in.PassHash, in.Name, in.Status,
			boolInt(in.AcCmt), boolInt(in.AcCheck), boolInt(in.AcExport), boolInt(in.AcSet), boolInt(in.AcList),
			in.CreatedAt, in.UpdatedAt)
		if err == nil {
			return s.GetByID(ctx, id)
		}
		if in.ID != "" || !isUniqueViolation(err) {
			return models.User{}, fmt.Errorf("repositories: 创建用户失败: %w", err)
		}
		// 账号随机生成时可能撞号，重试即可。
	}
	return models.User{}, errors.New("repositories: 生成账号连续冲突，放弃")
}

// List 分页列出用户，可按名字模糊搜。
func (s *UserStore) List(ctx context.Context, q UserQuery) ([]models.User, int64, error) {
	where, args := []string{"1=1"}, []any{}
	if q.Keyword != "" {
		where = append(where, "name LIKE ?")
		args = append(args, "%"+q.Keyword+"%")
	}
	cond := strings.Join(where, " AND ")

	var total int64
	if err := s.h.QueryRowContext(ctx, `SELECT count(*) FROM main.users WHERE `+cond, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("repositories: 统计用户失败: %w", err)
	}

	page, size := q.Page, q.PageSize
	if page < 1 {
		page = 1
	}
	if size < 1 || size > 100 {
		size = 20
	}
	args = append(args, size, (page-1)*size)

	rows, err := s.h.QueryContext(ctx, `SELECT `+userColumns+` FROM main.users WHERE `+cond+
		` ORDER BY id LIMIT ? OFFSET ?`, args...)
	if err != nil {
		return nil, 0, fmt.Errorf("repositories: 查询用户列表失败: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []models.User
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, 0, fmt.Errorf("repositories: 扫描用户失败: %w", err)
		}
		out = append(out, u)
	}
	return out, total, rows.Err()
}

// SetStatus 启用（1）/禁用（0）账号。
func (s *UserStore) SetStatus(ctx context.Context, id string, status int) error {
	res, err := s.h.ExecContext(ctx, `UPDATE main.users SET status = ? WHERE id = ?`, status, id)
	if err != nil {
		return fmt.Errorf("repositories: 更新用户状态失败: %w", err)
	}
	return mustAffect(res, "用户")
}

// SetPermissions 覆写 5 个权限开关。
func (s *UserStore) SetPermissions(ctx context.Context, id string, u models.User) error {
	res, err := s.h.ExecContext(ctx, `
		UPDATE main.users SET ac_cmt = ?, ac_check = ?, ac_export = ?, ac_set = ?, ac_list = ?
		WHERE id = ?`,
		boolInt(u.AcCmt), boolInt(u.AcCheck), boolInt(u.AcExport), boolInt(u.AcSet), boolInt(u.AcList), id)
	if err != nil {
		return fmt.Errorf("repositories: 更新权限失败: %w", err)
	}
	return mustAffect(res, "用户")
}

// UpdateLastLogin 记录最近登录时间（14 位）。
func (s *UserStore) UpdateLastLogin(ctx context.Context, id, at string) error {
	res, err := s.h.ExecContext(ctx,
		`UPDATE main.users SET last_login_at = ?, updated_at = ? WHERE id = ?`, at, at, id)
	if err != nil {
		return fmt.Errorf("repositories: 更新最近登录失败: %w", err)
	}
	return mustAffect(res, "用户")
}

// UpdatePassword 改写密码哈希与更新时间。
func (s *UserStore) UpdatePassword(ctx context.Context, id, passHash, at string) error {
	res, err := s.h.ExecContext(ctx,
		`UPDATE main.users SET pass_hash = ?, updated_at = ? WHERE id = ?`, passHash, at, id)
	if err != nil {
		return fmt.Errorf("repositories: 更新密码失败: %w", err)
	}
	return mustAffect(res, "用户")
}

// rowScanner 让 *sql.Row 与 *sql.Rows 共用同一个扫描函数。
type rowScanner interface {
	Scan(dest ...any) error
}

func scanUser(r rowScanner) (models.User, error) {
	var (
		u      models.User
		status int
		cmt    int
		chk    int
		exp    int
		set    int
		list   int
	)
	err := r.Scan(&u.ID, &u.Name, &u.PassHash, &status,
		&cmt, &chk, &exp, &set, &list,
		&u.CreatedAt, &u.UpdatedAt, &u.LastLoginAt)
	if err != nil {
		return models.User{}, err
	}
	u.Status = status
	u.AcCmt, u.AcCheck, u.AcExport, u.AcSet, u.AcList = cmt == 1, chk == 1, exp == 1, set == 1, list == 1
	return u, nil
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func mustAffect(res sql.Result, what string) error {
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("repositories: 读取影响行数失败: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func isUniqueViolation(err error) bool {
	return err != nil && strings.Contains(strings.ToUpper(err.Error()), "UNIQUE")
}

// newUserID 生成 10 位数字账号（首位非 0）。
func newUserID() (string, error) {
	const digits = 10
	buf := make([]byte, digits)
	first, err := rand.Int(rand.Reader, big.NewInt(9))
	if err != nil {
		return "", fmt.Errorf("repositories: 生成账号失败: %w", err)
	}
	buf[0] = byte('1' + first.Int64())
	for i := 1; i < digits; i++ {
		n, err := rand.Int(rand.Reader, big.NewInt(10))
		if err != nil {
			return "", fmt.Errorf("repositories: 生成账号失败: %w", err)
		}
		buf[i] = byte('0' + n.Int64())
	}
	return string(buf), nil
}
