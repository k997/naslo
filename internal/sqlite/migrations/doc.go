// Package migrations 持有控制数据库的 schema 迁移链:一版一文件
// (vNNN_名称.go),每个文件经 init 自行登记,Chain 按版本号排序后交给
// internal/sqlite 的迁移引擎逐步执行。首版即 baseline,之后只追加、
// 不重编号、不回填改写历史(docs/lessons/persistence.md §5;旧仓
// 3,276 行单文件 migrations.go 的合并冲突教训)。
//
// 本包只承载数据(SQL 与标志),不含执行逻辑、不依赖业务领域包;
// 时间戳/主键的取值纪律(jsonx.FormatTime 定宽、ids 带前缀 UID)由
// 写入方遵守,骨架表用 CHECK 把定宽格式钉死在 DDL 里。
package migrations
