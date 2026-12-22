package migrations

// v089_app_compose_acknowledge_audit.go — audit_events 的 action CHECK 扩
// 'app.compose.acknowledge' 一词(naslo-w4rzk):漂移基线确认(admin 写
// 动作,可携 acceptSecurityDeviations 豁免)此前零审计——豁免高危姿态入
// 基线无留痕,41uf1『调用方据此落审计』的裁决在确认路径未履行。本步只
// 扩词表;确认/拒绝两态的审计写入在 internal/domain/apps/drift.go,词表
// 强制门在 audit_tx.go 的 appsAuditDetailKeys。
//
// 表重建是 SQLite 扩 CHECK 的唯一方式(v086 先例),搬迁逐行无损;词表
// 以 v086 全量清单为基(含历史词),仅追加新词。号段:本步开工前重查
// 链尾为 v088,取 v089。

const appComposeAcknowledgeAuditVocabularyV89 = `
CREATE TABLE audit_events_v89 (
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
		'app.compose.acknowledge',
		'sharing.gerbera.plan_apply','sharing.s3gateway.plan_apply','trash.purge',
		'protection.external.register','protection.external.remove','protection.external.verify',
		'legacy.record')),
	result TEXT NOT NULL CHECK (result IN ('OK','DENIED','FAILED','UNCERTAIN')),
	target TEXT NOT NULL DEFAULT '',
	details_json TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(details_json)),
	created_at TEXT NOT NULL CHECK (length(created_at) = 30)
);
INSERT INTO audit_events_v89 (id, at, source, actor_id, action, result, target, details_json, created_at)
	SELECT id, at, source, actor_id, action, result, target, details_json, created_at
	FROM audit_events;
DROP TABLE audit_events;
ALTER TABLE audit_events_v89 RENAME TO audit_events;
CREATE INDEX idx_audit_events_at ON audit_events(at);
CREATE INDEX idx_audit_events_actor_id ON audit_events(actor_id);
CREATE INDEX idx_audit_events_action ON audit_events(action)`

func init() {
	register(Migration{Version: 89, SQL: appComposeAcknowledgeAuditVocabularyV89,
		VerifySQL: `SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE type = 'table' AND name = 'audit_events'
		AND sql LIKE '%app.compose.acknowledge%')`})
}
