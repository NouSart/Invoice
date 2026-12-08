# 发票管理系统设计文档 v1.5

> **状态**：定稿（v1.5）。v1.4 保留为历史；本版相对 v1.4 增加“表列 ↔ Go 字段”对照（§5.5），并修正 `pass_hash` 注释为 argon2id。  
> **需求基线**：[supplement-v1.4.md](../requirements/supplement-v1.4.md)。  
> **读者**：要接手/评审/继续开发这个系统的人。  
> **技术栈**：Go 后端 + Vue 3 + TypeScript + Element Plus + SQLite 三库；单容器同源；Docker Compose。  
> **一句话**：这不是“功能堆叠”，而是一组在**当前约束**下做的取舍；文档里每个“为什么”都比“是什么”更重要。

---

## 0. 写在前面：这套设计为什么长这样

这个系统的目标不复杂：单机 Docker 部署，管理发票与四类报销材料，按材料完整性自动分「未处理 / 已处理 / 已报销」，按类导出 ZIP。复杂的是**边界**：哪些状态该有、哪些权限该拆、数据放一个库还是三个库、金额怎么存、前端用什么。

设计时反复出现的约束是：

1. **需求最初只要求三类业务状态**。多加状态会让列表、导出、验收、页面全部重做；而“待审查”在需求里本来就是“已处理”，“需补充”本来就是“未处理”。v1.4 只额外增加一个“待修订”流程态，不是新业务类别。
2. **权限未来可能无法按规则分组**。与其先定角色组再被现实打脸，不如先用单个开关，谁能做什么直接配。
3. **数据要隔离，但跨库会慢**。三库分开管理更清楚；跨库延时是已知代价，之后解决，而不是现在就合并成一个“大杂烩”。
4. **金额不能用小数**。数据库存小数会带来精度/存储问题；用“分”存整数，前端显示两位小数。
5. **技术选型服务交付**。Go 的性能与静态二进制、Vue 的中文生态与 vibecoding 命中率、单容器部署的简单，都是“当前阶段最省事”的选择，不是“永远正确”的选择。
6. **审计先够用**。`cmt_log` 扩动作代码 + `target_type` 数字代码，比引入完整审计框架便宜；可读性靠文档补。

这份文档不假装这些选择是唯一的；它只说明**当时为什么这么选、放弃了什么、什么情况下会改**。

---

## 1. 设计决策档案

> 每项按“问题 → 备选 → 选择 → 理由 → 代价/何时改”写。理由来自项目负责人的明确回答；没有明说的，不编内心戏。

### D1. 权限用 5 个开关，不用角色组

**问题**：权限怎么表达？固定角色组（管理员/普通用户/审查员）还是每个用户一组布尔开关？

**备选**：
- 角色组：实现简单，页面好写；但未来权限一变，就要加角色/改映射。
- 单开关：`ac_cmt` / `ac_check` / `ac_export` / `ac_set` / `ac_list`，每人一行布尔值。
- 开关 + 角色预设：两者混用，最灵活也最复杂。

**选择**：单个权限开关，不用固定角色组。

**理由（项目负责人）**：
> 考虑到未来实际使用权限可能无法规则划分，因此不考虑角色组而是使用单个权限控制，这样更加方便自定义控制权限。

**代价**：
- 后台要逐人配开关，不能“一键给某角色”；
- 权限组合变多后，页面菜单要按开关动态渲染；
- 5 个开关只是当前情况，之后可能增删。

**何时会改**：权限项超过 10 个、或出现“按部门/按项目”的批量授权需求时，再加角色/策略层，而不是现在预建。

---

### D2. `ac_check` 是“最终人工确认”权限，不是审批流

**问题**：`ac_check` 到底管什么？是“审查报销”的审批流，还是“最后一步确认”的权限？

**备选**：
- A. 审批流：提交 → 待审查 → 通过/退回 → 已处理 → 已报销；需要新状态、审查记录表、退回原因。
- B. 最终确认：`已处理` 就是“材料齐全、等待最后人工确认”；有 `ac_check` 的人执行“确认报销”，直接进入已报销。
- C. 两级：查验 + 审批。

**选择**：B。`ac_check` 只是权限；`已处理` 本身就是“等待最终确认”的状态。

**理由（项目负责人）**：
> `ac_check` 只是在权限控制中出现，这个权限也只是对标需求说明中的“最后的”人工工序——确认报销。  
> “待审查”在需求文稿中指的是“已处理”类别：全部必需材料齐全，且尚未标记为已报销，下一步工序是人工确认。

**代价**：
- 没有“退回/驳回”记录；材料不齐时只能靠完整性自动回到未处理；
- 没有审批意见字段；如需留痕，只能写 `cmt_log` 或后续加字段；
- 提交者没有 `ac_check` 就不能自己确认，必须由有权限的人确认。

**何时会改**：出现“审查不通过、需要填写退回原因、要多人会签”的真实需求时，才加 `review_status` / `invoice_reviews`；现在不加。

---

### D3. 只保留三种状态：未处理 / 已处理 / 已报销

**问题**：要不要“待审查 / 需补充 / 已退回 / 审核中”等状态？

**备选**：
- 三种：未处理（缺材料）、已处理（材料齐、待确认）、已报销（终态）。
- 五种/七种：加待审查、需补充、已退回、审核中等。
- 用 `status` + `review_status` 两个维度。

**选择**：三种。

**理由（项目负责人）**：
> “待审查”其实在需求文稿中指的是“已处理”类别：全部必需材料齐全，且尚未标记为已报销，下一步工序是人工确认；而“需补充”状态与“未处理”状态在定义上是相同的——任一必需材料缺失，系统根据材料完整性自动进入该类别。  
> 当时尝试做更多发票状态，但发现目前只需要这三个即可，否则会比较复杂，需要调整并且重构推倒设计方案。

**代价**：
- 无法表达“已处理但审查被退回”的中间态；
- 审查意见没有地方存（本期不需要）；
- 状态机简单，但业务语义要靠“已处理 = 等待确认”来解释。

**v1.4 追加**：业务类别仍是三态；新增的“待修订”是流程态（`inv_type=3`），由撤回产生、不参与完整性判定、只对 owner 可见。规则见 [supplement-v1.4.md](../requirements/supplement-v1.4.md) §1–§4。

**何时会改**：出现“退回后要保留审查痕迹、且不能直接回未处理”的流程时，才加状态；那时是一次真正的状态机重构。

---

### D4. `id` 是系统唯一“发票号码”，`code` 只存票面代码

**问题**：发票的唯一标识用哪个字段？票面代码可能重复，发票号码（票面）又怎么存？

**备选**：
- A. `code` 当发票号码，唯一索引 `code`。
- B. `id` 系统 12 位唯一，`code` 存票面代码（可重复）。
- C. 再加 `invoice_no` 存票面号码，唯一索引 `code+invoice_no`。

**选择**：B。

**理由（项目负责人）**：
> 在我的设计里面“发票号码”指的是系统对他的唯一认证，也就是 `id` 字段；而 `code` 字段只存储票面（代码）。  
> 考虑到发票的票面代码可能会相同，所以唯一索引等等靠的是数据库的 12 位 `id`。

**落地定义**：
- `id`：系统生成的 12 位唯一编号；项目内称“发票号码”；主键/唯一索引。
- `code`：发票票面代码；可重复；只作业务信息，不建唯一索引。
- 本期**不单独存票面印刷号码**；如果以后要按印刷号码防重复，再加 `invoice_no`。

**代价/风险**：
- 同一张纸质发票可能被录入两次，得到两个不同 `id`；系统靠 `id` 唯一，**不能自动识别票面重复**。
- `code` 可重复，不能当业务唯一键；列表/搜索要按 `id` 或 `code` 模糊查。
- “发票号码”这个词在本项目里指 `id`，不是印刷号码；文档必须写清楚，否则新人会误解。

**何时会改**：需要“同一张发票不能重复报销”的强校验时，加 `invoice_no`（票面号码）+ 唯一索引；`id` 继续做系统主键。

---

### D5. 不加 `owner_id`，所有权从 `cmt_log` 推导

**问题**：发票表要不要 `owner_id`/`created_by` 来记录“谁提交的”？

**备选**：
- A. 加 `owner_id`：查询简单、权限过滤直接、后台修复容易。
- B. 不加：从 `cmt_log` 首条 `cmt_type=0` 推导 owner。
- C. 加 `created_by` 但只做审计，不做权限。

**选择**：B。

**理由（项目负责人）**：
> 因为暂时不太需要，这一块在之后肯定是要优化的，但是现在暂时不。

**代价**：
- 列表/历史要跨库查 `cmt_log`；
- 创建发票 + 写创建日志必须同事务；
- 日志写失败/被删，所有权就丢了；
- 没有 `owner_id`，后台“孤儿记录”修复麻烦。

**何时会改**：用户量/记录量上来，或出现“按提交人筛选”的性能问题，就加 `owner_id`（一列，迁移简单）；这是明确的“以后肯定优化”项。

---

### D6. `cmt_log` 用数字 `target_type`，不用字符串前缀

**问题**：`cmt_log` 只有 `invoice_id` 一列；审查/导出/权限变更怎么记目标？

**备选**：
- A. 字符串前缀：`user:<id>`、`export:<task>`、`invoice:<id>`。
- B. 加 `target_type` 数字列：0 发票 / 1 用户 / 2 导出 / 3 登录 / 4 系统。
- C. 加 `target_type` + `target_id` 两列，重命名 `invoice_id`。

**选择**：B。

**理由（项目负责人）**：
> 用数字代码的便利性明显高于字符串前缀，虽然降低了可读性，但是如果知道字符串含义的话没有影响，反而消耗的内存变少了。  
> 不接受字符串前缀，直接增加表示代码 0、1、2、3、4……

**落地**：
- `cmt_log(target_type, invoice_id, cmt_type, id, time)`。
- `target_type=0` 时 `invoice_id` 是发票 id；1 用户；2 导出任务；3 登录；4 系统。
- `cmt_type` 仍表示动作（0 创建/1 更新/2 撤回/3 提交/4 确认/5 导出/6 权限变更/7 登录失败/8 删除/9 启用禁用/10 新建用户）。

**代价**：
- 可读性靠文档/后台字典；
- `invoice_id` 字段名沿用，但语义是“目标 id”，有命名包袱；
- `target_type` 是新增列，不是纯“只加值”。

**何时会改**：如果后台日志页面需要直接 join 用户/导出表，可能加 `target_id` 或把字段改名；当前保持最小改动。

---

### D7. 金额按“分”存整数

**问题**：金额用小数、字符串还是整数分？

**备选**：
- `DECIMAL/NUMERIC`：语义直观，但 SQLite 存储/计算要小心。
- `REAL`：浮点误差，禁止。
- `INTEGER` 分：精确、排序/求和简单；显示时除 100。

**选择**：`INTEGER` 存分。

**理由（项目负责人）**：
> 因为有小数点在数据库会增加存储难度。

**代价**：
- API/前端要做十进制 ↔ 分的转换；
- 币种小数位不同（JPY 0 位、USD 2 位），本期只支持两位小数/主要币种；
- 导出/报表要统一除以 100。

**何时会改**：做多币种、汇率、或财务对账时，引入金额类型/货币小数位配置；当前不做。

---

### D8. 保留三个 `.db` 文件，不合并成一个库

**问题**：`user.db` / `invoice.db` / `cmt_log.db` 是分开，还是合成一个 `app.db`？

**备选**：
- A. 三个 SQLite 文件：隔离清楚，跨库查询/事务麻烦。
- B. 一个 `app.db`：事务简单、WAL 可用；但表混在一起。
- C. PostgreSQL 多 schema：最干净，但多一个容器/运维。

**选择**：A。

**理由（项目负责人）**：
> 考虑到数据隔离以及文本大小、数据类别，我认为分开是合理的。  
> 比起乱糟糟而且三库合并的糟糕管理效果，我更倾向分开；分开虽然可能会导致数据库沟通延时，但是我将会在之后解决。

**代价**：
- 跨库 JOIN 要 `ATTACH`；外键不能跨文件；
- 跨库事务必须用 rollback journal（见 D9）；
- 备份要同时复制三个库 + `data/files`；
- 跨库查询有延时，之后优化。

**何时会改**：跨库查询成为瓶颈、或需要强事务/多副本时，迁移到 PostgreSQL 单库多 schema；当前先用三库把边界立住。

---

### D9. 三库用 `DELETE` journal，不用 WAL

**问题**：SQLite 用 WAL 还是 rollback journal？

**备选**：
- WAL：单库并发好；但 SQLite 的 WAL 模式**不支持多个 ATTACH 库的原子提交**。
- DELETE/TRUNCATE：多库事务可原子；写并发低。
- 单库 + WAL：放弃三库隔离。

**选择**：三库 + `DELETE` journal + 单进程写串行。

**理由（技术约束 + 项目负责人选择）**：
- 要让“创建发票 + 写 `cmt_log`”在同一个事务里，三库必须用 rollback journal；
- 项目负责人确认：保留三库，接受写并发低一些，跨库延时之后解决。

**代价**：
- 写事务串行，吞吐低于 WAL；
- 不能多副本/多进程写；
- 长事务会阻塞写，代码必须保持事务短小。

**何时会改**：要 WAL/更高并发时，合并单库或换 PostgreSQL；这是架构级变更，不是改 PRAGMA 就能解决。

---

### D10. 新增 `invoice_materials` 表，不把材料塞进发票表

**问题**：四类材料（发票/查验/支付/使用）怎么存？

**备选**：
- A. 发票表加四个字段（每类一个路径/JSON）：简单，但多份、删除、校验都难。
- B. 独立 `invoice_materials` 表：一行一个文件，支持多份/软删除/按类查询。
- C. 只存文件目录，不落库：无法判断“缺哪类”。

**选择**：B。

**理由（设计约束）**：
- 旧需求要求四类材料、每类可多份、可删除、可导出；
- 没有材料表就无法计算“材料是否齐全”，也无法生成 ZIP；
- 独立表让 `status_service` 只查材料行，不碰文件内容。

**代价**：
- 多一张表、多一层 repository；
- 文件与行可能不一致（文件丢了/行还在），需要 `stat`/`sha256` 校验；
- 删除要软删除 + 后台清理孤儿文件。

**何时会改**：材料量很大、要对象存储时，`storage` 换实现，表结构不变。

---

### D11. Go + Vue 3 + Element Plus + 单容器同源

**问题**：技术栈和部署形态怎么选？

**备选**：
- 后端：Python/FastAPI（参考文档） vs Go。
- 前端：Vue 3 + Element Plus（参考文档） vs React + Ant Design。
- 部署：单容器同源 vs 前后端两个容器。

**选择**：Go + Vue 3 + Element Plus + 单容器同源。

**理由（项目负责人）**：
> 1. 性能方面，Python 运行将会严重消耗动态内存，此外 Python 有全局解释器锁（GIL）；我们挂靠的仓库主要使用的 Go 语言。  
> 2. 选择主要考虑了中文生态，使用 vibecoding 时可以显著提高命中率，此外使用成本低；后续如果有新问题可能会采用 React/Ant Design 这一技术栈。  
> 3. 部署更简单（单容器同源）。

**补充理由（权限）**：
> 参考文档其实是需要进行访问控制的，全部权限都有像什么话；而 5 个开关仅仅只是当前情况，我设计时只考虑了这些，随着项目推进随时可能修改。

**代价**：
- Go 的 Web 生态不如 Python/FastAPI 丰富，部分库要自己写；
- Vue 3 后续若换 React/AntD，前端要重写；
- 单容器单进程，不能横向扩副本；SQLite 写串行。

**何时会改**：
- 前端遇到 Element Plus 解决不了的问题 → 评估 React/AntD；
- 后端需要更快的迭代/更多现成库 → 评估 Python 服务拆分；
- 并发/多副本需求上来 → 先拆导出 worker，再考虑 PostgreSQL/多服务。

---

### D12. 采纳参考文档的什么，不采纳什么

参考文档 [reference-v1.1-python.md](reference-v1.1-python.md)（已抛弃方向）是 Python/FastAPI + Vue 3 + 单库 `app.db` + WAL + 单角色。

**采纳**：
- 一级目录按用途分层：`src` / `testing` / `automation` / `scripts` / `docs` / `data`；
- 后端分层：`api` / `services` / `domain` / `repositories` / `storage` / `workers`；
- 前端 Vue 3 + Element Plus + Vite；
- 单容器同源，后端托管 `web/dist`；
- 导出任务表 + 后台 worker；
- 文档体系（requirements/design/deployment/development/runbook/ADR）。

**不采纳**：
- 单角色、无权限：与“需要访问控制”冲突；改为 5 个开关。
- 单库 `app.db` + WAL：与“三库隔离”冲突；改为三库 + DELETE journal。
- 把“审查”做成审批流：与“已处理=等待最终确认”冲突；不新增状态。

**为什么**：参考文档是“单用户/单角色”的基线；本项目要加权限与三库，不能照搬它的数据/权限模型，但它的**目录、分层、前端、部署、导出**是可直接复用的。

---

## 2. 范围与“刻意不做”

### 2.1 本期做

- 多用户登录；5 个权限开关。
- 发票记录 CRUD；`id` 系统 12 位唯一；`code` 票面代码可重复。
- 四类材料上传/下载/删除；`invoice_materials`。
- 三态自动判定；`ac_check` 最终确认；待修订流程态（v1.4，撤回后暂停判定）。
- 历史/筛选/分页；按类导出 ZIP。
- 后台用户/权限/`cmt_log`。
- Docker Compose 单容器；数据/文件落宿主机。

### 2.2 刻意不做（以及为什么）

| 不做 | 为什么 | 什么时候再做 |
| --- | --- | --- |
| 角色组 | 未来权限可能无法规则划分；开关更灵活 | 权限项 >10 或需要批量授权 |
| 待审查/需补充状态 | 待审查=已处理；需补充=未处理；多状态会推倒重设 | 出现“退回要留痕且不能回未处理” |
| `owner_id` | 暂时不需要；之后肯定优化 | 记录量/筛选性能上来 |
| `audit_log` | `cmt_log` + `target_type` 够用 | 需要独立审计查询/合规 |
| 单库 + WAL | 三库隔离优先；WAL 不能跨库原子 | 跨库成为瓶颈/要更高并发 |
| 前后端两容器 | 单容器部署更简单 | 前端需要独立发布/CDN |
| OCR/税务对接 | 需求明确非本期 | 有真实自动查验需求 |
| 已报销撤销 | 旧需求明确不做；避免未定义财务回退 | 有明确更正流程 |
| 多币种汇率 | 本期只存原币金额 | 有外币报销需求 |

---

## 3. 总体架构

```text
Browser（Vue 3 + Element Plus）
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

**为什么模块化单体**：

- 单团队、单部署；报销/材料/状态需要同一事务边界；
- 拆微服务会引入分布式事务、服务发现、重复鉴权；
- 但模块边界按未来可拆服务设计：`api` 不直接连 DB，`domain` 不依赖框架。

**依赖方向**：`api → services → domain/repositories/storage`；反向边禁止。

---

## 4. 目录结构

```text
Invoice/
├─ api/
│  └─ openapi.yaml                   # OpenAPI 3.0 契约（C0-T1）
├─ src/
│  ├─ server/                        # Go
│  │  ├─ go.mod
│  │  ├─ cmd/server/main.go
│  │  ├─ internal/
│  │  │  ├─ api/                     # router/middleware/handlers/response
│  │  │  ├─ core/                    # config/security/authz/errors/logging
│  │  │  ├─ db/                      # open/ATTACH/migrate
│  │  │  ├─ models/                  # DB 行（字段对照见 §5.5）
│  │  │  ├─ schemas/                 # 请求/响应 DTO
│  │  │  ├─ repositories/            # SQL
│  │  │  ├─ services/                # auth/user/record/material/status/export
│  │  │  ├─ domain/                  # completeness/status/zip_layout/naming
│  │  │  ├─ storage/                 # FileStore + local
│  │  │  └─ workers/                # export worker
│  │  └─ migrations/
│  └─ web/                           # Vue 3 + TS + Element Plus
│     ├─ package.json
│     ├─ vite.config.ts
│     └─ src/{main.ts,router,api,stores,views,components,types,styles}
├─ testing/{unit,e2e}
├─ automation/{Dockerfile,build.ps1,release.ps1}
├─ scripts/{dev.ps1,check.ps1,backup.ps1,restore.ps1}
├─ docs/
│  ├─ README.md
│  ├─ requirements/  design/  plan/          # 三个受保护目录 + 各自 README
│  ├─ development/  deployment/  runbook/    # 文档子目录 + 版本文件
│  └─ decisions/                                   # 待登记（C0-T5 需要）
├─ data/{db,files,exports}
├─ docker-compose.yml
├─ .dockerignore
├─ .env.example
├─ .gitignore
├─ README.md
└─ LICENSE
```

**为什么按用途分层**：一级目录回答“这批东西为什么存在”，不是按语言/前后端分；语言只在 `src/server`、`src/web` 出现。

**说明**：`docs/development/`、`docs/deployment/`、`docs/runbook/` 为文档子目录，版本文件为 `*-v1.0.md`；开发 v1.0 已生效（环境要求），部署/运维计划中（W4）。`docs/decisions/` 尚未创建，须先在 [docs/README.md](../README.md) §1.1 登记。

---

## 5. 数据设计

### 5.1 `user.db`

```sql
CREATE TABLE users (
  id            TEXT PRIMARY KEY,              -- 10 位数字，系统生成
  pass_hash     TEXT NOT NULL,                 -- argon2id（m=64MiB,t=3,p=2）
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

理由见 D1/D2；密码 8–64 字符，只存哈希。

### 5.2 `invoice.db`

```sql
CREATE TABLE invoices (
  id           TEXT PRIMARY KEY,               -- 系统 12 位唯一“发票号码”
  code         TEXT NOT NULL DEFAULT '',       -- 票面代码，可重复
  date         TEXT NOT NULL,                  -- YYYYMMDD
  seller       TEXT NOT NULL,
  buyer        TEXT NOT NULL DEFAULT '',
  amount       INTEGER NOT NULL CHECK (amount > 0), -- 分
  currency     TEXT NOT NULL DEFAULT 'CNY',
  amo_type     INTEGER NOT NULL CHECK (amo_type IN (0,1)),
  tip          TEXT NOT NULL DEFAULT '',
  set_date     TEXT NOT NULL,
  update_time  TEXT NOT NULL,
  inv_type     INTEGER NOT NULL DEFAULT 0 CHECK (inv_type IN (0,1,2,3)), -- 0 未处理 / 1 已处理 / 2 已报销 / 3 待修订
  finish_date  TEXT
);

CREATE INDEX idx_invoices_code ON invoices(code);      -- 非唯一
CREATE INDEX idx_invoices_status ON invoices(inv_type, date);
CREATE INDEX idx_invoices_updated ON invoices(update_time);

CREATE TABLE id_seq (
  day  TEXT PRIMARY KEY,               -- YYYYMMDD
  last INTEGER NOT NULL                -- 当天已用序号
);

CREATE TABLE invoice_materials (
  id            TEXT PRIMARY KEY,               -- UUID（32 位 hex），同时作文件名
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

CREATE INDEX idx_materials_invoice
  ON invoice_materials(invoice_id, material_type)
  WHERE deleted_at IS NULL;

CREATE TABLE export_tasks (
  id          TEXT PRIMARY KEY,
  category    INTEGER NOT NULL,             -- 0 未处理 / 1 已处理 / 2 已报销
  status      TEXT NOT NULL,                -- pending/running/done/failed
  record_ids  TEXT NOT NULL,                -- JSON 数组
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

**关键说明**：

- `id` 是系统唯一“发票号码”（D4）；`code` 是票面代码，**不唯一**。
- 本期不存票面印刷号码；同一张发票可能被录两次，系统不能自动识别（D4 代价）。
- `amount` 存分（D7）。
- `invoice_materials` 一行一个文件（D10）；四类可多份，软删除。
- `id` 生成：同事务内 `INSERT INTO id_seq(day,last) ... ON CONFLICT(day) DO UPDATE SET last=last+1 RETURNING last`；`id = day + 4 位序号`；当日 9999 用尽报错，不回绕。

### 5.3 `cmt_log.db`

```sql
CREATE TABLE cmt_log (
  idx          TEXT PRIMARY KEY,            -- 14 位：YYYYMMDDHHMMSS + 2 位序号
  time         TEXT NOT NULL,               -- 14 位
  id           TEXT NOT NULL,               -- 操作者
  cmt_type     INTEGER NOT NULL,            -- 动作代码
  target_type  INTEGER NOT NULL DEFAULT 0,  -- 目标类型
  invoice_id   TEXT NOT NULL DEFAULT ''     -- 目标 id（字段名沿用）
);

CREATE INDEX idx_cmt_log_target ON cmt_log(target_type, invoice_id, time);
CREATE INDEX idx_cmt_log_user   ON cmt_log(id, time);
CREATE INDEX idx_cmt_log_type   ON cmt_log(cmt_type, time);
```

| `cmt_type` | 含义 |
| --- | --- |
| 0 | 创建发票 |
| 1 | 更新发票 |
| 2 | 撤回申请 |
| 3 | 提交/重新提交 |
| 4 | 最终确认（`ac_check`） |
| 5 | 导出 |
| 6 | 权限变更 |
| 7 | 登录失败 |
| 8 | 删除 |
| 9 | 启用/禁用 |
| 10 | 新建用户 |

| `target_type` | 含义 | `invoice_id` 列 |
| --- | --- | --- |
| 0 | 发票 | 发票 id |
| 1 | 用户 | 目标 user id |
| 2 | 导出任务 | export_task id |
| 3 | 登录 | 空 |
| 4 | 系统 | 空 |

理由见 D6：数字代码比字符串前缀省内存、方便；可读性靠本表。

### 5.4 所有权与三库事务

- owner = `cmt_log` 中该 `invoice_id` 最早 `cmt_type=0,target_type=0` 的 `id`（D5）。
- 创建发票 + 写创建日志必须同事务。
- 三库 `ATTACH`；`journal_mode=DELETE`（D9）；`busy_timeout=5000`；写串行。
- 连接池：`MaxOpenConns(1)`、`MaxIdleConns(1)`；`ATTACH` 与 PRAGMA 只在唯一连接上设置一次。
- 所有写操作（创建/更新/删除/撤回/提交/确认/权限变更/启停）都在单事务内完成业务写 + `cmt_log` 写。
- 外键只在单库内；跨库靠应用层。

### 5.5 表列 ↔ Go 字段对照（v1.5）

**规则**

1. `models` 每个字段必须对应一个表列，不得出现非列字段（如 `owner_id`、`file_path`、`readable`）。
2. 列名与字段名不一致的，必须在下表登记；未登记的不允许自行改名。
3. 运行时结果（可读性、owner、缺失项、进度）只出现在 DTO / domain 参数 / service 组装结构，不进 `models`。
4. 建表 SQL 改动必须同步本表；本表未登记的名字视为未定义。

**users（user.db）**

| 列 | SQL | Go 字段 | 取值/格式 |
| --- | --- | --- | --- |
| `id` | TEXT PK | `User.ID` | 10 位数字，系统生成 |
| `pass_hash` | TEXT | `User.PassHash` | argon2id 哈希 |
| `name` | TEXT | `User.Name` | 显示名 |
| `status` | INTEGER | `User.Status` | 0 禁用 / 1 启用 |
| `ac_cmt` | INTEGER | `User.AcCmt` | bool |
| `ac_check` | INTEGER | `User.AcCheck` | bool |
| `ac_export` | INTEGER | `User.AcExport` | bool |
| `ac_set` | INTEGER | `User.AcSet` | bool |
| `ac_list` | INTEGER | `User.AcList` | bool |
| `created_at` | TEXT | `User.CreatedAt` | 14 位 |
| `updated_at` | TEXT | `User.UpdatedAt` | 14 位 |
| `last_login_at` | TEXT | `User.LastLoginAt` | 14 位/空 |

**invoices（invoice.db）**

| 列 | SQL | Go 字段 | 取值/格式 |
| --- | --- | --- | --- |
| `id` | TEXT PK | `Invoice.ID` | 12 位 `YYYYMMDD+4` |
| `code` | TEXT | `Invoice.Code` | ≤32，可空、可重复 |
| `date` | TEXT | `Invoice.IssueDate` | `YYYYMMDD` 8 位 |
| `seller` | TEXT | `Invoice.Seller` | ≤200 |
| `buyer` | TEXT | `Invoice.Buyer` | ≤200 |
| `amount` | INTEGER | `Invoice.Amount` | 分，>0 |
| `currency` | TEXT | `Invoice.Currency` | ISO 4217 |
| `amo_type` | INTEGER | `Invoice.ExpenseType` | 0 非实物 / 1 实物 |
| `tip` | TEXT | `Invoice.Tip` | ≤500 |
| `set_date` | TEXT | `Invoice.CreatedAt` | 14 位 |
| `update_time` | TEXT | `Invoice.UpdatedAt` | 14 位 |
| `inv_type` | INTEGER | `Invoice.InvType` | 0 未处理 / 1 已处理 / 2 已报销 / 3 待修订 |
| `finish_date` | TEXT | `Invoice.ReimburseAt` | 14 位/空 |

**id_seq（invoice.db，仓储内部）**

| 列 | SQL | Go 字段 | 取值/格式 |
| --- | --- | --- | --- |
| `day` | TEXT PK | 仓储内部 `Day` | `YYYYMMDD` |
| `last` | INTEGER | 仓储内部 `Last` | 1–9999 |

**invoice_materials（invoice.db）**

| 列 | SQL | Go 字段 | 取值/格式 |
| --- | --- | --- | --- |
| `id` | TEXT PK | `Material.ID` | 32 位 hex，同时作文件名 |
| `invoice_id` | TEXT | `Material.InvoiceID` | 12 位 |
| `material_type` | TEXT | `Material.Type` | invoice/check/payment/usage |
| `filename` | TEXT | `Material.Filename` | 原始文件名 |
| `path` | TEXT | `Material.Path` | 相对 `FILES_DIR` |
| `mime` | TEXT | `Material.Mime` | MIME 类型 |
| `size` | INTEGER | `Material.Size` | 字节，>0 |
| `sha256` | TEXT | `Material.Sha256` | 上传时摘要 |
| `uploaded_by` | TEXT | `Material.UploadedBy` | 用户 id |
| `created_at` | TEXT | `Material.CreatedAt` | 14 位 |
| `deleted_at` | TEXT | `Material.DeletedAt` | 14 位/空 |

**export_tasks（invoice.db）**

| 列 | SQL | Go 字段 | 取值/格式 |
| --- | --- | --- | --- |
| `id` | TEXT PK | `ExportTask.ID` | 任务 id |
| `category` | INTEGER | `ExportTask.Category` | `ExportCategory` 0/1/2 |
| `status` | TEXT | `ExportTask.Status` | pending/running/done/failed |
| `record_ids` | TEXT | `ExportTask.RecordIDs` | JSON 数组 |
| `total` | INTEGER | `ExportTask.Total` | ≥0 |
| `processed` | INTEGER | `ExportTask.Processed` | ≥0 |
| `file_name` | TEXT | `ExportTask.FileName` | 仅文件名；路径由 `EXPORTS_DIR` 推导 |
| `error` | TEXT | `ExportTask.Error` | 失败原因 |
| `created_by` | TEXT | `ExportTask.CreatedBy` | 用户 id |
| `created_at` | TEXT | `ExportTask.CreatedAt` | 14 位 |
| `finished_at` | TEXT | `ExportTask.FinishedAt` | 14 位/空 |

**cmt_log（cmt_log.db）**

| 列 | SQL | Go 字段 | 取值/格式 |
| --- | --- | --- | --- |
| `idx` | TEXT PK | `CmtLog.ID` | 14 位字符串 |
| `time` | TEXT | `CmtLog.CreatedAt` | 14 位（列名 time） |
| `id` | TEXT | `CmtLog.ActorID` | 操作者（列名 id） |
| `cmt_type` | INTEGER | `CmtLog.CmtType` | 0–10 |
| `target_type` | INTEGER | `CmtLog.TargetType` | 0–4 |
| `invoice_id` | TEXT | `CmtLog.TargetID` | 目标 id（列名沿用 invoice_id） |

**禁止进入 `models` 的运行时字段**：`owner`、`readable`、`issues`/`missing`、`file_path`（由 `file_name` 推导）、分页结果（`page`/`total` 等）。

---

## 6. 权限

| 字段 | 含义 | 默认 |
| --- | --- | --- |
| `ac_cmt` | 提交/编辑自己的报销、上传材料 | 1 |
| `ac_check` | 最终人工确认（已处理→已报销）；看全部 | 0 |
| `ac_export` | 导出 ZIP | 0 |
| `ac_set` | 后台管理 | 0 |
| `ac_list` | 查看自己的历史 | 1 |

矩阵与服务端强制见 D1/D2；前端隐藏不是权限。

**为什么是这 5 个**：当前业务只识别出这 5 个动作；不是最终集合，随项目推进可能增删（D1）。

---

## 7. 状态与流程

### 7.1 四态：三业务态 + 待修订流程态（D3）

```text
新建 ──▶ 未处理 ──必需材料齐全──▶ 已处理 ──ac_check 最终确认──▶ 已报销（终态）
           │  ▲                    │
       撤回 │  │ 提交（齐→已处理/缺→未处理）  │ 撤回
           ▼  │                    ▼
         待修订 ◀──────────────────┘
```

- 已处理 = 材料齐全、等待最终确认（D2/D3）。
- 已报销 = 终态，只读。
- 待修订 = 撤回后的编辑态（v1.4），不参与完整性判定。

### 7.2 完整性

| 费用类型 | 发票 | 查验 | 支付 | 使用 | 结果 |
| --- | --- | --- | --- | --- | --- |
| 实物类 `amo_type=1` | 必需 | 必需 | 必需 | 必需 | 已处理 |
| 非实物类 `amo_type=0` | 必需 | 必需 | 必需 | 不要求 | 已处理 |

有效材料 = 行存在、文件存在、可读、size>0。

### 7.3 最终确认

```text
POST /api/records/{id}/confirm
  权限：ac_check
  前置：inv_type=1
  动作：实际校验材料 → 条件更新 inv_type=2、finish_date=now
  并发：UPDATE ... WHERE id=? AND inv_type=1；0 行 → 409
  日志：cmt_log(4,0,invoice_id)
```

### 7.4 撤回与提交（v1.4）

```text
POST /api/records/{id}/withdraw   权限 owner+ac_cmt
  允许：未处理/已处理；已报销 → 403
  动作：inv_type=3；材料保留；写 cmt_log(2,0,invoice_id)

POST /api/records/{id}/submit     权限 owner+ac_cmt；仅 inv_type=3
  校验：表单字段 + 材料（行未删/文件可读/sha256 匹配）
  失败：400，留在待修订
  成功：材料齐 → inv_type=1；不齐 → inv_type=0；写 cmt_log(3,0,invoice_id)
```

- 待修订仅 owner 可见，不可被确认，不参与导出，计数单列。

### 7.5 导出

`export_tasks` 快照记录 ID；worker 逐条 ZIP；失败不生成“成功”包；启动清理残留。

- `category` 取 0/1/2，对应未处理/已处理/已报销；待修订不导出。
- ZIP 内容按 [baseline §6.4](../requirements/baseline-v1.0.md) 执行，设计不重复。
- 导出包仅任务创建者（`created_by`）可下载/查看进度。
- ZIP 保留 7 天，启动时清理更早的文件。

---

## 8. API

| 方法 | 路径 | 权限 |
| --- | --- | --- |
| POST | `/api/auth/login` | - |
| POST | `/api/auth/logout` | 登录 |
| GET | `/api/auth/me` | 登录 |
| POST | `/api/auth/password` | 登录 |
| GET | `/api/records` | 登录（按开关过滤） |
| POST | `/api/records` | `ac_cmt` |
| GET | `/api/records/{id}` | owner/`ac_check`/`ac_set` |
| PATCH | `/api/records/{id}` | owner+`ac_cmt` |
| DELETE | `/api/records/{id}` | owner+`ac_cmt` |
| POST | `/api/records/{id}/materials` | owner+`ac_cmt` |
| DELETE | `/api/materials/{mid}` | owner+`ac_cmt` |
| GET | `/api/materials/{mid}/file` | owner/`ac_check`/`ac_set` |
| POST | `/api/records/{id}/confirm` | `ac_check` |
| POST | `/api/records/{id}/withdraw` | owner+`ac_cmt` |
| POST | `/api/records/{id}/submit` | owner+`ac_cmt` |
| GET | `/api/records/counts` | 登录 |
| POST | `/api/exports` | `ac_export` |
| GET | `/api/exports/{id}` | `ac_export` + 创建者 |
| GET | `/api/exports/{id}/download` | `ac_export` + 创建者 |
| GET | `/api/admin/users` | `ac_set` |
| POST | `/api/admin/users` | `ac_set` |
| PATCH | `/api/admin/users/{id}/status` | `ac_set` |
| PATCH | `/api/admin/users/{id}/permissions` | `ac_set` |
| GET | `/api/admin/logs` | `ac_set` |
| GET | `/api/health` | - |

> 共 25 个端点（含 `/api/health`）；`status` 支持 0/1/2/3。

### 8.1 通用约定

- 错误体：RFC 7807（`type` 相对路径 + `title/status/detail/instance`）。
- HTTP 码：400 参数 / 401 未登录或被禁用 / 403 无权限 / 404 不存在 / 409 状态冲突（CAS、重复、未就绪） / 422 业务校验 / 429 登录限速或锁定 / 503 依赖异常（仅健康检查）。
- 请求/响应 DTO 以 [api/openapi.yaml](../../api/openapi.yaml) 为准，本节不重复字段。
- 分页：`page`/`page_size`，响应 `{items,total,page,page_size}`。
- 时间：API 用 RFC3339，DB 存 14 位。
- counts：`{counts:{...},total}`，`total` 含待修订。
- 筛选：`status/date_from/date_to/amount_min/amount_max/amo_type/q/sort`。
- 字段长度：`seller`/`buyer` ≤200、`tip` ≤500、`code` ≤32；超长 400。
- 可见范围：`ac_check`/`ac_set` 看全部；`ac_list`/`ac_cmt` 只看自己；否则 403。

---

## 9. 文件存储

```text
data/files/{invoice_id}/{uuid}.{ext}
data/exports/tmp/{task_id}.part
data/exports/{category}_{yyyyMMdd_HHmmss}.zip
```

- 上传：大小 50MB、扩展名白名单、magic bytes、非空。
- 文件名 `{uuid}.{ext}`，uuid 即 `invoice_materials.id`（32 位十六进制）；`path` 存相对 `FILES_DIR`。
- 扩展名白名单默认 `pdf` / `ofd` / `png` / `jpg` / `jpeg`，且 magic bytes 必须匹配。
- 删除材料或记录：行软删，文件保留，由清理任务统一删除。
- 临时文件 → `fsync` → 原子 rename。
- 下载/导出校验路径在 `FILES_DIR` 内；不静态暴露 `data/`。
- 导出逐文件写 ZIP；任一失败 → 任务失败；不完整包不标成功。

---

## 10. 前端

- Vue 3 + TS + Element Plus + Vite（D11/D12）。
- 页面：Login、RecordList（四 Tab + 计数）、RecordDetail、RecordForm、Export、AdminUsers、AdminLogs。
- 待修订 Tab 仅 owner 可见；确认按钮只对已处理显示。
- `views` 编排、`components` 展示、`api` 请求、`stores` 跨页状态。
- 登录后 `GET /api/auth/me`；`PermissionMenu` 按权限显示；路由守卫；403。

**为什么 Vue**：中文生态、Element Plus 组件全、vibecoding 命中率高、成本低；以后遇到问题可评估 React/AntD（D11）。

---

## 11. 部署

```yaml
services:
  app:
    build:
      context: .
      dockerfile: automation/Dockerfile
    image: invoice-app:latest
    env_file: .env
    ports: ["8080:8000"]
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

- 单容器同源：Go 提供 `/api/*` + `web/dist`。
- healthcheck 深检查三库可读 + 迁移版本，异常返回 503。
- 单实例、单进程；SQLite 写串行；不横向扩副本。
- 环境变量：`APP_SECRET`、`ADMIN_ID`、`ADMIN_PASSWORD`、`SESSION_TTL_HOURS`、`MAX_UPLOAD_MB`、`ALLOWED_EXTENSIONS`、`DB_DIR`、`FILES_DIR`、`EXPORTS_DIR`、`TZ`。
- 启动：ATTACH 三库 → migrations → 管理员 → 恢复/清理导出 → 监听。
- 备份：SIGTERM 优雅停写（拒绝新写、等在途事务）→ `data/db` + `data/files` 同一时点 → 启动。
- 恢复后检查：创建日志、文件存在、`sha256`。

---

## 12. 安全

- 密码：argon2id（m=64MiB、t=3、p=2）；8–64；只存 `pass_hash`。
- 登录限速：5 次/分钟/IP+账号；连续失败 10 次锁 15 分钟。
- 会话：签名 Cookie（uid+exp），HttpOnly、SameSite=Lax、12h；每请求校验 `users.status` 与 `pwd_changed_at`，禁用或改密后立即 401。
- CSRF：双提交 Cookie（非 HttpOnly 的 `csrf`）+ `X-CSRF-Token` 头比对。
- 授权：每个接口服务端校验；owner/权限双重检查；防 IDOR；禁用用户每请求校验 `users.status`，返回 401。
- 上传：扩展名 + magic bytes + 大小 + 非空；路径穿越防护。
- SQL：参数化。
- 日志：不记密码/Cookie/材料内容；发票 id 可掩码；登录失败写 `cmt_log(7, target_type=3, invoice_id='')`。

---

## 13. 测试

- `testing/unit`：完整性矩阵、三态、ZIP 布局、命名、权限矩阵。
- 状态：撤回→待修订；提交→0/1；待修订不可确认、不导出、计数单列；删除写 `cmt_log(8)`。
- `testing/e2e`：登录 → 新建 → 上传 → 已处理 → `ac_check` 确认 → 导出；重启/重建持久化。
- 权限矩阵：每个接口 × 每个 `ac_*`；`ac_list` 不能看别人。
- 并发：确认 vs 删材料；重复确认；重复导出。
- 上传：空/超大/伪造扩展名/路径穿越/损坏。

---

## 14. 遗留代价与未来可能改

| 项 | 现在的代价 | 何时改 | 怎么改 |
| --- | --- | --- | --- |
| 无 `owner_id` | 跨库推导、日志丢了所有权丢 | 记录量/筛选性能上来 | 加一列 `owner_id`，回填 |
| 三库 + DELETE | 写并发低、跨库延时 | 跨库成为瓶颈/要多副本 | 合并单库或 PostgreSQL |
| `id` 是唯一“发票号码” | 同一张纸质发票可被录两次 | 需要强防重复 | 加 `invoice_no` + 唯一索引 |
| `code` 可重复 | 不能当业务唯一键 | 需要按票面代码去重 | 组合唯一索引/加票面号码 |
| 5 个权限开关 | 组合多、后台逐人配 | 权限项 >10/批量授权 | 加角色/策略层 |
| Vue 3 + Element Plus | 复杂交互可能受限 | 遇到组件瓶颈 | 评估 React/AntD |
| 单容器单进程 | 不能横向扩 | 并发/高可用需求 | 拆导出 worker/多服务 |
| `cmt_log` 14 位 | >99 条/秒冲突 | 日志量上来 | 17 位/ULID |
| 已报销不可撤销 | 更正走线下 | 明确更正流程 | 加撤销/更正 + 审计 |
| 首次提交只有 `cmt_type=0` | 直接读库者可能误判“未提交” | 以后修订 | 未定 |

---

## 15. 下一步交付物

1. `migrations/0001_user.sql`、`0002_invoice.sql`、`0003_cmt_log.sql`。
2. OpenAPI 3.0。
3. `automation/Dockerfile` + `docker-compose.yml` + `.env.example`。
4. `testing/unit` + `testing/e2e`。
5. 纵向切片：登录 → 新建发票 → 上传四类材料 → 完整性 → 最终页。
