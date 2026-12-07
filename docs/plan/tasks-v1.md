# 分块任务计划 v1 — 发票管理系统（多人协作）

> **基于**：[设计文档-v1.4.md](../design/design-v1.4.md) + [需求补充-v1.4.md](../requirements/supplement-v1.4.md)。  
> **团队**：5 人 — BE1 / BE2 / FE1 / QA1 / FL1（2 后端、1 前端、1 测试、1 机动全栈）。  
> **粒度**：Epic → Task → Subtask；**不估时**，只写依赖、接口、交付、验收、测试。  
> **本步产出**：只写计划；不生成 OpenAPI/Go interface/migrations 代码。  
> **核心约束**：各部分只通过**对应接口**通信；接口变更先改契约，再改实现。

---

## 1. 协作规则（开工前必读）

### 1.1 角色与模块 owner

| 角色 | 负责模块 | 说明 |
| --- | --- | --- |
| **BE1** | C0 契约/骨架、B3 记录、B4 状态/完整性 | 契约 owner；B3/B4 的接口变更由 BE1 审 |
| **BE2** | B1 认证、B2 用户/权限/审计、B5 材料/存储、B6 确认/历史 | 后端第二人；权限/材料/确认的接口变更由 BE2 审 |
| **FE1** | F1 前端基础、F2 记录/材料页面、F3 确认/历史页面 | 前端主程；生成 TS 类型由 FE1 维护 |
| **FL1** | B7 导出、F4 导出/后台页面、集成补位 | 机动全栈；卡点支援 BE/FE |
| **QA1** | T1 测试/集成/部署 | 契约测试、e2e、Docker/备份/CI |

| 角色 | 成员（GitHub） |
| --- | --- |
| BE1 | `WWWLan1201` |
| FE1 | `qingyan5200` |

> 负载提示：BE2 有 4 个模块、FE1 有 3 个模块。哪个波次堵住，FL1 优先补；仍堵则把 B6 的历史查询拆给 BE1。

### 1.2 只通过接口通信（硬规则）

| 从 | 到 | 允许的接口 | 禁止 |
| --- | --- | --- | --- |
| 前端 | 后端 | **OpenAPI 3.0** + 生成的 TS 类型 | 直连数据库、写死内部 URL、读 Go 代码 |
| `internal/api` | `internal/services` | Go service interface + `schemas` DTO | 直接调 repository/storage |
| `internal/services` | `internal/repositories` | repository interface | 在 service 里写 SQL |
| `internal/services` | `internal/storage` | `storage.FileStore` | 在 service 里 `os.Open/WriteFile` |
| `internal/services` | `internal/domain` | 纯函数 | domain 里读 DB/HTTP/文件 |
| `internal/workers` | `internal/services` | `ExportService` | worker 直接写 DB/ZIP |
| 模块 A | 模块 B | 对方导出的 service interface + DTO | import 对方 internal 实现/repository |
| 任何模块 | 数据库 | 自己的 repository | 跨模块直接读写对方表 |

**判断标准**：如果 A 模块需要 B 模块的数据，A 只能调 B 的 interface；如果 B 没有合适接口，先加接口，不允许 A 直接查 B 的表。

### 1.3 契约先行流程

1. **先改契约**：`api/openapi.yaml`、`internal/services/contracts.go`、`internal/repositories/contracts.go`、`internal/storage/contracts.go`、`migrations/*.sql`。
2. **再生成**：`oapi-codegen` 生成 Go 类型/接口；`openapi-typescript` 生成 `web/src/types/api.d.ts`。
3. **契约 PR**：只改契约与生成物，不写业务实现；C0 owner + 受影响模块 owner 审。
4. **实现 PR**：按契约写实现 + 契约测试；接口不得再偷偷改。
5. **合并条件**：生成物 diff 已提交、契约测试绿、CI 绿。

**接口变更必须同时更新**：OpenAPI / Go interface / TS 类型 / 迁移 / 契约测试 / 受影响任务卡。

### 1.4 分支、PR、CI

- 分支：`feat/<module>-<task>`，例如 `feat/b3-record-crud`；短分支，1–3 天合回。
- 提交主题与 PR 标题：按根 [README.md §12.1](../../README.md#121-提交与-pr-规范) 的格式；任务编号写在正文“起点”。
- 模块 owner 必须 approve；改 OpenAPI/Go interface 的 PR 还要 C0 owner approve。
- CI 门禁（详见 §6）：`gofmt`、`go vet`、`go test`、生成物 diff、前端 typecheck/test/build、契约测试；e2e 至少跑主链路。
- 不允许为了绿改弱测试；不允许跳过契约检查。

### 1.5 Definition of Done（每个 Task）

- [ ] 契约已更新（若有接口变化），生成物已提交。
- [ ] 实现只依赖允许的接口，没有跨模块 import/查表。
- [ ] 单测/契约测试覆盖正常 + 错误路径。
- [ ] 文档/任务卡同步（接口、错误码、验收）。
- [ ] CI 绿；模块 owner review 通过。
- [ ] 有可演示的验收路径（curl / 页面 / e2e）。

---

## 2. 模块总览（13 个）

| ID | 模块 | Owner | 只负责 | 主要接口 | 依赖 |
| --- | --- | --- | --- | --- | --- |
| **C0** | 契约与骨架 | BE1 | OpenAPI、Go interface、TS 类型、迁移、CI、Docker 骨架 | `api/openapi.yaml`、`contracts.go` | 无 |
| **B1** | 认证 | BE2 | 登录/登出/改密/会话/CSRF | `AuthService` | C0 |
| **B2** | 用户/权限/审计 | BE2 | users、5 开关、新建/启停、权限中间件、`cmt_log` 查询 | `UserService`、`CmtLogRepo` | C0、B1 |
| **B3** | 记录 | BE1 | 发票 CRUD/列表/详情/搜索、`id`/`code` | `RecordService`、`InvoiceRepo` | C0、B1 |
| **B4** | 状态/完整性 | BE1 | 四类材料矩阵、四态判定（含待修订）、重算、缺失项 | `StatusService`、domain | C0、B3 |
| **B5** | 材料/存储 | BE2 | 上传/下载/删除、FileStore、校验、sha256 | `MaterialService`、`FileStore` | C0、B3、B4 |
| **B6** | 确认/历史 | BE2 | `ac_check` 最终确认、CAS、历史/计数 | `RecordService.Confirm`、`HistoryService` | B3、B4、B5 |
| **B7** | 导出 | FL1 | `export_tasks`、worker、ZIP、下载/清理 | `ExportService`、`ExportWorker` | B3、B4、B5 |
| **F1** | 前端基础 | FE1 | 路由/登录态/权限菜单/API client/TS 类型/布局 | OpenAPI | C0 |
| **F2** | 记录/材料页面 | FE1 | 列表/表单/详情/上传/缺失项 | F1 + OpenAPI | F1、B3、B5 |
| **F3** | 确认/历史页面 | FE1 | 确认弹窗、历史四 Tab/筛选/分页 | F1 + OpenAPI | F1、B6 |
| **F4** | 导出/后台页面 | FL1 | 导出进度/下载、用户/权限/日志 | F1 + OpenAPI | F1、B2、B7 |
| **T1** | 测试/集成/部署 | QA1 | 单测/契约/e2e、Docker、备份、CI | 测试夹具/脚本 | 全部 |

---

## 3. 波次（W0–W4）

| 波次 | 模块 | 并行重点 | 退出条件 |
| --- | --- | --- | --- |
| **W0** | C0 + F1 壳 + T1 骨架 | OpenAPI/Go interface/迁移/CI；前端壳；测试夹具 | 前后端能按契约编译；`/api/health` 通；CI 跑起来 |
| **W1** | B1 + B2 + F1 登录/权限菜单 | 认证/用户/权限/审计；登录页/菜单 | 登录成功；5 开关生效；无权限 403；会话/CSRF 测试 |
| **W2** | B3 + B4 + B5 + F2 | 记录/状态/材料/页面 | 新建→上传四类→自动已处理；列表/详情/缺失项可见 |
| **W3** | B6 + F3 + B7 启动 | 确认/历史/导出任务 | `ac_check` 确认→已报销；历史筛选；导出任务能建 |
| **W4** | B7 完成 + F4 + T1 e2e/部署 | 导出 ZIP/后台/验收 | 全链路 e2e；`docker compose up`；备份/恢复可演练 |

**依赖图（文字版）**：

```text
C0 ──▶ B1 ──▶ B2
 │      │
 │      ├──▶ B3 ──▶ B4 ──▶ B5 ──▶ B6
 │      │             │       │
 │      │             └──▶ B7 ◀┘
 │      └──▶ F1 ──▶ F2 / F3 / F4
 └──▶ T1（贯穿）
```

---

## 4. 接口契约清单

### 4.1 HTTP（OpenAPI 唯一来源）

按 v1.4 §8 的 25 个端点（含 `/api/health`）；`api/openapi.yaml` 是唯一来源。分组：

- 认证：`/api/auth/login|logout|me|password`
- 记录：`/api/records`、`/api/records/{id}`、`/api/records/counts`
- 材料：`/api/records/{id}/materials`、`/api/materials/{mid}`、`/api/materials/{mid}/file`
- 确认/撤回/提交：`/api/records/{id}/confirm|withdraw|submit`
- 导出：`/api/exports`、`/api/exports/{id}`、`/api/exports/{id}/download`
- 后台：`/api/admin/users`（GET/POST）、`/api/admin/users/{id}/status`、`/api/admin/users/{id}/permissions`、`/api/admin/logs`
- 健康：`/api/health`

### 4.2 Go service interfaces（内部边界）

```go
type AuthService interface {
    Login(ctx context.Context, id, password string) (Session, error)
    Logout(ctx context.Context, sessionID string) error
    Me(ctx context.Context, sessionID string) (User, error)
    ChangePassword(ctx context.Context, userID, oldPassword, newPassword string) error
}

type UserService interface {
    List(ctx context.Context, q UserQuery) (UserPage, error)
    Create(ctx context.Context, in CreateUser) (User, error)
    SetStatus(ctx context.Context, userID string, active bool) error
    SetPermissions(ctx context.Context, userID string, p Permissions) error
}

type RecordService interface {
    List(ctx context.Context, q RecordQuery) (RecordPage, error)
    Get(ctx context.Context, id string) (RecordDetail, error)
    Create(ctx context.Context, in CreateRecord) (Record, error)
    Update(ctx context.Context, id string, in UpdateRecord) (Record, error)
    Delete(ctx context.Context, id string) error
    Withdraw(ctx context.Context, id string) (Record, error)
    Submit(ctx context.Context, id string) (Record, error)
    Confirm(ctx context.Context, id string) (Record, error)
    Counts(ctx context.Context) (Counts, error)
}

type MaterialService interface {
    Upload(ctx context.Context, invoiceID string, kind MaterialType, f FileUpload) (Material, error)
    Delete(ctx context.Context, materialID string) error
    Open(ctx context.Context, materialID string) (io.ReadCloser, Material, error)
}

type StatusService interface {
    Recalc(ctx context.Context, invoiceID string) (Status, error)
    Issues(ctx context.Context, invoiceID string) ([]Issue, error)
}

type ExportService interface {
    Create(ctx context.Context, category Category) (ExportTask, error)
    Get(ctx context.Context, taskID string) (ExportTask, error)
    Open(ctx context.Context, taskID string) (io.ReadCloser, ExportTask, error)
}
```

### 4.3 Repository / Storage / Worker

```go
type UserRepo interface { GetByID; UpdatePermissions; SetStatus; List }
type InvoiceRepo interface { Create; Get; List; Update; Delete; Counts }
type MaterialRepo interface { Insert; ListByInvoice; Get; SoftDelete }
type CmtLogRepo interface { Append; List }
type ExportRepo interface { Create; Get; UpdateStatus; ListPending }

type FileStore interface {
    Save(ctx context.Context, invoiceID, materialID, ext string, r io.Reader) (StoredFile, error)
    Open(ctx context.Context, relPath string) (io.ReadCloser, error)
    Delete(ctx context.Context, relPath string) error
}

type ExportWorker interface { Run(ctx context.Context) }
```

**规则**：service 只依赖 interface，不依赖实现；repo 不 commit；storage 不碰业务字段；worker 只调 `ExportService`。

---

## 5. Epic / Task / Subtask

> 每个 Task 的“接口”是**该 Task 必须遵守/交付的契约**；“测试”是**该 Task 自己的验收**，不是最后才补。

### C0 契约与骨架 — BE1

**目标**：让前后端在 W0 就能按契约编译，后续模块只填实现。

#### C0-T1 OpenAPI 3.0 + TS 类型生成
- **Owner**：BE1（FE1 co-review）
- **依赖**：无
- **接口**：`api/openapi.yaml`；生成 `internal/api/generated.go`、`web/src/types/api.d.ts`
- **交付**：25 个端点（含 `/api/health`）、DTO、错误格式（RFC 7807）、分页/时间约定、Cookie/CSRF 约定；`oapi-codegen` + `openapi-typescript` 脚本；生成物提交。
- **验收**：`openapi.yaml` 通过 lint；生成物可编译；前端能 import 类型；CI 检查生成物 diff。
- **测试**：OpenAPI schema 校验；生成物 diff 检查。
- **并行**：C0-T2/T3 可同时做；F1-T1 可基于骨架先起壳。

#### C0-T2 Go interface 契约
- **Owner**：BE1
- **依赖**：C0-T1
- **接口**：`internal/services/contracts.go`、`internal/repositories/contracts.go`、`internal/storage/contracts.go`
- **交付**：§4.2/4.3 的 interface；`var _ X = (*x)(nil)` 编译期断言；空实现/panic stub 供并行开发。
- **验收**：`go build ./...` 通过；模块之间只 import interface/DTO。
- **测试**：interface 编译断言；依赖方向 lint（禁止反向 import）。
- **并行**：B1–B7 可先按 interface 写 mock/测试。

#### C0-T3 数据库迁移与初始化
- **Owner**：BE1
- **依赖**：C0-T2
- **接口**：`migrations/0001_user.sql`、`0002_invoice.sql`、`0003_cmt_log.sql`；`internal/db`
- **交付**：三库 DDL、索引、`ATTACH`、`journal_mode=DELETE`、`busy_timeout`；`MaxOpenConns(1)`、`ATTACH`/PRAGMA 只设一次；`id_seq` 计数表；`inv_type CHECK 0–3`、`cmt_type 0–10`；管理员 seed。
- **验收**：空目录启动自动建库；迁移可重复执行；三库可 `ATTACH`；`/api/health` 检查通过。
- **测试**：迁移 up/down（或幂等）测试；三库事务 smoke test。
- **并行**：C0-T1/T2 后立即做；B1/B2 依赖。

#### C0-T4 CI + Docker/Compose 骨架
- **Owner**：BE1（QA1 co-owner）
- **依赖**：C0-T1/T3
- **接口**：`.github/workflows/ci.yml`、`automation/Dockerfile`、`docker-compose.yml`
- **交付**：gofmt/vet/test、生成物 diff、前端 typecheck/test/build、契约测试/e2e 占位；单容器同源；health 深检查（三库 + 迁移）。
- **验收**：PR 触发 CI；`docker compose up` 能打开登录页；`/api/health` 200。
- **测试**：CI dry-run；容器健康检查。
- **并行**：可与 B1 同时；W0 退出条件。

#### C0-T5 接口规则与 ADR
- **Owner**：BE1
- **依赖**：C0-T2
- **接口**：`docs/decisions/0001-interface-boundaries.md`、PR 模板
- **交付**：§1.2 依赖矩阵、契约变更流程、DoD、PR 模板。
- **验收**：新 PR 按模板填写；违反依赖方向的 import 能在 review/lint 被发现。
- **测试**：依赖方向 lint 规则；PR 模板检查（人工）。

---

### B1 认证 — BE2

**目标**：登录、会话、CSRF、改密；为 B2/B6 提供当前用户。

#### B1-T1 用户仓储与密码哈希
- **Owner**：BE2
- **依赖**：C0-T2/T3
- **接口**：`UserRepo`；`internal/core/security` 哈希
- **交付**：`users` 读写、`pass_hash`、argon2id（m=64MiB、t=3、p=2）、8–64 校验。
- **验收**：正确密码通过；错误密码拒绝；密码不落日志/明文。
- **测试**：哈希/校验表驱动；错误密码；用户不存在。
- **并行**：B2-T1 可先用 seed 用户。

#### B1-T2 登录/登出/me/改密 API
- **Owner**：BE2
- **依赖**：B1-T1、C0-T1
- **接口**：`AuthService`；4 个 `/api/auth/*` 端点
- **交付**：登录成功写签名 Cookie；登出清 Cookie；`me` 返回用户+权限；改密；双提交 Cookie + `X-CSRF-Token`；每请求校验 `status` 与 `pwd_changed_at`；登录失败写 `cmt_log(7)`。
- **验收**：未登录 401；登录后 200；Cookie HttpOnly/SameSite=Lax；CSRF 校验。
- **测试**：登录/登出/me/改密；错误密码；过期会话；CSRF 缺失。
- **并行**：F1-T3 可先按 OpenAPI 写登录页。

#### B1-T3 认证测试与契约
- **Owner**：BE2（QA1 co）
- **依赖**：B1-T2
- **接口**：`AuthService` 契约测试
- **交付**：表驱动测试；Cookie/CSRF 测试；限速 5 次/分与失败 10 次锁 15 分；与 OpenAPI 对齐。
- **验收**：CI 绿；无权限/未登录路径覆盖。
- **测试**：见上。
- **并行**：与 B2 并行。

---

### B2 用户/权限/审计 — BE2

**目标**：后台用户管理、5 开关、权限中间件、`cmt_log` 查询。

#### B2-T1 用户管理 API
- **Owner**：BE2
- **依赖**：B1-T1、C0-T1
- **接口**：`UserService`；`/api/admin/users*`
- **交付**：列表/新建/禁用/改权限；仅 `ac_set`；系统生成随机 10 位账号（冲突重试）；新建默认 `ac_cmt=1`、`ac_list=1`；启用/禁用写 `cmt_log(9)`、新建写 `cmt_log(10)`。
- **验收**：无 `ac_set` 403；账号为 10 位且唯一；新建用户默认权限正确；禁用后不能登录且现有会话立即 401。
- **测试**：权限矩阵；重复 id；不存在用户。
- **并行**：F4-T2 可按 OpenAPI 先写页面。

#### B2-T2 权限中间件与矩阵
- **Owner**：BE2
- **依赖**：B2-T1
- **接口**：`RequirePermission(flag)`；`/api/auth/me` 的 permissions
- **交付**：5 开关映射到路由；前端菜单数据。
- **验收**：每个端点 × 每个开关的 403/2xx 符合矩阵；前端隐藏不等于后端放行。
- **测试**：权限矩阵表驱动（重点）。
- **并行**：B3–B7 的路由可先挂中间件。

#### B2-T3 `cmt_log` 写入/查询 + 后台日志 API
- **Owner**：BE2
- **依赖**：C0-T3
- **接口**：`CmtLogRepo`；`/api/admin/logs`
- **交付**：`Append(cmt_type,target_type,invoice_id,actor)`；与业务写同事务；按人/类型/时间筛选/分页。
- **验收**：创建/更新/撤回/提交/确认/导出/权限变更/删除/启用禁用/新建用户都有记录；`target_type` 正确。
- **测试**：每种 `cmt_type` 一条；分页/筛选；索引命中（explain）。
- **并行**：B3/B5/B6/B7 在动作完成后调用 `Append`。

#### B2-T4 权限/审计测试
- **Owner**：BE2（QA1 co）
- **依赖**：B2-T1/T2/T3
- **接口**：同上
- **交付**：权限矩阵 e2e、审计记录断言。
- **验收**：AC-02/AC-03/AC-11/AC-18 通过。
- **测试**：见上。
- **并行**：与 B3 并行。

---

### B3 记录 — BE1

**目标**：发票主数据 CRUD、列表/详情/搜索；`id` 唯一、`code` 可重复。

#### B3-T1 发票模型/仓储 + 12 位 ID 生成器
- **Owner**：BE1
- **依赖**：C0-T2/T3
- **接口**：`InvoiceRepo`；`internal/platform/id`
- **交付**：`invoices` 读写；`id = YYYYMMDD + 4 位当日序号`；同事务 `id_seq` 取号，9999 用尽报错；并发安全；`code` 非唯一索引。
- **验收**：ID 唯一、可排序；同日并发不撞；`code` 重复允许。
- **测试**：并发 ID 生成；重复 `id`；`code` 重复。
- **并行**：B4/B5 依赖此 repo 接口。

#### B3-T2 记录 CRUD/列表/详情/搜索 API
- **Owner**：BE1
- **依赖**：B3-T1、C0-T1
- **接口**：`RecordService`；`/api/records*`
- **交付**：创建/编辑/删除/列表/详情/搜索/分页；权限过滤（owner/`ac_check`/`ac_set`）。
- **验收**：CRUD 正常；未处理/已处理可编辑；已报销只读；无权限 403。
- **测试**：CRUD；分页/筛选；404/409；权限。
- **并行**：F2-T1/T2 可先写页面。

#### B3-T3 字段校验
- **Owner**：BE1
- **依赖**：B3-T2
- **接口**：`schemas` 校验 + `domain` 规则
- **交付**：金额 >0、两位小数；日期合法；`code` 可空/可重复；`id` 服务端生成；`seller`/`buyer` ≤200、`tip` ≤500、`code` ≤32。
- **验收**：非法金额/日期返回 400；小数超过两位拒绝；`id` 不接受客户端传入。
- **测试**：表驱动边界（0、负数、1.234、闰年、空 code）。
- **并行**：B4 使用同一校验结果。

#### B3-T4 记录测试与契约
- **Owner**：BE1（QA1 co）
- **依赖**：B3-T2/T3
- **接口**：`RecordService`
- **交付**：单测 + 契约测试 + OpenAPI 对齐。
- **验收**：AC-08/AC-09 通过；生成物 diff 绿。
- **测试**：见上。
- **并行**：与 B4 并行。

---

### B4 状态/完整性 — BE1

**目标**：四类材料矩阵、三态推导、重算、缺失项；**唯一**状态写入口。

#### B4-T1 完整性矩阵 domain
- **Owner**：BE1
- **依赖**：C0-T2
- **接口**：`internal/domain/completeness`
- **交付**：实物/非实物 × 四类必需矩阵；`MaterialSet` 输入，纯函数输出 missing/complete。
- **验收**：矩阵所有组合正确；非实物 usage 不要求；实物缺 usage → 未处理。
- **测试**：表驱动覆盖 2×2^4 关键组合。
- **并行**：无外部依赖，W0 即可写。

#### B4-T2 三态推导/重算/缺失项
- **Owner**：BE1
- **依赖**：B4-T1、B3-T1、B5-T1（MaterialRepo；可先用 fake 先行）
- **接口**：`StatusService.Recalc/Issues`
- **交付**：`inv_type` 0/1/2 推导 + 3 待修订（跳过判定）；已报销终态；缺失项列表；重算幂等。
- **验收**：材料齐全→已处理；删必需材料→未处理；已报销不重算回退。
- **测试**：状态机表驱动；幂等；并发重算。
- **并行**：B5/B6 调用 Recalc。

#### B4-T3 触发点集成与表驱动测试
- **Owner**：BE1（QA1 co）
- **依赖**：B4-T2、B5-T2
- **接口**：`StatusService`
- **交付**：新建/上传/删除/改类型/详情纠正/撤回/提交触发重算；事务内更新 `update_time`。
- **验收**：AC-07 通过；材料失败不改变状态。
- **测试**：触发点 e2e；并发删除/重算。
- **并行**：与 B5 并行。

---

### B5 材料/存储 — BE2

**目标**：四类材料上传/下载/删除；文件只在 FileStore 里读写。

#### B5-T1 FileStore 接口与本地实现
- **Owner**：BE2
- **依赖**：C0-T2
- **接口**：`FileStore`
- **交付**：`data/files/{invoice_id}/{uuid}.{ext}`；uuid = `material.id`（32 位 hex）；`path` 相对 `FILES_DIR`；路径 `resolve()` 必须在根内；临时文件 + 原子 rename。
- **验收**：正常读写；路径穿越拒绝；同名不覆盖；失败清理临时文件。
- **测试**：路径穿越、权限、原子性、短写。
- **并行**：B5-T2/T3 依赖。

#### B5-T2 上传 API 与校验
- **Owner**：BE2
- **依赖**：B5-T1、B3-T1
- **接口**：`MaterialService.Upload`；`POST /api/records/{id}/materials`
- **交付**：multipart；大小 50MB；扩展名白名单；magic bytes；非空；sha256；写材料行；同事务重算。
- **验收**：空/超大/伪造扩展名/路径穿越拒绝；成功返回最新状态。
- **测试**：上传矩阵；失败回滚；重复上传多份。
- **并行**：F2-T3 可先写上传组件。

#### B5-T3 下载/删除/软删除/孤儿清理
- **Owner**：BE2
- **依赖**：B5-T2
- **接口**：`MaterialService.Open/Delete`；`GET /api/materials/{mid}/file`
- **交付**：鉴权下载；软删除；删最后一份必需材料→未处理；删除时文件保留，由清理命令统一删。
- **验收**：无权限 403；文件缺失 404；删材料后状态正确。
- **测试**：下载权限；删除最后材料；孤儿清理。
- **并行**：B6 确认前调用 `Open` 校验。

#### B5-T4 材料测试
- **Owner**：BE2（QA1 co）
- **依赖**：B5-T2/T3
- **接口**：`MaterialService`
- **交付**：单测 + 契约测试 + 并发测试。
- **验收**：AC-07 通过；上传失败不改状态。
- **测试**：见上。
- **并行**：与 B6 并行。

---

### B6 确认/历史 — BE2

**目标**：`ac_check` 最终确认；历史/计数/权限过滤。

#### B6-T1 最终确认 API/CAS
- **Owner**：BE2
- **依赖**：B3-T2、B4-T2、B5-T3
- **接口**：`RecordService.Confirm`；`POST /api/records/{id}/confirm`
- **交付**：`ac_check`；实际校验材料；`UPDATE ... WHERE id=? AND inv_type=1`；待修订不可确认（409）；写 `finish_date`；`cmt_log(4,0,id)`。
- **验收**：未处理 409/400；无 `ac_check` 403；并发只成功一次；重复确认不改首次时间。
- **测试**：确认矩阵；并发；提交者无 `ac_check`。
- **并行**：F3-T1 可先写弹窗。

#### B6-T2 历史/计数/权限过滤
- **Owner**：BE2
- **依赖**：B3-T1、B2-T2
- **接口**：`HistoryService`；`GET /api/records`、`/api/records/counts`
- **交付**：按状态（0/1/2/3）/日期/金额/类型/关键词（`q`）/排序（`sort`）筛选；分页；可见范围 `ac_check`/`ac_set` 全部、`ac_list`/`ac_cmt` 自己、皆无 403；计数同口径（`pending_revision` 单列）。
- **验收**：AC-03 通过；列表与导出范围同口径。
- **测试**：权限过滤；分页；计数。
- **并行**：F3-T2 可先写页面。

#### B6-T3 确认/历史测试
- **Owner**：BE2（QA1 co）
- **依赖**：B6-T1/T2
- **接口**：`RecordService.Confirm`/`HistoryService`
- **交付**：确认/历史契约测试 + 并发测试。
- **验收**：AC-05/AC-06/AC-13 通过。
- **测试**：见上。
- **并行**：与 B7 并行。

---

### B7 导出 — FL1

**目标**：`export_tasks` + worker + ZIP；三类布局；失败不假装成功。

#### B7-T1 `export_tasks` 仓储/服务
- **Owner**：FL1
- **依赖**：B3-T1、B4-T2
- **接口**：`ExportRepo`、`ExportService.Create/Get`
- **交付**：任务创建；快照 `record_ids`（排除待修订）；`category` 0/1/2；同类别 pending/running 409；`created_by`。
- **验收**：无记录 422；重复任务 409；任务状态正确。
- **测试**：重复/空类别/权限。
- **并行**：F4-T1 可先写导出页。

#### B7-T2 Worker + ZIP 布局
- **Owner**：FL1
- **依赖**：B7-T1、B5-T3
- **接口**：`ExportWorker`、`domain/zip_layout`
- **交付**：worker 状态机；逐文件 ZIP；三类布局（`category` 0/1/2）；`.part` 原子改名；失败写 error。
- **验收**：AC-10 通过；不完整包不标成功；导出中状态变化不影响本次归类。
- **测试**：三类 ZIP 内容；材料缺失；大文件流式。
- **并行**：与 F4-T1 并行。

#### B7-T3 下载/清理/重启恢复
- **Owner**：FL1
- **依赖**：B7-T2
- **接口**：`ExportService.Open`；`GET /api/exports/{id}/download`
- **交付**：鉴权下载（仅创建者）；启动把残留 pending/running → failed；清理 `.part`；ZIP 保留 7 天。
- **验收**：下载权限；重启后任务状态明确；临时包清理。
- **测试**：重启恢复；下载 404/403。
- **并行**：与 T1-T3 联动。

#### B7-T4 导出测试
- **Owner**：FL1（QA1 co）
- **依赖**：B7-T2/T3
- **接口**：`ExportService`
- **交付**：单测 + e2e 导出。
- **验收**：AC-10/AC-12 通过。
- **测试**：见上。
- **并行**：W4 收尾。

---

### F1 前端基础 — FE1

**目标**：Vue 3 壳、路由、登录态、权限菜单、API client、生成类型。

#### F1-T1 Vue/Vite/Element Plus 壳
- **Owner**：FE1
- **依赖**：C0-T4
- **接口**：`web/` 工程
- **交付**：Vite + Vue 3 + TS + Element Plus；布局/侧栏/路由；构建产物 `web/dist`。
- **验收**：`npm run build` 通过；Go 能托管 dist；页面可打开。
- **测试**：构建；基础渲染。
- **并行**：W0 即可。

#### F1-T2 API client + 生成类型 + Auth store
- **Owner**：FE1
- **依赖**：C0-T1
- **接口**：`web/src/api`、`web/src/types/api.d.ts`
- **交付**：fetch 封装（Cookie/CSRF/错误码）；生成类型；Auth store；401 跳登录。
- **验收**：类型编译；错误提示统一；Cookie 同源。
- **测试**：client 单测；401/403 处理。
- **并行**：F2/F3/F4 依赖。

#### F1-T3 登录/权限菜单/路由守卫
- **Owner**：FE1
- **依赖**：F1-T2、B1-T2
- **接口**：`/api/auth/*`、`/api/auth/me`
- **交付**：登录页；`PermissionMenu`；`RequirePermission` 路由；403 页。
- **验收**：5 开关控制菜单/路由；直接输 URL 也拦截；刷新保持登录。
- **测试**：路由守卫；菜单渲染；登录流程。
- **并行**：W1 与 B1/B2 同步。

---

### F2 记录/材料页面 — FE1

**目标**：列表、表单、详情、材料上传/下载、缺失项。

#### F2-T1 列表/四 Tab/计数
- **Owner**：FE1
- **依赖**：F1-T3、B3-T2
- **接口**：`/api/records`、`/api/records/counts`
- **交付**：未处理/已处理/已报销/待修订四 Tab；计数（含 `pending_revision`）；筛选/分页；状态标签。
- **验收**：切换 Tab 数据正确；计数与列表一致；空态。
- **测试**：列表渲染；筛选；分页。
- **并行**：W2。

#### F2-T2 新建/编辑表单
- **Owner**：FE1
- **依赖**：F2-T1、B3-T3
- **接口**：`POST/PATCH /api/records`
- **交付**：字段校验；金额两位小数；`code` 可重复；`id` 只读；错误定位到字段。
- **验收**：非法输入提示；成功后跳详情；`id` 不可编辑。
- **测试**：表单校验；提交成功/失败。
- **并行**：W2。

#### F2-T3 详情/材料上传/缺失项
- **Owner**：FE1
- **依赖**：F2-T2、B5-T2
- **接口**：`/api/records/{id}`、`/materials`
- **交付**：详情；四类材料区；上传/下载/删除；缺失项高亮；状态即时刷新。
- **验收**：上传后状态刷新；删最后材料回未处理；已报销只读。
- **测试**：上传/删除；缺失项；只读。
- **并行**：W2 与 B5 同步。

---

### F3 确认/历史页面 — FE1

**目标**：`ac_check` 确认弹窗；历史四 Tab/筛选/分页。

#### F3-T1 确认弹窗 + 历史页
- **Owner**：FE1
- **依赖**：F1-T3、B6-T1/T2
- **接口**：`/api/records/{id}/confirm`、`/api/records`
- **交付**：确认弹窗（发票 id/金额）；仅 `ac_check` 显示；历史页四 Tab/筛选/分页。
- **验收**：无 `ac_check` 不显示/不能调；确认后移入已报销；历史范围正确。
- **测试**：确认流程；历史筛选；权限。
- **并行**：W3。

#### F3-T2 权限/状态测试
- **Owner**：FE1（QA1 co）
- **依赖**：F3-T1
- **接口**：同上
- **交付**：组件/路由测试；e2e 确认路径。
- **验收**：AC-05/AC-13 通过。
- **测试**：见上。
- **并行**：W3/W4。

---

### F4 导出/后台页面 — FL1

**目标**：导出进度/下载；用户/权限/日志后台。

#### F4-T1 导出页
- **Owner**：FL1
- **依赖**：F1-T3、B7-T1
- **接口**：`/api/exports*`
- **交付**：三类导出按钮；进度轮询；下载；失败原因。
- **验收**：无 `ac_export` 不显示/403；重复导出提示；下载可用。
- **测试**：轮询；失败；权限。
- **并行**：W4。

#### F4-T2 用户/权限页
- **Owner**：FL1
- **依赖**：F1-T3、B2-T1
- **接口**：`/api/admin/users*`
- **交付**：用户列表；新建/禁用；5 开关；保存反馈。
- **验收**：仅 `ac_set`；开关即时生效；审计记录。
- **测试**：权限；开关保存；禁用登录。
- **并行**：W4。

#### F4-T3 日志页 + 页面测试
- **Owner**：FL1
- **依赖**：F4-T2、B2-T3
- **接口**：`/api/admin/logs`
- **交付**：日志表格；按人/类型/时间筛选；分页。
- **验收**：AC-11 可见；无 `ac_set` 403。
- **测试**：筛选/分页；权限。
- **并行**：W4。

---

### T1 测试/集成/部署 — QA1

**目标**：测试夹具、契约测试、e2e、Docker/备份/CI；不是最后才介入。

#### T1-T1 测试夹具
- **Owner**：QA1
- **依赖**：C0-T3
- **接口**：`testing/unit`、`testing/e2e` 夹具
- **交付**：临时 SQLite 三库；seed 用户/记录；Go httptest；前端 Vitest 配置。
- **验收**：测试可重复、无外网、无共享状态。
- **测试**：夹具自测；并行测试隔离。
- **并行**：W0 开始。

#### T1-T2 契约测试
- **Owner**：QA1
- **依赖**：C0-T1/T2
- **接口**：OpenAPI/Go interface/TS 类型
- **交付**：OpenAPI schema 校验；handler 响应契约；生成物 diff；interface 编译断言。
- **验收**：契约漂移即失败；CI 阻断。
- **测试**：见上。
- **并行**：W0/W1。

#### T1-T3 E2E 主链路 + 权限矩阵
- **Owner**：QA1
- **依赖**：W2/W3 模块
- **接口**：Playwright + 真实 Go 进程
- **交付**：登录→新建→上传四类→已处理→确认→历史→导出；权限矩阵；并发确认/删材料。
- **验收**：AC-01–AC-20 主路径；重启/重建持久化。
- **测试**：见上。
- **并行**：W3/W4。

#### T1-T4 Docker/备份/CI/Runbook
- **Owner**：QA1
- **依赖**：C0-T4、T1-T3
- **接口**：`automation/Dockerfile`、`docker-compose.yml`、`scripts/backup.ps1|restore.ps1`
- **交付**：单容器镜像；卷映射；health 深检查；备份/恢复（SIGTERM 优雅停写）；runbook。
- **验收**：干净环境 `docker compose up`；重启/重建/备份恢复后数据完整。
- **测试**：部署演练；恢复后抽样。
- **并行**：W4。

---

## 6. CI 门禁

| 检查 | 命令/工具 | 阻断条件 |
| --- | --- | --- |
| Go 格式 | `gofmt -l` | 有输出 |
| Go 静态 | `go vet ./...` | 失败 |
| Go 测试 | `go test ./...` | 失败 |
| 并发 | `go test -race`（domain/service/repo） | 失败 |
| 契约生成 | `oapi-codegen`/`openapi-typescript` diff | 生成物与提交不一致 |
| 契约测试 | OpenAPI vs handler | 不匹配 |
| 前端类型 | `npm run typecheck` | 失败 |
| 前端测试 | `npm test` | 失败 |
| 前端构建 | `npm run build` | 失败 |
| E2E | Playwright 主链路 | 失败（PR 至少主链路； nightly 全量） |

- 覆盖率报告仅展示，**不设全局硬门槛**；关键 `domain`/`service` 必须有表驱动测试。
- 禁止为了绿改弱测试；禁止跳过契约检查。

---

## 7. 需求补充与设计链接

- 需求基线：[baseline-v1.0.md](../requirements/baseline-v1.0.md)
- 需求补充：[supplement-v1.4.md](../requirements/supplement-v1.4.md)
- 设计：[设计文档-v1.4.md](../design/design-v1.4.md)

**验收优先级**：需求补充 > 基线；设计不替代需求。

---

## 8. 风险与协调

| 风险 | 表现 | 对策 |
| --- | --- | --- |
| **FE1 单点** | F1/F2/F3 三个模块压在 1 人 | FL1 在 W2/W3 补 F3；F2 页面优先主路径 |
| **BE2 负载** | B1/B2/B5/B6 四个模块 | 若 B6 堵，历史查询拆给 BE1；FL1 补 B7 |
| **契约漂移** | 前端按旧字段写、后端改字段 | W0 冻结契约；契约 PR 单独审；生成物 diff 阻断 |
| **跨库事务** | 创建发票+日志一半成功 | 三库 `ATTACH` + `DELETE` journal；同事务；失败回滚 |
| **导出 worker 单进程** | 多副本重复导出 | 单容器单进程；启动恢复；不横向扩 |
| **测试后置** | QA1 等到 W4 才动 | T1-T1/T2 从 W0 开始；契约测试先于实现 |
| **接口“顺手加字段”** | 模块间偷偷加参数 | 只通过 OpenAPI/Go interface；变更先改契约 |
| **权限只藏前端** | 菜单隐藏但接口可调 | 每个接口 `RequirePermission`；403 测试 |

---

## 9. 下一步（W0 开工顺序）

1. **C0-T1** OpenAPI 骨架 + 生成脚本。
2. **C0-T2** Go interface 契约 + 空实现。
3. **C0-T3** 三库迁移 + `ATTACH` + 管理员 seed。
4. **C0-T4** CI + Docker/Compose 骨架。
5. **F1-T1** Vue 壳；**T1-T1** 测试夹具；**T1-T2** 契约测试骨架。

W0 退出条件：**前后端按契约编译、`/api/health` 通、CI 跑起来、空实现可被替换**。达到后再开 W1。
