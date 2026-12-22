package identity

// 删除守卫（naslo-7e8；extract 自 Nexora
// internal/domains/identity/teardown_principal_grant.go 的 blocker 清单思
// 路）：删除被引用的主体前，按「表.列」清单逐面检查引用，依赖未清则
// typed 阻塞并给出清单（errs.CodeDependencyBlocked，409 BLOCKED）——绝不
// 让调用方从裸外键错误里自己猜，也绝不静默级联清除授权事实。
//
// 清单式而非依赖图引擎：每一个已知引用面是下面一段显式检查（表名.列名
// 进 blocker 文案），新引用面 = 新增一段检查。DB 外键是兜底（本迁移为
// group_members 建了 RESTRICT 型外键），不是报错通道——守卫先行，阻塞
// 发生在任何 DELETE 语句之前。
//
// 每段检查带 face 标签（deletionFace.tag，naslo-zgx.1）：标签把引用面分
// 成两类，供用户面删除流程（users_delete.go）分类处置——
//
//	非协商面（无任何删除决议可代偿，必须先用各自动词了结）：
//	  session / membership / group_holder / op_item
//	数据归属面（§C13 三条路径 TRANSFER/RETAIN/CONFIRM 的处置对象）：
//	  storage_grant / upload / quota / trash / device / app_link
//
// 已知引用面（DB 内）：
//   - sessions.principal_uid（v034 会话表,naslo-avp):活会话是未决授权
//     状态——"删除用户先处理依赖、责任授权和未决会话"。本面按预告收窄:
//     v2 骨架无 state 列时任何行都算引用;v034 会话表落地 state 三值
//     (ACTIVE/REVOKED/EXPIRED)后,只有 ACTIVE 行算引用——REVOKED/
//     EXPIRED 死行不是授权事实,由 SessionStore 按保留上限修剪,删除
//     不为其阻塞(「收窄到活会话」的预言在此兑现)。
//   - group_members.member_id：该主体还在某个组的成员表里——组的成员表
//     是授权事实，删除动作必须显式处理（先移出或随删除流程确认），禁止
//     静默清除（"删除资源 ≠ 删除数据"）。
//   - group_members.group_id（删除 GROUP 型主体时）：组还有成员，先移空。
//   - storage_grants.subject（v049,naslo-oivm.1;naslo-kfpw 重指）：该主
//     体在某个 Storage Space 上的授权行（§6.1「删除用户先处理文件
//     ownership 和权限/任务引用」的权限半边）。share_folder_grants 行
//     模型已随 naslo-oivm.4 整体退役（行不再写也不再参与求值），删除
//     守卫的授权面随之重指 storage_grants。subject 是策略主体串：裸主
//     体 UID 或 "group:<组UID>"——裸 UID 精确匹配只命中本主体的行，组
//     形状行结构上不相交。
//   - upload_sessions.principal（v014,naslo-zgx.1）：活态（PENDING/
//     ACTIVE/COMMIT_UNCERTAIN）可续传上传是主体名下的在途数据（staging
//     命名空间按属主隔离，files 域 loadOwned 的属主判定同源）；终态
//     （COMMITTED/ABORTED）行是历史记录，不阻塞。
//   - upload_quota_accounts.principal（v014,naslo-zgx.1）：主体的配额
//     台账账户（§5.2 User 层用量归因锚）。0 行 = 可证明无引用。
//   - file_trash_items.principal（v018,naslo-zgx.1）：活态（PREPARED/
//     ACTIVE/RETIRING）回收站条目是仍可恢复的留存文件（§6.3）；其
//     principal 列是动作出处（恢复授权走路径，不认此列），但「该用户
//     删除过的文件还在回收站里」是数据归属事实，删除前必须显式处置。
//     终态（RESTORED/PURGED/ABANDONED）行不阻塞。
//   - file_op_items.principal（v011,naslo-zgx.1）：非终态（PENDING/
//     STAGED/DEST_DURABLE/DELETE_PENDING）批量操作行是在途任务（§6.1
//     「任务引用」半边；operation/protection/sync 域无主体引用列——
//     本守卫只对控制库可枚举的面负责）。任务靠自身跑完结算，任何删除
//     决议都不得销毁在途任务证据。终态（DONE/FAILED/UNRESOLVED）不阻塞。
//   - push_devices.principal（v026,naslo-zgx.1）：推送设备行归登记它的
//     主体（notify 域的所有权语义），是主体的数据归属。
//   - 应用身份联动（v025/v031,naslo-zgx.1）：jellyfin_user_mappings/
//     immich_user_mappings 的 principal_uid 是「NAS 主体 ↔ 应用内用户」
//     的联动行，jellyfin_session_bindings/immich_session_bindings 是活
//     会话绑定（integrated-apps §4.3「删除 naslo 用户:先解决所有权和
//     数据归属,再决定是否删除应用内用户」）。v036 的 *_access_revocations
//     是历史撤权记录（audit 同类），不阻塞也不清除。
//
// DB 外的引用面（守卫看不见，删除流程的组装层负责合并）：
//   - credentials/passkeys/protocol credentials：v034/v041/v051 起凭据、
//     passkey 与协议凭据供给行(naslo-8pdi)住本库,但不在阻塞清单——它们
//     是主体自身的属性(密码/TOTP/passkey/协议供给随主体存亡),不是外部
//     引用;销毁主体即销毁其凭据行(deletePrincipalTx 兑现),「失去合格性
//     不产生删除授权」的反向同理。在途 webauthn 仪式行
//     （identity_webauthn_ceremonies，短生命周期）同批随主体销毁。
//   - POSIX inode 属主（磁盘上 uid/gid）：NAS-managed 用户在 M1 没有
//     OS 身份映射（无 principal→uid 表、无 OS 账号供给路径），导入的
//     LINUX_LOCAL 身份按名字锚定宿主账户——「哪些文件的 inode 属于这个
//     用户」控制库不可枚举，本守卫如实声明只对控制库可枚举的面负责
//     （sharing delete_guard 同款边界声明），绝不假装检查过文件系统。
//   - audit_events.actor 是历史记录不是活引用——审计从不阻塞删除，也
//     从不因删除改写。
//
// principal_roles 不在阻塞清单：产品角色是主体自身属性（ON DELETE
// CASCADE 随行），不是外部引用。

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// 引用面的 face 标签（users_delete.go 的处置分类消费；词汇 UPPER_SNAKE
// 的机器值用小写下划线与行内 表.列 锚对应，不进 wire）。
const (
	faceSession      = "session"
	faceMembership   = "membership"
	faceGroupHolder  = "group_holder"
	faceOpItem       = "op_item"
	faceStorageGrant = "storage_grant"
	faceUpload       = "upload"
	faceQuota        = "quota"
	faceTrash        = "trash"
	faceDevice       = "device"
	faceAppLink      = "app_link"
)

// deletionFace 是一个引用面的清点结果：tag 供删除流程分类处置，
// blockers 是该面的「表.列: 证据」行（逐字进阻塞清单）。
type deletionFace struct {
	tag      string
	blockers []string
}

// PrincipalDeletionBlockers enumerates why the principal must not be
// removed yet; an empty list means the delete may proceed. Each item names
// the referencing 表.列 and its evidence so the caller can show what still
// must move. The read runs on the caller's query surface (a read pool for
// a pre-check, or the delete transaction itself — DeletePrincipal runs it
// inside the write transaction so the check and the delete observe one
// state).
func PrincipalDeletionBlockers(ctx context.Context, q sqlite.Querier, principalUID string) ([]string, error) {
	faces, err := principalDeletionFaces(ctx, q, principalUID)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, f := range faces {
		out = append(out, f.blockers...)
	}
	return out, nil
}

// principalDeletionFaces runs every reference-face check and returns them
// in deterministic face order; each face carries its tag for the delete
// flow's disposition logic. 任何一段查询失败都是证据通道失效,整份清点
// typed 上抛,绝不带残表继续(诚实降级,拒绝 fail-open)。
func principalDeletionFaces(ctx context.Context, q sqlite.Querier, principalUID string) ([]deletionFace, error) {
	queries := opdb.New(sqlite.ReadOnly{Querier: q})
	var faces []deletionFace

	// sessions.principal_uid: 活会话(ACTIVE)——收窄后的引用面(v034,
	// naslo-avp):REVOKED/EXPIRED 死行不是授权状态,不阻塞删除。
	sessionRows, err := queries.ListPrincipalActiveSessionTokenHashes(ctx, principalUID)
	if err != nil {
		return nil, fmt.Errorf("identity: enumerate principal sessions: %w", err)
	}
	var sessionBlockers []string
	for _, tokenHash := range sessionRows {
		sessionBlockers = append(sessionBlockers,
			fmt.Sprintf("sessions.principal_uid: ACTIVE session %s still references this principal", tokenHash))
	}
	faces = append(faces, deletionFace{tag: faceSession, blockers: sessionBlockers})

	// group_members.member_id: 该主体还是别组的成员。
	memberRows, err := queries.ListPrincipalMemberships(ctx, principalUID)
	if err != nil {
		return nil, fmt.Errorf("identity: enumerate principal memberships: %w", err)
	}
	var memberBlockers []string
	for _, row := range memberRows {
		memberBlockers = append(memberBlockers,
			fmt.Sprintf("group_members.member_id: group %s still lists this principal as a member (row created %s)", row.GroupKey, row.CreatedAt))
	}
	faces = append(faces, deletionFace{tag: faceMembership, blockers: memberBlockers})

	// group_members.group_id: 该主体是组且组内还有成员。
	groupRows, err := queries.ListPrincipalGroupMembers(ctx, principalUID)
	if err != nil {
		return nil, fmt.Errorf("identity: enumerate group members: %w", err)
	}
	var groupBlockers []string
	for _, row := range groupRows {
		groupBlockers = append(groupBlockers,
			fmt.Sprintf("group_members.group_id: this group still holds member %s (row created %s)", row.MemberKey, row.CreatedAt))
	}
	faces = append(faces, deletionFace{tag: faceGroupHolder, blockers: groupBlockers})

	// storage_grants.subject: 该主体在 Storage Space 上的授权行(v049,
	// naslo-oivm.1;naslo-kfpw 重指)。share_folder_grants 行模型已随
	// naslo-oivm.4 整体退役,删除守卫的授权面随之落在 storage_grants。
	// subject 是策略主体串:裸主体 UID 或 "group:<组UID>"——裸 UID 精确
	// 匹配只命中本主体的行,组形状行("group:" 前缀)结构上不相交。
	storageRows, err := queries.ListPrincipalStorageGrants(ctx, principalUID)
	if err != nil {
		return nil, fmt.Errorf("identity: enumerate principal storage grants: %w", err)
	}
	var storageBlockers []string
	for _, row := range storageRows {
		storageBlockers = append(storageBlockers,
			fmt.Sprintf("storage_grants.subject: storage space %s still carries a grant row for this principal", row.SpaceKey))
	}
	faces = append(faces, deletionFace{tag: faceStorageGrant, blockers: storageBlockers})

	// upload_sessions.principal: 活态上传是在途数据归属;终态行是历史,
	// 不阻塞(naslo-zgx.1)。
	uploadRows, err := queries.ListPrincipalActiveUploads(ctx, principalUID)
	if err != nil {
		return nil, fmt.Errorf("identity: enumerate principal uploads: %w", err)
	}
	var uploadBlockers []string
	for _, row := range uploadRows {
		uploadBlockers = append(uploadBlockers,
			fmt.Sprintf("upload_sessions.principal: upload session %s (state %s) still belongs to this principal", row.UploadKey, row.Status))
	}
	faces = append(faces, deletionFace{tag: faceUpload, blockers: uploadBlockers})

	// upload_quota_accounts.principal: 配额台账账户(§5.2 用量归因锚,
	// naslo-zgx.1)。零行 = 可证明无引用。
	quota, quotaErr := queries.GetPrincipalQuotaAccount(ctx, principalUID)
	switch {
	case quotaErr == nil:
		faces = append(faces, deletionFace{tag: faceQuota, blockers: []string{
			fmt.Sprintf("upload_quota_accounts.principal: quota ledger account (capacity %d, used %d) still attributes to this principal",
				quota.CapacityBytes, quota.UsedBytes),
		}})
	case errors.Is(quotaErr, sql.ErrNoRows):
		faces = append(faces, deletionFace{tag: faceQuota})
	default:
		return nil, fmt.Errorf("identity: read principal quota account: %w", quotaErr)
	}

	// file_trash_items.principal: 活态回收站条目是仍可恢复的留存文件;
	// 终态行不阻塞(naslo-zgx.1)。
	trashRows, err := queries.ListPrincipalLiveTrashItems(ctx, principalUID)
	if err != nil {
		return nil, fmt.Errorf("identity: enumerate principal trash items: %w", err)
	}
	var trashBlockers []string
	for _, row := range trashRows {
		trashBlockers = append(trashBlockers,
			fmt.Sprintf("file_trash_items.principal: trash entry %s (state %s) still holds a retained file recorded against this principal", row.TrashKey, row.Status))
	}
	faces = append(faces, deletionFace{tag: faceTrash, blockers: trashBlockers})

	// file_op_items.principal: 非终态批量操作行是在途任务;任务靠自身
	// 跑完结算,删除决议不得销毁在途任务证据(naslo-zgx.1)。
	opRows, err := queries.ListPrincipalInFlightOperations(ctx, principalUID)
	if err != nil {
		return nil, fmt.Errorf("identity: enumerate principal operation items: %w", err)
	}
	var opBlockers []string
	for _, row := range opRows {
		opBlockers = append(opBlockers,
			fmt.Sprintf("file_op_items.principal: batch %s (seq %d, %s, state %s) is an in-flight task of this principal that must settle through its own runner", row.BatchKey, row.Seq, row.Kind, row.Status))
	}
	faces = append(faces, deletionFace{tag: faceOpItem, blockers: opBlockers})

	// push_devices.principal: 推送设备归登记主体所有(notify 域所有权
	// 语义,naslo-zgx.1)。
	deviceRows, err := queries.ListPrincipalPushDevices(ctx, principalUID)
	if err != nil {
		return nil, fmt.Errorf("identity: enumerate principal devices: %w", err)
	}
	var deviceBlockers []string
	for _, row := range deviceRows {
		deviceBlockers = append(deviceBlockers,
			fmt.Sprintf("push_devices.principal: push device %s (%q) is owned by this principal", row.DeviceKey, row.Label))
	}
	faces = append(faces, deletionFace{tag: faceDevice, blockers: deviceBlockers})

	// 应用身份联动(v025/v031,naslo-zgx.1):user mapping 是「NAS 主体 ↔
	// 应用内用户」的联动行,session binding 是活会话绑定。v036 的
	// *_access_revocations 是历史撤权记录,不阻塞也不清除。
	appBlockers, err := appLinkBlockers(ctx, queries, principalUID)
	if err != nil {
		return nil, err
	}
	faces = append(faces, deletionFace{tag: faceAppLink, blockers: appBlockers})

	return faces, nil
}

// appLinkBlockers 枚举四张应用联动表的主体引用行(确定性序:表名字典序,
// 表内按实例/主键序)。
func appLinkBlockers(ctx context.Context, queries *opdb.Queries, principalUID string) ([]string, error) {
	var blockers []string
	immichSessions, err := queries.ListImmichSessionBindingsForPrincipal(ctx, principalUID)
	if err != nil {
		return nil, fmt.Errorf("identity: enumerate principal immich_session_bindings: %w", err)
	}
	for _, row := range immichSessions {
		blockers = append(blockers, fmt.Sprintf("immich_session_bindings.principal_uid: app session %s on instance %s is still bound to this principal", row.PrimaryValue, row.SecondaryValue))
	}
	immichMappings, err := queries.ListImmichUserMappingsForPrincipal(ctx, principalUID)
	if err != nil {
		return nil, fmt.Errorf("identity: enumerate principal immich_user_mappings: %w", err)
	}
	for _, row := range immichMappings {
		blockers = append(blockers, fmt.Sprintf("immich_user_mappings.principal_uid: app instance %s still maps this principal to backend user %s", row.PrimaryValue, row.SecondaryValue))
	}
	jellyfinSessions, err := queries.ListJellyfinSessionBindingsForPrincipal(ctx, principalUID)
	if err != nil {
		return nil, fmt.Errorf("identity: enumerate principal jellyfin_session_bindings: %w", err)
	}
	for _, row := range jellyfinSessions {
		blockers = append(blockers, fmt.Sprintf("jellyfin_session_bindings.principal_uid: app session %s on instance %s is still bound to this principal", row.PrimaryValue, row.SecondaryValue))
	}
	jellyfinMappings, err := queries.ListJellyfinUserMappingsForPrincipal(ctx, principalUID)
	if err != nil {
		return nil, fmt.Errorf("identity: enumerate principal jellyfin_user_mappings: %w", err)
	}
	for _, row := range jellyfinMappings {
		blockers = append(blockers, fmt.Sprintf("jellyfin_user_mappings.principal_uid: app instance %s still maps this principal to backend user %s", row.PrimaryValue, row.SecondaryValue))
	}
	return blockers, nil
}
