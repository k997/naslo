package migrations

// v49:Storage Space 逐主体授权行(naslo-oivm.1;architecture.md §5.1
// 「NAS Admin 授予某 Storage 后,主体获得该 Storage 的完整读写权。父级
// Storage 授权向所有后代 Storage 继承」、§6.1「Storage 权限界面显示主体
// 对各 Storage 的完整 RW 或未授权状态,并展示父级继承来源」)。一个
// Storage Space 上「主体 → 完整 RW 授权」的显式授权事实:
//
//   - space_id:所属 Storage Space 的裸列引用(v005 storage_spaces.id,
//     无跨表外键——v005 骨架纪律:单表、生命周期由领域自管;空间与主体
//     (principals.id)的存在性都在领域写入事务内以只读 SQL 校验,
//     share_grants(v037)同款「存在性事实」形状);
//   - subject:策略主体串——裸主体 UID(USER/APP,principals 现状)或
//     "group:<组UID>"(组按稳定 UID 寻址,改名不改授权、同名重建不继承,
//     §6.1;主体词形为稳定组 UID)。协议专用账户
//     类型 identity 尚无,主体校验不扩(票面裁决,留待后续票);
//   - created_at/updated_at:定宽 30 字符 jsonx UTC(全库规范形态)。
//
// 词汇裁决:无 access 列——Storage 授权只有完整 RW 一级(§5.1「模型不
// 提供……Storage 只读授权」,share_folder_grants 的 RW/RO/DENY 三值词
// 整体不进本表,票面「RO/DENY 词汇整体不进本表」)。
//
// 主键 (space_id, subject):一个空间一个主体至多一行——重复授权是覆盖
// (upsert,latest write wins;行值只有"授权"一个事实,updated_at 前进、
// created_at 保留)。无 entity_version:纯事实行,v037 同款形状;行的
// 时间戳由领域维护。
//
// 墓碑形状的差异:Storage Space 没有共享目录那种墓碑态——空间删除是
// 硬删,且引用守卫(SpaceDeletionBlockers)把在册授权行列为阻塞项
// (「先处理引用再删除」),所以本表不会出现指向已删空间的孤儿行;
// 写入侧的对应闸是「无绑定空间 DEPENDENCY_BLOCKED」(授权求值只认绑定
// 行真实挂载路径,给不可寻址的空间落授权是无对象的死行)。
//
// 号段:接续链尾 v048,取 v049。
const storageGrantsV49 = `
CREATE TABLE storage_grants (
	space_id   TEXT NOT NULL,
	subject    TEXT NOT NULL CHECK (subject <> ''),
	created_at TEXT NOT NULL CHECK (length(created_at) = 30),
	updated_at TEXT NOT NULL CHECK (length(updated_at) = 30),
	PRIMARY KEY (space_id, subject)
)`

func init() {
	register(Migration{Version: 49, SQL: storageGrantsV49})
}
