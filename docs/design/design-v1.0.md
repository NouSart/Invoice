# 发票管理系统设计文档 v1.0

> **状态**：已按 Q1–Q11 收敛；Q12 与 6 个补充点待确认。  
> **上一版**：[design-v0.1.md](design-v0.1.md)（保留作对照）  
> **需求基线**：[baseline-v1.0.md](../requirements/baseline-v1.0.md)  
> **技术栈**：Go 后端 + TypeScript 前端 + SQLite（三个库文件）；BS 架构；Docker Compose 单应用容器。  
> **原则**：用户给的字段不擅自改名；新增字段/表必须标 `?` 并列入第 14 节。

---

## 0. 决策记录（Q1–Q11）

| 问题 | 你的决定 | 设计落点 |
| --- | --- | --- |
| Q1 范围 | 赞同建议：v2 覆盖旧需求 | 旧文档保留为业务规则基线；本设计是 v2 |
| Q2 权限 | 赞同建议 | 新增 `ac_export`；`ac_list` 只看自己；`ac_check`/`ac_set` 可看全部 |
| Q3 `ac_check` | **最后一个人工确认** | `ac_check` = 把“已处理”最终确认成“已报销”的权限 |
| Q4 状态 | **不需要**新增状态 | 仍只用未处理/已处理/已报销三类；不建审查状态、不建 `invoice_reviews` |
| Q5 `invoice.id` | 系统生成的 12 位 ID | `id` = 系统 ID；发票号码另存 `invoice_no`（见第 14 节 R2） |
| Q6 金额 | 必须 >0，保留两位小数 | `amount INTEGER` 存“分”；API 收十进制、显示两位小数（见 R5） |
| Q7 `owner_id` | **不要改** invoice 表 | 所有权从 `cmt_log` 首次 `cmt_type=0` 推导（见 R3） |
| Q8 材料 | 按建议 | 新增 `invoice_materials` + `data/uploads/...` |
| Q9 数据库 | **保留**三个 `.db` | `user.db` / `invoice.db` / `cmt_log.db`，SQLite + `ATTACH` |
| Q10 审计 | `cmt_type` 增加对应值 | 不建 `audit_log`；扩展 `cmt_type` 值（见第 6.6 节、R4） |
| Q11 密码 | 8–64 字符 | `pass_hash` 存 argon2id/bcrypt；HttpOnly Session + CSRF |
| Q12 前端/部署 | 待确认 | 暂按 React + Vite + TS + SQLite + Docker Compose（见 R1） |

---

## 1. 范围

### 1.1 本期要做

- 多用户登录；权限用开关位，不用固定角色组。
- 报销记录：新建、编辑、查看、删除（受状态限制）。
- 四类材料：发票、查验、支付记录、使用记录；上传/下载/删除/预览。
- 材料完整性自动判定：未处理 / 已处理 / 已报销。
- `ac_check` 最终人工确认：已处理 → 已报销。
- 历史记录：按权限查看、筛选、分页。
- 按类别导出 ZIP；`ac_export` 独立授权。
- 后台：用户、权限开关、操作日志（`cmt_log`）。
- Docker Compose 部署，数据/材料落宿主机目录。

### 1.2 不做

- 多级审批流、待审查/需补充/已退回状态（Q4 明确不需要）。
- OCR、税务平台自动查验、自动匹配支付记录。
- 复杂组织架构、跨部门隔离、SSO。
- 已报销撤销/反审批（旧文档明确不做；如要，走管理员线下流程）。
- 多币种汇率换算（只存原币金额 + 币种）。

---

## 2. 架构：模块化单体 + 三个 SQLite 文件

```text
Browser（React + TS）
   │ HTTPS / JSON + multipart
   ▼
Go API（一个进程，internal/<module>）
   ├─ auth        登录/会话/密码
   ├─ user        账号/权限开关
   ├─ invoice     发票记录
   ├─ material    材料上传/下载/校验
   ├─ workflow    完整性/状态机/最终确认
   ├─ history     历史查询
   ├─ export      ZIP
   ├─ admin       用户/权限
   └─ log         cmt_log 读写
   │
   ├─ data/db/user.db
   ├─ data/db/invoice.db
   ├─ data/db/cmt_log.db
   ├─ data/uploads/
   └─ data/exports/
```

**为什么不做多服务**：单团队、单部署、报销/材料/状态需要同一事务边界；拆服务会引入分布式事务和重复鉴权。模块边界按未来可拆服务设计，但现在一个二进制。

**为什么保留三个 `.db`**：按你的决定（Q9）。代价与对策见 §5.4。

---

## 3. 目录结构

```text
Invoice/
├─ README.md
├─ LICENSE
├─ go.mod
├─ go.sum
├─ Dockerfile
├─ docker-compose.yml
├─ .env.example
├─ .gitignore
├─ .gitattributes
├─ cmd/
│  └─ server/
│     └─ main.go                 # 只做 wiring
├─ internal/
│  ├─ config/
│  ├─ httpapi/
│  │  ├─ router.go
│  │  ├─ middleware.go           # 会话/权限/CSRF/日志
│  │  ├─ response.go
│  │  └─ health.go
│  ├─ auth/
│  │  ├─ password.go             # argon2id/bcrypt
│  │  ├─ session.go
│  │  └─ handler.go
│  ├─ user/
│  │  ├─ model.go
│  │  ├─ repo.go
│  │  ├─ service.go
│  │  └─ handler.go
│  ├─ invoice/
│  │  ├─ model.go
│  │  ├─ repo.go
│  │  ├─ service.go
│  │  └─ handler.go
│  ├─ material/
│  │  ├─ storage.go
│  │  ├─ validate.go
│  │  ├─ repo.go
│  │  └─ handler.go
│  ├─ workflow/
│  │  ├─ completeness.go
│  │  ├─ state.go
│  │  ├─ rules.go
│  │  └─ service.go
│  ├─ history/
│  │  ├─ query.go
│  │  └─ handler.go
│  ├─ export/
│  │  ├─ zip.go
│  │  └─ handler.go
│  ├─ admin/
│  │  ├─ service.go
│  │  └─ handler.go
│  ├─ log/
│  │  ├─ cmtlog.go
│  │  └─ repo.go
│  ├─ db/
│  │  ├─ open.go                 # ATTACH 三个库
│  │  └─ migrate.go
│  └─ platform/
│     ├─ id.go                   # 12 位系统 ID / 14 位日志 index
│     └─ clock.go
├─ migrations/
│  ├─ 0001_user.sql
│  ├─ 0002_invoice.sql
│  └─ 0003_cmt_log.sql
├─ web/
│  ├─ package.json
│  ├─ vite.config.ts
│  ├─ tsconfig.json
│  ├─ index.html
│  ├─ src/
│  │  ├─ main.tsx
│  │  ├─ routes.tsx
│  │  ├─ api/                    # client/auth/invoices/materials/exports/admin
│  │  ├─ auth/                   # context/guard
│  │  ├─ pages/                  # Login/Home/ReimburseWizard/Detail/History/Export/Admin
│  │  ├─ components/             # Layout/PermissionMenu/StatusBadge/MissingList/Upload
│  │  └─ styles/
│  └─ tests/
├─ docs/
│  ├─ design-v0.1.md
│  └─ design-v1.0.md
├─ data/                         # gitignored
│  ├─ db/
│  │  ├─ user.db
│  │  ├─ invoice.db
│  │  └─ cmt_log.db
│  ├─ uploads/
│  └─ exports/
└─ logs/                         # gitignored
```

**目录规则**：

1. `internal/<module>` 按业务模块分，不按 `controllers/services/models` 层分。
2. `cmd/server` 只做 wiring；业务在 `internal`。
3. `web` 与 Go 平级；不塞进 `internal`。
4. `migrations` 独立；三个库各自一份。
5. `data/` 不入库；`data/uploads` 是唯一材料目录。
6. 模块之间只通过 service 接口调用，不直接读对方表。

---

## 4. 数据库设计

> 连接方式：启动时 `ATTACH` 三个文件，逻辑上像一个库；物理上三个文件。  
> 事务模式见 §4.4。

### 4.1 `user.db`

```sql
CREATE TABLE users (
  id            TEXT PRIMARY KEY,              -- 10 位数字，按字符串存
  pass_hash     TEXT NOT NULL,                 -- argon2id/bcrypt；不存明文
  name          TEXT NOT NULL DEFAULT '',      -- ? 后台显示用
  status        INTEGER NOT NULL DEFAULT 1     -- ? 1 正常 / 0 禁用
                CHECK (status IN (0,1)),
  ac_cmt        INTEGER NOT NULL DEFAULT 0 CHECK (ac_cmt IN (0,1)),
  ac_check      INTEGER NOT NULL DEFAULT 0 CHECK (ac_check IN (0,1)),
  ac_export     INTEGER NOT NULL DEFAULT 0 CHECK (ac_export IN (0,1)),
  ac_set        INTEGER NOT NULL DEFAULT 0 CHECK (ac_set IN (0,1)),
  ac_list       INTEGER NOT NULL DEFAULT 0 CHECK (ac_list IN (0,1)),
  created_at    TEXT NOT NULL,
  updated_at    TEXT NOT NULL,
  last_login_at TEXT
);
```

说明：

- `pass` 改名为 `pass_hash`；密码 8–64 字符，哈希后存。
- `ac_export` 是 Q2 新增。
- `name` / `status` / 时间字段是后台管理建议项（R6）。
- `id` 用 `TEXT`，避免前导 0 丢失。

### 4.2 `invoice.db`

```sql
CREATE TABLE invoices (
  id           TEXT PRIMARY KEY,               -- 系统 12 位 ID（Q5）
  invoice_no   TEXT NOT NULL,                  -- ? 发票号码（Q5 补充，见 R2）
  code         TEXT NOT NULL DEFAULT '',       -- 发票代码
  date         TEXT NOT NULL,                  -- YYYYMMDD
  seller       TEXT NOT NULL,
  buyer        TEXT NOT NULL DEFAULT '',
  amount       INTEGER NOT NULL                -- 单位：分（Q6/R5）
               CHECK (amount > 0),
  currency     TEXT NOT NULL DEFAULT 'CNY',    -- ISO 4217
  amo_type     INTEGER NOT NULL                -- 0 非实物 / 1 实物
               CHECK (amo_type IN (0,1)),
  tip          TEXT NOT NULL DEFAULT '',
  set_date     TEXT NOT NULL,                  -- YYYYMMDDHHMM[SS]
  update_time  TEXT NOT NULL,
  inv_type     INTEGER NOT NULL DEFAULT 0      -- 0 未处理 / 1 已处理 / 2 已报销
               CHECK (inv_type IN (0,1,2)),
  finish_date  TEXT                            -- 报销时间；未报销为 NULL
);

CREATE UNIQUE INDEX idx_invoices_no ON invoices(code, invoice_no);
CREATE INDEX idx_invoices_status ON invoices(inv_type, date);
CREATE INDEX idx_invoices_updated ON invoices(update_time);
```

说明：

- **没有 `owner_id`**（Q7）。所有权从 `cmt_log` 推导，见 §4.5。
- `invoice_no` 是否新增见 R2；如果最终不加，重复校验和列表展示都会缺字段。
- `amount` 存“分”，`123.45` → `12345`；API 层做十进制与分的转换。
- `amo_type` / `inv_type` 保留你的字段名；文档里把它们当 `expense_type` / `status` 用。

### 4.3 材料表

```sql
CREATE TABLE invoice_materials (
  id            TEXT PRIMARY KEY,
  invoice_id    TEXT NOT NULL,
  material_type TEXT NOT NULL
                CHECK (material_type IN ('invoice','check','payment','usage')),
  filename      TEXT NOT NULL,                 -- 原文件名
  path          TEXT NOT NULL,                 -- 相对 data/uploads 的路径
  mime          TEXT NOT NULL,
  size          INTEGER NOT NULL CHECK (size > 0),
  sha256        TEXT NOT NULL,
  uploaded_by   TEXT NOT NULL,
  created_at    TEXT NOT NULL,
  deleted_at    TEXT
);

CREATE INDEX idx_materials_invoice
  ON invoice_materials(invoice_id, material_type)
  WHERE deleted_at IS NULL;
```

说明：

- 每类材料允许多份；`deleted_at` 软删除。
- 文件路径规则：`data/uploads/<invoice_id>/<material_type>/<uuid>_<safe_filename>`。
- `sha256` 用于完整性/去重/导出前校验。

### 4.4 `cmt_log.db`

```sql
CREATE TABLE cmt_log (
  idx        TEXT PRIMARY KEY,                 -- 14 位：YYYYMMDDHHMMSS + 2 位序号
  time       TEXT NOT NULL,                    -- 14 位：YYYYMMDDHHMMSS
  id         TEXT NOT NULL,                    -- 操作者 user id
  cmt_type   INTEGER NOT NULL,                 -- 见 §4.6
  invoice_id TEXT NOT NULL                     -- 业务对象；非发票动作见 §4.6
);

CREATE INDEX idx_cmt_log_invoice ON cmt_log(invoice_id, time);
CREATE INDEX idx_cmt_log_user    ON cmt_log(id, time);
CREATE INDEX idx_cmt_log_type    ON cmt_log(cmt_type, time);
```

### 4.5 所有权推导（Q7）

`invoices` 没有 `owner_id`，所以：

- **owner** = `cmt_log` 中该 `invoice_id` 最早一条 `cmt_type=0`（创建）的 `id`。
- **我的记录** = `cmt_log` 中 `id=当前用户 AND cmt_type=0` 的 `invoice_id` 集合。
- 创建发票时，**必须在同一事务里**插入 `invoices` 和 `cmt_log(0)`；否则所有权不明。
- 如果发现没有创建日志的发票：列表标记为“孤儿”，仅 `ac_set` 可见，后台修复。

**代价（必须知道）**：

1. 列表/历史要跨库查询 `cmt_log`，不能只查 `invoices`。
2. 创建事务跨两个库文件；必须用 §4.6 的 SQLite 事务模式。
3. 如果日志被删/写失败，所有权就丢了。**这是不加 `owner_id` 的直接代价。**
4. 如果你改主意，加一列 `owner_id TEXT NOT NULL` 是最省事的修复（R3）。

### 4.6 三个 SQLite 文件的事务与备份

**跨库事务**：

- 启动时 `ATTACH DATABASE 'data/db/user.db' AS userdb;` 等。
- 三个库统一 `PRAGMA journal_mode=DELETE;`（**不要 WAL**）。SQLite 的多库原子提交依赖 rollback journal；WAL 下跨库原子性不保证。
- `PRAGMA busy_timeout=5000;`；写连接串行化（`SetMaxOpenConns(1)` 或应用层写锁）。
- 外键只在单库内生效；跨库没有 FK，靠应用层校验。

**备份**：

- 停写（或停应用）→ 复制 `data/db/*.db` + `data/uploads/` + `data/exports/`。
- 不要只备份 `invoice.db`；所有权在 `cmt_log.db`，材料在 `uploads/`。
- 恢复后跑一次一致性检查：每条 invoice 有创建日志、每条材料文件存在、`size/sha256` 匹配。

### 4.7 `cmt_type` 扩展（Q10）

不建 `audit_log`，用 `cmt_log` 记录：

| 值 | 含义 | `invoice_id` 列放什么 |
| --- | --- | --- |
| 0 | 创建发票 | 发票 id |
| 1 | 更新发票 | 发票 id |
| 2 | 撤回申请 | 发票 id |
| 3 | 提交/重新提交 | 发票 id |
| 4 | 最终确认（`ac_check`，已处理→已报销） | 发票 id |
| 5 | 导出 | `export:<时间戳>` 或空 |
| 6 | 权限变更 | `user:<目标用户 id>` |
| 7 | 登录失败（可选） | 空 |

说明：

- `id` 列 = 操作者；`time` = 14 位。
- 非发票动作复用 `invoice_id` 列是“只加值不加列”的妥协；如果你允许加 `target_type`/`target_id`，会更干净（R4）。
- `idx` 14 位（秒 + 2 位序号）在 >99 条/秒会冲突；代码必须在冲突时重试/等到下一秒。若允许，建议改 17 位（毫秒 + 3 位）。

---

## 5. 权限模型

### 5.1 五个开关

| 字段 | 含义 | 普通用户默认 |
| --- | --- | --- |
| `ac_cmt` | 可提交/编辑自己的报销、上传材料 | 1 |
| `ac_check` | 可做**最终人工确认**（已处理→已报销）；可看全部 | 0 |
| `ac_export` | 可导出 ZIP | 0 |
| `ac_set` | 可进后台管理 | 0 |
| `ac_list` | 可查看自己的历史 | 1 |

### 5.2 权限矩阵

| 操作 | ac_cmt | ac_check | ac_export | ac_set | ac_list |
| --- | --- | --- | --- | --- | --- |
| 登录 | ✓ | ✓ | ✓ | ✓ | ✓ |
| 新建/编辑自己的报销 | ✓ | | | | |
| 上传/删除自己的材料 | ✓ | | | | |
| 查看自己的记录 | ✓ | | | | ✓ |
| 查看全部记录 | | ✓ | | ✓ | |
| 最终确认（标记已报销） | | ✓ | | | |
| 导出 ZIP | | | ✓ | | |
| 用户/权限管理 | | | | ✓ | |
| 查看操作日志 | | | | ✓ | |

### 5.3 服务端强制

- 每个路由挂 `RequirePermission("ac_cmt")` 等中间件。
- `GET /api/me` 返回 `{user, permissions}`；前端只用来隐藏菜单。
- 直接调接口必须 403；前端隐藏不是权限。
- 每次权限变更写 `cmt_log(6)`。

### 5.4 `ac_check` 的语义（Q3/Q4）

按你的回答：

- `ac_check` = **最后一个人工确认**：把“已处理”确认成“已报销”。
- 不新增“待审查/需补充/已退回”状态（Q4）。
- 提交者如果没有 `ac_check`，不能自己确认；必须由有 `ac_check` 的人确认。
- 有 `ac_check` 的人可以看全部记录；不要求是提交者本人。

流程：

```text
未处理 --四类材料齐全--> 已处理 --ac_check 最终确认--> 已报销
```

**请确认**：这是否就是你要的“最后一个人工确认”？如果你希望提交者本人也能确认（即 `ac_cmt` 也允许确认自己的），告诉我，矩阵改一行即可。

---

## 6. 业务流程

### 6.1 登录

```text
POST /api/auth/login {id, pass}
  → users.status=1
  → 校验 pass_hash
  → 建 HttpOnly Session Cookie
  → 返回 {user, permissions}
```

### 6.2 报销向导

```text
1. 新建/打开记录（ac_cmt）
2. 填发票字段（id 系统生成；invoice_no/code/date/seller/buyer/amount/currency/amo_type/tip）
3. 上传四类材料（invoice/check/payment/usage）
4. 服务端重算完整性
5. 返回最终页：
   - 完整：显示“已处理”
   - 缺失：列出缺失项 + 增补入口
6. 两种情况都返回最终页，内容不同
```

### 6.3 完整性判定

| 费用类型 | 发票 | 查验 | 支付 | 使用 | 结果 |
| --- | --- | --- | --- | --- | --- |
| 实物类 `amo_type=1` | 必需 | 必需 | 必需 | 必需 | 已处理 |
| 非实物类 `amo_type=0` | 必需 | 必需 | 必需 | 不要求 | 已处理 |

判定只看 `invoice_materials`（`deleted_at IS NULL`、`size>0`、文件可读），不看字段是否为空。

### 6.4 最终确认/报销

```text
POST /api/invoices/{id}/confirm
  权限：ac_check
  前置：inv_type=1（已处理）
  动作：再次校验材料 → inv_type=2、finish_date=now
  日志：cmt_log(4)
  失败：材料不全 → 400，状态不变
```

已报销只读：不可编辑、不可删材料、不可撤销（旧文档约定）。

### 6.5 撤回

`cmt_type=2` 表示撤回申请。按旧文档：

- 只允许在未报销前撤回；已报销不允许撤回。
- 撤回后状态回到未处理/已处理由材料完整性重算。
- 具体是否允许“已处理”撤回，需要你确认（可默认允许未报销前撤回）。

### 6.6 历史

```text
GET /api/history?status=0|1|2&from=&to=&q=&page=&size=
  → ac_list：自己的（cmt_log 创建记录）
  → ac_check/ac_set：全部
  → 分页返回列表 + 总数
```

### 6.7 导出

```text
POST /api/exports {category: 0|1|2}
  → ac_export
  → 生成 ZIP（同步；小团队数据量可接受）
  → 返回文件流；或先写 data/exports 再下载
```

导出内容按旧需求 §6.4。若数据量大导致 HTTP 超时，再加异步任务表（当前不加，避免多一张表）。

### 6.8 后台

- 用户列表 / 新建用户 / 禁用。
- 权限开关（`ac_*`）。
- 查看 `cmt_log`（按人/类型/时间筛选）。
- 所有修改写 `cmt_log`。

---

## 7. API 草案

| 方法 | 路径 | 权限 | 说明 |
| --- | --- | --- | --- |
| POST | `/api/auth/login` | - | 登录 |
| POST | `/api/auth/logout` | 登录 | 退出 |
| GET | `/api/me` | 登录 | 当前用户 + 权限 |
| GET | `/api/invoices` | 登录 | 列表；按权限过滤 |
| POST | `/api/invoices` | `ac_cmt` | 新建（系统生成 12 位 id） |
| GET | `/api/invoices/{id}` | owner / `ac_check` / `ac_set` | 详情 + 缺失项 |
| PATCH | `/api/invoices/{id}` | owner + `ac_cmt` | 编辑 |
| DELETE | `/api/invoices/{id}` | owner + `ac_cmt` | 删除（未报销） |
| POST | `/api/invoices/{id}/materials` | owner + `ac_cmt` | 上传（multipart） |
| DELETE | `/api/invoices/{id}/materials/{mid}` | owner + `ac_cmt` | 删除材料 |
| GET | `/api/materials/{mid}` | owner / `ac_check` / `ac_set` | 下载 |
| POST | `/api/invoices/{id}/submit` | owner + `ac_cmt` | 提交/重算 |
| POST | `/api/invoices/{id}/confirm` | `ac_check` | 最终确认 → 已报销 |
| POST | `/api/invoices/{id}/withdraw` | owner + `ac_cmt` | 撤回 |
| GET | `/api/history` | `ac_list`/`ac_check`/`ac_set` | 历史 |
| POST | `/api/exports` | `ac_export` | 导出 ZIP |
| GET | `/api/admin/users` | `ac_set` | 用户列表 |
| PATCH | `/api/admin/users/{id}/permissions` | `ac_set` | 权限开关 |
| GET | `/api/admin/logs` | `ac_set` | 操作日志 |

统一错误：

```json
{ "code": "MISSING_MATERIAL", "message": "缺少查验材料", "details": { "fields": ["check"] } }
```

---

## 8. 文件存储

### 8.1 路径

```text
data/uploads/<invoice_id>/<material_type>/<uuid>_<safe_filename>
data/exports/<timestamp>_<category>.zip
```

- `invoice_id`：只允许 `[A-Za-z0-9_-]`。
- `safe_filename`：去 `..`、路径分隔符、控制字符。
- DB 存相对路径，不存绝对路径。

### 8.2 上传

1. 大小上限默认 50MB（可配置）。
2. 扩展名：PDF/OFD/JPG/JPEG/PNG。
3. 读 magic bytes 校验类型，不只看扩展名。
4. 临时文件 → `fsync` → 原子 rename。
5. 算 `sha256`，写 `invoice_materials`。
6. 失败清理临时文件；空文件不计为已提供。

### 8.3 下载

- 走鉴权 handler，不静态暴露 `data/`。
- 校验 owner / `ac_check` / `ac_set`。
- `Content-Disposition: attachment; filename*=UTF-8''...`。

### 8.4 导出

- 逐文件写 ZIP，不把全部文件读进内存。
- 任一材料读失败 → 整个导出失败，不生成“成功”的不完整包。
- 导出类别以点击时状态为准；不跨类别混入。

---

## 9. 前端

### 9.1 路由

```text
/login
/                       Home（按权限显示卡片）
/reimburse/new          新建
/reimburse/:id          详情/编辑
/reimburse/:id/materials 材料
/history                历史（未处理/已处理/已报销）
/export                 导出（ac_export）
/admin/users            用户（ac_set）
/admin/logs             日志（ac_set）
```

### 9.2 权限菜单

- 登录后 `GET /api/me`，权限放 AuthContext。
- 菜单/按钮按权限隐藏；路由加 `<RequirePermission>`。
- 403 页面；不靠前端隐藏做安全。

### 9.3 最终页

- 完整：绿色“材料完整，已处理”；有 `ac_check` 显示“最终确认”。
- 缺失：黄色/红色“缺少 N 项”，逐项列出 + “去补充”。
- 两种情况同一个 `Result` 组件，用 `issues` 区分。

---

## 10. 安全

| 项 | 做法 |
| --- | --- |
| 密码 | argon2id/bcrypt；`pass_hash`；8–64 字符；登录限速 |
| 会话 | HttpOnly + Secure + SameSite=Lax Cookie；CSRF token |
| 授权 | 每个接口服务端校验；owner/权限双重检查；防 IDOR |
| 上传 | 大小/扩展名/MIME/magic bytes；路径穿越；禁止可执行文件 |
| SQL | 预处理语句；不拼字符串 |
| 日志 | 不记录密码、材料内容；发票号可掩码 |
| 部署 | 内网默认；公网必须 HTTPS + 限流 |

---

## 11. 部署

```yaml
services:
  app:
    build: .
    ports: ["8080:8080"]
    environment:
      APP_PORT: "8080"
      DB_DIR: "/data/db"
      UPLOAD_DIR: "/data/uploads"
      EXPORT_DIR: "/data/exports"
      SESSION_SECRET: "${SESSION_SECRET}"
      MAX_UPLOAD_MB: "50"
    volumes:
      - ./data/db:/data/db
      - ./data/uploads:/data/uploads
      - ./data/exports:/data/exports
```

- SQLite 三个文件都在 `/data/db`；容器重启/重建不丢。
- `GET /healthz` 检查三个库可打开、目录可写。
- 备份：停写 → 复制 `data/db` + `data/uploads` + `data/exports`。
- 恢复后跑一致性检查（创建日志、文件存在、sha256）。

---

## 12. 测试与验收

### 12.1 权限矩阵

每个接口 × 每个权限位：有权限 2xx，无权限 403。  
重点：`ac_list` 不能看别人的记录；`ac_export` 不能导出未授权类别；`ac_set` 才能改权限；`ac_check` 才能最终确认。

### 12.2 状态

- 新建 → 未处理；补齐四类 → 已处理；删材料 → 未处理；`ac_check` 确认 → 已报销。
- 已报销只读；不能删材料/编辑。
- 并发：确认 vs 删材料，不能出现“材料不全但已报销”。

### 12.3 材料

- 空文件、超大、伪造扩展名、路径穿越、同名、多份、损坏。
- 上传失败不改状态；删除最后一份必需材料回退未处理。

### 12.4 导出

- 三类 ZIP 内容符合旧需求 §6.4；不完整包不返回成功；分页不影响数量。

### 12.5 E2E

登录 → 新建 → 上传 → 已处理 → `ac_check` 确认 → 历史 → 导出。

---

## 13. 实施顺序

1. 骨架：Go + router + 三个库 + migrations + `/healthz`；前端 Vite + 登录页。
2. 用户/权限：users、登录、`/api/me`、权限中间件、后台用户页。
3. 发票 CRUD + `invoice_no` + 所有权推导。
4. 材料上传/下载/删除 + 完整性 + 最终页。
5. 状态：`ac_check` 最终确认、回退、并发校验。
6. 历史：筛选/分页/权限过滤。
7. 导出：ZIP。
8. 后台日志 + Docker Compose + 备份文档。

---

## 14. 待确认（6 个）

### R1. `docs/文档.md` 里没有 Python/Go 技术方案

**事实**：我按 UTF-8 读 `docs/文档.md`，它是《发票管理系统需求文档》的副本（7433 字），没有 Python、Go、目录、框架内容。  
**问题**：你说的“按文档.md 内方式把 py 改成 go”具体指哪一段？是不是另一个文件/另一个项目？  
**影响**：Q12 前端/部署方案。确认前，我暂按 React + Vite + TS + SQLite + Docker Compose 设计。

### R2. `invoice_no`（发票号码）字段

**事实**：你给的 `invoice` 字段只有 `code(发票代码)`，没有 `invoice_no(发票号码)`；Q5 说“发票号码已经有了”。  
**建议**：新增 `invoice_no TEXT NOT NULL`，唯一索引 `(code, invoice_no)`；`id` 用 12 位系统 ID。  
**问题**：可以加吗？如果“已经有了”指别的地方，请指出。

### R3. Q7 不改 invoice 表，所有权怎么定？

**建议**：owner = `cmt_log` 最早 `cmt_type=0` 的 `id`。  
**代价**：跨库查询、创建必须同事务、日志丢了所有权就丢了。  
**问题**：接受这个推导吗？还是允许只加一列 `owner_id`（最省事）？

### R4. Q10 只加 `cmt_type` 值，非发票动作的目标怎么记？

**事实**：`cmt_log` 只有 `invoice_id` 一列。  
**建议**：`invoice_id` 复用为 `user:<id>` / `export:<时间戳>` / 空；`cmt_type` 增加 3–7。  
**问题**：接受前缀编码吗？还是允许加 `target_type`/`target_id` 两列（更干净）？

### R5. Q6 金额单位

**建议**：`amount INTEGER` 存“分”，前端显示两位小数；API 收 `123.45` 转 `12345`。  
**问题**：可以吗？还是要 `NUMERIC(18,2)` 直接存 `123.45`？

### R6. Q3 确认语义 + 用户表补充字段

**确认**：`ac_check` = 最终人工确认（已处理→已报销）；提交者没有 `ac_check` 就不能自己确认。对吗？  
**补充**：`users` 目前只有 id/pass/5 个开关；后台需要 `name`、`status`、`created_at`、`updated_at`。可以加吗？

---

## 15. 下一步

1. 你回答 R1–R6（R1/R2 最关键）。
2. 我把 v1.0 的 `?` 去掉，输出：
   - `migrations/0001~0003` 最终 DDL；
   - OpenAPI 3.0；
   - 目录树 + `docker-compose.yml` + `Dockerfile`；
   - 第一版纵向切片任务清单。
3. 先做“登录 → 新建发票 → 上传四类材料 → 完整性 → 最终页”；这条跑通再加最终确认/导出/后台。
