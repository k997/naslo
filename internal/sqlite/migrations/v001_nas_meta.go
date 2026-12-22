package migrations

// v1 是 baseline:nas_meta 单表,记录 schema_version 与库化身
// (db_incarnation)。2026-10-04 首版即 baseline:此前的开发史不保留
// 分步迁移,之后只追加 v2+、绝不重编号或改写已发布版本
// (docs/lessons/persistence.md §5)。
//
// singleton 行由迁移引擎在 bootstrap 的最后一个迁移里插入:中断的
// bootstrap 留下建到一半的对象而无 meta 行,下次打开按异库拒绝,
// 不会半启动。

const nasMetaV1 = `CREATE TABLE nas_meta (
	singleton INTEGER PRIMARY KEY CHECK (singleton = 1),
	schema_version INTEGER NOT NULL,
	db_incarnation TEXT NOT NULL,
	created_at TEXT NOT NULL
)`

func init() {
	register(Migration{Version: 1, SQL: nasMetaV1})
}
