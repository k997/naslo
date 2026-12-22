package migrations

// v88:nas_meta 增库角色词(naslo-816pl,P4 纵深防御)。
//
// 缺陷:contentd 与 nas-manager 对各自库跑同一条完整迁移链,两库
// nas_meta 形状相同、无角色标记;configarchive 五道闸中身份闸只拒
// 孤儿(Manager 世界内容表全空 = 零孤儿全过)——一份内部自洽的
// Manager 库导出包导入 Core 会过全部闸,静默把内容世界替换成管理面
// 世界。
//
// 修复形状:
//   - 本迁移只加列(db_role,闭合词表 ”/core/manager),不猜库是谁的;
//   - 角色词由装配进程在开库时写入(sqlite.Config.Role → 迁移完成后
//     的 claim 步):旧库首次被带角色的本二进制打开时补写装配角色,
//     此后同一库被另一角色进程打开是 typed RECOVERY_REQUIRED 拒绝;
//   - 空串是「尚未被任何装配进程认领」的诚实前态(工具面/离线恢复
//     只读打开不改写它),不是第四个角色。
//
// 导出包 manifest 携带该词;configarchive 的闸比对包内自洽(快照
// nas_meta 与 manifest 相等)与消费进程角色匹配,两份世界不会互串。
const nasMetaDBRoleV88 = `ALTER TABLE nas_meta ADD COLUMN db_role TEXT NOT NULL DEFAULT ''
	CHECK (db_role IN ('','core','manager'))`

func init() {
	register(Migration{Version: 88, SQL: nasMetaDBRoleV88,
		VerifySQL: `SELECT EXISTS(SELECT 1 FROM pragma_table_info('nas_meta') WHERE name = 'db_role')`})
}
