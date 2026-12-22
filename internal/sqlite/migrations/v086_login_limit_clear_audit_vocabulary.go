package migrations

// v86:login_limit.clear 审计词(naslo-uig20)。管理员清空纯 IP 登录限流
// 键(POST /api/v1/identity/login-limit/clear)是登录面的显式管理决定:
// 反代部署下纯 IP 键被全体客户端共享,清账解除的是全体性登录封锁,且持
// 管理员会话者可借它洗掉自己后续穷举的退避——落 §12 审计行专词留痕
// (details.cleared=删除条数,details.scope=ip_keys)。
//
// 表重建是 SQLite 扩 CHECK 的唯一方式(v12/v74/v77/v83/v84 先例),搬迁
// 逐行无损。号段:本步开工前重查链尾为 v085,取 v086。
const loginLimitClearAuditVocabularyV86 = `
CREATE TABLE audit_events_v86 (
	id TEXT PRIMARY KEY,
	at TEXT NOT NULL CHECK (length(at) = 30),
	source TEXT NOT NULL CHECK (source IN ('WEB','API','CLI','SERVICE','SYSTEM','SCHEDULER','EXTERNAL','UNKNOWN')),
	actor_id TEXT,
	action TEXT NOT NULL CHECK (action IN (
		'auth.login_failure',
		'credential.set','credential.reset','credential.remove','session.revoke','login_limit.clear',
		'principal.create','principal.delete','principal.disable','principal.enable',
		'principal.invalidate',
		'role.grant','role.revoke','share.grant','share.revoke',
		'storage.grant','storage.revoke','storage.folder.grant','storage.folder.revoke',
		'group.member_add','group.member_remove',
		'storage.create','storage.destroy','storage.export','storage.import-exported','space.destroy','snapshot.destroy','share.delete',
		'network.apply','system.power','system.update','config.restore',
		'notify.requeue',
		'sharing.instance.scope_grant','sharing.instance.scope_revoke',
		'nativesvc.register','nativesvc.retire',
		'nativesvc.start','nativesvc.stop','sharing.gerbera.deploy','sharing.gerbera.stop',
		'nativesvc.authorization.grant','nativesvc.authorization.revoke',
		'storage.quota.set','storage.quota.remove',
		'app.catalog.source.add','app.catalog.source.remove',
		'sync.endpoint.register','sync.endpoint.remove',
		'notify.rule.add','notify.rule.remove',
		'storage.migrate','storage.migration.adjudicate','storage.baseline.confirm',
		'search.policy.set','search.reindex','trash.policy.set',
		'sync.job.create','sync.conflict.resolve','sync.deletion.authorize','sync.baseline.confirm',
		'sync.job.pause','sync.job.resume',
		'cert.rotate','cert.import','cert.rollback',
		'app.install','app.start','app.stop','app.upgrade','app.uninstall','app.data.delete','app.compose.import','app.compose.takeover',
		'sharing.gerbera.plan_apply','sharing.s3gateway.plan_apply','trash.purge',
		'protection.external.register','protection.external.remove','protection.external.verify',
		'legacy.record')),
	result TEXT NOT NULL CHECK (result IN ('OK','DENIED','FAILED','UNCERTAIN')),
	target TEXT NOT NULL DEFAULT '',
	details_json TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(details_json)),
	created_at TEXT NOT NULL CHECK (length(created_at) = 30)
);
INSERT INTO audit_events_v86 (id, at, source, actor_id, action, result, target, details_json, created_at)
	SELECT id, at, source, actor_id, action, result, target, details_json, created_at
	FROM audit_events;
DROP TABLE audit_events;
ALTER TABLE audit_events_v86 RENAME TO audit_events;
CREATE INDEX idx_audit_events_at ON audit_events(at);
CREATE INDEX idx_audit_events_actor_id ON audit_events(actor_id);
CREATE INDEX idx_audit_events_action ON audit_events(action)`

func init() {
	register(Migration{Version: 86, SQL: loginLimitClearAuditVocabularyV86,
		VerifySQL: `SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE type = 'table' AND name = 'audit_events'
		AND sql LIKE '%login_limit.clear%')`})
}
