package db

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// TimeLayout 是数据库里所有时间列的统一格式：14 位 YYYYMMDDHHMMSS。
const TimeLayout = "20060102150405"

// SeedAdmin 在 users 表为空时创建管理员账号。
//
// 密码哈希由调用方生成并传入：db 包不依赖 auth 包，分层更干净。
// 返回 true 表示本次真的建了账号；已有用户时返回 false 且不做任何修改，
// 因此可以每次启动都调用。
func (d *DB) SeedAdmin(ctx context.Context, id, name, passHash string) (bool, error) {
	if id == "" || name == "" || passHash == "" {
		return false, errors.New("db: seed 参数不完整（id/name/pass_hash 都不能为空）")
	}

	var n int64
	if err := d.h.QueryRowContext(ctx, `SELECT count(*) FROM main.users`).Scan(&n); err != nil {
		return false, fmt.Errorf("db: 统计用户数失败: %w", err)
	}
	if n > 0 {
		return false, nil
	}

	now := time.Now().Format(TimeLayout)
	_, err := d.h.ExecContext(ctx, `
		INSERT INTO main.users(
			id, pass_hash, name, status,
			ac_cmt, ac_check, ac_export, ac_set, ac_list,
			created_at, updated_at, last_login_at
		) VALUES(?, ?, ?, 1, 1, 1, 1, 1, 1, ?, ?, NULL)`,
		id, passHash, name, now, now)
	if err != nil {
		return false, fmt.Errorf("db: 创建管理员失败: %w", err)
	}
	return true, nil
}
