package db

import (
	"context"
	"testing"
)

// TestSeedAdmin_CreatesOnce 确认第一次建账号、第二次不再建。
func TestSeedAdmin_CreatesOnce(t *testing.T) {
	d := openTest(t)
	ctx := context.Background()

	created, err := d.SeedAdmin(ctx, "1000000001", "管理员", "hash-placeholder")
	if err != nil {
		t.Fatalf("SeedAdmin 失败: %v", err)
	}
	if !created {
		t.Fatal("空库首次 seed 应当创建账号")
	}

	created, err = d.SeedAdmin(ctx, "1000000002", "另一个", "hash-placeholder")
	if err != nil {
		t.Fatalf("SeedAdmin 失败: %v", err)
	}
	if created {
		t.Fatal("已有用户时不该再创建")
	}

	var n int64
	if err := d.SQL().QueryRowContext(ctx, `SELECT count(*) FROM main.users`).Scan(&n); err != nil {
		t.Fatalf("查询用户数失败: %v", err)
	}
	if n != 1 {
		t.Fatalf("用户数 = %d，期望 1", n)
	}
}

// TestSeedAdmin_Permissions 确认管理员拿到全部 5 个开关且状态为启用。
func TestSeedAdmin_Permissions(t *testing.T) {
	d := openTest(t)
	ctx := context.Background()

	if _, err := d.SeedAdmin(ctx, "1000000001", "管理员", "h"); err != nil {
		t.Fatalf("SeedAdmin 失败: %v", err)
	}

	var status, cmt, chk, exp, set, list int
	err := d.SQL().QueryRowContext(ctx, `
		SELECT status, ac_cmt, ac_check, ac_export, ac_set, ac_list
		FROM main.users WHERE id = ?`, "1000000001").
		Scan(&status, &cmt, &chk, &exp, &set, &list)
	if err != nil {
		t.Fatalf("查询管理员失败: %v", err)
	}
	if status != 1 {
		t.Fatalf("status = %d，期望 1", status)
	}
	if cmt+chk+exp+set+list != 5 {
		t.Fatalf("权限开关 = %d/5，期望全开", cmt+chk+exp+set+list)
	}
}

// TestSeedAdmin_RequiresArgs 确认缺参数时报错而不是建出半条记录。
func TestSeedAdmin_RequiresArgs(t *testing.T) {
	d := openTest(t)
	ctx := context.Background()

	cases := []struct{ id, name, hash string }{
		{"", "n", "h"},
		{"1000000001", "", "h"},
		{"1000000001", "n", ""},
	}
	for _, c := range cases {
		if _, err := d.SeedAdmin(ctx, c.id, c.name, c.hash); err == nil {
			t.Fatalf("参数 %+v 应当报错", c)
		}
	}

	var n int64
	if err := d.SQL().QueryRowContext(ctx, `SELECT count(*) FROM main.users`).Scan(&n); err != nil {
		t.Fatalf("查询用户数失败: %v", err)
	}
	if n != 0 {
		t.Fatalf("用户数 = %d，期望 0（不该建出半条记录）", n)
	}
}
