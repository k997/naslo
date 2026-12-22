package migrations

// v71:blockshare_targets——块共享 target 记录落控制库(naslo-5rqx,
// architecture.md §5.4)。
//
// 为什么需要这张表:targetcli/nvmet 的真实效应经 saveconfig.json 持久
// (helper 侧每腿写后读回),而产品记录此前只在进程内 Model 的 map 里
// (internal/domain/blockshare/model.go)——重启后 Model 清空,CreateTarget
// 撞已存在内核 target、「后端名永不复用」的墓碑承诺失效。本表把记录
// (含 destroyed 墓碑)落控制库,装配时经 LoadModel 重建,并与 saveconfig
// 读回对账(internal/domain/blockshare/persist.go、reconcile.go)。
//
// 行语义:一行 = 一个 target 记录(全生命周期,destroyed 墓碑行保留):
//
//	id         NAS 侧稳定身份(bs-+22 位 base64,ids.NewUID);
//	name       后端身份词(iqn./nqn. 词形,UNIQUE——destroyed 墓碑行继续
//	           占名,同名重创建在库层就撞 UNIQUE(typed ALREADY_EXISTS),
//	           「后端名永不复用」由 schema 而非进程内存承诺);
//	state      created|mapped|published|destroyed(与域状态机词汇一致,
//	           DDL CHECK 钉死);撤销链中途落账的行可以是
//	           published-with-zero-ACL(逐腿证实逐腿持久化的合法中间态),
//	           state 与集合的一致性不在 DDL 里假设;
//	luns_json  LUN 映射集的 canonical JSON 数组([{"lun":N,"backing":
//	           "vol-…"}…],LUN id 升序;json_valid+json_type='array' 钉
//	           形状,元素词形由域装载校验钉死);
//	acls_json  ACL 集([{"initiator":"iqn.…"}…],名字字典序);
//	created_at/updated_at 定宽 30 字符 jsonx UTC(lessons §4)。
//
// 不存 protocol 列:协议词从名字前缀派生(names.go 裁决「名字与协议之间
// 不存在可漂移的双字段」),落库再存一份只会制造可漂移副本。不设
// entity_version:记录写入由 Model 互斥串行、库行是模型状态的影子,
// 尚无 API 面需要乐观并发(epic naslo-55i 拆票接入时按真实需要再加,
// lessons 原则 10)。LUN/ACL 集合走 JSON 列而非子表:一次动词快照 = 一
// 行单写,RowsAffected 两段式只有一个判定面(operations.conflict_domains_json
// 同款先例);集合元素唯一性由域装载校验钉死。
//
// 不建跨表外键(骨架 v2 纪律)。
const blockshareTargetsV71 = `
CREATE TABLE blockshare_targets (
	id TEXT PRIMARY KEY CHECK (id GLOB 'bs-*' AND length(id) = 25),
	name TEXT NOT NULL UNIQUE CHECK (length(name) > 0 AND length(name) <= 223),
	state TEXT NOT NULL CHECK (state IN ('created','mapped','published','destroyed')),
	luns_json TEXT NOT NULL CHECK (json_valid(luns_json) AND json_type(luns_json) = 'array'),
	acls_json TEXT NOT NULL CHECK (json_valid(acls_json) AND json_type(acls_json) = 'array'),
	created_at TEXT NOT NULL CHECK (length(created_at) = 30),
	updated_at TEXT NOT NULL CHECK (length(updated_at) = 30)
)`

func init() {
	register(Migration{Version: 71, SQL: blockshareTargetsV71,
		VerifySQL: `SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE type = 'table' AND name = 'blockshare_targets')`})
}
