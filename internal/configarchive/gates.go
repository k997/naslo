package configarchive

// gates.go — 快照状态闸(原 protection.validateDBState 与 recovery.
// validateDBState 的逐字合并;差异只有 typed 码与消息前缀,经
// Namespace 注入)。顺序固定:schema 闸 → manifest 与快照自身 nas_meta
// 相等(窗完整性)→ integrity_check → foreign_key_check → 身份连续性。
// 同一把尺子量导入前的包与恢复后的活库(protection 导入面与 recovery
// 替库面共用,域侧钉测钉住各自的码)。

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"naslo/internal/sqlite"
	"naslo/internal/sqlite/migrations"
	"naslo/internal/sqlite/opdb"
)

// ValidateSnapshotDB 对解密出的快照文件做四道闸(独立只读打开)。
func ValidateSnapshotDB(ctx context.Context, snapshotPath string, manifest Manifest, ns Namespace) error {
	q, err := sqlite.OpenReadOnlyFile(snapshotPath)
	if err != nil {
		// 快照坏到驱动拒绝打开(如页损伤的 SQLITE_CORRUPT)正是不可
		// 恢复归档的定义:检出形态不得改变拒绝语义,integrity_check
		// 同一裁决(naslo-avp:v034 起库页布局变化后腐蚀夹具命中该
		// 路径)——open 口与 query 口同落 typed invalid。
		return ns.invalid("snapshot database cannot be opened", "cause", err.Error())
	}
	defer func() { _ = q.Close() }()
	return ValidateDBState(ctx, q, manifest, ns)
}

// ValidateDBState 是快照文件与替库后活库共用的状态闸(替库前后同一
// 把尺子)。
func ValidateDBState(ctx context.Context, q sqlite.Querier, manifest Manifest, ns Namespace) error {
	// 闸 1:schema 版本必须与本二进制完全一致。更新(降级不支持)与
	// 更旧(用匹配版本的二进制恢复)都是 typed 拒绝。
	meta, err := opdb.New(sqlite.ReadOnly{Querier: q}).GetNasMetaFacts(ctx)
	if err != nil {
		return ns.invalid("snapshot carries no readable nas_meta", "cause", err.Error())
	}
	version, incarnation := meta.SchemaVersion, meta.DbIncarnation
	current := migrations.CurrentVersion()
	switch {
	case version > current:
		return ns.invalid(
			fmt.Sprintf("snapshot schema version %d is newer than this binary's version %d; downgrade unsupported", version, current),
			"snapshotVersion", fmt.Sprint(version), "binaryVersion", fmt.Sprint(current))
	case version < current:
		return ns.invalid(
			fmt.Sprintf("snapshot schema version %d is older than this binary's version %d; restore it with the matching binary version", version, current),
			"snapshotVersion", fmt.Sprint(version), "binaryVersion", fmt.Sprint(current))
	}
	// 闸 2:manifest 的事实必须与快照自身 nas_meta 相等——撕裂或伪造
	// 的清单过不了这道窗完整性闸。
	if version != manifest.SchemaVersion || incarnation != manifest.DBIncarnation {
		return ns.invalid("manifest facts disagree with the snapshot's own nas_meta (torn or forged manifest)",
			"manifestVersion", fmt.Sprint(manifest.SchemaVersion), "snapshotVersion", fmt.Sprint(version))
	}
	// 闸 2b:库角色词(naslo-816pl,P4 纵深防御)。两段独立裁决:
	//   - 包内自洽:manifest 与快照自身 nas_meta 的角色词必须相等(撕裂
	//     或伪造的清单在这里现形);
	//   - 消费进程匹配:快照库的角色词必须等于消费面声明的角色。空串是
	//     「未被装配进程认领」的诚实前态:旧包(角色词落地前导出)与
	//     空角色消费面(工具/测试)按整串相等判定——roleful 消费面拿到
	//     角色词为空的旧包会 typed 拒绝,因为无法证明那份世界是谁的
	//     (fail-closed:不猜内容形状)。
	role, err := opdb.New(sqlite.ReadOnly{Querier: q}).GetNasMetaRole(ctx)
	if err != nil {
		return ns.invalid("snapshot carries no readable nas_meta role", "cause", err.Error())
	}
	if role != manifest.DBRole {
		return ns.invalid("manifest role disagrees with the snapshot's own nas_meta (torn or forged manifest)",
			"manifestRole", manifest.DBRole, "snapshotRole", role)
	}
	if ns.Role != "" && role != ns.Role {
		return ns.invalid(
			"snapshot database role does not match the consuming process role; refusing to import another world's database",
			"snapshotRole", role, "processRole", ns.Role)
	}
	// 闸 3/4:完整性与外键。
	if err := integrityCheck(ctx, q, ns); err != nil {
		return err
	}
	if err := foreignKeyCheck(ctx, q, ns); err != nil {
		return err
	}
	// 闸 5:身份连续性(留存账号↔身份记录的核对半边;§6.1)。
	return identityContinuityCheck(ctx, q, ns)
}

// integrityCheck 收敛 PRAGMA integrity_check:多于一行的回答即失败,
// 违规消息有界列出(≤10 行)。查询/扫描/迭代自身的错误与「违规行」
// 同落 typed invalid——快照坏到 integrity_check 自身报错(如 SQLITE_
// CORRUPT)正是不可恢复归档的定义,检出形态不得改变拒绝语义
// (naslo-avp 集成:v034 改变库页布局后,腐蚀夹具命中该路径暴露)。
func integrityCheck(ctx context.Context, q sqlite.Querier, ns Namespace) error {
	rows, err := q.QueryContext(ctx, "PRAGMA integrity_check")
	if err != nil {
		return ns.invalid("snapshot database fails integrity_check", "cause", err.Error())
	}
	defer func() { _ = rows.Close() }()
	var violations []string
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			return ns.invalid("snapshot database fails integrity_check", "cause", err.Error())
		}
		if line == "ok" {
			continue
		}
		violations = append(violations, line)
	}
	if err := rows.Err(); err != nil {
		return ns.invalid("snapshot database fails integrity_check", "cause", err.Error())
	}
	if len(violations) == 0 {
		return nil
	}
	return ns.invalid("snapshot database fails integrity_check",
		"violations", BoundedLines(violations))
}

// foreignKeyCheck 收敛 PRAGMA foreign_key_check:任何一行都是 typed
// 拒绝(table,rowid,parent,fkid 四元组,≤10 行)。
func foreignKeyCheck(ctx context.Context, q sqlite.Querier, ns Namespace) error {
	rows, err := q.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		return ns.invalid("snapshot database fails foreign_key_check", "cause", err.Error())
	}
	defer func() { _ = rows.Close() }()
	var violations []string
	for rows.Next() {
		var table, parent string
		var rowid, fkid int64
		if err := rows.Scan(&table, &rowid, &parent, &fkid); err != nil {
			return ns.invalid("snapshot database fails foreign_key_check", "cause", err.Error())
		}
		violations = append(violations, fmt.Sprintf("%s row %d references missing %s (fk %d)", table, rowid, parent, fkid))
	}
	if err := rows.Err(); err != nil {
		return ns.invalid("snapshot database fails foreign_key_check", "cause", err.Error())
	}
	if len(violations) == 0 {
		return nil
	}
	return ns.invalid("snapshot database carries orphan foreign-key rows",
		"violations", BoundedLines(violations))
}

// BoundedLines 把违规行有界列出(≤10 行):四道闸 details 的形状,
// recovery 盘点/回滚的写后必观察面同用同一把尺子。
func BoundedLines(lines []string) string {
	const budget = 10
	if len(lines) > budget {
		return fmt.Sprintf("%s …(+%d more)", strings.Join(lines[:budget], "; "), len(lines)-budget)
	}
	return strings.Join(lines, "; ")
}

// ---- 闸 5:身份连续性(naslo-b429,architecture.md §6.1)--------------------
//
// 「NAS 分配的数字身份不能因数据库恢复而转授给新用户,恢复后需核对留存
// 账号及文件身份记录。」本闸是这条要求的核对半边之一,分两臂:
//
//   - 留存账号(硬闸,identityContinuityCheck):密封账号半边
//     (identity_credentials 本地口令 / identity_passkeys 通行密钥 /
//     identity_webauthn_ceremonies 在途注册仪式)必须逐行配得上一枚
//     principals 行。这对配对没有任何健康路径能拆散——身份域的全部删除
//     决议(§C13 TRANSFER/RETAIN/CONFIRM 与 DeletePrincipal)都在删除主
//     体行的同一事务里销毁这三类行,写入面有 requireUsablePrincipal 的
//     存在性门;拆散=撕裂恢复或异源世界,typed 拒绝。组员/产品角色行的
//     主体对应由既有外键承担(闸 4 已核),本闸不重复。
//   - 文件身份记录(报告面,CountRetiredIdentityRecords):授权/上传/
//     配额/设备/回收站/操作行/应用映射是刻意的无外键逻辑引用——RETAIN
//     语义下旧 uid 行指向永不再上身的死者身份(uid 铸造纪律:随机铸造、
//     从不复用,不转授由铸造侧结构性保证)。因此这一臂不拒绝:恢复后把
//     「钉在退休身份名下的记录数」如实报给调用方(显式报告),不静默假定。
//
// 两臂都只依赖 principals 表与本域自管表的既有列(schema 闸已钉版本相
// 等,列必在场),不 import 任何域。

// identityContinuityCheck 是闸 5 的硬臂:逐表核对密封账号行的主体配对,
// 孤儿行有界列出。仪式表单独处理:principal_uid 可空(断言仪式不携带
// 主体),空值不进闸、非空值照核。
func identityContinuityCheck(ctx context.Context, q sqlite.Querier, ns Namespace) error {
	queries := opdb.New(sqlite.ReadOnly{Querier: q})
	var violations []string
	credentials, err := queries.ListOrphanIdentityCredentialPrincipalUIDs(ctx)
	if err != nil {
		return ns.invalid("identity continuity check cannot read identity_credentials", "cause", err.Error())
	}
	violations = append(violations, orphanViolations("identity_credentials", credentials)...)
	passkeys, err := queries.ListOrphanIdentityPasskeyPrincipalUIDs(ctx)
	if err != nil {
		return ns.invalid("identity continuity check cannot read identity_passkeys", "cause", err.Error())
	}
	violations = append(violations, orphanViolations("identity_passkeys", passkeys)...)
	ceremonies, err := queries.ListOrphanWebAuthnCeremonyPrincipalUIDs(ctx)
	if err != nil {
		return ns.invalid("identity continuity check cannot read identity_webauthn_ceremonies", "cause", err.Error())
	}
	violations = append(violations, nullableOrphanViolations("identity_webauthn_ceremonies", ceremonies)...)
	if len(violations) == 0 {
		return nil
	}
	return ns.invalid("world breaks account identity continuity: sealed account records reference missing principals (torn or foreign world)",
		"violations", BoundedLines(violations))
}

// orphanViolations 收拢生成查询读出的孤儿 UID(「表: uid」形状,有界由
// BoundedLines 统一裁)。sqlc 负责传播扫描与迭代错误,调用方将其作为
// typed 拒绝处理,绝不折成「无孤儿」。
func orphanViolations(table string, uids []string) []string {
	var out []string
	for _, uid := range uids {
		out = append(out, table+": "+uid)
	}
	return out
}

func nullableOrphanViolations(table string, uids []sql.NullString) []string {
	var out []string
	for _, uid := range uids {
		if uid.Valid {
			out = append(out, table+": "+uid.String)
		}
	}
	return out
}

// 「文件身份记录」报告臂查询各自固定族清单:
// 每族一条「本族引用列 → principals.id」的计数子查询。授权行的 subject
// 是裸主体 UID 或 "group:<组UID>"(v037),group: 前缀剥离后同规核对;
// 回收站与批量操作行允许 ”(无归属形状,DEFAULT ”),” 不计入。行序
// 即族序,同一状态永远同一计数。
// CountRetiredIdentityRecords 数「文件身份记录」里钉在退休身份(已删主
// 体,uid 永不复用)名下的行数——§6.1 核对的报告半边。RETAIN 语义下这是
// 健康形状(旧 uid 行指向不复用的死者身份,不转授),所以计数绝不作为拒
// 绝依据;调用方把它如实报进恢复回执(显式报告),让「恢复后的留存账号
// 与文件身份记录的对应状态」成为可陈述的事实而不是静默假定。查询是常量,
// 不拼接任何输入。
func CountRetiredIdentityRecords(ctx context.Context, q sqlite.Querier) (int64, error) {
	n, err := opdb.New(sqlite.ReadOnly{Querier: q}).CountRetiredIdentityRecords(ctx)
	if err != nil {
		return 0, fmt.Errorf("configarchive: count retired identity records: %w", err)
	}
	return n, nil
}
