package migrations

// v70:storage_zfs_pool_records——ZFS 池-数据集空间的身份与挂载意图台账
// (naslo-bene ZFS 放行腿,§5.1「ZFS:使用原生结构及身份」)。
//
// 为什么是新表而不是 mount_records 扩展:mount_records 的生命周期是
// fstab 的(PENDING→APPLIED = fstab.add 落盘并回填 backup_path,终态
// REMOVED = 撤条),而 zfs 在 fstab 词表外且属盲挂禁止落盘类型
// (internal/helper/fstab.go/mountvocab.go——落盘即驱动后端盲挂,遮蔽
// 目标内容)。ZFS 数据集的挂载是 canmount=noauto 下的显式原生动词
// (zfs mount),持久化语义是「这个数据集该挂在哪」的意图行,不是
// fstab 条目影子。把 zfs 行塞进 mount_records 等于把 fstab 生命周期
// 伪装成 zfs 生命周期(2026-10-16 follow-up 论证,票面 notes)。
//
// 行语义:一行 = 一个受管 ZFS 池-数据集空间:
//
//	pool_name   产品铸造的池名(nsl-+16hex;名字不是身份,仅寻址词);
//	pool_guid   池身份锚(zpool get -H -p -o value guid 的十进制串,VM 轮
//	            leg2 逐字;名字同≠身份同,一切身份判定读 GUID);
//	dataset     数据集名 <pool>/<leaf>(canmount=noauto 模板的产品词);
//	mount_point 数据集挂载意图的目标(绝对路径);
//	state       PENDING|MOUNTED(DDL CHECK 钉死词汇)
//	            PENDING = 意图已登记,数据集显式挂载未结算(创建链台账
//	                      腿落下;挂载效应失败时行保持 PENDING,显式
//	                      SettleZFSDatasetMount 重试——fstab 链同款恢复
//	                      语义);
//	            MOUNTED = 数据集显式挂载已落并经观察认账(CAS 终态);
//
// 约束:UNIQUE(space_uid)(一空间至多一条 zfs 记录,与 space_bindings
// 的单绑定不变量同构);UNIQUE(pool_guid)(一个池至多绑定一个空间——
// 身份锚独占);部分唯一索引 idx_storage_zfs_pool_records_open_point:
// 一个挂载点至多一条开放(PENDING/MOUNTED)记录(与 mount_records 的
// 开放 (device, mount_point) 占用同构)。
//
// 不建跨表外键(骨架 v2 纪律);时间列定宽 30 字符 jsonx UTC。
const storageZFSPoolRecordsV70 = `
CREATE TABLE storage_zfs_pool_records (
	id TEXT PRIMARY KEY CHECK (id GLOB 'zfsr-*' AND length(id) = 27),
	space_uid TEXT NOT NULL CHECK (length(space_uid) = 26 AND space_uid GLOB 'spc-*'),
	pool_name TEXT NOT NULL CHECK (length(pool_name) > 0 AND length(pool_name) <= 128 AND pool_name NOT GLOB '-*'),
	pool_guid TEXT NOT NULL CHECK (length(pool_guid) > 0 AND length(pool_guid) <= 20),
	dataset TEXT NOT NULL CHECK (length(dataset) > 1 AND length(dataset) <= 257),
	mount_point TEXT NOT NULL CHECK (length(mount_point) > 1 AND mount_point GLOB '/*'),
	state TEXT NOT NULL CHECK (state IN ('PENDING','MOUNTED')),
	created_at TEXT NOT NULL CHECK (length(created_at) = 30),
	updated_at TEXT NOT NULL CHECK (length(updated_at) = 30),
	UNIQUE (space_uid),
	UNIQUE (pool_guid)
);
CREATE UNIQUE INDEX idx_storage_zfs_pool_records_open_point
	ON storage_zfs_pool_records (mount_point) WHERE state IN ('PENDING','MOUNTED')`

func init() {
	register(Migration{Version: 70, SQL: storageZFSPoolRecordsV70,
		VerifySQL: `SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE type = 'table' AND name = 'storage_zfs_pool_records')
	AND EXISTS(SELECT 1 FROM sqlite_master WHERE type = 'index' AND name = 'idx_storage_zfs_pool_records_open_point')`})
}
