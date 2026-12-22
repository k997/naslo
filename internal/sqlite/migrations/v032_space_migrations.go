package migrations

// v32:space_migrations——显式 Storage Space 迁移台账(naslo-d3z.2;
// architecture.md §5.1「显式空间迁移采用『目标准备 → 数据复制/校验 →
// 处理写入窗口 → 切换后端绑定 → 验证引用』;不能证明外部写已停止时
// 保留源并拒绝破坏性切换。稳定产品 ID 可保留,实际后端身份必须更新
// 并确认」)。
//
// 一行 = 一次迁移尝试(attempt-scoped):重试 = 新行,旧行是证据,永不
// 复写终态行。迁移是长操作,行携带三态结果词汇 + 阶段游标:
//
//   - phase:阶段游标(PREPARE→COPY→VERIFY→WRITE_WINDOW→SWITCH→
//     VALIDATE,冻结 CHECK),记录"最后开始推进的阶段";每段完成即
//     CAS 前进,崩溃后行停在最后已持久化的段界;
//   - outcome:三态结果纪律(RUNNING 在途;SUCCEEDED/FAILED 终态;
//     UNCERTAIN=效应已可能发生而观察证明不了结果;COMMIT_UNCERTAIN=
//     切换序列已越过不可回退标记而台账结算未确认)——UNCERTAIN/
//     COMMIT_UNCERTAIN 交恢复判定(Adjudicate,域面),绝不盲结算;
//   - 空间列 space_uid:被迁移空间的稳定产品 ID(spc-);迁移保留
//     产品 ID,只换后端绑定身份——本表永不存新产品 ID,因为不存在;
//   - target_*:目标准备段的事实(设备引用/内核身份/文件系统类型/
//     复制期暂挂点;格式化收据观察到的 fs_uuid 与方案期望的 wwn/
//     serial 在效应后回填)。目标身份是绑定切换的强字段来源;
//   - source_*:源侧事实(绑定 fs_uuid/设备引用/内核身份/源 APPLIED
//     挂载记录)在起跑时钉死——「失败路径不丢数据」的证据基座:
//     任何失败都可对照本行证明源绑定与源数据未被触碰;
//   - source_digest/target_digest:复制收据的读窗口摘要与校验段对
//     目标的独立重读摘要(与 sync 的 digest 纪律同形:verify 只复检
//     实际拷贝的字节);不一致 = 切换拒绝,两串都在行上可回查;
//   - fail_phase/fail_code/fail_reason:typed 拒绝的落点与原因
//     (wire 码 + UPPER_SNAKE token,逐字上屏);
//   - note:写入窗口证据(已暂停的 NAS 管理入口)与结算备注。
//
// 唯一部分索引 idx_space_migrations_open:一个空间至多一条在途尝试
// (RUNNING/UNCERTAIN/COMMIT_UNCERTAIN)——与 OPEN 导入意图同构的
// 「开放尝试占用」机制点;终态行不限,历史全留。
//
// 不建跨表外键(骨架 v2 纪律);词表列 CHECK 钉死;时间列定宽 30
// 字符 jsonx UTC;entity_version 乐观并发计数器同 storage 域行风格。

const spaceMigrationsV32 = `CREATE TABLE space_migrations (
	id TEXT PRIMARY KEY CHECK (id GLOB 'smig-*' AND length(id) = 27),
	space_uid TEXT NOT NULL CHECK (length(space_uid) = 26 AND space_uid GLOB 'spc-*'),
	phase TEXT NOT NULL CHECK (phase IN ('PREPARE','COPY','VERIFY','WRITE_WINDOW','SWITCH','VALIDATE')),
	outcome TEXT NOT NULL CHECK (outcome IN ('RUNNING','SUCCEEDED','FAILED','UNCERTAIN','COMMIT_UNCERTAIN')),
	target_device_ref TEXT NOT NULL,
	target_major_minor TEXT NOT NULL CHECK (length(target_major_minor) > 0),
	target_fs_type TEXT NOT NULL,
	target_staging_mount TEXT NOT NULL,
	target_fs_uuid TEXT NOT NULL DEFAULT '',
	target_wwn TEXT NOT NULL DEFAULT '',
	target_serial TEXT NOT NULL DEFAULT '',
	source_fs_uuid TEXT NOT NULL DEFAULT '',
	source_device_ref TEXT NOT NULL DEFAULT '',
	source_major_minor TEXT NOT NULL DEFAULT '',
	source_mount_record_uid TEXT NOT NULL DEFAULT '',
	source_digest TEXT NOT NULL DEFAULT '',
	target_digest TEXT NOT NULL DEFAULT '',
	fail_phase TEXT NOT NULL DEFAULT '',
	fail_code TEXT NOT NULL DEFAULT '',
	fail_reason TEXT NOT NULL DEFAULT '',
	note TEXT NOT NULL DEFAULT '',
	entity_version INTEGER NOT NULL CHECK (entity_version >= 1),
	created_at TEXT NOT NULL CHECK (length(created_at) = 30),
	updated_at TEXT NOT NULL CHECK (length(updated_at) = 30)
);
CREATE UNIQUE INDEX idx_space_migrations_open
	ON space_migrations (space_uid)
	WHERE outcome IN ('RUNNING','UNCERTAIN','COMMIT_UNCERTAIN')`

func init() {
	register(Migration{Version: 32, SQL: spaceMigrationsV32})
}
