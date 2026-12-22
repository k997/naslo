package storage

// folder_grants.go — 文件夹级逐主体授权覆盖与有效访问求值(naslo-0fohz;
// architecture.md §5.2/§6.1 文件夹覆盖裁决)。
//
// 语义来源(裁决,不发明):
//   - 覆盖(§5.2 文件夹裁决):folder_storage_grants 行逐主体覆盖空间
//     授权——主体在一个文件夹上有覆盖行时,该文件夹上它的有效访问就是行
//     的 access(覆盖优先于空间底座);没有覆盖行时回落空间级授权
//     (v049 EffectiveStorageRW 求值,含直接/组/父级继承,「空间级只有
//     完整 RW 一级」的既有裁决不动)。覆盖只作用于文件夹自身,不向兄弟
//     或子目录传播(行键是 folder UID,没有路径继承轴)。
//   - 词汇(§5.2 文件夹裁决):RW|RO 二值。DENY 不进本表——缺席即不可
//     访问(fail-closed),拒绝不需要第三值;DENY 词形在写入入口 typed
//     SCHEMA_INVALID 拒绝(v037 的三值词汇是已退役产品面的另一个事实)。
//   - 冲突消解(求值形状):一个主体可经多条主体串命中覆盖行(裸 UID +
//     所属组)。RW/RO 二值内的确定性单规则:RO 胜——写轴 fail-closed,
//     收窄组的意图不被另一组的放宽抵消;一条规则,不是 deny 算法
//     (§6.1「不使用统一 deny 算法改写所有协议语义」)。
//   - admin(§6.1):RoleAdmin 是全局权利,恒 RW,不落授权行、不被覆盖
//     行收窄;角色证据通道失效 fail-closed 上抛(evaluateStorageRW 的
//     admin 读模式逐字)。
//   - 主体词汇:与 v049 同一裁决——裸主体 UID(非 GROUP:USER/APP/
//     PROTOCOL)或 "group:<组UID>";写入校验复用 validateGrantSubject
//     (同包单点),求值复用 group_members 组展开(grantSubjectsTx)。
//   - 零缓存:每次求值逐请求读库(storage_grants 同款);角色证据通道
//     失效 fail-closed(纪律 5)。
//
// 形状(见 v083 头注):(folder_id, subject) 主键,重复设值是覆盖
// (upsert);不建跨表外键,folder 与主体的存在性在写入事务内只读 SQL
// 校验;folder 墓碑(status≠Active)上的行写入 typed DEPENDENCY_BLOCKED
// (共享域 UpdateFolder 对墓碑的同一裁决);墓碑落库的同一事务内共享域
// 清理本表该 folder 的行(DeleteFolder 接入,行随墓碑消亡——folder UID
// 从不复用,行不可能复活)。同事务审计 storage.folder.grant /
// storage.folder.revoke(audit_tx.go 的 appendSpaceAuditTx 缝;审计写
// 失败=授权行回滚)。

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// 文件夹覆盖词汇(folder_storage_grants.access,v083 frozen CHECK)。
// 二值,RW/RO;字面与 rights.AccessReadWrite/AccessReadOnly 对齐(消费
// 侧接线复验),本域不 import 他域(archtest 规则 (a))。
const (
	FolderAccessReadWrite = "RW"
	FolderAccessReadOnly  = "RO"
)

// folderActiveWord 是 shared_folders.status(v008)的在册字面。域间零
// import(archtest 规则 (a)),字面在本域以常量承载,钉测逐字对回
// sharing.FolderActive(漂移即红)。
const folderActiveWord = "Active"

// FolderGrantRow 是一条 folder_storage_grants 行:一个主体在一个 Shared
// Folder 上的 RW/RO 覆盖事实。
type FolderGrantRow struct {
	FolderUID string
	// Subject 是策略主体串:裸主体 UID,或 "group:<组UID>"。
	Subject   string
	Access    string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// validateFolderGrantAccess 校验覆盖词汇:RW|RO 二值;DENY 与其他词形
// typed SCHEMA_INVALID(DENY 不进本表——缺席即不可访问,fail-closed;
// 引入 DENY 需要逐协议 deny 算法,词汇裁决明确不做)。
func validateFolderGrantAccess(access string) error {
	switch access {
	case FolderAccessReadWrite, FolderAccessReadOnly:
		return nil
	case "DENY":
		return errs.E(errs.CodeSchemaInvalid,
			`folder grant access must be "RW" or "RO": DENY is not in the folder override vocabulary (absence already refuses access; a folder the subject holds no grant for is unreachable)`,
			"field", "access", "access", access)
	default:
		return errs.E(errs.CodeSchemaInvalid,
			`folder grant access must be "RW" or "RO"`, "field", "access", "access", access)
	}
}

// grantFolder 是覆盖求值与写入准入的 folder 存在性事实(shared_folders
// 行的裸列投影)。Status 是生命周期词(Active/Deleted);SpaceUID 是
// folder 所属空间的引用(空间底座回落的事实依据)。
type grantFolder struct {
	FolderUID string
	SpaceUID  string
	Status    string
}

// getGrantFolder 读 folder 行的存在性与生命周期状态。行不存在 typed
// NOT_FOUND;墓碑行照常读出(调用方按 status 裁决——写入拒,求值判
// 不可达)。
func getGrantFolder(ctx context.Context, q sqlite.Querier, folderUID string) (grantFolder, error) {
	row, err := opdb.New(sqlite.ReadOnly{Querier: q}).GetFolderStorageGrantFolder(ctx, folderUID)
	if errors.Is(err, sql.ErrNoRows) {
		return grantFolder{}, errs.E(errs.CodeNotFound, "shared folder not found", "folderUid", folderUID)
	}
	if err != nil {
		return grantFolder{}, fmt.Errorf("storage: load shared folder: %w", err)
	}
	return grantFolder{FolderUID: row.FolderUid, SpaceUID: row.SpaceUid, Status: row.Status}, nil
}

// SetFolderGrant 设(或覆盖)一条文件夹授权行:folder 必须存在(NOT_FOUND)
// 且在册(墓碑 typed DEPENDENCY_BLOCKED——墓碑冻结,覆盖行随墓碑清理,
// 给墓碑落行是无对象的死行);主体形状/存在性(validateGrantSubject)与
// 覆盖词汇(RW|RO 二值,DENY typed 拒绝)在同一事务内校验;同主体重复
// 设值是覆盖(upsert,updated_at 前进、created_at 保留)。写后在同一事务
// 读回实际行状态返回——upsert 两条路径的行形状以库内事实为准(写后必
// 观察)。actor 是发起编辑的会话主体:非空时行落库的同一事务内落一条
// storage.folder.grant 审计行(audit_tx.go;审计写失败=授权行回滚),
// 空 = 无主体不发射。
func SetFolderGrant(ctx context.Context, db ControlDB, folderUID, subject, access, actor string) (FolderGrantRow, error) {
	if err := validateFolderGrantAccess(access); err != nil {
		return FolderGrantRow{}, err
	}
	var row FolderGrantRow
	err := db.Mutate(ctx, func(tx *sql.Tx) error {
		folder, err := getGrantFolder(ctx, tx, folderUID)
		if err != nil {
			return err
		}
		if folder.Status != folderActiveWord {
			return errs.E(errs.CodeDependencyBlocked,
				fmt.Sprintf("shared folder %s is deleted (tombstone in place): folder grants attach to an active folder only", folderUID),
				"folderUid", folderUID)
		}
		if err := validateGrantSubject(ctx, tx, subject); err != nil {
			return err
		}
		now := time.Now()
		n, err := opdb.New(tx).UpsertFolderStorageGrant(ctx, opdb.UpsertFolderStorageGrantParams{
			FolderID: folderUID, Subject: subject, Access: access,
			CreatedAt: jsonx.FormatTime(now), UpdatedAt: jsonx.FormatTime(now),
		})
		if err != nil {
			return fmt.Errorf("storage: set folder grant: %w", err)
		}
		if n != 1 {
			return errsInternal(fmt.Sprintf("storage: set folder grant affected %d rows, want 1", n))
		}
		if actor != "" {
			if err := appendSpaceAuditTx(ctx, tx, SpaceAuditFact{
				Actor: actor,
				Details: map[string]string{
					"kind":    "folder_storage_grant",
					"subject": subject,
					"access":  access,
				},
			}, auditActionStorageFolderGrant, folderUID); err != nil {
				return err
			}
		}
		row, err = getFolderGrant(ctx, tx, folderUID, subject)
		if err == nil && (row.FolderUID != folderUID || row.Subject != subject || row.Access != access ||
			jsonx.FormatTime(row.UpdatedAt) != jsonx.FormatTime(now)) {
			return errsInternal(fmt.Sprintf("storage: folder grant %s/%s did not persist the accepted state", folderUID, subject))
		}
		return err
	})
	if err != nil {
		return FolderGrantRow{}, err
	}
	return row, nil
}

// DeleteFolderGrant 移除一条文件夹授权行(回到「无覆盖」:主体的该文件
// 夹有效访问回落空间授权,不再被覆盖行收窄或放宽)。folder 必须存在
// (NOT_FOUND);墓碑 typed DEPENDENCY_BLOCKED(墓碑落库事务已清理全部
// 覆盖行,残留行请求是视图过期,不是可重放的删除);行不存在是 typed
// NOT_FOUND。主体存在性不在此校验:主体可能已随身份域的删除路径消失,
// 残留行的清理必须仍可行。actor 是发起移除的会话主体:非空时行删除的
// 同一事务内落一条 storage.folder.revoke 审计行(审计写失败=删除回滚),
// 空 = 无主体不发射。
func DeleteFolderGrant(ctx context.Context, db ControlDB, folderUID, subject, actor string) error {
	return db.Mutate(ctx, func(tx *sql.Tx) error {
		folder, err := getGrantFolder(ctx, tx, folderUID)
		if err != nil {
			return err
		}
		if folder.Status != folderActiveWord {
			return errs.E(errs.CodeDependencyBlocked,
				fmt.Sprintf("shared folder %s is deleted (tombstone in place): its grant rows were cleared with the tombstone", folderUID),
				"folderUid", folderUID)
		}
		n, err := opdb.New(tx).DeleteFolderStorageGrant(ctx, opdb.DeleteFolderStorageGrantParams{
			FolderID: folderUID, Subject: subject,
		})
		if err != nil {
			return fmt.Errorf("storage: delete folder grant: %w", err)
		}
		if n != 1 {
			if n != 0 {
				return errsInternal(fmt.Sprintf("storage: delete folder grant affected %d rows, want 1", n))
			}
			return errs.E(errs.CodeNotFound, "folder grant row not found", "folderUid", folderUID, "subject", subject)
		}
		if actor != "" {
			if err := appendSpaceAuditTx(ctx, tx, SpaceAuditFact{
				Actor: actor,
				Details: map[string]string{
					"kind":    "folder_storage_grant",
					"subject": subject,
				},
			}, auditActionStorageFolderRevoke, folderUID); err != nil {
				return err
			}
		}
		if _, err := getFolderGrant(ctx, tx, folderUID, subject); err == nil {
			return errsInternal(fmt.Sprintf("storage: deleted folder grant %s/%s remains persisted", folderUID, subject))
		} else if !errs.Is(err, errs.CodeNotFound) {
			return fmt.Errorf("storage: verify deleted folder grant: %w", err)
		}
		return nil
	})
}

// ListFolderGrants 返回一个文件夹的全部覆盖行(主体字典序,确定性;SQL
// ORDER BY subject)。folder 不存在是 typed NOT_FOUND;读路径不设墓碑闸
// (墓碑行已随删除事务清理,清单如实为空——管理事实不因墓碑伪装缺席)。
func ListFolderGrants(ctx context.Context, db ControlDB, folderUID string) ([]FolderGrantRow, error) {
	var out []FolderGrantRow
	err := db.Read(ctx, func(q sqlite.Querier) error {
		if _, err := getGrantFolder(ctx, q, folderUID); err != nil {
			return err
		}
		rows, err := opdb.New(sqlite.ReadOnly{Querier: q}).ListFolderStorageGrants(ctx, folderUID)
		if err != nil {
			return fmt.Errorf("storage: list folder grants: %w", err)
		}
		for _, row := range rows {
			g, err := folderGrantFromValues(row.FolderUid, row.Subject, row.Access, row.CreatedAt, row.UpdatedAt)
			if err != nil {
				return err
			}
			out = append(out, g)
		}
		return nil
	})
	return out, err
}

// EffectiveFolderAccess 计算主体在一个文件夹上的有效访问(本票核心交付,
// 协议面派生单点消费):
//
//	admin(principal_roles.role='ADMIN')恒 RW(角色读取 fail-closed——
//	证据通道失效上抛,绝不以「非 admin」静默降级);
//	文件夹覆盖(直接或经组展开的主体串命中)有 → 行的 access(多条命中
//	RO 胜,见文件头冲突消解);
//	否则空间授权(EffectiveStorageRW 同一求值:直接 ∪ 组 ∪ 父级继承
//	覆盖本 folder 所属空间)→ RW;
//	否则不可访问(covered=false;缺席=不可访问,无 DENY)。
//
// folder 不存在 typed NOT_FOUND;墓碑 covered=false(导出对象已不存在,
// 判不可达是确定事实,不是证据失效)。求值零缓存,判定与存在性核对观察
// 同一读事务。
func EffectiveFolderAccess(ctx context.Context, db ControlDB, folderUID, principal string) (access string, covered bool, err error) {
	err = db.Read(ctx, func(q sqlite.Querier) error {
		folder, err := getGrantFolder(ctx, q, folderUID)
		if err != nil {
			return err
		}
		if folder.Status != folderActiveWord {
			return nil // 墓碑:确定不可达(fail-closed),非错误
		}
		access, covered, err = evaluateFolderAccess(ctx, q, folder, principal)
		return err
	})
	if err != nil {
		return "", false, err
	}
	return access, covered, nil
}

// evaluateFolderAccess 是求值核心,在调用方的读表面上执行
// (EffectiveFolderAccess 包一层 Read,判定与 folder 存在性核对观察同一
// 状态)。folder 是同一事务内读出的存在性事实(状态在册、空间引用随行)。
func evaluateFolderAccess(ctx context.Context, q sqlite.Querier, folder grantFolder, principal string) (string, bool, error) {
	// 角色证据通道(§6.1 admin 全局权利):读失败即 fail-closed 上抛,
	// 无行 = 未分配角色 = 普通主体路径(evaluateStorageRW 同款读模式)。
	role, err := opdb.New(sqlite.ReadOnly{Querier: q}).GetStorageGrantAdminRole(ctx, principal)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		role = ""
	case err != nil:
		return "", false, fmt.Errorf("storage: read principal role evidence for %s: %w", principal, err)
	}
	if role == roleAdminWord {
		return FolderAccessReadWrite, true, nil
	}

	// 文件夹覆盖:主体串集(裸 UID ∪ 所属组)命中本 folder 的覆盖行 →
	// 行的 access;多条命中 RO 胜(文件头冲突消解),单遍扫描确定。
	subjects, err := grantSubjectsTx(ctx, q, principal)
	if err != nil {
		return "", false, err
	}
	overrideRows, err := opdb.New(sqlite.ReadOnly{Querier: q}).ListAllFolderStorageGrants(ctx)
	if err != nil {
		return "", false, fmt.Errorf("storage: enumerate folder grants: %w", err)
	}
	ro, rw := false, false
	for _, row := range overrideRows {
		if row.FolderUid != folder.FolderUID || !subjects[row.Subject] {
			continue
		}
		switch row.Access {
		case FolderAccessReadOnly:
			ro = true
		case FolderAccessReadWrite:
			rw = true
		default:
			// v083 CHECK 之外的字面是库内不变量破坏,不是数据事实。
			return "", false, errsInternal(fmt.Sprintf("storage: folder grant %s/%s carries access %q outside the RW/RO vocabulary", row.FolderUid, row.Subject, row.Access))
		}
	}
	switch {
	case ro:
		return FolderAccessReadOnly, true, nil
	case rw:
		return FolderAccessReadWrite, true, nil
	}

	// 空间底座:v049 求值(直接 ∪ 组 ∪ 父级继承)覆盖本 folder 所属空间
	// → RW。求值单点是 evaluateStorageRW,零第二套空间语义。
	spaceCovered, err := evaluateStorageRW(ctx, q, principal)
	if err != nil {
		return "", false, err
	}
	if _, ok := spaceCovered[folder.SpaceUID]; ok {
		return FolderAccessReadWrite, true, nil
	}
	return "", false, nil
}

// getFolderGrant reads one grant row inside the caller's query surface; a
// missing row is typed NOT_FOUND.
func getFolderGrant(ctx context.Context, q sqlite.Querier, folderUID, subject string) (FolderGrantRow, error) {
	row, err := opdb.New(sqlite.ReadOnly{Querier: q}).GetFolderStorageGrant(ctx, opdb.GetFolderStorageGrantParams{
		FolderID: folderUID, Subject: subject,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return FolderGrantRow{}, errs.E(errs.CodeNotFound, "folder grant row not found", "folderUid", folderUID, "subject", subject)
	}
	if err != nil {
		return FolderGrantRow{}, fmt.Errorf("storage: load folder grant: %w", err)
	}
	return folderGrantFromValues(row.FolderUid, row.Subject, row.Access, row.CreatedAt, row.UpdatedAt)
}

// folderGrantFromValues maps a generated folder_storage_grants row and rejects
// corrupt timestamps or an out-of-vocabulary access word (the CHECK is the
// only writer's gate; a corrupt row is an internal fault, not data).
func folderGrantFromValues(folderUID, subject, access, created, updated string) (FolderGrantRow, error) {
	g := FolderGrantRow{FolderUID: folderUID, Subject: subject, Access: access}
	if access != FolderAccessReadWrite && access != FolderAccessReadOnly {
		return FolderGrantRow{}, errsInternal(fmt.Sprintf("storage: folder grant %s/%s carries access %q outside the RW/RO vocabulary", folderUID, subject, access))
	}
	var err error
	if g.CreatedAt, err = jsonx.ParseTime(created); err != nil {
		return FolderGrantRow{}, errsInternal(fmt.Sprintf("storage: folder grant %s/%s has corrupt created_at %q", g.FolderUID, g.Subject, created))
	}
	if g.UpdatedAt, err = jsonx.ParseTime(updated); err != nil {
		return FolderGrantRow{}, errsInternal(fmt.Sprintf("storage: folder grant %s/%s has corrupt updated_at %q", g.FolderUID, g.Subject, updated))
	}
	return g, nil
}
