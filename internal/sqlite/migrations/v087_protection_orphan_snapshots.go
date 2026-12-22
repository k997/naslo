package migrations

// v87:未锚定引擎快照的登记面 protection_orphan_snapshots(naslo-qyrd6)。
//
// 缺陷:Capture 成功(快照带 naslo:point:<uid> tag 落仓库)后,AcceptCapture
// 瞬态失败或 RecordAccepted DB 失败会把 operation 落 FAILED 终态;同 runKey
// 幂等重放返回失败不重驱,新 runKey 用新 tag——快照留在仓库而账本没有行。
// DecideGCCandidates 只对账本行决策,PresentSnapshots 只用于冻结集过滤,于是
// 孤儿快照永不进 forget 决策、恢复 UI 也看不见:仓库空间无界泄漏,且用户
// 看不到「备份已落地但没被接纳」。
//
// 修复形状(与 protection_view_leases 同一先证后结算纪律):
//   - 捕获证明 SnapshotID 之后、acceptance 之前先写一行 OPEN(登记面是
//     事前证据,不是失败后的补写)——之后任何失败腿(AcceptCapture、
//     receipt 组合、RecordAccepted)以及 SIGKILL 都留下机器可读的孤儿事实;
//   - acceptance/落账成功后 settle 为 ANCHORED(快照已有账本行);
//   - 保留清理把 OPEN 且不在账本上的快照列入决策集;forget 证实移除
//     settle 为 RECLAIMED,引擎重列已证缺席 settle 为 PROVEN_ABSENT。
//
// 词表(DDL CHECK 钉死):
//
//	state OPEN      = 已落地、尚无账本行——清理候选与重观察入口;
//	      ANCHORED  = 该快照已进 recovery_points(settle 成功);
//	      RECLAIMED = 本任务保留清理按确认范围 forget 并证实移除;
//	      PROVEN_ABSENT = 引擎重列已证缺席(外部消失/已被清理)。
//
// outcome_note 是有界结算注记(≤512,失败投影同 view lease 档位)。
// 本表是恢复证据,不是账本:行保留留痕,没有删路。uid 由
// (run_key, snapshot_id) 单向派生(bos- 前缀),同一事实幂等收敛到同一行。
//
// 索引:GC 决策扫 (task_uid, state) 的 OPEN 行;uid 主键覆盖按事实读回。
const protectionOrphanSnapshotsV87 = `
CREATE TABLE protection_orphan_snapshots (
	uid TEXT PRIMARY KEY CHECK (uid GLOB 'bos-*' AND length(uid) = 28),
	task_uid TEXT NOT NULL CHECK (task_uid GLOB 'bkt-*' AND length(task_uid) = 26),
	run_key TEXT NOT NULL CHECK (length(run_key) >= 1 AND length(run_key) <= 512),
	slot TEXT NOT NULL DEFAULT ''
		CHECK (slot = '' OR (length(slot) = 8 AND slot GLOB '[0-9][0-9][0-9][0-9][0-9][0-9][0-9][0-9]')),
	tag TEXT NOT NULL CHECK (tag GLOB 'naslo:point:*' AND length(tag) <= 128),
	snapshot_id TEXT NOT NULL CHECK (length(snapshot_id) = 64),
	state TEXT NOT NULL DEFAULT 'OPEN' CHECK (state IN ('OPEN','ANCHORED','RECLAIMED','PROVEN_ABSENT')),
	outcome_note TEXT NOT NULL DEFAULT '' CHECK (length(outcome_note) <= 512),
	discovered_at TEXT NOT NULL CHECK (length(discovered_at) = 30),
	settled_at TEXT NOT NULL DEFAULT '' CHECK (settled_at = '' OR length(settled_at) = 30)
);
CREATE INDEX idx_protection_orphan_snapshots_task ON protection_orphan_snapshots (task_uid, state, discovered_at, uid);
CREATE INDEX idx_protection_orphan_snapshots_run ON protection_orphan_snapshots (run_key, state, uid)`

func init() {
	register(Migration{Version: 87, SQL: protectionOrphanSnapshotsV87,
		VerifySQL: `SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE type = 'table' AND name = 'protection_orphan_snapshots')
AND EXISTS(SELECT 1 FROM sqlite_master WHERE type = 'index' AND name = 'idx_protection_orphan_snapshots_task')
AND EXISTS(SELECT 1 FROM sqlite_master WHERE type = 'index' AND name = 'idx_protection_orphan_snapshots_run')`})
}
