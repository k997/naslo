package identity

// 用户删除与外部身份失效的产品面(naslo-zgx.1;qna/02 §C13/§C14、
// integrated-apps/README.md §4.3、architecture.md §6.1)。hm4.6 的
// users.go 是登记/角色/状态面;本包补上 §6.1 点名的最后一支:「删除用户
// 先处理文件 ownership 和权限/任务引用」。
//
// 「拥有」的产品形态盘点(本票设计的事实基础,不臆造):
//
//   - Shared Folder 没有属主列(薄模型,f7k.1);主体与共享的交点是
//     share_folder_grants 的逐主体授权行(v037)。
//   - POSIX inode 属主(磁盘 uid/gid)控制库不可枚举:NAS-managed 用户
//     在 M1 没有 OS 身份映射(无 principal→uid 表、无供给路径),导入的
//     LINUX_LOCAL 身份按名字锚定宿主账户(external.go)。守卫如实声明
//     只对控制库可枚举的面负责(delete_guard.go 边界声明),绝不假装
//     扫描过文件系统。
//   - 控制库可枚举的数据归属面:share_folder_grants.subject(权限)、
//     upload_sessions.principal(在途上传,staging 按属主隔离)、
//     upload_quota_accounts.principal(§5.2 User 层用量归因锚)、
//     file_trash_items.principal(回收站留存文件的动作出处)、
//     file_op_items.principal(在途批量任务)、push_devices.principal
//     (设备所有权,notify 域)、应用身份联动(v025/v031)。
//   - 自身属性(随主体存亡,不进清单):角色(CASCADE)、凭据/passkey/
//     在途仪式(deletePrincipalTx 显式销毁)、audit_events.actor(历史,
//     永不阻塞永不清除)。
//
// §C13 采纳 B:删除仍拥有文件的用户必须明确转移 ownership、保留或确认。
// 三条路径(delete_guard.go face 标签 × 决议的处置矩阵,逐面语义):
//
//	                   TRANSFER(target)   RETAIN      CONFIRM
//	 storage_grant     改 subject=target  保留原行    删行
//	 upload(活态)      改 principal=target 保留原行    删行*
//	 quota             移户(见下)         保留原行    删行
//	 device            改 principal=target 保留原行    删行
//	 trash(活态)       保留(出处不改写)   保留        保留
//	 app_link          typed 拒绝†        保留原行    删行
//	 session/membership/op_item:非协商面,任何决议都不代偿——先用各自
//	 的动词了结(撤会话/移出组/等任务跑完),否则整支删除 typed 阻塞。
//
//	 * CONFIRM 删的是控制行;staging 物理字节归 files 域的清理面,本面
//	   从不声称字节已消失。「删除资源 ≠ 删除数据」在 CONFIRM 里同样成立:
//	   回收站条目与其物理留存文件在任何路径下都保留。
//	   † 转移不重挂应用身份:把应用内账号重挂到另一个 NAS 主体是 §4.3
//	   的应用面决策,不是身份删除流程的副产物——typed 拒绝并点名该面。
//
// quota 移户的冲突语义:目标已有配额账户 = 两本台账合并,而「合并计数
// 器」是没有任何问答锚点的语义——typed 拒绝(先调整目标账户或换路径),
// 绝不静默合并。storage_grant 移户同理:目标在同一 space 已有授权行时,
// 「两行合并成什么」没有语义——typed 拒绝,不 upsert 不覆盖。
//
// 授权面的落点(naslo-kfpw):§6.1 的权限归属面是 Storage 授权行
// (storage_grants,v049);share_folder_grants 行模型已随 naslo-oivm.4
// 整体退役(不再写、不再参与求值),删除守卫与处置腿随之从该空表重指
// storage_grants。
//
// §C14 对齐(hm4.4 衔接):LINUX_LOCAL 主体的删除恒 typed 拒绝——身份的
// 真相源是宿主账户,naslo 不删除它,只能标失效(InvalidateExternalUser,
// 写前重观察:宿主账户仍在场=拒绝,不在场=置 TOMBSTONED)。失效不清除
// 任何引用、不重建账号;修复提示随拒绝文案携带。uid 从不复用(ids 铸造
// 纪律),RETAIN 留下的旧 uid 行指向的是永不再上身的死者身份,不会转授。
//
// 事务纪律:守卫与全部处置腿、行删除同处一个写事务(检查与删除观察同一
// 状态);处置腿执行后重跑守卫复核(写后必观察——决议未结算的面让整支
// 删除 typed 阻塞,不留半处置状态)。

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// §C13 删除决议词汇(UserDeleteResolution.Mode)。
const (
	// UserDeleteTransfer 把可转移的归属面移户给指定用户。
	UserDeleteTransfer = "TRANSFER"
	// UserDeleteRetain 显式保留全部归属面原行(旧 uid 行指向不复用的
	// 死者身份,语义如实呈现,不静默改属主)。
	UserDeleteRetain = "RETAIN"
	// UserDeleteConfirm 显式确认删除:授权/动作状态行随主体清除,回收站
	// 留存文件保留(物理数据不随控制行消失)。
	UserDeleteConfirm = "CONFIRM"
)

// UserDeleteResolution is the §C13 explicit choice accompanying a user
// deletion. 零值(空 Mode)= 不带决议的裸删除:有任何归属面即 typed 阻塞
// 并列出全部归属(§C13 门:缺省拒,确认门不缺省放行)。
type UserDeleteResolution struct {
	Mode      string
	TargetUID string // 仅 TRANSFER;其他模式携带非空值是 SCHEMA_INVALID
}

// UserDeletionHoldings is the pre-check answer for one user: the full
// 「表.列: 证据」阻塞清单与是否需要 §C13 决议(数据归属面在场)。
type UserDeletionHoldings struct {
	UID                string
	Blockers           []string
	RequiresResolution bool
}

// ProtocolDeletionPreflight separates active Naslo sessions, which the
// protocol disable coordinator revokes, from references that require their
// own explicit action before deletion. Data holdings remain visible and may
// require a TRANSFER/RETAIN/CONFIRM resolution.
type ProtocolDeletionPreflight struct {
	Holdings       UserDeletionHoldings
	ActiveSessions int
}

// GetUserDeletionHoldings reads the current deletion blocker list for one user
// without attempting anything (the delete dialog's data-holdings view).
// NOT_FOUND 透传;非 USER 型主体是 UNSUPPORTED(用户面)。LINUX_LOCAL 行
// 照常清点(清单是事实);它的删除会在删除动词处被 §C14 拒绝。
func GetUserDeletionHoldings(ctx context.Context, db ControlDB, uid string) (UserDeletionHoldings, error) {
	p, err := GetPrincipal(ctx, db, uid)
	if err != nil {
		return UserDeletionHoldings{}, err
	}
	if p.Type != TypeUser {
		return UserDeletionHoldings{}, errs.E(errs.CodeUnsupported,
			fmt.Sprintf("principal %s is a %s, not a %s: the deletion face holds users only", uid, p.Type, TypeUser),
			"uid", uid)
	}
	return GetIdentityAccountDeletionHoldings(ctx, db, uid)
}

// GetIdentityAccountDeletionHoldings enumerates reference faces shared by
// USER and PROTOCOL account deletion preflight. Type-specific lifecycle gates
// remain with the account coordinator.
func GetIdentityAccountDeletionHoldings(ctx context.Context, db ControlDB, uid string) (UserDeletionHoldings, error) {
	p, err := GetPrincipal(ctx, db, uid)
	if err != nil {
		return UserDeletionHoldings{}, err
	}
	if p.Type != TypeUser && p.Type != TypeProtocol {
		return UserDeletionHoldings{}, errs.E(errs.CodeUnsupported,
			fmt.Sprintf("principal %s is a %s: account deletion preflight supports USER and PROTOCOL accounts only", uid, p.Type),
			"uid", uid)
	}
	var out UserDeletionHoldings
	out.UID = uid
	err = db.Read(ctx, func(q sqlite.Querier) error {
		faces, err := principalDeletionFaces(ctx, q, uid)
		if err != nil {
			return err
		}
		for _, f := range faces {
			out.Blockers = append(out.Blockers, f.blockers...)
			switch f.tag {
			case faceStorageGrant, faceUpload, faceQuota, faceTrash, faceDevice, faceAppLink:
				if len(f.blockers) > 0 {
					out.RequiresResolution = true
				}
			}
		}
		return nil
	})
	if err != nil {
		return UserDeletionHoldings{}, err
	}
	return out, nil
}

// GetProtocolAccountDeletionPreflight reads the current blockers and counts
// active Naslo sessions that the protocol disable lifecycle will revoke. It
// does not mutate the account or settle any reference.
func GetProtocolAccountDeletionPreflight(ctx context.Context, db ControlDB, uid string) (ProtocolDeletionPreflight, error) {
	p, err := GetPrincipal(ctx, db, uid)
	if err != nil {
		return ProtocolDeletionPreflight{}, err
	}
	if p.Type != TypeProtocol {
		return ProtocolDeletionPreflight{}, errs.E(errs.CodeUnsupported,
			fmt.Sprintf("principal %s is a %s, not a %s: protocol deletion preflight applies to PROTOCOL accounts only", uid, p.Type, TypeProtocol),
			"uid", uid)
	}
	var out ProtocolDeletionPreflight
	out.Holdings.UID = uid
	err = db.Read(ctx, func(q sqlite.Querier) error {
		faces, err := principalDeletionFaces(ctx, q, uid)
		if err != nil {
			return err
		}
		for _, face := range faces {
			if face.tag == faceSession {
				out.ActiveSessions += len(face.blockers)
				continue
			}
			out.Holdings.Blockers = append(out.Holdings.Blockers, face.blockers...)
			switch face.tag {
			case faceStorageGrant, faceUpload, faceQuota, faceTrash, faceDevice, faceAppLink:
				if len(face.blockers) > 0 {
					out.Holdings.RequiresResolution = true
				}
			}
		}
		return nil
	})
	if err != nil {
		return ProtocolDeletionPreflight{}, err
	}
	return out, nil
}

// ValidateProtocolAccountDeleteReadiness refuses known deletion blockers
// before the caller performs external lifecycle effects. Active Naslo
// sessions are excluded because SetProtocolAccountState(DISABLED) revokes
// them; the final delete transaction still checks that revocation completed.
// The delete transaction repeats every check to close races after preflight.
func ValidateProtocolAccountDeleteReadiness(ctx context.Context, db ControlDB, uid string, resolution UserDeleteResolution) error {
	return db.Read(ctx, func(q sqlite.Querier) error {
		p, err := getPrincipal(ctx, q, uid)
		if err != nil {
			return err
		}
		if p.Type != TypeProtocol {
			return errs.E(errs.CodeUnsupported, "identity: protocol deletion applies to PROTOCOL accounts only", "uid", uid)
		}
		if err := validateDeleteResolution(ctx, q, resolution, uid); err != nil {
			return err
		}
		faces, err := principalDeletionFaces(ctx, q, uid)
		if err != nil {
			return err
		}
		var lifecycleBlockers, dataBlockers []string
		for _, face := range faces {
			switch face.tag {
			case faceSession:
				// RevokePrincipalSessions is part of protocol disable.
			case faceMembership, faceGroupHolder, faceOpItem:
				lifecycleBlockers = append(lifecycleBlockers, face.blockers...)
			case faceStorageGrant, faceUpload, faceQuota, faceTrash, faceDevice, faceAppLink:
				dataBlockers = append(dataBlockers, face.blockers...)
			}
		}
		if len(lifecycleBlockers) > 0 {
			return errs.E(errs.CodeDependencyBlocked,
				fmt.Sprintf("protocol principal %s has %d reference(s) that must be resolved through their own actions before lifecycle changes", uid, len(lifecycleBlockers)),
				"uid", uid, "blockers", strings.Join(lifecycleBlockers, "; "))
		}
		if resolution.Mode == "" && len(dataBlockers) > 0 {
			return errs.E(errs.CodeDependencyBlocked,
				fmt.Sprintf("protocol principal %s still owns %d data holding(s); an explicit disposition is required before lifecycle changes", uid, len(dataBlockers)),
				"uid", uid, "blockers", strings.Join(dataBlockers, "; "))
		}
		if resolution.Mode == UserDeleteTransfer {
			return validateTransferDeleteResolution(ctx, q, uid, strings.TrimSpace(resolution.TargetUID))
		}
		return nil
	})
}

// DeleteUser removes one USER principal under an explicit §C13 resolution.
// 返回值语义与 DeletePrincipal 一致:typed 阻塞时携带逐字阻塞清单
// (供调用方呈现),成功时为 nil。全部检查、处置腿与行删除同处一个写
// 事务;处置后重跑守卫,任何未结算面让整支删除 typed 阻塞(零半处置)。
func DeleteUser(ctx context.Context, db ControlDB, uid string, resolution UserDeleteResolution) ([]string, error) {
	var blockers []string
	err := db.Mutate(ctx, func(tx *sql.Tx) error {
		var err error
		blockers, err = deleteUserTx(ctx, tx, uid, resolution)
		return err
	})
	if err != nil {
		return blockers, err
	}
	return nil, nil
}

// deleteUserTx is the in-transaction half of DeleteUser, shared with the
// audited variant (audit_tx.go,naslo-x1ir):类型门、§C14 门、最后一个
// ACTIVE ADMIN 守卫(naslo-rlt1)、全部检查/处置腿/行删除与写后守卫复核
// 同事务。typed 阻塞时携带逐字阻塞清单。
func deleteUserTx(ctx context.Context, tx *sql.Tx, uid string, resolution UserDeleteResolution) ([]string, error) {
	var blockers []string
	p, err := getPrincipal(ctx, tx, uid)
	if err != nil {
		return nil, err
	}
	if p.Type != TypeUser {
		return nil, errs.E(errs.CodeUnsupported,
			fmt.Sprintf("principal %s is a %s, not a %s: the deletion face holds users only", uid, p.Type, TypeUser),
			"uid", uid)
	}
	// §C14:外部身份的真相源是宿主账户,naslo 删除它是越权——恒
	// typed 拒绝,修复路径(标失效)随文案点名,引用绝不清除。
	if p.Source == SourceLinuxLocal {
		return nil, errs.E(errs.CodeUnsupported,
			fmt.Sprintf("principal %s is an imported external identity (LINUX_LOCAL): naslo never deletes it — mark it invalid instead (the invalidation verb) and repair the references; nothing is cleared silently", uid),
			"uid", uid)
	}
	// 最后一个 ACTIVE ADMIN 守卫(naslo-rlt1):唯一 ACTIVE ADMIN 的
	// 删除在同一写事务内 typed 拒绝;非 ACTIVE 主体(已停用等)不损失
	// ACTIVE ADMIN,守卫不触发。
	if p.State == StateActive {
		if err := refuseLastAdminRemoval(ctx, tx, uid, "delete"); err != nil {
			return nil, err
		}
	}
	if err := validateDeleteResolution(ctx, tx, resolution, uid); err != nil {
		return blockers, err
	}

	refused, err := refuseNonNegotiableFaces(ctx, tx, uid)
	if err != nil {
		return nil, err
	}
	if len(refused) > 0 {
		blockers = refused
		return blockers, errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("principal %s has %d reference(s) no deletion resolution settles (active sessions, group memberships and in-flight task batches settle through their own verbs first)", uid, len(refused)),
			"uid", uid, "blockers", strings.Join(refused, "; "))
	}

	if resolution.Mode == "" {
		// §C13 门:裸删除遇任何归属面即拒,列出全部归属,缺省不放行。
		holdings, err := dataFaceBlockers(ctx, tx, uid)
		if err != nil {
			return nil, err
		}
		if len(holdings) > 0 {
			blockers = holdings
			return blockers, errs.E(errs.CodeDependencyBlocked,
				fmt.Sprintf("principal %s still owns %d data holding(s); a deletion resolution (TRANSFER to a named user, RETAIN, or CONFIRM) is required before the delete — silent deletion is refused", uid, len(holdings)),
				"uid", uid, "blockers", strings.Join(holdings, "; "))
		}
		return nil, deletePrincipalTx(ctx, tx, uid)
	}

	if err := applyDeleteResolution(ctx, tx, uid, resolution); err != nil {
		return nil, err
	}
	// 写后必观察:处置腿之后重跑守卫——决议未结算的面(TRANSFER 遇
	// app_link、处置冲突外的残余等)让整支删除 typed 阻塞。
	remaining, err := unsettledDataFaces(ctx, tx, uid, resolution.Mode)
	if err != nil {
		return nil, err
	}
	if len(remaining) > 0 {
		blockers = remaining
		return blockers, errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("principal %s has %d data holding(s) the %s resolution does not settle; resolve them first", uid, len(remaining), resolution.Mode),
			"uid", uid, "blockers", strings.Join(remaining, "; "))
	}
	return nil, deletePrincipalTx(ctx, tx, uid)
}

// DeleteProtocolAccount removes the Naslo principal only after the caller has
// completed protocol revocation. Its Unix binding row is deliberately kept
// as the numeric identity tombstone; this verb never deletes a host account
// or any file data.
func DeleteProtocolAccount(ctx context.Context, db ControlDB, uid string, resolution UserDeleteResolution) ([]string, error) {
	var blockers []string
	err := db.Mutate(ctx, func(tx *sql.Tx) error {
		p, err := getPrincipal(ctx, tx, uid)
		if err != nil {
			return err
		}
		if p.Type != TypeProtocol {
			return errs.E(errs.CodeUnsupported,
				fmt.Sprintf("principal %s is a %s, not a %s: protocol account deletion applies to PROTOCOL accounts only", uid, p.Type, TypeProtocol),
				"uid", uid)
		}
		if p.State != StateDisabled {
			return errs.E(errs.CodePreconditionRequired, "identity: protocol account must be disabled before deletion", "uid", uid)
		}
		if err := validateDeleteResolution(ctx, tx, resolution, uid); err != nil {
			return err
		}
		refused, err := refuseNonNegotiableFaces(ctx, tx, uid)
		if err != nil {
			return err
		}
		if len(refused) > 0 {
			blockers = refused
			return errs.E(errs.CodeDependencyBlocked,
				fmt.Sprintf("protocol principal %s has %d reference(s) that must be resolved through their own actions first", uid, len(refused)),
				"uid", uid, "blockers", strings.Join(refused, "; "))
		}
		if resolution.Mode == "" {
			holdings, err := dataFaceBlockers(ctx, tx, uid)
			if err != nil {
				return err
			}
			if len(holdings) > 0 {
				blockers = holdings
				return errs.E(errs.CodeDependencyBlocked,
					fmt.Sprintf("protocol principal %s still owns %d data holding(s); an explicit disposition is required before deletion", uid, len(holdings)),
					"uid", uid, "blockers", strings.Join(holdings, "; "))
			}
			return deletePrincipalTx(ctx, tx, uid)
		}
		if err := applyDeleteResolution(ctx, tx, uid, resolution); err != nil {
			return err
		}
		remaining, err := unsettledDataFaces(ctx, tx, uid, resolution.Mode)
		if err != nil {
			return err
		}
		if len(remaining) > 0 {
			blockers = remaining
			return errs.E(errs.CodeDependencyBlocked,
				fmt.Sprintf("protocol principal %s still has %d data holding(s) not settled by %s", uid, len(remaining), resolution.Mode),
				"uid", uid, "blockers", strings.Join(remaining, "; "))
		}
		return deletePrincipalTx(ctx, tx, uid)
	})
	if err != nil {
		return blockers, err
	}
	return nil, nil
}

// ValidateProtocolDeleteResolution validates the account type and resolution
// shape before a coordinator begins any external revocation work. The delete
// transaction repeats these checks to close the later write race.
func ValidateProtocolDeleteResolution(ctx context.Context, db ControlDB, uid string, resolution UserDeleteResolution) error {
	return db.Read(ctx, func(q sqlite.Querier) error {
		p, err := getPrincipal(ctx, q, uid)
		if err != nil {
			return err
		}
		if p.Type != TypeProtocol {
			return errs.E(errs.CodeUnsupported, "identity: protocol deletion applies to PROTOCOL accounts only", "uid", uid)
		}
		return validateDeleteResolution(ctx, q, resolution, uid)
	})
}

// validateDeleteResolution checks the resolution's shape and target inside
// the transaction: mode vocabulary; TRANSFER needs an existing USER target
// other than the subject; RETAIN/CONFIRM carry no target。
func validateDeleteResolution(ctx context.Context, q sqlite.Querier, resolution UserDeleteResolution, uid string) error {
	switch resolution.Mode {
	case "":
		return nil
	case UserDeleteTransfer:
	case UserDeleteRetain, UserDeleteConfirm:
		if resolution.TargetUID != "" {
			return errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("the %s resolution carries no transfer target", resolution.Mode),
				"field", "targetUid")
		}
		return nil
	default:
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("deletion mode %q is not in the vocabulary (TRANSFER/RETAIN/CONFIRM)", resolution.Mode),
			"field", "mode")
	}
	target := strings.TrimSpace(resolution.TargetUID)
	if target == "" {
		return errs.E(errs.CodeSchemaInvalid,
			"the TRANSFER resolution requires the target user's uid", "field", "targetUid")
	}
	if target == uid {
		return errs.E(errs.CodeSchemaInvalid,
			"the TRANSFER target must be another user", "field", "targetUid")
	}
	tp, err := getPrincipal(ctx, q, target)
	if err != nil {
		if errs.Is(err, errs.CodeNotFound) {
			return errs.E(errs.CodeNotFound,
				fmt.Sprintf("transfer target %s does not exist", target), "field", "targetUid")
		}
		return err
	}
	if tp.Type != TypeUser {
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("transfer target %s is a %s, not a %s", target, tp.Type, TypeUser),
			"field", "targetUid")
	}
	return nil
}

// refuseNonNegotiableFaces blocks on the faces no resolution settles
// (active sessions, group memberships in either direction, in-flight task
// batches) — they settle through their own verbs, never through a delete
// resolution.
func refuseNonNegotiableFaces(ctx context.Context, tx sqlite.Querier, uid string) ([]string, error) {
	faces, err := principalDeletionFaces(ctx, tx, uid)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, f := range faces {
		switch f.tag {
		case faceSession, faceMembership, faceGroupHolder, faceOpItem:
			out = append(out, f.blockers...)
		}
	}
	return out, nil
}

// dataFaceBlockers renders the §C13-governed faces' current evidence.
func dataFaceBlockers(ctx context.Context, tx sqlite.Querier, uid string) ([]string, error) {
	faces, err := principalDeletionFaces(ctx, tx, uid)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, f := range faces {
		switch f.tag {
		case faceStorageGrant, faceUpload, faceQuota, faceTrash, faceDevice, faceAppLink:
			out = append(out, f.blockers...)
		}
	}
	return out, nil
}

// applyDeleteResolution executes the chosen §C13 legs inside the caller's
// transaction (the disposition matrix is documented in the file header).
func applyDeleteResolution(ctx context.Context, tx *sql.Tx, uid string, resolution UserDeleteResolution) error {
	switch resolution.Mode {
	case UserDeleteRetain:
		return nil // 显式保留:零写入
	case UserDeleteConfirm:
		return applyConfirmLegs(ctx, tx, uid)
	case UserDeleteTransfer:
		return applyTransferLegs(ctx, tx, uid, strings.TrimSpace(resolution.TargetUID))
	}
	return errs.E(errs.CodeSchemaInvalid,
		fmt.Sprintf("deletion mode %q is not in the vocabulary (TRANSFER/RETAIN/CONFIRM)", resolution.Mode),
		"field", "mode")
}

// applyTransferLegs moves the transferable holdings to the target. 合并
// 冲突先检后写(冲突拒绝发生在任何写入之前):quota 账户与同 folder
// 授权行的合并语义不存在,typed 拒绝不替操作员发明。
func applyTransferLegs(ctx context.Context, tx *sql.Tx, uid, target string) error {
	queries := opdb.New(tx)
	if err := validateTransferDeleteResolution(ctx, tx, uid, target); err != nil {
		return err
	}

	// Snapshot transferable rows before any write. Each :execrows result must
	// match this observed count; zero is valid only when the face was empty.
	sourceQuota, quotaErr := queries.GetPrincipalQuotaAccount(ctx, uid)
	hasQuota := quotaErr == nil
	if quotaErr != nil && !errors.Is(quotaErr, sql.ErrNoRows) {
		return fmt.Errorf("identity: read source quota account: %w", quotaErr)
	}
	sourceUploads, err := queries.ListPrincipalActiveUploads(ctx, uid)
	if err != nil {
		return fmt.Errorf("identity: snapshot source uploads: %w", err)
	}
	sourceDevices, err := queries.ListPrincipalPushDevices(ctx, uid)
	if err != nil {
		return fmt.Errorf("identity: snapshot source devices: %w", err)
	}
	sourceGrants, err := queries.ListPrincipalStorageGrants(ctx, uid)
	if err != nil {
		return fmt.Errorf("identity: snapshot source storage grants: %w", err)
	}

	now := jsonx.FormatTime(time.Now())
	affected, err := queries.TransferPrincipalQuotaAccount(ctx, opdb.TransferPrincipalQuotaAccountParams{TargetUid: target, UpdatedAt: now, SourceUid: uid})
	if err != nil {
		return fmt.Errorf("identity: transfer quota account: %w", err)
	}
	if err := requireAffectedRows("transfer quota account", affected, boolCount(hasQuota)); err != nil {
		return err
	}
	if err := verifyTransferredQuota(ctx, queries, uid, target, sourceQuota, hasQuota, now); err != nil {
		return err
	}

	affected, err = queries.TransferPrincipalActiveUploads(ctx, opdb.TransferPrincipalActiveUploadsParams{TargetUid: target, SourceUid: uid})
	if err != nil {
		return fmt.Errorf("identity: transfer upload sessions: %w", err)
	}
	if err := requireAffectedRows("transfer upload sessions", affected, len(sourceUploads)); err != nil {
		return err
	}
	if err := verifyTransferredUploads(ctx, queries, target, sourceUploads); err != nil {
		return err
	}

	affected, err = queries.TransferPrincipalPushDevices(ctx, opdb.TransferPrincipalPushDevicesParams{TargetUid: target, UpdatedAt: now, SourceUid: uid})
	if err != nil {
		return fmt.Errorf("identity: transfer push devices: %w", err)
	}
	if err := requireAffectedRows("transfer push devices", affected, len(sourceDevices)); err != nil {
		return err
	}
	if err := verifyTransferredDevices(ctx, queries, target, sourceDevices, now); err != nil {
		return err
	}

	affected, err = queries.TransferPrincipalStorageGrants(ctx, opdb.TransferPrincipalStorageGrantsParams{TargetUid: target, UpdatedAt: now, SourceUid: uid})
	if err != nil {
		return fmt.Errorf("identity: transfer storage grants: %w", err)
	}
	if err := requireAffectedRows("transfer storage grants", affected, len(sourceGrants)); err != nil {
		return err
	}
	if err := verifyTransferredStorageGrants(ctx, queries, target, sourceGrants, now); err != nil {
		return err
	}
	return nil
}

// validateTransferDeleteResolution contains the read-only constraints for a
// TRANSFER disposition. It is called both by preflight before external effects
// and again in the write transaction before moving any rows.
func validateTransferDeleteResolution(ctx context.Context, q sqlite.Querier, uid, target string) error {
	queries := opdb.New(sqlite.ReadOnly{Querier: q})
	faces, err := principalDeletionFaces(ctx, q, uid)
	if err != nil {
		return err
	}
	for _, face := range faces {
		if face.tag == faceAppLink && len(face.blockers) > 0 {
			return errs.E(errs.CodeDependencyBlocked,
				fmt.Sprintf("the TRANSFER resolution does not re-link application identities (%d app linkage row(s) remain): resolve them on the app integration face or choose RETAIN/CONFIRM", len(face.blockers)),
				"uid", uid, "blockers", strings.Join(face.blockers, "; "))
		}
	}
	if _, err := queries.GetPrincipalQuotaAccount(ctx, target); err == nil {
		return errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("transfer target %s already carries a quota ledger account; moving the source account would merge usage counters — no such semantics exists, adjust the target account or choose another path", target),
			"targetUid", target)
	} else if !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("identity: check transfer target quota account: %w", err)
	}
	conflictRows, err := queries.ListPrincipalStorageGrantTransferConflicts(ctx, opdb.ListPrincipalStorageGrantTransferConflictsParams{SourceUid: uid, TargetUid: target})
	if err != nil {
		return fmt.Errorf("identity: check transfer target storage grant conflicts: %w", err)
	}
	var conflicts []string
	for _, spaceID := range conflictRows {
		conflicts = append(conflicts, spaceID)
	}
	if len(conflicts) > 0 {
		return errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("transfer target %s already carries storage grants on space(s) %s; merging grant rows is not a defined semantic — adjust the grants on the storage face or choose another path", target, strings.Join(conflicts, ", ")),
			"targetUid", target)
	}
	return nil
}

// applyConfirmLegs clears the authorization/action rows that are meaningless
// without the principal. 回收站条目与其物理留存文件保留(文件不随控制行
// 消失);staging 物理字节归 files 域清理面,本面不声称字节已消失。
func applyConfirmLegs(ctx context.Context, tx *sql.Tx, uid string) error {
	queries := opdb.New(tx)
	// Snapshot every optional authorization face first. An empty face is an
	// expected zero-row delete; a nonempty face must be fully removed.
	uploads, err := queries.ListPrincipalActiveUploads(ctx, uid)
	if err != nil {
		return fmt.Errorf("identity: snapshot uploads before confirm-clear: %w", err)
	}
	_, quotaErr := queries.GetPrincipalQuotaAccount(ctx, uid)
	hasQuota := quotaErr == nil
	if quotaErr != nil && !errors.Is(quotaErr, sql.ErrNoRows) {
		return fmt.Errorf("identity: snapshot quota before confirm-clear: %w", quotaErr)
	}
	devices, err := queries.ListPrincipalPushDevices(ctx, uid)
	if err != nil {
		return fmt.Errorf("identity: snapshot devices before confirm-clear: %w", err)
	}
	grants, err := queries.ListPrincipalStorageGrants(ctx, uid)
	if err != nil {
		return fmt.Errorf("identity: snapshot storage grants before confirm-clear: %w", err)
	}
	immichSessions, err := queries.ListImmichSessionBindingsForPrincipal(ctx, uid)
	if err != nil {
		return fmt.Errorf("identity: snapshot immich sessions before confirm-clear: %w", err)
	}
	immichMappings, err := queries.ListImmichUserMappingsForPrincipal(ctx, uid)
	if err != nil {
		return fmt.Errorf("identity: snapshot immich mappings before confirm-clear: %w", err)
	}
	jellyfinSessions, err := queries.ListJellyfinSessionBindingsForPrincipal(ctx, uid)
	if err != nil {
		return fmt.Errorf("identity: snapshot jellyfin sessions before confirm-clear: %w", err)
	}
	jellyfinMappings, err := queries.ListJellyfinUserMappingsForPrincipal(ctx, uid)
	if err != nil {
		return fmt.Errorf("identity: snapshot jellyfin mappings before confirm-clear: %w", err)
	}

	affected, err := queries.DeletePrincipalActiveUploads(ctx, uid)
	if err != nil {
		return fmt.Errorf("identity: confirm-clear upload sessions: %w", err)
	}
	if err := requireAffectedRows("confirm-clear upload sessions", affected, len(uploads)); err != nil {
		return err
	}
	if err := requireEmptyUploads(ctx, queries, uid); err != nil {
		return err
	}
	affected, err = queries.DeletePrincipalQuotaAccount(ctx, uid)
	if err != nil {
		return fmt.Errorf("identity: confirm-clear quota account: %w", err)
	}
	if err := requireAffectedRows("confirm-clear quota account", affected, boolCount(hasQuota)); err != nil {
		return err
	}
	if err := requireAbsentQuota(ctx, queries, uid, "confirm-clear quota account"); err != nil {
		return err
	}
	affected, err = queries.DeletePrincipalPushDevices(ctx, uid)
	if err != nil {
		return fmt.Errorf("identity: confirm-clear push devices: %w", err)
	}
	if err := requireAffectedRows("confirm-clear push devices", affected, len(devices)); err != nil {
		return err
	}
	if err := requireEmptyDevices(ctx, queries, uid); err != nil {
		return err
	}
	affected, err = queries.DeletePrincipalStorageGrants(ctx, uid)
	if err != nil {
		return fmt.Errorf("identity: confirm-clear storage grants: %w", err)
	}
	if err := requireAffectedRows("confirm-clear storage grants", affected, len(grants)); err != nil {
		return err
	}
	if err := requireEmptyStorageGrants(ctx, queries, uid); err != nil {
		return err
	}
	affected, err = queries.DeleteImmichSessionBindingsForPrincipal(ctx, uid)
	if err != nil {
		return fmt.Errorf("identity: confirm-clear immich session bindings: %w", err)
	}
	if err := requireAffectedRows("confirm-clear immich session bindings", affected, len(immichSessions)); err != nil {
		return err
	}
	if err := requireEmptyImmichSessions(ctx, queries, uid); err != nil {
		return err
	}
	affected, err = queries.DeleteImmichUserMappingsForPrincipal(ctx, uid)
	if err != nil {
		return fmt.Errorf("identity: confirm-clear immich user mappings: %w", err)
	}
	if err := requireAffectedRows("confirm-clear immich user mappings", affected, len(immichMappings)); err != nil {
		return err
	}
	if err := requireEmptyImmichMappings(ctx, queries, uid); err != nil {
		return err
	}
	affected, err = queries.DeleteJellyfinSessionBindingsForPrincipal(ctx, uid)
	if err != nil {
		return fmt.Errorf("identity: confirm-clear jellyfin session bindings: %w", err)
	}
	if err := requireAffectedRows("confirm-clear jellyfin session bindings", affected, len(jellyfinSessions)); err != nil {
		return err
	}
	if err := requireEmptyJellyfinSessions(ctx, queries, uid); err != nil {
		return err
	}
	affected, err = queries.DeleteJellyfinUserMappingsForPrincipal(ctx, uid)
	if err != nil {
		return fmt.Errorf("identity: confirm-clear jellyfin user mappings: %w", err)
	}
	if err := requireAffectedRows("confirm-clear jellyfin user mappings", affected, len(jellyfinMappings)); err != nil {
		return err
	}
	if err := requireEmptyJellyfinMappings(ctx, queries, uid); err != nil {
		return err
	}
	return nil
}

func boolCount(value bool) int {
	if value {
		return 1
	}
	return 0
}

func requireAffectedRows(operation string, affected int64, expected int) error {
	if affected != int64(expected) {
		return errs.E(errs.CodeVersionConflict,
			fmt.Sprintf("identity: %s affected %d row(s), but the transaction observed %d", operation, affected, expected),
			"operation", operation, "expected", fmt.Sprint(expected), "affected", fmt.Sprint(affected))
	}
	return nil
}

func requireEmptyRows(operation string, count int) error {
	if count != 0 {
		return errs.E(errs.CodeVersionConflict,
			fmt.Sprintf("identity: %s readback found %d row(s) after the write", operation, count),
			"operation", operation, "remaining", fmt.Sprint(count))
	}
	return nil
}

func requireAbsentQuota(ctx context.Context, queries *opdb.Queries, principalUID, operation string) error {
	_, err := queries.GetPrincipalQuotaAccount(ctx, principalUID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("identity: %s readback: %w", operation, err)
	}
	return errs.E(errs.CodeVersionConflict,
		fmt.Sprintf("identity: %s readback still found a quota account", operation),
		"operation", operation, "principalUid", principalUID)
}

func verifyTransferredQuota(ctx context.Context, queries *opdb.Queries, sourceUID, targetUID string, source opdb.GetPrincipalQuotaAccountRow, hasSource bool, updatedAt string) error {
	if !hasSource {
		return requireAbsentQuota(ctx, queries, targetUID, "transfer quota account target")
	}
	target, err := queries.GetPrincipalQuotaAccount(ctx, targetUID)
	if err != nil {
		return fmt.Errorf("identity: read transferred quota account: %w", err)
	}
	if target.CapacityBytes != source.CapacityBytes || target.UsedBytes != source.UsedBytes ||
		target.ReservedBytes != source.ReservedBytes || target.UpdatedAt != updatedAt {
		return errs.E(errs.CodeVersionConflict,
			"identity: transferred quota account does not match the observed source counters and write timestamp",
			"sourceUid", sourceUID, "targetUid", targetUID)
	}
	return requireAbsentQuota(ctx, queries, sourceUID, "transfer quota account source")
}

func verifyTransferredUploads(ctx context.Context, queries *opdb.Queries, targetUID string, expected []opdb.ListPrincipalActiveUploadsRow) error {
	actual, err := queries.ListPrincipalActiveUploads(ctx, targetUID)
	if err != nil {
		return fmt.Errorf("identity: read transferred uploads: %w", err)
	}
	for _, want := range expected {
		found := false
		for _, got := range actual {
			if got.UploadKey == want.UploadKey && got.Status == want.Status {
				found = true
				break
			}
		}
		if !found {
			return errs.E(errs.CodeVersionConflict,
				fmt.Sprintf("identity: transferred upload %s was not observed at the target with state %s", want.UploadKey, want.Status),
				"targetUid", targetUID, "uploadUid", want.UploadKey)
		}
	}
	return nil
}

func verifyTransferredDevices(ctx context.Context, queries *opdb.Queries, targetUID string, expected []opdb.ListPrincipalPushDevicesRow, updatedAt string) error {
	actual, err := queries.ListPrincipalPushDevices(ctx, targetUID)
	if err != nil {
		return fmt.Errorf("identity: read transferred push devices: %w", err)
	}
	for _, want := range expected {
		found := false
		for _, got := range actual {
			if got.DeviceKey == want.DeviceKey && got.Label == want.Label && got.UpdatedAt == updatedAt {
				found = true
				break
			}
		}
		if !found {
			return errs.E(errs.CodeVersionConflict,
				fmt.Sprintf("identity: transferred push device %s was not observed at the target with its label and write timestamp", want.DeviceKey),
				"targetUid", targetUID, "deviceId", want.DeviceKey)
		}
	}
	return nil
}

func verifyTransferredStorageGrants(ctx context.Context, queries *opdb.Queries, targetUID string, expected []opdb.ListPrincipalStorageGrantsRow, updatedAt string) error {
	actual, err := queries.ListPrincipalStorageGrants(ctx, targetUID)
	if err != nil {
		return fmt.Errorf("identity: read transferred storage grants: %w", err)
	}
	for _, want := range expected {
		found := false
		for _, got := range actual {
			if got.SpaceKey == want.SpaceKey && got.UpdatedAt == updatedAt {
				found = true
				break
			}
		}
		if !found {
			return errs.E(errs.CodeVersionConflict,
				fmt.Sprintf("identity: transferred storage grant for space %s was not observed at the target with the write timestamp", want.SpaceKey),
				"targetUid", targetUID, "spaceId", want.SpaceKey)
		}
	}
	return nil
}

func requireEmptyUploads(ctx context.Context, queries *opdb.Queries, uid string) error {
	rows, err := queries.ListPrincipalActiveUploads(ctx, uid)
	if err != nil {
		return fmt.Errorf("identity: read back active uploads after confirm-clear: %w", err)
	}
	return requireEmptyRows("confirm-clear active uploads", len(rows))
}

func requireEmptyDevices(ctx context.Context, queries *opdb.Queries, uid string) error {
	rows, err := queries.ListPrincipalPushDevices(ctx, uid)
	if err != nil {
		return fmt.Errorf("identity: read back push devices after confirm-clear: %w", err)
	}
	return requireEmptyRows("confirm-clear push devices", len(rows))
}

func requireEmptyStorageGrants(ctx context.Context, queries *opdb.Queries, uid string) error {
	rows, err := queries.ListPrincipalStorageGrants(ctx, uid)
	if err != nil {
		return fmt.Errorf("identity: read back storage grants after confirm-clear: %w", err)
	}
	return requireEmptyRows("confirm-clear storage grants", len(rows))
}

func requireEmptyImmichSessions(ctx context.Context, queries *opdb.Queries, uid string) error {
	rows, err := queries.ListImmichSessionBindingsForPrincipal(ctx, uid)
	if err != nil {
		return fmt.Errorf("identity: read back immich session bindings after confirm-clear: %w", err)
	}
	return requireEmptyRows("confirm-clear immich session bindings", len(rows))
}

func requireEmptyImmichMappings(ctx context.Context, queries *opdb.Queries, uid string) error {
	rows, err := queries.ListImmichUserMappingsForPrincipal(ctx, uid)
	if err != nil {
		return fmt.Errorf("identity: read back immich user mappings after confirm-clear: %w", err)
	}
	return requireEmptyRows("confirm-clear immich user mappings", len(rows))
}

func requireEmptyJellyfinSessions(ctx context.Context, queries *opdb.Queries, uid string) error {
	rows, err := queries.ListJellyfinSessionBindingsForPrincipal(ctx, uid)
	if err != nil {
		return fmt.Errorf("identity: read back jellyfin session bindings after confirm-clear: %w", err)
	}
	return requireEmptyRows("confirm-clear jellyfin session bindings", len(rows))
}

func requireEmptyJellyfinMappings(ctx context.Context, queries *opdb.Queries, uid string) error {
	rows, err := queries.ListJellyfinUserMappingsForPrincipal(ctx, uid)
	if err != nil {
		return fmt.Errorf("identity: read back jellyfin user mappings after confirm-clear: %w", err)
	}
	return requireEmptyRows("confirm-clear jellyfin user mappings", len(rows))
}

// unsettledDataFaces re-runs the guard after the resolution legs and renders
// every face the mode does not settle. Each mode's documented dispositions:
// trash is retained under EVERY mode (explicit, never silent); RETAIN keeps
// every data face as-is; TRANSFER/CONFIRM legs must have cleared their faces
// — leftovers after the legs are unsettled and block the delete (写后必观察).
func unsettledDataFaces(ctx context.Context, tx *sql.Tx, uid, mode string) ([]string, error) {
	faces, err := principalDeletionFaces(ctx, tx, uid)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, f := range faces {
		switch f.tag {
		case faceTrash:
			// 回收站在三条路径下都是显式保留——决议已覆盖。
		case faceStorageGrant, faceUpload, faceQuota, faceDevice:
			if mode == UserDeleteRetain {
				continue // 显式保留:行留在旧 uid 名下就是本模式的结算
			}
			out = append(out, f.blockers...) // 腿应已清/移;残留 = 未结算
		case faceAppLink:
			if mode == UserDeleteRetain {
				continue // RETAIN 显式保留
			}
			out = append(out, f.blockers...) // TRANSFER 不重挂;CONFIRM 必须已清
		}
	}
	return out, nil
}

// InvalidateExternalUser marks an imported external identity (LINUX_LOCAL)
// invalid — §C14「标记失效,提示修复引用,不自动重建/删除权限」。写前重
// 观察(ImportExternalUser 同款锚定):宿主账户仍在场 = 身份并未被外部
// 删除,typed 拒绝(停用走 state 动词);观察缺席 = 置 TOMBSTONED。引用
// 一行不清除:授权行/联动行/会话照旧,修复由操作员按提示处理。观察源缺
// 席是装配破坏(锚定观察是本动词的语义本体),typed INTERNAL 拒绝。
func InvalidateExternalUser(ctx context.Context, db ControlDB, src HostUserSource, uid string) (Principal, error) {
	if src == nil {
		return Principal{}, errsInternal("identity: invalidation anchors on fresh host observation; no observation source is wired")
	}
	p, err := GetPrincipal(ctx, db, uid)
	if err != nil {
		return Principal{}, err
	}
	if p.Type != TypeUser {
		return Principal{}, errs.E(errs.CodeUnsupported,
			fmt.Sprintf("principal %s is a %s, not a %s: the invalidation face holds users only", uid, p.Type, TypeUser),
			"uid", uid)
	}
	if p.Source != SourceLinuxLocal {
		return Principal{}, errs.E(errs.CodeUnsupported,
			fmt.Sprintf("principal %s is a %s identity: only imported external identities are invalidated (§C14); NAS-managed users are deleted through the deletion face", uid, p.Source),
			"uid", uid)
	}
	users, err := src.ObserveHostUsers(ctx)
	if err != nil {
		return Principal{}, err
	}
	for _, u := range users {
		if u.Name == p.Name {
			return Principal{}, errs.E(errs.CodePreconditionRequired,
				fmt.Sprintf("host account %q is still present in the fresh observation; the identity has not been deleted externally — disable the user instead", p.Name),
				"uid", uid, "name", p.Name)
		}
	}
	if err := SetPrincipalState(ctx, db, uid, StateTombstoned); err != nil {
		return Principal{}, err
	}
	return GetPrincipal(ctx, db, uid)
}
