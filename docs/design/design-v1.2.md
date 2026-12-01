# 发票管理系统设计文档 v1.2（最终版）

> **已被 [v1.3](design-v1.3.md) 取代**；本文 `code=发票号码` 的写法已废弃，当前以 v1.3 为准。  
> **状态**：Q1–Q12、R2–R6 已全部收敛，无待确认项。  
> **参考**：[reference-v1.1-python.md](reference-v1.1-python.md)（V1.1，Python/FastAPI 版；已抛弃方向）+ [design-v1.0.md](design-v1.0.md) + [design-v1.1.md](design-v1.1.md)  
> **本版变更**：`code` 直接作为发票号码（不再加 `invoice_no`）；`cmt_log` 增加数字 `target_type`；金额按“分”；`users` 增加 `name/status/created_at/updated_at`。  
> **技术栈**：Go 后端 + Vue 3 + TypeScript + Element Plus + Vite；SQLite 三个库文件；单容器同源；Docker Compose。

---

## 0. 最终决策

| 项 | 决定 |
| --- | --- |
| 范围 | v2 覆盖旧需求；旧需求文档保留为业务规则基线 |
| 权限 | `ac_cmt` / `ac_check` / `ac_export` / `ac_set` / `ac_list` 五个开关 |
| `ac_check` | **最终人工确认**：已处理 → 已报销；提交者没有 `ac_check` 不能自己确认 |
| 状态 | 只有未处理 / 已处理 / 已报销三类；不新增审查状态 |
| 发票主键 | `id` = 系统生成 12 位 ID |
| 发票号码 | **`code` 就是发票号码**（票面号码），唯一；不再加 `invoice_no` |
| 金额 | `amount INTEGER` 存“分”；前端显示两位小数；必须 >0 |
| 所有权 | 不加 `owner_id`；owner = `cmt_log` 首条 `cmt_type=0` 的 `id` |
| 材料 | `invoice_materials` + `data/files`；四类材料可多份 |
| 数据库 | 保留 `user.db` / `invoice.db` / `cmt_log.db`；`ATTACH` + `journal_mode=DELETE` |
| 审计 | 不建 `audit_log`；扩展 `cmt_type` + `target_type` |
| 密码 | 8–64 字符；`pass_hash`；argon2id/bcrypt；签名 Cookie |
| 前端 | Vue 3 + TypeScript + Element Plus + Vite |
| 部署 | 单容器同源；Go 托管 `web/dist`；Docker Compose 一个 app 服务 |

---

## 1. 与参考设计的关系

| 项 | 参考 `reference-v1.1-python.md` | 本设计 v1.2 |
| --- | --- | --- |
| 后端 | Python 3.12 + FastAPI + Uvicorn | **Go + net/http/chi** |
| 前端 | Vue 3 + TS + Element Plus + Vite | **同左** |
| 目录 | `src/server` + `src/web` + `testing/automation/scripts/docs/data` | **同左** |
| 分层 | api / services / domain / repositories / storage / workers | **同左（Go 版）** |
| 部署 | 单容器同源，后端托管 dist | **同左，Go 托管** |
| 导出 | `export_tasks` + 后台线程 | **同左，Go worker** |
| 数据 | 单库 `app.db` + WAL | **三库 + DELETE journal**（Q9） |
| 权限 | 单角色、无权限分级 | **五个 `ac_*` 开关**（Q1–Q11） |
| 审计 | 无 | `cmt_log` + `target_type`（Q10/R4） |

**只采纳参考文档的目录、分层、前端、部署、导出任务；不采纳它的单角色/单库模型。**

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

依赖只向下：

- `api` → `services` → `domain` / `repositories` / `storage`。
- `api` 不直接连 `repositories` / `storage`。
- `domain` 只依赖标准库；不 import HTTP/DB/文件。
- `repositories` 只 import `models` / `db`。
- `storage` 只 import `core`。
- `workers` 只调用 `export_service`。
- `cmd/server/main.go` 只做装配。

---

## 3. 目录结构

```text
Invoice/
├─ src/
│  ├─ server/                        # Go
│  │  ├─ go.mod
│  │  ├─ cmd/server/main.go
│  │  ├─ internal/
│  │  │  ├─ api/                     # router/middleware/handlers/response
│  │  │  ├─ core/                    # config/security/authz/errors/logging
│  │  │  ├─ db/                      # open/ATTACH/migrate
│  │  │  ├─ models/                  # DB 行
│  │  │  ├─ schemas/                 # 请求/响应 DTO
│  │  │  ├─ repositories/            # SQL
│  │  │  ├─ services/                # auth/user/record/material/status/export
│  │  │  ├─ domain/                  # completeness/status/zip_layout/naming
│  │  │  ├─ storage/                 # FileStore + local
│  │  │  └─ workers/                # export worker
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
│        ├─ api/
│        ├─ stores/
│        ├─ views/
│        ├─ components/
│        ├─ types/
│        └─ styles/
├─ testing/
│  ├─ unit/                          # 完整性/状态/ZIP/命名/权限矩阵
│  └─ e2e/                           # 真进程：登录→新建→上传→确认→导出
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
│  ├─ README.md
│  ├─ requirements.md
│  ├─ design.md
│  ├─ deployment.md
│  ├─ development.md
│  ├─ runbook.md
│  └─ decisions/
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

规则：

1. 一级目录按“为什么存在”分，不按语言/前后端分。
2. `src/server` 与 `src/web` 只放要运行/发布的东西。
3. `testing/` 只做验证，不进镜像。
4. `automation/` 构建/发版；`scripts/` 本地起停/体检/备份。
5. `docs/` 按读者问题分；`data/` 运行期状态。
6. 不预建空目录；没有内容的 `experiments/`、`third_party/` 不创建。
7. 不设 `utils/`、`common/` 大杂烩；共享代码落到有职责的包。

---

## 4. 数据库

### 4.1 `user.db`

```sql
CREATE TABLE users (
  id            TEXT PRIMARY KEY,              -- 10 位数字，按字符串存
  pass_hash     TEXT NOT NULL,                 -- argon2id/bcrypt
  name          TEXT NOT NULL DEFAULT '',      -- 后台显示
  status        INTEGER NOT NULL DEFAULT 1     -- 1 正常 / 0 禁用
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

- 密码 8–64 字符；只存 `pass_hash`。
- `ac_export` 是 Q2 新增。
- `name` / `status` / 时间字段是 R6 补充。

### 4.2 `invoice.db`

```sql
CREATE TABLE invoices (
  id           TEXT PRIMARY KEY,               -- 系统 12 位 ID
  code         TEXT NOT NULL,                  -- 发票号码（票面号码，项目内唯一）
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

CREATE UNIQUE INDEX idx_invoices_code ON invoices(code);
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

**关于 `code`（R2）**：

- 本项目把 `code` 定义为**发票号码（票面号码）**，即需求文档里的“发票号码”。
- 不是税务意义上的“发票代码”。如果以后要区分代码/号码，另加 `invoice_code`，不动 `code`。
- 唯一索引 `code`；重复创建返回 409。
- `id` 是系统 12 位 ID，用于 URL/内部引用；`code` 用于业务识别。

**金额（R5）**：

- `amount` 存“分”，`123.45` → `12345`。
- API 收十进制字符串/数字，校验两位小数、>0，再转分。
- 前端显示两位小数；禁止 float 直接入库。

### 4.3 `cmt_log.db`

```sql
CREATE TABLE cmt_log (
  idx          TEXT PRIMARY KEY,            -- 14 位：YYYYMMDDHHMMSS + 2 位序号
  time         TEXT NOT NULL,               -- 14 位
  id           TEXT NOT NULL,               -- 操作者 user id
  cmt_type     INTEGER NOT NULL,            -- 动作，见下表
  target_type  INTEGER NOT NULL DEFAULT 0,  -- 目标类型，见下表
  invoice_id   TEXT NOT NULL DEFAULT ''     -- 目标 id（字段名沿用）
);

CREATE INDEX idx_cmt_log_target ON cmt_log(target_type, invoice_id, time);
CREATE INDEX idx_cmt_log_user   ON cmt_log(id, time);
CREATE INDEX idx_cmt_log_type   ON cmt_log(cmt_type, time);
```

**`cmt_type`（动作代码）**：

| 值 | 含义 |
| --- | --- |
| 0 | 创建发票 |
| 1 | 更新发票 |
| 2 | 撤回申请 |
| 3 | 提交/重新提交 |
| 4 | 最终确认（`ac_check`，已处理→已报销） |
| 5 | 导出 |
| 6 | 权限变更 |
| 7 | 登录失败（可选） |

**`target_type`（目标代码，R4）**：

| 值 | 含义 | `invoice_id` 列放什么 |
| --- | --- | --- |
| 0 | 发票 | 发票 id |
| 1 | 用户 | 目标 user id |
| 2 | 导出任务 | export_task id |
| 3 | 认证/登录 | 空 |
| 4 | 系统/配置 | 空 |

**说明**：

- 不再用 `user:<id>` / `export:<task>` 这种字符串前缀。
- `invoice_id` 字段名沿用（你原来的字段），但语义是“目标 id”；`target_type` 决定它指向什么。
- 这样 `cmt_log` 能回答“谁、什么时候、对哪类目标、做了什么”。
- `idx` 14 位在 >99 条/秒会冲突；代码在冲突时重试/等到下一秒。若允许，建议改 17 位（毫秒+3 位）。

### 4.4 所有权（R3）

`invoices` 没有 `owner_id`：

- owner = `cmt_log` 中该 `invoice_id` 最早 `cmt_type=0` 的 `id`。
- “我的记录” = `cmt_log` 中 `id=当前用户 AND cmt_type=0 AND target_type=0` 的 `invoice_id`。
- 创建发票 + 写 `cmt_log(0,0,invoice_id)` 必须在同一事务。
- 无创建日志的记录标记“孤儿”，仅 `ac_set` 可见。

### 4.5 三库事务

- 启动 `ATTACH` 三个文件。
- **统一 `journal_mode=DELETE`，不用 WAL**：SQLite 多库原子提交依赖 rollback journal；WAL 下跨库原子性不保证。
- `busy_timeout=5000`；写连接串行化（`SetMaxOpenConns(1)` 或写锁）。
- 外键只在单库内；跨库靠应用层校验。

---

## 5. 权限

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
- 权限变更写 `cmt_log(6, 1, target_user_id)`。

---

## 6. 状态与流程

### 6.1 三态

```text
未处理 --四类材料齐全--> 已处理 --ac_check 最终确认--> 已报销
   ^                         |
   +----材料删除/类型变更-----+
```

- 不新增待审查/需补充/已退回。
- 已报销只读：不可编辑、不可删材料、不可撤销。

### 6.2 完整性

| 费用类型 | 发票 | 查验 | 支付 | 使用 | 结果 |
| --- | --- | --- | --- | --- | --- |
| 实物类 `amo_type=1` | 必需 | 必需 | 必需 | 必需 | 已处理 |
| 非实物类 `amo_type=0` | 必需 | 必需 | 必需 | 不要求 | 已处理 |

有效材料 = 行存在、文件存在、可读、size>0。

### 6.3 最终确认

```text
POST /api/records/{id}/confirm
  权限：ac_check
  前置：inv_type=1（已处理）
  动作：实际校验材料 → 条件更新 inv_type=2、finish_date=now
  并发：UPDATE ... WHERE id=? AND inv_type=1；影响 0 行 → 409
  日志：cmt_log(4, 0, invoice_id)
```

提交者没有 `ac_check` 不能确认；有 `ac_check` 的人可以确认别人的记录。

### 6.4 导出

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

## 7. API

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

统一错误：

```json
{ "code": "MISSING_MATERIAL", "message": "缺少查验材料", "details": { "fields": ["check"] } }
```

---

## 8. 文件存储

```text
data/files/{invoice_id}/{uuid}.{ext}
data/exports/tmp/{task_id}.part
data/exports/{category}_{yyyyMMdd_HHmmss}.zip
```

- 上传：大小（默认 50MB）、扩展名（PDF/OFD/JPG/JPEG/PNG）、magic bytes、非空。
- 临时文件 → `fsync` → 原子 rename；失败清理。
- 下载：鉴权 handler；路径 `resolve()` 后必须在 `FILES_DIR` 内。
- 导出：逐文件写 ZIP；任一材料失败 → 整个任务失败；不生成“成功”的不完整包。

---

## 9. 前端

- Vue 3 + TypeScript + Element Plus + Vite。
- `views` 只编排页面；`components` 只展示/交互；`api` 只封装请求；`stores` 放跨页状态。
- 页面：Login、RecordList（三 Tab + 计数）、RecordDetail、RecordForm、Export、AdminUsers、AdminLogs。
- 登录后 `GET /api/auth/me`；`PermissionMenu` 按权限显示；路由守卫；403 页。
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

- 单容器同源：Go 同时提供 `/api/*` 和 `web/dist`。
- 单实例、单进程；SQLite 写入串行；不要横向扩副本。
- 环境变量：`APP_SECRET`、`ADMIN_ID`、`ADMIN_PASSWORD`、`SESSION_TTL_HOURS`、`MAX_UPLOAD_MB`、`ALLOWED_EXTENSIONS`、`DB_DIR`、`FILES_DIR`、`EXPORTS_DIR`、`TZ`。
- 启动：ATTACH 三库 → migrations → 无用户建管理员 → 恢复/清理导出任务 → 监听。
- 备份：停写 → 打包 `data/db` + `data/files`（同一时点）→ 启动；`data/exports` 可不备份。
- 恢复后检查：创建日志、文件存在、`sha256` 匹配。

---

## 11. 安全

- 密码：argon2id/bcrypt；8–64 字符；`pass_hash`；登录限速。
- 会话：签名 Cookie，HttpOnly、SameSite=Lax、默认 12h；CSRF token。
- 授权：每个接口服务端校验；owner/权限双重检查；防 IDOR。
- 上传：扩展名白名单 + magic bytes + 大小 + 非空；路径穿越防护。
- SQL：参数化查询。
- 日志：不记密码、Cookie、材料内容；发票号可掩码。
- 对外：内网默认；公网必须 HTTPS + 网关限流。

---

## 12. 测试

- `testing/unit`：完整性矩阵、三态推导、ZIP 布局、命名、权限矩阵。
- `testing/e2e`：登录 → 新建 → 上传 → 已处理 → `ac_check` 确认 → 三类导出；重启/重建持久化。
- 权限矩阵：每个接口 × 每个 `ac_*`；无权限 403；`ac_list` 不能看别人。
- 并发：确认 vs 删材料；重复确认；重复导出。
- 上传：空/超大/伪造扩展名/路径穿越/损坏。

---

## 13. 实施顺序

1. 骨架：`src/server` + `src/web` + Dockerfile + Compose + `/api/health`。
2. 认证/权限：users、登录、`/api/auth/me`、中间件、后台用户页。
3. 记录/状态：CRUD、`code` 唯一、完整性、三态列表与计数。
4. 材料：上传/预览/下载/删除、重算、只读限制。
5. 最终确认：二次校验、CAS、二次确认。
6. 导出：`export_tasks` + worker + 三类布局 + 进度/失败。
7. 后台日志 + 备份恢复 + e2e。

---

## 14. 已知取舍与风险

1. **`code` = 发票号码，不是标准“发票代码”**：这是本项目的定义；若未来要区分，另加 `invoice_code`。
2. **没有 `owner_id`**：所有权从 `cmt_log` 推导；创建发票与写创建日志必须同事务；日志丢失会导致所有权不明。
3. **三库 + DELETE journal**：跨库事务可用，但写并发低于 WAL；不适合高并发多副本。
4. **`cmt_log.invoice_id` 字段名沿用**：当 `target_type != 0` 时它是通用 target id；命名有历史包袱，但不再用字符串前缀。
5. **导出为单进程 worker**：多副本会重复执行；扩容前先改独立 worker/队列。
6. **单文件 50MB**：导出临时包额外占磁盘；启动清理残留。
7. **OFD 不转 PDF**：浏览器只能下载，不能内联预览；PDF/图片可预览。
8. **已报销不可撤销**：按旧需求；如需更正，走管理员线下流程。
9. **`cmt_log.idx` 14 位**：>99 条/秒会冲突；代码重试/等下一秒；若允许建议 17 位。
10. **权限变更只记 `cmt_log`**：能回答“谁改了权限”，但 `target_type=1` + `invoice_id` 目标 id 需要后台页面配合展示。

---

## 15. 下一步交付物

1. `migrations/0001_user.sql`、`0002_invoice.sql`、`0003_cmt_log.sql`（按本文 DDL）。
2. OpenAPI 3.0（按第 7 节）。
3. `automation/Dockerfile` + `docker-compose.yml` + `.env.example`。
4. `testing/unit`（完整性/状态/ZIP/权限矩阵）+ `testing/e2e`（登录→新建→上传→确认→导出）。
5. 第一版纵向切片：登录 → 新建发票 → 上传四类材料 → 完整性 → 最终页。
