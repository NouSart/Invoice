# 设计文档

> **权限**：本目录受保护；非管理员请勿修改；规则见 [../README.md](../README.md) §1.1。  
> 本目录集中存放设计文档。**当前只看 `design-v1.5.md`**；其余是历史或已抛弃参考。

| 文件 | 状态 | 说明 |
| --- | --- | --- |
| [design-v1.5.md](design-v1.5.md) | **当前** | 在 v1.4 上增加“表列 ↔ Go 字段”对照（§5.5），修正 `pass_hash` 注释 |
| [design-v1.4.md](design-v1.4.md) | 历史 | v1.3 + 待修订流程态、撤回/提交规则、`cmt_type=8` 删除 |
| [design-v1.3.md](design-v1.3.md) | 历史 | 三态定稿（Go + Vue 3 + 三库 + 5 权限）；v1.4 在其上增加待修订 |
| [design-v1.2.md](design-v1.2.md) | 历史 | 曾把 `code` 当唯一发票号码；该写法已被 v1.3 修正，保留作对照 |
| [design-v1.1.md](design-v1.1.md) | 历史 | Q12 改为 Go + Vue；R2–R6 尚未收敛 |
| [design-v1.0.md](design-v1.0.md) | 历史 | Q1–Q11 收敛；三库/权限初版 |
| [design-v0.1.md](design-v0.1.md) | 历史 | 第一版草案；大量 `?` 待确认 |
| [reference-v1.1-python.md](reference-v1.1-python.md) | **已抛弃方向** | Python 3.12 + FastAPI 参考稿；只保留目录/分层/前端/部署等被采纳的部分 |

## 读法

- 要开发/评审：读 [design-v1.5.md](design-v1.5.md)。
- 要考古“为什么不是 Python/单库”：读 [reference-v1.1-python.md](reference-v1.1-python.md) 文首“状态：已抛弃方向”。
- 要看历史演进：v0.1 → v1.0 → v1.1 → v1.2 → v1.3 → v1.4 → v1.5，按版本号读。
- 需求：读 [../requirements/README.md](../requirements/README.md)。
- 任务：读 [../plan/tasks-v1.md](../plan/tasks-v1.md)。

## 维护规则

- 新设计版本用 `design-vX.Y.md`；旧版本不删，标“历史”。
- 被推翻的方向标“已抛弃”，并在文首写清理由；不要把已抛弃稿改成当前稿。
- 当前设计只保留一份；其他版本只能通过本索引进入。
