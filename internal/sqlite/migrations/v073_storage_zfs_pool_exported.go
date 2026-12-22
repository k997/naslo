package migrations

// v73:storage_zfs_pool_records.state 词表扩展 'EXPORTED'(naslo-rir3 ZFS
// export 腿产品语义,2026-10-22 裁决):export=暂时下线动词——Managed 归属
// 保持,池从内核导出(zpool export),成员盘数据原样保留可再导入;与
// release(停止管理不断服务)和 destroy(销毁数据)三动词互补(§4.1
// 删除资源≠删除数据)。
//
// 为什么重建表:SQLite 不能原位改 CHECK 约束,唯一途径是建新表→拷数据
// →删旧表→改名(v042/v069/v072 同款;本表无外键引用,不需要
// RequiresFKOff)。
//
// 数据映射:逐列原样拷贝——存量行只有 PENDING|MOUNTED 两词,不产生任何
// EXPORTED 行(首条 EXPORTED 行只由域动词 ExportSpace 的台账 CAS 写入,
// 迁移从不发明事实)。
//
// 开放挂载点部分唯一索引随重建表原样回归,覆盖面刻意不扩:EXPORTED 行
// 不占用开放挂载点(exported 池的挂载点在物理世界已释放);再导入动词
// 在效应前以开放占用预检 typed 拒绝冲突,不靠索引事后报错。

const storageZFSPoolRecordsExportedV73 = `
CREATE TABLE storage_zfs_pool_records_v73 (
	id TEXT PRIMARY KEY CHECK (id GLOB 'zfsr-*' AND length(id) = 27),
	space_uid TEXT NOT NULL CHECK (length(space_uid) = 26 AND space_uid GLOB 'spc-*'),
	pool_name TEXT NOT NULL CHECK (length(pool_name) > 0 AND length(pool_name) <= 128 AND pool_name NOT GLOB '-*'),
	pool_guid TEXT NOT NULL CHECK (length(pool_guid) > 0 AND length(pool_guid) <= 20),
	dataset TEXT NOT NULL CHECK (length(dataset) > 1 AND length(dataset) <= 257),
	mount_point TEXT NOT NULL CHECK (length(mount_point) > 1 AND mount_point GLOB '/*'),
	state TEXT NOT NULL CHECK (state IN ('PENDING','MOUNTED','EXPORTED')),
	created_at TEXT NOT NULL CHECK (length(created_at) = 30),
	updated_at TEXT NOT NULL CHECK (length(updated_at) = 30),
	UNIQUE (space_uid),
	UNIQUE (pool_guid)
);
INSERT INTO storage_zfs_pool_records_v73 (id, space_uid, pool_name, pool_guid, dataset, mount_point, state, created_at, updated_at)
    SELECT id, space_uid, pool_name, pool_guid, dataset, mount_point, state, created_at, updated_at FROM storage_zfs_pool_records;
DROP TABLE storage_zfs_pool_records;
ALTER TABLE storage_zfs_pool_records_v73 RENAME TO storage_zfs_pool_records;
CREATE UNIQUE INDEX idx_storage_zfs_pool_records_open_point
	ON storage_zfs_pool_records (mount_point) WHERE state IN ('PENDING','MOUNTED')`

func init() {
	register(Migration{Version: 73, SQL: storageZFSPoolRecordsExportedV73,
		VerifySQL: `SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE name = 'storage_zfs_pool_records' AND sql LIKE '%EXPORTED%')
	AND EXISTS(SELECT 1 FROM sqlite_master WHERE type = 'index' AND name = 'idx_storage_zfs_pool_records_open_point')`})
}
