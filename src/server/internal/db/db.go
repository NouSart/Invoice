// Package db 负责三个 SQLite 库的打开、ATTACH 与迁移执行。
//
// 依据 design-v1.5 §4：user.db / invoice.db / cmt_log.db 三库分离。
// 启动顺序固定为：
//  1. 三个库各自建出来、各自执行迁移（版本表在各自库里）；
//  2. 打开 user.db 作为主连接，把另外两个 ATTACH 上来；
//  3. PRAGMA 与 ATTACH 只在这条连接上设一次（因此 MaxOpenConns=1）。
//
// 迁移必须按库分别跑：迁移文件里的建表语句不带 schema 前缀，
// 若在 ATTACH 之后的连接上执行，表会全落到 user.db。
package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

// 三个库的文件名。
const (
	FileUser    = "user.db"
	FileInvoice = "invoice.db"
	FileCmtLog  = "cmt_log.db"
)

// ATTACH 之后使用的 schema 名。
const (
	SchemaMain    = "main"
	SchemaInvoice = "inv"
	SchemaCmtLog  = "log"
)

// Config 是打开三库所需的配置。
type Config struct {
	// Dir 是三个 .db 文件所在目录，不存在会自动创建。
	Dir string
	// MigrationsDir 是 src/server/migrations 的路径。
	MigrationsDir string
	// BusyTimeout 是 busy_timeout，<=0 时取 5s。
	BusyTimeout time.Duration
}

// DB 持有唯一一条到 user.db 的连接，invoice.db 与 cmt_log.db 以 ATTACH 挂在上面。
type DB struct {
	h   *sql.DB
	cfg Config
}

// Open 建库、跑迁移，然后打开主连接并挂上 ATTACH。
func Open(ctx context.Context, cfg Config) (*DB, error) {
	if cfg.Dir == "" {
		return nil, errors.New("db: 未指定数据目录")
	}
	if cfg.MigrationsDir == "" {
		return nil, errors.New("db: 未指定迁移目录")
	}
	if cfg.BusyTimeout <= 0 {
		cfg.BusyTimeout = 5 * time.Second
	}
	if err := os.MkdirAll(cfg.Dir, 0o755); err != nil {
		return nil, fmt.Errorf("db: 创建数据目录 %s 失败: %w", cfg.Dir, err)
	}

	paths := map[string]string{
		FileUser:    filepath.Join(cfg.Dir, FileUser),
		FileInvoice: filepath.Join(cfg.Dir, FileInvoice),
		FileCmtLog:  filepath.Join(cfg.Dir, FileCmtLog),
	}

	// 1. 三个库各自迁移，互不干扰。
	for _, f := range []string{FileUser, FileInvoice, FileCmtLog} {
		if err := Migrate(ctx, paths[f], cfg.MigrationsDir, f); err != nil {
			return nil, err
		}
	}

	// 2. 主连接：只允许一条，保证 PRAGMA 与 ATTACH 一直有效。
	h, err := sql.Open("sqlite", paths[FileUser])
	if err != nil {
		return nil, fmt.Errorf("db: 打开 %s 失败: %w", FileUser, err)
	}
	h.SetMaxOpenConns(1)
	h.SetMaxIdleConns(1)
	h.SetConnMaxLifetime(0)

	if err := prepare(ctx, h, cfg, paths); err != nil {
		_ = h.Close()
		return nil, err
	}
	return &DB{h: h, cfg: cfg}, nil
}

// prepare 在主连接上设置 PRAGMA 并 ATTACH 另外两个库。
func prepare(ctx context.Context, h *sql.DB, cfg Config, paths map[string]string) error {
	stmts := []string{
		fmt.Sprintf("PRAGMA busy_timeout = %d", cfg.BusyTimeout.Milliseconds()),
		"PRAGMA journal_mode = DELETE",
		fmt.Sprintf("ATTACH DATABASE %s AS %s", quote(paths[FileInvoice]), SchemaInvoice),
		fmt.Sprintf("PRAGMA %s.journal_mode = DELETE", SchemaInvoice),
		fmt.Sprintf("ATTACH DATABASE %s AS %s", quote(paths[FileCmtLog]), SchemaCmtLog),
		fmt.Sprintf("PRAGMA %s.journal_mode = DELETE", SchemaCmtLog),
	}
	for _, s := range stmts {
		if _, err := h.ExecContext(ctx, s); err != nil {
			return fmt.Errorf("db: 执行 %q 失败: %w", s, err)
		}
	}
	return nil
}

// quote 把路径变成 SQLite 字符串字面量（单引号加倍）。
func quote(p string) string {
	return "'" + strings.ReplaceAll(p, "'", "''") + "'"
}

// SQL 返回底层连接，供各仓储使用。
func (d *DB) SQL() *sql.DB { return d.h }

// Close 关闭主连接。ATTACH 的库随主连接一起释放。
func (d *DB) Close() error { return d.h.Close() }

// Databases 返回当前连接上挂着的 schema 名，顺序按 ATTACH 先后。
func (d *DB) Databases(ctx context.Context) ([]string, error) {
	rows, err := d.h.QueryContext(ctx, `SELECT name FROM pragma_database_list ORDER BY seq`)
	if err != nil {
		return nil, fmt.Errorf("db: 查询 database_list 失败: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, fmt.Errorf("db: 扫描 database_list 失败: %w", err)
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// Health 对三库各做一次读，用于 /api/health 的深检查。
//
// 返回每个库的行数；任一库不可读就返回错误，避免把"连上了但库坏了"
// 也报成健康。
func (d *DB) Health(ctx context.Context) (map[string]int64, error) {
	checks := []struct {
		name  string
		query string
	}{
		{FileUser, `SELECT count(*) FROM main.users`},
		{FileInvoice, `SELECT count(*) FROM inv.invoices`},
		{FileCmtLog, `SELECT count(*) FROM log.cmt_log`},
	}
	out := make(map[string]int64, len(checks))
	for _, c := range checks {
		var n int64
		if err := d.h.QueryRowContext(ctx, c.query).Scan(&n); err != nil {
			return nil, fmt.Errorf("db: 健康检查 %s 失败: %w", c.name, err)
		}
		out[c.name] = n
	}
	return out, nil
}
