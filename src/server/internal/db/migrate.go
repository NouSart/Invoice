package db

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// schemaMigrations 是每个库自己的迁移版本表。
//
// 迁移文件只执行一次，重复启动不会重建表；这比在 DDL 里写
// CREATE TABLE IF NOT EXISTS 更可靠——后者只判名字、不校验结构。
const schemaMigrations = `CREATE TABLE IF NOT EXISTS schema_migrations (
	version    TEXT PRIMARY KEY,
	applied_at TEXT NOT NULL
)`

// migrationsSubdir 是每个库对应的迁移子目录。
var migrationsSubdir = map[string]string{
	FileUser:    "user",
	FileInvoice: "invoice",
	FileCmtLog:  "cmt_log",
}

// UpSection 取出 -- +goose Up 与 -- +goose Down 之间的 SQL。
//
// 我们不跑 goose，但保留它的注解格式：Down 段留给回滚脚本用，
// 执行时只需 Up 段。
func UpSection(src []byte) string {
	s := string(src)
	if i := strings.Index(s, "-- +goose Down"); i >= 0 {
		s = s[:i]
	}
	s = strings.Replace(s, "-- +goose Up", "", 1)
	return strings.TrimSpace(s)
}

// MigrationFiles 返回某个库的迁移文件，按文件名升序。
func MigrationFiles(root, dbFile string) ([]string, error) {
	sub, ok := migrationsSubdir[dbFile]
	if !ok {
		return nil, fmt.Errorf("db: 未知的库 %q", dbFile)
	}
	dir := filepath.Join(root, sub)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("db: 读取迁移目录 %s 失败: %w", dir, err)
	}
	var files []string
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".sql") {
			continue
		}
		files = append(files, filepath.Join(dir, e.Name()))
	}
	sort.Strings(files)
	return files, nil
}

// Migrate 在 path 指向的库上执行该库尚未应用的迁移。
//
// 每个文件在一个事务里执行：DDL 与版本登记要么一起成功，要么一起回滚。
// 空目录会先建出空库；已应用过的文件直接跳过，因此可重复调用。
func Migrate(ctx context.Context, path, migrationsRoot, dbFile string) error {
	files, err := MigrationFiles(migrationsRoot, dbFile)
	if err != nil {
		return err
	}

	h, err := sql.Open("sqlite", path)
	if err != nil {
		return fmt.Errorf("db: 打开 %s 失败: %w", path, err)
	}
	defer func() { _ = h.Close() }()

	if _, err := h.ExecContext(ctx, "PRAGMA busy_timeout = 5000"); err != nil {
		return fmt.Errorf("db: 设置 %s 的 busy_timeout 失败: %w", dbFile, err)
	}
	if _, err := h.ExecContext(ctx, "PRAGMA journal_mode = DELETE"); err != nil {
		return fmt.Errorf("db: 设置 %s 的 journal_mode 失败: %w", dbFile, err)
	}
	if _, err := h.ExecContext(ctx, schemaMigrations); err != nil {
		return fmt.Errorf("db: 建 %s 的迁移版本表失败: %w", dbFile, err)
	}

	for _, f := range files {
		version := filepath.Base(f)
		var n int
		if err := h.QueryRowContext(ctx,
			`SELECT count(*) FROM schema_migrations WHERE version = ?`, version).Scan(&n); err != nil {
			return fmt.Errorf("db: 查询 %s 的迁移版本失败: %w", version, err)
		}
		if n > 0 {
			continue
		}

		src, err := os.ReadFile(f)
		if err != nil {
			return fmt.Errorf("db: 读取 %s 失败: %w", version, err)
		}

		tx, err := h.BeginTx(ctx, nil)
		if err != nil {
			return fmt.Errorf("db: 开启 %s 的事务失败: %w", version, err)
		}
		if _, err := tx.ExecContext(ctx, UpSection(src)); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("db: 执行 %s 失败: %w", version, err)
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO schema_migrations(version, applied_at) VALUES(?, datetime('now'))`, version); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("db: 登记 %s 失败: %w", version, err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("db: 提交 %s 失败: %w", version, err)
		}
	}
	return nil
}
