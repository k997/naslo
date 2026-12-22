package migrations

// v64:operations 行落提交主体(naslo-gzhd)。v004 落表时行无归属列,
// 读面/取消面对任意有效会话全开(2026-10-18 全仓审查证实的 P1 缺陷:
// 普通用户可列举/读取全系统操作——Target/ErrorMessage 携他人文件路径,
// 并可取消他人或 Admin 的 DANGEROUS 操作)。
//
// 列语义:subject = 提交该操作的主体 UID(usr-* 等带类型前缀的稳定
// 产品身份);系统提交(schedule/boot/域内自驱路径)记 SYSTEM 字面。
// 主体 UID 由 ids.NewUID 按类型前缀铸造,永不等于 SYSTEM,词表无歧义。
//
// 存量行回填 SYSTEM:归属事实不可追溯,按诚实降级处理——不虚构归属,
// 不把无法证明的主体可见性放给任何普通用户(fail-closed);Admin 全量
// 可见语义下存量行仍可读。DEFAULT 'SYSTEM' 兼做列级缺省,CHECK 拒绝
// 空串(新写入全部经 operation.PrepareNew 的非空校验,此处是 DDL 兜底)。
//
// 索引:属主腿列表查询是 subject = ? ORDER BY created_at DESC, id DESC
// (kind/state 是收窄过滤),(subject, created_at, id) 与既有
// operations_state_created 同形互补——Admin 全量腿继续走旧索引。
const operationsSubjectV64 = `
ALTER TABLE operations ADD COLUMN subject TEXT NOT NULL DEFAULT 'SYSTEM' CHECK (subject <> '');
CREATE INDEX operations_subject_created ON operations (subject, created_at, id)`

func init() {
	register(Migration{Version: 64, SQL: operationsSubjectV64,
		VerifySQL: `SELECT EXISTS(SELECT 1 FROM pragma_table_info('operations') WHERE name = 'subject')
AND EXISTS(SELECT 1 FROM sqlite_master WHERE type = 'index' AND name = 'operations_subject_created')`})
}
