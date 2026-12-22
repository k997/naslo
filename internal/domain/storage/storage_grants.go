package storage

// storage_grants.go — Storage Space 逐主体授权行与有效授权求值
// (naslo-oivm.1;architecture.md §5.1/§6.1/§6.2)。
//
// 语义来源(架构,不发明):
//   - 授权词汇(§5.1):Storage 授权只有完整 RW 一级——「模型不提供子级
//     拒绝规则、逐文件授权或 Storage 只读授权」。行没有 access 列;RO/
//     DENY 词汇整体不进本表(share_folder_grants 的三值词汇是另一个域
//     的另一个事实)。Admin 是全局权利(principal_roles.role='ADMIN',
//     §6.1),不落授权行。
//   - 继承(§5.1):「父级 Storage 授权向所有后代 Storage 继承,子级授权
//     不向父级或兄弟 Storage 传播;撤销父级授权只撤销由该授权产生的继承
//     权,独立的子级直接授权继续有效」。后代按绑定路径前缀判定(段边界;
//     相等不算后代——space_topology 的点对判定同款纪律)。
//   - 可达性(票面):求值只认绑定行真实挂载路径(space_bindings.path),
//     无绑定行(或空路径)的空间不可达——对 admin 也不例外;可用性是
//     观察轴,由访问时核对(§5.1「每次访问重新核对 Storage 根身份、绑定、
//     挂载状态和底层权限」),不参与授权求值。
//   - 主体词汇:裸主体 UID(非 GROUP 型:USER/APP/PROTOCOL,naslo-8pdi 起
//     协议专用账户是合法授权目标,§6.1「SMB 文件访问:协议专用账户=已授
//     权 Storage」)或 "group:<组UID>"(组按稳定 UID,§6.1);组行经
//     group_members 成员关系并入求值。
//   - 零缓存(§6.1 逐次核对既有裁决):每次求值逐请求读库;空间数量级
//     小,可接受。角色证据通道失效 fail-closed(报错,不以「非 admin」
//     静默降级——纪律 5)。
//
// 形状裁决(见 v049 头注):(space_id, subject) 主键,重复设值是覆盖
// (upsert);不建跨表外键,空间与主体的存在性在写入事务内只读 SQL 校验
// (share_grants 同款);无绑定空间的授权写入 typed DEPENDENCY_BLOCKED
// (授权无对象);授权行是空间的引用面(delete_guard 清单一段),空间
// 删除先清授权。同事务审计 storage.grant/storage.revoke(audit_tx.go 的
// appendSpaceAuditTx 缝,2ea0/duik 形状;审计写失败=授权行回滚)。

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// grantGroupPrefix 是组主体的寻址前缀("group:" + 组稳定 UID)。Storage
// 授权在本域内解析该词形(§6.1:组按稳定 UID,永不按显示名)。
const grantGroupPrefix = "group:"

// maxGrantSubjectBytes 是主体串的存储上限(前缀 + UID;UID 是 ids 字母表,
// 实际长度远小于此——上限只防病态行)。
const maxGrantSubjectBytes = 256

// roleAdminWord 是 principal_roles.role(v003 frozen CHECK)的 admin
// 字面。域间零 import(archtest (a)),字面在本域以常量承载,钉测逐字
// 对回 identity.RoleAdmin(漂移即红)。
const roleAdminWord = "ADMIN"

// StorageGrantRow 是一条 storage_grants 行:一个主体在一个 Storage Space
// 上的完整 RW 授权事实。
type StorageGrantRow struct {
	SpaceUID string
	// Subject 是策略主体串:裸主体 UID,或 "group:<组UID>"。
	Subject   string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// GrantInheritance 是一行继承来源标注:某个祖先空间上的授权行覆盖了本
// 空间(本空间绑定路径严格位于祖先绑定路径之下;相等不算后代)。
type GrantInheritance struct {
	// Subject 是祖先空间授权行的主体串(原样,不解组)。
	Subject string
	// SourceSpaceUID/Name/Path 是授权所在祖先空间的身份与绑定路径事实。
	SourceSpaceUID  string
	SourceSpaceName string
	SourceSpacePath string
}

// validateGrantSubject 在写入前校验主体串的形状与主体存在性
// (sharing/share_grants.go 同款形状,storage 词汇重述):形状——非空、
// ≤256 字节、无空白/控制字符(主体串是存储键与求值器的匹配键,注入面
// 一律拒绝);存在性(principals.type CHECK,v003)——裸 UID 必须指向
// 既有非 GROUP 主体(裸组 UID 永远匹配不到求值,typed 拒并写明组形状),
// 组形状 "group:<uid>" 必须指向既有 GROUP 主体。引用不存在的主体是
// typed NOT_FOUND。
func validateGrantSubject(ctx context.Context, q sqlite.Querier, subject string) error {
	switch {
	case subject == "":
		return errs.E(errs.CodeSchemaInvalid, "grant subject must not be empty", "field", "subject")
	case len(subject) > maxGrantSubjectBytes:
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("grant subject exceeds %d bytes", maxGrantSubjectBytes), "field", "subject")
	}
	if strings.ContainsFunc(subject, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsControl(r)
	}) {
		return errs.E(errs.CodeSchemaInvalid,
			"grant subject carries whitespace or a control character (the subject is a storage key and an evaluator match key; injection refused)",
			"field", "subject")
	}
	uid := subject
	wantGroup := false
	if rest, ok := strings.CutPrefix(subject, grantGroupPrefix); ok {
		if rest == "" {
			return errs.E(errs.CodeSchemaInvalid,
				"grant subject "+grantGroupPrefix+"prefix must carry a group uid", "field", "subject")
		}
		uid, wantGroup = rest, true
	}
	typ, err := opdb.New(sqlite.ReadOnly{Querier: q}).GetStorageGrantPrincipalType(ctx, uid)
	if errors.Is(err, sql.ErrNoRows) {
		return errs.E(errs.CodeNotFound, "referenced principal does not exist", "field", "subject", "principal", uid)
	}
	if err != nil {
		return fmt.Errorf("storage: load grant subject %s: %w", uid, err)
	}
	// principals.type 词汇(v003 frozen CHECK)的组字面;域间零 import。
	const typeGroup = "GROUP"
	if wantGroup && typ != typeGroup {
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("principal %s is a %s: group subjects are addressed as %s<group uid>", uid, typ, grantGroupPrefix),
			"field", "subject")
	}
	if !wantGroup && typ == typeGroup {
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("principal %s is a GROUP: a bare group uid can never match an evaluation; address it as %s%s",
				uid, grantGroupPrefix, uid),
			"field", "subject")
	}
	return nil
}

// storageGrantBindingPath 读空间的绑定路径(求值的事实依据)。返回
// found=false 表示无绑定行或路径为空——两种形态同判「不可寻址」。
func storageGrantBindingPath(ctx context.Context, q sqlite.Querier, spaceUID string) (path string, found bool, err error) {
	path, err = opdb.New(sqlite.ReadOnly{Querier: q}).GetStorageGrantBindingPath(ctx, spaceUID)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return "", false, nil
	case err != nil:
		return "", false, fmt.Errorf("storage: load space binding path: %w", err)
	}
	if path == "" {
		return "", false, nil
	}
	return path, true, nil
}

// SetStorageGrant 设(或覆盖)一条授权行:空间必须存在(NOT_FOUND)且
// 可寻址(无绑定行/空路径 typed DEPENDENCY_BLOCKED——授权求值只认绑定
// 行真实挂载路径,给不可寻址的空间落授权是无对象的死行);主体形状/
// 存在性在同一事务内校验;同主体重复设值是覆盖(upsert,updated_at 前进、
// created_at 保留)。写后在同一事务读回实际行状态返回——upsert 两条路径
// 的行形状以库内事实为准(写后必观察)。actor 是发起编辑的会话主体
// (2ea0):非空时行落库的同一事务内落一条 storage.grant 审计行(audit_tx.go;
// 审计写失败=授权行回滚),空 = 无主体不发射。
func SetStorageGrant(ctx context.Context, db ControlDB, spaceUID, subject, actor string) (StorageGrantRow, error) {
	var row StorageGrantRow
	err := db.Mutate(ctx, func(tx *sql.Tx) error {
		if _, err := getSpace(ctx, tx, spaceUID); err != nil {
			return err
		}
		if _, addressable, err := storageGrantBindingPath(ctx, tx, spaceUID); err != nil {
			return err
		} else if !addressable {
			return errs.E(errs.CodeDependencyBlocked,
				fmt.Sprintf("storage space %s carries no bound path: grants attach to an addressable space only", spaceUID),
				"uid", spaceUID)
		}
		if err := validateGrantSubject(ctx, tx, subject); err != nil {
			return err
		}
		now := time.Now()
		n, err := opdb.New(tx).UpsertStorageGrant(ctx, opdb.UpsertStorageGrantParams{
			SpaceID: spaceUID, Subject: subject,
			CreatedAt: jsonx.FormatTime(now), UpdatedAt: jsonx.FormatTime(now),
		})
		if err != nil {
			return fmt.Errorf("storage: set storage grant: %w", err)
		}
		if n != 1 {
			return errsInternal(fmt.Sprintf("storage: set storage grant affected %d rows, want 1", n))
		}
		if actor != "" {
			if err := appendSpaceAuditTx(ctx, tx, SpaceAuditFact{
				Actor: actor,
				Details: map[string]string{
					"kind":    "storage_grant",
					"subject": subject,
				},
			}, auditActionStorageGrant, spaceUID); err != nil {
				return err
			}
		}
		row, err = getStorageGrant(ctx, tx, spaceUID, subject)
		if err == nil && (row.SpaceUID != spaceUID || row.Subject != subject || jsonx.FormatTime(row.UpdatedAt) != jsonx.FormatTime(now)) {
			return errsInternal(fmt.Sprintf("storage: grant %s/%s did not persist the accepted state", spaceUID, subject))
		}
		return err
	})
	if err != nil {
		return StorageGrantRow{}, err
	}
	return row, nil
}

// DeleteStorageGrant 移除一条授权行(回到「未授权」):空间必须存在
// (NOT_FOUND);行不存在是 typed NOT_FOUND(调用方的视图已过期,不静默
// 成功)。绑定状态不设闸:停止管理后残留授权行仍必须可清(否则解绑把行
// 钉死),授权写入才要求可寻址绑定。主体存在性不在此校验:主体可能已随
// 身份域的删除路径消失,残留行的清理必须仍可行。actor 是发起移除的会话
// 主体:非空时行删除的同一事务内落一条 storage.revoke 审计行(审计写
// 失败=删除回滚),空 = 无主体不发射。
func DeleteStorageGrant(ctx context.Context, db ControlDB, spaceUID, subject, actor string) error {
	return db.Mutate(ctx, func(tx *sql.Tx) error {
		if _, err := getSpace(ctx, tx, spaceUID); err != nil {
			return err
		}
		n, err := opdb.New(tx).DeleteStorageGrant(ctx, opdb.DeleteStorageGrantParams{
			SpaceID: spaceUID, Subject: subject,
		})
		if err != nil {
			return fmt.Errorf("storage: delete storage grant: %w", err)
		}
		if n != 1 {
			if n != 0 {
				return errsInternal(fmt.Sprintf("storage: delete storage grant affected %d rows, want 1", n))
			}
			return errs.E(errs.CodeNotFound, "grant row not found", "spaceUid", spaceUID, "subject", subject)
		}
		if actor != "" {
			if err := appendSpaceAuditTx(ctx, tx, SpaceAuditFact{
				Actor: actor,
				Details: map[string]string{
					"kind":    "storage_grant",
					"subject": subject,
				},
			}, auditActionStorageRevoke, spaceUID); err != nil {
				return err
			}
		}
		if _, err := getStorageGrant(ctx, tx, spaceUID, subject); err == nil {
			return errsInternal(fmt.Sprintf("storage: deleted grant %s/%s remains persisted", spaceUID, subject))
		} else if !errs.Is(err, errs.CodeNotFound) {
			return fmt.Errorf("storage: verify deleted grant: %w", err)
		}
		return nil
	})
}

// ListStorageGrants 返回一个空间的全部授权行(主体字典序,确定性)。
// 空间不存在是 typed NOT_FOUND;读路径不设绑定闸(无绑定空间的残留行
// 照常可读——管理事实不因解绑消失)。
func ListStorageGrants(ctx context.Context, db ControlDB, spaceUID string) ([]StorageGrantRow, error) {
	var out []StorageGrantRow
	err := db.Read(ctx, func(q sqlite.Querier) error {
		if _, err := getSpace(ctx, q, spaceUID); err != nil {
			return err
		}
		rows, err := opdb.New(sqlite.ReadOnly{Querier: q}).ListStorageGrants(ctx, spaceUID)
		if err != nil {
			return fmt.Errorf("storage: list storage grants: %w", err)
		}
		for _, row := range rows {
			g, err := storageGrantFromValues(row.SpaceUid, row.Subject, row.CreatedAt, row.UpdatedAt)
			if err != nil {
				return err
			}
			out = append(out, g)
		}
		return nil
	})
	return out, err
}

// ListInheritedGrants 返回一个空间的继承来源标注:哪些祖先空间上的哪些
// 授权行覆盖了本空间(§6.1「展示父级继承来源」的读面)。判定与求值同一
// 事实源(naslo-0jac8③):本空间与来源空间的绑定路径都解析成真实路径后
// 按段边界严格前缀判定(相等不算后代);任一真实路径不可证即 fail-closed
// 不计入(不可证的真实路径不是祖先关系)。输出仍携带绑定行的字面路径
// (存储形状不变)。无绑定行/空路径的本空间不可达,继承来源为空。
// 结果按 (来源路径, 主体) 字典序,确定性。空间不存在 typed NOT_FOUND。
func ListInheritedGrants(ctx context.Context, db ControlDB, spaceUID string) ([]GrantInheritance, error) {
	var out []GrantInheritance
	err := db.Read(ctx, func(q sqlite.Querier) error {
		if _, err := getSpace(ctx, q, spaceUID); err != nil {
			return err
		}
		ownPath, addressable, err := storageGrantBindingPath(ctx, q, spaceUID)
		if err != nil || !addressable {
			return err // 不可寻址:无祖先覆盖,空集(非错误)
		}
		ownReal, ok := resolveBindingPath(ownPath)
		if !ok {
			return nil // 本空间真实路径不可证:无祖先覆盖可判(空集,非错误)
		}
		rows, err := opdb.New(sqlite.ReadOnly{Querier: q}).ListInheritedStorageGrants(ctx, spaceUID)
		if err != nil {
			return fmt.Errorf("storage: list inherited grants: %w", err)
		}
		for _, row := range rows {
			sourceReal, ok := resolveBindingPath(row.SpacePath)
			if !ok {
				continue // 来源真实路径不可证:不构成继承来源
			}
			// 严格后代判定:本空间真实路径在来源真实路径之下且不相等
			// (相等不算后代——同真实路径两空间分不出父子,授权不随之
			// 传播)。来源路径在输出里保持绑定行原值。
			if !RealUnderAncestor(ownReal, sourceReal) {
				continue
			}
			out = append(out, GrantInheritance{
				Subject:         row.Subject,
				SourceSpaceUID:  row.SpaceUid,
				SourceSpaceName: row.SpaceName,
				SourceSpacePath: row.SpacePath,
			})
		}
		sortGrantInheritance(out)
		return nil
	})
	return out, err
}

func sortGrantInheritance(rows []GrantInheritance) {
	for i := 1; i < len(rows); i++ {
		for j := i; j > 0; j-- {
			a, b := rows[j-1], rows[j]
			if a.SourceSpacePath < b.SourceSpacePath ||
				(a.SourceSpacePath == b.SourceSpacePath && a.Subject <= b.Subject) {
				break
			}
			rows[j-1], rows[j] = rows[j], rows[j-1]
		}
	}
}

// EffectiveStorageRW 计算主体的有效 Storage RW 授权集(本票核心交付,
// Files/SMB 共用,§5.1「Files 与 SMB 使用同一 Storage 有效授权计算
// 结果」):返回主体获得完整 RW 的空间 UID 集合。
//
//	principal 是主体 UID(裸 USER/APP UID;组主体没有「以组身份求值」
//	的入口——组行经 group_members 并入其成员的求值)。
//
// 形状:
//   - admin(principal_roles.role='ADMIN')=全部有绑定空间(无绑定行的
//     空间不可达,对 admin 也不例外);
//   - 普通主体=直接授权 ∪ 组授权(经 group_members)∪ 继承——授权空间
//     S(绑定路径 P)覆盖路径在 P 之下(段边界)的全部有绑定空间外加
//     S 自身;子级授权不向上、不向兄弟;相等路径不算后代(绑定同一字面
//     路径的他空间 T 不是后代,S 的授权不传播,T 只靠自己的授权行可达);
//   - 无绑定行/空路径的空间不可达;可用性不参与求值(观察轴,访问时
//     核对);
//   - 零缓存:每次调用逐请求读库;角色证据通道失效 fail-closed(返回
//     错误,绝不以「非 admin」静默降级)。
func EffectiveStorageRW(ctx context.Context, db ControlDB, principal string) (map[string]struct{}, error) {
	var covered map[string]struct{}
	err := db.Read(ctx, func(q sqlite.Querier) error {
		var err error
		covered, err = evaluateStorageRW(ctx, q, principal)
		return err
	})
	if err != nil {
		return nil, err
	}
	return covered, nil
}

// AuthorizeStorageRW 单空间判定:主体对 spaceUID 是否持有有效 RW。空间
// 不存在 typed NOT_FOUND;存在而未覆盖 typed PERMISSION_DENIED( errs 词
// 表 permission 类,不新增)。与 EffectiveStorageRW 同一事实源、同一读
// 事务(判定与求值观察一个状态),零缓存。
func AuthorizeStorageRW(ctx context.Context, db ControlDB, principal, spaceUID string) error {
	err := db.Read(ctx, func(q sqlite.Querier) error {
		if _, err := getSpace(ctx, q, spaceUID); err != nil {
			return err
		}
		covered, err := evaluateStorageRW(ctx, q, principal)
		if err != nil {
			return err
		}
		if _, ok := covered[spaceUID]; !ok {
			return errs.E(errs.CodePermissionDenied,
				fmt.Sprintf("principal %s holds no storage grant covering space %s", principal, spaceUID),
				"principal", principal, "uid", spaceUID)
		}
		return nil
	})
	return err
}

// evaluateStorageRW 是求值核心,在调用方的读表面上执行(EffectiveStorageRW
// 与 AuthorizeStorageRW 各自包一层 Read,保证判定与空间存在性核对观察
// 同一状态)。
func evaluateStorageRW(ctx context.Context, q sqlite.Querier, principal string) (map[string]struct{}, error) {
	// 角色证据通道(§6.1 admin 全局权利):读失败即 fail-closed 上抛,
	// 无行 = 未分配角色 = 普通主体路径。
	role, err := opdb.New(sqlite.ReadOnly{Querier: q}).GetStorageGrantAdminRole(ctx, principal)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		role = ""
	case err != nil:
		return nil, fmt.Errorf("storage: read principal role evidence for %s: %w", principal, err)
	}

	// 有绑定空间集(求值的宇宙):绑定行存在且挂载路径非空——路径是
	// 空间可寻址的事实。
	pathOf, err := boundPathsTx(ctx, q)
	if err != nil {
		return nil, err
	}

	if role == roleAdminWord {
		covered := make(map[string]struct{}, len(pathOf))
		for uid := range pathOf {
			covered[uid] = struct{}{}
		}
		return covered, nil
	}

	// 主体的匹配主体串:裸 UID ∪ 所属组("group:<组UID>")。
	subjects, err := grantSubjectsTx(ctx, q, principal)
	if err != nil {
		return nil, err
	}

	// 直接授权 ∪ 组授权:命中主体串的授权行所在空间。
	grantRows, err := opdb.New(sqlite.ReadOnly{Querier: q}).ListAllStorageGrants(ctx)
	if err != nil {
		return nil, fmt.Errorf("storage: enumerate storage grants: %w", err)
	}
	granted := map[string]bool{}
	for _, grant := range grantRows {
		if subjects[grant.Subject] {
			granted[grant.SpaceUid] = true
		}
	}

	// 继承展开(naslo-0jac8③):祖先关系按**解析后真实路径**判定——绑定行
	// 存的是观察时 Clean 后的字面路径,字面前缀会把「字面嵌套、真实路径
	// 指向树外」(符号链接)的后代误判为继承,与 §5.1「规范化真实路径的
	// 祖先关系」有缝隙。两边都 EvalSymlinks;解析失败 fail-closed 不继承
	// (不可证的真实路径不是祖先关系,绝不回落到字面比较)。存储形状不变:
	// 绑定行仍存字面路径,解析只在求值面。
	//
	// 相等路径不算后代——绑定同一真实路径的另一空间 T 不是 S 的后代,S 的
	// 授权不随之传播(T 无自己的授权行即不可达,typed 语义,不报错不
	// 降级)。S 自身无绑定路径时不产生任何覆盖(不可达);有绑定路径时自身
	// 按直接授权行的事实覆盖,不做路径推断(可用性不参与求值,§5.1)。
	covered := make(map[string]struct{})
	realOf := ResolveBindingPaths(pathOf)
	for spaceUID := range granted {
		if _, ok := pathOf[spaceUID]; !ok {
			continue // 无绑定路径:不可达
		}
		covered[spaceUID] = struct{}{}
		anchor, anchorOK := realOf[spaceUID]
		if !anchorOK {
			continue // 真实路径不可证:不向任何后代传播
		}
		for uid := range pathOf {
			if uid == spaceUID {
				continue
			}
			resolved, ok := realOf[uid]
			if !ok || !RealUnderAncestor(resolved, anchor) {
				continue // 后代真实路径不可证,或同一真实路径(相等不算后代)
			}
			covered[uid] = struct{}{}
		}
	}
	return covered, nil
}

// boundPathsTx 读全部非空绑定路径(space_id → path)。相等路径的两空间
// 都在集内,由调用方的前缀判定区分祖先与同路径。
func boundPathsTx(ctx context.Context, q sqlite.Querier) (map[string]string, error) {
	rows, err := opdb.New(sqlite.ReadOnly{Querier: q}).ListStorageBoundPaths(ctx)
	if err != nil {
		return nil, fmt.Errorf("storage: enumerate bound paths: %w", err)
	}
	out := map[string]string{}
	for _, row := range rows {
		out[row.SpaceUid] = row.Path
	}
	return out, nil
}

// grantSubjectsTx 构造主体的匹配主体串集:裸 UID ∪ 所属组
// ("group:<组UID>",组行经 group_members 并入)。空间授权求值
// (evaluateStorageRW)与文件夹覆盖求值(evaluateFolderAccess)共用的
// 主体集构造单点——两处求值对「主体是谁」必须永远同一答案,不复制粘贴
// 语义。成员关系读失败 fail-closed 上抛(证据通道失效不是「无组」)。
func grantSubjectsTx(ctx context.Context, q sqlite.Querier, principal string) (map[string]bool, error) {
	subjects := map[string]bool{principal: true}
	memberRows, err := opdb.New(sqlite.ReadOnly{Querier: q}).ListStorageGrantGroupMemberships(ctx, principal)
	if err != nil {
		return nil, fmt.Errorf("storage: enumerate group memberships for %s: %w", principal, err)
	}
	for _, groupID := range memberRows {
		subjects[grantGroupPrefix+groupID] = true
	}
	return subjects, nil
}

// getStorageGrant reads one grant row inside the caller's query surface; a
// missing row is typed NOT_FOUND.
func getStorageGrant(ctx context.Context, q sqlite.Querier, spaceUID, subject string) (StorageGrantRow, error) {
	row, err := opdb.New(sqlite.ReadOnly{Querier: q}).GetStorageGrant(ctx, opdb.GetStorageGrantParams{
		SpaceID: spaceUID, Subject: subject,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return StorageGrantRow{}, errs.E(errs.CodeNotFound, "grant row not found", "spaceUid", spaceUID, "subject", subject)
	}
	if err != nil {
		return StorageGrantRow{}, fmt.Errorf("storage: load storage grant: %w", err)
	}
	return storageGrantFromValues(row.SpaceUid, row.Subject, row.CreatedAt, row.UpdatedAt)
}

// storageGrantFromValues maps a generated storage_grants row and rejects corrupt timestamps.
func storageGrantFromValues(spaceUID, subject, created, updated string) (StorageGrantRow, error) {
	g := StorageGrantRow{SpaceUID: spaceUID, Subject: subject}
	var err error
	if g.CreatedAt, err = jsonx.ParseTime(created); err != nil {
		return StorageGrantRow{}, errsInternal(fmt.Sprintf("storage: grant %s/%s has corrupt created_at %q", g.SpaceUID, g.Subject, created))
	}
	if g.UpdatedAt, err = jsonx.ParseTime(updated); err != nil {
		return StorageGrantRow{}, errsInternal(fmt.Sprintf("storage: grant %s/%s has corrupt updated_at %q", g.SpaceUID, g.Subject, updated))
	}
	return g, nil
}
