package migrations

// v52 扩展管理审计 action 与 result 约束(architecture.md §12; naslo-wpi7)。
// SQLite 不能原位扩展 CHECK,因此重建 audit_events 并逐列原样复制历史行,
// 再恢复 at/actor/action 三个索引。新动作是审计基础词汇;业务发射点由后续
// 任务接入。
const auditManagementVocabularyV52 = `
CREATE TABLE audit_events_v52 (
	id TEXT PRIMARY KEY,
	at TEXT NOT NULL CHECK (length(at) = 30),
	source TEXT NOT NULL CHECK (source IN ('WEB','API','CLI','SERVICE','SYSTEM','SCHEDULER','EXTERNAL','UNKNOWN')),
	actor_id TEXT,
	action TEXT NOT NULL CHECK (action IN (
		'auth.login_failure',
		'credential.set','credential.reset','credential.remove','session.revoke',
		'principal.create','principal.delete','principal.disable','principal.enable',
		'principal.invalidate',
		'role.grant','role.revoke','share.grant','share.revoke',
		'storage.grant','storage.revoke',
		'group.member_add','group.member_remove',
		'storage.create','storage.destroy','space.destroy','snapshot.destroy','share.delete',
		'network.apply','system.power','system.update','config.restore',
		'notify.requeue',
		'sharing.instance.scope_grant','sharing.instance.scope_revoke',
		'nativesvc.register','nativesvc.retire',
		'nativesvc.authorization.grant','nativesvc.authorization.revoke',
		'storage.quota.set','storage.quota.remove',
		'app.catalog.source.add','app.catalog.source.remove',
		'sync.endpoint.register','sync.endpoint.remove',
		'notify.rule.add','notify.rule.remove',
		'storage.migrate','storage.migration.adjudicate','storage.baseline.confirm',
		'search.policy.set','search.reindex','trash.policy.set',
		'sync.job.create','sync.conflict.resolve','sync.deletion.authorize','sync.baseline.confirm',
		'cert.rotate','cert.import','cert.rollback',
		'app.install','app.start','app.stop','app.upgrade','app.uninstall','app.data.delete','app.compose.import',
		'sharing.gerbera.plan_apply','sharing.s3gateway.plan_apply','trash.purge',
		'legacy.record')),
	result TEXT NOT NULL CHECK (result IN ('OK','DENIED','FAILED','UNCERTAIN')),
	target TEXT NOT NULL DEFAULT '',
	details_json TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(details_json)),
	created_at TEXT NOT NULL CHECK (length(created_at) = 30)
);
INSERT INTO audit_events_v52 (id, at, source, actor_id, action, result, target, details_json, created_at)
	SELECT id, at, source, actor_id, action, result, target, details_json, created_at
	FROM audit_events;
DROP TABLE audit_events;
ALTER TABLE audit_events_v52 RENAME TO audit_events;
CREATE INDEX idx_audit_events_at ON audit_events(at);
CREATE INDEX idx_audit_events_actor_id ON audit_events(actor_id);
CREATE INDEX idx_audit_events_action ON audit_events(action)`

func init() {
	register(Migration{Version: 52, SQL: auditManagementVocabularyV52})
}
