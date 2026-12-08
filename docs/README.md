# 文档总览

> **读者**：第一次进 `docs/`、要判断“该看哪篇”的人。  
> **读完能做**：按角色找到需求/设计/计划，不再逐个翻。  
> **状态**：有效（设计 v1.5 定稿；代码未开始）。  
> **最后校验**：2026-12-02

---

## 1. 这个目录是什么

`docs/` 只放**文档**，不放代码、运行数据、临时笔记。

| 子目录 | 放什么 | 状态 | 入口 |
| --- | --- | --- | --- |
| `requirements/` | 需求基线 V1.0 + 需求补充 v1.3/v1.4 + 索引 | 生效 | [requirements/README.md](requirements/README.md) |
| `design/` | 设计 v0.1–v1.5 + 已抛弃的 Python 参考稿 + 索引 | 当前 v1.5 | [design/README.md](design/README.md) |
| `plan/` | 分块任务计划 v1 + 索引 | 计划完成，代码未开始 | [plan/README.md](plan/README.md) |
| `development/` | 开发文档：环境要求、验证、Windows TMP + 索引 | 生效（v1.0） | [development/README.md](development/README.md) |
| `deployment/` | 部署文档（W4 编写） | 计划中 | [deployment/README.md](deployment/README.md) |
| `runbook/` | 运维手册（W4 编写） | 计划中 | [runbook/README.md](runbook/README.md) |
| `docs/<direction>/` | 贡献者方向文档（登记后生效） | 登记后生效 | 该目录 `README.md` |

### 1.1 权限与目录边界（重要）

`requirements/`、`design/`、`plan/` 是**受保护目录**：

- 只有 **Git 仓库管理员** 可以修改这三个目录的内容（新增/删除/改名/改正文）。
- 非管理员不要直接改；要提需求/设计/计划变更，找管理员处理，或提 PR 让管理员合并。
- 说明：Git 本身不支持目录级写权限；这是团队约定，管理员用 branch protection / CODEOWNERS / CI 检查落实。

非管理员要写自己方向的内容，在 `docs/` 下注册**方向目录** `docs/<direction>/`：

1. 目录名不得与 `requirements` / `design` / `plan` 重名；建议小写英文短名，最终名字由管理员在登记时确认。
2. 目录内必须有 `README.md`，结构与 `docs/README.md`、`requirements/README.md`、`design/README.md`、`plan/README.md` 相同：
   - 四行头：读者 / 读完能做 / 状态 / 最后校验；
   - 本目录放什么 / 不放什么；
   - 文件索引（每个文件一行，链接必须可达）；
   - 读法 / 维护规则。
3. 只放本方向文档；不放代码、运行数据、临时笔记。
4. 在下面的“方向目录登记表”登记；**未登记不生效**。
5. 同步更新根 README §8.3 文件夹总表，以及所有引用本 README 的地方。
6. 经管理员登记后再创建目录；登记前不要先建。

#### 方向目录登记表

| 目录 | 方向 | 负责人 | 状态 | 入口 |
| --- | --- | --- | --- | --- |
| （暂无） | — | — | — | — |

---

## 2. 按角色读

### 评审 / 第一次接触

1. [requirements/README.md](requirements/README.md) — 需求怎么读、哪份优先。
2. [requirements/baseline-v1.0.md](requirements/baseline-v1.0.md) — 原始需求。
3. [requirements/supplement-v1.4.md](requirements/supplement-v1.4.md) — 多用户/权限/确认/审计的补充。
4. [design/design-v1.5.md](design/design-v1.5.md) — 当前设计。
5. [plan/tasks-v1.md](plan/tasks-v1.md) — 怎么拆给多人做。

### 开发

1. [development/README.md](development/README.md) — 先搭环境、跑构建。
2. [design/design-v1.5.md](design/design-v1.5.md) — 先看接口边界与决策档案。
3. [plan/tasks-v1.md](plan/tasks-v1.md) — 找自己的模块/Task、依赖、接口、验收。
4. [requirements/supplement-v1.4.md](requirements/supplement-v1.4.md) — 权限/确认/字段语义。

### 测试

1. [requirements/supplement-v1.4.md](requirements/supplement-v1.4.md) — AC-01–AC-20。
2. [plan/tasks-v1.md](plan/tasks-v1.md) — T1 测试/集成/部署。
3. [design/design-v1.5.md](design/design-v1.5.md) — 状态机/接口/错误码。

### 考古“为什么不是 Python/单库”

读 [design/reference-v1.1-python.md](design/reference-v1.1-python.md) 文首“状态：已抛弃方向”。它不是当前方案。

---

## 3. 一个事实一个家

- 需求只在 `requirements/`；设计只在 `design/`；任务只在 `plan/`。
- 本文件只做**索引**，不复制需求条款/设计细节/任务卡正文；需要细节就点进去。
- 同一规则不要在两份文档各写一遍；要么链接，要么删掉重复的那份。
- 历史版本不删：设计旧版本留在 `design/`，需求基线留在 `requirements/`；当前版本只有一份。

---

## 4. 维护规则

1. 新增/移动/废弃文档时，**同一个 PR** 更新本索引和对应子目录 README。
2. 除已登记的 `docs/<direction>/` 外，不新建目录；新方向目录必须先按 §1.1 登记，再创建；未在[根 README 的“文件夹总表”](../README.md#8-目录结构)里出现的目录，一律视为未规划。
3. 版本文件用 `design-vX.Y.md`；旧版本标“历史”，不改成当前稿。
4. 文档头四行保持：读者 / 读完能做 / 状态 / 最后校验。
5. 没有实现支撑的承诺，只能写进任务计划或标注“未做”，不能写成“已支持”。

---

## 5. 当前边界

- 当前设计：v1.5（Go + Vue 3 + Element Plus + 三库）。
- 当前需求：baseline V1.0 + supplement v1.3 + supplement v1.4（冲突时以 v1.4 为准）。
- 当前计划：13 模块 / 45 个 Task。
- 代码：**未开始**；`src/`、迁移、Compose 都还未创建。
