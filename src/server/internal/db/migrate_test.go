package db

import (
	"database/sql"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	_ "modernc.org/sqlite"
)

// col 是 PRAGMA table_info 关心的部分：列名与声明类型。
type col struct {
	Name string
	Type string
}

// migrationsRoot 返回 src/server/migrations 的绝对路径（本文件在 internal/db 下）。
func migrationsRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", "..", "migrations"))
	if err != nil {
		t.Fatalf("解析迁移目录失败: %v", err)
	}
	fi, err := os.Stat(root)
	if err != nil || !fi.IsDir() {
		t.Fatalf("迁移目录不存在: %s", root)
	}
	return root
}

// migrationFiles 递归找出迁移目录下文件名以 prefix 开头的 .sql。
// 递归是为了同时兼容扁平与按库拆目录两种布局。
func migrationFiles(t *testing.T, root, prefix string) []string {
	t.Helper()
	var out []string
	err := filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() || !strings.HasSuffix(p, ".sql") {
			return nil
		}
		if strings.HasPrefix(filepath.Base(p), prefix) {
			out = append(out, p)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("遍历迁移目录失败: %v", err)
	}
	sort.Strings(out)
	if len(out) == 0 {
		t.Fatalf("迁移目录 %s 下找不到 %s*.sql", root, prefix)
	}
	return out
}

// upSection 截取 -- +goose Up 到 -- +goose Down 之间的 SQL，去掉注解后原样交给 SQLite。
func upSection(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取 %s 失败: %v", path, err)
	}
	s := string(b)
	if i := strings.Index(s, "-- +goose Down"); i >= 0 {
		s = s[:i]
	}
	s = strings.Replace(s, "-- +goose Up", "", 1)
	return strings.TrimSpace(s)
}

// openMigrated 在临时目录里建一个空库，执行该库的全部迁移。
func openMigrated(t *testing.T, dbName, prefix string) *sql.DB {
	t.Helper()
	root := migrationsRoot(t)
	path := filepath.Join(t.TempDir(), dbName)
	h, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("打开 %s 失败: %v", dbName, err)
	}
	t.Cleanup(func() { _ = h.Close() })
	for _, f := range migrationFiles(t, root, prefix) {
		if _, err := h.Exec(upSection(t, f)); err != nil {
			t.Fatalf("执行 %s 失败: %v", filepath.Base(f), err)
		}
	}
	return h
}

// tableNames 列出用户建的表（不含 sqlite_ 内部表）。
func tableNames(t *testing.T, h *sql.DB) []string {
	t.Helper()
	rows, err := h.Query(`SELECT name FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%' ORDER BY name`)
	if err != nil {
		t.Fatalf("查询表失败: %v", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			t.Fatalf("扫描表名失败: %v", err)
		}
		out = append(out, n)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("遍历表名失败: %v", err)
	}
	return out
}

// indexNames 列出用户建的索引（不含 sqlite_ 自动索引）。
func indexNames(t *testing.T, h *sql.DB) []string {
	t.Helper()
	rows, err := h.Query(`SELECT name FROM sqlite_master WHERE type='index' AND name NOT LIKE 'sqlite_%' ORDER BY name`)
	if err != nil {
		t.Fatalf("查询索引失败: %v", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			t.Fatalf("扫描索引名失败: %v", err)
		}
		out = append(out, n)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("遍历索引名失败: %v", err)
	}
	return out
}

// tableColumns 用 PRAGMA table_info 取列名与类型，顺序与建表一致。
func tableColumns(t *testing.T, h *sql.DB, table string) []col {
	t.Helper()
	rows, err := h.Query(`SELECT name, type FROM pragma_table_info(?) ORDER BY cid`, table)
	if err != nil {
		t.Fatalf("查询 %s 列失败: %v", table, err)
	}
	defer rows.Close()
	var out []col
	for rows.Next() {
		var c col
		if err := rows.Scan(&c.Name, &c.Type); err != nil {
			t.Fatalf("扫描 %s 列失败: %v", table, err)
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("遍历 %s 列失败: %v", table, err)
	}
	return out
}

// createStatement 取建表原始 SQL，用于核对 CHECK 文本。
func createStatement(t *testing.T, h *sql.DB, table string) string {
	t.Helper()
	var s string
	if err := h.QueryRow(`SELECT sql FROM sqlite_master WHERE type='table' AND name=?`, table).Scan(&s); err != nil {
		t.Fatalf("查询 %s 建表语句失败: %v", table, err)
	}
	return s
}

// squash 把连续空白压成一个空格，避免被缩进差异干扰 CHECK 文本比对。
func squash(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func TestMigrate_UserSchema(t *testing.T) {
	h := openMigrated(t, "user.db", "0001_")

	if got, want := tableNames(t, h), []string{"users"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("表清单 = %v，期望 %v", got, want)
	}
	want := []col{
		{"id", "TEXT"}, {"pass_hash", "TEXT"}, {"name", "TEXT"}, {"status", "INTEGER"},
		{"ac_cmt", "INTEGER"}, {"ac_check", "INTEGER"}, {"ac_export", "INTEGER"},
		{"ac_set", "INTEGER"}, {"ac_list", "INTEGER"}, {"created_at", "TEXT"},
		{"updated_at", "TEXT"}, {"last_login_at", "TEXT"},
	}
	got := tableColumns(t, h, "users")
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("users 列 = %+v，期望 %+v", got, want)
	}
	if len(got) != 12 {
		t.Fatalf("users 列数 = %d，期望 12", len(got))
	}
}

func TestMigrate_InvoiceSchema(t *testing.T) {
	h := openMigrated(t, "invoice.db", "0002_")

	wantTables := []string{"export_tasks", "id_seq", "invoice_materials", "invoices"}
	if got := tableNames(t, h); !reflect.DeepEqual(got, wantTables) {
		t.Fatalf("表清单 = %v，期望 %v", got, wantTables)
	}

	cases := []struct {
		table string
		want  []col
		count int
	}{
		{"invoices", []col{
			{"id", "TEXT"}, {"code", "TEXT"}, {"date", "TEXT"}, {"seller", "TEXT"},
			{"buyer", "TEXT"}, {"amount", "INTEGER"}, {"currency", "TEXT"},
			{"amo_type", "INTEGER"}, {"tip", "TEXT"}, {"set_date", "TEXT"},
			{"update_time", "TEXT"}, {"inv_type", "INTEGER"}, {"finish_date", "TEXT"},
		}, 13},
		{"invoice_materials", []col{
			{"id", "TEXT"}, {"invoice_id", "TEXT"}, {"material_type", "TEXT"},
			{"filename", "TEXT"}, {"path", "TEXT"}, {"mime", "TEXT"},
			{"size", "INTEGER"}, {"sha256", "TEXT"}, {"uploaded_by", "TEXT"},
			{"created_at", "TEXT"}, {"deleted_at", "TEXT"},
		}, 11},
		{"export_tasks", []col{
			{"id", "TEXT"}, {"category", "INTEGER"}, {"status", "TEXT"},
			{"record_ids", "TEXT"}, {"total", "INTEGER"}, {"processed", "INTEGER"},
			{"file_name", "TEXT"}, {"error", "TEXT"}, {"created_by", "TEXT"},
			{"created_at", "TEXT"}, {"finished_at", "TEXT"},
		}, 11},
		{"id_seq", []col{
			{"day", "TEXT"}, {"last", "INTEGER"},
		}, 2},
	}
	for _, c := range cases {
		got := tableColumns(t, h, c.table)
		if !reflect.DeepEqual(got, c.want) {
			t.Fatalf("%s 列 = %+v，期望 %+v", c.table, got, c.want)
		}
		if len(got) != c.count {
			t.Fatalf("%s 列数 = %d，期望 %d", c.table, len(got), c.count)
		}
	}
}

func TestMigrate_CmtLogSchema(t *testing.T) {
	h := openMigrated(t, "cmt_log.db", "0003_")

	if got, want := tableNames(t, h), []string{"cmt_log"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("表清单 = %v，期望 %v", got, want)
	}
	want := []col{
		{"idx", "TEXT"}, {"time", "TEXT"}, {"id", "TEXT"},
		{"cmt_type", "INTEGER"}, {"target_type", "INTEGER"}, {"invoice_id", "TEXT"},
	}
	got := tableColumns(t, h, "cmt_log")
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("cmt_log 列 = %+v，期望 %+v", got, want)
	}
	if len(got) != 6 {
		t.Fatalf("cmt_log 列数 = %d，期望 6", len(got))
	}
}

// TestMigrate_Indexes 钉住 8 个索引：user 0、invoice 5、cmt_log 3。
func TestMigrate_Indexes(t *testing.T) {
	cases := []struct {
		db     string
		prefix string
		want   []string
	}{
		{"user.db", "0001_", nil},
		{"invoice.db", "0002_", []string{
			"idx_export_category", "idx_invoices_code", "idx_invoices_status",
			"idx_invoices_updated", "idx_materials_invoice",
		}},
		{"cmt_log.db", "0003_", []string{
			"idx_cmt_log_target", "idx_cmt_log_type", "idx_cmt_log_user",
		}},
	}
	total := 0
	for _, c := range cases {
		h := openMigrated(t, c.db, c.prefix)
		got := indexNames(t, h)
		if len(c.want) == 0 {
			if len(got) != 0 {
				t.Fatalf("%s 不应有索引，实际 %v", c.db, got)
			}
			continue
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Fatalf("%s 索引 = %v，期望 %v", c.db, got, c.want)
		}
		total += len(got)
	}
	if total != 8 {
		t.Fatalf("索引总数 = %d，期望 8", total)
	}
}

// TestMigrate_Checks 核对关键 CHECK 文本没有在迁移里被改掉或漏掉。
func TestMigrate_Checks(t *testing.T) {
	cases := []struct {
		db     string
		prefix string
		table  string
		want   []string
	}{
		{"user.db", "0001_", "users", []string{
			"CHECK (status IN (0,1))",
			"CHECK (ac_cmt IN (0,1))",
			"CHECK (ac_check IN (0,1))",
			"CHECK (ac_export IN (0,1))",
			"CHECK (ac_set IN (0,1))",
			"CHECK (ac_list IN (0,1))",
		}},
		{"invoice.db", "0002_", "invoices", []string{
			"CHECK (amount > 0)",
			"CHECK (amo_type IN (0,1))",
			"CHECK (inv_type IN (0,1,2,3))",
		}},
		{"invoice.db", "0002_", "invoice_materials", []string{
			"CHECK (material_type IN ('invoice','check','payment','usage'))",
			"CHECK (size > 0)",
		}},
	}
	for _, c := range cases {
		h := openMigrated(t, c.db, c.prefix)
		got := squash(createStatement(t, h, c.table))
		for _, w := range c.want {
			if !strings.Contains(got, squash(w)) {
				t.Fatalf("%s.%s 建表语句里找不到 %q\n实际: %s", c.db, c.table, w, got)
			}
		}
	}
}

// TestMigrate_IdSeqUpsert 验证取号语句可用：同日第二次取号应返回 2，
// 同时说明运行环境的 SQLite 支持 ON CONFLICT ... RETURNING（需 ≥ 3.35）。
func TestMigrate_IdSeqUpsert(t *testing.T) {
	h := openMigrated(t, "invoice.db", "0002_")

	const q = `INSERT INTO id_seq(day, last) VALUES(?, 1)
	           ON CONFLICT(day) DO UPDATE SET last = last + 1
	           RETURNING last`

	for want := 1; want <= 3; want++ {
		var got int
		if err := h.QueryRow(q, "20261210").Scan(&got); err != nil {
			t.Fatalf("第 %d 次取号失败: %v", want, err)
		}
		if got != want {
			t.Fatalf("第 %d 次取号 = %d，期望 %d", want, got, want)
		}
	}

	var last int
	if err := h.QueryRow(`SELECT last FROM id_seq WHERE day = ?`, "20261210").Scan(&last); err != nil {
		t.Fatalf("回查 id_seq 失败: %v", err)
	}
	if last != 3 {
		t.Fatalf("id_seq.last = %d，期望 3", last)
	}
}
