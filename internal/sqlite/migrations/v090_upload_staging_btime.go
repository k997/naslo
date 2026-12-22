package migrations

// v090_upload_staging_btime.go — upload_sessions 增 staging_btime 列
// (naslo-6tbiy):staging 回执的 dev+ino 在 ext4 快速 inode 复用下会把
// 同名换入对象误认回执对象(GitHub runner 实证:删除已确认对象后立即
// 同名新建,新对象常领到同一 inode 号),补 statx 诞生时间做复用感知
// 判定——两侧都有 btime 时必须相等,0 = 文件系统不报(tmpfs 等,本就
// 不复用 inode 号)或 legacy 行,按既有 dev+ino 落回。btime 不随
// chmod/utimes 变,合法续传不误伤。号段:本步开工前重查链尾为 v089,
// 取 v090。
const uploadStagingBtimeV90 = `ALTER TABLE upload_sessions ADD COLUMN staging_btime INTEGER NOT NULL DEFAULT 0`

func init() {
	register(Migration{Version: 90, SQL: uploadStagingBtimeV90,
		VerifySQL: `SELECT EXISTS(SELECT 1 FROM pragma_table_info('upload_sessions') WHERE name = 'staging_btime')`})
}
