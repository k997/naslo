package migrations

// v50:audit action 词表追加两词(naslo-oivm.1,§6.1「权限变更由后端校验
// 并执行……记录必要审计信息」;v048 的词汇缺口收口先例):
//
//   - 'storage.grant':Storage Space 逐主体授权行(storage_grants,v049)
//     的建立/覆盖。share.grant/share.revoke 是 Shared Folder 产品访问级
//     行(三值 RW/RO/DENY)的专词;Storage 授权是另一个域的另一类事实
//     (§5.1 完整 RW、父子继承),details 区分不改变词义混同——专词比
//     details 更诚实(v048 对 share.grant 的同一裁决)。
//   - 'storage.revoke':同一授权行的移除。「建立」与「移除」在取证账本
//     上必须可区分(v048 credential.remove 同一裁决)。
//
// 形状:audit_events 的 action CHECK 是白名单的一半(v012/v013/v044/v048
// 先例),追加词汇必须同批扩展 CHECK(appendTx 的 Go 白名单与 DB CHECK
// 是同一词汇的两半,"extend … together")。重表搬迁逐字沿用 v048/v044
// 形状:建 v50 表 → 原样复制全部行 → 换名 → 重建三个索引;旧行的词汇
// 都在旧 CHECK 内,逐行原样带过,一行不丢。
const auditStorageGrantVocabularyV50 = `
CREATE TABLE audit_events_v50 (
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
		'legacy.record')),
	result TEXT NOT NULL CHECK (result IN ('OK','DENIED','FAILED')),
	target TEXT NOT NULL DEFAULT '',
	details_json TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(details_json)),
	created_at TEXT NOT NULL CHECK (length(created_at) = 30)
);
INSERT INTO audit_events_v50 (id, at, source, actor_id, action, result, target, details_json, created_at)
	SELECT id, at, source, actor_id, action, result, target, details_json, created_at
	FROM audit_events;
DROP TABLE audit_events;
ALTER TABLE audit_events_v50 RENAME TO audit_events;
CREATE INDEX idx_audit_events_at ON audit_events(at);
CREATE INDEX idx_audit_events_actor_id ON audit_events(actor_id);
CREATE INDEX idx_audit_events_action ON audit_events(action)`

func init() {
	register(Migration{Version: 50, SQL: auditStorageGrantVocabularyV50})
}
