# 需求文档

> 本目录只放“需求与验收”，不放设计与计划。  
> **权限**：本目录受保护；非管理员请勿修改；规则见 [../README.md](../README.md) §1.1。  
> **先读顺序**：`baseline-v1.0.md`（原始需求）→ `supplement-v1.3.md`（多用户/权限/三库）→ `supplement-v1.4.md`（待修订状态与撤回/提交）→ [../design/design-v1.5.md](../design/design-v1.5.md)（怎么实现）。

## 文档

| 文件 | 内容 | 状态 |
| --- | --- | --- |
| [baseline-v1.0.md](baseline-v1.0.md) | 原始需求 V1.0：三态、四类材料、按类导出 ZIP、Docker 持久化 | 基线，原文不改 |
| [supplement-v1.3.md](supplement-v1.3.md) | 多用户、5 个权限开关、`ac_check` 最终确认、审计、三库、字段语义 | 生效，被 v1.4 部分覆盖 |
| [supplement-v1.4.md](supplement-v1.4.md) | 待修订状态、撤回/提交规则、`cmt_type=8` 删除、AC-15/16/17 | 生效，冲突时优先 |
| [../design/design-v1.5.md](../design/design-v1.5.md) | 架构、目录、数据模型、接口、部署、决策档案、字段对照 | 设计源 |

## 优先级

1. 需求冲突时，**以最新 supplement（v1.4）为准**；v1.4 未覆盖的按 v1.3；两者都未提及的按 baseline。
2. supplement 未提及的，仍按 baseline 执行。
3. 设计与需求冲突时，先改需求，再改设计；不允许“实现倒逼需求”。
4. 验收标准以“baseline + supplement”合并后的条款为准。

## 维护规则

- `baseline-v1.0.md` **只读**：不修原文；要改需求，写进 supplement 或新版本。
- 一个事实只有一个家：同一规则不要在两份文档里各写一遍，链接过去。
- 新增/修改需求必须同时写**验收标准**；没有验收标准的条款不算生效。
- 需求变更要同步：`supplement` 版本号 + 设计文档 + 任务计划中的受影响任务。
