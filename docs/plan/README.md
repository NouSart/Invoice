# 计划总览

> **权限**：本目录受保护；非管理员请勿修改；规则见 [../README.md](../README.md) §1.1。  
> **读者**：要认领任务、排波次、检查依赖与接口的人。  
> **读完能做**：找到自己的模块/Task、知道依赖与验收、按契约先行开工。  
> **状态**：计划完成（13 模块 / 45 Task）；代码未开始。  
> **最后校验**：2026-12-02

---

## 1. 这个目录是什么

`plan/` 只放**任务计划**，不放代码、设计正文、需求原文。

| 文件 | 内容 | 状态 |
| --- | --- | --- |
| [tasks-v1.md](tasks-v1.md) | 13 模块 / 45 Task；5 人 owner；W0–W4；接口契约；CI 门禁 | 当前计划 |

计划基于：

- [../design/design-v1.3.md](../design/design-v1.3.md) — 当前设计；
- [../requirements/supplement-v1.3.md](../requirements/supplement-v1.3.md) — 需求补充；
- [../requirements/baseline-v1.0.md](../requirements/baseline-v1.0.md) — 需求基线。

---

## 2. 怎么用

1. 先读设计 v1.3 的“接口边界”和“决策档案”，再读 `tasks-v1.md`。
2. 按波次找 Task：W0 契约/骨架 → W1 认证/用户 → W2 记录/材料 → W3 确认/导出 → W4 后台/验收。
3. 每个 Task 看五件事：**Owner / 依赖 / 接口 / 交付 / 验收+测试**。
4. 开工前确认接口：若 Task 要改 OpenAPI/Go interface/migrations，先提“契约 PR”，再提实现 PR。
5. 完成后在 PR 描述里写：Task ID、接口变化、验证方式；不另建看板/目录。

---

## 3. 任务状态怎么记

- 当前**没有**任务看板/状态文件；完成状态以 PR 合并记录为准。
- 任务卡只写“要做什么/依赖/验收”，不写“某人某天完成”；实时状态不进 Markdown，避免两份真相。
- W0 若要引入看板（GitHub Projects/Issue），先改本 README 与根 README，再启用；不提前发明工具/目录。

---

## 4. 变更规则

- Task ID 稳定：`C0-T1`、`B3-T2` 等不复用；删除任务不删 ID，标“废弃”。
- 小调整：直接改 `tasks-v1.md`，在 PR 描述里说明原因。
- 大改版（模块/波次/接口边界变化）：新建 `tasks-v2.md`，旧版保留，标“历史”。
- 接口变更必须先改设计/OpenAPI/Go interface/migrations，再改 Task 卡；不允许“实现完再补契约”。
- 不允许为了让验收变绿而改弱验收/测试；要改验收，先改需求补充并说明理由。

---

## 5. 不做什么

- 不写代码、不生成 OpenAPI/Go interface/migrations（这些是 Task 的交付物，不是计划本身）。
- 不估工时/不排日历日期；只用波次与依赖控制顺序。
- 不复制设计正文/需求条款；需要细节就链接过去。
- 不在 `plan/` 下建新目录/新看板；跟踪方式变化先改本文档；其他方向文档按 [../README.md](../README.md) §1.1 登记。

---

## 6. 下一步

W0 开工顺序：

1. `C0-T1` OpenAPI 骨架 + TS 类型生成；
2. `C0-T2` Go interface 契约 + 空实现；
3. `C0-T3` 三库迁移 + `ATTACH` + 管理员 seed；
4. `C0-T4` CI + Docker/Compose 骨架；
5. `F1-T1` Vue 壳、`T1-T1` 测试夹具、`T1-T2` 契约测试骨架。

W0 退出条件：**前后端按契约编译、`/api/health` 通、CI 跑起来、空实现可被替换**。
