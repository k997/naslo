package migrations

// v66:storage_destroy_attempts——空间销毁的在途尝试与逐成员进度
// (naslo-8dct.13,S-4 多成员销毁中途失败恢复缺口)。
//
// 缺口:多成员聚合销毁的链序是「卸载腿(umount+撤条)→ 逐成员擦除 →
// 写后必观察 → 台账结算」,第二成员效应前拒绝时,第一成员已擦、挂载
// 已退场,而空间与绑定保持 Managed——重试预检按身份决策表 A1(对象
// 在、挂载消失)typed NOT_FOUND 拒绝,普通销毁路径永久不可达,空间
// 卡死在部分销毁态(确定性复现
// TestDestroyAggregateSecondMemberFailureLeavesDetachedManagedBinding)。
//
// 行语义:一行 = 一次销毁链起跑的持久授权与进度(效应前落行;它是
// 「这次擦除被确认过」的跨尝试证据):
//
//	state       RUNNING|SETTLED(DDL CHECK 钉死词汇)
//	            RUNNING  = 授权有效,销毁未结算(可续作);
//	            SETTLED  = 与 ReleaseSpace 同事务落定(销毁完成;
//	                       事务回滚则行保持 RUNNING,空间保持 Managed,
//	                       两者永不失配);
//	anchor      起跑链的决策锚(sha256)——授权的世界快照回查词形;
//	fs_uuid     被绑定文件系统身份 = 擦除作用域的身份锚(续作核验按它);
//	members_json 起跑时结算的聚合成员集(预检观察,[{majorMinor,serial,
//	             sizeBytes}] 规范 JSON 数组)——跨尝试的持久成员身份:
//	             续作按它核对「成员还在不在、还是不是那块盘」;
//	wiped_json  已证清空的成员 major:minor 数组(每笔效应收据认账后
//	             即时落行;崩溃丢一笔进度时,续作以「作用域成员现为
//	             空白」的世界观察为权威补认——进度是缓存,观察是事实);
//
// 唯一部分索引 idx_storage_destroy_attempts_open:一个空间至多一条
// RUNNING 行(开放尝试占用,与 space_migrations OPEN 索引同构);新链
// 起跑替换旧 RUNNING 行(旧行零进度或进度可由世界重推导,重置安全),
// SETTLED 行保留留痕,无删路。
//
// 不建跨表外键(骨架 v2 纪律);时间列定宽 30 字符 jsonx UTC。
const storageDestroyAttemptsV66 = `
CREATE TABLE storage_destroy_attempts (
	id TEXT PRIMARY KEY CHECK (id GLOB 'datt-*' AND length(id) = 27),
	space_uid TEXT NOT NULL CHECK (length(space_uid) = 26 AND space_uid GLOB 'spc-*'),
	anchor TEXT NOT NULL CHECK (length(anchor) = 64),
	fs_uuid TEXT NOT NULL CHECK (length(fs_uuid) > 0),
	provider TEXT NOT NULL CHECK (length(provider) > 0),
	members_json TEXT NOT NULL CHECK (json_valid(members_json) AND json_type(members_json) = 'array'),
	wiped_json TEXT NOT NULL CHECK (json_valid(wiped_json) AND json_type(wiped_json) = 'array'),
	state TEXT NOT NULL CHECK (state IN ('RUNNING','SETTLED')),
	created_at TEXT NOT NULL CHECK (length(created_at) = 30),
	updated_at TEXT NOT NULL CHECK (length(updated_at) = 30)
);
CREATE UNIQUE INDEX idx_storage_destroy_attempts_open
	ON storage_destroy_attempts (space_uid) WHERE state = 'RUNNING'`

func init() {
	register(Migration{Version: 66, SQL: storageDestroyAttemptsV66,
		VerifySQL: `SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE type = 'table' AND name = 'storage_destroy_attempts')
AND EXISTS(SELECT 1 FROM sqlite_master WHERE type = 'index' AND name = 'idx_storage_destroy_attempts_open')`})
}
