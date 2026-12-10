// Package db 负责三个 SQLite 库的打开、ATTACH 与迁移执行。
//
// 依据 design-v1.5 §4：user.db / invoice.db / cmt_log.db 三库分离，
// 启动时 ATTACH、迁移按库分别执行。实现随 C0-T3 第二块逐步补齐，
// 本提交先落地迁移结构断言测试。
package db
