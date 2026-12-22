package migrations

// v44:audit action 词表追加 principal.invalidate(naslo-zgx.1;§C14
// 「标记失效,提示修复引用,不自动重建/删除权限」)。外部身份(LINUX_LOCAL)
// 被宿主外部删除后,naslo 侧的唯一动作是标失效——它与 principal.disable
// 是两个事实(TOMBSTONED ≠ DISABLED:失效 = 身份真相源已消失的如实标记,
// 停用 = 管理员主动撤权),审计词汇不得混用,故新增动作而非复用。
//
// 形状:audit_events 的 action CHECK 是白名单的一部分(v012/v013 先例),
// 追加词汇必须同批扩展 CHECK(.AppendTx 的 Go 白名单与 DB CHECK 是同一
// 词汇的两半,注释明示 "extend … together")。重表搬迁逐字沿用 v013 形状:
// 建 v44 表 → 原样复制全部行 → 换名 → 重建三个索引。
const auditPrincipalInvalidateV44 = `
CREATE TABLE audit_events_v44 (
	id TEXT PRIMARY KEY,
	at TEXT NOT NULL CHECK (length(at) = 30),
	source TEXT NOT NULL CHECK (source IN ('WEB','API','CLI','SERVICE','SYSTEM','SCHEDULER','EXTERNAL','UNKNOWN')),
	actor_id TEXT,
	action TEXT NOT NULL CHECK (action IN (
		'auth.login_failure',
		'credential.set','credential.reset','session.revoke',
		'principal.create','principal.delete','principal.disable','principal.enable',
		'principal.invalidate',
		'role.grant','role.revoke','group.member_add','group.member_remove',
		'storage.destroy','space.destroy','snapshot.destroy','share.delete',
		'network.apply','system.power','system.update','config.restore',
		'notify.requeue',
		'legacy.record')),
	result TEXT NOT NULL CHECK (result IN ('OK','DENIED','FAILED')),
	target TEXT NOT NULL DEFAULT '',
	details_json TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(details_json)),
	created_at TEXT NOT NULL CHECK (length(created_at) = 30)
);
INSERT INTO audit_events_v44 (id, at, source, actor_id, action, result, target, details_json, created_at)
	SELECT id, at, source, actor_id, action, result, target, details_json, created_at
	FROM audit_events;
DROP TABLE audit_events;
ALTER TABLE audit_events_v44 RENAME TO audit_events;
CREATE INDEX idx_audit_events_at ON audit_events(at);
CREATE INDEX idx_audit_events_actor_id ON audit_events(actor_id);
CREATE INDEX idx_audit_events_action ON audit_events(action)`

func init() {
	register(Migration{Version: 44, SQL: auditPrincipalInvalidateV44})
}
