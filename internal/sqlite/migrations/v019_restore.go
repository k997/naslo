package migrations

// v19:恢复与验证域层(naslo-lrj.3,architecture.md §8.1"恢复前展示来源、
// 目标、覆盖范围和依赖;成功以数据读回复核为准")。两张表:
//
//   - restore_items:逐 item 发布账本(断点续做的事实面)。一行 = 一个
//     已发布(plan 冻结覆盖范围内的一个 item 落到隔离目标)的恢复项;
//     没有发布事实就没有行(没有证据不写行)。主键 (plan_key, rel_path):
//     plan_key 是恢复计划的确定性身份(point+隔离目标+选集的 sha256
//     截断,"rst-"+20hex)——同一计划的中断 resume / 重提交沿 plan_key
//     接回同一组已发布事实,已发布的 item 跳过、未发布的重做(NX-0307
//     同族的"先读台账再动手");不同计划(换目标/换选集)永不共享行,
//     冲突门对新计划照样成立。行只增不删:发布是既成事实,失败/中断
//     不清零已发布部分(§9 取消是请求,已发生的部分不清零)。
//
//   - verify_evidence:验证证据(naslo-lrj.3 verify 两级)。一行 = 一次
//     完成的验证:level CONTENT_METADATA(锚定清单重推导,元数据级)
//     或 RESTORE_DRILL(真走 restore 缝 + 逐 item 数据读回,内容级);
//     outcome PASSED|FAILED 加 anchor_digest(验证所对照的账本锚)与
//     evidence_json(具体证据)。机制失败(引擎起不来等)不落证据行、
//     不升级 integrity——证据行只记"验证发生了且得出结论"。
//     不继承是结构性的:证据的查询面按 (point_uid, level) 精确取,
//     一级的证据永远答不了另一级的查询;一个点的证据永远不延伸到
//     另一个点(每次读回都对照本地锚,"上次验证过"不继承)。
//
// 两表全部单表无外键(骨架纪律,同 v4/v10/v11/v14/v15);时间戳定宽 30
// 字符 jsonx UTC(persistence.md §4)。

const restoreV19 = `CREATE TABLE restore_items (
	plan_key TEXT NOT NULL CHECK (length(plan_key) = 24 AND plan_key GLOB 'rst-*'),
	point_uid TEXT NOT NULL CHECK (point_uid GLOB 'bpt-*' AND length(point_uid) = 28),
	rel_path TEXT NOT NULL CHECK (length(rel_path) >= 1 AND length(rel_path) <= 4096),
	item_type TEXT NOT NULL CHECK (item_type IN ('file','dir')),
	item_size INTEGER NOT NULL CHECK (item_size >= 0),
	published_at TEXT NOT NULL CHECK (length(published_at) = 30),
	PRIMARY KEY (plan_key, rel_path)
);
CREATE INDEX idx_restore_items_point ON restore_items (point_uid);
CREATE TABLE verify_evidence (
	uid TEXT PRIMARY KEY CHECK (uid GLOB 'ver-*' AND length(uid) = 26),
	point_uid TEXT NOT NULL CHECK (point_uid GLOB 'bpt-*' AND length(point_uid) = 28),
	level TEXT NOT NULL CHECK (level IN ('CONTENT_METADATA','RESTORE_DRILL')),
	outcome TEXT NOT NULL CHECK (outcome IN ('PASSED','FAILED')),
	anchor_digest TEXT NOT NULL CHECK (length(anchor_digest) = 64),
	evidence_json TEXT NOT NULL CHECK (length(evidence_json) >= 2 AND length(evidence_json) <= 65536),
	created_at TEXT NOT NULL CHECK (length(created_at) = 30)
);
CREATE INDEX idx_verify_evidence_point ON verify_evidence (point_uid, level, created_at)`

func init() {
	register(Migration{Version: 19, SQL: restoreV19})
}
