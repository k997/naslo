package migrations

// v48:audit action 词表追加四词(naslo-duik,2ea0 近义映射的词汇缺口收口):
//
//   - 'credential.remove':第二因子解除/移除(TOTP 解绑、passkey 删除)。
//     凭据移除与 credential.set/reset 是三个不同事实——「建立」与「移除」
//     在取证账本上必须可区分(设备丢失恢复路径依赖移除事实),故立词而非
//     复用。词形跟随家族动词形态(set/reset/group.member_remove 全部裸
//     动词小写),不用过去分词。
//   - 'storage.create':创建 Storage Space(格式化收据随行)。2ea0 把创建
//     链的格式化收据挪用 storage.destroy 落账(词汇注释当时的「格式化」
//     半边);空间行在创建事务里诞生,destroy 词对它读作「空间被销毁」的
//     假事实——创建事实入自己的词,storage.destroy 收窄回「销毁」单义。
//   - 'share.grant'/'share.revoke':共享目录授权行(share_folder_grants)
//     的建立/覆盖与移除。2ea0 挪用 role.grant/role.revoke 以
//     details.kind 区分;但 identity 角色面是 role.grant 的真实发射方
//     (api/identity_admin.go 的用户角色授予),两类授权是两个管理事实,
//     专词比 details 区分更诚实。role.* 词汇保留给 identity 角色面。
//
// 形状:audit_events 的 action CHECK 是白名单的一部分(v012/v013/v044
// 先例),追加词汇必须同批扩展 CHECK(appendTx 的 Go 白名单与 DB CHECK
// 是同一词汇的两半,注释明示 "extend … together")。重表搬迁逐字沿用
// v044 形状:建 v48 表 → 原样复制全部行 → 换名 → 重建三个索引;旧行
// 的词汇都在旧 CHECK 内,逐行原样带过,一行不丢。
const auditVocabularyExtensionV48 = `
CREATE TABLE audit_events_v48 (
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
INSERT INTO audit_events_v48 (id, at, source, actor_id, action, result, target, details_json, created_at)
	SELECT id, at, source, actor_id, action, result, target, details_json, created_at
	FROM audit_events;
DROP TABLE audit_events;
ALTER TABLE audit_events_v48 RENAME TO audit_events;
CREATE INDEX idx_audit_events_at ON audit_events(at);
CREATE INDEX idx_audit_events_actor_id ON audit_events(actor_id);
CREATE INDEX idx_audit_events_action ON audit_events(action)`

func init() {
	register(Migration{Version: 48, SQL: auditVocabularyExtensionV48})
}
