package migrations

// v77 adds the sync task scheduling-control audit actions sync.job.pause
// and sync.job.resume (naslo-y6b1, §2.5): pausing a task's schedule is a
// deployment-level management decision (it stops future automatic triggers
// without touching in-flight runs, baselines, or deletion authorizations),
// so both directions leave §12 audit rows with the schedule word and the
// before/after pause facts. Table rebuild is the only way to extend the
// action CHECK in SQLite (v12/v74 precedent); the copy is lossless.
const syncSchedulingAuditVocabularyV77 = `
CREATE TABLE audit_events_v77 (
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
		'app.install','app.start','app.stop','app.upgrade','app.uninstall','app.data.delete','app.compose.import',
		'sharing.gerbera.plan_apply','sharing.s3gateway.plan_apply','trash.purge',
		'protection.external.register','protection.external.remove','protection.external.verify',
		'legacy.record')),
	result TEXT NOT NULL CHECK (result IN ('OK','DENIED','FAILED','UNCERTAIN')),
	target TEXT NOT NULL DEFAULT '',
	details_json TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(details_json)),
	created_at TEXT NOT NULL CHECK (length(created_at) = 30)
);
INSERT INTO audit_events_v77 (id, at, source, actor_id, action, result, target, details_json, created_at)
	SELECT id, at, source, actor_id, action, result, target, details_json, created_at
	FROM audit_events;
DROP TABLE audit_events;
ALTER TABLE audit_events_v77 RENAME TO audit_events;
CREATE INDEX idx_audit_events_at ON audit_events(at);
CREATE INDEX idx_audit_events_actor_id ON audit_events(actor_id);
CREATE INDEX idx_audit_events_action ON audit_events(action)`

func init() {
	register(Migration{Version: 77, SQL: syncSchedulingAuditVocabularyV77,
		VerifySQL: `SELECT EXISTS(SELECT 1 FROM pragma_table_info('audit_events') WHERE name = 'action')
	AND EXISTS(SELECT 1 FROM sqlite_master WHERE type = 'table' AND name = 'audit_events'
		AND sql LIKE '%sync.job.pause%' AND sql LIKE '%sync.job.resume%')`})
}
