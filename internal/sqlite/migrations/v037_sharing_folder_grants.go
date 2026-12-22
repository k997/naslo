package migrations

// v37:Shared Folder 逐主体产品授权行(naslo-o8h;53j.4 M6 范围「权限编辑
// rw/ro/deny+高级视图」;qna 02 A4/C8/C9/C10;architecture.md §6.1)。一个
// Shared Folder 上「主体 → 产品访问级」的显式授权事实:
//
//   - folder_id:所属 Shared Folder 的裸列引用(v008 shared_folders.id,
//     无跨表外键——v008 骨架纪律:单表、生命周期由领域自管;folder 与
//     主体(principals.id)的存在性都在领域写入事务内以只读 SQL 校验
//     (validateSpaceRefTx 同款「存在性事实」形状;rights/policy.go 准入
//     裁决:主体存在性检查属存储层任务,在它的事务内做));
//   - subject:策略主体串——裸主体 UID(usr-/app- 前缀,User/App
//     Identity)或 "group:<组UID>"(组按稳定 UID 寻址,改名不改授权、
//     同名重建不继承,§6.1;主体词形为稳定组 UID)。
//     Everyone/Authenticated/Guest 未建模为主体行,本表不发明其语义;
//   - access:产品三值 RW|RO|DENY,与 identity/rights 的 ProductAccess
//     词汇逐字对齐(frozen CHECK;本域不 import 他域——archtest 规则
//     (a)——字面在消费侧接线时以 rights.ValidateProductAccess 复验);
//   - created_at/updated_at:定宽 30 字符 jsonx UTC(全库规范形态)。
//
// 主键 (folder_id, subject):一个 folder 一个主体至多一行——重复授权是
// 覆盖(upsert,授权编辑是显式覆盖动作;行值只有一个三值词,latest write
// wins 即产品语义)。无 entity_version:纯事实行,v036 撤销行同款形状
// (撤销/授权编辑可重放覆盖,不需要 CAS);行的时间戳由领域维护。
//
// 墓碑 folder 上的授权行:保留不删(审计;folder UID 从不复用,行不可
// 能复活到新 folder),域对墓碑的一切行写入 typed DEPENDENCY_BLOCKED,
// 读路径照常(与 GetFolder 的墓碑可读同款)。
//
// 号段:接续 v036 头注的撞号实况——本步开工前重查链尾为 v036,取 v037。
const sharingFolderGrantsV37 = `
CREATE TABLE share_folder_grants (
	folder_id  TEXT NOT NULL,
	subject    TEXT NOT NULL CHECK (subject <> ''),
	access     TEXT NOT NULL CHECK (access IN ('RW','RO','DENY')),
	created_at TEXT NOT NULL CHECK (length(created_at) = 30),
	updated_at TEXT NOT NULL CHECK (length(updated_at) = 30),
	PRIMARY KEY (folder_id, subject)
)`

func init() {
	register(Migration{Version: 37, SQL: sharingFolderGrantsV37})
}
