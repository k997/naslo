package migrations

// v16:sync 引擎 v1 的域表(naslo-rd6.1,docs/architecture.md §8.2)。
//
// 为什么是 v016 五张新表:§8.2 把同步语义钉在「上次成功对应的双侧内容
// 基线」上——逐 item 双侧账本是引擎的事实核心,run/conflict/head 是它
// 的状态投影。它们是 Sync 域自己的台账(§9:每类任务的执行及证据留在
// 自己的领域),绝不寄生在 operations 的 JSON 列里(v011 同款理由)。
// 单表、不建跨表外键(骨架纪律,同 v4/v10/v11):job_uid 引用
// sync_jobs.uid,生命周期由 Sync 域自管。
//
//   - sync_jobs:同步任务行。spec_json 是 canonical JSON 的任务规格
//     (双侧 endpoint ref、方向/冲突/删除策略词汇、filterRevision);
//     MVP Profile(ONE_WAY+FAIL+KEEP_REMOTE)由域内准入把守,schema 存
//     全词汇但只放行已验证组合(fail-closed 词汇管理;CHECK 只钉方向
//     词汇本身,组合的关闭是准入逻辑,不是 schema 收窄——v15 先例)。
//     无 schedule 列:存了不能执行的词汇等于埋一个将来必然误读的字段
//     (S2 教训),日程是另一张票的事。
//   - sync_runs:run 状态机 IDLE→SCANNING→PLANNED→APPLYING→VERIFYING→
//     {COMPLETED|PARTIAL|CONFLICTED|BLOCKED|HISTORY_UNKNOWN}。状态迁移
//     全部是 UPDATE ... WHERE state=<期望> 的 CAS;coverage_json 是运行
//     报告(计数+失败投影+保留原因词,详见域内 RunCoverage)。
//   - sync_items:逐 item 双侧基线账本——(job_uid,path_key) 一行,记录
//     上次可信传输时双侧的 version token、内容 digest 与状态。整个
//     引擎的 KEEP/UPDATE/CONFLICT 判定都是「当前观察 vs 账本」的本地
//     比较,不读远端历史。digest 列 CHECK 钉 0|64,禁止半截摘要冒充
//     证据;state 里 ITEM_PREPARED 是唯一在途值——未核清的意图行不是
//     可信基线,恢复路径按 fail-closed CONFLICT 交显式决议。
//   - sync_conflicts:冲突账本(OPEN|RESOLVED+决议词+detail_json)。
//     FAIL 策略只记事实不写数据;OPEN 行是未决路径清单,留给显式决议面。
//   - sync_history_heads:基线「头」——双侧 endpoint 化身 + filter
//     revision + settled 基线摘要。头在哪些条件下仍可信由域内单一权威
//     判定(headApplies):身份漂移/过滤代次/超 24h 连续窗/头本身已判
//     HISTORY_UNKNOWN 都使旧基线失效,失效即停止删除传播要求重新确认。

const syncTablesV16 = `
CREATE TABLE sync_jobs (
	uid TEXT NOT NULL PRIMARY KEY,
	spec_json TEXT NOT NULL CHECK (json_valid(spec_json)),
	source_storage TEXT NOT NULL CHECK (source_storage <> ''),
	destination_storage TEXT NOT NULL CHECK (destination_storage <> ''),
	filter_revision INTEGER NOT NULL CHECK (filter_revision >= 1),
	created_at TEXT NOT NULL CHECK (length(created_at) = 30),
	updated_at TEXT NOT NULL CHECK (length(updated_at) = 30)
);

CREATE TABLE sync_runs (
	uid TEXT NOT NULL PRIMARY KEY,
	job_uid TEXT NOT NULL,
	state TEXT NOT NULL CHECK (state IN
		('IDLE','SCANNING','PLANNED','APPLYING','VERIFYING',
		 'COMPLETED','PARTIAL','CONFLICTED','BLOCKED','HISTORY_UNKNOWN')),
	source_identity_digest TEXT NOT NULL DEFAULT '',
	destination_identity_digest TEXT NOT NULL DEFAULT '',
	scan_id TEXT NOT NULL DEFAULT '',
	coverage_json TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(coverage_json)),
	baseline_head TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL CHECK (length(created_at) = 30),
	updated_at TEXT NOT NULL CHECK (length(updated_at) = 30)
);
CREATE INDEX idx_sync_runs_job ON sync_runs (job_uid, created_at);
CREATE INDEX idx_sync_runs_active ON sync_runs (job_uid, state);

CREATE TABLE sync_items (
	job_uid TEXT NOT NULL,
	path_key TEXT NOT NULL CHECK (path_key <> ''),
	source_identity TEXT NOT NULL DEFAULT '',
	source_version TEXT NOT NULL DEFAULT '',
	destination_identity TEXT NOT NULL DEFAULT '',
	destination_version TEXT NOT NULL DEFAULT '',
	last_transferred_hash TEXT NOT NULL DEFAULT '' CHECK (length(last_transferred_hash) IN (0, 64)),
	last_success_run TEXT NOT NULL DEFAULT '',
	item_action_id TEXT NOT NULL DEFAULT '',
	state TEXT NOT NULL CHECK (state IN
		('ITEM_PREPARED','SYNCED','CONFLICTED','FAILED','KEPT_REMOTE')),
	updated_at TEXT NOT NULL CHECK (length(updated_at) = 30),
	PRIMARY KEY (job_uid, path_key)
);

CREATE TABLE sync_conflicts (
	uid TEXT NOT NULL PRIMARY KEY,
	job_uid TEXT NOT NULL,
	run_uid TEXT NOT NULL DEFAULT '',
	path_key TEXT NOT NULL CHECK (path_key <> ''),
	source_digest TEXT NOT NULL DEFAULT '',
	destination_digest TEXT NOT NULL DEFAULT '',
	detail_json TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(detail_json)),
	state TEXT NOT NULL DEFAULT 'OPEN' CHECK (state IN ('OPEN','RESOLVED')),
	resolution TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL CHECK (length(created_at) = 30),
	updated_at TEXT NOT NULL CHECK (length(updated_at) = 30)
);
CREATE INDEX idx_sync_conflicts_open ON sync_conflicts (job_uid, path_key, state);

CREATE TABLE sync_history_heads (
	job_uid TEXT NOT NULL,
	head TEXT NOT NULL CHECK (head <> ''),
	endpoint_incarnations_json TEXT NOT NULL CHECK (json_valid(endpoint_incarnations_json)),
	filter_revision INTEGER NOT NULL CHECK (filter_revision >= 1),
	validity TEXT NOT NULL CHECK (validity IN ('VALID','HISTORY_UNKNOWN')),
	recorded_at TEXT NOT NULL CHECK (length(recorded_at) = 30),
	PRIMARY KEY (job_uid, head)
);
CREATE INDEX idx_sync_heads_recency ON sync_history_heads (job_uid, recorded_at)`

func init() {
	register(Migration{Version: 16, SQL: syncTablesV16})
}
