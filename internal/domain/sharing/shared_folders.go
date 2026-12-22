// Shared Folder 薄模型与持久层(naslo-f7k.1):"某个 Storage Space 中的
// 真实目录 + NAS 元数据"(docs/02-requirements-summary.md §6;architecture.md
// §5.2)。薄:表行 = 产品身份(UID、显示名)+ 目录引用(space_id + 规范化
// 相对路径)+ 产品选项(read_only)+ 生命周期(status)+ 乐观并发版本。
// 发布/启停/回收站/索引等属后续任务(spec 不含 active/published 字段,
// docs/lessons/sharing-apps.md §1"薄模型是对的")。
//
// 两条业务不变量:
//
//  1. 路径重叠在准入处拦截:同一冲突域内两个 Active folder 的 canonical
//     路径相等、或一个是另一个的段边界祖先 → typed DEPENDENCY_BLOCKED
//     (旧仓 NX-0144 语义:重叠共享需要显式冲突分析,准入阶段先拒绝,
//     不静默共存)。冲突域是同一真实 backing 的别名域(见 alias.go):
//     两条 Storage Space 行指同一 backing(如一块盘两个挂载点)时,
//     落在各自路径字符串上的重叠同判——不同路径字符串/Storage UID
//     不能绕过共同冲突域。
//
//  2. 删除落墓碑:DeleteFolder 把行置 status='Deleted'(CAS),名字留在
//     UNIQUE 索引里——重建同名被挡(名字复用需证明旧协议能力已结束,
//     旧 SMB 会话会残留重连,docs/lessons/sharing-apps.md §1)。路径不
//     随墓碑保留:删除后同路径可由新名字复用。删除前在同事务内逐面清点
//     引用(delete_guard.go,naslo-d9x.10):协议 binding、sync 端点、
//     backup 路径、活回收站条目,任一未清即 typed
//     DEPENDENCY_BLOCKED 列出全部阻塞项——binding 不随墓碑静默清行
//     (§5.2「停用或删除 binding 只处理其协议资源」,显式移除走
//     DeleteBinding);空间行与底层真实目录资源一律不经由本路径——
//     "停止共享"与"销毁数据"是两个操作(architecture.md §4.1、lessons
//     原则 8)。
//
// 纪律与 storage 域对齐(消费既有 internal/sqlite,不反向依赖):CRUD 走
// Mutate/Read,写后 RowsAffected 两段式(err 先上抛,n!=1 是 typed 冲突,
// 0 行从不当成功);时间戳 jsonx.FormatTime 定宽 UTC;UID 由 internal/ids
// 铸造(shf-),与后端身份分离;错误经 internal/errs 类型化;跨表引用是裸
// 列,不建外键;空间存在性用只读 SQL 校验(旧仓 StorageRefChecker 的"存在
// 形状"裁决:存在性事实,不 import 他域类型)。
// 固定查询来源是 internal/sqlite/queries/sharing.sql;仅
// revocation.go 的可变主体 IN 集因 SQLite sqlc 不支持 slice 而保留手写。
package sharing

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"naslo/internal/errs"
	"naslo/internal/ids"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// ControlDB is the persistence surface the sharing domain consumes: the
// consumer-side small interface matching the control database's Mutate/Read
// (naslo/internal/sqlite.DB satisfies it; the assembly injects it). The raw
// query surface inside a transaction is sqlite.Querier.
type ControlDB interface {
	Mutate(ctx context.Context, fn func(tx *sql.Tx) error) error
	Read(ctx context.Context, fn func(q sqlite.Querier) error) error
}

// Folder 生命周期词汇(shared_folders.status,§5.2/墓碑语义)。Active 是
// 在册共享;Deleted 是墓碑——名字保留(防复用),路径释放。没有第三态:
// 启停/验证属协议 binding 层,不坍缩进 folder 状态。
const (
	FolderActive  = "Active"
	FolderDeleted = "Deleted"
)

// Folder 是一条 shared_folders 行。
type Folder struct {
	UID      string
	Name     string
	SpaceUID string
	// Path 是空间视图根内的 canonical 相对路径(NormalizePath 落库)。
	// 路径是访问位置,参与重叠判定,不是身份(§3.2)。
	Path     string
	ReadOnly bool
	// ProtocolHidden 是「Network/protocol hidden」维(qna/02 §B10、
	// 02-requirements §6「协议层隐藏与 NAS UI 隐藏分开」):置位时协议
	// 面把本共享渲染为网络不可见——SMB renderer 的可解析词是
	// browseable=no(消费点在装配 renderInput;本域只存事实,不解释)。
	ProtocolHidden bool
	// UIHidden 是「NAS UI hidden」维(qna/02 §B10,与 ProtocolHidden
	// 分开设置、互不派生):置位时产品列表视图不列出本共享。两维都缺省
	// false——v043 之前的既有行补 0,渲染与列表行为逐字不变。
	UIHidden bool
	Status   string
	// EntityVersion 是乐观并发计数器,每次可观察变更 +1(初值 1)。
	EntityVersion int64
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// FolderSpec 是创建输入。Name 是产品显示名(UNIQUE,含墓碑保留名);
// SpaceUID 必填(Shared Folder 定义即"某空间中的真实目录",一个共享不
// 跨多个空间——internal/domain/sharing/doc.go);Path 经 NormalizePath
// 规范化后落库;ReadOnly 是产品级收窄位,永不被底层策略放大(旧仓语义);
// ProtocolHidden/UIHidden 是隐藏两维(qna/02 §B10),独立设置互不派生,
// 缺省 false(既有共享行为不变)。
type FolderSpec struct {
	Name           string
	SpaceUID       string
	Path           string
	ReadOnly       bool
	ProtocolHidden bool
	UIHidden       bool
}

// validate 冻结最小充分性:名称与空间去首尾空白后非空(缺字段是调用方
// 错误,typed SCHEMA_INVALID);路径经 NormalizePath(拒绝 ".." 逃逸、
// 空路径、NUL、超长与保留前缀)。
func (s FolderSpec) validate() (FolderSpec, error) {
	name := strings.TrimSpace(s.Name)
	if name == "" {
		return s, errs.E(errs.CodeSchemaInvalid, "shared folder name must not be empty", "field", "name")
	}
	space := strings.TrimSpace(s.SpaceUID)
	if space == "" {
		return s, errs.E(errs.CodeSchemaInvalid, "shared folder must reference a storage space", "field", "spaceUid")
	}
	path, err := NormalizePath(s.Path)
	if err != nil {
		return s, err
	}
	s.Name, s.SpaceUID, s.Path = name, space, path
	return s, nil
}

// CreateFolder inserts one shared_folders row:创建即 Active、entity_version
// 从 1 起。同一写事务内完成三件准入(旧仓 Admit.ValidateTx 的三段,按
// naslo 表形重排):
//  1. 空间存在性——引用不存在的空间是 typed NOT_FOUND(反枚举:缺席与
//     无权不在本层区分);
//  2. 重叠与别名域——sameBackingTx 解析同一 backing 的全部空间行,任一
//     行上的 Active folder 路径与新路径重叠即 typed DEPENDENCY_BLOCKED;
//     facts 错误 fail closed(判不了就拒,绝不收窄成单 uid 比较);
//  3. 名字唯一——UNIQUE(name) 兜底,撞墓碑名/活名都是 typed ALREADY_EXISTS。
//
// 可选变参 events.go 的 WithEvents:提交成功后发布 sharing.folder.created
// (naslo-rc2 ②;准入拒绝不发——只发提交后的状态变化)。
func CreateFolder(ctx context.Context, db ControlDB, spec FolderSpec, opts ...FolderWriteOption) (Folder, error) {
	spec, err := spec.validate()
	if err != nil {
		return Folder{}, err
	}
	ev := optsWithEvents(opts)
	var created Folder
	err = db.Mutate(ctx, func(tx *sql.Tx) error {
		if err := validateSpaceRefTx(ctx, tx, spec.SpaceUID); err != nil {
			return err
		}
		if err := validateNoOverlapTx(ctx, tx, "", spec); err != nil {
			return err
		}
		now := time.Now()
		f := Folder{
			UID:            ids.NewUID("shf-"),
			Name:           spec.Name,
			SpaceUID:       spec.SpaceUID,
			Path:           spec.Path,
			ReadOnly:       spec.ReadOnly,
			ProtocolHidden: spec.ProtocolHidden,
			UIHidden:       spec.UIHidden,
			Status:         FolderActive,
			EntityVersion:  1,
			CreatedAt:      now,
			UpdatedAt:      now,
		}
		n, err := opdb.New(tx).InsertSharingFolder(ctx, opdb.InsertSharingFolderParams{
			ID: f.UID, Name: f.Name, SpaceID: f.SpaceUID, Path: f.Path,
			ReadOnly: boolToInt(f.ReadOnly), ProtocolHidden: boolToInt(f.ProtocolHidden),
			UiHidden: boolToInt(f.UIHidden), Status: f.Status,
			CreatedAt: jsonx.FormatTime(f.CreatedAt), UpdatedAt: jsonx.FormatTime(f.UpdatedAt),
		})
		if err != nil {
			return sqlite.MapUnique(err,
				fmt.Sprintf("shared folder %q already exists (a deleted folder's name stays reserved by its tombstone)", f.Name))
		}
		if n != 1 {
			return errsInternal(fmt.Sprintf("sharing: insert folder affected %d rows, want 1", n))
		}
		created = f
		return nil
	})
	if err != nil {
		return Folder{}, err
	}
	publishFolderChange(ev.bus, EventFolderCreated, created.UID)
	return created, nil
}

// validateSpaceRefTx refuses a missing space (typed NOT_FOUND). 只读存在性
// 事实:共享域不 import 存储域类型(旧仓 StorageRefChecker 的"existence
// shape is deliberate"裁决)。空间被销毁而 folder 行残留属后续显式路径,
// 由 f7k.5 纵向切片验证(删除资源≠删除数据)。
func validateSpaceRefTx(ctx context.Context, q sqlite.Querier, spaceUID string) error {
	n, err := opdb.New(sqlite.ReadOnly{Querier: q}).GetSharingSpaceReferenceCount(ctx, spaceUID)
	if err != nil {
		return fmt.Errorf("sharing: load space %s: %w", spaceUID, err)
	}
	if n == 0 {
		return errs.E(errs.CodeNotFound, "referenced storage space does not exist", "spaceUid", spaceUID)
	}
	return nil
}

// validateNoOverlapTx rejects a folder whose canonical path is equal to, an
// ancestor of, or a descendant of an Active folder's path in the same
// conflict domain. The domain is NOT the single referenced space row: it is
// resolved by the same-backing facts read (sameBackingTx, 旧仓 NX-0144
// 纪律), and facts errors fail closed. selfUID ("" on create) is excluded
// so the 校验形状对未来 rebind 复用不变。
func validateNoOverlapTx(ctx context.Context, q sqlite.Querier, selfUID string, spec FolderSpec) error {
	domain, err := sameBackingTx(ctx, q, spec.SpaceUID)
	if err != nil {
		return fmt.Errorf("sharing: resolve same-backing conflict domain of %s: %w", spec.SpaceUID, err)
	}
	// Contract defense (旧仓逐字): a facts read that omits the referenced
	// row itself must not silently strip same-uid overlap semantics.
	if !containsUID(domain, spec.SpaceUID) {
		domain = append(domain, spec.SpaceUID)
	}
	queries := opdb.New(sqlite.ReadOnly{Querier: q})
	for _, spaceID := range domain {
		rows, err := queries.ListSharingSiblingFolders(ctx, spaceID)
		if err != nil {
			return fmt.Errorf("sharing: list sibling folders in space %s: %w", spaceID, err)
		}
		for _, row := range rows {
			if row.ID == selfUID {
				continue
			}
			if overlaps(row.Path, spec.Path) {
				msg := fmt.Sprintf("shared folder path %q overlaps existing folder %q", spec.Path, row.Name)
				if row.SpaceID != spec.SpaceUID {
					// The conflicting folder sits on a DIFFERENT Storage UID of
					// the same real backing: the alias fact that joined the
					// domain is the load-bearing evidence (旧仓 NX-0144), so it
					// is named explicitly instead of hiding behind a path-equal
					// message.
					msg += " on an aliased space of the same backing"
				}
				return errs.E(errs.CodeDependencyBlocked, msg,
					"spaceUid", spec.SpaceUID, "path", spec.Path,
					"existingFolder", row.ID, "existingName", row.Name,
					"existingSpaceUid", row.SpaceID, "existingPath", row.Path)
			}
		}
	}
	return nil
}

// GetFolder loads one folder by stable UID; a missing row is typed
// NOT_FOUND. Deleted (tombstone) rows are readable by design——名字复用
// 的审计入口(哪个 UID 占着这个名字)。
func GetFolder(ctx context.Context, db ControlDB, uid string) (Folder, error) {
	var f Folder
	err := db.Read(ctx, func(q sqlite.Querier) error {
		var err error
		f, err = getFolder(ctx, q, uid)
		return err
	})
	return f, err
}

// ListFolders returns every Active folder in deterministic order. 墓碑不进
// 产品列表:名字复用走重建路径,tombstone 行由 GetFolder 按 UID 审计。
func ListFolders(ctx context.Context, db ControlDB) ([]Folder, error) {
	var out []Folder
	err := db.Read(ctx, func(q sqlite.Querier) error {
		var err error
		out, err = listFolders(ctx, q)
		return err
	})
	return out, err
}

func getFolder(ctx context.Context, q sqlite.Querier, uid string) (Folder, error) {
	row, err := opdb.New(sqlite.ReadOnly{Querier: q}).GetSharingFolder(ctx, uid)
	if errors.Is(err, sql.ErrNoRows) {
		return Folder{}, errs.E(errs.CodeNotFound, "shared folder not found")
	}
	if err != nil {
		return Folder{}, fmt.Errorf("sharing: load folder %s: %w", uid, err)
	}
	return mapFolderColumns(row.ID, row.Name, row.SpaceID, row.Path, row.ReadOnly,
		row.ProtocolHidden, row.UiHidden, row.Status, row.EntityVersion, row.CreatedAt, row.UpdatedAt)
}

func listFolders(ctx context.Context, q sqlite.Querier) ([]Folder, error) {
	rows, err := opdb.New(sqlite.ReadOnly{Querier: q}).ListSharingFolders(ctx, FolderActive)
	if err != nil {
		return nil, fmt.Errorf("sharing: list folders: %w", err)
	}
	var out []Folder
	for _, row := range rows {
		f, err := mapFolderColumns(row.ID, row.Name, row.SpaceID, row.Path, row.ReadOnly,
			row.ProtocolHidden, row.UiHidden, row.Status, row.EntityVersion, row.CreatedAt, row.UpdatedAt)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, nil
}

// mapFolderColumns transfers every selected column into the domain model;
// NULL/time/boolean semantics stay explicit at the sqlc boundary.
func mapFolderColumns(uid, name, spaceUID, path string, readOnly, protocolHidden, uiHidden int64,
	status string, entityVersion int64, created, updated string) (Folder, error) {
	f := Folder{
		UID: uid, Name: name, SpaceUID: spaceUID, Path: path,
		ReadOnly: readOnly == 1, ProtocolHidden: protocolHidden == 1, UIHidden: uiHidden == 1,
		Status: status, EntityVersion: entityVersion,
	}
	var err error
	if f.CreatedAt, err = jsonx.ParseTime(created); err != nil {
		return Folder{}, errsInternal(fmt.Sprintf("sharing: folder %s has corrupt created_at %q", uid, created))
	}
	if f.UpdatedAt, err = jsonx.ParseTime(updated); err != nil {
		return Folder{}, errsInternal(fmt.Sprintf("sharing: folder %s has corrupt updated_at %q", uid, updated))
	}
	return f, nil
}

// DeleteFolder 停止共享:Active → Deleted(CAS 墓碑)。引用守卫在删除
// 事务内先行(delete_guard.go,naslo-d9x.10;check 与 delete 观察同一状态,
// 照 identity DeletePrincipal 的 naslo-7e8 纪律):该 folder 的协议
// binding、覆盖它的 sync 任务、backup 路径、未决回收站条目,任一未清即
// typed DEPENDENCY_BLOCKED 并逐条列出(「表.列 + 证据」),不静默级联
// 清除任何引用——binding 的移除是显式动词
// DeleteBinding(§5.2「停用或删除 binding 只处理其协议资源」,协议侧的
// 实际停用是 Provider 的写后观察,f7k.2+)。名字由墓碑保留,路径释放
// (见文件头不变量 2)。expectedVersion 是调用方读到的 entity_version:
// stale 提交 typed RESOURCE_VERSION_CONFLICT 并携带当前版本(§4.3)。
// 对已删除行的第二次删除是确定性冲突(typed DEPENDENCY_BLOCKED:删除
// 不是可重复授予),绝不静默成功。提交成功后发布 sharing.folder.deleted
// (events.go,naslo-rc2 ②;CAS 未命中的冲突不发——只有墓碑真正落库才是
// 状态变化)。actor 是发起删除的会话主体(naslo-2ea0):非空时墓碑 CAS
// 命中的同一事务内落一条 share.delete 审计行(audit_tx.go;审计写失败=
// 墓碑回滚),空 = 无主体不发射(无主体无账)。
func DeleteFolder(ctx context.Context, db ControlDB, uid string, expectedVersion int64, actor string, opts ...FolderWriteOption) error {
	ev := optsWithEvents(opts)
	err := db.Mutate(ctx, func(tx *sql.Tx) error {
		// 守卫对缺失行返回 typed NOT_FOUND——与删除语义的 NOT_FOUND 同一
		// 出口;墓碑行走 CAS 零行 → classify 的「已删除」确定性冲突。
		blockers, err := FolderDeletionBlockers(ctx, tx, uid)
		if err != nil {
			return err
		}
		if len(blockers) > 0 {
			return errs.E(errs.CodeDependencyBlocked,
				fmt.Sprintf("shared folder %s has %d unsettled reference(s); resolve them first", uid, len(blockers)),
				"uid", uid, "blockers", strings.Join(blockers, "; "))
		}
		n, err := opdb.New(tx).DeleteSharingFolderCas(ctx, opdb.DeleteSharingFolderCasParams{
			Status: FolderDeleted, UpdatedAt: jsonx.FormatTime(time.Now()),
			ID: uid, EntityVersion: expectedVersion,
		})
		if err != nil {
			return err
		}
		if n != 1 {
			if n != 0 {
				return errsInternal(fmt.Sprintf("sharing: delete folder affected %d rows, want 1", n))
			}
			return classifyFolderVersionConflict(ctx, tx, uid, expectedVersion)
		}
		// folder_storage_grants 同事务清理(naslo-0fohz,v083):覆盖行是
		// folder 自己的授权事实(协议面逐主体覆盖),随墓碑消亡——folder
		// UID 从不复用,行不可能复活到新 folder;给墓碑残留授权行等于给
		// 不可寻址对象留死行(storage 域对该 folder 的一切行写入已
		// DEPENDENCY_BLOCKED,清理只有本路径)。写后必观察:清点残留必须
		// 为零,非零是库内不变量破坏,typed 失败回滚(纪律 2)。
		if _, err := opdb.New(tx).DeleteSharingFolderStorageGrants(ctx, uid); err != nil {
			return fmt.Errorf("sharing: sweep folder storage grants of %s: %w", uid, err)
		}
		left, err := opdb.New(tx).CountSharingFolderStorageGrants(ctx, uid)
		if err != nil {
			return fmt.Errorf("sharing: verify folder storage grants sweep of %s: %w", uid, err)
		}
		if left != 0 {
			return errsInternal(fmt.Sprintf("sharing: folder %s tombstone left %d folder_storage_grants rows behind", uid, left))
		}
		if actor == "" {
			return nil
		}
		// 审计事实随墓碑同事务落库;details 携带墓碑名(名字复用的审计
		// 入口),读失败即回滚(取证行缺事实不如不落)。
		f, err := getFolder(ctx, tx, uid)
		if err != nil {
			return err
		}
		return appendSharingAuditTx(ctx, tx, actor, auditActionShareDelete, uid,
			map[string]string{"name": f.Name})
	})
	if err != nil {
		return err
	}
	publishFolderChange(ev.bus, EventFolderDeleted, uid)
	return nil
}

// FolderUpdateSpec 是更新输入(PUT 全量替换语义)。Name 是产品显示名
// (UNIQUE,含墓碑保留名);Path 经 NormalizePath 规范化后落库,重叠准入
// 与创建同一把尺(自身除外——validateNoOverlapTx 的 selfUID 形状就是为
// rebind 预留的);ReadOnly 是产品级收窄位,可改(收窄只影响求值的入口
// 层,不改写授权行);ProtocolHidden/UIHidden 是隐藏两维(qna/02 §B10),
// 独立替换、互不派生。SpaceUID 不在更新面:一个共享不跨多个空间
// (internal/domain/sharing/doc.go),跨空间是「删除 + 重建」,不是改列
// ——status 同理永不经本动词触碰(墓碑冻结,启停/删除各有其动词)。
type FolderUpdateSpec struct {
	Name           string
	Path           string
	ReadOnly       bool
	ProtocolHidden bool
	UIHidden       bool
}

// validate 冻结与创建同一形状:名称去首尾空白后非空(typed
// SCHEMA_INVALID);路径经 NormalizePath(拒绝 ".." 逃逸、空路径、NUL、
// 超长与保留前缀)。
func (s FolderUpdateSpec) validate() (FolderUpdateSpec, error) {
	name := strings.TrimSpace(s.Name)
	if name == "" {
		return s, errs.E(errs.CodeSchemaInvalid, "shared folder name must not be empty", "field", "name")
	}
	path, err := NormalizePath(s.Path)
	if err != nil {
		return s, err
	}
	s.Name, s.Path = name, path
	return s, nil
}

// UpdateFolder 更新一个 Active folder 的产品元数据(改名/改路径/改
// ReadOnly/改隐藏两维)。expectedVersion 是调用方读到的 entity_version
// (If-Match,DeleteFolder 同款乐观并发):stale 提交 typed
// RESOURCE_VERSION_CONFLICT 并携带当前版本(§4.3);行不存在是 NOT_FOUND;
// 对墓碑的更新是确定性冲突(typed DEPENDENCY_BLOCKED——墓碑冻结,更新不能
// 穿过 CAS 触及它)。
// 准入在同一写事务内完成:重叠校验(validateNoOverlapTx,自身除外)先于
// CAS;改名撞 UNIQUE(name)(含墓碑保留名)是 typed ALREADY_EXISTS。CAS
// 命中后在同一事务读回实际行状态返回(写后必观察:返回值是库内事实,
// 不以内存构造为准)。提交成功后按变更种类发布一词(events.go,naslo-rc2
// ②):隐藏两维任一翻转是 sharing.folder.hidden_changed,否则是
// sharing.folder.updated——一次成功写只发一词,客户端动作相同(重读列表)。
func UpdateFolder(ctx context.Context, db ControlDB, uid string, spec FolderUpdateSpec, expectedVersion int64, opts ...FolderWriteOption) (Folder, error) {
	spec, err := spec.validate()
	if err != nil {
		return Folder{}, err
	}
	ev := optsWithEvents(opts)
	var prev, updated Folder
	err = db.Mutate(ctx, func(tx *sql.Tx) error {
		cur, err := getFolder(ctx, tx, uid)
		if err != nil {
			return err
		}
		prev = cur
		// 重叠域是同一真实 backing 的别名域:换路径后与兄弟(含别名空间
		// 上的)Active folder 的段边界重叠在准入处拒绝,自身除外。
		if err := validateNoOverlapTx(ctx, tx, uid, FolderSpec{SpaceUID: cur.SpaceUID, Path: spec.Path}); err != nil {
			return err
		}
		n, err := opdb.New(tx).UpdateSharingFolderCas(ctx, opdb.UpdateSharingFolderCasParams{
			Name: spec.Name, Path: spec.Path, ReadOnly: boolToInt(spec.ReadOnly),
			ProtocolHidden: boolToInt(spec.ProtocolHidden), UiHidden: boolToInt(spec.UIHidden),
			UpdatedAt: jsonx.FormatTime(time.Now()), ID: uid, EntityVersion: expectedVersion,
		})
		if err != nil {
			return sqlite.MapUnique(err,
				fmt.Sprintf("shared folder %q already exists (a deleted folder's name stays reserved by its tombstone)", spec.Name))
		}
		if n != 1 {
			if n != 0 {
				return errsInternal(fmt.Sprintf("sharing: update folder affected %d rows, want 1", n))
			}
			return classifyFolderVersionConflict(ctx, tx, uid, expectedVersion)
		}
		updated, err = getFolder(ctx, tx, uid)
		return err
	})
	if err != nil {
		return Folder{}, err
	}
	// 变更种类按提交前后的隐藏两维实读行判定(prev 是事务内读到的 CAS 前
	// 行,updated 是同事务写后读回行——写后必观察的事实,不是内存构造)。
	kind := EventFolderUpdated
	if prev.ProtocolHidden != updated.ProtocolHidden || prev.UIHidden != updated.UIHidden {
		kind = EventFolderHiddenChanged
	}
	publishFolderChange(ev.bus, kind, uid)
	return updated, nil
}

// classifyFolderVersionConflict 把一次 CAS 零行退出归因到具体 typed 冲突
// (storage 域同款):行不存在是 NOT_FOUND;已删除是 DEPENDENCY_BLOCKED
// (重复删除不是可重复操作);版本相符而 CAS 未命中是并发移动,按
// RESOURCE_VERSION_CONFLICT 报告当前事实(§4.3:拒绝旧提交、回传现状,
// 调用方基于新基线重读,不盲重试)。
func classifyFolderVersionConflict(ctx context.Context, q sqlite.Querier, uid string, expected int64) error {
	cur, err := getFolder(ctx, q, uid)
	if errs.Is(err, errs.CodeNotFound) {
		return err
	}
	if err != nil {
		return fmt.Errorf("sharing: reload folder %s: %w", uid, err)
	}
	if cur.Status == FolderDeleted && cur.EntityVersion == expected {
		return errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("shared folder %s is already deleted: tombstone in place, name %q stays reserved", uid, cur.Name),
			"uid", uid, "name", cur.Name)
	}
	return errs.E(errs.CodeVersionConflict,
		fmt.Sprintf("shared folder %s changed under the caller: expected entity_version %d, current %d",
			uid, expected, cur.EntityVersion),
		"uid", uid, "expectedVersion", fmt.Sprint(expected), "currentVersion", fmt.Sprint(cur.EntityVersion))
}

// errsInternal builds a typed INTERNAL error for package invariants (a bug
// or an unusable store, never a caller mistake).
func errsInternal(msg string) error {
	return errs.E(errs.CodeInternal, msg)
}

func boolToInt(b bool) int64 {
	if b {
		return 1
	}
	return 0
}
