-- +goose Up
-- users 表（user.db）。字段与 design-v1.5 §5.5 逐列对应。
-- 用 IF NOT EXISTS 保证迁移可重复执行。

CREATE TABLE IF NOT EXISTS users (
  id            TEXT PRIMARY KEY,              -- 10 位数字，系统生成
  pass_hash     TEXT NOT NULL,                 -- argon2id（m=64MiB, t=3, p=2）
  name          TEXT NOT NULL DEFAULT '',
  status        INTEGER NOT NULL DEFAULT 1 CHECK (status IN (0,1)),
  ac_cmt        INTEGER NOT NULL DEFAULT 0 CHECK (ac_cmt IN (0,1)),
  ac_check      INTEGER NOT NULL DEFAULT 0 CHECK (ac_check IN (0,1)),
  ac_export     INTEGER NOT NULL DEFAULT 0 CHECK (ac_export IN (0,1)),
  ac_set        INTEGER NOT NULL DEFAULT 0 CHECK (ac_set IN (0,1)),
  ac_list       INTEGER NOT NULL DEFAULT 0 CHECK (ac_list IN (0,1)),
  created_at    TEXT NOT NULL,
  updated_at    TEXT NOT NULL,
  last_login_at TEXT
);

-- +goose Down
DROP TABLE IF EXISTS users;
