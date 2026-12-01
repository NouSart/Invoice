# 发票管理系统设计文档 v0.1（草案）

> **状态**：草案。第 14 节的 12 个问题确认后升 v1.0。  
> **关联**：[baseline-v1.0.md](../requirements/baseline-v1.0.md)  
> **技术栈**：Go 后端 + TypeScript 前端 + SQL 数据库；BS 架构；Docker Compose 部署。  
> **原则**：先定边界与数据，再写接口与页面；未确认的字段/表一律标 `?`，不静默加入。

---

## 0. 先读这一页：已定 / 待确认

| 事项 | 状态 | 说明 |
| --- | --- | --- |
| BS 架构、Go + TS + SQL | 已定 | 你的选择 |
| 权限用开关位，不用固定角色组 | 已定 | `ac_*` 布尔字段 |
| 五类权限：报销 / 审查 / 导出 / 后台 / 历史 | 已定 | schema 目前只有 4 个，缺 `ac_export`（见 Q2） |
| 三张库：`user.db` / `invoice.db` / `cmt_log.db` | 待确认 | 三文件 SQLite vs 一个 PostgreSQL（见 Q9） |
| 审查是“审批”还是“查验” | 待确认 | 决定状态机（见 Q3/Q4） |
| 发票 `id` 是系统 ID 还是发票号码 | 待确认 | 两者语义冲突（见 Q5） |
| 金额单位 | 待确认 | 元 / 分（见 Q6） |
| 材料表 | 待补 | 旧需求要上传四类材料，schema 没有表（见 Q8） |
| 缺失标记 | 待补 | 字段置空 vs `invoice_issues` 表（见 Q9） |
| 审计范围 | 待补 | `cmt_log` 只覆盖提交动作（见 Q10） |

---

## 1. 范围与和旧需求文档的关系

### 1.1 本期要做的

- 用户登录、权限开关、按权限展示菜单。
- 报销记录的新建、编辑、查看、删除（受状态限制）。
- 四类材料上传/下载/删除：发票、查验、支付记录、使用记录。
- 材料完整性自动判定：未处理 / 已处理 / 已报销。
- 审查（`ac_check`）：查看、核对、通过/退回（具体语义待确认）。
- 历史记录：按权限查看、筛选、分页。
- 按类别导出 ZIP；导出权限独立。
- 后台管理：用户、权限开关、审计日志。
- Docker Compose 部署，数据与材料落宿主机目录。

### 1.2 与旧需求文档的差异

| 项 | 旧需求文档 | 你的新规划 | 处理 |
| --- | --- | --- | --- |
| 用户 | 单用户 / 小团队，无复杂权限 | 多用户 + 权限开关 | 需确认是否 v2 覆盖（Q1） |
| 审查 | 明确列为非本期 | 审查报销 + 工单流转 | 需确认审查语义（Q3） |
| 导出 | 按类导出 ZIP | 新增“导出材料”权限 | 增加 `ac_export`（Q2） |
| 数据 | 未指定 | 三张 `.db` | 需确认 SQLite / PostgreSQL（Q9） |
| 状态 | 未处理 / 已处理 / 已报销 | 可能增加审查状态 | 需确认状态机（Q4） |

**结论**：旧文档仍然是“业务规则基线”（材料完整性、三类状态、导出内容），新规划是“多用户 + 权限 + 审查”的扩展。两者冲突的地方以 Q1 的答案为准。

---

## 2. 架构结论：模块化单体，不是微服务

```text
浏览器（React/Vue + TS）
        │  HTTPS / JSON + multipart
        ▼
Go API（一个进程）
  ├─ auth        登录 / 会话 / 密码
  ├─ user        账号 / 权限开关
  ├─ invoice     发票记录
  ├─ material    材料上传 / 下载 / 校验
  ├─ workflow    完整性 / 状态机 / 审查
  ├─ history     历史查询
  ├─ export      ZIP 导出任务
  ├─ admin       用户 / 权限 / 审计
  └─ audit       审计日志
        │
        ├─ SQL 数据库
        └─ data/uploads（材料文件）
```

**为什么不做 SUMP 那种多服务？**

1. 这是一个单团队、单部署的报销系统，没有“能力可替换/独立进程”的硬需求。
2. 报销、材料、状态必须在一个事务边界里：上传材料 → 重算完整性 → 改状态。拆服务会引入分布式事务。
3. 微服务会带来服务发现、重复鉴权、跨服务日志、部署复杂度；对课程项目是负收益。
4. 但**模块边界按未来可拆服务设计**：`internal/<module>` 之间只通过接口调用，不互相读表。

**结论**：一个 Go 二进制 + 一个数据库 + 一个文件目录；Docker Compose 两个容器（app + db）即可。

---

## 3. 目录结构

```text
Invoice/
├─ README.md
├─ AGENTS.md?                    # 可选：给 AI/新人的红线与命令
├─ CONTRIBUTING.md?              # 可选
├─ TODO.md?                      # 可选：唯一待办源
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
│  │  └─ config.go
│  ├─ httpapi/
│  │  ├─ router.go
│  │  ├─ middleware.go           # 会话、权限、CSRF、日志
│  │  ├─ response.go             # 统一错误格式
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
│  │  ├─ storage.go              # 文件落盘/读取/删除
│  │  ├─ validate.go             # 扩展名/MIME/magic bytes/大小
│  │  ├─ repo.go
│  │  └─ handler.go
│  ├─ workflow/
│  │  ├─ completeness.go         # 四类材料是否齐全
│  │  ├─ state.go                # 状态机
│  │  ├─ rules.go                # 金额/日期/重复等规则
│  │  └─ service.go
│  ├─ history/
│  │  ├─ query.go
│  │  └─ handler.go
│  ├─ export/
│  │  ├─ job.go
│  │  ├─ zip.go
│  │  └─ handler.go
│  ├─ admin/
│  │  ├─ service.go
│  │  └─ handler.go
│  ├─ audit/
│  │  ├─ log.go
│  │  └─ repo.go
│  ├─ db/
│  │  ├─ open.go                 # sqlite/postgres
│  │  └─ migrate.go
│  └─ platform/
│     ├─ id.go                   # 生成 ID
│     └─ clock.go
├─ migrations/
│  ├─ 0001_user.sql
│  ├─ 0002_invoice.sql
│  └─ 0003_log.sql
├─ web/
│  ├─ package.json
│  ├─ vite.config.ts
│  ├─ tsconfig.json
│  ├─ index.html
│  ├─ src/
│  │  ├─ main.tsx
│  │  ├─ routes.tsx
│  │  ├─ api/
│  │  │  ├─ client.ts
│  │  │  ├─ auth.ts
│  │  │  ├─ invoices.ts
│  │  │  ├─ materials.ts
│  │  │  ├─ exports.ts
│  │  │  └─ admin.ts
│  │  ├─ auth/
│  │  │  ├─ context.tsx
│  │  │  └─ guard.tsx
│  │  ├─ pages/
│  │  │  ├─ Login.tsx
│  │  │  ├─ Home.tsx
│  │  │  ├─ ReimburseWizard.tsx
│  │  │  ├─ InvoiceDetail.tsx
│  │  │  ├─ History.tsx
│  │  │  ├─ Review.tsx
│  │  │  ├─ Export.tsx
│  │  │  ├─ AdminUsers.tsx
│  │  │  └─ AdminAudit.tsx
│  │  ├─ components/
│  │  │  ├─ Layout.tsx
│  │  │  ├─ PermissionMenu.tsx
│  │  │  ├─ StatusBadge.tsx
│  │  │  ├─ MissingList.tsx
│  │  │  └─ UploadDropzone.tsx
│  │  └─ styles/
│  └─ tests/
├─ docs/
│  ├─ design-v0.1.md
│  └─ api.md?                    # 可选：OpenAPI
├─ data/                         # gitignored
│  ├─ db/
│  ├─ uploads/
│  └─ exports/
└─ logs/                         # gitignored
```

### 3.1 目录规则

1. **`internal/<module>` 按业务模块分，不按层分**。不要 `controllers/`、`services/`、`models/` 横跨所有模块。
2. **`cmd/server` 只做 wiring**：读配置、开库、建 router、启动 HTTP。
3. **`web` 与 Go 代码平级**，不塞进 `internal/`。
4. **`migrations` 独立**，按库/功能编号，不在代码里散落 `CREATE TABLE`。
5. **`data/` 与 `logs/` 不入库**；`data/uploads` 是唯一材料目录。
6. **每个模块只通过 service/repo 接口访问别的模块**，不直接读对方的表。
7. **不要 `pkg/`、`utils/`、`common/` 大杂烩**；共享代码放 `internal/platform` 或具体模块。

---

## 4. 数据模型

> 下面先按你给的字段列“现状”，再列“建议新增/修改”。建议项标 `?`，未确认不落地。

### 4.1 `user.db`

| 字段 | 你的定义 | 设计建议 |
| --- | --- | --- |
| `id` | 10 位数字，账号 | `TEXT PRIMARY KEY`，按字符串存，保留前导 0 |
| `pass` | 数字/字母/特殊符号混合，最长待问 | **改名 `pass_hash`**，存 argon2id/bcrypt 哈希，绝不存明文 |
| `ac_cmt` | 0/1，是否可提交报销 | `INTEGER CHECK (ac_cmt IN (0,1))` |
| `ac_check` | 0/1，是否可审查 | 同上 |
| `ac_set` | 0/1，是否后台权限 | 同上 |
| `ac_list` | 0/1，是否展示历史提交 | 同上；范围待确认（Q2） |
| `ac_export`? | 规划有“导出材料”，schema 没有 | 建议新增，0/1 |
| `name`? | 未给 | 建议新增，后台列表/审计显示 |
| `status`? | 未给 | 建议新增，1 正常 / 0 禁用 |
| `created_at` / `updated_at`? | 未给 | 建议新增，审计 |
| `last_login_at`? | 未给 | 建议新增，可选 |

```sql
-- 建议 DDL（SQLite 方言；PostgreSQL 把 TEXT 保留、INTEGER 改 smallint 即可）
CREATE TABLE users (
  id            TEXT PRIMARY KEY,
  pass_hash     TEXT NOT NULL,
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
```

### 4.2 `invoice.db`

| 字段 | 你的定义 | 设计建议 |
| --- | --- | --- |
| `id` | 发票编号唯一；值“递增数字” | **语义冲突**：系统 ID 还是发票号码？见 Q5 |
| `code` | 发票代码，字符串 | `TEXT NOT NULL DEFAULT ''` |
| `date` | 开票日期，8 位数字 | `TEXT`，`YYYYMMDD`，校验真实日期 |
| `seller` | 开票单位，长字符串 | `TEXT NOT NULL` |
| `buyer` | 购买方，长字符串 | `TEXT NOT NULL DEFAULT ''` |
| `amount` | 金额，int | **单位待确认**：元还是分？建议存“分”（Q6） |
| `currency` | 币种，大写字母（USD/CNY） | `TEXT`，ISO 4217，默认 `CNY` |
| `amo_type` | 0 非实物 / 1 实物 | `INTEGER CHECK (amo_type IN (0,1))`；名字建议 `expense_type`（Q4） |
| `tip` | 费用说明，长字符串 | `TEXT NOT NULL DEFAULT ''` |
| `set_date` | 创建时间，12 位 `YYYYMMDDHHMM` | `TEXT`；建议存 14 位秒级或 UTC（Q11） |
| `update_time` | 更新时间，12 位 | 同上 |
| `inv_type` | 0 未处理 / 1 已处理 / 2 已报销 | `INTEGER CHECK (inv_type IN (0,1,2))`；名字建议 `status`（Q4） |
| `finish_date` | 报销时间，12 位 | `TEXT`，未报销为 `NULL` |
| `owner_id`? | 未给 | **必须补**：谁提交的（Q7） |
| `version`? | 未给 | 建议补：乐观锁，防并发覆盖 |
| `deleted_at`? | 未给 | 建议补：软删除，保留审计 |

```sql
CREATE TABLE invoices (
  id           TEXT PRIMARY KEY,          -- 语义见 Q5
  code         TEXT NOT NULL DEFAULT '',
  date         TEXT NOT NULL,             -- YYYYMMDD
  seller       TEXT NOT NULL,
  buyer        TEXT NOT NULL DEFAULT '',
  amount       INTEGER NOT NULL,          -- 单位见 Q6
  currency     TEXT NOT NULL DEFAULT 'CNY',
  amo_type     INTEGER NOT NULL CHECK (amo_type IN (0,1)),
  tip          TEXT NOT NULL DEFAULT '',
  set_date     TEXT NOT NULL,             -- YYYYMMDDHHMM[SS]
  update_time  TEXT NOT NULL,
  inv_type     INTEGER NOT NULL DEFAULT 0 CHECK (inv_type IN (0,1,2)),
  finish_date  TEXT,
  owner_id     TEXT NOT NULL,             -- ? 建议新增
  version      INTEGER NOT NULL DEFAULT 1,-- ? 建议新增
  deleted_at   TEXT                       -- ? 建议新增
);

CREATE INDEX idx_invoices_owner  ON invoices(owner_id, inv_type);
CREATE INDEX idx_invoices_status ON invoices(inv_type, date);
CREATE UNIQUE INDEX idx_invoices_no ON invoices(code, id); -- 若 id 是发票号码
```

### 4.3 材料表（必须补）

旧需求要求四类材料上传/下载/删除/导出；你的 schema 没有表，**这条不补无法实现核心功能**（Q8）。

```sql
CREATE TABLE invoice_materials (
  id            TEXT PRIMARY KEY,
  invoice_id    TEXT NOT NULL,
  material_type TEXT NOT NULL CHECK (material_type IN ('invoice','check','payment','usage')),
  filename      TEXT NOT NULL,           -- 原文件名，用于展示/下载
  path          TEXT NOT NULL,           -- 相对 data/uploads 的路径
  mime          TEXT NOT NULL,
  size          INTEGER NOT NULL,
  sha256        TEXT NOT NULL,
  uploaded_by   TEXT NOT NULL,
  created_at    TEXT NOT NULL,
  deleted_at    TEXT
);

CREATE INDEX idx_materials_invoice
  ON invoice_materials(invoice_id, material_type)
  WHERE deleted_at IS NULL;
```

### 4.4 缺失标记表（建议）

你说“在数据库对应字段做标记”。字段置空只能表示“没有值”，不能表达“缺什么、为什么缺、是否已补”。建议：

```sql
CREATE TABLE invoice_issues (
  id          TEXT PRIMARY KEY,
  invoice_id  TEXT NOT NULL,
  field       TEXT NOT NULL,             -- amount / date / seller / material:check ...
  code        TEXT NOT NULL,             -- MISSING_FIELD / MISSING_MATERIAL / INVALID_AMOUNT
  message     TEXT NOT NULL,             -- 给前端的中文提示
  severity    TEXT NOT NULL DEFAULT 'error', -- error / warn
  resolved_at TEXT,
  created_at  TEXT NOT NULL
);
```

### 4.5 审查记录表（若审查是审批）

```sql
CREATE TABLE invoice_reviews (
  id          TEXT PRIMARY KEY,
  invoice_id  TEXT NOT NULL,
  reviewer_id TEXT NOT NULL,
  decision    TEXT NOT NULL,             -- approve / return / reject
  comment     TEXT NOT NULL DEFAULT '',
  created_at  TEXT NOT NULL
);
```

### 4.6 `cmt_log.db`

| 字段 | 你的定义 | 设计建议 |
| --- | --- | --- |
| `index` | 14 位：`YYYYMMDDHHMMSS` + 2 位序号 | `TEXT PRIMARY KEY`；>99 条/秒会冲突，建议 17 位或 ULID（Q10） |
| `time` | 未给值 | 建议 `YYYYMMDDHHMMSS`（14 位） |
| `id` | 提交者 id，int 10 位 | `TEXT`，与 `users.id` 对齐 |
| `cmt_type` | 0 创建 / 1 更新 / 2 撤回 | `INTEGER CHECK (cmt_type IN (0,1,2))` |
| `invoice_id` | 发票编号 | `TEXT NOT NULL` |
| `audit_log`? | 未给 | 审查/导出/权限变更需要独立审计（Q10） |

```sql
CREATE TABLE cmt_log (
  idx        TEXT PRIMARY KEY,
  time       TEXT NOT NULL,
  user_id    TEXT NOT NULL,
  cmt_type   INTEGER NOT NULL CHECK (cmt_type IN (0,1,2)),
  invoice_id TEXT NOT NULL
);

CREATE INDEX idx_cmt_log_invoice ON cmt_log(invoice_id, time);
CREATE INDEX idx_cmt_log_user    ON cmt_log(user_id, time);
```

### 4.7 审计表（建议）

```sql
CREATE TABLE audit_log (
  id          TEXT PRIMARY KEY,
  actor_id    TEXT NOT NULL,
  action      TEXT NOT NULL,             -- review.approve / export.create / user.permission.update
  target_type TEXT NOT NULL,             -- invoice / user / export
  target_id   TEXT NOT NULL,
  detail      TEXT NOT NULL DEFAULT '',
  created_at  TEXT NOT NULL
);
```

### 4.8 导出任务表（建议）

```sql
CREATE TABLE export_jobs (
  id           TEXT PRIMARY KEY,
  user_id      TEXT NOT NULL,
  category     INTEGER NOT NULL,         -- 0/1/2
  status       TEXT NOT NULL,            -- pending/running/done/failed
  file_path    TEXT,
  error        TEXT NOT NULL DEFAULT '',
  created_at   TEXT NOT NULL,
  completed_at TEXT
);
```

### 4.9 跨库问题

如果坚持三个 SQLite 文件：

- **跨库 JOIN** 需要 `ATTACH DATABASE`；外键不能跨文件。
- **跨库事务** 在 SQLite 下不可靠：材料写入 `invoice.db`、日志写 `cmt_log.db`，任一步失败可能只回滚一个库。
- **备份** 要同时停写并复制三个文件 + `uploads/`，否则可能不一致。

**建议**：一个 PostgreSQL 数据库，三个 schema（`user` / `invoice` / `log`）；或一个 SQLite 文件，三组表。三文件只适合“演示/单用户”，不建议作为多用户系统的最终形态（Q9）。

---

## 5. 权限模型

### 5.1 权限开关

| 字段 | 含义 | 默认（普通用户） |
| --- | --- | --- |
| `ac_cmt` | 可提交/编辑报销 | 1 |
| `ac_check` | 可审查报销 | 0 |
| `ac_export` | 可导出材料 | 0 |
| `ac_set` | 可进后台管理 | 0 |
| `ac_list` | 可查看历史 | 1 |

### 5.2 权限矩阵（草案）

| 操作 | ac_cmt | ac_check | ac_export | ac_set | ac_list |
| --- | --- | --- | --- | --- | --- |
| 登录 | ✓ | ✓ | ✓ | ✓ | ✓ |
| 提交/编辑自己的报销 | ✓ | | | | |
| 上传/删除自己的材料 | ✓ | | | | |
| 查看自己的记录 | ✓ | | | | ✓ |
| 查看全部记录 | | ✓ | | ✓ | ? |
| 审查（通过/退回） | | ✓ | | | |
| 标记已报销 | ? | ? | | | |
| 导出 ZIP | | | ✓ | | |
| 用户/权限管理 | | | | ✓ | |
| 查看审计 | | | | ✓ | |

`?` 的点：

- `ac_list` 是“只看自己”还是“看全部”？（Q2）
- 标记已报销是提交者本人，还是审查员？（Q3）

### 5.3 服务端强制

- 每个路由挂 `RequirePermission("ac_cmt")` 这类中间件。
- `GET /api/me` 返回当前用户 + 权限位；前端只用来隐藏菜单。
- **前端隐藏不是权限**：直接调接口必须 403。
- 权限变更写 `audit_log`。

---

## 6. 业务流程与状态机

### 6.1 登录

```text
POST /api/auth/login {id, pass}
  → 校验 users.status=1
  → 校验 pass_hash
  → 建会话（Cookie）
  → 返回 {user, permissions}
```

### 6.2 报销向导

```text
1. 新建/打开记录（ac_cmt）
2. 填发票字段（id/code/date/seller/buyer/amount/currency/amo_type/tip）
3. 上传四类材料（invoice/check/payment/usage）
4. 服务端重算完整性 → invoice_issues
5. 返回最终页：
   - 完整：显示“已处理”，可继续标记报销
   - 缺失：列出缺失项 + 增补入口
6. 不管完不完整都返回最终页，但内容不同
```

### 6.3 完整性判定

| 费用类型 | 发票 | 查验 | 支付 | 使用 | 结果 |
| --- | --- | --- | --- | --- | --- |
| 实物类 `amo_type=1` | 必需 | 必需 | 必需 | 必需 | 已处理 |
| 非实物类 `amo_type=0` | 必需 | 必需 | 必需 | 不要求 | 已处理 |

材料判定看 `invoice_materials`（未删除、文件可读、size>0）；不看字段是否为空。

### 6.4 状态机（草案，待 Q3/Q4 确认）

**方案 A：保留旧需求的三类，审查只是权限/动作**

```text
[未处理] --全部必需材料--> [已处理] --手动标记--> [已报销]
   ^                          |
   +----材料删除/类型变更------+
```

**方案 B：审查是必经阶段**

```text
[未处理] --材料齐--> [待审查] --通过--> [已处理] --标记--> [已报销]
                         |  ^
                      退回|  |补充
                         v  |
                      [需补充]
```

如果选 B，`inv_type` 0/1/2 不够，需要额外的 `review_status` 或扩展枚举。**这是本设计最大的分叉点。**

### 6.5 标记已报销

- 只有 `inv_type=1`（已处理）可标记。
- 标记前再次校验材料；失败则拒绝。
- 写 `finish_date`、`inv_type=2`、`audit_log`。
- 已报销默认只读；撤销规则待 Q3/Q12。

### 6.6 撤回

`cmt_type=2` 表示撤回申请；但需要明确：

- 撤回是撤回“提交”，还是撤回“已报销”？
- 已报销是否允许撤回？旧文档说“不提供撤销报销”。

### 6.7 历史

```text
GET /api/history?status=0|1|2&from=&to=&q=&page=&size=
  → 按权限过滤：
     - ac_list：自己的（owner_id=me）
     - ac_check/ac_set：全部
  → 分页返回列表 + 总数
```

### 6.8 导出

```text
POST /api/exports {category: 0|1|2}
  → 校验 ac_export
  → 建 export_jobs（pending）
  → 后台打包 data/uploads → data/exports/<job>.zip
  → GET /api/exports/{id} 下载
```

导出内容按旧需求文档 §6.4 的规则；导出类别以任务创建时状态为准。

---

## 7. API 草案

| 方法 | 路径 | 权限 | 说明 |
| --- | --- | --- | --- |
| POST | `/api/auth/login` | - | 登录 |
| POST | `/api/auth/logout` | 登录 | 退出 |
| GET | `/api/me` | 登录 | 当前用户 + 权限 |
| GET | `/api/invoices` | 登录 | 列表；按权限过滤 |
| POST | `/api/invoices` | `ac_cmt` | 新建 |
| GET | `/api/invoices/{id}` | owner / `ac_check` / `ac_set` | 详情 |
| PATCH | `/api/invoices/{id}` | owner + `ac_cmt` | 编辑 |
| DELETE | `/api/invoices/{id}` | owner + `ac_cmt` | 删除（未报销） |
| POST | `/api/invoices/{id}/materials` | owner + `ac_cmt` | 上传（multipart） |
| DELETE | `/api/invoices/{id}/materials/{mid}` | owner + `ac_cmt` | 删除材料 |
| GET | `/api/materials/{mid}` | owner / `ac_check` / `ac_set` | 下载 |
| POST | `/api/invoices/{id}/submit` | owner + `ac_cmt` | 提交/重算 |
| POST | `/api/invoices/{id}/review` | `ac_check` | 审查（通过/退回） |
| POST | `/api/invoices/{id}/reimburse` | `ac_check` 或 owner | 标记已报销 |
| POST | `/api/invoices/{id}/withdraw` | owner + `ac_cmt` | 撤回 |
| GET | `/api/history` | `ac_list` / `ac_check` / `ac_set` | 历史 |
| POST | `/api/exports` | `ac_export` | 创建导出任务 |
| GET | `/api/exports/{id}` | `ac_export` + owner | 下载 |
| GET | `/api/admin/users` | `ac_set` | 用户列表 |
| PATCH | `/api/admin/users/{id}/permissions` | `ac_set` | 权限开关 |
| GET | `/api/admin/audit` | `ac_set` | 审计 |

统一错误：

```json
{ "code": "MISSING_MATERIAL", "message": "缺少查验材料", "details": { "fields": ["check"] } }
```

---

## 8. 文件存储

### 8.1 路径

```text
data/uploads/<invoice_id>/<material_type>/<uuid>_<safe_filename>
data/exports/<job_id>.zip
```

- `invoice_id` 先做路径安全校验（只允许 `[A-Za-z0-9_-]`）。
- `safe_filename` 去掉 `..`、路径分隔符、控制字符。
- DB 存相对路径，不存绝对路径。

### 8.2 上传

1. 限大小（默认 50MB）。
2. 限扩展名（PDF/OFD/JPG/JPEG/PNG）。
3. 读 magic bytes 校验类型，不只看扩展名。
4. 写临时文件 → `fsync` → 原子 rename。
5. 算 `sha256`，写 `invoice_materials`。
6. 失败清理临时文件。

### 8.3 下载

- 走鉴权 handler，不静态暴露 `data/`。
- 校验 owner / `ac_check` / `ac_set`。
- `Content-Disposition: attachment; filename*=UTF-8''...`。

### 8.4 导出

- 后台 job，避免 HTTP 超时。
- 逐文件写 ZIP，不把全部文件读进内存。
- 失败写 `export_jobs.error`，不生成“成功”的不完整包。
- 下载后按 TTL 清理。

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
/review                 审查（ac_check）
/export                 导出（ac_export）
/admin/users            用户（ac_set）
/admin/audit            审计（ac_set）
```

### 9.2 权限菜单

- 登录后 `GET /api/me`，把 `permissions` 放进 AuthContext。
- 菜单/按钮按权限隐藏；路由加 `<RequirePermission>`。
- 403 页面；不要只靠前端隐藏。

### 9.3 最终页

- 完整：绿色“材料完整，已处理”，显示“标记已报销”。
- 缺失：黄色/红色“缺少 N 项”，逐项列出 + “去补充”。
- 两种情况都进入同一个 `Result` 页面，用 `issues` 区分。

---

## 10. 安全

| 项 | 做法 |
| --- | --- |
| 密码 | argon2id/bcrypt 哈希；`pass_hash`；不存明文；登录限速 |
| 会话 | HttpOnly + Secure + SameSite=Lax Cookie；CSRF token |
| 授权 | 每个接口服务端校验；owner/role 双重检查；防 IDOR |
| 上传 | 大小/扩展名/MIME/magic bytes；路径穿越；禁止可执行文件 |
| SQL | 预处理语句 / sqlc；不拼字符串 |
| 日志 | 不记录密码、材料内容、完整发票号（可掩码） |
| 审计 | 登录失败、审查、导出、权限变更 |
| 部署 | 内网默认；公网必须 HTTPS + 认证 + 限流 |

---

## 11. 部署

```yaml
services:
  app:
    build: .
    ports: ["8080:8080"]
    environment:
      APP_PORT: "8080"
      DB_DSN: "postgres://invoice:...@db:5432/invoice?sslmode=disable"
      UPLOAD_DIR: "/data/uploads"
      EXPORT_DIR: "/data/exports"
      SESSION_SECRET: "..."
      MAX_UPLOAD_MB: "50"
    volumes:
      - ./data/uploads:/data/uploads
      - ./data/exports:/data/exports
    depends_on: [db]
  db:
    image: postgres:16
    environment:
      POSTGRES_DB: invoice
      POSTGRES_USER: invoice
      POSTGRES_PASSWORD: ...
    volumes:
      - ./data/db:/var/lib/postgresql/data
```

- `GET /healthz` 检查 DB + 目录可写。
- 备份：停写 → 备份 `data/db` + `data/uploads` + `data/exports` → 恢复。
- 如果坚持 SQLite：app 单容器 + `./data/db:/data/db`，但多用户并发/跨库事务要接受限制（Q9）。

---

## 12. 测试与验收

### 12.1 权限矩阵测试

每个接口 × 每个权限位：有权限 200/201，无权限 403。  
重点：`ac_list` 不能看到别人的记录；`ac_export` 不能导出未授权类别；`ac_set` 才能改权限。

### 12.2 状态机测试

- 新建 → 未处理；补齐四类 → 已处理；删材料 → 未处理；标记 → 已报销；已报销只读。
- 并发：两个请求同时标记报销，只有一个成功；删除材料与标记报销竞争，不能出现“材料不全但已报销”。

### 12.3 材料测试

- 空文件、超大文件、伪造扩展名、路径穿越、同名文件、多份材料、文件损坏。
- 上传失败不改变状态；删除最后一份必需材料回退未处理。

### 12.4 导出测试

- 三类 ZIP 内容符合旧需求 §6.4；不完整包不返回成功；分页不影响导出数量。

### 12.5 E2E

登录 → 新建 → 上传 → 已处理 → 标记已报销 → 历史可见 → 导出 ZIP 可打开。

---

## 13. 实施顺序

1. **骨架**：Go + router + DB + migrations + `/healthz`；前端 Vite + 登录页。
2. **用户/权限**：users 表、登录、`/api/me`、权限中间件、后台用户页。
3. **发票 CRUD**：新建/列表/详情/编辑/删除；状态只读。
4. **材料**：上传/下载/删除；完整性重算；最终页。
5. **状态机**：标记已报销、回退、并发校验。
6. **历史**：筛选/分页/权限过滤。
7. **导出**：ZIP job + 下载 + 清理。
8. **审查**（若确认）：审查队列/通过/退回。
9. **审计/部署**：audit_log、Docker Compose、备份文档。

---

## 14. 待确认问题（12 个，必须回答）

> 这些点不定，表结构和状态机会返工。每题给“为什么必须问”和“建议默认”。

### Q1. 新规划是否覆盖旧需求文档？

**为什么必须问**：旧文档明确写“单用户/小团队、不做复杂权限、不做审批”，新规划有多用户、权限、审查、后台。两者不能同时作为验收依据。  
**建议**：v2 覆盖；旧文档保留为“业务规则基线”，新增“权限与审查”章节，版本号升 V2.0。

### Q2. 是否新增 `ac_export`？`ac_list` 看自己还是全部？

**为什么必须问**：规划里有“导出材料”权限，schema 只有 4 个开关；`ac_list` 若看全部，普通用户会看到别人的发票。  
**建议**：加 `ac_export`；`ac_list` = 只看自己的历史；`ac_check`/`ac_set` 可看全部。若需要“看全部但只看不导”，再加 `ac_list_all`。

### Q3. `ac_check` 是“审查/审批”还是“查验材料”？

**为什么必须问**：这决定有没有“通过/退回/拒绝”、有没有 `invoice_reviews` 表、谁标记已报销。  
**选项**：A 只查看/核对，不改状态；B 审批，通过/退回；C 两级（查验 + 审批）。  
**建议**：如果“工单流转到下一个阶段”指审批，选 B；如果只是“有权限看材料”，选 A。

### Q4. 业务状态到底几种？

**为什么必须问**：旧文档是 3 类（未处理/已处理/已报销），新规划可能加“待审查/需补充/已退回”。列表、导出、验收都按状态走。  
**建议**：保留 3 个业务类别；审查用独立的 `review_status`（pending/approved/returned），不混进 `inv_type`。如果审查是必经阶段，再加“待审查/需补充”两个业务状态。

### Q5. `invoice.id` 是系统 ID 还是发票号码？

**为什么必须问**：你写“id(发票编号唯一)”，又写“值 递增数字”。发票号码可能含字母、长度不固定；系统 ID 才适合递增。  
**建议**：`id` = 系统生成的 12 位 ID；新增 `invoice_no` = 发票号码；唯一索引 `(code, invoice_no)`；对外 URL 用 `id`。  
**如果你坚持 id=发票号码**：改成 `TEXT PRIMARY KEY`，不要“递增数字”。

### Q6. `amount` 的单位与小数？

**为什么必须问**：int 可以是“元”也可以是“分”；币种有 0/2/3 位小数，float 会算错钱。  
**建议**：`amount_cents INTEGER`（分），展示时除 100；或 `NUMERIC(18,2)`；禁止 float。多币种是否要汇率？默认只存原币金额。

### Q7. 发票缺 `owner_id`：谁提交的？

**为什么必须问**：历史、权限、审计都要按提交者过滤；`cmt_log` 有提交者，但发票本身没有，列表查询要跨库。  
**建议**：`invoices.owner_id` 必填；可再加 `created_by`/`updated_by`。

### Q8. 四类材料怎么存？

**为什么必须问**：旧需求要求上传/下载/删除/导出；你的 schema 没有材料表。  
**建议**：`invoice_materials` 表 + `data/uploads/<invoice_id>/<material_type>/<uuid>_<name>`；每类允许多份；存 `sha256`、`mime`、`size`；单文件默认 50MB；允许 PDF/OFD/JPG/PNG。

### Q9. 三个 `.db` 文件，还是一个数据库？

**为什么必须问**：跨库 JOIN/外键/事务/备份都会变复杂；材料写 invoice.db、日志写 cmt_log.db，失败可能只回滚一半。  
**建议**：PostgreSQL 一个库、三个 schema；或一个 SQLite 文件、三组表。**不建议**三个 SQLite 文件作为多用户最终形态。  
**如果你必须三文件**：明确接受“跨库无外键、跨库事务不保证、备份要停写”。

### Q10. `cmt_log` 只记提交动作，审查/导出/权限变更记哪？

**为什么必须问**：`cmt_type` 只有 0/1/2；审查、导出、改权限都是敏感操作，需要审计。  
**建议**：`cmt_log` 保留提交动作；新增 `audit_log` 记录审查、导出、权限变更、登录失败。  
**另**：`index` 14 位（秒 + 2 位序号）>99 条/秒会冲突；建议 17 位（毫秒 + 3 位）或 ULID。

### Q11. 密码最大长度、哈希、认证方式？

**为什么必须问**：你明确要求问最大长度；密码策略决定字段长度和哈希算法；认证方式决定 CSRF/会话设计。  
**建议**：长度 8–64 字符（至少 8，最多 64；bcrypt 上限 72 字节，argon2id 无此限制）；存 argon2id/bcrypt 哈希；同源 BS 用 HttpOnly Session Cookie + CSRF，比 JWT 简单安全。  
**请回答**：最大长度具体多少？

### Q12. 前端栈与部署形态？

**为什么必须问**：脚手架、UI 库、Docker 配置都依赖它。  
**建议**：React 19 + Vite + TypeScript + Ant Design + TanStack Query；Docker Compose = app + PostgreSQL；前端构建后由 Go `embed` 托管，或 Nginx 单独托管。  
**备选**：Vue 3 + Element Plus；SQLite 单容器（仅演示/单用户）。

---

## 15. 下一步

1. 你回答 Q1–Q12（尤其是 Q1/Q3/Q4/Q5/Q9/Q11）。
2. 我把本文升为 **v1.0**，同时：
   - 更新旧需求文档到 V2.0（加权限与审查章节）；
   - 固化 `migrations/0001~0003`；
   - 给出 OpenAPI 草案；
   - 给出第一版目录树与 `docker-compose.yml`。
3. 先做纵向切片：**登录 → 新建发票 → 上传四类材料 → 完整性判定 → 最终页**；这条跑通再加审查/导出/后台。
