package migrations

// v7:导入意图与导入记录(naslo-v3u,docs/architecture.md §4.1"导入按
// 选择候选→确认真实身份和范围→登记产品引用"与 §5.1 已有目录直接导入
// 文件树)。两张新表各自钉住一段生命周期,不复用 v5 的 storage 表:
// storage_spaces 是产品身份行(导入只创建它,身份/授权语义不混入),
// space_bindings 要求 fs_uuid/wwn/serial 强字段(§3.2 后端绑定),本地
// 目录没有文件系统级强字段——目录的稳定身份是 (st_dev, st_ino) inode
// 对,落进本迁移的 import_records,不与 v5 词汇混写;v6 分配器只管数字
// 身份。既有表零改动,链连续性由 migrations 测试守护。
//
// import_intents 是"导入意图先行"的台账(旧仓经验 docs/lessons/storage.md
// §3:高危动作先落 PENDING 意图行,效应后置——create 与可用解耦):
//   - provider:登记意图的 Provider 实例(与 §3.2 后端绑定同一词汇轴,
//     由 Provider 自报,DDL 拒绝空值);
//   - path:导入意图指向的目录路径(访问位置;产品身份由 Judge 阶段在
//     同一写事务铸造的 storage_spaces 行承载,路径是登记键不是身份);
//   - state:OPEN(意图已登记、盘点/终态未落)|SETTLED(记录已落)|
//     ABANDONED(orphan 清理义务已履行)。PENDING→SETTLED 的效应后置
//     由 Judge 的 CAS 落定;OPEN 悬挂行就是 orphan(无主)记录,占用
//     路径直至显式 ABANDONED——这就是"orphan 有清理义务"的落库形态;
//   - record_id:SETTLED 后回填的 import_records.id;CHECK 钉死
//     SETTLED⇒record_id 非空,不存在"已结但无记录"的假终态;
//   - 部分唯一索引 import_intents_open_path:同路径至多一条 OPEN 意图
//     (partial UNIQUE 把"同路径重复导入被挡"钉进 schema,竞态时输家
//     在 INSERT 处收 UNIQUE,应用层翻译为 typed IMPORT_BLOCKED)。
//
// import_records 是"登记产品引用"的终态台账:
//   - space_id:导入创建的产品空间行 id(裸列引用,单表纪律:无跨表
//     外键——与 v5 space_bindings 同形,销毁/解绑语义各自独立);
//   - path:导入时记录的目录位置(UNIQUE:同路径二次导入被挡——路径
//     相同不证明同一对象,但同路径的第二次导入必须被拒绝,旧仓
//     "导入候选台账"纪律);
//   - device/inode:目录 inode 的 (st_dev, st_ino) 身份对(UNIQUE:
//     同身份二次导入被挡——同一目录换路径/经 bind 别名出现,身份
//     相同即同一对象,不重复登记);
//   - entry_count/total_bytes:Prepare 盘点落账的规模事实(扫描在事务
//     外完成,NX-0439 相分离);
//   - uid_inventory/gid_inventory:POSIX 属主数字 ID 清单,升序去重、
//     逗号分隔的定宽编码(旧仓 import_inventory_scan.go 的
//     sortedKeys 形态;空串=无条目),供身份映射核查消费;
//   - inventory_complete:盘点完整性 0/1。CHECK 钉死只能落 1:Judge
//     拒绝不完整快照(扫描不完整不能证明范围,fail closed),行级
//     不存在"已导入但盘点不完整"的状态;
//   - created_at:定宽 30 字符 jsonx UTC 时间戳(docs/lessons/
//     persistence.md §4)。
const importV7 = `CREATE TABLE import_intents (
	id TEXT PRIMARY KEY,
	provider TEXT NOT NULL CHECK (provider <> ''),
	path TEXT NOT NULL CHECK (path <> ''),
	state TEXT NOT NULL CHECK (state IN ('OPEN','SETTLED','ABANDONED')),
	record_id TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL CHECK (length(created_at) = 30),
	updated_at TEXT NOT NULL CHECK (length(updated_at) = 30),
	CHECK (state <> 'SETTLED' OR record_id <> '')
);
CREATE UNIQUE INDEX import_intents_open_path ON import_intents(path) WHERE state = 'OPEN';
CREATE TABLE import_records (
	id TEXT PRIMARY KEY,
	space_id TEXT NOT NULL CHECK (space_id <> ''),
	provider TEXT NOT NULL CHECK (provider <> ''),
	path TEXT NOT NULL CHECK (path <> ''),
	device TEXT NOT NULL CHECK (device <> ''),
	inode INTEGER NOT NULL CHECK (inode >= 0),
	entry_count INTEGER NOT NULL CHECK (entry_count >= 0),
	total_bytes INTEGER NOT NULL CHECK (total_bytes >= 0),
	uid_inventory TEXT NOT NULL DEFAULT '',
	gid_inventory TEXT NOT NULL DEFAULT '',
	inventory_complete INTEGER NOT NULL CHECK (inventory_complete = 1),
	created_at TEXT NOT NULL CHECK (length(created_at) = 30)
);
CREATE UNIQUE INDEX import_records_path ON import_records(path);
CREATE UNIQUE INDEX import_records_identity ON import_records(device, inode)`

func init() {
	register(Migration{Version: 7, SQL: importV7})
}
