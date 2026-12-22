package migrations

// v84:ExternalCompose 显式接管(naslo-q8s4p;architecture.md §7 导入应用
// 生命周期裁决,2026-11-16 用户):导入实例保持只读登记,生命周期经显式
// 「接管」动作解禁。两列升格进 apps 行(接管事实是行事实,不是旁路台账):
//
//   - compose_project:导入时现场核验过的原 compose 项目名(此前只在
//     app.compose.import 审计 detail project_ref 里,不入行)。它是接管的
//     前置锚:接管后引擎效应动词以它寻址(provider argv 的 -p 值只从本列
//     读,绝不由调用方发明)。默认 ” = 无原项目名锚——存量导入行(锚
//     升格前登记)与本列缺席同词,接管动词对它们 typed 拒绝,要求重新
//     发现+重新导入确认。
//   - management:接管事实词。” = 未接管(现状语义逐字不变:生命周期
//     动词 NOT_IMPLEMENTED、Uninstall 零引擎效应);'TakenOver' = 已接管
//     (生命周期按原项目名驱动)。CHECK 词表封闭,迁移后域内typed写路径
//     (TakeOverAppCAS)是唯一非默认值的写入点。默认 ” = 存量行不受影响
//     (升级不改变任何实例的管理命运——接管永远是显式用户动作)。
//
// 为什么 ADD COLUMN 而不重建:两列都带非空默认,ADD COLUMN 是无损扩展
// (v076 paused 先例);apps 行上没有需要收紧的既有约束。
//
// 本步同时扩展 audit_events 的 action CHECK(app.compose.takeover 一词):
// 表重建是 SQLite 扩 CHECK 的唯一方式(v12/v74/v77/v83 先例),搬迁逐行
// 无损。接管是权限面的显式管理决定(在用户自管栈上行使启停/升级/拆除),
// 与 app.upgrade/app.uninstall 同族落 §12 审计行,专词区分「导入登记」与
// 「接管」两类事实。
//
// 号段:本步开工前重查链尾为 v083,取 v084。
const appTakeoverV84 = `
ALTER TABLE apps ADD COLUMN compose_project TEXT NOT NULL DEFAULT '';
ALTER TABLE apps ADD COLUMN management TEXT NOT NULL DEFAULT '' CHECK (management IN ('','TakenOver'));
CREATE TABLE audit_events_v84 (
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
INSERT INTO audit_events_v84 (id, at, source, actor_id, action, result, target, details_json, created_at)
	SELECT id, at, source, actor_id, action, result, target, details_json, created_at
	FROM audit_events;
DROP TABLE audit_events;
ALTER TABLE audit_events_v84 RENAME TO audit_events;
CREATE INDEX idx_audit_events_at ON audit_events(at);
CREATE INDEX idx_audit_events_actor_id ON audit_events(actor_id);
CREATE INDEX idx_audit_events_action ON audit_events(action)`

func init() {
	register(Migration{Version: 84, SQL: appTakeoverV84,
		VerifySQL: `SELECT EXISTS(SELECT 1 FROM pragma_table_info('apps') WHERE name = 'compose_project')
	AND EXISTS(SELECT 1 FROM pragma_table_info('apps') WHERE name = 'management')
	AND EXISTS(SELECT 1 FROM sqlite_master WHERE type = 'table' AND name = 'audit_events'
		AND sql LIKE '%app.compose.takeover%')`})
}
