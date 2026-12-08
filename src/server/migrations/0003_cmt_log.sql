-- +goose Up
-- cmt_log.db：操作日志。字段与 design-v1.5 §5.5 逐列对应。
-- 注意：列名 invoice_id 语义是「目标 id」（D6），Go 侧映射为 CmtLog.TargetID。

CREATE TABLE IF NOT EXISTS cmt_log (
  idx          TEXT PRIMARY KEY,            -- 14 位：YYYYMMDDHHMMSS + 2 位序号
  time         TEXT NOT NULL,               -- 14 位
  id           TEXT NOT NULL,               -- 操作者 users.id
  cmt_type     INTEGER NOT NULL,            -- 0 创建 / 1 更新 / 2 撤回 / 3 提交 / 4 确认 / 5 导出 / 6 权限 / 7 登录失败 / 8 删除 / 9 启停 / 10 新建用户
  target_type  INTEGER NOT NULL DEFAULT 0,  -- 0 发票 / 1 用户 / 2 导出 / 3 登录 / 4 系统
  invoice_id   TEXT NOT NULL DEFAULT ''     -- 目标 id
);

CREATE INDEX IF NOT EXISTS idx_cmt_log_target ON cmt_log(target_type, invoice_id, time);
CREATE INDEX IF NOT EXISTS idx_cmt_log_user   ON cmt_log(id, time);
CREATE INDEX IF NOT EXISTS idx_cmt_log_type   ON cmt_log(cmt_type, time);

-- +goose Down
DROP TABLE IF EXISTS cmt_log;
