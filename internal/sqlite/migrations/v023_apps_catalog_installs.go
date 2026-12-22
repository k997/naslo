package migrations

// v23:App catalog 安装幂等账本(naslo-6p6)。
//
// 安装向导是「重要副作用无重放接回」的缺口(sync resolve / backup
// restore / trash purge / ops cancel 四面都有幂等键,catalog install 漏):
// 响应丢失后重试,同名 ALREADY_EXISTS 无法区分「已装成」与「名字被占」,
// 改名重试会产生第二个应用。账本把幂等键绑定到安装的 canonical 形状
// (票面裁决:sourceUid+entryId+params+customDataDir,不含展示名与
// compose 覆盖——重试时改动这两个字段仍接回原应用行,而不是装第二个),
// 重放接回原 apps 行。
//
//   - idempotency_key:账本唯一键(主键);传输面预算 200 字节与 sync
//     先例一致(internal/api/sync.go MaxIdempotencyKeyBytes),schema 边界
//     同向兜底;
//   - request_hash:canonical 形状的 sha256(16 进制 64 字符,operations
//     表 request_hash 同款)——同键异形状是 typed IDEMPOTENCY_KEY_REUSED,
//     同键同形状重放;
//   - app_uid:首次执行铸出的 apps 行(id,重放按它接回原行,绝不二次
//     安装);
//   - source_uid/source_kind:来源标注事实(应答的 sourceKind;源行其后
//     被取消订阅也不影响重放应答的诚实性);
//   - entry_json:条目 thin metadata 快照(重放应答逐字是首次回答——
//     不回源重拉,源头漂移/不可达都不改写已录结局,operation result 同
//     语义);
//   - created_at:定宽 30 字符 jsonx UTC。
//
// 账本行只增不改(安装是同步操作,行在安装成功后落;无状态机列)。
// 应用其后被卸载时 apps 行保留(卸载不删行),重放如实答出该行的当前
// 状态,不伪称仍是安装时刻的活跃态。
//
// 号段:v021 sync_schedule / v022 notify_rules 已占,本票取 v023。
// 单表、无跨表外键(骨架纪律,同 v020):app_uid 引用 apps.id,生命周期
// 由 apps 域自管。
const catalogInstallsV23 = `CREATE TABLE app_catalog_installs (
	idempotency_key TEXT NOT NULL PRIMARY KEY CHECK (length(idempotency_key) <= 200),
	request_hash TEXT NOT NULL CHECK (length(request_hash) = 64),
	app_uid TEXT NOT NULL CHECK (app_uid <> ''),
	source_uid TEXT NOT NULL CHECK (source_uid <> ''),
	source_kind TEXT NOT NULL CHECK (source_kind IN ('Official','ThirdParty')),
	entry_json TEXT NOT NULL CHECK (json_valid(entry_json)),
	created_at TEXT NOT NULL CHECK (length(created_at) = 30)
)`

func init() {
	register(Migration{Version: 23, SQL: catalogInstallsV23})
}
