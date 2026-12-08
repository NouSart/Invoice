# 发票管理系统

> Docker 单机部署的发票报销管理系统：多用户 + 5 个权限开关 + 未处理/已处理/已报销/待修订 + 四类材料 + 最终确认 + 按类导出 ZIP。  
> **当前状态：设计完成，代码未开始**。仓库目前只有需求、设计、任务计划；`src/`、`docker-compose.yml`、数据库迁移都尚未创建，**当前不可运行**。

---

## 目录

- [1. 项目定位](#1-项目定位)
- [2. 当前状态](#2-当前状态)
- [3. 核心功能](#3-核心功能)
- [4. 权限模型](#4-权限模型)
- [5. 状态与材料](#5-状态与材料)
- [6. 技术栈](#6-技术栈)
- [7. 架构与接口边界](#7-架构与接口边界)
- [8. 目录结构](#8-目录结构)
- [9. 数据与持久化](#9-数据与持久化)
- [10. 文档导航](#10-文档导航)
- [11. 快速开始](#11-快速开始)
- [12. 开发协作](#12-开发协作)
- [13. 路线图](#13-路线图)
- [14. 已知限制](#14-已知限制)
- [15. 许可](#15-许可)

---

## 1. 项目定位

发票报销涉及发票、查验结果、支付记录和使用记录等材料。材料分散保存时，容易出现缺失、状态不清、重复报销、导出整理困难。

本系统把一条报销记录作为一个管理单元：

- 一条记录对应一张发票；
- 四类材料决定记录是「未处理」还是「已处理」；
- 只有材料齐全的「已处理」记录，才能由有 `ac_check` 权限的人做**最终确认**，进入「已报销」；
- 支持按未处理/已处理/已报销三类导出 ZIP；
- 业务数据与材料文件全部落在宿主机映射目录，容器重启/重建不丢。

**它不是**：多级审批流、财务付款/银企直连、税务平台自动查验、OCR、复杂组织架构/角色组。这些明确不在本期范围。

---

## 2. 当前状态

| 项 | 状态 |
| --- | --- |
| 需求基线 V1.0 | 完成，已归档为 [baseline-v1.0.md](docs/requirements/baseline-v1.0.md) |
| 需求补充 v1.4 | 完成，见 [supplement-v1.4.md](docs/requirements/supplement-v1.4.md)（v1.3 保留，冲突时以 v1.4 为准） |
| 设计 v1.5 | 完成，见 [design-v1.5.md](docs/design/design-v1.5.md) |
| 任务计划 v1 | 完成（13 模块 / 45 个 Task），见 [tasks-v1.md](docs/plan/tasks-v1.md) |
| `src/` 代码 | **未开始** |
| 数据库迁移 | **未开始** |
| Docker / Compose | **未开始** |
| 当前可运行 | **否** |

设计阶段已经收敛；下一步是 W0（契约与骨架），见 [13. 路线图](#13-路线图)。

---

## 3. 核心功能

| 功能 | 说明 |
| --- | --- |
| 登录/会话 | 用户 `id` + 密码；签名 Cookie；登出；改密 |
| 权限开关 | 5 个布尔开关，逐人配置；服务端每个接口校验 |
| 报销记录 | 新建/编辑/查看/删除；`id` 系统 12 位唯一；`code` 票面代码 |
| 四类材料 | 发票 / 查验 / 支付记录 / 使用记录；每类可多份；上传/下载/删除 |
| 四态判定 | 材料完整性自动判定未处理/已处理；已处理由 `ac_check` 最终确认成已报销；待修订为撤回后的编辑态 |
| 历史 | 四 Tab（含待修订）、筛选、分页、计数；`ac_list` 只看自己，`ac_check`/`ac_set` 看全部 |
| 导出 | 按三类导出 ZIP；`ac_export` 独立授权；失败不生成不完整包 |
| 后台 | 用户、权限开关、操作日志（`cmt_log`） |
| 审计 | 创建/更新/撤回/提交/确认/导出/权限变更/删除全部落 `cmt_log` |

---

## 4. 权限模型

不用固定角色组，用 5 个开关；后台逐人配置。

| 字段 | 含义 | 普通用户默认 |
| --- | --- | --- |
| `ac_cmt` | 可提交/编辑自己的报销、上传材料 | 1 |
| `ac_check` | 可做**最终人工确认**（已处理→已报销）；可看全部 | 0 |
| `ac_export` | 可导出 ZIP | 0 |
| `ac_set` | 可进后台：用户/权限/日志 | 0 |
| `ac_list` | 可查看自己的历史 | 1 |

**关键规则**：

- `ac_check` 是权限，不是状态；“已处理”本身就是“等待最终确认”的状态。
- 提交者没有 `ac_check`，不能确认自己的记录；必须由有 `ac_check` 的人确认。
- 前端隐藏菜单/按钮不是权限；直接调接口必须 403。
- 5 个开关是当前集合，后续可增删；新增权限必须同时更新矩阵与验收。

---

## 5. 状态与材料

```text
新建 ──▶ 未处理 ──必需材料齐全──▶ 已处理 ──ac_check 确认──▶ 已报销（终态）
           │  ▲                    │
       撤回 │  │ 提交（齐→已处理/缺→未处理） │ 撤回
           ▼  │                    ▼
         待修订 ◀──────────────────┘
```

| 费用类型 | 发票 | 查验 | 支付 | 使用 | 结果 |
| --- | --- | --- | --- | --- | --- |
| 实物类 `amo_type=1` | 必需 | 必需 | 必需 | 必需 | 已处理 |
| 非实物类 `amo_type=0` | 必需 | 必需 | 必需 | 不要求 | 已处理 |

- 有效材料 = 材料行存在 + 文件存在 + 可读 + `size>0`。
- 待修订 = 撤回后的编辑态：不参与材料判定，仅 owner 可见，不可确认、不导出。
- 已报销是终态：不可编辑、不可删材料、不可撤销。
- 不新增“待审查/需补充”状态：“待审查”=已处理，“需补充”=未处理。

---

## 6. 技术栈

| 层 | 选型 | 说明 |
| --- | --- | --- |
| 后端 | Go + `chi` + `database/sql` + `slog` | 轻量显式；SQL 手写；不引 ORM |
| 契约 | OpenAPI 3.0 + `oapi-codegen` | HTTP 契约唯一来源；生成 Go 类型/接口 |
| 迁移 | `goose` + SQL 文件 | 三库各自迁移；可重复执行 |
| 前端 | Vue 3 + TypeScript + Element Plus + Vite | 中文后台生态；组件齐全 |
| 前端状态 | Pinia + `@tanstack/vue-query` | 跨页状态 + 服务端缓存 |
| 数据库 | SQLite（三个文件） | `user.db` / `invoice.db` / `cmt_log.db`；`ATTACH` + `DELETE` journal |
| 部署 | Docker Compose 单容器同源 | Go 同时提供 `/api/*` 与 `web/dist` |
| 测试 | Go `testing`/`httptest` + Vitest + Vue Test Utils + Playwright | 单测/契约/e2e |

> 具体版本号在 W0 固化；当前 README 不写未验证的版本。

---

## 7. 架构与接口边界

```text
浏览器（Vue 3 + Element Plus）
   │ HTTP /api（同源 Cookie）
   ▼
internal/api（路由/校验/鉴权/错误）
   ▼
internal/services（auth/user/record/material/status/export）
   ├─ internal/domain（完整性/状态/ZIP/命名）
   ├─ internal/repositories（SQL）
   └─ internal/storage（FileStore）
   ▼
data/db/{user,invoice,cmt_log}.db + data/files + data/exports
```

**只通过接口通信**：

- 前端只认 **OpenAPI 3.0** + 生成的 TS 类型；不直连数据库、不写死内部 URL。
- `api` 只调 service interface；不直接调 repository/storage。
- `service` 只调 repository interface / `FileStore`；不写 SQL、不直接 `os.Open`。
- `worker` 只调 `ExportService`；不直接写 DB/ZIP。
- 模块之间不 import 对方内部实现、不查对方表。
- 契约变更先改 OpenAPI/Go interface/migrations，再改实现。

---

## 8. 目录结构

### 8.1 当前仓库

```text
Invoice/
├─ docs/
│  ├─ requirements/        # 需求基线 + 补充 + 索引
│  ├─ design/              # 设计 v0.1–v1.5 + 已抛弃参考稿 + 索引
│  ├─ plan/                # 分块任务计划 + 索引
│  ├─ development/         # 开发文档（环境/验证）+ 索引
│  ├─ deployment/          # 部署文档 + 索引
│  └─ runbook/             # 运维手册 + 索引
├─ README.md
└─ LICENSE
```

### 8.2 目标结构（W0 开始创建）

```text
Invoice/
├─ src/
│  ├─ server/              # Go：cmd/server + internal/{api,core,db,models,schemas,repositories,services,domain,storage,workers}
│  └─ web/                 # Vue 3 + TS + Element Plus + Vite
├─ testing/                # unit + e2e
├─ automation/             # Dockerfile / build / release
├─ scripts/                # dev / check / backup / restore
├─ docs/                   # 本目录
├─ data/                   # 运行期：db / files / exports（不入库）
├─ .github/workflows/      # GitHub Actions：ci.yml（C0-T4）
├─ docker-compose.yml
├─ .env.example
├─ .dockerignore
├─ .gitignore
└─ README.md
```

### 8.3 文件夹总表（含未创建）

> **状态图例**：**现有** = 已在仓库；**计划中** = 设计/任务已规划、尚未创建；**运行期** = 运行时生成、不入库；**登记后生效** = 非管理员方向目录，须先在 [docs/README.md](docs/README.md) §1.1 登记。  
> **未在表中出现的目录一律视为未规划；不得自行创建。** 唯一例外：`docs/<direction>/` 可由贡献者按 [docs/README.md](docs/README.md) §1.1 登记后创建。其他目录要新增，先改设计 v1.5 与任务计划并获得授权。

| 路径 | 状态 | 放什么 | 不放什么 | 依据 |
| --- | --- | --- | --- | --- |
| `docs/` | 现有 | 文档系统：需求/设计/计划 + 方向目录 | 代码、运行数据、临时笔记 | [docs/README.md](docs/README.md) |
| `docs/requirements/` | 现有 | 需求基线 + 补充 + 索引 | 设计正文、任务正文 | [requirements/README.md](docs/requirements/README.md) |
| `docs/design/` | 现有 | 设计 v0.1–v1.5、已抛弃参考稿、索引 | 需求原文、任务正文 | [design/README.md](docs/design/README.md) |
| `docs/plan/` | 现有 | 任务计划 + 计划索引 | 代码、设计正文 | [plan/README.md](docs/plan/README.md) |
| `docs/development/` | 现有 | 开发文档（环境、验证、Windows TMP） | 部署/运维内容、代码 | [development/README.md](docs/development/README.md) |
| `docs/deployment/` | 现有 | 部署文档（W4 编写） | 代码、运行数据 | [deployment/README.md](docs/deployment/README.md) |
| `docs/runbook/` | 现有 | 运维手册（W4 编写） | 代码、运行数据 | [runbook/README.md](docs/runbook/README.md) |
| `api/` | 现有 | OpenAPI 3.0 契约 `openapi.yaml` | 业务实现、运行数据 | [tasks-v1.md](docs/plan/tasks-v1.md) C0-T1 |
| `docs/<direction>/` | 登记后生效 | 贡献者方向文档：只放文档 + 同结构 README | 代码、运行数据、临时笔记；未登记先建 | [docs/README.md](docs/README.md) §1.1 |
| `src/` | 计划中 | 要运行、要发布的代码 | 文档、测试数据、运行数据 | [design-v1.5.md](docs/design/design-v1.5.md) |
| `src/server/` | 计划中 | Go 服务：`cmd/server` + `internal` + `migrations` | 前端代码、运行数据 | [design-v1.5.md](docs/design/design-v1.5.md) |
| `src/server/cmd/server/` | 计划中 | 唯一入口 `main.go`，只做装配 | 业务实现 | [design-v1.5.md](docs/design/design-v1.5.md) |
| `src/server/internal/` | 计划中 | `api` / `core` / `db` / `models` / `schemas` / `repositories` / `services` / `domain` / `storage` / `workers` | 跨层乱放、直接读写别的模块表 | [design-v1.5.md](docs/design/design-v1.5.md) |
| `src/server/migrations/` | 计划中 | 三库 SQL 迁移（`0001_user.sql` 等） | 运行时 `data/db` 文件 | [design-v1.5.md](docs/design/design-v1.5.md) |
| `src/web/` | 计划中 | Vue 3 + TS + Element Plus + Vite | Go 代码、运行数据 | [design-v1.5.md](docs/design/design-v1.5.md) |
| `src/web/src/` | 计划中 | `main.ts` / `router` / `api` / `stores` / `views` / `components` / `types` / `styles` | 构建产物 `dist` | [design-v1.5.md](docs/design/design-v1.5.md) |
| `testing/` | 计划中 | 只做验证，不进发布物 | 业务实现、镜像内容 | [design-v1.5.md](docs/design/design-v1.5.md) |
| `testing/unit/` | 计划中 | 单测 + 契约测试 | 真进程 e2e | [tasks-v1.md](docs/plan/tasks-v1.md) T1 |
| `testing/e2e/` | 计划中 | Playwright 真进程链路 | 单测/契约测试 | [tasks-v1.md](docs/plan/tasks-v1.md) T1 |
| `automation/` | 计划中 | `Dockerfile` / `build.ps1` / `release.ps1` | 业务代码、运行数据 | [design-v1.5.md](docs/design/design-v1.5.md) |
| `scripts/` | 计划中 | `dev.ps1` / `check.ps1` / `backup.ps1` / `restore.ps1` | 发布产物、业务代码 | [design-v1.5.md](docs/design/design-v1.5.md) |
| `.github/workflows/` | 计划中 | GitHub Actions CI（`ci.yml`） | 业务代码、部署脚本 | [tasks-v1.md](docs/plan/tasks-v1.md) C0-T4 |
| `data/` | 运行期 | `db` / `files` / `exports` | 代码、文档 | [design-v1.5.md](docs/design/design-v1.5.md) |
| `data/db/` | 运行期 | `user.db` / `invoice.db` / `cmt_log.db` | 迁移 SQL | [design-v1.5.md](docs/design/design-v1.5.md) |
| `data/files/` | 运行期 | 材料文件：`{invoice_id}/{uuid}.{ext}` | 元数据、代码 | [design-v1.5.md](docs/design/design-v1.5.md) |
| `data/exports/` | 运行期 | `tmp/*.part`、导出 ZIP | 原始材料、代码 | [design-v1.5.md](docs/design/design-v1.5.md) |

### 8.4 根文件

| 文件 | 状态 | 作用 |
| --- | --- | --- |
| `README.md` | 现有 | 项目入口：定位/状态/功能/导航/路线图 |
| `LICENSE` | 现有 | Apache-2.0 |
| `docker-compose.yml` | 计划中 | 单容器同源部署；卷映射 `data/` |
| `.env.example` | 计划中 | 环境变量样例；不存真实密钥 |
| `.dockerignore` | 计划中 | 构建上下文排除 |
| `.gitignore` | 计划中 | 排除 `data/`、`dist/`、`node_modules/` 等 |

详细任务与文件清单见 [tasks-v1.md](docs/plan/tasks-v1.md)。

---

## 9. 数据与持久化

```text
data/
├─ db/
│  ├─ user.db              # users
│  ├─ invoice.db           # invoices / invoice_materials / export_tasks
│  └─ cmt_log.db           # cmt_log
├─ files/
│  └─ {invoice_id}/{uuid}.{ext}
└─ exports/
   ├─ tmp/{task_id}.part
   └─ {类别}_{yyyyMMdd_HHmmss}.zip
```

- `data/` 不入库；备份要同时覆盖 `data/db` + `data/files`。
- 三库 `ATTACH`；跨库事务用 rollback journal（`DELETE` 模式），不用 WAL（WAL 不支持多库原子提交）。
- 单实例、单进程；SQLite 写串行；不横向扩副本。

---

## 10. 文档导航

| 我想…… | 读这篇 |
| --- | --- |
| 看需求与验收 | [docs/requirements/README.md](docs/requirements/README.md) |
| 看原始需求 V1.0 | [baseline-v1.0.md](docs/requirements/baseline-v1.0.md) |
| 看多用户/权限/确认/审计的补充 | [supplement-v1.4.md](docs/requirements/supplement-v1.4.md) |
| 看当前设计 | [docs/design/README.md](docs/design/README.md) → [design-v1.5.md](docs/design/design-v1.5.md) |
| 看分块任务/多人协作 | [tasks-v1.md](docs/plan/tasks-v1.md) |
| 看开发环境/怎么跑 | [docs/development/README.md](docs/development/README.md) |
| 考古“为什么不是 Python/单库” | [reference-v1.1-python.md](docs/design/reference-v1.1-python.md) 文首 |
| 看历史设计版本 | [docs/design/README.md](docs/design/README.md) |
| 我要加自己方向的文档 | [docs/README.md](docs/README.md) §1.1 权限与目录边界 |
| 看许可 | [LICENSE](LICENSE) |

**读文档的顺序**：需求基线 → 需求补充 → 设计 v1.5 → 任务计划。设计与需求冲突时，先改需求，再改设计；实现不能倒逼需求。

---

## 11. 快速开始

**当前尚不可运行。**

仓库已有 `src/server`（Go module、models、仓储契约、completeness），但还没有数据库迁移、`docker-compose.yml`、种子数据；`src/web` 仍在 PR 中。现在执行 `docker compose up` 或 `go run` 都会失败。

### 11.1 环境要求

| 项 | 要求 | 当前实测 |
| --- | --- | --- |
| Node.js | ≥ 20 | `v24.20.0` |
| npm | ≥ 10 | `11.19.0` |
| Go | 1.27 | `go1.27.4 windows/amd64` |
| Git | ≥ 2.40 | `2.55.0.windows.3` |
| Docker | W4 才需要 | 当前未安装 |
| OS | Windows 11 / Linux | Windows 11，PowerShell 5.1 |

验证：

```powershell
node -v
npm -v
go version

cd src/server
go test ./...
```

完整说明（依赖安装、npm/Go 代理、Windows 下 esbuild 临时目录处理）见 [docs/development/development-v1.0.md](docs/development/development-v1.0.md)。

### 11.2 W0 完成后补

- `docker compose up` 启动与默认访问地址；
- 管理员初始化；
- `data/` 目录与备份/恢复步骤；
- 健康检查与常见故障。

在 W0 完成前，请把本仓库当作**设计与计划仓库**，不要按“可运行系统”验收。

---

## 12. 开发协作

- **契约先行**：先改 OpenAPI / Go interface / migrations，再写实现。
- **短分支 + PR**：`feat/<module>-<task>`；模块 owner review；CI 门禁。
- **接口边界**：见 [7. 架构与接口边界](#7-架构与接口边界)；违反边界不予合并。
- **测试**：单元/契约/e2e 分层；关键 `domain/service` 必须有表驱动测试；覆盖率只展示，不设全局硬门槛。
- **CI**：格式/静态检查/单测/生成物 diff/前端 typecheck/test/build；PR 跑 e2e 主链路，nightly 跑全量。
- **角色**：BE1 / BE2 / FE1 / QA1 / FL1（2 后端、1 前端、1 测试、1 机动全栈）；模块 owner 见任务计划。
- **文档权限**：`requirements/`、`design/`、`plan/` 只由 Git 仓库管理员修改；贡献者在 `docs/<direction>/` 按 [docs/README.md](docs/README.md) §1.1 登记后写自己的方向。

### 12.1 提交与 PR 规范

**主题**

commit 主题与 PR 标题使用同一格式：

```text
<操作英文>_(<相对根目录的位置>):<概括>
```

- 操作英文：动词原形，如 `Add` / `Update` / `Remove` / `Fix` / `Refactor` / `Rename`。
- 位置：改动相对仓库根目录的路径，如 `docs/`、`src/server/internal/api/`、`README.md`；跨多个目录时写最上层公共目录。
- 概括：中文一句话说清改了什么，不超过 50 字。
- 主题不写空格，用 `_` 连接；冒号用半角 `:`，后面不留空格。
- 任务编号（如 `B3-T2`）不写进主题，写在正文“起点”。
- 示例：`Add_docs_(docs/):补充需求、设计与任务计划文档`；`Update_README.md_(README.md):增加提交与PR规范`。

**正文**

正文必须“有始有终、有抉择缘由”，按四段写，缺段要说明原因：

1. **起点**：为什么要改；对应问题、需求条款或任务编号（如 `B3-T2`、`AC-07`）。
2. **过程**：改了哪些文件/接口/表/页面；关键实现选择。
3. **抉择缘由**：有取舍时写备选方案、放弃原因；无取舍写“无备选，单一路径”。
4. **终点**：验证了什么（命令、测试、手工路径）；未验证写明“未验证”；影响面（契约/迁移/权限/数据格式）无变化写“无”。

**示例正文**

```text
起点：README 未定义提交规范，协作时主题格式不一，PR 无法按目录检索。
过程：新增 §12.1；定义主题格式与正文四段；补充示例。
抉择：主题用英文动词 + 相对路径，便于检索；正文用中文，降低沟通成本。
终点：Markdown 渲染检查通过；未跑代码测试（仅文档）；影响面仅文档。
```

---

## 13. 路线图

| 波次 | 内容 | 退出条件 |
| --- | --- | --- |
| **W0** | 契约/骨架：OpenAPI、Go interface、迁移、CI、Docker、前端壳、测试夹具 | 前后端按契约编译；`/api/health` 通；CI 跑起来 |
| **W1** | 认证/用户/权限/审计 + 登录页/权限菜单 | 登录成功；5 开关生效；无权限 403 |
| **W2** | 记录/状态/材料 + 记录/材料页面 | 新建→上传四类→自动已处理；列表/详情/缺失项可见 |
| **W3** | 最终确认/历史/导出任务 + 确认/历史页面 | `ac_check` 确认→已报销；历史筛选；导出任务能建 |
| **W4** | 导出 ZIP/后台页面/e2e/部署 | 全链路 e2e；`docker compose up`；备份/恢复可演练 |

详细 Task、依赖、接口、验收见 [tasks-v1.md](docs/plan/tasks-v1.md)。

---

## 14. 已知限制

1. **`id` 是系统唯一“发票号码”，`code` 只是票面代码**：`code` 可重复；同一张纸质发票可能被录两次。要强防重复，需新增票面号码字段 + 唯一索引（下一版需求）。
2. **三库 + `DELETE` journal**：跨库事务可用，但写并发低于 WAL；不适合高并发多副本。
3. **单容器单进程**：导出 worker 也依赖单进程；不能横向扩副本。
4. **不做 OCR / 税务平台自动查验**：查验材料靠人工上传。
5. **已报销不可撤销**：更正走管理员线下流程。
6. **OFD 不转 PDF**：浏览器只能下载，不能内联预览；PDF/图片可预览。
7. **当前无代码**：以上是设计约束，不是已测试行为；以 W0 之后的实现与 e2e 为准。

---

## 15. 许可

[Apache-2.0](LICENSE)。提交 PR 即表示同意以同一许可授权你的贡献。
