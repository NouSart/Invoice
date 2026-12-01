# 发票管理系统设计文档

> **状态：已抛弃方向（2026-12-01）**  
> 本文是 V1.1 参考稿：Python 3.12 + FastAPI + Vue 3 + 单库 `app.db` + WAL + 单角色。**作为整体技术方向已抛弃**；其中“按用途分层目录、api/services/domain/repositories/storage/workers 分层、Vue 3 + Element Plus、单容器同源、导出任务 + worker、文档体系”被 [v1.3](design-v1.3.md) 采纳。  
> **为什么抛弃（来自对话历史）**：
> 1. **后端语言**：Python 运行时动态内存开销大、有 GIL；我们挂靠的仓库主要使用 Go。
> 2. **权限**：参考稿是单角色/无权限，但项目实际需要访问控制，“全部权限都有像什么话”；改为 5 个权限开关，且这 5 个只是当前集合，后续可变。
> 3. **数据库**：参考稿单库 `app.db` + WAL；本项目要数据隔离、按文本大小/类别分开，改为三个 SQLite 库 + `DELETE` journal（WAL 不支持多个 ATTACH 库的原子提交），接受写并发低、跨库延时后续优化。
> 4. **所有权**：参考稿用 `records.created_by`；本项目按 Q7 不改发票表、暂不加 `owner_id`，所有权从 `cmt_log` 首条创建记录推导，后续再优化。
> 5. **状态/确认**：参考稿是“手动标记已报销”；本项目把“待审查”归入“已处理”、“需补充”归入“未处理”，不新增状态；`ac_check` 只是最终人工确认权限。
> 6. **字段**：参考稿的 `invoice_no`/`invoice_code` 不适用；本项目 `id` 是系统 12 位唯一“发票号码”，`code` 是票面代码、可重复；本期不存票面印刷号码。
> 7. **前端/部署**：Vue 3 + Element Plus 因中文生态、vibecoding 命中率、成本低；单容器因部署更简单；以后遇到问题可能评估 React/AntD。
>
> **仍然有效的部分**：目录按用途分层、后端分层、前端 Vue 3 + Element Plus、单容器同源、导出任务 + worker、文档体系。  
> **当前设计**：[design-v1.3.md](design-v1.3.md) · **需求补充**：[../requirements/supplement-v1.3.md](../requirements/supplement-v1.3.md) · **需求基线**：[../requirements/baseline-v1.0.md](../requirements/baseline-v1.0.md)  
> 原文中的路径是 V1.1 当时状态；`发票管理系统需求文档.md` 已移至 `docs/requirements/baseline-v1.0.md`。  
> **以下为 V1.1 原文，保留作历史参考，不再维护。**

> 版本 V1.1 · 依据《发票管理系统需求文档》V1.0
> 本版变更：一级目录改为按用途分层（`src` / `testing` / `automation` / `scripts` / `docs` / `data`），补充文档体系、结构图/数据传递图与高内聚低耦合约束。
> 本文是概要设计：说明模块职责、核心逻辑、关键流程、目录结构与部署方式，不展开字段级接口和页面细节。

## 1. 目标与范围

系统以单机 Docker 方式运行，集中管理发票报销记录与四类材料（发票、查验、支付记录、使用记录），按材料完整性自动归入「未处理 / 已处理」，已处理记录可人工标记为「已报销」，并支持按三类导出 ZIP。业务数据与文件全部落在宿主机映射目录。

本期不做：多级审批、财务付款、税务平台对接、OCR、复杂组织权限、撤销报销。

## 2. 技术选型

| 项 | 选择 | 理由 |
| --- | --- | --- |
| 后端 | Python 3.12 + FastAPI + Uvicorn | 文件与 ZIP 处理生态成熟，自动生成 OpenAPI，镜像小，单进程部署简单 |
| 前端 | Vue 3 + TypeScript + Element Plus + Vite | 表格、上传、标签、确认框组件齐全，中文后台生态好 |
| 数据 | SQLite + SQLAlchemy 2.0 + Alembic | 单文件数据库随 data 目录整体备份，无额外容器；迁移可版本化 |
| 部署 | 单容器同源（FastAPI 托管前端 dist） | Compose 仅一个服务，同源无 CORS，升级只换一个镜像 |
| 导出 | 任务表 + 后台线程 | 满足处理中状态、防重复提交、失败可明确提示，且不引入队列容器 |
| 认证 | users 表 + 签名 Cookie | 可区分操作人、可停用账号；不做角色与权限分级 |

运行约束：单实例、单进程（`uvicorn --workers 1`）。SQLite 写入串行，导出后台线程也依赖单进程；不要横向扩多副本，否则同一导出任务可能被执行多次。

## 3. 总体架构

两张图的箭头都表示允许的调用/数据方向，反向边一律禁止。

### 3.1 结构图

```
┌──────────────────────────────────────────────────────────────┐
│ 接入层  src/web（Vue 3）                                      │
│ 页面 / 组件 / API client / 导出轮询                           │
└───────────────────────────┬──────────────────────────────────┘
                            │ HTTP /api（同源 Cookie）
┌───────────────────────────▼──────────────────────────────────┐
│ 接口层  api/routes + schemas                                 │
│ 参数校验 / 鉴权 / HTTP 状态 / 错误映射                        │
└───────────────────────────┬──────────────────────────────────┘
                            │ 请求 DTO
┌───────────────────────────▼──────────────────────────────────┐
│ 应用层  services                                              │
│ auth / record / material / status / export                   │
│ 事务边界 / 流程编排 / 状态校验                                │
└──────┬────────────────────┬────────────────────┬─────────────┘
       │                    │                    │
       ▼                    ▼                    ▼
┌─────────────┐      ┌─────────────┐      ┌──────────────────┐
│ domain      │      │ repositories│      │ storage          │
│ 纯规则/纯函数│      │ SQL / ORM   │      │ FileStore 本地   │
└─────────────┘      └──────┬──────┘      └────────┬─────────┘
                            ▼                      ▼
                       SQLite 文件             宿主机目录
                       /data/db/app.db          /data/files
                                                /data/exports
```

- 依赖只能向下；`domain` 没有出边；`api` 不直接连 `repositories` / `storage`。
- `workers/export_worker` 只调用 `export_service`；真正的读写仍走 service → repository/storage。
- `core/` 只放配置、安全、错误、日志，不放业务；`workers` 不直接写库或 ZIP。
- 前后端同源：`/api/*` 为接口，其余路径返回 `src/web/dist/index.html`（Vue Router history 模式）。
- 单容器内不引入 Redis、消息队列或独立 worker 容器；导出用进程内线程。

### 3.2 数据传递图

```
                  ┌──────────────┐
                  │    浏览器     │
                  └──────┬───────┘
        JSON / multipart │
                         ▼
                  ┌──────────────┐
                  │ API 校验/鉴权 │
                  └──────┬───────┘
                         │ 请求 DTO
                         ▼
                  ┌──────────────┐
                  │ Service 事务  │
                  └──┬────┬────┬─┘
                     │    │    │
       ┌─────────────┘    │    └─────────────┐
       ▼                  ▼                  ▼
┌──────────────┐   ┌──────────────┐   ┌──────────────┐
│ Domain 规则   │   │ Repository   │   │ FileStore    │
│ 完整性/状态/  │   │ ORM → SQLite │   │ 流 → 文件     │
│ ZIP 布局      │   │              │   │              │
└──────┬───────┘   └──────┬───────┘   └──────┬───────┘
       │ 规则结果          │ 行/实体          │ 路径/字节
       └─────────┬────────┴──────────────────┘
                 ▼
          ┌──────────────┐
          │ 响应 DTO      │──▶ 浏览器
          └──────────────┘
```

- Service 负责把三路结果组装成响应 DTO；图中为简化未画回边，domain 不产出 JSON，repository 不返回 HTTP，storage 不碰业务字段。
- Repository 管理 `records` / `materials` / `export_tasks` 三张表；storage 只管字节文件；二者不互相调用。
- 文件上传、下载、ZIP 都流式处理；ZIP 先写 `.part` 再原子改名，失败删除临时包。

| 链路 | 数据路径 |
| --- | --- |
| 新建 | JSON → 请求 DTO → record_service → repository → records（初值未处理）→ 详情 DTO |
| 认证 | 凭据 → auth_service → user_repo → users → 签名 Cookie |
| 列表/详情 | 查询条件 → repository → 记录/材料 → 响应 DTO；详情做轻量 `stat` 校验 |
| 上传 | multipart → 临时文件 → FileStore → material 行 → 重算状态 → 响应 |
| 下载 | 浏览器 → API → Service → FileStore（流式读取）→ 浏览器 |
| 状态重算 | 记录 + 材料快照 → domain.completeness/status → `records.status`（service 事务内） |
| 报销 | 请求 → record_service → 实际文件校验 → CAS 更新 `status/reimbursed_*` → 已报销 |
| 导出 | 任务（快照记录 ID）→ Worker → Repository + FileStore + Domain.zip_layout → ZIP → 下载 |

| 边界 | 数据形态 | 约束 |
| --- | --- | --- |
| 浏览器 → API | JSON / multipart | 不信任前端；字段白名单、大小与类型校验 |
| API → Service | 请求 DTO | 不含 ORM、Session、文件句柄 |
| Service → Domain | 不可变快照 | 纯函数输入；无 IO、无框架依赖 |
| Service → Repository | 查询条件 / 实体变更 | 参数化 SQL；不拼字符串 |
| Repository → SQLite | 行 / 实体 | 只做映射，不写业务规则 |
| Service → FileStore | 字节流 / 相对路径 | UUID 文件名；路径必须在 `FILES_DIR` 内 |
| Service → API | 响应 DTO | 不暴露绝对路径、内部字段 |
| ExportService → ZIP | 条目清单 | 原始文件字节；清单由 domain 生成 |

这里的 DTO 指 Pydantic 请求/响应模型，快照指 domain 只读 dataclass，ORM 指 SQLAlchemy 实体；三者不互相冒充。

### 3.3 高内聚低耦合

高内聚：每个模块只有一个变更理由。

| 模块 | 只负责 | 变更理由 |
| --- | --- | --- |
| `src/web` | 页面与交互 | 页面、组件、API client 变化 |
| `api` | HTTP 契约 | 路径、状态码、DTO 变化 |
| `services` | 用例编排 | 事务、调用顺序、补偿变化 |
| `domain` | 业务规则 | 矩阵、状态、ZIP 布局、命名变化 |
| `repositories` | SQL 与映射 | 查询、索引、迁移变化 |
| `storage` | 文件存取 | 落盘、读取、路径校验变化 |
| `workers` | 调度 | 提交、回收、重启恢复变化 |

`schemas` 只做 DTO 形状，`models` 只做表映射，`core/` 一文件一职责（config/security/errors/logging），都不承载业务流程。

判断标准：改状态规则只动 `domain`，换文件存储只动 `storage`，改页面只动 `src/web`，换导出布局只动 `domain.zip_layout`。

前端同分层：`views` 只编排页面，`components` 只做展示/交互，`api` 只封装请求，`stores` 只放跨页状态；页面不直接拼 URL、不直接读 Cookie。

低耦合：依赖单向、契约显式、数据形态不越界。

1. `domain` 只依赖标准库；不 import FastAPI、SQLAlchemy、httpx。
2. `api/routes` 只 import services、schemas、core；`api/deps.py` 只做装配（DB 会话、当前用户），不写业务；routes 不 import models、session、repositories。`main.py`/`cli.py` 是装配入口，可 import 各层，但不写业务。
3. `repositories` 只 import models、db；不 import services、api、domain；按查询意图暴露窄函数，不做万能 CRUD。
4. `storage` 只 import core；不 import models、services、domain。services 只依赖 `storage.base.FileStore` 协议，不直接依赖本地实现；测试可注入内存实现。
5. `workers` 业务上只依赖 `export_service`；不直接操作 DB、文件、ZIP。
6. `services` 不 import api/workers；除 `status_service` 外不互相调用。
7. 禁止循环依赖；后端用 import-linter、前端用 ESLint import/no-cycle，发现反向边或环即失败。
8. 事务只由 service 开启/提交；repository 不 commit，storage 不参与事务；失败由 service 补偿（删除已落盘文件）。
9. 配置由 `core/config` 注入；domain/storage 不在函数内读环境变量，测试可替换临时目录。
10. DTO / domain 快照 / ORM 实体不混用；API 不返回 ORM，domain 不接收 Session。
11. 数据所有权：records/materials/export_tasks 的持久化归 repository；字节文件归 storage；规则归 domain；HTTP 形状归 schemas。跨层只传快照/DTO，不传句柄。

写入权限也按所有权收口（写入者指业务入口，SQL 仍由 repository 执行）：

| 数据 | 唯一写入者 |
| --- | --- |
| `records` 基础信息 | `record_service` |
| `records.status` | `status_service`（新建初值由 DB 默认；报销 CAS 除外） |
| `materials` | `material_service` |
| `export_tasks` | `export_service` |
| `users` | `auth_service` |

## 4. 模块划分

| 模块 | 职责 | 对应需求 |
| --- | --- | --- |
| `api/routes` | 路由、请求校验、鉴权、响应与错误映射 | 6.x |
| `auth_service` | 登录、登出、会话、改密 | 8.3 |
| `record_service` | 记录 CRUD、查询、报销 | 5.3、5.4、6.1 |
| `material_service` | 材料上传、下载、删除、类型与大小校验 | 6.2 |
| `status_service` | 统一重算并写回记录状态 | 5.1、5.2、8.2 |
| `export_service` | 导出任务创建、打包、进度、下载 | 6.4 |
| `domain` | 完整性矩阵、状态推导、ZIP 布局、命名规则 | 5.1、5.2、6.4 |
| `repositories` | 查询构造与持久化，不含业务判断 | — |
| `storage` | 文件落盘、读取、删除、路径校验 | 7.2 |
| `workers` | 线程池提交与回收导出任务 | 6.4 |
| 前端（`src/web`） | 列表/详情/表单/上传/导出轮询 | 6.x |

后端模块均在 `src/server/app/` 下；前端在 `src/web/src/`；测试在 `testing/`。

### 4.1 复用与调用约束

依赖方向、边界契约见 3.3；这里只列复用单点。

1. 状态单点：`status_service.recalc()` 是唯一推导并写回 `records.status`（未处理/已处理）的入口；新建、上传、删除、改类型、详情纠正都调用它。已报销只由报销 CAS 写入。
2. 查询单点：列表、计数、导出共用 `record_repo.build_query(filters)`，保证「列表口径 = 导出范围」。
3. 上传单点：扩展名、大小、非空、文件头校验只在 `material_service.validate()` 一处。
4. 文件单点：所有落盘/读取/删除经 `storage.FileStore`，统一做路径穿越防护，也便于以后替换对象存储。
5. 错误单点：domain/service 抛 `DomainError` 子类，`core/errors.py` 统一转 HTTP 状态与 `{code, message}`。

## 5. 核心业务逻辑

### 5.1 状态机

```
新建 / 材料不全 ──材料齐全──▶ 已处理 ──人工报销──▶ 已报销
       ▲                        │
       └────材料缺失/不可读──────┘        已报销：终态，只读
             或改为实物类
```

状态推导只有一条规则：

```
已报销：reimbursed_at 非空
已处理：reimbursed_at 为空 且 必需材料完整
未处理：其余情况
```

完整性矩阵：

| 费用类型 | 发票 | 查验 | 支付记录 | 使用记录 | 满足后状态 |
| --- | --- | --- | --- | --- | --- |
| 实物类 | 必需 | 必需 | 必需 | 必需 | 已处理 |
| 非实物类 | 必需 | 必需 | 必需 | 不要求 | 已处理 |

- 有效材料 = 数据库有记录、文件存在、可打开读取、大小大于 0；任一不满足视为未提供。
- 非实物类主动上传的使用记录只作补充保存，不参与判定。
- 重算触发点：新建、上传、删除材料、修改费用类型、详情读取发现文件异常时；报销前不重算，直接实际校验材料后用 CAS 写入。
- 列表不逐条读文件（性能考虑）；详情读取做轻量 `stat` 校验并纠正，报销与导出前强制实际打开校验，另提供 CLI 全量校验命令。

### 5.2 报销与删除

报销：

- 仅 `status=processed` 可操作；未处理不展示入口，接口也拒绝。
- 事务内重新校验必需材料；随后条件更新（CAS）：`UPDATE ... WHERE id=? AND status='processed'`，同时写入 `reimbursed_at`、`reimburse_note`、`reimbursed_by`。
- 影响行数为 0 → 409，防止并发下材料被删后仍报销；重复点击不改变首次报销时间。
- 报销后只读：不改类型、不删材料、不编辑基础信息、不删除记录。

删除：

- 未处理/已处理可删，需二次确认；已报销拒绝。
- 先删材料行（外键级联），提交后再删文件；文件删除失败只记日志，不影响业务，孤儿文件由 CLI 清理。
- 删除不可由查看、导出等只读操作触发。

### 5.3 导出规则

| 类别 | 压缩包内容 | 清单 |
| --- | --- | --- |
| 未处理 | 每条记录独立目录；已上传材料按类型放子目录；未上传类型不建空目录 | 类别总清单 + 记录信息清单，缺失必需项标注「未提供」 |
| 已处理 | 仅记录目录 + 必需材料：实物类四类，非实物类三类（不建使用记录目录） | 无任何清单、说明或占位文件 |
| 已报销 | 每条记录目录 + 全部必需材料 | 类别总清单 + 记录信息清单（含报销时间） |

- 任务创建时快照记录 ID 与类别；导出中状态变化不影响本次归类，也不会混入其他类别。
- 目录名 `发票号码_销售方名称`，清理非法字符、截断长度、重名加序号；ZIP 名 `类别_yyyyMMdd_HHmmss.zip`，同一秒重名追加序号，下载重名由浏览器处理。
- 材料必须是原始文件；同名文件加序号；不得用空文件占位。
- 任一材料缺失、不可读或压缩异常 → 整个任务失败并给出原因，删除临时包；不改动任何记录。
- 口径说明：需求 5.2.3 说非实物类的补充使用记录「可保存和导出」，6.4.2/9.3.3 又要求已处理导出不含使用记录。本期按更具体的 6.4.2/9.3.3 执行：材料可保存、页面可看，但已处理/已报销导出只含必需材料；未处理导出含已上传的全部材料。

## 6. 关键流程

### 6.1 新建记录

1. 校验必填、金额大于 0（按分存储）、日期合法；发票号去空格。
2. 发票号唯一性预检；数据库唯一索引兜底，冲突返回 409。
3. 插入记录：未处理、创建人、时间戳。
4. 返回详情（含完整性与缺失项）。

### 6.2 上传材料

1. 校验记录存在且非已报销。
2. 校验扩展名白名单、单文件大小、非空、文件头。
3. 以 UUID 文件名写入临时文件 → 可读校验 → 原子移动到 `files/{record_id}/`。
4. 插入 material 行（原文件名、类型、大小、上传人）。
5. 同事务调用 `status_service.recalc`，更新 `updated_at`，提交。
6. 任一步失败：回滚并删除临时/已落盘文件；返回具体原因。成功后返回最新完整性与状态。

### 6.3 删除材料 / 修改费用类型

1. 校验非已报销。
2. 删除材料行或更新费用类型。
3. 同事务重算状态 → 提交。
4. 删除文件放在提交后；类型变更立即按新矩阵判定。

### 6.4 标记已报销

1. 读取记录，要求已处理。
2. 实际打开校验所有必需材料。
3. CAS 更新状态与报销字段；失败 409。
4. 返回记录，前端从已处理列表移除、进入已报销。

### 6.5 导出

1. `POST /api/exports` 校验类别有记录；无记录返回 422「该类别暂无记录」。
2. 同类别已有 pending/running 任务 → 409，返回现有任务 ID，防重复提交。
3. 写入任务（pending，快照 record_ids）。
4. 后台线程：置 running → 逐条构建 ZIP 到 `exports/tmp/{id}.part` → 原子改名 → done；异常 → failed + error，并删除临时包。
5. 前端每秒轮询任务，显示 processed/total；done 后下载。
6. 启动时把残留的 pending/running 置 failed（提示服务重启需重新导出），并清理 `.part` 文件。

### 6.6 登录

1. 用户名/口令 → bcrypt 校验 → 签发签名 Cookie（HttpOnly、SameSite=Lax，默认 12 小时）。
2. 依赖注入取当前用户；未登录 401。
3. 首次启动无用户时按环境变量创建管理员；提供自助改密。
4. 本期所有登录用户权限相同，不做角色与数据隔离。

## 7. 数据模型

| 表 | 关键字段 |
| --- | --- |
| `users` | id、username（唯一）、password_hash、display_name、is_active、created_at |
| `records` | id、invoice_no、invoice_code、issue_date、seller_name、buyer_name、amount_cents、currency、expense_type、description、status、reimbursed_at、reimburse_note、created_by、created_at、updated_at |
| `materials` | id、record_id、kind、original_name、stored_path、size、mime、uploaded_by、created_at |
| `export_tasks` | id、category、status、record_ids、total、processed、file_name、error、created_by、created_at、finished_at |

- 金额用整数分；币种默认 CNY、不做汇率换算；时间统一 UTC 存储，前端按本地时区展示；导出文件名用本地时间。
- 索引：`records(invoice_no)` 唯一，`records(status, issue_date)`，`records(updated_at)`，`materials(record_id)`，`export_tasks(category, status)`。
- 文件布局：

```
/data/db/app.db
/data/files/{record_id}/{uuid}.{ext}
/data/exports/tmp/{task_id}.part
/data/exports/{类别}_{yyyyMMdd_HHmmss}.zip
```

## 8. 接口概览

| 资源 | 接口 |
| --- | --- |
| 认证 | `POST /api/auth/login`、`POST /api/auth/logout`、`GET /api/auth/me`、`POST /api/auth/password` |
| 记录 | `GET/POST /api/records`、`GET/PATCH/DELETE /api/records/{id}`、`POST /api/records/{id}/reimburse` |
| 计数 | `GET /api/records/counts` |
| 材料 | `POST /api/records/{id}/materials`、`GET /api/materials/{id}/file`、`DELETE /api/materials/{id}` |
| 导出 | `POST /api/exports`、`GET /api/exports/{id}`、`GET /api/exports/{id}/download` |
| 健康 | `GET /api/health` |

列表查询参数：`category`、`q`、`issue_date_from/to`、`amount_min/max`、`expense_type`、`sort`。

## 9. 目录结构与文档体系

### 9.1 一级目录：按「为什么存在」分

一级目录只回答“这批东西为什么存在”，不按语言或前后端分；语言与框架只出现在二级目录（如 `src/server`、`src/web`）。

| 目录/文件 | 为什么存在 | 放什么 | 不放什么 |
| --- | --- | --- | --- |
| `src/` | 要运行、要发布 | `server/`（FastAPI）、`web/`（Vue） | 测试、文档、脚本、运行数据 |
| `testing/` | 只做验证，不进发布物 | 单元、真进程 e2e | 业务实现、镜像内容 |
| `automation/` | 构建与发版 | Dockerfile、build/release 脚本 | 业务代码、运行数据 |
| `scripts/` | 本地起停、体检、备份 | dev/check/backup/restore | 发布产物、业务代码 |
| `docs/` | 文档系统 | 索引、需求、设计、部署、开发、运维、ADR | 代码、临时笔记 |
| `data/` | 运行时状态 | SQLite、材料、导出临时包 | 代码、文档、测试数据 |
| 根文件 | 入口与编排 | compose、env 示例、README、LICENSE | 杂项 |

不预建空目录：没有真实内容的 `experiments/`、`third_party/` 不创建；出现探索代码或 Vendored 依赖时再建，并附 LICENSE 与来源。共享代码不设 `utils/`、`common/` 这类无主目录，必须落到有明确职责的模块。

### 9.2 目录树

```
Invoice/
├── src/                          # 要跑、要发布
│   ├── server/                   # FastAPI 服务（Python）
│   │   ├── pyproject.toml
│   │   ├── alembic.ini
│   │   ├── alembic/versions/
│   │   └── app/
│   │       ├── main.py            # 装配、静态托管、生命周期
│   │       ├── cli.py             # 建号/改密/清理/全量校验
│   │       ├── api/               # deps + routes
│   │       ├── core/              # config/security/errors/logging
│   │       ├── db/                # session(WAL)/base
│   │       ├── models/
│   │       ├── schemas/
│   │       ├── repositories/
│   │       ├── services/          # auth/record/material/status/export
│   │       ├── domain/            # completeness/status/zip_layout/naming
│   │       ├── storage/           # base(协议)/local(实现)
│   │       └── workers/           # export_worker
│   └── web/                       # Vue 3 门户（TS）
│       ├── package.json
│       ├── vite.config.ts
│       └── src/
│           ├── main.ts
│           ├── router/
│           ├── api/
│           ├── stores/
│           ├── views/
│           ├── components/
│           ├── types/
│           └── styles/
├── testing/                       # 只验证，不进发布物
│   ├── unit/                      # 矩阵/状态/命名/ZIP 布局
│   └── e2e/                       # 真进程接口、导出、鉴权
├── automation/                    # 构建与发版
│   ├── Dockerfile
│   ├── build.ps1                  # 前端构建 + 镜像 + 离线包
│   └── release.ps1                # 版本、校验和、产物清单
├── scripts/                       # 本地起停与体检
│   ├── dev.ps1                    # 同起 server 与 web
│   ├── check.ps1                  # lint + test + build + 健康
│   ├── backup.ps1                 # 停写、打包 db/files
│   └── restore.ps1                # 覆盖恢复并自检
├── docs/                          # 文档系统
│   ├── README.md                  # 索引：按问题导航
│   ├── requirements.md            # 需求与验收
│   ├── design.md                  # 本文
│   ├── deployment.md              # 部署、升级、备份恢复
│   ├── development.md             # 本地开发、测试、迁移、约定
│   ├── runbook.md                 # 启停、健康、常见故障
│   └── decisions/                 # ADR
│       ├── 0001-stack.md
│       ├── 0002-export-task.md
│       ├── 0003-account-auth.md
│       └── 0004-export-scope.md
├── data/                          # 运行时挂载，不提交
│   ├── db/
│   ├── files/
│   └── exports/
├── docker-compose.yml
├── .dockerignore
├── .env.example
├── .gitignore
├── README.md
└── LICENSE
```

以上是开工后的目标结构：当前仓库只有需求、设计、README、LICENSE，`src/`、`testing/`、`automation/`、`scripts/`、`data/` 尚未创建。

当前根目录的 `发票管理系统需求文档.md` 与 `设计文档.md` 是两份源文档；落地时分别迁入 `docs/requirements.md`、`docs/design.md`，根目录只保留 `README.md` 作为入口。本文中的路径均按迁移后的结构书写。

`testing/` 先落两类，不追求全覆盖：

- `unit/`：完整性矩阵、三态推导、命名、ZIP 布局；纯函数，最快最稳。
- `e2e/`：新建 → 上传 → 自动已处理 → 报销 → 三类导出，外加重启/重建后的持久化。

前端关键交互（上传、状态标签、二次确认）由 e2e 覆盖，暂不单列组件测试；交互复杂后再加 `testing/web/`。

`scripts/` 是薄封装，不含业务逻辑：

| 脚本 | 做什么 | 什么时候用 |
| --- | --- | --- |
| `dev.ps1` | 同时起 `uvicorn --reload` 与 `vite`，读 `.env`，等 `/api/health` | 本地开发 |
| `check.ps1` | `ruff` + `pytest` + `vue-tsc` + `vite build` + 健康检查 | 提交前、CI |
| `backup.ps1` | 停写 → 打包 `data/db` 与 `data/files` → 启动 → 校验 | 升级前、定期 |
| `restore.ps1` | 停写 → 覆盖目录 → 启动 → 健康与抽样 | 迁移、故障恢复 |

### 9.3 文档体系

文档按“读者要解决什么问题”分，不按文件类型或前后端分。

| 文档 | 回答什么问题 | 什么时候更新 |
| --- | --- | --- |
| `docs/README.md` | 我该看哪一篇？ | 新增、移动、废弃文档时 |
| `docs/requirements.md` | 做什么、边界与验收标准 | 需求变更 |
| `docs/design.md` | 怎么分层、状态怎么算、流程怎么走 | 设计变更 |
| `docs/deployment.md` | 怎么部署、升级、备份恢复 | 部署方式变更 |
| `docs/development.md` | 本地怎么跑、测试、迁移、代码约定 | 工具链或约定变更 |
| `docs/runbook.md` | 起不来、导出卡住、401 怎么查 | 每次故障复盘 |
| `docs/decisions/NNNN-*.md` | 为什么这样定、放弃了什么 | 做决策时新增，不改旧文 |

`docs/README.md` 只做导航：按「我要用 / 我要部署 / 我要开发 / 为什么这样定」分组链接，不写正文。

约定：

1. 单一事实来源：状态矩阵、导出规则等只写一处，其他文档链接过去，禁止复制。
2. 同步更新：接口、状态规则、部署参数变化时，同一提交更新对应文档；README 索引必须可达所有文档。
3. ADR 只增不改：一篇一个决策，包含背景、选项、结论、后果；被推翻时新增 ADR，并在旧文标注 `Superseded by NNNN`。
4. 命名：目录与文件名用 kebab-case，标题用中文；ADR 四位编号；不按语言、不按文件类型分目录。
5. 根目录的文档只留 `README.md`；compose、env 示例、LICENSE 等入口文件保留在根目录，详细文档全部进 `docs/`。

### 9.4 仓库级依赖约束

- `testing/` 可以导入 `src/server`，`src/` 不得反向依赖 `testing/`。
- `automation/`、`scripts/` 只通过命令行入口调用 `src/`，不导入内部模块。
- `src/server` 不直接拼 `data/` 路径，统一经 `storage` 与配置；宿主机路径只出现在 compose 与 env。
- `docs/`、`data/` 不参与构建；`data/` 不进镜像、不进 Git。
- 依赖方向固定为：`scripts/automation → src`、`testing → src`、`docs` 独立。

## 10. 部署与持久化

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
      test: ["CMD", "python", "-c", "import urllib.request;urllib.request.urlopen('http://127.0.0.1:8000/api/health', timeout=3)"]
      interval: 30s
      timeout: 5s
      retries: 3
      start_period: 20s
```

| 变量 | 默认 | 说明 |
| --- | --- | --- |
| `APP_SECRET` | 必填 | Cookie 签名密钥，部署时随机生成 |
| `ADMIN_USERNAME` / `ADMIN_PASSWORD` | admin / 必填 | 首次启动且无用户时创建管理员 |
| `SESSION_TTL_HOURS` | 12 | 登录有效期 |
| `MAX_UPLOAD_MB` | 50 | 单文件上限 |
| `ALLOWED_EXTENSIONS` | pdf,ofd,jpg,jpeg,png | 上传白名单 |
| `DATABASE_URL` | sqlite:////data/db/app.db | 数据库 |
| `FILES_DIR` / `EXPORTS_DIR` | /data/files、/data/exports | 文件目录 |
| `TZ` | Asia/Shanghai | 展示与导出命名 |

- 启动顺序：`alembic upgrade head` → 无用户则创建管理员 → 恢复中断任务 → 启动 Uvicorn。
- 健康检查：数据库 `SELECT 1` + 两个数据目录可写。
- 备份：`docker compose stop app` → 打包 `data/db` 与 `data/files`（两者必须同一时点，构成对应关系）→ 启动。`.env` 与 `APP_SECRET` 另行安全保存。`data/exports` 为临时产物，可不备份。
- 恢复：停止 → 覆盖两个目录 → 启动；升级只替换镜像，数据目录不动。

## 11. 一致性与异常处理

- SQLite 开启 `journal_mode=WAL`、`foreign_keys=ON`、`busy_timeout=5000`；写事务用 `BEGIN IMMEDIATE`，减少锁升级冲突。
- 事务保持短小：文件 IO 在事务外；导出按记录使用独立短会话，避免长时间占用写锁。
- 发票号唯一由数据库索引兜底，捕获 `IntegrityError` 转 409，不静默生成重复记录。
- 报销用条件更新（CAS），与材料删除、状态重算的并发互斥。
- 下载与导出前校验路径 `resolve()` 后仍位于 `FILES_DIR` 内，防止目录穿越。
- 文件失败语义：上传直接拒绝；导出使任务失败；下载返回 404 并提示文件缺失。
- 日志输出 stdout，记录操作、记录 ID、耗时与错误；不记录文件内容、口令、Cookie。

## 12. 实施步骤

| 阶段 | 内容 | 完成标志 |
| --- | --- | --- |
| 1 骨架 | `src/`、`testing/`、`automation/` 骨架、FastAPI、Vue、Dockerfile、Compose、健康检查 | `docker compose up` 可打开登录页 |
| 2 认证 | users 表、登录/登出/改密、管理员初始化 | 未登录 401，登录后进入列表 |
| 3 记录与状态 | CRUD、唯一校验、完整性、三类列表与计数 | 需求 9.1 全部通过 |
| 4 材料 | 上传/预览/下载/删除、重算、只读限制 | 材料变更即时反映到类别 |
| 5 报销 | 二次校验、CAS、二次确认 | 需求 9.2 全部通过 |
| 6 导出 | 任务表、线程、三类布局、进度与失败 | 需求 9.3 全部通过 |
| 7 验收 | 集成测试、import 图检查、重启/重建/备份恢复演练 | 需求 9.4 全部通过 |

## 13. 风险与非目标

- 单进程约束：多副本会重复执行导出；需要扩容时改为独立 worker + 队列。
- SQLite 写并发有限，适合单用户/小团队；写压力上来可换 PostgreSQL（repository 已隔离）。
- 磁盘容量：单文件上限 50 MB，导出临时包会额外占用；启动清理残留，建议监控 `data` 目录。
- 外部原因导致的文件损坏/丢失无法实时感知：详情读取、报销前、导出前会强制校验并纠正，另提供 CLI 全量校验；列表状态可能短暂滞后。
- OFD 不做转 PDF，浏览器无法直接预览，仅提供下载；PDF/图片可内联预览。
- 认证只有单角色，无审计日志、登录锁定、密码找回；对外暴露必须再加 HTTPS 与网关。
- 发票号唯一未结合发票代码，不同票种可能撞号；当前按需求默认只校验号码，撞号时提示人工处理。
- 需求 5.2.3 与 6.4.2/9.3.3 对「非实物类补充使用记录是否导出」存在冲突，本期按严格导出口径实现；若需导出补充材料，应先修订需求。
