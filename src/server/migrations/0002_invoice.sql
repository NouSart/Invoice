-- +goose Up
-- invoice.db：报销记录、取号器、材料、导出任务。
-- 字段与 design-v1.5 §5.5 逐列对应。

CREATE TABLE IF NOT EXISTS invoices (
  id           TEXT PRIMARY KEY,                    -- 系统 12 位唯一「发票号码」
  code         TEXT NOT NULL DEFAULT '',            -- 票面代码，可重复
  date         TEXT NOT NULL,                       -- YYYYMMDD（8 位）
  seller       TEXT NOT NULL,
  buyer        TEXT NOT NULL DEFAULT '',
  amount       INTEGER NOT NULL CHECK (amount > 0), -- 分
  currency     TEXT NOT NULL DEFAULT 'CNY',
  amo_type     INTEGER NOT NULL CHECK (amo_type IN (0,1)),
  tip          TEXT NOT NULL DEFAULT '',
  set_date     TEXT NOT NULL,                       -- 14 位
  update_time  TEXT NOT NULL,                       -- 14 位
  inv_type     INTEGER NOT NULL DEFAULT 0 CHECK (inv_type IN (0,1,2,3)),
  finish_date  TEXT                                 -- 14 位/空
);

CREATE INDEX IF NOT EXISTS idx_invoices_code    ON invoices(code);
CREATE INDEX IF NOT EXISTS idx_invoices_status  ON invoices(inv_type, date);
CREATE INDEX IF NOT EXISTS idx_invoices_updated ON invoices(update_time);

-- 取号器：当天已用序号。写入用 INSERT ... ON CONFLICT(day) DO UPDATE SET last=last+1 RETURNING last
CREATE TABLE IF NOT EXISTS id_seq (
  day  TEXT PRIMARY KEY,
  last INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS invoice_materials (
  id            TEXT PRIMARY KEY,               -- 32 位 hex，同时作文件名
  invoice_id    TEXT NOT NULL,
  material_type TEXT NOT NULL
                CHECK (material_type IN ('invoice','check','payment','usage')),
  filename      TEXT NOT NULL,
  path          TEXT NOT NULL,                  -- 相对 FILES_DIR
  mime          TEXT NOT NULL,
  size          INTEGER NOT NULL CHECK (size > 0),
  sha256        TEXT NOT NULL,
  uploaded_by   TEXT NOT NULL,
  created_at    TEXT NOT NULL,
  deleted_at    TEXT
);

CREATE INDEX IF NOT EXISTS idx_materials_invoice
  ON invoice_materials(invoice_id, material_type)
  WHERE deleted_at IS NULL;

CREATE TABLE IF NOT EXISTS export_tasks (
  id          TEXT PRIMARY KEY,
  category    INTEGER NOT NULL,              -- 0 未处理 / 1 已处理 / 2 已报销
  status      TEXT NOT NULL,                 -- pending/running/done/failed
  record_ids  TEXT NOT NULL,                 -- JSON 数组
  total       INTEGER NOT NULL DEFAULT 0,
  processed   INTEGER NOT NULL DEFAULT 0,
  file_name   TEXT,
  error       TEXT NOT NULL DEFAULT '',
  created_by  TEXT NOT NULL,
  created_at  TEXT NOT NULL,
  finished_at TEXT
);

CREATE INDEX IF NOT EXISTS idx_export_category ON export_tasks(category, status);

-- +goose Down
DROP TABLE IF EXISTS export_tasks;
DROP TABLE IF EXISTS invoice_materials;
DROP TABLE IF EXISTS id_seq;
DROP TABLE IF EXISTS invoices;
