package db

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"
)

// openTest 在临时目录里打开三库，迁移目录沿用仓库里的 migrations。
func openTest(t *testing.T) *DB {
	t.Helper()
	d, err := Open(context.Background(), Config{
		Dir:           t.TempDir(),
		MigrationsDir: migrationsRoot(t),
		BusyTimeout:   5 * time.Second,
	})
	if err != nil {
		t.Fatalf("Open 失败: %v", err)
	}
	t.Cleanup(func() { _ = d.Close() })
	return d
}

// TestOpen_AttachesThreeDatabases 确认三库都挂上了，且顺序固定。
func TestOpen_AttachesThreeDatabases(t *testing.T) {
	d := openTest(t)

	got, err := d.Databases(context.Background())
	if err != nil {
		t.Fatalf("Databases 失败: %v", err)
	}
	want := []string{SchemaMain, SchemaInvoice, SchemaCmtLog}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("挂载的库 = %v，期望 %v", got, want)
	}
}

// TestOpen_Pragmas 确认 journal_mode 与 busy_timeout 按约定设上了。
func TestOpen_Pragmas(t *testing.T) {
	d := openTest(t)
	ctx := context.Background()

	for _, schema := range []string{SchemaMain, SchemaInvoice, SchemaCmtLog} {
		var mode string
		if err := d.SQL().QueryRowContext(ctx, "PRAGMA "+schema+".journal_mode").Scan(&mode); err != nil {
			t.Fatalf("读取 %s 的 journal_mode 失败: %v", schema, err)
		}
		if !strings.EqualFold(mode, "delete") {
			t.Fatalf("%s.journal_mode = %q，期望 delete", schema, mode)
		}
	}

	var busy int
	if err := d.SQL().QueryRowContext(ctx, "PRAGMA busy_timeout").Scan(&busy); err != nil {
		t.Fatalf("读取 busy_timeout 失败: %v", err)
	}
	if busy != 5000 {
		t.Fatalf("busy_timeout = %d，期望 5000", busy)
	}
}

// TestOpen_Idempotent 确认重复 Open 不会因为表已存在而失败。
func TestOpen_Idempotent(t *testing.T) {
	dir := t.TempDir()
	migrations := migrationsRoot(t)

	for i := 1; i <= 2; i++ {
		d, err := Open(context.Background(), Config{Dir: dir, MigrationsDir: migrations})
		if err != nil {
			t.Fatalf("第 %d 次 Open 失败: %v", i, err)
		}
		if err := d.Close(); err != nil {
			t.Fatalf("第 %d 次 Close 失败: %v", i, err)
		}
	}
}

// TestOpen_MigrationsRecordedOnce 确认每个库的迁移只登记一次。
func TestOpen_MigrationsRecordedOnce(t *testing.T) {
	dir := t.TempDir()
	migrations := migrationsRoot(t)
	for i := 0; i < 2; i++ {
		d, err := Open(context.Background(), Config{Dir: dir, MigrationsDir: migrations})
		if err != nil {
			t.Fatalf("Open 失败: %v", err)
		}
		if err := d.Close(); err != nil {
			t.Fatalf("Close 失败: %v", err)
		}
	}

	d, err := Open(context.Background(), Config{Dir: dir, MigrationsDir: migrations})
	if err != nil {
		t.Fatalf("Open 失败: %v", err)
	}
	defer func() { _ = d.Close() }()

	for _, schema := range []string{SchemaMain, SchemaInvoice, SchemaCmtLog} {
		var n int
		q := "SELECT count(*) FROM " + schema + ".schema_migrations"
		if err := d.SQL().QueryRowContext(context.Background(), q).Scan(&n); err != nil {
			t.Fatalf("查询 %s.schema_migrations 失败: %v", schema, err)
		}
		if n != 1 {
			t.Fatalf("%s 的迁移登记数 = %d，期望 1", schema, n)
		}
	}
}

// TestOpen_Health 确认深检查按契约返回三字段，且能反映库是否真可读。
func TestOpen_Health(t *testing.T) {
	d := openTest(t)
	ctx := context.Background()

	got, err := d.Health(ctx)
	if err != nil {
		t.Fatalf("Health 失败: %v", err)
	}
	if got.Status != "ok" || got.DB != "ok" {
		t.Fatalf("Health = %+v，期望 status=ok db=ok", got)
	}
	if got.Version == "" {
		t.Fatal("Version 为空，期望是已应用的迁移版本")
	}

	if _, err := d.SQL().ExecContext(ctx,
		`INSERT INTO main.users(id, pass_hash, name, created_at, updated_at)
		 VALUES('1000000001', 'h', 'admin', '20261211000000', '20261211000000')`); err != nil {
		t.Fatalf("插入用户失败: %v", err)
	}

	var n int64
	if err := d.SQL().QueryRowContext(ctx, `SELECT count(*) FROM main.users`).Scan(&n); err != nil {
		t.Fatalf("查询 users 失败: %v", err)
	}
	if n != 1 {
		t.Fatalf("users 行数 = %d，期望 1", n)
	}
}

// TestOpen_CrossDatabaseTransaction 确认三库能在同一个事务里一起写。
func TestOpen_CrossDatabaseTransaction(t *testing.T) {
	d := openTest(t)
	ctx := context.Background()

	tx, err := d.SQL().BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("开启事务失败: %v", err)
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO main.users(id, pass_hash, name, created_at, updated_at)
		 VALUES('1000000002', 'h', 'be1', '20261211000000', '20261211000000')`); err != nil {
		_ = tx.Rollback()
		t.Fatalf("写 users 失败: %v", err)
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO inv.invoices(id, code, date, seller, amount, amo_type, set_date, update_time)
		 VALUES('202612110001', 'C1', '20261211', 'S', 100, 1, '20261211000000', '20261211000000')`); err != nil {
		_ = tx.Rollback()
		t.Fatalf("写 invoices 失败: %v", err)
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO log.cmt_log(idx, time, id, cmt_type, target_type, invoice_id)
		 VALUES('2026121100000001', '20261211000000', '1000000002', 0, 0, '202612110001')`); err != nil {
		_ = tx.Rollback()
		t.Fatalf("写 cmt_log 失败: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("提交失败: %v", err)
	}

	for _, q := range []string{
		`SELECT count(*) FROM main.users`,
		`SELECT count(*) FROM inv.invoices`,
		`SELECT count(*) FROM log.cmt_log`,
	} {
		var n int64
		if err := d.SQL().QueryRowContext(ctx, q).Scan(&n); err != nil {
			t.Fatalf("查询 %q 失败: %v", q, err)
		}
		if n != 1 {
			t.Fatalf("%q 行数 = %d，期望 1", q, n)
		}
	}
}

// TestOpen_RequiresConfig 确认缺参数时明确报错，而不是静默建到当前目录。
func TestOpen_RequiresConfig(t *testing.T) {
	cases := []struct {
		name string
		cfg  Config
	}{
		{"缺数据目录", Config{MigrationsDir: "migrations"}},
		{"缺迁移目录", Config{Dir: t.TempDir()}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if _, err := Open(context.Background(), c.cfg); err == nil {
				t.Fatal("期望报错，实际成功")
			}
		})
	}
}
