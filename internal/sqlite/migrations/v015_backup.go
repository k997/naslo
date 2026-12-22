package migrations

// v15:Backup 域层(naslo-lrj.2,docs/architecture.md §8.1)。
//
// §8.1:"Backup Task 直接保存 Source、Target、Schedule、Retention";备份
// 最低契约"执行备份、列出恢复点、恢复、验证以及按确认范围清理历史"的
// 控制面事实落两表:
//
//   - backup_tasks:一行一个任务。Target 只存仓库位置形状(本地绝对
//     路径或 sftp: URI),凭据不进任务行(密封凭据属身份域,引擎会话
//     由装配层打开);schedule_json/retention_json 只存能解释的词汇
//     ({} | {"dailyAtUtc":"HH:MM"} / {} | {"keepLast":N},域层
//     ParseSchedule/ParseRetention 是唯一解释点——"schedule 存了但
//     不解释"是旧仓 S2 连续同步事故的根因);last_scheduled_slot 是
//     调度窗口的消费事实,单调 CAS(last < slot),定宽 8 位 UTC 日期
//     字典序即时间序(错过最多补 1 次,不回放积压)。
//   - recovery_points:恢复点账本,只增不删(行没有 DELETE 路径,
//     清理/丢失只是轴上的新事实)。四轴普通列(票面钉死):
//       state ACTIVE|REMOVED(产品生命周期;REMOVED = GC 证实已不在
//         仓库,终态行的写路径由 CAS state='ACTIVE' 结构性封死);
//       accessibility PRESENT|MISSING(仓库重列观察;外部消失记
//         MISSING 不记 REMOVED——REMOVED 是决定事实不是观察事实);
//       integrity HEALTHY|DAMAGED(仓库校验面回填;受损点不充数
//         不成为删除候选);
//       verification MANIFEST_DIGEST(§8.1 成功以数据读回复核为准:
//         清单重推导 + digest 锚定,插入即锚定)。
//     run_key UNIQUE 是 adopt 竞态的裁判:同一 runKey(scheduled =
//     taskUID@slot,确定性)至多一行;tag("naslo:point:<uid>")是
//     引擎侧读回裁决的名字。失败运行的证据在 operations 行
//     (KindBackupRun/GC),账本只收验收过的点。
//
// 两表全部单表无外键(骨架纪律,同 v4/v10/v11/v14);时间戳定宽 30
// 字符 jsonx UTC(persistence.md §4);TEXT 定宽字段的字典序=时间序
// 是 GC 决策排序的事实基础。

const backupV15 = `CREATE TABLE backup_tasks (
	uid TEXT PRIMARY KEY CHECK (uid GLOB 'bkt-*' AND length(uid) = 26),
	name TEXT NOT NULL CHECK (length(name) >= 1 AND length(name) <= 256),
	source TEXT NOT NULL CHECK (length(source) >= 1 AND length(source) <= 4096),
	target TEXT NOT NULL CHECK (length(target) >= 1 AND length(target) <= 4096),
	schedule_json TEXT NOT NULL CHECK (length(schedule_json) >= 2 AND length(schedule_json) <= 256),
	retention_json TEXT NOT NULL CHECK (length(retention_json) >= 2 AND length(retention_json) <= 256),
	enabled INTEGER NOT NULL CHECK (enabled IN (0,1)),
	last_scheduled_slot TEXT NOT NULL DEFAULT ''
		CHECK (last_scheduled_slot = '' OR (length(last_scheduled_slot) = 8 AND last_scheduled_slot GLOB '[0-9][0-9][0-9][0-9][0-9][0-9][0-9][0-9]')),
	revision INTEGER NOT NULL DEFAULT 1 CHECK (revision >= 1),
	created_at TEXT NOT NULL CHECK (length(created_at) = 30),
	updated_at TEXT NOT NULL CHECK (length(updated_at) = 30)
);
CREATE INDEX idx_backup_tasks_enabled ON backup_tasks (enabled, last_scheduled_slot);
CREATE TABLE recovery_points (
	uid TEXT PRIMARY KEY CHECK (uid GLOB 'bpt-*' AND length(uid) = 28),
	task_uid TEXT NOT NULL CHECK (task_uid GLOB 'bkt-*' AND length(task_uid) = 26),
	run_key TEXT NOT NULL UNIQUE CHECK (length(run_key) >= 1 AND length(run_key) <= 512),
	slot TEXT NOT NULL DEFAULT ''
		CHECK (slot = '' OR (length(slot) = 8 AND slot GLOB '[0-9][0-9][0-9][0-9][0-9][0-9][0-9][0-9]')),
	tag TEXT NOT NULL CHECK (tag GLOB 'naslo:point:*' AND length(tag) <= 128),
	snapshot_id TEXT NOT NULL CHECK (length(snapshot_id) = 64),
	manifest_root TEXT NOT NULL DEFAULT '',
	manifest_digest TEXT NOT NULL CHECK (length(manifest_digest) = 64),
	receipt_json TEXT NOT NULL CHECK (length(receipt_json) >= 2 AND length(receipt_json) <= 65536),
	state TEXT NOT NULL CHECK (state IN ('ACTIVE','REMOVED')),
	accessibility TEXT NOT NULL CHECK (accessibility IN ('PRESENT','MISSING')),
	integrity TEXT NOT NULL CHECK (integrity IN ('HEALTHY','DAMAGED')),
	verification TEXT NOT NULL CHECK (verification IN ('MANIFEST_DIGEST')),
	revision INTEGER NOT NULL DEFAULT 1 CHECK (revision >= 1),
	captured_at TEXT NOT NULL CHECK (length(captured_at) = 30),
	updated_at TEXT NOT NULL CHECK (length(updated_at) = 30)
);
CREATE INDEX idx_recovery_points_task ON recovery_points (task_uid, captured_at);
CREATE INDEX idx_recovery_points_snapshot ON recovery_points (task_uid, snapshot_id)`

func init() {
	register(Migration{Version: 15, SQL: backupV15})
}
