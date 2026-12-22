package migrations

// v2:M0 骨架表 settings/principals/sessions/audit_events。最小列集,
// 后续里程碑用自己的迁移演进,不改写本版。纪律:
//   - 主键 TEXT,装 naslo/internal/ids 生成的带前缀 UID(服务端生成,
//     从不复用);
//   - 时间列存 naslo/internal/jsonx.FormatTime 的定宽 UTC 格式
//     (恒 30 字符),CHECK 把宽度钉死在 DDL 里,TEXT 字典序即时间序;
//   - 骨架不建跨表外键:跨表关系由引入它的迁移负责,避免 baseline
//     表反复重建(FK-off 五步成本留在真正需要的迁移上)。

const coreSkeletonV2 = `CREATE TABLE settings (
	id TEXT PRIMARY KEY,
	key TEXT NOT NULL UNIQUE,
	value TEXT NOT NULL,
	created_at TEXT NOT NULL CHECK (length(created_at) = 30)
);
CREATE TABLE principals (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL UNIQUE,
	created_at TEXT NOT NULL CHECK (length(created_at) = 30)
);
CREATE TABLE sessions (
	id TEXT PRIMARY KEY,
	principal TEXT NOT NULL,
	created_at TEXT NOT NULL CHECK (length(created_at) = 30)
);
CREATE TABLE audit_events (
	id TEXT PRIMARY KEY,
	at TEXT NOT NULL CHECK (length(at) = 30),
	actor TEXT NOT NULL,
	action TEXT NOT NULL,
	target TEXT,
	details_json TEXT NOT NULL CHECK (json_valid(details_json)),
	created_at TEXT NOT NULL CHECK (length(created_at) = 30)
)`

func init() {
	register(Migration{Version: 2, SQL: coreSkeletonV2})
}
