package migrations

// v18:Files 回收站(naslo-d9x.6,architecture.md §6.3)。号段说明:v015
// (backup)/v016(sync)/v017(apps) 由并行流占用,本表取 v018。
//
// 两张表都是 Files 域自管的回收站台账(§9:每类任务的执行及证据留在自己
// 的领域;骨架纪律:单表、不建跨表外键):
//
// file_trash_items —— 回收站条目 + 写前 PREPARED intent(MF-009 裁决:
// rename 这个不可逆 namespace 效果之前先持久 intent;恢复沿 intent 双端
// 核对,而不是猜测。旧仓 ef49000:rename 后、账本提交前崩溃 = 对象在隔离
// 区但无任何记录,恢复/保留期/清空都看不见它):
//   - uid:条目身份(tr-);slot_name 由 uid 派生且 UNIQUE——一个独占 slot
//     目录对应一条 intent,UNIQUE 钉死"一个 slot 永不属于两条记录";
//   - folder_uid:SharedFolder 引用(不透明字符串,不建外键)。回收站按
//     SharedFolder 维度可选启用(§6.3),启用开关在 file_trash_policies;
//   - original_rel:view root 相对的原位置(恢复目的地 + 授权判定轴);
//   - slot_name/slot_ino:独占 slot 目录名与其 inode 锚(恢复时核对 slot
//     端的世界与 intent 记录的是同一个目录,目录被换掉即不可判);
//   - object_name:slot 内的确定对象名(固定 'entry',恢复按回执定位,
//     不重推布局);
//   - object_dev/ino/mtime_ns/size:源对象 inode 锚(dev+ino = 对象同一性,
//     mtime+size = 内容未变见证;同 FS rename 保 inode,slot 内对象 inode
//     == 钉扎 ino 即"移动已发生"的对象对应证据);
//   - deleted_at/retention_until:定宽 30 字符 jsonx UTC;到期只形成清理
//     候选(§6.3:到期形成清理候选,明确配置的清理规则或用户操作授权删除
//     范围)——永不自动删;
//   - state:六状态词汇(CHECK 钉死,与 Go 常量同一拼写):
//     PREPARED(写前 intent,未决)| ACTIVE(移动已证,可恢复条目)|
//     RETIRING(清空计划的逐条决定臂,ACTIVE→RETIRING 的 CAS 是与 restore
//     的串行点)| RESTORED(恢复完成,终态)| PURGED(清空完成,终态)|
//     ABANDONED(rename 返回错误——权威事实:什么都没动,终态);
//   - purge_uid:决定本条的清空 Operation id('' = 未被决定)。中断的清空
//     沿它续做:同 uid 的 RETIRING 行在下次执行继续,恢复(restore)拒绝
//     一切非 ACTIVE 状态,永远赢不了已决定条的竞态;
//   - error_code/error_reason:未决/拒绝判定记录(COMMIT_UNCERTAIN/
//     SOURCE_CHANGED/PERMISSION_DENIED 等),'' = 无;
//   - updated_at:定宽 jsonx UTC。
//
// file_trash_policies —— 按 SharedFolder 的启用开关(§6.3:回收站按
// Shared Folder 启用)。落在 Files 域自管表而非 sharing 的 folder 行:
// sharing 的 Folder 是薄模型(f7k.1 spec 明确不含选项列),启用是 Files
// 域自己的准入事实;folder_uid 作不透明引用,space_uid/anchor_rel 在启用
// 时记录归属参照。无策略行 = 未启用(fail-closed:删除不经回收站)。
//   - anchor_rel:启用时钉住的 folder 锚路径(view root 相对);回收站
//     准入只接受锚下路径,锚改变需重新启用。

const fileTrashV18 = `
CREATE TABLE file_trash_items (
	uid TEXT PRIMARY KEY,
	folder_uid TEXT NOT NULL CHECK (folder_uid <> ''),
	principal TEXT NOT NULL DEFAULT '',
	original_rel TEXT NOT NULL CHECK (original_rel <> ''),
	slot_name TEXT NOT NULL UNIQUE CHECK (slot_name <> ''),
	slot_ino INTEGER NOT NULL CHECK (slot_ino > 0),
	object_name TEXT NOT NULL CHECK (object_name <> ''),
	object_dev INTEGER NOT NULL DEFAULT 0,
	object_ino INTEGER NOT NULL CHECK (object_ino > 0),
	object_mtime_ns INTEGER NOT NULL DEFAULT 0,
	object_size INTEGER NOT NULL DEFAULT 0,
	deleted_at TEXT NOT NULL CHECK (length(deleted_at) = 30),
	retention_until TEXT NOT NULL CHECK (length(retention_until) = 30),
	state TEXT NOT NULL CHECK (state IN ('PREPARED','ACTIVE','RETIRING','RESTORED','PURGED','ABANDONED')),
	purge_uid TEXT NOT NULL DEFAULT '',
	error_code TEXT NOT NULL DEFAULT '',
	error_reason TEXT NOT NULL DEFAULT '',
	updated_at TEXT NOT NULL CHECK (length(updated_at) = 30)
);
CREATE INDEX idx_file_trash_items_state ON file_trash_items (state, retention_until);
CREATE INDEX idx_file_trash_items_path ON file_trash_items (folder_uid, original_rel, state);

CREATE TABLE file_trash_policies (
	folder_uid TEXT PRIMARY KEY,
	space_uid TEXT NOT NULL DEFAULT '',
	anchor_rel TEXT NOT NULL DEFAULT '',
	enabled INTEGER NOT NULL CHECK (enabled IN (0, 1)),
	updated_at TEXT NOT NULL CHECK (length(updated_at) = 30)
)`

func init() {
	register(Migration{Version: 18, SQL: fileTrashV18})
}
