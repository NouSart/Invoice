# 发票管理系统设计文档 v1.1

> **状态**：Q1–Q12 已收敛；R2–R6 五个字段级问题待确认。  
> **参考**：[reference-v1.1-python.md](reference-v1.1-python.md)（V1.1，Python/FastAPI 版；已抛弃方向）+ [design-v1.0.md](design-v1.0.md)  
> **本版变更**：Q12 采用参考文档的 **Vue 3 + Element Plus + Vite + 单容器同源** 方案；后端由 Python/FastAPI 改为 **Go**；目录改为 `src/server` + `src/web` + `testing` + `automation` + `scripts` + `docs` + `data`。  
> **不采纳参考文档的部分**：单角色/无权限（与你 Q1–Q11 冲突）、单库 `app.db` + WAL（与你 Q9 三库冲突）。  
> **原则**：业务规则以《发票管理系统需求文档》为基线；权限/三库/`ac_check` 以你的回答为准；新增字段标 `?`。

---

## 0. 决策记录

| 问题 | 决定 | 落点 |
| --- | --- | --- |
| Q1 范围 | v2 覆盖旧需求 | 旧文档保留为业务规则基线 |
| Q2 权限 | 赞同建议 | 新增 `ac_export`；`ac_list` 只看自己；`ac_check`/`ac_set` 看全部 |
| Q3 `ac_check` | 最后一个人工确认 | 已处理 → 已报销的最终确认权限 |
| Q4 状态 | 不新增 | 仍用未处理/已处理/已报销三类 |
| Q5 `id` | 系统 12 位 | `id` 系统 ID；发票号码 `invoice_no`（R2） |
| Q6 金额 | >0，两位小数 | `amount` 存“分”（R5） |
| Q7 `owner_id` | 不改 invoice 表 | owner 从 `cmt_log` 首条 create 推导（R3） |
| Q8 材料 | 按建议 | `invoice_materials` + `data/files` |
| Q9 数据库 | 保留三个 `.db` | SQLite + `ATTACH`；`journal_mode=DELETE` |
| Q10 审计 | `cmt_type` 加值 | 不建 `audit_log`；扩展 `cmt_type` |
| Q11 密码 | 8–64 字符 | argon2id/bcrypt；签名 Cookie |
| Q12 前端/部署 | 按参考文档方式，Python→Go | Vue 3 + Element Plus + Vite；单容器同源；Go 托管 dist |

---

## 1. 与参考设计的关系

| 项 | 参考 `reference-v1.1-python.md` | 本设计 v1.1 | 为什么 |
| --- | --- | --- | --- |
| 后端 | Python 3.12 + FastAPI + Uvicorn | **Go + net/http/chi** | 你的 Q12：把 py 改成 go |
| 前端 | Vue 3 + TS + Element Plus + Vite | **同左** | 参考文档方案 |
| 目录 | `src/server` + `src/web` + `testing/automation/scripts/docs/data` | **同左** | 参考文档方案 |
| 分层 | api / services / domain / repositories / storage / workers | **同左（Go 版）** | 参考文档方案 |
| 部署 | 单容器同源，FastAPI 托管 dist | **单容器同源，Go 托管 dist** | 参考文档方案 |
| 数据 | SQLite `app.db` + WAL | **三个 `.db` + DELETE journal** | 你的 Q9；三库跨库事务不能用 WAL |
| 权限 | 单角色，无权限分级 | **五个 `ac_*` 开关** | 你的 Q1–Q11；参考文档这部分不采纳 |
| 审计 | 无 | `cmt_log` 扩展 | 你的 Q10 |
| 导出 | `export_tasks` + 后台线程 | **同左（Go goroutine/worker）** | 参考文档方案 |

**一句话**：只采纳参考文档的**分层、目录、前端、部署、导出任务**；业务权限与三库按你的决定，不照搬它的“单角色/单库”。

---

## 2. 总体架构

```text
┌──────────────────────────────────────────────────────────────┐
│ 接入层  src/web（Vue 3 + Element Plus）                       │
│ 页面 / 组件 / API client / 导出轮询                           │
└───────────────────────────┬──────────────────────────────────┘
                            │ HTTP /api（同源 Cookie）
┌───────────────────────────▼──────────────────────────────────┐
│ 接口层  internal/api                                           │
│ 路由 / 参数校验 / 鉴权 / HTTP 状态 / 错误映射                  │
└───────────────────────────┬──────────────────────────────────┘
                            │ 请求 DTO
┌───────────────────────────▼──────────────────────────────────┐
│ 应用层  internal/services                                      │
│ auth / user / record / material / status / export              │
│ 事务边界 / 流程编排 / 状态校验                                 │
└──────┬────────────────────┬────────────────────┬─────────────┘
       │                    │                    │
       ▼                    ▼                    ▼
┌─────────────┐      ┌─────────────┐      ┌──────────────────┐
│ domain      │      │ repositories│      │ storage          │
│ 纯规则/纯函数│      │ SQL         │      │ FileStore 本地   │
└─────────────┘      └──────┬──────┘      └────────┬─────────┘
                            ▼                      ▼
                      data/db/*.db           data/files
                                             data/exports
```

### 2.1 依赖方向（只向下）

- `api` → `services` → `domain` / `repositories` / `storage`；`api` 不直接连 `repositories`/`storage`。
- `domain` 只依赖标准库，不 import HTTP/DB/文件。
- `repositories` 只 import `models`/`db`；不 import `services`/`api`/`domain`。
- `storage` 只 import `core`；不 import `models`/`services`/`domain`。
- `workers` 只调用 `export_service`，不直接写库/ZIP。
- `core` 只放配置/安全/错误/日志，不放业务。
- `cmd/server/main.go` 只做装配，不写业务。

### 2.2 高内聚

| 模块 | 只负责 | 变更理由 |
| --- | --- | --- |
| `api` | HTTP 契约 | 路径、状态码、DTO |
| `services` | 用例编排 | 事务、调用顺序、补偿 |
| `domain` | 业务规则 | 完整性矩阵、状态、ZIP 布局、命名 |
| `repositories` | SQL 与映射 | 查询、索引、迁移 |
| `storage` | 文件存取 | 落盘、读取、路径校验 |
| `workers` | 导出调度 | 提交、回收、重启恢复 |
| `src/web` | 页面与交互 | 页面、组件、API client |

---

## 3. 目录结构

```text
Invoice/
├─ src/
│  ├─ server/                        # Go 服务
│  │  ├─ go.mod
│  │  ├─ cmd/
│  │  │  └─ server/
│  │  │     └─ main.go               # 装配：config/db/router/static
│  │  ├─ internal/
│  │  │  ├─ api/                     # 路由/handler/中间件/响应
│  │  │  ├─ core/                    # config/security/errors/logging
│  │  │  ├─ db/                      # open/ATTACH/migrate
│  │  │  ├─ models/                  # DB 行结构
│  │  │  ├─ schemas/                 # 请求/响应 DTO
│  │  │  ├─ repositories/            # SQL
│  │  │  ├─ services/                # auth/user/record/material/status/export
│  │  │  ├─ domain/                  # completeness/status/zip_layout/naming
│  │  │  ├─ storage/                 # FileStore 接口 + 本地实现
│  │  │  └─ workers/                 # export worker
│  │  └─ migrations/
│  │     ├─ 0001_user.sql
│  │     ├─ 0002_invoice.sql
│  │     └─ 0003_cmt_log.sql
│  └─ web/                           # Vue 3 + TS + Element Plus
│     ├─ package.json
│     ├─ vite.config.ts
│     ├─ tsconfig.json
│     └─ src/
│        ├─ main.ts
│        ├─ router/
│        ├─ api/                     # auth/records/materials/exports/admin
│        ├─ stores/                  # 跨页状态（auth、列表筛选）
│        ├─ views/                   # Login/RecordList/Detail/Form/Export/Admin
│        ├─ components/              # Layout/PermissionMenu/StatusBadge/MissingList
│        ├─ types/
│        └─ styles/
├─ testing/
│  ├─ unit/                          # 完整性/状态/ZIP 布局/命名
│  └─ e2e/                           # 真进程：新建→上传→确认→导出
├─ automation/
│  ├─ Dockerfile
│  ├─ build.ps1
│  └─ release.ps1
├─ scripts/
│  ├─ dev.ps1
│  ├─ check.ps1
│  ├─ backup.ps1
│  └─ restore.ps1
├─ docs/
│  ├─ README.md                      # 索引
│  ├─ requirements.md                # 需求基线
│  ├─ design.md                      # 本文（最终落点）
│  ├─ deployment.md
│  ├─ development.md
│  ├─ runbook.md
│  └─ decisions/                     # ADR
├─ data/                             # gitignored
│  ├─ db/
│  │  ├─ user.db
│  │  ├─ invoice.db
│  │  └─ cmt_log.db
│  ├─ files/
│  └─ exports/
├─ docker-compose.yml
├─ .dockerignore
├─ .env.example
├─ .gitignore
├─ README.md
└─ LICENSE
```

**目录规则**：

1. 一级目录按“为什么存在”分，不按语言/前后端分。
2. `src/server` 与 `src/web` 只放要运行/发布的东西。
3. `testing/` 只做验证，不进镜像。
4. `automation/` 只做构建/发版；`scripts/` 只做本地起停/体检/备份。
5. `docs/` 按读者问题分；`data/` 运行期状态。
6. 不预建空目录；没有内容的 `experiments/`、`third_party/` 不创建。
7. 共享代码不设 `utils/`、`common/`；必须落到有职责的包。

---

## 4. 后端分层（Go 版）

### 4.1 `internal/api`

- `router.go`：chi/net/http 路由；`/api/*` 接口，其余返回 `web/dist/index.html`。
- `middleware.go`：Session、CSRF、`RequirePermission`、请求日志、panic 恢复。
- `response.go`：统一 `{code, message, details}`。
- `health.go`：`GET /api/health` 检查三个库 + 两个目录。

### 4.2 `internal/core`

- `config`：环境变量/`.env`，不散落 `os.Getenv`。
- `security`：密码哈希、Cookie 签名、CSRF。
- `authz`：权限常量与矩阵（`ac_cmt` 等）。
- `errors`：`DomainError` 子类 → HTTP 状态。
- `logging`：结构化日志，不记密码/材料内容。

### 4.3 `internal/domain`

纯函数，无 IO：

- `completeness`：四类材料矩阵。
- `status`：未处理/已处理/已报销推导。
- `zip_layout`：三类 ZIP 的目录/清单规则。
- `naming`：目录名、ZIP 名、非法字符处理。

### 4.4 `internal/services`

- `auth_service`：登录/登出/改密/当前用户。
- `user_service`：用户管理、权限开关。
- `record_service`：发票 CRUD、查询、最终确认。
- `material_service`：上传/下载/删除/校验。
- `status_service`：唯一重算并写回状态。
- `export_service`：任务创建/打包/进度/下载。

### 4.5 `internal/repositories`

- `user_repo` / `invoice_repo` / `material_repo` / `cmtlog_repo` / `export_repo`。
- 只做 SQL 与映射，不写业务规则；不 commit。
- 查询口径单点：列表/计数/导出共用同一 `buildQuery`。

### 4.6 `internal/storage`

- `FileStore` 接口：`Save` / `Open` / `Delete` / `Exists`。
- `local` 实现：`data/files/{invoice_id}/{uuid}.{ext}`；路径 `resolve()` 后必须在根内。
- 测试可注入内存实现。

### 4.7 `internal/workers`

- `export_worker`：启动时恢复/清理；单进程 goroutine 池。
- 只调用 `export_service`；不直接写库/ZIP。

---

## 5. 数据库

### 5.1 `user.db`

```sql
CREATE TABLE users (
  id            TEXT PRIMARY KEY,              -- 10 位数字
  pass_hash     TEXT NOT NULL,                 -- argon2id/bcrypt
  name          TEXT NOT NULL DEFAULT '',      -- ? 后台显示
  status        INTEGER NOT NULL DEFAULT 1     -- ? 1 正常/0 禁用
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

### 5.2 `invoice.db`

```sql
CREATE TABLE invoices (
  id           TEXT PRIMARY KEY,               -- 系统 12 位
  invoice_no   TEXT NOT NULL,                  -- ? 发票号码（R2）
  code         TEXT NOT NULL DEFAULT '',       -- 发票代码
  date         TEXT NOT NULL,                  -- YYYYMMDD
  seller       TEXT NOT NULL,
  buyer        TEXT NOT NULL DEFAULT '',
  amount       INTEGER NOT NULL CHECK (amount > 0), -- 分
  currency     TEXT NOT NULL DEFAULT 'CNY',
  amo_type     INTEGER NOT NULL CHECK (amo_type IN (0,1)),
  tip          TEXT NOT NULL DEFAULT '',
  set_date     TEXT NOT NULL,
  update_time  TEXT NOT NULL,
  inv_type     INTEGER NOT NULL DEFAULT 0 CHECK (inv_type IN (0,1,2)),
  finish_date  TEXT
);

CREATE UNIQUE INDEX idx_invoices_no ON invoices(code, invoice_no);
CREATE INDEX idx_invoices_status ON invoices(inv_type, date);
CREATE INDEX idx_invoices_updated ON invoices(update_time);

CREATE TABLE invoice_materials (
  id            TEXT PRIMARY KEY,
  invoice_id    TEXT NOT NULL,
  material_type TEXT NOT NULL
                CHECK (material_type IN ('invoice','check','payment','usage')),
  filename      TEXT NOT NULL,
  path          TEXT NOT NULL,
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

CREATE TABLE export_tasks (
  id          TEXT PRIMARY KEY,
  category    INTEGER NOT NULL,             -- 0/1/2
  status      TEXT NOT NULL,                -- pending/running/done/failed
  record_ids  TEXT NOT NULL,                -- JSON 数组快照
  total       INTEGER NOT NULL DEFAULT 0,
  processed   INTEGER NOT NULL DEFAULT 0,
  file_name   TEXT,
  error       TEXT NOT NULL DEFAULT '',
  created_by  TEXT NOT NULL,
  created_at  TEXT NOT NULL,
  finished_at TEXT
);

CREATE INDEX idx_export_category ON export_tasks(category, status);
```

### 5.3 `cmt_log.db`

```sql
CREATE TABLE cmt_log (
  idx        TEXT PRIMARY KEY,              -- 14 位：YYYYMMDDHHMMSS + 2 位序号
  time       TEXT NOT NULL,                 -- 14 位
  id         TEXT NOT NULL,                 -- 操作者
  cmt_type   INTEGER NOT NULL,              -- 0..7
  invoice_id TEXT NOT NULL                  -- 发票 id 或前缀目标
);

CREATE INDEX idx_cmt_log_invoice ON cmt_log(invoice_id, time);
CREATE INDEX idx_cmt_log_user    ON cmt_log(id, time);
CREATE INDEX idx_cmt_log_type    ON cmt_log(cmt_type, time);
```

### 5.4 `cmt_type` 值（Q10）

| 值 | 含义 | `invoice_id` |
| --- | --- | --- |
| 0 | 创建 | 发票 id |
| 1 | 更新 | 发票 id |
| 2 | 撤回 | 发票 id |
| 3 | 提交/重提 | 发票 id |
| 4 | 最终确认（`ac_check`） | 发票 id |
| 5 | 导出 | `export:<task_id>` |
| 6 | 权限变更 | `user:<目标 id>` |
| 7 | 登录失败（可选） | 空 |

### 5.5 三库事务

- 启动 `ATTACH` 三个文件。
- **统一 `journal_mode=DELETE`，不用 WAL**：SQLite 的多库原子提交依赖 rollback journal；WAL 下跨库原子性不保证。参考设计单库用 WAL，这里因 Q9 三库必须改。
- `busy_timeout=5000`；写连接串行化（`SetMaxOpenConns(1)` 或写锁）。
- 创建发票 + `cmt_log(0)` 必须在同一事务；否则所有权不明（Q7/R3）。
- 外键只在单库内；跨库靠应用层校验。

### 5.6 所有权（Q7）

- owner = `cmt_log` 中该 `invoice_id` 最早 `cmt_type=0` 的 `id`。
- “我的记录” = `cmt_log` 中 `id=当前用户 AND cmt_type=0` 的 `invoice_id`。
- 无创建日志的记录标记“孤儿”，仅 `ac_set` 可见。

---

## 6. 权限

| 字段 | 含义 | 普通用户默认 |
| --- | --- | --- |
| `ac_cmt` | 提交/编辑自己的报销、上传材料 | 1 |
| `ac_check` | 最终人工确认（已处理→已报销）；看全部 | 0 |
| `ac_export` | 导出 ZIP | 0 |
| `ac_set` | 后台管理 | 0 |
| `ac_list` | 查看自己的历史 | 1 |

| 操作 | ac_cmt | ac_check | ac_export | ac_set | ac_list |
| --- | --- | --- | --- | --- | --- |
| 新建/编辑自己的报销 | ✓ | | | | |
| 上传/删除自己的材料 | ✓ | | | | |
| 查看自己的记录 | ✓ | | | | ✓ |
| 查看全部记录 | | ✓ | | ✓ | |
| 最终确认（标记已报销） | | ✓ | | | |
| 导出 ZIP | | | ✓ | | |
| 用户/权限管理 | | | | ✓ | |
| 查看操作日志 | | | | ✓ | |

- `RequirePermission` 中间件挂在每个路由上；前端隐藏不是权限。
- `GET /api/auth/me` 返回 `{user, permissions}`。
- 权限变更写 `cmt_log(6)`。

---

## 7. 状态与流程

### 7.1 三态

```text
未处理 --四类材料齐全--> 已处理 --ac_check 最终确认--> 已报销
   ^                         |
   +----材料删除/类型变更-----+
```

- 不新增待审查/需补充/已退回（Q4）。
- 已报销只读：不可编辑、不可删材料、不可撤销。

### 7.2 完整性

| 费用类型 | 发票 | 查验 | 支付 | 使用 | 结果 |
| --- | --- | --- | --- | --- | --- |
| 实物类 `amo_type=1` | 必需 | 必需 | 必需 | 必需 | 已处理 |
| 非实物类 `amo_type=0` | 必需 | 必需 | 必需 | 不要求 | 已处理 |

有效材料 = 行存在、文件存在、可读、size>0。

### 7.3 最终确认

```text
POST /api/invoices/{id}/confirm
  权限：ac_check
  前置：inv_type=1
  动作：实际校验材料 → 条件更新 inv_type=2、finish_date=now
  并发：UPDATE ... WHERE id=? AND inv_type=1；影响 0 行 → 409
  日志：cmt_log(4)
```

### 7.4 导出

```text
POST /api/exports {category}
  → ac_export
  → 同类别 pending/running 已存在 → 409 + 现有 task_id
  → 写 export_tasks（pending，快照 record_ids）
  → worker：running → 逐条 ZIP 到 exports/tmp/{id}.part → 原子改名 → done
  → 前端轮询 processed/total；done 后下载
  → 启动时残留 pending/running → failed，清理 .part
```

---

## 8. API

| 方法 | 路径 | 权限 | 说明 |
| --- | --- | --- | --- |
| POST | `/api/auth/login` | - | 登录 |
| POST | `/api/auth/logout` | 登录 | 退出 |
| GET | `/api/auth/me` | 登录 | 当前用户+权限 |
| POST | `/api/auth/password` | 登录 | 改密 |
| GET | `/api/records` | 登录 | 列表；按权限过滤 |
| POST | `/api/records` | `ac_cmt` | 新建 |
| GET | `/api/records/{id}` | owner/`ac_check`/`ac_set` | 详情+缺失项 |
| PATCH | `/api/records/{id}` | owner+`ac_cmt` | 编辑 |
| DELETE | `/api/records/{id}` | owner+`ac_cmt` | 删除（未报销） |
| POST | `/api/records/{id}/materials` | owner+`ac_cmt` | 上传 |
| DELETE | `/api/materials/{mid}` | owner+`ac_cmt` | 删除材料 |
| GET | `/api/materials/{mid}/file` | owner/`ac_check`/`ac_set` | 下载 |
| POST | `/api/records/{id}/confirm` | `ac_check` | 最终确认 |
| POST | `/api/records/{id}/withdraw` | owner+`ac_cmt` | 撤回 |
| GET | `/api/records/counts` | 登录 | 三类计数 |
| POST | `/api/exports` | `ac_export` | 创建导出 |
| GET | `/api/exports/{id}` | `ac_export` | 进度 |
| GET | `/api/exports/{id}/download` | `ac_export` | 下载 |
| GET | `/api/admin/users` | `ac_set` | 用户列表 |
| PATCH | `/api/admin/users/{id}/permissions` | `ac_set` | 权限开关 |
| GET | `/api/admin/logs` | `ac_set` | 操作日志 |
| GET | `/api/health` | - | 健康 |

---

## 9. 前端

- Vue 3 + TypeScript + Element Plus + Vite（参考文档方案）。
- `views` 只编排页面；`components` 只展示/交互；`api` 只封装请求；`stores` 放跨页状态。
- 页面：Login、RecordList（三 Tab + 计数）、RecordDetail、RecordForm、Export、AdminUsers、AdminLogs。
- 上传、状态标签、二次确认用 Element Plus。
- 登录后 `GET /api/auth/me`，`PermissionMenu` 按权限显示；路由守卫；403 页。
- 最终页：完整/缺失共用组件，用 `issues` 区分。

---

## 10. 部署

```yaml
services:
  app:
    build:
      context: .
      dockerfile: automation/Dockerfile
    image: invoice-app:latest
    env_file: .env
    ports:
      - "8080:8000"
    volumes:
      - ./data/db:/data/db
      - ./data/files:/data/files
      - ./data/exports:/data/exports
    restart: unless-stopped
    healthcheck:
      test: ["CMD", "/app/server", "-healthcheck"]
      interval: 30s
      timeout: 5s
      retries: 3
      start_period: 20s
```

- 单容器同源：Go 进程同时提供 `/api/*` 和 `web/dist` 静态文件。
- 运行约束：单实例、单进程；SQLite 写入串行，导出 worker 也依赖单进程。不要横向扩副本。
- 环境变量：`APP_SECRET`、`ADMIN_ID`、`ADMIN_PASSWORD`、`SESSION_TTL_HOURS`、`MAX_UPLOAD_MB`、`ALLOWED_EXTENSIONS`、`DB_DIR`、`FILES_DIR`、`EXPORTS_DIR`、`TZ`。
- 启动：打开/ATTACH 三个库 → migrations → 无用户则建管理员 → 恢复/清理导出任务 → 监听。
- 备份：停写 → 打包 `data/db` + `data/files`（同一时点）→ 启动；`data/exports` 可不备份。
- 恢复后跑一致性检查：创建日志、文件存在、`sha256` 匹配。

---

## 11. 安全

- 密码：argon2id/bcrypt；8–64 字符；`pass_hash`；登录限速。
- 会话：签名 Cookie，HttpOnly、SameSite=Lax、默认 12h；CSRF token。
- 授权：每个接口服务端校验；owner/权限双重检查；防 IDOR。
- 上传：扩展名白名单 + magic bytes + 大小 + 非空；路径 `resolve()` 必须在 `FILES_DIR` 内。
- SQL：参数化查询；不拼字符串。
- 日志：不记密码、Cookie、材料内容；发票号可掩码。
- 对外：内网默认；公网必须 HTTPS + 网关限流。

---

## 12. 测试

- `testing/unit`：完整性矩阵、三态推导、ZIP 布局、命名、权限矩阵（纯函数）。
- `testing/e2e`：登录 → 新建 → 上传 → 已处理 → `ac_check` 确认 → 三类导出；重启/重建持久化。
- 权限矩阵：每个接口 × 每个 `ac_*`；无权限 403；`ac_list` 不能看别人。
- 并发：确认 vs 删材料；重复确认；重复导出。
- 上传：空/超大/伪造扩展名/路径穿越/损坏。

---

## 13. 实施顺序

1. 骨架：`src/server` + `src/web` + Dockerfile + Compose + `/api/health`。
2. 认证/权限：users、登录、`/api/auth/me`、中间件、后台用户页。
3. 记录/状态：CRUD、唯一校验、完整性、三态列表与计数。
4. 材料：上传/预览/下载/删除、重算、只读限制。
5. 最终确认：二次校验、CAS、二次确认。
6. 导出：`export_tasks` + worker + 三类布局 + 进度/失败。
7. 后台日志 + 备份恢复 + e2e。

---

## 14. 待确认（5 个）

### R2. `invoice_no`（发票号码）

你给的字段只有 `code(发票代码)`，没有 `invoice_no(发票号码)`；Q5 说“发票号码已经有了”。  
**建议**：新增 `invoice_no TEXT NOT NULL`，唯一索引 `(code, invoice_no)`。  
**请确认**：可以加吗？如果“已经有了”指别处，请指出。

### R3. Q7 不改 invoice 表，所有权怎么定？

**建议**：owner = `cmt_log` 最早 `cmt_type=0` 的 `id`。  
**代价**：跨库查询、创建同事务、日志丢了所有权丢。  
**请确认**：接受吗？还是允许只加一列 `owner_id`？

### R4. Q10 只加 `cmt_type` 值，非发票动作的目标怎么记？

**建议**：`invoice_id` 复用为 `user:<id>` / `export:<task>` / 空。  
**请确认**：接受前缀编码吗？还是允许加 `target_type`/`target_id` 两列？

### R5. Q6 金额单位

**建议**：`amount INTEGER` 存“分”，前端显示两位小数。  
**请确认**：可以吗？还是要 `NUMERIC(18,2)` 直接存 `123.45`？

### R6. Q3 语义 + 用户表补充字段

**确认**：`ac_check` = 最终人工确认（已处理→已报销）；提交者没有 `ac_check` 不能自己确认。对吗？  
**补充**：`users` 需要 `name`、`status`、`created_at`、`updated_at`；可以加吗？

---

## 15. 下一步

1. 你回答 R2–R6（R2/R3 最关键）。
2. 我把 v1.1 的 `?` 去掉，输出：
   - `migrations/0001~0003` 最终 DDL；
   - OpenAPI 3.0；
   - `automation/Dockerfile` + `docker-compose.yml`；
   - `testing/unit` + `testing/e2e` 第一版；
   - 纵向切片任务清单。
3. 先做“登录 → 新建发票 → 上传四类材料 → 完整性 → 最终页”；跑通后再加最终确认/导出/后台。
