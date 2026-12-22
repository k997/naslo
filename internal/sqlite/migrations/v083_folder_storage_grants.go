package migrations

// v83:文件夹级逐主体授权行(naslo-0fohz;architecture.md §5.2/§6.1 文件夹
// 覆盖裁决)。一个 Shared Folder 上「主体 → RW|RO」的显式覆盖事实,逐主体
// 覆盖空间授权(v049 storage_grants 的「空间级只有完整 RW 一级」底座不动):
//
//   - folder_id:所属 Shared Folder 的裸列引用(v008 shared_folders.id,
//     无跨表外键——v049 同款「存在性事实」纪律:folder 与主体
//     (principals.id)的存在性都在领域写入事务内以只读 SQL 校验,
//     storage_grants(v049)/share_folder_grants(v037)同款形状);
//   - subject:策略主体串——裸主体 UID(USER/APP/PROTOCOL)或
//     "group:<组UID>"(组按稳定 UID 寻址),词汇与 v049 同一裁决;
//   - access:二值 RW|RO。词汇裁决(票面):DENY 不进本表——缺席即不可
//     访问(fail-closed),拒绝不需要第三值;share_folder_grants(v037)
//     的三值词汇是产品授权面的另一个事实,不随行;
//   - created_at/updated_at:定宽 30 字符 jsonx UTC(全库规范形态)。
//
// 主键 (folder_id, subject):一个文件夹一个主体至多一行——重复设值是
// 覆盖(upsert,latest write wins;覆盖语义是产品裁决「设 RW/设 RO/清除
// 覆盖」的唯一写形状,updated_at 前进、created_at 保留)。无
// entity_version:纯事实行,v049 同款形状;行的时间戳由领域维护。
//
// 与 v037 share_folder_grants 的差异:本表是协议面授权行的当前事实源
// (share_folder_grants 行模型已随 naslo-oivm.4 退役),且随 folder 墓碑
// 清理——共享域 DeleteFolder 在墓碑 CAS 命中的同一事务内删除本表该
// folder 的全部行(删除资源随行清除它自己的授权覆盖;folder UID 从不复
// 用,墓碑后行不可能复活)。
//
// 本步同时扩展 audit_events 的 action CHECK(storage.folder.grant /
// storage.folder.revoke 两词):表重建是 SQLite 扩 CHECK 的唯一方式
// (v12/v74/v77 先例),搬迁逐行无损。授权行是权限面的显式管理决定,与
// storage.grant/storage.revoke 同族落 §12 审计行,专词区分「空间级完整
// RW 授权」与「文件夹级 RW/RO 覆盖」两类事实。
//
// 号段:本步开工前重查链尾为 v082,取 v083。
const folderStorageGrantsV83 = `
CREATE TABLE folder_storage_grants (
	folder_id  TEXT NOT NULL,
	subject    TEXT NOT NULL CHECK (subject <> ''),
	access     TEXT NOT NULL CHECK (access IN ('RW','RO')),
	created_at TEXT NOT NULL CHECK (length(created_at) = 30),
	updated_at TEXT NOT NULL CHECK (length(updated_at) = 30),
	PRIMARY KEY (folder_id, subject)
);
CREATE TABLE audit_events_v83 (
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
		'app.install','app.start','app.stop','app.upgrade','app.uninstall','app.data.delete','app.compose.import',
		'sharing.gerbera.plan_apply','sharing.s3gateway.plan_apply','trash.purge',
		'protection.external.register','protection.external.remove','protection.external.verify',
		'legacy.record')),
	result TEXT NOT NULL CHECK (result IN ('OK','DENIED','FAILED','UNCERTAIN')),
	target TEXT NOT NULL DEFAULT '',
	details_json TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(details_json)),
	created_at TEXT NOT NULL CHECK (length(created_at) = 30)
);
INSERT INTO audit_events_v83 (id, at, source, actor_id, action, result, target, details_json, created_at)
	SELECT id, at, source, actor_id, action, result, target, details_json, created_at
	FROM audit_events;
DROP TABLE audit_events;
ALTER TABLE audit_events_v83 RENAME TO audit_events;
CREATE INDEX idx_audit_events_at ON audit_events(at);
CREATE INDEX idx_audit_events_actor_id ON audit_events(actor_id);
CREATE INDEX idx_audit_events_action ON audit_events(action)`

func init() {
	register(Migration{Version: 83, SQL: folderStorageGrantsV83,
		VerifySQL: `SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE type = 'table' AND name = 'folder_storage_grants')
	AND EXISTS(SELECT 1 FROM sqlite_master WHERE type = 'table' AND name = 'audit_events'
		AND sql LIKE '%storage.folder.grant%' AND sql LIKE '%storage.folder.revoke%')`})
}
